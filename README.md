# Katalog — Online Product Catalog (Phase 1)

A production implementation of the catalog-only storefront described in [`online_catalog_prd.md`](online_catalog_prd.md): a **single Go binary** with server-rendered HTML, HTMX, SQLite (WAL) and embedded templates/assets, routing buyers to **WhatsApp** (pre-filled message) or **Shopee/marketplace** — no cart, no checkout, no customer accounts.

The look & feel adapts the layout and visual language of Cat.com's product pages (yellow/black palette, condensed headlines with a yellow dash, bordered cards, angled hero, grey multi-column footer) — see [`PLAN.md`](PLAN.md) for the design analysis and [`poc/`](poc/) for the original static proof of concept.

![Home page](docs/screenshots/home-desktop.jpg)

## Quick start (local)

```bash
# 1) Build the binary (Go >= 1.26; static build, no cgo)
CGO_ENABLED=0 go build -tags nodynamic -trimpath -o bin/catalog ./cmd/catalog

# 2) Optional: load the 20-product demo catalog (placeholder WebP images + demo admin)
#    Demo login: admin@tokocontoh.id / admin12345  — never use these credentials in production.
./bin/catalog seed-demo
# or start empty and create your own admin:
# ./bin/catalog admin create -email owner@example.id -password 'strong-password'

# 3) Run
APP_BASE_URL=http://localhost:8080 APP_ADDR=127.0.0.1:8080 ./bin/catalog serve
```

Open **http://localhost:8080** for the storefront and **http://localhost:8080/admin** for the admin panel (redirects to the Indonesian login route `/admin/masuk`; logout posts to `/admin/keluar`). Data lives in `data/catalog.db` and `data/media/` by default.

> Without seeding, the storefront starts with an empty catalog ("Katalog sedang disiapkan") and `/admin` lets you create categories and products from scratch. Set `ADMIN_EMAIL` + `ADMIN_PASSWORD` on first boot to bootstrap the first admin automatically.

## Screenshots

| Storefront (desktop) | Admin panel |
| :--- | :--- |
| ![Home](docs/screenshots/home-desktop.jpg) | ![Admin dashboard](docs/screenshots/admin-dashboard.jpg) |
| ![Catalog](docs/screenshots/catalog-desktop.jpg) | ![Admin products](docs/screenshots/admin-products.jpg) |
| ![Product detail](docs/screenshots/pdp-desktop.jpg) | ![Admin product editor](docs/screenshots/admin-product-edit.jpg) |
| ![Admin analytics](docs/screenshots/admin-analytics.jpg) | ![Admin import/export](docs/screenshots/admin-import.jpg) |

Mobile (390 px): [home](docs/screenshots/home-mobile.jpg) · [catalog](docs/screenshots/catalog-mobile.jpg) · [product](docs/screenshots/pdp-mobile.jpg) · [admin dashboard](docs/screenshots/admin-dashboard-mobile.jpg). More captures in [`docs/screenshots/`](docs/screenshots/).

## What is implemented (PRD mapping)

### Public catalog (§3.1–3.3)

| Route | Description |
| :--- | :--- |
| `GET /` | Hero (copy editable in settings), featured categories, 6 featured/latest products, WhatsApp + marketplace band, benefits, 3-step how-to, FAQ, footer |
| `GET /produk` | All products — search (name, product SKU, variant SKU/label), category filter, "Hanya Ready Stock", sort (Terbaru / Harga Terendah / Harga Tertinggi), 24 per page (configurable), active-filter chips, empty state |
| `GET /c/{slug}` | Category landing with the same filters/sort/pagination; canonical `/c/{slug}` |
| `GET /p/{slug}` | Product detail: WebP gallery + thumbnails + mobile swipe, price/promo/strike-through, stock badge, variant selector, **Pesan via WhatsApp** + **Beli di Shopee** CTAs, spec table, related products, copy link, share to WhatsApp, sticky mobile buy bar, `?src=qr` attribution, draft preview for admins (`?preview=1`) |
| `GET /go/wa/{slug}`, `GET /go/shopee/{slug}` | Outbound redirect endpoints: build the destination from DB/settings (never user input), record a click event, `302` to `wa.me` / marketplace. Rate limited per IP, `no-store` |
| `POST /api/e` | View beacon (deduped per visitor/product/day with a daily-salted hash; bots/prefetch ignored) |
| `GET /sitemap.xml`, `/robots.txt`, `/healthz` | Generated from published content; health endpoint pings SQLite |
| `GET /media/…`, `/static/…` | Content-hashed WebP/JPEG derivatives and fingerprinted assets, `Cache-Control: immutable` |

- **Filtering works without JavaScript** (normal GET form) and is progressively enhanced with HTMX partial swaps (`HX-Request: true` returns only `#catalog-results`). URL state is managed client-side with clean query strings; back/forward reloads the server-rendered page.
- **SEO:** per-product `<title>`, meta description, canonical, OpenGraph (`og:type=product`, absolute raster `-og.jpg` 1200×630, `product:price:*`), Twitter card, JSON-LD `Product` (IDR price, `InStock`/`PreOrder`/`OutOfStock`), `WebSite` + `SearchAction` on home, `CollectionPage` on listings, `noindex,follow` on search-result pages, 301 redirects for renamed product slugs.
- **Variants & pricing rules:** a variant price override replaces the product price and hides the strike-through/promo; otherwise the product's promo price applies. Product-level stock is derived from variants when variants exist (Ready if any variant is Ready, else Pre-Order if any is Pre-Order, else Habis). Out-of-stock variants/products switch the WhatsApp CTA to an availability question.
- **WhatsApp pre-fill:** product, variant, SKU, effective price, status and product URL (`?src=…`). Links from listing cards default to the first variant.

### Admin panel (§3.4)

- **Auth:** email + password (argon2id), server-side sessions stored hashed in SQLite, `HttpOnly` + `SameSite=Lax` cookie (`Secure` in production), CSRF tokens on every state-changing form, login rate limiting (5 failures / 15 min per email+IP, 20 per IP), logout.
- **Dashboard:** published/draft/out-of-stock counts, 7-day views/WA/Shopee clicks, quick links, homepage QR downloads, recent products, out-of-stock list, top-clicked products.
- **Products:** search/filter table with **inline HTMX toggles** for stock (Ready/Pre-Order/Habis), publish/draft and featured; create/edit with validation; **variants repeater** (label, SKU, price override, stock); duplicate (draft `-salinan`, SKU `-COPY`); delete (disk files removed only when no other product references them); slug history/301.
- **Images:** multi-upload (JPEG/PNG/WebP ≤ 10 MB, max 6 per upload, 12 per product) validated by content type + decode; EXIF orientation applied and metadata stripped by re-encode; derivatives: **WebP 1200 px + WebP 400 px + OG JPEG 1200×630**; set primary, reorder, alt text, delete; orphan cleanup command/timer.
- **Categories:** create, rename, slug, icon, blurb, reorder (up/down), delete guard when products exist.
- **Settings:** store name/legal name/tagline/city/email, WhatsApp number/display/greeting/hours, marketplace name/URL, hero eyebrow/title/copy, Instagram/TikTok, SEO defaults, analytics retention days.
- **Import/export:** CSV + XLSX export of products **and** variant rows (same flat format, round-trip safe); import with **dry-run preview** (per-row planned changes, validation errors, skipped unknown SKUs) then transactional apply; promo/shopee can be cleared with empty cells; variant rows carry `parent_sku` + override price; derived stock is recomputed.
- **QR & caption:** downloadable PNG/SVG QR for every product and the homepage (`?src=qr`), one-click copy of a formatted promo caption and public link.

### Analytics & differentiators (§3.5)

- **Click analytics** without cookies or third-party scripts: `view`, `wa_click`, `shopee_click`, `source` attribution (`qr`, `wa`, `shopee`, `katalog`, `home`, `related`, …). Events are buffered in memory and flushed every second/100 events into `click_events` + permanent daily `click_daily` rollups — redirects and page loads never block. `/admin/analitik` shows 7d / 30d / all-time totals, CTR, per-product table, source breakdown and CSV export. Raw events are pruned after the configurable retention window (default 90 days); rollups are kept.
- **Health endpoint** `/healthz` for uptime monitors; graceful shutdown drains the analytics buffer.

## Configuration

| Env var | Default | Notes |
| :--- | :--- | :--- |
| `APP_ADDR` | `:8080` | Listen address (use `127.0.0.1:8080` behind Caddy) |
| `APP_BASE_URL` | `http://localhost:8080` | Public origin used for canonical URLs, sitemap, OG tags, QR codes, WhatsApp links. No trailing slash |
| `APP_DB_PATH` | `data/catalog.db` | SQLite database (WAL files live alongside) |
| `APP_MEDIA_DIR` | `data/media` | Uploaded derivatives (`<productID>/<hash>-{1200.webp,400.webp,og.jpg}`) |
| `APP_COOKIE_SECURE` | auto (`true` if base URL is https) | Set `true` in production |
| `APP_TRUSTED_PROXY` | `false` | `true` only when reachable solely through Cloudflare/Caddy (trusts `CF-Connecting-IP`/`X-Forwarded-For`) |
| `APP_PAGE_SIZE` | `24` | Catalog products per page |
| `APP_MAX_UPLOAD_MB` | `10` | Max size per uploaded image |
| `APP_LOG_LEVEL` | `info` | `debug` for troubleshooting |
| `ADMIN_EMAIL`, `ADMIN_PASSWORD` | — | Optional first-boot admin bootstrap when no admin exists |

## CLI

```
catalog [serve]                                     start the HTTP server
catalog admin create -email E -password P           create an admin user
catalog admin reset-password -email E -password P   reset a forgotten password
catalog seed-demo [-email E -password P] [-no-images]  load the 20-product demo catalog (refuses non-empty DB)
catalog cleanup                                     delete orphaned media files (not referenced in DB)
catalog prune                                       delete raw analytics events older than retention
catalog version
```

## Testing & verification

```bash
# Unit + integration tests (domain rules, argon2id, media pipeline, SQLite store, tracker, full HTTP app)
go test ./...

# End-to-end browser suite (266 checks): builds the binary, seeds a fresh DB, starts a server on :8091,
# drives Chrome via playwright-core through the storefront, redirects/beacons and the whole admin panel.
cd e2e && npm install && ./run.sh
```

Latest local results:

- `go test ./...` — all packages pass (`internal/app`, `domain`, `media`, `secure`, `store`, `track`).
- `e2e/run.sh` — **266 passed, 0 failed** (public pages/SEO, HTMX filtering/sorting/pagination/reset, mobile drawer/swipe/sticky bar, variant/price/stock/WA-link logic, `/go/*` redirects + WA message templates, beacon dedupe/bots, login/CSRF/rate limit, category & product CRUD, image upload/WebP/OG/delete/orphan handling, inline toggles, slug 301, duplicate/delete with shared files, CSV + XLSX export/import round-trip, settings validation, analytics + CSV, QR PNG/SVG, logout, CSP-clean page pass).
- Steady-state memory: **≈ 25–40 MB RSS** for the Go process after 300 page views + 60 beacons (measured on this build), well inside the 512 MB VPS budget.
- Static release build: `CGO_ENABLED=0 go build -tags nodynamic -trimpath -ldflags "-s -w"` → single ~20 MB static binary.

## Production deployment

Everything for the 1 vCPU / 512 MB VPS baseline lives in [`deploy/`](deploy/):

- [`deploy/RUNBOOK.md`](deploy/RUNBOOK.md) — provision VPS, build & deploy, Cloudflare settings/cache rules/rate limits, admin bootstrap, backups (Litestream → R2, rclone media sync), restore drill, maintenance timers, troubleshooting, go-live checklist.
- [`deploy/Caddyfile`](deploy/Caddyfile), [`deploy/catalog.service`](deploy/catalog.service), [`deploy/catalog.env.example`](deploy/catalog.env.example), [`deploy/litestream.yml`](deploy/litestream.yml), systemd units/timers and helper scripts.

Key production properties: strict CSP (no inline scripts/styles, self-hosted fonts, zero third-party requests), `X-Frame-Options: DENY`, `nosniff`, `Referrer-Policy`, HSTS via Caddy, immutable caching for hashed assets/media, `no-store` on admin/redirect/partial responses, `Vary: HX-Request, HX-History-Restore-Request`, systemd `MemoryMax=220M` + `GOMEMLIMIT=160MiB` + 1 GB swap.

## Project structure

```
cmd/catalog/            CLI entrypoint (serve, admin, seed-demo, cleanup, prune)
embed.go                //go:embed web/templates web/static migrations
migrations/             SQLite schema (0001_init.sql)
internal/
  app/                  server wiring, routes, middleware chain, maintenance job
  admin/                auth, dashboard, products, variants, images, categories, settings, import/export, analytics, QR
  catalog/              public handlers (home, listings, PDP, 404, sitemap, robots, healthz)
  render/               html/template engine, view models, icon set, fingerprinted assets
  store/                SQLite layer (products, variants, images, categories, sessions, events, import, analytics)
  media/                image validation → WebP 1200/400 + OG JPEG, safe media paths, orphan cleanup
  track/                async analytics tracker, /go redirects, /api/e beacon, dedupe
  domain/               pricing/stock/WA/slug/formatting rules
  secure/               argon2id hashing, tokens, visitor hashes
  httpx/                client IP, rate limiters, security headers, logging, panic recovery
  seed/                 optional demo dataset + generated placeholder images
web/
  templates/            public + admin templates (html/template)
  static/               site.css, admin.css, site.js, admin.js, vendored htmx, fonts, favicon, defaults
e2e/                    Playwright end-to-end suite (run.sh, prod-test.mjs, fixtures)
deploy/                 Caddyfile, systemd units/timers, Litestream config, Runbook
docs/screenshots/       Captures from this implementation
poc/                    Original static HTML POC (design reference, 111-check suite) + its README
PLAN.md                 Reference analysis, design tokens, full implementation plan
online_catalog_prd.md   Product requirements
```

## Language convention

- **Routes** are Indonesian: `/produk`, `/c/{slug}`, `/p/{slug}`, `/admin/masuk`, `/admin/keluar`, `/admin/produk`, `/admin/kategori`, `/admin/pengaturan`, `/admin/impor-ekspor`, `/admin/analitik`, `/go/wa/{slug}`, `/go/shopee/{slug}`. Technical endpoints keep standard names (`/healthz`, `/sitemap.xml`, `/robots.txt`, `/api/e`).
- **User-facing text & errors** (pages, admin flash messages, validation messages, HTTP error bodies, JS feedback) are Indonesian.
- **Developer-facing output** (structured logs, request logs, CLI help/output/errors, internal error values that are logged) is English. Admin handlers translate internal errors into Indonesian messages before showing them; the English cause is logged.

## Design decisions & current boundaries

- **Phase 1 only:** no cart/checkout, no customer accounts, no payment/shipping API. WhatsApp uses free `wa.me` deep links; marketplace checkout happens on Shopee.
- **Placeholder content:** the demo dataset (brand "TOKO", numbers, products, prices, generated placeholder images) is fictional. Real data is entered via `/admin` or CSV/XLSX import.
- **Admin password changes** are done with `catalog admin reset-password` (no in-panel password form in Phase 1); sessions last 7 days and are revoked on logout.
- **Product specs** shown on the PDP are derived from real fields (SKU, category, prices, stock, variants, last updated); free-form details go in the description. Custom spec rows are not a separate table in Phase 1.
- **View dedupe** uses an in-memory daily-salted hash map (resets on restart; acceptable for privacy-friendly counters). CTA click counts are unaffected by caching and ad-blockers because they go through `/go/*`.
- **CSS/JS cache-busting** is content-hash based (`?v=<hash>`), so updates apply immediately with immutable caching.
- **Attribution:** layout/visual language inspired by Cat.com; no Caterpillar logos, photos, copy or trademarks are used.

See [`PLAN.md`](PLAN.md) for the original plan, milestones, risks and decision log; implementation deltas are recorded at the top of that file.
