#!/usr/bin/env bash
# Sobe o ambiente local em Kubernetes (kind) com o overlay k8s/overlays/local e roda o
# smoke test dentro do cluster. Valida os manifests de ponta a ponta sem AWS e sem custo.
#
# Uso: bash scripts/kind-up.sh        (destrói com: bash scripts/kind-down.sh)
# Pré-requisitos: Docker. O kind é baixado (com verificação de checksum) se não existir.
#
# kubectl roda em container na rede "kind": funciona mesmo com antivírus que intercepta TLS
# no host (a conversa com a API do cluster fica dentro do Docker).
set -euo pipefail
cd "$(dirname "$0")/.."
# shellcheck source=scripts/lib.sh
source scripts/lib.sh

CLUSTER=solidarytech
KIND_VERSION=v0.33.0
KUBECTL_IMAGE=alpine/k8s:1.37.4
BIN_DIR="$HOME/.solidarytech/bin"
APP_IMAGES=(solidarytech-ngo-service solidarytech-donation-service solidarytech-volunteer-service solidarytech-web)
DEP_IMAGES=(postgres:17-alpine redis:7.4-alpine softwaremill/elasticmq-native:1.7.1 amazon/dynamodb-local:3.3.2 amazon/aws-cli:2.42.1)

command -v docker >/dev/null 2>&1 || die "Docker não encontrado."
docker info >/dev/null 2>&1 || die "Docker não está em execução."

# ---------------------------------------------------------------- kind
KIND=$(command -v kind 2>/dev/null || true)
if [ -z "$KIND" ]; then
  case "$(uname -s)" in
    MINGW* | MSYS* | CYGWIN*) asset=kind-windows-amd64; KIND="$BIN_DIR/kind.exe" ;;
    Darwin) asset=kind-darwin-$( [ "$(uname -m)" = arm64 ] && echo arm64 || echo amd64); KIND="$BIN_DIR/kind" ;;
    *) asset=kind-linux-amd64; KIND="$BIN_DIR/kind" ;;
  esac
  if [ ! -x "$KIND" ]; then
    log "Baixando kind $KIND_VERSION"
    mkdir -p "$BIN_DIR"
    base="https://github.com/kubernetes-sigs/kind/releases/download/$KIND_VERSION/$asset"
    curl -fsSL "$base" -o "$KIND.tmp"
    expected=$(curl -fsSL "$base.sha256sum" | awk '{print $1}')
    actual=$(sha256sum "$KIND.tmp" | awk '{print $1}')
    [ "$expected" = "$actual" ] || { rm -f "$KIND.tmp"; die "checksum do kind não confere"; }
    mv "$KIND.tmp" "$KIND" && chmod +x "$KIND"
  fi
fi

# ---------------------------------------------------------------- cluster
if grep -qx "$CLUSTER" <<<"$("$KIND" get clusters 2>/dev/null)"; then
  log "Cluster kind '$CLUSTER' já existe"
else
  log "Criando cluster kind '$CLUSTER'"
  "$KIND" create cluster --name "$CLUSTER" --wait 120s
fi

repo=$(pwd)
if command -v cygpath >/dev/null 2>&1; then repo=$(cygpath -m "$repo"); fi

# ---------------------------------------------------------------- observabilidade
# Fora do cluster (container na rede "kind"), como o otel-lgtm do docker-compose.
# Os pods resolvem "solidarytech-lgtm" via DNS do Docker. Grafana: http://localhost:3001
LGTM=solidarytech-lgtm
if ! grep -qx "$LGTM" <<<"$(docker ps --format '{{.Names}}')"; then
  log "Observabilidade local ($LGTM na rede kind)"
  docker rm -f "$LGTM" >/dev/null 2>&1 || true
  MSYS_NO_PATHCONV=1 docker run -d --name "$LGTM" --network kind -p 3001:3000 \
    -v "$repo/observability/local/grafana-dashboards.yaml:/otel-lgtm/grafana/conf/provisioning/dashboards/solidarytech.yaml:ro" \
    -v "$repo/observability/dashboards:/var/lib/solidarytech-dashboards:ro" \
    grafana/otel-lgtm:0.44.0 >/dev/null
fi

# ---------------------------------------------------------------- imagens
log "Imagens da aplicação (build do docker compose → tag :local)"
docker compose build >/dev/null
for img in "${APP_IMAGES[@]}"; do docker tag "$img:latest" "$img:local"; done

log "Carregando imagens no kind (o nó não baixa da internet)"
for img in "${DEP_IMAGES[@]}"; do docker image inspect "$img" >/dev/null 2>&1 || docker pull -q "$img"; done
# Não usamos "kind load docker-image": com o image store containerd do Docker Desktop, imagens
# multi-arquitetura falham ("content digest not found") porque só as camadas amd64 existem
# localmente. Exportamos uma plataforma só, direto para o containerd do nó.
NODE="$CLUSTER-control-plane"
for img in "${APP_IMAGES[@]/%/:local}" "${DEP_IMAGES[@]}"; do
  docker save --platform linux/amd64 "$img" |
    docker exec -i "$NODE" ctr --namespace=k8s.io images import --platform linux/amd64 --snapshotter=overlayfs - >/dev/null
  echo "  $img"
done

# ---------------------------------------------------------------- deploy + smoke
KCFG="$HOME/.solidarytech/kind-$CLUSTER.kubeconfig"
"$KIND" get kubeconfig --internal --name "$CLUSTER" >"$KCFG"

kcfg_mount="$KCFG"
if command -v cygpath >/dev/null 2>&1; then kcfg_mount=$(cygpath -m "$KCFG"); fi

log "Aplicando k8s/overlays/local e rodando o smoke test no cluster"
MSYS_NO_PATHCONV=1 docker run --rm --network kind \
  -v "$repo:/repo:ro" -v "$kcfg_mount:/kubeconfig:ro" -e KUBECONFIG=/kubeconfig -e LGTM_URL="http://$LGTM:3000" \
  -w /repo "$KUBECTL_IMAGE" bash scripts/k8s-smoke.sh --apply

echo
echo "Grafana (traces, métricas, logs e dashboards do cluster kind): http://localhost:3001"
echo "Para usar kubectl neste cluster sem depender do TLS do host:"
echo "  docker run --rm -it --network kind -v \"$kcfg_mount:/kubeconfig:ro\" -e KUBECONFIG=/kubeconfig $KUBECTL_IMAGE kubectl -n solidarytech get pods"
