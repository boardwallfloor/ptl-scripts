# Memos + Actual Budget on faris — installation plan

**Date:** 2026-12-26
**Server:** `faris` (`43.173.28.57`, Layerbeat, Ubuntu 26.04, 2 vCPU / 4 GB RAM / 60 GB SSD)
**Scope:** Memos (notes), Actual Budget (personal finance sync server). OpenCode is shelved; Umami is already deployed.

## Current state

- Docker 29.1.3 / Compose 2.40.3, Caddy v2.11.9 on public 80/443.
- Running: observability (ntfy, Beszel hub+agent, Uptime Kuma 2.5.13), Umami 3.5.1 + Postgres 15.
- Native app: invcli + ubuntu cron. DNS on Cloudflare (`boardwallfloor.cloud`), all faris records are DNS-only TTL 300.
- Available before deployment: ~2.6 GiB RAM, 2 GiB swap, 45 GiB disk; no listeners on 5006 or 5230.
- `observability/render.py` still only renders ntfy Caddyfile; live Caddyfile is the source of truth (also includes invoice, umami). Back up before edits.

## Topology

| App | Image | Host bind | Data | Public URL |
| :--- | :--- | :--- | :--- | :--- |
| Memos | `neosmemo/memos:26.11.3` | `127.0.0.1:5230` | `/opt/memos/data:/var/opt/memos` | `https://memos.boardwallfloor.cloud` |
| Actual Budget | `actualbudget/actual-server` (pinned tag@digest) | `127.0.0.1:5006` | `/opt/actual/data:/data` | `https://budget.boardwallfloor.cloud` |

- Cloudflare DNS-only A records (`memos`, `budget`) → `43.173.28.57`, TTL 300; Caddy obtains Let's Encrypt certs via TLS-ALPN-01.
- Caddy site blocks appended after backing up `/etc/caddy/Caddyfile`; simple `reverse_proxy 127.0.0.1:<port>` (Caddy handles WebSockets/streaming).
- Memory caps: Memos `256m`, Actual `512m`; restart `unless-stopped`; TZ `Asia/Jakarta`.

## Memos configuration

- `/opt/memos/docker-compose.yml`
- `/opt/memos/data/` owned by container UID `10001`.
- `/opt/memos/config/instance.json` (mounted read-only at `/etc/memos/config`) declarative bootstrap:
  - instance access **PRIVATE**
  - `disallowUserRegistration: true`, password auth allowed
  - bootstrap admin `admin` (role `ADMIN`, displayName `Administrator`) with password from Docker secret `${file:/run/secrets/memos_admin_password}`
  - lifecycle `preventDestroy: true`, `writeOnlyVersion: 1`
- Secret file `/opt/memos/secrets/memos_admin_password` (mode 600, readable by UID 10001) sourced from local credential store key `MEMOS_ADMIN_PASSWORD`.
- Env: `MEMOS_PORT=5230`, `MEMOS_DRIVER=sqlite`, `MEMOS_INSTANCE_URL=https://memos.boardwallfloor.cloud`.
- Validate first with `docker compose run --rm memos config validate`; then `up -d`.

## Actual Budget configuration

- `/opt/actual/docker-compose.yml`
- `/opt/actual/data/` mounted at `/data` (Actual stores `server-files/account.sqlite` + `user-files/`).
- Env: `ACTUAL_PORT=5006`, `ACTUAL_HOSTNAME=0.0.0.0`, `ACTUAL_DATA_DIR=/data`, `TZ=Asia/Jakarta`.
- On first run, Actual prompts for a server password; initialize it **through an SSH tunnel before routing public traffic**, using a strong password from local credential key `ACTUAL_SERVER_PASSWORD`. If there is an API endpoint for first password setup, use it; otherwise UI setup via tunnel. Keep port loopback-only until initialized.
- Reverse proxy via Caddy; do not duplicate COOP/COEP headers (Actual sets them).

## Monitoring & backups

- Add Uptime Kuma HTTP monitors for `memos` and `budget` (public health/root endpoints) through the existing Uptime Kuma API or DB/script; confirm active + UP beats.
- Add Beszel container monitoring automatically covers new containers; add Docker healthchecks where the image supports it.
- Add daily backup coverage: new `apps-backup.timer/service` (or per-app like `umami-backup`) archiving `/opt/memos` config/secrets/data and `/opt/actual/data` (SQLite/consistent copy) to `/var/backups/apps/` with 14-day retention, pinging a Uptime Kuma Push monitor; wire `OnFailure=notify-failure@%N.service`.
- Verify backup archive created and push monitor receives heartbeat.

## Verification checklist (results — deployed 2026-12-26 21:42–21:46 WIB)

- [x] DNS `memos`/`budget` A resolve to 43.173.28.57 from 1.1.1.1 (Cloudflare DNS-only TTL 300; record ids `1d4ef5b30ec2d987fcb022662f37cf80`, `444a4093fe98ebfafc6a1d0028a0ef84`).
- [x] Memos HTTPS 200 with Let's Encrypt cert (CN `memos.boardwallfloor.cloud`, expires 2027-03-26); `POST /api/auth/signin` with `{"passwordCredentials":{"username":"admin","password":...}}` → 200 user `admin` role `ADMIN`, token present, authenticated `/api/memos` 200; anonymous `/api/memos` → 401; declarative config applied (`ACCESS=PRIVATE`, `disallowUserRegistration=true`, admin bootstrapped, log `applied configuration ... serial=1`).
- [x] Actual HTTPS 200, Let's Encrypt cert (CN `budget.boardwallfloor.cloud`, expires 2027-03-26); `/health` → `{"status":"UP"}`; `/account/bootstrap` → 200, `needs-bootstrap` bootstrapped true, `/account/login` → 200 token present; port `127.0.0.1:5006` only.
- [x] Restart persistence: apps-backup test stopped/restarted both stacks; Memos + Actual came back healthy, login/auth still succeeds, admin/config persisted.
- [x] Kuma monitors active/UP: `memos health` (200 OK), `actual budget health` (200 OK), `apps-backup` (`apps-backup-ok`); Beszel latest container_stats includes `memos` and `actual-server` (plus 6 other containers).
- [x] `apps-backup.timer` enabled (next ~03:52 WIB); manual run `service_result=success exit=0`, archive `/var/backups/apps/apps-20261226-214551.tar.gz` (mode 600), Kuma push heartbeat UP; `app` memory 19.5 MiB Memos / 58.4 MiB Actual; host 2.4 GiB available / 45 GiB free.
- [x] Loopback ports only (`127.0.0.1:5230`, `127.0.0.1:5006`); public ports remain 22/80/443.
- [x] Docs updated: AGENTS current state, history, LESSONS.

## Access

- Memos: `https://memos.boardwallfloor.cloud` — username `admin`, password local secret `MEMOS_ADMIN_PASSWORD`.
- Actual Budget: `https://budget.boardwallfloor.cloud` — server password local secret `ACTUAL_SERVER_PASSWORD` (single-user mode; create budget in Actual client/web).
- Operations: `/opt/memos/docker-compose.yml`, `/opt/actual/docker-compose.yml`; backups via `apps-backup.timer` (03:50 Asia/Jakarta) → `/var/backups/apps/` (14 days).
