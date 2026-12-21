# Product Requirements Document (PRD): Online Product Catalog (Phase 1)

**Document status:** Draft (awaiting final client requirements & brand assets)  
**Target market:** Indonesian mobile-first shoppers (redirecting to Shopee / Marketplace or WhatsApp)  
**Primary stack:** Single-binary Go monolith + server-rendered HTML/HTMX + SQLite (WAL) + Caddy + Cloudflare Free  
**Target infrastructure baseline:** 1 vCPU / 512 MB RAM / 10 GB SSD VPS (`Rp50,000/mo`) + `.id` domain (`Rp219,000/yr`) = **`Rp819,000/year`** (`Rp68,250/mo` amortized), excl. PPN  

---

## 1. Purpose & Goals

Launch an **ultra-low-risk, fast, SEO-friendly branded catalog** on the client's own `.id` domain without committing upfront to payment gateway fees, shipping/COD API subscriptions, or complex order fulfillment systems.

### Primary Goals
- Give the business a **fast, mobile-first product catalog** they fully own.
- Route buyers effortlessly to existing trusted checkout channels (**Shopee / Marketplace** links or **pre-filled WhatsApp chats**) so the client retains subsidized shipping (e.g., SPX Hemat) and existing COD workflows.
- Provide a **simple `/admin` panel** so non-technical staff can update photos, prices, stock status, and links without touching code.
- Collect **lightweight click data** (views, WhatsApp clicks, Shopee clicks) to decide objectively if/when **Phase 2 (full checkout with Midtrans + Biteship)** makes financial sense.

### Explicitly Out of Scope (Phase 1)
- Shopping cart and in-site checkout
- Customer accounts, login, or buyer profiles
- Online payment gateway integration (Midtrans)
- Shipping/COD API integration (Biteship), automated AWB generation, or pickup scheduling
- Order status state machine, invoicing, or RTS (return-to-sender) reconciliation
- Paid WhatsApp Business API (uses free `wa.me` pre-filled deep links)

---

## 2. Target Users

1. **Mobile Shoppers (Public):** Discover products via Google, WhatsApp shares, social media, or QR code packing inserts inside marketplace parcels. Expect fast loads on uneven mobile connections and zero-friction links to buy or ask questions.
2. **Store Admin (Client):** Non-technical owner or staff member updating product photos (often straight from a phone), adjusting prices/stock, exporting/importing spreadsheets, and checking which products get clicks.

---

## 3. Functional Requirements

### 3.1 Public Catalog & Browsing
- **Home / Landing page:** Brand header, optional hero banner/promo text, featured categories, featured/latest products grid, footer with contact links & social profiles.
- **Category filtering & search:** Filter by category, toggle "In Stock only", basic keyword search by product name or SKU, and simple sorting (Newest, Price Low–High, Price High–Low).
- **Pagination:** Lightweight server-side pagination (e.g., 20–24 products per page) to keep payload small.
- **Stock visibility:** Clear visual status badges (`Ready Stock`, `Pre-Order`, `Habis / Out of Stock`). Out-of-stock items remain visible for SEO but clearly indicate unavailability.

### 3.2 Product Detail Page (`/p/{slug}`)
- **Media gallery:** Optimized WebP images with lazy loading and clean mobile swipe/thumbnail switching.
- **Core info:** Product name, SKU, price (including optional strikethrough promo price), category, short summary, rich plain-text/sanitized description, and variant list (e.g., size/color with per-variant price or stock status).
- **Primary CTAs:**
  - **Beli di Shopee / Marketplace:** Opens configured external product URL in a new tab (`rel="noopener noreferrer"`). Hidden gracefully if no link is set for that product.
  - **Pesan via WhatsApp:** Opens `https://wa.me/{number}?text=...` pre-filled with product name, selected variant, SKU, price, and page URL.
- **Fallback / Related products:** Shows 4 related items from the same category.

### 3.3 SEO & Social Sharing
- Clean, human-readable slugs (`/p/{slug}`, `/c/{category-slug}`).
- Per-product `<title>` and `<meta name="description">`.
- **OpenGraph & Twitter Card tags** (`og:title`, `og:description`, `og:image`, `og:url`) so shared links render rich product cards in WhatsApp, Instagram DMs, and Facebook.
- **JSON-LD `Product` structured data** (name, image, SKU, IDR price, availability).
- Auto-generated `/sitemap.xml` and `/robots.txt`.

### 3.4 Lightweight Admin Panel (`/admin`)
- **Authentication:** Single admin role (or simple multi-admin table if required later), password hashed with `argon2id` or `bcrypt`, HTTP-only + `Secure` + `SameSite=Lax` server-side session cookie stored in SQLite, CSRF protection on all state-changing forms, login rate limiting.
- **Product CRUD:** Create, edit, publish/unpublish (draft), duplicate, and delete products.
- **Variant management:** Add/edit/remove simple variants (label, SKU, optional price override, stock state).
- **Category management:** Create, rename, reorder, and delete categories.
- **Image upload & optimization:** Upload multiple images per product; validate MIME type and file size (e.g., max 10 MB input); **auto-resize and convert to WebP** (e.g., main max 1200 px, thumbnail 400 px); store on local disk (`/data/media`) or Cloudflare R2.
- **Quick inline toggles:** Toggle `In Stock` / `Out of Stock` / `Draft` directly from the product table without opening a full edit screen.
- **Store settings:** Editable store name, logo, WhatsApp number, default WA message template, marketplace store URL, hero copy, and footer/social links.
- **Bulk import / export (CSV / Excel):** Download full catalog as CSV/XLSX and upload updates for prices, stock, and marketplace links (matched by SKU).

### 3.5 Value-Add Differentiators (Zero Extra Running Cost)
- **Built-in Click Analytics (`/admin/analytics`):** Privacy-friendly event counters in SQLite tracking:
  - Product page views
  - `Order via WhatsApp` clicks
  - `Buy on Shopee` clicks
  - Aggregated by product and date range (7d / 30d / All-time) with zero third-party tracker bloat.
- **QR Code Generator:** One-click downloadable PNG/SVG QR code for the homepage or individual products (`yourstore.id/p/{slug}?src=qr`) for printing on thank-you card inserts inside marketplace parcels.
- **One-Click Copy Promo Caption:** Button in `/admin` that copies a formatted WhatsApp/Instagram caption (title, price, short note, URL).
- **Health endpoint (`/healthz`):** Returns `200 OK` + DB ping status for free external uptime monitoring (e.g., UptimeRobot or Healthchecks.io).

---

## 4. Non-Functional Requirements

### 4.1 Performance & Resource Budget (512 MB RAM / 10 GB SSD VPS)
- **Runtime stack:** Single compiled Go binary (cross-compiled locally; **never compile on the VPS**), `//go:embed` templates/static assets, `systemd` service, Caddy reverse proxy, **no Docker**, **no PostgreSQL**, **no Redis**.
- **Memory budget:** Total steady-state footprint (OS + Caddy + Go + SQLite) target **< 200 MB RAM**, with a **1 GB swap file** configured as OOM protection.
- **Disk budget:** Automated log rotation (`journald` + Caddy) capped tightly; uploaded images resized to WebP; periodic cleanup of orphaned uploads. Optional offload to **Cloudflare R2** free tier if media grows past a few GB.
- **Latency & availability:** Typical cached page loads under **200 ms** TTFB inside Indonesia via Cloudflare Free edge caching; target **99.5%+** uptime (single VPS).

### 4.2 Security & Reliability
- All traffic served over HTTPS via Cloudflare + Caddy (auto Let's Encrypt).
- Parameterized SQL queries only; HTML auto-escaping via `html/template` or `templ` (sanitize any rich text).
- Rate limiting on `/admin/login` and outbound click-tracking endpoints.
- Strict upload validation (allowlist JPEG/PNG/WebP, reject SVG/executables, strip EXIF metadata on re-encode).
- **Backups:** Automated daily off-site SQLite backup (using SQLite `.backup` API or **Litestream** streaming WAL) pushed to **Cloudflare R2** free tier. Restore procedure tested once prior to handover.

### 4.3 Edge & Cost Guardrails
- Cloudflare Free DNS + proxy CDN in front of the origin domain.
- Immutable long-term `Cache-Control` headers for hashed CSS/JS and WebP images.
- `robots.txt` / simple rate limit to curb aggressive scrapers.

---

## 5. High-Level Data Model (SQLite WAL)

| Table | Key Columns |
| :--- | :--- |
| `settings` | `key` (PK), `value` |
| `admin_users` | `id`, `email` (unique), `password_hash`, `created_at` |
| `sessions` | `token_hash` (PK), `admin_id` (FK), `expires_at` |
| `categories` | `id`, `name`, `slug` (unique), `sort_order` |
| `products` | `id`, `category_id` (FK), `name`, `slug` (unique), `sku`, `price_idr`, `promo_price_idr`, `description`, `stock_status`, `shopee_url`, `is_published`, `is_featured`, `seo_title`, `seo_description`, `updated_at` |
| `product_variants` | `id`, `product_id` (FK), `label`, `sku`, `price_override_idr`, `stock_status`, `sort_order` |
| `product_images` | `id`, `product_id` (FK), `file_path`, `alt_text`, `sort_order`, `is_primary` |
| `click_events` | `id`, `product_id` (FK), `event_type` (`view`/`wa_click`/`shopee_click`), `source` (optional `qr`/etc.), `created_at` |

---

## 6. Client Inputs Needed Before Build (`Yang Perlu Disiapkan`)

1. **Brand identity:** Store name, logo (PNG/SVG), primary brand color(s), and 1–2 reference sites the client likes.
2. **Domain & VPS access:** `.id` domain name choice + accounts created under the client's name (Rumahweb + VPS provider + Cloudflare Free).
3. **Initial product data:** Spreadsheet (CSV/XLSX) of initial products, prices, SKUs, categories, variants, stock statuses, and Shopee URLs + folder of product photos.
4. **Contact & CTA info:** Active WhatsApp number, default greeting message, store address/city (for footer/SEO), and social media links.
5. **Admin fields confirmation:** Confirm whether any custom product fields are needed (e.g., weight, minimum order, material/care instructions).

---

## 7. Acceptance Criteria (Launch Ready)

- [ ] Public catalog loads cleanly on mobile (360–414 px) and desktop, with working category filter, search, and pagination.
- [ ] Product pages display WebP gallery, price, stock badge, variants, working Shopee link, and pre-filled WhatsApp link.
- [ ] Pasting a product URL into WhatsApp shows image, title, and price preview; `/sitemap.xml` and `/robots.txt` return `200`.
- [ ] Admin can log in, create/edit/delete products, upload raw phone photos (auto-converted to WebP), toggle stock inline, and import/export CSV/XLSX.
- [ ] Click analytics accurately increments views, WA clicks, and Shopee clicks without blocking page navigation.
- [ ] QR code downloads cleanly and resolves to the right product URL with `?src=qr`.
- [ ] Production VPS runs under 250 MB steady-state RAM, HTTPS active, log rotation enabled, `/healthz` monitored, and 1 off-site backup restore verified.

---

## 8. Handover, Warranty & Phase 2 Trigger

- **Suggested Phase-1 handover package:** Source code repository, live production deployment, `.env`/deployment runbook, 30-minute admin walkthrough video/call, and **7–14 days bug-fix warranty** for defects in agreed scope.
- **When to recommend Phase 2 (Full E-Commerce):** Once `/admin/analytics` shows consistent direct WhatsApp/catalog order intent high enough that the margin saved vs. marketplace fees comfortably covers:
  - VPS upgrade (e.g., 2 vCPU / 2 GB RAM, `Rp83,268/mo`+)
  - Shipping/COD aggregator (**Biteship Grow `Rp149,000/mo`** or alternative)
  - **Midtrans** payment gateway (QRIS-first, per-transaction fee)
