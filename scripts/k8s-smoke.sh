#!/usr/bin/env bash
# Smoke test da plataforma rodando em Kubernetes (kind ou EKS).
#   --apply  aplica antes o overlay local (usado pelo kind-up.sh)
#
# Verifica: migração, rollouts, fluxo completo de doação pelo gateway (Server-Timing,
# outbox → fila → worker), voluntários (Query no GSI) e as NetworkPolicies (default deny).
set -euo pipefail

NS=solidarytech
PORT=18080
G="http://127.0.0.1:$PORT"

pass() { echo "  [OK]   $1"; }
fail() { echo "  [FAIL] $1"; exit 1; }
step() { printf '\n▶ %s\n' "$1"; }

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
kubectl -n "$NS" port-forward svc/web "$PORT:80" >/tmp/port-forward.log 2>&1 &
PF=$!
trap 'kill $PF 2>/dev/null || true' EXIT
for _ in $(seq 1 20); do curl -fs "$G/healthz" >/dev/null 2>&1 && break; sleep 1; done
curl -fs "$G/healthz" >/dev/null && pass "web /healthz" || fail "web inacessível"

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
    TRACE=$(curl -fs "$LGTM_URL/api/datasources/proxy/uid/tempo/api/traces/$TRACE_ID" -H 'Accept: application/json' || true)
    [ -n "$TRACE" ] || TRACE='{}'
    SERVICES=$(jq -r '[.batches[]?.resource.attributes[]? | select(.key=="service.name") | .value.stringValue] | unique | join(",")' <<<"$TRACE" 2>/dev/null) || SERVICES=""
    grep -q "donation-worker" <<<"$SERVICES" && break
    sleep 2
  done
  if grep -q "donation-service" <<<"$SERVICES" && grep -q "donation-worker" <<<"$SERVICES"; then
    pass "trace distribuído no Tempo atravessa o fluxo assíncrono: $SERVICES"
  else
    fail "trace incompleto no Tempo (serviços: ${SERVICES:-nenhum})"
  fi
  METRIC=$(curl -fs -G "$LGTM_URL/api/datasources/proxy/uid/prometheus/api/v1/query" \
    --data-urlencode 'query=sum(donations_created_total)' | jq -r '.data.result[0].value[1] // "0"')
  [ "${METRIC%.*}" -ge 1 ] && pass "métrica de negócio no Prometheus (donations_created_total = $METRIC)" || fail "métricas ausentes"
  LOGS=$(curl -fs -G "$LGTM_URL/api/datasources/proxy/uid/loki/loki/api/v1/query_range" \
    --data-urlencode "query={service_name=~\".+\"} | trace_id=\"$TRACE_ID\"" --data-urlencode "since=15m" |
    jq '[.data.result[].stream.service_name] | unique | length')
  [ "${LOGS:-0}" -ge 2 ] && pass "logs de $LOGS serviços correlacionados pelo trace_id no Loki" || fail "logs não correlacionados ($LOGS)"
fi

step "NetworkPolicies (default deny)"
# Permitido: web → ngo-service
kubectl -n "$NS" exec deploy/web -- wget -q -T 3 -O /dev/null \
  http://ngo-service.solidarytech.svc.cluster.local:8081/healthz &&
  pass "web → ngo-service liberado" || fail "web deveria alcançar ngo-service"
# Bloqueado: um pod qualquer → ngo-service
OVERRIDES='{"spec":{"securityContext":{"runAsNonRoot":true,"runAsUser":101,"seccompProfile":{"type":"RuntimeDefault"}},
  "containers":[{"name":"np-test","image":"solidarytech-web:local","command":["wget","-q","-T","3","-O","/dev/null",
  "http://ngo-service.solidarytech.svc.cluster.local:8081/healthz"],
  "securityContext":{"allowPrivilegeEscalation":false,"capabilities":{"drop":["ALL"]}}}]}}'
if kubectl -n "$NS" run "np-test-$RANDOM" --image=solidarytech-web:local --restart=Never --rm -i --quiet \
  --overrides="$OVERRIDES" >/dev/null 2>&1; then
  fail "pod sem permissão alcançou ngo-service (NetworkPolicy não aplicada pelo CNI?)"
else
  pass "pod sem permissão → ngo-service bloqueado"
fi

echo
echo "Smoke test K8s concluído com sucesso."
