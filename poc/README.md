# Katalog POC — Cat.com-inspired online catalog

Static, dependency-free HTML/CSS/JS proof of concept for the **online catalog only** Phase 1 scope in [`../online_catalog_prd.md`](../online_catalog_prd.md). The look and layout adapt the structure and visual language of [`cat.com/en_US/products/new.html`](https://www.cat.com/en_US/products/new.html) (yellow/black palette, condensed headings with a yellow dash, bordered cards, angled hero, grey multi-column footer) to a catalog that routes buyers to **WhatsApp** or **Shopee** instead of a cart/checkout.

> **Status:** this folder is the original static **design POC**. The production Phase 1 implementation (Go + HTMX + SQLite + admin panel + admin analytics + backups) now lives at the repository root — see [`../README.md`](../README.md) and [`../deploy/RUNBOOK.md`](../deploy/RUNBOOK.md).

> **Everything is a placeholder.** Brand "TOKO", contacts, prices, stock, products and all 86 images are dummy data. No Caterpillar/Cat logos, photos, copy or trademarks are used. The implementation plan is in [`../PLAN.md`](../PLAN.md).

## View it

```bash
# Option A — just open the file
open index.html            # or double-click poc/index.html

# Option B — local server (recommended; needed for the automated checks)
cd poc && python3 -m http.server 8765
# → http://127.0.0.1:8765/index.html
```

| Page | File | What to try |
| :--- | :--- | :--- |
| Home | `index.html` | Hero, "Kategori" dropdown, category tiles, featured products, WA/Shopee band, FAQ accordion |
| Catalog | `catalog.html` (also `/catalog.html?cat=alat-dapur&stock=ready`) | Search name/SKU, category radios, "Hanya Ready Stock", 3 sorts, chips, pagination (9/page), empty state, mobile "Filter Produk" toggle |
| Product detail | `p/botol-minum-termos-500-ml.html` (20 pages) | Gallery thumbs + mobile swipe, variant switch → price/SKU/stock badge/hint/WA link, OOS variant ("Hijau Army"), copy link, sticky mobile bar |

Examples worth opening:

- `p/botol-minum-termos-500-ml.html` — promo price, 3 variants (one Habis), Shopee button
- `p/headphone-wireless-over-ear.html` — switching to "Putih" changes the badge to **Pre-Order**
- `p/kabel-data-usbc-1-m.html` — "2 m" variant overrides price to Rp54.000
- `p/sendok-takar-set-5.html` — no Shopee URL → **Beli di Shopee** hidden, cards fall back to "Detail ›"
- `p/jam-dinding-minimalis-30-cm.html` — **Habis / Out of Stock** product (WA CTA becomes "Tanya Ketersediaan")
- `p/botol-minum-termos-500-ml.html?src=qr` — QR attribution preserved into the WA message (`?src=qr`)

### Screenshots (generated from this POC)

| Desktop 1440px | Mobile 390px |
| :--- | :--- |
| ![Home desktop](screenshots/home-desktop.jpg) | ![Home mobile](screenshots/home-mobile.jpg) |
| ![Catalog desktop](screenshots/catalog-desktop.jpg) | ![Catalog mobile](screenshots/catalog-mobile.jpg) |
| ![PDP desktop](screenshots/pdp-desktop.jpg) | ![PDP mobile](screenshots/pdp-mobile.jpg) |

Also checked at **360px** (small phone) and **768px** (tablet) — no horizontal overflow, category tiles 2-up, PDP sticky buy bar, horizontal cards ≤640px.

## What the POC implements (PRD mapping)

| PRD requirement | POC implementation |
| :--- | :--- |
| §3.1 Home / landing | Hero, 4 featured categories, 6 featured products, benefits, 3-step how-to, FAQ, footer |
| §3.1 Category filter, search, in-stock toggle, sort | Filter rail (4 categories + counts), search by name / SKU / **variant SKU**, "Hanya Ready Stock", sort Terbaru / Harga Terendah / Harga Tertinggi, removable chips, reset |
| §3.1 Pagination | 9 per page (20 dummy products → 3 pages); production plan = 24 per page |
| §3.1 Stock visibility | `Ready Stock` (yellow), `Pre-Order` (outlined), `Habis / Out of Stock` (grey) on cards, PDP and variant pills; OOS items stay visible |
| §3.2 Media gallery | 4 images/product, thumbnail switching, touch swipe, lazy loading below the fold |
| §3.2 Core info | Name, SKU, price + strike-through promo + "Hemat" pill, category, summary, 2-paragraph description, variants with per-variant SKU / price override / stock |
| §3.2 CTAs | Yellow **Pesan via WhatsApp** with pre-filled text (name, variant, SKU, price, status, URL); black **Beli di Shopee** in new tab with `rel="noopener noreferrer"`, hidden when no URL; OOS switches to "Tanya Ketersediaan" template |
| §3.2 Related products | 4 items from the same category on every PDP |
| §3.3 SEO & sharing | Clean slugs, per-page `<title>`/description/canonical, OpenGraph + Twitter tags, `Product` JSON-LD (IDR price, `InStock`/`PreOrder`/`OutOfStock`), `sitemap.xml` (22 URLs), `robots.txt` |
| §3.4 Admin, §3.5 differentiators | **Not in POC** (public catalog only). Planned in `PLAN.md` §6.6–6.7; POC includes the tracking hooks the admin analytics will consume |
| §3.5 Click analytics | POC stub: `view`, `wa_click`, `shopee_click`, `share_copy` events → `console.debug` + `localStorage['toko_poc_events']`. Production: `/go/wa/{slug}`, `/go/shopee/{slug}` redirects + `/api/e` view beacon persisted to SQLite |

## Automated checks

`e2e/test.mjs` drives real Chrome via `playwright-core` and asserts **111 checks** across desktop + mobile viewports, 6 product pages, site-wide links, metadata and sitemap.

```bash
cd poc && python3 -m http.server 8765 &     # serve the POC
cd poc/e2e && npm install                    # installs playwright-core (no bundled browser)
CHROME_PATH=/usr/bin/google-chrome npm test  # or set CHROME_PATH to any Chrome/Chromium binary
```

Result on this build: **111 passed, 0 failed**.

- Home (8): title, 6 featured cards, 4 category tiles, hero, dropdown open/Escape, no overflow.
- Catalog (41): pagination page 1/2/3, counts, category → 5, Ready Stock → 3, SKU prefix `TKO-DP-00` → 5, variant SKU `HTM` → 5, name `termos` → 1, price asc/desc order, chips, reset, empty state, URL state restore (`cat`, `stock`, `q`), mobile filter toggle, horizontal cards, drawer, no overflow.
- Product detail (43): default promo price/strike/badge/SKU, WA prefill content (order + availability templates), variant switching (Krem → SKU/WA update; Hijau Army → Habis badge, CTA label, hint, sticky label; Hitam restore; Putih → Pre-Order), thumbnails, copy link, tracking stub events, Shopee `target`/`rel`, hidden Shopee when unconfigured, variant price override, OOS product, `?src=qr` preservation, mobile sticky bar, touch swipe, no overflow.
- Site-wide (19): 22 pages generated, single `<h1>` per page, all `<img>` have `alt`, 20 valid `Product` JSON-LD blocks, 33 internal link targets exist, sitemap 22 URLs, robots.txt, 22 local URLs return 200, OG/Twitter/meta/canonical assertions, zero console/page errors.

The suite was also run from this exact folder (`poc/e2e`) against `poc/` served on port 8765.

## Structure

```
poc/
├── index.html, catalog.html, p/*.html     # generated POC site (22 pages)
├── assets/{css/styles.css, js/app.js, img/…}   # copied/generated by the build
├── sitemap.xml, robots.txt                # generated SEO artifacts
├── screenshots/                           # desktop + mobile captures
├── build.mjs                              # static generator (node build.mjs)
├── src/
│   ├── data.mjs                           # placeholder brand, 4 categories, 20 products, FAQ, copy
│   └── assets/{css/styles.css, js/app.js} # source CSS/JS (copied into assets/ on build)
└── e2e/{test.mjs, package.json}           # Playwright-core checks (111 assertions)
```

Rebuild after editing `src/data.mjs`, CSS or JS:

```bash
node build.mjs        # run from poc/ (or: node poc/build.mjs from repo root)
```

- `src/data.mjs` — change `site` (brand, WhatsApp number, marketplace URL, domain, hero copy) or `products` / `categories`; everything (cards, PDPs, WA links, JSON-LD, sitemap) is derived.
- Placeholder art is generated by `build.mjs`: product photos (`assets/img/products/{slug}-{1..4}.svg`), category tiles (`assets/img/cat-*.svg`), hero (`hero-placeholder.svg`), OG fallback (`og-placeholder.svg`).
- No frameworks, no build dependencies — only Node ≥18 to regenerate.

## POC-only choices → production

| In the POC | In production (`PLAN.md`) |
| :--- | :--- |
| JS filters/sorts/paginates 20 cards in the browser | Server-side queries + HTMX partial swap (`GET /produk?...`), same query keys |
| `catalog.html`, `p/{slug}.html` | `/produk`, `/c/{slug}`, `/p/{slug}` with 301s from old slugs |
| WA/Shopee links go direct to `wa.me` / marketplace | `/go/wa/{slug}?v=&src=` and `/go/shopee/{slug}` → record click → 302 |
| Events stored in `localStorage` | `click_events` + `click_daily` in SQLite, `/admin/analitik` |
| SVG placeholder images | JPEG/PNG/WebP upload → EXIF-stripped WebP 1200px + 400px, raster 1200×630 OG image |
| Google Fonts CDN | Self-hosted subset `woff2`, preloaded |
| Dummy data in `src/data.mjs` | SQLite + `/admin` CRUD, CSV/XLSX import-export |

## Known limitations of the POC

- No admin panel, no backend, no persistence — by design (public catalog POC only).
- OG images reference SVG placeholders; WhatsApp/Facebook need raster images — addressed by the production pipeline.
- Fonts load from Google Fonts, so offline rendering falls back to system sans-serif (Arial / Arial Narrow); layout still holds.
- Filtering is client-side, so with JavaScript disabled all 20 products are listed (links and PDP pages still work fully; only WA prefills use the default variant).
- `?src=qr` is preserved and tracked in the stub; actual QR generation is an admin feature planned for M3.
- All names, prices, stock states, URLs and contact details are fictional placeholders for layout evaluation.
