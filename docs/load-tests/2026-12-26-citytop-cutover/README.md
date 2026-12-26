# citytopofficial.com domain cutover — 2026-12-26 (WIB)

Same client VPS `80.43.2.76` (`vps.citytopofficial.id`), catalog cut over from
`demo-catalog.boardwallfloor.cloud` to **`https://citytopofficial.com`** after the domain was
approved. Live binary unchanged: `catalog 1650b54-phase3-20261224`, `webp=native`.

## What changed

- **Cloudflare:** created zone `citytopofficial.com` (`fd2d3cb79c94d97549795612414fd67a`), delegated
  NS at Rumahweb (`service_id 2145884`) from `nsid1..4.rumahweb.*` to
  `maxim.ns.cloudflare.com` / `rosalyn.ns.cloudflare.com`; zone active 2026-12-26 08:24 UTC.
  Proxied A records: `citytopofficial.com` and `www.citytopofficial.com` → `80.43.2.76`.
- **Cloudflare settings/rules:** SSL Full (strict), Always Use HTTPS on, min TLS 1.2, browser cache
  TTL 0; cache rules mirrored from the old zone for `citytopofficial.com` (clean public HTML 60 s +
  auto-purge, bypass htmx/cookie/admin/API/go/healthz/theme/sitemap/robots/favicon/query HTML,
  static/media 1 y); new zone-scoped Cache Purge API token stored in local secrets.
- **Origin TLS:** new Cloudflare Origin CA ECDSA cert (SAN `citytopofficial.com`,
  `www.citytopofficial.com`, `demo-catalog.boardwallfloor.cloud`; valid to 2041-12-22), installed to
  `/etc/caddy/certs/cloudflare-origin.{crt,key}`.
- **Ansible (`ansible/inventory/group_vars/all.yml`, `roles/catalog/templates/Caddyfile.j2`):**
  `catalog_hostname: citytopofficial.com`, `catalog_base_url: https://citytopofficial.com`,
  `catalog_demo_noindex: false`, new `cloudflare_zone_id` + token; `www.citytopofficial.com` and
  `demo-catalog.boardwallfloor.cloud` now 301 redirect to `https://citytopofficial.com` using the
  Origin CA cert (`tls: true` redirect option added to Caddyfile template); `boardwallfloor.cloud` /
  `www` keep their LinkedIn redirects; `80.43.2.76.sslip.io` redirects to the new domain.
- **Security check:** added `--noindex 1|0` (Auto: Ansible passes `catalog_demo_noindex`) and updated
  default base URL to `https://citytopofficial.com`, so public production domains verify absence of
  the demo `noindex` header.
- **Live data untouched:** 21 products / 5 categories / 85 product images / 71 settings (current
  client work in progress); 0 `P3SMOKE-*` rows after smoke cleanup.

## Verification

- **Deploy:** `ansible-playbook playbooks/site.yml` **PASS** (`demo_vps ok=41 changed=2 failed=0`,
  `localhost ok=2 failed=0`); live startup log `base_url=https://citytopofficial.com`,
  `version=1650b54-phase3-20261224`, `webp=native`; `catalog`, `caddy`, `litestream` active.
- **Security check:** `scripts/security-check.sh --base-url https://citytopofficial.com --noindex 0`
  → **108 passed / 0 failed / 0 warnings**, including Cloudflare edge headers, CSP/HSTS, admin auth
  gate, path traversal blocks, TLS 1.2/1.3 floor, B2 privacy, security regression tests.
  (Local DNS stub is currently unable to resolve new domains; verification used a curl config with
  `--resolve` pinned to the Cloudflare edge IP and a Node `dns.lookup` map, both temporary.)
- **Routing/edge:** `https://citytopofficial.com/healthz` 200 (canonical/OG/og:url/sitemap point to
  `https://citytopofficial.com`), `www.citytopofficial.com` → 301 apex,
  `demo-catalog.boardwallfloor.cloud` → 301 `https://citytopofficial.com/...`, robots.txt allows
  public pages + disallows admin/go/api, no `X-Robots-Tag: noindex`.
- **Live smoke** on the new domain (`scripts/live-phase3-smoke.mjs --category Sparepart`): **PASS** —
  preview auto-batch notice, single Apply job 89, live `Batch 1/1`, 2 created / 0 errors, cleanup
  deleted both temp products (0 remaining); primary `-og.jpg` 200 JPEG, non-primary `-og.jpg` 404,
  `-1200.webp` 200. Raw: [`raw/live-cutover-smoke.json`](raw/live-cutover-smoke.json).
- **Cache purge hook:** catalog log `cachepurge: purged public html urls=30 attempt=1` for new zone
  on smoke import/delete; both old and new zones purged after cutover.

## Notes / follow-ups

- Client content/branding (store name still “Toko Meracle” in title) and B2 backup prefix (`demo`)
  were left untouched; update via `/admin/pengaturan` and per-client B2 prefixes when finalizing the
  tenant.
- Local workstation Wi-Fi DNS (systemd-resolved → 1.1.1.1) timed out for new lookups during this
  session; tests used temporary `resolve`/DNS map overrides. Fix the workstation network DNS before
  relying on the Ansible post-task security check without `CURL_HOME`.
