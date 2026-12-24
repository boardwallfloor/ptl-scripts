# Performance Phase 2 — admin pipeline, SQLite concurrency, scale and Lighthouse (2026-12-24)

Implemented the five follow-up items from the Phase 1 report plus Chrome Lighthouse validation. Code/scripts/deploy commit: `a5a3b3f` (`perf: phase 2 async activity logs, SQLite WAL pool, native WebP media pipeline, scale and Lighthouse tooling`); deployed live as **`catalog a5a3b3f-phase2-20261224`**; planning document: [`docs/performance-phase2-plan.md`](../../performance-phase2-plan.md).

Raw data is under [`raw/`](raw/). Lighthouse reports are under [`docs/lighthouse/2026-12-24-baseline/`](../../lighthouse/2026-12-24-baseline/) and [`docs/lighthouse/2026-12-24-final/`](../../lighthouse/2026-12-24-final/); public edge 60 s results are in [`../2026-12-24-phase2-edge60/README.md`](../2026-12-24-phase2-edge60/README.md).

---

## 1. Async/batched `activity_logs` + retention

- **What changed:** `internal/activitylog` buffers admin activity entries (capacity 4096) and writes batches of up to 100 rows every 500 ms in a single SQLite transaction (`Store.InsertActivityBatch`); admin requests enqueue non-blocking via `Handler.ActivitySink`; graceful `App.Close` drains/flushes; dropped rows are counted/logged; `Store.PruneActivityLogs` runs in app maintenance using `analytics_retention_days` (default 90 days, minimum 7). `audit_logs` stay synchronous.
- **Local concurrency A/B** (`scripts/concurrency-bench.mjs`, temp seeded DB/loopback server, weighted admin GET mix `/admin/`=40, `/admin/produk`=30, `/admin/pengaturan`=20, `/admin/analitik`=10; 2 s warmup, 5 s per stage; all requests 200, 0 errors, server warnings 0, `activity_logs` delta exactly equals admin request count):

| Run | c=5 rps / p50 | c=10 rps / p50 | c=25 rps / p50 |
| :--- | ---: | ---: | ---: |
| Baseline (sync activity, 1 SQLite conn) | 1,513 / 3.15 ms | 1,528 / 6.25 ms | 1,525 / 15.37 ms |
| After async batching (1 SQLite conn) | **1,709 / 2.75 ms** (+13%) | **1,762 / 5.36 ms** (+15%) | **1,718 / 13.65 ms** (+13%) |
| Final: async + `APP_DB_MAX_OPEN_CONNS=4` | **2,704 / 1.76 ms** (+79%) | **3,573 / 2.65 ms** (+134%) | **3,826 / 6.10 ms** (+151%) |

Raw: `raw/concurrency-baseline.json`, `raw/concurrency-after-async-pool1.json`, `raw/concurrency-pool2.json`, `raw/concurrency-pool4.json`, `raw/concurrency-pool8.json`.

## 2. SQLite concurrency A/B

- Added `APP_DB_MAX_OPEN_CONNS` (default **4**, clamped 1–16), `store.OpenWithOptions`, per-connection WAL/busy-timeout pragmas, and a concurrent read/write test (`TestOpenWithOptionsConcurrentReadWrite`).
- Pool A/B (after async activity batching, same harness): pool **4** was chosen as the default; pool 8 gave only +1–7% more at higher memory/contention risk, pool 2 gave ~62–75% of the gain:

| Max open conns | c=5 rps / p50 | c=10 rps / p50 | c=25 rps / p50 |
| ---: | ---: | ---: | ---: |
| 1 | 1,709 / 2.75 ms | 1,762 / 5.36 ms | 1,718 / 13.65 ms |
| 2 | 2,477 / 1.97 ms | 2,841 / 3.36 ms | 2,993 / 7.76 ms |
| **4 (default)** | **2,704 / 1.76 ms** | **3,573 / 2.65 ms** | **3,826 / 6.10 ms** |
| 8 | 2,738 / 1.76 ms | 3,611 / 2.57 ms | 4,080 / 5.83 ms |

No `SQLITE_BUSY`/`database is locked` or server warnings appeared in any run; `go test -race` passed for store/activity/admin/app/media.

## 3. Media upload pipeline

- **What changed:** thumbnails derive from the already-downscaled 1200 px main image; OG JPEG reuses main when it covers 1200×630 (portrait still uses source); images already within target dimensions skip resize cloning (`fitNoUpscale`/`fillExact`); `gen2brain/webp` now runs against native system **libwebp** loaded via purego in production (`-tags nodynamic` removed for the demo build; Ansible installs `libwebp7` + `libwebpdemux2` and symlinks `libwebp.so`/`libwebpdemux.so`), with the pure-Go fallback still intact. Startup log confirms `webp=native`; `-tags nodynamic` static build remains supported.
- **Microbenchmarks** (`benchmem -benchtime=5x`; CPU Ryzen 5 7640HS; before = baseline pure-Go, after-pure = structural changes pure-Go fallback, after-native = structural + native libwebp):

| Benchmark | Before | After (pure Go) | After (native) | Native vs before |
| :--- | ---: | ---: | ---: | ---: |
| `SaveProductImage` PNG 1600×1200 | 229.5 ms | 204.9 ms | **132.7 ms** | 1.73× |
| `SaveProductImage` JPEG 800×600 | 129.7 ms | 125.5 ms | **79.5 ms** | 1.63× |
| `SaveProductImage` JPEG 3000×2000 | 346.6 ms | 284.8 ms | **218.6 ms** | 1.59× |
| `FixtureSave` test1.png + test2.jpg pair | 208.6 ms ¹ | 187.4 ms | **101.3 ms** | **~2.06×** |
| WebP main encode 1200 px q80 | 124.7 ms | 115.6 ms | **44.2 ms** | 2.82× |
| WebP thumb encode | 10.8 ms | 10.1 ms | **3.0 ms** | 3.60× |
| Allocations `SaveProductImage` PNG | 86.5 MB / 770k | 79.0 MB / 770k | **46.2 MB / 770k** | -47% bytes |

¹ Local baseline `admin-bench` `image.upload` p50 (2 files) from Phase 0; `FixtureSave` before was not in the original benchmark file.

- **Live production `admin-bench` after deploy** (`--external-base-url`, 59 scenarios/402 requests, 0 errors): `image.upload` p50 **982.15 ms** vs Phase 0 1,285.63 ms / Phase 1 1,387.5 ms (**-24% to -29%** end-to-end through Cloudflare); `settings.save_with_uploads` **701.46 ms** vs Phase 1 1,537.28 ms. Local processing is ~2× faster; the remaining upload latency is network + Go PNG/JPEG decode/resize + OG JPEG encode (native libwebp handles WebP encode/decode only). Raw: `raw/media-bench-before.txt`, `raw/media-bench-after-pure.txt`, `raw/media-bench-after-native.txt`, `raw/live-admin-bench-after.json`.

## 4. Scale validation

- Added `scripts/scale-bench.mjs`: builds/reuses binary, seeds demo schema, inserts synthetic published products with 2 variants + 2 image rows each via direct SQLite, starts a loopback server and measures cookie-bypassed (uncached) public renders, admin pages and CSV/XLSX exports, plus DB bytes and RSS.

| Added products / total | Insert ms | DB MiB | RSS MiB | Home p50 | `/produk` p50 | Category p50 | PDP p50 | Admin dashboard / products / search / analytics p50 | Export CSV / XLSX p50 |
| ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: | :--- | ---: |
| +500 / 520 | 7.7 | 0.56 | 56 | 3.07 ms | 3.01 ms | 2.32 ms | 2.26 ms | 1.63 / 1.93 / 2.65 / 0.84 ms | 6.70 / 93.32 ms |
| +1,000 / 1,020 | 14.0 | 0.86 | 80 | 3.14 ms | 3.85 ms | 2.18 ms | 1.81 ms | 2.69 / 1.92 / 3.21 / 0.98 ms | 10.16 / 182.82 ms |
| +5,000 / 5,020 | 72.4 | 3.27 | 280 | **5.03 ms** | **11.18 ms** | **6.86 ms** | **5.76 ms** | **6.85 / 5.90 / 10.27 / 0.99 ms** | **54.84 / 912.22 ms** |

All three runs **PASS** (`0` errors/warnings). Note 5k run RSS is the Go heap high-water after the XLSX export in a single process; the live demo DB is much smaller. Larger-import validation: `admin-bench --import-rows 1000` also **PASS** (59 scenarios/103 requests): 1,000-row import preview 64.49 ms, apply total 255.61 ms, CSV export after import 5.35 ms, XLSX export after import 61.38 ms (raw: `raw/scale-bench.json`, `raw/admin-bench-import1000.json`).

## 5. Cloudflare 60 s edge TTL measurement

See [`../2026-12-24-phase2-edge60/README.md`](../2026-12-24-phase2-edge60/README.md). Faris→Cloudflare baseline and final runs (clean cached vs `?cb=1` bypass) both had all 200/0 errors; clean cached c=5/10 stayed at **~195–198 / ~281–284 rps** with **~22–23 ms p50**; earlier 10 s TTL baseline at c=10 was 212.6 rps clean / 117.7 rps bypass; TTL-60 s cache-age verification already passed (second request `HIT` with `age: 12` after 12 s). Raw and monitors under `../2026-12-24-phase2-edge60/raw/`.

## 6. Chrome Lighthouse

## 6. Chrome Lighthouse

Run with Chrome 155 + Lighthouse 12.6.1 (`scripts/lighthouse-audit.mjs`), mobile emulated and desktop presets, against the live site before (`docs/lighthouse/2026-12-24-baseline/`) and after (`docs/lighthouse/2026-12-24-final/`) the Phase 2 deploy. All runs `PASS`, all pages returned 200, TBT 0 ms throughout.

**Mobile** (Performance / Accessibility / Best-Practices / SEO · LCP · CLS):

| Template | Baseline | Final |
| :--- | :--- | :--- |
| `/` | 94 / 96 / 93 / 69 · 3.0 s · CLS 0 | **99 / 96 / 93 / 69 · 1.6 s · CLS 0** |
| `/produk` | 89 / 95 / 93 / 69 · 2.0 s · CLS 0.200 | **99 / 95 / 93 / 69 · 1.6 s · CLS 0** |
| `/p/botol-ester` | 98 / 97 / 93 / 69 · 2.3 s · CLS 0 | **98 / 97 / 93 / 69 · 2.4 s · CLS 0** |
| `/c/alat-dapur` | 86 / 95 / 93 / 69 · 2.2 s · CLS 0.248 | **98 / 95 / 93 / 69 · 2.2 s · CLS 0** |
| `/admin/masuk` | 99 / 100 / 93 / 58 · 1.9 s · CLS 0 | **99 / 100 / 93 / 58 · 2.0 s · CLS 0** |

**Desktop** (Performance / Accessibility / Best-Practices / SEO · LCP · CLS):

| Template | Baseline | Final |
| :--- | :--- | :--- |
| `/` | 90 / 96 / 93 / 69 · 1.6 s · CLS 0 | **97 / 96 / 93 / 61 · 0.9 s · CLS 0.004** |
| `/produk` | 100 / 96 / 93 / 69 · 0.5 s · CLS 0 | **100 / 96 / 93 / 69 · 0.7 s · CLS 0** |
| `/p/botol-ester` | 96 / 97 / 93 / 69 · 1.3 s · CLS 0.004 | **100 / 97 / 93 / 69 · 0.6 s · CLS 0** |
| `/c/alat-dapur` | 100 / 96 / 93 / 69 · 0.5 s · CLS 0 | **100 / 96 / 93 / 69 · 0.5 s · CLS 0** |
| `/admin/masuk` | 100 / 100 / 93 / 58 · 0.5 s · CLS 0 | **100 / 100 / 93 / 58 · 0.5 s · CLS 0** |

Notes: SEO is intentionally 58–69 because the demo serves `noindex` (see `X-Robots-Tag`/robots); Best-Practices 93 is consistently below 100 (likely mixed/deprecation/console diagnostics worth a separate audit). Mobile listing CLS spikes (0.20/0.248) appeared in the baseline run and did not reproduce in the final run (all CLS 0); treat single-run delta as variance and use the raw JSON for per-audit details. Full raw JSON and `summary.json` are in `docs/lighthouse/2026-12-24-{baseline,final}/`; see [`docs/lighthouse/README.md`](../../lighthouse/README.md).

## 7. Verification gates

- `go test ./...`: **PASS** (all packages, both default pure-Go fallback and native libwebp via `LD_LIBRARY_PATH` on local).
- `go test -race ./internal/activitylog ./internal/store ./internal/admin ./internal/app ./internal/media`: **PASS**.
- `./scripts/e2e.sh`: **371 passed, 0 failed** (`==> E2E STATUS: PASS`; static pure-Go build).
- Ansible deploy: `catalog_version=a5a3b3f-phase2-20261224`, `catalog_rebuild=true` → **PASS** `demo_vps ok=42 changed=8 failed=0`, post-deploy security verification OK; `catalog`, `caddy`, `litestream` active; startup log `webp=native`, `APP_DB_MAX_OPEN_CONNS=4`, `CF_PURGE_ENABLED=true`.
- Live production admin CRUD after deploy: **PASS** 59 scenarios / 402 requests / 0 errors; cleanup removed test products; live DB restored to **19 products / 4 categories / 77 images / 71 settings**; restore diff only logo/hero hash filenames changed (HTTP 200). No live secrets printed.

## 8. Simple client-facing summary

- **Admin feels faster:** reading/managing the dashboard is up to **~2.5× faster** in our local concurrent test (≈1,520 → ≈3,570 rps at 10 simultaneous admins, p50 6.25 → 2.65 ms); background activity logs are batched and auto-pruned after 90 days instead of slowing every request and growing forever.
- **Image uploads are lighter:** processing is **~2× faster** locally and end-to-end production upload dropped from **~1.3–1.4 s to ~1.0 s**; further gains would need image resize/encode work or async media processing.
- **Scales beyond the demo:** tested up to **5,020 products / 10,028 variants / 10,080 images** — uncached public pages render in **~5–11 ms** locally, admin lists ~6–10 ms, CSV export ~55 ms, XLSX export ~0.9 s; **1,000-row import applies in ~0.26 s** locally.
- **Public website:** edge-cached pages stay fast at **~282 rps / ~23 ms p50** through Cloudflare in the generator test (plus static/media edge cache for 1 year); 60 s HTML TTL now auto-purges on every admin content change. Lighthouse mobile: **99** performance on home/list, **96–100** desktop; accessibility **95–100** across audited pages. Demo is `noindex`, so Lighthouse SEO is intentionally lower (58–69); listing pages had occasional mobile CLS spikes (~0.2) that remain a UI polish opportunity.

---

## Raw inventory (`docs/load-tests/2026-12-24-phase2/raw/`)

`concurrency-baseline.json`, `concurrency-after-async-pool1.json`, `concurrency-pool2.json`, `concurrency-pool4.json`, `concurrency-pool8.json`, `media-bench-before.txt`, `media-bench-after-pure.txt`, `media-bench-after-native.txt`, `scale-bench.json`, `admin-bench-import1000.json`, `live-admin-bench-after.json`.
