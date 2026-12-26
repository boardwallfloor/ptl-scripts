# Phase 3 plan — primary-only lazy OG + auto-batched import with progress

Date: 2026-12-24 (WIB)  
Scope: `online-catalog-template/catalog-template/` only (per repo convention).  
Baseline: Phase 2 live `catalog a5a3b3f-phase2-20261224` (main `27ed657`, code `a5a3b3f`).

## 1. Objectives

1. **OG handling:** generate `-og.jpg` (1200×630 social preview) **only for a product's primary image** and **lazily** (on first request, or at static export time) instead of eagerly for every uploaded/imported image.
2. **Import auto-batching/splitting:** a single CSV/XLSX with up to 1,400+ rows where every row has a new remote image must be accepted and processed without the user manually splitting into ≤300-image files. The backend splits into sequential batches automatically in one background job.
3. **Import progress visibility:** admin can see clear progress while the job runs — batch X of Y, rows processed/total, current row, per-status counters — on the job detail page and the Riwayat/live history page, with the existing 1s/2s HTMX polling.
4. **Verify and redeploy:** test correctness/regression, deploy to the live VPS, verify lazy OG + batching/progress live, and measure the improvement (media processing + live admin upload + a representative 1,400-row new-image import locally).

## 2. OG only-primary + lazy design

### Current behavior
- `media.SaveDerivatives` writes three files for every product image: `-1200.webp`, `-400.webp`, `-og.jpg` (1200×630 JPEG q82).
- `Store.PrimaryImage()` is what product pages use for `<meta property="og:image">` and JSON-LD; non-primary OG files are unused at runtime.
- Static exporter copies all three suffixes for every image (including unused non-primary OG files).
- `media.HasImage` requires all 3 files; `ParseLocalPhotoURL` accepts all 3 derivative URLs.

### Target behavior
- **Uploads/imports:** `SaveDerivatives` writes **only** `-1200.webp` + `-400.webp`; no `-og.jpg` work in the upload/import hot path.
- **Primary OG generation:** add `media.Service.EnsureOG(basePath string) error`:
  - Fast-path returns if `-og.jpg` already exists.
  - Validates `basePath` (`^\d+/[a-z0-9]+$`), reads `<base>-1200.webp`, decodes WebP (native libwebp when available, pure fallback), crops/resizes center to 1200×630 (`imaging.Fill`), encodes JPEG quality 82, writes atomically (temp file in same dir → chmod 0644 → rename).
  - Serialized by a media-service mutex so concurrent first requests don't duplicate work; safely returns error → media handler returns 404 when main is missing/invalid.
- **Runtime serving:** `App.serveMedia` for a missing `...-og.jpg` checks `Store.IsPrimaryImageBasePath(base)` (new store query on `product_images` primary row) before calling `EnsureOG`; non-primary missing OG returns 404 and does not generate. Existing legacy `-og.jpg` files remain servable until cleanup (harmless).
- **Exporter:** for each published product, call `mediaSvc.EnsureOG(primaryImage.FilePath)` before copying; copy `-1200.webp` + `-400.webp` for every image and `-og.jpg` **only for the primary image**. Static sites therefore have working primary OG previews without runtime generation; non-primary OG files are not copied.
- **Compatibility updates:**
  - `media.HasImage` checks only `-1200.webp` + `-400.webp` (local import reuse must work without OG).
  - `media.Delete` still removes all 3 suffixes if they exist (legacy cleanup).
  - `ParseLocalPhotoURL` keeps accepting `-og.jpg` for backward compatibility.
  - Upload/import UI copy updates: images become WebP 1200/400; OG JPG is generated on demand for primary social previews (not “three derivatives every upload”).
  - `store.IsPrimaryImageBasePath` uses primary row; product `PrimaryImage()` fallback remains for legacy products without `is_primary=1` (query: base exists as `is_primary=1`; if legacy no primary row, also accept earliest `sort_order,id`? implement via SQL selecting product's effective primary: `is_primary = 1 OR (NOT EXISTS primary for product)`; keep consistent with `PrimaryImage()` helper).
- **Tests:** update media derivative test to assert 2 files (no OG) and `EnsureOG` creates valid 1200×630 JPEG; test `HasImage` true without OG; new app test GET primary OG 200 image/jpeg + generated file, non-primary OG 404 and not generated; exporter test verifies primary OG generated/copied and non-primary OG not copied; update fixture helpers to write valid WebP main files; seed-demo no longer writes OG eagerly. Existing old OG files on live remain (maybe cleanup later).

### Expected improvement
- Removes JPEG encode + crop from every upload/import photo; local native benchmark `SaveProductImage` currently includes ~29 ms JPEG encode + crop per image (large share of remaining ~50 ms/image fixture time). `SaveProductImage` should drop significantly; upload/import latency improves until/unless an OG URL is requested.
- Only primary images ever incur OG generation later; for multi-image products most images never do.

## 3. Auto-batched import design

### Current behavior
- `ImportApply` rejects any file with `countRemoteImportPhotos > maxImportPhotoDownloads` (300) with an Indonesian “split into files” error.
- One job processes all rows sequentially; live progress shows rows/counters but no batch concept; manual split into 5 files for 1,400 images is required.
- `transfer_history` has no batch columns; migration count 0003.

### Target behavior
- **Backend batching:** keep 300 remote photo downloads as the per-batch safety cap (and add a 500-row default per batch so text-only large imports also have clear batch progress and bounded chunks — up to 5,000 rows = 10 batches).
  - New `internal/admin/import_batches.go` (or in `import_photos.go`):
    - `const maxImportBatchRows = 500`, keep `maxImportBatchRemotePhotos = 300` (renamed from per-job cap).
    - `type importBatch struct { Start, End, RemotePhotos int }`.
    - `planImportBatches(rows []store.ImportRow, preview []store.ImportResult) []importBatch`: contiguous row slices; starts new batch before a row if current rows would exceed 500 or current remote photos + row remote photos > 300; only counts eligible preview `create/update` product rows; local `/media/...` refs do not count; each product row max 12 photos so a row fits under 300.
    - Remove the >300 rejection in `ImportApply`; compute batches once; pass them to the job.
  - **No user splitting:** 1,400 rows × 1 new remote image = 5 batches (300/300/300/300/200); 1,400 text rows = 3 batches (500/500/400); 1,400 multi-photo rows split by both limits. Single upload/preview/apply; one background job; user sees batch progress.
- **Persistence/progress:**
  - New migration `0004_import_batches.sql`: `ALTER TABLE transfer_history ADD COLUMN batch_total INTEGER NOT NULL DEFAULT 0; ADD COLUMN batch_current INTEGER NOT NULL DEFAULT 0;`.
  - `store.TransferRecord` + scan/select include `BatchTotal`, `BatchCurrent`.
  - Add `CreateImportJobWithBatches(filename, email, totalRows, batchTotal)` (keep `CreateImportJob` wrapper for existing callers/tests with batchTotal=1) and `UpdateImportBatchProgress(id, current, total)`; update running progress per batch.
  - `runImportJob` iterates planned batches: sets batch current at batch start, then rows (same per-row behavior/progress); keeps per-row transactions/photo cleanup/history/audit/purge behavior; final result remains one job. If a row/photo fails, existing row error semantics hold; subsequent batches continue.
  - Templates:
    - Preview page: when `BatchCount > 1` show “Akan dijalankan otomatis dalam N batch (maks 300 foto eksternal per batch, 500 baris per batch).” (also for single batch show ready count); add `.BatchCount`, `.RemotePhotos` data in `ImportUpload`.
    - Import page rules copy: replace “Maksimal 300 unduhan foto eksternal per penerapan” with “Foto eksternal diproses otomatis dalam batch maks 300 foto per batch (satu berkas, tanpa pecah manual)”; update 1200/400 + lazy primary OG wording.
    - Job detail live page + Riwayat running cards: show `Batch {{BatchCurrent}} / {{BatchTotal}}` alongside rows processed/total/current row; finished job detail notes batch count.
  - Progress polling already htmx every 1s (job) / 2s (history); no JS changes under strict CSP.
- **Tests:** unit tests for `planImportBatches` (1400 photos → 5 batches 300/300/300/300/200; 1400 text rows → 3 batches; local refs don’t count; skipped/error rows not counted; mixed); store tests batch fields/method; admin handler tests for preview `BatchCount`/no rejection? (can test plan + template strings); e2e existing import flows must pass; add an integration test / local benchmark script that imports 1,400 rows with new remote photos to verify automatic batching + progress (using one public image URL for all rows locally; details in §5).
- **Safety/compatibility:** max rows 5000 preserved; 5 MB upload limit preserved; if a single row has invalid photo, row marked error as before and job continues; job remains marked interrupted on server restart (existing `MarkStaleTransfers`); no extra vCPU needed. Total CPU time still scales with 1,400 images (~10–15 min on 1-vCPU VPS); batching removes manual splitting and improves progress, while lazy/primary OG reduces per-image CPU.

## 4. Code touchpoints

- `online-catalog-template/catalog-template/internal/media/media.go`: `SaveDerivatives` (remove OG), `EnsureOG`, `ogMu`, `HasImage` in `remote.go`; docs/comments.
- `online-catalog-template/catalog-template/internal/app/app.go`: `serveMedia` lazy OG generation gated by primary check.
- `online-catalog-template/catalog-template/internal/store/products.go` or new store method: `IsPrimaryImageBasePath`; query matches `PrimaryImage()` effective primary.
- `online-catalog-template/catalog-template/internal/exporter/exporter.go`: ensure/copy primary OG only; tests updated.
- `online-catalog-template/catalog-template/internal/admin/import_photos.go` + new `import_batches.go`; `io.go` preview/apply; `import_jobs.go` run loop/progress/VM; templates `import.html`, `import_preview.html`, `import_job.html`, `import_history.html`.
- `online-catalog-template/catalog-template/internal/store/transfers.go`, `migrations/0004_import_batches.sql`, tests.
- Docs: plan/history/LESSONS; runbook/image notes maybe.
- Any copy update: Indonesian UI text per convention.

## 5. Verification, deploy, improvement measurement

1. **Unit/integration:** `go test ./...` (pure-Go fallback + native libwebp), `go test -race` on media/store/admin/app/exporter, new tests above.
2. **Media microbench:** run `BenchmarkSaveProductImage`/`FixtureSave` before (Phase 2 native values) and after no-OG; verify `EnsureOG` benchmark/time separately; confirm primary OG 1200×630 JPEG and non-primary absent/404.
3. **E2E:** `./online-catalog-template/scripts/e2e.sh` (expected 371+ checks; update/add checks for OG lazy if useful).
4. **Local 1,400-row live-import benchmark:** build current binary (native libwebp); start temp server with seeded DB; generate CSV of 1,400 product rows (e.g. update existing or create new) each with one remote image URL pointing to the public demo image URL; upload/preview via real admin endpoints, assert preview shows auto-batch count and apply is accepted (no split error); apply; poll job detail page/API; verify 5 batches (batch_current reaches 5, batch_total 5), all row results, progress text includes `Batch X / 5`; measure total wall time and batch durations; confirm generated image files have no `-og.jpg`; request a primary `-og.jpg` URL → 200 JPEG 1200×630 generated; request an extra image’s OG → 404. Save raw results under `docs/load-tests/2026-12-24-phase3/` (or temp + report).
5. **Commit + merge `main` + deploy via Ansible** (`catalog_rebuild=true`, new version `catalog <hash>-phase3-20261224`, startup log `webp=native`).
6. **Live verification:** services active/env unchanged; live production admin bench (59 scenarios/402 requests, cleanup/restore as Phase 2) compare `image.upload` and `settings.save_with_uploads` vs Phase 2 (982 ms / 701 ms); small live lazy-OG test via temporary new product with a new remote image (or temporary import) and OG URL checks; cleanup/restore DB counts; optional purge smoke.
7. **Docs/report:** update `docs/history/2026-12-24.md`, `docs/LESSONS.md`, Phase 3 plan/results, and summarize improvements/caveats; keep main clean and push.

## 6. Acceptance criteria

- No `-og.jpg` is created by upload/import (`SaveDerivatives`); primary OG generated lazily on first request and via exporter; non-primary requests do not generate OG; `HasImage` and local import reuse still work.
- One 1,400-row file with new remote photos per row is accepted without manual splitting and runs as one background job with **Batch X/Y** progress visible on job/history pages; all batch limits respected (≤300 remote photos, ≤500 rows).
- Existing tests/E2E pass; local 1,400-row import test completes with correct batch count/results; deployed live binary verified `webp=native`; live admin bench passes with cleanup/restore.
- Improvements measured and reported: local/media per-image time reduction from skipping eager OG, live upload p50 change, and 1,400-image import behavior/time/progress.

## 7. Implementation outcome (2026-12-24)

Implemented and deployed as `catalog 1650b54-phase3-20261224` (commit `1650b54`; Ansible `ok=42 changed=4 failed=0`, security verification OK; startup `webp=native version=1650b54-phase3-20261224`, migration `0004_import_batches.sql` applied).

- Primary-only lazy OG: `SaveDerivatives` writes `-1200.webp`/`-400.webp` only; `EnsureOG` generates the 1200×630 JPEG lazily on first primary request (`serveMedia` gated by `IsPrimaryImageBasePath`) or at export; non-primary OG is 404 and not generated; exporter copies primary OG only; `HasImage` requires main+thumb only. Verified live via `online-catalog-template/scripts/live-phase3-smoke.mjs`: primary OG 200 `image/jpeg` (~472–539 ms first request via edge), cached second 200, non-primary OG 404 on repeated requests.
- Auto-batching + progress: `planImportBatches` splits one file into sequential batches of ≤300 remote photos and ≤500 rows; `CreateImportJobWithBatches`/`UpdateImportBatchProgress` persist `batch_total`/`batch_current`; preview shows automatic batch count/remote photo total; job and history pages show `Batch X / Y` with existing 1 s/2 s polling. 1,400 rows with one new remote photo each planned 5 batches (300/300/300/300/200) and completed 1400/1400 rows with 0 errors, observed `Batch X/5` live, 0 eager OG files; single apply without manual split.
- Additional reliability fixes discovered during the 1,400-row test: SQLite DSN `_txlock=immediate` (prevents `SQLITE_BUSY_SNAPSHOT` 517 during concurrent writes; regression test `txlock_test.go`) and one transient remote-photo retry in `SaveProductImageFromURL` (250 ms; no retry on unsupported/oversize/dimension/invalid URL).
- Validation: `go test ./...` PASS, race tests PASS, `./online-catalog-template/scripts/e2e.sh` 371 passed / 0 failed; live `admin-bench` 59 scenarios / 401 requests / 0 errors. Live improvement vs Phase 2: `image.upload` p50 982.15 → **792.49 ms (-19.3%)**, `settings.save_with_uploads` p50 701.46 → **474.49 ms (-32.4%)**; `import.apply_total` (100 rows, single sample) 314.30 → 209.61 ms. See `docs/load-tests/2026-12-24-phase3/README.md` and raw data under `raw/`.
- Cleanup/restore verified live: 19 products / 4 categories / 77 images / 71 settings; all smoke products deleted; settings restored from backup with only logo/hero re-upload hashes changed (both HTTP 200); services active.
