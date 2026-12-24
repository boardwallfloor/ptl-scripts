# Phase 1 "big winner" origin performance results — 2026-12-24

Implemented the highest-ROI project from the Phase 0 analysis (plan: [`docs/phase1-origin-performance-plan.md`](../../phase1-origin-performance-plan.md)) and deployed it to the live VPS as `catalog b0edb96-origincache-20261224`.

> **Follow-up 2026-12-24:** the scoped `CLOUDFLARE_CACHE_PURGE_TOKEN` is now deployed (`CF_PURGE_ENABLED=true`) and the clean HTML Cloudflare edge TTL was raised from 10 s to **60 s** (ruleset version 8), with automatic purge on admin content mutations verified live. The measurements below are the pre-token/pre-TTL baseline for this report.

## What changed

1. **In-process public HTML page cache** (`catalog-template/internal/pagecache`):
   - Exact-URI cache for anonymous GET `/`, `/produk`, `/c/{slug}`, `/p/{slug}` responses; max 512 entries / 8 MiB / 512 KiB per response / 5 min safety TTL.
   - Never serves/stores cookie-bearing requests, `HX-Request` / `HX-History-Restore-Request`, `?preview=1`, non-200, non-HTML, `Set-Cookie`, or `no-store` responses; static export bypasses it.
   - Preserves `Content-Type`, `Cache-Control`, `Vary`; outer CSP/security headers still apply. Diagnostic `X-Origin-Cache: HIT|MISS|BYPASS` header.
   - Invalidated synchronously by existing `Admin.CachePurger.Trigger()` on every successful content audit and import job row change (still forwards to Cloudflare purge when configured).
2. **Settings snapshot cache + generation** (`store.Store`): cached merged settings map invalidated by `SaveSettings`/`SeedDefaultSettings`; callers get a private copy; `SettingsGeneration()` exposes a version for derived caches.
3. **Theme CSS cache + immutable versioned caching**: CSS cached by settings generation; `GET /theme.css?v=<current-hash>` is `public, max-age=31536000, immutable`; unversioned/mismatched URL remains `no-store`.
4. **Batched relation loading** (`store`): `loadImagesBatch` / `loadVariantsBatch` (400-ID chunks) used by `ListProducts`, `ListRelated`, `AllProductsForExport`, removing per-product N+1 queries.

## Verification

- `go test ./...` in `catalog-template`: PASS (new tests for pagecache bounds/TTL/bypass/no-store, app cache hit/invalidation/theme CSS, settings isolation/invalidation, batch relations).
- `go test -race ./internal/pagecache ./internal/store ./internal/app`: PASS.
- `scripts/e2e.sh`: **371 passed, 0 failed** (`==> E2E STATUS: PASS`).
- Live deploy: `ansible-playbook playbooks/site.yml -e catalog_rebuild=true -e catalog_version=b0edb96-origincache-20261224` → `demo_vps ok=39 changed=5 failed=0`, security verification OK, live binary `b0edb96-origincache-20261224`.
- Live smoke: home returns `X-Origin-Cache: HIT` even when Cloudflare reports `EXPIRED` (origin served from local cache); versioned `/theme.css?v=...` returns `public, max-age=31536000, immutable`.

## Local microbenchmarks (`-benchmem -benchtime=200ms`)

Before = Phase 0 baseline (`docs/load-tests/2026-12-24-phase0-baseline/raw/microbench.txt`); after = [`raw/local-microbench-after.txt`](raw/local-microbench-after.txt).

| Benchmark | Before ns/op | After ns/op | Speedup | Allocs before → after |
| :--- | ---: | ---: | ---: | :--- |
| Catalog home (now cached hit) | 972,474 | 15,132 | 64× | 4,698 → 36 |
| Catalog `/produk` (cached hit) | 1,068,487 | 15,273 | 70× | 5,286 → 36 |
| Product detail (cached hit) | 901,082 | 13,673 | 66× | 4,503 → 37 |
| Uncached home (cookie bypass) | 972,474 | 893,722 | 1.09× | 4,698 → 4,176 |
| Uncached `/produk` | 1,068,487 | 971,599 | 1.10× | 5,286 → 4,681 |
| Uncached PDP | 901,082 | 886,612 | 1.02× | 4,503 → 4,038 |
| Admin dashboard | 898,530 | 761,292 | 1.18× | 3,125 → 2,162 |
| Admin product list | 1,118,230 | 942,415 | 1.19× | 5,690 → 4,670 |
| Admin settings page | 1,114,200 | 1,135,511 | ~same | 7,507 → 6,715 |
| Admin analytics | 379,613 | 345,466 | 1.10× | 1,413 → 1,017 |
| `store.Settings()` read | 30,564 | 2,565 | 11.9× | 400 → 4 |
| `branding.FromSettings` | 9,619 | 10,017 | — | 89 → 89 |
| `render.BuildSite` | 12,430 | 12,834 | — | 101 → 101 |

## Live VPS microbenchmarks (`Intel Xeon E5-2680 v3`, 1 vCPU)

Before = `../2026-12-24-live-vps/raw/microbench-vps.txt`; after = [`raw/microbench-vps-after.txt`](raw/microbench-vps-after.txt).

| Benchmark | Before ns/op | After ns/op | Speedup | Allocs before → after |
| :--- | ---: | ---: | ---: | :--- |
| Catalog home (cached hit) | 7,425,576 | 77,767 | 95× | 4,694 → 36 |
| Catalog `/produk` (cached hit) | 4,394,259 | 75,276 | 58× | 5,282 → 36 |
| Product detail (cached hit) | 3,473,754 | 70,265 | 49× | 4,499 → 37 |
| Uncached home (cookie bypass) | 7,425,576 | 3,399,480 | 2.18× | 4,694 → 4,171 |
| Uncached `/produk` | 4,394,259 | 3,760,038 | 1.17× | 5,282 → 4,676 |
| Uncached PDP | 3,473,754 | 3,313,963 | 1.05× | 4,499 → 4,034 |
| Admin dashboard | 3,484,918 | 2,881,432 | 1.21× | 3,123 → 2,160 |
| Admin product list | 4,075,580 | 3,023,884 | 1.35× | 5,687 → 4,668 |
| Admin settings page | 3,694,049 | 3,311,201 | 1.12× | 7,501 → 6,709 |
| Admin analytics | 1,408,638 | 1,319,539 | 1.07× | 1,412 → 1,016 |
| `store.Settings()` read | 140,606 | 11,609 | 12.1× | 400 → 4 |

## Live VPS loopback load test — before vs after (direct app `127.0.0.1:8080`)

Mix: `/`=30, `/produk`=25, `/p/botol-ester`=15, `/healthz`=10, `/static/css/site.css`=10, `/media/2/0df6cda728847c64-400.webp`=10; stages 5, 10, 25, 50 for 5 s after 3 s warmup. Generator runs on the VPS itself (same methodology as before). Raw: [`before-loopback-mixed.json`](raw/before-loopback-mixed.json), [`after-loopback-mixed.json`](raw/after-loopback-mixed.json), [`after-loopback-cookie.json`](raw/after-loopback-cookie.json).

| Stage | Before rps | After rps (cache on) | Gain | After p50 | Before p50 |
| ---: | ---: | ---: | ---: | ---: | ---: |
| warmup c=2 | 213.5 | 1727.0 | **8.1×** | 0.7 ms | 6.4 ms |
| c=5 | 197.6 | 1847.5 | **9.4×** | 1.9 ms | 17.1 ms |
| c=10 | 225.0 | 2108.6 | **9.4×** | 0.8 ms | 25.5 ms |
| c=25 | 217.3 | 2103.1 | **9.7×** | 6.0 ms | 73.6 ms |
| c=50 | 214.6 | 1925.2 | **9.0×** | 19.1 ms | 144.7 ms |

- All responses 200, 0 errors. p95/p99 at c=10: **17.6 / 25.1 ms** vs before 169.8 / 390.2 ms.
- **Uncached render control** (same mix with `Cookie: bench=1` to bypass origin cache, after code): c=5 **257.6 rps** (p50 10.1 ms), c=10 **266.1 rps** (p50 15.1 ms), c=25 232.1 rps, c=50 251.5 rps — vs before 197.6/225.0/217.3/214.6, showing the settings/N+1 optimizations also add ~15–30% origin render capacity.

## Live production tests

Raw: [`live-prod-faris-*.json`](raw/) (generator faris → Cloudflare → live VPS), plus local-controller files [`live-prod-cf-cached.json`](raw/live-prod-cf-cached.json), [`live-prod-app-cache.json`](raw/live-prod-app-cache.json), [`live-prod-origin-render.json`](raw/live-prod-origin-render.json) (local path was network-limited/variable and not used for conclusions).

### faris → Cloudflare → live VPS (same mix; stages 5 s after 3 s warmup)

| Mode | c=5 rps / p50 | c=10 rps / p50 | c=25 rps / p50 |
| :--- | :--- | :--- | :--- |
| Clean cached HTML (Cloudflare edge + origin cache) **after** | **212.8 / 21.2 ms** | **192.5 / 23.4 ms** | 101.3 / 31.7 ms¹ |
| Clean cached HTML **before** (2026-12-24-htmlcache R1) | 150.3 / 27.4 ms | 212.6 / 32.0 ms | 29.7 / 41.7 ms¹ |
| Query-string bypass (`?cb=1`, Cloudflare bypass → **origin cache HIT**) **after** | **130.5 / 39.8 ms** | **228.0 / 39.3 ms** | **286.0 / 78.9 ms** |
| Query-string bypass **before** (2026-12-24-htmlcache R2) | 89.6 / 52.7 ms | 117.7 / 74.3 ms | 104.2 / 235.7 ms |
| Cookie bypass (`?cb=1` + `Cookie: bench=1`; **origin cache bypassed**) **after** | 106.5 / 45.3 ms | 173.1 / 58.8 ms | — |

¹ c=25 faris/Cloudflare client-path stalls appear in the cached clean run (p99 ≈ 4 s), same artifact as prior stress tests; all responses 200, 0 errors.

- **Cloudflare-bypassed HTML (query strings): +46% rps at c=5, +94% at c=10, +174% at c=25** vs the pre-change bypass baseline, with p50 cut from 74 ms → 39 ms at c=10; this is the in-process origin cache doing the work on requests Cloudflare never caches.
- **Even with both Cloudflare and origin cache bypassed (cookie + query)**, c=10 reached **173.1 rps / 58.8 ms p50**, above the previous CF-bypass baseline (117.7 rps / 74.3 ms) — consistent with the settings snapshot cache + batched relation loading improving uncached render cost (~1.2–2.2× in VPS microbench).
- Clean cached HTML at c=5 improved 150.3 → 212.8 rps with p50 27.4 → 21.2 ms; c=10 results trade throughput/latency within normal faris edge variance while p50 dropped 32.0 → 23.4 ms.
- Live header smoke: first origin response after Cloudflare `EXPIRED` already had `X-Origin-Cache: HIT`; `/theme.css?v=e5082eef93` returned `Cache-Control: public, max-age=31536000, immutable`.

### Authenticated live production admin read test (17-path dashboard mix, local controller)

`after-live-admin-read.json` / `after-live-admin-read-monitor.csv`: login verified, 0 errors, all 200; `activity_logs` +266 for 266 requests (no redirect rows), products/categories unchanged (19/4), logged out afterward. Local controller path was slow/unstable during this run (warmup 20.1 rps, c=2 12.8, c=5 19.7, c=10 24.6), so it is not comparable to the earlier 45.8 rps local run; VPS CPU was only avg 12.8% / max 40.0%, catalog RSS avg 28.0 MB (page-cache entries + GC; available RAM still 246–274 MB). Admin code improvements are demonstrated by the VPS microbenchmarks and admin CRUD run below.

## Full live production admin CRUD benchmark + restore (after changes)

`after-live-admin-bench.json`: `scripts/admin-bench.mjs --external-base-url https://demo-catalog.boardwallfloor.cloud --cleanup --qr-slug tumbler-kopi-380-ml` → **PASS, 59 scenarios, 401 requests, 0 errors**. Cleanup deleted the 3 image-setup + 100 imported products; DB verified back to **19 products / 4 categories / 77 product_images**. Settings restored with `scripts/admin-settings-restore.mjs` from a fresh JSON+brand backup: **69/71 settings identical**, only `brand_logo_url` / `hero_image_url` changed hash filenames, both return HTTP 200 (`5e9dd16b0c1b48a2-logo.webp` 13,682 B; `8c0b68e7993a627f-hero.webp` 101,722 B), `brand_icon_url` empty, custom fonts empty, hero video original `8ac108711429e7da-hero.webm`. Final counts: activity_logs 5740, audit_logs 357, sessions 47 (two leftover test logins expiring); services active; temp files removed on VPS/faris/local.

Note: the local→Cloudflare path was slower and more variable during this run than during the earlier Phase 0 live-production run (unchanged routes such as `analytics.csv` 94→226 ms p50 and `export.xlsx` 108→227 ms p50), so those E2E deltas are dominated by the controller/edge path, not code. The controlled local loopback admin bench after the changes still passes all 59 scenarios/402 requests with no regressions:

| Admin scenario | Phase 0 local p50 ms | After local p50 ms |
| :--- | ---: | ---: |
| dashboard | 1.87 | 1.63 |
| product list | 2.03 | 1.62 |
| category list | 1.14 | 0.86 |
| product create / update | 0.89 / 0.99 | 0.93 / 1.04 |
| image upload (2 files) | 208.55 | 209.92 |
| settings save | 1.09 | 0.95 |
| settings save + 4 uploads | 129.90 | 121.73 |
| import 100 rows total | 36.91 | 40.85 |
| export CSV / XLSX (20 products) | 2.28 / 7.09 | 1.39 / 6.64 |

Raw: [`after-live-admin-bench.json`](raw/after-live-admin-bench.json), [`local-admin-bench-after.json`](raw/local-admin-bench-after.json).

## Bottom line

- The origin HTML cache raises live VPS loopback mixed throughput **~9×** (197–225 rps → **1,848–2,109 rps** at c=5–50), with p50 dropping from 17–145 ms to **1–19 ms**, 0 errors.
- In live production through Cloudflare, Cloudflare-bypassed query-string traffic (which never hits edge cache) reaches **130.5/228.0/286.0 rps at c=5/10/25** vs the pre-change bypass baseline 89.6/117.7/104.2 (**+46% / +94% / +174%**) with p50 52.7/74.3/235.7 → 39.8/39.3/78.9 ms.
- Even with both caches bypassed (cookie), origin render improved to 173.1 rps at c=10 through Cloudflare (pre-change bypass baseline 117.7), matching VPS microbench gains (uncached home 7.43→3.40 ms; admin list 4.08→3.02 ms; settings read 140.6→11.6 µs).
- All 59 admin scenarios still pass on live production and local loopback; products/categories/media/settings were restored after testing; all temp artifacts cleaned.
