# Binôme

Binôme is a web-native server management and terminal suite inspired by the MobaXterm workflow. It combines tabbed SSH terminals with SFTP path tracking, live host telemetry, in-tab RDP, configuration import, remote file editing and visual diffing, and a native SSH/SFTP Model Context Protocol (MCP) server for AI agents.

The Go binary embeds the Vue 3 SPA and uses pure-Go SQLite, so no separate frontend server or native database driver is required at runtime. It ships as a single standalone Go binary or a multi-stage Alpine container.

## Screenshot

![Binôme live SSH session with terminal, telemetry bar, SFTP browser, and saved session sidebar](docs/assets/binome-showcase.png)

Live Alpine SSH session showing a connected terminal, real-time CPU/RAM/disk/network telemetry, an OSC-7-synchronized SFTP browser, and saved-session sidebar.

## Quick Start

### Run with Docker Compose

**Deploy with Prebuilt Image**

The easiest and fastest way to deploy Binôme is by using the public multi-architecture image (`linux/amd64` and `linux/arm64`). 

Create a `docker-compose.yaml` file with the following configuration:

```yaml
services:
  binome:
    image: ghcr.io/sboka/binome:latest
    container_name: binome
    restart: unless-stopped
    ports:
      - "8080:8080"
    environment:
      - PORT=8080
      - HOST=0.0.0.0
      - DB_PATH=/data/binome.db
      # Authentication is enabled by default; bootstrap credentials are printed once in docker logs.
      # Optional static authentication:
      # - AUTH_USER=admin
      # - AUTH_PASSWORD=changeme
      # - AUTH_DISABLED=false
      # Optional encryption-at-rest key override:
      # - BINOME_SECRET_KEY=
      # Optional TLS:
      # - ENABLE_TLS=true
      # - TLS_CERT=/data/cert.pem
      # - TLS_KEY=/data/key.pem
    volumes:
      - binome_data:/data

volumes:
  binome_data:
```

Then pull and start the published image:

```bash
docker compose pull
docker compose up -d
```

**Build from Source** 

```bash
git clone https://github.com/sboka/binome.git
cd binome
docker compose up -d --build
```

The repository compose file builds a local image tagged `ghcr.io/sboka/binome:latest` and publishes container port `8080` on host port `8080`.


## Access & Authentication

- Binôme listens on `PORT` (default `8080`).
- Default browser URL: `http://<server-ip>:8080`.
- HTTPS URL `https://<server-ip>:8080` is available only when `ENABLE_TLS=true`. With both `TLS_CERT` and `TLS_KEY` supplied, Binôme uses those PEM files; otherwise it generates an ephemeral self-signed certificate.
- If host port mapping differs (for example `8443:8080`), use the host-published port in browser and MCP URLs; the container still listens on `8080`.
- Authentication is enabled by default. On a fresh install, bootstrap credentials are generated, stored as a bcrypt hash, and printed once in `docker logs`; save them immediately because later starts do not print them.
- Static Basic Auth can be configured with `AUTH_PASSWORD` and optionally `AUTH_USER` (defaults to `admin`). `AUTH_DISABLED=true` disables authentication for deployments behind an authenticating reverse proxy and logs a startup warning.
- `/api/health` is always unauthenticated for container health probes.

## AI Agent Integration (MCP)

Binôme provides a native SSH/SFTP MCP server with these transports:

- **Server-Sent Events:** `GET /mcp/sse`
- **Streamable HTTP:** `POST /mcp`
- **Stdio:** `binome mcp`, `binome -mcp-stdio`, `MCP_STDIO=true`, or `docker exec -i binome /app/binome mcp`

Default SSE client configuration:

```json
{
  "mcpServers": {
    "binome-ssh": {
      "url": "http://<server-ip>:8080/mcp/sse?token=<api-token>"
    }
  }
}
```

Use `https://` in MCP URLs only when `ENABLE_TLS=true`. Replace `8080` with the host-published port if the mapping is remapped. Use an API token with the required scopes, or omit the token query parameter only when authentication is disabled.

Stdio through Docker:

```json
{
  "mcpServers": {
    "binome-ssh": {
      "command": "docker",
      "args": ["exec", "-i", "binome", "/app/binome", "mcp"]
    }
  }
}
```

The container name must match the running Binôme container. SSE token propagation, permission scopes, and the complete tool reference are documented in the full reference.

## Configuration & Security

Important settings include `PORT`, `HOST`, `DB_PATH`, `ENABLE_TLS`, `TLS_CERT`, `TLS_KEY`, `AUTH_USER`, `AUTH_PASSWORD`, `AUTH_DISABLED`, `MCP_STDIO`, `MCP_READ_ONLY`, `MCP_ALLOW_DANGEROUS`, `MCP_MAX_TRANSFER_BYTES`, `BINOME_SECRET_KEY`, and `BINOME_SECRET_KEY_FILE`.

Credentials stored in SQLite are encrypted at rest with AES-256-GCM. Dangerous-command guardrails are enabled by default and tool invocations are persisted in the SQLite audit log. See the full reference for environment defaults, API token scopes, encryption-key resolution, CLI flags, and security behaviors.

## Documentation

Full reference documentation covering features, all 24 MCP tools, REST API endpoints, configuration variables, CLI flags, architecture, verification commands, and CI/CD publishing:

- [`docs/FULL_REFERENCE.md`](docs/FULL_REFERENCE.md)

## AI-assisted development

This project is developed using AI-assisted workflows.

## License

MIT. See [`LICENSE`](LICENSE) and [`THIRD_PARTY_NOTICES.txt`](THIRD_PARTY_NOTICES.txt).

> MobaXterm is a trademark of Mobatek; Binôme is an independent project not affiliated with or endorsed by Mobatek.
