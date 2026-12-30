# Kubernetes e GitOps — SolidaryTech

## Visão geral

```text
 git push (código) ──► CI: testes · scan · imagem assinada no GHCR
                         └─ job "promote": grava sha-<commit> em k8s/overlays/dev  ──┐
                                                                                     ▼
 ArgoCD (dentro do cluster, modelo pull) ◄──────────── observa o repositório (main)
   root (app-of-apps: gitops/argocd/apps/)
    ├─ onda -2  platform-aws-load-balancer-controller  (Helm)  → cria o ALB do Ingress
    ├─ onda -2  platform-external-secrets             (Helm)  → Secrets Manager → Secret
    ├─ onda -1  platform-config                               → ClusterSecretStore
    └─ onda  0  solidarytech-dev  (k8s/overlays/dev)
                  onda -1 ExternalSecret solidarytech-app
                  onda  0 Job db-migrations (hook de Sync: cria ngo_db + schemas)
                  onda  1 Deployments: ngo · donation · donation-worker · volunteer · web
```

O CI **nunca acessa o cluster**: não existe credencial do Kubernetes no GitHub. Deploy = commit.
O `selfHeal` reverte qualquer mudança manual no cluster para o que está no git.

## Estrutura

| Caminho | Conteúdo |
|---|---|
| `k8s/base/` | Deployment, Service, HPA e PDB de cada componente; Job de migração; NetworkPolicies; namespace com Pod Security `restricted` |
| `k8s/overlays/dev/` | EKS: imagens do GHCR (tag promovida pelo CI), `ExternalSecret`, `Ingress` ALB |
| `k8s/overlays/local/` | kind: imagens locais, Postgres/Redis/ElasticMQ/DynamoDB Local no cluster, segredo de desenvolvimento |
| `gitops/argocd/` | AppProject, Application raiz, Applications de plataforma e da aplicação |
| `gitops/platform/` | ClusterSecretStore (AWS Secrets Manager) |

## Padrões aplicados em todos os workloads

| Prática | Como |
|---|---|
| Segurança do pod | namespace com Pod Security Admission `restricted`; não-root, `readOnlyRootFilesystem`, `capabilities: drop ALL`, seccomp `RuntimeDefault`, sem token de ServiceAccount montado |
| Zero trust de rede | `default-deny-ingress` + uma NetworkPolicy por seta do diagrama (web→serviços, donation→ngo). Internet só entra pelo `web` |
| Saúde | `startupProbe` + `livenessProbe` (`/healthz`) + `readinessProbe` (`/readyz`, verifica dependências) |
| Deploy sem queda | `maxUnavailable: 0`, `preStop` de 5s, `terminationGracePeriodSeconds` maior que o shutdown da aplicação |
| Escala e disrupção | HPA por CPU (donation escala antes: 60%) e PDB `minAvailable: 1`; réplicas espalhadas por zona |
| Configuração | nada específico de ambiente no git: o Secret `solidarytech-app` vem do Secrets Manager (dev) ou de um gerador local (kind) |
| Migrações | Job idempotente lendo os mesmos `db/init.sql` dos serviços (fonte única de verdade) |

## Validação

| Onde | O quê |
|---|---|
| CI (`k8s.yml`) | renderiza os overlays e valida com kubeconform (schemas K8s 1.37 + CRDs do ArgoCD/External Secrets) |
| CI (`security.yml`) | `trivy config`: falha em HIGH/CRITICAL de misconfiguração |
| Local (`scripts/kind-up.sh`) | sobe um cluster kind e roda `scripts/k8s-smoke.sh` dentro dele |

Resultado do smoke test no kind (30/12/2026): migração ✓, 5 rollouts ✓, doação pelo gateway com
`Server-Timing` ✓, outbox → fila → worker ✓, voluntários via GSI ✓, NetworkPolicy: web → ngo-service
liberado ✓ e pod qualquer → ngo-service **bloqueado** ✓ (com controle: o mesmo pod alcança o `web`).

## Como subir no EKS (sessão do Learner Lab)

```bash
bash scripts/aws-up.sh            # infraestrutura (~20 min)
bash scripts/gitops-bootstrap.sh  # ArgoCD + app-of-apps; imprime a URL do ALB e a senha do ArgoCD
# ... demo ...
bash scripts/aws-down.sh          # apaga as Applications (e o ALB) antes do terraform destroy
```

> Máquina com antivírus que inspeciona TLS (ex.: Norton): exclua `*.eks.amazonaws.com` da inspeção,
> ou rode o `gitops-bootstrap.sh` de outra máquina. Ver `infra/terraform/README.md`.

## Pré-requisitos / decisões pendentes

- **Pacotes do GHCR públicos** (ou um `imagePullSecret` no namespace): os nós precisam baixar as imagens.
- **Repositório público** para o ArgoCD ler sem credencial (ou `argocd repo add` com token).
- **Branch protection** em `main` precisa permitir o push do `github-actions[bot]` (job `promote`).
- Tag inicial `main` no overlay dev: substituída por `sha-<commit>` na primeira promoção do CI.

## Evoluções (fora do escopo atual)

- KEDA escalando o worker pelo tamanho da fila SQS.
- Argo Rollouts (canary com análise de métricas e rollback automático).
- Pod Identity (conta real): role por ServiceAccount em vez da role do nó.
