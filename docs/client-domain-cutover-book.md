# Client Domain Cutover Book

**Use this whenever the user asks to cut over / change a client's domain** (e.g. "the domain is a go,
change it to `<domain>`"). Target: **10–15 minutes wall-clock**, mostly waiting for DNS delegation.
Do not rediscover the steps below by trial and error.

Related: [`client-vps-deployment.md`](client-vps-deployment.md) (how the VPS is deployed and how
clients are separated) and [`load-tests/2026-12-26-citytop-cutover/README.md`](load-tests/2026-12-26-citytop-cutover/README.md)
(worked example).

---

## 0. Golden rules

1. **Read the inputs and state them before acting** (apex domain, VPS IP, old domain behavior, public
   indexable vs demo noindex, keep/rename backups/branding).
2. **Never print secrets/tokens/private keys.** Store in `~/.config/catalog/secrets/` (0600), temp
   copies in a 0700 dir, delete temp copies afterward.
3. **Cloudflare 1.1.1.1 caches the OLD nameserver delegation for a newly delegated domain.** Do not
   query the new domain through `1.1.1.1` before NS change; it may return `SERVFAIL / EDE 22` for a
   long TTL. Use `dns.google` to verify delegation.
4. **Do not run the full Ansible playbook twice** because of a post-check mismatch. Pre-check the
   security-check script flags and local resolver before deploying.
5. **Cloudflare Origin CA creation only works after the zone is `active`** (pending returns code
   1010). Create the zone and change NS first, then do all other prep while waiting.
6. One VPS = one client site. Keep the same DB/media/binary; do not reseed or wipe content.
7. If a line fails, stop and apply the matching troubleshooting entry in §8 instead of improvising.

---

## 1. Inputs to confirm / discover (1 min)

| Input | Example (`citytopofficial.com`, 2026-12-26) |
| :--- | :--- |
| New apex domain | `citytopofficial.com` |
| `www` policy | Redirect `www` → apex (301) |
| Old demo domain policy | `demo-catalog.boardwallfloor.cloud` → 301 new apex |
| Personal/unrelated redirects | Keep owner redirects (e.g. `boardwallfloor.cloud` → LinkedIn) |
| Indexable? | Public client = `catalog_demo_noindex: false` |
| VPS IP / SSH | `80.43.2.76`, root, `~/.ssh/id_ed25519_vps_citytop` |
| Cloudflare account | `feefeaaaa0d3d31549d29b1bbcb7ed08` |
| Registrar / panel | Rumahweb (domain service_id looked up via API; citytop = `2145884`) |
| Current live version | `catalog 1650b54-phase3-20261224` |
| Branding/data/backups | Leave untouched unless user explicitly asks; document what remains |

Quick preflight:
```bash
cd /home/boardwallfloor/project/ptl
git status --short            # note/pre serve other sessions' uncommitted docs; don't overwrite them
pgrep -af ansible-playbook || true   # ensure no deploy running concurrently
ssh -i ~/.ssh/id_ed25519_vps_citytop root@80.43.2.76 \
  'hostname; systemctl is-active catalog caddy litestream; sqlite3 /var/lib/catalog/catalog.db "select count(*) from products; select count(*) from categories; select count(*) from product_images; select name from categories order by id;"'
```
Check old site is healthy and record current counts (for post-cutover `untouched` verification).
Query the new domain resolver using **Google DoH**, not 1.1.1.1:
```bash
curl -sS 'https://dns.google/resolve?name=<domain>&type=NS'
```

---

## 2. Create Cloudflare zone + delegate NS FIRST (starts the ~5–15 min clock)

### 2.1 Cloudflare zone
Via Cloudflare MCP (`execute`):
```js
const z = await tools.cloudflare.zones_create({
  body: { account: { id: "feefeaaaa0d3d31549d29b1bbcb7ed08" }, name: "<domain>", type: "full" }
});
// record result.id and result.name_servers (usually maxim.ns.cloudflare.com + rosalyn.ns.cloudflare.com)
```
It will be `status: pending`. Immediately create proxied A records (works while pending):
```js
const zone = "<new-zone-id>";
const mk = (name) => tools.cloudflare.dns_records_create({
  path: { zone_id: zone },
  body: { type: "A", name, content: "80.43.2.76", proxied: true, ttl: 1, comment: "catalog origin (Cloudflare proxy)" }
});
await mk("<apex>"); await mk("www.<apex>");
```

### 2.2 Rumahweb nameserver update (exact-UA API)

**Critical:** the clientzone API returns `401 {"message":"Gagal, token tidak valid"}` for a valid JWT
if the `User-Agent` does not exactly match the Firefox browser that logged in. Always send the exact
Firefox UA from step 1. Only then debug cookies/token.

Extract session state **without printing** (Firefox profile path may vary; find with
`ls ~/.config/mozilla/firefox`):
```bash
FF=/home/boardwallfloor/.config/mozilla/firefox/16ghq6z4.default-release
rm -rf /tmp/opencode/ffcopy && mkdir -p /tmp/opencode/ffcopy && chmod 700 /tmp/opencode/ffcopy
cp "$FF"/cookies.sqlite* /tmp/opencode/ffcopy/
cp "$FF/storage/default/https+++new.clientzone.rumahweb.com^userContextId=2/ls/data.sqlite"* /tmp/opencode/ffcopy/
python3 - <<'PY'
import sqlite3, pathlib, os
base='/tmp/opencode/ffcopy'
con=sqlite3.connect(base+'/cookies.sqlite')
row=con.execute("select value from moz_cookies where host='restapi.clientzone.rumahweb.com' and name='ci_session' order by lastAccessed desc limit 1").fetchone()
assert row, 'no ci_session — refresh/login in Firefox first'
pathlib.Path('/tmp/opencode/rw-cookie.txt').write_text(row[0]); os.chmod('/tmp/opencode/rw-cookie.txt',0o600)
con.close()
con=sqlite3.connect(base+'/data.sqlite')
blob=con.execute("select value from data where key='rwtoken'").fetchone()[0]
s=blob.decode('utf-8').strip('\x00')   # UTF-8, NOT UTF-16LE, even if conversion_type=1
pathlib.Path('/tmp/opencode/rw-token.txt').write_text(s); os.chmod('/tmp/opencode/rw-token.txt',0o600)
print('token chars',len(s),'dots',s.count('.'))
con.close()
PY
```
Then run with the exact browser UA:
```bash
FFMAJOR=$(firefox --version | grep -oE '[0-9]+' | head -1)
UA="Mozilla/5.0 (X11; Linux x86_64; rv:${FFMAJOR}.0) Gecko/20100101 Firefox/${FFMAJOR}.0"
TOKEN="$(cat /tmp/opencode/rw-token.txt)"
COOKIE="ci_session=$(cat /tmp/opencode/rw-cookie.txt)"
curl -sS --max-time 25 -H "Authorization: Bearer $TOKEN" -H "Cookie: $COOKIE" \
  -H "User-Agent: $UA" -H 'Accept: application/json' \
  -H 'Origin: https://new.clientzone.rumahweb.com' \
  -H 'Referer: https://new.clientzone.rumahweb.com/product/domain' \
  'https://restapi.clientzone.rumahweb.com/product/domain/index' > /tmp/opencode/rw-domains.json
```
Find `service_id` for the domain in `rw-domains.json` (`data.service.record[].id/domain`), then:
```bash
curl -sS --max-time 30 -X POST -H "Authorization: Bearer $TOKEN" -H "Cookie: $COOKIE" \
  -H "User-Agent: $UA" -H 'Accept: application/json, text/plain, */*' \
  -H 'Content-Type: application/json' \
  -H 'Origin: https://new.clientzone.rumahweb.com' \
  -H "Referer: https://new.clientzone.rumahweb.com/product/domain/<service_id>" \
  --data '{"ns1":"maxim.ns.cloudflare.com","ns2":"rosalyn.ns.cloudflare.com","ns3":"","ns4":"","ns5":""}' \
  'https://restapi.clientzone.rumahweb.com/product/domain/nameserver/<service_id>'
```
Expect `{"code":200,"message":"Success",...}`. Verify `whois <domain> | grep -i 'Name Server'` shows
Cloudflare NS. If the user had to refresh/re-login Firefox, re-copy `cookies.sqlite*` and `data.sqlite`
and retry once. If API still fails after exact UA + fresh copy, ask the user to set the two
nameservers in the Rumahweb panel manually; do not loop shell variations.

**Stop polling now.** Do §3 while delegation propagates.

---

## 3. While zone is pending: prepare everything once (no live impact)

### 3.1 Generate new Origin CA key + CSR (multi-SAN)
SANs must include **every hostname Caddy serves through Cloudflare**: new apex, `www` if redirected,
and the old demo host if it redirects on the same origin cert.
```bash
B=/tmp/opencode/cutover-secrets
rm -rf "$B"; mkdir -p "$B"; chmod 700 "$B"
cp -p ~/.config/catalog/secrets/CLOUDFLARE_ORIGIN_CERT "$B/old-origin.crt"
cp -p ~/.config/catalog/secrets/CLOUDFLARE_ORIGIN_KEY  "$B/old-origin.key"
cp -p ~/.config/catalog/secrets/CLOUDFLARE_CACHE_PURGE_TOKEN "$B/old-purge-token"
openssl ecparam -name prime256v1 -genkey -noout -out "$B/new-origin.key"; chmod 600 "$B/new-origin.key"
openssl req -new -key "$B/new-origin.key" -subj "/CN=<apex>" \
  -addext "subjectAltName=DNS:<apex>,DNS:www.<apex>,DNS:<old-demo-host>" \
  -out "$B/new-origin.csr"
```

### 3.2 Update Ansible vars + check templates (repo edit, deploy later)
In `online-catalog-template/ansible/inventory/group_vars/all.yml`:
```yaml
catalog_hostname: "<apex>"
catalog_base_url: "https://{{ catalog_hostname }}"
catalog_alias_hostnames: []
catalog_redirects:
  - host: "www.<apex>"
    target: "https://{{ catalog_hostname }}{uri}"
    tls: true
  - host: "<old-demo-host>"
    target: "https://{{ catalog_hostname }}{uri}"
    tls: true
  # keep owner/personal redirects unchanged
  - host: "80.43.2.76.sslip.io"
    target: "https://{{ catalog_hostname }}{uri}"
catalog_demo_noindex: false        # true only for a test/demo-only site
cloudflare_zone_id: "<new-zone-id>"
catalog_version: "<current-live-version>"
```
Confirm `online-catalog-template/ansible/roles/catalog/templates/Caddyfile.j2` supports `redirect.tls` (adds `tls` for
Cloudflare-proxied redirect blocks) and aliases under proxy; `online-catalog-template/scripts/security-check.sh` supports
`--noindex 0|1` and `online-catalog-template/ansible/playbooks/site.yml` passes `catalog_demo_noindex`.

### 3.3 Pre-check existing live data / smoke inputs
- List live categories (`select name from categories`) and pick one for the smoke test; **never
  assume `Alat Dapur`** exists.
- Confirm chosen image URLs exist (`/media/...-1200.webp`).
- Check settings/products do not contain the old domain (`select count(*) from settings where value
  like '%<old-host>%'`), expected 0.

### 3.4 Pre-check local DNS for the new domain before Ansible
Systemd-resolved/Wi-Fi DNS may fail for new domains (`resolvectl query <apex>` → `SERVFAIL` or
timeout). Fix network DNS if possible. For one-off verification/Ansible post-check, a temporary curl
config works: create 0700 dir `/tmp/opencode/curlhome/.curlrc` with
`resolve = "<apex>:443:<Cloudflare-edge-IP>"`, `<apex>:80:...`, `www.<apex>:443...` (get edge IP via
`https://dns.google/resolve?name=<apex>&type=A`). Prefix `CURL_HOME=/tmp/opencode/curlhome` for
Ansible/security-check. For Node scripts, create a small `NODE_OPTIONS=--require` preload that
overrides `dns.lookup`/`dns.promises.lookup` for the new hostnames; delete both temp overrides after.
Never rely on `1.1.1.1` for this check (stale NS cache).

### 3.5 Prepare Cloudflare cache rules payload
Mirror the 5 catalog rules from the old zone (`tools.cloudflare.rulesets_get` old ruleset
`98c42dd5d4aa4370abeae0274799d3b7`), changing every expression host to `http.host eq "<apex>"`:
1. clean HTML (`/`, `/produk`, `/p/*`, `/c/*`, empty query): `cache:true`, edge TTL 60 override,
   browser TTL respect origin, description auto-purge note
2. bypass htmx (`hx-request`, `hx-history-restore-request`) or `catalog_session` cookie
3. bypass `/admin`, `/api/`, `/go/`, `/healthz`, `/theme.css`, `/sitemap.xml`, `/robots.txt`,
   `/favicon.ico`, `/favicon.svg`
4. bypass HTML paths with non-empty query string
5. cache `/static/*` + `/media/*`: `cache:true`, edge TTL 31536000 override, browser respect origin
Order matters: later matching rule wins; keep this order.

---

## 4. Once zone is active (check `zones_get.status == active`)

Run these in order:
1. **Origin CA cert**:
   `tools.cloudflare.ssl_originCaCertificates_create({body:{csr, hostnames:[apex,"www."+apex,oldDemo], request_type:"origin-ecc", requested_validity:5475}})`
   → write `result.certificate` with `tools.write` to `$B/new-origin.crt` (mode 600), verify
   `openssl x509 -noout -subject -dates -ext subjectAltName`.
2. **Purge token**:
   `tools.cloudflare.accounts_tokens_create` path account `feefeaaaa0d3d31549d29b1bbcb7ed08`, body:
   name `catalog-<apex>-zone-cache-purge-<date>`, `expires_on` +1 year, policy effect allow,
   permission group `e17beae8b8cb423a99b1730f21238bed` (Cache Purge), resources
   `{ "com.cloudflare.api.account.zone.<new-zone-id>": "*" }`. Write `result.value` via `tools.write`
   to `$B/new-purge-token` (mode 600); return only id/name/length (never print the token).
3. **Install secrets** (copy over local store, chmod 600):
   `$B/new-origin.crt` → `~/.config/catalog/secrets/CLOUDFLARE_ORIGIN_CERT`;
   key → `..._KEY`; token → `..._CACHE_PURGE_TOKEN`.
4. **Zone settings** via `zones_settings_edit`:
   `ssl=strict`, `always_use_https=on`, `min_tls_version=1.2`, `browser_cache_ttl=0`.
5. **Cache ruleset** via `rulesets_create`: path zones/<new-zone-id>, phase
   `http_request_cache_settings`, name `Catalog CDN cache rules`, the 5 rules from §3.5.
6. **DNS records** ensure apex + www A proxied → `80.43.2.76` exist.

---

## 5. Deploy exactly once

```bash
cd /home/boardwallfloor/project/ptl/ansible
CURL_HOME=/tmp/opencode/curlhome \
  ansible-playbook playbooks/site.yml \
  -e catalog_rebuild=true \
  -e catalog_version=<current-live-version>
```
(Use `CURL_HOME` only if local DNS is broken; otherwise omit.) Expect:
`demo_vps ok=4x changed=... failed=0`, post-task `security-check` passes.
The playbook renders `catalog.env.j2` (`APP_BASE_URL`, `CF_ZONE_ID`, `CF_API_TOKEN`), installs
cert/key, renders Caddyfile, restarts `catalog`/`caddy`. Do **not** wipe DB/media or reseed.

If post-check alone failed on public HTTPS/noindex: fix flags/resolver and run
`online-catalog-template/scripts/security-check.sh --base-url https://<apex> --noindex 0` manually; do not rerun the whole
playbook unless a deployment task changed/failed.

Populate old + new zone caches with `tools.cloudflare.cache_purge({body:{purge_everything:true}})` on
both zone ids.

---

## 6. Verify (use deployed target; ~3 min)

1. **DNS**: `dns.google` / `dns.sb` / NextDNS return Cloudflare A records + new NS. Ignore a stale
   `1.1.1.1` `SERVFAIL/EDE22` until cache expires.
2. **VPS**: `catalog`/`caddy`/`litestream` active; startup log
   `base_url=https://<apex>` + `webp=native` + version; `catalog.env` shows new base/zone/purge.
3. **Security check**: `CURL_HOME=... ./online-catalog-template/scripts/security-check.sh --base-url https://<apex> --noindex 0`
   → `SECURITY CHECK PASSED` (**108** checks at time of writing).
4. **HTTP/SEO**:
   `curl --resolve <apex>:443:<edge-ip> https://<apex>/` → 200, canonical/og:url/og:image/sitemap use
   new apex, no `X-Robots-Tag: noindex`, `cf-ray` present; `www` → 301 apex; old demo → 301 new +
   path preserved; old personal redirects unchanged; origin Caddy SNI check with `-k` if needed.
5. **Live smoke** (never hardcode old demo data):
   ```bash
   NODE_OPTIONS='--require /tmp/opencode/node-dns-map.cjs' \
   BENCH_ADMIN_EMAIL="$(./scripts/credentials.sh get DEMO_ADMIN_EMAIL)" \
   BENCH_ADMIN_PASSWORD="$(./scripts/credentials.sh get DEMO_ADMIN_PASSWORD)" \
   node online-catalog-template/scripts/live-phase3-smoke.mjs --base-url https://<apex> --category <existing-category> \
     --image-url https://<apex>/media/<existing-base>-1200.webp \
     --image-url2 https://<apex>/media/<another-base>-1200.webp \
     --out docs/load-tests/<date>-<client>-cutover/raw/live-cutover-smoke.json
   ```
   Expect PASS, created/errors correct, cleanup `remainingProducts: 0`, primary OG 200 JPEG, non-primary
   OG 404.
6. **Cache purge hook**: `journalctl -u catalog -n 120 --no-pager | grep cachepurge` should show
   `cachepurge: purged public html urls=...` for new zone after smoke import/delete.
7. **Cleanup/data**: 0 `P3SMOKE-%` rows, smoke media files gone, product/category/image/settings counts
   equal preflight (user content may change concurrently — verify by our own prefix, not fixed seed counts).

---

## 7. Finish (docs + cleanup)

- Save evidence: `docs/load-tests/<date>-<client>-cutover/README.md` + `raw/live-cutover-smoke.json`.
- Update `docs/client-vps-deployment.md` current-tenant table (live domain, zone id, old-domain
  redirect, cert/zone status, current counts note).
- Update `docs/history/<date>.md` (cutover facts/verification) and `docs/LESSONS.md` if anything new.
- Commit only your files; **do not overwrite other sessions' uncommitted AGENTS/docs changes**:
  stage explicit paths and `git push origin main`. Report untouched items (branding/content, admin
  password, B2 backup prefix, `noindex` policy, old Cloudflare zone disposition) to the user.
- Delete temp files: `$B` (old/new keys, cert, token, CSR), `/tmp/opencode/rw-*`, Firefox cookie/LS
  copies, `CURL_HOME`/`node-dns-map` overrides, CSRF/session debug files. Never leave secrets in /tmp.

---

## 8. Troubleshooting (stop and match)

| Symptom | Cause / fix |
| :--- | :--- |
| Rumahweb API `401 token tidak valid` | Wrong **User-Agent**. Use exact Firefox UA (`firefox --version`). Also ensure token decoded UTF-8, and copied cookies.sqlite including `-wal`; refresh panel if needed. |
| `ssl_originCaCertificates_create` error 1010 | Zone is still `pending`; wait until `zones_get.status=active`. |
| `1.1.1.1` / Cloudflare DoH: `SERVFAIL EDE 22 No Reachable Authority` while Google DoH works | Stale pre-delegation NS cached at 1.1.1.1. Do not diagnose site. Use Google/NextDNS; wait cache TTL. Avoid querying 1.1.1.1 before delegation. |
| Local `curl` `Could not resolve host`, security check `status 000000` | Workstation DNS broken/stale. Check `resolvectl query <apex>`. Use temporary curl resolve/Node DNS map or fix DNS; don't change VPS. |
| `security-check` fails `x-robots-tag missing noindex` on public client | Pass `--noindex 0` / ensure `site.yml` renders env var from `catalog_demo_noindex`; already wired. |
| Smoke `preview payload missing` / validation `kategori tidak ditemukan` | Live category names changed. Query `categories` and pass `--category <existing>`; inspect saved preview error if needed. |
| Caddy origin cert untrusted in local curl | Expected for Cloudflare Origin CA; use `-k` on VPS loopback or test via Cloudflare edge. |
| Redirect host TLS fails through Cloudflare | Cert SAN missing that host or `Caddyfile.j2` redirect lacks `tls: true`; include old demo/www in Origin CA hostnames + `tls: true`. |
| Cleanup `remainingProducts > 0` | Ensure form posts repeated `ids` values (`URLSearchParams.append` per ID), not comma string; smoke script fixed. |
| Ansible rerun shows UFW/swap changed | Idempotency noise; verify services/security check; not a cutover failure. |

---

## 9. Worked example (2026-12-26, do not reuse IDs)

- New domain `citytopofficial.com`, old `demo-catalog.boardwallfloor.cloud`, VPS `80.43.2.76`.
- Cloudflare zone `fd2d3cb79c94d97549795612414fd67a`, NS `maxim`/`rosalyn.ns.cloudflare.com`,
  zone active 08:24 UTC; Rumahweb service_id `2145884`; cache ruleset `3503cfb0f4ba422d9381708d1063c088`.
- Origin CA SANs: `citytopofficial.com`, `www.citytopofficial.com`, `demo-catalog.boardwallfloor.cloud`;
  purge token name `catalog-citytopofficial-zone-cache-purge-20261226`.
- Result: security 108/108, live smoke PASS (job 89, cleanup 0), `cachepurge urls=30`, data intact
  (21 products / 5 categories / 85 images / 71 settings at cutover), commit `cd237d2`.
- Left for user: site branding/content still “Toko Meracle”, B2 backup prefix `demo`.
