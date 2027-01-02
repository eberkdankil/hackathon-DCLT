# syntax=docker/dockerfile:1

# ---------- build: dependências num venv isolado (só wheels, sem compilar) ----------
FROM python:3.12-alpine AS build

ENV PIP_DISABLE_PIP_VERSION_CHECK=1 \
    PIP_NO_CACHE_DIR=1

RUN python -m venv /opt/venv
ENV PATH="/opt/venv/bin:$PATH"

COPY requirements.txt .

# O secret "extra_ca" é opcional: permite build atrás de proxy/antivírus que intercepta TLS.
RUN --mount=type=secret,id=extra_ca \
    if grep -q "BEGIN CERTIFICATE" /run/secrets/extra_ca 2>/dev/null; then \
      cat /etc/ssl/certs/ca-certificates.crt /run/secrets/extra_ca > /tmp/ca.pem && export PIP_CERT=/tmp/ca.pem; \
    fi; \
    pip install --only-binary=:all: -r requirements.txt && \
    pip uninstall -y pip && \
    find /opt/venv -name '__pycache__' -prune -exec rm -rf {} +

# ---------- runtime: Alpine atualizado, sem pip, usuário não-root ----------
FROM python:3.12-alpine

ENV PYTHONDONTWRITEBYTECODE=1 \
    PYTHONUNBUFFERED=1 \
    PATH="/opt/venv/bin:$PATH"

# apk upgrade: aplica correções publicadas depois da imagem base.
# pip removido: não é necessário em runtime e concentra CVEs.
# home criado: o gunicorn 25+ grava o socket do control server em $HOME.
# muda a cada build do CI: força o apk upgrade abaixo a rodar de novo (sem cache velho)
ARG APK_REFRESH=local
RUN apk upgrade --no-cache && \
    python -m pip uninstall -y pip && \
    adduser -D -u 10001 -s /sbin/nologin app

WORKDIR /app
COPY --from=build /opt/venv /opt/venv
COPY *.py ./

USER 10001
EXPOSE 8081

# gthread: 2 processos x 4 threads (pool de conexões é thread-safe)
CMD ["gunicorn", "--bind", "0.0.0.0:8081", "--workers", "2", "--threads", "4", "--graceful-timeout", "20", "wsgi:app"]
