# Demo Catalog — Feature Overview

An online product catalog for small shops: a storefront that sends buyers straight to **WhatsApp** or **Shopee** — no cart, no checkout, no customer accounts. It ships as a **single Go binary** with server-rendered pages, an admin panel, built-in analytics and a static-export mode. Demo content (brands, products, prices, images) is fictional placeholder data.

## At a glance

| | |
| :--- | :--- |
| Storefront | Public catalog, category pages, product detail, search/filter/sort, SEO |
| Admin panel | Products, variants, images, categories, settings, branding, import/export, QR, analytics |
| Tech | Go, SQLite (WAL), embedded templates/assets, HTMX; one binary, no external services |
| Privacy | Cookie-less analytics, zero third-party requests, strict Content-Security-Policy |
| Output | Run as a server **or** export a fully static site (Cloudflare Pages ready) |

## Storefront (buyer-facing)

- **Home** — hero with editable copy, CTA labels, stat labels, image upload (16:9 WebP) and optional video/GIF upload (MP4/WebM autoplay muted loop with image poster/fallback, or animated GIF), split or full-image card layout, optional dark text backdrop, clickable hero media zoom lightbox (image/GIF zoom/pan or video controls), featured categories, featured/latest products, WhatsApp + marketplace band, benefits, 3-step how-to, FAQ, footer, independently configurable header help link and optional floating help/WhatsApp button (toggle, icon, text, optional custom link each).
- **Catalog** (`/produk`) — search by product name, product SKU and variant SKU/label; category filter; "ready stock only"; sort by newest/price; pagination; active-filter chips; empty state. Filtering works **without JavaScript** and is progressively enhanced with HTMX partial swaps.
- **Category pages** — same filters, sort and pagination, with canonical URLs.
- **Product detail** — image gallery with thumbnails and mobile swipe, price/promo/strike-through, stock badge, variant selector, **Pesan via WhatsApp** and **Beli di Shopee** buttons, spec table, related products, copy link, share to WhatsApp, sticky mobile buy bar, QR attribution, admin draft preview.
- **Smart buy links** — outbound redirects build the WhatsApp message (product, variant, SKU, price, stock, URL) or marketplace link from the database, record a click, and never trust user input.
- **Pricing & stock rules** — variant price overrides, promo prices, derived product stock from variants, out-of-stock CTAs switch to an availability question.
- **SEO** — per-product title/description/canonical, OpenGraph and Twitter cards, JSON-LD `Product` with IDR price and availability, `WebSite`+`SearchAction` on home, `CollectionPage` on listings, sitemap, robots, 301 redirects for renamed slugs, `noindex` search pages.
- **Mobile-first** responsive layout, 404 page and health endpoint.

## Admin panel

- **Authentication** — email + password (argon2id), hashed server-side sessions, `HttpOnly` cookies, CSRF tokens on every form, login rate limiting, logout.
- **Dashboard** — published/draft/out-of-stock counts, 7-day views and WhatsApp/Shopee clicks, quick actions, recent products, out-of-stock list, top-clicked products, homepage QR.
- **Products & variants** — searchable table with inline HTMX toggles (stock, publish, featured), create/edit with validation, variant repeater (label, SKU, price override, stock), duplicate, delete, **safe bulk delete** (row checkboxes + select-all, confirmation dialog listing selected products, atomic server-side batch with explicit confirm flag, CSRF validation, max 200 products and audit log), slug history.
- **Images** — multi-upload (JPEG/PNG/WebP, ≤ 10 MB, up to 12 per product), content-validated, EXIF orientation applied and metadata stripped; generates **WebP 1200 px + WebP 400 px + OG JPEG 1200×630**; set primary, reorder, alt text, delete; orphan cleanup.
- **Categories** — create, rename, slug, icon, blurb, reorder, delete guard.
- **Settings** (grouped into tabs: Toko & Kontak, Tampilan, Hero & Navigasi, Konten Beranda, SEO & Analitik) — store identity, WhatsApp number and message templates, marketplace, hero (copy, button/stat labels, image + video/GIF upload/remove, split/full-image layout, dark text backdrop toggle), About Us home section (toggle + custom title/multiline text, footer/drawer links), header help link and floating help/WhatsApp button (separate show toggles, icon choice, label, optional link URL with WhatsApp fallback for each), header custom filter item (replaces the default Ready Stock nav link with a custom label + `/produk` preset filters: multi-select categories, keyword, stock, sort, or hide it), socials, SEO defaults, analytics retention.
- **Category icons** — Unicode/emoji picker (with searchable browser) or custom upload: PNG, JPG/JPEG, WebP (max 5 MB, center-cropped to 128×128 PNG) and sanitized SVG (max 256 KB, file or pasted code); icons render across home, navigation, category pages, and static export.
- **Audit & activity logs** — backend/DB-only audit trail (`audit_logs`) and admin-area activity log (`activity_logs`); no UI surface. Tracks admin/CLI/system mutations with before/after where applicable, auth events, `authz.denied` permission denials, and all `/admin*` requests (status, duration, actor, IP/UA, session ref).
- **Backend/DB-driven admin permissions** — no account/permission management UI. `superadmin` bypasses all checks; regular admins get explicit per-area grants (`dashboard.view`, `products.*`, `categories.*`, `analytics.*`, `qr.download`, `import.*`, `export.download`, `history.view`, `settings.view` + per-tab `settings.{toko,tampilan,hero,konten,seo}.edit`) via `catalog admin create|permissions|list`. Every admin route is default-deny (Indonesian 403 + audit), the single settings form is gated per tab (unchanged fields from denied tabs allowed, any change/upload/remove rejected before saving), and permission changes apply immediately to live sessions. Upgrade migration preserves existing access.
- **Branding** ("Logo, Ikon, Warna & Font") — upload logo (→ transparent 600×240 WebP) and favicon/app icon (→ 128×128 PNG); toggle name beside logo; colour presets or six fine-tuned colours; font schemes (Katalog default, Noto Sans, Editorial Playfair Display, Modern Plus Jakarta Sans, Sistem) using self-hosted fonts, custom font upload (`.woff2`/`.woff`/`.ttf`/`.otf`, max 2 MB, up to 8), and per-section font overrides for header, hero, categories/icons, featured products, benefits, steps, FAQ, and footer. Colour/font/logo/icon/hero choices preview live in the settings page before save. Served as a same-origin `/theme.css`, so the strict CSP stays intact; applied to storefront, admin, login and static export.
- **Import/export + background progress/history** — CSV and XLSX export of products **and** variant rows (round-trip safe); import with dry-run preview, validation errors, then background apply per row with live progress page (`/admin/impor/riwayat/{id}`) and shared Riwayat page (`/admin/impor/riwayat`) showing other session imports in progress plus import/export history (status, filename, admin, counters, duration, per-row detail); active jobs recover as interrupted on restart. Unknown product SKUs are **created** when required fields are valid (`name`, existing `category`, `price_idr` > 0; defaults `stock_status=ready`, `is_published=1`, `is_featured=0` — mark featured via `is_featured=1`/`ya` or aliases `produk_unggulan`/`produk unggulan`/`unggulan`/`featured`; `tayang` aliases `is_published`; auto unique slug), including photos; variant rows update existing variants only. Photo columns `cover_image` + `image_1`…`image_11` accept public `http(s)` image URLs (downloaded/converted to WebP 1200/400 + OG JPEG on apply, SSRF-protected) or existing `/media/...` URLs; any non-empty photo set replaces the product gallery in column order (max 12 photos/product, max 300 remote downloads/apply).
- **QR & captions** — downloadable PNG/SVG QR per product and for the homepage, plus one-click promo caption and public link.

## Analytics & privacy

- **No cookies, no third-party scripts.** Views and WhatsApp/Shopee clicks are recorded server-side with source attribution (QR, WhatsApp, Shopee, catalog, home, related…).
- Events are buffered in memory and flushed asynchronously into raw events plus permanent daily rollups, so page loads and redirects never block.
- Admin analytics: 7-day / 30-day / all-time totals, CTR, per-product table, source breakdown, CSV export.
- Raw events are pruned after a configurable retention window (default 90 days); rollups are kept.

## Engineering highlights

- **One static binary** (~20 MB, pure Go, no CGO) with templates, assets and migrations embedded.
- **Strict security posture** — CSP with no inline scripts/styles, self-hosted fonts, zero third-party requests, `X-Frame-Options: DENY`, nosniff, referrer policy, HSTS in production, `no-store` on admin/redirect/partial responses.
- **Low footprint** — ≈ 25–40 MB RSS steady state, designed for a 512 MB VPS.
- **Serverless-ready** — `export-static` renders through the real HTTP handlers and emits a self-contained site with headers, redirects, sitemap, robots, 404 and a client-side search index.
- **Indonesian product experience** — Indonesian routes and all user-facing copy, with English developer-facing logs and CLI output.

## Three demo flavors

All three share the same backend features; they differ in theme, demo dataset and public design.

| Demo | Concept | Look |
| :--- | :--- | :--- |
| Baseline catalog | Generic demo shop ("TOKO") with 4 categories × 20 products | Classic yellow/black catalog style |
| Tandoor Tiger | Sauce shop, 4 categories × 20 products | Warm rust/gold, bold display type |
| Aurēlia | Formulations store, 4 categories × 20 products | Cream/editorial, quiet serif type |

Each flavor has its own colour presets and icon set, and can be re-branded from the admin panel (logo, icon, colours) without code changes.

## Answer to the PRD

A requirement-by-requirement response to [`online_catalog_prd.md`](online_catalog_prd.md) (Phase 1). **Met** = implemented and verified; **Extended** = implemented beyond the PRD text; **Note** = implemented with a documented difference. Phase 2 items are explicitly out of scope.

### 3.1 Public catalog & browsing

| PRD requirement | Answer |
| :--- | :--- |
| Home/landing: brand header, hero, featured categories, featured/latest grid, footer contact & socials | **Met** |
| Category filter, "in stock only" toggle, keyword search by product name/SKU, sort newest/price | **Extended** — works without JavaScript and is enhanced with HTMX; search also matches variant SKU and label |
| Lightweight server-side pagination (20–24 per page) | **Met** — 24 per page by default, configurable |
| Stock badges (Ready / Pre-Order / Out of stock); out-of-stock items stay visible for SEO | **Met** |

### 3.2 Product detail page

| PRD requirement | Answer |
| :--- | :--- |
| Optimized WebP gallery, lazy loading, mobile swipe/thumbnails | **Met** |
| Name, SKU, price with optional strikethrough promo, category, summary, description, variants with per-variant price/stock | **Met** |
| Shopee/marketplace CTA opening the external URL, hidden when unset | **Met** — routed through the tracked `/go/shopee/{slug}` redirect; the button is hidden when the product has no valid marketplace URL |
| WhatsApp CTA pre-filled with product, variant, SKU, price and page URL | **Met** |
| 4 related products from the same category | **Met** — same category first, filled from other categories when needed |

### 3.3 SEO & social sharing

| PRD requirement | Answer |
| :--- | :--- |
| Human-readable slugs for products and categories | **Met** |
| Per-product title and meta description | **Met** |
| OpenGraph and Twitter Card tags | **Met** — absolute 1200×630 JPEG OG image per product |
| JSON-LD `Product` (name, image, SKU, IDR price, availability) | **Met** |
| Auto-generated sitemap and robots.txt | **Met** |

### 3.4 Admin panel

| PRD requirement | Answer |
| :--- | :--- |
| Argon2id password, `HttpOnly`/`Secure`/`SameSite=Lax` session cookie in SQLite, CSRF on all state-changing forms, login rate limiting | **Met** |
| Product CRUD: create, edit, publish/unpublish, duplicate, delete | **Met** |
| Variant management (label, SKU, price override, stock) | **Met** |
| Category create, rename, reorder, delete | **Met** |
| Multi-image upload, MIME/size validation (10 MB), auto-resize to WebP 1200/400, local disk storage | **Extended** — also generates an OG JPEG 1200×630, strips EXIF on re-encode, and supports primary/reorder/alt text/delete plus orphan cleanup |
| Inline stock/draft toggles from the product table | **Extended** — inline stock, publish and featured toggles |
| Store settings: name, logo, WhatsApp number/template, marketplace URL, hero copy, footer/social links | **Extended** — hero eyebrow/title/copy, CTA & stat labels, and hero image upload (16:9 WebP under `/media/brand/`, fallback `/static/img/hero.svg`) plus optional hero video/GIF upload (MP4/WebM/GIF max 20 MB, signature-validated, stored as `/media/brand/<hash>-hero.{mp4,webm,gif}`, GIF kept intact/animated, image as poster/fallback), hero media zoom lightbox, split/full-image card layout and optional dark text backdrop; plus the full branding panel (logo/icon upload, colour presets and fine-tuning, global + per-section font schemes and custom font upload served as `/theme.css`) |
| Bulk import/export CSV/XLSX matched by SKU | **Extended** — create new products from product rows (validated name/category/price/stock defaults + unique slug), update variants, and photo URLs included (`cover_image`, `image_1`…`image_11`), round-trip safe, dry-run preview, background apply with live progress + shared import/export history; remote photos downloaded/validated on apply with SSRF protection |

### 3.5 Value-add differentiators

| PRD requirement | Answer |
| :--- | :--- |
| Privacy-friendly click analytics: views, WhatsApp clicks, Shopee clicks, 7d/30d/all-time, per product | **Met** — plus source attribution, CTR, daily rollups, CSV export and retention pruning; UI lives at the Indonesian route `/admin/analitik` |
| QR generator: homepage and product, PNG/SVG, `?src=qr` | **Met** |
| One-click promo caption copy | **Met** |
| `/healthz` with DB ping for uptime monitoring | **Met** |

### 4. Non-functional requirements

| PRD requirement | Answer |
| :--- | :--- |
| Single Go binary, embedded assets, systemd + Caddy, no Docker/PostgreSQL/Redis | **Met** |
| Memory budget (< 200 MB total, 1 GB swap) | **Met** — measured Go process ≈ 25–40 MB RSS (17–38 MB on the demo VPS), Caddy ≈ 30 MB, Litestream ≈ 30 MB; 1 GB swap configured |
| Disk discipline: log rotation caps, WebP media, orphan cleanup | **Met** |
| HTTPS, parameterized SQL, auto-escaped templates, rate limits, upload allowlist + EXIF stripping | **Met** |
| Daily off-site SQLite backup, restore tested before handover | **Met** — streaming WAL replication with a completed restore drill (integrity check + media checksums) |
| Immutable caching for hashed assets, robots/rate limits for scrapers | **Met** |

**Note:** the PRD names Cloudflare R2 for backups; the demo deployment uses Backblaze B2 (S3-compatible) with the same Litestream/rclone workflow. Cloudflare proxying is supported (trusted-proxy mode) but the current demo terminates TLS directly at Caddy.

### 5. Data model

All PRD tables are implemented in SQLite (WAL): `settings`, `admin_users`, `sessions`, `categories`, `products`, `product_variants`, `product_images`, `click_events` — plus `product_slugs` (slug history/301s) and `click_daily` (permanent rollups).

### 7. Acceptance criteria

| Launch criterion | Status |
| :--- | :--- |
| Catalog works on mobile (360–414 px) and desktop with filter, search, pagination | **Met** — browser suites cover 390 px mobile and 1440 px desktop |
| Product page shows WebP gallery, price, stock, variants, working Shopee and pre-filled WhatsApp links | **Met** |
| Product URL renders a rich preview in WhatsApp; sitemap and robots return 200 | **Met** — OG/Twitter tags with absolute image; actual preview rendering depends on the sharing app's crawler |
| Admin can log in, CRUD products, upload phone photos (→ WebP), toggle stock inline, import/export CSV/XLSX | **Met** |
| Analytics increments views/WA/Shopee clicks without blocking navigation | **Met** — buffered, asynchronous flush |
| QR downloads cleanly and resolves with `?src=qr` | **Met** |
| VPS under 250 MB, HTTPS, log rotation, `/healthz`, one verified off-site restore | **Met** |

### Beyond the PRD

- Admin-managed branding: logo/icon upload, colour presets and six fine-tunable colours, selectable self-hosted font schemes, per-section font overrides and custom font upload, applied through a same-origin `/theme.css` (keeps strict CSP intact).
- Static HTML export (`export-static`) for Cloudflare Pages, covered by the separate [`static_export_prd.md`](static_export_prd.md).
- Three visual identities (baseline, Tandoor Tiger, Aurēlia) sharing one backend.
- Slug-history 301 redirects, draft preview links, and source attribution (`qr`, `wa`, `shopee`, `katalog`, `home`, `related`).

## Current boundaries (Phase 1)

- No cart, checkout, customer accounts, payments or shipping APIs — WhatsApp uses free `wa.me` deep links and marketplace checkout happens on Shopee.
- Admin password changes are done from the CLI; sessions last 7 days and are revoked on logout.
- Product specs on the detail page are derived from real fields; free-form details go in the description.
- Demo data is placeholder content; real data is entered via the admin panel or CSV/XLSX import.

## Try it

- Full catalog with admin panel: **https://demo-catalog.boardwallfloor.cloud/** (the apex `boardwallfloor.cloud` redirects to LinkedIn; admin credentials shared separately on request)
- Tandoor Tiger (static): **https://demo-template-hungry-tiger.pages.dev/**
- Aurēlia (static): **https://demo-template-aesop.pages.dev/**
