# syntax=docker/dockerfile:1

# ---------- build: binários estáticos (api + worker) ----------
FROM golang:1.26-alpine AS build

WORKDIR /src

COPY go.mod go.sum ./

# O secret "extra_ca" é opcional: permite build atrás de proxy/antivírus que intercepta TLS.
RUN --mount=type=secret,id=extra_ca \
    if grep -q "BEGIN CERTIFICATE" /run/secrets/extra_ca 2>/dev/null; then \
      cat /etc/ssl/certs/ca-certificates.crt /run/secrets/extra_ca > /tmp/ca.pem && export SSL_CERT_FILE=/tmp/ca.pem; \
    fi; \
    go mod download

COPY . .
# VERSION (sha do commit, passado pelo CI) vira service.version nos traces e métricas
ARG VERSION=dev
RUN CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w -X main.version=${VERSION}" -o /out/donation-service ./cmd/api && \
    CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w -X main.version=${VERSION}" -o /out/donation-worker ./cmd/worker

# ---------- runtime: distroless, sem shell, usuário não-root ----------
FROM gcr.io/distroless/static-debian12:nonroot

COPY --from=build /out/donation-service /donation-service
COPY --from=build /out/donation-worker /donation-worker

USER nonroot:nonroot
EXPOSE 8082

# API por padrão; o worker roda com: entrypoint ["/donation-worker"]
ENTRYPOINT ["/donation-service"]
