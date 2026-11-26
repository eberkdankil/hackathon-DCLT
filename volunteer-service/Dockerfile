# syntax=docker/dockerfile:1

# ---------- build: instala dependências num venv isolado ----------
FROM python:3.12-slim AS build

ENV PIP_DISABLE_PIP_VERSION_CHECK=1 \
    PIP_NO_CACHE_DIR=1

RUN python -m venv /opt/venv
ENV PATH="/opt/venv/bin:$PATH"

COPY requirements.txt .

# O secret "extra_ca" é opcional: permite build atrás de proxy/antivírus que intercepta TLS.
RUN --mount=type=secret,id=extra_ca \
    if [ -s /run/secrets/extra_ca ]; then \
      cat /etc/ssl/certs/ca-certificates.crt /run/secrets/extra_ca > /tmp/ca.pem && export PIP_CERT=/tmp/ca.pem; \
    fi; \
    pip install -r requirements.txt

# ---------- runtime: só o venv + código, usuário não-root ----------
FROM python:3.12-slim

ENV PYTHONDONTWRITEBYTECODE=1 \
    PYTHONUNBUFFERED=1 \
    PATH="/opt/venv/bin:$PATH"

# home criado: o gunicorn 25+ grava o socket do control server em $HOME
RUN useradd --uid 10001 --create-home --shell /usr/sbin/nologin app

WORKDIR /app
COPY --from=build /opt/venv /opt/venv
COPY *.py ./

USER 10001
EXPOSE 8083

# gthread: 2 processos x 4 threads (clientes boto3 são thread-safe)
CMD ["gunicorn", "--bind", "0.0.0.0:8083", "--workers", "2", "--threads", "4", "--graceful-timeout", "20", "wsgi:app"]
