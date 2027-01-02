#!/usr/bin/env bash
# Funções compartilhadas pelos scripts de operação (aws-up.sh, aws-down.sh).

log() { printf '\n\033[1;33m▶ %s\033[0m\n' "$*"; }
warn() { printf '\033[1;31m⚠ %s\033[0m\n' "$*"; }
die() { printf '\033[1;31m✖ %s\033[0m\n' "$*" >&2; exit 1; }

# Antivírus/proxy que intercepta TLS (ex.: Norton): o AWS CLI usa o próprio bundle de CAs
# e rejeita o certificado. Se existir local/certs/extra-ca.pem, monta um bundle com as CAs
# públicas + a CA extra e exporta AWS_CA_BUNDLE. (Terraform e kubectl usam o repositório
# de certificados do sistema e não precisam disso.)
setup_ca_bundle() {
  # Fora do repositório e em caminho só ASCII: o aws.exe (Python embutido, Windows) quebra ao
  # ler kubeconfig com acentos (ex.: "Área de Trabalho") e o caminho vai para o kubeconfig.
  local extra="local/certs/extra-ca.pem" dir="$HOME/.solidarytech" base=""
  local bundle="$dir/aws-ca-bundle.pem"
  [ -n "${AWS_CA_BUNDLE:-}" ] && return 0
  grep -q "BEGIN CERTIFICATE" "$extra" 2>/dev/null || return 0
  for f in /mingw64/etc/ssl/certs/ca-bundle.crt /usr/ssl/certs/ca-bundle.crt \
    /etc/ssl/certs/ca-certificates.crt /etc/ssl/cert.pem; do
    [ -f "$f" ] && { base="$f"; break; }
  done
  [ -n "$base" ] || { warn "CA extra encontrada, mas nenhum bundle base do sistema: AWS_CA_BUNDLE não configurado"; return 0; }
  mkdir -p "$dir"
  cat "$base" "$extra" >"$bundle"
  if command -v cygpath >/dev/null 2>&1; then
    AWS_CA_BUNDLE=$(cygpath -w "$bundle") # aws.exe no Windows precisa de caminho Windows
  else
    AWS_CA_BUNDLE="$bundle"
  fi
  export AWS_CA_BUNDLE
  echo "AWS_CA_BUNDLE configurado com a CA de $extra"
}

# kubeconfig para o EKS. Se o AWS CLI precisa de AWS_CA_BUNDLE, o plugin de token
# (aws eks get-token) recebe a variável pelo próprio kubeconfig: kubectl funciona em
# qualquer terminal.
#
# Importante: a CA da API do EKS é privada do cluster. Antivírus que inspecionam TLS
# (ex.: Norton) reassinam esse certificado com uma raiz "Untrusted" — de propósito, para
# a conexão falhar. Não confiamos nessa raiz (aceitaria qualquer MITM). A solução é excluir
# *.eks.amazonaws.com da inspeção SSL do antivírus.
setup_kubeconfig() {
  local cluster="$1" region="$2" arn
  arn=$(aws eks describe-cluster --region "$region" --name "$cluster" --query cluster.arn --output text | tr -d '\r')
  # Ajusta o env do usuário ANTES do update-kubeconfig: versões antigas deste script
  # gravavam um caminho com acento que o aws.exe não consegue ler.
  if [ -n "${AWS_CA_BUNDLE:-}" ] && kubectl config get-users 2>/dev/null | grep -qx "$arn"; then
    kubectl config set-credentials "$arn" --exec-env="AWS_CA_BUNDLE=$AWS_CA_BUNDLE" >/dev/null
  fi
  aws eks update-kubeconfig --region "$region" --name "$cluster" --alias "$cluster" >/dev/null
  if [ -n "${AWS_CA_BUNDLE:-}" ]; then
    kubectl config set-credentials "$arn" --exec-env="AWS_CA_BUNDLE=$AWS_CA_BUNDLE" >/dev/null
  fi
}

# Testa o acesso à API do Kubernetes e explica a causa mais comum de falha.
check_kube_api() {
  local err
  # Uma leitura comum da API (autenticação + RBAC), e não /readyz: no EKS esse endpoint pode
  # responder NotFound mesmo com o cluster saudável e o kubectl funcionando.
  if err=$(kubectl get namespace default -o name --request-timeout=20s 2>&1); then
    return 0
  fi
  if grep -q "x509" <<<"$err"; then
    warn "kubectl não validou o certificado da API do EKS: há inspeção TLS (antivírus/proxy) no caminho."
    echo "   Exclua *.eks.amazonaws.com da verificação SSL/TLS do antivírus (no Norton: Configurações →"
    echo "   Firewall/Proteção na Web → exclusões de verificação SSL) e rode: kubectl get nodes"
  else
    warn "kubectl não alcançou a API do EKS: $err"
  fi
  return 1
}

# Terraform nativo ou em container.
#   TF_RUNNER=native  -> terraform instalado na máquina
#   TF_RUNNER=docker  -> hashicorp/terraform em container
#   (padrão: docker se houver CA extra; antivírus que intercepta TLS quebra até o gRPC local
#    entre o Terraform e os providers no Windows)
TF_VERSION_IMAGE="hashicorp/terraform:1.17.3"

tf_runner() {
  if [ -n "${TF_RUNNER:-}" ]; then
    echo "$TF_RUNNER"
  elif grep -q "BEGIN CERTIFICATE" local/certs/extra-ca.pem 2>/dev/null; then
    echo docker
  else
    echo native
  fi
}

# tf_in <diretório-do-env> <args...>
tf_in() {
  local dir="$1"
  shift
  if [ "$(tf_runner)" = native ]; then
    terraform -chdir="$dir" "$@"
    return
  fi
  command -v docker >/dev/null 2>&1 || die "TF_RUNNER=docker exige Docker instalado."
  docker info >/dev/null 2>&1 || die "Docker não está rodando: abra o Docker Desktop, espere ficar 'running' e rode de novo."
  local repo aws_dir tty=()
  repo=$(pwd)
  aws_dir="$HOME/.aws"
  if command -v cygpath >/dev/null 2>&1; then
    repo=$(cygpath -m "$repo")
    aws_dir=$(cygpath -m "$aws_dir")
  fi
  [ -t 0 ] && [ -t 1 ] && tty=(-it)
  MSYS_NO_PATHCONV=1 docker run --rm "${tty[@]}" \
    -v "$repo:/repo" -v "$aws_dir:/root/.aws:ro" -v tfplugins:/root/.terraform.d/plugin-cache \
    -e TF_PLUGIN_CACHE_DIR=/root/.terraform.d/plugin-cache \
    -e TF_DATA_DIR=.terraform-linux \
    -e TF_IN_AUTOMATION=1 \
    -e AWS_PROFILE -e AWS_REGION -e AWS_ACCESS_KEY_ID -e AWS_SECRET_ACCESS_KEY -e AWS_SESSION_TOKEN \
    -w "/repo/$dir" --entrypoint sh "$TF_VERSION_IMAGE" -c '
      if [ -f /repo/local/certs/extra-ca.pem ]; then
        cat /etc/ssl/certs/ca-certificates.crt /repo/local/certs/extra-ca.pem > /tmp/ca.pem
        export SSL_CERT_FILE=/tmp/ca.pem
      fi
      exec terraform "$@"' terraform "$@"
}
