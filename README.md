# 🚀 SolidaryTech — Hackathon Fase 5

Bem-vindo ao repositório oficial da **SolidaryTech**.

Este monorepo contém os microsserviços que compõem a plataforma da ONG e servirá como base para os desafios do Hackathon Fase 5.

O objetivo principal deste projeto é aplicar conceitos modernos de:

- SRE (Site Reliability Engineering)
- FinOps
- Multicloud
- ITSM
- Observabilidade
- Resiliência
- Kubernetes & GitOps
- Infraestrutura como Código (IaC)

---

# 🏗️ Arquitetura dos Microsserviços

O ecossistema é composto por **3 microsserviços independentes**, desenvolvidos com tecnologias diferentes para simular um ambiente corporativo distribuído.

---

## 1️⃣ NGO Service — Cadastro de ONGs

| Item | Valor |
|---|---|
| Linguagem | Python 3.12+ |
| Framework | Flask |
| Banco de Dados | PostgreSQL |
| Cache | Redis (opcional) |
| Porta Local | `8081` |

### 📌 Descrição
Responsável pelo gerenciamento e cadastro das ONGs parceiras da plataforma.

| Endpoint | Descrição |
|---|---|
| `POST /ngos` | Cadastra ONG (`name`, `email`, `cause`, `city`) |
| `GET /ngos?limit=&before=` | Lista paginada |
| `GET /ngos/{id}` | Busca por id (cacheada no Redis) |
| `GET /healthz` · `GET /readyz` | Liveness · Readiness (verifica o banco) |

---

## 2️⃣ Donation Service — Processamento de Doações

| Item | Valor |
|---|---|
| Linguagem | Go 1.26+ |
| Banco de Dados | PostgreSQL |
| Cache | Redis (idempotência, cache de ONGs) |
| Mensageria | AWS SQS (+ DLQ) |
| Porta Local | `8082` |

### 📌 Descrição
Este é o **Hot Path** da aplicação.

Responsável pelo processamento das doações e publicação de eventos assíncronos em filas para processamento posterior.

- **Transactional Outbox**: a doação e o evento são gravados na mesma transação; um relay publica no SQS com retry/backoff. Se o SQS cair, as doações continuam sendo aceitas e os eventos são enviados quando ele voltar.
- **Idempotência**: envie o header `Idempotency-Key` para que retries do cliente nunca dupliquem uma doação.
- **Validação de ONG** no ngo-service com timeout, circuit breaker e cache; se o ngo-service estiver fora, a doação é aceita (fail-open).
- **Worker** (`cmd/worker`) consome a fila e envia as notificações; mensagens inválidas vão para a DLQ após 5 tentativas.

| Endpoint | Descrição |
|---|---|
| `POST /donations` | Cria doação (`ngo_id`, `amount`, `donor_name`). Header opcional `Idempotency-Key` |
| `GET /donations?limit=&before=` | Lista paginada (header `X-Next-Before` indica a próxima página) |
| `GET /donations/{id}` | Busca por id |
| `GET /healthz` · `GET /readyz` | Liveness · Readiness (verifica o banco) |

---

## 3️⃣ Volunteer Service — Gestão de Voluntários

| Item | Valor |
|---|---|
| Linguagem | Python 3.12+ |
| Framework | Flask |
| Banco de Dados | AWS DynamoDB |
| Porta Local | `8083` |

### 📌 Descrição
Gerencia o cadastro e inscrição de voluntários interessados em apoiar as ONGs parceiras.

Utiliza armazenamento NoSQL nativo da AWS com foco em escalabilidade.

| Endpoint | Descrição |
|---|---|
| `POST /volunteers` | Inscreve voluntário (`name`, `email`, `ngo_id`) |
| `GET /volunteers/{ngo_id}?limit=&cursor=` | Lista por ONG via Query no GSI `ngo_id-index` (header `X-Next-Cursor` para a próxima página) |
| `GET /healthz` · `GET /readyz` | Liveness · Readiness (verifica a tabela) |

> Todos os serviços devolvem erros em JSON (`{"error": ..., "details": {...}}`), registram logs estruturados em JSON e propagam o header `X-Request-ID`.

---

## 4️⃣ Web — Front-end + Gateway

| Item | Valor |
|---|---|
| Stack | React 19 + Vite + TypeScript |
| Servidor | nginx (sem root) — também é o gateway `/api/*` das APIs |
| Porta Local | `8080` |

### 📌 Descrição
A plataforma da SolidaryTech (doar, cadastrar ONG, ser voluntário) com o painel **Bastidores ao vivo**, que mostra
a conversa real entre os microsserviços a cada ação:

- **Saltos síncronos** vêm do header padrão `Server-Timing` que cada serviço devolve (Redis, ngo-service, PostgreSQL, DynamoDB — com resultado e duração).
- **Jornada assíncrona** (outbox → SQS → worker) vem de `GET /donations/{id}/events`.
- **Saúde dos componentes** vem dos `readyz`/`healthz` e de `GET /status` do donation-service (inclui o backlog do outbox, que denuncia o SQS fora do ar).
- Experimentos de 1 clique: clique duplo (idempotência), cache em ação, ONG inexistente.

Identidade de marca documentada em [`web/BRAND.md`](web/BRAND.md).

```bash
# com o docker compose no ar: http://localhost:8080
# ou em modo desenvolvimento (hot reload, proxy para os serviços locais):
cd web && npm install && npm run dev     # http://localhost:5173
npm test                                  # testes (vitest)
```

---

# 📁 Estrutura do Repositório

```text
.
├── ngo-service/          # Código Python e scripts SQL do serviço de ONGs
├── donation-service/     # Código Go e scripts SQL do serviço de doações
└── volunteer-service/    # Código Python do serviço de voluntários
```

---

# 🚀 Executando Localmente

Antes de realizar deploy em Kubernetes e automatizações CI/CD, recomenda-se validar todo o ambiente localmente.

---

# 🐳 Opção recomendada — Docker Compose (sem conta AWS)

Sobe os 3 serviços + PostgreSQL, Redis, ElasticMQ (emulador de SQS) e DynamoDB Local:

```bash
docker compose up -d --build
bash scripts/smoke-test.sh      # teste ponta a ponta
docker compose down -v          # derruba e apaga os dados
```

| Componente | Endereço no host |
|---|---|
| **Front-end + gateway** | **`localhost:8080`** |
| **Grafana** (traces, métricas, logs, dashboards) | **`localhost:3000`** |
| NGO / Donation / Volunteer | `localhost:8081` / `:8082` / `:8083` |
| PostgreSQL (`solidary`/`solidary`) | `localhost:5433` |
| Redis | `localhost:6379` |
| ElasticMQ (SQS) API / UI | `localhost:9324` / `localhost:9325` |
| DynamoDB Local | `localhost:8000` |

> **Build falhando com `x509: certificate signed by unknown authority` ou erro SSL no pip?**
> Algum antivírus/proxy está interceptando TLS. Exporte a CA dele (PEM) para `local/certs/extra-ca.pem`
> e crie um `.env` na raiz com `EXTRA_CA_FILE=./local/certs/extra-ca.pem` (veja `.env.example`).

A execução manual abaixo continua válida para quem preferir rodar sem containers.

---

# ✅ Pré-requisitos

Certifique-se de possuir os seguintes itens instalados:

- Python 3.12+
- Go 1.26+
- Docker (opcional, mas recomendado)
- PostgreSQL
- Redis (opcional)
- AWS CLI configurado
- Credenciais AWS válidas

---

# 🛠️ Passo 1 — Preparação da Infraestrutura

## PostgreSQL

Crie dois bancos de dados independentes:

### Banco `ngo_db`

Execute:

```sql
ngo-service/db/init.sql
```

### Banco `donation_db`

Execute:

```sql
donation-service/db/init.sql
```

---

## AWS DynamoDB

Crie a tabela:

| Configuração | Valor |
|---|---|
| Nome da Tabela | `SolidaryTechVolunteers` |
| Partition Key | `volunteer_id` |
| Tipo | `String` |
| GSI | `ngo_id-index` — Partition Key `ngo_id` (`Number`), projeção `ALL` |

---

## AWS SQS

Crie uma fila do tipo **Standard Queue** e uma DLQ (`solidary-donations-dlq`) configurada como redrive com `maxReceiveCount = 5`.

Exemplo:

```text
https://sqs.us-east-1.amazonaws.com/1234567890/solidary-donations
```

Guarde a URL da fila para utilizar nas variáveis de ambiente.

---

# ⚙️ Passo 2 — Variáveis de Ambiente

Crie um arquivo `.env` dentro de cada microsserviço.

---

## 📄 ngo-service/.env

```env
PORT=8081
DATABASE_URL="postgres://SEU_USUARIO:SUA_SENHA@localhost:5432/ngo_db"
REDIS_URL="redis://localhost:6379/0"   # opcional
```

---

## 📄 donation-service/.env

```env
PORT=8082
DATABASE_URL="postgres://SEU_USUARIO:SUA_SENHA@localhost:5432/donation_db"
REDIS_URL="redis://localhost:6379/0"          # opcional
NGO_SERVICE_URL="http://localhost:8081"       # opcional: valida ngo_id

AWS_REGION="us-east-1"
AWS_SQS_URL="SUA_URL_DA_FILA_SQS"
```

Veja `donation-service/.env.example` para as variáveis de ajuste fino (timeouts, outbox, worker).

---

## 📄 volunteer-service/.env

```env
PORT=8083

AWS_REGION="us-east-1"
AWS_DYNAMODB_TABLE="SolidaryTechVolunteers"
```

---

# ▶️ Passo 3 — Inicializando os Serviços

Abra **3 terminais separados**.

---

## 🟣 Terminal 1 — NGO Service

```bash
cd ngo-service

pip install -r requirements.txt

gunicorn --bind 0.0.0.0:8081 wsgi:app
```

---

## 🟠 Terminal 2 — Donation Service

```bash
cd donation-service

go run ./cmd/api        # API
go run ./cmd/worker     # (outro terminal) consumidor da fila
```

---

## 🔵 Terminal 3 — Volunteer Service

```bash
cd volunteer-service

pip install -r requirements.txt

gunicorn --bind 0.0.0.0:8083 wsgi:app
```

---

## 🧪 Testes

```bash
cd donation-service && go test ./...
cd ngo-service && pip install -r requirements-dev.txt && pytest
cd volunteer-service && pip install -r requirements-dev.txt && pytest
```

---

# 🌐 Portas Locais

| Serviço | URL |
|---|---|
| NGO Service | http://localhost:8081 |
| Donation Service | http://localhost:8082 |
| Volunteer Service | http://localhost:8083 |

---

# 🎯 Objetivos do Hackathon

O código fornecido representa apenas a base do software.

O verdadeiro desafio está na engenharia, operação e resiliência da plataforma.

---

# 📦 Conteinerização

- Criar Dockerfiles
- Otimizar imagens
- Implementar estratégias multi-stage build
- Reduzir vulnerabilidades

> ✅ **Implementado.** As 4 imagens estão com **0 vulnerabilidades** (Trivy), multi-stage, não-root e de 47% a 55% menores
> nos serviços Python. Antes × depois e técnicas usadas em [`docs/containers-e-ci.md`](docs/containers-e-ci.md).

---

# ☁️ Infraestrutura como Código (Terraform)

Provisionar:

- Amazon EKS
- Amazon RDS
- Amazon ElastiCache
- Amazon SQS
- Amazon DynamoDB
- VPC, Subnets e Security Groups

## 💰 FinOps

Implementar:

- Tags estruturadas
- Controle de custos
- Rightsizing
- Budgets e alertas financeiros

---

# 🔄 CI/CD & GitOps

Automatizar:

- Testes
- Security Scans
- Build de imagens
- Deploy em Kubernetes

Ferramentas sugeridas:

- GitHub Actions
- ArgoCD
- FluxCD

> ✅ **CI implementado** em `.github/workflows/`: por serviço, lint + testes + auditoria de dependências, build da imagem
> com gate do Trivy e, em `main`, publicação no GHCR com SBOM e assinatura cosign. Também gitleaks, trivy config,
> CodeQL e Dependabot. Detalhes em [`docs/containers-e-ci.md`](docs/containers-e-ci.md). *Deploy (GitOps/ArgoCD) na próxima fase.*

---

# 📊 Observabilidade

Instrumentar os serviços utilizando:

- OpenTelemetry
- Distributed Tracing
- Métricas
- Logs estruturados

Ferramentas sugeridas:

- Grafana
- Prometheus
- Datadog
- New Relic

> ✅ **Implementado** com OpenTelemetry nos 3 serviços (traces, métricas e logs via OTLP, correlacionados por
> `trace_id`). O trace de uma doação atravessa a parte assíncrona: API → ngo-service → Postgres → outbox → SQS → worker.
> Local: `docker compose up` e Grafana em **http://localhost:3000** (3 dashboards prontos). No EKS: OTel Collector +
> Prometheus + Tempo + Loki + Grafana via ArgoCD. Detalhes em [`docs/observabilidade.md`](docs/observabilidade.md).

---

# 🛡️ SRE & Resiliência

Definir:

- SLIs
- SLOs
- Error Budgets
- Estratégias de Disaster Recovery
- Alertas inteligentes
- Health Checks
- Auto Healing

## 🔥 Foco Principal

O `donation-service` deve ser tratado como componente crítico da plataforma.

---

# 📚 Tecnologias Envolvidas

- Python
- Flask
- Go
- PostgreSQL
- DynamoDB
- AWS SQS
- Docker
- Kubernetes
- Terraform
- GitOps
- OpenTelemetry

---

# 🤝 Contribuição

Este projeto foi criado exclusivamente para fins educacionais e execução do Hackathon Fase 5.

Sinta-se livre para evoluir a arquitetura, melhorar a observabilidade e implementar boas práticas de engenharia de plataforma.

---

# 🏁 Boa sorte!

Bom Hackathon 🚀

Faça a diferença com a **SolidaryTech** 💙