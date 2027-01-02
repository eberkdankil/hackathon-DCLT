# Evidências — primeira subida completa no EKS (Learner Lab, 02/01/2027)

Ambiente criado com `scripts/aws-up.sh` + `scripts/gitops-bootstrap.sh` e validado com
`scripts/k8s-smoke.sh --eks` (fluxo completo pelo ALB público).

| Print | O que mostra |
|---|---|
| [argocd-applications.png](argocd-applications.png) | App-of-apps: 10 Applications `Synced/Healthy` — plataforma (LB Controller, External Secrets), stack de observabilidade (kube-prometheus-stack, Tempo, Loki, OTel Collector) e a aplicação |
| [grafana-negocio.png](grafana-negocio.png) | Doações e arrecadação do smoke test; cliques duplos neutralizados pela `Idempotency-Key` |
| [grafana-red.png](grafana-red.png) | RED do donation-service por rota: req/s, 0% de 5xx, latência p95 ≈ 25 ms |
| [grafana-assincrono.png](grafana-assincrono.png) | Outbox sem backlog, 0 falhas de publicação no SQS, 4 eventos consumidos pelo worker |

## O que a subida revelou (e foi corrigido)

- **Deadlock de sync no ArgoCD:** os HPAs estavam na mesma onda da migração, antes dos
  Deployments. HPA sem alvo fica `Degraded`, o ArgoCD não avançava de onda e os Deployments
  nunca eram criados. HPA e PDB foram para a onda 2 (`k8s/base/kustomization.yaml`).
- **ngo-service e volunteer-service sem telemetria** (por isso, nos prints, voluntários e
  ONGs aparecem zerados e só o donation-service aparece no RED): o gate do Trivy barrou as
  imagens novas por causa do `sqlite-libs` do Alpine. A correção já existia, mas o cache do
  build reaproveitava a camada antiga do `apk upgrade`, então o cluster seguiu com as imagens
  da fase anterior. Agora o CI passa `APK_REFRESH` (muda a cada execução) para refazer essa camada.
- **Scripts:** checagem de acesso à API trocada de `/readyz` (responde NotFound no EKS) por uma
  leitura comum; `/dev/null` nos argumentos virava `nul` no Git Bash; o teste de bloqueio da
  NetworkPolicy agora só passa com timeout real.
