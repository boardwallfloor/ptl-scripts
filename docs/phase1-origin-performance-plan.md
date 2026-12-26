# Phase 1 "big winner" origin performance plan — 2026-12-24

## Data-driven ranking (from Phase 0 / live VPS baselines)

| # | Opportunity | Evidence | Expected gain | Risk/effort | Decision |
| :-- | :--- | :--- | :--- | :--- | :--- |
| 1 | **In-process public HTML response cache** (home, `/produk`, `/c/*`, `/p/*`) with explicit invalidation on content mutations | Public pages re-render templates + SQLite on every origin miss; pprof: template walk ~36–37% CPU, SQLite ~13–17%; VPS home **7.43 ms/op**, `/produk` **4.39 ms**, PDP **3.47 ms**; loopback mixed ~130 rps; Cloudflare misses/bypass hit origin every time | Cached hits become memory copies (~13–15 µs locally, 60–70× faster in-process); large origin rps/CPU/headroom gain on cache misses/bypass/htmx-retry and absorbs traffic spikes | Medium; needs strict bypass for cookies/htmx/preview/no-store, bounded memory, invalidation via existing `CachePurger` | **Implement now** |
| 2 | **Settings snapshot cache in `store.Store`** + generation counter for theme cache | `Store.Settings()` on every request: local 30.6 µs / 400 allocs; VPS **140.6 µs** | ~12× cheaper settings read; less SQLite connection contention on every route (incl. admin write requests) | Low | **Implement now** |
| 3 | **Theme CSS cache + immutable versioned caching** | `branding.FromSettings` + CSS built per `/theme.css` request (VPS 45 µs + 13 KB allocs); URL already has `?v=<hash>` but served `no-store` | Cache CSS in memory; browsers/CDN cache versioned URL immutable (saves repeat origin work + RTTs) | Low | **Implement now** |
| 4 | **Batch N+1 relation loading** for product lists/related/export | `ListProducts` runs 1 image query per product; `AllProductsForExport` runs 2 queries per product; live VPS admin product list 4.08 ms / 5,687 allocs; scales with product count | 1 query per 400-product chunk for images/variants; faster listing/dashboard/export, fewer SQLite round-trips | Low–medium | **Implement now** |
| 5 | Async/batched `activity_logs` writes for admin auth routes | Every admin request synchronously inserts `activity_logs`; admin c=10 tail p95 671 ms, DB grows ~440 B/req | Lower admin concurrency tail + less DB growth | Medium (behavioral timing expectations/tests) | Next phase |
| 6 | Faster media/upload pipeline | Image upload **1,129 ms** VPS isolated / 1,286 ms live; settings uploads 533/617 ms; pure-Go WebP resize/encode dominates | Cuts multi-second admin upload stalls | Medium (quality/format tradeoffs) | Next phase |
| 7 | Cloudflare HTML edge TTL 10 s → 60 s + purge token | Earlier stress: HTML cached 212.6 rps vs 117.7 bypass at c=10 | Bigger edge hit ratio & less origin traffic | Scoped token created via Cloudflare MCP (`catalog-demo-zone-cache-purge-20261224`) | **Done 2026-12-24:** token stored as `CLOUDFLARE_CACHE_PURGE_TOKEN`, Ansible deployed `CF_PURGE_ENABLED=true`, rule TTL raised to 60 s; automatic purge verified end-to-end |
| 8 | SQLite reader pool / WAL tuning | Single `SetMaxOpenConns(1)` serializes reads/writes | Concurrency headroom for admin + catalog | Medium; revisit after N+1 + activity logging | Later phase |

## Implemented "big winner" project scope

**Origin response & render-data caching** — reduce repeat-origin work across every public page and remove per-request settings/query overhead:

1. **`internal/pagecache`**: bounded (512 entries / 8 MiB default, 512 KiB max entry, 5 min TTL safety) exact-URI cache for anonymous GET catalog pages.
   - Bypasses (never serves/depends on cached content): non-GET, any `Cookie`, `HX-Request`/`HX-History-Restore-Request`, `?preview=1`; static export mode.
   - Stores only `200` `text/html` with no `Set-Cookie` and no `Cache-Control: no-store`; preserves handler `Content-Type`, `Cache-Control`, `Vary`; diagnostic `X-Origin-Cache: HIT|MISS|BYPASS` header.
   - Explicit invalidation via existing `Admin.CachePurger.Trigger()` on successful content audits and import job row changes; also still forwards to Cloudflare purge worker when configured. Local invalidation is immediate and synchronous; memory copy fixed.
2. **`Store.Settings` cache**: merged defaults+DB snapshot cached with `sync.RWMutex`; callers receive a private copy; `SaveSettings`/`SeedDefaultSettings` increment generation and invalidate. Added `SettingsGeneration()`.
3. **Theme CSS cache**: cached `branding.CSSForSettings` keyed by settings generation; `GET /theme.css?v=<current-hash>` served `Cache-Control: public, max-age=31536000, immutable`; unversioned/mismatched version stays `no-store`.
4. **Batched relations**: `loadImagesBatch` and `loadVariantsBatch` (chunks of 400 IDs) used by `ListProducts`, `ListRelated`, `AllProductsForExport`; single-product paths unchanged.

### Validation plan

- `go test ./...` (new tests: pagecache bounds/TTL/bypass/no-store, app cache HIT/MISS/invalidate/theme CSS, store settings cache/batch loaders).
- `online-catalog-template/scripts/e2e.sh` full browser suite.
- Local microbenchmarks: compare cached hit, uncached render, admin handlers, settings read.
- Merge + deploy to live VPS (`ansible-playbook playbooks/site.yml -e catalog_rebuild=true -e catalog_version=<new>`).
- Re-run live VPS tests:
  - live VPS loopback load test mixed + admin read (before/after capacity),
  - live production cached vs cache-bypass query mix,
  - live production admin CRUD benchmark (confirm no regression; cleanup/restore afterward).
- Save raw data + README under `docs/load-tests/2026-12-24-phase1-origin-cache/` and record history/lessons.
