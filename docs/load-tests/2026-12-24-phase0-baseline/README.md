# Phase 0 baseline benchmark — all admin actions + dashboard

Date: 2026-12-23/24 (WIB) · Git base: `e5ebe78` · Binary: `catalog dev` (local build) · Node v22.22.2

This is the **Phase 0 baseline** for the admin/catalog performance work. The earlier stress tests measured read-only traffic; this baseline adds **every admin POST/mutation endpoint** and the **complete admin dashboard/read side**, all against a disposable loopback server + temp SQLite DB (zero production impact).

Raw data:
- [`raw/admin-bench.json`](raw/admin-bench.json) — all HTTP scenarios (count, p50/p90/p95/p99, rps, statuses, errors)
- [`raw/microbench.txt`](raw/microbench.txt) — Go handler/settings/theme microbenchmarks

---

## 1. Reviewed Phase 0 plan

Phase 0 now requires **every admin route registered in `catalog-template/internal/app/app.go`** to be exercised at least once:

1. **Full admin POST coverage** — every state-changing route:
   - Auth: `POST /admin/masuk` (bad CSRF 403, wrong password 401, success 303, rate-limit 429), `POST /admin/keluar`
   - Products: create (with 2 variants), update (existing variant IDs), toggle, duplicate, delete, bulk delete (`POST /admin/produk/hapus-massal`), validation failure (422)
   - Images: upload multipart (PNG + JPEG), set primary, move up/down, alt, delete
   - Categories: create, update, move up/down, delete, plus SVG icon upload (multipart) and pasted SVG code + SVG→Unicode replacement cleanup
   - Settings: `POST /admin/pengaturan` minimal text save, **full multi-tab save** (all sections: store/contact, branding/theme/fonts, hero/nav preset/help links, About/Benefits/Steps/FAQ), multipart save with logo + icon + hero + custom font upload, validation failure (422)
   - Import/export: `POST /admin/impor` (valid preview + invalid-row preview), `POST /admin/impor/terapkan` (100-row background apply + live polling), `GET /admin/ekspor.csv`, `GET /admin/ekspor.xlsx`
2. **Dashboard/read-side coverage** — all admin GET pages: dashboard, product list/search/new/edit, categories, settings, import/export, import history + live fragment, import job page, analytics 7d/30d/all, analytics CSV, QR PNG/SVG (home + product), exports (before/after import), post-import dashboard.
3. **Go microbenchmarks** — catalog handlers, admin handlers, settings read, branding theme build, BuildSite.
4. **Zero live impact** — builds/seeds a temp DB, loopback server only, all temporary files removed unless `--keep`.

### Coverage map (routes → scenarios)

| Admin route | Scenario(s) |
| :--- | :--- |
| `GET /admin/masuk` | `auth.login_page` |
| `POST /admin/masuk` | `auth.login_bad_csrf` (403), `auth.login_wrong_password` (401), `auth.login` (303), `auth.login_rate_limited` (429) |
| `POST /admin/keluar` | `auth.logout` |
| `GET /admin/`, `/admin/produk`, `/admin/produk/baru`, `/admin/produk/{id}`, `/admin/kategori`, `/admin/pengaturan`, `/admin/impor-ekspor`, `/admin/impor/riwayat`, `/admin/impor/riwayat/live`, `/admin/analitik?range=7/30/all`, `/admin/analitik.csv`, `/admin/qr/{name}.{png,svg}`, `/admin/ekspor.csv/.xlsx`, `/admin/impor/riwayat/{id}` | `dashboard*`, `analytics.csv`, `qr.*`, `export.*`, `import.job_page` |
| `POST /admin/produk/baru` | `product.create` (2 variants), `product.create_validation_fail` (422) |
| `POST /admin/produk/{id}` | `product.update` (2 existing variants) |
| `POST /admin/produk/{id}/toggle` | `product.toggle` |
| `POST /admin/produk/{id}/duplikat` | `product.duplicate` |
| `POST /admin/produk/{id}/hapus` | `product.delete` |
| `POST /admin/produk/hapus-massal` | `product.bulk_delete` |
| `POST /admin/produk/{id}/gambar` | `image.upload` (PNG + JPEG) |
| `POST /admin/produk/{id}/gambar/{imageID}/{utama,urut,alt,hapus}` | `image.primary`, `image.move` (up+down), `image.alt`, `image.delete` |
| `POST /admin/kategori/baru`, `/kategori/{id}`, `/urut`, `/hapus` | `category.create`, `category.update`, `category.move`, `category.delete`, `category.create_svg_upload`, `category.create_svg_code`, `category.update_svg_to_unicode` |
| `POST /admin/pengaturan` | `settings.save`, `settings.save_full`, `settings.save_with_uploads`, `settings.validation_fail` (422) |
| `POST /admin/impor`, `/admin/impor/terapkan` | `import.preview`, `import.preview_invalid_rows`, `import.apply_request`, `import.job_poll`, `import.apply_total` (100 rows + 1 local photo reuse) |

## 2. How to run

```bash
# HTTP baseline (temp DB, loopback; ~9s)
node scripts/admin-bench.mjs \
  --reads 15 --heavy-reads 5 --writes 8 --import-rows 100 \
  --out docs/load-tests/2026-12-24-phase0-baseline/raw/admin-bench.json

# Go microbenchmarks
cd catalog-template
go test ./internal/app -run '^$' \
  -bench 'Benchmark(CatalogHandlers|AdminHandlers|SettingsAndTheme)$' \
  -benchmem -benchtime=200ms \
  | tee ../docs/load-tests/2026-12-24-phase0-baseline/raw/microbench.txt

# Full correctness tests (harness benchmarks live in internal/app/perf_test.go)
go test ./...
```

Script behavior: builds a temp `catalog` binary, seeds 20 demo products into a temp DB, starts a loopback server on a free port, logs in, runs all scenarios, records statuses/errors/latencies, removes the temp dir, and prints **`==> ADMIN BENCH STATUS: PASS|FAIL`**. Mutation scenarios never touch production. The rate-limit scenario runs last because it consumes the loopback IP login rate window.

## 3. Baseline result summary

- **59 scenarios · 402 requests · 0 errors · 0 server warnings**
- Import job: 100 new product rows (first row reuses existing local photo), job completed in **36.9 ms** end-to-end (preview upload 8.19 ms; apply request 7.97 ms; 2 status polls).
- Temp DB after run: 438,272 bytes; media files: 259.
- `go test ./...` in `catalog-template`: all packages pass.

### Dashboard & read pages (loopback, sequential)

| Scenario | n | p50 ms | p95 ms | max ms | rps | errors |
| :--- | ---: | ---: | ---: | ---: | ---: | ---: |
| `dashboard` | 15 | 1.87 | 3.46 | 3.46 | 512.2 | 0 |
| `dashboard.tab.produk` | 15 | 2.03 | 3.23 | 3.23 | 438 | 0 |
| `dashboard.tab.produk.search` | 15 | 1.18 | 1.91 | 1.91 | 813.6 | 0 |
| `dashboard.tab.produk.new` | 15 | 0.7 | 1.26 | 1.26 | 1315.4 | 0 |
| `dashboard.tab.produk.edit` | 15 | 1.06 | 2.45 | 2.45 | 794 | 0 |
| `dashboard.tab.kategori` | 15 | 1.14 | 1.37 | 1.37 | 904.8 | 0 |
| `dashboard.tab.pengaturan` | 15 | 2 | 2.98 | 2.98 | 480.4 | 0 |
| `dashboard.tab.impor_ekspor` | 15 | 0.65 | 0.86 | 0.86 | 1586.7 | 0 |
| `dashboard.tab.impor_riwayat` | 15 | 0.56 | 1.21 | 1.21 | 1506 | 0 |
| `dashboard.tab.impor_riwayat_live` | 15 | 0.46 | 0.7 | 0.7 | 2085.4 | 0 |
| `dashboard.tab.analitik.7d` | 15 | 0.95 | 1.76 | 1.76 | 1056.5 | 0 |
| `dashboard.tab.analitik.30d` | 15 | 0.8 | 1.24 | 1.24 | 1219.6 | 0 |
| `dashboard.tab.analitik.all` | 15 | 0.88 | 1.48 | 1.48 | 1085.7 | 0 |
| `export.csv` | 5 | 2.28 | 3.68 | 3.68 | 426.6 | 0 |
| `export.xlsx` | 5 | 7.09 | 7.65 | 7.65 | 145 | 0 |
| `analytics.csv` | 5 | 0.47 | 1.15 | 1.15 | 1656 | 0 |
| `qr.home.png` | 5 | 6.83 | 7.86 | 7.86 | 146.5 | 0 |
| `qr.home.svg` | 5 | 0.9 | 1.33 | 1.33 | 1000.2 | 0 |
| `qr.product.png` | 5 | 6.3 | 7.64 | 7.64 | 151.7 | 0 |
| `qr.product.svg` | 5 | 1.36 | 1.44 | 1.44 | 753.4 | 0 |
| `import.job_page` | 5 | 2.22 | 2.4 | 2.4 | 466.3 | 0 |
| `admin.dashboard.after_import` | 5 | 1.8 | 2.48 | 2.48 | 554.3 | 0 |
| `export.csv.after_import` | 3 | 4.55 | 5.2 | 5.2 | 218.5 | 0 |
| `export.xlsx.after_import` | 3 | 14.37 | 15.71 | 15.71 | 69.7 | 0 |
| `dashboard.tab.impor_riwayat.after_import` | 5 | 1.49 | 2.48 | 2.48 | 578.7 | 0 |

### Admin POST actions / mutations

| Scenario | n | p50 ms | p95 ms | max ms | rps | errors |
| :--- | ---: | ---: | ---: | ---: | ---: | ---: |
| `auth.login_bad_csrf` | 1 | 6.76 | 6.76 | 6.76 | 147.9 | 0 |
| `auth.login_wrong_password` | 1 | 31.69 | 31.69 | 31.69 | 31.6 | 0 |
| `auth.login` | 4 | 23.91 | 30.84 | 30.84 | 38.8 | 0 |
| `product.create` | 8 | 0.89 | 2.38 | 2.38 | 857.7 | 0 |
| `product.update` | 8 | 0.99 | 1.53 | 1.53 | 823.5 | 0 |
| `product.toggle` | 8 | 0.74 | 1.02 | 1.02 | 1330.5 | 0 |
| `product.duplicate` | 8 | 0.83 | 1.39 | 1.39 | 1100.9 | 0 |
| `product.delete` | 16 | 0.75 | 1.63 | 1.63 | 1161.4 | 0 |
| `product.create_validation_fail` | 1 | 1.93 | 1.93 | 1.93 | 517.3 | 0 |
| `product.bulk_delete` | 3 | 1.21 | 1.25 | 1.25 | 827.2 | 0 |
| `image.upload` | 3 | 208.55 | 209.76 | 209.76 | 4.8 | 0 |
| `image.primary` | 3 | 0.81 | 1.09 | 1.09 | 1112.5 | 0 |
| `image.move` | 6 | 0.61 | 1.11 | 1.11 | 1262.1 | 0 |
| `image.alt` | 3 | 0.63 | 0.66 | 0.66 | 1569.4 | 0 |
| `image.delete` | 3 | 0.68 | 0.74 | 0.74 | 1438.5 | 0 |
| `category.create` | 8 | 0.61 | 0.82 | 0.82 | 1522.6 | 0 |
| `category.update` | 8 | 0.69 | 1.64 | 1.64 | 1251.5 | 0 |
| `category.move` | 16 | 0.72 | 0.89 | 0.89 | 1394.9 | 0 |
| `category.delete` | 10 | 0.53 | 1.24 | 1.24 | 1552 | 0 |
| `category.create_svg_upload` | 1 | 0.94 | 0.94 | 0.94 | 1067.2 | 0 |
| `category.create_svg_code` | 1 | 0.86 | 0.86 | 0.86 | 1168.6 | 0 |
| `category.update_svg_to_unicode` | 2 | 0.6 | 0.8 | 0.8 | 1426.8 | 0 |
| `settings.save` | 6 | 1.09 | 1.88 | 1.88 | 797.1 | 0 |
| `settings.save_full` | 3 | 1.2 | 2.64 | 2.64 | 619.5 | 0 |
| `settings.save_with_uploads` | 3 | 129.9 | 131.89 | 131.89 | 7.7 | 0 |
| `settings.validation_fail` | 1 | 2.36 | 2.36 | 2.36 | 423.6 | 0 |
| `import.preview` | 1 | 8.19 | 8.19 | 8.19 | 122.2 | 0 |
| `import.preview_invalid_rows` | 2 | 1.37 | 1.61 | 1.61 | 671.5 | 0 |
| `import.apply_request` | 1 | 7.97 | 7.97 | 7.97 | 125.4 | 0 |
| `import.job_poll` | 2 | 1.34 | 2.65 | 2.65 | 501.2 | 0 |
| `import.apply_total` | 1 | 36.91 | 36.91 | 36.91 | 27.1 | 0 |
| `auth.logout` | 3 | 0.76 | 0.9 | 0.9 | 1297.6 | 0 |
| `auth.login_rate_limited` | 1 | 1.32 | 1.32 | 1.32 | 758.6 | 0 |

### Go microbenchmarks (`internal/app`, -benchtime=200ms, GOMAXPROCS=12)

| Benchmark | ns/op | B/op | allocs/op |
| :--- | ---: | ---: | ---: |
| Catalog home `/` | 972,474 | 421,109 | 4,698 |
| Catalog `/produk` | 1,068,487 | 439,489 | 5,286 |
| Product detail `/p/...` | 901,082 | 314,032 | 4,503 |
| Admin `/admin/` dashboard | 898,530 | 221,275 | 3,125 |
| Admin `/admin/produk` list | 1,118,230 | 393,720 | 5,690 |
| Admin `/admin/pengaturan` | 1,114,200 | 578,614 | 7,507 |
| Admin `/admin/analitik?range=7` | 379,613 | 113,766 | 1,413 |
| `store.Settings()` read | 30,564 | 11,800 | 400 |
| `branding.FromSettings` | 9,619 | 13,213 | 89 |
| `render.BuildSite` | 12,430 | 13,630 | 101 |

## 4. What this baseline tells us

1. **All CRUD endpoints work and are fast on loopback** — DB-only mutations are ~0.5–1.2 ms p50 (no media processing), dashboard pages ~0.5–2.0 ms p50, analytics ~0.4 ms microbench.
2. **Media processing dominates admin write latency** — `image.upload` (2 files) is **~209 ms p50** (~104 ms/file), `settings.save_with_uploads` (4 files: logo + icon + hero + custom font) **~130 ms p50**. These are the top candidates for worker concurrency/caching or just informing expected UX.
3. **Auth cost is Argon2** — login ~24–32 ms; avoid unnecessary re-login/logout; session reuse is cheap (~1.9 ms dashboard GET). The rate-limit rejection path is ~1.3 ms.
4. **Import/export is fast at current scale** — 100 new rows preview 8.2 ms, background apply **36.9 ms total**; exports: CSV 2.3 ms / XLSX 7.1 ms at 20 products, growing to 4.6 ms / 14.4 ms after +100 products. This becomes the baseline for testing larger files and photo-heavy imports.
5. **Hot-path allocation/theme cost is visible** — `store.Settings()` ~30 µs/400 allocs; `branding.FromSettings` ~9.6 µs/89 allocs + `BuildSite` ~12.4 µs/101 allocs **per request**; admin settings page ~1.1 ms / 7,507 allocs. Caching settings/theme and batching product relations remain the first optimization targets.
6. **Admin read pages are cheap enough that the dashboard is not a bottleneck** at current data size; keep the benchmark and re-run after Phase 1/2 changes to catch regressions.

## 5. Next steps

- Keep this harness as the regression gate for admin changes: any optimization must re-run `scripts/admin-bench.mjs` and `go test -bench ... -benchmem` and compare `admin-bench.json`.
- Implement Phase 1 low-risk wins (settings/theme cache, versioned `theme.css` caching, batched relation loading, activity-log retention) and measure deltas with this baseline.
- Expand Phase 2 benchmark matrix for large imports (500/1,000/5,000 rows; remote photos), concurrent catalog + admin/import runs, and full non-loopback load tests.
