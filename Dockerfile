# syntax=docker/dockerfile:1
# ==============================================================================
# Binôme Native Container Image
# Self-contained multi-stage build: Node 22 SPA + Go 1.24 static binary + Alpine
# The build stages run on BUILDPLATFORM and cross-compile for TARGETARCH.
# ==============================================================================

ARG NODE_VERSION=22
ARG GO_VERSION=1.25
ARG ALPINE_VERSION=3.20

FROM --platform=$BUILDPLATFORM node:${NODE_VERSION}-alpine AS web-builder
WORKDIR /src/web
COPY web/package.json web/package-lock.json ./
RUN npm ci --no-audit --no-fund
COPY web/ .
RUN npm run build

FROM --platform=$BUILDPLATFORM golang:${GO_VERSION}-alpine AS go-builder
ARG VERSION=dev
ARG COMMIT=
ARG TARGETARCH
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY cmd ./cmd
COPY internal ./internal
COPY web/embed.go ./web/embed.go
COPY --from=web-builder /src/web/dist ./web/dist
RUN GOARCH="${TARGETARCH:-amd64}" CGO_ENABLED=0 go build \
      -trimpath \
      -ldflags="-s -w -X binome/internal/version.Version=${VERSION} -X binome/internal/version.Commit=${COMMIT}" \
      -o /out/binome ./cmd/binome

FROM alpine:${ALPINE_VERSION}
RUN apk add --no-cache ca-certificates tzdata && \
    addgroup -g 1000 binome && \
    adduser -u 1000 -G binome -s /bin/sh -D binome && \
    mkdir -p /data /app && chown -R binome:binome /data /app

WORKDIR /app
COPY --from=go-builder --chmod=755 --chown=binome:binome /out/binome /app/binome
COPY --chmod=644 --chown=binome:binome THIRD_PARTY_NOTICES.txt /app/THIRD_PARTY_NOTICES.txt

USER binome

VOLUME ["/data"]

ENV PORT=8080 \
    HOST=0.0.0.0 \
    DB_PATH=/data/binome.db

EXPOSE 8080

HEALTHCHECK --interval=30s --timeout=5s --retries=3 \
  CMD if [ "$ENABLE_TLS" = "true" ] || [ "$ENABLE_TLS" = "1" ]; then \
        wget --no-check-certificate -qO- https://127.0.0.1:${PORT:-8080}/api/health >/dev/null || wget -qO- http://127.0.0.1:${PORT:-8080}/api/health >/dev/null; \
      else \
        wget -qO- http://127.0.0.1:${PORT:-8080}/api/health >/dev/null || wget --no-check-certificate -qO- https://127.0.0.1:${PORT:-8080}/api/health >/dev/null; \
      fi || exit 1

ENTRYPOINT ["/app/binome"]
