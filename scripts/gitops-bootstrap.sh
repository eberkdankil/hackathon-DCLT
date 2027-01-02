#!/usr/bin/env bash
# Instala o ArgoCD no cluster atual e aplica o app-of-apps. Depois disso, tudo vem do git.
#
#   1. ArgoCD (manifest oficial, versão fixa)
#   2. argocd-cm: kustomize sem load restrictor + saúde de Applications filhas (sync-waves)
#   3. AppProject + Application "root" → plataforma (LB Controller, External Secrets) → aplicação
#   4. espera a aplicação ficar Healthy e mostra a URL pública (ALB) e a senha do ArgoCD
#
# Uso: bash scripts/gitops-bootstrap.sh     (depois do scripts/aws-up.sh)
# Repositório privado? Antes, registre a credencial:
#   argocd repo add https://github.com/eberkdankil/hackathon-DCLT.git --username <user> --password <token>
set -euo pipefail
cd "$(dirname "$0")/.."
# shellcheck source=scripts/lib.sh
source scripts/lib.sh

ARGOCD_VERSION=v3.6.7
APP=solidarytech-dev

command -v kubectl >/dev/null 2>&1 || die "kubectl não encontrado."
setup_ca_bundle
check_kube_api || die "Sem acesso à API do Kubernetes."
echo "contexto: $(kubectl config current-context)"

START=$(date +%s)

log "ArgoCD $ARGOCD_VERSION"
kubectl create namespace argocd --dry-run=client -o yaml | kubectl apply -f - >/dev/null
kubectl apply -n argocd --server-side --force-conflicts \
  -f "https://raw.githubusercontent.com/argoproj/argo-cd/$ARGOCD_VERSION/manifests/install.yaml" >/dev/null
kubectl -n argocd patch configmap argocd-cm --type merge --patch-file gitops/argocd/bootstrap/argocd-cm-patch.yaml
# o repo-server só lê o kustomize.buildOptions ao iniciar
kubectl -n argocd rollout restart deploy/argocd-repo-server >/dev/null
for d in argocd-server argocd-repo-server argocd-applicationset-controller; do
  kubectl -n argocd rollout status "deploy/$d" --timeout=300s >/dev/null
done
kubectl -n argocd rollout status statefulset/argocd-application-controller --timeout=300s >/dev/null
echo "ArgoCD pronto"

log "App-of-apps"
kubectl apply -f gitops/argocd/project-platform.yaml -f gitops/argocd/project.yaml -f gitops/argocd/root.yaml

log "Aguardando a plataforma e a aplicação (ALB, segredos, migração, rollouts)"
for _ in $(seq 1 90); do
  STATUS=$(kubectl -n argocd get application "$APP" -o jsonpath='{.status.sync.status}/{.status.health.status}' 2>/dev/null || true)
  [ "$STATUS" = "Synced/Healthy" ] && break
  printf '\r  %s: %-24s' "$APP" "${STATUS:-criando...}"
  sleep 10
done
echo
kubectl -n argocd get applications
[ "$STATUS" = "Synced/Healthy" ] || die "$APP não ficou Synced/Healthy em 15 min — veja: kubectl -n argocd describe application $APP"

URL=""
for _ in $(seq 1 30); do
  URL=$(kubectl -n solidarytech get ingress web -o jsonpath='{.status.loadBalancer.ingress[0].hostname}' 2>/dev/null || true)
  [ -n "$URL" ] && break
  sleep 10
done

ELAPSED=$(($(date +%s) - START))
log "GitOps no ar em $((ELAPSED / 60))min$((ELAPSED % 60))s"
echo "Plataforma:  http://${URL:-<ALB ainda provisionando>}   (o DNS do ALB pode levar ~2 min)"
echo "ArgoCD UI:   kubectl -n argocd port-forward svc/argocd-server 8443:443  →  https://localhost:8443"
echo "             usuário admin · senha: $(kubectl -n argocd get secret argocd-initial-admin-secret -o jsonpath='{.data.password}' | base64 -d)"
echo "Grafana:     kubectl -n observability port-forward svc/grafana 3000:80  →  http://localhost:3000"
echo "             usuário admin · senha: $(kubectl -n observability get secret grafana-admin -o jsonpath='{.data.admin-password}' 2>/dev/null | base64 -d)"
