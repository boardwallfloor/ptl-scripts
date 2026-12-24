# Phase 3 — lazy primary-only OG + automatic import batching and progress (2026-12-24)

Deployed binary: `catalog 1650b54-phase3-20261224` (commit `1650b54`), `webp=native`,
migration `0004_import_batches.sql` applied. Plan: [`docs/performance-phase3-plan.md`](../../performance-phase3-plan.md).
Summary report: [`docs/performance-phase3-report.md`](../../performance-phase3-report.md).

## What changed

- **OG only for the primary image, generated lazily:** uploads/imports (`SaveDerivatives`) now write only
  `-1200.webp` and `-400.webp`. `EnsureOG(base)` builds the 1200×630 JPEG on first request (only when
  `IsPrimaryImageBasePath` is true) or during static export for each product's primary image. Non-primary
  `-og.jpg` requests return 404 and create nothing; legacy OG files remain served/deleted but are not
  copied by the exporter.
- **Automatic import batching/splitting:** one uploaded CSV/XLSX is split into sequential batches of at most
  **300 remote photos** and **500 rows** (`planImportBatches`), processed in one background job. The old
  >300-photo apply rejection/manual-split instruction is gone; local `/media/...` references do not count
  toward the photo cap.
- **Progress visibility:** preview states the automatic batch count and remote photo count; the live job
  page (`/admin/impor/riwayat/{id}`, 1 s polling) and Riwayat running cards (2 s polling) show
  `Batch X / Y`, rows processed/total, current row, and counters; finished jobs report the batch count.
  Progress is persisted in `transfer_history.batch_total/batch_current` (migration 0004).
- **Reliability fixes found while testing the 1,400-row run:** SQLite transactions use `_txlock=immediate`
  so concurrent writers wait via `busy_timeout` instead of failing with `SQLITE_BUSY_SNAPSHOT` (517);
  remote import photo fetch retries once (250 ms) on transient network/decode failures, never on
  validation/format/size errors.

## Deployment evidence (live VPS / public target)

All deployment measurements below were taken against the deployed production demo target
(`https://demo-catalog.boardwallfloor.cloud`), not local hardware.

### Ansible deploy

- `ansible-playbook playbooks/site.yml -e catalog_rebuild=true -e catalog_version=1650b54-phase3-20261224`:
  **PASS**, `demo_vps ok=42 changed=4 failed=0`, security verification OK.
- Startup log: `webp=native version=1650b54-phase3-20261224`; `catalog`, `caddy`, `litestream` active;
  migrations through `0004_import_batches.sql`.

### Live Phase-3 smoke test (`scripts/live-phase3-smoke.mjs`)

Raw: [`raw/live-phase3-smoke.json`](raw/live-phase3-smoke.json).

- Logged into the live admin, uploaded one CSV of 2 temporary products with 2 existing remote images each:
  preview showed auto-batch notice + count, no manual split warning; single Apply → job 66; live page
  observed `Batch 1/1`; completed in 1.74 s with **2 created / 0 errors**.
- Public PDPs (`/p/p3-smoke-...`): both `-1200.webp` 200; primary `-og.jpg` returned **200 `image/jpeg`**
  89,855 B on first request (~472–539 ms end-to-end through Cloudflare), cached second request 200;
  **non-primary `-og.jpg` returned 404 on first and repeated requests** (not generated).
- Cleanup deleted all smoke products (4 including the two left from the earlier cleanup-script bug);
  live DB verified back to **19 products / 4 categories / 77 images / 71 settings**, 0 `P3SMOKE-%` rows.

### Live admin benchmark before/after (`scripts/admin-bench.mjs --external-base-url ... --cleanup`)

Raw: [`raw/live-admin-bench-after.json`](raw/live-admin-bench-after.json) vs Phase 2
[`../2026-12-24-phase2/raw/live-admin-bench-after.json`](../2026-12-24-phase2/raw/live-admin-bench-after.json).

Result: **PASS — 59 scenarios, 401 requests, 0 errors** (cleanup removed 103 test products: 3 image setup + 100 imported).

| Scenario | Phase 2 live p50 | Phase 3 live p50 | Change (p50) | Avg change |
| :--- | ---: | ---: | ---: | ---: |
| `image.upload` (2 photos) | 982.15 ms | 792.49 ms | **-19.3%** | -20.4% |
| `settings.save_with_uploads` | 701.46 ms | 474.49 ms | **-32.4%** | -47.8% |
| `import.apply_total` (100 rows) | 314.30 ms | 209.61 ms | -33.3% (single sample) | — |
| `import.job_page` | 225.28 ms | 62.51 ms | -72.3% (n=5, includes edge variance) | -69.6% |

The upload/write gains align with removing the eager JPEG OG encode/crop from every uploaded image;
primary OG generation now happens only once, on demand. All settings/brand backups restored after the
benchmark: 71/71 keys present, 69 identical, only `brand_logo_url` and `hero_image_url` changed hash after
re-upload (both HTTP 200 `image/webp`, `hero_video_url` HTTP 200 `video/webm`), home/`/produk`/PDP HTTP 200.

## Regression / correctness checks

- `go test ./...` — PASS (media, store, admin, app, exporter and all other packages), including new tests:
  lazy primary OG serving/non-primary 404, exporter primary-only OG copy, batch planner (1400 photos → 5
  batches 300/300/300/300/200; 1400 text rows → 3 batches 500/500/400; local refs not counted), batch
  persistence/progress, `IsPrimaryImageBasePath`, `_txlock=immediate` busy-snapshot regression, remote
  fetch retry/no-retry-on-validation tests.
- `go test -race ./internal/media ./internal/store ./internal/admin ./internal/app ./internal/exporter` — PASS.
- `./scripts/e2e.sh` — **371 passed, 0 failed** (pure-Go WebP build).
- Local integration check kept for regression/debugging under
  [`raw/import-batch-1400.json`](raw/import-batch-1400.json) and
  [`raw/media-bench-after-phase3.txt`](raw/media-bench-after-phase3.txt): one 1,400-row CSV with one remote
  photo per row was accepted without manual split, auto-planned **5 batches**, created **1400/1400** rows
  with 0 errors, exposed `Batch X/5` live, wrote 0 eager `-og.jpg` files, and served a lazy primary OG
  (200 `image/jpeg`) while non-primary OG stayed absent/404. These local numbers are kept as functional
  test artifacts only and are **not** used as deployment performance evidence (per `AGENTS.md` benchmark
  convention).

## Notes / caveats

- Total work for a 1,400-image import still scales with images (decode + WebP + download) on the 1-vCPU
  VPS; auto-batching removes manual splitting and gives observable progress, and lazy primary-only OG
  removes OG CPU from the upload/import hot path. Only the primary image pays OG generation once (first
  request, or export time).
- Static export now regenerates OG only for each product's primary image and copies `-og.jpg` only for
  that image (see `internal/exporter/og_test.go`).
