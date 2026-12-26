# Performance increase — Phase 1 origin cache, settings/theme cache and batched relations

Date: 2026-12-24 (WIB) · Implementation commit: `b0edb96` · Live deployed binary: `catalog b0edb96-origincache-20261224` · Results commit: `512f6e6`

> **Follow-up later on 2026-12-24:** the scoped `CLOUDFLARE_CACHE_PURGE_TOKEN` was created via Cloudflare MCP, deployed (`CF_PURGE_ENABLED=true`), and the clean HTML edge TTL was raised from 10 s to **60 s** (Cloudflare ruleset version 8); automatic purge on admin content mutations was verified live. Results below remain the Phase 1 benchmark snapshot taken before that edge TTL change (see `docs/history/2026-12-24.md` and `docs/LESSONS.md`).

This document explains:

1. **Where** the optimization is in the codebase.
2. **How** the performance is gained (request path, data path, cache invalidation and safety).
3. **Measured before/after results** on local, live VPS loopback, live VPS microbenchmarks, and live production through Cloudflare.
4. **All raw benchmark data embedded in this single file** (also consolidated as [`docs/load-tests/2026-12-24-phase1-origin-cache/raw/all-runs.json`](load-tests/2026-12-24-phase1-origin-cache/raw/all-runs.json)).

---

## 1. Headline results

| Measurement | Before | After | Gain |
| :--- | ---: | ---: | ---: |
| Live VPS loopback mixed catalog, c=10 | 225.0 rps, p50 25.5 ms | **2,108.6 rps, p50 0.8 ms** | **9.4× rps**, 32× lower p50 |
| Live VPS loopback mixed c=5 / 25 / 50 | 197.6 / 217.3 / 214.6 rps | **1,847.5 / 2,103.1 / 1,925.2 rps** | **9.0–9.7×** |
| Live VPS uncached render control (cookie), c=10 | 225.0 rps | **266.1 rps** | +18% (settings cache + N+1 batching) |
| Live production faris→Cloudflare query-bypass HTML (`?cb=1`), c=10 | 117.7 rps, p50 74.3 ms | **228.0 rps, p50 39.3 ms** | **+94% rps**, 47% lower p50 |
| Live production faris→Cloudflare query-bypass c=25 | 104.2 rps, p50 235.7 ms | **286.0 rps, p50 78.9 ms** | **+174% rps**, 67% lower p50 |
| Live VPS cached catalog hit microbench | 7.43 ms / 4,694 allocs | **77.8 µs / 36 allocs** | **95×** |
| Live VPS uncached home microbench | 7.43 ms | **3.40 ms** | **2.18×** |
| Live VPS `store.Settings()` read | 140.6 µs / 400 allocs | **11.6 µs / 4 allocs** | **12.1×** |
| Live VPS admin product list microbench | 4.08 ms | **3.02 ms** | **1.35×** |
| Local E2E / Go tests / race | — | PASS | 371 E2E passed, 0 failed; `go test ./...` & `-race` PASS |

All live load runs returned `200` with 0 errors.

---

## 2. Where the optimization lives

| File | What changed |
| :--- | :--- |
| [`online-catalog-template/catalog-template/internal/pagecache/pagecache.go`](../online-catalog-template/catalog-template/internal/pagecache/pagecache.go) | New bounded in-process HTML response cache. `Cache.Wrap` (middleware), `cacheableRequest`, `storeableResponse`, `get`, `set`, `Invalidate`/`Trigger`. Limits: 512 entries, 8 MiB total, 512 KiB per response, 5 min safety TTL. |
| [`online-catalog-template/catalog-template/internal/app/app.go`](../online-catalog-template/catalog-template/internal/app/app.go) | Creates `pageCache` in `app.New`; wraps public catalog routes `/`, `/produk`, `/c/{slug}`, `/p/{slug}` with the cache (skipped in `Catalog.Static` export mode); adds composite `cacheInvalidator` (`local.Invalidate()` + forwarding to `cachepurge.Service.Trigger()`) assigned to `Admin.CachePurger`; caches theme CSS by settings generation (`currentThemeCSS`) and serves immutable `/theme.css?v=<hash>`. |
| [`online-catalog-template/catalog-template/internal/store/store.go`](../online-catalog-template/catalog-template/internal/store/store.go) | `Store.Settings()` snapshot cache (`settingsCache`, `settingsMu`), `SettingsGeneration()`, `invalidateSettings()` called by `SaveSettings` and `SeedDefaultSettings`; returns cloned maps so callers cannot poison the cache. |
| [`online-catalog-template/catalog-template/internal/store/products.go`](../online-catalog-template/catalog-template/internal/store/products.go) | `loadImagesBatch` / `loadVariantsBatch` with 400-ID chunks, used by `ListProducts`, `ListRelated`, `AllProductsForExport` to replace per-product N+1 queries. |
| [`online-catalog-template/catalog-template/internal/app/perf_test.go`](../online-catalog-template/catalog-template/internal/app/perf_test.go) | Added `BenchmarkCatalogHandlersUncached` (cookie bypass) alongside cached handler benchmarks. |
| [`online-catalog-template/catalog-template/internal/pagecache/pagecache_test.go`](../online-catalog-template/catalog-template/internal/pagecache/pagecache_test.go), [`internal/app/origin_cache_test.go`](../online-catalog-template/catalog-template/internal/app/origin_cache_test.go), [`internal/store/cache_batch_test.go`](../online-catalog-template/catalog-template/internal/store/cache_batch_test.go) | Unit/integration coverage for hits/bypass/TTL/bounds, invalidation on admin mutation, immutable theme CSS, settings cache isolation, batched relations. |

---

## 3. How the performance is gained

### 3.1 The dominant cost was rendering on every origin request

Phase 0 CPU profiles showed public page cost was dominated by Go `html/template` execution and reflection, plus SQLite queries and allocations:

- Home handler CPU profile: `text/template.(*state).walk` ~**37.5%** cumulative, `reflect.Value.call` ~**19.8%**, SQLite VDBE ~**9–14%**, heavy GC/malloc.
- Live VPS microbench before: home **7.43 ms/op** (4,694 allocs), `/produk` **4.39 ms** (5,282 allocs), PDP **3.47 ms** (4,499 allocs).
- Every origin miss re-read settings from SQLite (`Store.Settings()` = **140.6 µs / 400 allocs** on VPS), rebuilt theme CSS (`branding.FromSettings` ~45 µs / 89 allocs), queried product lists with N+1 image queries, then executed templates into a new HTML buffer.

### 3.2 Cache-hit path (the big gain)

For eligible anonymous GET catalog pages, the second request to the exact same URI no longer enters the catalog handler at all:

```
Before: request → security/logging → catalog handler → Store.Settings DB query → SQLite product/category queries
        → N+1 images/variants queries → template render → response
After (hit): request → security/logging → pagecache.Wrap exact-URI lookup → copy cached headers/body → response
```

- A cache hit is a map read under `RWMutex`, a few header copies, and a byte-slice write (~**77.8 µs** per handler call in VPS microbench, including benchmark response buffer, vs **7.43 ms** before).
- Response body/headers are immutable once stored; `Get` clones the small header map so callers cannot mutate cached entries.
- Bounded memory: FIFO eviction when >512 entries or >8 MiB, max 512 KiB/response, expired entries removed on access; invalidation clears the map O(1).

### 3.3 Cache safety and invalidation

Cache is bypassed and never serves stale/personalized responses when:

- request method is not `GET`
- any `Cookie` header is present (covers admin session/preview and any cookie-personalized path)
- `HX-Request` or `HX-History-Restore-Request` is present (HTMX partial swaps stay fresh and `no-store`)
- query has `preview=1`
- response is non-200, non-HTML, sets `Set-Cookie`, or sends `Cache-Control: no-store` (404s, old-slug 301s, previews, errors are not stored)
- static export mode (`Catalog.Static = true`) — every exported page is rendered once and bypassed

**Invalidation path:** every successful admin content audit action (product/category/image/settings) and import job row change calls `Admin.CachePurger.Trigger()`. In `app.New`, `Admin.CachePurger` is always the composite `cacheInvalidator`:

```
Admin mutation success → cacheInvalidator.Trigger()
    ├─ pageCache.Invalidate()         (synchronous, clears local entries)
    └─ cachepurge.Service.Trigger()   (async debounced Cloudflare purge when configured)
```

Outer middleware still injects CSP/security headers on every response; the cache only stores handler headers (`Content-Type`, `Cache-Control`, `Vary`) and writes them onto the live response. Diagnostic header `X-Origin-Cache: HIT|MISS|BYPASS` confirms behavior.

### 3.4 Settings snapshot cache (every request)

`Store.Settings()` previously merged defaults and scanned the entire `settings` table on every call. It now caches the merged snapshot:

- Callers get a cloned map; mutating it cannot corrupt the cache.
- `SaveSettings()` and `SeedDefaultSettings()` bump a generation counter and clear the cache.
- A double-check loop prevents caching stale data if a save races with a read.
- Result on VPS: **140.6 µs / 400 allocs → 11.6 µs / 4 allocs** (**12.1×**). Local: **30.6 µs / 400 allocs → 2.57 µs / 4 allocs** (**11.9×**).

### 3.5 Theme CSS cache + immutable caching

`/theme.css` was rebuilt from settings on each request and sent `no-store`. Now `currentThemeCSS()` caches the rendered CSS+hash per `SettingsGeneration()`; `GET /theme.css?v=<current-hash>` returns `Cache-Control: public, max-age=31536000, immutable`, while unversioned/mismatched-version requests remain `no-store`. This removes repeat origin work and lets browsers/CDN reuse the fingerprinted stylesheet safely.

### 3.6 Batched relations (N+1 removal)

Before: `ListProducts` ran 1 image query **per product**; `ListRelated` ran 1 per related product; `AllProductsForExport` ran 2 queries (variants + images) **per product**.
After: `loadImagesBatch` / `loadVariantsBatch` query in chunks of 400 product IDs, preserving ordering (`is_primary DESC, sort_order ASC, id ASC` for primary selection). A 24-product listing drops from 25 queries to 2; exports scale as O(chunks) not O(products).

This plus settings caching improved even **uncached** render work:

- Live VPS uncached home: 7.43 ms → **3.40 ms** (2.18×)
- Live VPS uncached `/produk`: 4.39 ms → **3.76 ms** (1.17×)
- Live VPS admin dashboard: 3.48 ms → **2.88 ms** (1.21×)
- Live VPS admin product list: 4.08 ms → **3.02 ms** (1.35×)
- Live VPS uncached handler loopback control: 225 → **266 rps** at c=10 (+18%)

### 3.7 Why loopback gained ~9× while Cloudflare cached clean HTML gained less

- Cloudflare already caches clean `/`, `/produk`, `/p/*` at the edge (10 s TTL fallback). Requests that hit Cloudflare's edge never reached the origin even before this change, so the origin cache cannot improve those edge hits; it improves origin work when the edge object expires, and all traffic that bypasses Cloudflare's HTML cache (query strings, cookies, htmx, etc.).
- Loopback mixed traffic hits the app directly every time, so nearly all repeated HTML requests convert to cache hits → **~9× throughput** (197–225 → 1,848–2,109 rps).
- Production through Cloudflare, query-string bypass (which Cloudflare never caches): **117.7 → 228.0 rps at c=10 (+94%)**, **104.2 → 286.0 rps at c=25 (+174%)**.
- Even when both Cloudflare and the origin cache are bypassed (cookie + query), live production at c=10 reached **173.1 rps / 58.8 ms p50**, vs the previous Cloudflare-bypass baseline 117.7 rps / 74.3 ms, matching the settings/N+1 render improvements.
- The origin cache therefore does not replace Cloudflare edge caching; the two complement each other. Remaining edge win requires the zone-scoped `CLOUDFLARE_CACHE_PURGE_TOKEN` to raise clean HTML TTL from 10 s → 60 s.

### 3.8 What did not change

- Admin media processing is still expensive (live production image upload ~1.39 s, settings uploads ~1.54 s in the post-change run; local loopback media timings unchanged at ~209 ms/122 ms). That is the next major UX optimization.
- Admin `activity_logs` remains a synchronous insert per admin request; `activity_logs` grew +1 per admin read request in tests.
- SQLite remains a single open connection (`SetMaxOpenConns(1)`); reader pooling is a later phase.
- Local-workstation→Cloudflare runs were network-limited/variable (~12–41 rps) during these benchmarks; they are embedded as raw data but are **not** used to judge origin capacity. Loopback (VPS direct) and faris→Cloudflare are the authoritative measurements.

---

## 4. Benchmark evidence

### 4.1 Live VPS loopback mixed catalog — before vs after

Target: direct app `http://127.0.0.1:8080` on `80.43.2.76` (1 vCPU, 453 MB RAM). Mix: `/`=30, `/produk`=25, `/p/botol-ester`=15, `/healthz`=10, `/static/css/site.css`=10, `/media/2/0df6cda728847c64-400.webp`=10. Generator ran on the VPS; 3 s warmup, then c=5, 10, 25, 50 for 5 s each.

| Stage | Before rps | After rps | Gain | Before p50 | After p50 | Before p95 | After p95 |
| ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: |
| warmup c=2 | 213.5 | 1727.0 | 8.1× | 6.4 ms | 0.7 ms | 28.9 ms | 3.3 ms |
| c=5 | 197.6 | 1847.5 | **9.35×** | 17.1 ms | 1.9 ms | 86.2 ms | 7.6 ms |
| c=10 | 225.0 | 2108.6 | **9.37×** | 25.5 ms | 0.8 ms | 169.8 ms | 17.6 ms |
| c=25 | 217.3 | 2103.1 | **9.68×** | 73.6 ms | 6.0 ms | 480.7 ms | 36.6 ms |
| c=50 | 214.6 | 1925.2 | **8.97×** | 144.7 ms | 19.1 ms | 821.3 ms | 70.8 ms |

All 200, 0 errors (before/after).

Uncached after control (same mix + `Cookie: bench=1`, origin cache bypassed): c=5 **257.6 rps** p50 10.1 ms, c=10 **266.1 rps** p50 15.1 ms, c=25 232.1 rps p50 48.1 ms, c=50 251.5 rps p50 112.4 ms — vs before 197.6/225.0/217.3/214.6 (no cache existed before). This isolates settings snapshot cache + batch relations gains (~+18–30%).

### 4.2 Live production through Cloudflare — faris generator

Mix same paths; faris→Cloudflare→live VPS. Stages 5 s after 3 s warmup. Baselines come from `docs/load-tests/2026-12-24-htmlcache/README.md` (same generator/mix family).

| Mode | c=5 | c=10 | c=25 |
| :--- | :--- | :--- | :--- |
| Clean cached HTML after | **212.8 rps / 21.2 ms** | 192.5 / 23.4 ms | 101.3 / 31.7 ms¹ |
| Clean cached HTML before | 150.3 / 27.4 ms | 212.6 / 32.0 ms | 29.7 / 41.7 ms¹ |
| Query bypass (`?cb=1`) after — origin cache HIT | **130.5 / 39.8 ms** | **228.0 / 39.3 ms** | **286.0 / 78.9 ms** |
| Query bypass (`?cb=1`) before — origin rendered | 89.6 / 52.7 ms | 117.7 / 74.3 ms | 104.2 / 235.7 ms |
| Cookie+query bypass after — origin cache bypassed | 106.5 / 45.3 ms | **173.1 / 58.8 ms** | — |

¹ c=25 clean cached run had faris/client-path stalls (max ~4 s) like earlier stress runs; all responses 200, 0 errors. Local controller public runs (`live-prod-cf-cached.json`, `live-prod-app-cache.json`, `live-prod-origin-render.json`) were degraded by the local network path and are included in raw data for completeness only.

### 4.3 Live production authenticated admin read (17-path dashboard mix)

`after-live-admin-read.json`: 0 errors, all 200; `activity_logs` +266 for 266 requests (one row/request), products/categories unchanged. Local controller path was slow/unstable during this window (warmup 20.1 rps, c=2 12.8, c=5 19.7, c=10 24.6), while VPS CPU was only avg 12.8% / max 40.0%; this is path variance, not an origin regression. Raw JSON + monitor included below.

### 4.4 Admin correctness / regression checks

- **Live production admin CRUD after changes:** `online-catalog-template/scripts/admin-bench.mjs --external-base-url https://demo-catalog.boardwallfloor.cloud --cleanup --qr-slug tumbler-kopi-380-ml` → **PASS 59 scenarios / 401 requests / 0 errors**. Cleanup deleted 103 test products; live DB restored to 19 products / 4 categories / 77 images. Settings restored via `online-catalog-template/scripts/admin-settings-restore.mjs`: 69/71 identical, only brand logo/hero hash filenames changed (HTTP 200), icon/fonts empty.
- **Local loopback admin bench after:** PASS 59 scenarios / 402 requests; dashboard p50 1.87→1.63 ms, product list 2.03→1.62 ms, category list 1.14→0.86 ms, image upload 208.55→209.92 ms, settings save 1.09→0.95 ms, settings uploads 129.9→121.7 ms, import apply 36.9→40.9 ms, export CSV 2.28→1.39 ms, XLSX 7.09→6.64 ms. No admin regression.
- **Verification gates:** `go test ./...` PASS; `go test -race ./internal/pagecache ./internal/store ./internal/app` PASS; `online-catalog-template/scripts/e2e.sh` **371 passed / 0 failed**; live Ansible deploy `ok=39 changed=5 failed=0` + post-deploy security verification OK; live smoke showed `X-Origin-Cache: HIT` when Cloudflare reported `EXPIRED`, and `/theme.css?v=e5082eef93` returned `public, max-age=31536000, immutable`.

---

## 5. Next biggest opportunities (ranked, not yet implemented)

1. **Media upload pipeline** — live image upload is ~1.29–1.39 s (2 files), settings + 4 uploads ~0.62–1.54 s; pure-Go image resizing/WebP encoding dominates. Target <300 ms via faster resampling/encoding, deriving thumb from main image, async/background processing.
2. **Async/batched `activity_logs`** — removes a synchronous SQLite write from every admin request and limits unbounded DB growth (~440 B/request).
3. **Cloudflare HTML TTL 10 s → 60 s + purge token** — credential-gated (`CLOUDFLARE_CACHE_PURGE_TOKEN`); app purge hooks already deployed/dormant (`CF_PURGE_ENABLED=false`).
4. **SQLite reader pool / WAL A/B** — single connection serializes admin concurrency.
5. **Scale tests with larger catalog** — batch relation loaders remove N+1, but product counts in the demo are still small (19–120 products); benchmark 500/1k/5k rows and remote-photo imports.

---

## 6. Raw data (embedded in this single file)

The same raw data is also consolidated in [`docs/load-tests/2026-12-24-phase1-origin-cache/raw/all-runs.json`](load-tests/2026-12-24-phase1-origin-cache/raw/all-runs.json). Each block below is the exact file content from `docs/load-tests/2026-12-24-phase1-origin-cache/raw/`.

### `after-live-admin-bench.json`

~~~~json
{
  "description": "Phase 0 benchmark of all admin GET/POST actions against an external target.",
  "info": {
    "runId": "SZI4B",
    "node": "v22.22.2",
    "args": {
      "reads": 15,
      "heavyReads": 5,
      "writes": 8,
      "importRows": 100,
      "out": "docs/load-tests/2026-12-24-phase1-origin-cache/raw/after-live-admin-bench.json",
      "keep": false,
      "binary": "",
      "tmpDir": "",
      "externalBaseUrl": "https://demo-catalog.boardwallfloor.cloud",
      "cleanup": true,
      "qrSlug": "tumbler-kopi-380-ml"
    },
    "startedAt": "2026-12-24T00:08:15.227Z",
    "baseUrl": "https://demo-catalog.boardwallfloor.cloud",
    "binary": "external",
    "gitHead": "b0edb96",
    "external": true,
    "reusedBinary": false,
    "loginCsrfPresent": true,
    "importJob": {
      "id": 40,
      "rows": 100,
      "polls": 1,
      "totalMs": 292.3,
      "done": true,
      "localPhoto": "/media/25/efa30af377a36dce-1200.webp"
    },
    "cleanup": {
      "imageSetupProducts": 3,
      "importedProducts": 100,
      "deletedProducts": 103
    },
    "finishedAt": "2026-12-24T00:09:13.243Z"
  },
  "scenarios": [
    {
      "name": "auth.login_page",
      "count": 5,
      "errors": 0,
      "statuses": {
        "200": 5
      },
      "totalMs": 578.5,
      "minMs": 85.78,
      "avgMs": 115.7,
      "p50Ms": 100.39,
      "p90Ms": 195.78,
      "p95Ms": 195.78,
      "p99Ms": 195.78,
      "maxMs": 195.78,
      "rps": 8.6,
      "avgBytes": 1883
    },
    {
      "name": "auth.login_bad_csrf",
      "count": 1,
      "errors": 0,
      "statuses": {
        "403": 1
      },
      "totalMs": 91.8,
      "minMs": 91.8,
      "avgMs": 91.8,
      "p50Ms": 91.8,
      "p90Ms": 91.8,
      "p95Ms": 91.8,
      "p99Ms": 91.8,
      "maxMs": 91.8,
      "rps": 10.9,
      "avgBytes": 2005
    },
    {
      "name": "auth.login_wrong_password",
      "count": 1,
      "errors": 0,
      "statuses": {
        "401": 1
      },
      "totalMs": 179.5,
      "minMs": 179.49,
      "avgMs": 179.49,
      "p50Ms": 179.49,
      "p90Ms": 179.49,
      "p95Ms": 179.49,
      "p99Ms": 179.49,
      "maxMs": 179.49,
      "rps": 5.6,
      "avgBytes": 1988
    },
    {
      "name": "auth.login",
      "count": 4,
      "errors": 0,
      "statuses": {
        "303": 4
      },
      "totalMs": 661.9,
      "minMs": 142.95,
      "avgMs": 165.47,
      "p50Ms": 172.18,
      "p90Ms": 173.64,
      "p95Ms": 173.64,
      "p99Ms": 173.64,
      "maxMs": 173.64,
      "rps": 6,
      "avgBytes": 0
    },
    {
      "name": "dashboard",
      "count": 15,
      "errors": 0,
      "statuses": {
        "200": 15
      },
      "totalMs": 1566.8,
      "minMs": 84.54,
      "avgMs": 104.45,
      "p50Ms": 86.87,
      "p90Ms": 101.75,
      "p95Ms": 323.93,
      "p99Ms": 323.93,
      "maxMs": 323.93,
      "rps": 9.6,
      "avgBytes": 21752
    },
    {
      "name": "dashboard.tab.produk",
      "count": 15,
      "errors": 0,
      "statuses": {
        "200": 15
      },
      "totalMs": 1425.4,
      "minMs": 90.26,
      "avgMs": 95.03,
      "p50Ms": 94.87,
      "p90Ms": 100.88,
      "p95Ms": 101.79,
      "p99Ms": 101.79,
      "maxMs": 101.79,
      "rps": 10.5,
      "avgBytes": 115915
    },
    {
      "name": "dashboard.tab.produk.search",
      "count": 15,
      "errors": 0,
      "statuses": {
        "200": 15
      },
      "totalMs": 2107.5,
      "minMs": 82.91,
      "avgMs": 140.5,
      "p50Ms": 87.1,
      "p90Ms": 244.6,
      "p95Ms": 561.33,
      "p99Ms": 561.33,
      "maxMs": 561.33,
      "rps": 7.1,
      "avgBytes": 9676
    },
    {
      "name": "dashboard.tab.produk.new",
      "count": 15,
      "errors": 0,
      "statuses": {
        "200": 15
      },
      "totalMs": 2757.2,
      "minMs": 82.46,
      "avgMs": 183.81,
      "p50Ms": 153.55,
      "p90Ms": 304.81,
      "p95Ms": 641.34,
      "p99Ms": 641.34,
      "maxMs": 641.34,
      "rps": 5.4,
      "avgBytes": 18822
    },
    {
      "name": "dashboard.tab.produk.edit",
      "count": 15,
      "errors": 0,
      "statuses": {
        "200": 15
      },
      "totalMs": 1495.6,
      "minMs": 84.05,
      "avgMs": 99.71,
      "p50Ms": 90.02,
      "p90Ms": 139.56,
      "p95Ms": 179.92,
      "p99Ms": 179.92,
      "maxMs": 179.92,
      "rps": 10,
      "avgBytes": 36945
    },
    {
      "name": "dashboard.tab.kategori",
      "count": 15,
      "errors": 0,
      "statuses": {
        "200": 15
      },
      "totalMs": 1786,
      "minMs": 83.18,
      "avgMs": 119.07,
      "p50Ms": 94.94,
      "p90Ms": 242.05,
      "p95Ms": 283.39,
      "p99Ms": 283.39,
      "maxMs": 283.39,
      "rps": 8.4,
      "avgBytes": 41804
    },
    {
      "name": "dashboard.tab.pengaturan",
      "count": 15,
      "errors": 0,
      "statuses": {
        "200": 15
      },
      "totalMs": 2036.8,
      "minMs": 92.08,
      "avgMs": 135.79,
      "p50Ms": 111.45,
      "p90Ms": 234.44,
      "p95Ms": 306.06,
      "p99Ms": 306.06,
      "maxMs": 306.06,
      "rps": 7.4,
      "avgBytes": 74078
    },
    {
      "name": "dashboard.tab.impor_ekspor",
      "count": 15,
      "errors": 0,
      "statuses": {
        "200": 15
      },
      "totalMs": 1874.5,
      "minMs": 83.96,
      "avgMs": 124.96,
      "p50Ms": 97.17,
      "p90Ms": 108.09,
      "p95Ms": 548.67,
      "p99Ms": 548.67,
      "maxMs": 548.67,
      "rps": 8,
      "avgBytes": 14422
    },
    {
      "name": "dashboard.tab.impor_riwayat",
      "count": 15,
      "errors": 0,
      "statuses": {
        "200": 15
      },
      "totalMs": 1285.7,
      "minMs": 81.79,
      "avgMs": 85.72,
      "p50Ms": 84.67,
      "p90Ms": 89.12,
      "p95Ms": 92.12,
      "p99Ms": 92.12,
      "maxMs": 92.12,
      "rps": 11.7,
      "avgBytes": 24795
    },
    {
      "name": "dashboard.tab.impor_riwayat_live",
      "count": 15,
      "errors": 0,
      "statuses": {
        "200": 15
      },
      "totalMs": 1268.2,
      "minMs": 78.95,
      "avgMs": 84.54,
      "p50Ms": 83.91,
      "p90Ms": 94.28,
      "p95Ms": 94.29,
      "p99Ms": 94.29,
      "maxMs": 94.29,
      "rps": 11.8,
      "avgBytes": 14463
    },
    {
      "name": "dashboard.tab.analitik.7d",
      "count": 15,
      "errors": 0,
      "statuses": {
        "200": 15
      },
      "totalMs": 1292.5,
      "minMs": 82.49,
      "avgMs": 86.16,
      "p50Ms": 85.56,
      "p90Ms": 91.69,
      "p95Ms": 94.67,
      "p99Ms": 94.67,
      "maxMs": 94.67,
      "rps": 11.6,
      "avgBytes": 25833
    },
    {
      "name": "dashboard.tab.analitik.30d",
      "count": 15,
      "errors": 0,
      "statuses": {
        "200": 15
      },
      "totalMs": 1542.4,
      "minMs": 83.02,
      "avgMs": 102.83,
      "p50Ms": 88.19,
      "p90Ms": 94.12,
      "p95Ms": 309.88,
      "p99Ms": 309.88,
      "maxMs": 309.88,
      "rps": 9.7,
      "avgBytes": 26366
    },
    {
      "name": "dashboard.tab.analitik.all",
      "count": 15,
      "errors": 0,
      "statuses": {
        "200": 15
      },
      "totalMs": 1321.9,
      "minMs": 81.8,
      "avgMs": 88.13,
      "p50Ms": 86.31,
      "p90Ms": 92.15,
      "p95Ms": 115.44,
      "p99Ms": 115.44,
      "maxMs": 115.44,
      "rps": 11.3,
      "avgBytes": 25685
    },
    {
      "name": "export.csv",
      "count": 5,
      "errors": 0,
      "statuses": {
        "200": 5
      },
      "totalMs": 460.5,
      "minMs": 82.24,
      "avgMs": 92.1,
      "p50Ms": 87.7,
      "p90Ms": 119.28,
      "p95Ms": 119.28,
      "p99Ms": 119.28,
      "maxMs": 119.28,
      "rps": 10.9,
      "avgBytes": 14301
    },
    {
      "name": "export.xlsx",
      "count": 5,
      "errors": 0,
      "statuses": {
        "200": 5
      },
      "totalMs": 1343.7,
      "minMs": 215.79,
      "avgMs": 268.74,
      "p50Ms": 227.2,
      "p90Ms": 448.43,
      "p95Ms": 448.43,
      "p99Ms": 448.43,
      "maxMs": 448.43,
      "rps": 3.7,
      "avgBytes": 15220
    },
    {
      "name": "analytics.csv",
      "count": 5,
      "errors": 0,
      "statuses": {
        "200": 5
      },
      "totalMs": 1365.3,
      "minMs": 224.98,
      "avgMs": 273.06,
      "p50Ms": 226.2,
      "p90Ms": 457.34,
      "p95Ms": 457.34,
      "p99Ms": 457.34,
      "maxMs": 457.34,
      "rps": 3.7,
      "avgBytes": 1382
    },
    {
      "name": "qr.home.png",
      "count": 5,
      "errors": 0,
      "statuses": {
        "200": 5
      },
      "totalMs": 617.2,
      "minMs": 90.04,
      "avgMs": 123.44,
      "p50Ms": 108.27,
      "p90Ms": 210.11,
      "p95Ms": 210.11,
      "p99Ms": 210.11,
      "maxMs": 210.11,
      "rps": 8.1,
      "avgBytes": 1000
    },
    {
      "name": "qr.home.svg",
      "count": 5,
      "errors": 0,
      "statuses": {
        "200": 5
      },
      "totalMs": 426.3,
      "minMs": 80.22,
      "avgMs": 85.26,
      "p50Ms": 87.27,
      "p90Ms": 89.08,
      "p95Ms": 89.08,
      "p99Ms": 89.08,
      "maxMs": 89.08,
      "rps": 11.7,
      "avgBytes": 7964
    },
    {
      "name": "qr.product.png",
      "count": 5,
      "errors": 0,
      "statuses": {
        "200": 5
      },
      "totalMs": 513.1,
      "minMs": 94.27,
      "avgMs": 102.62,
      "p50Ms": 101.99,
      "p90Ms": 115.37,
      "p95Ms": 115.37,
      "p99Ms": 115.37,
      "maxMs": 115.37,
      "rps": 9.7,
      "avgBytes": 1092
    },
    {
      "name": "qr.product.svg",
      "count": 5,
      "errors": 0,
      "statuses": {
        "200": 5
      },
      "totalMs": 417.6,
      "minMs": 80.31,
      "avgMs": 83.52,
      "p50Ms": 83.89,
      "p90Ms": 86.38,
      "p95Ms": 86.38,
      "p99Ms": 86.38,
      "maxMs": 86.38,
      "rps": 12,
      "avgBytes": 9626
    },
    {
      "name": "product.create",
      "count": 8,
      "errors": 0,
      "statuses": {
        "303": 8
      },
      "totalMs": 933.8,
      "minMs": 82.47,
      "avgMs": 116.73,
      "p50Ms": 84.01,
      "p90Ms": 337.27,
      "p95Ms": 337.27,
      "p99Ms": 337.27,
      "maxMs": 337.27,
      "rps": 8.6,
      "avgBytes": 0
    },
    {
      "name": "product.update",
      "count": 8,
      "errors": 0,
      "statuses": {
        "303": 8
      },
      "totalMs": 687.9,
      "minMs": 81.41,
      "avgMs": 85.98,
      "p50Ms": 84.78,
      "p90Ms": 94.63,
      "p95Ms": 94.63,
      "p99Ms": 94.63,
      "maxMs": 94.63,
      "rps": 11.6,
      "avgBytes": 0
    },
    {
      "name": "product.toggle",
      "count": 8,
      "errors": 0,
      "statuses": {
        "303": 8
      },
      "totalMs": 684.6,
      "minMs": 58.01,
      "avgMs": 85.57,
      "p50Ms": 85.17,
      "p90Ms": 97.14,
      "p95Ms": 97.14,
      "p99Ms": 97.14,
      "maxMs": 97.14,
      "rps": 11.7,
      "avgBytes": 0
    },
    {
      "name": "product.duplicate",
      "count": 8,
      "errors": 0,
      "statuses": {
        "303": 8
      },
      "totalMs": 677.6,
      "minMs": 82.58,
      "avgMs": 84.7,
      "p50Ms": 83.94,
      "p90Ms": 91.1,
      "p95Ms": 91.1,
      "p99Ms": 91.1,
      "maxMs": 91.1,
      "rps": 11.8,
      "avgBytes": 0
    },
    {
      "name": "product.delete",
      "count": 16,
      "errors": 0,
      "statuses": {
        "303": 16
      },
      "totalMs": 1389.8,
      "minMs": 80.26,
      "avgMs": 86.86,
      "p50Ms": 84.58,
      "p90Ms": 94.51,
      "p95Ms": 96.14,
      "p99Ms": 96.14,
      "maxMs": 96.14,
      "rps": 11.5,
      "avgBytes": 0
    },
    {
      "name": "product.create_validation_fail",
      "count": 1,
      "errors": 0,
      "statuses": {
        "422": 1
      },
      "totalMs": 106.9,
      "minMs": 106.92,
      "avgMs": 106.92,
      "p50Ms": 106.92,
      "p90Ms": 106.92,
      "p95Ms": 106.92,
      "p99Ms": 106.92,
      "maxMs": 106.92,
      "rps": 9.4,
      "avgBytes": 23928
    },
    {
      "name": "product.bulk_delete",
      "count": 3,
      "errors": 0,
      "statuses": {
        "303": 3
      },
      "totalMs": 614.3,
      "minMs": 86.77,
      "avgMs": 204.76,
      "p50Ms": 105.25,
      "p90Ms": 422.26,
      "p95Ms": 422.26,
      "p99Ms": 422.26,
      "maxMs": 422.26,
      "rps": 4.9,
      "avgBytes": 0
    },
    {
      "name": "image.upload",
      "count": 3,
      "errors": 0,
      "statuses": {
        "303": 3
      },
      "totalMs": 4506.1,
      "minMs": 1210.42,
      "avgMs": 1502.04,
      "p50Ms": 1387.5,
      "p90Ms": 1908.19,
      "p95Ms": 1908.19,
      "p99Ms": 1908.19,
      "maxMs": 1908.19,
      "rps": 0.7,
      "avgBytes": 0
    },
    {
      "name": "image.primary",
      "count": 3,
      "errors": 0,
      "statuses": {
        "303": 3
      },
      "totalMs": 192.9,
      "minMs": 59.66,
      "avgMs": 64.29,
      "p50Ms": 65.34,
      "p90Ms": 67.88,
      "p95Ms": 67.88,
      "p99Ms": 67.88,
      "maxMs": 67.88,
      "rps": 15.6,
      "avgBytes": 0
    },
    {
      "name": "image.move",
      "count": 6,
      "errors": 0,
      "statuses": {
        "303": 6
      },
      "totalMs": 389.4,
      "minMs": 49.15,
      "avgMs": 64.9,
      "p50Ms": 58.99,
      "p90Ms": 85.95,
      "p95Ms": 85.95,
      "p99Ms": 85.95,
      "maxMs": 85.95,
      "rps": 15.4,
      "avgBytes": 0
    },
    {
      "name": "image.alt",
      "count": 3,
      "errors": 0,
      "statuses": {
        "303": 3
      },
      "totalMs": 185.1,
      "minMs": 51.98,
      "avgMs": 61.69,
      "p50Ms": 60.79,
      "p90Ms": 72.29,
      "p95Ms": 72.29,
      "p99Ms": 72.29,
      "maxMs": 72.29,
      "rps": 16.2,
      "avgBytes": 0
    },
    {
      "name": "image.delete",
      "count": 3,
      "errors": 0,
      "statuses": {
        "303": 3
      },
      "totalMs": 210.5,
      "minMs": 50.83,
      "avgMs": 70.15,
      "p50Ms": 73.05,
      "p90Ms": 86.58,
      "p95Ms": 86.58,
      "p99Ms": 86.58,
      "maxMs": 86.58,
      "rps": 14.3,
      "avgBytes": 0
    },
    {
      "name": "category.create",
      "count": 8,
      "errors": 0,
      "statuses": {
        "303": 8
      },
      "totalMs": 580.1,
      "minMs": 54.7,
      "avgMs": 72.51,
      "p50Ms": 62.57,
      "p90Ms": 128.32,
      "p95Ms": 128.32,
      "p99Ms": 128.32,
      "maxMs": 128.32,
      "rps": 13.8,
      "avgBytes": 0
    },
    {
      "name": "category.update",
      "count": 8,
      "errors": 0,
      "statuses": {
        "303": 8
      },
      "totalMs": 542.9,
      "minMs": 51.34,
      "avgMs": 67.86,
      "p50Ms": 69.57,
      "p90Ms": 86.21,
      "p95Ms": 86.21,
      "p99Ms": 86.21,
      "maxMs": 86.21,
      "rps": 14.7,
      "avgBytes": 0
    },
    {
      "name": "category.move",
      "count": 16,
      "errors": 0,
      "statuses": {
        "303": 16
      },
      "totalMs": 1270.6,
      "minMs": 53.03,
      "avgMs": 79.42,
      "p50Ms": 59.23,
      "p90Ms": 86.55,
      "p95Ms": 322.42,
      "p99Ms": 322.42,
      "maxMs": 322.42,
      "rps": 12.6,
      "avgBytes": 0
    },
    {
      "name": "category.delete",
      "count": 10,
      "errors": 0,
      "statuses": {
        "303": 10
      },
      "totalMs": 653.9,
      "minMs": 53.01,
      "avgMs": 65.39,
      "p50Ms": 58.44,
      "p90Ms": 82.65,
      "p95Ms": 92.73,
      "p99Ms": 92.73,
      "maxMs": 92.73,
      "rps": 15.3,
      "avgBytes": 0
    },
    {
      "name": "category.create_svg_upload",
      "count": 1,
      "errors": 0,
      "statuses": {
        "303": 1
      },
      "totalMs": 82.2,
      "minMs": 82.18,
      "avgMs": 82.18,
      "p50Ms": 82.18,
      "p90Ms": 82.18,
      "p95Ms": 82.18,
      "p99Ms": 82.18,
      "maxMs": 82.18,
      "rps": 12.2,
      "avgBytes": 0
    },
    {
      "name": "category.update_svg_to_unicode",
      "count": 2,
      "errors": 0,
      "statuses": {
        "303": 2
      },
      "totalMs": 799.4,
      "minMs": 56.53,
      "avgMs": 399.72,
      "p50Ms": 56.53,
      "p90Ms": 742.9,
      "p95Ms": 742.9,
      "p99Ms": 742.9,
      "maxMs": 742.9,
      "rps": 2.5,
      "avgBytes": 0
    },
    {
      "name": "category.create_svg_code",
      "count": 1,
      "errors": 0,
      "statuses": {
        "303": 1
      },
      "totalMs": 54.4,
      "minMs": 54.39,
      "avgMs": 54.39,
      "p50Ms": 54.39,
      "p90Ms": 54.39,
      "p95Ms": 54.39,
      "p99Ms": 54.39,
      "maxMs": 54.39,
      "rps": 18.4,
      "avgBytes": 0
    },
    {
      "name": "settings.save",
      "count": 6,
      "errors": 0,
      "statuses": {
        "303": 6
      },
      "totalMs": 453.9,
      "minMs": 66.1,
      "avgMs": 75.65,
      "p50Ms": 76.33,
      "p90Ms": 81.7,
      "p95Ms": 81.7,
      "p99Ms": 81.7,
      "maxMs": 81.7,
      "rps": 13.2,
      "avgBytes": 0
    },
    {
      "name": "settings.save_with_uploads",
      "count": 3,
      "errors": 0,
      "statuses": {
        "303": 3
      },
      "totalMs": 3739.9,
      "minMs": 644.33,
      "avgMs": 1246.63,
      "p50Ms": 1537.28,
      "p90Ms": 1558.28,
      "p95Ms": 1558.28,
      "p99Ms": 1558.28,
      "maxMs": 1558.28,
      "rps": 0.8,
      "avgBytes": 0
    },
    {
      "name": "settings.validation_fail",
      "count": 1,
      "errors": 0,
      "statuses": {
        "422": 1
      },
      "totalMs": 207.8,
      "minMs": 207.8,
      "avgMs": 207.8,
      "p50Ms": 207.8,
      "p90Ms": 207.8,
      "p95Ms": 207.8,
      "p99Ms": 207.8,
      "maxMs": 207.8,
      "rps": 4.8,
      "avgBytes": 84723
    },
    {
      "name": "settings.save_full",
      "count": 3,
      "errors": 0,
      "statuses": {
        "303": 3
      },
      "totalMs": 181.1,
      "minMs": 55.79,
      "avgMs": 60.36,
      "p50Ms": 57.11,
      "p90Ms": 68.19,
      "p95Ms": 68.19,
      "p99Ms": 68.19,
      "maxMs": 68.19,
      "rps": 16.6,
      "avgBytes": 0
    },
    {
      "name": "import.preview",
      "count": 1,
      "errors": 0,
      "statuses": {
        "200": 1
      },
      "totalMs": 125,
      "minMs": 124.96,
      "avgMs": 124.96,
      "p50Ms": 124.96,
      "p90Ms": 124.96,
      "p95Ms": 124.96,
      "p99Ms": 124.96,
      "maxMs": 124.96,
      "rps": 8,
      "avgBytes": 112491
    },
    {
      "name": "import.apply_request",
      "count": 1,
      "errors": 0,
      "statuses": {
        "303": 1
      },
      "totalMs": 204.5,
      "minMs": 204.5,
      "avgMs": 204.5,
      "p50Ms": 204.5,
      "p90Ms": 204.5,
      "p95Ms": 204.5,
      "p99Ms": 204.5,
      "maxMs": 204.5,
      "rps": 4.9,
      "avgBytes": 0
    },
    {
      "name": "import.job_poll",
      "count": 1,
      "errors": 0,
      "statuses": {
        "200": 1
      },
      "totalMs": 87.4,
      "minMs": 87.45,
      "avgMs": 87.45,
      "p50Ms": 87.45,
      "p90Ms": 87.45,
      "p95Ms": 87.45,
      "p99Ms": 87.45,
      "maxMs": 87.45,
      "rps": 11.4,
      "avgBytes": 39440
    },
    {
      "name": "import.apply_total",
      "count": 1,
      "errors": 0,
      "statuses": {
        "ok": 1
      },
      "totalMs": 292.3,
      "minMs": 292.33,
      "avgMs": 292.33,
      "p50Ms": 292.33,
      "p90Ms": 292.33,
      "p95Ms": 292.33,
      "p99Ms": 292.33,
      "maxMs": 292.33,
      "rps": 3.4,
      "avgBytes": 0
    },
    {
      "name": "import.job_page",
      "count": 5,
      "errors": 0,
      "statuses": {
        "200": 5
      },
      "totalMs": 460.4,
      "minMs": 86.66,
      "avgMs": 92.08,
      "p50Ms": 91.24,
      "p90Ms": 98.66,
      "p95Ms": 98.66,
      "p99Ms": 98.66,
      "maxMs": 98.66,
      "rps": 10.9,
      "avgBytes": 46475
    },
    {
      "name": "admin.dashboard.after_import",
      "count": 5,
      "errors": 0,
      "statuses": {
        "200": 5
      },
      "totalMs": 444.9,
      "minMs": 86.26,
      "avgMs": 88.99,
      "p50Ms": 88.23,
      "p90Ms": 92.52,
      "p95Ms": 92.52,
      "p99Ms": 92.52,
      "maxMs": 92.52,
      "rps": 11.2,
      "avgBytes": 21638
    },
    {
      "name": "export.csv.after_import",
      "count": 3,
      "errors": 0,
      "statuses": {
        "200": 3
      },
      "totalMs": 306.7,
      "minMs": 96.46,
      "avgMs": 102.24,
      "p50Ms": 99.42,
      "p90Ms": 110.84,
      "p95Ms": 110.84,
      "p99Ms": 110.84,
      "maxMs": 110.84,
      "rps": 9.8,
      "avgBytes": 25794
    },
    {
      "name": "export.xlsx.after_import",
      "count": 3,
      "errors": 0,
      "statuses": {
        "200": 3
      },
      "totalMs": 657.4,
      "minMs": 207.03,
      "avgMs": 219.13,
      "p50Ms": 213.97,
      "p90Ms": 236.39,
      "p95Ms": 236.39,
      "p99Ms": 236.39,
      "maxMs": 236.39,
      "rps": 4.6,
      "avgBytes": 25118
    },
    {
      "name": "dashboard.tab.impor_riwayat.after_import",
      "count": 5,
      "errors": 0,
      "statuses": {
        "200": 5
      },
      "totalMs": 456,
      "minMs": 84.28,
      "avgMs": 91.21,
      "p50Ms": 89.99,
      "p90Ms": 100.74,
      "p95Ms": 100.74,
      "p99Ms": 100.74,
      "maxMs": 100.74,
      "rps": 11,
      "avgBytes": 34853
    },
    {
      "name": "import.preview_invalid_rows",
      "count": 2,
      "errors": 0,
      "statuses": {
        "200": 2
      },
      "totalMs": 171.4,
      "minMs": 83.25,
      "avgMs": 85.69,
      "p50Ms": 83.25,
      "p90Ms": 88.12,
      "p95Ms": 88.12,
      "p99Ms": 88.12,
      "maxMs": 88.12,
      "rps": 11.7,
      "avgBytes": 11818
    },
    {
      "name": "auth.logout",
      "count": 3,
      "errors": 0,
      "statuses": {
        "303": 3
      },
      "totalMs": 257.6,
      "minMs": 80.6,
      "avgMs": 85.86,
      "p50Ms": 81.61,
      "p90Ms": 95.36,
      "p95Ms": 95.36,
      "p99Ms": 95.36,
      "maxMs": 95.36,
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
      "totalMs": 236.7,
      "minMs": 236.67,
      "avgMs": 236.67,
      "p50Ms": 236.67,
      "p90Ms": 236.67,
      "p95Ms": 236.67,
      "p99Ms": 236.67,
      "maxMs": 236.67,
      "rps": 4.2,
      "avgBytes": 2090
    }
  ],
  "issues": []
}
~~~~

### `after-live-admin-read-db-after.txt`

~~~~text
19|4|5266|195|47
db_bytes=2695168
wal_bytes=5034672
~~~~

### `after-live-admin-read-db-before.txt`

~~~~text
19|4|5000|195|47
db_bytes=2625536
wal_bytes=185432
~~~~

### `after-live-admin-read-monitor.csv`

~~~~csv
epoch,cpu_pct,load1,mem_used_mb,mem_avail_mb,catalog_rss_mb,caddy_rss_mb,litestream_rss_mb,conn_443,conn_8080
1798070843.496,8.2,0.83,195.0,258.0,41.8,38.3,23.7,39,22
1798070844.514,19.0,0.76,200.8,252.2,47.7,38.4,23.8,39,22
1798070845.539,11.8,0.76,203.7,249.3,50.8,38.2,24.0,39,22
1798070846.548,10.9,0.76,207.0,246.0,52.7,38.1,24.1,39,22
1798070847.558,23.7,0.76,182.1,270.9,24.8,37.8,24.6,39,22
1798070848.568,21.0,0.78,180.9,272.1,23.6,38.3,24.6,39,22
1798070849.577,15.8,0.78,178.6,274.4,24.1,38.3,24.7,39,22
1798070850.589,8.0,0.78,178.9,274.1,24.1,38.6,24.8,38,22
1798070851.607,21.4,0.78,179.3,273.7,24.5,39.1,24.8,37,22
1798070852.617,34.3,0.78,180.4,272.6,24.2,39.1,25.9,37,22
1798070853.636,40.0,0.72,182.8,270.2,24.9,40.4,26.0,36,22
1798070854.647,15.0,0.72,182.6,270.4,24.9,40.5,26.0,36,22
1798070855.660,14.0,0.72,182.7,270.3,25.0,40.6,26.1,36,22
1798070856.676,13.9,0.72,182.6,270.4,24.0,40.7,26.2,36,22
1798070857.685,3.1,0.72,182.6,270.4,24.0,40.8,26.2,36,22
1798070858.697,6.0,0.66,182.6,270.4,24.0,40.8,26.3,36,22
1798070859.712,6.0,0.66,182.6,270.4,24.0,40.9,26.3,36,22
1798070860.728,6.1,0.66,182.6,270.4,24.0,41.0,26.3,36,22
1798070861.738,4.0,0.66,182.6,270.4,24.0,41.0,26.4,36,22
1798070862.753,5.0,0.66,182.6,270.4,24.0,41.0,26.4,36,22
1798070863.768,3.0,0.61,182.6,270.4,24.0,41.0,26.4,36,22
1798070864.780,4.0,0.61,182.6,270.4,24.0,41.0,26.4,36,22
1798070865.796,4.0,0.61,182.5,270.5,24.0,41.0,26.4,36,22
1798070866.807,5.1,0.61,184.5,268.5,24.0,40.9,26.4,36,22
1798070867.817,15.8,0.61,182.3,270.7,24.0,40.4,26.4,36,22
~~~~

### `after-live-admin-read.json`

~~~~json
{
  "label": "phase1-after-live-admin-read",
  "baseUrl": "https://demo-catalog.boardwallfloor.cloud",
  "mix": [
    {
      "path": "/admin/",
      "weight": 10
    },
    {
      "path": "/admin/produk",
      "weight": 8
    },
    {
      "path": "/admin/produk?q=tumbler",
      "weight": 4
    },
    {
      "path": "/admin/produk/baru",
      "weight": 4
    },
    {
      "path": "/admin/produk/2",
      "weight": 4
    },
    {
      "path": "/admin/kategori",
      "weight": 4
    },
    {
      "path": "/admin/pengaturan",
      "weight": 4
    },
    {
      "path": "/admin/impor-ekspor",
      "weight": 3
    },
    {
      "path": "/admin/impor/riwayat",
      "weight": 3
    },
    {
      "path": "/admin/impor/riwayat/live",
      "weight": 3
    },
    {
      "path": "/admin/analitik?range=7",
      "weight": 4
    },
    {
      "path": "/admin/analitik?range=30",
      "weight": 2
    },
    {
      "path": "/admin/analitik?range=all",
      "weight": 1
    },
    {
      "path": "/admin/analitik.csv",
      "weight": 1
    },
    {
      "path": "/admin/ekspor.csv",
      "weight": 1
    },
    {
      "path": "/admin/qr/home.svg",
      "weight": 1
    },
    {
      "path": "/admin/qr/home.png",
      "weight": 1
    }
  ],
  "timeoutMs": 10000,
  "startedAt": "2026-12-24T00:07:23Z",
  "warmup": {
    "concurrency": 2,
    "seconds": 2.04,
    "requests": 41,
    "ok": 41,
    "errors": 0,
    "errorRatePct": 0,
    "rps": 20.1,
    "throughputMiBs": 0.57,
    "statuses": {
      "200": 41
    },
    "errorSamples": {},
    "perPath": {
      "/admin/": {
        "requests": 9,
        "errors": 0
      },
      "/admin/analitik?range=30": {
        "requests": 3,
        "errors": 0
      },
      "/admin/analitik?range=7": {
        "requests": 3,
        "errors": 0
      },
      "/admin/ekspor.csv": {
        "requests": 1,
        "errors": 0
      },
      "/admin/impor-ekspor": {
        "requests": 1,
        "errors": 0
      },
      "/admin/impor/riwayat": {
        "requests": 3,
        "errors": 0
      },
      "/admin/impor/riwayat/live": {
        "requests": 4,
        "errors": 0
      },
      "/admin/kategori": {
        "requests": 1,
        "errors": 0
      },
      "/admin/pengaturan": {
        "requests": 2,
        "errors": 0
      },
      "/admin/produk": {
        "requests": 3,
        "errors": 0
      },
      "/admin/produk/2": {
        "requests": 1,
        "errors": 0
      },
      "/admin/produk/baru": {
        "requests": 2,
        "errors": 0
      },
      "/admin/produk?q=tumbler": {
        "requests": 5,
        "errors": 0
      },
      "/admin/qr/home.png": {
        "requests": 2,
        "errors": 0
      },
      "/admin/qr/home.svg": {
        "requests": 1,
        "errors": 0
      }
    },
    "latencyMs": {
      "avg": 98.9,
      "p50": 92.7,
      "p75": 103.3,
      "p90": 122.1,
      "p95": 139.7,
      "p99": 191.6,
      "max": 191.6
    },
    "ttfbMs": {
      "avg": 76.8,
      "p50": 68.3,
      "p90": 99.1,
      "p95": 113.4,
      "p99": 183,
      "max": 183
    }
  },
  "stages": [
    {
      "concurrency": 2,
      "seconds": 3.12,
      "requests": 40,
      "ok": 40,
      "errors": 0,
      "errorRatePct": 0,
      "rps": 12.8,
      "throughputMiBs": 0.44,
      "statuses": {
        "200": 40
      },
      "errorSamples": {},
      "perPath": {
        "/admin/": {
          "requests": 10,
          "errors": 0
        },
        "/admin/analitik?range=7": {
          "requests": 2,
          "errors": 0
        },
        "/admin/analitik?range=all": {
          "requests": 2,
          "errors": 0
        },
        "/admin/impor-ekspor": {
          "requests": 1,
          "errors": 0
        },
        "/admin/impor/riwayat": {
          "requests": 1,
          "errors": 0
        },
        "/admin/impor/riwayat/live": {
          "requests": 4,
          "errors": 0
        },
        "/admin/kategori": {
          "requests": 2,
          "errors": 0
        },
        "/admin/pengaturan": {
          "requests": 2,
          "errors": 0
        },
        "/admin/produk": {
          "requests": 5,
          "errors": 0
        },
        "/admin/produk/2": {
          "requests": 2,
          "errors": 0
        },
        "/admin/produk/baru": {
          "requests": 4,
          "errors": 0
        },
        "/admin/produk?q=tumbler": {
          "requests": 3,
          "errors": 0
        },
        "/admin/qr/home.png": {
          "requests": 1,
          "errors": 0
        },
        "/admin/qr/home.svg": {
          "requests": 1,
          "errors": 0
        }
      },
      "latencyMs": {
        "avg": 155.7,
        "p50": 89.9,
        "p75": 120.7,
        "p90": 142.4,
        "p95": 227.9,
        "p99": 1198.1,
        "max": 1198.1
      },
      "ttfbMs": {
        "avg": 131.4,
        "p50": 71.8,
        "p90": 121.2,
        "p95": 156.1,
        "p99": 1177.8,
        "max": 1177.8
      }
    },
    {
      "concurrency": 5,
      "seconds": 4.1,
      "requests": 81,
      "ok": 81,
      "errors": 0,
      "errorRatePct": 0,
      "rps": 19.7,
      "throughputMiBs": 0.84,
      "statuses": {
        "200": 81
      },
      "errorSamples": {},
      "perPath": {
        "/admin/": {
          "requests": 18,
          "errors": 0
        },
        "/admin/analitik?range=30": {
          "requests": 2,
          "errors": 0
        },
        "/admin/analitik?range=7": {
          "requests": 4,
          "errors": 0
        },
        "/admin/analitik?range=all": {
          "requests": 2,
          "errors": 0
        },
        "/admin/impor-ekspor": {
          "requests": 2,
          "errors": 0
        },
        "/admin/impor/riwayat": {
          "requests": 6,
          "errors": 0
        },
        "/admin/impor/riwayat/live": {
          "requests": 3,
          "errors": 0
        },
        "/admin/kategori": {
          "requests": 4,
          "errors": 0
        },
        "/admin/pengaturan": {
          "requests": 8,
          "errors": 0
        },
        "/admin/produk": {
          "requests": 13,
          "errors": 0
        },
        "/admin/produk/2": {
          "requests": 11,
          "errors": 0
        },
        "/admin/produk/baru": {
          "requests": 3,
          "errors": 0
        },
        "/admin/produk?q=tumbler": {
          "requests": 3,
          "errors": 0
        },
        "/admin/qr/home.png": {
          "requests": 1,
          "errors": 0
        },
        "/admin/qr/home.svg": {
          "requests": 1,
          "errors": 0
        }
      },
      "latencyMs": {
        "avg": 250.5,
        "p50": 112.7,
        "p75": 229.1,
        "p90": 549.1,
        "p95": 938.3,
        "p99": 1827.4,
        "max": 1827.4
      },
      "ttfbMs": {
        "avg": 192.7,
        "p50": 95.7,
        "p90": 422,
        "p95": 909.3,
        "p99": 1791.1,
        "max": 1791.1
      }
    },
    {
      "concurrency": 10,
      "seconds": 4.23,
      "requests": 104,
      "ok": 104,
      "errors": 0,
      "errorRatePct": 0,
      "rps": 24.6,
      "throughputMiBs": 0.96,
      "statuses": {
        "200": 104
      },
      "errorSamples": {},
      "perPath": {
        "/admin/": {
          "requests": 17,
          "errors": 0
        },
        "/admin/analitik?range=30": {
          "requests": 9,
          "errors": 0
        },
        "/admin/analitik?range=7": {
          "requests": 6,
          "errors": 0
        },
        "/admin/ekspor.csv": {
          "requests": 2,
          "errors": 0
        },
        "/admin/impor-ekspor": {
          "requests": 7,
          "errors": 0
        },
        "/admin/impor/riwayat": {
          "requests": 7,
          "errors": 0
        },
        "/admin/impor/riwayat/live": {
          "requests": 4,
          "errors": 0
        },
        "/admin/kategori": {
          "requests": 6,
          "errors": 0
        },
        "/admin/pengaturan": {
          "requests": 4,
          "errors": 0
        },
        "/admin/produk": {
          "requests": 17,
          "errors": 0
        },
        "/admin/produk/2": {
          "requests": 11,
          "errors": 0
        },
        "/admin/produk/baru": {
          "requests": 3,
          "errors": 0
        },
        "/admin/produk?q=tumbler": {
          "requests": 6,
          "errors": 0
        },
        "/admin/qr/home.png": {
          "requests": 2,
          "errors": 0
        },
        "/admin/qr/home.svg": {
          "requests": 3,
          "errors": 0
        }
      },
      "latencyMs": {
        "avg": 406.6,
        "p50": 311.2,
        "p75": 611.9,
        "p90": 771.5,
        "p95": 888.7,
        "p99": 1230.9,
        "max": 1231.2
      },
      "ttfbMs": {
        "avg": 251.1,
        "p50": 200.1,
        "p90": 428.1,
        "p95": 814.4,
        "p99": 1085.6,
        "max": 1230.7
      }
    }
  ],
  "finishedAt": "2026-12-24T00:07:36Z"
}
~~~~

### `after-loopback-cookie.json`

~~~~json
{
  "label": "phase1-after-loopback-cookie",
  "baseUrl": "http://127.0.0.1:8080",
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
  "startedAt": "2026-12-24T00:04:05Z",
  "warmup": {
    "concurrency": 2,
    "seconds": 3.01,
    "requests": 743,
    "ok": 743,
    "errors": 0,
    "errorRatePct": 0,
    "rps": 246.6,
    "throughputMiBs": 11.4,
    "statuses": {
      "200": 743
    },
    "errorSamples": {},
    "perPath": {
      "/": {
        "requests": 235,
        "errors": 0
      },
      "/healthz": {
        "requests": 67,
        "errors": 0
      },
      "/media/2/0df6cda728847c64-400.webp": {
        "requests": 70,
        "errors": 0
      },
      "/p/botol-ester": {
        "requests": 109,
        "errors": 0
      },
      "/produk": {
        "requests": 187,
        "errors": 0
      },
      "/static/css/site.css": {
        "requests": 75,
        "errors": 0
      }
    },
    "latencyMs": {
      "avg": 8.1,
      "p50": 5.1,
      "p75": 10,
      "p90": 20,
      "p95": 27.4,
      "p99": 37.8,
      "max": 51.7
    },
    "ttfbMs": {
      "avg": 7.5,
      "p50": 4.6,
      "p90": 19.1,
      "p95": 25.9,
      "p99": 35.7,
      "max": 46.7
    }
  },
  "stages": [
    {
      "concurrency": 5,
      "seconds": 5.01,
      "requests": 1291,
      "ok": 1291,
      "errors": 0,
      "errorRatePct": 0,
      "rps": 257.6,
      "throughputMiBs": 11.61,
      "statuses": {
        "200": 1291
      },
      "errorSamples": {},
      "perPath": {
        "/": {
          "requests": 401,
          "errors": 0
        },
        "/healthz": {
          "requests": 134,
          "errors": 0
        },
        "/media/2/0df6cda728847c64-400.webp": {
          "requests": 125,
          "errors": 0
        },
        "/p/botol-ester": {
          "requests": 199,
          "errors": 0
        },
        "/produk": {
          "requests": 309,
          "errors": 0
        },
        "/static/css/site.css": {
          "requests": 123,
          "errors": 0
        }
      },
      "latencyMs": {
        "avg": 19.4,
        "p50": 10.1,
        "p75": 22.9,
        "p90": 47.7,
        "p95": 76.1,
        "p99": 143.1,
        "max": 332.5
      },
      "ttfbMs": {
        "avg": 18.5,
        "p50": 9.1,
        "p90": 44.2,
        "p95": 74.7,
        "p99": 142.6,
        "max": 332.2
      }
    },
    {
      "concurrency": 10,
      "seconds": 5.02,
      "requests": 1336,
      "ok": 1336,
      "errors": 0,
      "errorRatePct": 0,
      "rps": 266.1,
      "throughputMiBs": 11.99,
      "statuses": {
        "200": 1336
      },
      "errorSamples": {},
      "perPath": {
        "/": {
          "requests": 401,
          "errors": 0
        },
        "/healthz": {
          "requests": 128,
          "errors": 0
        },
        "/media/2/0df6cda728847c64-400.webp": {
          "requests": 146,
          "errors": 0
        },
        "/p/botol-ester": {
          "requests": 202,
          "errors": 0
        },
        "/produk": {
          "requests": 319,
          "errors": 0
        },
        "/static/css/site.css": {
          "requests": 140,
          "errors": 0
        }
      },
      "latencyMs": {
        "avg": 37.5,
        "p50": 15.1,
        "p75": 39.5,
        "p90": 95.4,
        "p95": 169.1,
        "p99": 327.8,
        "max": 548.7
      },
      "ttfbMs": {
        "avg": 36.3,
        "p50": 14.4,
        "p90": 88,
        "p95": 164.5,
        "p99": 327.4,
        "max": 548.6
      }
    },
    {
      "concurrency": 25,
      "seconds": 5.1,
      "requests": 1184,
      "ok": 1184,
      "errors": 0,
      "errorRatePct": 0,
      "rps": 232.1,
      "throughputMiBs": 10.71,
      "statuses": {
        "200": 1184
      },
      "errorSamples": {},
      "perPath": {
        "/": {
          "requests": 379,
          "errors": 0
        },
        "/healthz": {
          "requests": 114,
          "errors": 0
        },
        "/media/2/0df6cda728847c64-400.webp": {
          "requests": 103,
          "errors": 0
        },
        "/p/botol-ester": {
          "requests": 176,
          "errors": 0
        },
        "/produk": {
          "requests": 302,
          "errors": 0
        },
        "/static/css/site.css": {
          "requests": 110,
          "errors": 0
        }
      },
      "latencyMs": {
        "avg": 106.8,
        "p50": 48.1,
        "p75": 104.6,
        "p90": 192.9,
        "p95": 545.3,
        "p99": 1202.6,
        "max": 1637.3
      },
      "ttfbMs": {
        "avg": 105.1,
        "p50": 47.7,
        "p90": 191.5,
        "p95": 535,
        "p99": 1174.2,
        "max": 1636.9
      }
    },
    {
      "concurrency": 50,
      "seconds": 5.21,
      "requests": 1311,
      "ok": 1311,
      "errors": 0,
      "errorRatePct": 0,
      "rps": 251.5,
      "throughputMiBs": 11.37,
      "statuses": {
        "200": 1311
      },
      "errorSamples": {},
      "perPath": {
        "/": {
          "requests": 394,
          "errors": 0
        },
        "/healthz": {
          "requests": 147,
          "errors": 0
        },
        "/media/2/0df6cda728847c64-400.webp": {
          "requests": 119,
          "errors": 0
        },
        "/p/botol-ester": {
          "requests": 196,
          "errors": 0
        },
        "/produk": {
          "requests": 330,
          "errors": 0
        },
        "/static/css/site.css": {
          "requests": 125,
          "errors": 0
        }
      },
      "latencyMs": {
        "avg": 194.6,
        "p50": 112.4,
        "p75": 230.4,
        "p90": 415,
        "p95": 769.8,
        "p99": 1770.2,
        "max": 2330.6
      },
      "ttfbMs": {
        "avg": 187.5,
        "p50": 108.6,
        "p90": 387.9,
        "p95": 747.4,
        "p99": 1769.7,
        "max": 2330.3
      }
    }
  ],
  "finishedAt": "2026-12-24T00:04:29Z"
}
~~~~

### `after-loopback-mixed.json`

~~~~json
{
  "label": "phase1-after-loopback-mixed",
  "baseUrl": "http://127.0.0.1:8080",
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
  "startedAt": "2026-12-24T00:03:42Z",
  "warmup": {
    "concurrency": 2,
    "seconds": 3,
    "requests": 5183,
    "ok": 5183,
    "errors": 0,
    "errorRatePct": 0,
    "rps": 1727,
    "throughputMiBs": 78.33,
    "statuses": {
      "200": 5183
    },
    "errorSamples": {},
    "perPath": {
      "/": {
        "requests": 1542,
        "errors": 0
      },
      "/healthz": {
        "requests": 524,
        "errors": 0
      },
      "/media/2/0df6cda728847c64-400.webp": {
        "requests": 521,
        "errors": 0
      },
      "/p/botol-ester": {
        "requests": 778,
        "errors": 0
      },
      "/produk": {
        "requests": 1300,
        "errors": 0
      },
      "/static/css/site.css": {
        "requests": 518,
        "errors": 0
      }
    },
    "latencyMs": {
      "avg": 1.1,
      "p50": 0.7,
      "p75": 1.3,
      "p90": 2.4,
      "p95": 3.3,
      "p99": 5.6,
      "max": 16.8
    },
    "ttfbMs": {
      "avg": 0.8,
      "p50": 0.5,
      "p90": 1.9,
      "p95": 2.7,
      "p99": 4.7,
      "max": 16.6
    }
  },
  "stages": [
    {
      "concurrency": 5,
      "seconds": 5,
      "requests": 9242,
      "ok": 9242,
      "errors": 0,
      "errorRatePct": 0,
      "rps": 1847.5,
      "throughputMiBs": 84.05,
      "statuses": {
        "200": 9242
      },
      "errorSamples": {},
      "perPath": {
        "/": {
          "requests": 2744,
          "errors": 0
        },
        "/healthz": {
          "requests": 899,
          "errors": 0
        },
        "/media/2/0df6cda728847c64-400.webp": {
          "requests": 931,
          "errors": 0
        },
        "/p/botol-ester": {
          "requests": 1434,
          "errors": 0
        },
        "/produk": {
          "requests": 2333,
          "errors": 0
        },
        "/static/css/site.css": {
          "requests": 901,
          "errors": 0
        }
      },
      "latencyMs": {
        "avg": 2.7,
        "p50": 1.9,
        "p75": 3.9,
        "p90": 6.1,
        "p95": 7.6,
        "p99": 11.2,
        "max": 19.1
      },
      "ttfbMs": {
        "avg": 2.1,
        "p50": 1.4,
        "p90": 5,
        "p95": 6.6,
        "p99": 10.1,
        "max": 18.7
      }
    },
    {
      "concurrency": 10,
      "seconds": 5,
      "requests": 10551,
      "ok": 10551,
      "errors": 0,
      "errorRatePct": 0,
      "rps": 2108.6,
      "throughputMiBs": 95.64,
      "statuses": {
        "200": 10551
      },
      "errorSamples": {},
      "perPath": {
        "/": {
          "requests": 3154,
          "errors": 0
        },
        "/healthz": {
          "requests": 1091,
          "errors": 0
        },
        "/media/2/0df6cda728847c64-400.webp": {
          "requests": 1038,
          "errors": 0
        },
        "/p/botol-ester": {
          "requests": 1563,
          "errors": 0
        },
        "/produk": {
          "requests": 2624,
          "errors": 0
        },
        "/static/css/site.css": {
          "requests": 1081,
          "errors": 0
        }
      },
      "latencyMs": {
        "avg": 4.7,
        "p50": 0.8,
        "p75": 8.4,
        "p90": 14,
        "p95": 17.6,
        "p99": 25.1,
        "max": 38.7
      },
      "ttfbMs": {
        "avg": 4.4,
        "p50": 0.4,
        "p90": 13.8,
        "p95": 17.5,
        "p99": 24.9,
        "max": 38.2
      }
    },
    {
      "concurrency": 25,
      "seconds": 5.01,
      "requests": 10537,
      "ok": 10537,
      "errors": 0,
      "errorRatePct": 0,
      "rps": 2103.1,
      "throughputMiBs": 95.7,
      "statuses": {
        "200": 10537
      },
      "errorSamples": {},
      "perPath": {
        "/": {
          "requests": 3130,
          "errors": 0
        },
        "/healthz": {
          "requests": 1011,
          "errors": 0
        },
        "/media/2/0df6cda728847c64-400.webp": {
          "requests": 1095,
          "errors": 0
        },
        "/p/botol-ester": {
          "requests": 1578,
          "errors": 0
        },
        "/produk": {
          "requests": 2655,
          "errors": 0
        },
        "/static/css/site.css": {
          "requests": 1068,
          "errors": 0
        }
      },
      "latencyMs": {
        "avg": 11.8,
        "p50": 6,
        "p75": 21.5,
        "p90": 30.8,
        "p95": 36.6,
        "p99": 50.4,
        "max": 89.9
      },
      "ttfbMs": {
        "avg": 11.3,
        "p50": 5.2,
        "p90": 30.4,
        "p95": 36.1,
        "p99": 49.3,
        "max": 76.8
      }
    },
    {
      "concurrency": 50,
      "seconds": 5.02,
      "requests": 9673,
      "ok": 9673,
      "errors": 0,
      "errorRatePct": 0,
      "rps": 1925.2,
      "throughputMiBs": 87.67,
      "statuses": {
        "200": 9673
      },
      "errorSamples": {},
      "perPath": {
        "/": {
          "requests": 2996,
          "errors": 0
        },
        "/healthz": {
          "requests": 948,
          "errors": 0
        },
        "/media/2/0df6cda728847c64-400.webp": {
          "requests": 957,
          "errors": 0
        },
        "/p/botol-ester": {
          "requests": 1405,
          "errors": 0
        },
        "/produk": {
          "requests": 2369,
          "errors": 0
        },
        "/static/css/site.css": {
          "requests": 998,
          "errors": 0
        }
      },
      "latencyMs": {
        "avg": 25.9,
        "p50": 19.1,
        "p75": 49.5,
        "p90": 63.7,
        "p95": 70.8,
        "p99": 86.5,
        "max": 124.7
      },
      "ttfbMs": {
        "avg": 25.1,
        "p50": 16.9,
        "p90": 62.7,
        "p95": 69.8,
        "p99": 84.8,
        "max": 124.7
      }
    }
  ],
  "finishedAt": "2026-12-24T00:04:05Z"
}
~~~~

### `before-loopback-mixed.json`

~~~~json
{
  "label": "phase1-before-loopback-mixed",
  "baseUrl": "http://127.0.0.1:8080",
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
  "startedAt": "2026-12-23T23:58:32Z",
  "warmup": {
    "concurrency": 2,
    "seconds": 3.01,
    "requests": 643,
    "ok": 643,
    "errors": 0,
    "errorRatePct": 0,
    "rps": 213.5,
    "throughputMiBs": 9.59,
    "statuses": {
      "200": 643
    },
    "errorSamples": {},
    "perPath": {
      "/": {
        "requests": 204,
        "errors": 0
      },
      "/healthz": {
        "requests": 64,
        "errors": 0
      },
      "/media/2/0df6cda728847c64-400.webp": {
        "requests": 67,
        "errors": 0
      },
      "/p/botol-ester": {
        "requests": 94,
        "errors": 0
      },
      "/produk": {
        "requests": 153,
        "errors": 0
      },
      "/static/css/site.css": {
        "requests": 61,
        "errors": 0
      }
    },
    "latencyMs": {
      "avg": 9.3,
      "p50": 6.4,
      "p75": 13.3,
      "p90": 21.5,
      "p95": 28.9,
      "p99": 43,
      "max": 56.5
    },
    "ttfbMs": {
      "avg": 8.6,
      "p50": 5.7,
      "p90": 20.5,
      "p95": 27.4,
      "p99": 36.3,
      "max": 55.9
    }
  },
  "stages": [
    {
      "concurrency": 5,
      "seconds": 5.01,
      "requests": 990,
      "ok": 990,
      "errors": 0,
      "errorRatePct": 0,
      "rps": 197.6,
      "throughputMiBs": 9.12,
      "statuses": {
        "200": 990
      },
      "errorSamples": {},
      "perPath": {
        "/": {
          "requests": 296,
          "errors": 0
        },
        "/healthz": {
          "requests": 83,
          "errors": 0
        },
        "/media/2/0df6cda728847c64-400.webp": {
          "requests": 104,
          "errors": 0
        },
        "/p/botol-ester": {
          "requests": 152,
          "errors": 0
        },
        "/produk": {
          "requests": 257,
          "errors": 0
        },
        "/static/css/site.css": {
          "requests": 98,
          "errors": 0
        }
      },
      "latencyMs": {
        "avg": 25.3,
        "p50": 17.1,
        "p75": 30.6,
        "p90": 56,
        "p95": 86.2,
        "p99": 202.2,
        "max": 284.6
      },
      "ttfbMs": {
        "avg": 24,
        "p50": 16.2,
        "p90": 52.4,
        "p95": 81.5,
        "p99": 189.9,
        "max": 284
      }
    },
    {
      "concurrency": 10,
      "seconds": 5.05,
      "requests": 1137,
      "ok": 1137,
      "errors": 0,
      "errorRatePct": 0,
      "rps": 225,
      "throughputMiBs": 10.1,
      "statuses": {
        "200": 1137
      },
      "errorSamples": {},
      "perPath": {
        "/": {
          "requests": 318,
          "errors": 0
        },
        "/healthz": {
          "requests": 125,
          "errors": 0
        },
        "/media/2/0df6cda728847c64-400.webp": {
          "requests": 120,
          "errors": 0
        },
        "/p/botol-ester": {
          "requests": 165,
          "errors": 0
        },
        "/produk": {
          "requests": 294,
          "errors": 0
        },
        "/static/css/site.css": {
          "requests": 115,
          "errors": 0
        }
      },
      "latencyMs": {
        "avg": 44.2,
        "p50": 25.5,
        "p75": 53,
        "p90": 90.9,
        "p95": 169.8,
        "p99": 390.2,
        "max": 570
      },
      "ttfbMs": {
        "avg": 42.3,
        "p50": 24.7,
        "p90": 85.1,
        "p95": 165,
        "p99": 385,
        "max": 569.3
      }
    },
    {
      "concurrency": 25,
      "seconds": 5.1,
      "requests": 1109,
      "ok": 1109,
      "errors": 0,
      "errorRatePct": 0,
      "rps": 217.3,
      "throughputMiBs": 9.61,
      "statuses": {
        "200": 1109
      },
      "errorSamples": {},
      "perPath": {
        "/": {
          "requests": 326,
          "errors": 0
        },
        "/healthz": {
          "requests": 116,
          "errors": 0
        },
        "/media/2/0df6cda728847c64-400.webp": {
          "requests": 126,
          "errors": 0
        },
        "/p/botol-ester": {
          "requests": 171,
          "errors": 0
        },
        "/produk": {
          "requests": 274,
          "errors": 0
        },
        "/static/css/site.css": {
          "requests": 96,
          "errors": 0
        }
      },
      "latencyMs": {
        "avg": 113.9,
        "p50": 73.6,
        "p75": 143,
        "p90": 209.4,
        "p95": 480.7,
        "p99": 885.1,
        "max": 1312.8
      },
      "ttfbMs": {
        "avg": 112,
        "p50": 72.6,
        "p90": 206.6,
        "p95": 444.7,
        "p99": 884.7,
        "max": 1312.2
      }
    },
    {
      "concurrency": 50,
      "seconds": 5.19,
      "requests": 1113,
      "ok": 1113,
      "errors": 0,
      "errorRatePct": 0,
      "rps": 214.6,
      "throughputMiBs": 9.58,
      "statuses": {
        "200": 1113
      },
      "errorSamples": {},
      "perPath": {
        "/": {
          "requests": 316,
          "errors": 0
        },
        "/healthz": {
          "requests": 105,
          "errors": 0
        },
        "/media/2/0df6cda728847c64-400.webp": {
          "requests": 127,
          "errors": 0
        },
        "/p/botol-ester": {
          "requests": 193,
          "errors": 0
        },
        "/produk": {
          "requests": 278,
          "errors": 0
        },
        "/static/css/site.css": {
          "requests": 94,
          "errors": 0
        }
      },
      "latencyMs": {
        "avg": 228.5,
        "p50": 144.7,
        "p75": 281.9,
        "p90": 424.7,
        "p95": 821.3,
        "p99": 1876.1,
        "max": 2401.5
      },
      "ttfbMs": {
        "avg": 225.8,
        "p50": 144.2,
        "p90": 421,
        "p95": 819.5,
        "p99": 1876,
        "max": 2401.1
      }
    }
  ],
  "finishedAt": "2026-12-23T23:58:55Z"
}
~~~~

### `live-prod-app-cache.json`

~~~~json
{
  "label": "phase1-live-app-cache",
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
  "startedAt": "2026-12-24T00:05:06Z",
  "warmup": {
    "concurrency": 2,
    "seconds": 2.12,
    "requests": 24,
    "ok": 24,
    "errors": 0,
    "errorRatePct": 0,
    "rps": 11.3,
    "throughputMiBs": 0.52,
    "statuses": {
      "200": 24
    },
    "errorSamples": {},
    "perPath": {
      "/?cb=1": {
        "requests": 4,
        "errors": 0
      },
      "/healthz": {
        "requests": 2,
        "errors": 0
      },
      "/media/2/0df6cda728847c64-400.webp": {
        "requests": 3,
        "errors": 0
      },
      "/p/botol-ester?cb=1": {
        "requests": 6,
        "errors": 0
      },
      "/produk?cb=1": {
        "requests": 8,
        "errors": 0
      },
      "/static/css/site.css": {
        "requests": 1,
        "errors": 0
      }
    },
    "latencyMs": {
      "avg": 172.1,
      "p50": 89.8,
      "p75": 151.7,
      "p90": 319.9,
      "p95": 600.4,
      "p99": 846.1,
      "max": 846.1
    },
    "ttfbMs": {
      "avg": 145.9,
      "p50": 75.2,
      "p90": 275.1,
      "p95": 572.5,
      "p99": 823.9,
      "max": 823.9
    }
  },
  "stages": [
    {
      "concurrency": 3,
      "seconds": 4.07,
      "requests": 67,
      "ok": 67,
      "errors": 0,
      "errorRatePct": 0,
      "rps": 16.5,
      "throughputMiBs": 0.69,
      "statuses": {
        "200": 67
      },
      "errorSamples": {},
      "perPath": {
        "/?cb=1": {
          "requests": 27,
          "errors": 0
        },
        "/healthz": {
          "requests": 7,
          "errors": 0
        },
        "/media/2/0df6cda728847c64-400.webp": {
          "requests": 7,
          "errors": 0
        },
        "/p/botol-ester?cb=1": {
          "requests": 13,
          "errors": 0
        },
        "/produk?cb=1": {
          "requests": 9,
          "errors": 0
        },
        "/static/css/site.css": {
          "requests": 4,
          "errors": 0
        }
      },
      "latencyMs": {
        "avg": 181.4,
        "p50": 123.9,
        "p75": 188.9,
        "p90": 401.1,
        "p95": 484.3,
        "p99": 700.2,
        "max": 700.2
      },
      "ttfbMs": {
        "avg": 137.5,
        "p50": 86.8,
        "p90": 321.8,
        "p95": 401.1,
        "p99": 666,
        "max": 666
      }
    },
    {
      "concurrency": 5,
      "seconds": 5.13,
      "requests": 141,
      "ok": 141,
      "errors": 0,
      "errorRatePct": 0,
      "rps": 27.5,
      "throughputMiBs": 1.22,
      "statuses": {
        "200": 141
      },
      "errorSamples": {},
      "perPath": {
        "/?cb=1": {
          "requests": 51,
          "errors": 0
        },
        "/healthz": {
          "requests": 13,
          "errors": 0
        },
        "/media/2/0df6cda728847c64-400.webp": {
          "requests": 20,
          "errors": 0
        },
        "/p/botol-ester?cb=1": {
          "requests": 8,
          "errors": 0
        },
        "/produk?cb=1": {
          "requests": 33,
          "errors": 0
        },
        "/static/css/site.css": {
          "requests": 16,
          "errors": 0
        }
      },
      "latencyMs": {
        "avg": 180.4,
        "p50": 135.2,
        "p75": 170.4,
        "p90": 222.4,
        "p95": 299.2,
        "p99": 1308.6,
        "max": 1314.2
      },
      "ttfbMs": {
        "avg": 148.2,
        "p50": 107.6,
        "p90": 192.4,
        "p95": 255,
        "p99": 1285.3,
        "max": 1292.9
      }
    },
    {
      "concurrency": 10,
      "seconds": 5.19,
      "requests": 65,
      "ok": 65,
      "errors": 0,
      "errorRatePct": 0,
      "rps": 12.5,
      "throughputMiBs": 0.49,
      "statuses": {
        "200": 65
      },
      "errorSamples": {},
      "perPath": {
        "/?cb=1": {
          "requests": 20,
          "errors": 0
        },
        "/healthz": {
          "requests": 11,
          "errors": 0
        },
        "/media/2/0df6cda728847c64-400.webp": {
          "requests": 8,
          "errors": 0
        },
        "/p/botol-ester?cb=1": {
          "requests": 10,
          "errors": 0
        },
        "/produk?cb=1": {
          "requests": 13,
          "errors": 0
        },
        "/static/css/site.css": {
          "requests": 3,
          "errors": 0
        }
      },
      "latencyMs": {
        "avg": 798.9,
        "p50": 612.6,
        "p75": 1233.2,
        "p90": 1459.9,
        "p95": 2138.7,
        "p99": 2139.3,
        "max": 2139.3
      },
      "ttfbMs": {
        "avg": 410.8,
        "p50": 228.4,
        "p90": 1233.2,
        "p95": 1252.1,
        "p99": 1301.6,
        "max": 1301.6
      }
    }
  ],
  "finishedAt": "2026-12-24T00:05:22Z"
}
~~~~

### `live-prod-cf-cached.json`

~~~~json
{
  "label": "phase1-live-cf-cached",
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
  "startedAt": "2026-12-24T00:04:49Z",
  "warmup": {
    "concurrency": 2,
    "seconds": 2.28,
    "requests": 25,
    "ok": 25,
    "errors": 0,
    "errorRatePct": 0,
    "rps": 10.9,
    "throughputMiBs": 0.53,
    "statuses": {
      "200": 25
    },
    "errorSamples": {},
    "perPath": {
      "/": {
        "requests": 4,
        "errors": 0
      },
      "/healthz": {
        "requests": 3,
        "errors": 0
      },
      "/media/2/0df6cda728847c64-400.webp": {
        "requests": 3,
        "errors": 0
      },
      "/p/botol-ester": {
        "requests": 1,
        "errors": 0
      },
      "/produk": {
        "requests": 11,
        "errors": 0
      },
      "/static/css/site.css": {
        "requests": 3,
        "errors": 0
      }
    },
    "latencyMs": {
      "avg": 173,
      "p50": 170.7,
      "p75": 225.8,
      "p90": 315.5,
      "p95": 424.8,
      "p99": 450.7,
      "max": 450.7
    },
    "ttfbMs": {
      "avg": 126.9,
      "p50": 66.5,
      "p90": 314.9,
      "p95": 422.8,
      "p99": 424.8,
      "max": 424.8
    }
  },
  "stages": [
    {
      "concurrency": 3,
      "seconds": 4.05,
      "requests": 166,
      "ok": 166,
      "errors": 0,
      "errorRatePct": 0,
      "rps": 41,
      "throughputMiBs": 1.96,
      "statuses": {
        "200": 166
      },
      "errorSamples": {},
      "perPath": {
        "/": {
          "requests": 53,
          "errors": 0
        },
        "/healthz": {
          "requests": 13,
          "errors": 0
        },
        "/media/2/0df6cda728847c64-400.webp": {
          "requests": 15,
          "errors": 0
        },
        "/p/botol-ester": {
          "requests": 22,
          "errors": 0
        },
        "/produk": {
          "requests": 46,
          "errors": 0
        },
        "/static/css/site.css": {
          "requests": 17,
          "errors": 0
        }
      },
      "latencyMs": {
        "avg": 72.9,
        "p50": 65.1,
        "p75": 77.7,
        "p90": 96.4,
        "p95": 109.2,
        "p99": 260.9,
        "max": 260.9
      },
      "ttfbMs": {
        "avg": 54.4,
        "p50": 48.4,
        "p90": 75.5,
        "p95": 82.9,
        "p99": 183,
        "max": 183
      }
    },
    {
      "concurrency": 5,
      "seconds": 5.07,
      "requests": 209,
      "ok": 209,
      "errors": 0,
      "errorRatePct": 0,
      "rps": 41.2,
      "throughputMiBs": 2.04,
      "statuses": {
        "200": 209
      },
      "errorSamples": {},
      "perPath": {
        "/": {
          "requests": 59,
          "errors": 0
        },
        "/healthz": {
          "requests": 17,
          "errors": 0
        },
        "/media/2/0df6cda728847c64-400.webp": {
          "requests": 13,
          "errors": 0
        },
        "/p/botol-ester": {
          "requests": 34,
          "errors": 0
        },
        "/produk": {
          "requests": 59,
          "errors": 0
        },
        "/static/css/site.css": {
          "requests": 27,
          "errors": 0
        }
      },
      "latencyMs": {
        "avg": 120.7,
        "p50": 106.9,
        "p75": 134.3,
        "p90": 176.6,
        "p95": 274,
        "p99": 362.6,
        "max": 379.2
      },
      "ttfbMs": {
        "avg": 94.4,
        "p50": 80.5,
        "p90": 150.3,
        "p95": 229.4,
        "p99": 349.8,
        "max": 370.9
      }
    },
    {
      "concurrency": 10,
      "seconds": 5.37,
      "requests": 201,
      "ok": 201,
      "errors": 0,
      "errorRatePct": 0,
      "rps": 37.4,
      "throughputMiBs": 1.75,
      "statuses": {
        "200": 201
      },
      "errorSamples": {},
      "perPath": {
        "/": {
          "requests": 64,
          "errors": 0
        },
        "/healthz": {
          "requests": 22,
          "errors": 0
        },
        "/media/2/0df6cda728847c64-400.webp": {
          "requests": 14,
          "errors": 0
        },
        "/p/botol-ester": {
          "requests": 28,
          "errors": 0
        },
        "/produk": {
          "requests": 51,
          "errors": 0
        },
        "/static/css/site.css": {
          "requests": 22,
          "errors": 0
        }
      },
      "latencyMs": {
        "avg": 267.1,
        "p50": 247.6,
        "p75": 288.5,
        "p90": 408,
        "p95": 770.3,
        "p99": 827.4,
        "max": 953.3
      },
      "ttfbMs": {
        "avg": 166.2,
        "p50": 147.9,
        "p90": 238.2,
        "p95": 270.3,
        "p99": 782.7,
        "max": 880.4
      }
    }
  ],
  "finishedAt": "2026-12-24T00:05:06Z"
}
~~~~

### `live-prod-faris-app-cache.json`

~~~~json
{
  "label": "phase1-faris-app-cache",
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
  "startedAt": "2026-12-24T00:06:28Z",
  "warmup": {
    "concurrency": 2,
    "seconds": 3.04,
    "requests": 112,
    "ok": 112,
    "errors": 0,
    "errorRatePct": 0,
    "rps": 36.9,
    "throughputMiBs": 1.65,
    "statuses": {
      "200": 112
    },
    "errorSamples": {},
    "perPath": {
      "/?cb=1": {
        "requests": 33,
        "errors": 0
      },
      "/healthz": {
        "requests": 8,
        "errors": 0
      },
      "/media/2/0df6cda728847c64-400.webp": {
        "requests": 16,
        "errors": 0
      },
      "/p/botol-ester?cb=1": {
        "requests": 18,
        "errors": 0
      },
      "/produk?cb=1": {
        "requests": 30,
        "errors": 0
      },
      "/static/css/site.css": {
        "requests": 7,
        "errors": 0
      }
    },
    "latencyMs": {
      "avg": 54,
      "p50": 42,
      "p75": 45.3,
      "p90": 51.4,
      "p95": 72.6,
      "p99": 439.3,
      "max": 753.4
    },
    "ttfbMs": {
      "avg": 51.8,
      "p50": 39.6,
      "p90": 48.7,
      "p95": 69,
      "p99": 436.1,
      "max": 751.8
    }
  },
  "stages": [
    {
      "concurrency": 5,
      "seconds": 5.03,
      "requests": 656,
      "ok": 656,
      "errors": 0,
      "errorRatePct": 0,
      "rps": 130.5,
      "throughputMiBs": 5.73,
      "statuses": {
        "200": 656
      },
      "errorSamples": {},
      "perPath": {
        "/?cb=1": {
          "requests": 195,
          "errors": 0
        },
        "/healthz": {
          "requests": 59,
          "errors": 0
        },
        "/media/2/0df6cda728847c64-400.webp": {
          "requests": 92,
          "errors": 0
        },
        "/p/botol-ester?cb=1": {
          "requests": 93,
          "errors": 0
        },
        "/produk?cb=1": {
          "requests": 152,
          "errors": 0
        },
        "/static/css/site.css": {
          "requests": 65,
          "errors": 0
        }
      },
      "latencyMs": {
        "avg": 38.2,
        "p50": 39.8,
        "p75": 42,
        "p90": 44,
        "p95": 53.1,
        "p99": 104.4,
        "max": 130.2
      },
      "ttfbMs": {
        "avg": 37.2,
        "p50": 39,
        "p90": 43.1,
        "p95": 51.8,
        "p99": 91.9,
        "max": 123.4
      }
    },
    {
      "concurrency": 10,
      "seconds": 5.04,
      "requests": 1148,
      "ok": 1148,
      "errors": 0,
      "errorRatePct": 0,
      "rps": 228,
      "throughputMiBs": 10.61,
      "statuses": {
        "200": 1148
      },
      "errorSamples": {},
      "perPath": {
        "/?cb=1": {
          "requests": 340,
          "errors": 0
        },
        "/healthz": {
          "requests": 102,
          "errors": 0
        },
        "/media/2/0df6cda728847c64-400.webp": {
          "requests": 117,
          "errors": 0
        },
        "/p/botol-ester?cb=1": {
          "requests": 162,
          "errors": 0
        },
        "/produk?cb=1": {
          "requests": 297,
          "errors": 0
        },
        "/static/css/site.css": {
          "requests": 130,
          "errors": 0
        }
      },
      "latencyMs": {
        "avg": 43.7,
        "p50": 39.3,
        "p75": 42.8,
        "p90": 48.5,
        "p95": 56.8,
        "p99": 339.6,
        "max": 680.7
      },
      "ttfbMs": {
        "avg": 42.9,
        "p50": 38.7,
        "p90": 46.8,
        "p95": 52.9,
        "p99": 338.3,
        "max": 679.8
      }
    },
    {
      "concurrency": 25,
      "seconds": 5.15,
      "requests": 1474,
      "ok": 1474,
      "errors": 0,
      "errorRatePct": 0,
      "rps": 286,
      "throughputMiBs": 12.9,
      "statuses": {
        "200": 1474
      },
      "errorSamples": {},
      "perPath": {
        "/?cb=1": {
          "requests": 446,
          "errors": 0
        },
        "/healthz": {
          "requests": 149,
          "errors": 0
        },
        "/media/2/0df6cda728847c64-400.webp": {
          "requests": 151,
          "errors": 0
        },
        "/p/botol-ester?cb=1": {
          "requests": 235,
          "errors": 0
        },
        "/produk?cb=1": {
          "requests": 344,
          "errors": 0
        },
        "/static/css/site.css": {
          "requests": 149,
          "errors": 0
        }
      },
      "latencyMs": {
        "avg": 85.3,
        "p50": 78.9,
        "p75": 117.3,
        "p90": 152.5,
        "p95": 168.2,
        "p99": 190.4,
        "max": 396.8
      },
      "ttfbMs": {
        "avg": 67.6,
        "p50": 65,
        "p90": 107.5,
        "p95": 131.2,
        "p99": 153.9,
        "max": 395.4
      }
    }
  ],
  "finishedAt": "2026-12-24T00:06:47Z"
}
~~~~

### `live-prod-faris-cf-cached.json`

~~~~json
{
  "label": "phase1-faris-cf-cached",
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
  "startedAt": "2026-12-24T00:06:10Z",
  "warmup": {
    "concurrency": 2,
    "seconds": 3.03,
    "requests": 227,
    "ok": 227,
    "errors": 0,
    "errorRatePct": 0,
    "rps": 75,
    "throughputMiBs": 3.29,
    "statuses": {
      "200": 227
    },
    "errorSamples": {},
    "perPath": {
      "/": {
        "requests": 71,
        "errors": 0
      },
      "/healthz": {
        "requests": 18,
        "errors": 0
      },
      "/media/2/0df6cda728847c64-400.webp": {
        "requests": 33,
        "errors": 0
      },
      "/p/botol-ester": {
        "requests": 33,
        "errors": 0
      },
      "/produk": {
        "requests": 53,
        "errors": 0
      },
      "/static/css/site.css": {
        "requests": 19,
        "errors": 0
      }
    },
    "latencyMs": {
      "avg": 26.6,
      "p50": 21.6,
      "p75": 23.3,
      "p90": 33.6,
      "p95": 35.2,
      "p99": 164.9,
      "max": 419.3
    },
    "ttfbMs": {
      "avg": 24.9,
      "p50": 19.6,
      "p90": 30.8,
      "p95": 35.2,
      "p99": 162.5,
      "max": 419.2
    }
  },
  "stages": [
    {
      "concurrency": 5,
      "seconds": 5.02,
      "requests": 1067,
      "ok": 1067,
      "errors": 0,
      "errorRatePct": 0,
      "rps": 212.8,
      "throughputMiBs": 9.42,
      "statuses": {
        "200": 1067
      },
      "errorSamples": {},
      "perPath": {
        "/": {
          "requests": 313,
          "errors": 0
        },
        "/healthz": {
          "requests": 122,
          "errors": 0
        },
        "/media/2/0df6cda728847c64-400.webp": {
          "requests": 108,
          "errors": 0
        },
        "/p/botol-ester": {
          "requests": 177,
          "errors": 0
        },
        "/produk": {
          "requests": 236,
          "errors": 0
        },
        "/static/css/site.css": {
          "requests": 111,
          "errors": 0
        }
      },
      "latencyMs": {
        "avg": 23.4,
        "p50": 21.2,
        "p75": 22,
        "p90": 34.3,
        "p95": 35.6,
        "p99": 70.1,
        "max": 91.7
      },
      "ttfbMs": {
        "avg": 22.7,
        "p50": 20.4,
        "p90": 34.2,
        "p95": 35.5,
        "p99": 56.7,
        "max": 91.7
      }
    },
    {
      "concurrency": 10,
      "seconds": 5.09,
      "requests": 979,
      "ok": 979,
      "errors": 0,
      "errorRatePct": 0,
      "rps": 192.5,
      "throughputMiBs": 8.67,
      "statuses": {
        "200": 979
      },
      "errorSamples": {},
      "perPath": {
        "/": {
          "requests": 294,
          "errors": 0
        },
        "/healthz": {
          "requests": 109,
          "errors": 0
        },
        "/media/2/0df6cda728847c64-400.webp": {
          "requests": 99,
          "errors": 0
        },
        "/p/botol-ester": {
          "requests": 136,
          "errors": 0
        },
        "/produk": {
          "requests": 248,
          "errors": 0
        },
        "/static/css/site.css": {
          "requests": 93,
          "errors": 0
        }
      },
      "latencyMs": {
        "avg": 51.9,
        "p50": 23.4,
        "p75": 65,
        "p90": 126.4,
        "p95": 145.1,
        "p99": 227.6,
        "max": 529.7
      },
      "ttfbMs": {
        "avg": 37.8,
        "p50": 22.7,
        "p90": 71.4,
        "p95": 93,
        "p99": 223.8,
        "max": 506.1
      }
    },
    {
      "concurrency": 25,
      "seconds": 5.06,
      "requests": 513,
      "ok": 513,
      "errors": 0,
      "errorRatePct": 0,
      "rps": 101.3,
      "throughputMiBs": 4.72,
      "statuses": {
        "200": 513
      },
      "errorSamples": {},
      "perPath": {
        "/": {
          "requests": 162,
          "errors": 0
        },
        "/healthz": {
          "requests": 50,
          "errors": 0
        },
        "/media/2/0df6cda728847c64-400.webp": {
          "requests": 43,
          "errors": 0
        },
        "/p/botol-ester": {
          "requests": 75,
          "errors": 0
        },
        "/produk": {
          "requests": 126,
          "errors": 0
        },
        "/static/css/site.css": {
          "requests": 57,
          "errors": 0
        }
      },
      "latencyMs": {
        "avg": 246.5,
        "p50": 31.7,
        "p75": 98.2,
        "p90": 138.5,
        "p95": 177.4,
        "p99": 4018.3,
        "max": 4018.6
      },
      "ttfbMs": {
        "avg": 40.3,
        "p50": 25.1,
        "p90": 78.2,
        "p95": 106.9,
        "p99": 120.6,
        "max": 647.1
      }
    }
  ],
  "finishedAt": "2026-12-24T00:06:28Z"
}
~~~~

### `live-prod-faris-origin-render.json`

~~~~json
{
  "label": "phase1-faris-origin-render",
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
  "startedAt": "2026-12-24T00:06:47Z",
  "warmup": {
    "concurrency": 2,
    "seconds": 3.71,
    "requests": 10,
    "ok": 10,
    "errors": 0,
    "errorRatePct": 0,
    "rps": 2.7,
    "throughputMiBs": 0.14,
    "statuses": {
      "200": 10
    },
    "errorSamples": {},
    "perPath": {
      "/?cb=1": {
        "requests": 2,
        "errors": 0
      },
      "/media/2/0df6cda728847c64-400.webp": {
        "requests": 1,
        "errors": 0
      },
      "/p/botol-ester?cb=1": {
        "requests": 3,
        "errors": 0
      },
      "/produk?cb=1": {
        "requests": 2,
        "errors": 0
      },
      "/static/css/site.css": {
        "requests": 2,
        "errors": 0
      }
    },
    "latencyMs": {
      "avg": 696.1,
      "p50": 711.1,
      "p75": 1039.2,
      "p90": 1043.1,
      "p95": 1047.3,
      "p99": 1047.3,
      "max": 1047.3
    },
    "ttfbMs": {
      "avg": 326,
      "p50": 336.2,
      "p90": 589.5,
      "p95": 711,
      "p99": 711,
      "max": 711
    }
  },
  "stages": [
    {
      "concurrency": 5,
      "seconds": 5.05,
      "requests": 538,
      "ok": 538,
      "errors": 0,
      "errorRatePct": 0,
      "rps": 106.5,
      "throughputMiBs": 4.93,
      "statuses": {
        "200": 538
      },
      "errorSamples": {},
      "perPath": {
        "/?cb=1": {
          "requests": 167,
          "errors": 0
        },
        "/healthz": {
          "requests": 57,
          "errors": 0
        },
        "/media/2/0df6cda728847c64-400.webp": {
          "requests": 43,
          "errors": 0
        },
        "/p/botol-ester?cb=1": {
          "requests": 82,
          "errors": 0
        },
        "/produk?cb=1": {
          "requests": 122,
          "errors": 0
        },
        "/static/css/site.css": {
          "requests": 67,
          "errors": 0
        }
      },
      "latencyMs": {
        "avg": 46.8,
        "p50": 45.3,
        "p75": 50.9,
        "p90": 60.3,
        "p95": 66.2,
        "p99": 146.7,
        "max": 417.3
      },
      "ttfbMs": {
        "avg": 45.5,
        "p50": 44,
        "p90": 56.7,
        "p95": 63.8,
        "p99": 143,
        "max": 415.7
      }
    },
    {
      "concurrency": 10,
      "seconds": 5.06,
      "requests": 876,
      "ok": 876,
      "errors": 0,
      "errorRatePct": 0,
      "rps": 173.1,
      "throughputMiBs": 7.88,
      "statuses": {
        "200": 876
      },
      "errorSamples": {},
      "perPath": {
        "/?cb=1": {
          "requests": 269,
          "errors": 0
        },
        "/healthz": {
          "requests": 84,
          "errors": 0
        },
        "/media/2/0df6cda728847c64-400.webp": {
          "requests": 88,
          "errors": 0
        },
        "/p/botol-ester?cb=1": {
          "requests": 138,
          "errors": 0
        },
        "/produk?cb=1": {
          "requests": 208,
          "errors": 0
        },
        "/static/css/site.css": {
          "requests": 89,
          "errors": 0
        }
      },
      "latencyMs": {
        "avg": 57.4,
        "p50": 58.8,
        "p75": 71.7,
        "p90": 83.4,
        "p95": 90.8,
        "p99": 107.1,
        "max": 394
      },
      "ttfbMs": {
        "avg": 56.1,
        "p50": 57.7,
        "p90": 82.4,
        "p95": 88.8,
        "p99": 103.4,
        "max": 393.4
      }
    }
  ],
  "finishedAt": "2026-12-24T00:07:00Z"
}
~~~~

### `live-prod-origin-render.json`

~~~~json
{
  "label": "phase1-live-origin-render",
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
  "startedAt": "2026-12-24T00:05:22Z",
  "warmup": {
    "concurrency": 2,
    "seconds": 2.05,
    "requests": 19,
    "ok": 19,
    "errors": 0,
    "errorRatePct": 0,
    "rps": 9.3,
    "throughputMiBs": 0.44,
    "statuses": {
      "200": 19
    },
    "errorSamples": {},
    "perPath": {
      "/?cb=1": {
        "requests": 6,
        "errors": 0
      },
      "/healthz": {
        "requests": 2,
        "errors": 0
      },
      "/media/2/0df6cda728847c64-400.webp": {
        "requests": 1,
        "errors": 0
      },
      "/p/botol-ester?cb=1": {
        "requests": 3,
        "errors": 0
      },
      "/produk?cb=1": {
        "requests": 7,
        "errors": 0
      }
    },
    "latencyMs": {
      "avg": 215.2,
      "p50": 206.2,
      "p75": 248,
      "p90": 417.2,
      "p95": 457,
      "p99": 457,
      "max": 457
    },
    "ttfbMs": {
      "avg": 150.8,
      "p50": 90.4,
      "p90": 391.6,
      "p95": 417.1,
      "p99": 417.1,
      "max": 417.1
    }
  },
  "stages": [
    {
      "concurrency": 3,
      "seconds": 4.1,
      "requests": 109,
      "ok": 109,
      "errors": 0,
      "errorRatePct": 0,
      "rps": 26.6,
      "throughputMiBs": 1.28,
      "statuses": {
        "200": 109
      },
      "errorSamples": {},
      "perPath": {
        "/?cb=1": {
          "requests": 34,
          "errors": 0
        },
        "/healthz": {
          "requests": 8,
          "errors": 0
        },
        "/media/2/0df6cda728847c64-400.webp": {
          "requests": 8,
          "errors": 0
        },
        "/p/botol-ester?cb=1": {
          "requests": 21,
          "errors": 0
        },
        "/produk?cb=1": {
          "requests": 24,
          "errors": 0
        },
        "/static/css/site.css": {
          "requests": 14,
          "errors": 0
        }
      },
      "latencyMs": {
        "avg": 111.8,
        "p50": 104.6,
        "p75": 132.2,
        "p90": 148.2,
        "p95": 202.3,
        "p99": 268.2,
        "max": 293.6
      },
      "ttfbMs": {
        "avg": 85.8,
        "p50": 74.9,
        "p90": 115.8,
        "p95": 182.4,
        "p99": 227.9,
        "max": 268.2
      }
    },
    {
      "concurrency": 5,
      "seconds": 5.06,
      "requests": 172,
      "ok": 172,
      "errors": 0,
      "errorRatePct": 0,
      "rps": 34,
      "throughputMiBs": 1.62,
      "statuses": {
        "200": 172
      },
      "errorSamples": {},
      "perPath": {
        "/?cb=1": {
          "requests": 60,
          "errors": 0
        },
        "/healthz": {
          "requests": 16,
          "errors": 0
        },
        "/media/2/0df6cda728847c64-400.webp": {
          "requests": 14,
          "errors": 0
        },
        "/p/botol-ester?cb=1": {
          "requests": 16,
          "errors": 0
        },
        "/produk?cb=1": {
          "requests": 49,
          "errors": 0
        },
        "/static/css/site.css": {
          "requests": 17,
          "errors": 0
        }
      },
      "latencyMs": {
        "avg": 146.6,
        "p50": 124.5,
        "p75": 146.2,
        "p90": 184.2,
        "p95": 206.7,
        "p99": 806,
        "max": 870.4
      },
      "ttfbMs": {
        "avg": 123.9,
        "p50": 101.4,
        "p90": 160.6,
        "p95": 179.6,
        "p99": 782.8,
        "max": 829.5
      }
    },
    {
      "concurrency": 10,
      "seconds": 5.14,
      "requests": 174,
      "ok": 174,
      "errors": 0,
      "errorRatePct": 0,
      "rps": 33.8,
      "throughputMiBs": 1.58,
      "statuses": {
        "200": 174
      },
      "errorSamples": {},
      "perPath": {
        "/?cb=1": {
          "requests": 57,
          "errors": 0
        },
        "/healthz": {
          "requests": 15,
          "errors": 0
        },
        "/media/2/0df6cda728847c64-400.webp": {
          "requests": 16,
          "errors": 0
        },
        "/p/botol-ester?cb=1": {
          "requests": 26,
          "errors": 0
        },
        "/produk?cb=1": {
          "requests": 42,
          "errors": 0
        },
        "/static/css/site.css": {
          "requests": 18,
          "errors": 0
        }
      },
      "latencyMs": {
        "avg": 294.5,
        "p50": 280.1,
        "p75": 354.8,
        "p90": 422.2,
        "p95": 647.1,
        "p99": 924.3,
        "max": 942.2
      },
      "ttfbMs": {
        "avg": 171,
        "p50": 158.9,
        "p90": 243.8,
        "p95": 263.8,
        "p99": 646.8,
        "max": 731.5
      }
    }
  ],
  "finishedAt": "2026-12-24T00:05:38Z"
}
~~~~

### `local-admin-bench-after.json`

~~~~json
{
  "description": "Phase 0 baseline benchmark of all admin GET/POST actions on a disposable loopback temp DB.",
  "info": {
    "runId": "T1HBA",
    "node": "v22.22.2",
    "args": {
      "reads": 15,
      "heavyReads": 5,
      "writes": 8,
      "importRows": 100,
      "out": "docs/load-tests/2026-12-24-phase1-origin-cache/raw/local-admin-bench-after.json",
      "keep": false,
      "binary": "",
      "tmpDir": "",
      "externalBaseUrl": "",
      "cleanup": false,
      "qrSlug": "botol-minum-termos-500-ml"
    },
    "startedAt": "2026-12-24T00:09:47.494Z",
    "baseUrl": "http://127.0.0.1:46689",
    "binary": "catalog dev",
    "gitHead": "b0edb96",
    "external": false,
    "reusedBinary": false,
    "loginCsrfPresent": true,
    "importJob": {
      "id": 11,
      "rows": 100,
      "polls": 2,
      "totalMs": 40.9,
      "done": true,
      "localPhoto": "/media/23/6abf15b2b7ef28e3-1200.webp"
    },
    "dbBytes": 438272,
    "mediaFiles": 259,
    "finishedAt": "2026-12-24T00:09:55.066Z",
    "serverWarningCount": 0
  },
  "scenarios": [
    {
      "name": "auth.login_page",
      "count": 5,
      "errors": 0,
      "statuses": {
        "200": 5
      },
      "totalMs": 10.3,
      "minMs": 1.01,
      "avgMs": 2.06,
      "p50Ms": 1.37,
      "p90Ms": 4.23,
      "p95Ms": 4.23,
      "p99Ms": 4.23,
      "maxMs": 4.23,
      "rps": 485.7,
      "avgBytes": 2031
    },
    {
      "name": "auth.login_bad_csrf",
      "count": 1,
      "errors": 0,
      "statuses": {
        "403": 1
      },
      "totalMs": 5.7,
      "minMs": 5.7,
      "avgMs": 5.7,
      "p50Ms": 5.7,
      "p90Ms": 5.7,
      "p95Ms": 5.7,
      "p99Ms": 5.7,
      "maxMs": 5.7,
      "rps": 175.3,
      "avgBytes": 2153
    },
    {
      "name": "auth.login_wrong_password",
      "count": 1,
      "errors": 0,
      "statuses": {
        "401": 1
      },
      "totalMs": 33.8,
      "minMs": 33.82,
      "avgMs": 33.82,
      "p50Ms": 33.82,
      "p90Ms": 33.82,
      "p95Ms": 33.82,
      "p99Ms": 33.82,
      "maxMs": 33.82,
      "rps": 29.6,
      "avgBytes": 2136
    },
    {
      "name": "auth.login",
      "count": 4,
      "errors": 0,
      "statuses": {
        "303": 4
      },
      "totalMs": 120.6,
      "minMs": 28.81,
      "avgMs": 30.16,
      "p50Ms": 30.35,
      "p90Ms": 31.03,
      "p95Ms": 31.03,
      "p99Ms": 31.03,
      "maxMs": 31.03,
      "rps": 33.2,
      "avgBytes": 0
    },
    {
      "name": "dashboard",
      "count": 15,
      "errors": 0,
      "statuses": {
        "200": 15
      },
      "totalMs": 26.8,
      "minMs": 1.06,
      "avgMs": 1.79,
      "p50Ms": 1.63,
      "p90Ms": 2.71,
      "p95Ms": 2.89,
      "p99Ms": 2.89,
      "maxMs": 2.89,
      "rps": 560.1,
      "avgBytes": 20113
    },
    {
      "name": "dashboard.tab.produk",
      "count": 15,
      "errors": 0,
      "statuses": {
        "200": 15
      },
      "totalMs": 25,
      "minMs": 1.25,
      "avgMs": 1.66,
      "p50Ms": 1.62,
      "p90Ms": 2.31,
      "p95Ms": 2.48,
      "p99Ms": 2.48,
      "maxMs": 2.48,
      "rps": 601.1,
      "avgBytes": 56929
    },
    {
      "name": "dashboard.tab.produk.search",
      "count": 15,
      "errors": 0,
      "statuses": {
        "200": 15
      },
      "totalMs": 16.5,
      "minMs": 0.82,
      "avgMs": 1.1,
      "p50Ms": 1.14,
      "p90Ms": 1.35,
      "p95Ms": 1.54,
      "p99Ms": 1.54,
      "maxMs": 1.54,
      "rps": 910.9,
      "avgBytes": 16474
    },
    {
      "name": "dashboard.tab.produk.new",
      "count": 15,
      "errors": 0,
      "statuses": {
        "200": 15
      },
      "totalMs": 10.7,
      "minMs": 0.53,
      "avgMs": 0.72,
      "p50Ms": 0.7,
      "p90Ms": 0.96,
      "p95Ms": 0.97,
      "p99Ms": 0.97,
      "maxMs": 0.97,
      "rps": 1396,
      "avgBytes": 18768
    },
    {
      "name": "dashboard.tab.produk.edit",
      "count": 15,
      "errors": 0,
      "statuses": {
        "200": 15
      },
      "totalMs": 16.3,
      "minMs": 0.8,
      "avgMs": 1.09,
      "p50Ms": 0.95,
      "p90Ms": 1.61,
      "p95Ms": 1.61,
      "p99Ms": 1.61,
      "maxMs": 1.61,
      "rps": 919.3,
      "avgBytes": 39794
    },
    {
      "name": "dashboard.tab.kategori",
      "count": 15,
      "errors": 0,
      "statuses": {
        "200": 15
      },
      "totalMs": 14.5,
      "minMs": 0.75,
      "avgMs": 0.97,
      "p50Ms": 0.86,
      "p90Ms": 1.39,
      "p95Ms": 1.66,
      "p99Ms": 1.66,
      "maxMs": 1.66,
      "rps": 1031,
      "avgBytes": 41750
    },
    {
      "name": "dashboard.tab.pengaturan",
      "count": 15,
      "errors": 0,
      "statuses": {
        "200": 15
      },
      "totalMs": 33.6,
      "minMs": 1.42,
      "avgMs": 2.24,
      "p50Ms": 2.21,
      "p90Ms": 2.79,
      "p95Ms": 3.35,
      "p99Ms": 3.35,
      "maxMs": 3.35,
      "rps": 446.5,
      "avgBytes": 73521
    },
    {
      "name": "dashboard.tab.impor_ekspor",
      "count": 15,
      "errors": 0,
      "statuses": {
        "200": 15
      },
      "totalMs": 13.5,
      "minMs": 0.56,
      "avgMs": 0.9,
      "p50Ms": 0.72,
      "p90Ms": 1.31,
      "p95Ms": 2.07,
      "p99Ms": 2.07,
      "maxMs": 2.07,
      "rps": 1111.1,
      "avgBytes": 14368
    },
    {
      "name": "dashboard.tab.impor_riwayat",
      "count": 15,
      "errors": 0,
      "statuses": {
        "200": 15
      },
      "totalMs": 9.7,
      "minMs": 0.51,
      "avgMs": 0.65,
      "p50Ms": 0.6,
      "p90Ms": 0.9,
      "p95Ms": 1.03,
      "p99Ms": 1.03,
      "maxMs": 1.03,
      "rps": 1543.6,
      "avgBytes": 7783
    },
    {
      "name": "dashboard.tab.impor_riwayat_live",
      "count": 15,
      "errors": 0,
      "statuses": {
        "200": 15
      },
      "totalMs": 8.6,
      "minMs": 0.45,
      "avgMs": 0.58,
      "p50Ms": 0.51,
      "p90Ms": 0.72,
      "p95Ms": 1.1,
      "p99Ms": 1.1,
      "maxMs": 1.1,
      "rps": 1737.4,
      "avgBytes": 956
    },
    {
      "name": "dashboard.tab.analitik.7d",
      "count": 15,
      "errors": 0,
      "statuses": {
        "200": 15
      },
      "totalMs": 10.8,
      "minMs": 0.58,
      "avgMs": 0.72,
      "p50Ms": 0.68,
      "p90Ms": 0.96,
      "p95Ms": 1.13,
      "p99Ms": 1.13,
      "maxMs": 1.13,
      "rps": 1388.2,
      "avgBytes": 12160
    },
    {
      "name": "dashboard.tab.analitik.30d",
      "count": 15,
      "errors": 0,
      "statuses": {
        "200": 15
      },
      "totalMs": 12.2,
      "minMs": 0.57,
      "avgMs": 0.81,
      "p50Ms": 0.83,
      "p90Ms": 1.08,
      "p95Ms": 1.09,
      "p99Ms": 1.09,
      "maxMs": 1.09,
      "rps": 1230.7,
      "avgBytes": 12163
    },
    {
      "name": "dashboard.tab.analitik.all",
      "count": 15,
      "errors": 0,
      "statuses": {
        "200": 15
      },
      "totalMs": 11.7,
      "minMs": 0.59,
      "avgMs": 0.78,
      "p50Ms": 0.74,
      "p90Ms": 0.95,
      "p95Ms": 1.39,
      "p99Ms": 1.39,
      "maxMs": 1.39,
      "rps": 1285.7,
      "avgBytes": 12131
    },
    {
      "name": "export.csv",
      "count": 5,
      "errors": 0,
      "statuses": {
        "200": 5
      },
      "totalMs": 6.9,
      "minMs": 1.02,
      "avgMs": 1.38,
      "p50Ms": 1.39,
      "p90Ms": 1.67,
      "p95Ms": 1.67,
      "p99Ms": 1.67,
      "maxMs": 1.67,
      "rps": 726.9,
      "avgBytes": 15533
    },
    {
      "name": "export.xlsx",
      "count": 5,
      "errors": 0,
      "statuses": {
        "200": 5
      },
      "totalMs": 32.4,
      "minMs": 5.85,
      "avgMs": 6.49,
      "p50Ms": 6.64,
      "p90Ms": 6.78,
      "p95Ms": 6.78,
      "p99Ms": 6.78,
      "maxMs": 6.78,
      "rps": 154.2,
      "avgBytes": 16372
    },
    {
      "name": "analytics.csv",
      "count": 5,
      "errors": 0,
      "statuses": {
        "200": 5
      },
      "totalMs": 3.1,
      "minMs": 0.46,
      "avgMs": 0.61,
      "p50Ms": 0.59,
      "p90Ms": 0.81,
      "p95Ms": 0.81,
      "p99Ms": 0.81,
      "maxMs": 0.81,
      "rps": 1636.9,
      "avgBytes": 101
    },
    {
      "name": "qr.home.png",
      "count": 5,
      "errors": 0,
      "statuses": {
        "200": 5
      },
      "totalMs": 32.8,
      "minMs": 5.68,
      "avgMs": 6.56,
      "p50Ms": 6.45,
      "p90Ms": 8.12,
      "p95Ms": 8.12,
      "p99Ms": 8.12,
      "maxMs": 8.12,
      "rps": 152.4,
      "avgBytes": 874
    },
    {
      "name": "qr.home.svg",
      "count": 5,
      "errors": 0,
      "statuses": {
        "200": 5
      },
      "totalMs": 5.8,
      "minMs": 0.78,
      "avgMs": 1.16,
      "p50Ms": 1.23,
      "p90Ms": 1.75,
      "p95Ms": 1.75,
      "p99Ms": 1.75,
      "maxMs": 1.75,
      "rps": 862,
      "avgBytes": 6115
    },
    {
      "name": "qr.product.png",
      "count": 5,
      "errors": 0,
      "statuses": {
        "200": 5
      },
      "totalMs": 35.8,
      "minMs": 6.17,
      "avgMs": 7.16,
      "p50Ms": 7.24,
      "p90Ms": 7.89,
      "p95Ms": 7.89,
      "p99Ms": 7.89,
      "maxMs": 7.89,
      "rps": 139.6,
      "avgBytes": 974
    },
    {
      "name": "qr.product.svg",
      "count": 5,
      "errors": 0,
      "statuses": {
        "200": 5
      },
      "totalMs": 6.6,
      "minMs": 1,
      "avgMs": 1.31,
      "p50Ms": 1.21,
      "p90Ms": 1.84,
      "p95Ms": 1.84,
      "p99Ms": 1.84,
      "maxMs": 1.84,
      "rps": 761.8,
      "avgBytes": 7747
    },
    {
      "name": "product.create",
      "count": 8,
      "errors": 0,
      "statuses": {
        "303": 8
      },
      "totalMs": 9.6,
      "minMs": 0.75,
      "avgMs": 1.19,
      "p50Ms": 0.93,
      "p90Ms": 2.34,
      "p95Ms": 2.34,
      "p99Ms": 2.34,
      "maxMs": 2.34,
      "rps": 837.2,
      "avgBytes": 0
    },
    {
      "name": "product.update",
      "count": 8,
      "errors": 0,
      "statuses": {
        "303": 8
      },
      "totalMs": 9,
      "minMs": 0.9,
      "avgMs": 1.12,
      "p50Ms": 1.04,
      "p90Ms": 1.46,
      "p95Ms": 1.46,
      "p99Ms": 1.46,
      "maxMs": 1.46,
      "rps": 891.2,
      "avgBytes": 0
    },
    {
      "name": "product.toggle",
      "count": 8,
      "errors": 0,
      "statuses": {
        "303": 8
      },
      "totalMs": 6.3,
      "minMs": 0.57,
      "avgMs": 0.79,
      "p50Ms": 0.73,
      "p90Ms": 1.1,
      "p95Ms": 1.1,
      "p99Ms": 1.1,
      "maxMs": 1.1,
      "rps": 1270.5,
      "avgBytes": 0
    },
    {
      "name": "product.duplicate",
      "count": 8,
      "errors": 0,
      "statuses": {
        "303": 8
      },
      "totalMs": 9.4,
      "minMs": 0.85,
      "avgMs": 1.17,
      "p50Ms": 0.97,
      "p90Ms": 1.97,
      "p95Ms": 1.97,
      "p99Ms": 1.97,
      "maxMs": 1.97,
      "rps": 854.3,
      "avgBytes": 0
    },
    {
      "name": "product.delete",
      "count": 16,
      "errors": 0,
      "statuses": {
        "303": 16
      },
      "totalMs": 12.9,
      "minMs": 0.67,
      "avgMs": 0.81,
      "p50Ms": 0.74,
      "p90Ms": 1.04,
      "p95Ms": 1.18,
      "p99Ms": 1.18,
      "maxMs": 1.18,
      "rps": 1240.6,
      "avgBytes": 0
    },
    {
      "name": "product.create_validation_fail",
      "count": 1,
      "errors": 0,
      "statuses": {
        "422": 1
      },
      "totalMs": 1.8,
      "minMs": 1.77,
      "avgMs": 1.77,
      "p50Ms": 1.77,
      "p90Ms": 1.77,
      "p95Ms": 1.77,
      "p99Ms": 1.77,
      "maxMs": 1.77,
      "rps": 564.8,
      "avgBytes": 23874
    },
    {
      "name": "product.bulk_delete",
      "count": 3,
      "errors": 0,
      "statuses": {
        "303": 3
      },
      "totalMs": 5.1,
      "minMs": 1.14,
      "avgMs": 1.7,
      "p50Ms": 1.71,
      "p90Ms": 2.24,
      "p95Ms": 2.24,
      "p99Ms": 2.24,
      "maxMs": 2.24,
      "rps": 589.7,
      "avgBytes": 0
    },
    {
      "name": "image.upload",
      "count": 3,
      "errors": 0,
      "statuses": {
        "303": 3
      },
      "totalMs": 629.2,
      "minMs": 209.22,
      "avgMs": 209.72,
      "p50Ms": 209.92,
      "p90Ms": 210.02,
      "p95Ms": 210.02,
      "p99Ms": 210.02,
      "maxMs": 210.02,
      "rps": 4.8,
      "avgBytes": 0
    },
    {
      "name": "image.primary",
      "count": 3,
      "errors": 0,
      "statuses": {
        "303": 3
      },
      "totalMs": 3,
      "minMs": 0.82,
      "avgMs": 1.01,
      "p50Ms": 1.05,
      "p90Ms": 1.15,
      "p95Ms": 1.15,
      "p99Ms": 1.15,
      "maxMs": 1.15,
      "rps": 993,
      "avgBytes": 0
    },
    {
      "name": "image.move",
      "count": 6,
      "errors": 0,
      "statuses": {
        "303": 6
      },
      "totalMs": 4.1,
      "minMs": 0.56,
      "avgMs": 0.69,
      "p50Ms": 0.62,
      "p90Ms": 0.88,
      "p95Ms": 0.88,
      "p99Ms": 0.88,
      "maxMs": 0.88,
      "rps": 1453.6,
      "avgBytes": 0
    },
    {
      "name": "image.alt",
      "count": 3,
      "errors": 0,
      "statuses": {
        "303": 3
      },
      "totalMs": 1.9,
      "minMs": 0.58,
      "avgMs": 0.63,
      "p50Ms": 0.65,
      "p90Ms": 0.66,
      "p95Ms": 0.66,
      "p99Ms": 0.66,
      "maxMs": 0.66,
      "rps": 1589.7,
      "avgBytes": 0
    },
    {
      "name": "image.delete",
      "count": 3,
      "errors": 0,
      "statuses": {
        "303": 3
      },
      "totalMs": 2,
      "minMs": 0.66,
      "avgMs": 0.67,
      "p50Ms": 0.66,
      "p90Ms": 0.69,
      "p95Ms": 0.69,
      "p99Ms": 0.69,
      "maxMs": 0.69,
      "rps": 1488.8,
      "avgBytes": 0
    },
    {
      "name": "category.create",
      "count": 8,
      "errors": 0,
      "statuses": {
        "303": 8
      },
      "totalMs": 5.2,
      "minMs": 0.53,
      "avgMs": 0.66,
      "p50Ms": 0.57,
      "p90Ms": 0.87,
      "p95Ms": 0.87,
      "p99Ms": 0.87,
      "maxMs": 0.87,
      "rps": 1525.5,
      "avgBytes": 0
    },
    {
      "name": "category.update",
      "count": 8,
      "errors": 0,
      "statuses": {
        "303": 8
      },
      "totalMs": 7.2,
      "minMs": 0.54,
      "avgMs": 0.9,
      "p50Ms": 0.59,
      "p90Ms": 2.24,
      "p95Ms": 2.24,
      "p99Ms": 2.24,
      "maxMs": 2.24,
      "rps": 1107.6,
      "avgBytes": 0
    },
    {
      "name": "category.move",
      "count": 16,
      "errors": 0,
      "statuses": {
        "303": 16
      },
      "totalMs": 13.6,
      "minMs": 0.58,
      "avgMs": 0.85,
      "p50Ms": 0.79,
      "p90Ms": 1.03,
      "p95Ms": 1.22,
      "p99Ms": 1.22,
      "maxMs": 1.22,
      "rps": 1176.9,
      "avgBytes": 0
    },
    {
      "name": "category.delete",
      "count": 10,
      "errors": 0,
      "statuses": {
        "303": 10
      },
      "totalMs": 6.8,
      "minMs": 0.48,
      "avgMs": 0.68,
      "p50Ms": 0.6,
      "p90Ms": 0.83,
      "p95Ms": 1.23,
      "p99Ms": 1.23,
      "maxMs": 1.23,
      "rps": 1466.3,
      "avgBytes": 0
    },
    {
      "name": "category.create_svg_upload",
      "count": 1,
      "errors": 0,
      "statuses": {
        "303": 1
      },
      "totalMs": 0.9,
      "minMs": 0.91,
      "avgMs": 0.91,
      "p50Ms": 0.91,
      "p90Ms": 0.91,
      "p95Ms": 0.91,
      "p99Ms": 0.91,
      "maxMs": 0.91,
      "rps": 1098.2,
      "avgBytes": 0
    },
    {
      "name": "category.update_svg_to_unicode",
      "count": 2,
      "errors": 0,
      "statuses": {
        "303": 2
      },
      "totalMs": 1.2,
      "minMs": 0.6,
      "avgMs": 0.61,
      "p50Ms": 0.6,
      "p90Ms": 0.63,
      "p95Ms": 0.63,
      "p99Ms": 0.63,
      "maxMs": 0.63,
      "rps": 1636.3,
      "avgBytes": 0
    },
    {
      "name": "category.create_svg_code",
      "count": 1,
      "errors": 0,
      "statuses": {
        "303": 1
      },
      "totalMs": 0.9,
      "minMs": 0.87,
      "avgMs": 0.87,
      "p50Ms": 0.87,
      "p90Ms": 0.87,
      "p95Ms": 0.87,
      "p99Ms": 0.87,
      "maxMs": 0.87,
      "rps": 1146.4,
      "avgBytes": 0
    },
    {
      "name": "settings.save",
      "count": 6,
      "errors": 0,
      "statuses": {
        "303": 6
      },
      "totalMs": 7.1,
      "minMs": 0.93,
      "avgMs": 1.18,
      "p50Ms": 0.95,
      "p90Ms": 1.54,
      "p95Ms": 1.54,
      "p99Ms": 1.54,
      "maxMs": 1.54,
      "rps": 848.2,
      "avgBytes": 0
    },
    {
      "name": "settings.save_with_uploads",
      "count": 3,
      "errors": 0,
      "statuses": {
        "303": 3
      },
      "totalMs": 369.7,
      "minMs": 120.71,
      "avgMs": 123.25,
      "p50Ms": 121.73,
      "p90Ms": 127.31,
      "p95Ms": 127.31,
      "p99Ms": 127.31,
      "maxMs": 127.31,
      "rps": 8.1,
      "avgBytes": 0
    },
    {
      "name": "settings.validation_fail",
      "count": 1,
      "errors": 0,
      "statuses": {
        "422": 1
      },
      "totalMs": 2.4,
      "minMs": 2.4,
      "avgMs": 2.4,
      "p50Ms": 2.4,
      "p90Ms": 2.4,
      "p95Ms": 2.4,
      "p99Ms": 2.4,
      "maxMs": 2.4,
      "rps": 416.3,
      "avgBytes": 84433
    },
    {
      "name": "settings.save_full",
      "count": 3,
      "errors": 0,
      "statuses": {
        "303": 3
      },
      "totalMs": 4,
      "minMs": 1.04,
      "avgMs": 1.33,
      "p50Ms": 1.27,
      "p90Ms": 1.67,
      "p95Ms": 1.67,
      "p99Ms": 1.67,
      "maxMs": 1.67,
      "rps": 753.3,
      "avgBytes": 0
    },
    {
      "name": "import.preview",
      "count": 1,
      "errors": 0,
      "statuses": {
        "200": 1
      },
      "totalMs": 7.7,
      "minMs": 7.67,
      "avgMs": 7.67,
      "p50Ms": 7.67,
      "p90Ms": 7.67,
      "p95Ms": 7.67,
      "p99Ms": 7.67,
      "maxMs": 7.67,
      "rps": 130.4,
      "avgBytes": 112264
    },
    {
      "name": "import.apply_request",
      "count": 1,
      "errors": 0,
      "statuses": {
        "303": 1
      },
      "totalMs": 10.6,
      "minMs": 10.59,
      "avgMs": 10.59,
      "p50Ms": 10.59,
      "p90Ms": 10.59,
      "p95Ms": 10.59,
      "p99Ms": 10.59,
      "maxMs": 10.59,
      "rps": 94.5,
      "avgBytes": 0
    },
    {
      "name": "import.job_poll",
      "count": 2,
      "errors": 0,
      "statuses": {
        "200": 2
      },
      "totalMs": 4.3,
      "minMs": 1.49,
      "avgMs": 2.16,
      "p50Ms": 1.49,
      "p90Ms": 2.83,
      "p95Ms": 2.83,
      "p99Ms": 2.83,
      "maxMs": 2.83,
      "rps": 463.4,
      "avgBytes": 20137
    },
    {
      "name": "import.apply_total",
      "count": 1,
      "errors": 0,
      "statuses": {
        "ok": 1
      },
      "totalMs": 40.9,
      "minMs": 40.85,
      "avgMs": 40.85,
      "p50Ms": 40.85,
      "p90Ms": 40.85,
      "p95Ms": 40.85,
      "p99Ms": 40.85,
      "maxMs": 40.85,
      "rps": 24.5,
      "avgBytes": 0
    },
    {
      "name": "import.job_page",
      "count": 5,
      "errors": 0,
      "statuses": {
        "200": 5
      },
      "totalMs": 7.6,
      "minMs": 1.21,
      "avgMs": 1.52,
      "p50Ms": 1.33,
      "p90Ms": 2.41,
      "p95Ms": 2.41,
      "p99Ms": 2.41,
      "maxMs": 2.41,
      "rps": 658.4,
      "avgBytes": 46248
    },
    {
      "name": "admin.dashboard.after_import",
      "count": 5,
      "errors": 0,
      "statuses": {
        "200": 5
      },
      "totalMs": 9,
      "minMs": 1.25,
      "avgMs": 1.79,
      "p50Ms": 1.96,
      "p90Ms": 2.36,
      "p95Ms": 2.36,
      "p99Ms": 2.36,
      "maxMs": 2.36,
      "rps": 558,
      "avgBytes": 19776
    },
    {
      "name": "export.csv.after_import",
      "count": 3,
      "errors": 0,
      "statuses": {
        "200": 3
      },
      "totalMs": 6.1,
      "minMs": 1.82,
      "avgMs": 2.02,
      "p50Ms": 1.99,
      "p90Ms": 2.25,
      "p95Ms": 2.25,
      "p99Ms": 2.25,
      "maxMs": 2.25,
      "rps": 495,
      "avgBytes": 27026
    },
    {
      "name": "export.xlsx.after_import",
      "count": 3,
      "errors": 0,
      "statuses": {
        "200": 3
      },
      "totalMs": 34.6,
      "minMs": 11.44,
      "avgMs": 11.52,
      "p50Ms": 11.56,
      "p90Ms": 11.58,
      "p95Ms": 11.58,
      "p99Ms": 11.58,
      "maxMs": 11.58,
      "rps": 86.8,
      "avgBytes": 26299
    },
    {
      "name": "dashboard.tab.impor_riwayat.after_import",
      "count": 5,
      "errors": 0,
      "statuses": {
        "200": 5
      },
      "totalMs": 5.4,
      "minMs": 0.77,
      "avgMs": 1.08,
      "p50Ms": 1.14,
      "p90Ms": 1.4,
      "p95Ms": 1.4,
      "p99Ms": 1.4,
      "maxMs": 1.4,
      "rps": 928.1,
      "avgBytes": 15540
    },
    {
      "name": "import.preview_invalid_rows",
      "count": 2,
      "errors": 0,
      "statuses": {
        "200": 2
      },
      "totalMs": 2,
      "minMs": 0.96,
      "avgMs": 1.01,
      "p50Ms": 0.96,
      "p90Ms": 1.07,
      "p95Ms": 1.07,
      "p99Ms": 1.07,
      "maxMs": 1.07,
      "rps": 985.6,
      "avgBytes": 11591
    },
    {
      "name": "auth.logout",
      "count": 3,
      "errors": 0,
      "statuses": {
        "303": 3
      },
      "totalMs": 3.2,
      "minMs": 0.86,
      "avgMs": 1.05,
      "p50Ms": 0.94,
      "p90Ms": 1.36,
      "p95Ms": 1.36,
      "p99Ms": 1.36,
      "maxMs": 1.36,
      "rps": 948.1,
      "avgBytes": 0
    },
    {
      "name": "auth.login_rate_limited",
      "count": 1,
      "errors": 0,
      "statuses": {
        "429": 1
      },
      "totalMs": 1.3,
      "minMs": 1.25,
      "avgMs": 1.25,
      "p50Ms": 1.25,
      "p90Ms": 1.25,
      "p95Ms": 1.25,
      "p99Ms": 1.25,
      "maxMs": 1.25,
      "rps": 797.4,
      "avgBytes": 2090
    }
  ],
  "issues": []
}
~~~~

### `local-microbench-after.txt`

~~~~text
goos: linux
goarch: amd64
pkg: citytop/internal/app
cpu: AMD Ryzen 5 7640HS w/ Radeon 760M Graphics     
BenchmarkCatalogHandlers/home-12       	   16312	     15132 ns/op	   60440 B/op	      36 allocs/op
BenchmarkCatalogHandlers/produk-12     	   15488	     15273 ns/op	   60439 B/op	      36 allocs/op
BenchmarkCatalogHandlers/pdp-12        	   18122	     13673 ns/op	   52253 B/op	      37 allocs/op
BenchmarkCatalogHandlersUncached/home-12         	     262	    893722 ns/op	  414404 B/op	    4176 allocs/op
BenchmarkCatalogHandlersUncached/produk-12       	     255	    971599 ns/op	  430008 B/op	    4681 allocs/op
BenchmarkCatalogHandlersUncached/pdp-12          	     273	    886612 ns/op	  308618 B/op	    4038 allocs/op
BenchmarkAdminHandlers/dashboard-12              	     318	    761292 ns/op	  200525 B/op	    2162 allocs/op
BenchmarkAdminHandlers/produk_list-12            	     247	    942415 ns/op	  371053 B/op	    4670 allocs/op
BenchmarkAdminHandlers/pengaturan-12             	     214	   1135511 ns/op	  564887 B/op	    6715 allocs/op
BenchmarkAdminHandlers/analitik-12               	     634	    345466 ns/op	  106809 B/op	    1017 allocs/op
BenchmarkSettingsAndTheme/settings_read-12       	   87566	      2565 ns/op	    4952 B/op	       4 allocs/op
BenchmarkSettingsAndTheme/branding_from_settings-12         	   22939	     10017 ns/op	   13213 B/op	      89 allocs/op
BenchmarkSettingsAndTheme/build_site-12                     	   19030	     12834 ns/op	   13630 B/op	     101 allocs/op
PASS
ok  	citytop/internal/app	4.569s
~~~~

### `microbench-vps-after.txt`

~~~~text
goos: linux
goarch: amd64
pkg: citytop/internal/app
cpu: Intel(R) Xeon(R) CPU E5-2680 v3 @ 2.50GHz
BenchmarkCatalogHandlers/home    	    3673	     77767 ns/op	   60366 B/op	      36 allocs/op
BenchmarkCatalogHandlers/produk  	    2668	     75276 ns/op	   60366 B/op	      36 allocs/op
BenchmarkCatalogHandlers/pdp     	    3211	     70265 ns/op	   52189 B/op	      37 allocs/op
BenchmarkCatalogHandlersUncached/home         	      72	   3399480 ns/op	  411861 B/op	    4171 allocs/op
BenchmarkCatalogHandlersUncached/produk       	      67	   3760038 ns/op	  427594 B/op	    4676 allocs/op
BenchmarkCatalogHandlersUncached/pdp          	      72	   3313963 ns/op	  302208 B/op	    4034 allocs/op
BenchmarkAdminHandlers/dashboard              	      80	   2881432 ns/op	  199619 B/op	    2160 allocs/op
BenchmarkAdminHandlers/produk_list            	      76	   3023884 ns/op	  369513 B/op	    4668 allocs/op
BenchmarkAdminHandlers/pengaturan             	      66	   3311201 ns/op	  561740 B/op	    6709 allocs/op
BenchmarkAdminHandlers/analitik               	     178	   1319539 ns/op	  106301 B/op	    1016 allocs/op
BenchmarkSettingsAndTheme/settings_read       	   20905	     11609 ns/op	    4952 B/op	       4 allocs/op
BenchmarkSettingsAndTheme/branding_from_settings         	    8282	     48103 ns/op	   13192 B/op	      89 allocs/op
BenchmarkSettingsAndTheme/build_site                     	    6525	     49676 ns/op	   13608 B/op	     101 allocs/op
PASS
~~~~

