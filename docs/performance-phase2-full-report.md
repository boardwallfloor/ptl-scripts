# Phase 2 Performance Report — Full Single-File Context + Raw Data

**Date:** 2026-12-24 (WIB)  
**Scope:** `online-catalog-template/catalog-template/` only (per repo convention)  
**Code commit:** `a5a3b3f` — *perf: phase 2 async activity logs, SQLite WAL pool, native WebP media pipeline, scale and Lighthouse tooling*  
**Live deployed binary:** `catalog a5a3b3f-phase2-20261224` (VPS `80.43.2.76`)  
**Live URL:** https://demo-catalog.boardwallfloor.cloud/ (demo, noindex)  
**Docs/results commit:** `6a71e1d`  
**This document:** single self-contained report with context, method, findings, honest verdict, and all Phase 2 raw benchmark/load-test/Lighthouse-summary data embedded at the end.

---

## 0. How to read this and the short answer

This is the full raw report for the second performance pass (Phase 2) on the catalog storefront + admin back office. It includes enough context and raw data for a technical reviewer or client decision-maker to judge whether the result is good enough.

**Bottom line:**
- **Public website / storefront:** good enough — Lighthouse mobile performance **98–99** on storefront templates, desktop **97–100**, accessibility **95–100**, public edge test through Cloudflare **~281–284 rps at ~23 ms p50** (c=10) for edge-cached pages, all responses 200/0 errors.
- **Admin back office:** good improvement — concurrent admin reads at c=10 went **1,528 → 3,573 rps** and p50 **6.25 → 2.65 ms** locally (+134% throughput); local image-processing fixture pair **209 → 101 ms** (~2.06×), live production image upload **~1.29–1.39 s → 982 ms** (-24% to -29%).
- **Scale:** passed with **5,020 products / 10,028 variants / 10,080 images**, uncached public pages ~5–11 ms local, 1,000-row import apply ~256 ms; caveat: process RSS reached ~280 MB high-water after a large XLSX export in the synthetic 5k benchmark.
- **Not fully met:** the **<500 ms image upload target**; live end-to-end upload is **982 ms p50**. If `<500 ms` is a hard requirement, this phase is an improvement but not a pass; the next step is native JPEG/PNG decode/OG encoding, lazy/async OG/image jobs, or moving processing to a bigger/multi-core worker.
- **Intentional/context caveats:** Lighthouse **SEO 58–69** because the demo is intentionally `noindex`; **Best Practices 93** is consistent and should be audited separately; baseline mobile listing CLS spikes (0.20–0.248) did not reproduce in the final run (CLS 0); faris→Cloudflare has a known generator-path stall on some high-concurrency stages (documented below).

A detailed criterion-by-criterion “is it good enough?” table is in **§5**.

---

## 1. Context — what existed before Phase 2

The project is a single-binary Go catalog system (`online-catalog-template/catalog-template/`, module `citytop`, binary `catalog`) with a public Indonesian storefront and an authenticated admin back office, SQLite (WAL), strict CSP, Cloudflare CDN proxy, and self-hosted fonts/assets.

**Deployment topology:**

| Item | Value |
| :--- | :--- |
| Public origin | `https://demo-catalog.boardwallfloor.cloud` behind Cloudflare Free proxy/CDN |
| Origin VPS | `80.43.2.76` — Ubuntu 26.04, **1 vCPU** Intel Xeon E5-2680 v3 @ 2.50 GHz, 453 MB RAM, 1 GB swap |
| Edge cache | Cloudflare ruleset `98c42dd5d4aa4370abeae0274799d3b7` (v8): clean HTML `/`, `/produk`, `/p/*`, `/c/*` cached **60 s**, static/media 1 year; htmx/cookie/admin/API/query-string bypass; automatic purge on admin content mutations via deployed `CLOUDFLARE_CACHE_PURGE_TOKEN` |
| Local benchmark controller | AMD Ryzen 5 7640HS (12 threads visible), Node v22.22.2, Go 1.26.5, Chrome 155 |
| Load-test generator | `faris` `43.173.28.57` — 2 vCPU, 4 GB RAM, Jakarta (`ubuntu` SSH key via agent) |
| Demo status | Demo instance is not live yet; destructive admin tests are allowed if cleaned up and settings/data restored afterward |

**Prior work (already complete before this phase):**
- **Phase 0:** captured admin/catalog HTTP baseline, microbenchmarks, VPS isolated admin benchmark, live production admin CRUD benchmark; identified image encoding + N+1 queries + synchronous logging as top issues.
- **Phase 1:** deployed origin HTML cache + settings snapshot cache + immutable theme CSS + batched image/variant relation loading (`b0edb96`, live `catalog b0edb96-origincache-20261224`). Results: live VPS loopback mixed traffic **~197–225 → ~1,848–2,109 rps (~9.0–9.7×)**, cached hit ~77.8 µs vs 7.43 ms before; faris→Cloudflare bypassed traffic **+46–174%**. Full single-file report: `docs/performance-increase.md` with embedded Phase 1 raw files under `docs/load-tests/2026-12-24-phase1-origin-cache/`.
- **Cloudflare edge work:** created scoped Zone→Cache Purge token via Cloudflare MCP, deployed `CF_PURGE_ENABLED=true`, verified automatic purge on admin mutations, raised HTML edge TTL **10 s → 60 s** (ruleset v8). Verified warm `HIT` → admin category create/delete → first anonymous request `MISS`, second `HIT`, and `HIT` with `age: 12` after 12 s. Detailed in `docs/history/2026-12-24.md` / `docs/LESSONS.md`.

**Phase 2 objective:** implement the remaining five ranked improvements plus Chrome Lighthouse validation, in a valid measurement order, then report in simple terms what performance is now and what can be said to a client.

---

## 2. Phase 2 plan, changes, and why the measurements are valid

Plan document: `docs/performance-phase2-plan.md`. Workstreams:

1. **Async/batched `activity_logs` + retention** — remove synchronous admin log insert from every request and bound table growth.
2. **SQLite concurrency A/B** — keep WAL correctness while testing multi-connection reader pool.
3. **Media upload pipeline** — reduce decode/resize/encode work and evaluate faster WebP encoding.
4. **Scale validation** — validate 500 / 1,000 / 5,000 products with variants/images and a larger import.
5. **Measure the 60 s Cloudflare HTML edge TTL** — baseline and final public load runs with bypass controls.
6. **Chrome Lighthouse** — audit key templates before and after final deploy.

**Execution order used (to keep comparisons valid):**

1. Recorded pre-change baselines on the already-deployed Phase 1 build: local admin concurrency (1 SQLite connection, sync activity), media microbenchmarks, scale check (after features; tests are throughput/storage checks), Cloudflare/faris 60 s edge load baseline, and Lighthouse baseline.
2. Implemented async/batched activity logs; measured concurrency improvement with pool still at 1.
3. Implemented configurable SQLite pool and ran A/B at 1/2/4/8 connections **after** activity batching, isolating the pool effect.
4. Implemented media pipeline optimizations (thumb/OG derivation, no-op resize skip, native libwebp loading with pure-Go fallback); ran pure-Go and native microbenchmarks + local fixture tests.
5. Added/ran scale + large-import validation and Lighthouse scripts.
6. Ran full test gates: `go test ./...` (pure-Go fallback and native WebP), `go test -race` on touched packages, `./online-catalog-template/scripts/e2e.sh` full browser suite (371 checks).
7. Committed to `main` (`a5a3b3f`), deployed via Ansible production playbook (`catalog_rebuild=true`, version `a5a3b3f-phase2-20261224`).
8. Verified live: startup log `webp=native`, env values, services active; ran live production admin CRUD benchmark, then restored settings/branding and verified DB counts.
9. Ran final faris→Cloudflare 60 s edge load test + VPS monitor; ran final Lighthouse on the same five templates/presets.
10. Cleaned temporary files, committed docs/results (`6a71e1d`).

**Key measurement caveats to weigh:**
- Local loopback removes network/Cloudflare effects and shows application/SQLite/render capacity. It is much faster in absolute terms than production through Cloudflare (RTT ~50–100 ms) and faris→Cloudflare.
- Live production `image.upload` p50 is **end-to-end through the local workstation→Cloudflare→VPS path**. That path was unstable/slow during some earlier local-controller tests; use local microbenchmarks for image CPU cost and the live admin bench for end-to-end user experience.
- `faris`→Cloudflare occasionally shows multi-second client/edge stalls at some high-concurrency stages (especially c=25/c=50), while completed requests are 100% HTTP 200 and origin CPU is not saturated. This is a known generator/path artifact, not a server 5xx or crash; stable low-concurrency stages and loopback are used for capacity judgments.
- Scale validation uses direct SQLite inserts of valid synthetic rows (products + 2 variants + 2 image rows each) after the real `seed-demo` schema; the separate 1,000-row import test uses the real admin CSV upload/preview/apply flow.
- Lighthouse runs are single-run per template/preset; baseline vs final differences include network/runtime variance, especially CLS. Raw per-page Lighthouse JSONs are not embedded here (13.5 MB) but are in `docs/lighthouse/2026-12-24-{baseline,final}/`; complete `summary.json` contents are embedded at the end.

---

## 3. What changed in Phase 2

### 3.1 Async/batched activity logs + retention
- New package `online-catalog-template/catalog-template/internal/activitylog/activitylog.go`:
  - buffered queue (4096 rows), batch up to 100 rows, flush every 500 ms, one SQLite transaction per batch via `Store.InsertActivityBatch`;
  - `Record` never blocks the request; full queue drops row and counts/logs periodically;
  - `Flush()` barrier for tests/diagnostics; `Wait()` + app `Close()` drain/flush gracefully;
  - admin `WithActivity` uses injected `ActivitySink`; if nil (isolated unit tests) falls back to synchronous `Store.RecordActivity`.
- `Store.PruneActivityLogs(beforeUTC)` added and called from `App.runMaintenance` using `analytics_retention_days` (default 90 days, min 7); `audit_logs` remain synchronous and are not pruned.
- New tests: activitylog batching/queue-full/wait-drain, store batch insert + prune, app audit/activity via `FlushActivity()`.

### 3.2 SQLite concurrency
- `APP_DB_MAX_OPEN_CONNS` env (default **4**, clamped 1–16) mapped to `store.OpenWithOptions`; `SetMaxOpenConns` + `SetMaxIdleConns`; WAL/busy_timeout/foreign_keys/synchronous PRAGMAs via DSN per connection.
- Added `TestOpenWithOptionsConcurrentReadWrite`; docs/env templates updated; Ansible renders explicit `APP_DB_MAX_OPEN_CONNS=4`.

### 3.3 Media upload pipeline
- `internal/media/media.go`:
  - thumbnail (`-400.webp`) derived from the already-downscaled 1200 px main image (same resulting dimensions because 1200/400 = 3×);
  - OG JPEG (`-og.jpg` 1200×630) reuses main image when it already covers 1200×630 (landscape/square uploads), otherwise source;
  - `fitNoUpscale`/`fillExact` skip cloning/resizing when image already fits/exact size; brand logo/hero/icon use the same helpers;
  - `WebPBackend()` exported and startup log includes `webp=native` or `webp=pure-go`.
- **Native WebP:** production build no longer passes `-tags nodynamic`. `gen2brain/webp` tries to dynamically load `libwebp.so` + `libwebpdemux.so` via purego; falls back to its built-in pure-Go WASM codec if missing. Ansible base role (when `catalog_webp_native: true`, default for demo) installs `libwebp7` + `libwebpdemux2` and creates `/usr/lib/x86_64-linux-gnu/libwebp.so -> libwebp.so.7` and `libwebpdemux.so -> libwebpdemux.so.2`. Static `-tags nodynamic` build remains supported (validated by `online-catalog-template/scripts/e2e.sh`).
- Evaluation notes: tested `github.com/deepteams/webp` and rejected it (slower here than gen2brain in our benchmark); WebP `Method` zero is already fastest (default `DefaultMethod=4` is slower when explicitly passed); quality q50–q85 changed encode time only ~10% so quality 80 was kept.

### 3.4 Tooling and docs
- New reusable scripts (executable, registered in `scripts/README.md` + `AGENTS.md`):
  - `online-catalog-template/scripts/concurrency-bench.mjs` — temp seeded DB/server, weighted admin read mix at multiple concurrency levels, `activity_logs` delta matching, SQLite pool env option, JSON output.
  - `online-catalog-template/scripts/scale-bench.mjs` — bulk scale seeding via Node 22 `node:sqlite`, uncached public/admin/export timings, DB/RSS stats.
  - `online-catalog-template/scripts/lighthouse-audit.mjs` — npx-pinned Lighthouse 12.6.1 Chrome audit across paths/presets, raw JSON + summary.
- Docs updated: `docs/performance-phase2-plan.md`, `docs/load-tests/2026-12-24-phase2/README.md`, `docs/load-tests/2026-12-24-phase2-edge60/README.md`, `docs/lighthouse/README.md`, `docs/README.md`, `online-catalog-template/catalog-template/deploy/RUNBOOK.md`, `online-catalog-template/ansible/README.md`, `docs/history/2026-12-24.md`, `docs/LESSONS.md`.

### 3.5 Deploy and cleanup
- `ansible-playbook playbooks/site.yml -e catalog_rebuild=true -e catalog_version=a5a3b3f-phase2-20261224` → **PASS** `demo_vps ok=42 changed=8 failed=0`, post-deploy security verification OK; `catalog`, `caddy`, `litestream` active.
- Live `/etc/catalog/catalog.env`: `APP_DB_MAX_OPEN_CONNS=4`, `CF_ZONE_ID` set, `CF_PURGE_ENABLED=true`, token 53 bytes; startup log `webp=native version=a5a3b3f-phase2-20261224`.
- Live admin benchmark cleanup/restore: final live DB **19 products / 4 categories / 77 images / 71 settings**; settings diff vs pre-test backup only `brand_logo_url` and `hero_image_url` changed hash after re-upload (visual originals, HTTP 200); no test products/categories remain; faris/local temp artifacts cleaned.

---

## 4. Results detail

### 4.1 Admin concurrency / activity logs / SQLite pool A/B (local loopback)

Command shape: `node online-catalog-template/scripts/concurrency-bench.mjs --binary <temp binary> [--db-max-open-conns N] --stages 5,10,25 --duration 5 --warmup 2 --out ...`; weighted admin GET mix `/admin/`=40, `/admin/produk`=30, `/admin/pengaturan`=20, `/admin/analitik`=10; seeded demo temp DB; all `200`, 0 errors, 0 server warnings; activity row delta exactly equaled admin requests in every run.

| Run | c=5 rps / p50 | c=10 rps / p50 | c=25 rps / p50 |
| :--- | ---: | ---: | ---: |
| Baseline: sync activity, 1 SQLite conn | 1,513 / 3.15 ms | 1,528 / 6.25 ms | 1,525 / 15.37 ms |
| Async batching, 1 conn | 1,709 / 2.75 ms | 1,762 / 5.36 ms | 1,718 / 13.65 ms |
| Async + 2 conns | 2,477 / 1.97 ms | 2,841 / 3.36 ms | 2,993 / 7.76 ms |
| **Async + 4 conns (chosen default)** | **2,704 / 1.76 ms** | **3,573 / 2.65 ms** | **3,826 / 6.10 ms** |
| Async + 8 conns | 2,738 / 1.76 ms | 3,611 / 2.57 ms | 4,080 / 5.83 ms |

Interpretation: batching activity logs alone gives +13–15%; pool 4 brings total to +79%/+134%/+151% over baseline at c=5/10/25; pool 8 adds only ~1–7% more and risks more contention/memory, so 4 is the sane default. No `SQLITE_BUSY`, `database is locked`, or server warnings. Full raw JSON for each run is in §8.

### 4.2 Media upload pipeline

Local microbenchmarks (`go test ./internal/media -bench ... -benchmem -benchtime=5x`; local Ryzen 5 7640HS):

| Benchmark | Before (pure Go) | After pure Go fallback | After native libwebp |
| :--- | ---: | ---: | ---: |
| `SaveProductImage` PNG 1600×1200 | 229.5 ms | 204.9 ms | **132.7 ms** |
| `SaveProductImage` JPEG 800×600 | 129.7 ms | 125.5 ms | **79.5 ms** |
| `SaveProductImage` JPEG 3000×2000 | 346.6 ms | 284.8 ms | **218.6 ms** |
| `SaveBrandUploads` logo 1400×300 PNG | 22.4 ms | 20.1 ms | **14.5 ms** |
| `SaveBrandUploads` hero 1600×1200 JPEG | 241.0 ms | 227.1 ms | **116.2 ms** |
| `SaveBrandUploads` icon 600×400 PNG | 8.2 ms | 7.7 ms | **8.2 ms** |
| `FixtureSave` test1.png (1600×1200) | — | 93.0 ms | **51.8 ms** |
| `FixtureSave` test2.jpg (1200×900) | — | 94.4 ms | **49.5 ms** |
| Main WebP encode 1200 px q80 | 124.7 ms | 115.6 ms | **44.2 ms** |
| Thumb WebP encode | 10.8 ms | 10.1 ms | **3.0 ms** |
| OG JPEG encode 1200×630 q82 | 31.2 ms | 29.7 ms | **29.1 ms** |
| PNG 1600×1200 allocations | 86.5 MB / 770k | 79.0 MB / 770k | **46.2 MB / 770k** |

Live production admin bench (`online-catalog-template/scripts/admin-bench.mjs --external-base-url https://demo-catalog.boardwallfloor.cloud --cleanup --qr-slug tumbler-kopi-380-ml`; 59 scenarios, 402 requests, 0 errors; live binary `a5a3b3f-phase2-20261224`):

| Scenario | Phase 0 live p50 | Phase 1 live p50 | Phase 2 live p50 |
| :--- | ---: | ---: | ---: |
| `image.upload` (2 files) | 1,285.63 ms | 1,387.50 ms | **982.15 ms** |
| `settings.save_with_uploads` (4 files) | 616.58 ms | 1,537.28 ms | **701.46 ms** |
| `settings.save` | 85.05 ms | 76.33 ms | 95.73 ms |
| `product.create` | 87.33 ms | 84.01 ms | 107.65 ms |
| `export.csv` | 88.87 ms | 87.70 ms | 94.01 ms |
| `export.xlsx` | 107.52 ms | 227.20 ms | 118.98 ms |
| `import.preview` (100 rows) | 141.23 ms | 124.96 ms | 103.46 ms |
| `import.apply_total` (100 rows) | 264.64 ms | 292.33 ms | 314.30 ms |

Conclusion on media: local CPU processing improved ~2.06× (fixture pair 187.4 ms pure final → 101.3 ms native; baseline local admin bench pair ~208.6 ms), and live end-to-end image upload improved ~24–29% but remains **982 ms**, above the planned <500 ms target. Remaining time is Go PNG/JPEG decode + resize + OG JPEG encode (native libwebp accelerates WebP only), on a 1-vCPU VPS, plus network/Cloudflare path. If the <500 ms target is contractual, treat media as **partially complete** and schedule a follow-up.

### 4.3 Scale validation

`online-catalog-template/scripts/scale-bench.mjs --sizes 500,1000,5000 --iterations 5`; each run seeds a fresh temp demo DB, inserts synthetic published products with 2 variants and 2 image rows each, logs in as admin, then measures cookie-bypassed uncached renders and admin pages/exports. All three runs PASS, 0 errors/warnings.

| Added / total products | Insert ms | DB MiB | Peak RSS MiB | Home p50 | `/produk` p50 | Category p50 | PDP p50 | Admin dashboard / products / search / analytics p50 | CSV / XLSX export p50 |
| ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: | :--- | ---: |
| +500 / 520 | 7.7 | 0.56 | 56 | 3.07 ms | 3.01 ms | 2.32 ms | 2.26 ms | 1.63 / 1.93 / 2.65 / 0.84 ms | 6.70 / 93.32 ms |
| +1,000 / 1,020 | 14.0 | 0.86 | 80 | 3.14 ms | 3.85 ms | 2.18 ms | 1.81 ms | 2.69 / 1.92 / 3.21 / 0.98 ms | 10.16 / 182.82 ms |
| +5,000 / 5,020 | 72.4 | 3.27 | 280 | **5.03 ms** | **11.18 ms** | **6.86 ms** | **5.76 ms** | **6.85 / 5.90 / 10.27 / 0.99 ms** | **54.84 / 912.22 ms** |

Large import validation: `admin-bench.mjs --reads 1 --heavy-reads 1 --writes 1 --import-rows 1000` → **PASS** 59 scenarios / 103 requests: `import.preview` 64.49 ms, `import.apply_total` 255.61 ms, CSV after import 5.35 ms, XLSX after import 61.38 ms. Full JSON in §8.

Caveat: 280 MiB RSS at 5k is a single-process Go heap high-water after generating the large XLSX; the live demo DB is far smaller and live systemd has `MemoryMax=220M`/`GOMEMLIMIT=160MiB`/1 GB swap, so very large catalogs on this tiny VPS need memory validation/monitoring. Scale seeding is synthetic direct SQLite (not a user import); the separate 1,000-row real import covers the import path.

### 4.4 Public 60 s Cloudflare edge measurement

Full details/README: `docs/load-tests/2026-12-24-phase2-edge60/README.md`. Same faris→Cloudflare mix (`/`=30, `/produk`=25, `/p/botol-ester`=15, `/healthz`=10, `/static/css/site.css`=10, `/media/2/0df6cda728847c64-400.webp`=10), 3 s warmup at c=2, 5 s each at c=5/10/25/50; all 200, 0 errors.

| Run (rps / p50 ms) | c=5 | c=10 | c=25 | c=50 |
| :--- | ---: | ---: | ---: | ---: |
| Baseline 60 s clean cached | **195.2 / 22.4** | **284.2 / 23.6** | 3.7 / 7,340.8 ¹ | 279.1 / 214.6 |
| Baseline 60 s bypass (`?cb=1`) | 108.1 / 39.3 | 239.9 / 42.0 | 101.8 / 54.3 | 256.9 / 166.7 |
| Final 60 s clean cached | **198.4 / 22.1** | **281.4 / 23.1** | **200.9 / 104.1** | 31.6 / 117.3 ¹ |
| Final 60 s bypass (`?cb=1`) | 110.7 / 40.2 | 235.8 / 41.5 | 281.6 / 64.1 | 185.0 / 241.2 |

¹ Faris↔edge generator-path stall (multi-second client latency, all completed responses 200); reproduced at different stages in baseline/final; not a server error signal. For reference, earlier 10 s TTL runs reported clean cached **150.3 / 212.6 / 29.7 / 255.0 rps** and bypass **89.6 / 117.7 / 104.2 / 132.7 rps** at c=5/10/25/50; Phase 1 origin cache also lifted bypass traffic substantially. TTL 60 s itself was separately verified: warm `/produk` HIT; admin create/delete triggers `cachepurge: purged public html urls=26 attempt=1`; anonymous first request MISS then HIT; after 12 s still HIT with `age: 12`.

VPS monitor summary (1 s samples): baseline CPU avg 17.7% / max 81%, catalog RSS avg 24.0 / max 25.4 MB, mem avail min 224.9 MB; final CPU avg 21.4% / max 89%, catalog RSS avg 67.2 / max 92.1 MB, mem avail min 215.1 MB. Final RSS high-water includes Go heap retained after the preceding live admin CRUD benchmark; memory available stayed >215 MB.

### 4.5 Chrome Lighthouse (Chrome 155, Lighthouse 12.6.1)

Raw reports: `docs/lighthouse/2026-12-24-baseline/` and `docs/lighthouse/2026-12-24-final/`; snapshots `summary.json` embedded in §8. Scores format: Performance / Accessibility / Best-Practices / SEO · LCP · CLS.

**Mobile:**

| Template | Baseline | Final |
| :--- | :--- | :--- |
| `/` | 94 / 96 / 93 / 69 · 3.0 s · 0 | **99 / 96 / 93 / 69 · 1.6 s · 0** |
| `/produk` | 89 / 95 / 93 / 69 · 2.0 s · 0.200 | **99 / 95 / 93 / 69 · 1.6 s · 0** |
| `/p/botol-ester` | 98 / 97 / 93 / 69 · 2.3 s · 0 | **98 / 97 / 93 / 69 · 2.4 s · 0** |
| `/c/alat-dapur` | 86 / 95 / 93 / 69 · 2.2 s · 0.248 | **98 / 95 / 93 / 69 · 2.2 s · 0** |
| `/admin/masuk` | 99 / 100 / 93 / 58 · 1.9 s · 0 | **99 / 100 / 93 / 58 · 2.0 s · 0** |

**Desktop:**

| Template | Baseline | Final |
| :--- | :--- | :--- |
| `/` | 90 / 96 / 93 / 69 · 1.6 s · 0 | **97 / 96 / 93 / 61 · 0.9 s · 0.004** |
| `/produk` | 100 / 96 / 93 / 69 · 0.5 s · 0 | **100 / 96 / 93 / 69 · 0.7 s · 0** |
| `/p/botol-ester` | 96 / 97 / 93 / 69 · 1.3 s · 0.004 | **100 / 97 / 93 / 69 · 0.6 s · 0** |
| `/c/alat-dapur` | 100 / 96 / 93 / 69 · 0.5 s · 0 | **100 / 96 / 93 / 69 · 0.5 s · 0** |
| `/admin/masuk` | 100 / 100 / 93 / 58 · 0.5 s · 0 | **100 / 100 / 93 / 58 · 0.5 s · 0** |

Notes: TBT 0 ms in all runs; SEO 58–69 is due to intentional `X-Robots-Tag: noindex` on the demo; Best-Practices 93 is stable across all pages/runs and deserves a separate audit; mobile listing CLS spikes in the baseline did not reproduce in the final run (run variance/possible layout-shift trigger), so treat CLS as something to monitor in real-user metrics rather than a confirmed regression.

### 4.6 Verification gates

- `go test ./...` — **PASS** all packages (default pure-Go fallback; also tested with native libwebp via `LD_LIBRARY_PATH`).
- `go test -race ./internal/activitylog ./internal/store ./internal/admin ./internal/app ./internal/media` — **PASS**.
- `./online-catalog-template/scripts/e2e.sh` — **371 passed, 0 failed** (`==> E2E STATUS: PASS`; static `-tags nodynamic` pure-Go fallback build; one expected server WARN about derived variant stock in a negative test).
- Ansible deploy — **PASS** `demo_vps ok=42 changed=8 failed=0`, post-deploy security verification OK, all three services active, version `a5a3b3f-phase2-20261224`, `webp=native`.
- Live production admin CRUD benchmark — **PASS** 59 scenarios / 402 requests / 0 errors; cleanup restored **19 products / 4 categories / 77 images / 71 settings**; settings diff only logo/hero hash URL after restored upload (HTTP 200).
- Cloudflare cache/purge — verified purge on category create/delete + `HIT` / `age: 12` after 12 s under 60 s TTL.

---

## 5. Is it good enough? — criterion-by-criterion judgment

| Criterion / stakeholder question | Result | Evidence | Judgment |
| :--- | :--- | :--- | :--- |
| Functional correctness / no regressions | Pass | `go test ./...` pure+native, `-race`, browser E2E 371/371, live admin bench 59/402 0 errors | **Good enough** |
| Admin back-office responsiveness | Strong improvement | Local concurrent admin reads c=10 1,528→3,573 rps, p50 6.25→2.65 ms; c=25 1,525→3,826 rps | **Good enough** |
| Activity log overhead & DB growth | Fixed | Async batching/queue/flush; retention 90 d; stderr/warnings 0; exact row delta in bench | **Good enough** |
| Public storefront speed | Strong | Edge cached ~281–284 rps c=10, ~23 ms p50 through Cloudflare; Lighthouse mobile 98–99 (desktop 97–100); Phase 1 origin cache + existing 60 s TTL | **Good enough** |
| Image upload UX | Partially met | Local fixture pair ~101 ms native vs ~209 ms baseline (~2.06×); live end-to-end p50 982 ms vs ~1.29–1.39 s before (-24–29%). Target <500 ms not met. | **Improved but not target-met; decide if <500 ms is required** |
| Scale to 5,000 products | Pass with memory caveat | 5,020 products / 10,028 variants / 10,080 images: 0 errors, uncached public 5–11 ms, admin 6–10 ms, CSV 55 ms, XLSX 912 ms; RSS high-water 280 MiB local after export | **Good enough for demo/medium catalogs; plan memory validation before huge production catalogs on 453 MB VPS** |
| Large import (1,000 rows) | Pass | Real admin flow PASS 103 req: preview 64 ms, apply 256 ms | **Good enough** |
| Lighthouse Performance | Good | Final mobile 98–99 storefront, desktop 97–100, TBT 0 ms | **Good enough** |
| Lighthouse Accessibility | Good | Final 95–100 across all audited pages | **Good enough** |
| Lighthouse SEO | Low by design | 58–69 because demo is noindex | **Not an issue for hidden demo; would need revisiting if demo becomes public** |
| Lighthouse Best Practices | 93, not perfect | Stable 93 on all pages; audit details in raw Lighthouse JSON | **Acceptable but a polish opportunity** |
| Mobile CLS stability | Baseline spikes not reproduced | Baseline mobile listing 0.200/0.248; final all CLS 0; single-run variance | **Acceptable; monitor real-user CLS** |
| Security / secrets hygiene | Pass | No secrets in raw data; scoped purge token stored mode 600; deploy security check OK; logs redacted | **Good enough** |
| Measurement confidence | Mixed by layer | Local loopback stable and repeatable; live admin bench through Cloudflare subject to local path variance; faris path stalls at some high-concurrency stages; documented and bypass-controlled | **Good enough if read with caveats above** |

**Overall recommendation:** **Good enough to present as a successful performance milestone and to support a demo/client launch**: public site is fast, admin throughput improved significantly, scaling to 5k products passed, and all correctness/security checks are green. It is **not “everything on the wishlist done”**: if the client explicitly requires image uploads under 500 ms end-to-end, or plans to host very large catalogs on a 453 MB 1-vCPU VPS, scope a follow-up (async/background media processing or larger native image/JPEG pipeline and memory profiling) before calling those two items fully closed. For the hidden demo, Lighthouse SEO intentionally stays low because of `noindex`, and Best-Practices 93 / intermittent listing CLS are minor follow-ups rather than blockers.

---

## 6. Plain-language client summary (what you can say)

> We improved the catalog platform on all fronts we targeted. The public storefront now scores **98–99 on mobile Lighthouse performance** (97–100 desktop) with a **95–100 accessibility** score, and tested from a second server through Cloudflare it serves cached pages at around **280 requests per second with ~23 ms median latency**. The admin back office handles around **2.3× more simultaneous admin activity** than before (about **3,570 requests/sec at 10 concurrent users**, ~2.65 ms median locally), and image processing is about **2× faster locally**, cutting a typical two-photo production upload from around **1.3–1.4 seconds to just under 1 second**. We validated the system at **5,000 products, 10,000 variants and 10,000 images** with no errors, and a 1,000-row import applies in about **0.26 seconds**. The demo is intentionally hidden from search engines, so its Lighthouse SEO score is low by design. One remaining optimization opportunity is getting image uploads below 0.5 seconds end-to-end and memory-profiling very large catalogs on the small 1-vCPU server.

---

## 7. Reproduce / rerun (commands)

```bash
# from repo root (catalog-template scope)
cd online-catalog-template/catalog-template && go test ./... && go test -race ./internal/activitylog ./internal/store ./internal/admin ./internal/app ./internal/media
cd .. && ./online-catalog-template/scripts/e2e.sh

# local concurrency A/B (temp DB)
node online-catalog-template/scripts/concurrency-bench.mjs --binary /path/to/catalog --stages 5,10,25 --duration 5 --warmup 2
node online-catalog-template/scripts/concurrency-bench.mjs --binary /path/to/catalog --db-max-open-conns 4 --stages 5,10,25 --duration 5 --warmup 2

# media microbenchmarks (pure Go; native via LD_LIBRARY_PATH with libwebp.so + libwebpdemux.so symlinks)
cd online-catalog-template/catalog-template && go test ./internal/media -run '^$' -bench 'Benchmark(SaveProductImage|SaveBrandUploads|FixtureSave|MediaStages)$' -benchmem -benchtime=5x

# scale validation
node online-catalog-template/scripts/scale-bench.mjs --sizes 500,1000,5000 --out /tmp/scale.json

# Lighthouse baseline/final (needs Chrome + npx)
node online-catalog-template/scripts/lighthouse-audit.mjs --base-url https://demo-catalog.boardwallfloor.cloud --out-dir /tmp/lighthouse --paths "/,/produk,/p/botol-ester,/c/alat-dapur,/admin/masuk" --presets mobile,desktop

# deploy
cd online-catalog-template/ansible && ansible-playbook playbooks/site.yml -e catalog_rebuild=true -e catalog_version=<version>
```

Live admin benchmark uses credentials from `~/.config/catalog/secrets/DEMO_ADMIN_EMAIL` / `DEMO_ADMIN_PASSWORD` via env and `--external-base-url ... --cleanup --qr-slug ...`; back up settings/brand assets first and restore with `online-catalog-template/scripts/admin-settings-restore.mjs` afterward.

---

## 8. Raw data (Phase 2)

The following are the complete Phase 2 raw files (benchmark JSON, microbenchmark text, monitor CSV, Lighthouse summaries) embedded verbatim. The 20 per-page Lighthouse raw reports (about 13.5 MB) are intentionally not embedded to keep this file usable; they are present in `docs/lighthouse/2026-12-24-{baseline,final}/` and listed with SHA-256 below. All raw files contain no credentials/cookies/tokens.

### Lighthouse raw per-page report manifest (not embedded; stored in repo)

| File | Bytes | SHA-256 |
| :--- | ---: | :--- |
| `docs/lighthouse/2026-12-24-baseline/admin-masuk-desktop.json` | 359,925 | `6ad141e9644fac36c7cfce968d4ae3efd260d195dd53da8af75a1de62dbf9635` |
| `docs/lighthouse/2026-12-24-baseline/admin-masuk-mobile.json` | 423,295 | `44a86b76b8e9a70e966d5effc9378125faa705d0449bbe0a6610fb57acd6c2e5` |
| `docs/lighthouse/2026-12-24-baseline/c-alat-dapur-desktop.json` | 726,417 | `cb2ddc171425b42c6eea69130f5148439b1eb71881be0c7ad10ef1879abe7b2e` |
| `docs/lighthouse/2026-12-24-baseline/c-alat-dapur-mobile.json` | 632,464 | `13e927cddfe8da40c656af12caf06c6351d1db543ad5824332dd014219e87f9e` |
| `docs/lighthouse/2026-12-24-baseline/home-desktop.json` | 852,621 | `7c0f4021886912dbc448faeb15981499ddc0257bf9c85c668936403e2256e1f8` |
| `docs/lighthouse/2026-12-24-baseline/home-mobile.json` | 807,325 | `4b4df80d7e53bbe2cd876ab20647bd670b8e74a302d643c39ae6e4bacf00b7bf` |
| `docs/lighthouse/2026-12-24-baseline/p-botol-ester-desktop.json` | 756,314 | `e65e8ac607aa1d7598d7cab23f320ac3fbb16c84873df8a1a901213cc6e12205` |
| `docs/lighthouse/2026-12-24-baseline/p-botol-ester-mobile.json` | 750,840 | `e8f2530f63ab7fe7a8f10227d8bcafbd98f61b62f7a4e69a61b5539a5b83a6a5` |
| `docs/lighthouse/2026-12-24-baseline/produk-desktop.json` | 961,332 | `c74a82beae0434cd543ab1d3e2f8153bdb869f0b9be25778c9247403cfe7c6ba` |
| `docs/lighthouse/2026-12-24-baseline/produk-mobile.json` | 754,371 | `9d11ba40d5f636548c75ff3004c3b85fa261fbe09a8bbc0df8667732673f2b6b` |
| `docs/lighthouse/2026-12-24-final/admin-masuk-desktop.json` | 377,659 | `33210b4548aad19c6bc0e9ffa85f26d3f741a91336297f6c5bc0335bb7eca48e` |
| `docs/lighthouse/2026-12-24-final/admin-masuk-mobile.json` | 423,487 | `38c1a8b3dd8edce87770fb1eea0fa35e30b0d3c6d5d23241e005f4be1e6ba174` |
| `docs/lighthouse/2026-12-24-final/c-alat-dapur-desktop.json` | 757,977 | `4281316f429cdb1b8d1102b8f9e9ae1e8f85ca0cc8da31aa2fbc4fe7142df06a` |
| `docs/lighthouse/2026-12-24-final/c-alat-dapur-mobile.json` | 629,941 | `28ce2ccc024532f5ce1260d24e72b7cce8b8b817d03ea082ce1491ce8b485b18` |
| `docs/lighthouse/2026-12-24-final/home-desktop.json` | 802,495 | `3f93ce7296a64552af19133071468f28614f7c5548bd276830c0c659b213b104` |
| `docs/lighthouse/2026-12-24-final/home-mobile.json` | 770,158 | `1fc2fcf0ddc22e87a364fcd44ab8a61a9146a8d1f1a52e785257f5089daed44c` |
| `docs/lighthouse/2026-12-24-final/p-botol-ester-desktop.json` | 781,775 | `b68737102e5a5ff268e3dc22245bc5421763c1680e2b2cc8e75ca5566d9b8749` |
| `docs/lighthouse/2026-12-24-final/p-botol-ester-mobile.json` | 755,051 | `6d89c57f8937a3c052ba9264be5be06f36606ada0abce6e9d1c283f56a5b7d60` |
| `docs/lighthouse/2026-12-24-final/produk-desktop.json` | 913,032 | `307fe32c32aded99d0769f83fe3e5292d2aeb07a6a00918a2237dca1159e9d3f` |
| `docs/lighthouse/2026-12-24-final/produk-mobile.json` | 730,704 | `7e1f65098431a4219f90e86bd87dc3f542da66e8c2e436113324384b7655697b` |

### `docs/load-tests/2026-12-24-phase2/raw/admin-bench-import1000.json` (21,448 bytes, sha256 `f0d09ed093c17a9b71fb5fbc930a91478b471becaa3a9e70f3cbd2342fa05f47`)

~~~~json
{
  "description": "Phase 0 baseline benchmark of all admin GET/POST actions on a disposable loopback temp DB.",
  "info": {
    "runId": "US3TO",
    "node": "v22.22.2",
    "args": {
      "reads": 1,
      "heavyReads": 1,
      "writes": 1,
      "importRows": 1000,
      "out": "docs/load-tests/2026-12-24-phase2/raw/admin-bench-import1000.json",
      "keep": false,
      "binary": "",
      "tmpDir": "",
      "externalBaseUrl": "",
      "cleanup": false,
      "qrSlug": "botol-minum-termos-500-ml"
    },
    "startedAt": "2026-12-24T00:58:29.340Z",
    "baseUrl": "http://127.0.0.1:36135",
    "binary": "catalog dev",
    "gitHead": "7a70740",
    "external": false,
    "reusedBinary": false,
    "loginCsrfPresent": true,
    "importJob": {
      "id": 3,
      "rows": 1000,
      "polls": 8,
      "totalMs": 255.6,
      "done": true,
      "localPhoto": "/media/23/87d0e22990cae48b-1200.webp"
    },
    "dbBytes": 577536,
    "mediaFiles": 259,
    "finishedAt": "2026-12-24T00:58:37.392Z",
    "serverWarningCount": 0
  },
  "scenarios": [
    {
      "name": "auth.login_page",
      "count": 1,
      "errors": 0,
      "statuses": {
        "200": 1
      },
      "totalMs": 3.8,
      "minMs": 3.83,
      "avgMs": 3.83,
      "p50Ms": 3.83,
      "p90Ms": 3.83,
      "p95Ms": 3.83,
      "p99Ms": 3.83,
      "maxMs": 3.83,
      "rps": 261.1,
      "avgBytes": 2031
    },
    {
      "name": "auth.login_bad_csrf",
      "count": 1,
      "errors": 0,
      "statuses": {
        "403": 1
      },
      "totalMs": 4.4,
      "minMs": 4.44,
      "avgMs": 4.44,
      "p50Ms": 4.44,
      "p90Ms": 4.44,
      "p95Ms": 4.44,
      "p99Ms": 4.44,
      "maxMs": 4.44,
      "rps": 225.5,
      "avgBytes": 2153
    },
    {
      "name": "auth.login_wrong_password",
      "count": 1,
      "errors": 0,
      "statuses": {
        "401": 1
      },
      "totalMs": 30.3,
      "minMs": 30.35,
      "avgMs": 30.35,
      "p50Ms": 30.35,
      "p90Ms": 30.35,
      "p95Ms": 30.35,
      "p99Ms": 30.35,
      "maxMs": 30.35,
      "rps": 33,
      "avgBytes": 2136
    },
    {
      "name": "auth.login",
      "count": 4,
      "errors": 0,
      "statuses": {
        "303": 4
      },
      "totalMs": 110.5,
      "minMs": 22.31,
      "avgMs": 27.63,
      "p50Ms": 28.56,
      "p90Ms": 30.76,
      "p95Ms": 30.76,
      "p99Ms": 30.76,
      "maxMs": 30.76,
      "rps": 36.2,
      "avgBytes": 0
    },
    {
      "name": "dashboard",
      "count": 1,
      "errors": 0,
      "statuses": {
        "200": 1
      },
      "totalMs": 3.6,
      "minMs": 3.57,
      "avgMs": 3.57,
      "p50Ms": 3.57,
      "p90Ms": 3.57,
      "p95Ms": 3.57,
      "p99Ms": 3.57,
      "maxMs": 3.57,
      "rps": 280.4,
      "avgBytes": 20113
    },
    {
      "name": "dashboard.tab.produk",
      "count": 1,
      "errors": 0,
      "statuses": {
        "200": 1
      },
      "totalMs": 1.4,
      "minMs": 1.39,
      "avgMs": 1.39,
      "p50Ms": 1.39,
      "p90Ms": 1.39,
      "p95Ms": 1.39,
      "p99Ms": 1.39,
      "maxMs": 1.39,
      "rps": 716.9,
      "avgBytes": 56929
    },
    {
      "name": "dashboard.tab.produk.search",
      "count": 1,
      "errors": 0,
      "statuses": {
        "200": 1
      },
      "totalMs": 1.1,
      "minMs": 1.1,
      "avgMs": 1.1,
      "p50Ms": 1.1,
      "p90Ms": 1.1,
      "p95Ms": 1.1,
      "p99Ms": 1.1,
      "maxMs": 1.1,
      "rps": 910.9,
      "avgBytes": 16474
    },
    {
      "name": "dashboard.tab.produk.new",
      "count": 1,
      "errors": 0,
      "statuses": {
        "200": 1
      },
      "totalMs": 1,
      "minMs": 1.04,
      "avgMs": 1.04,
      "p50Ms": 1.04,
      "p90Ms": 1.04,
      "p95Ms": 1.04,
      "p99Ms": 1.04,
      "maxMs": 1.04,
      "rps": 957.7,
      "avgBytes": 18768
    },
    {
      "name": "dashboard.tab.produk.edit",
      "count": 1,
      "errors": 0,
      "statuses": {
        "200": 1
      },
      "totalMs": 0.9,
      "minMs": 0.91,
      "avgMs": 0.91,
      "p50Ms": 0.91,
      "p90Ms": 0.91,
      "p95Ms": 0.91,
      "p99Ms": 0.91,
      "maxMs": 0.91,
      "rps": 1104.2,
      "avgBytes": 39794
    },
    {
      "name": "dashboard.tab.kategori",
      "count": 1,
      "errors": 0,
      "statuses": {
        "200": 1
      },
      "totalMs": 1.4,
      "minMs": 1.36,
      "avgMs": 1.36,
      "p50Ms": 1.36,
      "p90Ms": 1.36,
      "p95Ms": 1.36,
      "p99Ms": 1.36,
      "maxMs": 1.36,
      "rps": 736.3,
      "avgBytes": 41750
    },
    {
      "name": "dashboard.tab.pengaturan",
      "count": 1,
      "errors": 0,
      "statuses": {
        "200": 1
      },
      "totalMs": 2.5,
      "minMs": 2.52,
      "avgMs": 2.52,
      "p50Ms": 2.52,
      "p90Ms": 2.52,
      "p95Ms": 2.52,
      "p99Ms": 2.52,
      "maxMs": 2.52,
      "rps": 396.6,
      "avgBytes": 73521
    },
    {
      "name": "dashboard.tab.impor_ekspor",
      "count": 1,
      "errors": 0,
      "statuses": {
        "200": 1
      },
      "totalMs": 0.8,
      "minMs": 0.85,
      "avgMs": 0.85,
      "p50Ms": 0.85,
      "p90Ms": 0.85,
      "p95Ms": 0.85,
      "p99Ms": 0.85,
      "maxMs": 0.85,
      "rps": 1179.1,
      "avgBytes": 14368
    },
    {
      "name": "dashboard.tab.impor_riwayat",
      "count": 1,
      "errors": 0,
      "statuses": {
        "200": 1
      },
      "totalMs": 0.8,
      "minMs": 0.76,
      "avgMs": 0.76,
      "p50Ms": 0.76,
      "p90Ms": 0.76,
      "p95Ms": 0.76,
      "p99Ms": 0.76,
      "maxMs": 0.76,
      "rps": 1314.3,
      "avgBytes": 7783
    },
    {
      "name": "dashboard.tab.impor_riwayat_live",
      "count": 1,
      "errors": 0,
      "statuses": {
        "200": 1
      },
      "totalMs": 0.6,
      "minMs": 0.56,
      "avgMs": 0.56,
      "p50Ms": 0.56,
      "p90Ms": 0.56,
      "p95Ms": 0.56,
      "p99Ms": 0.56,
      "maxMs": 0.56,
      "rps": 1780.5,
      "avgBytes": 956
    },
    {
      "name": "dashboard.tab.analitik.7d",
      "count": 1,
      "errors": 0,
      "statuses": {
        "200": 1
      },
      "totalMs": 0.9,
      "minMs": 0.86,
      "avgMs": 0.86,
      "p50Ms": 0.86,
      "p90Ms": 0.86,
      "p95Ms": 0.86,
      "p99Ms": 0.86,
      "maxMs": 0.86,
      "rps": 1169.1,
      "avgBytes": 12160
    },
    {
      "name": "dashboard.tab.analitik.30d",
      "count": 1,
      "errors": 0,
      "statuses": {
        "200": 1
      },
      "totalMs": 0.6,
      "minMs": 0.63,
      "avgMs": 0.63,
      "p50Ms": 0.63,
      "p90Ms": 0.63,
      "p95Ms": 0.63,
      "p99Ms": 0.63,
      "maxMs": 0.63,
      "rps": 1579.8,
      "avgBytes": 12163
    },
    {
      "name": "dashboard.tab.analitik.all",
      "count": 1,
      "errors": 0,
      "statuses": {
        "200": 1
      },
      "totalMs": 0.7,
      "minMs": 0.71,
      "avgMs": 0.71,
      "p50Ms": 0.71,
      "p90Ms": 0.71,
      "p95Ms": 0.71,
      "p99Ms": 0.71,
      "maxMs": 0.71,
      "rps": 1408.1,
      "avgBytes": 12131
    },
    {
      "name": "export.csv",
      "count": 1,
      "errors": 0,
      "statuses": {
        "200": 1
      },
      "totalMs": 0.8,
      "minMs": 0.82,
      "avgMs": 0.82,
      "p50Ms": 0.82,
      "p90Ms": 0.82,
      "p95Ms": 0.82,
      "p99Ms": 0.82,
      "maxMs": 0.82,
      "rps": 1225.8,
      "avgBytes": 15533
    },
    {
      "name": "export.xlsx",
      "count": 1,
      "errors": 0,
      "statuses": {
        "200": 1
      },
      "totalMs": 6,
      "minMs": 5.97,
      "avgMs": 5.97,
      "p50Ms": 5.97,
      "p90Ms": 5.97,
      "p95Ms": 5.97,
      "p99Ms": 5.97,
      "maxMs": 5.97,
      "rps": 167.4,
      "avgBytes": 16378
    },
    {
      "name": "analytics.csv",
      "count": 1,
      "errors": 0,
      "statuses": {
        "200": 1
      },
      "totalMs": 0.9,
      "minMs": 0.94,
      "avgMs": 0.94,
      "p50Ms": 0.94,
      "p90Ms": 0.94,
      "p95Ms": 0.94,
      "p99Ms": 0.94,
      "maxMs": 0.94,
      "rps": 1058.9,
      "avgBytes": 101
    },
    {
      "name": "qr.home.png",
      "count": 1,
      "errors": 0,
      "statuses": {
        "200": 1
      },
      "totalMs": 5.6,
      "minMs": 5.64,
      "avgMs": 5.64,
      "p50Ms": 5.64,
      "p90Ms": 5.64,
      "p95Ms": 5.64,
      "p99Ms": 5.64,
      "maxMs": 5.64,
      "rps": 177.5,
      "avgBytes": 884
    },
    {
      "name": "qr.home.svg",
      "count": 1,
      "errors": 0,
      "statuses": {
        "200": 1
      },
      "totalMs": 1.3,
      "minMs": 1.33,
      "avgMs": 1.33,
      "p50Ms": 1.33,
      "p90Ms": 1.33,
      "p95Ms": 1.33,
      "p99Ms": 1.33,
      "maxMs": 1.33,
      "rps": 751.4,
      "avgBytes": 6090
    },
    {
      "name": "qr.product.png",
      "count": 1,
      "errors": 0,
      "statuses": {
        "200": 1
      },
      "totalMs": 5.9,
      "minMs": 5.92,
      "avgMs": 5.92,
      "p50Ms": 5.92,
      "p90Ms": 5.92,
      "p95Ms": 5.92,
      "p99Ms": 5.92,
      "maxMs": 5.92,
      "rps": 168.8,
      "avgBytes": 959
    },
    {
      "name": "qr.product.svg",
      "count": 1,
      "errors": 0,
      "statuses": {
        "200": 1
      },
      "totalMs": 1.2,
      "minMs": 1.16,
      "avgMs": 1.16,
      "p50Ms": 1.16,
      "p90Ms": 1.16,
      "p95Ms": 1.16,
      "p99Ms": 1.16,
      "maxMs": 1.16,
      "rps": 865.4,
      "avgBytes": 7589
    },
    {
      "name": "product.create",
      "count": 1,
      "errors": 0,
      "statuses": {
        "303": 1
      },
      "totalMs": 1.1,
      "minMs": 1.12,
      "avgMs": 1.12,
      "p50Ms": 1.12,
      "p90Ms": 1.12,
      "p95Ms": 1.12,
      "p99Ms": 1.12,
      "maxMs": 1.12,
      "rps": 895.4,
      "avgBytes": 0
    },
    {
      "name": "product.update",
      "count": 1,
      "errors": 0,
      "statuses": {
        "303": 1
      },
      "totalMs": 1.2,
      "minMs": 1.18,
      "avgMs": 1.18,
      "p50Ms": 1.18,
      "p90Ms": 1.18,
      "p95Ms": 1.18,
      "p99Ms": 1.18,
      "maxMs": 1.18,
      "rps": 846.4,
      "avgBytes": 0
    },
    {
      "name": "product.toggle",
      "count": 1,
      "errors": 0,
      "statuses": {
        "303": 1
      },
      "totalMs": 1,
      "minMs": 0.96,
      "avgMs": 0.96,
      "p50Ms": 0.96,
      "p90Ms": 0.96,
      "p95Ms": 0.96,
      "p99Ms": 0.96,
      "maxMs": 0.96,
      "rps": 1042.5,
      "avgBytes": 0
    },
    {
      "name": "product.duplicate",
      "count": 1,
      "errors": 0,
      "statuses": {
        "303": 1
      },
      "totalMs": 0.8,
      "minMs": 0.8,
      "avgMs": 0.8,
      "p50Ms": 0.8,
      "p90Ms": 0.8,
      "p95Ms": 0.8,
      "p99Ms": 0.8,
      "maxMs": 0.8,
      "rps": 1245.4,
      "avgBytes": 0
    },
    {
      "name": "product.delete",
      "count": 2,
      "errors": 0,
      "statuses": {
        "303": 2
      },
      "totalMs": 2.2,
      "minMs": 0.74,
      "avgMs": 1.1,
      "p50Ms": 0.74,
      "p90Ms": 1.47,
      "p95Ms": 1.47,
      "p99Ms": 1.47,
      "maxMs": 1.47,
      "rps": 907.5,
      "avgBytes": 0
    },
    {
      "name": "product.create_validation_fail",
      "count": 1,
      "errors": 0,
      "statuses": {
        "422": 1
      },
      "totalMs": 2.6,
      "minMs": 2.57,
      "avgMs": 2.57,
      "p50Ms": 2.57,
      "p90Ms": 2.57,
      "p95Ms": 2.57,
      "p99Ms": 2.57,
      "maxMs": 2.57,
      "rps": 389.8,
      "avgBytes": 23874
    },
    {
      "name": "product.bulk_delete",
      "count": 3,
      "errors": 0,
      "statuses": {
        "303": 3
      },
      "totalMs": 3.6,
      "minMs": 0.96,
      "avgMs": 1.21,
      "p50Ms": 1.27,
      "p90Ms": 1.4,
      "p95Ms": 1.4,
      "p99Ms": 1.4,
      "maxMs": 1.4,
      "rps": 827,
      "avgBytes": 0
    },
    {
      "name": "image.upload",
      "count": 3,
      "errors": 0,
      "statuses": {
        "303": 3
      },
      "totalMs": 593,
      "minMs": 196.89,
      "avgMs": 197.66,
      "p50Ms": 197.83,
      "p90Ms": 198.27,
      "p95Ms": 198.27,
      "p99Ms": 198.27,
      "maxMs": 198.27,
      "rps": 5.1,
      "avgBytes": 0
    },
    {
      "name": "image.primary",
      "count": 3,
      "errors": 0,
      "statuses": {
        "303": 3
      },
      "totalMs": 2.7,
      "minMs": 0.7,
      "avgMs": 0.91,
      "p50Ms": 0.81,
      "p90Ms": 1.23,
      "p95Ms": 1.23,
      "p99Ms": 1.23,
      "maxMs": 1.23,
      "rps": 1096.3,
      "avgBytes": 0
    },
    {
      "name": "image.move",
      "count": 6,
      "errors": 0,
      "statuses": {
        "303": 6
      },
      "totalMs": 5.1,
      "minMs": 0.59,
      "avgMs": 0.84,
      "p50Ms": 0.81,
      "p90Ms": 1.1,
      "p95Ms": 1.1,
      "p99Ms": 1.1,
      "maxMs": 1.1,
      "rps": 1185.7,
      "avgBytes": 0
    },
    {
      "name": "image.alt",
      "count": 3,
      "errors": 0,
      "statuses": {
        "303": 3
      },
      "totalMs": 2.6,
      "minMs": 0.58,
      "avgMs": 0.86,
      "p50Ms": 0.88,
      "p90Ms": 1.12,
      "p95Ms": 1.12,
      "p99Ms": 1.12,
      "maxMs": 1.12,
      "rps": 1167.7,
      "avgBytes": 0
    },
    {
      "name": "image.delete",
      "count": 3,
      "errors": 0,
      "statuses": {
        "303": 3
      },
      "totalMs": 2.2,
      "minMs": 0.73,
      "avgMs": 0.75,
      "p50Ms": 0.75,
      "p90Ms": 0.75,
      "p95Ms": 0.75,
      "p99Ms": 0.75,
      "maxMs": 0.75,
      "rps": 1340,
      "avgBytes": 0
    },
    {
      "name": "category.create",
      "count": 1,
      "errors": 0,
      "statuses": {
        "303": 1
      },
      "totalMs": 0.8,
      "minMs": 0.83,
      "avgMs": 0.83,
      "p50Ms": 0.83,
      "p90Ms": 0.83,
      "p95Ms": 0.83,
      "p99Ms": 0.83,
      "maxMs": 0.83,
      "rps": 1205.4,
      "avgBytes": 0
    },
    {
      "name": "category.update",
      "count": 1,
      "errors": 0,
      "statuses": {
        "303": 1
      },
      "totalMs": 0.7,
      "minMs": 0.67,
      "avgMs": 0.67,
      "p50Ms": 0.67,
      "p90Ms": 0.67,
      "p95Ms": 0.67,
      "p99Ms": 0.67,
      "maxMs": 0.67,
      "rps": 1494.5,
      "avgBytes": 0
    },
    {
      "name": "category.move",
      "count": 2,
      "errors": 0,
      "statuses": {
        "303": 2
      },
      "totalMs": 1.5,
      "minMs": 0.69,
      "avgMs": 0.74,
      "p50Ms": 0.69,
      "p90Ms": 0.79,
      "p95Ms": 0.79,
      "p99Ms": 0.79,
      "maxMs": 0.79,
      "rps": 1357.7,
      "avgBytes": 0
    },
    {
      "name": "category.delete",
      "count": 3,
      "errors": 0,
      "statuses": {
        "303": 3
      },
      "totalMs": 2.1,
      "minMs": 0.56,
      "avgMs": 0.71,
      "p50Ms": 0.68,
      "p90Ms": 0.89,
      "p95Ms": 0.89,
      "p99Ms": 0.89,
      "maxMs": 0.89,
      "rps": 1403.8,
      "avgBytes": 0
    },
    {
      "name": "category.create_svg_upload",
      "count": 1,
      "errors": 0,
      "statuses": {
        "303": 1
      },
      "totalMs": 1,
      "minMs": 0.96,
      "avgMs": 0.96,
      "p50Ms": 0.96,
      "p90Ms": 0.96,
      "p95Ms": 0.96,
      "p99Ms": 0.96,
      "maxMs": 0.96,
      "rps": 1044.6,
      "avgBytes": 0
    },
    {
      "name": "category.update_svg_to_unicode",
      "count": 2,
      "errors": 0,
      "statuses": {
        "303": 2
      },
      "totalMs": 2,
      "minMs": 0.65,
      "avgMs": 0.98,
      "p50Ms": 0.65,
      "p90Ms": 1.31,
      "p95Ms": 1.31,
      "p99Ms": 1.31,
      "maxMs": 1.31,
      "rps": 1020.9,
      "avgBytes": 0
    },
    {
      "name": "category.create_svg_code",
      "count": 1,
      "errors": 0,
      "statuses": {
        "303": 1
      },
      "totalMs": 0.6,
      "minMs": 0.62,
      "avgMs": 0.62,
      "p50Ms": 0.62,
      "p90Ms": 0.62,
      "p95Ms": 0.62,
      "p99Ms": 0.62,
      "maxMs": 0.62,
      "rps": 1605.3,
      "avgBytes": 0
    },
    {
      "name": "settings.save",
      "count": 3,
      "errors": 0,
      "statuses": {
        "303": 3
      },
      "totalMs": 3.4,
      "minMs": 0.92,
      "avgMs": 1.15,
      "p50Ms": 0.95,
      "p90Ms": 1.56,
      "p95Ms": 1.56,
      "p99Ms": 1.56,
      "maxMs": 1.56,
      "rps": 872.4,
      "avgBytes": 0
    },
    {
      "name": "settings.save_with_uploads",
      "count": 3,
      "errors": 0,
      "statuses": {
        "303": 3
      },
      "totalMs": 358.2,
      "minMs": 116.68,
      "avgMs": 119.39,
      "p50Ms": 120.24,
      "p90Ms": 121.25,
      "p95Ms": 121.25,
      "p99Ms": 121.25,
      "maxMs": 121.25,
      "rps": 8.4,
      "avgBytes": 0
    },
    {
      "name": "settings.validation_fail",
      "count": 1,
      "errors": 0,
      "statuses": {
        "422": 1
      },
      "totalMs": 3.5,
      "minMs": 3.52,
      "avgMs": 3.52,
      "p50Ms": 3.52,
      "p90Ms": 3.52,
      "p95Ms": 3.52,
      "p99Ms": 3.52,
      "maxMs": 3.52,
      "rps": 284.3,
      "avgBytes": 84433
    },
    {
      "name": "settings.save_full",
      "count": 3,
      "errors": 0,
      "statuses": {
        "303": 3
      },
      "totalMs": 5.2,
      "minMs": 1.62,
      "avgMs": 1.74,
      "p50Ms": 1.69,
      "p90Ms": 1.91,
      "p95Ms": 1.91,
      "p99Ms": 1.91,
      "maxMs": 1.91,
      "rps": 574.3,
      "avgBytes": 0
    },
    {
      "name": "import.preview",
      "count": 1,
      "errors": 0,
      "statuses": {
        "200": 1
      },
      "totalMs": 64.5,
      "minMs": 64.49,
      "avgMs": 64.49,
      "p50Ms": 64.49,
      "p90Ms": 64.49,
      "p95Ms": 64.49,
      "p99Ms": 64.49,
      "maxMs": 64.49,
      "rps": 15.5,
      "avgBytes": 1053074
    },
    {
      "name": "import.apply_request",
      "count": 1,
      "errors": 0,
      "statuses": {
        "303": 1
      },
      "totalMs": 59.5,
      "minMs": 59.48,
      "avgMs": 59.48,
      "p50Ms": 59.48,
      "p90Ms": 59.48,
      "p95Ms": 59.48,
      "p99Ms": 59.48,
      "maxMs": 59.48,
      "rps": 16.8,
      "avgBytes": 0
    },
    {
      "name": "import.job_poll",
      "count": 8,
      "errors": 0,
      "statuses": {
        "200": 8
      },
      "totalMs": 17.6,
      "minMs": 0.87,
      "avgMs": 2.2,
      "p50Ms": 1.09,
      "p90Ms": 9.49,
      "p95Ms": 9.49,
      "p99Ms": 9.49,
      "maxMs": 9.49,
      "rps": 455.5,
      "avgBytes": 48438
    },
    {
      "name": "import.apply_total",
      "count": 1,
      "errors": 0,
      "statuses": {
        "ok": 1
      },
      "totalMs": 255.6,
      "minMs": 255.61,
      "avgMs": 255.61,
      "p50Ms": 255.61,
      "p90Ms": 255.61,
      "p95Ms": 255.61,
      "p99Ms": 255.61,
      "maxMs": 255.61,
      "rps": 3.9,
      "avgBytes": 0
    },
    {
      "name": "import.job_page",
      "count": 2,
      "errors": 0,
      "statuses": {
        "200": 2
      },
      "totalMs": 19.1,
      "minMs": 9.36,
      "avgMs": 9.55,
      "p50Ms": 9.36,
      "p90Ms": 9.74,
      "p95Ms": 9.74,
      "p99Ms": 9.74,
      "maxMs": 9.74,
      "rps": 104.7,
      "avgBytes": 388222
    },
    {
      "name": "admin.dashboard.after_import",
      "count": 2,
      "errors": 0,
      "statuses": {
        "200": 2
      },
      "totalMs": 7.1,
      "minMs": 3.53,
      "avgMs": 3.56,
      "p50Ms": 3.53,
      "p90Ms": 3.59,
      "p95Ms": 3.59,
      "p99Ms": 3.59,
      "maxMs": 3.59,
      "rps": 280.8,
      "avgBytes": 19792
    },
    {
      "name": "export.csv.after_import",
      "count": 2,
      "errors": 0,
      "statuses": {
        "200": 2
      },
      "totalMs": 11.8,
      "minMs": 5.35,
      "avgMs": 5.91,
      "p50Ms": 5.35,
      "p90Ms": 6.48,
      "p95Ms": 6.48,
      "p99Ms": 6.48,
      "maxMs": 6.48,
      "rps": 169.1,
      "avgBytes": 129512
    },
    {
      "name": "export.xlsx.after_import",
      "count": 2,
      "errors": 0,
      "statuses": {
        "200": 2
      },
      "totalMs": 123.5,
      "minMs": 61.38,
      "avgMs": 61.75,
      "p50Ms": 61.38,
      "p90Ms": 62.12,
      "p95Ms": 62.12,
      "p99Ms": 62.12,
      "maxMs": 62.12,
      "rps": 16.2,
      "avgBytes": 108684
    },
    {
      "name": "dashboard.tab.impor_riwayat.after_import",
      "count": 2,
      "errors": 0,
      "statuses": {
        "200": 2
      },
      "totalMs": 2.8,
      "minMs": 1.27,
      "avgMs": 1.4,
      "p50Ms": 1.27,
      "p90Ms": 1.53,
      "p95Ms": 1.53,
      "p99Ms": 1.53,
      "maxMs": 1.53,
      "rps": 714.8,
      "avgBytes": 10921
    },
    {
      "name": "import.preview_invalid_rows",
      "count": 2,
      "errors": 0,
      "statuses": {
        "200": 2
      },
      "totalMs": 3.7,
      "minMs": 1.77,
      "avgMs": 1.83,
      "p50Ms": 1.77,
      "p90Ms": 1.89,
      "p95Ms": 1.89,
      "p99Ms": 1.89,
      "maxMs": 1.89,
      "rps": 546.7,
      "avgBytes": 11591
    },
    {
      "name": "auth.logout",
      "count": 3,
      "errors": 0,
      "statuses": {
        "303": 3
      },
      "totalMs": 2.7,
      "minMs": 0.72,
      "avgMs": 0.89,
      "p50Ms": 0.98,
      "p90Ms": 0.99,
      "p95Ms": 0.99,
      "p99Ms": 0.99,
      "maxMs": 0.99,
      "rps": 1117.8,
      "avgBytes": 0
    },
    {
      "name": "auth.login_rate_limited",
      "count": 1,
      "errors": 0,
      "statuses": {
        "429": 1
      },
      "totalMs": 1.5,
      "minMs": 1.48,
      "avgMs": 1.48,
      "p50Ms": 1.48,
      "p90Ms": 1.48,
      "p95Ms": 1.48,
      "p99Ms": 1.48,
      "maxMs": 1.48,
      "rps": 676.2,
      "avgBytes": 2090
    }
  ],
  "issues": []
}
~~~~

### `docs/load-tests/2026-12-24-phase2/raw/concurrency-after-async-pool1.json` (1,359 bytes, sha256 `a8045153542f898b9bbfb469e621c32871bce32db1c27a0059b3868903d49663`)

~~~~json
{
  "startedAt": "2026-12-24T00:48:05.416Z",
  "runId": "20261224004805",
  "args": {
    "stages": [
      5,
      10,
      25
    ],
    "duration": 5,
    "warmup": 2,
    "mix": "/admin/=40,/admin/produk=30,/admin/pengaturan=20,/admin/analitik=10",
    "env": []
  },
  "info": {
    "binary": "/tmp/opencode/catalog-phase2-async-pool",
    "env": []
  },
  "stages": [
    {
      "concurrency": 5,
      "requests": 8556,
      "errors": 0,
      "rps": 1709.22,
      "p50ms": 2.748,
      "p95ms": 4.901,
      "p99ms": 5.982,
      "maxMs": 9.306,
      "statuses": {
        "200": 8556
      }
    },
    {
      "concurrency": 10,
      "requests": 8817,
      "errors": 0,
      "rps": 1761.73,
      "p50ms": 5.356,
      "p95ms": 10.212,
      "p99ms": 12.379,
      "maxMs": 17.033,
      "statuses": {
        "200": 8817
      }
    },
    {
      "concurrency": 25,
      "requests": 8608,
      "errors": 0,
      "rps": 1717.55,
      "p50ms": 13.645,
      "p95ms": 28.066,
      "p99ms": 35.389,
      "maxMs": 65.249,
      "statuses": {
        "200": 8608
      }
    }
  ],
  "errors": [],
  "activityDelta": 27268,
  "auditDelta": 1,
  "adminRequests": 27268,
  "adminRequestsMatched": true,
  "dbBytes": 13373688,
  "dbMainBytes": 9117696,
  "serverWarnings": 0,
  "status": "PASS",
  "finishedAt": "2026-12-24T00:48:28.729Z"
}
~~~~

### `docs/load-tests/2026-12-24-phase2/raw/concurrency-baseline.json` (1,355 bytes, sha256 `b2673dcbd82d226ba4ae24b1b7da0a547f05b0c73834210146097f5f3db1d557`)

~~~~json
{
  "startedAt": "2026-12-24T00:45:55.984Z",
  "runId": "20261224004555",
  "args": {
    "stages": [
      5,
      10,
      25
    ],
    "duration": 5,
    "warmup": 2,
    "mix": "/admin/=40,/admin/produk=30,/admin/pengaturan=20,/admin/analitik=10",
    "env": []
  },
  "info": {
    "binary": "/tmp/opencode/catalog-phase2-baseline",
    "env": []
  },
  "stages": [
    {
      "concurrency": 5,
      "requests": 7574,
      "errors": 0,
      "rps": 1513.35,
      "p50ms": 3.149,
      "p95ms": 5.441,
      "p99ms": 6.476,
      "maxMs": 11.398,
      "statuses": {
        "200": 7574
      }
    },
    {
      "concurrency": 10,
      "requests": 7652,
      "errors": 0,
      "rps": 1528.41,
      "p50ms": 6.248,
      "p95ms": 11.4,
      "p99ms": 13.939,
      "maxMs": 19.886,
      "statuses": {
        "200": 7652
      }
    },
    {
      "concurrency": 25,
      "requests": 7644,
      "errors": 0,
      "rps": 1524.53,
      "p50ms": 15.368,
      "p95ms": 31.29,
      "p99ms": 39.281,
      "maxMs": 60.489,
      "statuses": {
        "200": 7644
      }
    }
  ],
  "errors": [],
  "activityDelta": 24181,
  "auditDelta": 1,
  "adminRequests": 24181,
  "adminRequestsMatched": true,
  "dbBytes": 12619544,
  "dbMainBytes": 8445952,
  "serverWarnings": 0,
  "status": "PASS",
  "finishedAt": "2026-12-24T00:46:18.224Z"
}
~~~~

### `docs/load-tests/2026-12-24-phase2/raw/concurrency-pool2.json` (1,431 bytes, sha256 `e7d49939e00216111a74da9c4701d3b7a12119f28233462b68e0eefbb15dc94a`)

~~~~json
{
  "startedAt": "2026-12-24T00:48:29.036Z",
  "runId": "20261224004829",
  "args": {
    "stages": [
      5,
      10,
      25
    ],
    "duration": 5,
    "warmup": 2,
    "mix": "/admin/=40,/admin/produk=30,/admin/pengaturan=20,/admin/analitik=10",
    "env": [
      "APP_DB_MAX_OPEN_CONNS=2"
    ]
  },
  "info": {
    "binary": "/tmp/opencode/catalog-phase2-async-pool",
    "env": [
      "APP_DB_MAX_OPEN_CONNS=2"
    ]
  },
  "stages": [
    {
      "concurrency": 5,
      "requests": 12401,
      "errors": 0,
      "rps": 2477.47,
      "p50ms": 1.965,
      "p95ms": 3.114,
      "p99ms": 4.022,
      "maxMs": 6.587,
      "statuses": {
        "200": 12401
      }
    },
    {
      "concurrency": 10,
      "requests": 14220,
      "errors": 0,
      "rps": 2840.79,
      "p50ms": 3.361,
      "p95ms": 5.7,
      "p99ms": 6.973,
      "maxMs": 10.646,
      "statuses": {
        "200": 14220
      }
    },
    {
      "concurrency": 25,
      "requests": 15000,
      "errors": 0,
      "rps": 2993,
      "p50ms": 7.757,
      "p95ms": 15.484,
      "p99ms": 19.523,
      "maxMs": 32.44,
      "statuses": {
        "200": 15000
      }
    }
  ],
  "errors": [],
  "activityDelta": 42924,
  "auditDelta": 1,
  "adminRequests": 42924,
  "adminRequestsMatched": true,
  "dbBytes": 18417232,
  "dbMainBytes": 13926400,
  "serverWarnings": 0,
  "status": "PASS",
  "finishedAt": "2026-12-24T00:48:52.384Z"
}
~~~~

### `docs/load-tests/2026-12-24-phase2/raw/concurrency-pool4.json` (1,436 bytes, sha256 `e037386a5c8791343263f74f864932385c997a9fffbead494cecad172c6d33ab`)

~~~~json
{
  "startedAt": "2026-12-24T00:48:52.688Z",
  "runId": "20261224004852",
  "args": {
    "stages": [
      5,
      10,
      25
    ],
    "duration": 5,
    "warmup": 2,
    "mix": "/admin/=40,/admin/produk=30,/admin/pengaturan=20,/admin/analitik=10",
    "env": [
      "APP_DB_MAX_OPEN_CONNS=4"
    ]
  },
  "info": {
    "binary": "/tmp/opencode/catalog-phase2-async-pool",
    "env": [
      "APP_DB_MAX_OPEN_CONNS=4"
    ]
  },
  "stages": [
    {
      "concurrency": 5,
      "requests": 13531,
      "errors": 0,
      "rps": 2703.82,
      "p50ms": 1.764,
      "p95ms": 3.051,
      "p99ms": 4.292,
      "maxMs": 15.892,
      "statuses": {
        "200": 13531
      }
    },
    {
      "concurrency": 10,
      "requests": 17883,
      "errors": 0,
      "rps": 3572.65,
      "p50ms": 2.651,
      "p95ms": 4.552,
      "p99ms": 5.89,
      "maxMs": 8.871,
      "statuses": {
        "200": 17883
      }
    },
    {
      "concurrency": 25,
      "requests": 19167,
      "errors": 0,
      "rps": 3826.36,
      "p50ms": 6.095,
      "p95ms": 10.718,
      "p99ms": 13.531,
      "maxMs": 21.036,
      "statuses": {
        "200": 19167
      }
    }
  ],
  "errors": [],
  "activityDelta": 51875,
  "auditDelta": 1,
  "adminRequests": 51875,
  "adminRequestsMatched": true,
  "dbBytes": 22232528,
  "dbMainBytes": 17412096,
  "serverWarnings": 0,
  "status": "PASS",
  "finishedAt": "2026-12-24T00:49:16.065Z"
}
~~~~

### `docs/load-tests/2026-12-24-phase2/raw/concurrency-pool8.json` (1,435 bytes, sha256 `fff7998847bc82ee723c9c3a63c3d7296b894171ceef4b43a0cef5c069e84523`)

~~~~json
{
  "startedAt": "2026-12-24T00:49:16.369Z",
  "runId": "20261224004916",
  "args": {
    "stages": [
      5,
      10,
      25
    ],
    "duration": 5,
    "warmup": 2,
    "mix": "/admin/=40,/admin/produk=30,/admin/pengaturan=20,/admin/analitik=10",
    "env": [
      "APP_DB_MAX_OPEN_CONNS=8"
    ]
  },
  "info": {
    "binary": "/tmp/opencode/catalog-phase2-async-pool",
    "env": [
      "APP_DB_MAX_OPEN_CONNS=8"
    ]
  },
  "stages": [
    {
      "concurrency": 5,
      "requests": 13701,
      "errors": 0,
      "rps": 2737.64,
      "p50ms": 1.76,
      "p95ms": 2.941,
      "p99ms": 3.971,
      "maxMs": 7.032,
      "statuses": {
        "200": 13701
      }
    },
    {
      "concurrency": 10,
      "requests": 18075,
      "errors": 0,
      "rps": 3610.78,
      "p50ms": 2.572,
      "p95ms": 4.653,
      "p99ms": 6.247,
      "maxMs": 19.328,
      "statuses": {
        "200": 18075
      }
    },
    {
      "concurrency": 25,
      "requests": 20437,
      "errors": 0,
      "rps": 4079.64,
      "p50ms": 5.825,
      "p95ms": 9.085,
      "p99ms": 11.406,
      "maxMs": 21.217,
      "statuses": {
        "200": 20437
      }
    }
  ],
  "errors": [],
  "activityDelta": 53525,
  "auditDelta": 1,
  "adminRequests": 53525,
  "adminRequestsMatched": true,
  "dbBytes": 23501192,
  "dbMainBytes": 18165760,
  "serverWarnings": 0,
  "status": "PASS",
  "finishedAt": "2026-12-24T00:49:39.887Z"
}
~~~~

### `docs/load-tests/2026-12-24-phase2/raw/live-admin-bench-after.json` (22,158 bytes, sha256 `8bcd942039591107697eea07b6f3a59a34fe5b3874323de26590be636818fb42`)

~~~~json
{
  "description": "Phase 0 benchmark of all admin GET/POST actions against an external target.",
  "info": {
    "runId": "V2KAK",
    "node": "v22.22.2",
    "args": {
      "reads": 15,
      "heavyReads": 5,
      "writes": 8,
      "importRows": 100,
      "out": "docs/load-tests/2026-12-24-phase2/raw/live-admin-bench-after.json",
      "keep": false,
      "binary": "",
      "tmpDir": "",
      "externalBaseUrl": "https://demo-catalog.boardwallfloor.cloud",
      "cleanup": true,
      "qrSlug": "tumbler-kopi-380-ml"
    },
    "startedAt": "2026-12-24T01:06:37.244Z",
    "baseUrl": "https://demo-catalog.boardwallfloor.cloud",
    "binary": "external",
    "gitHead": "a5a3b3f",
    "external": true,
    "reusedBinary": false,
    "loginCsrfPresent": true,
    "importJob": {
      "id": 57,
      "rows": 100,
      "polls": 2,
      "totalMs": 314.3,
      "done": true,
      "localPhoto": "/media/25/916e3dfe8a58cb00-1200.webp"
    },
    "cleanup": {
      "imageSetupProducts": 3,
      "importedProducts": 100,
      "deletedProducts": 103
    },
    "finishedAt": "2026-12-24T01:07:44.814Z"
  },
  "scenarios": [
    {
      "name": "auth.login_page",
      "count": 5,
      "errors": 0,
      "statuses": {
        "200": 5
      },
      "totalMs": 1177.9,
      "minMs": 94.03,
      "avgMs": 235.59,
      "p50Ms": 136.69,
      "p90Ms": 661.29,
      "p95Ms": 661.29,
      "p99Ms": 661.29,
      "maxMs": 661.29,
      "rps": 4.2,
      "avgBytes": 1883
    },
    {
      "name": "auth.login_bad_csrf",
      "count": 1,
      "errors": 0,
      "statuses": {
        "403": 1
      },
      "totalMs": 86.4,
      "minMs": 86.42,
      "avgMs": 86.42,
      "p50Ms": 86.42,
      "p90Ms": 86.42,
      "p95Ms": 86.42,
      "p99Ms": 86.42,
      "maxMs": 86.42,
      "rps": 11.6,
      "avgBytes": 2005
    },
    {
      "name": "auth.login_wrong_password",
      "count": 1,
      "errors": 0,
      "statuses": {
        "401": 1
      },
      "totalMs": 228.8,
      "minMs": 228.85,
      "avgMs": 228.85,
      "p50Ms": 228.85,
      "p90Ms": 228.85,
      "p95Ms": 228.85,
      "p99Ms": 228.85,
      "maxMs": 228.85,
      "rps": 4.4,
      "avgBytes": 1988
    },
    {
      "name": "auth.login",
      "count": 4,
      "errors": 0,
      "statuses": {
        "303": 4
      },
      "totalMs": 861.9,
      "minMs": 173.31,
      "avgMs": 215.48,
      "p50Ms": 180.27,
      "p90Ms": 324.08,
      "p95Ms": 324.08,
      "p99Ms": 324.08,
      "maxMs": 324.08,
      "rps": 4.6,
      "avgBytes": 0
    },
    {
      "name": "dashboard",
      "count": 15,
      "errors": 0,
      "statuses": {
        "200": 15
      },
      "totalMs": 2743.6,
      "minMs": 82.4,
      "avgMs": 182.9,
      "p50Ms": 106.9,
      "p90Ms": 332.15,
      "p95Ms": 908.74,
      "p99Ms": 908.74,
      "maxMs": 908.74,
      "rps": 5.5,
      "avgBytes": 21752
    },
    {
      "name": "dashboard.tab.produk",
      "count": 15,
      "errors": 0,
      "statuses": {
        "200": 15
      },
      "totalMs": 2581.6,
      "minMs": 101.6,
      "avgMs": 172.11,
      "p50Ms": 121.19,
      "p90Ms": 177.47,
      "p95Ms": 817.15,
      "p99Ms": 817.15,
      "maxMs": 817.15,
      "rps": 5.8,
      "avgBytes": 115915
    },
    {
      "name": "dashboard.tab.produk.search",
      "count": 15,
      "errors": 0,
      "statuses": {
        "200": 15
      },
      "totalMs": 1881.4,
      "minMs": 90.26,
      "avgMs": 125.42,
      "p50Ms": 124.83,
      "p90Ms": 153.32,
      "p95Ms": 175.14,
      "p99Ms": 175.14,
      "maxMs": 175.14,
      "rps": 8,
      "avgBytes": 9676
    },
    {
      "name": "dashboard.tab.produk.new",
      "count": 15,
      "errors": 0,
      "statuses": {
        "200": 15
      },
      "totalMs": 2101.1,
      "minMs": 95.04,
      "avgMs": 140.08,
      "p50Ms": 123.38,
      "p90Ms": 196.21,
      "p95Ms": 257.71,
      "p99Ms": 257.71,
      "maxMs": 257.71,
      "rps": 7.1,
      "avgBytes": 18822
    },
    {
      "name": "dashboard.tab.produk.edit",
      "count": 15,
      "errors": 0,
      "statuses": {
        "200": 15
      },
      "totalMs": 1643.9,
      "minMs": 95.4,
      "avgMs": 109.6,
      "p50Ms": 102.3,
      "p90Ms": 141.61,
      "p95Ms": 146.74,
      "p99Ms": 146.74,
      "maxMs": 146.74,
      "rps": 9.1,
      "avgBytes": 36945
    },
    {
      "name": "dashboard.tab.kategori",
      "count": 15,
      "errors": 0,
      "statuses": {
        "200": 15
      },
      "totalMs": 3661.6,
      "minMs": 93.03,
      "avgMs": 244.11,
      "p50Ms": 109.5,
      "p90Ms": 700.86,
      "p95Ms": 774.24,
      "p99Ms": 774.24,
      "maxMs": 774.24,
      "rps": 4.1,
      "avgBytes": 41804
    },
    {
      "name": "dashboard.tab.pengaturan",
      "count": 15,
      "errors": 0,
      "statuses": {
        "200": 15
      },
      "totalMs": 1653.5,
      "minMs": 99.03,
      "avgMs": 110.23,
      "p50Ms": 108.06,
      "p90Ms": 121.41,
      "p95Ms": 138.48,
      "p99Ms": 138.48,
      "maxMs": 138.48,
      "rps": 9.1,
      "avgBytes": 74078
    },
    {
      "name": "dashboard.tab.impor_ekspor",
      "count": 15,
      "errors": 0,
      "statuses": {
        "200": 15
      },
      "totalMs": 1816.2,
      "minMs": 90.23,
      "avgMs": 121.08,
      "p50Ms": 109.67,
      "p90Ms": 162.7,
      "p95Ms": 207.93,
      "p99Ms": 207.93,
      "maxMs": 207.93,
      "rps": 8.3,
      "avgBytes": 14422
    },
    {
      "name": "dashboard.tab.impor_riwayat",
      "count": 15,
      "errors": 0,
      "statuses": {
        "200": 15
      },
      "totalMs": 1938.1,
      "minMs": 96.3,
      "avgMs": 129.21,
      "p50Ms": 125.17,
      "p90Ms": 159.72,
      "p95Ms": 182.7,
      "p99Ms": 182.7,
      "maxMs": 182.7,
      "rps": 7.7,
      "avgBytes": 34780
    },
    {
      "name": "dashboard.tab.impor_riwayat_live",
      "count": 15,
      "errors": 0,
      "statuses": {
        "200": 15
      },
      "totalMs": 1679.4,
      "minMs": 88.83,
      "avgMs": 111.96,
      "p50Ms": 108.5,
      "p90Ms": 145.82,
      "p95Ms": 172.64,
      "p99Ms": 172.64,
      "maxMs": 172.64,
      "rps": 8.9,
      "avgBytes": 22425
    },
    {
      "name": "dashboard.tab.analitik.7d",
      "count": 15,
      "errors": 0,
      "statuses": {
        "200": 15
      },
      "totalMs": 1663.2,
      "minMs": 88.82,
      "avgMs": 110.88,
      "p50Ms": 107.61,
      "p90Ms": 135.63,
      "p95Ms": 136.82,
      "p99Ms": 136.82,
      "maxMs": 136.82,
      "rps": 9,
      "avgBytes": 25833
    },
    {
      "name": "dashboard.tab.analitik.30d",
      "count": 15,
      "errors": 0,
      "statuses": {
        "200": 15
      },
      "totalMs": 4445,
      "minMs": 92.65,
      "avgMs": 296.34,
      "p50Ms": 124.64,
      "p90Ms": 691.12,
      "p95Ms": 1905.41,
      "p99Ms": 1905.41,
      "maxMs": 1905.41,
      "rps": 3.4,
      "avgBytes": 26366
    },
    {
      "name": "dashboard.tab.analitik.all",
      "count": 15,
      "errors": 0,
      "statuses": {
        "200": 15
      },
      "totalMs": 1961.1,
      "minMs": 95.48,
      "avgMs": 130.74,
      "p50Ms": 109.52,
      "p90Ms": 215.95,
      "p95Ms": 225.28,
      "p99Ms": 225.28,
      "maxMs": 225.28,
      "rps": 7.6,
      "avgBytes": 25685
    },
    {
      "name": "export.csv",
      "count": 5,
      "errors": 0,
      "statuses": {
        "200": 5
      },
      "totalMs": 466.6,
      "minMs": 88.18,
      "avgMs": 93.32,
      "p50Ms": 94.01,
      "p90Ms": 97.99,
      "p95Ms": 97.99,
      "p99Ms": 97.99,
      "maxMs": 97.99,
      "rps": 10.7,
      "avgBytes": 14301
    },
    {
      "name": "export.xlsx",
      "count": 5,
      "errors": 0,
      "statuses": {
        "200": 5
      },
      "totalMs": 712.2,
      "minMs": 112.37,
      "avgMs": 142.44,
      "p50Ms": 118.98,
      "p90Ms": 241.79,
      "p95Ms": 241.79,
      "p99Ms": 241.79,
      "maxMs": 241.79,
      "rps": 7,
      "avgBytes": 15220
    },
    {
      "name": "analytics.csv",
      "count": 5,
      "errors": 0,
      "statuses": {
        "200": 5
      },
      "totalMs": 472.6,
      "minMs": 87.29,
      "avgMs": 94.53,
      "p50Ms": 94.77,
      "p90Ms": 102.48,
      "p95Ms": 102.48,
      "p99Ms": 102.48,
      "maxMs": 102.48,
      "rps": 10.6,
      "avgBytes": 1382
    },
    {
      "name": "qr.home.png",
      "count": 5,
      "errors": 0,
      "statuses": {
        "200": 5
      },
      "totalMs": 527.3,
      "minMs": 98.49,
      "avgMs": 105.46,
      "p50Ms": 106.94,
      "p90Ms": 113.9,
      "p95Ms": 113.9,
      "p99Ms": 113.9,
      "maxMs": 113.9,
      "rps": 9.5,
      "avgBytes": 1000
    },
    {
      "name": "qr.home.svg",
      "count": 5,
      "errors": 0,
      "statuses": {
        "200": 5
      },
      "totalMs": 449,
      "minMs": 85.33,
      "avgMs": 89.8,
      "p50Ms": 86.84,
      "p90Ms": 103.33,
      "p95Ms": 103.33,
      "p99Ms": 103.33,
      "maxMs": 103.33,
      "rps": 11.1,
      "avgBytes": 7964
    },
    {
      "name": "qr.product.png",
      "count": 5,
      "errors": 0,
      "statuses": {
        "200": 5
      },
      "totalMs": 526.7,
      "minMs": 95.6,
      "avgMs": 105.33,
      "p50Ms": 105.14,
      "p90Ms": 112.83,
      "p95Ms": 112.83,
      "p99Ms": 112.83,
      "maxMs": 112.83,
      "rps": 9.5,
      "avgBytes": 1092
    },
    {
      "name": "qr.product.svg",
      "count": 5,
      "errors": 0,
      "statuses": {
        "200": 5
      },
      "totalMs": 510.3,
      "minMs": 86.64,
      "avgMs": 102.07,
      "p50Ms": 99.22,
      "p90Ms": 133.85,
      "p95Ms": 133.85,
      "p99Ms": 133.85,
      "maxMs": 133.85,
      "rps": 9.8,
      "avgBytes": 9626
    },
    {
      "name": "product.create",
      "count": 8,
      "errors": 0,
      "statuses": {
        "303": 8
      },
      "totalMs": 883.8,
      "minMs": 88.79,
      "avgMs": 110.48,
      "p50Ms": 107.65,
      "p90Ms": 145.59,
      "p95Ms": 145.59,
      "p99Ms": 145.59,
      "maxMs": 145.59,
      "rps": 9.1,
      "avgBytes": 0
    },
    {
      "name": "product.update",
      "count": 8,
      "errors": 0,
      "statuses": {
        "303": 8
      },
      "totalMs": 870.8,
      "minMs": 87.96,
      "avgMs": 108.86,
      "p50Ms": 99.1,
      "p90Ms": 158.36,
      "p95Ms": 158.36,
      "p99Ms": 158.36,
      "maxMs": 158.36,
      "rps": 9.2,
      "avgBytes": 0
    },
    {
      "name": "product.toggle",
      "count": 8,
      "errors": 0,
      "statuses": {
        "303": 8
      },
      "totalMs": 1101.9,
      "minMs": 84.38,
      "avgMs": 137.73,
      "p50Ms": 98.61,
      "p90Ms": 327.93,
      "p95Ms": 327.93,
      "p99Ms": 327.93,
      "maxMs": 327.93,
      "rps": 7.3,
      "avgBytes": 0
    },
    {
      "name": "product.duplicate",
      "count": 8,
      "errors": 0,
      "statuses": {
        "303": 8
      },
      "totalMs": 1000.8,
      "minMs": 92.49,
      "avgMs": 125.1,
      "p50Ms": 121.54,
      "p90Ms": 159.49,
      "p95Ms": 159.49,
      "p99Ms": 159.49,
      "maxMs": 159.49,
      "rps": 8,
      "avgBytes": 0
    },
    {
      "name": "product.delete",
      "count": 16,
      "errors": 0,
      "statuses": {
        "303": 16
      },
      "totalMs": 1950.1,
      "minMs": 81.6,
      "avgMs": 121.88,
      "p50Ms": 101.74,
      "p90Ms": 167.29,
      "p95Ms": 237.78,
      "p99Ms": 237.78,
      "maxMs": 237.78,
      "rps": 8.2,
      "avgBytes": 0
    },
    {
      "name": "product.create_validation_fail",
      "count": 1,
      "errors": 0,
      "statuses": {
        "422": 1
      },
      "totalMs": 137.1,
      "minMs": 137.09,
      "avgMs": 137.09,
      "p50Ms": 137.09,
      "p90Ms": 137.09,
      "p95Ms": 137.09,
      "p99Ms": 137.09,
      "maxMs": 137.09,
      "rps": 7.3,
      "avgBytes": 23928
    },
    {
      "name": "product.bulk_delete",
      "count": 3,
      "errors": 0,
      "statuses": {
        "303": 3
      },
      "totalMs": 322.9,
      "minMs": 58.41,
      "avgMs": 107.62,
      "p50Ms": 105.87,
      "p90Ms": 158.57,
      "p95Ms": 158.57,
      "p99Ms": 158.57,
      "maxMs": 158.57,
      "rps": 9.3,
      "avgBytes": 0
    },
    {
      "name": "image.upload",
      "count": 3,
      "errors": 0,
      "statuses": {
        "303": 3
      },
      "totalMs": 2966.4,
      "minMs": 968.21,
      "avgMs": 988.79,
      "p50Ms": 982.15,
      "p90Ms": 1016.02,
      "p95Ms": 1016.02,
      "p99Ms": 1016.02,
      "maxMs": 1016.02,
      "rps": 1,
      "avgBytes": 0
    },
    {
      "name": "image.primary",
      "count": 3,
      "errors": 0,
      "statuses": {
        "303": 3
      },
      "totalMs": 232.8,
      "minMs": 67.27,
      "avgMs": 77.61,
      "p50Ms": 78.76,
      "p90Ms": 86.81,
      "p95Ms": 86.81,
      "p99Ms": 86.81,
      "maxMs": 86.81,
      "rps": 12.9,
      "avgBytes": 0
    },
    {
      "name": "image.move",
      "count": 6,
      "errors": 0,
      "statuses": {
        "303": 6
      },
      "totalMs": 411,
      "minMs": 51.47,
      "avgMs": 68.5,
      "p50Ms": 61.01,
      "p90Ms": 87.92,
      "p95Ms": 87.92,
      "p99Ms": 87.92,
      "maxMs": 87.92,
      "rps": 14.6,
      "avgBytes": 0
    },
    {
      "name": "image.alt",
      "count": 3,
      "errors": 0,
      "statuses": {
        "303": 3
      },
      "totalMs": 220.7,
      "minMs": 58.84,
      "avgMs": 73.56,
      "p50Ms": 63.5,
      "p90Ms": 98.35,
      "p95Ms": 98.35,
      "p99Ms": 98.35,
      "maxMs": 98.35,
      "rps": 13.6,
      "avgBytes": 0
    },
    {
      "name": "image.delete",
      "count": 3,
      "errors": 0,
      "statuses": {
        "303": 3
      },
      "totalMs": 187,
      "minMs": 61.31,
      "avgMs": 62.33,
      "p50Ms": 61.61,
      "p90Ms": 64.05,
      "p95Ms": 64.05,
      "p99Ms": 64.05,
      "maxMs": 64.05,
      "rps": 16,
      "avgBytes": 0
    },
    {
      "name": "category.create",
      "count": 8,
      "errors": 0,
      "statuses": {
        "303": 8
      },
      "totalMs": 528.6,
      "minMs": 58.02,
      "avgMs": 66.08,
      "p50Ms": 61.38,
      "p90Ms": 86.69,
      "p95Ms": 86.69,
      "p99Ms": 86.69,
      "maxMs": 86.69,
      "rps": 15.1,
      "avgBytes": 0
    },
    {
      "name": "category.update",
      "count": 8,
      "errors": 0,
      "statuses": {
        "303": 8
      },
      "totalMs": 599.5,
      "minMs": 58.85,
      "avgMs": 74.93,
      "p50Ms": 64.29,
      "p90Ms": 99.94,
      "p95Ms": 99.94,
      "p99Ms": 99.94,
      "maxMs": 99.94,
      "rps": 13.3,
      "avgBytes": 0
    },
    {
      "name": "category.move",
      "count": 16,
      "errors": 0,
      "statuses": {
        "303": 16
      },
      "totalMs": 1063.7,
      "minMs": 50.69,
      "avgMs": 66.48,
      "p50Ms": 61.76,
      "p90Ms": 93.15,
      "p95Ms": 102.67,
      "p99Ms": 102.67,
      "maxMs": 102.67,
      "rps": 15,
      "avgBytes": 0
    },
    {
      "name": "category.delete",
      "count": 10,
      "errors": 0,
      "statuses": {
        "303": 10
      },
      "totalMs": 724.2,
      "minMs": 50.7,
      "avgMs": 72.42,
      "p50Ms": 72.63,
      "p90Ms": 84.44,
      "p95Ms": 89.73,
      "p99Ms": 89.73,
      "maxMs": 89.73,
      "rps": 13.8,
      "avgBytes": 0
    },
    {
      "name": "category.create_svg_upload",
      "count": 1,
      "errors": 0,
      "statuses": {
        "303": 1
      },
      "totalMs": 85.9,
      "minMs": 85.89,
      "avgMs": 85.89,
      "p50Ms": 85.89,
      "p90Ms": 85.89,
      "p95Ms": 85.89,
      "p99Ms": 85.89,
      "maxMs": 85.89,
      "rps": 11.6,
      "avgBytes": 0
    },
    {
      "name": "category.update_svg_to_unicode",
      "count": 2,
      "errors": 0,
      "statuses": {
        "303": 2
      },
      "totalMs": 244.4,
      "minMs": 84.22,
      "avgMs": 122.19,
      "p50Ms": 84.22,
      "p90Ms": 160.15,
      "p95Ms": 160.15,
      "p99Ms": 160.15,
      "maxMs": 160.15,
      "rps": 8.2,
      "avgBytes": 0
    },
    {
      "name": "category.create_svg_code",
      "count": 1,
      "errors": 0,
      "statuses": {
        "303": 1
      },
      "totalMs": 256.3,
      "minMs": 256.27,
      "avgMs": 256.27,
      "p50Ms": 256.27,
      "p90Ms": 256.27,
      "p95Ms": 256.27,
      "p99Ms": 256.27,
      "maxMs": 256.27,
      "rps": 3.9,
      "avgBytes": 0
    },
    {
      "name": "settings.save",
      "count": 6,
      "errors": 0,
      "statuses": {
        "303": 6
      },
      "totalMs": 808.6,
      "minMs": 89.04,
      "avgMs": 134.77,
      "p50Ms": 95.73,
      "p90Ms": 219.02,
      "p95Ms": 219.02,
      "p99Ms": 219.02,
      "maxMs": 219.02,
      "rps": 7.4,
      "avgBytes": 0
    },
    {
      "name": "settings.save_with_uploads",
      "count": 3,
      "errors": 0,
      "statuses": {
        "303": 3
      },
      "totalMs": 2860.3,
      "minMs": 679.25,
      "avgMs": 953.45,
      "p50Ms": 701.46,
      "p90Ms": 1479.63,
      "p95Ms": 1479.63,
      "p99Ms": 1479.63,
      "maxMs": 1479.63,
      "rps": 1,
      "avgBytes": 0
    },
    {
      "name": "settings.validation_fail",
      "count": 1,
      "errors": 0,
      "statuses": {
        "422": 1
      },
      "totalMs": 106.6,
      "minMs": 106.64,
      "avgMs": 106.64,
      "p50Ms": 106.64,
      "p90Ms": 106.64,
      "p95Ms": 106.64,
      "p99Ms": 106.64,
      "maxMs": 106.64,
      "rps": 9.4,
      "avgBytes": 84723
    },
    {
      "name": "settings.save_full",
      "count": 3,
      "errors": 0,
      "statuses": {
        "303": 3
      },
      "totalMs": 186.9,
      "minMs": 61.28,
      "avgMs": 62.31,
      "p50Ms": 61.51,
      "p90Ms": 64.14,
      "p95Ms": 64.14,
      "p99Ms": 64.14,
      "maxMs": 64.14,
      "rps": 16,
      "avgBytes": 0
    },
    {
      "name": "import.preview",
      "count": 1,
      "errors": 0,
      "statuses": {
        "200": 1
      },
      "totalMs": 103.5,
      "minMs": 103.46,
      "avgMs": 103.46,
      "p50Ms": 103.46,
      "p90Ms": 103.46,
      "p95Ms": 103.46,
      "p99Ms": 103.46,
      "maxMs": 103.46,
      "rps": 9.7,
      "avgBytes": 112491
    },
    {
      "name": "import.apply_request",
      "count": 1,
      "errors": 0,
      "statuses": {
        "303": 1
      },
      "totalMs": 139,
      "minMs": 139.03,
      "avgMs": 139.03,
      "p50Ms": 139.03,
      "p90Ms": 139.03,
      "p95Ms": 139.03,
      "p99Ms": 139.03,
      "maxMs": 139.03,
      "rps": 7.2,
      "avgBytes": 0
    },
    {
      "name": "import.job_poll",
      "count": 2,
      "errors": 0,
      "statuses": {
        "200": 2
      },
      "totalMs": 148.8,
      "minMs": 56.49,
      "avgMs": 74.38,
      "p50Ms": 56.49,
      "p90Ms": 92.26,
      "p95Ms": 92.26,
      "p99Ms": 92.26,
      "maxMs": 92.26,
      "rps": 13.4,
      "avgBytes": 20153
    },
    {
      "name": "import.apply_total",
      "count": 1,
      "errors": 0,
      "statuses": {
        "ok": 1
      },
      "totalMs": 314.3,
      "minMs": 314.3,
      "avgMs": 314.3,
      "p50Ms": 314.3,
      "p90Ms": 314.3,
      "p95Ms": 314.3,
      "p99Ms": 314.3,
      "maxMs": 314.3,
      "rps": 3.2,
      "avgBytes": 0
    },
    {
      "name": "import.job_page",
      "count": 5,
      "errors": 0,
      "statuses": {
        "200": 5
      },
      "totalMs": 1092.8,
      "minMs": 177.67,
      "avgMs": 218.57,
      "p50Ms": 225.28,
      "p90Ms": 233.91,
      "p95Ms": 233.91,
      "p99Ms": 233.91,
      "maxMs": 233.91,
      "rps": 4.6,
      "avgBytes": 46475
    },
    {
      "name": "admin.dashboard.after_import",
      "count": 5,
      "errors": 0,
      "statuses": {
        "200": 5
      },
      "totalMs": 1811.3,
      "minMs": 224.13,
      "avgMs": 362.26,
      "p50Ms": 229.09,
      "p90Ms": 899.35,
      "p95Ms": 899.35,
      "p99Ms": 899.35,
      "maxMs": 899.35,
      "rps": 2.8,
      "avgBytes": 21638
    },
    {
      "name": "export.csv.after_import",
      "count": 3,
      "errors": 0,
      "statuses": {
        "200": 3
      },
      "totalMs": 285.9,
      "minMs": 90.67,
      "avgMs": 95.3,
      "p50Ms": 94.21,
      "p90Ms": 101.03,
      "p95Ms": 101.03,
      "p99Ms": 101.03,
      "maxMs": 101.03,
      "rps": 10.5,
      "avgBytes": 25794
    },
    {
      "name": "export.xlsx.after_import",
      "count": 3,
      "errors": 0,
      "statuses": {
        "200": 3
      },
      "totalMs": 441.9,
      "minMs": 139.75,
      "avgMs": 147.29,
      "p50Ms": 140.96,
      "p90Ms": 161.16,
      "p95Ms": 161.16,
      "p99Ms": 161.16,
      "maxMs": 161.16,
      "rps": 6.8,
      "avgBytes": 25114
    },
    {
      "name": "dashboard.tab.impor_riwayat.after_import",
      "count": 5,
      "errors": 0,
      "statuses": {
        "200": 5
      },
      "totalMs": 504.8,
      "minMs": 90.72,
      "avgMs": 100.97,
      "p50Ms": 95.94,
      "p90Ms": 125.95,
      "p95Ms": 125.95,
      "p99Ms": 125.95,
      "maxMs": 125.95,
      "rps": 9.9,
      "avgBytes": 44838
    },
    {
      "name": "import.preview_invalid_rows",
      "count": 2,
      "errors": 0,
      "statuses": {
        "200": 2
      },
      "totalMs": 189.8,
      "minMs": 89.5,
      "avgMs": 94.92,
      "p50Ms": 89.5,
      "p90Ms": 100.34,
      "p95Ms": 100.34,
      "p99Ms": 100.34,
      "maxMs": 100.34,
      "rps": 10.5,
      "avgBytes": 11818
    },
    {
      "name": "auth.logout",
      "count": 3,
      "errors": 0,
      "statuses": {
        "303": 3
      },
      "totalMs": 258.6,
      "minMs": 84.9,
      "avgMs": 86.21,
      "p50Ms": 84.94,
      "p90Ms": 88.78,
      "p95Ms": 88.78,
      "p99Ms": 88.78,
      "maxMs": 88.78,
      "rps": 11.6,
      "avgBytes": 0
    },
    {
      "name": "auth.login_rate_limited",
      "count": 1,
      "errors": 0,
      "statuses": {
        "429": 1
      },
      "totalMs": 94,
      "minMs": 93.95,
      "avgMs": 93.95,
      "p50Ms": 93.95,
      "p90Ms": 93.95,
      "p95Ms": 93.95,
      "p99Ms": 93.95,
      "maxMs": 93.95,
      "rps": 10.6,
      "avgBytes": 2090
    }
  ],
  "issues": []
}
~~~~

### `docs/load-tests/2026-12-24-phase2/raw/media-bench-after-native.txt` (1,872 bytes, sha256 `9039c030e913d27ccd08a2c1503655bc8a275c7c2c24c55131324e589b00fe7f`)

~~~~text
goos: linux
goarch: amd64
pkg: citytop/internal/media
cpu: AMD Ryzen 5 7640HS w/ Radeon 760M Graphics     
BenchmarkSaveProductImage/PNG_1600x1200-12         	       5	 132729131 ns/op	46176785 B/op	  770047 allocs/op
BenchmarkSaveProductImage/JPEG_800x600-12          	       5	  79466024 ns/op	16777960 B/op	  768355 allocs/op
BenchmarkSaveProductImage/JPEG_3000x2000-12        	       5	 218550227 ns/op	47202697 B/op	  768360 allocs/op
BenchmarkSaveBrandUploads/Logo_1400x300_PNG-12     	       5	  14526745 ns/op	 6229148 B/op	     736 allocs/op
BenchmarkSaveBrandUploads/Hero_1600x1200_JPEG-12   	       5	 116160675 ns/op	18930753 B/op	     159 allocs/op
BenchmarkSaveBrandUploads/Icon_600x400_PNG-12      	       5	   8228332 ns/op	 4602774 B/op	     275 allocs/op
BenchmarkMediaStages/decode_png_1600x1200-12       	       5	  35490423 ns/op	22252032 B/op	    1734 allocs/op
BenchmarkMediaStages/fit_main_1200-12              	       5	   9215868 ns/op	10722368 B/op	      64 allocs/op
BenchmarkMediaStages/fit_thumb_400_from_source-12  	       5	   6367453 ns/op	 2897763 B/op	      66 allocs/op
BenchmarkMediaStages/fill_og_1200x630_from_source-12         	       5	   8121166 ns/op	13007504 B/op	      84 allocs/op
BenchmarkMediaStages/encode_webp_main_q80-12                 	       5	  44230081 ns/op	  629168 B/op	      41 allocs/op
BenchmarkMediaStages/encode_webp_thumb_q80-12                	       5	   3002499 ns/op	   35873 B/op	      44 allocs/op
BenchmarkMediaStages/encode_jpeg_og_q82-12                   	       5	  29147955 ns/op	 4121084 B/op	  768016 allocs/op
BenchmarkFixtureSave/test1.png-12                            	       5	  51823014 ns/op	30080139 B/op	  768377 allocs/op
BenchmarkFixtureSave/test2.jpg-12                            	       5	  49535818 ns/op	17680897 B/op	  768300 allocs/op
PASS
ok  	citytop/internal/media	6.148s
~~~~

### `docs/load-tests/2026-12-24-phase2/raw/media-bench-after-pure.txt` (1,872 bytes, sha256 `ef0b28f447dbe0a8df94d44ade03c671154d71c9a99ae789e8d7e8832044007e`)

~~~~text
goos: linux
goarch: amd64
pkg: citytop/internal/media
cpu: AMD Ryzen 5 7640HS w/ Radeon 760M Graphics     
BenchmarkSaveProductImage/PNG_1600x1200-12         	       5	 204867570 ns/op	78968516 B/op	  770441 allocs/op
BenchmarkSaveProductImage/JPEG_800x600-12          	       5	 125459682 ns/op	38366100 B/op	  768735 allocs/op
BenchmarkSaveProductImage/JPEG_3000x2000-12        	       5	 284849958 ns/op	76657025 B/op	  768757 allocs/op
BenchmarkSaveBrandUploads/Logo_1400x300_PNG-12     	       5	  20140561 ns/op	 8859465 B/op	     935 allocs/op
BenchmarkSaveBrandUploads/Hero_1600x1200_JPEG-12   	       5	 227076507 ns/op	79882526 B/op	     353 allocs/op
BenchmarkSaveBrandUploads/Icon_600x400_PNG-12      	       5	   7746011 ns/op	 4606030 B/op	     277 allocs/op
BenchmarkMediaStages/decode_png_1600x1200-12       	       5	  35858403 ns/op	22250443 B/op	    1734 allocs/op
BenchmarkMediaStages/fit_main_1200-12              	       5	   9631822 ns/op	10723291 B/op	      65 allocs/op
BenchmarkMediaStages/fit_thumb_400_from_source-12  	       5	   6552836 ns/op	 2896896 B/op	      64 allocs/op
BenchmarkMediaStages/fill_og_1200x630_from_source-12         	       5	   7437353 ns/op	13006544 B/op	      82 allocs/op
BenchmarkMediaStages/encode_webp_main_q80-12                 	       5	 115603810 ns/op	29724406 B/op	     237 allocs/op
BenchmarkMediaStages/encode_webp_thumb_q80-12                	       5	  10121533 ns/op	 3731168 B/op	     237 allocs/op
BenchmarkMediaStages/encode_jpeg_og_q82-12                   	       5	  29726368 ns/op	 4121091 B/op	  768016 allocs/op
BenchmarkFixtureSave/test1.png-12                            	       5	  93003704 ns/op	49253164 B/op	  768755 allocs/op
BenchmarkFixtureSave/test2.jpg-12                            	       5	  94371087 ns/op	36856844 B/op	  768680 allocs/op
PASS
ok  	citytop/internal/media	8.959s
~~~~

### `docs/load-tests/2026-12-24-phase2/raw/media-bench-before.txt` (1,631 bytes, sha256 `14884925090a0ef12b5d6afaf46ff7f436078d5796338ebac3ff99212c831c6b`)

~~~~text
goos: linux
goarch: amd64
pkg: citytop/internal/media
cpu: AMD Ryzen 5 7640HS w/ Radeon 760M Graphics     
BenchmarkSaveProductImage/PNG_1600x1200-12         	       5	 229512216 ns/op	86469403 B/op	  770480 allocs/op
BenchmarkSaveProductImage/JPEG_800x600-12          	       5	 129686221 ns/op	38372361 B/op	  768753 allocs/op
BenchmarkSaveProductImage/JPEG_3000x2000-12        	       5	 346590299 ns/op	103349755 B/op	  768804 allocs/op
BenchmarkSaveBrandUploads/Logo_1400x300_PNG-12     	       5	  22352413 ns/op	 8861684 B/op	     936 allocs/op
BenchmarkSaveBrandUploads/Hero_1600x1200_JPEG-12   	       5	 240961882 ns/op	79884451 B/op	     354 allocs/op
BenchmarkSaveBrandUploads/Icon_600x400_PNG-12      	       5	   8164972 ns/op	 4603504 B/op	     274 allocs/op
BenchmarkMediaStages/decode_png_1600x1200-12       	       5	  37222561 ns/op	22245440 B/op	    1732 allocs/op
BenchmarkMediaStages/fit_main_1200-12              	       5	  10007417 ns/op	10722176 B/op	      64 allocs/op
BenchmarkMediaStages/fit_thumb_400_from_source-12  	       5	   6309705 ns/op	 2896896 B/op	      64 allocs/op
BenchmarkMediaStages/fill_og_1200x630_from_source-12         	       5	   7707742 ns/op	13008006 B/op	      85 allocs/op
BenchmarkMediaStages/encode_webp_main_q80-12                 	       5	 123171147 ns/op	29724384 B/op	     237 allocs/op
BenchmarkMediaStages/encode_webp_thumb_q80-12                	       5	  10755586 ns/op	 3731168 B/op	     237 allocs/op
BenchmarkMediaStages/encode_jpeg_og_q82-12                   	       5	  31153775 ns/op	 4121084 B/op	  768016 allocs/op
PASS
ok  	citytop/internal/media	8.568s
~~~~

### `docs/load-tests/2026-12-24-phase2/raw/scale-bench.json` (7,203 bytes, sha256 `856e3bf932fa0954ba573ce12dcb7cd987f44e1f4bbc73010dbd1c8bb5a73401`)

~~~~json
{
  "description": "Catalog scale validation (synthetic published products with variants and image rows)",
  "startedAt": "2026-12-24T00:55:14.829Z",
  "binary": "/tmp/opencode/catalog-phase2-current",
  "env": [],
  "iterations": 5,
  "runs": [
    {
      "targetAddedProducts": 500,
      "workDir": "/tmp/catalog-scale-500-eJbCfZ",
      "insertMs": 7.69,
      "totalProducts": 520,
      "totalVariants": 1028,
      "totalImages": 1080,
      "timings": {
        "home": {
          "p50ms": 3.069,
          "minMs": 2.876,
          "maxMs": 4.452,
          "bytes": 51526
        },
        "produk": {
          "p50ms": 3.007,
          "minMs": 2.927,
          "maxMs": 4.413,
          "bytes": 48726
        },
        "category": {
          "p50ms": 2.32,
          "minMs": 1.679,
          "maxMs": 2.434,
          "bytes": 47504
        },
        "pdp": {
          "p50ms": 2.258,
          "minMs": 1.668,
          "maxMs": 2.662,
          "bytes": 43691
        },
        "admin_dashboard": {
          "label": "admin_dashboard",
          "iterations": 5,
          "status": 200,
          "bytes": 19874,
          "p50ms": 1.627,
          "minMs": 1.513,
          "maxMs": 2.375
        },
        "admin_products": {
          "label": "admin_products",
          "iterations": 5,
          "status": 200,
          "bytes": 54851,
          "p50ms": 1.926,
          "minMs": 1.513,
          "maxMs": 2.298
        },
        "admin_search": {
          "label": "admin_search",
          "iterations": 5,
          "status": 200,
          "bytes": 55116,
          "p50ms": 2.646,
          "minMs": 2.181,
          "maxMs": 3.101
        },
        "admin_analytics": {
          "label": "admin_analytics",
          "iterations": 5,
          "status": 200,
          "bytes": 12160,
          "p50ms": 0.837,
          "minMs": 0.646,
          "maxMs": 1.334
        },
        "export_csv": {
          "label": "export_csv",
          "iterations": 1,
          "status": 200,
          "bytes": 196658,
          "p50ms": 6.703,
          "minMs": 6.703,
          "maxMs": 6.703
        },
        "export_xlsx": {
          "label": "export_xlsx",
          "iterations": 1,
          "status": 200,
          "bytes": 152701,
          "p50ms": 93.323,
          "minMs": 93.323,
          "maxMs": 93.323
        }
      },
      "rssKb": 57312,
      "dbBytes": 590192,
      "dbMainBytes": 532480,
      "serverWarnings": 0,
      "errors": [],
      "status": "PASS"
    },
    {
      "targetAddedProducts": 1000,
      "workDir": "/tmp/catalog-scale-1000-xK95SO",
      "insertMs": 13.96,
      "totalProducts": 1020,
      "totalVariants": 2028,
      "totalImages": 2080,
      "timings": {
        "home": {
          "p50ms": 3.139,
          "minMs": 2.778,
          "maxMs": 3.355,
          "bytes": 51531
        },
        "produk": {
          "p50ms": 3.854,
          "minMs": 3.381,
          "maxMs": 5.835,
          "bytes": 48734
        },
        "category": {
          "p50ms": 2.177,
          "minMs": 2.022,
          "maxMs": 2.721,
          "bytes": 47505
        },
        "pdp": {
          "p50ms": 1.81,
          "minMs": 1.703,
          "maxMs": 2.915,
          "bytes": 43691
        },
        "admin_dashboard": {
          "label": "admin_dashboard",
          "iterations": 5,
          "status": 200,
          "bytes": 19880,
          "p50ms": 2.694,
          "minMs": 1.946,
          "maxMs": 3.141
        },
        "admin_products": {
          "label": "admin_products",
          "iterations": 5,
          "status": 200,
          "bytes": 54953,
          "p50ms": 1.924,
          "minMs": 1.846,
          "maxMs": 2.335
        },
        "admin_search": {
          "label": "admin_search",
          "iterations": 5,
          "status": 200,
          "bytes": 55218,
          "p50ms": 3.205,
          "minMs": 2.781,
          "maxMs": 3.92
        },
        "admin_analytics": {
          "label": "admin_analytics",
          "iterations": 5,
          "status": 200,
          "bytes": 12160,
          "p50ms": 0.983,
          "minMs": 0.6,
          "maxMs": 1.426
        },
        "export_csv": {
          "label": "export_csv",
          "iterations": 1,
          "status": 200,
          "bytes": 377783,
          "p50ms": 10.156,
          "minMs": 10.156,
          "maxMs": 10.156
        },
        "export_xlsx": {
          "label": "export_xlsx",
          "iterations": 1,
          "status": 200,
          "bytes": 288360,
          "p50ms": 182.822,
          "minMs": 182.822,
          "maxMs": 182.822
        }
      },
      "rssKb": 82060,
      "dbBytes": 901488,
      "dbMainBytes": 843776,
      "serverWarnings": 0,
      "errors": [],
      "status": "PASS"
    },
    {
      "targetAddedProducts": 5000,
      "workDir": "/tmp/catalog-scale-5000-cZqj5L",
      "insertMs": 72.39,
      "totalProducts": 5020,
      "totalVariants": 10028,
      "totalImages": 10080,
      "timings": {
        "home": {
          "p50ms": 5.031,
          "minMs": 4.883,
          "maxMs": 5.929,
          "bytes": 51543
        },
        "produk": {
          "p50ms": 11.181,
          "minMs": 10.527,
          "maxMs": 12.641,
          "bytes": 48746
        },
        "category": {
          "p50ms": 6.859,
          "minMs": 5.995,
          "maxMs": 7.068,
          "bytes": 47522
        },
        "pdp": {
          "p50ms": 5.759,
          "minMs": 4.597,
          "maxMs": 6.418,
          "bytes": 43699
        },
        "admin_dashboard": {
          "label": "admin_dashboard",
          "iterations": 5,
          "status": 200,
          "bytes": 19880,
          "p50ms": 6.852,
          "minMs": 6.14,
          "maxMs": 8.097
        },
        "admin_products": {
          "label": "admin_products",
          "iterations": 5,
          "status": 200,
          "bytes": 54953,
          "p50ms": 5.901,
          "minMs": 4.557,
          "maxMs": 6.833
        },
        "admin_search": {
          "label": "admin_search",
          "iterations": 5,
          "status": 200,
          "bytes": 55218,
          "p50ms": 10.267,
          "minMs": 9.826,
          "maxMs": 10.74
        },
        "admin_analytics": {
          "label": "admin_analytics",
          "iterations": 5,
          "status": 200,
          "bytes": 12160,
          "p50ms": 0.99,
          "minMs": 0.651,
          "maxMs": 1.163
        },
        "export_csv": {
          "label": "export_csv",
          "iterations": 1,
          "status": 200,
          "bytes": 1826783,
          "p50ms": 54.836,
          "minMs": 54.836,
          "maxMs": 54.836
        },
        "export_xlsx": {
          "label": "export_xlsx",
          "iterations": 1,
          "status": 200,
          "bytes": 1363477,
          "p50ms": 912.217,
          "minMs": 912.217,
          "maxMs": 912.217
        }
      },
      "rssKb": 286584,
      "dbBytes": 3424744,
      "dbMainBytes": 3346432,
      "serverWarnings": 0,
      "errors": [],
      "status": "PASS"
    }
  ],
  "finishedAt": "2026-12-24T00:55:27.041Z",
  "status": "PASS"
}
~~~~

### `docs/load-tests/2026-12-24-phase2-edge60/raw/baseline-60s-bypass.json` (6,366 bytes, sha256 `a1cac8e7b12cee41e5fa3f5e7b12a8211a2398cd361c1846f03a5fc7613b1eba`)

~~~~json
{
  "label": "baseline-60s-bypass",
  "baseUrl": "https://demo-catalog.boardwallfloor.cloud",
  "mix": [
    {
      "path": "/?cb=1",
      "weight": 30
    },
    {
      "path": "/produk?cb=1",
      "weight": 25
    },
    {
      "path": "/p/botol-ester?cb=1",
      "weight": 15
    },
    {
      "path": "/healthz",
      "weight": 10
    },
    {
      "path": "/static/css/site.css",
      "weight": 10
    },
    {
      "path": "/media/2/0df6cda728847c64-400.webp",
      "weight": 10
    }
  ],
  "timeoutMs": 10000,
  "startedAt": "2026-12-24T00:58:38Z",
  "warmup": {
    "concurrency": 2,
    "seconds": 3.01,
    "requests": 79,
    "ok": 79,
    "errors": 0,
    "errorRatePct": 0,
    "rps": 26.2,
    "throughputMiBs": 1.21,
    "statuses": {
      "200": 79
    },
    "errorSamples": {},
    "perPath": {
      "/?cb=1": {
        "requests": 19,
        "errors": 0
      },
      "/healthz": {
        "requests": 10,
        "errors": 0
      },
      "/media/2/0df6cda728847c64-400.webp": {
        "requests": 7,
        "errors": 0
      },
      "/p/botol-ester?cb=1": {
        "requests": 11,
        "errors": 0
      },
      "/produk?cb=1": {
        "requests": 21,
        "errors": 0
      },
      "/static/css/site.css": {
        "requests": 11,
        "errors": 0
      }
    },
    "latencyMs": {
      "avg": 76.2,
      "p50": 49.1,
      "p75": 61.5,
      "p90": 80.7,
      "p95": 371.1,
      "p99": 670.4,
      "max": 670.4
    },
    "ttfbMs": {
      "avg": 54.3,
      "p50": 40.2,
      "p90": 61.9,
      "p95": 175.1,
      "p99": 371,
      "max": 371
    }
  },
  "stages": [
    {
      "concurrency": 5,
      "seconds": 5.03,
      "requests": 544,
      "ok": 544,
      "errors": 0,
      "errorRatePct": 0,
      "rps": 108.1,
      "throughputMiBs": 4.81,
      "statuses": {
        "200": 544
      },
      "errorSamples": {},
      "perPath": {
        "/?cb=1": {
          "requests": 148,
          "errors": 0
        },
        "/healthz": {
          "requests": 72,
          "errors": 0
        },
        "/media/2/0df6cda728847c64-400.webp": {
          "requests": 52,
          "errors": 0
        },
        "/p/botol-ester?cb=1": {
          "requests": 76,
          "errors": 0
        },
        "/produk?cb=1": {
          "requests": 139,
          "errors": 0
        },
        "/static/css/site.css": {
          "requests": 57,
          "errors": 0
        }
      },
      "latencyMs": {
        "avg": 46.1,
        "p50": 39.3,
        "p75": 42.2,
        "p90": 51.4,
        "p95": 62.4,
        "p99": 379.8,
        "max": 737.8
      },
      "ttfbMs": {
        "avg": 44.7,
        "p50": 38.3,
        "p90": 47.9,
        "p95": 59.5,
        "p99": 378.8,
        "max": 736.8
      }
    },
    {
      "concurrency": 10,
      "seconds": 5.03,
      "requests": 1208,
      "ok": 1208,
      "errors": 0,
      "errorRatePct": 0,
      "rps": 239.9,
      "throughputMiBs": 10.98,
      "statuses": {
        "200": 1208
      },
      "errorSamples": {},
      "perPath": {
        "/?cb=1": {
          "requests": 345,
          "errors": 0
        },
        "/healthz": {
          "requests": 137,
          "errors": 0
        },
        "/media/2/0df6cda728847c64-400.webp": {
          "requests": 108,
          "errors": 0
        },
        "/p/botol-ester?cb=1": {
          "requests": 178,
          "errors": 0
        },
        "/produk?cb=1": {
          "requests": 315,
          "errors": 0
        },
        "/static/css/site.css": {
          "requests": 125,
          "errors": 0
        }
      },
      "latencyMs": {
        "avg": 41.5,
        "p50": 42,
        "p75": 45.2,
        "p90": 50,
        "p95": 59,
        "p99": 113.2,
        "max": 150.2
      },
      "ttfbMs": {
        "avg": 40.6,
        "p50": 41.4,
        "p90": 49,
        "p95": 56.6,
        "p99": 100.2,
        "max": 138.9
      }
    },
    {
      "concurrency": 25,
      "seconds": 5.05,
      "requests": 514,
      "ok": 514,
      "errors": 0,
      "errorRatePct": 0,
      "rps": 101.8,
      "throughputMiBs": 4.72,
      "statuses": {
        "200": 514
      },
      "errorSamples": {},
      "perPath": {
        "/?cb=1": {
          "requests": 147,
          "errors": 0
        },
        "/healthz": {
          "requests": 60,
          "errors": 0
        },
        "/media/2/0df6cda728847c64-400.webp": {
          "requests": 38,
          "errors": 0
        },
        "/p/botol-ester?cb=1": {
          "requests": 80,
          "errors": 0
        },
        "/produk?cb=1": {
          "requests": 133,
          "errors": 0
        },
        "/static/css/site.css": {
          "requests": 56,
          "errors": 0
        }
      },
      "latencyMs": {
        "avg": 244.6,
        "p50": 54.3,
        "p75": 73.3,
        "p90": 98,
        "p95": 206.3,
        "p99": 3903.6,
        "max": 3903.9
      },
      "ttfbMs": {
        "avg": 58.9,
        "p50": 51.3,
        "p90": 82.5,
        "p95": 127.1,
        "p99": 127.9,
        "max": 1221.7
      }
    },
    {
      "concurrency": 50,
      "seconds": 5.16,
      "requests": 1326,
      "ok": 1326,
      "errors": 0,
      "errorRatePct": 0,
      "rps": 256.9,
      "throughputMiBs": 11.74,
      "statuses": {
        "200": 1326
      },
      "errorSamples": {},
      "perPath": {
        "/?cb=1": {
          "requests": 413,
          "errors": 0
        },
        "/healthz": {
          "requests": 123,
          "errors": 0
        },
        "/media/2/0df6cda728847c64-400.webp": {
          "requests": 132,
          "errors": 0
        },
        "/p/botol-ester?cb=1": {
          "requests": 210,
          "errors": 0
        },
        "/produk?cb=1": {
          "requests": 328,
          "errors": 0
        },
        "/static/css/site.css": {
          "requests": 120,
          "errors": 0
        }
      },
      "latencyMs": {
        "avg": 192.9,
        "p50": 166.7,
        "p75": 245.8,
        "p90": 367.4,
        "p95": 445.5,
        "p99": 534.4,
        "max": 1384.4
      },
      "ttfbMs": {
        "avg": 111.9,
        "p50": 106.7,
        "p90": 191.2,
        "p95": 243.6,
        "p99": 271.1,
        "max": 1366.9
      }
    }
  ],
  "finishedAt": "2026-12-24T00:59:01Z"
}
~~~~

### `docs/load-tests/2026-12-24-phase2-edge60/raw/baseline-60s-clean.json` (6,274 bytes, sha256 `3d6d67aee27fac87e62ce1e382f034463cf135664656369cb86065e7ba518076`)

~~~~json
{
  "label": "baseline-60s-clean",
  "baseUrl": "https://demo-catalog.boardwallfloor.cloud",
  "mix": [
    {
      "path": "/",
      "weight": 30
    },
    {
      "path": "/produk",
      "weight": 25
    },
    {
      "path": "/p/botol-ester",
      "weight": 15
    },
    {
      "path": "/healthz",
      "weight": 10
    },
    {
      "path": "/static/css/site.css",
      "weight": 10
    },
    {
      "path": "/media/2/0df6cda728847c64-400.webp",
      "weight": 10
    }
  ],
  "timeoutMs": 10000,
  "startedAt": "2026-12-24T00:58:12Z",
  "warmup": {
    "concurrency": 2,
    "seconds": 3.01,
    "requests": 189,
    "ok": 189,
    "errors": 0,
    "errorRatePct": 0,
    "rps": 62.7,
    "throughputMiBs": 2.58,
    "statuses": {
      "200": 189
    },
    "errorSamples": {},
    "perPath": {
      "/": {
        "requests": 60,
        "errors": 0
      },
      "/healthz": {
        "requests": 26,
        "errors": 0
      },
      "/media/2/0df6cda728847c64-400.webp": {
        "requests": 23,
        "errors": 0
      },
      "/p/botol-ester": {
        "requests": 29,
        "errors": 0
      },
      "/produk": {
        "requests": 33,
        "errors": 0
      },
      "/static/css/site.css": {
        "requests": 18,
        "errors": 0
      }
    },
    "latencyMs": {
      "avg": 31.8,
      "p50": 23.4,
      "p75": 25.4,
      "p90": 38.1,
      "p95": 51.2,
      "p99": 341.1,
      "max": 412.9
    },
    "ttfbMs": {
      "avg": 30,
      "p50": 21.1,
      "p90": 38.1,
      "p95": 51.2,
      "p99": 341.1,
      "max": 412.9
    }
  },
  "stages": [
    {
      "concurrency": 5,
      "seconds": 5.04,
      "requests": 984,
      "ok": 984,
      "errors": 0,
      "errorRatePct": 0,
      "rps": 195.2,
      "throughputMiBs": 8.74,
      "statuses": {
        "200": 984
      },
      "errorSamples": {},
      "perPath": {
        "/": {
          "requests": 286,
          "errors": 0
        },
        "/healthz": {
          "requests": 118,
          "errors": 0
        },
        "/media/2/0df6cda728847c64-400.webp": {
          "requests": 95,
          "errors": 0
        },
        "/p/botol-ester": {
          "requests": 143,
          "errors": 0
        },
        "/produk": {
          "requests": 248,
          "errors": 0
        },
        "/static/css/site.css": {
          "requests": 94,
          "errors": 0
        }
      },
      "latencyMs": {
        "avg": 25.5,
        "p50": 22.4,
        "p75": 23.5,
        "p90": 36.9,
        "p95": 41.2,
        "p99": 70.9,
        "max": 243.2
      },
      "ttfbMs": {
        "avg": 24.8,
        "p50": 21.6,
        "p90": 36.9,
        "p95": 41.2,
        "p99": 67.6,
        "max": 243.2
      }
    },
    {
      "concurrency": 10,
      "seconds": 5.04,
      "requests": 1433,
      "ok": 1433,
      "errors": 0,
      "errorRatePct": 0,
      "rps": 284.2,
      "throughputMiBs": 13.11,
      "statuses": {
        "200": 1433
      },
      "errorSamples": {},
      "perPath": {
        "/": {
          "requests": 388,
          "errors": 0
        },
        "/healthz": {
          "requests": 136,
          "errors": 0
        },
        "/media/2/0df6cda728847c64-400.webp": {
          "requests": 148,
          "errors": 0
        },
        "/p/botol-ester": {
          "requests": 229,
          "errors": 0
        },
        "/produk": {
          "requests": 390,
          "errors": 0
        },
        "/static/css/site.css": {
          "requests": 142,
          "errors": 0
        }
      },
      "latencyMs": {
        "avg": 35.1,
        "p50": 23.6,
        "p75": 40.8,
        "p90": 58.2,
        "p95": 67.9,
        "p99": 122.1,
        "max": 756.5
      },
      "ttfbMs": {
        "avg": 31.2,
        "p50": 22.5,
        "p90": 52.2,
        "p95": 60.2,
        "p99": 103,
        "max": 753.5
      }
    },
    {
      "concurrency": 25,
      "seconds": 7.34,
      "requests": 27,
      "ok": 27,
      "errors": 0,
      "errorRatePct": 0,
      "rps": 3.7,
      "throughputMiBs": 0.18,
      "statuses": {
        "200": 27
      },
      "errorSamples": {},
      "perPath": {
        "/": {
          "requests": 8,
          "errors": 0
        },
        "/healthz": {
          "requests": 2,
          "errors": 0
        },
        "/media/2/0df6cda728847c64-400.webp": {
          "requests": 2,
          "errors": 0
        },
        "/p/botol-ester": {
          "requests": 5,
          "errors": 0
        },
        "/produk": {
          "requests": 7,
          "errors": 0
        },
        "/static/css/site.css": {
          "requests": 3,
          "errors": 0
        }
      },
      "latencyMs": {
        "avg": 6795.8,
        "p50": 7340.8,
        "p75": 7341,
        "p90": 7341.2,
        "p95": 7341.3,
        "p99": 7341.6,
        "max": 7341.6
      },
      "ttfbMs": {
        "avg": 280.9,
        "p50": 122.2,
        "p90": 686.5,
        "p95": 1332,
        "p99": 1332.4,
        "max": 1332.4
      }
    },
    {
      "concurrency": 50,
      "seconds": 5.07,
      "requests": 1415,
      "ok": 1415,
      "errors": 0,
      "errorRatePct": 0,
      "rps": 279.1,
      "throughputMiBs": 12.83,
      "statuses": {
        "200": 1415
      },
      "errorSamples": {},
      "perPath": {
        "/": {
          "requests": 411,
          "errors": 0
        },
        "/healthz": {
          "requests": 135,
          "errors": 0
        },
        "/media/2/0df6cda728847c64-400.webp": {
          "requests": 141,
          "errors": 0
        },
        "/p/botol-ester": {
          "requests": 223,
          "errors": 0
        },
        "/produk": {
          "requests": 357,
          "errors": 0
        },
        "/static/css/site.css": {
          "requests": 148,
          "errors": 0
        }
      },
      "latencyMs": {
        "avg": 179.1,
        "p50": 214.6,
        "p75": 236.2,
        "p90": 250.4,
        "p95": 271.2,
        "p99": 422,
        "max": 423
      },
      "ttfbMs": {
        "avg": 48.9,
        "p50": 36.5,
        "p90": 72.5,
        "p95": 121.7,
        "p99": 221.7,
        "max": 263.4
      }
    }
  ],
  "finishedAt": "2026-12-24T00:58:38Z"
}
~~~~

### `docs/load-tests/2026-12-24-phase2-edge60/raw/final-60s-bypass.json` (6,366 bytes, sha256 `5b64a2aeee46a208a78a78d278cbcb7ead01022b184499fd7efd9cb3c4ac58e8`)

~~~~json
{
  "label": "final-60s-bypass",
  "baseUrl": "https://demo-catalog.boardwallfloor.cloud",
  "mix": [
    {
      "path": "/?cb=1",
      "weight": 30
    },
    {
      "path": "/produk?cb=1",
      "weight": 25
    },
    {
      "path": "/p/botol-ester?cb=1",
      "weight": 15
    },
    {
      "path": "/healthz",
      "weight": 10
    },
    {
      "path": "/static/css/site.css",
      "weight": 10
    },
    {
      "path": "/media/2/0df6cda728847c64-400.webp",
      "weight": 10
    }
  ],
  "timeoutMs": 10000,
  "startedAt": "2026-12-24T01:08:38Z",
  "warmup": {
    "concurrency": 2,
    "seconds": 3.03,
    "requests": 141,
    "ok": 141,
    "errors": 0,
    "errorRatePct": 0,
    "rps": 46.6,
    "throughputMiBs": 2.02,
    "statuses": {
      "200": 141
    },
    "errorSamples": {},
    "perPath": {
      "/?cb=1": {
        "requests": 48,
        "errors": 0
      },
      "/healthz": {
        "requests": 19,
        "errors": 0
      },
      "/media/2/0df6cda728847c64-400.webp": {
        "requests": 13,
        "errors": 0
      },
      "/p/botol-ester?cb=1": {
        "requests": 19,
        "errors": 0
      },
      "/produk?cb=1": {
        "requests": 34,
        "errors": 0
      },
      "/static/css/site.css": {
        "requests": 8,
        "errors": 0
      }
    },
    "latencyMs": {
      "avg": 42.8,
      "p50": 41.6,
      "p75": 44.6,
      "p90": 52.6,
      "p95": 55.8,
      "p99": 135.4,
      "max": 149.2
    },
    "ttfbMs": {
      "avg": 40.8,
      "p50": 39.4,
      "p90": 50.6,
      "p95": 53.2,
      "p99": 132.1,
      "max": 149.1
    }
  },
  "stages": [
    {
      "concurrency": 5,
      "seconds": 5.04,
      "requests": 558,
      "ok": 558,
      "errors": 0,
      "errorRatePct": 0,
      "rps": 110.7,
      "throughputMiBs": 4.8,
      "statuses": {
        "200": 558
      },
      "errorSamples": {},
      "perPath": {
        "/?cb=1": {
          "requests": 172,
          "errors": 0
        },
        "/healthz": {
          "requests": 68,
          "errors": 0
        },
        "/media/2/0df6cda728847c64-400.webp": {
          "requests": 61,
          "errors": 0
        },
        "/p/botol-ester?cb=1": {
          "requests": 83,
          "errors": 0
        },
        "/produk?cb=1": {
          "requests": 126,
          "errors": 0
        },
        "/static/css/site.css": {
          "requests": 48,
          "errors": 0
        }
      },
      "latencyMs": {
        "avg": 45,
        "p50": 40.2,
        "p75": 42.7,
        "p90": 46.8,
        "p95": 53.6,
        "p99": 116.5,
        "max": 779.9
      },
      "ttfbMs": {
        "avg": 43.9,
        "p50": 39.2,
        "p90": 44.9,
        "p95": 51.7,
        "p99": 112,
        "max": 779.3
      }
    },
    {
      "concurrency": 10,
      "seconds": 5.04,
      "requests": 1188,
      "ok": 1188,
      "errors": 0,
      "errorRatePct": 0,
      "rps": 235.8,
      "throughputMiBs": 10.52,
      "statuses": {
        "200": 1188
      },
      "errorSamples": {},
      "perPath": {
        "/?cb=1": {
          "requests": 371,
          "errors": 0
        },
        "/healthz": {
          "requests": 128,
          "errors": 0
        },
        "/media/2/0df6cda728847c64-400.webp": {
          "requests": 127,
          "errors": 0
        },
        "/p/botol-ester?cb=1": {
          "requests": 167,
          "errors": 0
        },
        "/produk?cb=1": {
          "requests": 307,
          "errors": 0
        },
        "/static/css/site.css": {
          "requests": 88,
          "errors": 0
        }
      },
      "latencyMs": {
        "avg": 42.3,
        "p50": 41.5,
        "p75": 45.6,
        "p90": 55.6,
        "p95": 64.8,
        "p99": 115.5,
        "max": 200.8
      },
      "ttfbMs": {
        "avg": 41.1,
        "p50": 40.7,
        "p90": 52.2,
        "p95": 61.1,
        "p99": 109.6,
        "max": 198.5
      }
    },
    {
      "concurrency": 25,
      "seconds": 5.15,
      "requests": 1450,
      "ok": 1450,
      "errors": 0,
      "errorRatePct": 0,
      "rps": 281.6,
      "throughputMiBs": 12.41,
      "statuses": {
        "200": 1450
      },
      "errorSamples": {},
      "perPath": {
        "/?cb=1": {
          "requests": 403,
          "errors": 0
        },
        "/healthz": {
          "requests": 168,
          "errors": 0
        },
        "/media/2/0df6cda728847c64-400.webp": {
          "requests": 168,
          "errors": 0
        },
        "/p/botol-ester?cb=1": {
          "requests": 209,
          "errors": 0
        },
        "/produk?cb=1": {
          "requests": 366,
          "errors": 0
        },
        "/static/css/site.css": {
          "requests": 136,
          "errors": 0
        }
      },
      "latencyMs": {
        "avg": 87.7,
        "p50": 64.1,
        "p75": 119.6,
        "p90": 161.6,
        "p95": 188.5,
        "p99": 442.5,
        "max": 715.3
      },
      "ttfbMs": {
        "avg": 71.7,
        "p50": 58.5,
        "p90": 120.6,
        "p95": 140.3,
        "p99": 403.7,
        "max": 714.1
      }
    },
    {
      "concurrency": 50,
      "seconds": 5.07,
      "requests": 937,
      "ok": 937,
      "errors": 0,
      "errorRatePct": 0,
      "rps": 185,
      "throughputMiBs": 8.35,
      "statuses": {
        "200": 937
      },
      "errorSamples": {},
      "perPath": {
        "/?cb=1": {
          "requests": 269,
          "errors": 0
        },
        "/healthz": {
          "requests": 103,
          "errors": 0
        },
        "/media/2/0df6cda728847c64-400.webp": {
          "requests": 89,
          "errors": 0
        },
        "/p/botol-ester?cb=1": {
          "requests": 156,
          "errors": 0
        },
        "/produk?cb=1": {
          "requests": 237,
          "errors": 0
        },
        "/static/css/site.css": {
          "requests": 83,
          "errors": 0
        }
      },
      "latencyMs": {
        "avg": 268.8,
        "p50": 241.2,
        "p75": 312.1,
        "p90": 362.6,
        "p95": 942,
        "p99": 1110.6,
        "max": 1111.1
      },
      "ttfbMs": {
        "avg": 120.1,
        "p50": 90,
        "p90": 187.5,
        "p95": 451.6,
        "p99": 736.3,
        "max": 737.5
      }
    }
  ],
  "finishedAt": "2026-12-24T01:09:01Z"
}
~~~~

### `docs/load-tests/2026-12-24-phase2-edge60/raw/final-60s-clean.json` (6,277 bytes, sha256 `654e166f5e331dc5c512dd1f867b6d759c070c675f97bda35e94c3c49b6ad60b`)

~~~~json
{
  "label": "final-60s-clean",
  "baseUrl": "https://demo-catalog.boardwallfloor.cloud",
  "mix": [
    {
      "path": "/",
      "weight": 30
    },
    {
      "path": "/produk",
      "weight": 25
    },
    {
      "path": "/p/botol-ester",
      "weight": 15
    },
    {
      "path": "/healthz",
      "weight": 10
    },
    {
      "path": "/static/css/site.css",
      "weight": 10
    },
    {
      "path": "/media/2/0df6cda728847c64-400.webp",
      "weight": 10
    }
  ],
  "timeoutMs": 10000,
  "startedAt": "2026-12-24T01:08:15Z",
  "warmup": {
    "concurrency": 2,
    "seconds": 3.03,
    "requests": 164,
    "ok": 164,
    "errors": 0,
    "errorRatePct": 0,
    "rps": 54.2,
    "throughputMiBs": 2.37,
    "statuses": {
      "200": 164
    },
    "errorSamples": {},
    "perPath": {
      "/": {
        "requests": 51,
        "errors": 0
      },
      "/healthz": {
        "requests": 16,
        "errors": 0
      },
      "/media/2/0df6cda728847c64-400.webp": {
        "requests": 21,
        "errors": 0
      },
      "/p/botol-ester": {
        "requests": 24,
        "errors": 0
      },
      "/produk": {
        "requests": 37,
        "errors": 0
      },
      "/static/css/site.css": {
        "requests": 15,
        "errors": 0
      }
    },
    "latencyMs": {
      "avg": 36.8,
      "p50": 25.8,
      "p75": 27.6,
      "p90": 39.5,
      "p95": 54.2,
      "p99": 325.2,
      "max": 805.9
    },
    "ttfbMs": {
      "avg": 34.1,
      "p50": 22.9,
      "p90": 39.5,
      "p95": 52.9,
      "p99": 325.2,
      "max": 776.9
    }
  },
  "stages": [
    {
      "concurrency": 5,
      "seconds": 5.02,
      "requests": 996,
      "ok": 996,
      "errors": 0,
      "errorRatePct": 0,
      "rps": 198.4,
      "throughputMiBs": 9.18,
      "statuses": {
        "200": 996
      },
      "errorSamples": {},
      "perPath": {
        "/": {
          "requests": 283,
          "errors": 0
        },
        "/healthz": {
          "requests": 105,
          "errors": 0
        },
        "/media/2/0df6cda728847c64-400.webp": {
          "requests": 90,
          "errors": 0
        },
        "/p/botol-ester": {
          "requests": 148,
          "errors": 0
        },
        "/produk": {
          "requests": 267,
          "errors": 0
        },
        "/static/css/site.css": {
          "requests": 103,
          "errors": 0
        }
      },
      "latencyMs": {
        "avg": 25.1,
        "p50": 22.1,
        "p75": 23.1,
        "p90": 35.9,
        "p95": 39,
        "p99": 91.8,
        "max": 172.3
      },
      "ttfbMs": {
        "avg": 24.4,
        "p50": 21.3,
        "p90": 35.9,
        "p95": 39,
        "p99": 80.8,
        "max": 171.5
      }
    },
    {
      "concurrency": 10,
      "seconds": 5.02,
      "requests": 1412,
      "ok": 1412,
      "errors": 0,
      "errorRatePct": 0,
      "rps": 281.4,
      "throughputMiBs": 13.13,
      "statuses": {
        "200": 1412
      },
      "errorSamples": {},
      "perPath": {
        "/": {
          "requests": 412,
          "errors": 0
        },
        "/healthz": {
          "requests": 128,
          "errors": 0
        },
        "/media/2/0df6cda728847c64-400.webp": {
          "requests": 134,
          "errors": 0
        },
        "/p/botol-ester": {
          "requests": 218,
          "errors": 0
        },
        "/produk": {
          "requests": 359,
          "errors": 0
        },
        "/static/css/site.css": {
          "requests": 161,
          "errors": 0
        }
      },
      "latencyMs": {
        "avg": 35.5,
        "p50": 23.1,
        "p75": 37.3,
        "p90": 55.4,
        "p95": 70.3,
        "p99": 167.1,
        "max": 737.3
      },
      "ttfbMs": {
        "avg": 33.4,
        "p50": 22.5,
        "p90": 51.9,
        "p95": 64.4,
        "p99": 167.1,
        "max": 737.3
      }
    },
    {
      "concurrency": 25,
      "seconds": 5.07,
      "requests": 1019,
      "ok": 1019,
      "errors": 0,
      "errorRatePct": 0,
      "rps": 200.9,
      "throughputMiBs": 9.35,
      "statuses": {
        "200": 1019
      },
      "errorSamples": {},
      "perPath": {
        "/": {
          "requests": 310,
          "errors": 0
        },
        "/healthz": {
          "requests": 88,
          "errors": 0
        },
        "/media/2/0df6cda728847c64-400.webp": {
          "requests": 106,
          "errors": 0
        },
        "/p/botol-ester": {
          "requests": 138,
          "errors": 0
        },
        "/produk": {
          "requests": 254,
          "errors": 0
        },
        "/static/css/site.css": {
          "requests": 123,
          "errors": 0
        }
      },
      "latencyMs": {
        "avg": 124.4,
        "p50": 104.1,
        "p75": 219.1,
        "p90": 277.3,
        "p95": 291.7,
        "p99": 293.8,
        "max": 309
      },
      "ttfbMs": {
        "avg": 41.8,
        "p50": 28,
        "p90": 94.4,
        "p95": 117.5,
        "p99": 150.2,
        "max": 247.6
      }
    },
    {
      "concurrency": 50,
      "seconds": 5.02,
      "requests": 159,
      "ok": 159,
      "errors": 0,
      "errorRatePct": 0,
      "rps": 31.6,
      "throughputMiBs": 1.55,
      "statuses": {
        "200": 159
      },
      "errorSamples": {},
      "perPath": {
        "/": {
          "requests": 50,
          "errors": 0
        },
        "/healthz": {
          "requests": 15,
          "errors": 0
        },
        "/media/2/0df6cda728847c64-400.webp": {
          "requests": 7,
          "errors": 0
        },
        "/p/botol-ester": {
          "requests": 26,
          "errors": 0
        },
        "/produk": {
          "requests": 48,
          "errors": 0
        },
        "/static/css/site.css": {
          "requests": 13,
          "errors": 0
        }
      },
      "latencyMs": {
        "avg": 1579.3,
        "p50": 117.3,
        "p75": 4798,
        "p90": 4798.6,
        "p95": 4798.9,
        "p99": 4799.4,
        "max": 4799.8
      },
      "ttfbMs": {
        "avg": 118.1,
        "p50": 50.4,
        "p90": 219.2,
        "p95": 282.9,
        "p99": 563.6,
        "max": 1325.7
      }
    }
  ],
  "finishedAt": "2026-12-24T01:08:38Z"
}
~~~~

### `docs/load-tests/2026-12-24-phase2-edge60/raw/monitor-baseline.csv` (3,533 bytes, sha256 `6588d3f758d0a5560d66e0b3dcd55b69eed0bedd23e2d2d99e3acc97f4acac6b`)

~~~~csv
epoch,cpu_pct,load1,mem_used_mb,mem_avail_mb,catalog_rss_mb,caddy_rss_mb,litestream_rss_mb,conn_443,conn_8080
1798073894.330,6.0,0.23,165.8,287.2,23.2,27.7,24.8,19,2
1798073895.347,5.0,0.23,165.6,287.4,23.2,27.7,24.8,19,2
1798073896.360,5.0,0.23,165.6,287.4,23.3,27.8,24.8,19,2
1798073897.371,8.1,0.23,165.6,287.4,23.4,28.2,24.8,19,2
1798073898.386,7.9,0.23,165.5,287.5,23.4,28.9,24.8,19,2
1798073899.398,10.9,0.69,165.5,287.5,23.5,29.7,24.8,19,2
1798073900.414,9.0,0.69,166.2,286.8,22.7,30.7,24.8,19,2
1798073901.428,10.1,0.69,166.1,286.9,22.7,31.3,24.8,22,2
1798073902.452,13.9,0.69,166.3,286.7,22.7,31.3,24.8,22,2
1798073903.467,7.9,0.69,166.2,286.8,22.7,31.3,24.8,22,2
1798073904.477,6.0,0.63,166.2,286.8,22.7,31.4,24.8,22,4
1798073905.489,6.9,0.63,166.2,286.8,22.7,31.4,24.8,22,4
1798073906.501,8.9,0.63,166.2,286.8,22.7,30.6,24.8,24,4
1798073907.512,0.0,0.63,166.1,286.9,22.7,30.6,24.8,24,4
1798073908.522,3.0,0.63,166.1,286.9,22.7,30.6,24.8,24,4
1798073909.536,3.0,0.58,166.1,286.9,22.7,30.6,24.8,24,4
1798073910.551,4.0,0.58,166.1,286.9,22.7,30.6,24.8,24,4
1798073911.564,3.0,0.58,166.1,286.9,22.7,30.6,24.8,26,4
1798073912.577,4.0,0.58,166.1,286.9,22.7,30.6,24.8,24,4
1798073913.587,1.0,0.58,166.1,286.9,22.7,30.6,24.8,24,4
1798073914.598,12.0,0.54,162.6,290.4,22.9,31.0,24.8,24,13
1798073915.608,7.9,0.54,162.7,290.3,23.0,31.0,24.8,24,13
1798073916.630,6.8,0.54,162.9,290.1,23.1,31.0,24.8,24,13
1798073917.639,6.9,0.54,163.1,289.9,23.2,31.2,24.8,24,13
1798073918.650,7.8,0.54,164.3,288.7,23.8,31.6,24.8,24,13
1798073919.659,2.0,0.49,164.3,288.7,23.8,31.6,24.8,24,13
1798073920.671,12.1,0.49,165.2,287.8,23.8,32.1,24.8,24,13
1798073921.688,16.2,0.49,165.2,287.8,23.8,32.3,24.8,29,13
1798073922.698,30.0,0.49,167.5,285.5,24.1,34.4,24.8,31,13
1798073923.723,34.0,0.49,167.4,285.6,24.2,34.5,24.8,31,13
1798073924.734,14.4,0.45,169.1,283.9,24.2,36.2,24.8,31,12
1798073925.752,31.7,0.45,169.3,283.7,24.2,36.2,24.8,31,12
1798073926.765,34.0,0.45,170.1,282.9,24.2,38.6,24.8,31,12
1798073927.789,56.6,0.45,171.1,281.9,24.2,39.6,24.8,31,12
1798073928.811,62.4,0.45,171.7,281.3,24.3,40.1,24.8,31,12
1798073929.826,58.8,0.58,172.5,280.5,24.3,41.0,24.8,31,12
1798073930.846,68.3,0.58,175.1,277.9,24.3,42.4,24.7,31,12
1798073931.873,48.5,0.58,175.5,277.5,24.3,43.6,24.7,31,14
1798073932.884,3.0,0.58,177.0,276.0,24.3,43.6,24.7,31,14
1798073933.896,2.9,0.58,177.0,276.0,24.3,43.6,24.7,31,14
1798073934.906,1.0,0.53,177.0,276.0,24.3,43.6,24.7,31,14
1798073935.917,40.0,0.53,177.0,276.0,24.3,44.1,24.7,31,16
1798073936.943,69.3,0.53,188.6,264.4,24.3,54.9,24.7,31,32
1798073937.953,81.0,0.53,200.9,252.1,24.7,65.1,24.1,33,37
1798073938.983,65.0,0.53,205.5,247.5,25.4,68.9,24.1,33,43
1798073940.009,50.5,0.49,215.4,237.6,25.4,78.7,24.0,33,32
1798073941.038,54.0,0.49,224.7,228.3,25.4,87.7,23.4,33,32
1798073942.049,24.8,0.49,227.8,225.2,25.4,91.2,23.2,33,32
1798073943.061,2.0,0.49,227.8,225.2,25.4,91.2,23.2,33,32
1798073944.072,3.9,0.49,227.8,225.2,25.4,91.2,23.2,33,32
1798073945.083,3.0,0.45,227.7,225.3,25.4,91.2,23.2,33,32
1798073946.095,4.0,0.45,227.7,225.3,25.4,91.2,23.2,34,32
1798073947.108,2.0,0.45,227.7,225.3,25.4,91.2,23.2,34,32
1798073948.120,4.0,0.45,228.1,224.9,25.4,91.2,23.2,34,32
1798073949.130,3.0,0.45,228.1,224.9,25.4,91.2,23.2,34,32
1798073950.141,1.0,0.41,228.1,224.9,25.4,91.2,23.2,34,32
1798073951.154,3.9,0.41,228.1,224.9,25.4,91.2,23.2,34,32
1798073952.166,2.0,0.41,225.9,227.1,25.4,91.2,23.2,34,32
1798073953.183,2.0,0.41,225.8,227.2,25.4,91.2,23.2,34,32
1798073954.196,3.0,0.38,225.8,227.2,25.4,91.2,23.2,34,32
~~~~

### `docs/load-tests/2026-12-24-phase2-edge60/raw/monitor-final.csv` (3,527 bytes, sha256 `46ba66cd0e29dff2f1e394ac63a170424041d497997d2a1ce732e3a829d99e0a`)

~~~~csv
epoch,cpu_pct,load1,mem_used_mb,mem_avail_mb,catalog_rss_mb,caddy_rss_mb,litestream_rss_mb,conn_443,conn_8080
1798074495.990,8.2,0.42,230.3,222.7,88.2,24.5,19.7,16,1
1798074497.002,5.9,0.42,229.1,223.9,88.6,25.2,19.7,16,2
1798074498.013,7.9,0.42,230.0,223.0,88.6,25.2,19.3,16,2
1798074499.027,5.9,0.42,230.5,222.5,88.7,25.2,19.3,16,2
1798074500.038,6.9,0.39,230.5,222.5,88.8,25.2,19.3,16,2
1798074501.058,8.7,0.39,230.4,222.6,88.9,25.2,19.3,16,3
1798074502.075,13.6,0.39,230.6,222.4,89.1,25.2,19.3,16,3
1798074503.091,11.7,0.39,232.9,220.1,89.1,25.2,19.3,16,3
1798074504.102,9.0,0.39,232.5,220.5,89.3,25.7,19.3,19,3
1798074505.115,6.0,0.36,233.2,219.8,89.4,25.8,19.3,19,6
1798074506.137,10.9,0.36,233.2,219.8,89.5,25.8,19.3,19,6
1798074507.150,8.8,0.36,233.0,220.0,89.6,25.8,19.3,19,6
1798074508.165,13.1,0.36,233.4,219.6,89.8,25.8,19.3,19,6
1798074509.184,12.9,0.36,234.0,219.0,89.9,26.5,19.3,22,6
1798074510.200,9.9,0.33,233.3,219.7,90.1,25.6,19.8,22,6
1798074511.216,9.8,0.33,234.7,218.3,90.2,25.6,20.0,22,6
1798074512.232,6.0,0.33,234.8,218.2,90.2,25.6,20.1,22,6
1798074513.246,3.0,0.33,234.8,218.2,90.2,25.6,20.1,22,6
1798074514.258,5.0,0.33,233.2,219.8,90.3,25.7,20.1,27,6
1798074515.273,6.7,0.38,237.9,215.1,90.3,25.7,20.3,27,6
1798074516.288,4.0,0.38,234.4,218.6,90.2,25.3,20.3,27,6
1798074517.301,1.0,0.38,234.5,218.5,90.2,25.3,20.3,27,6
1798074518.315,4.0,0.38,233.7,219.3,90.3,25.4,20.3,27,6
1798074519.330,18.8,0.67,235.5,217.5,91.9,26.3,20.3,27,6
1798074520.345,16.8,0.67,235.7,217.3,92.1,26.4,20.3,27,6
1798074521.357,22.2,0.67,212.8,240.2,71.9,26.6,21.4,27,6
1798074522.375,31.3,0.67,213.2,239.8,71.0,27.5,21.4,28,6
1798074523.393,41.0,0.67,214.5,238.5,71.1,29.4,21.4,28,6
1798074524.426,35.3,0.62,214.6,238.4,71.1,29.4,21.4,28,6
1798074525.437,18.2,0.62,215.3,237.7,71.1,29.9,21.4,28,6
1798074526.460,40.8,0.62,194.1,258.9,46.2,30.4,21.7,28,6
1798074527.483,53.0,0.62,194.0,259.0,46.3,31.6,21.7,28,10
1798074528.503,55.9,0.62,195.5,257.5,46.3,34.6,21.7,28,10
1798074529.524,61.2,0.57,195.3,257.7,46.3,34.7,21.7,28,10
1798074530.550,66.3,0.57,200.8,252.2,46.3,38.8,21.7,28,10
1798074531.567,61.4,0.57,200.4,252.6,46.3,36.0,21.7,28,10
1798074532.579,89.0,0.57,201.4,251.6,46.6,41.1,21.7,47,21
1798074533.606,58.8,0.57,204.3,248.7,46.6,43.2,21.7,47,21
1798074534.632,40.2,0.52,206.4,246.6,46.9,46.0,21.7,47,22
1798074535.646,62.0,0.52,212.5,240.5,46.9,52.3,21.7,47,22
1798074536.658,40.0,0.52,220.3,232.7,47.1,59.7,21.7,47,22
1798074537.669,13.1,0.52,223.0,230.0,47.3,62.2,21.7,47,29
1798074538.684,47.1,0.52,228.9,224.1,47.4,67.6,21.7,47,32
1798074539.701,45.5,0.56,229.1,223.9,47.4,67.9,21.7,47,32
1798074540.740,54.4,0.56,232.2,220.8,47.5,70.4,21.5,47,32
1798074541.783,60.6,0.56,231.4,221.6,47.6,70.6,21.6,47,32
1798074542.805,6.7,0.56,231.4,221.6,47.6,70.7,21.6,47,32
1798074543.820,3.0,0.56,231.4,221.6,47.6,70.7,21.6,47,32
1798074544.834,3.9,0.52,231.4,221.6,47.6,70.7,21.6,47,32
1798074545.846,2.0,0.52,231.4,221.6,47.6,70.7,21.6,47,32
1798074546.860,6.8,0.52,233.7,219.3,47.6,70.7,21.6,46,32
1798074547.874,3.9,0.52,233.7,219.3,47.6,70.7,21.6,46,32
1798074548.887,3.9,0.52,233.7,219.3,47.6,70.7,21.6,46,32
1798074549.904,3.9,0.47,233.7,219.3,47.6,70.7,21.6,46,32
1798074550.916,4.0,0.47,233.7,219.3,47.6,70.7,21.6,46,32
1798074551.927,2.0,0.47,233.7,219.3,47.6,70.7,21.6,46,25
1798074552.938,3.9,0.47,233.7,219.3,47.6,70.7,21.6,46,25
1798074553.951,1.0,0.47,233.7,219.3,47.6,70.7,21.6,46,25
1798074554.965,3.0,0.44,233.7,219.3,47.6,70.7,21.6,46,25
1798074555.982,2.0,0.44,233.7,219.3,47.6,70.7,21.6,45,25
~~~~

### `docs/lighthouse/2026-12-24-baseline/summary.json` (14,697 bytes, sha256 `c52948abc06e77b47ab9bfb3e15dfcf50298fa17d47eccde8ce99f22de8c6ce6`)

~~~~json
{
  "startedAt": "2026-12-24T00:55:36.879Z",
  "baseUrl": "https://demo-catalog.boardwallfloor.cloud",
  "lighthouseVersion": "12.6.1",
  "chromePath": "/usr/bin/google-chrome",
  "runs": [
    {
      "url": "https://demo-catalog.boardwallfloor.cloud/",
      "preset": "mobile",
      "name": "home-mobile",
      "file": "docs/lighthouse/2026-12-24-baseline/home-mobile.json",
      "elapsedMs": 13784,
      "status": 0,
      "fetchTime": "2026-12-24T00:55:40.902Z",
      "finalUrl": "https://demo-catalog.boardwallfloor.cloud/",
      "scores": {
        "performance": 94,
        "accessibility": 96,
        "bestPractices": 93,
        "seo": 69
      },
      "metrics": {
        "fcp": {
          "value": 1848.56,
          "display": "1.8 s",
          "score": 0.88
        },
        "lcp": {
          "value": 2962.12,
          "display": "3.0 s",
          "score": 0.79
        },
        "tbt": {
          "value": 0,
          "display": "0 ms",
          "score": 1
        },
        "cls": {
          "value": 0,
          "display": "0",
          "score": 1
        },
        "speedIndex": {
          "value": 1848.56,
          "display": "1.8 s",
          "score": 1
        }
      },
      "topOpportunities": [
        {
          "id": "server-response-time",
          "title": "Initial server response time was short",
          "display": "Root document took 140 ms"
        }
      ]
    },
    {
      "url": "https://demo-catalog.boardwallfloor.cloud/produk",
      "preset": "mobile",
      "name": "produk-mobile",
      "file": "docs/lighthouse/2026-12-24-baseline/produk-mobile.json",
      "elapsedMs": 13344,
      "status": 0,
      "fetchTime": "2026-12-24T00:55:54.620Z",
      "finalUrl": "https://demo-catalog.boardwallfloor.cloud/produk",
      "scores": {
        "performance": 89,
        "accessibility": 95,
        "bestPractices": 93,
        "seo": 69
      },
      "metrics": {
        "fcp": {
          "value": 1550.1029999999998,
          "display": "1.6 s",
          "score": 0.95
        },
        "lcp": {
          "value": 1990.206,
          "display": "2.0 s",
          "score": 0.97
        },
        "tbt": {
          "value": 0,
          "display": "0 ms",
          "score": 1
        },
        "cls": {
          "value": 0.2001422022657329,
          "display": "0.2",
          "score": 0.62
        },
        "speedIndex": {
          "value": 1550.1029999999998,
          "display": "1.6 s",
          "score": 1
        }
      },
      "topOpportunities": [
        {
          "id": "server-response-time",
          "title": "Initial server response time was short",
          "display": "Root document took 170 ms"
        },
        {
          "id": "unminified-css",
          "title": "Minify CSS",
          "display": "Est savings of 3 KiB"
        }
      ]
    },
    {
      "url": "https://demo-catalog.boardwallfloor.cloud/p/botol-ester",
      "preset": "mobile",
      "name": "p-botol-ester-mobile",
      "file": "docs/lighthouse/2026-12-24-baseline/p-botol-ester-mobile.json",
      "elapsedMs": 12391,
      "status": 0,
      "fetchTime": "2026-12-24T00:56:07.420Z",
      "finalUrl": "https://demo-catalog.boardwallfloor.cloud/p/botol-ester",
      "scores": {
        "performance": 98,
        "accessibility": 97,
        "bestPractices": 93,
        "seo": 69
      },
      "metrics": {
        "fcp": {
          "value": 1535.174,
          "display": "1.5 s",
          "score": 0.95
        },
        "lcp": {
          "value": 2335.348,
          "display": "2.3 s",
          "score": 0.93
        },
        "tbt": {
          "value": 0,
          "display": "0 ms",
          "score": 1
        },
        "cls": {
          "value": 0,
          "display": "0",
          "score": 1
        },
        "speedIndex": {
          "value": 1535.174,
          "display": "1.5 s",
          "score": 1
        }
      },
      "topOpportunities": [
        {
          "id": "uses-responsive-images",
          "title": "Properly size images",
          "display": "Est savings of 161 KiB"
        },
        {
          "id": "server-response-time",
          "title": "Initial server response time was short",
          "display": "Root document took 160 ms"
        }
      ]
    },
    {
      "url": "https://demo-catalog.boardwallfloor.cloud/c/alat-dapur",
      "preset": "mobile",
      "name": "c-alat-dapur-mobile",
      "file": "docs/lighthouse/2026-12-24-baseline/c-alat-dapur-mobile.json",
      "elapsedMs": 12035,
      "status": 0,
      "fetchTime": "2026-12-24T00:56:19.696Z",
      "finalUrl": "https://demo-catalog.boardwallfloor.cloud/c/alat-dapur",
      "scores": {
        "performance": 86,
        "accessibility": 95,
        "bestPractices": 93,
        "seo": 69
      },
      "metrics": {
        "fcp": {
          "value": 1560,
          "display": "1.6 s",
          "score": 0.95
        },
        "lcp": {
          "value": 2235,
          "display": "2.2 s",
          "score": 0.94
        },
        "tbt": {
          "value": 0,
          "display": "0 ms",
          "score": 1
        },
        "cls": {
          "value": 0.2475278950140061,
          "display": "0.248",
          "score": 0.5
        },
        "speedIndex": {
          "value": 1560,
          "display": "1.6 s",
          "score": 1
        }
      },
      "topOpportunities": [
        {
          "id": "server-response-time",
          "title": "Initial server response time was short",
          "display": "Root document took 170 ms"
        },
        {
          "id": "uses-responsive-images",
          "title": "Properly size images",
          "display": "Est savings of 28 KiB"
        }
      ]
    },
    {
      "url": "https://demo-catalog.boardwallfloor.cloud/admin/masuk",
      "preset": "mobile",
      "name": "admin-masuk-mobile",
      "file": "docs/lighthouse/2026-12-24-baseline/admin-masuk-mobile.json",
      "elapsedMs": 11649,
      "status": 0,
      "fetchTime": "2026-12-24T00:56:31.716Z",
      "finalUrl": "https://demo-catalog.boardwallfloor.cloud/admin/masuk",
      "scores": {
        "performance": 99,
        "accessibility": 100,
        "bestPractices": 93,
        "seo": 58
      },
      "metrics": {
        "fcp": {
          "value": 1560,
          "display": "1.6 s",
          "score": 0.95
        },
        "lcp": {
          "value": 1935,
          "display": "1.9 s",
          "score": 0.97
        },
        "tbt": {
          "value": 0,
          "display": "0 ms",
          "score": 1
        },
        "cls": {
          "value": 0,
          "display": "0",
          "score": 1
        },
        "speedIndex": {
          "value": 1560,
          "display": "1.6 s",
          "score": 1
        }
      },
      "topOpportunities": [
        {
          "id": "unminified-css",
          "title": "Minify CSS",
          "display": "Est savings of 6 KiB"
        },
        {
          "id": "unused-css-rules",
          "title": "Reduce unused CSS",
          "display": "Est savings of 13 KiB"
        },
        {
          "id": "server-response-time",
          "title": "Initial server response time was short",
          "display": "Root document took 150 ms"
        }
      ]
    },
    {
      "url": "https://demo-catalog.boardwallfloor.cloud/",
      "preset": "desktop",
      "name": "home-desktop",
      "file": "docs/lighthouse/2026-12-24-baseline/home-desktop.json",
      "elapsedMs": 12914,
      "status": 0,
      "fetchTime": "2026-12-24T00:56:43.405Z",
      "finalUrl": "https://demo-catalog.boardwallfloor.cloud/",
      "scores": {
        "performance": 90,
        "accessibility": 96,
        "bestPractices": 93,
        "seo": 69
      },
      "metrics": {
        "fcp": {
          "value": 1334.0479999999998,
          "display": "1.3 s",
          "score": 0.66
        },
        "lcp": {
          "value": 1554.0479999999998,
          "display": "1.6 s",
          "score": 0.78
        },
        "tbt": {
          "value": 0,
          "display": "0 ms",
          "score": 1
        },
        "cls": {
          "value": 0,
          "display": "0",
          "score": 1
        },
        "speedIndex": {
          "value": 1334.0479999999998,
          "display": "1.3 s",
          "score": 0.89
        }
      },
      "topOpportunities": [
        {
          "id": "render-blocking-resources",
          "title": "Eliminate render-blocking resources",
          "display": "Est savings of 360 ms"
        },
        {
          "id": "server-response-time",
          "title": "Initial server response time was short",
          "display": "Root document took 70 ms"
        }
      ]
    },
    {
      "url": "https://demo-catalog.boardwallfloor.cloud/produk",
      "preset": "desktop",
      "name": "produk-desktop",
      "file": "docs/lighthouse/2026-12-24-baseline/produk-desktop.json",
      "elapsedMs": 12520,
      "status": 0,
      "fetchTime": "2026-12-24T00:56:56.353Z",
      "finalUrl": "https://demo-catalog.boardwallfloor.cloud/produk",
      "scores": {
        "performance": 100,
        "accessibility": 96,
        "bestPractices": 93,
        "seo": 69
      },
      "metrics": {
        "fcp": {
          "value": 445.251,
          "display": "0.4 s",
          "score": 1
        },
        "lcp": {
          "value": 530.5020000000001,
          "display": "0.5 s",
          "score": 1
        },
        "tbt": {
          "value": 0,
          "display": "0 ms",
          "score": 1
        },
        "cls": {
          "value": 0,
          "display": "0",
          "score": 1
        },
        "speedIndex": {
          "value": 445.251,
          "display": "0.4 s",
          "score": 1
        }
      },
      "topOpportunities": [
        {
          "id": "server-response-time",
          "title": "Initial server response time was short",
          "display": "Root document took 100 ms"
        },
        {
          "id": "uses-responsive-images",
          "title": "Properly size images",
          "display": "Est savings of 50 KiB"
        }
      ]
    },
    {
      "url": "https://demo-catalog.boardwallfloor.cloud/p/botol-ester",
      "preset": "desktop",
      "name": "p-botol-ester-desktop",
      "file": "docs/lighthouse/2026-12-24-baseline/p-botol-ester-desktop.json",
      "elapsedMs": 13622,
      "status": 0,
      "fetchTime": "2026-12-24T00:57:08.794Z",
      "finalUrl": "https://demo-catalog.boardwallfloor.cloud/p/botol-ester",
      "scores": {
        "performance": 96,
        "accessibility": 97,
        "bestPractices": 93,
        "seo": 69
      },
      "metrics": {
        "fcp": {
          "value": 893.874,
          "display": "0.9 s",
          "score": 0.91
        },
        "lcp": {
          "value": 1260.8110000000001,
          "display": "1.3 s",
          "score": 0.88
        },
        "tbt": {
          "value": 0,
          "display": "0 ms",
          "score": 1
        },
        "cls": {
          "value": 0.004277464548706897,
          "display": "0.004",
          "score": 1
        },
        "speedIndex": {
          "value": 1022.9389802464761,
          "display": "1.0 s",
          "score": 0.97
        }
      },
      "topOpportunities": [
        {
          "id": "render-blocking-resources",
          "title": "Eliminate render-blocking resources",
          "display": "Est savings of 360 ms"
        },
        {
          "id": "server-response-time",
          "title": "Initial server response time was short",
          "display": "Root document took 210 ms"
        },
        {
          "id": "uses-responsive-images",
          "title": "Properly size images",
          "display": "Est savings of 173 KiB"
        }
      ]
    },
    {
      "url": "https://demo-catalog.boardwallfloor.cloud/c/alat-dapur",
      "preset": "desktop",
      "name": "c-alat-dapur-desktop",
      "file": "docs/lighthouse/2026-12-24-baseline/c-alat-dapur-desktop.json",
      "elapsedMs": 12001,
      "status": 0,
      "fetchTime": "2026-12-24T00:57:22.467Z",
      "finalUrl": "https://demo-catalog.boardwallfloor.cloud/c/alat-dapur",
      "scores": {
        "performance": 100,
        "accessibility": 96,
        "bestPractices": 93,
        "seo": 69
      },
      "metrics": {
        "fcp": {
          "value": 460,
          "display": "0.5 s",
          "score": 1
        },
        "lcp": {
          "value": 540,
          "display": "0.5 s",
          "score": 1
        },
        "tbt": {
          "value": 0,
          "display": "0 ms",
          "score": 1
        },
        "cls": {
          "value": 0,
          "display": "0",
          "score": 1
        },
        "speedIndex": {
          "value": 460,
          "display": "0.5 s",
          "score": 1
        }
      },
      "topOpportunities": [
        {
          "id": "server-response-time",
          "title": "Initial server response time was short",
          "display": "Root document took 100 ms"
        },
        {
          "id": "uses-responsive-images",
          "title": "Properly size images",
          "display": "Est savings of 30 KiB"
        }
      ]
    },
    {
      "url": "https://demo-catalog.boardwallfloor.cloud/admin/masuk",
      "preset": "desktop",
      "name": "admin-masuk-desktop",
      "file": "docs/lighthouse/2026-12-24-baseline/admin-masuk-desktop.json",
      "elapsedMs": 12687,
      "status": 0,
      "fetchTime": "2026-12-24T00:57:34.432Z",
      "finalUrl": "https://demo-catalog.boardwallfloor.cloud/admin/masuk",
      "scores": {
        "performance": 100,
        "accessibility": 100,
        "bestPractices": 93,
        "seo": 58
      },
      "metrics": {
        "fcp": {
          "value": 460,
          "display": "0.5 s",
          "score": 1
        },
        "lcp": {
          "value": 500,
          "display": "0.5 s",
          "score": 1
        },
        "tbt": {
          "value": 0,
          "display": "0 ms",
          "score": 1
        },
        "cls": {
          "value": 0,
          "display": "0",
          "score": 1
        },
        "speedIndex": {
          "value": 1060.4302164133737,
          "display": "1.1 s",
          "score": 0.96
        }
      },
      "topOpportunities": [
        {
          "id": "server-response-time",
          "title": "Reduce initial server response time",
          "display": "Root document took 1,180 ms"
        }
      ]
    }
  ],
  "finishedAt": "2026-12-24T00:57:43.876Z",
  "ok": true
}
~~~~

### `docs/lighthouse/2026-12-24-final/summary.json` (14,135 bytes, sha256 `864abfdd77eead93d2ab59339bce8b3bf64e55df7e5e3e8918f9cef512ea0c88`)

~~~~json
{
  "startedAt": "2026-12-24T01:09:09.371Z",
  "baseUrl": "https://demo-catalog.boardwallfloor.cloud",
  "lighthouseVersion": "12.6.1",
  "chromePath": "/usr/bin/google-chrome",
  "runs": [
    {
      "url": "https://demo-catalog.boardwallfloor.cloud/",
      "preset": "mobile",
      "name": "home-mobile",
      "file": "docs/lighthouse/2026-12-24-final/home-mobile.json",
      "elapsedMs": 19625,
      "status": 0,
      "fetchTime": "2026-12-24T01:09:18.559Z",
      "finalUrl": "https://demo-catalog.boardwallfloor.cloud/",
      "scores": {
        "performance": 99,
        "accessibility": 96,
        "bestPractices": 93,
        "seo": 69
      },
      "metrics": {
        "fcp": {
          "value": 1586.308,
          "display": "1.6 s",
          "score": 0.94
        },
        "lcp": {
          "value": 1586.308,
          "display": "1.6 s",
          "score": 0.99
        },
        "tbt": {
          "value": 0,
          "display": "0 ms",
          "score": 1
        },
        "cls": {
          "value": 0,
          "display": "0",
          "score": 1
        },
        "speedIndex": {
          "value": 2424.3770980000318,
          "display": "2.4 s",
          "score": 0.98
        }
      },
      "topOpportunities": [
        {
          "id": "server-response-time",
          "title": "Initial server response time was short",
          "display": "Root document took 160 ms"
        }
      ]
    },
    {
      "url": "https://demo-catalog.boardwallfloor.cloud/produk",
      "preset": "mobile",
      "name": "produk-mobile",
      "file": "docs/lighthouse/2026-12-24-final/produk-mobile.json",
      "elapsedMs": 15399,
      "status": 0,
      "fetchTime": "2026-12-24T01:09:32.658Z",
      "finalUrl": "https://demo-catalog.boardwallfloor.cloud/produk",
      "scores": {
        "performance": 99,
        "accessibility": 95,
        "bestPractices": 93,
        "seo": 69
      },
      "metrics": {
        "fcp": {
          "value": 1550.556,
          "display": "1.6 s",
          "score": 0.95
        },
        "lcp": {
          "value": 1550.556,
          "display": "1.6 s",
          "score": 0.99
        },
        "tbt": {
          "value": 0,
          "display": "0 ms",
          "score": 1
        },
        "cls": {
          "value": 0,
          "display": "0",
          "score": 1
        },
        "speedIndex": {
          "value": 1991.0796360104027,
          "display": "2.0 s",
          "score": 0.99
        }
      },
      "topOpportunities": [
        {
          "id": "server-response-time",
          "title": "Initial server response time was short",
          "display": "Root document took 110 ms"
        }
      ]
    },
    {
      "url": "https://demo-catalog.boardwallfloor.cloud/p/botol-ester",
      "preset": "mobile",
      "name": "p-botol-ester-mobile",
      "file": "docs/lighthouse/2026-12-24-final/p-botol-ester-mobile.json",
      "elapsedMs": 14325,
      "status": 0,
      "fetchTime": "2026-12-24T01:09:47.903Z",
      "finalUrl": "https://demo-catalog.boardwallfloor.cloud/p/botol-ester",
      "scores": {
        "performance": 98,
        "accessibility": 97,
        "bestPractices": 93,
        "seo": 69
      },
      "metrics": {
        "fcp": {
          "value": 1560,
          "display": "1.6 s",
          "score": 0.95
        },
        "lcp": {
          "value": 2385,
          "display": "2.4 s",
          "score": 0.92
        },
        "tbt": {
          "value": 0,
          "display": "0 ms",
          "score": 1
        },
        "cls": {
          "value": 0,
          "display": "0",
          "score": 1
        },
        "speedIndex": {
          "value": 1560,
          "display": "1.6 s",
          "score": 1
        }
      },
      "topOpportunities": [
        {
          "id": "uses-responsive-images",
          "title": "Properly size images",
          "display": "Est savings of 161 KiB"
        },
        {
          "id": "server-response-time",
          "title": "Initial server response time was short",
          "display": "Root document took 130 ms"
        }
      ]
    },
    {
      "url": "https://demo-catalog.boardwallfloor.cloud/c/alat-dapur",
      "preset": "mobile",
      "name": "c-alat-dapur-mobile",
      "file": "docs/lighthouse/2026-12-24-final/c-alat-dapur-mobile.json",
      "elapsedMs": 12380,
      "status": 0,
      "fetchTime": "2026-12-24T01:10:02.067Z",
      "finalUrl": "https://demo-catalog.boardwallfloor.cloud/c/alat-dapur",
      "scores": {
        "performance": 98,
        "accessibility": 95,
        "bestPractices": 93,
        "seo": 69
      },
      "metrics": {
        "fcp": {
          "value": 1560,
          "display": "1.6 s",
          "score": 0.95
        },
        "lcp": {
          "value": 2235,
          "display": "2.2 s",
          "score": 0.94
        },
        "tbt": {
          "value": 0,
          "display": "0 ms",
          "score": 1
        },
        "cls": {
          "value": 0,
          "display": "0",
          "score": 1
        },
        "speedIndex": {
          "value": 1560,
          "display": "1.6 s",
          "score": 1
        }
      },
      "topOpportunities": [
        {
          "id": "server-response-time",
          "title": "Initial server response time was short",
          "display": "Root document took 340 ms"
        },
        {
          "id": "uses-responsive-images",
          "title": "Properly size images",
          "display": "Est savings of 28 KiB"
        }
      ]
    },
    {
      "url": "https://demo-catalog.boardwallfloor.cloud/admin/masuk",
      "preset": "mobile",
      "name": "admin-masuk-mobile",
      "file": "docs/lighthouse/2026-12-24-final/admin-masuk-mobile.json",
      "elapsedMs": 11939,
      "status": 0,
      "fetchTime": "2026-12-24T01:10:14.413Z",
      "finalUrl": "https://demo-catalog.boardwallfloor.cloud/admin/masuk",
      "scores": {
        "performance": 99,
        "accessibility": 100,
        "bestPractices": 93,
        "seo": 58
      },
      "metrics": {
        "fcp": {
          "value": 1560,
          "display": "1.6 s",
          "score": 0.95
        },
        "lcp": {
          "value": 2010,
          "display": "2.0 s",
          "score": 0.97
        },
        "tbt": {
          "value": 0,
          "display": "0 ms",
          "score": 1
        },
        "cls": {
          "value": 0,
          "display": "0",
          "score": 1
        },
        "speedIndex": {
          "value": 1560,
          "display": "1.6 s",
          "score": 1
        }
      },
      "topOpportunities": [
        {
          "id": "server-response-time",
          "title": "Initial server response time was short",
          "display": "Root document took 390 ms"
        },
        {
          "id": "unminified-css",
          "title": "Minify CSS",
          "display": "Est savings of 6 KiB"
        },
        {
          "id": "unused-css-rules",
          "title": "Reduce unused CSS",
          "display": "Est savings of 13 KiB"
        }
      ]
    },
    {
      "url": "https://demo-catalog.boardwallfloor.cloud/",
      "preset": "desktop",
      "name": "home-desktop",
      "file": "docs/lighthouse/2026-12-24-final/home-desktop.json",
      "elapsedMs": 18864,
      "status": 0,
      "fetchTime": "2026-12-24T01:10:27.310Z",
      "finalUrl": "https://demo-catalog.boardwallfloor.cloud/",
      "scores": {
        "performance": 97,
        "accessibility": 96,
        "bestPractices": 93,
        "seo": 61
      },
      "metrics": {
        "fcp": {
          "value": 595.77,
          "display": "0.6 s",
          "score": 0.99
        },
        "lcp": {
          "value": 855.77,
          "display": "0.9 s",
          "score": 0.97
        },
        "tbt": {
          "value": 0,
          "display": "0 ms",
          "score": 1
        },
        "cls": {
          "value": 0.004277464548706897,
          "display": "0.004",
          "score": 1
        },
        "speedIndex": {
          "value": 1633.8085602495303,
          "display": "1.6 s",
          "score": 0.78
        }
      },
      "topOpportunities": [
        {
          "id": "server-response-time",
          "title": "Initial server response time was short",
          "display": "Root document took 130 ms"
        }
      ]
    },
    {
      "url": "https://demo-catalog.boardwallfloor.cloud/produk",
      "preset": "desktop",
      "name": "produk-desktop",
      "file": "docs/lighthouse/2026-12-24-final/produk-desktop.json",
      "elapsedMs": 13823,
      "status": 0,
      "fetchTime": "2026-12-24T01:10:45.558Z",
      "finalUrl": "https://demo-catalog.boardwallfloor.cloud/produk",
      "scores": {
        "performance": 100,
        "accessibility": 96,
        "bestPractices": 93,
        "seo": 69
      },
      "metrics": {
        "fcp": {
          "value": 527.4014999999999,
          "display": "0.5 s",
          "score": 1
        },
        "lcp": {
          "value": 712.2044999999998,
          "display": "0.7 s",
          "score": 0.99
        },
        "tbt": {
          "value": 0,
          "display": "0 ms",
          "score": 1
        },
        "cls": {
          "value": 0,
          "display": "0",
          "score": 1
        },
        "speedIndex": {
          "value": 667.1889794987469,
          "display": "0.7 s",
          "score": 1
        }
      },
      "topOpportunities": [
        {
          "id": "server-response-time",
          "title": "Initial server response time was short",
          "display": "Root document took 150 ms"
        },
        {
          "id": "unused-css-rules",
          "title": "Reduce unused CSS",
          "display": "Est savings of 10 KiB"
        },
        {
          "id": "unminified-css",
          "title": "Minify CSS",
          "display": "Est savings of 3 KiB"
        }
      ]
    },
    {
      "url": "https://demo-catalog.boardwallfloor.cloud/p/botol-ester",
      "preset": "desktop",
      "name": "p-botol-ester-desktop",
      "file": "docs/lighthouse/2026-12-24-final/p-botol-ester-desktop.json",
      "elapsedMs": 12461,
      "status": 0,
      "fetchTime": "2026-12-24T01:10:59.300Z",
      "finalUrl": "https://demo-catalog.boardwallfloor.cloud/p/botol-ester",
      "scores": {
        "performance": 100,
        "accessibility": 97,
        "bestPractices": 93,
        "seo": 69
      },
      "metrics": {
        "fcp": {
          "value": 460,
          "display": "0.5 s",
          "score": 1
        },
        "lcp": {
          "value": 600,
          "display": "0.6 s",
          "score": 0.99
        },
        "tbt": {
          "value": 0,
          "display": "0 ms",
          "score": 1
        },
        "cls": {
          "value": 0,
          "display": "0",
          "score": 1
        },
        "speedIndex": {
          "value": 473.8492909154246,
          "display": "0.5 s",
          "score": 1
        }
      },
      "topOpportunities": [
        {
          "id": "server-response-time",
          "title": "Initial server response time was short",
          "display": "Root document took 130 ms"
        },
        {
          "id": "uses-responsive-images",
          "title": "Properly size images",
          "display": "Est savings of 173 KiB"
        }
      ]
    },
    {
      "url": "https://demo-catalog.boardwallfloor.cloud/c/alat-dapur",
      "preset": "desktop",
      "name": "c-alat-dapur-desktop",
      "file": "docs/lighthouse/2026-12-24-final/c-alat-dapur-desktop.json",
      "elapsedMs": 12448,
      "status": 0,
      "fetchTime": "2026-12-24T01:11:11.966Z",
      "finalUrl": "https://demo-catalog.boardwallfloor.cloud/c/alat-dapur",
      "scores": {
        "performance": 100,
        "accessibility": 96,
        "bestPractices": 93,
        "seo": 69
      },
      "metrics": {
        "fcp": {
          "value": 438.31399999999996,
          "display": "0.4 s",
          "score": 1
        },
        "lcp": {
          "value": 496.62800000000004,
          "display": "0.5 s",
          "score": 1
        },
        "tbt": {
          "value": 0,
          "display": "0 ms",
          "score": 1
        },
        "cls": {
          "value": 0,
          "display": "0",
          "score": 1
        },
        "speedIndex": {
          "value": 438.31399999999996,
          "display": "0.4 s",
          "score": 1
        }
      },
      "topOpportunities": [
        {
          "id": "server-response-time",
          "title": "Initial server response time was short",
          "display": "Root document took 100 ms"
        }
      ]
    },
    {
      "url": "https://demo-catalog.boardwallfloor.cloud/admin/masuk",
      "preset": "desktop",
      "name": "admin-masuk-desktop",
      "file": "docs/lighthouse/2026-12-24-final/admin-masuk-desktop.json",
      "elapsedMs": 12917,
      "status": 0,
      "fetchTime": "2026-12-24T01:11:25.035Z",
      "finalUrl": "https://demo-catalog.boardwallfloor.cloud/admin/masuk",
      "scores": {
        "performance": 100,
        "accessibility": 100,
        "bestPractices": 93,
        "seo": 58
      },
      "metrics": {
        "fcp": {
          "value": 460,
          "display": "0.5 s",
          "score": 1
        },
        "lcp": {
          "value": 500,
          "display": "0.5 s",
          "score": 1
        },
        "tbt": {
          "value": 0,
          "display": "0 ms",
          "score": 1
        },
        "cls": {
          "value": 0,
          "display": "0",
          "score": 1
        },
        "speedIndex": {
          "value": 489.2654664141449,
          "display": "0.5 s",
          "score": 1
        }
      },
      "topOpportunities": [
        {
          "id": "server-response-time",
          "title": "Initial server response time was short",
          "display": "Root document took 100 ms"
        }
      ]
    }
  ],
  "finishedAt": "2026-12-24T01:11:33.596Z",
  "ok": true
}
~~~~

