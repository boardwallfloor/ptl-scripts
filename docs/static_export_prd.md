# PRD: Static HTML Export (`catalog export-static`)

**Document status:** Ready for implementation (targets existing `Katalog` Go repository)  
**Target host:** Cloudflare Pages (Free tier: unlimited static bandwidth, max 20,000 files, max 25 MiB/file)  
**Primary use cases:**
1. **Interactive client demo** on a free `*.pages.dev` URL (using `seed-demo` data + `-noindex`)
2. **Optional zero-VPS production mode** (`Rp0/mo` hosting, client pays `.id` domain only; local `/admin` exports & deploys)

---

## 1. Objective

Add a deterministic, repeatable CLI subcommand (`catalog export-static`) that renders the existing **Katalog** storefront into a self-contained static directory (`dist/`) deployable directly to **Cloudflare Pages**—with **zero broken links**, intact SEO/OG metadata, working WhatsApp/Shopee outbound buttons, and no dependency on a running Go server.

### Out of Scope
- Exporting `/admin/*` (remains local-only via `catalog serve`)
- Server-side click analytics (`POST /api/e`, `/admin/analitik`) and `/healthz`
- Live runtime HTMX partial endpoints (`HX-Request: true`)
- Replacing the dynamic Go server build (normal `catalog serve` behavior stays untouched)

---

## 2. CLI Interface

```text
catalog export-static [flags]
```

| Flag | Default | Description |
| :--- | :--- | :--- |
| `-out` | `dist` | Output directory for static site files |
| `-base-url` | `APP_BASE_URL` | Public origin used in canonicals, OG URLs, JSON-LD, `sitemap.xml`, `robots.txt`, and WA links (no trailing slash). Example: `https://katalog-demo.pages.dev` |
| `-clean` | `true` | Remove existing contents of `-out` before exporting |
| `-noindex` | `false` | Add `X-Robots-Tag: noindex, nofollow` to `_headers`, emit `Disallow: /` in `robots.txt`, and skip/mark meta robots for demo deployments |
| `-client-filter` | `true` | Emit `static/search-index.json` so keyword search and "Hanya Ready Stock" filtering still work client-side (no server required) |
| `-fail-on-missing-media` | `true` | Fail the export if a referenced product image file is missing from `APP_MEDIA_DIR` |

*(Uses existing `APP_DB_PATH`, `APP_MEDIA_DIR`, and `APP_PAGE_SIZE` env vars.)*

---

## 3. Functional Requirements

### 3.1 Exported Routes & Output Mapping
Reuse the existing `internal/app` HTTP handler via `httptest.NewRecorder()` (no live TCP port needed) so rendered HTML stays identical to production. Never send `HX-Request: true` during export.

| Dynamic Route | Static Output File | Notes |
| :--- | :--- | :--- |
| `GET /` | `index.html` | Home page |
| `GET /produk` | `produk/index.html` | Page 1 of all published products |
| `GET /produk?page=N` | `produk/page/N/index.html` | Pages `2..last` (rewrite pagination links in static mode) |
| `GET /c/{slug}` | `c/{slug}/index.html` | Every category with published products (plus `page/N/index.html` if paginated) |
| `GET /p/{slug}` | `p/{slug}/index.html` | Every published product only (exclude drafts) |
| `GET /sitemap.xml` | `sitemap.xml` | Generated with `-base-url` (empty or omitted if `-noindex`) |
| `GET /robots.txt` | `robots.txt` | Normal allow rules in prod; `Disallow: /` when `-noindex` |
| Not Found page | `404.html` | Cloudflare Pages automatically serves `404.html` for missing routes |

### 3.2 Rewriting Dynamic Links & Endpoints (Static Mode)
When rendering in static export mode (via a small config flag or template context `IsStatic: true`):

1. **Outbound CTAs (`/go/wa/{slug}` & `/go/shopee/{slug}`):**
   - Replace `/go/wa/{slug}` links directly with the resolved `https://wa.me/{number}?text=...` URL built by `internal/domain` (respecting default variant / out-of-stock question wording).
   - Replace `/go/shopee/{slug}` links directly with the product's actual marketplace URL (`rel="noopener noreferrer"`).
   - Remove/omit links if a product has no marketplace URL configured.
2. **Variant switching on PDP (`/p/{slug}`):**
   - Ensure the existing client-side `site.js` updates the **WhatsApp `wa.me` href directly** when the shopper switches variants (not just `/go/wa/{slug}?v=...`).
3. **Analytics beacon (`POST /api/e`):**
   - Suppress/disable beacon requests in static mode so browsers produce zero `404` or `405` console errors.
4. **Pagination & internal links:**
   - Ensure pagination links point to clean static paths (`/produk/page/2/`, `/c/{slug}/page/2/`) instead of query strings (`?page=2`), which static hosts ignore for file lookup.
5. **Search / filter / sort form:**
   - If `-client-filter=true`: emit `search-index.json` (lightweight array: `name`, `slug`, `sku`, `category_slug`, `price_idr`, `promo_price_idr`, `stock_status`, `thumb_url`, `wa_url`, `shopee_url`) and let a tiny enhancement in `site.js` filter/sort `/produk` client-side without calling the server.
   - If `-client-filter=false`: gracefully hide/disable the search input and sort dropdown while keeping category links (`/c/{slug}`) working normally.
6. **Draft previews (`?preview=1`):** Never exported.

### 3.3 Assets & Media Copy
- **Static assets (`statics/` from `embed.go`):** Copy all fingerprinted assets (CSS, JS, self-hosted fonts, favicon, default placeholder images) to `dist/static/…` preserving exact paths referenced by templates.
- **Media (`data/media`):** Copy **only** derivatives (`1200.webp`, `400.webp`, `og.jpg`) referenced by published products into `dist/media/<productID>/…`. Ignore orphaned files and drafts.
- **Size guard:** Print a warning if any single file exceeds 25 MiB or if total exported file count approaches 20,000 (Cloudflare Pages Free caps).

### 3.4 Cloudflare Pages Platform Files
1. **`dist/_redirects`:**
   - Export all product slug-history redirects from SQLite as `301` rules:
     ```text
     /p/{old-slug} /p/{new-slug} 301
     ```
   - Truncate/warn if exceeding Cloudflare Pages' limit of 2,000 static redirects.
2. **`dist/_headers`:**
   - Preserve strict CSP (adjusting `connect-src 'self'` if needed and dropping unused inline permissions), `X-Frame-Options: DENY`, `X-Content-Type-Options: nosniff`, `Referrer-Policy`.
   - Set immutable caching on fingerprinted static assets and hashed media:
     ```text
     /static/*
       Cache-Control: public, max-age=31536000, immutable
     /media/*
       Cache-Control: public, max-age=31536000, immutable
     ```
   - When `-noindex=true`, prepend:
     ```text
     /*
       X-Robots-Tag: noindex, nofollow
     ```

### 3.5 Summary Output (CLI)
On completion, print a concise summary to stdout:
- Export path & `-base-url`
- Counts: pages rendered, products, categories, media files copied, redirect rules
- Total output size (MB) and total file count (vs. Cloudflare's 20,000-file cap)
- Warning list (e.g., missing media if `-fail-on-missing-media=false`, products without marketplace URLs)

---

## 4. Non-Functional Requirements

- **Deterministic & fast:** Exporting the 20-product demo catalog should complete in **< 2 seconds** on a standard laptop.
- **Zero regressions:** `go test ./...` and `online-catalog-template/scripts/e2e.sh` (all 266 dynamic-server checks) must continue passing unchanged.
- **Safe failure:** If rendering any page returns a non-`200` status (other than intentional `404.html`), abort with a non-zero exit code and English error message naming the failing route.
- **No PII / secrets leaked:** Never export SQLite DB files, `.env` values, admin emails, session hashes, or analytics events into `dist/`.

---

## 5. Verification & Acceptance Criteria

- [ ] `./bin/catalog export-static -out dist -base-url https://katalog-demo.pages.dev -noindex` succeeds with exit code `0`.
- [ ] Zero references to `/admin`, `/go/wa/`, `/go/shopee/`, `/api/e`, or `http://localhost:8080` remain inside any exported HTML file (except intentional non-link mentions if any).
- [ ] All `<img src>`, `<link href>`, `<script src>`, and `<a href>` internal paths resolve to existing files in `dist/`.
- [ ] Serving `dist/` locally (e.g., `npx wrangler pages dev dist` or a static file server) shows zero console/404 errors on home, `/produk`, `/c/{slug}`, `/p/{slug}` (including variant switching and tapping WA/Shopee CTAs).
- [ ] `npx wrangler pages deploy dist --project-name katalog-demo` deploys cleanly and renders properly on a 390 px mobile viewport.
- [ ] `_headers` contains `X-Robots-Tag: noindex, nofollow` when `-noindex` is set, and omits it when `-noindex=false`.
- [ ] `_redirects` includes renamed product slug `301` entries.
- [ ] Draft products and unreferenced media files are absent from `dist/`.
- [ ] Add unit/integration test(s) covering `export-static` output structure, link rewriting, `-noindex` headers, and draft exclusion.
