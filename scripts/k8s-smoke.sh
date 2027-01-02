#!/usr/bin/env bash
# Smoke test da plataforma rodando em Kubernetes (kind ou EKS).
#   --apply  aplica antes o overlay local (usado pelo kind-up.sh)
#   --eks    testa pelo ALB público (endereço lido do Ingress) e valida a observabilidade
#            no Grafana do cluster (port-forward + senha do Secret grafana-admin)
#
# Variáveis opcionais: SMOKE_URL (testa por essa URL em vez de port-forward no svc/web),
# LGTM_URL + GRAFANA_AUTH="usuário:senha" (checagens de observabilidade).
#
# Verifica: migração, rollouts, fluxo completo de doação pelo gateway (Server-Timing,
# outbox → fila → worker), voluntários (Query no GSI), telemetria e as NetworkPolicies.
set -euo pipefail

NS=solidarytech
PORT=18080
PIDS=()
cleanup() {
  local p
  for p in "${PIDS[@]}"; do kill "$p" 2>/dev/null || true; done
}
trap cleanup EXIT

pass() { echo "  [OK]   $1"; }
fail() { echo "  [FAIL] $1"; exit 1; }
step() { printf '\n▶ %s\n' "$1"; }
for bin in kubectl curl jq; do
  command -v "$bin" >/dev/null 2>&1 ||
    fail "falta '$bin' no PATH (jq no Windows: winget install jqlang.jq e reabra o terminal)"
done

# curl no Grafana, com usuário/senha quando houver (o do EKS não aceita anônimo)
gcurl() { curl -fs ${GRAFANA_AUTH:+-u "$GRAFANA_AUTH"} "$@"; }

if [ "${1:-}" = "--eks" ]; then
  HOST=$(kubectl -n "$NS" get ingress web -o jsonpath='{.status.loadBalancer.ingress[0].hostname}')
  [ -n "$HOST" ] || fail "Ingress web ainda sem endereço do ALB"
  SMOKE_URL="http://$HOST"
  GRAFANA_AUTH="$(kubectl -n observability get secret grafana-admin -o jsonpath='{.data.admin-user}' | base64 -d):$(
    kubectl -n observability get secret grafana-admin -o jsonpath='{.data.admin-password}' | base64 -d)"
  kubectl -n observability port-forward svc/grafana 13000:80 >/tmp/pf-grafana.log 2>&1 &
  PIDS+=($!)
  LGTM_URL="http://127.0.0.1:13000"
  for _ in $(seq 1 20); do gcurl "$LGTM_URL/api/health" >/dev/null 2>&1 && break; sleep 1; done
  echo "EKS: site em $SMOKE_URL · Grafana via port-forward"
fi

if [ "${1:-}" = "--apply" ]; then
  step "Aplicando k8s/overlays/local"
  # Jobs são imutáveis: recria a cada aplicação (no ArgoCD isso é o hook BeforeHookCreation)
  kubectl -n "$NS" delete job db-migrations dynamodb-init --ignore-not-found >/dev/null 2>&1 || true
  kubectl kustomize --load-restrictor LoadRestrictionsNone k8s/overlays/local | kubectl apply -f - >/dev/null
  pass "manifests aplicados"
fi

step "Migração e rollouts"
kubectl -n "$NS" wait --for=condition=complete job/db-migrations --timeout=300s >/dev/null &&
  pass "Job db-migrations concluído (ngo_db criado + schemas)" || fail "db-migrations não concluiu"
for d in ngo-service donation-service donation-worker volunteer-service web; do
  kubectl -n "$NS" rollout status "deploy/$d" --timeout=300s >/dev/null && pass "deploy/$d pronto" || fail "deploy/$d"
done

step "Fluxo pelo gateway (web → serviços)"
if [ -n "${SMOKE_URL:-}" ]; then
  G="${SMOKE_URL%/}"
else
  G="http://127.0.0.1:$PORT"
  kubectl -n "$NS" port-forward svc/web "$PORT:80" >/tmp/port-forward.log 2>&1 &
  PIDS+=($!)
fi
# o DNS de um ALB recém-criado leva alguns minutos para propagar
for _ in $(seq 1 60); do curl -fs "$G/healthz" >/dev/null 2>&1 && break; sleep 2; done
curl -fs "$G/healthz" >/dev/null && pass "web /healthz em $G" || fail "web inacessível em $G"

NGOS=$(curl -fsS "$G/api/ngo/ngos")
NGO_ID=$(jq -r '.[0].id' <<<"$NGOS")
[ "$(jq length <<<"$NGOS")" -ge 6 ] && pass "GET /api/ngo/ngos → seed com $(jq length <<<"$NGOS") ONGs" || fail "seed de ONGs ausente"

KEY="k8s-smoke-$(date +%s)"
HDRS=$(mktemp)
DON=$(curl -fsS -D "$HDRS" -X POST "$G/api/donation/donations" -H 'Content-Type: application/json' \
  -H "Idempotency-Key: $KEY" -d "{\"ngo_id\":$NGO_ID,\"amount\":42.5,\"donor_name\":\"Smoke K8s\"}")
DON_ID=$(jq -r .id <<<"$DON")
pass "POST /api/donation/donations → doação $DON_ID"
grep -qi 'server-timing:.*postgres;desc="tx-donation-outbox"' "$HDRS" &&
  pass "Server-Timing mostra a conversa (Redis → ngo-service → Postgres)" || fail "Server-Timing ausente"

for _ in $(seq 1 30); do
  EVT=$(curl -fsS "$G/api/donation/donations/$DON_ID/events")
  [ "$(jq -r .processed_at <<<"$EVT")" != "null" ] && break
  sleep 1
done
[ "$(jq -r .published_at <<<"$EVT")" != "null" ] && pass "outbox → fila: evento publicado" || fail "evento não publicado"
[ "$(jq -r .processed_at <<<"$EVT")" != "null" ] && pass "fila → worker: evento processado" || fail "worker não processou"

curl -fsS -X POST "$G/api/volunteer/volunteers" -H 'Content-Type: application/json' \
  -d "{\"name\":\"Voluntario K8s\",\"email\":\"k8s-$KEY@teste.org\",\"ngo_id\":$NGO_ID}" >/dev/null && pass "POST voluntário"
grep -q "k8s-$KEY" <<<"$(curl -fsS "$G/api/volunteer/volunteers/$NGO_ID")" && pass "GET voluntários (Query no GSI)" || fail "voluntário não listado"

if [ -n "${LGTM_URL:-}" ]; then
  step "Observabilidade (OpenTelemetry → Tempo/Prometheus/Loki)"
  TRACE_ID=$(grep -i '^x-trace-id:' "$HDRS" | awk '{print $2}' | tr -d '\r')
  [ -n "$TRACE_ID" ] && pass "X-Trace-Id devolvido pela API ($TRACE_ID)" || fail "resposta sem X-Trace-Id"
  # O ponto central: o MESMO trace atravessa a parte assíncrona (API → outbox → SQS → worker).
  # (o ngo-service só aparece quando a ONG não está no cache do Redis.)
  SERVICES=""
  for _ in $(seq 1 30); do
    TRACE=$(gcurl "$LGTM_URL/api/datasources/proxy/uid/tempo/api/traces/$TRACE_ID" -H 'Accept: application/json' || true)
    [ -n "$TRACE" ] || TRACE='{}'
    SERVICES=$(jq -r '[.batches[]?.resource.attributes[]? | select(.key=="service.name") | .value.stringValue] | unique | join(",")' <<<"$TRACE" 2>/dev/null) || SERVICES=""
    # espera os DOIS lados: API e worker exportam em lotes e chegam ao Tempo em momentos diferentes
    grep -q "donation-service" <<<"$SERVICES" && grep -q "donation-worker" <<<"$SERVICES" && break
    sleep 2
  done
  if grep -q "donation-service" <<<"$SERVICES" && grep -q "donation-worker" <<<"$SERVICES"; then
    pass "trace distribuído no Tempo atravessa o fluxo assíncrono: $SERVICES"
  else
    fail "trace incompleto no Tempo (serviços: ${SERVICES:-nenhum})"
  fi
  METRIC=$(gcurl -G "$LGTM_URL/api/datasources/proxy/uid/prometheus/api/v1/query" \
    --data-urlencode 'query=sum(donations_created_total)' | jq -r '.data.result[0].value[1] // "0"')
  [ "${METRIC%.*}" -ge 1 ] && pass "métrica de negócio no Prometheus (donations_created_total = $METRIC)" || fail "métricas ausentes"
  LOGS=$(gcurl -G "$LGTM_URL/api/datasources/proxy/uid/loki/loki/api/v1/query_range" \
    --data-urlencode "query={service_name=~\".+\"} | trace_id=\"$TRACE_ID\"" --data-urlencode "since=15m" |
    jq '[.data.result[].stream.service_name] | unique | length')
  [ "${LOGS:-0}" -ge 2 ] && pass "logs de $LOGS serviços correlacionados pelo trace_id no Loki" || fail "logs não correlacionados ($LOGS)"
fi

step "NetworkPolicies (default deny)"
# Permitido: web → ngo-service
kubectl -n "$NS" exec deploy/web -- wget -q -T 3 -O - \
  http://ngo-service.solidarytech.svc.cluster.local:8081/healthz >/dev/null &&
  pass "web → ngo-service liberado" || fail "web deveria alcançar ngo-service"
# Bloqueado: um pod qualquer → ngo-service (mesma imagem do web: local no kind, GHCR no EKS)
IMG=$(kubectl -n "$NS" get deploy web -o jsonpath='{.spec.template.spec.containers[0].image}')
OVERRIDES='{"spec":{"securityContext":{"runAsNonRoot":true,"runAsUser":101,"seccompProfile":{"type":"RuntimeDefault"}},
  "containers":[{"name":"np-test","image":"'"$IMG"'","command":["wget","-q","-T","3","-O","-",
  "http://ngo-service.solidarytech.svc.cluster.local:8081/healthz"],
  "securityContext":{"allowPrivilegeEscalation":false,"capabilities":{"drop":["ALL"]}}}]}}'
# Só conta como bloqueio o timeout da conexão: qualquer outra falha do pod (imagem, PSA,
# argumento errado) daria um falso "bloqueado".
if NP_OUT=$(kubectl -n "$NS" run "np-test-$RANDOM" --image="$IMG" --restart=Never --rm -i --quiet \
  --overrides="$OVERRIDES" 2>&1); then
  fail "pod sem permissão alcançou ngo-service (NetworkPolicy não aplicada pelo CNI?)"
elif grep -qi "timed out" <<<"$NP_OUT"; then
  pass "pod sem permissão → ngo-service bloqueado (timeout)"
else
  fail "teste de bloqueio inconclusivo: ${NP_OUT:0:200}"
fi

echo
echo "Smoke test K8s concluído com sucesso."
