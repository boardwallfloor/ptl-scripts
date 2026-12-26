# Multi-CTA, E-commerce Links & Social Links — Plan

**Status:** implemented and deployed 2026-12-26 (`ecdf090-multi-cta-20261226`) — see `docs/history/2026-12-26.md` for test/deploy/live verification evidence  
**Date:** 2026-12-26 (extended with companion storefront/category/favicon scope same day)  
**Scope:** `catalog-template` only. `hungry-tiger` and `aesop` remain untouched unless explicitly requested.

---

## 1. Goal

Turn the currently single-marketplace / single-social-link model into a reusable link system that works **throughout the storefront**:

- Multiple e-commerce destinations per product (Shopee today; Tokopedia, TikTok Shop, Lazada, Blibli, Bukalapak, custom links).
- Multiple site-level e-commerce/store links (home dark band, footer, drawer, static export).
- Multiple configurable site CTA buttons for existing and future placements (hero, dark band, footer, drawer).
- Multiple social-media links (Instagram/TikTok today; Facebook, YouTube, X, WhatsApp, email, website, custom) shown in footer, mobile drawer and social icon row.
- Full compatibility with existing `shopee_url`, `marketplace_name`, `marketplace_url`, `instagram_url`, `tiktok_url`, `/go/shopee/{slug}`, `/go/wa/{slug}`, analytics data, CSV/XLSX import/export and static export.

**Companion scope added in the same plan (section 3.5):**
- Category admin **view and edit** working cleanly on mobile; uploaded image/SVG category icons become full-bleed cover images with the default tile background/accent removed.
- Toggleable **homepage image slider underneath Tentang Kami** (moved from below hero per user request 2026-12-26).
- **Hero WhatsApp CTA destination** configurable to any safe URL.
- Dedicated **customizable favicon** upload/setting.

## 2. Current state (evidence from this repo)

| Area | Current limitation | Evidence |
| :--- | :--- | :--- |
| Product link | One `products.shopee_url`; product form has only `shopee_url` | `internal/store/products.go`, `internal/store/import.go`, `templates/admin/product_form.html` |
| Global store link | One `marketplace_name` + `marketplace_url` | `internal/store/store.go`, `internal/admin/settings.go` |
| Social links | Only `instagram_url`, `tiktok_url`; hardcoded footer/drawer rendering | `store.go`, `templates/partials/public.html` |
| Public CTA | Home hero fixed `/produk` + WA; dark band WA + one marketplace; product cards/sticky/PDP one Shopee CTA | `templates/home.html`, `templates/partials/public.html`, `templates/product.html` |
| Category icon/tile | Uploaded image/SVG is rendered like a small icon (58×58, `object-fit: contain`) inside a gray 16:10 `.cat-tile__art` with a colored circle pseudo-element; default backgrounds must be removed and image must cover the area | `statics/css/site.css` (`.cat-tile__art`, `::before`, theme overrides), `templates/home.html`, `internal/render/icons.go`/category helpers |
| Category admin mobile | Row view/edit switches at ≤900px and toggles `cat-row__main`/`cat-row__edit`, but the icon picker and action layouts need explicit mobile verification/fixes | `templates/admin/categories.html`, `statics/css/admin.css`, `statics/js/admin.js`, `internal/admin/categories.go` |
| Home media/homepage | No image slider section (slider is placed directly underneath Tentang Kami when enabled); hero is a single static/video media block | `templates/home.html`, `internal/catalog/catalog.go`, `statics/js/site.js` |
| Hero WA / favicon | Hero WA CTA always links to generated `.Site.WAURL`; the 128×128 `brand_icon_url` upload doubles as favicon via `/favicon.ico` redirect and `<link rel="icon">` | `templates/home.html`, `internal/render/vm.go`, `internal/media/media.go`, `internal/app/app.go`, `templates/partials/public.html`, `admin/layout.html`, `admin/login.html` |
| Tracking | `/go/shopee/{slug}` logs `shopee_click`; `/go/wa/{slug}` logs `wa_click`; `click_events` CHECK only allows `view`,`wa_click`,`shopee_click`; `click_daily` PK has no provider/link dimension | `internal/track/track.go`, `internal/store/events.go`, `migrations/0001_init.sql` |
| Analytics | Totals/table/source breakdown/CSV have fixed `wa_clicks` and `shopee_clicks` columns | `internal/admin/analytics.go`, `internal/store/events.go` |
| Static export | Rewrites `/go/wa` and `/go/shopee` only; search index emits only `shopee_url`; client JS updates fixed Shopee buttons | `internal/exporter/exporter.go`, `statics/js/site.js` |
| Import/export | Flat export/import columns with one `shopee_url` column | `internal/admin/io.go`, `internal/store/import.go` |
| Settings/RBAC | 5 settings tabs (`toko`, `tampilan`, `hero`, `konten`, `seo`); each tab maps to a settings permission (`settings.toko.edit`, etc.) | `internal/admin/settings.go`, `internal/admin/settings_permissions.go`, `internal/permissions/permissions.go`, `migrations/0005_admin_permissions.sql` |
| Cache/audit | Content audits trigger in-process + Cloudflare cache purge; admin activity logs use async batch writer | `internal/cachepurge`, `internal/activitylog`, `docs/LESSONS.md` |

Non-negotiable existing conventions to preserve: strict CSP (`style-src 'self'`, `script-src 'self'`, no third-party fetches), Indonesian public/UI copy, pure Go build with `-tags nodynamic`, migration-backed schema, no secrets in git, no N+1 product loads, static export self-contained, legacy URLs/import formats remain valid.

---

## 3. Recommended product model

### 3.1 Site-level channel registry (`marketplace_channels`)

Store an ordered JSON list in settings (same pattern as `home_benefits`/`theme_custom_fonts`), with legacy fallback from `marketplace_name` + `marketplace_url`:

```json
[
  {"id":"shopee","name":"Shopee","store_url":"https://shopee.co.id/tokocontoh","icon":"bag","enabled":true,"sort_order":10},
  {"id":"tokopedia","name":"Tokopedia","store_url":"https://www.tokopedia.com/tokocontoh","icon":"store","enabled":true,"sort_order":20},
  {"id":"custom-1","name":"Toko Resmi","store_url":"https://contoh.id","icon":"external","enabled":true,"sort_order":30}
]
```

- Suggested preset IDs: `shopee`, `tokopedia`, `tiktokshop`, `lazada`, `blibli`, `bukalapak`; custom IDs must match `^[a-z0-9][a-z0-9_-]{0,31}$`.
- Fields: unique `id`, `name` ≤40 chars, `store_url` validated http(s), built-in `icon` key from a self-hosted whitelist, `enabled`, `sort_order`.
- First enabled channel by `sort_order` is the **primary channel** (used for compact cards/sticky/copy fallback). Optional later: explicit `primary` flag.
- No third-party logo/font/image fetches. Icons are embedded SVG paths added to `internal/render/icons.go` (generic `bag`, `store`, `cart`, `shop`, `external` first; provider marks only if self-hosted). No user SVG/icon upload in MVP.

Legacy compatibility:
- On read, if `marketplace_channels` is empty/missing, synthesize a `shopee` entry from `marketplace_name`/`marketplace_url`.
- On save, mirror the primary channel name/URL back to `marketplace_name`/`marketplace_url` for existing templates/exports/importers/seed tests. Existing product copy that references `MarketplaceName` remains valid.

### 3.2 Per-product e-commerce links (`product_links` table)

Do **not** stuff multiple product URLs into one JSON column: links must support deletion, ordering, analytics lookup by ID, and batch loading without loading unrelated products.

```sql
-- migration 0006_product_links.sql
CREATE TABLE product_links (
  id          INTEGER PRIMARY KEY,
  product_id  INTEGER NOT NULL REFERENCES products(id) ON DELETE CASCADE,
  channel_id  TEXT NOT NULL,               -- matches marketplace_channels[].id, or 'custom'
  label       TEXT NOT NULL DEFAULT '',    -- optional CTA label override
  url         TEXT NOT NULL,
  sort_order  INTEGER NOT NULL DEFAULT 0,
  is_active   INTEGER NOT NULL DEFAULT 1 CHECK (is_active IN (0,1)),
  created_at  TEXT NOT NULL DEFAULT (datetime('now')),
  updated_at  TEXT NOT NULL DEFAULT (datetime('now'))
);
CREATE INDEX idx_product_links_product ON product_links(product_id, sort_order, id);
CREATE INDEX idx_product_links_channel ON product_links(channel_id);

-- backfill existing single Shopee links
INSERT INTO product_links(product_id, channel_id, url, sort_order, is_active)
SELECT id, 'shopee', trim(shopee_url), 0, 1
FROM products
WHERE trim(shopee_url) <> '';
```

Rules:
- Max **8 active/hidden link rows per product**; one per preset channel ID; `custom` may repeat (multiple custom CTA destinations allowed) if labels differ; validate URLs http(s), max 1000 chars, no whitespace/control chars.
- `label` optional; fallback is channel `name` (e.g. `Beli di Tokopedia`). Label max 40 chars.
- `products.shopee_url` stays as a compatibility column for one release: always sync the `shopee` row to it (create/update/delete duplicate/import); readers use `product_links` when present, otherwise fall back to legacy `shopee_url`. Removing the Shopee row clears `shopee_url`.
- Load links via a batched `loadProductLinks(ids)` helper (chunk IDs at 400, same pattern as existing relation batch loaders) on `ProductByID`, `ListProducts`, `AllProductsForExport`, and related queries. Never query links per product.
- Deleting a product/import failure cascades/cleans rows; track click history keeps `product_id`/`link_id` snapshots without FK cascade so analytics survive link/product deletion.
- Per-variant marketplace URLs are **out of MVP**; document as Phase 4 only if needed (current Shopee destination is product-level).

### 3.3 Site-wide CTA buttons (`site_ctas`)

Ordered JSON list for additional/global CTAs, preserving existing hero fields first:

```json
[
  {"id":"cta-1","label":"Chat WhatsApp","url":"https://wa.me/...","icon":"whatsapp","style":"outline-light","placements":["hero","dark_band"],"enabled":true,"sort_order":10},
  {"id":"cta-2","label":"Lihat Semua Produk","url":"/produk","icon":"arrow-right","style":"primary","placements":["hero"],"enabled":true,"sort_order":20}
]
```

- Supported placements in first implementation: `hero`, `dark_band`, `footer`, `drawer`.
- URL validation: external `http`/`https` **or** same-origin path starting with `/` (reject `//`, `javascript:`, `data:`, control chars); max 1000 chars.
- `style` whitelist mapped to existing CSS classes (`primary`, `dark`, `outline`, `outline-light`, `ghost`); `icon` whitelist; max 12 entries; label ≤40 chars.
- Existing hard-coded hero buttons (`hero_primary_label` → `/produk`, `hero_wa_label` → WA URL) remain as legacy defaults; `site_ctas` are additive extras so existing sites/tests do not change until admins add entries.

### 3.4 Social links (`social_links`)

Ordered JSON list with built-in presets and custom entries:

```json
[
  {"id":"instagram","label":"Instagram","url":"https://instagram.com/tokocontoh","icon":"instagram","enabled":true,"placements":["footer_links","social_icons","drawer"],"sort_order":10},
  {"id":"tiktok","label":"TikTok","url":"https://tiktok.com/@tokocontoh","icon":"tiktok","enabled":true,"placements":["footer_links","social_icons","drawer"],"sort_order":20},
  {"id":"whatsapp","label":"WhatsApp","url":"https://wa.me/6281234567890","icon":"whatsapp","enabled":true,"placements":["footer_links","social_icons","drawer"],"sort_order":30}
]
```

- Preset channels/icons: Instagram, TikTok, Facebook, YouTube, X/Twitter, WhatsApp, Email, Website, Custom. Add helper icons to `render/icons.go` (Facebook/YouTube/X/mail/globe/etc., or generic `link`/`external` if brand path is not desired).
- URL rules: http(s) for social/web; `mailto:` only for an Email entry; max 500 chars; no user-supplied image/SVG.
- Placements: `footer_links` (Ikuti Kami column), `social_icons` (footer icon bar), `drawer` (mobile drawer). Optional later: `header`.
- Legacy compatibility: if `social_links` missing/empty, synthesize Instagram and TikTok entries from `instagram_url`/`tiktok_url`; on save mirror the Instagram/TikTok URLs back to those keys for seed/legacy tests.
- Footer behavior with multiple channels:
  - **Bantuan/Shop** column renders every enabled marketplace channel with a store URL (`Toko {name}`), preserving the old Shopee entry when only one exists.
  - **Ikuti Kami** column renders enabled `footer_links` social entries; icon bar renders enabled `social_icons` + WhatsApp + enabled marketplace icons.
  - Drawer `Bantuan`/social section renders enabled `drawer` entries.
  - Home dark band renders WA + all enabled marketplace `store_url` links (or `site_ctas` dark_band entries; cap/wrap responsively).
  - JSON-LD `sameAs` can include absolute http(s) social URLs (optional Phase 2; no fake schema fields).

### 3.5 Companion storefront & category changes (requested 2026-12-26)

These four tracks are included in the same implementation program. They are independent of `product_links` (no product-link migration needed) and should ship as **Phase 1A** so they can be reviewed/deployed separately from the multi-link analytics work.

#### A. Category view/edit mobile + uploaded-image category tiles

**Observed issue (screenshot 2026-12-26, tile “Sparepart”):** an uploaded category photo is rendered as a tiny ~58×58 `object-fit: contain` thumbnail inside a 16:10 `.cat-tile__art` gray rounded box, on top of a large colored circle (`.cat-tile__art::before` using theme primary, plus theme override gray background). It reads as an icon-in-a-badge rather than a category photo. Admin `.cat-row` already switches from a 2-column grid to 1 column at ≤900px, but the row **view** and **edit** states, icon picker and actions need dedicated mobile QA/fixes.

Public tile requirements:
- Detect uploaded media icons separately from built-in/unicode icons: add `CategoryVM.IconKind` (`unicode` | `svg` | `raster`) derived from existing category icon value (`svg:` prefix / `/media/...` path) and expose `HasMediaIcon` to templates. No DB migration needed.
- For uploaded image/SVG categories, render the tile in **media mode** (e.g. `cat-tile cat-tile--media`, `data-icon-kind="raster|svg"`):
  - Remove the default art background (theme `--site-surface`, `#f2f3f5` fallback) and hide `.cat-tile__art::before` colored circle/accent and any inner padding/badge/ring.
  - Image fills the whole art area edge-to-edge: `position:absolute; inset:0; width:100%; height:100%; object-fit:cover; border-radius` clipped by the art container; keep the existing 16:10 aspect ratio on desktop and ≤640px mobile so the image covers the area with no letterboxing and no layout shift.
  - Preserve existing tile border/hover/focus and text/count/link below the art; do not overlay text on the photo unless a scrim is designed later (text remains below for readability). For SVG uploads use the same full-bleed cover treatment (or explicit per-category media mode) rather than the icon treatment.
  - Update **all** `.cat-tile__art` override blocks at the bottom of `site.css` (there is a base block plus theme-palette override block) so `background`/`::before`/`.icon` rules cannot reintroduce the badge behind media mode. Unicode/built-in categories keep the current look unchanged.
  - Admin list view preview and icon picker preview must show the uploaded image cleanly without the default gray/circle look; compact nav dropdown/drawer/rail contexts use media mode (`data-media-icon="1"`) with a transparent icon box (no dark badge circle) and an image filling the 36×36 icon area (`object-fit: cover`; dropdown item `nav-dd__item[data-media-icon="1"] .nav-dd__icon`), while built-in/unicode icons keep the legacy dark badge.
- Category admin mobile **view state** (`/admin/kategori`):
  - At 360–414px (and intermediate ≤900px), show row name/slug/count/icon/blurb readable, actions (Ubah, delete guard) visible and not clipped, reorder up/down controls at least 40–44px touch targets in one horizontal row, no horizontal overflow, blurb wraps/ellipsizes intentionally, disabled delete has clear state.
- Category admin mobile **edit state** (`Ubah` toggled):
  - In-place replacement remains (`cat-row__main` hidden, `cat-row__edit` visible; `aria-expanded` synced; `Tutup` restores show row); edit form fields stack single-column with 38–44px inputs; icon picker mode toggles/inputs/file button/SVG paste/details fit at 360px without overflow; file chosen label truncates; Simpan/Tutup actions wrap and stay reachable (not hidden behind sticky nav/off screen); focus moves sensibly and Escape/Tutup behavior documented.
  - Same mobile polish for the “Tambah Kategori Baru” form below.
- Validation/tests: admin tests for icon kind classification/preview; Go render tests for tile media class; Playwright desktop + mobile (390×844) E2E covering category view, edit/save/cancel, reorder, raster/SVG upload preview, delete guard, no horizontal overflow, touch target checks, CSP/console errors. Static export copies uploaded category icons and renders media mode classes.

#### B. Toggleable homepage image slider underneath Tentang Kami

- **Placement (updated 2026-12-26 per user request):** directly underneath the Tentang Kami section (`#tentang`) and before the benefits section (`#kenapa`); if Tentang Kami is hidden it renders at that position (after hero/products/dark band). New `<section class="section section--slider home-slider" id="galeri" aria-labelledby="galeri-title">` (exact copy editable/Indonesian).
- **Settings:**
  - `home_show_slider` toggle, default `"0"` (off) so existing homepage/layout does not change until enabled.
  - `home_slider` managed JSON array, max **10 slides**, each:
    ```json
    {"id":"slide-1","image_url":"/media/slider/<16hex>.webp","alt_text":"Produk unggulan","title":"Promo minggu ini","description":"Diskon spesial hingga 30%","link_url":"/produk?sort=price-asc","sort_order":10}
    ```
    Required `image_url`; optional `alt_text` ≤160 chars, `title` ≤120 chars, `description` ≤500 chars (newlines collapsed; legacy `caption` ≤200 chars is migrated into `description` when `description` is empty and dropped on re-encode), `link_url` validated with the shared safe-URL policy (external http(s) or root-relative `/…`, reject `//`, `javascript:`, `data:`); order via sort_order/up-down. Empty `home_slider` + toggle off => section not rendered. Title/description overlay on top of each image at bottom-left (`home-slider__text` absolute over the image with a dark gradient scrim, not below the image).
  - Settings key defaults/merge in `store.go`; managed JSON preserved when field absent (like `theme_custom_fonts`); add to `SettingKeys` for audit.
- **Media uploads:**
  - New `media.SaveHomeSliderImage(r)` validates JPEG/PNG/WebP ≤5 MB (existing decode/EXIF-strip/limits), center-crops to **1600×700 WebP** (16:7; q82) stored as `/media/slider/<16hex>.webp`.
  - Add `slider/<16hex>.webp` allowlist regex in `media.Resolve`, `DeleteSliderURL`/cleanup handling, and exporter copy loop (referenced slide URLs copied into exported `media/slider/…`, missing media warnings/fail like brand assets). `exporter` already copies brand assets; extend the list/allowlist.
  - Remove/replace deletes old unreferenced slider files only after DB save succeeds; validation/upload failure cleans newly written temp files; reused filename uploads always get new hash.
- **Admin UI (tab `konten`, permission `settings.konten.edit`):** new panel **Bagian Beranda: Slider Gambar** (in `templates/admin/settings.html`) with toggle, repeatable rows (preview, alt text, title, description, link URL, up/down, remove), upload input `slider_file` (one or multiple uploads up to remaining max; multipart save uses `r.MultipartForm` and 32 MB request headroom already present), JS preview via `FileReader` (data URL allowed by `img-src 'self' data:`), no inline styles. Validation errors render 422 in Indonesian; audit `settings.update` includes keys; cache purge fires via existing settings audit hook.
- **Public render/behavior:**
  - Section only when `home_show_slider != "0"` and slides exist; `<figure>` per slide with `<img loading="lazy" decoding="async" width height alt>` (first slide eager/priority), optional `<figcaption class="home-slider__text">` overlaid on top of the image at bottom-left (absolute overlay with dark gradient scrim, title + description), optional wrapping `<a>` around the image with safe external `target="_blank" rel="noopener noreferrer"` or internal link.
  - CSS scroll-snap track (native touch swipe, no inline styles): fixed aspect ratio 16:7 (responsive max-height), rounded corners, `overflow: hidden` on section not page; slides full width/snap centered; prev/next buttons and dot indicators shown only when ≥2 slides; accessible Indonesian `aria-label`s, keyboard ArrowLeft/ArrowRight/Home/End, focus-visible; disabled states at ends or loop policy (recommend no loop first, hide/disable controls appropriately); `prefers-reduced-motion` uses instant scrolling; **no autoplay by default** (optional setting later).
  - `site.js`: enhance with carousel controller using `scrollTo`/`scrollBy` and `IntersectionObserver`/scroll position; no inline script, no third-party libs; initialize only when `#galeri` exists; preserves existing hero/video/lightbox behavior.
- **Static export:** emit slider HTML, CSS, JS and copy every referenced slide image; static scroll-snap carousel works without server; test no missing media and no `/media` 404 in export.

#### C. Configurable hero WhatsApp CTA destination

- Current hero WA button (`templates/home.html`) always uses `.Site.WAURL` (generated `wa.me` from settings). Add setting **`hero_wa_url`** (default `""`) in **Hero & Navigasi** tab (`settings.hero.edit`):
  - Optional override, max 1000 chars. Validation with shared safe URL policy: external `http`/`https` or root-relative `/…` (reject `//`, `javascript:`, `data:`, control chars). "Point anywhere" includes any external URL (e.g. WhatsApp group, marketplace chat/page, form) or internal path; if `mailto:`/`tel:` are needed later, add explicitly to the URL policy rather than ad-hoc parsing.
  - Blank = current behavior: generated `.Site.WAURL` (WhatsApp store link) so seed/default behavior unchanged.
  - Add `SiteVM.HeroWAURL` + `HeroWAExternal` (`BuildSite` resolves fallback and validates stored value); template uses configured URL; external links `target="_blank" rel="noopener noreferrer"`, internal links same tab; keep `hero_wa_label` and WhatsApp icon (or add optional `hero_wa_icon` later; not required now).
  - UI field in Hero & Beranda step: “URL tombol WhatsApp hero (opsional)” with help text; validation Indonesian; mapped to `settings.hero.edit` in `settings_permissions.go`; audit/cache purge automatic via settings save; static export uses resolved href; tests fallback/internal/external/invalid/E2E href.

#### D. Dedicated customizable favicon

- Current `brand_icon_url` upload (`icon_file` → `SaveBrandIcon` 128×128 PNG) serves as both brand icon and favicon via `/favicon.ico`/`/favicon.svg` redirects and `<link rel="icon">`. Separate favicon so it is clearly customizable independently:
  - New setting **`brand_favicon_url`** default `""`, managed via upload/remove controls like logo/icon/hero (never posted as text). Fallback order: `brand_favicon_url` → legacy `brand_icon_url` → built-in `/static/img/favicon.svg` (so existing uploaded icons and tests keep working).
  - New upload field `favicon_file` in Branding/Tampilan panel (permission `settings.tampilan.edit`), label “Favicon / ikon tab browser”. Accept **PNG, JPEG, WebP, or ICO** ≤2 MB: raster validates via existing image decode (size/pixel limits), center-squares/creates 64×64 PNG (`/media/brand/<16hex>-favicon.png`) plus optional 180×180 apple-touch PNG; ICO validates ICONDIR signature (`00 00 01 00`), entry count/dimensions ≤256 and size limit, stored as `/media/brand/<16hex>-favicon.ico`. SVG upload stays rejected for favicon in MVP (no active content risk; category SVG sanitizer is separate).
  - Extend `brandFileRe`/`media.Resolve` allowlist for `brand/<16hex>-favicon.{png,ico}`; add save/delete functions and cleanup only after DB save succeeds; exporter copies favicon alongside logo/icon/hero/slider; static hashed URL immutable caching.
  - Heads (`templates/partials/public.html`, `templates/admin/layout.html`, `templates/admin/login.html`): emit `<link rel="icon" href="{{.Site.FaviconURL}}" type="{{.Site.FaviconType}}">` when set, plus `<link rel="apple-touch-icon" href="{{.Site.AppleTouchIconURL}}">` when available; fallback built-in SVG. `/favicon.ico` and `/favicon.svg` routes redirect to the resolved favicon (legacy behavior redirects unchanged; verify status codes).
  - Admin preview/remove checkbox and separate “Ikon / aplikasi” vs “Favicon” labels to avoid confusion; icon upload still works; removing favicon falls back to legacy icon/builtin. Validation errors Indonesian; audit settings keys + cache purge; static export head link and file copy tested.

#### E. Permissions/tabs integration for companion scope

No new tab/permission beyond `Kanal & Tautan` plan:
- `hero_wa_url` maps to **Hero & Navigasi** (`settings.hero.edit`) in `settings_permissions.go`.
- `home_show_slider` / `home_slider` map to **Konten Beranda** (`settings.konten.edit`).
- `brand_favicon_url` maps to **Tampilan** (`settings.tampilan.edit`).
- Category icon/edit changes stay under `categories.edit`; no migration needed for settings/media keys; only `0006_product_links.sql`, `0007_click_link_dimensions.sql`, `0008_settings_links_permission.sql` planned.
- All new media/settings mutations flow through audit + cache purge hooks; strict CSP remains (no inline styles/scripts; JS external in `site.js`/`admin.js`; no third-party assets).

---

## 4. Admin UX / settings / permissions

### 4.1 New settings tab

The settings page is already split into 5 tabs and is getting busy. Add a dedicated **Kanal & Tautan** tab (name `kanal`) containing:

1. **Kanal e-commerce** repeatable list — name, store URL, icon select, enabled, sort/up-down, delete/add; live preview of generated CTA colors/icon optional.
2. **CTA Global** repeatable list — label, URL, style, icon, placement checkboxes (`hero`, `dark_band`, `footer`, `drawer`), enabled/order.
3. **Media Sosial** repeatable list — channel/preset select (auto-fills label/icon), custom label, URL, placements, enabled/order.

Reuse existing repeatable-row patterns from home benefits/steps/FAQ (`data-content-list`, `<template>`, `admin.js` handlers) or add small dedicated `data-link-list` handlers; no inline scripts/styles (CSP-safe). Keep current `instagram_url`/`tiktok_url` and `marketplace_name`/`marketplace_url` fields hidden/legacy-synced or remove from UI once new lists are active; server accepts both for backwards compatibility.

### 4.2 Product form

Replace the single `shopee_url` field with a **CTA & Link E-commerce** repeater in `admin/product_form.html` (or keep a compact Shopee field plus repeater; recommendation: repeater):

- Rows: channel select (configured channels + all supported presets `shopee/tokopedia/tiktokshop/lazada/blibli/bukalapak` + `custom`; unconfigured presets work as enabled built-ins via `domain.LookupProductChannel` while configured disabled entries stay disabled), label override (optional for presets, required for custom; input placeholder/hint dynamically shows the default channel name, e.g. `Default: Shopee`, and switches to `(wajib)` guidance for custom), URL, active checkbox, up/down/remove; add link button; max 8 rows; show fallback preview (`Beli di {channel}`).
- Preserve `shopee_url` field sync in server code for legacy forms/imports/tests; if a legacy POST only submits `shopee_url`, create/update the Shopee row automatically.
- Validate on create/update/duplicate: channel exists/enabled (disabled channel allowed to persist? reject new assignment to disabled channel or save as inactive; define: allow existing disabled-channel row to remain but hide publicly; new URL cannot use unknown ID), URL rules, count/label limits; error messages Indonesian; re-render posted values on 422.
- Audit snapshot includes `links` summary (channel/label/url/id) truncated safely, never secrets (URLs are public destinations, not secrets).
- Duplicate product copies active/inactive rows with new product ID preserving order.

### 4.3 RBAC & migrations

Add permission `settings.links.edit` (“Ubah tab Kanal & Tautan”):

- Add constant + `Definition` in `internal/permissions/permissions.go`; update registry/mapping tests.
- Add `"kanal": permissions.SettingsLinksEdit` to `internal/admin/settings_permissions.go`; settings tab permission tables/tests must include 6 tabs.
- Migration `0008_settings_links_permission.sql` (or combine with product migration? keep explicit): backfill explicit permission to admins that already have `settings.toko.edit`; superadmins already bypass:
  ```sql
  INSERT OR IGNORE INTO admin_permissions(admin_id, permission)
  SELECT admin_id, 'settings.links.edit'
  FROM admin_permissions WHERE permission = 'settings.toko.edit';
  ```
- Product link editing stays under `products.edit`; link deletion via product update permission `products.edit` (no separate delete permission initially).
- New settings keys added to `store.DefaultSettings` + `SettingKeys` so settings audit `changed_keys` captures them. `theme_custom_fonts`/home JSON patterns show how managed JSON values are preserved when fields are absent.

---

## 5. Public rendering plan (all slots)

Build view models in `render/vm.go` rather than template queries:

- `SiteVM` adds `MarketplaceChannels []ChannelVM`, `PrimaryChannel ChannelVM`, `SocialLinks []SocialVM`, `SiteCTAs map[string][]CTAButtonVM`.
- `ProductCardVM` / PDP VM add `CTAs []ProductLinkVM` (active links resolved with channel name/icon/URL; legacy fallback Shopee; target URL is `/go/l/{id}?src=...` for runtime; static export gets direct URL).
- Link URLs preserve `src` attribution and variant query (`v=`) for WA only; e-commerce links are product-level.
- Templates:
  - **Product card** (`partials/public.html`): WA CTA + primary commerce CTA (compact; if multiple, optionally show up to 2 with wrap; PDP has full set).
  - **PDP** (`product.html`): WA primary button + all active commerce links as buttons (first/primary `btn--dark`, others `btn--outline`; `Beli di {channel/label}`; external icon); mobile sticky bar: WA + primary active commerce link; if none, WA only. Keep IDs/classes for existing Shopee selector tests where possible (`cta-shopee`/`sticky-shopee` for legacy or add `data-link-id`).
  - **Home hero**: existing two legacy buttons first; append `site_ctas[hero]`. Hero WA href uses `hero_wa_url` when configured, else `.Site.WAURL` (section 3.5C).
  - **Home after Tentang Kami**: optional slider `#galeri` (section 3.5B), rendered directly after `#tentang` (and before benefits/`#kategori` when About is hidden) when enabled with slides.
  - **Category tiles**: uploaded image/SVG categories use media mode full-bleed cover and remove the default gray/circle backdrop (section 3.5A).
  - **Dark band**: existing WA primary; render enabled marketplace channel store links and `site_ctas[dark_band]`, responsive wrap.
  - **Footer**: Bantuan lists enabled marketplace channels with `store_url`; Ikuti Kami lists `social_links[footer_links]`; social icon bar `social_links[social_icons]` + WA + marketplace icons; footer legal/links unchanged.
  - **Drawer**: Bantuan/social entries from enabled `drawer` placements; marketplace store links.
  - **Document head**: dedicated favicon/Apple touch icon with legacy fallback (section 3.5D).
  - **Empty states / 404 / related**: WA CTA unchanged; related product cards follow card rules.
- Copy: replace fixed “Shopee” wording in default/brand copy with primary channel or generic “marketplace resmi kami” when >1 channel enabled; keep admin-editable existing copy fields. No hardcoded third-party URLs.
- CSS: extend `.pdp-cta` into a responsive button group; card CTA wrap; footer column list/icon sizing; social list/icon styles; focus-visible/hover and mobile sticky budget; no inline styles.

---

## 6. Click tracking, redirects and analytics

### 6.1 Routes

| Route | Behavior |
| :--- | :--- |
| `GET /go/l/{linkID}` | New canonical tracked redirect for a `product_links` row. Load link + product (published); URL re-validated http(s); record `commerce_click` with `provider=channel_id`, `link_id`; 302; `Cache-Control: no-store`. Missing/inactive → fallback `/p/{slug}` or 404 as existing conventions. |
| `GET /go/shopee/{slug}` | Keep as legacy alias: resolve active `shopee` product link/legacy `shopee_url`; same tracking as above (`commerce_click` provider `shopee` or legacy-compatible mapping). |
| `GET /go/wa/{slug}` | Unchanged (`wa_click`, variant support). |
| `/api/e` | Unchanged view beacon. |

- Add `/go/l/` rate limiter bucket using existing `a.limited(...)` helper; redirects bypass Cloudflare cache (`/go/*` already bypass).
- Destination is always read from DB/settings, never query input; no open-redirect parameter.
- If link provider is disabled/removed, redirect fallback to product page; product-level link URL changes require cache purge via audit hook.

### 6.2 Event schema migration (`0007_click_link_dimensions.sql`)

Current `click_events` CHECK and `click_daily` PK cannot represent providers/links; rebuild both tables in one transaction:

- `click_events` columns: existing + `provider TEXT NOT NULL DEFAULT ''`, `link_id INTEGER` (nullable snapshot; no FK/cascade so history survives deletion); CHECK event_type `IN ('view','wa_click','commerce_click')`.
  - Copy old `shopee_click` rows as `commerce_click` with `provider='shopee'`, `link_id=NULL`; `wa_click`/`view` keep provider `''`.
  - Recreate indexes: `(product_id, event_type, created_at)`, `(created_at)`, `(provider, created_at)`.
- `click_daily` new PK `(day, product_id, event_type, source, provider)`; copy old rows mapping `shopee_click` → `commerce_click` + provider `shopee`; `wa_click`/`view` provider `''`.
- Store event constants: `EventView`, `EventWAClick`, `EventCommerceClick`; event struct gains `Provider`, `LinkID`; batch insert/upsert uses new PK.
- Migration must run with backup/restore drill (`litestream` pre-deploy backup/verify) and be covered by a migration test against a pre-0007 DB fixture.

### 6.3 Analytics UI / CSV

- Totals: Views, WA clicks, **Commerce clicks** (sum `commerce_click`), CTR; keep WA separate. For compatibility, a derived `shopee_clicks` value remains available for Shopee provider.
- Per-product table/source breakdown: show WA + Commerce + Total; optionally expandable provider breakdown; add channel summary table (provider/provider label, clicks, share) ordered by clicks.
- Trend chart: Views/WA/Commerce series (relabel existing Shopee series carefully; update Chart.js JS/test expectations).
- CSV: preserve existing columns `product_id,nama_produk,slug,views,wa_clicks,shopee_clicks,total_clicks,ctr` for one release (`shopee_clicks` = provider shopee commerce clicks; `total_clicks` = WA + commerce), append `commerce_clicks` (+ optional `provider_breakdown` or separate channel CSV endpoint). Document the compatibility mapping.
- Source breakdown query groups by `source` and `event_type`/`provider`; `view` events remain excluded from click totals as today.

---

## 7. Import / export

- Keep existing columns and `shopee_url` behavior unchanged for round-trip compatibility.
- Extend flat export/import columns with preset channels and custom links, e.g.:
  - `shopee_url`, `tokopedia_url`, `tiktokshop_url`, `lazada_url`, `blibli_url`, `bukalapak_url`
  - `link_custom_1_label`, `link_custom_1_url`, `link_custom_2_label`, `link_custom_2_url`
  - Rule: missing column = unchanged; blank cell = clear that link (consistent with `shopee_url` today); non-empty URL = add/update validation; unknown provider/channel IDs = error per row unless column uses `link_custom_N_label` with non-empty label; max 8 links/product; existing import validation/error reporting/batch semantics apply.
- `ExportRecords` emits one row per product with all link columns; variant rows carry blank link cells.
- New-product import validation accepts links with same URL rules; failed row rolls back its links; photo/import batch tests extended for links.
- Header aliases accept friendly Indonesian/English headers (`tokopedia_url`, `link tokopedia`, etc. minimal stable set).
- Static export warnings: “N published products have no e-commerce links” (replacing Shopee-only warning); search index emits `links` (id/channel/label/url) and legacy `shopee_url` for compatibility.

---

## 8. Static export & client JS

- `exporter.Export`:
  - For runtime pages `/go/l/{id}`, `/go/shopee/{slug}`, `/go/wa/{slug}` are rewritten to direct outbound URLs (existing WA/Shopee rewrite generalized to every link; validate http(s) before writing).
  - Search index includes `links` array (or `shopee_url` alias + new fields); `site.js` renders/updates all card/PDP CTA hrefs from link data instead of fixed `cta-shopee`.
  - Ensure no `/go/` links remain in exported HTML/search index; outbound `target="_blank" rel="noopener noreferrer"`.
  - Static mode has no redirect routes; only active enabled links are emitted; if link URL empty/invalid skip with warning/error consistent with existing `FailOnMissingMedia`/warnings policy.
- Companion export coverage: copy referenced slider images (`media/slider/...`) and slider HTML/CSS/JS, dedicated favicon + Apple touch icon files/references (or legacy fallback), custom hero WA href, category media tile classes/icons, and `/favicon.ico`/head links; no missing media warnings/404s.
- Exporter contract tests add: multiple providers produce direct links, legacy Shopee still works, no `/go/l`/`/go/shopee` in output, social links in footer/drawer, search index shape, static variant JS still updates WA CTA.

---

## 9. Security, audit, cache, monitoring

- **URL policy:** central `domain.ValidExternalURL` (http/https, host required, max 500/1000, reject userinfo/control chars) and `ValidCTAURL` (external or root-relative `/...` not `//`); keep `ValidShopeeURL` as wrapper; social email uses strict `mailto:` + address validation. Never render raw user input into `href` without escaping; templates auto-escape; enforce `target=_blank` + `rel=noopener noreferrer`.
- **CSP:** no new inline style/script; icon paths embedded SVG; no external provider logos/fonts; CSS additions in `statics/css/site.css` / `admin.css`.
- **Audit:** product create/update/duplicate/delete snapshots include links; settings update includes new keys; import.apply summarizes link changes; legacy `shopee_url` writes remain visible; never log destination tokens/secrets (storefront URLs are public).
- **Cache purge:** all settings/product link mutations flow through existing audit mutation hooks so `CachePurger` purges public HTML (home/category/product URLs); `/go/*` is no-store/bypassed; add tests that link changes trigger purge while read-only validation does not. Static export unaffected.
- **RBAC:** `settings.links.edit` for new settings tab; product link edits require `products.edit`; import requires existing import permissions; no new permission for public links.
- **Performance:** batch link loaders (no N+1), bounded rows (max 8 product / 12 site links), index coverage; no new synchronous per-request DB writes beyond existing tracker queue; run VPS/bench validation per AGENTS (never local benchmarks as deploy evidence).
- **Privacy:** analytics link click events keep existing no-cookie/tracking behavior (hashed visitor only for view beacon; click events source only); no URL query leakage into logs beyond existing source normalization; link_id/provider are internal IDs.
- **Companion media hardening:** slider/favicon uploads reuse `media` decode limits + EXIF stripping/centre crop; reject invalid/huge/polyglot files, validate ICO directory bounds, cap slides ≤10 and favicon ≤2 MB; stored filenames are random hashes under allowlisted `/media/slider/` or `/media/brand/`; delete replaced/removed files only after DB save and never accept arbitrary path/URL text for managed upload fields; slider link URLs use safe URL policy; no inline carousel styles/scripts (CSP); category raster/SVG filename handling unchanged and sanitized.

---

## 10. Migration & delivery phases

### Phase 0 — Decisions (before coding)
- Confirm provider presets and icons; choose whether custom product channels require admin channel registry entry or use reserved `custom` with label.
- Confirm card/sticky policy (recommended: cards show WA + primary commerce; PDP shows all active links; sticky shows WA + primary).
- Confirm whether site CTAs are additive alongside legacy hero fields (recommended yes for compatibility).
- Confirm social placement defaults (footer links + icon row + drawer).
- Confirm companion defaults (section 3.5): category image tile full-bleed cover in 16:10 art area + mobile edit breakpoints; slider off by default, 1600×700 WebP, max 10 slides, CSS scroll-snap, no autoplay, Konten Beranda tab; hero WA URL allows http(s) or root-relative with blank = store WA; favicon separate from brand icon with PNG/JPG/WebP/ICO accepted and legacy icon fallback.

### Phase 1A — Companion category/storefront/favicon changes (independent, no link schema changes)
- Category: media-mode `IconKind`/tile classes + remove gray background/colored circle/pseudo-element + full-bleed cover CSS across base/theme override blocks; admin view/edit mobile layout fixes, preview cleanup, JS/aria/focus checks; Playwright mobile+desktop E2E for view/edit/cancel/save/reorder/upload/delete-guard/no-overflow.
- Homepage slider: `home_show_slider`/`home_slider` settings + media `SaveHomeSliderImage`/allowlist/cleanup/exporter copy + Konten Beranda repeatable upload UI + `#galeri` markup/CSS/scroll-snap JS + static export support; tests for toggle off/on, uploads, captions/links, swipe/keyboard/dots, reduced motion, missing-media/export.
- Hero WA URL: `hero_wa_url` setting + safe URL validation/fallback + `SiteVM.HeroWAURL/HeroWAExternal` + template hover/href behavior + Hero tab UI/field mapping/tests/static export.
- Favicon: `brand_favicon_url`/`favicon_file` upload/serve/delete/allowlist, PNG/JPG/WebP/ICO validation, `/favicon.ico`/`.svg` route priority, heads public/admin/login, admin preview/remove, legacy fallback, cache/audit/cache-purge/static export tests.
- These can ship before product links/analytics; deploy + live smoke + history/AGENTS version record after verification.

### Phase 1 — Settings registries + social/channel UI (additive, low risk)
- Add settings keys `marketplace_channels`, `social_links`, `site_ctas`; defaults/fallback from legacy keys; validation + settings audit.
- Add `kanal` tab + `settings.links.edit` permission/migration + repeatable list UI/JS/CSS; add icons; fallback legacy rendering.
- Update footer/drawer/home dark band/hero site-level CTAs and social lists using registries; keep product CTA still legacy Shopee.
- Tests: store/settings validation/fallback/mirroring, permissions mapping/migration, render/E2E settings tab and footer/social/home CTAs, static export. No product schema change yet.

### Phase 2 — Product links end-to-end
- Migration `0006_product_links.sql` + backfill `shopee_url`.
- Store batch loader/mutations, admin product form repeater + validation/audit/duplicate, import/export columns, templates/cards/PDP/sticky, copy fallback, exporter direct links/search index/client JS.
- Tests: migration/backfill, CRUD, batch loading/no N+1, legacy fallback/mirroring, import/export round-trip old/new, render/E2E multiple providers on PDP/cards/sticky/footer, static export contracts, CSP/console errors.

### Phase 3 — Tracking/analytics migration
- Migration `0007_click_link_dimensions.sql` (click_events/click_daily rebuild + legacy shopee mapping), `/go/l/{id}` + legacy `/go/shopee`, tracker/event batch, analytics totals/provider breakdown/CSV/chart/UI, rate limit/no-cache tests.
- Migration `0008_settings_links_permission.sql` if not folded in Phase 1 migration numbering (keep migration order explicit; never edit applied migration files).
- Tests: event/store batching + provider/daily rollups, redirect route/active/fallback/rate-limit, legacy `/go/shopee`, analytics queries/CSV/UI, migration fixture old click rows, static export absence of `/go/l`.

### Phase 4 — Optional follow-ups
- Per-variant marketplace links, multiple CTA A/B ordering, provider health checks, QR deep links per channel, custom icon/logo uploads (separate security review), header social placement.

**Deployment/rollback per phase:** build/test/E2E → backup DB via Litestream restore check before migration → merge main and deploy with version stamp per AGENTS → live smoke with real existing category/product and cleanup → record live version in `AGENTS.md` + `docs/history/YYYY-MM-DD.md` + lessons. Never edit applied migrations; rollback restores pre-migration DB + previous binary. Cache purge enabled must be verified after link/settings changes.

---

## 11. Test / acceptance checklist

- [ ] Legacy defaults render current Shopee/WA/Instagram/TikTok behavior with no admin edits (golden HTML/E2E checks).
- [ ] Admin can define ≥3 marketplace channels and ≥3 social links; validation rejects bad IDs/URLs/labels/counts with Indonesian messages; settings audit records changes; RBAC permission gates tab; superadmin bypasses.
- [ ] A product can have Shopee + Tokopedia + TikTok Shop + custom links; PDP/cards/sticky/mobile/static export show correct labels/icons/hrefs and hide inactive/disabled rows.
- [ ] New product form/import/export round-trips all link columns; old CSV/XLSX with only `shopee_url` still imports and round-trips; unknown/bad URLs mark row error without partial writes.
- [ ] `/go/l/{id}` records `commerce_click` with provider/link_id and redirects to the stored URL; `/go/shopee/{slug}` remains valid; missing/inactive link falls back safely; rate limiting works; no open redirect.
- [ ] Analytics totals/product/source/provider tables and CSV include WA + commerce by provider and preserve legacy CSV columns; old `shopee_click` history is visible as Shopee commerce clicks; view events excluded from clicks.
- [ ] Static export contains direct outbound links only, no `/go/` references, search-index links work, variant switching still updates WA and all CTA hrefs.
- [ ] CSP remains strict (no inline styles/scripts/third-party requests); all templates escape URLs/labels; external anchors have `noopener noreferrer`.
- [ ] Cache purge fires on settings/product link mutations; activity/audit logs do not contain secrets; no N+1 regression in product listing/card rendering.
- [ ] Category admin view + edit work at 360–414px and desktop: edit-in-place, save/cancel, reorder, upload/remove/paste SVG, delete guard, touch targets/aria/focus, no horizontal overflow or clipped actions; screenshots/DOM assertions pass.
- [ ] Uploaded category raster/SVG tiles show the image covering the full art area edge-to-edge (`object-fit: cover`), with default gray background and colored circle/pseudo-element removed in view and preview modes; built-in/unicode categories unchanged; mobile matches desktop and static export carries overrides.
- [ ] Home slider toggle defaults off; when enabled with slides it renders directly underneath Tentang Kami and before benefits, supports touch swipe/buttons/dots/keyboard/reduced motion with no autoplay/CLS/no horizontal page overflow; uploaded images are re-encoded/validated, old/removed files cleaned after save, and static export copies/renders slides.
- [ ] Hero WhatsApp CTA points to configured `hero_wa_url` (external http/https or root-relative) with correct target/rel; blank falls back to generated store WhatsApp URL; invalid/unsafe URLs return 422 Indonesian message; audit/cache/export/E2E cover both cases.
- [ ] Favicon is independently uploadable/removable (PNG/JPG/WebP/ICO validation), takes precedence over legacy `brand_icon_url` and built-in SVG, propagates to public/admin/login `<link rel=icon>` + Apple touch icon + `/favicon.ico`/`.svg` redirects and static export; legacy defaults still pass old tests.
- [ ] Migrations tested against pre-migration fixtures and on VPS; restore/backup integrity verified; Go tests + full E2E + live smoke pass; docs/RUNBOOK/history updated.

---

## 12. Recommended decisions & open items

1. **Storage:** JSON settings for channel/social/CTA registries; normalized `product_links` table for per-product links; keep legacy keys/columns mirrored for one release.
2. **Primary CTA order:** WhatsApp stays primary; commerce links ordered by channel sort then product link sort; primary commerce = first active enabled link.
3. **Social icons:** use embedded built-in SVG icons only for MVP; custom external image upload is deferred (needs image validation/export/storage rules).
4. **Icons for marketplaces:** generic self-hosted icons first; provider marks can be added as embedded paths without third-party requests.
5. **Analytics event contract:** canonical `commerce_click` + `provider` + `link_id`; migrate old `shopee_click` to `commerce_click/provider=shopee`; preserve legacy CSV columns as aliases for one release.
6. **Open decisions for user:** exact list of marketplace providers to offer as defaults, whether variants need per-variant marketplace links, whether custom social icons/logos are required, and whether social links should also appear in the header utility bar (default plan: footer/drawer only).
7. **Category image rendering:** full-bleed cover inside the existing 16:10 tile art area (not the tiny contained icon), default background/circle removed for media mode; compact nav/drawer thumbnails stay contained; category admin works in both view/edit at ≤900px/360–414px.
8. **Slider defaults:** off by default; single slide per view; native CSS scroll-snap + JS controls/dots/swipe; no autoplay; 1600×700 WebP; max 10 slides with optional alt/title/description/link overlaid on each image (title/description bottom-left over image); legacy `caption` migrates to `description`; placed directly underneath **Tentang Kami** (per user request); put panel in **Konten Beranda** (`settings.konten.edit`).
9. **Hero WA URL:** allow external http(s) and root-relative paths; blank falls back to store WhatsApp; reject unsafe schemes; add mailto/tel later only if explicitly requested.
10. **Favicon:** separate `brand_favicon_url` with priority favicon → legacy `brand_icon_url` → built-in SVG; accept PNG/JPG/WebP/ICO; reject SVG for favicon; 64×64 PNG + optional 180×180 Apple touch, preserve ICO; panel in **Tampilan** (`settings.tampilan.edit`).
