# Phase 2 performance plan — admin pipeline, SQLite concurrency, scale validation, edge 60 s, Lighthouse

Date: 2026-12-24 (WIB)
Status: implemented → deployed (code commit `a5a3b3f`, live binary `a5a3b3f-phase2-20261224`); results: [`docs/load-tests/2026-12-24-phase2/README.md`](load-tests/2026-12-24-phase2/README.md), [`docs/load-tests/2026-12-24-phase2-edge60/README.md`](load-tests/2026-12-24-phase2-edge60/README.md), Lighthouse baseline/final under `docs/lighthouse/2026-12-24-{baseline,final}/`
Scope: `online-catalog-template/catalog-template/` only (per repo convention); docs/raw results under `docs/load-tests/2026-12-24-phase2-*`.

## 1. Goals and acceptance criteria

| # | Workstream | Current evidence / problem | Implementation | Acceptance criteria |
| :-- | :--- | :--- | :--- | :--- |
| 1 | Media upload pipeline | Live production image upload (2 files) ~1.29–1.39 s; settings upload (4 files) ~0.62–1.54 s; local loopback image upload ~209 ms. Admin DB writes are ~3–90 ms, so image processing dominates. | Decode once; derive thumbnail + OG from the already-downscaled main image where valid; evaluate resampling kernels and WebP `Method` trade-off (speed vs bytes/appearance); avoid redundant derivative work; parallelize independent uploads only if it improves wall-clock without hurting single-vCPU throughput; add focused benchmarks and size checks. | Media microbenchmark + live VPS upload significantly faster (target <500 ms for 2 typical files; report actual); output dimensions/WebP/JPEG validity and visual/size guardrails pass; no E2E regressions; all media tests pass. |
| 2 | Async/batched `activity_logs` | Every admin request inserts one `activity_logs` row synchronously (~440 B/request; DB grows unbounded; admin tail latency includes SQLite write). | Add bounded buffered writer (like tracker) + batched transactional inserts; enqueue non-blocking on admin requests; flush on shutdown and expose flush for tests/diagnostics; deterministic fallback when no async writer wired (store tests). Add retention pruning in maintenance using existing analytics retention days (or activity-specific default) so old rows are deleted. | Admin request path no longer blocks on activity insert; rows are eventually present for all requests; no drops under normal benchmark; batch inserts proven (transaction row count/bench); shutdown/test flushes cleanly; retention prune test passes; E2E/audit tests pass. |
| 3 | SQLite concurrency A/B | `store.Open` uses `SetMaxOpenConns(1)`; reads serialize behind writes; admin read concurrency tail is limited. | Add configurable connection-pool setting (env, default chosen from A/B) with WAL/busy-timeout per connection; measure max-conns 1 vs 2/4/8 under concurrent admin reads and mixed read/write; verify no `SQLITE_BUSY`/deadlocks or `-race` issues; keep the winning default or the safe setting if no win; document result. | A/B harness output saved (errors, p50/p95, rps) for conns=1 vs candidate; all tests/race pass; chosen default documented; no data races or lock errors. |
| 4 | Scale validation | Demo catalog is only 19 products; relation batching/cache need validation at realistic size. | Add reusable `online-catalog-template/scripts/scale-bench.mjs` (temp binary/DB or existing binary): seed 500/1k/5k products (variants/images where feasible), measure import/apply, homepage/list/PDP/admin list/export latencies, RSS, errors. Run local loopback (and optionally live VPS) with saved raw JSON. | 500/1k/5k runs complete with 0 errors, reasonable latency, clean memory; raw JSON + summary saved; no N+1/regression signals; script documented in `scripts/README.md` + `AGENTS.md`. |
| 5 | Measured 60 s Cloudflare edge TTL | Cloudflare HTML edge TTL raised 10 s → 60 s (ruleset v8) with purge token active; need post-change public numbers. | Run `online-catalog-template/scripts/loadtest.go` from faris→Cloudflare with clean cached vs query-bypass controls; compare against pre-60 s/earlier raw baselines; repeat after Phase 2 deploy to confirm no regression. | Fresh raw JSON/monitor/summary saved; clean-cached HIT behavior verified (age>10 s); report throughput/latency vs bypass and prior baseline. |
| 6 | Chrome Lighthouse | Need client-facing page quality/performance evidence across page templates. | Run Lighthouse (Chrome 155, local install) mobile + desktop on key live templates (`/`, `/produk`, `/p/<slug>`, `/c/<slug>`, `/admin/masuk`), baseline now and final after deploy; save JSON/HTML and summary. | Reports generated with no Chrome errors; scores (Performance/Accessibility/Best-Practices/SEO) + Core Web Vitals (LCP/CLS/TBT/INP where available) summarized; rerun after final deploy. |

## 2. Test/measurement order (valid comparison order)

1. **Plan + pre-change baselines** on current `main` (Phase 1 deployed, Cloudflare 60 s active):
   - `go test ./...` baseline.
   - Media microbenchmark baseline (1600×1200 PNG/JPEG + large JPEG).
   - Admin read/mixed concurrency baseline (max-conns=1, sync activity).
   - Edge 60 s load test baseline (faris→Cloudflare, clean cached + bypass).
   - Lighthouse baseline on live templates.
2. **Workstream 2 — async/batched activity logs + retention**: implement + unit/race/e2e; measure admin read/write latency, rows, DB growth; ensure flush on shutdown.
3. **Workstream 3 — SQLite concurrency A/B**: implement env-configurable pool; run A/B with new async logs (isolated effect); choose default; race/stress tests.
4. **Workstream 1 — media pipeline**: baseline split profile → implement decode-once/derived-downscale/encoder method tuning → microbench + file-size/quality check + E2E.
5. **Workstream 4 — scale validation**: run 500/1k/5k on final local code (and one live VPS check if feasible); save raw/summary.
6. **Full verification**: `go test ./...`, `go test -race`, `online-catalog-template/scripts/e2e.sh` (371 checks), security/regression checks.
7. **Commit → merge to `main` → Ansible deploy** to live VPS (`catalog_rebuild=true`, new version stamp).
8. **Post-deploy live verification**: services/env, admin-bench after (with cleanup/restore), media upload timing, purge/cache smoke, concurrency check, edge load test rerun, Lighthouse rerun.
9. **Documentation + report**: `docs/load-tests/2026-12-24-phase2-*/`, `docs/history/2026-12-24.md`, `docs/LESSONS.md`, `scripts/README.md`, `AGENTS.md` table, and a plain-language client summary.

Rationale: async logs are removed first so SQLite concurrency A/B measures the final write path; media work is independent; scale test runs after all storage/query changes; public edge load and Lighthouse run after the final deploy so the report describes what is actually live.

## 3. Implementation details

### 3.1 Media pipeline
- Keep `/media` derivative contract unchanged: `-1200.webp` main, `-400.webp` thumb, `-og.jpg` 1200×630.
- Measure stage costs first (decode, main fit, thumb fit, OG fill, WebP/JPEG encode, writes) with `go test -bench` / temporary split timing.
- Candidate optimizations (apply only what measures well):
  - Decode source once (already one full decode, but remove duplicate config work where safe; keep format/size/dimension validation).
  - Create thumb `400` from main `1200` instead of re-reading full source; create OG from main when its bounds allow, otherwise from source; use cheaper but visually adequate kernel if benchmarks show big win and image diff/size acceptable.
  - Tune `webp.Options{Method: ...}` (default 4; test 0–4) balancing encode speed vs bytes/appearance; keep quality 80 unless data says otherwise.
  - Brand uploads (`SaveBrandLogo`, `SaveHeroImage`, `SaveBrandIcon`) use same decode/encode path; apply consistent improvements without changing limits/URLs.
  - Do not make API-breaking changes; keep media `sem` concurrency cap.
- Tests: existing `media_test.go` + `remote_test.go`; add benchmark file and a pixel-dimension/format/HTML test; verify generated files valid and test image bytes do not balloon unexpectedly.

### 3.2 Async/batched activity logs
- New `internal/activitylog` (or store-owned batcher) with:
  - buffered channel (e.g. 4096), batch max 100/timer 500 ms–1 s, worker inserts via `Store.InsertActivityBatch([]ActivityEntry)` in one `BEGIN/COMMIT` with prepared statement;
  - `Record` non-blocking; drop counter + warn (never block admin request);
  - `Close/Flush` drains pending channel + flushes synchronously; `App.Close()` calls it before store close;
  - Admin `WithActivity` uses injected writer interface; if nil falls back to synchronous `Store.RecordActivity` (keeps isolated admin unit tests deterministic);
  - expose flush/helper for app tests; update `internal/app/audit_test.go` to flush before asserting, preserving one-row-per-request semantics.
- Retention: add `Store.PruneActivityLogs(before string)` and call from `App.runMaintenance` with `analytics_retention_days` (default 90, minimum 7) or add setting if appropriate; test in `internal/store/audit_test.go`.

### 3.3 SQLite concurrency A/B
- Config: `APP_DB_MAX_OPEN_CONNS` (int, default 1 initially; apply after A/B result). Clamp sane (1..16).
- `store.Open(path)` or new `OpenWithOptions(path, StoreOptions{MaxOpenConns})`; keep `Open(path)` default for tests. Set `SetMaxOpenConns(n)`, `SetMaxIdleConns(n)`; WAL + busy_timeout already in DSN. Ensure PRAGMAs applied per connection (DSN `_pragma` does).
- A/B harness: Go test/bench or `online-catalog-template/scripts/concurrency-bench.mjs` starts temp server with env value, hammers concurrent admin read paths (dashboard/products/settings) plus mixed writes, reports RPS/p50/p95/errors; run conns=1/2/4/8; check server logs for `SQLITE_BUSY`, `database is locked`, errors.
- Also check `Begin` call sites for write/read transaction assumptions; if multiple connections cause `database is locked` under write transactions, add retry/backoff or retain single writer + separate read pool. Choose evidence-based default and document.

### 3.4 Scale validation script
- New `online-catalog-template/scripts/scale-bench.mjs` (executable, header, registered).
- Build/start temp `catalog` or use `--binary`; seed demo schema/admin; generate products/variants/images for target sizes (prefer app import path where possible; if direct SQLite needed for speed, use valid schema rows and check cache/list queries).
- Measure: seed/import elapsed, DB bytes, homepage, `/produk`, one PDP, `/admin/produk` (auth), CSV/XLSX export, admin list latency (sequential + concurrent loops), process RSS, errors.
- Run sizes 500, 1000, 5000; save raw JSON under `docs/load-tests/2026-12-24-phase2-scale/raw/`, summary README.

### 3.5 Cloudflare 60 s edge measurement
- Reuse `online-catalog-template/scripts/loadtest.go` (cross-compile/scp to faris or run locally if faris down), same mix as earlier reports (`/`=30, `/produk`=25, `/p/botol-ester`=15, `/healthz`=10, `/static/css/site.css`=10, `/media/...`=10), stages `5,10,25,50` 5–8 s after 3 s warmup.
- Runs: clean cached mix; query bypass (`?cb=1` on HTML) control; optionally cookie+query both-bypass. Save raw + summary; compare to 10 s baseline (R1/R2) and Phase 1 faris results.

### 3.6 Lighthouse
- Use local Chrome `/usr/bin/google-chrome` + Lighthouse (pin version in raw log; run with `--chrome-flags="--headless=new --no-sandbox --disable-gpu"` and default mobile + `--preset=desktop`).
- URLs: `/`, `/produk`, `/p/<existing-slug>`, `/c/<existing-slug>`, `/admin/masuk` (login page; public route).
- Warm Cloudflare/edge first; run baseline now and final after deploy. Save JSON + HTML under `docs/lighthouse/2026-12-24-baseline/` and `.../final/`; summarize scores + LCP/CLS/TBT/INP/Speed Index and notable opportunities; do not commit `node_modules`.

## 4. Risks and rollback

- **Media changes**: visual/quality regression or size growth → keep original functions behind tests, compare output bytes/dimensions; revert if guardrails fail.
- **Async logs**: lost rows on crash (bounded loss) / test flakiness → graceful flush; fallback sync in unit tests; verify rows after shutdown/drain; do not use async for audit_logs (audit stays synchronous for security).
- **SQLite multiple conns**: `SQLITE_BUSY` / lock contention → A/B with error checks; retain default 1 if no win; document why.
- **Deploy**: use Ansible build + post-deploy `security-check.sh`; backup/restore live admin data only if tests mutate (use `admin-bench --external-base-url --cleanup` + settings restore only if needed; minimal live verification preferred).
- **Lighthouse network variance**: report median/best-of-2 if needed and note local-controller→Cloudflare path caveat; never use local path as origin capacity proof.

## 5. Deliverables
- Code/scripts/tests in worktree branch `perf/phase2`, merged to `main`.
- Raw + summary reports under `docs/load-tests/2026-12-24-phase2-*` and `docs/lighthouse/2026-12-24-*`.
- Updated `docs/history/2026-12-24.md`, `docs/LESSONS.md`, `scripts/README.md`, `AGENTS.md`, `docs/performance-increase.md`/README references as needed.
- Final plain-language message: before/after admin UX, origin capacity, edge 60 s, scale numbers, Lighthouse scores, and what can be said to the client across the website.
