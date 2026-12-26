# Katalog — Online Product Catalog (Phase 1)

A production implementation of the catalog-only storefront described in [`online_catalog_prd.md`](online_catalog_prd.md): a **single Go binary** with server-rendered HTML, HTMX, SQLite (WAL) and embedded templates/assets, routing buyers to **WhatsApp** (pre-filled message) or **Shopee/marketplace** — no cart, no checkout, no customer accounts.

The look & feel adapts the layout and visual language of Cat.com's product pages (yellow/black palette, condensed headlines with a yellow dash, bordered cards, angled hero, grey multi-column footer) — see [`PLAN.md`](PLAN.md) for the design analysis (the original static POC it was based on was removed; it remains in git history).

![Home page](screenshots/home-desktop.jpg)

## Quick start (local)

```bash
# 0) The Go project lives in online-catalog-template/catalog-template/
cd online-catalog-template/catalog-template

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

Open **http://localhost:8080** for the storefront and **http://localhost:8080/admin** for the admin panel (redirects to the Indonesian login route `/admin/masuk`; logout posts to `/admin/keluar`). Data lives in `data/catalog.db` and `data/media/` under `online-catalog-template/catalog-template/` by default.

> Without seeding, the storefront starts with an empty catalog ("Katalog sedang disiapkan") and `/admin` lets you create categories and products from scratch. Set `ADMIN_EMAIL` + `ADMIN_PASSWORD` on first boot to bootstrap the first admin automatically.

**Performance:** see [`performance-increase.md`](performance-increase.md) for the Phase 1 origin-cache analysis, before/after live VPS results, code locations, and embedded raw benchmark data (also consolidated as [`load-tests/2026-12-24-phase1-origin-cache/raw/all-runs.json`](load-tests/2026-12-24-phase1-origin-cache/raw/all-runs.json)). Phase 2 (async activity logs, SQLite WAL pool, native WebP media pipeline, 500/1k/5k scale test, 60 s edge measurement, Lighthouse) is summarized in [`load-tests/2026-12-24-phase2/README.md`](load-tests/2026-12-24-phase2/README.md), [`load-tests/2026-12-24-phase2-edge60/README.md`](load-tests/2026-12-24-phase2-edge60/README.md), and [`docs/lighthouse/`](lighthouse/); the complete single-file context + raw-data report is [`performance-phase2-full-report.md`](performance-phase2-full-report.md). Phase 3 (primary-only lazy OG, auto-batched imports with `Batch X/Y` progress, SQLite `_txlock=immediate`, remote photo retry) is summarized in [`performance-phase3-report.md`](performance-phase3-report.md), with plan [`performance-phase3-plan.md`](performance-phase3-plan.md) and live/raw verification under [`load-tests/2026-12-24-phase3/README.md`](load-tests/2026-12-24-phase3/README.md).

## Screenshots

| Storefront (desktop) | Admin panel |
| :--- | :--- |
| ![Home](screenshots/home-desktop.jpg) | ![Admin dashboard](screenshots/admin-dashboard.jpg) |
| ![Catalog](screenshots/catalog-desktop.jpg) | ![Admin products](screenshots/admin-products.jpg) |
| ![Product detail](screenshots/pdp-desktop.jpg) | ![Admin product editor](screenshots/admin-product-edit.jpg) |
| ![Admin analytics](screenshots/admin-analytics.jpg) | ![Admin import/export](screenshots/admin-import.jpg) |

Mobile (390 px): [home](screenshots/home-mobile.jpg) · [catalog](screenshots/catalog-mobile.jpg) · [product](screenshots/pdp-mobile.jpg) · [admin dashboard](screenshots/admin-dashboard-mobile.jpg). More captures in [`screenshots/`](screenshots/).

## What is implemented (PRD mapping)

### Public catalog (§3.1–3.3)

| Route | Description |
| :--- | :--- |
| `GET /` | Hero (eyebrow, title, copy, CTA labels, stat labels, uploaded hero image/video/GIF, split/full-image layout, dark text backdrop toggle editable in settings; hero media clickable to open zoom/expand lightbox), featured categories, 6 featured/latest products, WhatsApp + marketplace band, benefits, 3-step how-to, FAQ, footer, configurable header help link and optional floating help/WhatsApp button (each with independent toggle/icon/text/link settings) |
| `GET /produk` | All products — search (name, product SKU, variant SKU/label), category filter, "Hanya Ready Stock", sort (Terbaru / Harga Terendah / Harga Tertinggi), 24 per page (configurable), active-filter chips, empty state |
| `GET /c/{slug}` | Category landing with the same filters/sort/pagination; canonical `/c/{slug}` |
| `GET /p/{slug}` | Product detail: WebP gallery + thumbnails + mobile swipe, price/promo/strike-through, stock badge, variant selector, **Pesan via WhatsApp** + **Beli di Shopee** CTAs, spec table, related products, copy link, share to WhatsApp, sticky mobile buy bar, `?src=qr` attribution, draft preview for admins (`?preview=1`) |
| `GET /go/wa/{slug}`, `GET /go/shopee/{slug}` | Outbound redirect endpoints: build the destination from DB/settings (never user input), record a click event, `302` to `wa.me` / marketplace. Rate limited per IP, `no-store` |
| `POST /api/e` | View beacon (deduped per visitor/product/day with a daily-salted hash; bots/prefetch ignored) |
| `GET /sitemap.xml`, `/robots.txt`, `/healthz` | Generated from published content; health endpoint pings SQLite |
| `GET /media/…`, `/static/…` | Content-hashed WebP/JPEG derivatives and fingerprinted assets, `Cache-Control: immutable` |

- **Filtering works without JavaScript** (normal GET form) and is progressively enhanced with HTMX partial swaps (`HX-Request: true` returns only `#catalog-results`). URL state is managed client-side with clean query strings; back/forward reloads the server-rendered page.
- **Origin response cache (2026-12-24):** bounded in-process exact-URI cache for anonymous GET `/`, `/produk`, `/c/{slug}`, `/p/{slug}` (`internal/pagecache`; 512 entries / 8 MiB / 512 KiB per response / 5 min safety TTL). Bypasses and never caches cookie-bearing, htmx (`HX-Request`/`HX-History-Restore-Request`), `?preview=1`, non-200, non-HTML, `Set-Cookie`, or `no-store` responses; static export bypasses it. Successful content audits and import job rows synchronously invalidate it (`Admin.CachePurger`) and still forward to Cloudflare purge when configured; `X-Origin-Cache: HIT|MISS|BYPASS` is diagnostic. `Store.Settings()` snapshots are cached with a generation counter invalidated on save/seed; versioned `/theme.css?v=<hash>` is served `public, max-age=31536000, immutable`; product lists/related/export load images/variants in batched queries.
- **SEO:** per-product `<title>`, meta description, canonical, OpenGraph (`og:type=product`, absolute raster `-og.jpg` 1200×630, `product:price:*`), Twitter card, JSON-LD `Product` (IDR price, `InStock`/`PreOrder`/`OutOfStock`), `WebSite` + `SearchAction` on home, `CollectionPage` on listings, `noindex,follow` on search-result pages, 301 redirects for renamed product slugs.
- **Variants & pricing rules:** a variant price override replaces the product price and hides the strike-through/promo; otherwise the product's promo price applies. Product-level stock is derived from variants when variants exist (Ready if any variant is Ready, else Pre-Order if any is Pre-Order, else Habis). Out-of-stock variants/products switch the WhatsApp CTA to an availability question.
- **WhatsApp pre-fill:** product, variant, SKU, effective price, status and product URL (`?src=…`). Links from listing cards default to the first variant.

### Admin panel (§3.4)

- **Auth:** email + password (argon2id), server-side sessions stored hashed in SQLite, `HttpOnly` + `SameSite=Lax` cookie (`Secure` in production), CSRF tokens on every state-changing form, login rate limiting (5 failures / 15 min per email+IP, 20 per IP), logout.
- **Dashboard:** published/draft/out-of-stock counts, 7-day views/WA/Shopee clicks, quick links, homepage QR downloads, recent products, out-of-stock list, top-clicked products.
- **Admin activity logging (2026-12-24 Phase 2):** `activity_logs` rows are enqueued non-blocking from `admin.WithActivity` into `internal/activitylog` (buffered 4096, batches up to 100 every 500 ms, one SQLite transaction per batch; dropped count logged; graceful drain/flush on shutdown; isolated admin unit tests fall back to synchronous `RecordActivity` when no sink is wired). Old activity rows are pruned by the app maintenance loop using `analytics_retention_days` (default 90 days) via `Store.PruneActivityLogs`; `audit_logs` remain synchronous and unpruned. `APP_DB_MAX_OPEN_CONNS` (default 4, clamped 1–16) lets WAL readers overlap; the 2026-12-24 local A/B picked 4 over 1/2/8 (activity batching gave +12–15%, pool 4 gave +58–123% admin read throughput vs baseline). **Media (2026-12-24 Phase 2):** WebP derivative encoding can use native `libwebp` loaded by purego (`gen2brain/webp`; build without `-tags nodynamic`, install `libwebp7` + `libwebpdemux2` + `.so` symlinks; startup log `webp=native`) with pure-Go fallback; thumbnails derive from the 1200px main image, OG reuses main when it covers 1200×630, and images already within target dimensions skip resize cloning — see `docs/load-tests/2026-12-24-phase2/README.md`.
- **Products:** search/filter table with **inline HTMX toggles** for stock (Ready/Pre-Order/Habis), publish/draft and featured; create/edit with validation; **variants repeater** (label, SKU, price override, stock); duplicate (draft `-salinan`, SKU `-COPY`); delete (disk files removed only when no other product references them); **safe bulk delete** via row checkboxes/select-all → confirmation dialog listing selected products → `POST /admin/produk/hapus-massal` (requires explicit `confirm=1`, validates all IDs, atomic all-or-nothing transaction, max 200 IDs, preserves filters/return URL, CSRF-protected, audited as `product.bulk_delete`); slug history/301.
- **Images:** multi-upload (JPEG/PNG/WebP ≤ 10 MB, max 6 per upload, 12 per product) validated by content type + decode; EXIF orientation applied and metadata stripped by re-encode; derivatives: **WebP 1200 px + WebP 400 px + OG JPEG 1200×630**; native `libwebp` via purego when present (else pure-Go fallback); set primary, reorder, alt text, delete; orphan cleanup command/timer.
- **Categories:** create, rename, slug, icon, blurb, reorder (up/down), delete guard when products exist.
- **Settings (tabbed UI: Toko & Kontak / Tampilan / Hero & Navigasi / Konten Beranda / SEO & Analitik):** store name/legal name/tagline/city/email, WhatsApp number/display/greeting/hours, marketplace name/URL, hero (eyebrow/title/copy, CTA labels, stat labels, hero image upload 16:9 WebP + optional hero video/GIF upload (MP4, WebM, or animated GIF max 20 MB; image as poster/fallback), remove/reset, `hero_layout` split/full-image card, `hero_dark_bg` dark text backdrop toggle), header help link (`header_help_show` toggle, `header_help_icon` headset/whatsapp/chat/help/mail, `header_help_label` max 60 chars, `header_help_url` optional http/https link; empty URL falls back to store WhatsApp link; controls the desktop top-bar link only), floating help/WhatsApp button (`float_wa_show` toggle, `float_wa_icon` headset/whatsapp/chat/help/mail, `float_wa_label` max 60 chars, `float_wa_url` optional http/https link; empty URL falls back to store WhatsApp link; fixed bottom-right, above mobile sticky buy bar) — both configured independently, About Us section (`home_show_about`, `home_about_title`, `home_about_text`: toggle + custom title/multiline text; also adds Tentang Kami links in footer/drawer), header custom filter item (`nav_preset_*`: custom label + `/produk` preset filters for one or more categories (multi-select), keyword, stock, sort; replaces the default Ready Stock nav link; can be hidden), Instagram/TikTok, SEO defaults, analytics retention days. Clicking the hero image/video/GIF opens a fullscreen lightbox: images and GIFs support zoom 100–400%, click-to-zoom, drag/pan, wheel and pinch; videos open with native controls and audio; Escape/backdrop/close button dismiss.
- **Audit & activity logs (backend/DB only, no UI):** migration `0003` adds `audit_logs` (semantic change/security audit trail with actor, action, entity, IP/UA, success, JSON metadata) and `activity_logs` (all `/admin` HTTP requests + login/logout events with status/duration/actor/session ref); audit writes stay synchronous, activity rows use the buffered/batched async writer and are pruned by maintenance after `analytics_retention_days` (default 90 days); store exposes `RecordAudit`/`ListAuditLogs`, `RecordActivity`/`InsertActivityBatch`/`ListActivityLogs`/`PruneActivityLogs`. Public visitor activity stays in `click_events`/`click_daily`.
- **Branding (Pengaturan → “Logo, Ikon, Warna & Font”):** upload a custom logo (PNG/JPEG/WebP ≤ 5 MB → transparent 600×240 WebP) and favicon/app icon (→ 128×128 PNG); toggle showing the store name beside the logo; choose a colour preset (Classic Yellow default, Midnight, Forest, Ocean, Sunset) or fine-tune `theme_primary`, `theme_accent`, `theme_bg`, `theme_surface`, `theme_ink`, `theme_dark`; choose a global font scheme (`theme_font`: Katalog default Roboto Condensed + Noto Sans, Noto Sans, Editorial Playfair Display, Modern Plus Jakarta Sans, Sistem) using self-hosted fonts, upload custom fonts (`.woff2`, `.woff`, `.ttf`, `.otf`, max 2 MB each, up to 8; stored under `/media/font/<hash>.<ext>`), and override fonts per public section (`theme_font_header`, `theme_font_hero`, `theme_font_categories`, `theme_font_featured`, `theme_font_benefits`, `theme_font_steps`, `theme_font_faq`, `theme_font_footer`; blank = follow global). Colour, font, logo, icon and hero selections preview live in the admin settings page before saving. Settings are served as a same-origin dynamic stylesheet at `/theme.css?v=<hash>` (no inline styles, so strict CSP stays intact), linked from every public page, admin page and login; `/favicon.ico` redirects to the uploaded icon when set. Removing an upload reverts to the built-in mark/favicon, and replaced files are deleted only after the DB save succeeds. The static exporter copies `theme.css`, all self-hosted font files, referenced `/media/brand/*` files and uploaded custom fonts under `/media/font/*`. Brand URLs are restricted to `/media/brand/<hash>-{logo.webp,icon.png,hero.webp,hero.mp4,hero.webm,hero.gif}`; font uploads are signature-validated and stored as `/media/font/<hash>.{woff2,woff,ttf,otf}`; hex colours are validated `#RRGGBB`; font schemes are validated against the built-in registry and uploaded font library.
- **Import/export + history:** CSV + XLSX export of products **and** variant rows (same flat format, round-trip safe); import with **dry-run preview** (per-row planned changes/creates, validation errors, skipped unknown variant/parent rows) then transactional apply; **new product rows are created** when the SKU does not exist and required fields are valid (`name`, existing `category` name/slug, `price_idr` > 0; defaults `stock_status=ready`, `is_published=1`, `is_featured=0` (explicit `is_featured=1`/`ya` or alias `produk_unggulan`/`produk unggulan`/`unggulan`/`featured` marks it featured; `tayang`/`is_tayang` aliases `is_published`); auto unique slug; variant rows still update existing variants only); promo/shopee can be cleared with empty cells; variant rows carry `parent_sku` + override price; derived stock is recomputed. Photos can be updated/added via `cover_image` + `image_1`…`image_11` URLs (`http(s)` remote images downloaded/converted on apply with SSRF protection, or existing `/media/...` paths; max 12/product, max 300 remote downloads per apply; non-empty photo set replaces product gallery in column order). Import apply runs as a **background job** (per-row transactions) with live progress (`processed/total`, current row, per-status counters) at `/admin/impor/riwayat` and `/admin/impor/riwayat/{id}` (polled via htmx); any admin session can monitor running imports. Every import and export (CSV/XLSX) is recorded in the `transfer_history` table and listed on the Riwayat page with status, filename, admin, summary, duration, and per-row detail; interrupted jobs are marked error on server restart.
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
| `APP_DB_MAX_OPEN_CONNS` | `4` | SQLite WAL pool size (1 = single serialised connection; concurrency A/B picked 4) |
| `APP_LOG_LEVEL` | `info` | `debug` for troubleshooting |
| `ADMIN_EMAIL`, `ADMIN_PASSWORD` | — | Optional first-boot admin bootstrap when no admin exists |
| `CF_ZONE_ID`, `CF_API_TOKEN` | — | Optional Cloudflare HTML cache purge (scoped Zone→Cache Purge token); auto-enables when both set |
| `CF_PURGE_ENABLED` | auto (`true` if zone+token set) | Set `false` to disable app-side purge (emergency kill switch) |

### Storing credentials

Secrets are individual files under `~/.config/catalog/secrets/` (directory mode 700, files 600) — the same convention as `~/.config/rideblitz/secrets` in the rdb repo — so tools and agents can read them without a passphrase. Nothing secret is stored in the repository.

```bash
scripts/credentials.sh init                                # create the secrets dir
scripts/credentials.sh set LITESTREAM_SECRET_ACCESS_KEY     # hidden prompt
scripts/credentials.sh list                                # key names only
scripts/credentials.sh get LITESTREAM_SECRET_ACCESS_KEY
scripts/credentials.sh export /tmp/litestream.env           # mode 600, for systemd EnvironmentFile
scripts/credentials.sh path LITESTREAM_SECRET_ACCESS_KEY    # file path, for other tools
```

`CREDENTIALS_DIR` overrides the location. Prefer the hidden prompt (or `printf '%s' "$VALUE" | scripts/credentials.sh set KEY`) over passing a value as an argument, which leaks into shell history.

## CLI

```
catalog [serve]                                     start the HTTP server
catalog admin create -email E -password P [-superadmin] [-permissions a,b | -all]
                                                    create an admin (regular admins need explicit permissions)
catalog admin permissions -email E [-set a,b | -grant a,b | -revoke a,b]
catalog admin permissions -email E [-promote | -demote]
                                                    change permissions / superadmin (applies live; last superadmin protected)
catalog admin list                                  list admins, roles and explicit permissions
catalog admin reset-password -email E -password P   reset a forgotten password
catalog seed-demo [-email E -password P] [-no-images]  load the 20-product demo catalog (refuses non-empty DB)
catalog cleanup                                     delete orphaned media files (not referenced in DB)
catalog prune                                       delete raw analytics events older than retention
catalog export-static [-out dist] [-base-url URL] [-clean] [-noindex] [-client-filter] [-fail-on-missing-media]
                                                    render a self-contained Cloudflare Pages static site
catalog version
```

### Static export (Cloudflare Pages)

```bash
# from online-catalog-template/catalog-template/ — build a demo deployment (noindex + client-side search/filter, no server required)
catalog export-static -out ../catalog-template-static -base-url https://katalog-demo.pages.dev -noindex
npx wrangler pages dev ../catalog-template-static
npx wrangler pages deploy ../catalog-template-static --project-name katalog-demo
```

`export-static` renders the same public templates as `catalog serve`, rewrites WhatsApp/Shopee CTAs to direct outbound URLs, copies only media derivatives referenced by published products, emits `_headers`, `_redirects` (slug-history 301s), `sitemap.xml`/`robots.txt`, `404.html` and `static/search-index.json`. `-client-filter=false` hides server-only search/sort controls while keeping category links functional.

## Testing & verification

```bash
# Unit + integration tests (domain rules, argon2id, media pipeline, SQLite store, tracker, full HTTP app)
go test ./...

# End-to-end browser suite (266 checks): builds the binary, seeds a fresh DB, starts a server on :8091,
# drives Chrome via playwright-core through the storefront, redirects/beacons and the whole admin panel.
cd online-catalog-template/catalog-template/e2e && npm install
../../scripts/e2e.sh
```

Latest local results:

- `go test ./...` — all packages pass (`internal/app`, `domain`, `media`, `secure`, `store`, `track`).
- `online-catalog-template/scripts/e2e.sh` — **266 passed, 0 failed** (public pages/SEO, HTMX filtering/sorting/pagination/reset, mobile drawer/swipe/sticky bar, variant/price/stock/WA-link logic, `/go/*` redirects + WA message templates, beacon dedupe/bots, login/CSRF/rate limit, category & product CRUD, image upload/WebP/OG/delete/orphan handling, inline toggles, slug 301, duplicate/delete with shared files, CSV + XLSX export/import round-trip, settings validation, analytics + CSV, QR PNG/SVG, logout, CSP-clean page pass).
- Steady-state memory: **≈ 25–40 MB RSS** for the Go process after 300 page views + 60 beacons (measured on this build), well inside the 512 MB VPS budget.
- Static release build: `CGO_ENABLED=0 go build -tags nodynamic -trimpath -ldflags "-s -w"` → single ~20 MB static binary.

## Production deployment

Everything for the 1 vCPU / 512 MB VPS baseline lives in [`online-catalog-template/catalog-template/deploy/`](../online-catalog-template/catalog-template/deploy/):

- [`deploy/RUNBOOK.md`](../online-catalog-template/catalog-template/deploy/RUNBOOK.md) — provision VPS, build & deploy, Cloudflare settings/cache rules/rate limits, admin bootstrap, backups (Litestream → R2, rclone media sync), restore drill, maintenance timers, troubleshooting, go-live checklist.
- [`client-vps-deployment.md`](client-vps-deployment.md) — how the catalog is deployed to the citytop/client VPS via Ansible, how the demo becomes the client domain, and how to separate future clients into per-client profiles.
- [`client-domain-cutover-book.md`](client-domain-cutover-book.md) — **step-by-step domain cutover book** to follow whenever the user asks to switch a client's domain: preflight, Cloudflare zone/NS/Rumahweb API exact-UA, Origin CA cert/cache rules/purge token, one-pass Ansible deploy, verification/smoke, cleanup, and troubleshooting.
- [`umami-central-analytics-plan.md`](umami-central-analytics-plan.md) — feasibility assessment + implementation plan for central self-hosted Umami on personal VPS `faris` tracking `citytopofficial.com` through a same-origin `/umami/*` Caddy proxy (strict CSP unchanged).
- [`news-digest-faris-feasibility.md`](news-digest-faris-feasibility.md) — feasibility assessment (no implementation) for a twice-daily 07:00/17:00 WIB English news digest on `faris`: deterministic trusted **RSS feed allowlist + direct finance APIs** → Pi synthesis-only in Docker (no generic webfetch) → systemd timers, ntfy click-through, and mobile reading via static page + Atom feed or optional Miniflux + third-party apps; includes verified server baseline, finance/API caveats, security/cost notes, and open decisions. Companion review: [`news-digest-prd-review.md`](news-digest-prd-review.md) — review of `docs/news_digest_prd.md` updated with decisions: **07:00 + 17:00 WIB**, no trafilatura, min-5 target, conservative pre-deadline run, **OpenCode CLI one-shot (`--standalone`, no idle service)** replacing Pi, Exa optional trial (card-verification caveat + corrected pricing), finance labeling/schema/fail-closed fixes, and unchanged ntfy + HTTPS reader core flow.
- **News digest service (implemented & deployed 2026-12-27, Go):** [`news-digest/README.md`](../news-digest/README.md) + [`news-digest/deploy/README.md`](../news-digest/deploy/README.md) — Go service at `/opt/news-digest` on `faris`, static reader/Atom at https://digest.boardwallfloor.cloud, ntfy `news-digest` topic, systemd generation 06:45/16:45 WIB + notify 07:00/17:00 WIB. The PRD draft (`docs/news_digest_prd.md`) remains the historical draft; the implemented design is documented in the review + README.
- [`blog-static-site-poc-plan.md`](blog-static-site-poc-plan.md) — plan + working POC for a **writer-first WYSIWYG static blog** service (v0.2.0): single TipTap canvas (text, photo-only auto layout, mixed; no Markdown/blocks/tags/frontmatter), optional title, **Save = draft only**, explicit **Go Live** publishes + auto-builds/deploys an atomic VPS release (Caddy `current` symlink, systemd/Caddy examples in `blog-poc/deploy/`); Express 5 + SQLite, Sharp/WebP, Astro 6; English-only seed with 2 live main articles + 1 draft; deployment target VPS (no Cloudflare/CI). Code/runbook: [`blog-poc/README.md`](../blog-poc/README.md); verify with `cd blog-poc && npm test` (typecheck + 8 API tests + 75-check browser E2E).
- [`deploy/Caddyfile`](../online-catalog-template/catalog-template/deploy/Caddyfile), [`deploy/catalog.service`](../online-catalog-template/catalog-template/deploy/catalog.service), [`deploy/catalog.env.example`](../online-catalog-template/catalog-template/deploy/catalog.env.example), [`deploy/litestream.yml`](../online-catalog-template/catalog-template/deploy/litestream.yml), systemd units/timers and helper scripts.

Key production properties: strict CSP (no inline scripts/styles, self-hosted fonts, zero third-party requests), `X-Frame-Options: DENY`, `nosniff`, `Referrer-Policy`, HSTS via Caddy, immutable caching for hashed assets/media, `no-store` on admin/redirect/partial responses, `Vary: HX-Request, HX-History-Restore-Request`, systemd `MemoryMax=220M` + `GOMEMLIMIT=160MiB` + 1 GB swap.

## Project structure

```
online-catalog-template/catalog-template/    The Go project (module citytop)
  cmd/catalog/              Go service entrypoint (serve, admin, seed-demo, cleanup, prune, export-static)
  embed.go                  //go:embed templates statics migrations
  migrations/               SQLite schema (0001_init.sql)
  internal/
    app/                    server wiring, routes, middleware chain, maintenance job
    admin/                  auth, dashboard, products, variants, images, categories, settings, branding uploads, import/export, analytics, QR
    app/                    server wiring, routes (`/theme.css`, dynamic `/favicon.ico`), middleware chain, maintenance job
    branding/               colour presets, hex validation, derived tokens, generated theme CSS (hash cache key)
    catalog/                public handlers (home, listings, PDP, 404, sitemap, robots, healthz)
    render/                 html/template engine, view models, icon set, fingerprinted assets
    store/                  SQLite layer (products, variants, images, categories, sessions, events, import, analytics)
    media/                  image validation → WebP 1200/400 + OG JPEG, brand logo/icon files, safe media paths, orphan cleanup
    track/                  async analytics tracker, /go redirects, /api/e beacon, dedupe
    domain/                 pricing/stock/WA/slug/formatting rules
    secure/                 argon2id hashing, tokens, visitor hashes
    httpx/                  client IP, rate limiters, security headers, logging, panic recovery
    seed/                   optional demo dataset + generated placeholder images
  templates/                public + admin HTML templates (html/template)
  statics/                  site.css, admin.css, site.js, admin.js, vendored htmx, fonts, favicon, defaults
  e2e/                      Playwright end-to-end suite (prod-test.mjs, fixtures)
  deploy/                   Caddyfile, systemd units/timers, Litestream config, Runbook
online-catalog-template/catalog-template-static/  Generated static site (catalog export-static), ignored by git
online-catalog-template/scripts/            Catalog helper scripts (e2e.sh, catalog-maintenance.sh, catalog-media-backup.sh, benches)
online-catalog-template/ansible/            Catalog VPS Ansible deploy (base + catalog roles)
docs/                       Shared workspace documentation
  README.md                 This file
  PLAN.md                   Reference analysis, design tokens, full implementation plan
  online_catalog_prd.md     Product requirements
  static_export_prd.md      Static export requirements
  screenshots/              Captures from this implementation
```

## Sibling service templates

Two independent services were built from this baseline with the same full backend, admin dashboard, analytics, import/export, QR and static export:

- [`online-catalog-template/hungry-tiger/`](../online-catalog-template/hungry-tiger/) — **Tandoor Tiger**, warm rust/gold sauce concept (module `hungrytiger`).
- [`online-catalog-template/aesop/`](../online-catalog-template/aesop/) — **Aurēlia**, cream/editorial formulations concept (module `aesop`).

Both include the admin-managed logo/icon/colour branding system described above, tailored demo datasets (4 categories × 20 products), themed public templates/fonts and contract tests. Static exports are generated in `online-catalog-template/hungry-tiger-static/` and `online-catalog-template/aesop-static/` (git-ignored, like `online-catalog-template/catalog-template-static/`). See [`two_service_implementation_plan.md`](two_service_implementation_plan.md) for the plan, architecture and verification log.

**Live Cloudflare Pages demos:** https://demo-template-hungry-tiger.pages.dev/ and https://demo-template-aesop.pages.dev/ (see [`online-catalog-template/cloudflare-pages/README.md`](../online-catalog-template/cloudflare-pages/README.md)). Workers configs are prepared but not deployed (Wrangler not authenticated); see `online-catalog-template/cloudflare-workers/`.

## Language convention

- **Routes** are Indonesian: `/produk`, `/c/{slug}`, `/p/{slug}`, `/admin/masuk`, `/admin/keluar`, `/admin/produk`, `/admin/kategori`, `/admin/pengaturan`, `/admin/impor-ekspor`, `/admin/analitik`, `/go/wa/{slug}`, `/go/shopee/{slug}`. Technical endpoints keep standard names (`/healthz`, `/sitemap.xml`, `/robots.txt`, `/api/e`).
- **User-facing text & errors** (pages, admin flash messages, validation messages, HTTP error bodies, JS feedback) are Indonesian.
- **Developer-facing output** (structured logs, request logs, CLI help/output/errors, internal error values that are logged) is English. Admin handlers translate internal errors into Indonesian messages before showing them; the English cause is logged.

## Design decisions & current boundaries

- **Phase 1 only:** no cart/checkout, no customer accounts, no payment/shipping API. WhatsApp uses free `wa.me` deep links; marketplace checkout happens on Shopee.
- **Placeholder content:** the demo dataset (brand "TOKO", numbers, products, prices, generated placeholder images) is fictional. Real data is entered via `/admin` or CSV/XLSX import.
- **Admin accounts & permissions** are CLI/DB-managed (no admin-management UI): `catalog admin create|permissions|list|reset-password`. Superadmin bypasses all checks; regular admins need explicit grants covering dashboard, products, categories, analytics/QR, import/export/history, and settings view + per-tab edit (`settings.toko|tampilan|hero|konten|seo.edit`). Every admin route is default-deny (Indonesian 403 + `authz.denied` audit), settings tab changes are gated per tab, and permission changes take effect on existing sessions immediately. **Admin password changes** are done with `catalog admin reset-password` (no in-panel password form in Phase 1); sessions last 7 days and are revoked on logout.
- **Product specs** shown on the PDP are derived from real fields (SKU, category, prices, stock, variants, last updated); free-form details go in the description. Custom spec rows are not a separate table in Phase 1.
- **View dedupe** uses an in-memory daily-salted hash map (resets on restart; acceptable for privacy-friendly counters). CTA click counts are unaffected by caching and ad-blockers because they go through `/go/*`.
- **CSS/JS cache-busting** is content-hash based (`?v=<hash>`), so updates apply immediately with immutable caching.
- **Attribution:** layout/visual language inspired by Cat.com; no Caterpillar logos, photos, copy or trademarks are used.

See [`PLAN.md`](PLAN.md) for the original plan, milestones, risks and decision log; implementation deltas are recorded at the top of that file.
