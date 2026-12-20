# ele-a-be Hub

Private control plane for the ele-a-be app factory. It runs on `vps1` behind
Tailscale Serve and is the single dashboard for hosts, backups, notifications,
OpenCode Go usage, previews, agents and the knowledge base.

## Current slice (v0.15.2)

- Go backend with embedded Svelte 5 + Tailwind frontend (single binary).
- Dashboard resilience: `/api/usage` caches successful upstream replies for
  60 s and serves cached data up to 15 min on upstream failures so multiple
  tabs do not trigger 502 storms; the Svelte app loads overview, usage and
  push independently (`Promise.allSettled`), keeps previous values on
  transient errors, retries a failed overview after 3 s, and no longer reports
  a usage/push error as an Overview network error or shows a fake `0.1.0`
  version fallback.
- GitHub App manifest fix: `default_events` only includes
  `push`, `pull_request`, `workflow_run`; `installation` and
  `installation_repositories` are rejected by GitHub's manifest validator
  and are handled by the webhook receiver if delivered.
- **GitHub App integration**: manifest creation flow (`POST /api/github/app/manifest`,
  `GET /github/app/callback`) stores App credentials in
  `/var/lib/hub/github-app.json` mode 0600; public `POST /api/github/webhook`
  on the deploy listener verifies HMAC-SHA256 signatures and records the last
  100 push/pull_request/workflow_run/installation events in state; admin APIs
  `GET /api/github/status` and `GET /api/github/events` feed the new GitHub
  App panel (create button, install/settings links, recent events).
- **Deploy API hardening**: GitHub Actions OIDC authentication on the public
  deploy listener (issuer `https://token.actions.githubusercontent.com`,
  audience `ele-a-be-hub`, RS256 JWKS cached; repository claim must match the
  requested repo; shared Bearer deploy token remains accepted as fallback).
  Per-client-IP token-bucket rate limiting on `/api/*` (`HUB_RATE_LIMIT_RPS`
  default 10, `HUB_RATE_LIMIT_BURST` default 40, HTTP 429 + Retry-After) and
  audit logs with client IP/status/duration for deploy/MCP requests.
- **Multi-tier worker routing**: workers are configurable in preference
  order: `vps-local` (kind `light`, resource-gated on host MemAvailable and
  1-minute load, only generic `/home/lucas` workspace), `tower-worker` (kind
  `heavy`), `laptop` (kind `laptop`). Task `worker_class` is `auto` (generic
  `/home/lucas` → light, repo subdirs → heavy), `light`, or `heavy`; light
  tasks try VPS → tower → laptop, heavy tasks skip VPS; one task per worker.
  Worker health checks run in parallel. When no eligible worker is online a
  queued task is marked once (`queued_notified_at`) and Web Push + email
  notifications are sent. Task completion/failure notifications now include
  email as well as Web Push.
- **Apps registry panel + deploy notifications**: `GET /api/apps` returns one
  summary per production app (repo/name, URL, status, health, current
  SHA/ref/image, last 10 revisions, rollback target, preview count, ports and
  timestamps), rendered as an **Apps** panel above deployments. Production
  deploys also send Web Push + Resend email notifications on success
  (`Deployed: <host>`) and failure (`Deploy failed: <host>`, including
  rollback/previous-version state) using the shared alert channel.
- **Production revision history and explicit rollback**: successful
  production deploys keep the last 10 distinct revisions (`revisions` on the
  deployment record; legacy records are seeded with their active image on the
  next deploy). `POST /api/deployments/{id}/rollback` (admin passkey session)
  redeploys the most recent different revision through the same blue/green
  flow, moving it to the active end of history; failures leave the active
  record/container untouched. The deployments panel shows a rollback button
  with the previous revision label and the revision count.
- **Production health monitoring**: every `HUB_HEALTH_INTERVAL_SECONDS`
  (default 60) the Hub probes `http://127.0.0.1:<port>/healthz` for running
  production deployments. After `HUB_HEALTH_FAILURE_THRESHOLD` (default 2)
  consecutive failures the record becomes `health: unhealthy` and Web Push +
  email alerts are sent; recovery sets `health: healthy` and sends a recovery
  notification. The deployments panel shows health badges/errors; previews
  are not monitored.
- **True blue/green production deploys**: the existing production record now
  stays active and routed while the replacement container pulls, starts and
  passes `/healthz` on a fresh port. Only after that does the record switch,
  followed by removal of the old container. On pull/start/health failure the
  new container is removed and the old record/container are untouched (the
  record and its port stay stable for the API caller). Deploy operations are serialized
  with a mutex; unit tests cover switch timing, rollback on health/pull
  failure, first-deploy success/failure.
- **Knowledge base automation**: `GET /api/kb/lint` (admin session) validates
  frontmatter, required metadata, internal Markdown links, project index
  coverage, log headings and obvious accidental secrets; the Knowledge panel
  shows a lint badge with expandable issues. `POST /api/kb/mcp` on the deploy
  listener is a token-authenticated (Bearer `kb_mcp_token`) read-only MCP
  server over Streamable HTTP exposing `kb_search`, `kb_get`, `kb_list` and
  `kb_lint` tools for worker agents.
- **Preview cleanup**: every `HUB_CLEANUP_INTERVAL_SECONDS` (default 600) the
  deploy manager removes preview deployments older than
  `HUB_PREVIEW_TTL_HOURS` (default 72), kills their containers, deletes their
  records and prunes unused Docker images (`docker image prune -af --filter until=24h`).
  Production deployments are never removed by the TTL job.
- **Production deployments**: `POST /api/deployments/production` on the deploy
  listener (same Bearer token) targets `<repo>.apps.ele-a-be.com` and uses a
  blue/green replacement: the new container starts on a fresh port while the
  old one keeps serving; after `/healthz` passes, the record/port switch and
  the old container is removed; on any failure the new container is removed
  and the old record/container remain serving (automatic rollback). Production
  hosts bypass preview Basic auth in the proxy.
- **Previews & deployments**: authenticated deploy API on
  `HUB_DEPLOY_ADDR` (`POST /api/deployments/preview`, Bearer token from
  `HUB_DEPLOY_TOKEN_FILE`) pulls a pinned `ghcr.io` image, starts a Docker
  container on a private port with memory/CPU limits, waits for `/healthz`,
  and returns `https://<repo>-<sha>.<previewDomain>`. The proxy listener on
  `HUB_PROXY_ADDR` dispatches by Host, enforces per-preview basic auth, and
  Caddy terminates TLS with on-demand certificates (`/internal/caddy/ask`
  allows known running hosts). Admin API: `GET /api/deployments`,
  `DELETE /api/deployments/{id}`; UI: **Previews & deployments** panel with
  open/delete, status, credentials and errors.
- **Knowledge base (OKF v0.3)**: reads the bundle at `HUB_KNOWLEDGE_DIR`
  (default `/var/lib/knowledge`, synced from the private `ele-a-be/knowledge`
  repo), indexes concepts in memory, exposes `GET /api/kb/search` (weighted
  title/description/tags/body search, type filter) and
  `GET /api/kb/concepts/{id}` (sandboxed to the bundle). UI: **Knowledge base**
  panel with search, type chips, concept cards and sanitized Markdown view.
- **Workers + agent tasks**: one registered worker (`tower-worker` OpenCode
  2.5.1 server, Basic auth password from
  `/run/secrets/tower_worker_opencode_password`), health checks via
  `/api/info`, a persisted FIFO task queue, one running task per worker,
  session creation/prompting through the OpenCode server API, message polling,
  completion/failure detection, Web Push notifications on completion/failure,
  cancel/interrupt and pending-permission replies. Models: DeepSeek V4.1 Flash
  (`flash`) and V4 Pro (`pro`) through `opencode-go`; agents `build`/`plan`;
  working directory restricted to `/home/lucas` and subdirectories.
- Hub UI: **Agent tasks** panel (worker status, new-task form, live task cards,
  permission buttons, cancel).
- **Passkey auth** (WebAuthn, go-webauthn): first-run passkey registration,
  passkey login, signed HttpOnly session cookies (30 days, hashed server-side),
  step-up window (10 min) and one-time pairing codes so a second device can
  register its own passkey.
- **Web Push** (VAPID, webpush-go): per-device subscriptions, test push,
  service-worker `push`/`notificationclick` handlers. VAPID keys live in
  `/var/lib/hub/state.json` (0600).
- `/api/overview`: host memory/uptime/load and service states (auth required).
- `/api/usage`: OpenCode Go shared allowance meters (reads
  `/run/secrets/opencode_go_service_key`).
- `POST /api/email/test`: sends a test message through Resend from
  `alerts@ele-a-be.com` (reads `/run/secrets/resend_api_key`).
- PWA manifest + PNG icons + offline shell service worker.
- Tailnet-only exposure through `tailscale serve` on `vps1`; previews, agents
  and the OKF knowledge base follow in later slices.

Security notes: `/api/health` and the auth begin/status endpoints are public
inside the tailnet; everything else requires a passkey session. Pairing codes
are single-use, expire after 10 minutes and require a fresh passkey step-up to
mint. Sessions are revoked on logout; credentials and sessions are persisted
in `/var/lib/hub/state.json` (mode 0600, owned by `hub`).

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
