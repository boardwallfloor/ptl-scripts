# End-to-end verification (Go app)

`prod-test.mjs` drives a real Chrome via `playwright-core` against a freshly seeded instance of the catalog and asserts **266 checks** covering the public storefront, tracking endpoints, and the entire admin panel (CRUD, variants, images/WebP/OG pipeline, inline toggles, import/export, settings, analytics, QR, auth/CSRF/rate limits, CSP-clean rendering).

## Run

```bash
cd e2e
npm install            # playwright-core only (uses your installed Chrome/Chromium)
./run.sh               # builds binary → seeds temp DB → serves :8091 → runs checks → cleans up
```

Requirements: Go ≥ 1.26, Node ≥ 20, Chrome/Chromium at `/usr/bin/google-chrome` (override with `CHROME_PATH=/path/to/chrome`), `curl`. Use `KEEP_DATA=1 ./run.sh` to keep the temporary database (`APP_DB_PATH` is printed in the seed log path) for inspection. Set `PORT` to change the port.

Fixtures in `fixtures/` are tiny generated images used for upload tests (`test1.png` 1600×1200, `test2.jpg` 900×1200, `bad.png` invalid bytes). They are checked in so the suite has no runtime Python/PIL dependency.

## What is covered

- **Public (HTTP + browser):** home, catalog pagination/sort/category/Ready Stock/search by name + SKU + variant SKU, HTMX partial swaps with URL sync & clean query strings, chips/reset, empty state, mobile drawer/filter toggle, category pages, PDP gallery thumbnails + mobile swipe, variant switching (SKU/price override/hidden strike/OOS/Pre-Order/CTA labels/sticky bar), copy link, `?src=qr` propagation, 404s, canonical/OG/Twitter/JSON-LD, sitemap/robots/healthz, cache/security headers, self-hosted fonts.
- **Tracking:** `/go/wa` (order + availability templates, variant id, default variant fallback, unknown slug), `/go/shopee` (marketplace URL + fallback when empty), `/api/e` beacon dedupe, bot/prefetch filtering, invalid payloads.
- **Admin:** auth redirect, login CSRF, 5-failure rate limit → 429, session cookie flags, admin POST without CSRF → 403, dashboard, categories (create/validate/rename/reorder/delete guard), product validation, create/edit with variants, duplicate (slug/SKU suffixes, draft), slug change 301, delete with shared-image protection, image upload (PNG/JPEG → WebP 1200/400 + OG JPEG 1200×630, invalid file rejected, primary/reorder/alt/delete + derivative removal), inline HTMX toggles (stock/publish/featured, variant-product stock rule), draft preview, CSV + XLSX export, CSV import preview + apply (prices/promo/variant override/variant stock/derived stock/cleared fields/invalid rows/skipped unknown SKU), XLSX round-trip, settings validation + public reflection, analytics page + CSV + sources + dedupe, QR PNG/SVG + attachment + auth, logout.
- **CSP-clean pass:** every public and admin page is loaded in a fresh context *without* bypassing CSP and must produce zero console/page errors.
