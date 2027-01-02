"""ngo-service: cadastro de ONGs parceiras (Flask + PostgreSQL + cache Redis)."""

import logging
import os
import time
import uuid
from contextlib import contextmanager

import psycopg2
from dotenv import load_dotenv
from flask import Flask, g, jsonify, request
from opentelemetry import metrics
from psycopg2.extras import RealDictCursor
from psycopg2.pool import PoolError, ThreadedConnectionPool
from werkzeug.exceptions import HTTPException

import server_timing
from cache import build_cache
from logging_config import configure_logging
from server_timing import record
from telemetry import current_trace_ids, setup_telemetry
from validation import validate_ngo

log = logging.getLogger("ngo-service")

NGO_TTL = 300  # segundos
LIST_TTL = 30
LIST_KEY = "ngo:list"
DEFAULT_LIMIT, MAX_LIMIT = 100, 500
QUIET_PATHS = {"/health", "/healthz", "/readyz"}


def build_pool():
    dsn = os.getenv("DATABASE_URL")
    if not dsn:
        raise RuntimeError("DATABASE_URL não definida")
    # minconn=0: o processo sobe mesmo com o banco fora; o /readyz reporta o estado.
    # cursor_factory na conexão (e não em cada conn.cursor()): assim o instrumentador do
    # OpenTelemetry consegue envolvê-lo e cada query vira um span.
    return ThreadedConnectionPool(
        0, int(os.getenv("DB_MAX_CONNS", "10")), dsn=dsn, connect_timeout=3, cursor_factory=RealDictCursor
    )


def ngo_key(ngo_id):
    return f"ngo:{ngo_id}"


def serialize(row):
    data = dict(row)
    if data.get("created_at") is not None:
        data["created_at"] = data["created_at"].isoformat()
    return data


def error(message, status, details=None):
    body = {"error": message}
    if details:
        body["details"] = details
    return jsonify(body), status


def create_app(pool=None, cache=None):
    load_dotenv()
    configure_logging("ngo-service")

    app = Flask(__name__)
    app.json.ensure_ascii = False
    app.json.sort_keys = False

    # antes do pool: o Psycopg2Instrumentor precisa envolver o psycopg2.connect
    setup_telemetry(app, "ngo-service", instrument=("psycopg2", "redis"))
    ngos_created = metrics.get_meter("ngo-service").create_counter(
        "ngos.created", unit="{ngo}", description="ONGs cadastradas"
    )

    pool = pool if pool is not None else build_pool()
    cache = cache if cache is not None else build_cache(os.getenv("REDIS_URL"))
    cache_enabled = getattr(cache, "enabled", True)

    def cache_get(key):
        """Lê do cache registrando hit/miss no Server-Timing."""
        if not cache_enabled:
            return None
        start = time.perf_counter()
        value = cache.get(key)
        record("redis", "cache-hit" if value is not None else "cache-miss", start)
        return value

    def cache_set(key, value, ttl):
        if cache_enabled:
            start = time.perf_counter()
            cache.set(key, value, ttl)
            record("redis", "cache-store", start)

    @contextmanager
    def connection():
        """Empresta uma conexão do pool; descarta conexões quebradas."""
        conn = pool.getconn()
        broken = False
        try:
            yield conn
        except (psycopg2.OperationalError, psycopg2.InterfaceError):
            broken = True
            raise
        except Exception:
            try:
                conn.rollback()
            except psycopg2.Error:
                broken = True
            raise
        finally:
            pool.putconn(conn, close=broken or bool(getattr(conn, "closed", 0)))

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

    @app.errorhandler(PoolError)
    def _pool_exhausted(e):
        log.warning("pool de conexões esgotado", extra={"request_id": g.get("request_id")})
        return error("Serviço sobrecarregado, tente novamente", 503)

    @app.errorhandler(psycopg2.OperationalError)
    def _db_unavailable(e):
        log.error("banco de dados indisponível", extra={"error": str(e), "request_id": g.get("request_id")})
        return error("Banco de dados indisponível", 503)

    @app.errorhandler(Exception)
    def _unexpected(e):
        log.exception("erro inesperado", extra={"request_id": g.get("request_id")})
        return error("Erro interno", 500)

    # --- health ---
    @app.get("/health")
    @app.get("/healthz")
    def health():
        return jsonify({"status": "ok", "service": "ngo-service"})

    @app.get("/readyz")
    def ready():
        try:
            with connection() as conn, conn.cursor() as cur:
                cur.execute("SELECT 1")
            return jsonify({"status": "ready", "database": "up"})
        except Exception as e:  # noqa: BLE001 - qualquer falha = não pronto
            log.warning("readiness falhou", extra={"error": str(e)})
            return jsonify({"status": "unavailable", "database": "down"}), 503

    # --- ONGs ---
    @app.post("/ngos")
    def create_ngo():
        data = request.get_json(silent=True)
        if data is None:
            return error("Payload inválido: envie um JSON", 400)
        clean, errors = validate_ngo(data)
        if errors:
            return error("Dados inválidos", 422, errors)

        start = time.perf_counter()
        try:
            with connection() as conn, conn.cursor() as cur:
                cur.execute(
                    "INSERT INTO ngos (name, email, cause, city) VALUES (%s, %s, %s, %s) RETURNING *",
                    (clean["name"], clean["email"], clean["cause"], clean["city"]),
                )
                ngo = serialize(cur.fetchone())
                conn.commit()
        except psycopg2.IntegrityError:
            record("postgres", "insert-conflict", start)
            return error("E-mail já cadastrado", 409)
        record("postgres", "insert", start)

        if cache_enabled:
            start = time.perf_counter()
            cache.delete(LIST_KEY)
            record("redis", "cache-invalidate", start)
        ngos_created.add(1, {"cause": ngo["cause"]})
        log.info("ONG criada", extra={"ngo_id": ngo["id"], "request_id": g.request_id})
        return jsonify(ngo), 201

    @app.get("/ngos")
    def list_ngos():
        try:
            limit = int(request.args.get("limit", DEFAULT_LIMIT))
            before = int(request.args.get("before", 0))
        except ValueError:
            return error("limit e before devem ser inteiros", 400)
        if not 1 <= limit <= MAX_LIMIT or before < 0:
            return error(f"limit deve estar entre 1 e {MAX_LIMIT}; before >= 0", 400)

        use_cache = not request.args  # só a consulta padrão é cacheada
        if use_cache and (cached := cache_get(LIST_KEY)) is not None:
            return jsonify(cached), 200

        start = time.perf_counter()
        with connection() as conn, conn.cursor() as cur:
            cur.execute(
                "SELECT * FROM ngos WHERE (%s = 0 OR id < %s) ORDER BY id DESC LIMIT %s",
                (before, before, limit),
            )
            ngos = [serialize(r) for r in cur.fetchall()]
        record("postgres", "select", start)

        if use_cache:
            cache_set(LIST_KEY, ngos, LIST_TTL)
        response = jsonify(ngos)
        if len(ngos) == limit:
            response.headers["X-Next-Before"] = str(ngos[-1]["id"])
        return response, 200

    @app.get("/ngos/<int:ngo_id>")
    def get_ngo(ngo_id):
        if (cached := cache_get(ngo_key(ngo_id))) is not None:
            return jsonify(cached), 200

        start = time.perf_counter()
        with connection() as conn, conn.cursor() as cur:
            cur.execute("SELECT * FROM ngos WHERE id = %s", (ngo_id,))
            row = cur.fetchone()
        record("postgres", "select", start)
        if row is None:
            return error("ONG não encontrada", 404)

        ngo = serialize(row)
        cache_set(ngo_key(ngo_id), ngo, NGO_TTL)
        return jsonify(ngo), 200

    return app
