# ele-a-be Hub

Private control plane for the ele-a-be app factory. It runs on `vps1` behind
Tailscale Serve and is the single dashboard for hosts, backups, notifications,
OpenCode Go usage, previews, agents and the knowledge base.

## Current slice (v0.19.0)

- **Sober app shell UI**: the Svelte 5 frontend runs inside a persistent
  sidebar with a contextual topbar and client-side History API router (`/`,
  `/tasks`, `/tasks/<id>`, `/apps`, `/apps/github`, `/apps/gaming`,
  `/knowledge`). GitHub/Stripe-inspired lists and detail views replace the
  stacked panels: **Overview** has 2 surfaces (status + usage, recent tasks),
  **Apps** has 3 tabs (Apps merging production apps with previews and system
  deployments, GitHub, Gaming lab), and the old `/apps/deployments` URL
  redirects to `/apps`. **Gaming** groups status + results, controls (pairing,
  single stream and matrix forms folded by default) and job history; GitHub is
  one surface. Only two sheets stay as modals (**New task** and **Settings**),
  and Settings has 2 sections (Appearance; Alerts & access including sign-out)
  opened from the single sidebar account button or the mobile topbar gear.
  There is no command palette or global key shortcut; the old `/preview.html`
  gallery and HUD fonts were removed. Self-hosted Inter + JetBrains Mono, six
  languages (`en`, `es`, `fr`, `de`, `pt`, `it`), per-device preferences in
  `hub-ui-v1`, and 44 px touch targets.
- **Task cockpit, bubbles and WebSocket**: every task now has its own URL
  `/tasks/<id>` and appears as a clickable chat-style bubble in the task list.
  The cockpit shows live status, conversation transcript, a follow-up message
  composer (reopens the same OpenCode session and workspace without re-running
  auto-merge unless explicitly requested), pending forms/permissions, PR/preview
  links, cancel/retry, and project module widgets/actions (module links sit in
  the header and recent jobs fold into a disclosure). `POST
  /api/tasks/{id}/messages` and `POST /api/tasks/{id}/retry` back the new
  actions; task completion notifications point to `/tasks/<id>`. `GET /api/ws`
  is an authenticated WebSocket that pushes `task.updated` and `module.job`
  events; the cockpit reconnects automatically and falls back to 8 s polling.
  A sticky task switcher stays under the topbar while scrolling the
  conversation: its toggle expands an inline searchable task panel (no
  popover or drawer overlay), backed by `GET /api/tasks`. The cockpit rail
  keeps one summary card (answer, review, links, plan CTA) plus foldable
  details.
- **Declarative project modules**: repositories can add
  `.ele-a-be/panel.json` to declare status command, widgets (`cards`, `metrics`,
  `table`, `markdown`) and allowlisted actions (`params` select/text/number/
  boolean, timeouts, `dangerous` confirmation). Hub validates the manifest,
  executes commands through the task worker in the task workspace, caches
  status briefly, persists action jobs in `/var/lib/hub/module-jobs.json`, and
  falls back to the generic cockpit when no manifest exists. Gaming is the
  first module (`gaming/.ele-a-be/panel.json`).

- **Gaming lab panel (mobile-first)**: authenticated `GET /api/gaming/status`
  aggregates towerd (VM/busy/GPU), host rotation (Vibepollo/Rubylight
  services, processes, active session, paired clients and exposed apps), TV
  ADB/WireGuard/ping/client versions and the latest benchmark runs/summary.
  `POST /api/gaming/jobs` validates an allowlisted action (`preflight`,
  `tv_ensure`, `tv_network`, `host_activate`, `host_configure`, `host_backup`,
  `restore_hosts`, `pair`, `cleanup`, `stream_run`, `matrix_run`) and executes
  it through the laptop worker on `cl4nk` using the same
  `cli-anything-gaming` harness as the agent; one job runs at a time, history
  is persisted in `/var/lib/hub/gaming-jobs.json`, and stream/matrix completion
  sends Web Push. The **Gaming lab** panel exposes live cards, host/client
  controls, pairing, single-cell and matrix forms and expandable job output.
  Config: `HUB_GAMING_WORKER_ID` (`laptop`), `HUB_GAMING_REPO_DIR`
  (`/home/lucas/src/gaming`), `HUB_GAMING_CLI`
  (`/home/lucas/.local/share/ele-a-be/gaming-venv/bin/cli-anything-gaming`).

- **Flash-only automation model**: DeepSeek V4.1 Flash (`deepseek-v4.1-flash`,
  `variant: "max"`) through `opencode-go` for Plan, Build, reviewer and
  knowledge-capture sessions. The DeepSeek V4 Pro option and model selector
  were removed because the OpenCode Go account does not include Pro.
- **Workspaces v2**: managed repos are cloned on demand under
  `/home/lucas/ele-a-be/<slug>` (generic workspace `/home/lucas/ele-a-be`).
  `/api/repos` exposes the managed repository registry (seeded from
  `HUB_MANAGED_REPOS`, default `app-template,hub,nixos,knowledge`); task
  creation takes `repo` (`auto`, `generic` or a slug/owner/name) instead of a
  raw path. Build tasks get a fresh `agent/<task-id>` branch; Plan tasks stay
  read-only. `POST /api/repos` creates a new app repository from
  `app-template` with the GitHub App (admin token) and can queue its Build
  task from a completed plan (`from_plan_id`). `POST /api/internal/repos` on
  the deploy listener exposes the same creation to trusted tooling.
- **GitHub App tokens**: installation tokens are minted with the App private
  key (`/var/lib/hub/github-app.json`, 0600), cached until expiry and scoped
  per task (contents/workflows write for the task repo + knowledge). The Hub
  holds PR/merge tokens for orchestration and never exposes them to workers;
  workers receive short-lived repo-scoped tokens through a git credential
  helper file written before each task. Installations are resolved from
  `/app/installations`. Required App permissions: `contents`, `pull_requests`,
  `workflows`, `administration` (write) and `actions`, `checks`, `metadata`
  (read). The read-only GitHub MCP proxy requires `github_mcp_token`
  (`POST /api/github/mcp` on the deploy listener) and forwards only read-only
  tools/toolsets with a downscoped token.
- **Plan mode forms**: OpenCode's Form API (`/api/session/{id}/form`) is
  polled for Plan tasks; pending questions are persisted on the task
  (`pending_form`, `form_history`), notified once via Web Push + email
  (`Plan task needs answers`), answered or skipped from the mobile-first
  task UI, and never block Build tasks (the default permission for `question`
  is deny; only the Plan agent allows it). Plan tasks may ask unlimited
  rounds. Completed plans expose **Create build task from this plan** and,
  when the plan contains a fenced `app-spec` JSON block, **Create app & build
  task**.
- **Automated delivery pipeline** (`HUB_AUTOMATION_ENABLED`, default true):
  after a Build session finishes, the Hub commits/pushes remaining changes,
  creates a PR with the GitHub App, waits for all commit checks and (for app
  repos) a healthy preview deployment, runs a read-only `reviewer` agent
  session (Flash max) plus security checklist, sends CI/review failures back
  to the session for bounded fixes (`HUB_AUTOMATION_MAX_FIX_ATTEMPTS`,
  default 2), squash-merges on success, waits for the production deployment
  to become healthy and notifies with PR/preview/production links. After
  success it runs a knowledge-capture session on `ele-a-be/knowledge`
  (`HUB_KB_CAPTURE_ENABLED`, default true) that lints, commits and pushes.
  Stages are persisted (`stage`, `head_sha`, `merge_sha`, `review_*`, `kb_*`).
- **Maintenance loop**: every 5 minutes the Hub merges open Dependabot pull
  requests in managed repositories (including the template repository) once
  all commit checks are green (squash merge via the App token, Web Push +
  email on merge), and every 6
  hours prunes clean merged `.worktrees` entries older than 2 days and clean
  repository clones unused for 14 days on idle heavy workers (never dirty,
  unpublished or active work). App dependencies are kept current by
  Dependabot (`.github/dependabot.yml` in template/hub/nixos) through the same
  checks gate.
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
  1-minute load, only generic `/home/lucas/ele-a-be` workspace), `tower-worker` (kind
  `heavy`), `laptop` (kind `laptop`). Task `worker_class` is `auto` (generic
  `/home/lucas/ele-a-be` → light, repo subdirs → heavy), `light`, or `heavy`; light
  tasks try VPS → tower → laptop, heavy tasks skip VPS; one task per worker.
  Worker health checks run in parallel. When no eligible worker is online a
  queued task is marked once (`queued_notified_at`) and Web Push + email
  notifications are sent. Task completion/failure notifications now include
  email as well as Web Push.
- **Apps registry panel + deploy notifications**: `GET /api/apps` returns one
  summary per production app (repo/name, URL, status, health, current
  SHA/ref/image, last 10 revisions, rollback target, preview count, ports and
  timestamps), rendered on the **Apps** tab together with previews and folded
  system deployments. Production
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
  `DELETE /api/deployments/{id}`; UI: the **Deployments** section under the
  Apps tab with preview open/delete, credentials, errors and folded system
  deployment rollbacks.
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
  (`deepseek-v4.1-flash`, variant `max`) through `opencode-go`; agents
  `build`/`plan` plus the custom read-only `reviewer`; managed workspace paths
  under `/home/lucas/ele-a-be` resolved from the repository registry.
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

## Maintenance loop

The Hub runs automatic maintenance in `maintenance.go`:

- Every 5 minutes it squash-merges open Dependabot pull requests in managed
  repositories (including `app-template`) once all commit checks pass.
- Every 6 hours it prunes clean merged `.worktrees` entries older than 2 days
  and clean repository clones unused for 14 days on idle heavy workers.
- Dirty or unpublished work is never touched.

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
