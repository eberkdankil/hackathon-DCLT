#!/usr/bin/env bash
# Sobe o ambiente dev da SolidaryTech na AWS (pensado para o AWS Academy Learner Lab).
#
#   1. valida as credenciais da sessão
#   2. cria (uma vez por conta) o bucket S3 do state do Terraform
#   3. terraform apply — com a API do Kubernetes liberada só para o seu IP
#   4. configura o kubectl e mostra os nós
#
# Uso: bash scripts/aws-up.sh [--yes]      (--yes pula a confirmação do apply)
# Pré-requisitos: terraform >= 1.11, aws cli v2, kubectl, curl.
# Lembrete: ambiente é EFÊMERO. Ao terminar, rode scripts/aws-down.sh.
set -euo pipefail

cd "$(dirname "$0")/.."
ENV_DIR=infra/terraform/envs/dev
REGION=${AWS_REGION:-us-east-1}
AUTO_APPROVE=""
[ "${1:-}" = "--yes" ] && AUTO_APPROVE="-auto-approve"

# shellcheck source=scripts/lib.sh
source scripts/lib.sh
tf() { tf_in "$ENV_DIR" "$@"; }

for bin in aws kubectl curl; do
  command -v "$bin" >/dev/null 2>&1 || die "'$bin' não encontrado no PATH."
done
setup_ca_bundle

START=$(date +%s)

log "Credenciais AWS"
ACCOUNT=$(aws sts get-caller-identity --query Account --output text 2>/dev/null) ||
  die "Credenciais inválidas ou expiradas. No Learner Lab: Start Lab → AWS Details → AWS CLI → cole em ~/.aws/credentials."
echo "conta $ACCOUNT · $(aws sts get-caller-identity --query Arn --output text)"

BUCKET="solidarytech-tfstate-${ACCOUNT}"
log "State do Terraform: s3://$BUCKET"
if aws s3api head-bucket --bucket "$BUCKET" >/dev/null 2>&1; then
  echo "bucket já existe"
else
  if [ "$REGION" = "us-east-1" ]; then
    aws s3api create-bucket --bucket "$BUCKET" --region "$REGION" >/dev/null
  else
    aws s3api create-bucket --bucket "$BUCKET" --region "$REGION" \
      --create-bucket-configuration "LocationConstraint=$REGION" >/dev/null
  fi
  aws s3api put-bucket-versioning --bucket "$BUCKET" --versioning-configuration Status=Enabled
  aws s3api put-public-access-block --bucket "$BUCKET" --public-access-block-configuration \
    BlockPublicAcls=true,IgnorePublicAcls=true,BlockPublicPolicy=true,RestrictPublicBuckets=true
  aws s3api put-bucket-encryption --bucket "$BUCKET" --server-side-encryption-configuration \
    '{"Rules":[{"ApplyServerSideEncryptionByDefault":{"SSEAlgorithm":"AES256"}}]}'
  echo "bucket criado (versionado, criptografado, sem acesso público)"
fi

log "Seu IP público (único autorizado na API do Kubernetes)"
MY_IP=$(curl -fsS https://checkip.amazonaws.com | tr -d '[:space:]') || die "Não consegui descobrir seu IP público."
echo "$MY_IP"

log "terraform init"
tf init -input=false -reconfigure \
  -backend-config="bucket=$BUCKET" \
  -backend-config="region=$REGION" >/dev/null
echo "ok"

log "terraform apply (EKS leva ~15 min)"
tf apply -input=false $AUTO_APPROVE \
  -var "region=$REGION" \
  -var "eks_public_access_cidrs=[\"${MY_IP}/32\"]"

CLUSTER=$(tf output -raw cluster_name)
log "kubectl → $CLUSTER"
setup_kubeconfig "$CLUSTER" "$REGION"
if check_kube_api; then
  kubectl get nodes -o wide
  kubectl get pods -A
else
  # A infra está no ar mesmo sem kubectl local: mostra o estado pelas APIs da AWS.
  aws eks describe-nodegroup --region "$REGION" --cluster-name "$CLUSTER" --nodegroup-name apps \
    --query 'nodegroup.{status:status,nos:scalingConfig.desiredSize,tipos:instanceTypes}' --output table
fi

ELAPSED=$(($(date +%s) - START))
log "Ambiente no ar em $((ELAPSED / 60))min$((ELAPSED % 60))s"
echo "Custo aproximado: ~US\$ 0,35/h. Não esqueça: bash scripts/aws-down.sh"
