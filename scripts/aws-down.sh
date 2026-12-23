#!/usr/bin/env bash
# Destrói o ambiente dev da SolidaryTech na AWS.
#
#   1. remove o que o Kubernetes criou FORA do Terraform (load balancers do Ingress/Services):
#      se ficarem, eles seguram ENIs na VPC, o destroy trava e continuam cobrando
#   2. terraform destroy
#   3. procura sobras que cobram (load balancers, NAT, Elastic IPs)
#
# Uso: bash scripts/aws-down.sh [--yes]
# O bucket de state é mantido (custa centavos e guarda o histórico).
set -euo pipefail

cd "$(dirname "$0")/.."
ENV_DIR=infra/terraform/envs/dev
REGION=${AWS_REGION:-us-east-1}
AUTO_APPROVE=""
[ "${1:-}" = "--yes" ] && AUTO_APPROVE="-auto-approve"

# shellcheck source=scripts/lib.sh
source scripts/lib.sh
tf() { tf_in "$ENV_DIR" "$@"; }

for bin in aws kubectl; do
  command -v "$bin" >/dev/null 2>&1 || die "'$bin' não encontrado no PATH."
done
setup_ca_bundle

START=$(date +%s)

ACCOUNT=$(aws sts get-caller-identity --query Account --output text 2>/dev/null) ||
  die "Credenciais inválidas ou expiradas: renove a sessão do Learner Lab."
BUCKET="solidarytech-tfstate-${ACCOUNT}"

tf init -input=false -reconfigure -backend-config="bucket=$BUCKET" -backend-config="region=$REGION" >/dev/null

CLUSTER=$(tf output -raw cluster_name 2>/dev/null || true)

if [ -n "$CLUSTER" ] && aws eks describe-cluster --region "$REGION" --name "$CLUSTER" >/dev/null 2>&1; then
  log "Removendo load balancers criados pelo Kubernetes ($CLUSTER)"
  setup_kubeconfig "$CLUSTER" "$REGION"
  if check_kube_api; then
    # Fase 4: o ArgoCD recriaria os recursos — apagar as Applications primeiro.
    kubectl delete applications.argoproj.io --all -n argocd --wait=true --timeout=300s 2>/dev/null || true
    kubectl delete ingress --all --all-namespaces --wait=true --timeout=300s || true
    LB_SVCS=$(kubectl get svc --all-namespaces \
      -o jsonpath='{range .items[?(@.spec.type=="LoadBalancer")]}{.metadata.namespace}{" "}{.metadata.name}{"\n"}{end}' || true)
    while read -r ns name; do
      [ -n "$name" ] && kubectl delete svc -n "$ns" "$name" --wait=true --timeout=300s || true
    done <<<"$LB_SVCS"
    echo "aguardando o controller liberar ALBs/ENIs..."
    sleep 45
  else
    # Sem acesso à API não dá para limpar pelo Kubernetes. Se houver load balancers do
    # cluster, o destroy da VPC pode travar — a checagem de sobras no final aponta quais são.
    warn "Pulando a limpeza via Kubernetes; seguindo para o destroy."
  fi
else
  echo "cluster não encontrado: seguindo direto para o destroy"
fi

log "terraform destroy"
tf destroy -input=false $AUTO_APPROVE -var "region=$REGION"

log "Procurando sobras que cobram"
LEFT=0
if [ -n "$CLUSTER" ]; then
  LBS=$(aws resourcegroupstaggingapi get-resources --region "$REGION" \
    --tag-filters "Key=elbv2.k8s.aws/cluster,Values=$CLUSTER" \
    --query 'ResourceTagMappingList[].ResourceARN' --output text)
  [ -n "$LBS" ] && { warn "Load balancers do cluster ainda existem:"; echo "$LBS"; LEFT=1; }
fi
NATS=$(aws ec2 describe-nat-gateways --region "$REGION" \
  --filter "Name=tag:Project,Values=solidarytech" "Name=state,Values=available,pending" \
  --query 'NatGateways[].NatGatewayId' --output text)
[ -n "$NATS" ] && { warn "NAT Gateways ainda ativos: $NATS"; LEFT=1; }
EIPS=$(aws ec2 describe-addresses --region "$REGION" \
  --filters "Name=tag:Project,Values=solidarytech" --query 'Addresses[].AllocationId' --output text)
[ -n "$EIPS" ] && { warn "Elastic IPs ainda alocados: $EIPS"; LEFT=1; }

ELAPSED=$(($(date +%s) - START))
if [ "$LEFT" -eq 0 ]; then
  log "Ambiente destruído em $((ELAPSED / 60))min$((ELAPSED % 60))s — nada sobrando cobrando."
else
  die "Destroy concluído, mas há sobras acima: remova pelo console antes de encerrar a sessão."
fi
