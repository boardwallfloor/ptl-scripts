# Runbook — Deploy, Operate & Restore the Catalog

Audience: whoever deploys and maintains the catalog VPS. Everything here targets the PRD baseline: **1 vCPU / 512 MB RAM / 10 GB SSD**, Ubuntu 24.04 LTS, Cloudflare Free, Caddy, no Docker.

```
Cloudflare (DNS + proxy + TLS + edge cache + rate limits)
        │  HTTPS
        ▼
Caddy :443  ──reverse_proxy──▶  catalog (Go, 127.0.0.1:8080)  ──▶  /var/lib/catalog/catalog.db (SQLite WAL)
                                                                  └▶ /var/lib/catalog/media/…-webp/jpg
                                                Litestream ──▶ Cloudflare R2 (DB WAL + snapshots)
                                                rclone     ──▶ Cloudflare R2 (weekly media sync)
```

Single binary, embedded templates/static/migrations, self-hosted fonts, no runtime third-party requests.

---

## 1. Prerequisites (client-owned accounts)

- [ ] `.id` domain (e.g. `katalog.example.id`) added to **Cloudflare** (Free plan), nameservers switched
- [ ] VPS (Ubuntu 24.04, 1 vCPU, 512 MB RAM, 10 GB SSD) with SSH key access
- [ ] Cloudflare **R2** bucket (free tier 10 GB) + API token (Object Read & Write) for Litestream & media backups
- [ ] Local machine with **Go ≥ 1.26** for building (never compile on the VPS)
- [ ] Admin email + strong password (≥ 12 chars) chosen for `/admin`

---

## 2. Prepare the VPS (one time)

```bash
# as root over SSH
adduser --system --group --home /var/lib/catalog --shell /usr/sbin/nologin catalog
install -d -o catalog -g catalog -m 750 /var/lib/catalog /var/lib/catalog/media
install -d -m 750 /etc/catalog
install -d -o caddy -g caddy /var/log/caddy 2>/dev/null || true

# 1 GB swap as OOM backstop on a 512 MB box
fallocate -l 1G /swapfile && chmod 600 /swapfile && mkswap /swapfile && swapon /swapfile
echo '/swapfile none swap sw 0 0' >> /etc/fstab
sysctl -w vm.swappiness=10 && echo 'vm.swappiness=10' >> /etc/sysctl.conf

# packages: Caddy (official repo), rclone, ufw, sqlite3 (optional for manual inspection), litestream binary
apt-get update && apt-get install -y debian-keyring debian-archive-keyring apt-transport-https curl rclone ufw sqlite3
curl -1sLf 'https://dl.cloudsmith.io/public/caddy/stable/gpg.key' | gpg --dearmor -o /usr/share/keyrings/caddy-stable-archive-keyring.gpg
curl -1sLf 'https://dl.cloudsmith.io/public/caddy/stable/debian.deb.txt' | tee /etc/apt/sources.list.d/caddy-stable.list
apt-get update && apt-get install -y caddy

# litestream (download the .deb for linux amd64 from GitHub releases)
#   https://github.com/benbjohnson/litestream/releases  →  dpkg -i litestream-*.deb

# firewall: only SSH + HTTP/HTTPS from Cloudflare (or at minimum 22/80/443)
ufw allow OpenSSH
ufw allow 80/tcp
ufw allow 443/tcp
ufw --force enable

# log caps
sed -i 's/^#\?SystemMaxUse=.*/SystemMaxUse=100M/' /etc/systemd/journald.conf
systemctl restart systemd-journald
timedatectl set-timezone Asia/Jakarta    # optional; app uses WIB internally regardless
```

Caddy log rotation is configured in `deploy/Caddyfile` (`roll_size 10mb`, `roll_keep 5`, `roll_keep_for 168h`).

---

## 3. Build locally (cross-compile)

```bash
# from the repository root
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -tags nodynamic -trimpath \
  -ldflags "-s -w -X main.version=$(date +%Y%m%d-%H%M)" -o dist/catalog ./cmd/catalog
file dist/catalog      # → statically linked ELF binary (~20 MB)
ls -lh dist/catalog
```

`-tags nodynamic` makes the WebP encoder use the pure-Go path, producing a fully static binary (no libc dependency). `CGO_ENABLED=0` is required for cross-compiling.

---

## 4. Deploy & first start

```bash
# copy binary
scp dist/catalog root@SERVER:/usr/local/bin/catalog.new
ssh root@SERVER 'chmod 755 /usr/local/bin/catalog.new && mv /usr/local/bin/catalog.new /usr/local/bin/catalog'

# copy deploy files (from repo root)
scp deploy/Caddyfile            root@SERVER:/etc/caddy/Caddyfile
scp deploy/catalog.service      root@SERVER:/etc/systemd/system/catalog.service
scp deploy/catalog-maintenance.* root@SERVER:/tmp/ && ssh root@SERVER 'mv /tmp/catalog-maintenance.* /etc/systemd/system/'
scp deploy/litestream.yml       root@SERVER:/etc/litestream.yml
scp deploy/litestream.service   root@SERVER:/etc/systemd/system/litestream.service
scp deploy/litestream.env.example root@SERVER:/etc/litestream.env
scp deploy/catalog-media-backup* root@SERVER:/tmp/ && ssh root@SERVER 'mv /tmp/catalog-media-backup* /etc/systemd/system/'
scp deploy/catalog-maintenance.sh root@SERVER:/usr/local/bin/catalog-maintenance
scp deploy/catalog-media-backup.sh root@SERVER:/usr/local/bin/catalog-media-backup
```

On the server:

```bash
# 1) configuration
install -m 640 -g catalog /dev/null /etc/catalog/catalog.env
nano /etc/catalog/catalog.env          # based on deploy/catalog.env.example — set APP_BASE_URL, domain, etc.
chown root:catalog /etc/catalog/catalog.env

# 2) first admin (prompts nothing; copy the command with a strong password)
sudo -u catalog env $(grep -v '^#' /etc/catalog/catalog.env | xargs) \
  /usr/local/bin/catalog admin create -email owner@example.id -password 'GANTI-DENGAN-SANDI-KUAT'

# 3) services
systemctl daemon-reload
systemctl enable --now catalog.service
chmod 755 /usr/local/bin/catalog-maintenance /usr/local/bin/catalog-media-backup
systemctl enable --now catalog-maintenance.timer
systemctl reload caddy     # or: systemctl restart caddy
systemctl enable --now litestream.service   # after configuring /etc/litestream.env + bucket (section 7)
systemctl enable --now catalog-media-backup.timer
```

Smoke test from your laptop:

```bash
curl -sS -o /dev/null -w '%{http_code}\n' https://katalog.example.id/healthz        # 200
curl -sS https://katalog.example.id/robots.txt
curl -sSI https://katalog.example.id/ | grep -iE 'content-security|strict-transport|cache-control'
```

Optional demo content (only for demos/staging — **never on a live store**): `catalog seed-demo` loads 20 dummy products with generated placeholder images and an admin `admin@tokocontoh.id / admin12345`. It refuses to run when products already exist.

---

## 5. Cloudflare configuration

| Setting | Value |
| :--- | :--- |
| DNS | `A` record → VPS IP, **Proxied** (orange cloud) |
| SSL/TLS mode | **Full (strict)** (Caddy obtains Let's Encrypt for the hostname; if HTTP-01 is blocked by "Always Use HTTPS", switch to Cloudflare Origin Certificate or use DNS-01 in Caddy) |
| Edge Certificates | Always Use HTTPS ON, Minimum TLS 1.2, TLS 1.3 ON, Brotli ON, HSTS ON (max-age 6 months+) |
| Speed | Auto Minify OFF (assets are already tiny/minified), Early Hints optional |

**Cache Rules (in order):**

| # | When | Action |
| :--- | :--- | :--- |
| 1 | URI Path starts with `/admin` OR `/go/` OR `/api/` OR equals `/healthz` | **Bypass cache** |
| 2 | URI Path starts with `/static/` OR `/media/` | Eligible for cache, Edge TTL **1 year**, Browser TTL **1 year** (origins already send immutable) |
| 3 | Everything else (GET) | Eligible for cache, Edge TTL **5 minutes** (matches `s-maxage=300`), Browser TTL **respect origin** |

> ⚠️ Do **not** enable "Cache Everything" for `/static` HTML or htmx partial requests with a rule that ignores `Vary`. The app sends `Vary: HX-Request, HX-History-Restore-Request` and `Cache-Control: no-store` on partials, so Cloudflare will not mix partial and full responses. After editing products/settings, the public page refreshes within ≤ 5 minutes (or purge the Cloudflare cache from the dashboard / API).

**Rate limiting rules (Security → WAF → Rate limiting):**

| Path | Limit | Action |
| :--- | :--- | :--- |
| `/admin/masuk` | 10 requests / minute / IP | Block 1 minute |
| `/go/*` | 60 requests / minute / IP | Managed challenge / block 1 minute |
| `/api/e` | 120 requests / minute / IP | Block 1 minute |

The app also enforces its own in-memory limits (login: 5 failures / 15 min per email+IP, 20 per IP; `/go/*`: 60/min per IP; `/api/e`: 120/min per IP), so a direct-to-origin request is still protected.

**Optional hardening:** restrict origin ports 80/443 to Cloudflare IP ranges (Cloudflare publishes `https://www.cloudflare.com/ips-v4`), keep SSH limited to your IP.

---

## 6. Admin operations cheat-sheet

| Task | Where / command |
| :--- | :--- |
| Add/edit product, variants, photos | `/admin/produk` → Tambah Produk / Edit |
| Inline stock, draft/publish, featured toggles | `/admin/produk` table (htmx, no page reload) |
| Upload photos | Product edit → **Foto Produk** (JPEG/PNG/WebP ≤ 10 MB, max 6 per upload, ≤ 12 per product → auto WebP 1200 & 400 + OG JPEG 1200×630) |
| Categories, order, blurbs | `/admin/kategori` |
| Store name, WhatsApp number/greeting, marketplace URL, hero copy, socials, retention | `/admin/pengaturan` |
| Export CSV/XLSX, bulk update prices/stock/links | `/admin/impor-ekspor` (SKU matched, dry-run preview, skip/error report) |
| Views / WA clicks / Shopee clicks, sources, CSV | `/admin/analitik` |
| QR codes (PNG/SVG, `?src=qr`) | Product edit → **QR & Caption Promo**; homepage QR on dashboard |
| Copy promo caption | Product edit → **Salin Caption** |
| Reset a forgotten password | `sudo -u catalog env $(grep -v '^#' /etc/catalog/catalog.env \| xargs) /usr/local/bin/catalog admin reset-password -email … -password '…'` |
| Create another admin | `catalog admin create -email … -password …` |
| Draft preview (logged-in admin) | `https://DOMAIN/p/<slug>?preview=1` |
| Legacy slug after rename | Automatic `301` to the new `/p/<slug>` |

**Bulk update workflow:** download XLSX/CSV → edit `price_idr`, `promo_price_idr`, `stock_status` (`ready`/`preorder`/`out`), `shopee_url` (empty clears), variant rows (`parent_sku` = product SKU, `price_idr` = variant price override) → upload → review preview → Terapkan. Unknown SKUs are skipped (not created). Product-level stock is ignored for products that have variants (stock is derived from variants: Ready if any variant is Ready, else Pre-Order if any is Pre-Order, else Habis).

---

## 7. Backups (Cloudflare R2)

### 7.1 SQLite — Litestream (continuous)

1. Create R2 bucket `NAMA-BUCKET-R2` and an API token (Object Read & Write, scoped to the bucket).
2. Put credentials in `/etc/litestream.env` (chmod 600): `LITESTREAM_ACCESS_KEY_ID`, `LITESTREAM_SECRET_ACCESS_KEY`.
3. Edit `/etc/litestream.yml` (`bucket`, `endpoint` → `https://<ACCOUNT_ID>.r2.cloudflarestorage.com`).
4. `systemctl enable --now litestream.service && journalctl -u litestream -n 30 --no-pager` — wait for "replica sync".
5. R2 now holds WAL segments + daily snapshots (retention: 24h WAL, 30d snapshots).

### 7.2 Media — rclone (weekly timer)

```bash
rclone config          # create remote named `r2`: S3-compatible, provider Cloudflare, endpoint https://<ACCOUNT_ID>.r2.cloudflarestorage.com, access keys from the R2 token
install -m 600 /dev/null /etc/catalog/backup.env
echo 'R2_BUCKET=NAMA-BUCKET-R2' > /etc/catalog/backup.env
systemctl enable --now catalog-media-backup.timer
systemctl start catalog-media-backup.service && journalctl -u catalog-media-backup -n 20 --no-pager
```

### 7.3 Restore drill (do this before handover and after any server rebuild)

```bash
# stop writers so the restored DB is consistent
systemctl stop catalog.service litestream.service

# restore latest snapshot + WALs from R2
litestream restore -config /etc/litestream.yml -o /var/lib/catalog/catalog.db.restored
mv /var/lib/catalog/catalog.db.restored /var/lib/catalog/catalog.db
rm -f /var/lib/catalog/catalog.db-wal /var/lib/catalog/catalog.db-shm
chown catalog:catalog /var/lib/catalog/catalog.db && chmod 640 /var/lib/catalog/catalog.db

# restore media
rclone sync r2:NAMA-BUCKET-R2/media /var/lib/catalog/media --fast-list
chown -R catalog:catalog /var/lib/catalog/media

systemctl start catalog.service litestream.service
```

Verify after restore: `/healthz` = 200, homepage shows products + images, admin login works, `/admin/analitik` has data, a product with photos displays them. Record date, operator and result in the handover log.

---

## 8. Monitoring & log rotation

- **Uptime:** UptimeRobot / Healthchecks.io HTTP monitor on `https://DOMAIN/healthz` every 5 minutes (expects `200` + `ok`). `/healthz` pings SQLite and returns 503 on failure.
- **Resource watch:** `systemctl status catalog`, `systemd-cgtop -m`, `ps -o rss= -p $(pgrep -x catalog)`, `df -h /var/lib/catalog`.
- **Logs:** `journalctl -u catalog -f`, `tail -f /var/log/caddy/catalog.log`. Set `APP_LOG_LEVEL=debug` only temporarily. journald capped at 100 MB, Caddy logs rotate at 10 MB × 5 files.
- **Expected footprint:** Go process ≈ 25–40 MB RSS steady state (measured); Caddy ≈ 20–40 MB; total with OS well under 200 MB. systemd enforces `MemoryMax=220M`, `GOMEMLIMIT=160MiB`, swap 1 GB.

---

## 9. Maintenance & upgrades

- **Weekly timer** (`catalog-maintenance.timer`): `catalog prune` (deletes raw `click_events` older than `analytics_retention_days`, default 90 days; daily `click_daily` rollups are permanent) and `catalog cleanup` (deletes media derivative files not referenced by any `product_images` row; unknown files are ignored).
- **Manual runs:** `catalog prune`, `catalog cleanup` with the env file loaded.
- **Upgrade:**
  ```bash
  # local
  CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -tags nodynamic -trimpath -ldflags "-s -w -X main.version=$(date +%Y%m%d-%H%M)" -o dist/catalog ./cmd/catalog
  scp dist/catalog root@SERVER:/usr/local/bin/catalog.new
  # server
  cp /usr/local/bin/catalog /usr/local/bin/catalog.bak-$(date +%F)
  chmod 755 /usr/local/bin/catalog.new && mv /usr/local/bin/catalog.new /usr/local/bin/catalog
  systemctl restart catalog.service && curl -fsS http://127.0.0.1:8080/healthz
  ```
  Migrations run automatically at boot (embedded SQL, tracked in `schema_migrations`). Rollback: restore previous binary and `catalog.db` snapshot if a migration changed the schema.
- **Rotate admin password:** `/admin` has no password-change screen in Phase 1; use `catalog admin reset-password` (documented above). Sessions expire after 7 days and can be revoked by deleting rows from `sessions` (or logging out).

---

## 10. Go-live checklist (PRD §7)

- [ ] `/healthz`, `/robots.txt`, `/sitemap.xml` return 200 on the production domain
- [ ] Homepage, `/produk`, category and product pages render on a real phone (360–414 px) and desktop
- [ ] Category filter, search (name/SKU), Ready Stock toggle, sorting and pagination work with JavaScript on **and** blocked
- [ ] WhatsApp CTA opens a chat with complete pre-filled text; Shopee CTA opens the configured product URL in a new tab
- [ ] `/go/wa/<slug>` and `/go/shopee/<slug>` 302 correctly and appear in `/admin/analitik` within ~1–2 s
- [ ] Product URL pasted in WhatsApp shows title, description and **image** (raster `-og.jpg`); test with Facebook Sharing Debugger
- [ ] Admin can log in, create/edit/duplicate/delete products, toggle stock & publish inline, manage variants & images, upload a phone photo (→ WebP + OG JPEG), export and import CSV/XLSX
- [ ] QR download (PNG + SVG) scans to `https://DOMAIN/p/<slug>?src=qr` (and `/?src=qr` for homepage)
- [ ] Security headers present; `/admin` redirects to login; CSRF/rate limits active; HTTPS padlock valid
- [ ] `systemctl status litestream` replicating; media backup ran once; **restore drill completed and logged**
- [ ] UptimeRobot monitor active; `free -m` / `ps` show steady-state RAM comfortably < 250 MB
- [ ] Daily business copy checked: WhatsApp number, greeting, store name, footer, FAQ, category names, shipping/COD notes

---

## 11. Troubleshooting

| Symptom | Likely cause | Fix |
| :--- | :--- | :--- |
| 502 from Caddy | catalog service down or wrong `APP_ADDR` | `journalctl -u catalog -n 50`; ensure `APP_ADDR=127.0.0.1:8080` |
| Login says "Terlalu banyak percobaan" | login rate limit (5 failures / 15 min per email+IP) | wait 15 min or restart service (in-memory limiter clears) |
| "Sesi formulir tidak valid (CSRF)" | stale form/tab after logout/login or cookies blocked | reload the page and retry; ensure cookies enabled |
| Upload says "format tidak didukung" | file is SVG/GIF/HEIC or not a real image | convert to JPEG/PNG/WebP; iPhone HEIC: set camera to "Most Compatible" or share as JPEG |
| Upload says "dimensi gambar terlalu besar" | > 8000 px side or > 30 MP | resize/export at a smaller size |
| Photo upload succeeds but old photo still shown | Cloudflare edge cache (5 min) or browser cache | hard refresh; purge Cloudflare cache; media URLs are immutable per upload |
| Product returns 404 publicly | product is still a draft, or slug changed | publish it (Tayang) or use the new slug; old slugs 301 automatically |
| Analytics shows 0 views | beacons blocked by JS-off visitors or bots filtered; Cloudflare caching doesn't affect beacons | verify in a normal browser; CTA clicks (`/go/*`) are recorded even without JS |
| `stock_status` toggle on a variant product errors | stock is derived from variants | edit variants instead (message explains this) |
| Import row "dilewati" | SKU not found (import never creates products) | create the product in admin first, or check SKU spelling |
| Build works locally but binary fails on VPS | built without `GOOS=linux GOARCH=amd64` or with cgo | rebuild with `CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -tags nodynamic …` |
