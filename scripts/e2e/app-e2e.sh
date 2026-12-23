#!/usr/bin/env bash
# L3/L4/L5 runner: binome-e2e app container on e2e-net.
# Requires dist/binome-amd64 (build via repo instructions first).
set -euo pipefail
E2E_PORT="${E2E_PORT:-8081}"

docker network create -d root e2e-net 2>/dev/null || true

docker build -t binome-e2e-img -f - . <<EOF
FROM alpine:3.20
COPY dist/binome-amd64 /app/binome
RUN mkdir -p /data
ENTRYPOINT ["/app/binome"]
EOF

docker stop binome-e2e 2>/dev/null || true
docker rm -f binome-e2e 2>/dev/null || true
docker volume rm binome_e2e_data 2>/dev/null || true

docker volume create binome_e2e_data
docker run -d --name binome-e2e --network e2e-net \
  -p "${E2E_PORT}:8080" -v binome_e2e_data:/data \
  binome-e2e-img

echo "app: http://127.0.0.1:${E2E_PORT}  (bootstrap password: docker logs binome-e2e)"
