# Live VPS Phase 0 benchmark — 2026-12-24

Goal: validate/measure the Phase 0 admin/dashboard benchmark on the **live VPS** (`80.43.2.76`, `vps.onlineshop.id`) using the deployed binary and production path, while keeping destructive admin CRUD off the production database.

Raw data in [`raw/`](raw/):
- `admin-bench-vps.json` / `admin-bench-vps.log` — full 59-scenario admin POST + dashboard GET harness run **on the live VPS** against an isolated temp DB/media using the deployed `/usr/local/bin/catalog` binary.
- `microbench-vps.txt` — Go handler/settings/theme microbenchmarks **on the live VPS** (`Intel Xeon E5-2680 v3 @ 2.50GHz`, 1 vCPU).
- `live-admin-read.json` — live production authenticated dashboard/read load test through `https://demo-catalog.boardwallfloor.cloud`.
- `monitor-live-admin.csv` — 1 s live VPS monitor samples during the live production admin read test.
- `live-prod-db-before.txt` / `live-prod-db-after.txt` — live DB counts/sizes around the read test.

---

## 1. Environment

| Property | Value |
| :--- | :--- |
| Target | `https://demo-catalog.boardwallfloor.cloud` (Cloudflare proxy → Caddy → app) |
| VPS | `80.43.2.76` (`vps.onlineshop.id`), 1 vCPU, 453 MB RAM, 1 GB swap |
| Live binary | `catalog 05e38fd-htmlcache-20261224` (`/usr/local/bin/catalog`) |
| VPS CPU for microbench | Intel(R) Xeon(R) E5-2680 v3 @ 2.50GHz |
| Live DB at time of test | 19 products, 4 categories |
| Controller | local workstation (admin read test via Cloudflare); previous stress suites under `docs/load-tests/2026-12-24-htmlcache/` |

## 2. Full admin POST/CRUD + dashboard benchmark on the live VPS

Per the safety rule, destructive CRUD/write scenarios were **not** sent to the production database. Instead the exact `scripts/admin-bench.mjs` harness was run **on the live VPS** against `/usr/local/bin/catalog` (the live deployed binary) with a fresh isolated temp DB + temp media directory bound to loopback (`127.0.0.1:42447`). This tests the VPS CPU/disk/OS with the production binary and all 59 scenarios/404 requests, with zero changes to production data.

Command (run on the VPS with temp Node v22.22.2; all temp files removed afterward):

```bash
cd /var/tmp/phase0-src
/var/tmp/phase0-node/bin/node scripts/admin-bench.mjs \
  --binary /usr/local/bin/catalog --tmp-dir /var/tmp \
  --reads 15 --heavy-reads 5 --writes 8 --import-rows 100 \
  --out /var/tmp/phase0-admin-bench-live-vps.json
```

Result: **`==> ADMIN BENCH STATUS: PASS (59 scenarios, 404 requests)`**, 0 errors, 0 server warnings. Two extra `import.job_poll` requests vs local 402 because the background import finished in 204 ms (4 polls instead of 2).

### Live VPS read/dashboard side (p50 / p95 / max ms)

| Scenario | n | p50 | p95 | max | rps |
| :--- | ---: | ---: | ---: | ---: | ---: |
| `dashboard` | 15 | 8.12 | 11.37 | 11.37 | 123.2 |
| `dashboard.tab.produk` | 15 | 7.55 | 15.64 | 15.64 | 118.8 |
| `dashboard.tab.produk.search` | 15 | 5.07 | 8.09 | 8.09 | 182.5 |
| `dashboard.tab.produk.new` | 15 | 3.85 | 10.75 | 10.75 | 226.1 |
| `dashboard.tab.produk.edit` | 15 | 4.79 | 9.03 | 9.03 | 189.6 |
| `dashboard.tab.kategori` | 15 | 4.32 | 7.22 | 7.22 | 210.1 |
| `dashboard.tab.pengaturan` | 15 | 6.94 | 11.13 | 11.13 | 130.2 |
| `dashboard.tab.impor_ekspor` | 15 | 3.38 | 6.13 | 6.13 | 280.9 |
| `dashboard.tab.impor_riwayat` | 15 | 4.11 | 7.98 | 7.98 | 241.8 |
| `dashboard.tab.impor_riwayat_live` | 15 | 2.43 | 4.95 | 4.95 | 365.1 |
| `dashboard.tab.analitik.7d` | 15 | 4.69 | 15.20 | 15.20 | 144.9 |
| `dashboard.tab.analitik.30d` | 15 | 5.63 | 21.41 | 21.41 | 135.5 |
| `dashboard.tab.analitik.all` | 15 | 3.67 | 8.04 | 8.04 | 232.9 |
| `export.csv` | 5 | 9.36 | 9.94 | 9.94 | 111.0 |
| `export.xlsx` | 5 | 28.84 | 31.32 | 31.32 | 37.8 |
| `analytics.csv` | 5 | 2.29 | 3.44 | 3.44 | 380.4 |
| `qr.home.png` | 5 | 18.80 | 25.03 | 25.03 | 51.3 |
| `qr.home.svg` | 5 | 3.71 | 4.17 | 4.17 | 306.0 |
| `qr.product.png` | 5 | 15.80 | 18.76 | 18.76 | 61.3 |
| `qr.product.svg` | 5 | 3.00 | 4.00 | 4.00 | 314.3 |
| `import.job_page` | 5 | 9.07 | 9.75 | 9.75 | 126.7 |
| `admin.dashboard.after_import` | 5 | 11.01 | 12.53 | 12.53 | 95.2 |
| `export.csv.after_import` | 3 | 30.77 | 31.93 | 31.93 | 33.3 |
| `export.xlsx.after_import` | 3 | 106.99 | 120.94 | 120.94 | 10.3 |
| `dashboard.tab.impor_riwayat.after_import` | 5 | 6.24 | 15.29 | 15.29 | 119.6 |

### Live VPS admin POST actions (p50 / p95 / max ms)

| Scenario | n | p50 | p95 | max | rps |
| :--- | ---: | ---: | ---: | ---: | ---: |
| `auth.login_page` | 5 | 7.08 | 21.79 | 21.79 | 102.8 |
| `auth.login_bad_csrf` | 1 | 64.31 | 64.31 | 64.31 | 15.6 |
| `auth.login_wrong_password` | 1 | 276.84 | 276.84 | 276.84 | 3.6 |
| `auth.login` | 4 | 73.70 | 107.19 | 107.19 | 11.8 |
| `product.create` | 8 | 5.37 | 11.95 | 11.95 | 168.0 |
| `product.update` | 8 | 4.87 | 20.36 | 20.36 | 116.2 |
| `product.toggle` | 8 | 3.29 | 12.79 | 12.79 | 190.3 |
| `product.duplicate` | 8 | 3.96 | 6.22 | 6.22 | 233.4 |
| `product.delete` | 16 | 3.36 | 7.77 | 7.77 | 252.0 |
| `product.create_validation_fail` | 1 | 11.70 | 11.70 | 11.70 | 85.5 |
| `product.bulk_delete` | 3 | 6.20 | 7.61 | 7.61 | 161.0 |
| `image.upload` | 3 | 1129.08 | 1167.46 | 1167.46 | 0.9 |
| `image.primary` | 3 | 3.29 | 6.72 | 6.72 | 229.1 |
| `image.move` | 6 | 3.48 | 11.12 | 11.12 | 194.5 |
| `image.alt` | 3 | 4.72 | 7.87 | 7.87 | 180.2 |
| `image.delete` | 3 | 4.77 | 5.15 | 5.15 | 204.7 |
| `category.create` | 8 | 2.64 | 8.85 | 8.85 | 282.1 |
| `category.update` | 8 | 2.86 | 24.85 | 24.85 | 159.1 |
| `category.move` | 16 | 2.67 | 24.09 | 24.09 | 198.9 |
| `category.delete` | 10 | 2.81 | 30.87 | 30.87 | 157.7 |
| `category.create_svg_upload` | 1 | 24.64 | 24.64 | 24.64 | 40.6 |
| `category.update_svg_to_unicode` | 2 | 5.18 | 5.38 | 5.38 | 189.4 |
| `category.create_svg_code` | 1 | 6.40 | 6.40 | 6.40 | 156.3 |
| `settings.save` | 6 | 7.59 | 10.48 | 10.48 | 127.2 |
| `settings.save_with_uploads` | 3 | 532.75 | 537.89 | 537.89 | 1.9 |
| `settings.validation_fail` | 1 | 11.92 | 11.92 | 11.92 | 83.9 |
| `settings.save_full` | 3 | 9.44 | 21.83 | 21.83 | 77.3 |
| `import.preview` | 1 | 37.66 | 37.66 | 37.66 | 26.6 |
| `import.apply_request` | 1 | 81.81 | 81.81 | 81.81 | 12.2 |
| `import.job_poll` | 4 | 8.23 | 19.10 | 19.10 | 89.2 |
| `import.apply_total` | 1 | 203.92 | 203.92 | 203.92 | 4.9 |
| `import.preview_invalid_rows` | 2 | 9.38 | 11.79 | 11.79 | 94.4 |
| `auth.logout` | 3 | 6.22 | 13.10 | 13.10 | 122.2 |
| `auth.login_rate_limited` | 1 | 7.90 | 7.90 | 7.90 | 126.6 |

### VPS vs local loopback baseline (p50 ms)

| Scenario | Local loopback (`2026-12-24-phase0-baseline`) | Live VPS isolated | Slowdown |
| :--- | ---: | ---: | ---: |
| dashboard `/admin/` | 1.87 | 8.12 | 4.3× |
| product list `/admin/produk` | 2.03 | 7.55 | 3.7× |
| settings page `/admin/pengaturan` | 2.00 | 6.94 | 3.5× |
| analytics 7d | 0.95 | 4.69 | 4.9× |
| product create | 0.89 | 5.37 | 6.0× |
| product update | 0.99 | 4.87 | 4.9× |
| image upload (2 files) | 208.55 | 1129.08 | 5.4× |
| settings save + uploads (4 files) | 129.90 | 532.75 | 4.1× |
| import 100 rows total | 36.91 | 203.92 | 5.5× |
| export CSV (20 products) | 2.28 | 9.36 | 4.1× |
| export XLSX (20 products) | 7.09 | 28.84 | 4.1× |
| QR home PNG | 6.83 | 18.80 | 2.8× |
| login (success) | 23.91 | 73.70 | 3.1× |

The live VPS is ~3–6× slower per request than the local Ryzen test machine, with media processing (`image.upload`, settings uploads, import) remaining the dominant admin latency.

### Live VPS Go microbenchmarks (`-benchtime=200ms`)

| Benchmark | Local ns/op | VPS ns/op | VPS/local |
| :--- | ---: | ---: | ---: |
| Catalog home `/` | 972,474 | 7,425,576 | 7.6× |
| Catalog `/produk` | 1,068,487 | 4,394,259 | 4.1× |
| Product detail `/p/...` | 901,082 | 3,473,754 | 3.9× |
| Admin `/admin/` dashboard | 898,530 | 3,484,918 | 3.9× |
| Admin `/admin/produk` list | 1,118,230 | 4,075,580 | 3.6× |
| Admin `/admin/pengaturan` | 1,114,200 | 3,694,049 | 3.3× |
| Admin `/admin/analitik?range=7` | 379,613 | 1,408,638 | 3.7× |
| `store.Settings()` read | 30,564 | 140,606 | 4.6× |
| `branding.FromSettings` | 9,619 | 45,229 | 4.7× |
| `render.BuildSite` | 12,430 | 51,510 | 4.1× |

## 3. Live production authenticated dashboard/read load test

Read-only GET workload against the real production URL through Cloudflare + Caddy + live app + live SQLite DB, using a real admin session cookie (logged in via `/admin/masuk`, verified `GET /admin/` and `GET /admin/produk` return `200` authenticated HTML, logged out afterward and cookie file deleted).

Mix (17 admin read paths, weighted): `/admin/`=10, `/admin/produk`=8, `/admin/produk?q=tumbler`=4, `/admin/produk/baru`=4, `/admin/produk/2`=4, `/admin/kategori`=4, `/admin/pengaturan`=4, `/admin/impor-ekspor`=3, `/admin/impor/riwayat`=3, `/admin/impor/riwayat/live`=3, `/admin/analitik?range=7`=4, `/admin/analitik?range=30`=2, `/admin/analitik?range=all`=1, `/admin/analitik.csv`=1, `/admin/ekspor.csv`=1, `/admin/qr/home.svg`=1, `/admin/qr/home.png`=1.

Run: warmup 2 s at c=2; stages `2:3,5:4,10:4`; timeout 10 s; `loadtest.go` with redirect following disabled (3xx surface as errors); 25 s VPS monitor.

| Stage | requests | rps | avg ms | p50 ms | p90 ms | p95 ms | p99 ms | max ms | statuses |
| :--- | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: | :--- |
| warmup c=2 | 44 | 21.3 | 92.4 | 84.3 | 100.9 | 130.6 | 267.4 | 267.4 | 200 ×44 |
| c=2 | 71 | 23.2 | 86.2 | 79.4 | 113.7 | 139.7 | 206.3 | 206.3 | 200 ×71 |
| c=5 | 187 | 45.8 | 109.1 | 83.6 | 147.8 | 185.0 | 739.0 | 757.7 | 200 ×187 |
| c=10 | 183 | 40.5 | 246.7 | 164.8 | 528.8 | 670.8 | 818.0 | 821.8 | 200 ×183 |

- **485/485 requests OK (0 errors)**, every response `200`; verified from `activity_logs` rows in the window: 485 `admin.request` rows with status `200`, no `/admin/masuk` redirect rows.
- Live VPS monitor (25 samples): CPU **avg 19.4% / max 67.7%**, load1 0.2–0.6, memory used 173.2–182.1 MB of 453 MB (available 270.9–279.8 MB), catalog RSS 20.3–23.6 MB avg 22.5, Caddy RSS 37.6–40.1 MB, Litestream RSS 30.4–32.6 MB, established :443 conns 30–31, :8080 conns 10.
- Live DB: products 19 / categories 4 unchanged; `activity_logs` 4027 → 4512 (+485 exactly one row per authenticated request), `audit_logs` 30 → 30, sessions 46 → 46; DB 1.97 MB → 2.23 MB, WAL unchanged 7.58 MB. After logout: `activity_logs` 4514, `audit_logs` 31, sessions 45. No SQLite errors/timeouts.
- Through Cloudflare, c=5 gives the best throughput (~45.8 rps) with p50 ~84 ms; at c=10 the origin/monitor shows CPU peaks 68% and p95 rises to ~671 ms (throughput slightly drops to 40.5 rps).

## 4. Notes / caveats

- Destructive CRUD, uploads, settings mutations, imports, and rate-limit probes were executed only against the isolated temp instance **on the live VPS** with the deployed binary; production data was not mutated (19 products / 4 categories unchanged).
- Production admin reads log one `activity_logs` row per request, so the live DB grew by 485 activity rows during the valid run (plus a few rows from login/logout/setup). Earlier discarded probe attempts with a malformed cookie header (missing cookie name / followed redirects) created redirect activity rows in `/admin/masuk`; `scripts/loadtest.go` was fixed to strip an optional `Cookie:` prefix and to not follow redirects by default, and the final run was verified by status/path counts. Total `activity_logs` now includes those discarded probe rows; no product/category/audit content changes were made.
- All temp VPS files (`/var/tmp/phase0-*` Node tar/source/temp DB/media/appbench) were removed after the run; the live `catalog`, `caddy`, and `litestream` services remained active and live disk usage returned to 32%.
- Local loopback baseline remains in `docs/load-tests/2026-12-24-phase0-baseline/` for code-level comparisons; this directory is the live VPS baseline.
