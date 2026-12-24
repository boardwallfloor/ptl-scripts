# AGENTS.md — citytop memory & working guide

This file is the entry point for every agent session in this repo. Read it first, then read the two living memory files:

- [`docs/history/`](docs/history/) — what has been built/changed, in order, with dates and verification results. One Markdown file per day: `docs/history/YYYY-MM-DD.md`.
- [`docs/LESSONS.md`](docs/LESSONS.md) — durable constraints, pitfalls, and performance lessons to respect going forward.

**Maintenance rule:** when you finish non-trivial work, append a dated entry to `docs/history/YYYY-MM-DD.md` (create the file for today if it does not exist). When you learn a non-obvious constraint (query cost, CSP issue, deploy quirk, test trap), append it to `docs/LESSONS.md`. Keep both factual, concise, and free of secrets.

## Execution conventions (user instruction, 2026-12-23)

- **Every shell command runs in the background.** Always pass `background: true` to the shell tool; do not judge whether a command is short or long, and do not run anything in the foreground. Read the result from the completion notification. (User instruction, 2026-12-23: "make any command into background, no need to check if it's under some threshold.")
- **Never poll a running background command.** Do not run `sleep`/`tail`/`ps` watch loops while waiting; launch the command once and end the turn or do unrelated work. The harness resumes you with the completion notification and output. Long-running scripts must end with an explicit final status line (`... STATUS: PASS`/`FAIL (exit N)`) so the completion notification is self-explanatory; `scripts/e2e.sh` already does this.
- **Never wait on a process someone else left in the foreground** (e.g. a slow deploy in a PTY): do not poll or sleep on it in the foreground. Start a background watcher instead (`background: true`, wait loop + follow-up verification), or ask the user to `Ctrl+Z; bg` in that terminal.
- **Prefer a git worktree for code work.** For any non-trivial change to the git project (Go services, scripts, templates, deploy/Ansible configs, tests), create a worktree first (`tools.opencode.worktree_create` in `execute`, then optionally `tools.opencode.session.move` to make it this session's directory) so work happens on its own branch and several sessions/tasks can run in parallel without touching the main checkout. Keep the main worktree (`/home/boardwallfloor/project/ptl`, `main`) clean; only do quick single-file edits directly in it.
- **Docs-only work is exempt.** Editing Markdown/documentation under `docs/` (plus `AGENTS.md`, history and lessons entries) does not need a worktree or branch: do it directly in the `docs/` folder of the main checkout.
- **The main checkout stays on the deployed branch (`main`).** It is the reference for what is deployed, so keep `/home/boardwallfloor/project/ptl` on `main` at all times. If you ever `git checkout` another branch there, return with `git checkout main` when you finish (verify with `git branch --show-current`).
- **Parallelize as much as possible.** Issue independent tool calls together in one block; inside `execute`, run independent async calls concurrently (`Promise.all` / `Promise.allSettled`). Batch reads/greps instead of serializing them.
- Only serialize steps that genuinely depend on each other (e.g. build → deploy → verify). When in doubt, run the independent parts concurrently and join at the dependency point.
- Typical applications here: run `go test ./...` for the services under scope concurrently, run independent E2E/smoke suites in parallel, start dev servers in the background, and fetch/read multiple files at once.

---

## Repository map

| Path | What it is |
| :--- | :--- |
| `catalog-template/` | Baseline Go service: module `citytop`, binary `catalog`. Single-binary catalog storefront (public catalog + admin + branding + static export). |
| `hungry-tiger/` | Standalone clone of the baseline for **Tandoor Tiger** (sauce theme): module `hungrytiger`, binary `hungrytiger`. |
| `aesop/` | Standalone clone of the baseline for **Aurēlia** (editorial formulations theme): module `aesop`, binary `aesop`. |
| `catalog-template-static/`, `hungry-tiger-static/`, `aesop-static/` | Generated `export-static` outputs for Cloudflare Pages. Git-ignored; rebuild, don't edit. |
| `html-static/` | Standalone HTML/CSS/JS design studies (`hungry-tiger.html`, `aesop.html`) with a stdlib preview server (`serve.py`, `start.sh`, `stop.sh`). Not the Go apps. |
| `cloudflare-pages/` | Builds self-contained `_worker.js` Pages bundles from the two themed static exports and tests them locally. |
| `cloudflare-workers/` | Static-assets Workers configs for the same exports. **Prepared and dry-run validated, not deployed.** |
| `ansible/` | Top-level Ansible workspace for deployment infrastructure (base VPS setup, catalog service, Caddy, B2 backups, seed); see `ansible/README.md`. Secrets read from the local credential store, never committed. |
| `docs/` | README, PRD, PLAN, static-export PRD, two-service plan, screenshots, LESSONS. `docs/history/YYYY-MM-DD.md` holds per-day work logs. |
| `scripts/` | Reusable scripts and helpers; see [`scripts/README.md`](scripts/README.md) and the capability table below. Never leave reusable scripts only in `/tmp`. |
| `secrets/` | Untracked local artifact (`credentials.env.gpg`). Never commit; real secrets live in `~/.config/catalog/secrets/`. |

The original static POC was removed from the tree on 2026-12-22 and remains in git history.

## Current deployed / running state

- Live Go demo VPS (**catalog-template**, production, noindex): https://demo-catalog.boardwallfloor.cloud/ — VPS `80.43.2.76` behind **Cloudflare Free proxy/CDN** (zone `boardwallfloor.cloud` `b0920b8d21ad6714f8b35dd9c2b3fcc2`; nameservers `maxim`/`rosalyn.ns.cloudflare.com`; `demo-catalog` proxied, apex/www DNS-only direct; live app `1650b54-phase3-20261224`; cache rules (ruleset `98c42dd5d4aa4370abeae0274799d3b7`, order matters — later matching cache rule wins) cache clean query-less HTML `/`, `/produk`, `/p/*`, `/c/*` for 60 s with automatic purge on content changes (`CF_PURGE_ENABLED=true`, scoped `CLOUDFLARE_CACHE_PURGE_TOKEN` stored), edge-cache static/media 1 y, and bypass htmx headers (`has_key`), `catalog_session` cookie, query-string HTML, admin/API/go/healthz/theme/sitemap/robots/favicon; origin Caddy serves 15-year Cloudflare Origin CA cert and trusts Cloudflare IPs for real client IP). VPS has Ubuntu 26.04 LTS, Caddy v2.11.9, Litestream/rclone → Backblaze B2 `citytop-test-bucket`. Admin credentials live only in `~/.config/catalog/secrets/` (`DEMO_ADMIN_EMAIL`, `DEMO_ADMIN_PASSWORD`). Legacy `https://80.43.2.76.sslip.io` redirects here. Pre-Cloudflare load-test baseline + raw data: `docs/load-tests/2026-12-23-demo-catalog/`.
- **Personal VPS `faris`** (confirmed 2026-12-23 via the Layerbeat API: the user's own server, `vm_xjxgrbqqd3wwqhob23dmoqqmem`, https://layerbeat → `43.173.28.57`, Ubuntu 26.04, 2 vCPU / 4 GB, Jakarta, login `ubuntu`, SSH-key auth, billed from the user's credit): runs the observability stack in `observability/`. Treat it as owned/internal infrastructure, not a third-party host.
- Live static demos (Cloudflare Pages, production, noindex):
  - https://demo-template-hungry-tiger.pages.dev/ — project `demo-template-hungry-tiger`
  - https://demo-template-aesop.pages.dev/ — project `demo-template-aesop`
- Cloudflare Workers configs (`demo-template-hungry-tiger`, `demo-template-aesop` on `faris-tz.workers.dev`) are **not deployed**: Wrangler CLI has no login/token. Cloudflare account operations (zones/DNS/cache/SSL; account `feefeaaaa0d3d31549d29b1bbcb7ed08`) use the managed Cloudflare API MCP in OpenCode (`~/.config/opencode/opencode.json`, OAuth scopes expanded + `cloudflare_*` allowed).
- `html-static` preview server can be running locally on `0.0.0.0:8080` (scheduled launch 2026-12-22 17:00 WIB via automation + `at`; check `html-static/.server.pid` / `/healthz`).
- v1 working tree (2026-12-22/23 work: branding, new services, cloudflare dirs, html-static, deployment/ansible, docs, credentials tooling) was committed and pushed to `origin/main` on 2026-12-23. Keep working tree clean going forward.

## Build, run, test

All Go services require **Go ≥ 1.26**, pure Go, no CGO:

```bash
# Build (from each service directory)
CGO_ENABLED=0 go build -tags nodynamic -trimpath -o bin/<binary> ./cmd/<binary>

# Unit/integration tests — run in all three services after shared changes
go test ./...

# Baseline full browser E2E (266 checks; seeds temp DB, port 8091)
./scripts/e2e.sh

# Themed services smoke suites (start a seeded server on the port first)
cd hungry-tiger/e2e && npm install && BASE=http://127.0.0.1:8091 node smoke.mjs
cd aesop/e2e        && npm install && BASE=http://127.0.0.1:8092 node smoke.mjs
```

- Demo seeding: `./bin/<binary> seed-demo` (20 products, 4 categories, generated placeholder media). Demo credentials are fictional and must never be used in production.
- `export-static` renders through the real HTTP handlers with `httptest`, rewrites outbound CTAs, and emits a self-contained site.
- Pages bundles: `cd cloudflare-pages && npm run build && npm test`.
- HTML static studies: `cd html-static && ./start.sh`, then `BASE=http://127.0.0.1:8080 node tests/smoke.mjs` (104 checks); `./stop.sh`.
- Detailed verification logs live in `docs/two_service_implementation_plan.md`, `docs/README.md`, `cloudflare-pages/README.md`, `cloudflare-workers/README.md`, `html-static/README.md`.

### Refreshing and redeploying the demos

Always re-export with the final public origin before deploying; canonicals/OG/JSON-LD/WhatsApp links embed `-base-url`.

```bash
# from repo root
(cd hungry-tiger && ./bin/hungrytiger export-static -out ../hungry-tiger-static \
  -base-url https://demo-template-hungry-tiger.pages.dev -noindex)
(cd aesop && ./bin/aesop export-static -out ../aesop-static \
  -base-url https://demo-template-aesop.pages.dev -noindex)
(cd cloudflare-pages && npm run build && npm test)
# then publish each dist/<site>/_worker.js to its Pages project (manifest required)
```

## Script capabilities (`scripts/`)

Check `scripts/README.md` / `scripts/` **before writing a helper**. Reusable automation must live in `scripts/` (not `/tmp`, not only in shell history), be executable with a shebang + header comment, and be indexed here and in `scripts/README.md`.

| Capability | Script / workspace | Invocation |
| :--- | :--- | :--- |
| Baseline full browser E2E | `scripts/e2e.sh` | `./scripts/e2e.sh` |
| Phase-0 admin/catalog HTTP baseline + Go microbenchmarks + settings restore | `scripts/admin-bench.mjs`, `scripts/admin-settings-restore.mjs`, `catalog-template/internal/app/perf_test.go` | `node scripts/admin-bench.mjs --out out.json`; live: `node scripts/admin-bench.mjs --external-base-url URL --cleanup`; `cd catalog-template && go test ./internal/app -run '^$' -bench 'Benchmark(CatalogHandlers|AdminHandlers|SettingsAndTheme)$' -benchmem -benchtime=200ms` |
| Phase-2 admin concurrency / SQLite / activity A/B | `scripts/concurrency-bench.mjs` | `node scripts/concurrency-bench.mjs --binary /path/catalog --stages 5,10,25 --duration 5 --db-max-open-conns 4 --out results.json` |
| Phase-2 catalog scale validation (500/1k/5k) | `scripts/scale-bench.mjs` | `node scripts/scale-bench.mjs --sizes 500,1000,5000 --out results.json` |
| Phase-3 auto-batch import + lazy OG validation | `scripts/import-batch-bench.mjs` | `node scripts/import-batch-bench.mjs --rows 1400 --out results.json` |
| Phase-3 live lazy-OG + auto-batch smoke | `scripts/live-phase3-smoke.mjs` | `BENCH_ADMIN_EMAIL=... BENCH_ADMIN_PASSWORD=... node scripts/live-phase3-smoke.mjs --base-url URL --image-url URL --image-url2 URL --out result.json` |
| Chrome Lighthouse page audits | `scripts/lighthouse-audit.mjs` | `node scripts/lighthouse-audit.mjs --base-url URL --out-dir docs/lighthouse/<run> --presets mobile,desktop` |
| Secret store (get/set/export/path) | `scripts/credentials.sh` | `./scripts/credentials.sh help` |
| Server analytics prune + orphan media cleanup | `scripts/catalog-maintenance.sh` | runs via systemd timer on VPS |
| Server media sync to B2/R2 | `scripts/catalog-media-backup.sh` | runs via systemd timer on VPS |
| VPS deploy/converge | `ansible/playbooks/site.yml` | `cd ansible && ansible-playbook playbooks/site.yml --check --diff` |
| Post-deploy security verification | `scripts/security-check.sh` (auto-run in Ansible post_tasks) | `./scripts/security-check.sh` |
| Controlled read-only HTTP load test | `scripts/load-test.mjs` (Node) · `scripts/loadtest.go` (Go, `--connect-addr` for VPS-local) | `node scripts/load-test.mjs --base-url URL --mix ... --stages ...` |
| Load-test result summaries | `scripts/loadtest-summary.py` | `python3 scripts/loadtest-summary.py docs/load-tests/<date>/raw` |
| Load-test VPS resource sampling | `scripts/vps-monitor.py` | `ssh root@HOST 'python3 - --duration 60' < scripts/vps-monitor.py > monitor.csv` |
| HTML static preview | `html-static/start.sh`, `html-static/stop.sh` | `cd html-static && ./start.sh` |
| Pages bundle build + contract tests | `cloudflare-pages/package.json` | `cd cloudflare-pages && npm run build && npm test` |
| Self-hosted observability (ntfy, Beszel, Uptime Kuma, external dead-man) | `observability/` | `python3 observability/render.py OUT`, `configure_beszel.py`, `configure_uptime_kuma.py`; see `observability/README.md` |

## Hard conventions

- **Language:** public routes and all user-facing copy/errors are Indonesian (`/produk`, `/c/{slug}`, `/p/{slug}`, `/admin/masuk`, `/admin/keluar`, `/go/wa/{slug}`, `/go/shopee/{slug}`). Developer-facing output (logs, CLI help/errors, internal sentinel errors, test names) is English; admin handlers translate internal errors to Indonesian UI messages.
- **CSP:** strict `style-src 'self'`, `script-src 'self'`. No inline styles/scripts, no third-party requests. Branding is served at `/theme.css?v=<hash>`, not inline. htmx runs with `includeIndicatorStyles:false`.
- **Three services:** `catalog-template/`, `hungry-tiger/`, and `aesop/` are independent copies sharing the same backend structure. **Current scope (user instruction, 2026-12-23): work only in `catalog-template/` — do not mirror changes to `hungry-tiger/` or `aesop/` unless explicitly asked.**
- **Branding assets:** colours validated `#RRGGBB`; brand file URLs restricted to `/media/brand/<hash>-{logo.webp,icon.png}`; replaced/removed brand files deleted only after the DB save succeeds; static exporter must copy `theme.css` and referenced brand files.
- **Secrets:** stored as individual 600-mode files under `~/.config/catalog/secrets/` (directory 700) via `scripts/credentials.sh`. Never commit secrets, never pass values as CLI args, never print values. Optional first-boot admin bootstrap uses `ADMIN_EMAIL` + `ADMIN_PASSWORD`.
- **Generated output:** never hand-edit `*-static/` or `cloudflare-pages/dist/`; regenerate from the Go services.
- **Scripts:** reusable scripts/helpers belong in `scripts/` with executable bit + shebang + usage header, never only in `/tmp`; promote useful one-off `/tmp` scripts there, register them in `scripts/README.md` and the capability table above, and reference capabilities rather than rewriting them.
- **Benchmarks:** never benchmark locally — local hardware/network differs from the deployment environment and numbers aren't comparable. Always measure on the deployed VPS or VPS-local (e.g. `scripts/load-test.mjs --base-url URL`, `scripts/loadtest.go --connect-addr`, `scripts/vps-monitor.py`, Lighthouse against the deployed URL). Do not quote local benchmark figures as deployment evidence.

For performance and architecture constraints (SQLite/indexing, N+1 loading, static export behavior, deployment quirks), see [`docs/LESSONS.md`](docs/LESSONS.md).
