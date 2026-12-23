# Infraestrutura como Código — SolidaryTech

Terraform da plataforma na AWS. O ambiente `dev` é **efêmero**: sobe numa sessão do
AWS Academy Learner Lab e é destruído ao final — custo zero quando não está em uso.

## Arquitetura

```text
VPC 10.20.0.0/16 (2 AZs)
├── public  /24 ×2 ── Internet Gateway · NAT Gateway (1, FinOps) · ALB do Ingress (Fase 4)
├── private /20 ×2 ── EKS: managed node group (t3.medium, IMDSv2) · pods com IP da VPC
│                     VPC endpoints gateway S3 + DynamoDB (grátis: tráfego fora do NAT)
└── data    /24 ×2 ── RDS PostgreSQL 17 (TLS obrigatório) · ElastiCache Valkey (TLS + AUTH)
                      sem rota para a internet; SG libera só a partir do cluster EKS

Gerenciados: SQS solidary-donations + DLQ (5 tentativas) · DynamoDB SolidaryTechVolunteers + GSI ngo_id-index
Segredos:    Secrets Manager (credenciais + DATABASE_URLs) · KMS para Secrets do Kubernetes
```

| Módulo | Recursos |
|---|---|
| `network` | VPC, subnets em 3 camadas, IGW, NAT, rotas, VPC endpoints gateway, SG padrão fechado |
| `eks` | cluster (API restrita ao seu IP, logs de auditoria, KMS), launch template (IMDSv2, disco criptografado), node group, add-ons (vpc-cni, kube-proxy, coredns, metrics-server) |
| `iam` | roles do cluster e dos nós — só em conta real (`lab_mode = false`) |
| `rds` | PostgreSQL, parameter group (force_ssl, slow log), SG, segredo no Secrets Manager |
| `cache` | ElastiCache Valkey (replication group), TLS + AUTH, SG |
| `messaging` | SQS + DLQ com redrive e redrive-allow |
| `dynamodb` | tabela on-demand, GSI, PITR |
| `finops` | AWS Budgets (50/80/100% real + 100% previsto) e Cost Anomaly Detection — desligado no Lab |

## Como usar (Learner Lab)

1. **Start Lab** → *AWS Details* → *AWS CLI* → cole em `~/.aws/credentials` (perfil `default`).
2. Suba: `bash scripts/aws-up.sh` (~20 min; cria o bucket de state na 1ª vez, aplica e configura o `kubectl`).
3. Use. Ao terminar: `bash scripts/aws-down.sh` — remove os load balancers criados pelo Kubernetes,
   destrói tudo e **confere se sobrou algo cobrando** (LB, NAT, Elastic IP).

O tempo de subida e de destruição é impresso no final: é a nossa medida real de **RTO** para
recriar a plataforma do zero (ver plano de DR).

## Adaptações ao Learner Lab (`lab_mode = true`)

| Restrição do lab | Como o código lida |
|---|---|
| Não pode criar roles IAM | cluster e nós usam a `LabRole`; o módulo `iam` fica desligado |
| Sem OIDC provider → sem IRSA/Pod Identity | pods usam a role do nó via IMDSv2 (hop limit 2) — risco aceito, documentado |
| Credenciais temporárias por sessão | apply só pelo script local; no CI, `plan` manual com os secrets da sessão |
| Billing bloqueado | `enable_budgets = false`; controle pelo painel de créditos + Infracost |
| Conta pode ser resetada | bucket de state recriado pelo script; nada importante vive só na AWS |

Em uma conta real: `lab_mode = false`, `ephemeral = false`, `enable_budgets = true`,
`db_multi_az = true`, `cache_replicas = 1`, `single_nat_gateway = false`, `node_capacity_type = "SPOT"`.

## FinOps

- `default_tags` no provider: `Project`, `Environment`, `Owner`, `CostCenter`, `ManagedBy`, `Repository`;
  cada módulo acrescenta `Service` (platform, data, donation, volunteer) para ratear custo por serviço.
- Escolhas de custo: 1 NAT, VPC endpoints gateway, instâncias Graviton (`t4g`) nos dados,
  **Valkey** (~20% mais barato que Redis OSS), DynamoDB on-demand, SQS com long polling,
  logs com retenção de 7 dias, nada de interface endpoints em dev.
- Ambiente efêmero: ~US$ 0,35/h ligado (estimativa) — uma sessão de 4h ≈ US$ 1,40.
- PR com mudança em `infra/terraform` → Infracost no resumo do job (secret `INFRACOST_API_KEY`).

## Segurança e riscos aceitos

Gate do CI: `trivy config` falha em HIGH/CRITICAL; `tflint` com ruleset AWS. Achados abaixo
de HIGH que ficam abertos em **dev**, conscientemente:

| Achado | Sev. | Por que fica em dev | Em prod |
|---|---|---|---|
| AWS-0040/0041 API do EKS pública | CRITICAL (ignorado inline) | restrita ao IP /32 de quem opera; privado exigiria bastion/VPN | `endpoint_public_access = false` |
| AWS-0178 sem VPC Flow Logs | MEDIUM | custo em ambiente efêmero | ligar (destino S3) |
| AWS-0038 logs api/scheduler/controller do EKS | MEDIUM | volume/custo; `audit` e `authenticator` estão ligados | ligar |
| AWS-0077 retenção de backup baixa (1 dia) | MEDIUM | ambiente recriado a cada sessão | 7–35 dias |
| AWS-0177 sem deletion protection no RDS | MEDIUM | precisa ser destruído no fim da sessão | `ephemeral = false` liga |
| AWS-0133 sem Performance Insights | LOW | não suportado em `db.t4g.micro` | instância maior |
| AWS-0025/0098/0017 chaves padrão da AWS (KMS) | LOW | criptografia ativa com chave gerenciada pela AWS | CMK própria |

## Saídas usadas na Fase 4

`terraform output -json app_config` (sensível) traz as `DATABASE_URL`s (com `sslmode=require`),
`REDIS_URL` (`rediss://` com AUTH), fila SQS e tabela DynamoDB — a configuração dos Deployments.
O database `ngo_db` é criado pelo Job de migração da Fase 4 (o RDS cria só o `donation_db`).

## Validação local

```bash
cd infra/terraform
terraform fmt -check -recursive
terraform -chdir=envs/dev init -backend=false && terraform -chdir=envs/dev validate
tflint --init && tflint --recursive --config "$PWD/.tflint.hcl"
trivy config --severity HIGH,CRITICAL .
```
