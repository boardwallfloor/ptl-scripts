# Phase 3 performance report — primary-only lazy OG + auto-batched import progress

Date: 2026-12-24 (WIB)  
Deploy: commit `1650b54`, live binary `catalog 1650b54-phase3-20261224` on `demo-catalog.boardwallfloor.cloud`  
Plan: [`performance-phase3-plan.md`](performance-phase3-plan.md) · Raw + runbook verification: [`load-tests/2026-12-24-phase3/README.md`](load-tests/2026-12-24-phase3/README.md)

## 1. What was requested

- OG images **only for the primary product image**, generated **lazily**.
- Automatic **batching/splitting** for large imports (no manual file splitting), with user-visible
  **progress** during the import.
- Implement, deploy, and re-test to measure the improvement.

## 2. What changed

| Area | Change | Where |
| :--- | :--- | :--- |
| Media pipeline | Upload/import writes only `-1200.webp` + `-400.webp`; primary `-og.jpg` (1200×630 JPEG) generated on demand by `EnsureOG`, serialized and atomic; non-primary never generated | `online-catalog-template/catalog-template/internal/media/media.go`, `remote.go` |
| Serving | Missing `-og.jpg` is generated at request time only when the base path is the product's effective primary image; otherwise 404 | `online-catalog-template/catalog-template/internal/app/app.go`, `store/products.go` |
| Export | Generates OG for each product's primary image; copies `-og.jpg` only for primary; non-primary OG absent | `online-catalog-template/catalog-template/internal/exporter/exporter.go` |
| Import batching | Single CSV/XLSX auto-planned into contiguous batches ≤300 remote photos and ≤500 rows; local `/media/...` refs not counted; old manual >300 rejection removed | `internal/admin/import_batches.go`, `io.go`, `import_photos.go`, `import_jobs.go` |
| Progress UI/DB | `batch_total`/`batch_current` persisted (migration `0004_import_batches.sql`); preview shows automatic batch count/remote photos; job (1 s polling) + Riwayat (2 s polling) show `Batch X / Y`, rows, current row, counters; finished page notes batch count | `internal/store/transfers.go`, migrations, `templates/admin/import*.html` |
| Reliability | SQLite DSN `_txlock=immediate` avoids `SQLITE_BUSY_SNAPSHOT` (517) under pooled concurrent writers; remote import photo fetch retries transient failures once (250 ms), never validation/http-format rejections | `internal/store/store.go`, `internal/media/remote.go` |

## 3. Live deployed measurements (VPS / public target)

Per `AGENTS.md` (2026-12-24 convention), deployment evidence below comes from the deployed target;
local runs are correctness tests only and are not quoted as performance evidence.

### Live admin benchmark (`admin-bench.mjs --external-base-url ... --cleanup`)

Phase 2 baseline vs Phase 3 deployed, both **PASS (59 scenarios / 401 requests / 0 errors)**:

| Scenario | Phase 2 p50 | Phase 3 p50 | Change | Phase 2 avg | Phase 3 avg | Change |
| :--- | ---: | ---: | ---: | ---: | ---: | ---: |
| `image.upload` (2 photos) | 982.15 ms | **792.49 ms** | **-19.3%** | 988.79 ms | 786.94 ms | **-20.4%** |
| `settings.save_with_uploads` | 701.46 ms | **474.49 ms** | **-32.4%** | 953.45 ms | 497.23 ms | **-47.8%** |
| `import.apply_total` (100 rows) | 314.30 ms | 209.61 ms | -33.3% (single sample) | — | — | — |
| `import.job_page` | 225.28 ms | 62.51 ms | -72.3% (n=5, edge variance) | 218.57 ms | 66.37 ms | -69.6% |

The main causal gain is removing the eager OG JPEG crop+encode from every uploaded image:
`image.upload` p50 dropped ~190 ms end-to-end; primary OG now costs one lazy generation only when
requested (or at export).

### Live lazy OG + auto-batch smoke (`online-catalog-template/scripts/live-phase3-smoke.mjs`)

- Preview showed automatic batch notice/count and no manual-split text; single Apply created job 66;
  live polling observed `Batch 1/1`; 2 rows created, 0 errors, apply-to-done 1.74 s.
- Both new products' public PDPs:
  - `-1200.webp` 200 `image/webp`
  - primary `-og.jpg`: **200 `image/jpeg`** 89,855 B on first request (~472–539 ms end-to-end through
    Cloudflare), second request 200 cached
  - non-primary `-og.jpg`: **404** on first and repeated requests (no file generated)
- Cleanup deleted all 4 smoke products (including 2 left from an earlier cleanup-script array bug);
  live DB back to **19 products / 4 categories / 77 images / 71 settings**.

### Deployment

`ansible-playbook playbooks/site.yml -e catalog_rebuild=true -e catalog_version=1650b54-phase3-20261224`
→ **PASS** `demo_vps ok=42 changed=4 failed=0`, security verification OK; startup journal
`webp=native version=1650b54-phase3-20261224`; `catalog`, `caddy`, `litestream` active; migrations
`0001`–`0004` applied. Settings restore after benchmark: 71/71 keys, 69 identical, only logo/hero hash
URLs changed (both HTTP 200), hero video 200, home/`/produk`/PDP 200.

## 4. Correctness / regression validation

- `go test ./...` PASS; `go test -race` on media/store/admin/app/exporter PASS.
- `./online-catalog-template/scripts/e2e.sh` **371 passed / 0 failed**.
- New tests cover: lazy primary OG only (HTTP + export), non-primary OG 404, 1,400-photo batch plan
  (300/300/300/300/200), text-row batches (500/500/400), local refs not counted, batch persistence,
  effective-primary lookup, `_txlock=immediate` regression, remote retry/no-retry.
- 1,400-row single-file integration test (functional, local): auto 5 batches, 1400/1400 created,
  0 errors, progress `Batch X/5` visible, 0 eager OG files, lazy primary OG 200, non-primary 404.
  Raw: [`load-tests/2026-12-24-phase3/raw/import-batch-1400.json`](load-tests/2026-12-24-phase3/raw/import-batch-1400.json).

## 5. Remaining notes

- A 1,400-image import still takes image-count-bound CPU/network time on the 1-vCPU VPS; auto-batching
  removes manual splitting and adds batch/row progress, while lazy primary-only OG removes OG work from
  uploads/imports (only primary, only once).
- Legacy `-og.jpg` files already on disk remain servable and are deleted with their base path; the
  exporter no longer copies non-primary OG files.
