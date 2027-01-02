"""Garante que a configuração real do OpenTelemetry importa e inicializa.

Sem coletor configurado o setup vira no-op — por isso este teste força o endpoint: uma
mudança de API do SDK (ex.: módulos de logs na 1.46) quebraria só em produção.
"""

import logging

from flask import Flask

import telemetry


def test_setup_telemetry_with_endpoint(monkeypatch):
    monkeypatch.setenv("OTEL_EXPORTER_OTLP_ENDPOINT", "http://127.0.0.1:4318")
    monkeypatch.setattr(telemetry, "_configured", False)
    handlers_before = list(logging.getLogger().handlers)
    try:
        assert telemetry.setup_telemetry(Flask(__name__), "test-service", instrument=("psycopg2", "redis")) is True
        assert telemetry.current_trace_ids() == (None, None)  # fora de um span
    finally:
        logging.getLogger().handlers = handlers_before


def test_setup_telemetry_disabled_without_endpoint(monkeypatch):
    monkeypatch.delenv("OTEL_EXPORTER_OTLP_ENDPOINT", raising=False)
    monkeypatch.setattr(telemetry, "_configured", False)
    assert telemetry.setup_telemetry(Flask(__name__), "test-service") is False
