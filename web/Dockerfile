# syntax=docker/dockerfile:1

# ---------- build: testes + bundle estático ----------
FROM node:24-alpine AS build

WORKDIR /app
COPY package.json package-lock.json ./

# O secret "extra_ca" é opcional: permite build atrás de proxy/antivírus que intercepta TLS.
RUN --mount=type=secret,id=extra_ca \
    if grep -q "BEGIN CERTIFICATE" /run/secrets/extra_ca 2>/dev/null; then \
      export NODE_EXTRA_CA_CERTS=/run/secrets/extra_ca; \
    fi; \
    npm ci --no-audit --no-fund

COPY . .
RUN npm test && npm run build

# ---------- runtime: nginx sem root servindo o bundle + gateway das APIs ----------
FROM nginxinc/nginx-unprivileged:1.31-alpine

# A imagem oficial costuma atrasar correções do Alpine: atualiza os pacotes
# e remove o curl (não usado em runtime). Depois volta ao usuário sem privilégios.
USER root
# muda a cada build do CI: força o apk upgrade abaixo a rodar de novo (sem cache velho)
ARG APK_REFRESH=local
RUN apk upgrade --no-cache && \
    apk del --no-cache curl
USER 101

ENV NGINX_ENTRYPOINT_LOCAL_RESOLVERS=1 \
    NGO_UPSTREAM=http://ngo-service:8081 \
    DONATION_UPSTREAM=http://donation-service:8082 \
    VOLUNTEER_UPSTREAM=http://volunteer-service:8083 \
    WORKER_UPSTREAM=http://donation-worker:8090

COPY nginx/default.conf.template /etc/nginx/templates/default.conf.template
COPY --from=build /app/dist /usr/share/nginx/html

EXPOSE 8080
