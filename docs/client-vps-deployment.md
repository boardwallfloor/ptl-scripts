# Client VPS deployment method & demo-to-client handoff

Reference for how the catalog is deployed to a client VPS, how the current demo VPS becomes
`citytopofficial.com` once approved, and how to separate future clients without touching the live VPS.

`AGENTS.md` benchmark convention still applies: measure/verify on the deployed VPS, not locally.

## 1. Current tenant: citytop VPS (`80.43.2.76`)

| Item | Current value |
| :--- | :--- |
| VPS / SSH | `80.43.2.76`, root via `~/.ssh/id_ed25519_vps_citytop` |
| OS hostname | `vps.citytopofficial.id` (changed 2026-12-26 from `vps.onlineshop.id`; backups `/root/hostname.bak.20261226`, `/root/hosts.bak.20261226` on VPS) |
| Live domain | `https://citytopofficial.com` (Cloudflare-proxied; migrated 2026-12-26; `catalog_demo_noindex: false`, indexable) |
| Legacy demo domain | `https://demo-catalog.boardwallfloor.cloud` → 301 redirect to `https://citytopofficial.com` (Origin CA cert includes old demo SAN) |
| `www` | `https://www.citytopofficial.com` → 301 redirect to apex |
| Cloudflare zone | `citytopofficial.com` id `fd2d3cb79c94d97549795612414fd67a` (active 2026-12-26), cache rules + zone-scoped purge token |
| Live binary | `catalog 1650b54-phase3-20261224` (commit `1650b54`), `webp=native`, SQLite migrations `0001`–`0004` |
| Ansible profile | `online-catalog-template/ansible/inventory/hosts.yml` (`demo_vps`) + `online-catalog-template/ansible/inventory/group_vars/all.yml` |
| Data | live client content (21 products / 5 categories / 85 images / 71 settings as of 2026-12-26) |
| Backups | B2 bucket `citytop-test-bucket`, prefixes `catalog-db/demo` + `catalog-media/demo` |

The OS hostname is informational for the app/Caddy/Cloudflare; changing it does not change DNS, TLS
or the live URL. `vps.citytopofficial.id` still needs its own DNS record if it should resolve publicly.

## 2. How deployment works today (single Go binary + Ansible)

1. **Build + deploy from the controller** (`main` checkout at `/home/boardwallfloor/project/ptl`):
   ```bash
   cd online-catalog-template/ansible
   ansible-playbook playbooks/site.yml \
     -e catalog_rebuild=true \
     -e catalog_version=<short-sha>-<tag>-<date>
   ```
   `playbooks/site.yml` builds `online-catalog-template/catalog-template/dist/catalog` on the controller (native libwebp via
   purego, pure-Go fallback), uploads it to `/usr/local/bin/catalog`, renders templates, restarts only
   changed services, and runs `online-catalog-template/scripts/security-check.sh` as post-deploy verification.

2. **Tenant configuration** lives in Ansible, not in the VPS:
   - `online-catalog-template/ansible/inventory/hosts.yml`: host/group and SSH address (`80.43.2.76`).
   - `online-catalog-template/ansible/inventory/group_vars/all.yml`:
     - domain: `catalog_hostname`, `catalog_base_url`, `catalog_alias_hostnames`, `catalog_redirects`,
       `catalog_demo_noindex`
     - Cloudflare: `cloudflare_proxied`, `cloudflare_zone_id`, `cloudflare_trusted_proxies`,
       `catalog_cache_purge_token_src`
     - TLS: `catalog_tls_cert_src` / `catalog_tls_key_src` (Cloudflare Origin CA files)
     - app: `catalog_version`, `catalog_rebuild`, `catalog_webp_native`, `catalog_seed_demo`
     - backups: `b2_bucket`, `b2_db_prefix`, `b2_media_prefix`

3. **Secrets** are read on the controller from `~/.config/catalog/secrets/` (never in git):
   - `LITESTREAM_ACCESS_KEY_ID`, `LITESTREAM_SECRET_ACCESS_KEY`
   - `DEMO_ADMIN_EMAIL`, `DEMO_ADMIN_PASSWORD` (fresh-install seed/bootstrap only)
   - `CLOUDFLARE_CACHE_PURGE_TOKEN` (zone-scoped Cache Purge token)
   - `CLOUDFLARE_ORIGIN_CERT`, `CLOUDFLARE_ORIGIN_KEY`

4. **What exists on the VPS after Ansible runs:**
   - `/usr/local/bin/catalog`, systemd `catalog.service` on `127.0.0.1:8080`
   - `/etc/catalog/catalog.env` (base URL, DB/media paths, DB pool, Cloudflare purge/zone settings)
   - `/var/lib/catalog/catalog.db` + `/var/lib/catalog/media/`
   - Caddy (`caddy.service`) on 443 using the Cloudflare Origin CA cert under `/etc/caddy/certs/`,
     Cloudflare trusted proxies and security headers; site/redirect blocks from
     `online-catalog-template/ansible/roles/catalog/templates/Caddyfile.j2`
   - hardening from `roles/base`: UFW 22/80/443, fail2ban sshd, key-only SSH, swap, timezone, journald
   - Litestream service + rclone media backup timer + maintenance timer; B2 configs generated from secrets
   - fresh-install demo seed only when the DB does not exist (existing DB/data is never overwritten)

5. **Cloudflare is managed separately per domain** (MCP/console):
   - zone for the public domain, DNS record proxied to the VPS IP
   - Cloudflare Origin CA certificate with a SAN matching the public hostname (the demo cert only covers
     `demo-catalog.boardwallfloor.cloud`)
   - cache rules/order: clean query-less HTML `/`, `/produk`, `/p/*`, `/c/*` edge TTL 60 s with app
     purge; bypass htmx/cookie (`catalog_session`), query-string HTML, admin/API/go/healthz/theme/
     sitemap/robots/favicon; edge-cache `/static/*` + `/media/*` 1 year
   - zone-scoped Cache Purge API token stored as `CLOUDFLARE_CACHE_PURGE_TOKEN` and `cloudflare_zone_id`
     in group vars; the token is tied to its zone and cannot purge a different zone

6. **Verification tools** (run against the deployed URL; see `scripts/README.md`):
   - automatic `online-catalog-template/scripts/security-check.sh` in the playbook post-tasks
   - `online-catalog-template/scripts/live-phase3-smoke.mjs` (lazy primary OG + auto-batch import + cleanup)
   - `online-catalog-template/scripts/admin-bench.mjs --external-base-url URL --cleanup --qr-slug ...`
   - `online-catalog-template/scripts/admin-settings-restore.mjs` after destructive admin benchmarks

## 3. Demo → client handoff on the same VPS

**Completed 2026-12-26:** `citytopofficial.com` is live on the same VPS (see
[`load-tests/2026-12-26-citytop-cutover/README.md`](load-tests/2026-12-26-citytop-cutover/README.md)):
follow the step-by-step [`client-domain-cutover-book.md`](client-domain-cutover-book.md) when the
user asks for another client domain cutover (exact-UA Rumahweb API, Origin CA multi-SAN/cache
rules/purge token, one-pass deploy, verification, troubleshooting).
Cloudflare zone created + NS delegated via Rumahweb, proxied A records for apex/www, zone settings
(Full strict SSL, Always Use HTTPS, min TLS 1.2, browser TTL 0) + cache rules mirrored, new multi-SAN
Origin CA cert (`citytopofficial.com`, `www.citytopofficial.com`, `demo-catalog.boardwallfloor.cloud`),
new zone-scoped Cache Purge token, `ansible` group vars updated, deployed and verified (security check
108/108, live smoke PASS, old demo/www redirects 301, cache purge hook works on new zone).

When the demo is approved, no reinstall/rebuild is required; the same binary/DB/media stay:

1. **Freeze the domain and Cloudflare zone** (`citytopofficial.com` once final). Add proxied DNS to
   `80.43.2.76`; configure cache rules/order on the new zone.
2. **Issue new origin TLS + purge token**: Cloudflare Origin CA cert whose SAN covers the final
   hostname(s); store cert/key and a new zone-scoped purge token in the secrets store.
3. **Update tenant vars** (`catalog_hostname`, `catalog_base_url`, aliases/redirects,
   `cloudflare_zone_id`, TLS paths; set `catalog_demo_noindex: false` for a public client store).
   Remove/replace demo-only redirect entries (`boardwallfloor.cloud` → LinkedIn, `sslip.io`).
4. **Branding, data and admin**: set store name/legal name/tagline/logo/theme/contact/WhatsApp/
   marketplace/SEO in `/admin/pengaturan`; change admin account/password; decide whether to keep or
   replace demo products/categories; consider per-client B2 prefixes (`catalog-db/<client>`,
   `catalog-media/<client>`) and new B2 credentials.
5. **Deploy + purge + verify**:
   `ansible-playbook playbooks/site.yml -e catalog_rebuild=true -e catalog_version=<sha>-client-<date>`
   (or omit rebuild if only vars/secrets/config changed), restart/reload as needed, purge Cloudflare
   cache, then check canonical/OG/JSON-LD/sitemap/robots use the new base URL, security check, admin
   login, and a smoke import. If static exports are used, re-export with the new `-base-url`.
6. **Old demo hostname**: choose redirect → final domain (add Caddy block/redirect entry) or removal.
   Keeping both hostnames served needs both TLS certs in Caddy; a single cert does not cover both.

## 4. Separating clients and spinning up a new one quickly

Today the playbook is single-tenant per VPS: one `catalog` service, `/var/lib/catalog` paths, one
Caddy config and one port `127.0.0.1:8080`. Treat it as **one VPS = one client site**. (Running multiple
client sites on one VPS would require per-site service names/ports/DB/media dirs/Caddy blocks, which the
current roles do not template.)

Proposed reusable structure (to adopt when adding clients; no change to the live VPS required):

```text
online-catalog-template/ansible/
  clients/
    citytop/
      inventory.yml        # host name, ansible_host = client VPS IP, ssh user/key
      group_vars/all.yml   # domain, Cloudflare zone/token source, TLS, B2 prefix, version, noindex
    <client-next>/
      inventory.yml
      group_vars/all.yml
```

- Deploy per client:
  ```bash
  ansible-playbook -i clients/citytop/inventory.yml playbooks/site.yml \
    -e catalog_rebuild=true -e catalog_version=<sha>-client-<date>
  ```
- Per-client secrets directory via `-e secrets_dir=~/.config/catalog/clients/<client>/secrets`
  (same key names, so role templates need no change).
- Keep separate Cloudflare zone id/token/Origin CA cert and B2 backup prefixes per client.
- Keep the current `inventory/group_vars/all.yml` demo profile until the citytop domain is final; then
  copy it into `clients/citytop/` and switch only those tenant values. For future clients, copy the
  profile, populate their secrets/DNS/Cloudflare, and run the same playbook.

## 5. New-client quick checklist

- [ ] Provision Ubuntu 26.04 VPS; SSH key access; install Ansible requirements on controller.
- [ ] Create client profile (`inventory.yml` + `group_vars/all.yml`) with domain, Cloudflare zone,
      TLS cert paths, B2 bucket/prefixes, `catalog_version`, `catalog_demo_noindex` (false for public).
- [ ] Store per-client secrets (Litestream/B2, admin seed credentials, Cloudflare purge token, Origin
      CA cert/key).
- [ ] Cloudflare: proxied DNS → VPS IP, Origin CA cert, cache rules, scoped purge token.
- [ ] Run `ansible-playbook -i clients/<client>/inventory.yml playbooks/site.yml` (with
      `-e catalog_rebuild=true` when code changed); confirm security check passes.
- [ ] Admin login on final base URL (seed-demo admin for fresh install, or bootstrap via CLI), change
      credentials, configure branding/catalog, disable demo noindex, purge cache, run live smoke/bench.
- [ ] Record VPS IP/hostname, domain, binary version, secrets location and Cloudflare zone in the
      client profile.
