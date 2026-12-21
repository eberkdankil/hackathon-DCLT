# Conteinerização e CI — SolidaryTech

## Imagens: antes × depois

Scan com **Trivy 0.77.0** (vulnerabilidades em pacotes do SO e bibliotecas), 21/12/2026.

| Imagem | Base antes → depois | Tamanho antes → depois | CRITICAL | HIGH | Total (todas as severidades) |
|---|---|---|---|---|---|
| donation-service (Go) | distroless static (sem mudança) | 45,6 MB → 45,6 MB | 0 → 0 | 0 → 0 | 0 → 0 |
| ngo-service (Python) | `python:3.12-slim` → `python:3.12-alpine` | 230 MB → **103 MB** (−55%) | 0 → 0 | **51 → 0** | 203 → **0** |
| volunteer-service (Python) | `python:3.12-slim` → `python:3.12-alpine` | 264 MB → **140 MB** (−47%) | 0 → 0 | **51 → 0** | 203 → **0** |
| web (nginx) | `nginx-unprivileged:1.31-alpine` + `apk upgrade` | 92 MB → 112 MB (+20%) | **1 → 0** | **32 → 0** | 119 → **0** |

### O que foi feito

| Técnica | Onde | Efeito |
|---|---|---|
| Multi-stage build | todas | ferramentas de build (compilador Go, pip, npm) não vão para a imagem final |
| Base mínima: distroless `static` | donation | sem shell nem gerenciador de pacotes: 0 CVEs, 45 MB com 2 binários (API + worker) |
| Debian slim → Alpine | ngo, volunteer | elimina sqlite, perl, libc do Debian (a maioria das CVEs sem correção publicada) |
| Só wheels (`--only-binary=:all:`) | ngo, volunteer | nenhuma compilação no build: reprodutível e sem toolchain C |
| `pip` removido do runtime | ngo, volunteer | o próprio pip carregava 12 CVEs e não é necessário para rodar |
| `apk upgrade` no runtime | Python, web | aplica correções publicadas depois da imagem oficial (a do nginx tinha 1 CRITICAL e 32 HIGH já corrigidos no Alpine). Custa +20 MB no web: troca consciente |
| `curl` removido | web | ferramenta de rede desnecessária em runtime |
| Usuário não-root | todas | UID 10001 (Python), `nonroot` (distroless), 101 (nginx) |
| `--pull` no build do CI | todas | sempre a base com o último patch |
| `.dockerignore` | todas | `.env`, testes e caches fora do contexto de build |

### Exceções conscientes (`.trivyignore`)

| Regra | Severidade | Justificativa |
|---|---|---|
| DS-0026 (sem `HEALTHCHECK`) | LOW | A saúde é verificada pelas probes do Kubernetes (`/healthz`, `/readyz`) e pelo healthcheck do docker-compose; um `HEALTHCHECK` na imagem seria ignorado pelo K8s |

## Pipeline de CI (GitHub Actions)

```text
PR / push ──► ci-<serviço>.yml (só roda se o serviço mudou)
               ├─ test:  lint · testes · vulnerabilidades de dependências
               └─ image (_image.yml, reutilizável)
                   ├─ build (cache GHA, --pull)
                   ├─ Trivy: relatório completo (SARIF + resumo) e GATE em HIGH/CRITICAL corrigíveis
                   └─ somente push em main:
                       push GHCR (sha-<commit>, main) ─► SBOM SPDX ─► cosign sign + attest (keyless/OIDC)

security.yml ─► gitleaks (histórico) · trivy config · dependency review (PR) · re-scan semanal das imagens publicadas
codeql.yml   ─► SAST em Go, Python, TypeScript e nos próprios workflows (security-extended)
dependabot   ─► gomod, pip, npm, imagens base e actions (inclusive SHAs) toda segunda
```

| Serviço | Lint | Testes | Dependências |
|---|---|---|---|
| donation-service | `gofmt`, `go mod verify`, golangci-lint (gosec, errorlint, bodyclose, noctx, revive, staticcheck…) | `go test -race` + cobertura | `govulncheck` (só CVEs alcançáveis pelo código) |
| ngo / volunteer | ruff (pyflakes, bugbear, bandit, isort…) + `ruff format --check` | pytest | `pip-audit --strict` |
| web | TypeScript strict (`tsc --noEmit`) | vitest | `npm audit --omit=dev --audit-level=high` |

### Decisões de segurança da pipeline

- **Actions fixadas por SHA de commit** (não por tag): uma tag pode ser movida por quem compromete o repositório da action. O Dependabot atualiza os SHAs.
- **Scanners como imagens fixadas por digest** (Trivy, gitleaks) em vez de actions de terceiros: menos código de terceiros com acesso ao token.
- **Permissões mínimas**: `contents: read` por padrão; `packages`/`id-token`/`security-events: write` só no job que precisa.
- **`persist-credentials: false`** no checkout: o token não fica no `.git/config` para os passos seguintes.
- **Assinatura keyless (Sigstore)**: sem chave privada para guardar; a identidade é o próprio workflow (OIDC do GitHub).
- **Registry: GHCR** — gratuito e independente da conta AWS (o Learner Lab é destruído a cada sessão; ver plano).
- **Sem `latest`**: tags imutáveis `sha-<commit>`; a tag `main` serve só para o re-scan semanal.

### Verificar uma imagem publicada

```bash
cosign verify ghcr.io/<owner>/solidarytech-donation@sha256:<digest> \
  --certificate-identity-regexp 'https://github.com/<owner>/hackathon-DCLT/' \
  --certificate-oidc-issuer https://token.actions.githubusercontent.com
```

### Limitações conhecidas

- Upload de SARIF (aba *Security*), CodeQL e dependency review exigem **repositório público** ou GitHub Advanced Security. Os passos de upload são `continue-on-error`: os *gates* (Trivy, gitleaks, linters) continuam bloqueando mesmo sem isso, e os resultados aparecem no resumo do job.
- Imagens só `linux/amd64` (nós do Learner Lab são x86). Multi-arch fica como evolução.

## Rodando os mesmos checks localmente

```bash
# Go
cd donation-service && golangci-lint run ./... && go test -race ./... && go run golang.org/x/vuln/cmd/govulncheck@v1.11.0 ./...
# Python (na raiz)
ruff check ngo-service volunteer-service && ruff format --check ngo-service volunteer-service
pip-audit -r ngo-service/requirements.txt && pip-audit -r volunteer-service/requirements.txt
# Web
cd web && npm test && npm run build && npm audit --omit=dev
# Imagens
docker compose build --pull
trivy image --severity HIGH,CRITICAL --ignore-unfixed solidarytech-ngo-service
```
