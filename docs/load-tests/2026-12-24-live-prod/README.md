# Live production admin POST/CRUD + dashboard benchmark — 2026-12-24

Demo instance is not live yet and still in optimization phase, so destructive admin CRUD was run **against the real production site/DB** (`https://demo-catalog.boardwallfloor.cloud`, live VPS `80.43.2.76`, binary `catalog 05e38fd-htmlcache-20261224`) via the external-target mode of `scripts/admin-bench.mjs`. Test products were cleaned up and settings/branding restored afterward.

Raw data: [`raw/admin-bench-live-prod.json`](raw/admin-bench-live-prod.json).

---

## 1. Run configuration

```bash
BENCH_ADMIN_EMAIL=... BENCH_ADMIN_PASSWORD=... \
  node scripts/admin-bench.mjs \
  --external-base-url https://demo-catalog.boardwallfloor.cloud \
  --cleanup --qr-slug tumbler-kopi-380-ml \
  --reads 15 --heavy-reads 5 --writes 8 --import-rows 100 \
  --out docs/load-tests/2026-12-24-live-prod/raw/admin-bench-live-prod.json
```

- Target: `https://demo-catalog.boardwallfloor.cloud` through Cloudflare → Caddy → live app → live SQLite DB on `80.43.2.76` (1 vCPU, 453 MB RAM).
- Run ID: `S0P1D`; duration `2026-12-23T23:41:11Z` → `23:42:03Z` (~52 s).
- Result: **`==> ADMIN BENCH STATUS: PASS (59 scenarios, 401 requests)`**, 0 errors.
- Cleanup: 3 image-setup products + 100 imported products deleted via `/admin/produk/hapus-massal` (**103 deleted**, `info.cleanup`).
- All requests measured end-to-end through Cloudflare (≈50–100 ms baseline RTT over the previous VPS-loopback run); the PHP/Go-side comparison to isolated VPS numbers is in `../2026-12-24-live-vps/`.

## 2. Results (p50 / p95 / max ms)

| Scenario | n | p50 | p95 | max | rps |
| :--- | ---: | ---: | ---: | ---: | ---: |
| `auth.login_page` | 5 | 65.25 | 221.62 | 221.62 | 10.4 |
| `auth.login_bad_csrf` | 1 | 75.54 | 75.54 | 75.54 | 13.2 |
| `auth.login_wrong_password` | 1 | 164.12 | 164.12 | 164.12 | 6.1 |
| `auth.login` | 4 | 131.71 | 226.18 | 226.18 | 5.9 |
| `dashboard` | 15 | 60.05 | 69.6 | 69.6 | 16.2 |
| `dashboard.tab.produk` | 15 | 98.56 | 109.99 | 109.99 | 10.0 |
| `dashboard.tab.produk.search` | 15 | 89.09 | 117.43 | 117.43 | 10.8 |
| `dashboard.tab.produk.new` | 15 | 86.68 | 317.16 | 317.16 | 9.5 |
| `dashboard.tab.produk.edit` | 15 | 90.79 | 322.89 | 322.89 | 9.5 |
| `dashboard.tab.kategori` | 15 | 86.14 | 451.46 | 451.46 | 9.0 |
| `dashboard.tab.pengaturan` | 15 | 96.23 | 347.78 | 347.78 | 8.7 |
| `dashboard.tab.impor_ekspor` | 15 | 85.75 | 129.5 | 129.5 | 10.9 |
| `dashboard.tab.impor_riwayat` | 15 | 87.53 | 102.28 | 102.28 | 11.3 |
| `dashboard.tab.impor_riwayat_live` | 15 | 87.72 | 316.83 | 316.83 | 8.5 |
| `dashboard.tab.analitik.7d` | 15 | 89.63 | 94.82 | 94.82 | 11.1 |
| `dashboard.tab.analitik.30d` | 15 | 89.12 | 1222.29 | 1222.29 | 6.0 |
| `dashboard.tab.analitik.all` | 15 | 86.82 | 93.31 | 93.31 | 11.4 |
| `export.csv` | 5 | 88.87 | 91.52 | 91.52 | 11.3 |
| `export.xlsx` | 5 | 107.52 | 315.83 | 315.83 | 6.7 |
| `analytics.csv` | 5 | 93.96 | 169.55 | 169.55 | 9.2 |
| `qr.home.png` | 5 | 106.73 | 232.67 | 232.67 | 7.5 |
| `qr.home.svg` | 5 | 97.93 | 209.34 | 209.34 | 8.4 |
| `qr.product.png` | 5 | 168.93 | 204.64 | 204.64 | 6.4 |
| `qr.product.svg` | 5 | 83.96 | 139.65 | 139.65 | 10.3 |
| `product.create` | 8 | 87.33 | 233.12 | 233.12 | 8.7 |
| `product.update` | 8 | 84.0 | 168.3 | 168.3 | 11.0 |
| `product.toggle` | 8 | 82.45 | 230.22 | 230.22 | 9.4 |
| `product.duplicate` | 8 | 83.88 | 225.66 | 225.66 | 10.6 |
| `product.delete` | 16 | 84.55 | 835.32 | 835.32 | 6.6 |
| `product.create_validation_fail` | 1 | 59.72 | 59.72 | 59.72 | 16.7 |
| `product.bulk_delete` | 3 | 88.18 | 89.95 | 89.95 | 11.4 |
| `image.upload` | 3 | 1285.63 | 1556.18 | 1556.18 | 0.7 |
| `image.primary` | 3 | 53.65 | 53.9 | 53.9 | 18.6 |
| `image.move` | 6 | 52.12 | 58.1 | 58.1 | 19.0 |
| `image.alt` | 3 | 49.79 | 52.42 | 52.42 | 19.7 |
| `image.delete` | 3 | 54.85 | 55.59 | 55.59 | 18.5 |
| `category.create` | 8 | 52.93 | 83.16 | 83.16 | 17.1 |
| `category.update` | 8 | 55.73 | 85.82 | 85.82 | 16.3 |
| `category.move` | 16 | 55.97 | 85.38 | 85.38 | 16.3 |
| `category.delete` | 10 | 55.18 | 90.01 | 90.01 | 15.5 |
| `category.create_svg_upload` | 1 | 81.02 | 81.02 | 81.02 | 12.3 |
| `category.update_svg_to_unicode` | 2 | 82.22 | 84.45 | 84.45 | 12.0 |
| `category.create_svg_code` | 1 | 86.93 | 86.93 | 86.93 | 11.5 |
| `settings.save` | 6 | 85.05 | 86.14 | 86.14 | 11.7 |
| `settings.save_with_uploads` | 3 | 616.58 | 713.17 | 713.17 | 1.6 |
| `settings.validation_fail` | 1 | 105.21 | 105.21 | 105.21 | 9.5 |
| `settings.save_full` | 3 | 85.5 | 85.62 | 85.62 | 11.7 |
| `import.preview` | 1 | 141.23 | 141.23 | 141.23 | 7.1 |
| `import.apply_request` | 1 | 174.45 | 174.45 | 174.45 | 5.7 |
| `import.job_poll` | 1 | 89.82 | 89.82 | 89.82 | 11.1 |
| `import.apply_total` | 1 | 264.64 | 264.64 | 264.64 | 3.8 |
| `import.job_page` | 5 | 90.36 | 92.22 | 92.22 | 11.1 |
| `admin.dashboard.after_import` | 5 | 88.9 | 94.29 | 94.29 | 11.1 |
| `export.csv.after_import` | 3 | 101.29 | 104.58 | 104.58 | 9.9 |
| `export.xlsx.after_import` | 3 | 167.55 | 170.85 | 170.85 | 6.1 |
| `dashboard.tab.impor_riwayat.after_import` | 5 | 85.91 | 88.84 | 88.84 | 11.7 |
| `import.preview_invalid_rows` | 2 | 86.9 | 97.14 | 97.14 | 10.9 |
| `auth.logout` | 3 | 81.76 | 83.43 | 83.43 | 12.3 |
| `auth.login_rate_limited` | 1 | 80.36 | 80.36 | 80.36 | 12.4 |

Selected before/after: importing 100 products changed `export.csv` from ~89 ms to ~101 ms and `export.xlsx` from ~108 ms to ~168 ms (confirmed in the post-import scenarios above). Media encoding (`image.upload` **1286 ms**, `settings.save_with_uploads` **617 ms**) remains the dominant latency even through Cloudflare; admin reads/writes are otherwise ~50–100 ms due to network/Cloudflare RTT.

## 3. Post-run cleanup & restoration

- **Products/categories:** cleanup deleted 3 image-setup products + 100 imported products (`BNCHIMP-S0P1D-*`). Final live DB verified: **19 products / 4 categories / 77 product_images** (identical counts to before). Product CRUD/category CRUD loops already deleted their own rows.
- **Settings:** backed up all 71 settings + original logo/hero/hero-video files beforehand via read-only SQLite/scp. Restored with `scripts/admin-settings-restore.mjs` (multipart POST `/admin/pengaturan`, removed the 3 benchmark custom fonts, restored content arrays/bools/colors/preset/fonts, re-uploaded original logo/hero, cleared test icon). Verified **69/71 settings identical**; only `brand_logo_url` and `hero_image_url` changed hash filenames (original files re-encoded by `SaveBrandLogo`/`SaveHeroImage` — same visual content); `theme_custom_fonts` empty, `brand_icon_url` empty, `hero_video_url` original unchanged.
- **Assets:** current logo/hero/hero-video URLs return `200` from the live site; home page `200` with “Toko Meracle” content; brand folder contains only `hero.webm`, new logo, new hero; font folder empty.
- **Non-content growth:** `activity_logs` 4514 → 4995, `audit_logs` 31 → 194, `sessions` 45 → 46 (one benchmark login session left to expire), `transfer_history` gained the one benchmark import job (`id=20`). No product/category/audit content damage; `catalog`, `caddy`, `litestream` active; no `/var/tmp/phase0*` leftovers.
- Local backups/temp removed after verification.
