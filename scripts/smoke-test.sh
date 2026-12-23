#!/usr/bin/env bash
# Smoke test ponta a ponta do ambiente local (docker compose).
# Uso: bash scripts/smoke-test.sh
# Obs.: mantenha os payloads em ASCII — no Git Bash do Windows, acentos em argumentos
# do curl não chegam como UTF-8.
set -euo pipefail

NGO=${NGO_URL:-http://localhost:8081}
DON=${DONATION_URL:-http://localhost:8082}
VOL=${VOLUNTEER_URL:-http://localhost:8083}
SQS=${SQS_URL:-http://localhost:9324}
QUEUE_PATH=/000000000000/solidary-donations

pass() { echo "  [OK]   $1"; }
fail() { echo "  [FAIL] $1"; exit 1; }

# status HTTP de uma requisição: http_status METODO URL [corpo] [headers...]
http_status() {
  local method=$1 url=$2 body=${3:-}
  shift 3 || shift $#
  local args=(-s -o /dev/null -w '%{http_code}' -X "$method" "$url" -H 'Content-Type: application/json')
  for h in "$@"; do args+=(-H "$h"); done
  [ -n "$body" ] && args+=(-d "$body")
  curl "${args[@]}"
}

# contains URL PADRÃO — baixa o corpo inteiro antes do grep: com pipefail, `curl | grep -q`
# pode falhar ao acaso (o grep sai cedo e o curl recebe SIGPIPE).
contains() {
  local body
  body=$(curl -fsS "$1") || return 1
  grep -q -- "$2" <<<"$body"
}

worker_logs_contain() {
  local logs
  logs=$(docker compose logs donation-worker 2>/dev/null)
  grep -q -- "$1" <<<"$logs"
}

json_field() { python -c "import sys,json; print(json.load(sys.stdin)$1)"; }

wait_for() {
  local url=$1
  for _ in $(seq 1 30); do
    curl -fsS "$url" >/dev/null 2>&1 && return 0
    sleep 2
  done
  fail "timeout aguardando $url"
}

queue_count() { # queue_count <path-da-fila>
  curl -fsS "$SQS$1?Action=GetQueueAttributes&AttributeName.1=ApproximateNumberOfMessages" \
    | tr -d ' \r\n' \
    | sed -n 's/.*<Name>ApproximateNumberOfMessages<\/Name><Value>\([0-9]*\)<\/Value>.*/\1/p'
}

RUN=$(date +%s)

echo "1) Health e readiness"
for svc in "$NGO" "$DON" "$VOL"; do
  wait_for "$svc/readyz"
  pass "$svc/readyz"
done

echo "2) NGO service"
EMAIL="smoke-$RUN@teste.org"
NGO_ID=$(curl -fsS -X POST "$NGO/ngos" -H 'Content-Type: application/json' \
  -d "{\"name\":\"ONG Smoke\",\"email\":\"$EMAIL\",\"cause\":\"Teste\",\"city\":\"Osasco\"}" \
  | json_field '["id"]') || fail "POST /ngos"
pass "POST /ngos -> id $NGO_ID"
contains "$NGO/ngos" "$EMAIL" && pass "GET /ngos contém a ONG criada" || fail "GET /ngos"
contains "$NGO/ngos/$NGO_ID" "$EMAIL" && pass "GET /ngos/$NGO_ID" || fail "GET /ngos/$NGO_ID"
[ "$(http_status GET "$NGO/ngos/999999999")" = 404 ] && pass "GET ONG inexistente -> 404" || fail "ONG inexistente"
[ "$(http_status POST "$NGO/ngos" "{\"name\":\"x\",\"email\":\"$EMAIL\",\"cause\":\"x\",\"city\":\"x\"}")" = 409 ] \
  && pass "e-mail duplicado -> 409" || fail "duplicidade de e-mail"
[ "$(http_status POST "$NGO/ngos" '{"name":""}')" = 422 ] && pass "payload inválido -> 422" || fail "validação ngo"

echo "3) Donation service"
DON_ID=$(curl -fsS -X POST "$DON/donations" -H 'Content-Type: application/json' \
  -d "{\"ngo_id\":$NGO_ID,\"amount\":50.25,\"donor_name\":\"Smoke Tester\"}" \
  | json_field '["id"]') || fail "POST /donations"
pass "POST /donations -> id $DON_ID"
contains "$DON/donations/$DON_ID" '"amount":50.25' && pass "GET /donations/$DON_ID (amount exato)" || fail "GET /donations/{id}"
contains "$DON/donations?limit=5" "\"id\":$DON_ID" && pass "GET /donations?limit=5" || fail "GET /donations"
[ "$(http_status POST "$DON/donations" "{\"ngo_id\":$NGO_ID,\"amount\":-1,\"donor_name\":\"X\"}")" = 422 ] \
  && pass "valor negativo -> 422" || fail "validação de amount"
[ "$(http_status POST "$DON/donations" '{"ngo_id":999999999,"amount":10,"donor_name":"X"}')" = 422 ] \
  && pass "ONG inexistente -> 422" || fail "validação de ngo_id"

echo "4) Idempotência"
KEY="smoke-$RUN"
BODY="{\"ngo_id\":$NGO_ID,\"amount\":10,\"donor_name\":\"Idem\"}"
ID1=$(curl -fsS -X POST "$DON/donations" -H 'Content-Type: application/json' -H "Idempotency-Key: $KEY" -d "$BODY" | json_field '["id"]')
HDRS=$(curl -fsS -D - -o /tmp/smoke-idem.json -X POST "$DON/donations" -H 'Content-Type: application/json' -H "Idempotency-Key: $KEY" -d "$BODY")
ID2=$(json_field '["id"]' < /tmp/smoke-idem.json)
[ "$ID1" = "$ID2" ] && pass "mesma Idempotency-Key -> mesma doação ($ID1)" || fail "duplicou: $ID1 != $ID2"
grep -qi '^idempotent-replayed: true' <<<"$HDRS" && pass "header Idempotent-Replayed" || fail "sem Idempotent-Replayed"
[ "$(http_status POST "$DON/donations" "{\"ngo_id\":$NGO_ID,\"amount\":99,\"donor_name\":\"Idem\"}" "Idempotency-Key: $KEY")" = 422 ] \
  && pass "mesma chave com outro payload -> 422" || fail "reuso de chave com payload diferente"

echo "5) Outbox -> SQS -> worker"
for _ in $(seq 1 15); do
  worker_logs_contain "\"donation_id\":${DON_ID}[,}]" && break
  sleep 1
done
worker_logs_contain "\"donation_id\":${DON_ID}[,}]" \
  && pass "worker processou o evento da doação $DON_ID" || fail "evento da doação $DON_ID não processado"

echo "6) DLQ (mensagem inválida)"
DLQ_BEFORE=$(queue_count "$QUEUE_PATH-dlq")
curl -fsS "$SQS$QUEUE_PATH?Action=SendMessage&MessageBody=mensagem-invalida-$RUN" >/dev/null
for _ in $(seq 1 60); do
  [ "$(queue_count "$QUEUE_PATH-dlq")" -gt "${DLQ_BEFORE:-0}" ] && break
  sleep 1
done
[ "$(queue_count "$QUEUE_PATH-dlq")" -gt "${DLQ_BEFORE:-0}" ] \
  && pass "mensagem inválida foi para a DLQ após as retentativas" || fail "mensagem não chegou à DLQ"

echo "7) Volunteer service"
curl -fsS -X POST "$VOL/volunteers" -H 'Content-Type: application/json' \
  -d "{\"name\":\"Voluntario Smoke\",\"email\":\"vol-$EMAIL\",\"ngo_id\":$NGO_ID}" >/dev/null || fail "POST /volunteers"
pass "POST /volunteers"
contains "$VOL/volunteers/$NGO_ID" "vol-$EMAIL" && pass "GET /volunteers/$NGO_ID (Query no GSI)" || fail "GET /volunteers"
[ "$(http_status POST "$VOL/volunteers" '{"name":"X","email":"x","ngo_id":"abc"}')" = 422 ] \
  && pass "payload inválido -> 422" || fail "validação volunteer"

echo "Smoke test concluído com sucesso."
