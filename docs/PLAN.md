# Implementation Plan — Online Product Catalog (Phase 1)

**Companion to:** `online_catalog_prd.md`
**Reference studied:** `https://www.cat.com/en_US/products/new.html` (+ `equipment.html`, `dozers.html`, a product detail page, live CSS tokens, desktop 1440px and mobile 390px renders — captured December 2026)
**POC:** removed from the tree (kept in git history); its design now lives in `templates/` + `statics/`

---

## Implementation status (delivered)

The full Phase 1 build described in this plan is implemented in this repository — see [`README.md`](README.md) for quick start, screenshots, PRD mapping and tests, and [`deploy/RUNBOOK.md`](../online-catalog-template/catalog-template/deploy/RUNBOOK.md) for production deployment.

| Area | Delivered |
| :--- | :--- |
| Public catalog | `/`, `/produk`, `/c/{slug}`, `/p/{slug}`, custom 404, `/sitemap.xml`, `/robots.txt`, `/healthz`; server-rendered + HTMX filters (works without JS), clean URL state, PDP variant/gallery/sticky-bar JS, OG/Twitter tags, JSON-LD, raster OG JPEG per upload, slug 301s |
| Admin | argon2id login, hashed sessions, CSRF, rate limiting; dashboard; product CRUD + variants + duplicate + delete; inline HTMX stock/publish/featured toggles; image upload → WebP 1200/400 + OG JPEG with primary/reorder/alt/delete; categories; settings; CSV/XLSX export + dry-run import; QR PNG/SVG; caption copy; analytics page + CSV |
| Tracking | `/go/wa/{slug}`, `/go/shopee/{slug}`, `/api/e` view beacon, buffered writes, `click_events` + `click_daily` rollups, source attribution, retention pruning |
| Ops | Static single binary (`CGO_ENABLED=0 -tags nodynamic`), embedded templates/static/migrations, self-hosted fonts, strict CSP, security headers, Caddy/systemd units, Litestream→R2, rclone media backup, maintenance timers, runbook |
| Verification | `go test ./...` passes; `online-catalog-template/scripts/e2e.sh` = **266 checks passed** (public, mobile, redirects/beacons, full admin flows, CSP-clean pass); steady-state RSS ≈ 25–40 MB; release binary ≈ 20 MB static |

### Deltas from the original plan (decided during implementation)

1. **Routes are Indonesian:** listing `/produk` (query `q`, `cat`, `stock=ready`, `sort`, `page`), category `/c/{slug}`, product `/p/{slug}`, admin auth `/admin/masuk` (login page + POST) and `POST /admin/keluar` (logout, replacing the PRD's `/admin/login`), plus `/admin/produk`, `/admin/kategori`, `/admin/pengaturan`, `/admin/impor-ekspor`, `/admin/analitik`, `/go/wa/{slug}`, `/go/shopee/{slug}`. Page size is `APP_PAGE_SIZE` (default 24; the E2E suite uses 9 to exercise pagination with 20 demo products).
2. **HTML caching:** `Cache-Control: public, max-age=0, s-maxage=300` + `Vary: HX-Request, HX-History-Restore-Request`, deliberately **without** `stale-while-revalidate` — browsers otherwise served a cached full page to htmx XHR requests for the same URL. htmx's own history is disabled (`"historyEnabled":false`); `site.js` pushes/replaces the cleaned URL on `htmx:afterRequest` (push for filters/sort/pagination/chips, replace for search typing) and reloads on `popstate`.
3. **HTMX wiring:** each filter control (category radios, stock checkbox, sort select, search input) carries its own `hx-get`/`hx-include="#filter-form"`; the form keeps the native submit trigger for Enter/no-JS. This avoided multi-trigger `from:` parsing errors. `includeIndicatorStyles:false` is set via `htmx-config` so htmx does not inject an inline `<style>` (keeps `style-src 'self'` strict).
4. **WhatsApp CTAs:** every CTA points to `/go/wa/{slug}?v={variantID}&src={source}`; the redirect handler builds the message from DB/settings. Missing `v` on a product with variants falls back to the first variant so listing-card clicks send a complete order message. Default sources: `wa`/`shopee` on the PDP, `home`/`katalog`/`related` on cards; incoming `?src=qr` is preserved into the shared product link.
5. **Image pipeline:** decode with `disintegration/imaging` (EXIF auto-orientation; re-encode strips metadata) + `gen2brain/webp` for lossy WebP. The production build uses `-tags nodynamic` so the encoder runs pure Go and the binary is fully static. Derivatives stored as `<productID>/<hash>-1200.webp`, `-400.webp`, `-og.jpg` (1200×630 JPEG for social previews).
6. **Specs on PDP:** no separate specs table (none in the PRD schema); the table is derived from real fields (SKU, category, prices, stock, variants, last updated) and free-form details live in the description.
7. **Import format:** single flat sheet for both CSV and XLSX (15 columns, product rows + variant rows with `parent_sku`); variant rows use `price_idr` as the override. Unknown SKUs are skipped and reported (never auto-created).
8. **Admin extras:** no in-panel password change (use `catalog admin reset-password`); `catalog seed-demo` loads the 20-product demo with generated placeholder images; `catalog cleanup` and `catalog prune` back the weekly maintenance timer.
9. **Docs & tests:** `README.md`, `deploy/RUNBOOK.md`, Go unit/integration tests and the `e2e/` Playwright suite were added. The original static POC was later removed (it remains in git history).
10. **Language convention:** routes and all user-facing copy/errors are Indonesian; developer-facing output (slog logs, request logs, CLI help/stdout/errors, internal sentinel/wrapped errors, test names) is English. Internal errors are logged in English and mapped to Indonesian messages in admin handlers (e.g. `store.ErrStockDerivedFromVariants` → "Produk memiliki varian; ubah stok per varian di halaman edit."; `store.ErrCategoryInUse` → "Kategori tidak dapat dihapus karena masih dipakai oleh produk…").

---

## 0. TL;DR

- We adapt **Cat.com's "New Products" visual system** — Cat Yellow `#FFCD11` + black + white, Roboto Condensed Bold headlines with a yellow dash, Noto Sans UI text, 1140px container, thin-bordered rounded cards, yellow slab CTAs, a clean multi-column grey footer, and an angled hero/card rhythm — into a **catalog-only** storefront: no cart, no accounts, no checkout.
- Every product surface does exactly four jobs from the PRD: **show the item, show stock status, show the IDR price (incl. promo), and route the buyer** to WhatsApp (pre-filled) or Shopee/marketplace. Product detail pages add variants, spec table, related products, SEO/OpenGraph/JSON-LD.
- The (now removed) POC was **22 static HTML pages** (home, catalog, 20 product pages) generated from one dummy dataset + 86 custom SVG placeholders, with working category filter, search (name + SKU + variant SKU), "Hanya Ready Stock" toggle, sorting, pagination, gallery (click + swipe), variant-driven price/stock/SKU/WhatsApp-prefill, sticky mobile buy bar, copy-link, and a click-tracking stub. Verified by **111 automated browser checks** (`poc/e2e/test.mjs`).
- Production build follows the PRD stack: **Go monolith + `html/template` + HTMX + SQLite (WAL) + Caddy + Cloudflare Free**, one binary, `//go:embed`, self-hosted WebP. The POC's JS behaviours map 1:1 to server-rendered partials and `/go/...` redirect endpoints (see §9).
- Estimated Phase 1 build: **~10–14 working days** after client inputs arrive (see §10–11).

---

## 1. Reference analysis: what we borrow from Cat.com, what we change

### 1.1 Page-by-page observations from the reference

| Cat.com page | What is notable | How we reuse it |
| :--- | :--- | :--- |
| `products/new.html` | 34px grey utility bar; white header with logo, text nav + carets, black-bordered search fused to a yellow submit button, "Sign in"; breadcrumb; 58px condensed H1 with a 40px yellow dash; intro paragraph; 5 white cards in a 3-col grid (image, condensed title, clamped copy, "LEARN MORE ›"); 2-column editorial links with top rules; light-grey footer with 7 link columns, social circles, brand list, legal row; black bottom strip. | Home + catalog page skeleton: utility bar, header, yellow-dash H1, category tiles (image + condensed title), product cards (extended with stock badge, price, CTA), editorial "Cara Pesan / Kenapa Belanja" columns, 4-column grey footer + black bar. |
| `products/new/equipment.html` | 4-up rounded category tiles (image centered, title centered), no price/CTA on tiles. | Home "Jelajahi Kategori" tiles (4-up desktop, 2-up mobile). |
| `products/new/equipment/dozers.html` | Sub-category tiles, promo tile, "Related Content" cards with blue chevron links. | Related products / editorial link pattern (blue calm removed; black uppercase links with chevron, yellow underline on hover). |
| Product detail page (`…/medium-dozers/15969993.html`) | Left: large image + thumbnail strip with active underline; right rail: breadcrumb-led H1, subtitle, 2 full-width CTAs (yellow primary, black-outline secondary), divider, "Key Specs" label/value pairs; below: centered "Overview" heading + prose; 3 grey "Benefits" cards; grey band sections; spec tables; related cards. | PDP structure exactly: gallery + thumbs (left), title/category/SKU/badges/price/summary/variants/CTAs/hint/key-specs/share (right), "Deskripsi Produk" centred prose, 3 grey benefit cards, spec table, "Produk Terkait" 4-up. |
| Mobile renders (390px) | Utility bar collapses; hamburger left, logo centred, account icon right, full-width search row below; list cards become **horizontal** (image left, text right). | Same mobile header pattern (WhatsApp icon replaces account icon); product cards switch to horizontal on ≤640px on home, catalog, related. |
| Live CSS tokens | `#ffcd11` accents, `5px solid #ffcd11` active-nav underline, Noto Sans + Roboto Condensed, 1140px content width, square-ish 4px buttons, borderless-feel flat surfaces. | Design tokens below. |

### 1.2 What we deliberately do **not** copy

| Cat.com element | Why not | Our replacement |
| :--- | :--- | :--- |
| Mega navigation (Products / Industries / Finance / Support / Company) | Catalog-only scope; too much surface for a small store. | "Kategori" dropdown with 4 category tiles + 5 flat links. |
| Sign in / accounts, dealer locator, "Build & Price", Rent/Used tabs, financing | Out of scope (PRD §1). | "Butuh bantuan?" → WhatsApp; "Ready Stock" quick filter. |
| "Request A Price" / "Find Dealer" CTAs | No lead-form workflow in Phase 1. | Yellow **Pesan via WhatsApp** + black **Beli di Shopee** (hidden when no link). |
| Heavy jobsite photography, brand marks, copy | Copyright/trademark; imagery is placeholder for now. | Generated geometric/line-art SVG placeholders ("FOTO 1 / 4 · … · PLACEHOLDER"), clearly labelled. |
| Cookie banner | Client's own compliance decision. | None in POC (no third-party trackers at all; mention in §13). |

> **Brand note:** the POC borrows layout, hierarchy and interaction patterns only. It uses the placeholder wordmark **"TOKO"**, a geometric mark and custom SVG art — no Caterpillar/Cat logos, photos, or copy. The yellow accent is a token (`--yellow`); if the client's brand colour is different, change one CSS variable.

### 1.3 Design tokens

| Token | Value | Usage |
| :--- | :--- | :--- |
| `--yellow` | `#FFCD11` | Primary CTA fill, title dashes, active-nav underline, selected variant underline, checkboxes/radios, Ready Stock badge, focus accents |
| `--ink` / text | `#000` / `#111` | Headings, body |
| `--muted` | `#666` | Meta text, SKU, helper copy |
| `--line` / `--line-soft` | `#CCC` / `#E6E6E6` | Card borders / inner hairlines |
| `--surface` / footer | `#F4F4F4` / `#F2F2F2` | Grey bands, benefit cards, footer |
| Dark bands | `#0D0D0D` with 4–5% white grid | Hero, "Butuh bantuan?" band, bottom strip, dark gallery frame |
| `--link` | `#0000EE` | Reserved for inline editorial links (Cat legacy pattern), not used in POC |
| Headings | **Roboto Condensed 700**, `clamp(28–58px)`, line-height 1.0–1.1 | H1/H2/H3, prices (PDP), stat numbers |
| Body/UI | **Noto Sans 400/600/700**, 13–17px | Paragraphs, nav, buttons, labels |
| Radius | 4px buttons/badges/inputs · 8px cards/banners · 12px hero/category tiles | Flat, industrial, no ambient shadows |
| Layout | 1140px container, 24px gutters (16px mobile), 16–20px grid gaps, 56px section rhythm | Same at all public pages |
| Signature | 42×5px yellow dash under headings; 4px yellow active-nav underline; 4px yellow top border on benefit cards; yellow slab buttons that invert to black on hover | Buttons: `#111` bg + white text on hover (primary), label turns yellow on black (dark), outline → black fill (outline) |

**Font production note:** POC loads Google Fonts for convenience. Production must **self-host** subset `woff2` (latin + latin-ext, weights above) under `/static/fonts/` with `font-display: swap` and `<link rel="preload">` — removes a third-party round-trip on Indonesian mobile networks and simplifies CSP.

---

## 2. Scope, users, and success signals

- **In scope (Phase 1):** public catalog (home, category/all-products listing, PDP), WhatsApp + Shopee CTAs, SEO/sharing, click analytics, QR codes, promo caption copy, admin CRUD/media/import-export/settings, health endpoint, single-VPS deployment.
- **Out of scope:** cart, checkout, buyer accounts, payment/shipping APIs, order state, invoices, RTS (PRD §1).
- **Primary conversion events (the only numbers that matter):** `wa_click`, `shopee_click`, `view` per product, sliced by `source` (`direct`, `qr`, `wa`, `katalog`, `home`, `related`). These drive the Phase 2 trigger (PRD §8).
- **Design success criteria:** mobile-first (360–414px) load < 200ms TTFB via Cloudflare, clear stock visibility, zero-friction CTA to a pre-filled WhatsApp message, and a look that feels like a structured industrial catalog rather than a generic e-commerce theme.

---

## 3. Information architecture & route map

| Route (production) | POC file | Purpose / notes |
| :--- | :--- | :--- |
| `GET /` | `index.html` | Hero, featured categories, 6 featured products, WA band, benefits, 3-step how-to, FAQ. Cacheable HTML. |
| `GET /produk` | `catalog.html` | All products. Query: `q`, `cat`, `stock=ready`, `sort=newest\|price-asc\|price-desc`, `page`. 24 per page in production (POC uses 9 to exercise pagination with 20 dummy items). Canonical → `/produk`; `q` pages get `noindex,follow`. |
| `GET /c/{category-slug}` | `catalog.html?cat=…` | Category landing (same template, pre-filtered, category-specific H1/intro). Canonical → `/c/{slug}`. |
| `GET /p/{slug}` | `p/{slug}.html` | Product detail. 404 when unpublished. `?src=qr` preserved for attribution. Draft preview only with admin session (`?preview=1`, `noindex`). |
| `GET /go/wa/{slug}` | direct `wa.me` link in POC | Server builds `wa.me` URL from DB/settings (variant via `?v=`), records `wa_click`, `302` redirect. No open redirect. |
| `GET /go/shopee/{slug}` | direct marketplace link in POC | Records `shopee_click`, `302` to `products.shopee_url`. |
| `POST /api/e` | `localStorage` stub in POC | View beacon (`sendBeacon`) for `view` events; bypasses Cloudflare cache; deduped server-side. |
| `GET /sitemap.xml`, `/robots.txt` | `sitemap.xml`, `robots.txt` | Generated from published products + categories; cached 1h. |
| `GET /healthz` | — | `200 ok` + DB ping; `503` on failure. Not cached, not logged noisily. |
| `GET /media/{file}.webp`, `/static/{hashed}` | `assets/…` | Immutable `Cache-Control: public, max-age=31536000, immutable`. |
| `/admin/masuk`, `/admin/keluar`, `/admin`, `/admin/produk`, `/admin/produk/baru`, `/admin/produk/{id}`, `/admin/produk/{id}/duplikat`, `/admin/produk/{id}/toggle`, `/admin/kategori`, `/admin/pengaturan`, `/admin/impor-ekspor`, `/admin/analitik`, `/admin/qr/{slug}.{png,svg}` | — (Phase build) | Session-protected, `Cache-Control: no-store`, Cloudflare cache bypass, `X-Robots-Tag: noindex`. |

**URL conventions:** Indonesian storefront paths (`/produk`, `/c/…`, `/p/…`); query keys stay in English (`q`, `cat`, `stock`, `sort`, `page`) so the POC JS/HTMX contract carries over unchanged.

---

## 4. Page blueprints (public)

### 4.1 Home (`index.html`)

1. **Utility bar** — location/language left; Ready Stock, Cara Pesan, FAQ, Hubungi Kami right.
2. **Sticky header** — hamburger (mobile) / logo "TOKO" + triangle mark / nav: Kategori ▾ (dropdown panel with category tiles + counts), Semua Produk, Produk Unggulan, Ready Stock, Cara Pesan / search field with yellow submit / "Butuh bantuan?" / WhatsApp icon (mobile).
3. **Hero** — dark panel, eyebrow, 56px condensed headline (2 lines), yellow dash, copy, primary + outline-light CTA, 3 inline stats (Produk / Kategori / Ready Stock); right half placeholder art clipped on a diagonal with a parallel yellow wedge (Cat's angled motif). Mobile: text block above a 190px clipped image.
4. **Jelajahi Kategori** — 4 tiles (icon art, name, "5 produk", "Lihat Kategori ›").
5. **Produk Unggulan** — 6 product cards, "Lihat semua produk ›".
6. **Dark band** — WhatsApp CTA + Shopee CTA.
7. **Kenapa Belanja Lewat Katalog Kami?** — 3 grey benefit cards with yellow top rules and numbered chips.
8. **Cara Pesan dalam 3 Langkah** — grey band, numbered steps (pilih produk → Pesan via WhatsApp / Beli di Shopee → selesaikan pembayaran).
9. **FAQ** — native `<details>` accordion (4 items).
10. **Footer** — brand blurb + contact list, 4 link columns, location + social circles, payment/marketplace pill, legal row, black strip.

### 4.2 Catalog (`catalog.html` → `/produk`, `/c/{slug}`)

- Breadcrumb → H1 + yellow dash → intro paragraph.
- Two-column layout (252px sticky filter rail + results), single column ≤960px:
  - **Filters:** Kategori (radio list with counts, all radio selected by default), Ketersediaan (`Hanya Ready Stock` checkbox, count 13), "Reset Semua Filter", help card with WhatsApp CTA (desktop).
  - **Toolbar:** search by product name or SKU (variant SKUs included), sort select (Terbaru / Harga Terendah / Harga Tertinggi), live result count "Menampilkan 1–9 dari 20 produk", removable active-filter chips (+ "Hapus semua").
  - **Grid:** 3-up desktop (cards), 2-up tablet, 1-up horizontal cards ≤640px.
  - **Pagination:** `‹ Sebelumnya`, numbered pages, `Berikutnya ›`; active page black with yellow text; hidden when ≤1 page.
  - **Empty state:** icon, "Produk tidak ditemukan", reset button.
- **Card anatomy:** 4:3 image (placeholder) → overlay badges top-left (`Ready Stock` yellow / `Pre-Order` white outlined / `Habis / Out of Stock` grey; `Hemat N%` black/yellow) → meta row (category, SKU) → 2-line condensed title with yellow underline on hover → 2-line summary → price (`Rp99.000` + strike-through `Rp129.000`) → CTA row (`Pesan` yellow WA / `Tanya Stok` outline WA when out of stock + `Shopee` black, or `Detail ›` outline when no marketplace URL). Whole card is equal-height; prices/actions align to the bottom.
- **Mobile card (≤640px):** horizontal — 118px image left, body right, badges inline above the title, summary hidden, compact buttons. Mirrors Cat's mobile list cards.
- **States covered:** 20 dummy products across 4 categories; 13 Ready Stock / 4 Pre-Order / 3 Habis; 7 promo items; 4 without Shopee URL; products with 0–3 variants; one variant with price override; out-of-stock variants.

### 4.3 Product detail (`p/{slug}.html` → `/p/{slug}`)

- Breadcrumb: Beranda › Semua Produk › {Kategori} › {Nama}.
- **Left — gallery:** 4:3 stage with "Foto placeholder" tag + 4 thumbnails (active = black border + 4px yellow inner underline); click/arrow keys? (thumb buttons are focusable buttons), touch swipe on stage (≥42px horizontal delta), "Geser foto…" hint on ≤960px.
- **Right — purchase rail:**
  - Category eyebrow link, H1 (32–46px condensed), `SKU: …` (first variant's SKU).
  - Badges: stock + "Hemat N%".
  - Price block: promo/base price (44px condensed), strike-through base, yellow "Hemat Rp30.000 (23%)" pill.
  - Summary, variant label + pill selector (selected = black with yellow underline; out-of-stock variant = dashed + "HABIS" tag; pre-order variant = "PRE-ORDER" tag).
  - **Primary CTA** yellow block: `Pesan via WhatsApp` (pre-filled with product, variant, SKU, effective price, status, canonical URL + `?src=wa` or inherited `?src=qr`). For out-of-stock variant/product → `Tanya Ketersediaan via WhatsApp` with the availability question template.
  - **Secondary CTA** black block: `Beli di Shopee ↗` — rendered only when `shopee_url` exists (demoed absent on "Sendok Takar Set 5 pcs").
  - Dynamic hint line (ready: 1–2 day dispatch; pre-order: 7–14 working days; out: ask for restock).
  - **Spesifikasi Utama** (2-col label/value: SKU, 3 key specs, Ketersediaan — all update with variant).
  - **Share row:** "Salin Tautan" (clipboard with fallback + "Tersalin!" feedback) and "Bagikan ke WhatsApp".
- **Below:**
  - "Deskripsi Produk" — centered heading + yellow dash + 2-paragraph prose.
  - Grey band "Kenapa Belanja di TOKO?" — 3 benefit cards.
  - "Spesifikasi Produk" — 6-row spec table in bordered card + disclaimer.
  - "Produk Terkait" — 4 cards from the same category (4-up desktop, 2-up tablet, horizontal 1-up mobile).
- **Sticky mobile buy bar (≤960px):** price + compact WA button + icon-only Shopee button; `body` gets bottom padding. Labels follow variant stock state.
- **SEO in `<head>`:** title, meta description, canonical, OpenGraph (`og:type=product`, `og:image`, `product:price:amount/currency`, `product:availability`), Twitter card, `Product` JSON-LD (`name`, `image[]`, `description`, `sku`, `category`, `brand`, `offers{price, priceCurrency: IDR, availability, url, itemCondition, seller}`).

### 4.4 Component inventory (POC class → production template)

| Component | POC selector | States / variants | Production template |
| :--- | :--- | :--- | :--- |
| Utility bar | `.utility-bar` | desktop full / mobile horizontally scrollable | `partials/header.html` |
| Header + nav + dropdown | `.site-header`, `.nav-dd` | active underline, open panel, ≥1181 / 1025–1180 (help hidden) / ≤1024 (drawer + 2-row search) | `partials/header.html` |
| Mobile drawer | `#mobile-drawer` | closed/open, Escape/backdrop/link close, scroll lock | same |
| Search field | `.header-search`, `.toolbar__search` | default/focus | same + `_filters.html` |
| Buttons | `.btn--primary/dark/outline/outline-light`, sizes `sm/lg/block` | hover inversions, disabled (pagination) | `ui/button` partial or class in template |
| Stock + sale badges | `.badge--ready/preorder/out/sale` | exact PRD labels | `partials/badge.html` |
| Product card | `.p-card` (+ `.p-card--out`, `.related`) | desktop vertical / ≤640 horizontal; WA primary vs outline; Shopee vs Detail fallback | `partials/product_card.html` |
| Category tile | `.cat-tile` | hover lift/border | `partials/category_tile.html` |
| Filter rail | `.filters`, `.filter-opt` | radio/checkbox with yellow check, mobile collapsible via `#filters-toggle` | `catalog/_filters.html` (HTMX) |
| Toolbar + chips | `.toolbar`, `.chip` | active chips, remove one / clear all | `catalog/_toolbar.html` |
| Pagination | `.pagination .page-btn` | active, disabled, ellipsis | `partials/pagination.html` |
| Gallery | `.pdp-stage`, `.pdp-thumb` | active thumb, swipe, 4 photos | `product.html` + JS |
| Variant pills | `.variant` | selected, out, preorder | `product.html` + JS/HTMX |
| Sticky buy bar | `.sticky-buy` | ready/preorder/out labels | `product.html` (fixed) |
| Spec table | `.spec-table` | — | `product.html` |
| FAQ | `.faq__item` (`<details>`) | open/closed, yellow icon | `index.html` |
| Footer | `.site-footer` | — | `partials/footer.html` |

**Responsive breakpoints:** 1180 / 1024 / 960 / 820 / 640 / 420px. Verified layouts: 1440, 768, 390, 360px.

---

## 5. Data model — PRD §5 mapped to the catalog UI

The PRD schema is sufficient; the following **additions/clarifications** are needed to build the UI above without hacks.

### 5.1 Schema deltas

| Table | Change | Reason |
| :--- | :--- | :--- |
| `products` | **add** `summary TEXT NOT NULL DEFAULT ''` | PRD §3.2 requires a "short summary", §5 table omits it. Used in cards (2-line clamp), meta description fallback, OG/Twitter description, JSON-LD. |
| `products` | **add** `created_at`, `published_at` (nullable) | "Newest" sort must not use `updated_at` (any edit reorders the catalog). Default sort = `published_at DESC, id DESC`. |
| `products` | **unique index** on `sku`; `CHECK(stock_status IN ('ready','preorder','out'))`; `CHECK(price_idr > 0)`; `CHECK(promo_price_idr IS NULL OR (promo_price_idr > 0 AND promo_price_idr < price_idr))` | CSV import matches by SKU; prevents bad prices/states. |
| `products` | indexes: `(is_published, published_at DESC)`, `(category_id)`, `(is_featured)` | Listing/sort performance. |
| `product_variants` | unique index on `sku` (where not null); `CHECK(stock_status IN (...))`; `CHECK(price_override_idr IS NULL OR price_override_idr > 0)`; index `(product_id, sort_order)` | Variant SKU is quoted in WhatsApp/SKU search/import. |
| `product_images` | **add** `width INTEGER`, `height INTEGER`; partial unique index `(product_id) WHERE is_primary = 1`; `CHECK(sort_order >= 0)` | CLS-free `width`/`height` attrs; exactly one primary image per product. |
| `product_slugs` | **new:** `old_slug TEXT PRIMARY KEY, product_id INTEGER NOT NULL REFERENCES products(id) ON DELETE CASCADE, created_at` | 301 redirects when a slug changes (protects Google rankings, shared links, printed QR codes). |
| `click_events` | indexes `(product_id, event_type, created_at)`, `(created_at)`; `source TEXT NOT NULL DEFAULT 'direct'`; allow `product_id = 0` for homepage QR views; `ON DELETE SET NULL` or keep numeric id (analytics survive product deletion — prefer no FK cascade; store `product_id INTEGER` nullable) | Analytics queries + Phase 2 evidence. |
| `click_daily` | **new (rollup):** `day TEXT, product_id INTEGER, event_type TEXT, source TEXT, count INTEGER, PRIMARY KEY(day, product_id, event_type, source)` | Fast 7d/30d/all-time dashboards; raw events can be pruned after 90 days (disk guardrail). Updated in the same async writer or a nightly job. |
| `settings` | key/value pairs listed below | Store settings page. |
| `admin_users`, `sessions` | as PRD; add index `sessions(expires_at)`; periodic cleanup | Auth per PRD §3.4. |

### 5.2 Settings keys (seeded with placeholders)

`store_name`, `legal_name`, `logo_path`, `wa_number` (E.164 digits, e.g. `6281234567890`), `wa_display`, `wa_greeting`, `wa_hours`, `marketplace_name` (default `Shopee`), `marketplace_url`, `hero_eyebrow`, `hero_title`, `hero_copy`, `hero_image_path`, `city`, `email`, `instagram_url`, `tiktok_url`, `seo_default_title`, `seo_default_description`, `og_default_image`, `analytics_retention_days` (default 90). Optional per-product fields to confirm: `weight_grams`, `min_order` (PRD §6.5).

### 5.3 Business rules (single source of truth for Go + JS)

1. **Effective price**
   - Variant with `price_override_idr` set → display `price_override_idr`, **no** strike-through, no promo badge.
   - Else if `promo_price_idr` set → display promo, strike-through `price_idr`, show "Hemat RpN (M%)".
   - Else display `price_idr`.
   - All money stored as integer rupiah (no decimals); formatted `Rp` + `.` thousands separators (`id-ID`).
2. **Stock precedence**
   - Product without variants → `products.stock_status`.
   - Product with variants → selected variant's `stock_status` drives badge, CTA label, CTA message template, hint, and "Ketersediaan" in Key Specs.
   - Card-level badge and "Hanya Ready Stock" filter use the product-level status. **Derived rule on save (when variants exist):** product = `ready` if any variant is `ready`, else `preorder` if any is `preorder`, else `out`. Admin never edits product stock separately while variants exist (prevents the card saying "Ready" while every variant is sold out).
3. **CTA matrix**

| Effective stock | Card CTA | PDP primary (yellow) | PDP secondary | WA message template |
| :--- | :--- | :--- | :--- | :--- |
| `ready` | `Pesan` (yellow) | `Pesan via WhatsApp` | `Beli di Shopee` if URL | Order template: product, variant, SKU, price, status, link |
| `preorder` | `Pesan` (yellow) | `Pesan via WhatsApp` | same | Order template (status line `Pre-Order` + hint 7–14 working days) |
| `out` | `Tanya Stok` (outline) | `Tanya Ketersediaan via WhatsApp` | same (if URL exists) | Availability question template |
| Shopee URL empty | secondary becomes `Detail ›` (outline) | Shopee button omitted (sticky icon omitted) | — | — |

4. **WhatsApp pre-fill template** (placeholder number `6281234567890`, greeting from settings):

```
Halo TOKO, saya ingin memesan produk berikut:

• Produk: Botol Minum Termos 500 ml
• Varian: Hitam
• SKU: TKO-DP-001-HTM
• Harga: Rp99.000
• Status: Ready Stock
• Link: https://www.tokocontoh.id/p/botol-minum-termos-500-ml?src=wa
```

   URL-encode via `url.Values.Encode()` server-side. `src` = incoming `?src=` if present (e.g. `qr`), else `wa`.
5. **Slug rules:** lowercase ASCII kebab-case, max 80 chars, strip diacritics/punctuation, dedupe with `-2`, `-3`; immutable once published unless admin confirms (writes `product_slugs` redirect).
6. **Search:** case-insensitive `LIKE`/FTS over `products.name`, `products.sku`, variant `sku`, variant `label` (POC includes variant SKUs in `data-sku`). For <5k products `LIKE '%q%'` with a lower-cased shadow or `COLLATE NOCASE` is enough; FTS5 optional later.
7. **Sorting:** `newest` = `published_at DESC, id DESC`; `price-asc`/`price-desc` = effective price (`COALESCE(promo_price_idr, price_idr)`). Document that variant overrides do not affect list sort.
8. **Pagination:** production page size 24 (const `PageSize`), page numbers with ellipsis; `page > totalPages` → 404 or redirect to last page.

### 5.4 Core DDL sketch (SQLite WAL, migrations embedded)

```sql
PRAGMA journal_mode = WAL;
PRAGMA foreign_keys = ON;

CREATE TABLE products (
  id INTEGER PRIMARY KEY,
  category_id INTEGER NOT NULL REFERENCES categories(id),
  name TEXT NOT NULL, slug TEXT NOT NULL UNIQUE, sku TEXT NOT NULL UNIQUE,
  summary TEXT NOT NULL DEFAULT '',
  price_idr INTEGER NOT NULL CHECK (price_idr > 0),
  promo_price_idr INTEGER CHECK (promo_price_idr IS NULL OR (promo_price_idr > 0 AND promo_price_idr < price_idr)),
  description TEXT NOT NULL DEFAULT '',
  stock_status TEXT NOT NULL DEFAULT 'ready' CHECK (stock_status IN ('ready','preorder','out')),
  shopee_url TEXT,
  is_published INTEGER NOT NULL DEFAULT 0, is_featured INTEGER NOT NULL DEFAULT 0,
  seo_title TEXT, seo_description TEXT,
  created_at TEXT NOT NULL DEFAULT (datetime('now')),
  updated_at TEXT NOT NULL DEFAULT (datetime('now')),
  published_at TEXT
);
CREATE INDEX idx_products_listing ON products(is_published, published_at DESC);
CREATE INDEX idx_products_category ON products(category_id);

CREATE TABLE click_events (
  id INTEGER PRIMARY KEY,
  product_id INTEGER,
  event_type TEXT NOT NULL CHECK (event_type IN ('view','wa_click','shopee_click')),
  source TEXT NOT NULL DEFAULT 'direct',
  visitor_hash TEXT,            -- salted daily hash for view de-dup, never a raw IP
  created_at TEXT NOT NULL DEFAULT (datetime('now'))
);
CREATE INDEX idx_events_product ON click_events(product_id, event_type, created_at);

CREATE TABLE click_daily (
  day TEXT NOT NULL, product_id INTEGER NOT NULL DEFAULT 0,
  event_type TEXT NOT NULL, source TEXT NOT NULL DEFAULT '',
  count INTEGER NOT NULL DEFAULT 0,
  PRIMARY KEY (day, product_id, event_type, source)
);

CREATE TABLE product_slugs (
  old_slug TEXT PRIMARY KEY,
  product_id INTEGER NOT NULL REFERENCES products(id) ON DELETE CASCADE,
  created_at TEXT NOT NULL DEFAULT (datetime('now'))
);
```

---

## 6. Architecture (Go monolith, 1 vCPU / 512 MB)

### 6.1 Stack choices

| Concern | Choice | Why |
| :--- | :--- | :--- |
| Language / HTTP | Go 1.23+, `net/http` with method+path patterns (`GET /p/{slug}`) | Stdlib routing is enough; zero framework memory. |
| Templates | `html/template` + `//go:embed templates statics` | Auto-escaping per PRD §4.2; single binary. Layouts + partials (`_card`, `_filters`, `_results`). |
| Interactivity | HTMX 2.x vendored into `/static` (no CDN) + one small `app.js` (PDP variant/gallery, drawer, copy-link, beacon) | Catalog filtering/pagination returns `_results.html` partial on `HX-Request: true`; works without JS (full page reload with query params). |
| Database | SQLite WAL via `modernc.org/sqlite` (pure Go, `CGO_ENABLED=0` cross-compile) — evaluate `ncruces/go-sqlite3` if query speed ever matters | PRD §4.1: no CGO toolchain needed for cross-compiling; `SetMaxOpenConns(1)` for writes simplicity at this scale; pragmas `journal_mode(WAL)`, `busy_timeout(5000)`, `foreign_keys(1)`, `synchronous(NORMAL)`. |
| Migrations | `migrations/NNNN_*.sql` embedded, applied at boot inside a transaction, tracked in `schema_migrations` | Deterministic deploys. |
| Image pipeline | stdlib `image/jpeg`, `image/png` + `golang.org/x/image/webp` decode; pure-Go WebP encode (`gen2brain/webp` or `HugoSmits86/nativewebp`; decide in M1 spike by output size/CPU) | Keeps `CGO_ENABLED=0`. If pure-Go encode underperforms, fall back to `cwebp` CLI only if installed — not preferred. |
| Auth | `golang.org/x/crypto/argon2` (argon2id, m=19–64 MB, t=2, p=1) or `bcrypt` cost 12 | PRD §3.4. |
| XLSX | `github.com/xuri/excelize/v2`; CSV via stdlib | Import/export per PRD §3.4. |
| QR | `github.com/skip2/go-qrcode` for PNG; SVG emitted from `qrcode.Bitmap()` module matrix as a single `<path>` | No headless browser/CLI dependency. |
| Config | env via systemd `EnvironmentFile` (`APP_ADDR`, `APP_DB_PATH`, `MEDIA_DIR`, `BASE_URL`, `SESSION_SECRET`, `TRUSTED_PROXY=cloudflare`, `CF_ZONE_ID`/`CF_API_TOKEN` optional purge) | 12-factor style; no config file parsing. |

### 6.2 Package layout

```
cmd/catalog/main.go            # flags, config, db, migrations, server, graceful shutdown
internal/config/               # env parsing + validation
internal/store/                # db.go, models.go, products.go, categories.go, settings.go,
                               # variants.go, images.go, events.go, sessions.go, admins.go
internal/render/               # template loader (embed), funcs (idr, waURL, srcset, json), static hash, CSP nonce
internal/catalog/              # public handlers: home, listing, product, sitemap, robots, 404
internal/track/                # click buffer/writer, /go/{wa,shopee}, /api/e beacon, dedupe, bot filter
internal/admin/                # auth middleware, csrf, products, variants, images, categories, settings,
                               # importexport, analytics, qr, caption
internal/media/                # decode/validate/resize/webp, store to MEDIA_DIR, orphan cleanup
templates/                     # layout.html, home.html, catalog.html, product.html, 404.html,
                               # partials/{header,footer,card,category_tile,pagination,badge}.html,
                               # catalog/{filters,results,toolbar}.html, admin/*.html
statics/                       # css/app.css, js/app.js, js/htmx.min.js, fonts/*.woff2, img/*
migrations/                    # 0001_init.sql, ...
```

### 6.3 Rendering & caching flow

- **Static assets:** hashed filenames (`app.3f9c1a.css`) → `Cache-Control: public, max-age=31536000, immutable`; served from embed FS with `ETag`, Brotli/gzip pre-compressed or on-the-fly.
- **Media:** `/media/{product}/{hash}-1200.webp` / `-400.webp`; immutable. `srcset` + `sizes` + `width`/`height` + `loading="lazy"` + `decoding="async"` (primary PDP image eager + `fetchpriority="high"`).
- **HTML:** `Cache-Control: public, max-age=0, s-maxage=300` + `Vary: HX-Request, HX-History-Restore-Request` (browser revalidates every time; Cloudflare caches 5 min at the edge — deliberately **no** `stale-while-revalidate` so browsers never hand a cached full page to an htmx partial request). Cloudflare Cache Rules: bypass cache for `/admin*`, `/go/*`, `/api/*`, `/healthz`; cache everything else at edge. Optional Cloudflare API purge for `/`, `/produk`, `/c/{slug}`, `/p/{slug}` on admin save (otherwise ≤5 min propagation).
- **Templates:** parsed once at boot; per-request view models are plain structs; a `sync.Pool` for buffers; `template.HTML` only for pre-sanitised fragments (none planned — descriptions are plain text rendered as paragraphs via escaped split).
- **Catalog partial:** `GET /produk?...` with `HX-Request: true` renders only `catalog/_results.html` (grid + count + chips + pagination). The filter form and each filter control use `hx-get` + `hx-include="#filter-form"` with `hx-target="#catalog-results" hx-swap="outerHTML"`; pagination/chip links are real `<a href>` elements enhanced with `hx-get` (URL pushed/replaced by `site.js`, htmx history disabled — see Implementation status).

### 6.4 Analytics that survive edge caching

Caching HTML at Cloudflare means origin-side view counting would undercount. Design:

1. **CTA clicks (`wa_click`, `shopee_click`):** every CTA points to `/go/wa/{slug}?v={variantID}&src={src}` or `/go/shopee/{slug}?src={src}` (never cached — bypass rule). Handler: look up product/variant → build destination from DB + settings (`wa.me/...` or `shopee_url`) → **enqueue event (non-blocking, buffered channel, drop + log if full)** → `302 Found` with `Cache-Control: no-store`, `Referrer-Policy: no-referrer`. Works without JS, immune to ad-blockers. Rate limit per IP (e.g. 30/min token bucket) to prevent inflated counts.
2. **Page views:** tiny async beacon on PDP load — `navigator.sendBeacon('/api/e', JSON.stringify({s: slug, src}))` (fallback `fetch(..., {keepalive:true})`); `/api/e` is cache-bypassed, returns `204`, dedupes via daily-salted hash of `(IP, UA, slug)` in an in-memory TTL map (plus optional `click_events.visitor_hash`). Ignore `Sec-Purpose: prefetch`, admin sessions, and obvious bots. Without JS, views simply aren't counted (clicks still are).
3. **Writer:** single goroutine flushes the buffer every 1s or 100 events in one transaction, upserting `click_daily` and inserting `click_events`; drains on shutdown. A daily job prunes raw events older than `analytics_retention_days` (default 90) and keeps rollups forever.
4. **Privacy:** no cookies, no third-party scripts; visitor hash is salted daily and never exposed.

### 6.5 Auth, sessions, CSRF

- Login: rate limit 5 attempts / 15 min per IP+email (in-memory token bucket, cleared on success), constant-time compare with a dummy hash for unknown emails, generic error text.
- Session: 32 random bytes → token; store SHA-256 in `sessions.token_hash`; cookie `__Host-catalog_session` (`Secure`, `HttpOnly`, `SameSite=Lax`, `Path=/`, 7 days, no `Domain`); rotate token on login; delete on logout; sweep expired rows hourly.
- CSRF: per-session random token in hidden `_csrf` field on every admin POST + `Origin`/`Sec-Fetch-Site` check; reject mismatches with 403.
- Admin middleware: `no-store`, `X-Robots-Tag: noindex, nofollow`, `X-Frame-Options: DENY`.
- CLI escape hatch: `catalog admin reset-password --email …` (prompts on TTY), so a forgotten password never bricks the store.

### 6.6 Admin panel blueprint (PRD §3.4)

| Screen | Contents / behaviour |
| :--- | :--- |
| `/admin/masuk` | Email + password, inline error, rate-limit feedback. |
| `/admin` | Stat cards (published, draft, out of stock, views/WA/Shopee clicks 7d), "produk stok habis" list, quick links (tambah produk, impor, QR, analitik). |
| `/admin/produk` | Table: thumb, name + SKU, category, price, stock badge, published toggle, feature toggle, actions (edit, duplicate, delete). **Inline HTMX toggles** for stock state (segmented Ready/Pre-Order/Out) and Draft/Published → returns updated row. Search + category filter + pagination. |
| `/admin/produk/baru`, `/admin/produk/{id}` | Tabs/sections: **Info** (name, slug auto/editable, SKU, category, summary, description plain text, price, promo, featured, published, SEO title/description with length hints), **Varian** (repeater: label, SKU, price override, stock; HTMX add/remove/reorder; product stock auto-derived), **Foto** (multi-file dropzone ≤10 MB each, JPEG/PNG/WebP only; preview; reorder; set primary; alt text; auto WebP 1200 + 400), **Preview** link. Save → validation errors inline; "Simpan & lihat" action. |
| `/admin/produk/{id}/duplikat` | Copies product + variants + image references as draft `"{name} (salinan)"` with fresh slug/SKUs. |
| `/admin/kategori` | Inline table: name, slug, sort order (up/down buttons), product count, rename, delete. Delete blocked with reassign prompt when products exist. |
| `/admin/pengaturan` | Form over `settings` keys (§5.2), grouped: Toko & Kontak, WhatsApp, Marketplace, Hero, SEO default, Sosial. |
| `/admin/impor-ekspor` | Export CSV / XLSX buttons; import upload with dry-run table (row, SKU, action, errors), then transactional apply. |
| `/admin/analitik` | Range 7d / 30d / all-time; totals + per-product table (views, WA clicks, Shopee clicks, click-through = (wa+shopee)/views), source breakdown (`qr` vs direct), sortable columns, CSV export. |
| QR & caption tools | On product edit/dashboard: "Unduh QR (PNG/SVG)" → `{BASE_URL}/p/{slug}?src=qr`; "Salin Caption Promo" → formatted caption (title, price/promo, short note, URL with `?src=wa`/`?src=ig` placeholder). Homepage QR → `{BASE_URL}/?src=qr`. |

### 6.7 Import / export format

- **CSV export (flat, UTF-8, comma):** `sku,parent_sku,variant_label,name,category,price_idr,promo_price_idr,stock_status,shopee_url,is_published,is_featured,summary,description,seo_title,seo_description`. Product rows have empty `parent_sku`; variant rows reference `parent_sku` (or are exported on a second sheet in XLSX: `Products` + `Variants`).
- **Import:** match by `sku`/`parent_sku`; updates `price_idr`, `promo_price_idr`, `stock_status`, `shopee_url` (and optionally name/summary/etc. when column present and non-empty); unknown SKUs are skipped and reported (toggle "buat produk baru untuk SKU tak dikenal" default off). Validate every row; dry-run diff first; apply in one transaction; max 5 MB / 5,000 rows. Stock values accepted: `ready|preorder|out` (plus aliases `Ready Stock`, `Pre-Order`, `Habis`).

---

## 7. SEO & sharing implementation checklist

- [ ] Per-page `<title>`: home `{brand} — Katalog Produk Online | Pesan via WhatsApp atau {marketplace}`; catalog `Semua Produk — {brand} | Katalog Online`; category `{Category} — {brand} | Katalog Online`; PDP `{Name} — {Category} | {brand}` (or `seo_title` override).
- [ ] Meta description: `seo_description` → product `summary` → generated fallback (≤155 chars, trimmed on word boundary).
- [ ] Canonical on every page; filtered `/produk?q=` gets `noindex,follow` and canonical `/produk`; `?src=`, `?page=` canonicalised; `/c/{slug}` canonical to itself.
- [ ] OpenGraph: `og:type` (`website` / `product`), `og:title`, `og:description`, `og:url`, `og:image` (**raster** 1200×630 JPEG/PNG/WebP — WhatsApp/Facebook do **not** reliably render SVG; generate `og/{slug}.jpg` from the primary image with brand band + name at upload time, ≤300 KB), `og:locale=id_ID`, `product:price:amount`, `product:price:currency=IDR`, `product:availability`.
- [ ] Twitter: `summary_large_image` + title/description/image.
- [ ] JSON-LD `Product` (POC-generated and validated): name, images, description, SKU, category, brand, `Offer` (price, IDR, availability `InStock|PreOrder|OutOfStock`, url, itemCondition, seller). Optional later: `BreadcrumbList`, `Organization`, `FAQPage`.
- [ ] `/sitemap.xml`: published PDPs only (`/p/{slug}`), `/produk`, `/c/{slug}`, `/`; `lastmod` from `updated_at`; `<priority>` home 1.0 / catalog 0.9 / PDP 0.8; cached 1h and ping/purge on publish.
- [ ] `/robots.txt`: allow all, `Disallow: /admin`, `Disallow: /go/`, `Sitemap: https://{domain}/sitemap.xml`.
- [ ] 301 from `product_slugs` history; custom 404 with search + popular categories; `/p/{draft-slug}` → 404 for anonymous visitors.
- [ ] Pre-launch: Rich Results Test (JSON-LD), Facebook Sharing Debugger, real WhatsApp DM preview, Lighthouse mobile ≥90 Performance/SEO/Best Practices, `sitemap.xml`/`robots.txt` 200 on production domain.
- [ ] **POC caveat:** `og:image` currently points to an SVG placeholder because the POC has no raster pipeline; this is the one SEO item that cannot be verified until production.

---

## 8. Performance, security & operations (PRD §4)

### 8.1 Budgets & targets

| Area | Target | How |
| :--- | :--- | :--- |
| RAM | Go ≤100 MB, Caddy ≤40 MB, OS+SQLite ≤40 MB → **<200 MB steady state** | `GOMEMLIMIT=160MiB`, `GOGC=75`, `MemoryMax=220M` in systemd, 1 GB swap, no Docker/Redis/Postgres. |
| Disk | binary ~20–30 MB, CSS+JS ≤60 KB, fonts ~120 KB, WebP ~80–180 KB per derivative | journald `SystemMaxUse=100M`, Caddy log rotation (`roll_size 10mb`, `roll_keep 5`), upload re-encode, orphan cleanup weekly, raw `click_events` pruned at 90 days. |
| Latency | cached TTFB <200 ms in Indonesia; HTML <30 KB br | Cloudflare edge cache, 1140px layout, 24 products/page, lazy images below the fold, no JS frameworks. |
| Availability | 99.5%+ | systemd `Restart=always`, health check every 5 min (UptimeRobot/Healthchecks), Cloudflare "Always Online" optional. |
| Upload safety | per-process semaphore 2 concurrent resizes; `http.MaxBytesReader` 10 MB; 12 MP pixel cap (`DecodeConfig`) | prevents OOM on 512 MB during multi-upload. |

### 8.2 Security headers (Caddy or middleware)

`Strict-Transport-Security: max-age=31536000; includeSubDomains; preload` · `X-Content-Type-Options: nosniff` · `X-Frame-Options: DENY` · `Referrer-Policy: strict-origin-when-cross-origin` · `Permissions-Policy: camera=(), microphone=(), geolocation=()` · `Content-Security-Policy: default-src 'self'; img-src 'self' data:; style-src 'self'; script-src 'self'; font-src 'self'; connect-src 'self'; frame-ancestors 'none'; base-uri 'self'; form-action 'self'` (no inline JS/CSS — POC already has none; JSON-LD/data blocks aren't executed).

### 8.3 Upload rules (PRD §4.2)

Allowlist JPEG/PNG/WebP by **magic bytes + successful decode** (not extension or client MIME); reject SVG, GIF, HEIC (or convert HEIC client-side note for iPhone admins), executables; apply EXIF orientation before re-encode, which strips all metadata; random content-hash filenames under `/data/media/{product_id}/`; no user-supplied paths; serve only `image/webp` with `nosniff`. Max 10 MB input, max 6,000 px side, output main 1200 px long edge (q≈80) + thumb 400 px; never upscale; keep aspect ratio (recommend 4:3 in admin helper text). DB stores relative file paths + width/height.

### 8.4 Backups & restore

- **SQLite:** Litestream (continuous WAL shipping to Cloudflare R2 bucket, path `db/`, retention 7 days hourly + 30 days daily) — restore by placing latest snapshot + WALs or `litestream restore -o catalog.db r2://…`.
- **Media:** weekly `rclone sync /data/media r2:media` (systemd timer) — ≤10 GB R2 free tier.
- **Config:** `.env`, Caddyfile, systemd unit, binary version stored in repo/runbook (no secrets in git).
- **Drill before handover:** restore DB + media into a staging directory, boot binary against it, verify catalog page, admin login, image, and `/healthz`; document date + result in runbook.

### 8.5 Deployment sketch

```bash
# build locally — never on the VPS
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -ldflags "-s -w -X main.version=$(git rev-parse --short HEAD)" -o dist/catalog ./cmd/catalog
rsync -az dist/catalog root@vps:/usr/local/bin/catalog.new && ssh root@vps 'mv /usr/local/bin/catalog.new /usr/local/bin/catalog && systemctl restart catalog'
```

```ini
# /etc/systemd/system/catalog.service
[Service]
User=catalog
EnvironmentFile=/etc/catalog/catalog.env
ExecStart=/usr/local/bin/catalog
Restart=always
RestartSec=2
MemoryMax=220M
Environment=GOMEMLIMIT=160MiB GOGC=75
NoNewPrivileges=true
ProtectSystem=strict
ProtectHome=true
PrivateTmp=true
ReadWritePaths=/var/lib/catalog /data/media
```

```caddy
catalog.example.id {
  encode zstd gzip
  reverse_proxy 127.0.0.1:8080
  log {
    output file /var/log/caddy/catalog.log {
      roll_size 10mb
      roll_keep 5
    }
  }
  header {
    Strict-Transport-Security "max-age=31536000; includeSubDomains; preload"
    X-Content-Type-Options nosniff
    X-Frame-Options DENY
    Referrer-Policy strict-origin-when-cross-origin
    -Server
  }
}
```

Cloudflare: Free DNS + orange-cloud proxy, SSL/TLS **Full (strict)**, Always Use HTTPS, Brotli on, Cache Rules (cache `/p/*`, `/produk`, `/c/*`, `/`; bypass `/admin*`, `/go/*`, `/api/*`, `/healthz`), optional rate-limit rule on `/admin/masuk` and `/go/*`. Origin firewall: allow 80/443 only from Cloudflare IPs (or `ufw` + Authenticated Origin Pulls).

---

## 9. POC → production mapping

| POC (static) | Production |
| :--- | :--- |
| `poc/build.mjs` + `src/data.mjs` generate 22 HTML pages | Go handlers + `html/template` + SQLite; `build.mjs` templates become the view reference |
| JS filters/sorts/paginates all 20 cards client-side, updates URL via `replaceState` | `GET /produk?...` server-side + HTMX partial swap (`_results.html`), `hx-push-url`; same query keys |
| `catalog.html`, `p/{slug}.html` | Clean routes `/produk`, `/c/{slug}`, `/p/{slug}` (+ 301 old slugs) |
| Direct `wa.me` / Shopee links with `data-track` | `/go/wa/{slug}?v=&src=` and `/go/shopee/{slug}?src=` 302 endpoints that record `click_events` first |
| `localStorage` + `console.debug` tracking stub | `click_events` + `click_daily`; `/api/e` view beacon; `/admin/analitik` |
| PDP variant JSON embedded in `<script type="application/json">` | Same JSON from DB; no-JS fallback = default variant links work |
| 4 SVG placeholder photos per product, SVG hero/category/OG art | WebP `1200` + `400` derivatives; raster `og/{slug}.jpg` 1200×630 |
| Google Fonts CDN | Self-hosted subset `woff2`, preloaded |
| Placeholder domain `https://www.tokocontoh.id`, WA `6281234567890`, brand "TOKO" | Settings from `/admin/pengaturan` + `.env` `BASE_URL` |
| No admin, no server | Full admin panel + SQLite + deployment per §6–8 |

---

## 10. Delivery plan & estimates

| Milestone | Scope | Exit criteria | Est. |
| :--- | :--- | :--- | :--- |
| **M0 — POC & sign-off** *(this delivery)* | Cat-inspired POC (home, catalog, PDP), placeholder assets, plan | Client signs off on look/feel and resolves §12 decisions | done |
| **M1 — Foundation & public catalog** | Go skeleton, migrations, store layer, embedded templates/static, home, listing + category routes, PDP, HTMX filtering, SEO tags, sitemap/robots, `/healthz`, seed data | Public pages pixel-close to POC from SQLite; Lighthouse mobile ≥90; unit tests for price/stock/WA-link rules | 2–3 d |
| **M2 — Admin core** | Auth/sessions/CSRF/rate limit, dashboard, product CRUD + duplicate/delete, variants, categories, settings, inline toggles, media upload → WebP pipeline | Non-technical user can add a product with phone photos end-to-end; OWASP basics verified | 3–4 d |
| **M3 — Growth features** | CSV/XLSX export + import (dry-run), click tracking (`/go/*`, `/api/e`, rollups), analytics page, QR PNG/SVG, copy caption | PRD §3.4–3.5 flows pass UAT; clicks counted once; QR resolves with `?src=qr` | 2–3 d |
| **M4 — Ops & deploy** | Caddy, systemd, Cloudflare rules, Litestream→R2, media sync, log caps, UptimeRobot, backup restore drill, runbook | HTTPS live, `/healthz` monitored, steady RAM <250 MB, restore verified | 1–2 d |
| **M5 — Content, UAT, handover** | Import real catalog, redirects, WhatsApp flow test on devices, 30-min admin walkthrough recording, bug-fix warranty window | PRD §7 acceptance checklist signed | 1–2 d |

**Total:** ~10–14 working days of build after inputs; M1 can start with placeholder brand assets. Client inputs and their deadlines are in §12.

---

## 11. Test plan & PRD §7 acceptance mapping

| PRD §7 acceptance criterion | How it will be verified | Status today |
| :--- | :--- | :--- |
| Mobile (360–414px) & desktop catalog with category filter, search, pagination | Automated Playwright checks at 1440 / 768 / 390 / 360px + manual pass | **POC verified** — 111 checks pass (`poc/e2e/test.mjs`), incl. 9/pagination, category (5), Ready Stock (3), SKU/variant-SKU/name search, 3 sorts, chips, empty state, URL state restore, mobile drawer/filters/horizontal cards, zero horizontal overflow |
| PDP: WebP gallery, price, stock badge, variants, Shopee link, pre-filled WA link | Same suite + visual review | **POC verified with SVG placeholders** — gallery thumb + swipe, variant-driven badge/price/SKU/hint/CTA label, WA text assertions for order & availability templates, price override (`2 m` → Rp54.000), Shopee hidden when no URL, OOS & pre-order states, sticky mobile bar, copy link, `?src=qr` preservation. WebP pipeline itself lands in M2 |
| WhatsApp link preview shows image/title/price; `/sitemap.xml` & `/robots.txt` return 200 | Facebook Sharing Debugger + WhatsApp device test on production; curl for 200s | **POC:** OG/Twitter tags + JSON-LD generated on all 20 PDPs, `sitemap.xml` (22 URLs) and `robots.txt` present and valid. Raster OG image + public HTTPS URL require deployment (M4) |
| Admin login, CRUD, phone-photo upload → WebP, inline stock toggle, CSV/XLSX import/export | UAT script + Go handler tests | Planned M2–M3 (not in POC by design) |
| Click analytics increments views/WA/Shopee without blocking navigation | Handler tests + E2E on staging | **POC:** events captured in `localStorage` and asserted (`view`, `wa_click` w/ variant, `shopee_click`, `share_copy`, `src=qr`); `/go/*` + beacon land in M3 |
| QR downloads cleanly and resolves with `?src=qr` | Admin click-through + phone scan of printed proof | POC preserves `?src=qr`; generator in M3 |
| VPS <250 MB RAM, HTTPS, log rotation, `/healthz`, off-site backup restore verified | `systemd-cgtop`, `free -m`, UptimeRobot history, restore drill log | Planned M4 |

**POC test suite coverage (111 checks):** home (8) · catalog desktop, incl. mobile catalog + drawer block (41) · product detail across 6 products, incl. mobile swipe/sticky bar (43) · site-wide integrity, links, sitemap/robots, SEO tags (19). The POC has since been removed from the tree (see git history).

**Go unit/integration tests to add in M1–M3:** price/promo/variant-override matrix, derived stock rule, slug generator + redirect table, WA template URL encoding (golden strings), listing query filters/sort/pagination (in-memory SQLite), CSV import dry-run/apply rollback, `/go/*` redirect + event buffering, image pipeline (valid, oversized, wrong MIME, EXIF rotation), auth rate limit & CSRF, sitemap/JSON-LD golden files.

---

## 12. Decisions & client inputs (with safe defaults so build never blocks)

| # | Item | Needed by | Default if no answer |
| :--- | :--- | :--- | :--- |
| 1 | Store name, logo, brand colour, 1–2 reference sites | M1 end | Placeholder "TOKO", custom triangle mark, `--yellow:#FFCD11` token |
| 2 | WhatsApp number, greeting template, operating hours | M1 | `6281234567890`, template in §5.3, Mon–Sat 09.00–17.00 WIB |
| 3 | Marketplace name + store URL; per-product `shopee_url` list | M1/M3 | "Shopee" + placeholder store URL; per-product URLs empty → button auto-hidden |
| 4 | Domain (`.id`) + Cloudflare + VPS + R2 accounts under client's name | M4 | — (blocking for go-live only) |
| 5 | Initial product spreadsheet + photo folder (CSV/XLSX templates provided from M3 schema) | M5 | POC dummy dataset |
| 6 | Categories & ordering (POC uses 4 generic categories) | M1 | 4 placeholder categories, editable in admin |
| 7 | Custom product fields beyond PRD (weight, min order, material/care) | M1 | `summary` required; weight/min-order optional; specs kept free-form in description for Phase 1 |
| 8 | Variant price-override vs promo rule; variant stock derivation | M1 | §5.3 rules (override wins, no strike; product stock derived from variants) |
| 9 | Primary CTA priority (WhatsApp vs Shopee) | M1 | WhatsApp primary yellow; Shopee secondary black |
| 10 | Shipping/returns/COD copy for FAQ + footer; legal pages (privacy/terms) | M5 | POC copy; legal links labelled "Segera hadir" until provided |
| 11 | Analytics retention & privacy note (no cookie banner planned) | M1 | 90-day raw retention + permanent daily rollups; no third-party trackers |
| 12 | Language: Bahasa Indonesia only vs bilingual | M1 | Bahasa Indonesia only; strings centralised in templates for future i18n |

---

## 13. Risks & mitigations

| Risk | Impact | Mitigation |
| :--- | :--- | :--- |
| Stock/price mismatch between catalog and marketplace | Buyer frustration, lost trust | Single admin source of truth; inline stock toggles; "harga final dikonfirmasi via WhatsApp/Shopee" note; CSV sync; "kapan terakhir diperbarui" can be surfaced from `updated_at` |
| Edge-cached HTML hides views from origin | Analytics undercount → wrong Phase 2 decision | `/api/e` beacon + `/go/*` bypass cache; dedupe; document no-JS undercount; click counts are the primary signal |
| CTA endpoints abused / inflated counts | Skewed analytics | No open redirect (destination from DB only), per-IP rate limit on `/go/*` and `/api/e`, bot/prefetch filtering |
| 512 MB VPS OOM on image upload | Downtime | Size + pixel caps via `DecodeConfig`, 2-slot semaphore, `GOMEMLIMIT`, `MemoryMax`, 1 GB swap, uploads processed sequentially |
| Third-party font/CDN latency or blocking in Indonesia | Slow first paint | Self-hosted subset fonts, vendored HTMX, Cloudflare edge, zero external requests at runtime |
| WhatsApp/Facebook show blank preview | Low share CTR | Raster 1200×630 OG images, absolute URLs, debugger tests on real devices before launch |
| Generic OG/SEO duplicate pages from filters | Crawl bloat | Canonical `/produk`/`/c/{slug}`, `noindex,follow` on `?q=`, clean sitemap with published items only |
| Client copy/brand assets arrive late | Schedule slip | Tokens + settings + placeholders decouple design from content; M2/M3 need no final copy |
| Admin lockout / forgotten password | Site unmanageable | CLI password reset, session sweep, rate-limit window, documented runbook |
| Scope creep toward Phase 2 (cart, payments) | Delays launch, contradicts PRD §1 | Out-of-scope list enforced; Phase 2 decision gated on `/admin/analitik` evidence |

---

## 14. Appendix — key snippets

**Hero / section heading pattern (Cat signature):**

```html
<h1 class="page-title">Semua Produk</h1>
<span class="title-dash" aria-hidden="true"></span>
```

```css
.page-title { font: 700 clamp(40px, 5vw, 58px)/1 var(--font-head); }
.title-dash { display: block; width: 42px; height: 5px; margin-top: 14px; background: var(--yellow); }
```

**Outbound redirect handler (pseudo-Go):**

```go
func (h *Handler) GoWhatsApp(w http.ResponseWriter, r *http.Request) {
    p := h.products.BySlug(r.PathValue("slug"))          // 404 if missing/unpublished
    v := p.VariantByID(r.URL.Query().Get("v"))           // optional; defaults to first variant
    msg := waMessage(h.settings, p, v, attribution(r))   // order vs availability template
    dest := "https://wa.me/" + h.settings.WANumber + "?text=" + url.QueryEscape(msg)
    h.track.Enqueue(Event{ProductID: p.ID, Type: "wa_click", Source: source(r)}) // non-blocking
    w.Header().Set("Cache-Control", "no-store")
    http.Redirect(w, r, dest, http.StatusFound)
}
```

**Caddy + Cloudflare cache rules, systemd unit, DDL:** see §8.5 and §5.4.

---

*End of plan. The original POC (details, screenshots checklist, re-run instructions) was removed from the tree and remains in git history.*
