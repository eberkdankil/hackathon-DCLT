"""Gera os dashboards do Grafana (JSON) da SolidaryTech a partir das consultas abaixo.

Uso: python observability/dashboards/generate.py
Os .json gerados são versionados e provisionados no Grafana local (docker-compose) e no
cluster (ConfigMaps lidos pelo sidecar do Grafana). Edite aqui, não no JSON.

Métricas (OTLP → Prometheus, nomes já traduzidos):
  http_server_request_duration_seconds_*  (Go: otelhttp · Python: Flask, semconv estável)
  donations_created_total, donations_amount_total, donations_idempotent_replays_total,
  donations_ngo_validations_total, outbox_publish_total, outbox_pending,
  outbox_oldest_pending_age_seconds, worker_events_total, ngos_created_total,
  volunteers_registered_total
"""

import json
from pathlib import Path

OUT = Path(__file__).parent
PROM = {"type": "prometheus", "uid": "prometheus"}
COLORS = {"coral": "#E8603C", "green": "#2E9B74", "amber": "#F0A830", "red": "#F06A6A", "blue": "#6FA8DC"}


class Board:
    def __init__(self, uid, title, description, tags):
        self.uid, self.title, self.description, self.tags = uid, title, description, tags
        self.panels, self.y, self.next_id, self.variables = [], 0, 1, []

    def _panel(self, kind, title, targets, w, h, x, **extra):
        p = {
            "id": self.next_id,
            "type": kind,
            "title": title,
            "datasource": PROM,
            "gridPos": {"x": x, "y": self.y, "w": w, "h": h},
            "targets": [
                {"refId": chr(65 + i), "expr": expr, "legendFormat": legend, "datasource": PROM}
                for i, (expr, legend) in enumerate(targets)
            ],
        }
        p.update(extra)
        self.next_id += 1
        self.panels.append(p)
        return p

    def row(self, title):
        self.panels.append(
            {"id": self.next_id, "type": "row", "title": title, "collapsed": False, "gridPos": {"x": 0, "y": self.y, "w": 24, "h": 1}}
        )
        self.next_id += 1
        self.y += 1

    def stats(self, items, h=4):
        """items: [(título, expr, unidade, cor | [(limiar, cor), ...])] lado a lado numa linha.
        Cor fixa para indicadores de negócio; limiares para saúde (verde = ok, vermelho = problema)."""
        w = 24 // len(items)
        for i, (title, expr, unit, color) in enumerate(items):
            if isinstance(color, list):
                steps = [{"value": None if n == 0 else v, "color": COLORS[c]} for n, (v, c) in enumerate(color)]
                defaults = {"unit": unit, "decimals": 0, "color": {"mode": "thresholds"},
                            "thresholds": {"mode": "absolute", "steps": steps}}
            else:
                defaults = {"unit": unit, "color": {"mode": "fixed", "fixedColor": COLORS[color]}}
                if unit == "short":
                    defaults["decimals"] = 0
            self._panel(
                "stat", title, [(expr, "")], w, h, i * w,
                fieldConfig={"defaults": defaults, "overrides": []},
                options={"reduceOptions": {"calcs": ["lastNotNull"]}, "colorMode": "background", "graphMode": "area"},
            )
        self.y += h

    def series(self, title, targets, unit="short", w=12, h=8, x=0, stack=False, newline=True, description=""):
        self._panel(
            "timeseries", title, targets, w, h, x, description=description,
            fieldConfig={
                "defaults": {
                    "unit": unit,
                    "custom": {"lineWidth": 2, "fillOpacity": 15, "stacking": {"mode": "normal" if stack else "none"}},
                },
                "overrides": [],
            },
            options={"legend": {"displayMode": "list", "placement": "bottom"}, "tooltip": {"mode": "multi"}},
        )
        if newline:
            self.y += h

    def variable(self, name, label, query):
        self.variables.append(
            {
                "name": name, "label": label, "type": "query", "datasource": PROM,
                "query": {"query": query, "refId": "var"}, "refresh": 2,
                "includeAll": True, "multi": True, "current": {"text": "All", "value": "$__all"},
            }
        )

    def save(self):
        board = {
            "uid": self.uid, "title": self.title, "description": self.description, "tags": self.tags,
            "schemaVersion": 39, "editable": True, "refresh": "10s", "time": {"from": "now-30m", "to": "now"},
            "templating": {"list": self.variables}, "panels": self.panels,
        }
        path = OUT / f"{self.uid}.json"
        path.write_text(json.dumps(board, indent=2, ensure_ascii=False) + "\n", encoding="utf-8")
        print(f"gerado {path.name} ({len(self.panels)} painéis)")


def window_total(series: str, window: str) -> str:
    """Quanto um contador cresceu na janela, sem a perda do increase().

    increase() ignora o primeiro valor de uma série: um contador OTel nasce já com o
    primeiro evento (ex.: ngos_created_total{cause="Saúde"} = 1) e esse 1 some, além da
    extrapolação que transforma R$ 550 em R$ 540,60. Como cada processo exporta com um
    service.instance.id próprio, um contador nunca zera dentro de uma mesma série; então
    max - min por série é exato, e uma série que nasceu dentro da janela conta inteira.
    """
    return (f"round(sum(max_over_time({series}[{window}]) - min_over_time({series}[{window}]))"
            f" + (sum(min_over_time({series}[{window}]) unless {series} offset {window}) or vector(0)), 0.01)"
            " or vector(0)")


# ---------------------------------------------------------------- 1. negócio
b = Board("solidarytech-negocio", "SolidaryTech · Visão de negócio",
          "Doações, arrecadação e engajamento — o que importa para a ONG", ["solidarytech", "negocio"])
b.stats([
    ("Doações (1h)", window_total("donations_created_total", "1h"), "short", "coral"),
    ("Arrecadado (1h)", window_total("donations_amount_total", "1h"), "currencyBRL", "green"),
    ("Voluntários (1h)", window_total("volunteers_registered_total", "1h"), "short", "amber"),
    ("ONGs novas (1h)", window_total("ngos_created_total", "1h"), "short", "blue"),
])
b.series("Doações por minuto (por resultado da validação da ONG)",
         [("sum by (ngo_validation) (rate(donations_created_total[$__rate_interval])) * 60", "{{ngo_validation}}")],
         unit="short", w=12, newline=False, stack=True,
         description="fail-open = ngo-service indisponível e doação aceita mesmo assim")
b.series("Arrecadação (R$/min)", [("sum(rate(donations_amount_total[$__rate_interval])) * 60", "R$/min")],
         unit="currencyBRL", w=12, x=12)
b.series("Cliques duplos neutralizados (Idempotency-Key)",
         [("sum by (source) (rate(donations_idempotent_replays_total[$__rate_interval])) * 60", "{{source}}")],
         unit="short", w=24)
b.save()

# ---------------------------------------------------------------- 2. RED
b = Board("solidarytech-red", "SolidaryTech · RED por serviço",
          "Rate, Errors, Duration de cada microsserviço (base dos SLIs)", ["solidarytech", "red", "sre"])
b.variable("service", "Serviço", "label_values(http_server_request_duration_seconds_count, service_name)")
SEL = 'service_name=~"$service"'
b.series("Requisições/s por serviço e rota",
         [(f"sum by (service_name, http_route) (rate(http_server_request_duration_seconds_count{{{SEL}}}[$__rate_interval]))",
           "{{service_name}} {{http_route}}")], unit="reqps", w=24)
b.series("Taxa de erro 5xx (%)",
         [(f'100 * (sum by (service_name) (rate(http_server_request_duration_seconds_count{{{SEL},http_response_status_code=~"5.."}}[$__rate_interval]))'
           f" or 0 * sum by (service_name) (rate(http_server_request_duration_seconds_count{{{SEL}}}[$__rate_interval])))"
           f" / sum by (service_name) (rate(http_server_request_duration_seconds_count{{{SEL}}}[$__rate_interval]))",
           "{{service_name}}")], unit="percent", w=12, newline=False)
b.series("Respostas por código HTTP",
         [(f"sum by (http_response_status_code) (rate(http_server_request_duration_seconds_count{{{SEL}}}[$__rate_interval]))",
           "{{http_response_status_code}}")], unit="reqps", w=12, x=12, stack=True)
b.series("Latência p95 por rota",
         [(f"histogram_quantile(0.95, sum by (le, service_name, http_route) (rate(http_server_request_duration_seconds_bucket{{{SEL}}}[$__rate_interval])))",
           "{{service_name}} {{http_route}}")], unit="s", w=12, newline=False)
b.series("Latência p50 / p99 (todas as rotas)",
         [(f"histogram_quantile(0.50, sum by (le, service_name) (rate(http_server_request_duration_seconds_bucket{{{SEL}}}[$__rate_interval])))",
           "p50 {{service_name}}"),
          (f"histogram_quantile(0.99, sum by (le, service_name) (rate(http_server_request_duration_seconds_bucket{{{SEL}}}[$__rate_interval])))",
           "p99 {{service_name}}")], unit="s", w=12, x=12)
b.save()

# ---------------------------------------------------------------- 3. fluxo assíncrono
b = Board("solidarytech-assincrono", "SolidaryTech · Fluxo assíncrono",
          "Outbox → SQS → worker: resiliência da notificação às ONGs", ["solidarytech", "outbox", "sre"])
b.stats([
    ("Eventos pendentes no outbox", "max(outbox_pending)", "short", [(0, "green"), (1, "amber"), (50, "red")]),
    ("Idade do mais antigo", "max(outbox_oldest_pending_age_seconds)", "s", [(0, "green"), (5, "amber"), (60, "red")]),
    ("Publicações com falha (15m)", window_total('outbox_publish_total{result="error"}', "15m"), "short",
     [(0, "green"), (1, "red")]),
    ("Eventos processados (15m)", window_total('worker_events_total{result="processed"}', "15m"), "short", "green"),
])
b.series("Backlog do outbox", [("max(outbox_pending)", "pendentes")], unit="short", w=12, newline=False,
         description="Crescendo e envelhecendo = SQS (ou relay) com problema. As doações seguem sendo aceitas.")
b.series("Idade do evento pendente mais antigo", [("max(outbox_oldest_pending_age_seconds)", "segundos")], unit="s", w=12, x=12)
b.series("Publicação no SQS (relay)", [("sum by (result) (rate(outbox_publish_total[$__rate_interval])) * 60", "{{result}}")],
         unit="short", w=12, newline=False, stack=True)
b.series("Consumo pelo worker", [("sum by (result) (rate(worker_events_total[$__rate_interval])) * 60", "{{result}}")],
         unit="short", w=12, x=12, stack=True,
         description="duplicate = entrega repetida (at-least-once) reconhecida pelo event_id")
b.series("Validação de ONG (donation → ngo-service)",
         [("sum by (result) (rate(donations_ngo_validations_total[$__rate_interval])) * 60", "{{result}}")],
         unit="short", w=24, stack=True,
         description="cache-hit evita a chamada; circuit-open = circuit breaker protegendo o ngo-service")
b.save()
