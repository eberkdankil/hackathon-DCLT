"""volunteer-service: inscrição de voluntários (Flask + DynamoDB)."""

import base64
import json
import logging
import os
import time
import uuid
from datetime import UTC, datetime
from decimal import Decimal

import boto3
from boto3.dynamodb.conditions import Key
from botocore.config import Config
from botocore.exceptions import BotoCoreError, ClientError
from dotenv import load_dotenv
from flask import Flask, g, jsonify, request
from opentelemetry import metrics
from werkzeug.exceptions import HTTPException

import server_timing
from logging_config import configure_logging
from server_timing import record
from telemetry import current_trace_ids, setup_telemetry
from validation import validate_volunteer

log = logging.getLogger("volunteer-service")

DEFAULT_LIMIT, MAX_LIMIT = 50, 100
QUIET_PATHS = {"/health", "/healthz", "/readyz"}


def build_table():
    table_name = os.getenv("AWS_DYNAMODB_TABLE")
    if not table_name:
        raise RuntimeError("AWS_DYNAMODB_TABLE não definida")
    config = Config(
        connect_timeout=2,
        read_timeout=3,
        retries={"max_attempts": 3, "mode": "standard"},
    )
    # Endpoint local (DynamoDB Local) é lido de AWS_ENDPOINT_URL_DYNAMODB pelo próprio boto3.
    resource = boto3.resource("dynamodb", region_name=os.getenv("AWS_REGION", "us-east-1"), config=config)
    return resource.Table(table_name)


def to_json(value):
    """Converte Decimals do DynamoDB em int/float."""
    if isinstance(value, list):
        return [to_json(v) for v in value]
    if isinstance(value, dict):
        return {k: to_json(v) for k, v in value.items()}
    if isinstance(value, Decimal):
        return int(value) if value == value.to_integral_value() else float(value)
    return value


def encode_cursor(last_key):
    return base64.urlsafe_b64encode(json.dumps(to_json(last_key)).encode()).decode()


def decode_cursor(cursor):
    key = json.loads(base64.urlsafe_b64decode(cursor.encode()))
    if not isinstance(key, dict):
        raise ValueError("cursor inválido")
    return key


def error(message, status, details=None):
    body = {"error": message}
    if details:
        body["details"] = details
    return jsonify(body), status


def create_app(table=None):
    load_dotenv()
    configure_logging("volunteer-service")

    app = Flask(__name__)
    app.json.ensure_ascii = False
    app.json.sort_keys = False

    # antes do cliente boto3: o BotocoreInstrumentor precisa estar ativo ao criar a tabela
    setup_telemetry(app, "volunteer-service", instrument=("botocore",))
    volunteers_registered = metrics.get_meter("volunteer-service").create_counter(
        "volunteers.registered", unit="{volunteer}", description="Voluntários inscritos"
    )
    # série exportada valendo 0: sem isso o contador nasce com 1 e rate()/increase() perdem esse evento
    volunteers_registered.add(0)

    table = table if table is not None else build_table()
    ngo_index = os.getenv("AWS_DYNAMODB_NGO_INDEX", "ngo_id-index")

    # --- request-id + log de acesso ---
    @app.before_request
    def _start():
        g.start = time.perf_counter()
        g.request_id = request.headers.get("X-Request-ID") or str(uuid.uuid4())

    @app.after_request
    def _finish(response):
        response.headers["X-Request-ID"] = g.get("request_id", "")
        trace_id, _ = current_trace_ids()
        if trace_id:
            response.headers["X-Trace-Id"] = trace_id
        if timings := server_timing.header():
            response.headers["Server-Timing"] = timings
        level = logging.DEBUG if request.path in QUIET_PATHS else logging.INFO
        log.log(
            level,
            "request",
            extra={
                "method": request.method,
                "path": request.path,
                "route": request.url_rule.rule if request.url_rule else None,
                "status": response.status_code,
                "duration_ms": round((time.perf_counter() - g.get("start", time.perf_counter())) * 1000, 2),
                "request_id": g.get("request_id"),
            },
        )
        return response

    # --- erros sempre em JSON ---
    @app.errorhandler(HTTPException)
    def _http_error(e):
        return error(e.description or e.name, e.code)

    @app.errorhandler(ClientError)
    @app.errorhandler(BotoCoreError)
    def _aws_error(e):
        log.error("erro no DynamoDB", extra={"error": str(e), "request_id": g.get("request_id")})
        return error("Armazenamento indisponível", 503)

    @app.errorhandler(Exception)
    def _unexpected(e):
        log.exception("erro inesperado", extra={"request_id": g.get("request_id")})
        return error("Erro interno", 500)

    # --- health ---
    @app.get("/health")
    @app.get("/healthz")
    def health():
        return jsonify({"status": "ok", "service": "volunteer-service"})

    @app.get("/readyz")
    def ready():
        try:
            table.meta.client.describe_table(TableName=table.name)
            return jsonify({"status": "ready", "dynamodb": "up"})
        except (ClientError, BotoCoreError) as e:
            log.warning("readiness falhou", extra={"error": str(e)})
            return jsonify({"status": "unavailable", "dynamodb": "down"}), 503

    # --- voluntários ---
    @app.post("/volunteers")
    def register_volunteer():
        data = request.get_json(silent=True)
        if data is None:
            return error("Payload inválido: envie um JSON", 400)
        clean, errors = validate_volunteer(data)
        if errors:
            return error("Dados inválidos", 422, errors)

        item = {
            "volunteer_id": str(uuid.uuid4()),
            "name": clean["name"],
            "email": clean["email"],
            "ngo_id": clean["ngo_id"],
            "registered_at": datetime.now(UTC).isoformat(),
        }
        start = time.perf_counter()
        try:
            table.put_item(Item=item)
        finally:
            record("dynamodb", "put-item", start)
        volunteers_registered.add(1)
        log.info(
            "voluntário registrado",
            extra={
                "volunteer_id": item["volunteer_id"],
                "ngo_id": item["ngo_id"],
                "request_id": g.request_id,
            },
        )
        return jsonify(item), 201

    @app.get("/volunteers/<int:ngo_id>")
    def get_volunteers_by_ngo(ngo_id):
        try:
            limit = int(request.args.get("limit", DEFAULT_LIMIT))
        except ValueError:
            return error("limit deve ser inteiro", 400)
        if not 1 <= limit <= MAX_LIMIT:
            return error(f"limit deve estar entre 1 e {MAX_LIMIT}", 400)

        # Query no GSI ngo_id-index: custo proporcional ao resultado, não à tabela.
        params = {
            "IndexName": ngo_index,
            "KeyConditionExpression": Key("ngo_id").eq(ngo_id),
            "Limit": limit,
        }
        if cursor := request.args.get("cursor"):
            try:
                params["ExclusiveStartKey"] = decode_cursor(cursor)
            except (ValueError, TypeError):
                return error("cursor inválido", 400)

        start = time.perf_counter()
        try:
            response = table.query(**params)
        finally:
            record("dynamodb", "query-gsi", start)
        resp = jsonify(to_json(response.get("Items", [])))
        if last_key := response.get("LastEvaluatedKey"):
            resp.headers["X-Next-Cursor"] = encode_cursor(last_key)
        return resp, 200

    return app
