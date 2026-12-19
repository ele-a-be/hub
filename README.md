# ele-a-be Hub

Private control plane for the ele-a-be app factory. It runs on `vps1` behind
Tailscale Serve and is the single dashboard for hosts, backups, notifications,
OpenCode Go usage, previews, agents and the knowledge base.

## Current slice (v0.1.0)

- Go backend with embedded Svelte 5 + Tailwind frontend (single binary).
- `/api/overview`: host memory/uptime/load, service states, metadata.
- `/api/usage`: OpenCode Go shared allowance meters (reads
  `/run/secrets/opencode_go_service_key`).
- `POST /api/email/test`: sends a test message through Resend from
  `alerts@ele-a-be.com` (reads `/run/secrets/resend_api_key`).
- PWA manifest + offline shell service worker.
- Tailnet-only exposure through `tailscale serve` on `vps1`; passkey auth,
  Web Push, previews, agents and the OKF knowledge base follow in later slices.

## Development

```sh
# Frontend
cd web && npm ci && npm run build

# Backend (needs web/dist)
go build -o result/bin/hub .
./result/bin/hub
```

Environment variables: `HUB_ADDR`, `HUB_DATA_DIR`, `HUB_SECRETS_DIR`,
`HUB_ALERT_EMAIL`, `HUB_FROM_EMAIL`, `HUB_ENVIRONMENT`.

## Build

```sh
nix build .#default
```
