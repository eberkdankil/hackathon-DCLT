# Observabilidade — SolidaryTech

Os três pilares (traces, métricas e logs) com **OpenTelemetry** de ponta a ponta, correlacionados
por `trace_id`, e o mesmo modelo nos três ambientes:

| Ambiente | Backend | Como acessar |
|---|---|---|
| docker-compose | `grafana/otel-lgtm` (Collector + Prometheus + Tempo + Loki + Grafana) | http://localhost:3000 |
| kind | o mesmo `otel-lgtm`, em container na rede do kind | http://localhost:3001 |
| EKS (dev) | OTel Collector + kube-prometheus-stack + Tempo + Loki (ArgoCD) | `kubectl -n observability port-forward svc/grafana 3000:80` |

```text
 serviços (SDK OTel) ──OTLP/HTTP──► OTel Collector ──► Prometheus (métricas, via OTLP)
                                     (k8s_attributes)  ├► Tempo (traces) ──► service graph (remote write)
                                                       └► Loki (logs, trace_id como metadata)
                                                                    ▲
                                       Grafana: dashboards + Explore (trace ↔ logs ↔ métricas)
```

Trocar de backend (Datadog, New Relic, Grafana Cloud) = trocar os exporters do Collector
(`gitops/observability/values/otel-collector.yaml`), sem mexer em nenhum serviço.

## O que cada serviço emite

| | donation-service / worker (Go) | ngo-service / volunteer-service (Python) |
|---|---|---|
| Traces | `otelhttp` (servidor e cliente → ngo-service), `otelpgx` (cada query), `redisotel`, `otelaws` (SQS), spans manuais do outbox e do worker | Flask, psycopg2 (cada query), redis, botocore (DynamoDB) |
| Métricas | `http.server.request.duration` (com `http.route`), métricas de negócio e do outbox | `http.server.request.duration` (semconv estável), `ngos.created`, `volunteers.registered` |
| Logs | `slog` → stdout JSON **e** OTLP (bridge `otelslog`) com `trace_id`/`span_id` | `logging` → stdout JSON **e** OTLP, com `trace_id`/`span_id` |
| Resource | `service.name`, `service.version` (sha do commit), `service.instance.id` (único por processo), `deployment.environment` | idem |

Sem `OTEL_EXPORTER_OTLP_ENDPOINT` tudo vira no-op (testes e execução sem coletor seguem normais).

## O trace que atravessa a parte assíncrona

O contexto W3C da requisição é **gravado no outbox junto com o evento** (coluna `trace_context`),
na mesma transação da doação. O relay abre o span de publicação como filho dessa requisição e
injeta o contexto nos atributos da mensagem SQS (`traceparent`); o worker o extrai. Resultado —
um único trace no Tempo, medido no ambiente local:

```text
+0 ms   donation-service  POST /donations                    [server]
+0 ms     donation-service  redis get (Idempotency-Key)
+1 ms     donation-service  GET → ngo-service                [client]
+2 ms       ngo-service       GET /ngos/<int:ngo_id>         [server]
+3 ms         ngo-service       redis GET · SELECT * FROM ngos WHERE id = %s · SETEX
+16 ms    donation-service  BEGIN · INSERT donations · INSERT donation_outbox · COMMIT
+72 ms    donation-service  outbox publish DonationCreated   [producer]   (relay, assíncrono)
+74 ms      donation-worker   process DonationCreated        [consumer]
+74 ms        donation-worker   redis SETNX (dedup) · SQS.DeleteMessage
```

As respostas HTTP trazem o header `X-Trace-Id`: dá para colar no Grafana Explore → Tempo.

## Métricas de negócio e de resiliência

| Métrica | Significado |
|---|---|
| `donations_created_total{ngo_validation}` | doações novas; `fail-open` = ngo-service fora e doação aceita mesmo assim |
| `donations_amount_total` | valor arrecadado (R$) |
| `donations_idempotent_replays_total{source}` | cliques duplos neutralizados (cache ou banco) |
| `donations_ngo_validations_total{result}` | `cache-hit`, `http-200`, `http-404`, `circuit-open`, `error` |
| `outbox_pending`, `outbox_oldest_pending_age_seconds` | backlog do outbox: crescendo/envelhecendo = SQS ou relay com problema |
| `outbox_publish_total{result}` | publicações no SQS (`ok`/`error`) |
| `worker_events_total{result}` | `processed`, `duplicate` (at-least-once reconhecido), `failed` |

## Dashboards (versionados)

Gerados por `observability/dashboards/generate.py` (edite as consultas lá) e provisionados
automaticamente no Grafana local e no cluster (ConfigMaps com `grafana_dashboard: "1"`):

| Dashboard | Para quê |
|---|---|
| **Visão de negócio** | doações, arrecadação, voluntários, ONGs; cliques duplos neutralizados |
| **RED por serviço** | requisições/s por rota, taxa de erro 5xx, códigos HTTP, latência p50/p95/p99 — base dos SLIs da Fase 6 |
| **Fluxo assíncrono** | backlog e idade do outbox, publicação no SQS, consumo do worker, validação de ONG |

**Contadores e totais.** Um contador OTel só passa a existir no primeiro evento e já nasce
valendo 1, então o `increase()` perde esse primeiro valor (3 doações viravam 2; R$ 550 virava
R$ 540,60 por extrapolação). Por isso:

- os serviços exportam as séries de rótulos conhecidos valendo **0** no startup
  (`Metrics.PrimeAPI/PrimeWorker`, `volunteers_registered.add(0)`);
- os cards de total usam `window_total()` do gerador: `max − min` por série, mais o valor
  inteiro das séries nascidas na janela. É exato porque cada processo tem um `service.instance.id`
  próprio (nenhum contador zera dentro de uma série) e cobre rótulos dinâmicos, como a causa da ONG.

## No EKS (GitOps)

| Application (ArgoCD, projeto `platform`) | Chart | Values |
|---|---|---|
| `observability-kube-prometheus-stack` | prometheus-community/kube-prometheus-stack 96.14.0 | `gitops/observability/values/kube-prometheus-stack.yaml` |
| `observability-tempo` | grafana-community/tempo 3.2.2 (o `grafana/tempo` foi depreciado) | `.../tempo.yaml` |
| `observability-loki` | grafana/loki 7.8.0 (SingleBinary) | `.../loki.yaml` |
| `observability-otel-collector` | open-telemetry/opentelemetry-collector 0.185.0 | `.../otel-collector.yaml` |
| `observability-config` | — | dashboards + ExternalSecret da senha do Grafana |

- Prometheus recebe métricas por **OTLP nativo** (sem scrape nos pods: nenhuma NetworkPolicy extra).
- Senha do Grafana gerada pelo Terraform (`solidarytech-dev/grafana` no Secrets Manager) — nada de `prom-operator`.
- Dados em `emptyDir` (sem EBS CSI no dev efêmero): a telemetria vive durante a sessão.
- O dev passou a 3 nós (t3.medium) para comportar o stack.

## Validação

| Onde | O quê |
|---|---|
| CI `k8s.yml` | `helm template` dos 4 charts com os values reais (versões lidas das Applications) + kubeconform + **`otelcol validate`** da config do Collector |
| Local | trace com 19 spans em 3 serviços; métricas e logs correlacionados conferidos via API do Grafana |
| kind (`scripts/k8s-smoke.sh`) | trace no Tempo atravessando ≥ 3 serviços, métrica de negócio no Prometheus, logs de ≥ 2 serviços pelo `trace_id` no Loki |

Achados da validação: `opentelemetry-sdk` 1.46 moveu a API de logs (`opentelemetry.sdk.logs`,
`LoggingHandler` no pacote de instrumentação de logging) — só quebrava com coletor ligado, agora há
teste; `cursor_factory` por chamada escondia as queries do ngo-service do instrumentador; faltava
`service.instance.id` (workers/réplicas sobrescreviam séries); o `govulncheck` pegou uma CVE em
`golang.org/x/net` trazida pelas dependências do OTel.
