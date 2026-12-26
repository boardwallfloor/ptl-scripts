# Implementation Plan — Branding + Two Service Templates

Status: **completed** · Completed 2026-12-22 23:45 WIB

## Goal

1. Add admin-managed **branding** (logo, favicon/icon, brand name display, colour palette)
   to `online-catalog-template/catalog-template/`, wired through public pages, admin pages, login, favicon and static export.
2. Create two independent Go services copied from the hardened `online-catalog-template/catalog-template/` baseline:
   - `online-catalog-template/hungry-tiger/` — Tandoor Tiger, warm rust/gold bold sauce template.
   - `online-catalog-template/aesop/` — Aurēlia, quiet cream/editorial formulations template.
   Each has the complete catalog backend, admin dashboard, media pipeline, analytics,
   import/export, QR, static export, tailored seed demo data, tests and docs.
3. Keep `online-catalog-template/catalog-template/` visual defaults unchanged while making its look configurable.
4. Produce static exports into the sibling `hungry-tiger-static/` and `aesop-static/` folders.

## Architecture

All three services share the same package layout and behaviour:

```
<service>/
  cmd/<service>/main.go     serve, admin, seed-demo, cleanup, prune, export-static
  internal/
    admin/                  auth, dashboard, products, categories, import/export, analytics, settings
    app/                    routing, middleware, maintenance
    branding/               theme presets, hex validation, CSS generation  (NEW)
    catalog/                public home, listing, PDP, sitemap, robots, health
    config/                 env configuration
    domain/                 pricing, stock, WhatsApp, slug rules
    exporter/               Cloudflare Pages static export
    httpx/                  security headers, rate limits
    media/                  image pipeline + brand logo/icon files        (EXTENDED)
    render/                 templates + view models
    secure/                 argon2id, tokens
    seed/                   tailored demo dataset + placeholder art
    store/                  SQLite layer
    track/                  click analytics + redirects
  migrations/0001_init.sql
  statics/                  css, js, fonts, images
  templates/                public + admin templates
  deploy/                   Caddy, systemd, Litestream, runbook
  e2e/                      smoke suite
  go.mod / go.sum / embed.go / .gitignore / README.md
```

### Branding design (shared behaviour)

New settings (stored in existing `settings` key/value table — no migration needed):

| Key | Default (catalog) | Purpose |
| :--- | :--- | :--- |
| `brand_logo_url` | empty | Uploaded logo/mark URL (`/media/brand/...`); empty = built-in template mark |
| `brand_icon_url` | empty | Uploaded favicon/app icon URL; empty = built-in `favicon.svg` |
| `brand_show_name` | `1` | Show store name beside logo/mark (0 hides it for image-only logos) |
| `theme_preset` | `classic` | Selected preset label; preset values populate the colour fields |
| `theme_primary` | `#ffcd11` | Main accent: CTA, active states, highlights |
| `theme_accent` | `#ffcd11` | Secondary accent |
| `theme_bg` | `#ffffff` | Page background |
| `theme_surface` | `#f4f4f4` | Cards / alternate surfaces |
| `theme_ink` | `#111111` | Primary text |
| `theme_dark` | `#000000` | Dark bands / footer / admin sidebar |

- `internal/branding` validates hex colours, mixes derived tokens (`muted`, `line`,
  `line-soft`, `on-primary`, `on-dark`, soft surfaces) and emits CSS custom properties.
- The CSS is served from a same-origin dynamic stylesheet **`/theme.css?v=<hash>`** linked
  after `site.css`, so the strict CSP (`style-src 'self'`) stays intact and settings apply
  immediately everywhere (public, admin, login). Static export writes `theme.css` and
  keeps links working.
- `media.Service` gains validated brand file handling:
  - logo → `/media/brand/<hash>-logo.webp` (max 600×240, alpha preserved)
  - icon → `/media/brand/<hash>-icon.png` (128×128 square, centre-cropped)
  - brand paths are accepted by `Resolve` for safe serving, ignored by product orphan cleanup.
- Admin saves settings as `multipart/form-data`; uploads are validated; replacement/removal
  deletes old brand files only after DB save succeeds. Form accepts old urlencoded payloads too.
- Admin settings page gets a **“Logo, Ikon & Warna”** panel: current previews, file inputs,
  remove checkboxes, preset selector, six colour pickers and a show-name checkbox.
- Public/admin templates use `brand_mark`, `brand_logo`, `brand_icon` blocks; favicon route
  redirects to the uploaded icon when present. Exporter copies referenced brand files.
- Each service ships its own default palette, presets, built-in mark and fonts.

## Execution steps & test gates

1. **Plan** — this document. (gate: reviewed layout + token mapping)
2. **Catalog-template branding**
   - Add `branding` package + unit tests (hex validation, derived tokens, presets, CSS, hash).
   - Extend media brand file pipeline + unit tests (valid logo/icon, bad type, path rejection).
   - Store defaults/keys, render `SiteVM` theme fields, `/theme.css`, favicon redirect.
   - Templates: `theme.css` link, logo/icon blocks, admin settings panel, JS preset sync.
   - Settings handler: upload/remove/validation + legacy URL-encoded support.
   - CSS: map core surfaces/accents/sidebar/buttons to theme tokens.
   - Exporter: copy brand files + emit `theme.css`.
   - Tests: `go test ./...`; admin/upload/theme HTTP tests.
3. **Clone baseline** — copy catalog-template (minus runtime data) into `online-catalog-template/hungry-tiger/` and
   `online-catalog-template/aesop/`; rename modules/imports/binaries/command docs. Gate: `go test ./...` in each.
4. **Hungry Tiger service**
   - Rust/gold/dark theme defaults + presets, fonts (Archivo/Archivo Black), built-in tiger mark.
   - Service home template and CSS overrides matching the bold sauce concept.
   - Tailored 4-category / 20-product sauce demo dataset + warm placeholder palette.
   - Service-specific tests, README, deploy naming. Gate: `go test ./...`, build, seeded HTTP/browser smoke.
5. **Aurēlia service**
   - Cream/charcoal editorial theme + presets, fonts (Cormorant Garamond/Marcellus/Inter), A monogram.
   - Editorial home template + CSS overrides matching the quiet formulations concept.
   - Tailored 4-category / 20-product formulations demo dataset + amber/sage placeholder palette.
   - Service-specific tests, README, deploy naming. Gate: `go test ./...`, build, seeded HTTP/browser smoke.
6. **Static exports & end-to-end verification**
   - Export both seeded services to `hungry-tiger-static/` and `aesop-static/`.
   - Run HTTP + Playwright smoke on all three services: public pages, admin dashboard, settings,
     logo/icon upload, colour change reflected in `/theme.css` + pages, removal/revert.
   - Run catalog-template existing test suite + regression smoke. Gate: all tests green.

## Acceptance criteria — all met

- [x] Admin on all three services can upload/remove logo & icon and change colours/presets without code changes.
- [x] Saved colours are served via `/theme.css`, visible on public + admin pages, survive restart, and export into static builds.
- [x] CSP stays strict (`style-src 'self'`, `script-src 'self'`); no inline style/script introduced.
- [x] `go test ./...` passes in `online-catalog-template/catalog-template/`, `online-catalog-template/hungry-tiger/`, and `online-catalog-template/aesop/`.
- [x] Each new service boots, seeds 20 tailored demo products, serves home/catalog/PDP/admin.
- [x] `hungry-tiger-static/` and `aesop-static/` contain self-contained exports with zero broken assets.

## Verification log (2026-12-22)

| Gate | Result |
| :--- | :--- |
| `online-catalog-template/catalog-template/` `go test ./...` | all packages pass (incl. new `branding`, app branding upload/remove/checkbox tests, exporter theme+brand assets) |
| `online-catalog-template/hungry-tiger/` `go test ./...` | all packages pass |
| `online-catalog-template/aesop/` `go test ./...` | all packages pass |
| `online-catalog-template/catalog-template/` existing Playwright suite `./online-catalog-template/scripts/e2e.sh` | **266 passed, 0 failed** |
| `online-catalog-template/catalog-template/` static binary build | `catalog build ok` |
| `online-catalog-template/hungry-tiger/` static binary build | `hungry-tiger build ok` |
| `online-catalog-template/aesop/` static binary build | `aesop build ok` |
| Combined branding browser flow on all three services (login, preset JS, custom colour, logo+icon upload, show-name toggle, `/theme.css`, `/favicon.ico`, admin/public/login, remove/revert) | **69 passed, 0 failed**, zero console/page errors |
| `online-catalog-template/hungry-tiger/e2e` smoke (`BASE=http://127.0.0.1:8091 node smoke.mjs`) | **60 passed, 0 failed** |
| `online-catalog-template/aesop/e2e` smoke (`BASE=http://127.0.0.1:8092 node smoke.mjs`) | **60 passed, 0 failed** |
| `hungry-tiger` static export → `hungry-tiger-static/` | 27 pages · 20 products · 4 categories · 240 media files · 284 files · 5.32 MB |
| `aesop` static export → `aesop-static/` | 27 pages · 20 products · 4 categories · 240 media files · 284 files · 5.56 MB |
| Static exports served locally + Playwright check of home/catalog/category/PDP | 0 broken images, 0 console/4xx errors, theme CSS + custom fonts loaded |
| Responsive scan (320/390/640/768/1024/1280/1440/1920 px) | no horizontal overflow; header/hero grids adapt |

### Delivered files (high level)

- `online-catalog-template/catalog-template/`: `internal/branding/`, `internal/media` brand pipeline, `/theme.css` + dynamic `/favicon.ico` routes in `internal/app`, settings panel/templates/JS/CSS, exporter theme/brand copy, docs/tests.
- `online-catalog-template/hungry-tiger/`: complete Go module (`hungrytiger`), Archivo theme, tiger mark/favicon/hero, custom home + CSS, 4 categories × 20 sauce demo products, tailored admin icons, docs/deploy/e2e.
- `online-catalog-template/aesop/`: complete Go module (`aesop`), Cormorant/Marcellus/Inter theme, monogram favicon/editorial hero, custom home + CSS, 4 categories × 20 formulations demo products, tailored admin icons, docs/deploy/e2e.
- `hungry-tiger-static/`, `aesop-static/`: generated static exports (git-ignored alongside `catalog-template-static/`).
