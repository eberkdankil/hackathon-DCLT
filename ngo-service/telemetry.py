"""OpenTelemetry: traces, métricas e logs via OTLP/HTTP.

Ativado quando OTEL_EXPORTER_OTLP_ENDPOINT está definida (ex.: http://otel-collector:4318).
Sem ela nada é configurado — testes e execução local seguem sem coletor.

Chamado em create_app(): com gunicorn sem --preload, cada worker (após o fork) inicializa
seus próprios exportadores — o BatchSpanProcessor não sobrevive a fork.
"""

import logging
import os
import uuid

from opentelemetry import metrics, trace

log = logging.getLogger(__name__)
_configured = False


def setup_telemetry(app, service_name: str, instrument=()) -> bool:
    """Configura os providers e instrumenta o Flask + bibliotecas em `instrument`
    ("psycopg2", "redis", "botocore"). Devolve True se ativou."""
    global _configured
    if _configured:
        return True
    if not os.getenv("OTEL_EXPORTER_OTLP_ENDPOINT") or os.getenv("OTEL_SDK_DISABLED") == "true":
        return False

    # API de logs estável desde o SDK 1.46 (opentelemetry.logs / opentelemetry.sdk.logs)
    from opentelemetry.exporter.otlp.proto.http.log_exporter import OTLPLogExporter
    from opentelemetry.exporter.otlp.proto.http.metric_exporter import OTLPMetricExporter
    from opentelemetry.exporter.otlp.proto.http.trace_exporter import OTLPSpanExporter
    from opentelemetry.instrumentation.flask import FlaskInstrumentor
    from opentelemetry.instrumentation.logging.handler import LoggingHandler
    from opentelemetry.logs import set_logger_provider
    from opentelemetry.sdk.logs import LoggerProvider
    from opentelemetry.sdk.logs.export import BatchLogRecordProcessor
    from opentelemetry.sdk.metrics import MeterProvider
    from opentelemetry.sdk.metrics.export import PeriodicExportingMetricReader
    from opentelemetry.sdk.resources import SERVICE_NAME, SERVICE_VERSION, Resource
    from opentelemetry.sdk.trace import TracerProvider
    from opentelemetry.sdk.trace.export import BatchSpanProcessor

    # Resource.create também lê OTEL_RESOURCE_ATTRIBUTES (ex.: deployment.environment=dev)
    # service.instance.id único por processo (cada worker do gunicorn, cada réplica): sem ele
    # as séries de processos diferentes colidem e os contadores se sobrescrevem no Prometheus.
    resource = Resource.create(
        {
            SERVICE_NAME: service_name,
            SERVICE_VERSION: os.getenv("APP_VERSION", "dev"),
            "service.instance.id": str(uuid.uuid4()),
        }
    )

    tracer_provider = TracerProvider(resource=resource)
    tracer_provider.add_span_processor(BatchSpanProcessor(OTLPSpanExporter()))
    trace.set_tracer_provider(tracer_provider)

    reader = PeriodicExportingMetricReader(OTLPMetricExporter(), export_interval_millis=15_000)
    metrics.set_meter_provider(MeterProvider(resource=resource, metric_readers=[reader]))

    logger_provider = LoggerProvider(resource=resource)
    logger_provider.add_log_record_processor(BatchLogRecordProcessor(OTLPLogExporter()))
    set_logger_provider(logger_provider)
    # logs da aplicação também vão para o Loki, já correlacionados com o trace
    logging.getLogger().addHandler(LoggingHandler(level=logging.INFO, logger_provider=logger_provider))

    FlaskInstrumentor().instrument_app(app, excluded_urls="health,healthz,readyz")
    if "psycopg2" in instrument:
        from opentelemetry.instrumentation.psycopg2 import Psycopg2Instrumentor

        Psycopg2Instrumentor().instrument(skip_dep_check=True)
    if "redis" in instrument:
        from opentelemetry.instrumentation.redis import RedisInstrumentor

        RedisInstrumentor().instrument()
    if "botocore" in instrument:
        from opentelemetry.instrumentation.botocore import BotocoreInstrumentor

        BotocoreInstrumentor().instrument()

    _configured = True
    log.info("OpenTelemetry habilitado", extra={"endpoint": os.getenv("OTEL_EXPORTER_OTLP_ENDPOINT")})
    return True


def current_trace_ids():
    """(trace_id, span_id) em hexadecimal do span atual, ou (None, None)."""
    ctx = trace.get_current_span().get_span_context()
    if not ctx.is_valid:
        return None, None
    return format(ctx.trace_id, "032x"), format(ctx.span_id, "016x")
