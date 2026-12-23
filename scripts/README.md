# scripts/ — reusable project capabilities

Check this folder (and the table below) **before writing new automation**. Every reusable helper script lives here, never only in `/tmp` or in an agent's shell history.

### Rules for agents

- Put any new reusable script in `scripts/`, make it executable (`chmod +x`), start with the proper shebang, and add a short header comment covering purpose, usage and requirements.
- If you built a useful helper in `/tmp` (or an ad-hoc command), promote it here before finishing; do not leave it in `/tmp`.
- Use repo-relative paths (`$(dirname "$0")/..`) in scripts so they work from any working directory.
- Register every new script in this README **and** in the capability table in `AGENTS.md` (purpose + typical invocation), and mention it in `docs/history/YYYY-MM-DD.md`.
- Never hardcode secrets; read them from `~/.config/catalog/secrets/` via `scripts/credentials.sh` or environment variables.

## Capability index

| Script | What it does | Typical use | Runs where |
| :--- | :--- | :--- | :--- |
| [`e2e.sh`](e2e.sh) | Builds the baseline `catalog` binary (`-tags nodynamic`), seeds a fresh temp DB, starts a server on `:8091` (override with `PORT=`) with `APP_PAGE_SIZE=9`, runs the Playwright suite, cleans up, and always prints a final `==> E2E STATUS: PASS` / `FAIL (exit N)` line (including early failures). | `./scripts/e2e.sh` · `PORT=8095 ./scripts/e2e.sh` | Local (repo) |
| [`credentials.sh`](credentials.sh) | Per-secret store under `~/.config/catalog/secrets/` (dir 700, files 600): `init`, `set`, `get`, `list`, `delete`, `import`, `export`, `path`. | `./scripts/credentials.sh set KEY` (hidden prompt) · `./scripts/credentials.sh export /tmp/catalog.env` | Local/controller |
| [`catalog-maintenance.sh`](catalog-maintenance.sh) | Server-side weekly maintenance: loads `/etc/catalog/catalog.env`, runs `catalog prune` (old raw analytics events) and `catalog cleanup` (orphan media). | installed as `/usr/local/bin/catalog-maintenance` by `catalog-maintenance.timer` | VPS / systemd |
| [`catalog-media-backup.sh`](catalog-media-backup.sh) | Server-side `rclone sync` of `/var/lib/catalog/media` to Cloudflare/B2 R2 bucket; tested with Backblaze B2. | installed as `/usr/local/bin/catalog-media-backup` by `catalog-media-backup.timer` | VPS / systemd |
| [`load-test.mjs`](load-test.mjs) | Zero-dependency Node.js read-only HTTP load generator: weighted GET path mix, staged concurrency, per-stage RPS/latency percentiles (p50/p75/p90/p95/p99/max)/status/error/throughput stats, optional JSON output. | `node scripts/load-test.mjs --base-url https://demo-catalog.boardwallfloor.cloud --mix "/=30,/produk=25,/healthz=10" --stages "1:5,5:8,10:8" --out results.json` | Local controller → public URL |
| [`loadtest.go`](loadtest.go) | Single-file stdlib Go load generator with the same flags as `load-test.mjs`, plus `--connect-addr` for VPS-local loopback tests (full Caddy+TLS+app path without client/network bottleneck). | `CGO_ENABLED=0 go build -trimpath -o /tmp/opencode/loadtest scripts/loadtest.go && /tmp/opencode/loadtest --base-url https://demo-catalog.boardwallfloor.cloud --connect-addr 127.0.0.1:443 --mix "/=30,/produk=25,/healthz=10" --stages "10:8,25:8"` | Local controller or temp copy on VPS |
| [`loadtest-summary.py`](loadtest-summary.py) | Derives `summary-stages.csv` (per warmup/stage rps, MiB/s, latency percentiles, statuses) and `summary-monitors.csv` (per monitor min/avg/p95/max CPU, load, memory, RSS, connections) from a raw load-test results directory. Stdlib only. | `python3 scripts/loadtest-summary.py docs/load-tests/<date>/raw` | Local controller |
| [`vps-monitor.py`](vps-monitor.py) | One-second CSV sampler on a Linux host: CPU% from `/proc/stat`, load1, memory used/available, RSS for catalog/caddy/litestream, established TCP connections on 443/8080. Stdlib only. | `ssh root@HOST 'python3 - --duration 60' < scripts/vps-monitor.py > monitor.csv` | On target VPS (streamed over SSH) |
| [`security-check.sh`](security-check.sh) | Deployment security verification: effective SSH hardening, fail2ban, UFW, systemd sandboxing/runtime NoNewPrivs, file permissions, Caddy header stripping, HTTPS/CSP/HSTS/CORP headers, TLS floor/cert, admin auth gate, traversal probes, B2 privacy, and local security regression tests. Invoked automatically by Ansible post_tasks. | `./scripts/security-check.sh` (optional `--skip-code-tests`, `--base-url URL`) | Local controller → VPS |
| [`../ansible/`](../ansible/README.md) | Declarative VPS deployment (base + catalog roles, Caddy/Litestream/rclone/seed); reads secrets from the local credential store. | `cd ansible && ansible-playbook playbooks/site.yml --check --diff` | Controller → VPS |
| [`../html-static/start.sh`](../html-static/README.md) | Idempotent preview launcher for the `html-static` design studies (Hub + both pages, `/healthz`, `flock`). | `cd html-static && ./start.sh` / `./stop.sh` | Local |
| [`../cloudflare-pages/`](../cloudflare-pages/README.md) | `npm run build` / `npm test`: builds and contract-tests the self-contained Pages `_worker.js` bundles. | `cd cloudflare-pages && npm run build && npm test` | Local |
