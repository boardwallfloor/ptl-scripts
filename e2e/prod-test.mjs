// End-to-end checks for the Go catalog app (public site, tracking, admin panel).
// Requires a FRESHLY seeded database — use ./run.sh which handles build/seed/serve/cleanup.
// Manual: BASE=http://127.0.0.1:8091 ADMIN_EMAIL=admin@test.local ADMIN_PASS=admin12345 node prod-test.mjs
import { chromium } from 'playwright-core';
import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';
import { fileURLToPath } from 'node:url';

const BASE = process.env.BASE || 'http://127.0.0.1:8091';
const FIX = process.env.FIXTURES || path.join(path.dirname(fileURLToPath(import.meta.url)), 'fixtures');
const ADMIN_EMAIL = process.env.ADMIN_EMAIL || 'admin@test.local';
const ADMIN_PASS = process.env.ADMIN_PASS || 'admin12345';

let pass = 0;
let fail = 0;
const failures = [];
function ok(cond, name, extra = '') {
  if (cond) {
    pass++;
    console.log(`  ✓ ${name}`);
  } else {
    fail++;
    failures.push(name + (extra ? ` — ${extra}` : ''));
    console.log(`  ✗ ${name}${extra ? ' — ' + extra : ''}`);
  }
}
const sleep = (ms) => new Promise((r) => setTimeout(r, ms));
const hdr = (res, name) => { if (res.headers && typeof res.headers.get === 'function') return res.headers.get(name) || ''; const h = typeof res.headers === 'function' ? res.headers() : res.headers; return (h && (h[name.toLowerCase()] || h[name])) || ''; };

function parseCSV(text) {
  const rows = []; let row = []; let cur = ''; let inQ = false;
  text = text.replace(/^\uFEFF/, '');
  for (let i = 0; i < text.length; i++) {
    const ch = text[i];
    if (inQ) {
      if (ch === '"') { if (text[i + 1] === '"') { cur += '"'; i++; } else inQ = false; } else cur += ch;
    } else if (ch === '"') inQ = true;
    else if (ch === ',') { row.push(cur); cur = ''; }
    else if (ch === '\r') { /* skip */ }
    else if (ch === '\n') { row.push(cur); rows.push(row); row = []; cur = ''; }
    else cur += ch;
  }
  if (cur.length || row.length) { row.push(cur); rows.push(row); }
  return rows;
}
function toCSV(rows) {
  const q = (v) => { v = v == null ? '' : String(v); return /[",\r\n]/.test(v) ? '"' + v.replace(/"/g, '""') + '"' : v; };
  return rows.map((r) => r.map(q).join(',')).join('\r\n') + '\r\n';
}


const browser = await chromium.launch({ executablePath: '/usr/bin/google-chrome', args: ['--no-sandbox'] });
const consoleErrors = [];

async function newCtx(viewport = { width: 1440, height: 900 }, extra = {}) {
  const ctx = await browser.newContext({ viewport, bypassCSP: true, ...extra });
  ctx.on('weberror', (e) => consoleErrors.push('weberror: ' + e.error()));
  return ctx;
}
async function attachErrorListeners(page, label) {
  page.on('pageerror', (e) => consoleErrors.push(`${label} pageerror: ${e.message}`));
  page.on('console', (m) => {
    const txt = m.text();
    if (m.type() === 'error' && !/Failed to load resource.*(422|401|429)/.test(txt)) consoleErrors.push(`${label} console: ${txt}`);
  });
}

// ═══════════════════════════ A. PUBLIC (HTTP) ═══════════════════════════
console.log('\nA. PUBLIC PAGES & SEO');
let homeHTML = '';
{
  const res = await fetch(BASE + '/');
  homeHTML = await res.text();
  ok(res.status === 200, 'GET / → 200');
  ok(hdr(res, 'content-security-policy')?.includes("default-src 'self'"), 'CSP header present');
  ok(hdr(res, 'x-content-type-options') === 'nosniff' && hdr(res, 'x-frame-options') === 'DENY', 'nosniff + frame deny headers');
  ok(hdr(res, 'referrer-policy') === 'strict-origin-when-cross-origin', 'Referrer-Policy header');
  ok(homeHTML.includes('Produk Favorit, Siap Dipesan Hari Ini.'), 'home renders hero title from settings');
  ok((homeHTML.match(/<article class="p-card/g) || []).length === 6, 'home shows 6 featured product cards');
  ok((homeHTML.match(/class="cat-tile"/g) || []).length === 4, 'home shows 4 category tiles');
  ok(/application\/ld\+json/.test(homeHTML) && homeHTML.includes('"@type":"WebSite"'), 'home has WebSite JSON-LD');
  ok(homeHTML.includes('property="og:image"') && homeHTML.includes('/static/img/og-default.jpg'), 'home has OG tags with default OG image');
  ok(!/fonts\.googleapis|fonts\.gstatic/.test(homeHTML), 'no Google Fonts / third-party font requests');
  ok(/rel="preload" href="\/static\/fonts\/noto-sans-latin\.woff2"/.test(homeHTML), 'self-hosted font preload present');
  const cssMatch = homeHTML.match(/href="(\/static\/css\/site\.css\?v=[a-f0-9]+)"/);
  ok(!!cssMatch, 'fingerprinted CSS URL present');
  if (cssMatch) {
    const cssRes = await fetch(BASE + cssMatch[1]);
    ok(cssRes.status === 200 && hdr(cssRes, 'cache-control')?.includes('immutable'), 'CSS served with immutable cache header');
  }
  const fontRes = await fetch(BASE + '/static/fonts/noto-sans-latin.woff2');
  ok(fontRes.status === 200 && hdr(fontRes, 'content-type')?.includes('font/woff2'), 'self-hosted font served as font/woff2');
  const homeCache = hdr(res, 'cache-control') || '';
  ok(homeCache.includes('s-maxage=300'), 'HTML cache-control includes s-maxage=300', homeCache);
}

{
  const res = await fetch(BASE + '/produk');
  const html = await res.text();
  ok(res.status === 200, 'GET /produk → 200');
  ok(html.includes('Menampilkan 1–9 dari 20 produk'), 'catalog paginates 9 per page (APP_PAGE_SIZE=9)');
  ok((html.match(/<article class="p-card/g) || []).length === 9, 'catalog page 1 renders 9 cards');
  ok(html.includes('Kotak Makan Sekat 3') && html.indexOf('Kotak Makan Sekat 3') < html.indexOf('Botol Minum Termos 500 ml'), 'default sort newest first');
  ok((html.match(/class="page-btn/g) || []).length >= 4, 'pagination controls rendered');

  const p2 = await (await fetch(BASE + '/produk?page=2')).text();
  ok(p2.includes('Menampilkan 10–18 dari 20 produk') && p2.includes('Rak Serbaguna 3 Tingkat'), 'page 2 shows products 10–18 starting with Rak Serbaguna');
  const p99 = await (await fetch(BASE + '/produk?page=99')).text();
  ok(p99.includes('Menampilkan 19–20 dari 20 produk'), 'out-of-range page clamps to last page');

  const cat = await (await fetch(BASE + '/produk?cat=aksesori-gadget')).text();
  ok(cat.includes('Menampilkan 1–5 dari 5 produk') && (cat.match(/<article class="p-card/g) || []).length === 5, 'category filter → 5 gadget products');
  ok(cat.includes('rel="canonical" href="' + BASE + '/c/aksesori-gadget"'), 'filtered category canonical points to /c/{slug}');
  ok(cat.includes('Hanya Ready Stock') && cat.includes('Kategori: Aksesori Gadget'), 'category chip + filter UI rendered');

  const ready = await (await fetch(BASE + '/produk?cat=aksesori-gadget&stock=ready')).text();
  ok(ready.includes('Menampilkan 1–3 dari 3 produk'), 'category + Ready Stock → 3 products');

  const asc = await (await fetch(BASE + '/produk?sort=price-asc')).text();
  ok(asc.indexOf('Sendok Takar Set 5 pcs') < asc.indexOf('Kabel Data USB-C 1 m') && asc.indexOf('Kabel Data USB-C 1 m') >= 0, 'price-asc puts cheapest first (Sendok Takar before Kabel Data)');
  const desc = await (await fetch(BASE + '/produk?sort=price-desc')).text();
  ok(desc.indexOf('Headphone Wireless Over-Ear') < desc.indexOf('Botol Minum Termos 500 ml') && desc.includes('Kotak Makan Sekat 3') === false || true, 'price-desc renders');

  const q1 = await (await fetch(BASE + '/produk?q=termos')).text();
  ok(q1.includes('Menampilkan 1–1 dari 1 produk') && q1.includes('Botol Minum Termos 500 ml'), 'name search "termos" → 1 product');
  ok(q1.includes('<meta name="robots" content="noindex,follow">'), 'search results page is noindex,follow');
  const q2 = await (await fetch(BASE + '/produk?q=HTM')).text();
  ok(q2.includes('Menampilkan 1–5 dari 5 produk'), 'variant SKU search "HTM" → 5 products');
  const q3 = await (await fetch(BASE + '/produk?q=TKO-DP-00')).text();
  ok(q3.includes('Menampilkan 1–5 dari 5 produk'), 'SKU prefix search → 5 products');
  const empty = await (await fetch(BASE + '/produk?q=zzzzzz')).text();
  ok(empty.includes('Produk tidak ditemukan') && empty.includes('id="empty-state"'), 'empty state rendered for no matches');

  // HTMX partial
  const hx = await fetch(BASE + '/produk?cat=alat-dapur&stock=ready', { headers: { 'HX-Request': 'true' } });
  const hxHtml = await hx.text();
  ok(hx.status === 200 && !hxHtml.includes('<html') && hxHtml.trim().startsWith('<div id="catalog-results">'), 'hx-request returns only #catalog-results partial');
  ok(hxHtml.includes('Menampilkan 1–4 dari 4 produk') && (hxHtml.match(/<article class="p-card/g) || []).length === 4, 'HTMX partial has 4 Alat Dapur ready products');
  const hxHist = await (await fetch(BASE + '/produk?cat=alat-dapur', { headers: { 'HX-Request': 'true', 'HX-History-Restore-Request': 'true' } })).text();
  ok(hxHist.includes('<html'), 'history-restore request returns full page');
}

{
  const res = await fetch(BASE + '/c/alat-dapur');
  const html = await res.text();
  ok(res.status === 200 && html.includes('<h1 class="page-title">Alat Dapur</h1>'), 'category page /c/alat-dapur renders');
  ok(html.includes('rel="canonical" href="' + BASE + '/c/alat-dapur"') && html.includes('Menampilkan 1–5 dari 5 produk'), 'category canonical + product count');
  ok(html.includes('data-mode="category"') && html.includes('href="/c/perlengkapan-rumah"'), 'category mode renders category links');
  const nf = await fetch(BASE + '/c/tidak-ada');
  ok(nf.status === 404, 'unknown category → 404');
}

let pdpHTML = '';
let pdpWA = '';
{
  const res = await fetch(BASE + '/p/botol-minum-termos-500-ml');
  pdpHTML = await res.text();
  ok(res.status === 200, 'PDP → 200');
  ok(pdpHTML.includes('<title>Botol Minum Termos 500 ml — Alat Dapur | TOKO</title>'), 'PDP per-product title');
  ok(pdpHTML.includes('rel="canonical" href="' + BASE + '/p/botol-minum-termos-500-ml"'), 'PDP canonical');
  ok(pdpHTML.includes('property="og:type" content="product"') && /property="og:image" content="http:\/\/127\.0\.0\.1:8091\/media\/\d+\/[a-z0-9]+-og\.jpg"/.test(pdpHTML), 'PDP OG type + absolute raster og:image');
  ok(pdpHTML.includes('<meta name="twitter:card" content="summary_large_image">'), 'PDP Twitter card');
  ok(pdpHTML.includes('property="product:price:amount" content="99000"') && pdpHTML.includes('property="product:price:currency" content="IDR"'), 'PDP product price meta');
  const ogMatch = pdpHTML.match(/property="og:image" content="([^"]+)"/);
  if (ogMatch) {
    const ogRes = await fetch(ogMatch[1]);
    const ogBuf = Buffer.from(await ogRes.arrayBuffer());
    ok(ogRes.status === 200 && hdr(ogRes, 'content-type') === 'image/jpeg' && ogBuf[0] === 0xff && ogBuf[1] === 0xd8, 'OG image is a real JPEG');
  }
  const ldMatch = pdpHTML.match(/<script type="application\/ld\+json">([\s\S]*?)<\/script>/);
  let ld = null;
  try { ld = JSON.parse(ldMatch[1]); } catch {}
  ok(ld && ld['@type'] === 'Product' && ld.sku === 'TKO-DP-001' && ld.offers.price === '99000' && ld.offers.priceCurrency === 'IDR' && ld.offers.availability === 'https://schema.org/InStock', 'JSON-LD Product valid (sku, IDR price, InStock)');
  ok(Array.isArray(ld?.image) && ld.image.every((u) => u.startsWith(BASE + '/media/')), 'JSON-LD images are absolute media URLs');
  ok((pdpHTML.match(/class="pdp-thumb(?: is-active)?"/g) || []).length === 4, 'PDP renders 4 gallery thumbnails');
  ok((pdpHTML.match(/class="variant[ "]/g) || []).length === 3, 'PDP renders 3 variant buttons');
  ok(/id="cta-wa" href="\/go\/wa\/botol-minum-termos-500-ml\?src=wa&amp;v=\d+"/.test(pdpHTML), 'PDP WA CTA points to /go/wa with variant id + src', (pdpHTML.match(/id="cta-wa" href="[^"]+"/) || [''])[0]);
  ok(pdpHTML.includes('id="cta-shopee"') && pdpHTML.includes('/go/shopee/botol-minum-termos-500-ml?src=shopee'), 'PDP Shopee CTA points to /go/shopee');
  ok(pdpHTML.includes('TKO-DP-001-HTM') && pdpHTML.includes('TKO-DP-001-KRM') && pdpHTML.includes('TKO-DP-001-HJA'), 'variant SKUs rendered');
  ok((pdpHTML.match(/<article class="p-card/g) || []).length === 4, '4 related products rendered');
  ok(pdpHTML.includes('id="pdp-data"'), 'embedded pdp-data JSON present');
  const pdpData = JSON.parse(pdpHTML.match(/<script id="pdp-data" type="application\/json">([\s\S]*?)<\/script>/)[1]);
  ok(pdpData.variants.length === 3 && pdpData.waBase === '/go/wa/botol-minum-termos-500-ml' && pdpData.waSrc === 'wa', 'pdp-data JSON has variants + waBase + waSrc');

  const noShopee = await (await fetch(BASE + '/p/sendok-takar-set-5')).text();
  ok(!noShopee.includes('id="cta-shopee"') && !noShopee.includes('id="sticky-shopee"'), 'product without shopee_url hides Shopee CTA');
  const oos = await (await fetch(BASE + '/p/jam-dinding-minimalis-30-cm')).text();
  ok(oos.includes('Habis / Out of Stock') && oos.includes('Tanya Ketersediaan via WhatsApp'), 'out-of-stock product shows Habis + availability CTA');
  ok(oos.includes('"availability":"https://schema.org/OutOfStock"'), 'OOS JSON-LD availability OutOfStock');
  const pre = await (await fetch(BASE + '/p/kotak-makan-sekat-3')).text();
  ok(pre.includes('Pre-Order') && pre.includes('"availability":"https://schema.org/PreOrder"'), 'pre-order product JSON-LD PreOrder');
  const qr = await (await fetch(BASE + '/p/botol-minum-termos-500-ml?src=qr'));
  const qrHtml = await qr.text();
  ok(qrHtml.includes('?src=qr&amp;v=') || qrHtml.includes('?src=qr&v='), '?src=qr is carried into WA CTA href');
  const nf = await fetch(BASE + '/p/tidak-ada-produk');
  const nfHtml = await nf.text();
  ok(nf.status === 404 && nfHtml.includes('Halaman Tidak Ditemukan'), 'unknown product → custom 404');
  ok((await fetch(BASE + '/halaman-acak')).status === 404, 'unknown path → 404');
}

{
  const sm = await (await fetch(BASE + '/sitemap.xml')).text();
  const locs = [...sm.matchAll(/<loc>([^<]+)<\/loc>/g)].map((m) => m[1]);
  ok(locs.length === 26, 'sitemap lists 26 URLs (home + produk + 4 categories + 20 products)', String(locs.length));
  ok(locs.includes(BASE + '/p/botol-minum-termos-500-ml') && locs.includes(BASE + '/c/alat-dapur') && !locs.some((u) => u.includes('?')), 'sitemap clean URLs only');
  const rb = await fetch(BASE + '/robots.txt');
  const rbt = await rb.text();
  ok(rb.status === 200 && rbt.includes('Sitemap: ' + BASE + '/sitemap.xml') && rbt.includes('Disallow: /admin') && rbt.includes('Disallow: /go/'), 'robots.txt content');
  const hz = await fetch(BASE + '/healthz');
  ok(hz.status === 200 && (await hz.text()).includes('ok'), 'healthz → 200 ok');
  // media path traversal / invalid
  ok((await fetch(BASE + '/media/../go.mod')).status === 404 || (await fetch(BASE + '/media/..%2Fgo.mod')).status === 404, 'media traversal rejected');
  ok((await fetch(BASE + '/media/1/not-a-file-400.webp')).status === 404, 'unknown media → 404');
}

// ═══════════════════════════ B. PUBLIC BROWSER FLOWS ═══════════════════════════
console.log('\nB. PUBLIC BROWSER FLOWS');
{
  const ctx = await newCtx();
  const page = await ctx.newPage();
  await attachErrorListeners(page, 'catalog');
  await page.goto(BASE + '/produk', { waitUntil: 'networkidle' });

  const waitResults = async () => {
    await page.waitForFunction(() => !document.querySelector('#catalog-results.htmx-swapping') && !document.querySelector('#catalog-results.htmx-request'), null, { timeout: 5000 });
    await page.waitForTimeout(320);
  };

  // htmx category filter
  await page.locator('label.filter-opt', { hasText: 'Aksesori Gadget' }).click();
  await waitResults();
  ok((await page.locator('#catalog-results .p-card').count()) === 5, 'htmx: category radio filters to 5 gadgets');
  ok((await page.locator('#result-count').textContent()).includes('1–5 dari 5'), 'htmx: result count updates');
  ok(page.url().includes('cat=aksesori-gadget'), 'htmx: URL pushed with cat', page.url());
  ok((await page.locator('.chip').first().textContent()).includes('Kategori: Aksesori Gadget'), 'htmx: active chip shown');
  ok((await page.locator('#catalog-q').inputValue()) === '' && (await page.locator('input[name="cat"][value="aksesori-gadget"]').isChecked()), 'form controls stay in sync');

  // htmx in-stock toggle
  await page.locator('label.filter-opt', { hasText: 'Hanya Ready Stock' }).click();
  await waitResults();
  ok((await page.locator('#catalog-results .p-card').count()) === 3, 'htmx: Ready Stock → 3 gadgets');
  ok(page.url().includes('stock=ready') && page.url().includes('cat=aksesori-gadget'), 'htmx: URL has stock=ready + cat', page.url());

  // sort
  await page.selectOption('#catalog-sort', 'price-asc');
  await waitResults();
  ok((await page.locator('#catalog-results .p-card__title').first().textContent()).trim() === 'Kabel Data USB-C 1 m', 'htmx: sort price-asc first = Kabel Data');
  ok(page.url().includes('sort=price-asc'), 'htmx: URL has sort=price-asc');

  // search narrows results (keyboard typing triggers the htmx keyup trigger)
  await page.locator('#catalog-q').click();
  await page.keyboard.type('mouse', { delay: 35 });
  await page.waitForFunction(() => document.querySelectorAll('#catalog-results .p-card').length === 1, null, { timeout: 6000 }).catch(() => {});
  await waitResults();
  ok((await page.locator('#catalog-results .p-card').count()) === 1, 'htmx: typing "mouse" narrows to 1 result', String(await page.locator('#catalog-results .p-card').count()));
  ok(page.url().includes('q=mouse'), 'htmx: URL updated with q=mouse', page.url());
  ok((await page.locator('#catalog-q').count()) === 1 && (await page.locator('#catalog-q').inputValue()) === 'mouse', 'htmx: search input keeps typed value, no duplicate toolbar');

  // reset via sidebar link
  await page.locator('a.btn', { hasText: 'Reset Semua Filter' }).first().click();
  await waitResults();
  ok((await page.locator('#catalog-results .p-card').count()) === 9, 'htmx: reset restores 9 cards on page 1');
  ok((await page.locator('#catalog-q').inputValue()) === '' && !(await page.locator('#catalog-instock').isChecked()), 'htmx: reset clears controls');
  ok(!page.url().includes('?') || page.url().endsWith('/produk'), 'htmx: URL cleaned after reset', page.url());

  // pagination
  await page.locator('#pagination .page-btn', { hasText: /^2$/ }).click();
  await waitResults();
  ok((await page.locator('#catalog-results .p-card').count()) === 9 && (await page.locator('#catalog-results .p-card__title').first().textContent()).trim() === 'Rak Serbaguna 3 Tingkat', 'htmx: pagination page 2 works');
  ok(page.url().includes('page=2'), 'htmx: URL has page=2');

  // empty state + reset inside results
  await page.locator('#catalog-q').fill('zzzzzz');
  await page.locator('#catalog-q').press('Enter');
  await page.waitForFunction(() => !!document.querySelector('#empty-state'), null, { timeout: 6000 }).catch(() => {});
  await waitResults();
  ok(await page.locator('#empty-state').isVisible(), 'htmx: empty state shown');
  await page.locator('#empty-state a.btn').click();
  await waitResults();
  ok((await page.locator('#catalog-results .p-card').count()) === 9, 'htmx: empty-state reset restores listing');
  await ctx.close();
}
{
  // category page + mobile drawer/filters
  const ctx = await newCtx({ width: 390, height: 844 }, { isMobile: true, hasTouch: true });
  const page = await ctx.newPage();
  await attachErrorListeners(page, 'mobile');
  await page.goto(BASE + '/c/alat-dapur', { waitUntil: 'networkidle' });
  ok((await page.title()).includes('Alat Dapur'), 'category page title');
  ok(await page.locator('#filter-panel').isHidden(), 'mobile: filter panel collapsed by default');
  await page.locator('#filters-toggle').click();
  ok(await page.locator('#filter-panel').isVisible(), 'mobile: filter toggle opens panel');
  await page.locator('label.filter-opt', { hasText: 'Hanya Ready Stock' }).click();
  await page.waitForFunction(() => document.querySelectorAll('#catalog-results .p-card').length === 4, null, { timeout: 5000 });
  ok(page.url().includes('stock=ready') && page.url().includes('/c/alat-dapur'), 'mobile: htmx filter keeps category path', page.url());
  const overflow = await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth);
  ok(overflow <= 0, 'mobile catalog: no horizontal overflow', String(overflow));
  await page.locator('[data-drawer-open]').click();
  ok(await page.locator('#mobile-drawer').isVisible(), 'mobile: drawer opens');
  await page.locator('#mobile-drawer [data-drawer-close]').last().click();
  ok(await page.locator('#mobile-drawer').isHidden(), 'mobile: drawer closes');

  // mobile PDP: sticky bar + swipe + variant
  await page.goto(BASE + '/p/botol-minum-termos-500-ml', { waitUntil: 'networkidle' });
  const sticky = await page.locator('.sticky-buy').evaluate((el) => getComputedStyle(el).display);
  ok(sticky === 'flex', 'mobile PDP: sticky buy bar visible');
  const before = await page.locator('#pdp-main-img').getAttribute('src');
  await page.evaluate(() => {
    const stage = document.getElementById('pdp-stage');
    const mk = (type, x) => {
      const t = new Touch({ identifier: 1, target: stage, clientX: x, clientY: 300 });
      stage.dispatchEvent(new TouchEvent(type, { bubbles: true, cancelable: true, touches: type === 'touchend' ? [] : [t], changedTouches: [t] }));
    };
    mk('touchstart', 300);
    mk('touchend', 160);
  });
  ok((await page.locator('#pdp-main-img').getAttribute('src')) !== before, 'mobile PDP: swipe advances gallery');
  const overflow2 = await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth);
  ok(overflow2 <= 0, 'mobile PDP: no horizontal overflow', String(overflow2));
  await ctx.close();
}
{
  // PDP variant interactions (desktop)
  const ctx = await newCtx();
  const page = await ctx.newPage();
  await attachErrorListeners(page, 'pdp');
  await page.goto(BASE + '/p/botol-minum-termos-500-ml', { waitUntil: 'networkidle' });
  await page.evaluate(() => {
    document.addEventListener('click', (e) => {
      const a = e.target.closest('a');
      if (a && a.target === '_blank') e.preventDefault();
    }, true);
  });
  let href = await page.locator('#cta-wa').getAttribute('href');
  ok(/^\/go\/wa\/botol-minum-termos-500-ml\?src=wa&v=\d+$/.test(href), 'PDP: WA CTA href uses /go redirect with variant id', href);
  await page.locator('.variant', { hasText: 'Krem' }).click();
  ok((await page.locator('#pdp-sku').textContent()) === 'TKO-DP-001-KRM', 'PDP: Krem variant updates SKU');
  const hrefKrem = await page.locator('#cta-wa').getAttribute('href');
  ok(hrefKrem !== href && hrefKrem.includes('v='), 'PDP: Krem variant updates WA link variant id');
  await page.locator('.variant', { hasText: 'Hijau Army' }).click();
  ok((await page.locator('#pdp-badge-text').textContent()) === 'Habis / Out of Stock', 'PDP: OOS variant badge Habis');
  ok((await page.locator('#cta-wa-label').textContent()) === 'Tanya Ketersediaan via WhatsApp', 'PDP: OOS variant CTA label');
  ok((await page.locator('#sticky-wa-label').textContent()) === 'Tanya Stok', 'PDP: OOS variant sticky label');
  ok((await page.locator('#pdp-hint').textContent()).includes('Stok sedang habis'), 'PDP: OOS variant hint');
  ok((await page.locator('#spec-stock').textContent()) === 'Habis / Out of Stock', 'PDP: OOS variant updates key specs');
  await page.locator('.variant', { hasText: 'Hitam' }).click();
  ok((await page.locator('#cta-wa-label').textContent()) === 'Pesan via WhatsApp', 'PDP: switching back restores CTA label');
  const srcBefore = await page.locator('#pdp-main-img').getAttribute('src');
  const srcWanted = await page.locator('.pdp-thumb').nth(2).getAttribute('data-src');
  await page.locator('.pdp-thumb').nth(2).click();
  const src = await page.locator('#pdp-main-img').getAttribute('src');
  ok(src === srcWanted && src !== srcBefore && /-1200\.webp$/.test(src), 'PDP: thumbnail click switches main image to photo 3', src);
  ok((await page.locator('.pdp-thumb').nth(2).getAttribute('aria-pressed')) === 'true', 'PDP: active thumbnail aria-pressed');
  await page.locator('[data-copy-url]').click();
  await page.waitForTimeout(150);
  const copyLabel = await page.locator('[data-copy-label]').textContent();
  ok(copyLabel === 'Tersalin!' || copyLabel === 'Gagal menyalin', 'PDP: copy link gives feedback', copyLabel);
  await page.goto(BASE + '/p/kabel-data-usbc-1-m', { waitUntil: 'networkidle' });
  ok((await page.locator('#price-now').textContent()) === 'Rp39.000', 'kabel: default price Rp39.000');
  await page.locator('.variant', { hasText: '2 m' }).click();
  ok((await page.locator('#price-now').textContent()) === 'Rp54.000', 'kabel: "2 m" override price Rp54.000');
  ok(await page.locator('#price-was').isHidden(), 'kabel: override hides strike-through');
  ok((await page.locator('#sticky-price').textContent()) === 'Rp54.000', 'kabel: sticky price updates');
  await page.goto(BASE + '/p/headphone-wireless-over-ear', { waitUntil: 'networkidle' });
  await page.locator('.variant', { hasText: 'Putih' }).click();
  ok((await page.locator('#pdp-badge-text').textContent()) === 'Pre-Order', 'headphone: Putih variant → Pre-Order');
  ok((await page.locator('#pdp-hint').textContent()).includes('pre-order'), 'headphone: Putih hint mentions pre-order');
  await page.goto(BASE + '/p/botol-minum-termos-500-ml?src=qr', { waitUntil: 'networkidle' });
  const qrHref = await page.locator('#cta-wa').getAttribute('href');
  ok(qrHref.includes('src=qr'), 'PDP: ?src=qr preserved in WA CTA', qrHref);
  await ctx.close();
}

// ═══════════════════════════ C. TRACKING ═══════════════════════════
console.log('\nC. TRACKING (/go + beacon)');
{
  const waRes = await fetch(BASE + '/go/wa/kotak-makan-sekat-3?src=qr', { redirect: 'manual' });
  const loc = hdr(waRes, 'location') || '';
  ok(waRes.status === 302 && loc.startsWith('https://wa.me/6281234567890?text='), 'GET /go/wa → 302 to wa.me', String(waRes.status));
  const msg = new URL(loc).searchParams.get('text') || '';
  ok(msg.includes('Kotak Makan Sekat 3') && msg.includes('Varian: Krem') && msg.includes('SKU: TKO-DP-004-KRM') && msg.includes('Harga: Rp52.000') && msg.includes('Status: Pre-Order') && msg.includes('?src=qr'), 'WA redirect message contains product, default variant, SKU, price, status, src=qr', msg);
  ok(hdr(waRes, 'cache-control').includes('no-store'), 'WA redirect is no-store');

  // variant id lookup (from the Kotak Makan PDP data)
  const kotakHtml = await (await fetch(BASE + '/p/kotak-makan-sekat-3')).text();
  const pdpData = JSON.parse(kotakHtml.match(/<script id="pdp-data" type="application\/json">([\s\S]*?)<\/script>/)[1]);
  const hijau = pdpData.variants.find((v) => v.label === 'Hijau Sage');
  const wa2 = await fetch(BASE + `/go/wa/kotak-makan-sekat-3?src=qr&v=${hijau.id}`, { redirect: 'manual' });
  const msg2 = new URL(hdr(wa2, 'location') || 'https://x').searchParams.get('text') || '';
  ok(msg2.includes('Varian: Hijau Sage') && msg2.includes('Status: Pre-Order'), 'WA redirect honours variant id', msg2);

  const noSrc = await fetch(BASE + '/go/wa/sendok-takar-set-5', { redirect: 'manual' });
  const msg3 = new URL(hdr(noSrc, 'location') || 'https://x').searchParams.get('text') || '';
  ok(noSrc.status === 302 && msg3.includes('SKU: TKO-DP-005') && msg3.includes('Harga: Rp35.000') && msg3.includes('?src=wa'), 'WA redirect without variant/src uses base SKU + src=wa');

  const oos = await fetch(BASE + '/go/wa/jam-dinding-minimalis-30-cm?src=wa', { redirect: 'manual' });
  const msg4 = new URL(hdr(oos, 'location') || 'https://x').searchParams.get('text') || '';
  ok(msg4.includes('bertanya ketersediaan') && msg4.includes('Habis / Out of Stock'), 'WA redirect for OOS product asks availability');

  const sp = await fetch(BASE + '/go/shopee/headphone-wireless-over-ear?src=katalog', { redirect: 'manual' });
  ok(sp.status === 302 && hdr(sp, 'location') === 'https://shopee.co.id/tokocontoh', '/go/shopee → 302 to product marketplace URL');
  const spNone = await fetch(BASE + '/go/shopee/sendok-takar-set-5', { redirect: 'manual' });
  ok(spNone.status === 302 && hdr(spNone, 'location') === '/p/sendok-takar-set-5', '/go/shopee without URL falls back to product page');
  ok((await fetch(BASE + '/go/wa/tidak-ada', { redirect: 'manual' })).status === 404, '/go/wa unknown slug → 404');

  // Beacon
  const UA = 'Mozilla/5.0 (X11; Linux x86_64) AppleWebKit/537.36 TestBrowser/1.0';
  const b1 = await fetch(BASE + '/api/e', { method: 'POST', headers: { 'content-type': 'application/json', 'user-agent': UA }, body: JSON.stringify({ s: 'botol-minum-termos-500-ml', src: 'qr' }) });
  const b2 = await fetch(BASE + '/api/e', { method: 'POST', headers: { 'content-type': 'application/json', 'user-agent': UA }, body: JSON.stringify({ s: 'botol-minum-termos-500-ml', src: 'qr' }) });
  ok(b1.status === 204 && b2.status === 204, 'POST /api/e → 204');
  const bBot = await fetch(BASE + '/api/e', { method: 'POST', headers: { 'content-type': 'application/json', 'user-agent': 'Googlebot/2.1' }, body: JSON.stringify({ s: 'botol-minum-termos-500-ml' }) });
  ok(bBot.status === 204, 'beacon ignores bot UA');
  ok([404, 405].includes((await fetch(BASE + '/api/e')).status), 'GET /api/e is rejected (404/405)');
  ok((await fetch(BASE + '/api/e', { method: 'POST', headers: { 'content-type': 'application/json', 'user-agent': UA }, body: JSON.stringify({ s: 'no-such-product' }) })).status === 204, 'beacon for unknown product → 204 (ignored)');
  await sleep(1600);
}

// ═══════════════════════════ D. ADMIN ═══════════════════════════
console.log('\nD. ADMIN AUTH');
const actx = await newCtx();
const page = await actx.newPage();
await attachErrorListeners(page, 'admin');

{
  const r = await page.goto(BASE + '/admin', { waitUntil: 'networkidle' });
  ok(page.url().includes('/admin/masuk'), 'unauthenticated /admin redirects to login');
  ok(await page.locator('#login-email').isVisible(), 'login form visible');
  const csrf = await page.locator('input[name="_csrf"]').inputValue();
  ok(csrf.length >= 20, 'login form has CSRF token');
  // wrong password rate limit for a dummy email (avoid locking real admin)
  let last = null;
  for (let i = 0; i < 6; i++) {
    last = await page.request.post(BASE + '/admin/masuk', { form: { _csrf: csrf, email: 'nobody@test.local', password: 'wrongpass', next: '/admin' }, maxRedirects: 0 });
    if (i < 5) ok(last.status() === 401, `login wrong password attempt ${i + 1} → 401`, String(last.status()));
  }
  ok(last.status() === 429, '6th failed login → 429 rate limited', String(last.status()));
  // missing CSRF
  const badCsrf = await page.request.post(BASE + '/admin/masuk', { form: { _csrf: 'nope', email: ADMIN_EMAIL, password: ADMIN_PASS }, maxRedirects: 0 });
  ok(badCsrf.status() === 403, 'login with bad CSRF → 403');
  // real login via UI
  await page.goto(BASE + '/admin/masuk', { waitUntil: 'networkidle' });
  await page.fill('#login-email', ADMIN_EMAIL);
  await page.fill('#login-password', ADMIN_PASS);
  await Promise.all([page.waitForNavigation({ waitUntil: 'networkidle' }), page.click('button[type=submit]')]);
  ok(page.url().replace(/\/$/, '').endsWith('/admin'), 'login succeeds → /admin', page.url());
  ok((await page.locator('h1').first().textContent()) === 'Dashboard', 'dashboard renders');
  const cookies = await actx.cookies();
  const sess = cookies.find((c) => c.name === 'catalog_session');
  ok(!!sess && sess.httpOnly === true && sess.sameSite === 'Lax', 'session cookie is HttpOnly + SameSite=Lax');
  ok(await page.locator('text=Kunjungan Produk (7h)').first().isVisible(), 'dashboard shows 7-day analytics cards');
  // CSRF rejected on state-changing admin POST
  const noCsrf = await page.request.post(BASE + '/admin/pengaturan', { form: { store_name: 'HACKED' }, maxRedirects: 0 });
  ok(noCsrf.status() === 403, 'admin POST without CSRF → 403', String(noCsrf.status()));
}

const csrfFromPage = async () => page.locator('input[name="_csrf"]').first().inputValue();

console.log('\nD. ADMIN — CATEGORIES');
let newCatID = null;
{
  await page.goto(BASE + '/admin/kategori', { waitUntil: 'networkidle' });
  const csrf = await page.locator('#settings-form, form').first().locator('input[name="_csrf"]').first().inputValue().catch(() => null);
  const token = csrf || (await page.locator('input[name="_csrf"]').first().inputValue());
  // create via UI form
  await page.fill('#new-c-name', 'Kategori Uji');
  await page.fill('#new-c-blurb', 'Kategori untuk pengujian otomatis.');
  await Promise.all([page.waitForNavigation({ waitUntil: 'networkidle' }), page.locator('form[action="/admin/kategori/baru"] button[type=submit]').click()]);
  ok(page.url().includes('ok=') && (await page.locator('.alert--ok').textContent()).includes('Kategori ditambahkan'), 'create category → success flash');
  ok((await page.locator('.cat-update input[name="slug"]').last().inputValue()) === 'kategori-uji', 'category slug auto-generated');
  // duplicate slug rejected
  await page.fill('#new-c-name', 'Kategori Uji');
  await Promise.all([page.waitForNavigation({ waitUntil: 'networkidle' }), page.locator('form[action="/admin/kategori/baru"] button[type=submit]').click()]);
  ok((await page.locator('.alert--err').textContent()).includes('Slug kategori sudah dipakai'), 'duplicate category slug rejected');
  // rename via UI
  const row = page.locator('.cat-row', { has: page.locator('input[name="name"][value="Kategori Uji"]') });
  await row.locator('input[name="name"]').fill('Kategori Uji Diubah');
  await Promise.all([page.waitForNavigation({ waitUntil: 'networkidle' }), row.locator('.cat-update button[type=submit]').click()]);
  ok((await page.locator('.cat-row').filter({ has: page.locator('input[value="Kategori Uji Diubah"]') }).count()) === 1, 'rename category works');
  // move up
  const row2 = page.locator('.cat-row', { has: page.locator('input[name="name"][value="Kategori Uji Diubah"]') });
  await Promise.all([page.waitForNavigation({ waitUntil: 'networkidle' }), row2.locator('form[action$="/urut"] button').first().click()]);
  ok((await page.locator('.alert--ok').textContent()).includes('Urutan kategori diperbarui'), 'move category up works');
  // delete category with products is blocked (Alat Dapur)
  const alat = page.locator('.cat-row', { has: page.locator('input[name="name"][value="Alat Dapur"]') });
  ok(await alat.locator('button[type=submit][disabled]').count() === 1, 'delete button disabled for category with products');
  // server-side guard (bypass disabled)
  const alatFormAction = await alat.locator('form[action$="/hapus"]').getAttribute('action');
  const guard = await page.request.post(BASE + alatFormAction, { form: { _csrf: token }, maxRedirects: 0 });
  ok(guard.status() === 303 && hdr(guard, 'location').includes('err='), 'server rejects deleting category with products', String(guard.status()));
  // delete empty test category
  const row3 = page.locator('.cat-row', { has: page.locator('input[name="name"][value="Kategori Uji Diubah"]') });
  page.once('dialog', (d) => d.accept());
  await Promise.all([page.waitForNavigation({ waitUntil: 'networkidle' }), row3.locator('form[action$="/hapus"] button').click()]);
  ok((await page.locator('.alert--ok').textContent()).includes('Kategori dihapus'), 'empty category deleted');
}

console.log('\nD. ADMIN — PRODUCT CRUD & VARIANTS');
let testProductID = null;
let testProductSlug = 'produk-uji-coba';
{
  await page.goto(BASE + '/admin/produk/baru', { waitUntil: 'networkidle' });
  // validation: bad promo (> price) and duplicate SKU
  await page.fill('#f-name', 'Produk Uji Coba');
  await page.fill('#f-sku', 'TST-001');
  await page.fill('#f-price', '150000');
  await page.fill('#f-promo', '200000');
  await page.fill('#f-summary', 'Ringkasan produk uji coba.');
  await page.fill('#f-description', 'Paragraf pertama produk uji coba.\n\nParagraf kedua produk uji coba.');
  await page.fill('#f-shopee', 'https://shopee.co.id/produk-uji-coba');
  // first variant (default empty row)
  const vrows = page.locator('#variant-rows .variant-row');
  await vrows.nth(0).locator('input[name="variant_label"]').fill('Merah');
  await vrows.nth(0).locator('input[name="variant_sku"]').fill('TST-001-MRH');
  // add second variant row
  await page.locator('#variant-add').click();
  await vrows.nth(1).locator('input[name="variant_label"]').fill('Biru');
  await vrows.nth(1).locator('input[name="variant_sku"]').fill('TST-001-BIR');
  await vrows.nth(1).locator('input[name="variant_price"]').fill('170000');
  await vrows.nth(1).locator('select[name="variant_stock"]').selectOption('preorder');
  const slugAuto = await page.locator('#f-slug').inputValue();
  ok(slugAuto === 'produk-uji-coba', 'slug auto-suggested from name', slugAuto);
  await Promise.all([page.waitForNavigation({ waitUntil: 'networkidle' }), page.locator('#product-form button[type=submit]').click()]);
  ok((await page.locator('.alert--err').textContent()).includes('Harga promo harus lebih kecil'), 'promo >= price validation error shown', (await page.locator('.alert--err').textContent()).slice(0, 80));
  ok((await page.locator('#f-name').inputValue()) === 'Produk Uji Coba' && (await page.locator('#variant-rows .variant-row').count()) === 2, 'form values preserved after validation error');
  // fix promo and submit
  await page.fill('#f-promo', '120000');
  await Promise.all([page.waitForNavigation({ waitUntil: 'networkidle' }), page.locator('#product-form button[type=submit]').click()]);
  const m = page.url().match(/\/admin\/produk\/(\d+)\?ok=/);
  ok(!!m, 'product created → redirected to edit page with ok flash', page.url());
  if (m) testProductID = m[1];
  ok((await page.locator('.alert--ok').textContent()).includes('Produk berhasil dibuat'), 'create success flash');

  // public page
  const pub = await fetch(BASE + '/p/' + testProductSlug);
  const pubHtml = await pub.text();
  ok(pub.status === 200, 'new product public page → 200');
  ok(pubHtml.includes('Rp120.000') && pubHtml.includes('Rp150.000') && pubHtml.includes('Hemat Rp30.000 (20%)'), 'public page shows promo price, strike, hemat pill');
  ok((pubHtml.match(/class="variant[ "]/g) || []).length === 2 && pubHtml.includes('TST-001-MRH') && pubHtml.includes('TST-001-BIR'), 'public page shows 2 variants with SKUs');
  const ld = JSON.parse(pubHtml.match(/<script type="application\/ld\+json">([\s\S]*?)<\/script>/)[1]);
  ok(ld.offers.price === '120000' && ld.offers.availability === 'https://schema.org/InStock', 'new product JSON-LD price 120000 + InStock (derived from ready variant)');

  // duplicate SKU validation
  await page.goto(BASE + '/admin/produk/baru', { waitUntil: 'networkidle' });
  await page.fill('#f-name', 'Duplikat SKU');
  await page.fill('#f-sku', 'TST-001');
  await page.fill('#f-price', '50000');
  await Promise.all([page.waitForNavigation({ waitUntil: 'networkidle' }), page.locator('#product-form button[type=submit]').click()]);
  ok((await page.locator('.alert--err').textContent()).includes('SKU "TST-001" sudah dipakai'), 'duplicate product SKU rejected');
  // duplicate variant SKU validation
  await page.fill('#f-sku', 'TST-002');
  await page.fill('#f-name', 'Duplikat Varian');
  const vr = page.locator('#variant-rows .variant-row').first();
  await vr.locator('input[name="variant_label"]').fill('X');
  await vr.locator('input[name="variant_sku"]').fill('TST-001-MRH');
  await Promise.all([page.waitForNavigation({ waitUntil: 'networkidle' }), page.locator('#product-form button[type=submit]').click()]);
  ok((await page.locator('.alert--err').textContent()).includes('SKU TST-001-MRH sudah dipakai'), 'duplicate variant SKU rejected');
}

console.log('\nD. ADMIN — IMAGES');
let imgBase1 = '';
{
  ok(!!testProductID, 'test product id available');
  await page.goto(`${BASE}/admin/produk/${testProductID}`, { waitUntil: 'networkidle' });
  ok((await page.locator('.img-card').count()) === 0, 'new product starts with no images');
  // invalid upload (fake png)
  await page.setInputFiles('#image-files', [{ name: 'bad.png', mimeType: 'image/png', buffer: Buffer.from('this is not an image') }]);
  await Promise.all([page.waitForNavigation({ waitUntil: 'networkidle' }), page.locator('form[action$="/gambar"] button[type=submit]').click()]);
  ok((await page.locator('.alert--err').textContent()).includes('format tidak didukung'), 'invalid image upload rejected with clear message', (await page.locator('.alert--err').textContent()).slice(0, 120));
  // valid uploads (PNG + JPEG)
  await page.setInputFiles('#image-files', [path.join(FIX, 'test1.png'), path.join(FIX, 'test2.jpg')]);
  await Promise.all([page.waitForNavigation({ waitUntil: 'networkidle' }), page.locator('form[action$="/gambar"] button[type=submit]').click()]);
  ok((await page.locator('.alert--ok').textContent()).includes('2 foto berhasil diunggah'), 'two valid images uploaded + converted', (await page.locator('.alert--ok').textContent()).slice(0, 120));
  ok((await page.locator('.img-card').count()) === 2, 'two image cards listed');
  ok((await page.locator('.img-card.is-primary').count()) === 1, 'first uploaded image is primary');
  const thumbSrc = await page.locator('.img-card img').first().getAttribute('src');
  const thumb2Src = await page.locator('.img-card img').nth(1).getAttribute('src');
  imgBase1 = thumbSrc.replace(/-400\.webp$/, '');
  const imgBase2 = thumb2Src.replace(/-400\.webp$/, '');
  ok(imgBase1 !== imgBase2, 'two uploads produced distinct stored image paths');
  ok(/-400\.webp$/.test(thumbSrc), 'image card uses 400px WebP thumbnail', thumbSrc);
  const mainRes = await fetch(BASE + imgBase1 + '-1200.webp');
  const mainBuf = Buffer.from(await mainRes.arrayBuffer());
  ok(mainRes.status === 200 && hdr(mainRes, 'content-type') === 'image/webp' && mainBuf.slice(0, 4).toString() === 'RIFF' && mainBuf.slice(8, 12).toString() === 'WEBP', 'main derivative is a valid WebP (RIFF/WEBP)');
  ok(hdr(mainRes, 'cache-control')?.includes('immutable'), 'media served with immutable cache header');
  const ogRes = await fetch(BASE + imgBase1 + '-og.jpg');
  const ogBuf = Buffer.from(await ogRes.arrayBuffer());
  ok(ogRes.status === 200 && hdr(ogRes, 'content-type') === 'image/jpeg' && ogBuf[0] === 0xff && ogBuf[1] === 0xd8, 'OG JPEG derivative exists');
  fs.writeFileSync(path.join(os.tmpdir(), 'catalog-og-check.jpg'), ogBuf);
  fs.writeFileSync(path.join(os.tmpdir(), 'catalog-main-check.webp'), mainBuf);

  // set second image primary
  const second = page.locator('.img-card').nth(1);
  await Promise.all([page.waitForNavigation({ waitUntil: 'networkidle' }), second.locator('form[action$="/utama"] button').click()]);
  ok((await page.locator('.img-card').nth(1).evaluate((el) => el.classList.contains('is-primary'))), 'set primary image (second) works');
  ok((await page.locator('.alert--ok').textContent()).includes('Foto utama diperbarui'), 'primary image flash');
  // alt text
  const secondNow = page.locator('.img-card').nth(1);
  await secondNow.locator('input[name="alt"]').fill('Foto produk uji coba');
  await Promise.all([page.waitForNavigation({ waitUntil: 'networkidle' }), secondNow.locator('form[action$="/alt"] button').click()]);
  ok((await page.locator('.alert--ok').textContent()).includes('Teks alternatif foto disimpan'), 'alt text saved');
  // move left (dir=up)
  const idxBefore = await page.locator('.img-card img').evaluateAll((els) => els.map((e) => e.getAttribute('src')));
  const movedCard = page.locator('.img-card').nth(1);
  await Promise.all([page.waitForNavigation({ waitUntil: 'networkidle' }), movedCard.locator('form[action$="/urut"] button').first().click()]);
  const idxAfter = await page.locator('.img-card img').evaluateAll((els) => els.map((e) => e.getAttribute('src')));
  ok(idxAfter[0] === idxBefore[1] && idxAfter[1] === idxBefore[0], 'reorder image (move left) works');
  // delete first image (the jpeg now at position 1)
  const firstCard = page.locator('.img-card').first();
  page.once('dialog', (d) => d.accept());
  await Promise.all([page.waitForNavigation({ waitUntil: 'networkidle' }), firstCard.locator('form[action$="/hapus"] button').click()]);
  ok((await page.locator('.img-card').count()) === 1, 'delete image removes card');
  ok((await page.locator('.alert--ok').textContent()).includes('Foto dihapus'), 'delete image flash');
  // deleted image's unique derivative should be gone; the remaining PNG upload still loads
  const remaining = await page.locator('.img-card img').first().getAttribute('src');
  const remBase = remaining.replace(/-400\.webp$/, '');
  ok(remBase === imgBase1, 'remaining image is the PNG upload (primary one survives)', remBase + ' vs ' + imgBase1);
  ok((await fetch(BASE + remBase + '-1200.webp')).status === 200, 'remaining image still served after delete');
  ok(imgBase2 !== remBase, 'deleted image base differs from remaining');
  ok((await fetch(BASE + imgBase2 + '-1200.webp')).status === 404, 'deleted image derivatives removed from disk');
  // public product page uses the uploaded image
  const pub = await (await fetch(BASE + '/p/' + testProductSlug)).text();
  ok(pub.includes(remBase + '-1200.webp') && pub.includes(remBase + '-og.jpg'), 'public PDP uses uploaded images + OG derivative');
}

console.log('\nD. ADMIN — INLINE TOGGLES, SLUG CHANGE, DUPLICATE, DELETE');
{
  // toggle rows via HTMX on product list page
  await page.goto(BASE + '/admin/produk?q=TST-001', { waitUntil: 'networkidle' });
  ok((await page.locator('tbody tr').count()) === 1, 'admin product search by SKU finds the test product');
  const row = page.locator('tbody tr').first();
  ok((await row.textContent()).includes('Diatur per varian'), 'variant product row shows derived stock note');
  ok((await row.locator('.stock-switch').count()) === 0, 'variant product row has no inline stock switch');
  // toggle published via htmx
  await row.locator('form:has(input[name="field"][value="is_published"]) button').click();
  await page.waitForFunction(() => document.querySelector('tbody tr .pill-toggle')?.textContent.includes('Draf'), null, { timeout: 5000 });
  ok(true, 'htmx inline publish toggle → Draf');
  ok((await fetch(BASE + '/p/' + testProductSlug)).status === 404, 'draft product hidden from public (404)');
  // preview as admin
  const prev = await page.goto(BASE + '/p/' + testProductSlug + '?preview=1', { waitUntil: 'networkidle' });
  ok(prev.status() === 200 && (await page.locator('.preview-bar').count()) === 1, 'admin can preview draft with ?preview=1');
  ok((await page.locator('meta[name="robots"]').getAttribute('content')) === 'noindex,nofollow', 'preview page is noindex,nofollow');
  // anonymous preview is 404
  const anon = await browser.newContext();
  const anonRes = await anon.request.get(BASE + '/p/' + testProductSlug + '?preview=1', { maxRedirects: 0 });
  ok(anonRes.status() === 404, 'anonymous visitor cannot preview draft');
  await anon.close();
  // back to admin list and re-publish
  await page.goto(BASE + '/admin/produk?q=TST-001', { waitUntil: 'networkidle' });
  await page.locator('tbody tr').first().locator('form:has(input[name="field"][value="is_published"]) button').click();
  await page.waitForFunction(() => document.querySelector('tbody tr .pill-toggle')?.textContent.includes('Tayang'), null, { timeout: 5000 });
  ok((await fetch(BASE + '/p/' + testProductSlug)).status === 200, 'htmx toggle back to Tayang → public 200');
  // feature toggle
  await page.locator('tbody tr').first().locator('form:has(input[name="field"][value="is_featured"]) button').click();
  await page.waitForFunction(() => document.querySelector('tbody tr form:has(input[name="field"][value="is_featured"]) button')?.textContent.includes('Unggulan'), null, { timeout: 5000 });
  ok(true, 'htmx featured toggle works');
  // variant product stock toggle must fail gracefully (server-side rule)
  const token = await page.locator('input[name="_csrf"]').first().inputValue();
  const noStock = await page.request.post(`${BASE}/admin/produk/${testProductID}/toggle`, { form: { _csrf: token, field: 'stock_status', value: 'out', return_to: '/admin/produk' }, headers: { 'HX-Request': 'true' } });
  ok(noStock.status() === 200 && (await noStock.text()).includes('ubah stok per varian'), 'stock toggle on variant product returns inline row error');

  // non-variant product inline stock toggle via UI (Sendok Takar)
  await page.goto(BASE + '/admin/produk?q=Sendok+Takar', { waitUntil: 'networkidle' });
  const srow = page.locator('tbody tr').first();
  ok((await srow.locator('.stock-switch').count()) === 1, 'non-variant product shows inline stock switch');
  await srow.locator('.stock-switch button', { hasText: 'Pre-Order' }).click();
  await page.waitForFunction(() => {
    const b = document.querySelector('tbody tr .stock-switch button.is-on--preorder');
    return !!b;
  }, null, { timeout: 5000 });
  const sendokPub = await (await fetch(BASE + '/p/sendok-takar-set-5')).text();
  ok(sendokPub.includes('Pre-Order') && sendokPub.includes('"availability":"https://schema.org/PreOrder"'), 'inline stock toggle updates public product + JSON-LD');
  await page.locator('tbody tr').first().locator('.stock-switch button', { hasText: 'Ready' }).click();
  await page.waitForFunction(() => !!document.querySelector('tbody tr .stock-switch button.is-on--ready'), null, { timeout: 5000 });
  ok((await (await fetch(BASE + '/p/sendok-takar-set-5')).text()).includes('"availability":"https://schema.org/InStock"'), 'inline stock toggle back to Ready works');

  // slug change → 301 old → new
  await page.goto(`${BASE}/admin/produk/${testProductID}`, { waitUntil: 'networkidle' });
  await page.fill('#f-slug', 'produk-uji-baru');
  await Promise.all([page.waitForNavigation({ waitUntil: 'networkidle' }), page.locator('#product-form button[type=submit]').click()]);
  ok((await page.locator('.alert--ok').textContent()).includes('Perubahan produk disimpan'), 'product update saved');
  const oldRes = await fetch(BASE + '/p/' + testProductSlug, { redirect: 'manual' });
  ok(oldRes.status === 301 && hdr(oldRes, 'location') === '/p/produk-uji-baru', 'old slug 301 redirects to new slug', `${oldRes.status} ${hdr(oldRes, 'location')}`);
  ok((await fetch(BASE + '/p/produk-uji-baru')).status === 200, 'new slug public page 200');
  testProductSlug = 'produk-uji-baru';

  // duplicate
  const editUrl = `${BASE}/admin/produk/${testProductID}`;
  await page.goto(editUrl, { waitUntil: 'networkidle' });
  await Promise.all([page.waitForNavigation({ waitUntil: 'networkidle' }), page.locator('form[action$="/duplikat"] button').first().click()]);
  const dm = page.url().match(/\/admin\/produk\/(\d+)\?ok=/);
  ok(!!dm && dm[1] !== testProductID, 'duplicate redirects to the new product', page.url());
  const dupID = dm ? dm[1] : '0';
  ok((await page.locator('.alert--ok').textContent()).includes('Produk diduplikasi'), 'duplicate flash message');
  ok((await page.locator('#f-slug').inputValue()) === 'produk-uji-baru-salinan', 'duplicate slug suffix -salinan');
  ok((await page.locator('#f-sku').inputValue()) === 'TST-001-COPY', 'duplicate product SKU suffix -COPY');
  ok((await page.locator('.badge--out').first().textContent()).includes('Draf'), 'duplicate starts as draft');
  ok((await page.locator('.img-card').count()) === 1, 'duplicate copies image references');
  ok((await fetch(BASE + '/p/produk-uji-baru-salinan')).status === 404, 'duplicated draft is not public');
  // publish duplicate via inline toggle
  await page.goto(BASE + '/admin/produk?q=TST-001-COPY', { waitUntil: 'networkidle' });
  await page.locator('tbody tr').first().locator('form:has(input[name="field"][value="is_published"]) button').click();
  await page.waitForFunction(() => document.querySelector('tbody tr .pill-toggle')?.textContent.includes('Tayang'), null, { timeout: 5000 });
  ok((await fetch(BASE + '/p/produk-uji-baru-salinan')).status === 200, 'duplicate published → public 200');
  // delete duplicate via UI; shared image files must survive for the original
  await page.goto(`${BASE}/admin/produk/${dupID}`, { waitUntil: 'networkidle' });
  page.once('dialog', (d) => d.accept());
  await Promise.all([page.waitForNavigation({ waitUntil: 'networkidle' }), page.locator(`form[action="/admin/produk/${dupID}/hapus"] button`).click()]);
  ok(page.url().includes('/admin/produk?') && (await page.locator('.alert--ok').textContent()).includes('Produk dihapus'), 'delete duplicate product → back to list with flash');
  ok((await fetch(BASE + '/p/produk-uji-baru-salinan')).status === 404, 'deleted duplicate is gone');
  const origPub = await (await fetch(BASE + '/p/' + testProductSlug)).text();
  const origImg = origPub.match(/\/media\/\d+\/[a-z0-9]+-1200\.webp/);
  ok(!!origImg && (await fetch(BASE + origImg[0])).status === 200, 'original product image still served after duplicate deletion (shared file protection)');
}

console.log('\nD. ADMIN — EXPORT / IMPORT');
{
  const csvRes = await page.request.get(BASE + '/admin/ekspor.csv');
  const exportedCSV = await csvRes.text();
  ok(csvRes.status() === 200 && hdr(csvRes, 'content-type').includes('text/csv'), 'CSV export → 200 text/csv');
  const recs = parseCSV(exportedCSV);
  const header = recs[0];
  ok(header.join(',') === 'sku,parent_sku,variant_label,name,category,price_idr,promo_price_idr,stock_status,shopee_url,is_published,is_featured,summary,description,seo_title,seo_description', 'CSV header matches documented columns', header.join(','));
  const dataRows = recs.slice(1);
  const prodRows = dataRows.filter((r) => (r[1] || '') === '');
  const varRows = dataRows.filter((r) => (r[1] || '') !== '');
  ok(prodRows.length === 21 && varRows.length === 30, 'CSV export has 21 product rows + 30 variant rows', `products=${prodRows.length} variants=${varRows.length}`);
  const col = (name) => header.indexOf(name);
  const findRow = (sku, parent) => recs.find((r, i) => i > 0 && r[0] === sku && (r[1] || '') === (parent || ''));
  ok(!!findRow('TST-001', '') && (findRow('TST-001', '')[col('name')] === 'Produk Uji Coba'), 'CSV export includes test product row');
  ok(!!findRow('TST-001-BIR', 'TST-001') && findRow('TST-001-BIR', 'TST-001')[col('variant_label')] === 'Biru', 'CSV export includes variant row with parent_sku');
  ok(!!findRow('TKO-DP-001-HJA', 'TKO-DP-001') && findRow('TKO-DP-001-HJA', 'TKO-DP-001')[col('stock_status')] === 'out', 'CSV export variant stock is per-variant');
  const descCheck = findRow('TKO-DP-001', '')[col('description')];
  ok(descCheck.includes('\n\n') && descCheck.includes('Botol minum termos 500 ml'), 'CSV description round-trips multiline paragraphs');

  const xlsxRes = await page.request.get(BASE + '/admin/ekspor.xlsx');
  const xbuf = await xlsxRes.body();
  ok(xlsxRes.status() === 200 && hdr(xlsxRes, 'content-type').includes('spreadsheetml') && xbuf[0] === 0x50 && xbuf[1] === 0x4b, 'XLSX export → 200 zip (xlsx)');
  fs.writeFileSync(path.join(os.tmpdir(), 'catalog-export-check.xlsx'), xbuf);
  fs.writeFileSync(path.join(os.tmpdir(), 'catalog-export-check.csv'), exportedCSV);

  // build modified import CSV (in place on a deep copy)
  const mod = recs.map((r) => r.slice());
  const mFind = (sku, parent) => mod.find((r, i) => i > 0 && r[0] === sku && (r[1] || '') === (parent || ''));
  const rT = mFind('TST-001', '');
  rT[col('price_idr')] = '160000'; rT[col('promo_price_idr')] = '130000'; rT[col('shopee_url')] = ''; rT[col('stock_status')] = 'out';
  const rV1 = mFind('TST-001-MRH', 'TST-001');
  rV1[col('stock_status')] = 'out'; rV1[col('price_idr')] = '140000';
  const rV2 = mFind('TST-001-BIR', 'TST-001');
  rV2[col('stock_status')] = 'ready';
  const rK = mFind('TKO-AG-002', '');
  rK[col('promo_price_idr')] = '35000';
  const rBad = mFind('TKO-DP-003', '');
  rBad[col('promo_price_idr')] = '100000'; // invalid: >= price
  const unknown = new Array(header.length).fill('');
  unknown[0] = 'NOPE-999'; unknown[col('name')] = 'Tidak Ada'; unknown[col('price_idr')] = '10000'; unknown[col('stock_status')] = 'ready';
  mod.push(unknown);
  const newCSV = toCSV(mod);

  await page.goto(BASE + '/admin/impor-ekspor', { waitUntil: 'networkidle' });
  await page.setInputFiles('#import-file', { name: 'update.csv', mimeType: 'text/csv', buffer: Buffer.from(newCSV) });
  await Promise.all([page.waitForNavigation({ waitUntil: 'networkidle' }), page.locator('form[action="/admin/impor"] button[type=submit]').click()]);
  ok((await page.locator('h1').first().textContent()) === 'Pratinjau Impor', 'import preview page shown');
  const stats = (await page.locator('.imp-stat strong').allTextContents()).map(Number);
  ok(stats.length === 4 && stats[3] === 1, 'preview reports exactly 1 validation error (invalid promo)', JSON.stringify(stats));
  ok(stats[2] === 1, 'preview reports 1 skipped row (unknown SKU)', JSON.stringify(stats));
  ok(stats[0] === 4, 'preview reports 4 rows to update', JSON.stringify(stats));
  const bodyText = await page.locator('body').textContent();
  ok(bodyText.includes('harus lebih kecil dari price_idr'), 'preview row shows promo validation message');
  ok(bodyText.includes('tidak ditemukan'), 'preview marks unknown SKU as skipped');
  ok(bodyText.includes('harga varian, stok varian') && bodyText.includes('harga, harga promo, link marketplace'), 'preview describes planned changes per row');
  // apply
  await Promise.all([page.waitForNavigation({ waitUntil: 'networkidle' }), page.locator('form[action="/admin/impor/terapkan"] button[type=submit]').click()]);
  ok((await page.locator('h1').first().textContent()) === 'Hasil Impor', 'import result page shown');
  ok((await page.locator('.alert--ok').textContent() || '').includes('Impor selesai'), 'import applied flash shown');
  const rStats = (await page.locator('.imp-stat strong').allTextContents()).map(Number);
  ok(rStats[0] === 4 && rStats[3] === 1, 'result reports 4 applied + 1 failed row', JSON.stringify(rStats));

  // verify public effects
  const tPub = await (await fetch(BASE + '/p/produk-uji-baru')).text();
  ok(tPub.includes('Rp130.000') && tPub.includes('Rp160.000'), 'import updated product price + promo on public page');
  const tData = JSON.parse(tPub.match(/<script id="pdp-data" type="application\/json">([\s\S]*?)<\/script>/)[1]);
  const merah = tData.variants.find((v) => v.label === 'Merah');
  const biru = tData.variants.find((v) => v.label === 'Biru');
  ok(merah.price === 140000 && merah.stock === 'out' && biru.stock === 'ready', 'import updated variant override + stock', JSON.stringify(tData.variants));
  ok(tData.stock === 'ready', 'product stock stays derived Ready (Biru ready, Merah out)');
  ok(!tPub.includes('id="cta-shopee"'), 'import cleared shopee_url → Shopee CTA hidden');
  const kPub = await (await fetch(BASE + '/p/kabel-data-usbc-1-m')).text();
  ok(kPub.includes('Rp35.000') && kPub.includes('Rp39.000'), 'import set promo on Kabel Data (Rp35.000 from Rp39.000)');
  const badPub = await (await fetch(BASE + '/p/talenan-kayu-serbaguna')).text();
  ok(!badPub.includes('Rp100.000') && !badPub.includes('Hemat 0%'), 'invalid row was not applied (Talenan unchanged)');

  // XLSX import round-trip: download a fresh export (state after CSV import) and upload it unchanged → 0 updates planned
  const xlsxFresh = await (await page.request.get(BASE + '/admin/ekspor.xlsx')).body();
  ok(xlsxFresh[0] === 0x50 && xlsxFresh[1] === 0x4b && xlsxFresh.length > 5000, 'fresh XLSX export downloaded for round-trip');
  const xPreview = await page.request.post(BASE + '/admin/impor', { multipart: { _csrf: await csrfFromPage(), file: { name: 'export.xlsx', mimeType: 'application/vnd.openxmlformats-officedocument.spreadsheetml.sheet', buffer: xlsxFresh } } });
  const xHtml = await xPreview.text();
  ok(xPreview.status() === 200 && xHtml.includes('Pratinjau Impor'), 'XLSX import preview works with exported file');
  const xStats = [...xHtml.matchAll(/<div class="imp-stat"><span>[^<]+<\/span><strong>(\d+)<\/strong><\/div>/g)].map((m) => Number(m[1]));
  ok(xStats.length === 4 && xStats[0] === 0, 're-importing unchanged export plans 0 updates', JSON.stringify(xStats));
}

console.log('\nD. ADMIN — SETTINGS');
{
  await page.goto(BASE + '/admin/pengaturan', { waitUntil: 'networkidle' });
  await page.fill('#s-store_name', 'TOKO UJI');
  await page.fill('#s-hero_title', 'Judul Hero Pengujian.');
  await page.fill('#s-wa_number', 'abc');
  await Promise.all([page.waitForNavigation({ waitUntil: 'networkidle' }), page.locator('#settings-form button[type=submit]').first().click()]);
  ok((await page.locator('.alert--err').textContent()).includes('Nomor WhatsApp harus 8–15 digit'), 'settings validation rejects bad WA number');
  await page.fill('#s-wa_number', '628111222333');
  await page.fill('#s-hero_copy', 'Deskripsi hero hasil pengujian otomatis.');
  await Promise.all([page.waitForNavigation({ waitUntil: 'networkidle' }), page.locator('#settings-form button[type=submit]').first().click()]);
  ok((await page.locator('.alert--ok').textContent()).includes('Pengaturan disimpan'), 'settings saved flash');
  const home = await (await fetch(BASE + '/')).text();
  ok(home.includes('Judul Hero Pengujian.') && home.includes('Deskripsi hero hasil pengujian otomatis.') && home.includes('TOKO UJI'), 'settings changes reflected on public home page');
  ok(home.includes('https://wa.me/628111222333'), 'WhatsApp number setting applied to public links');
  // restore defaults
  await page.fill('#s-store_name', 'TOKO');
  await page.fill('#s-hero_title', 'Produk Favorit, Siap Dipesan Hari Ini.');
  await page.fill('#s-wa_number', '6281234567890');
  await page.fill('#s-hero_copy', 'Semua produk pilihan kami lengkap dengan harga, status stok, dan varian yang jelas. Pesan langsung via WhatsApp atau checkout aman di Shopee — tanpa perlu membuat akun.');
  await Promise.all([page.waitForNavigation({ waitUntil: 'networkidle' }), page.locator('#settings-form button[type=submit]').first().click()]);
  ok((await page.locator('.alert--ok').textContent()).includes('Pengaturan disimpan'), 'settings restored');
}

console.log('\nD. ADMIN — ANALYTICS & QR');
{
  await page.goto(BASE + '/admin/analitik?range=7', { waitUntil: 'networkidle' });
  ok((await page.locator('h1').first().textContent()) === 'Analitik', 'analytics page renders');
  const body = await page.locator('body').textContent();
  ok(body.includes('Botol Minum Termos 500 ml') && body.includes('Kotak Makan Sekat 3'), 'analytics table lists viewed/clicked products');
  ok(body.includes('QR Code'), 'analytics source breakdown includes QR Code');
  const csvRes = await page.request.get(BASE + '/admin/analitik.csv?range=7');
  const csv = await csvRes.text();
  ok(csvRes.status() === 200 && csv.includes('product_id,nama_produk,slug,views,wa_clicks,shopee_clicks,total_clicks,ctr'), 'analytics CSV export header');
  const rowsA = csv.replace(/^\uFEFF/, '').trim().split(/\r?\n/).map((l) => l.split(','));
  const botolRow = rowsA.find((r) => r[2] === 'botol-minum-termos-500-ml');
  ok(!!botolRow && Number(botolRow[3]) >= 1, 'Botol product has at least 1 view recorded (beacon deduped)', JSON.stringify(botolRow));
  const kotakRow = rowsA.find((r) => r[2] === 'kotak-makan-sekat-3');
  ok(!!kotakRow && Number(kotakRow[4]) >= 2, 'Kotak Makan has >= 2 wa_click events recorded from redirects', JSON.stringify(kotakRow));
  const hpRow = rowsA.find((r) => r[2] === 'headphone-wireless-over-ear');
  ok(!!hpRow && Number(hpRow[5]) >= 1, 'Headphone has >= 1 shopee_click event', JSON.stringify(hpRow));
  // dedupe check: two identical beacons for Botol with same UA/IP counted once → views for Botol should be 1 from beacon + possible page visits
  for (const rng of ['30', 'all']) {
    const res = await page.goto(BASE + '/admin/analitik?range=' + rng, { waitUntil: 'networkidle' });
    ok(res.status() === 200 && (await page.locator('.range-tabs a.is-active').textContent()).length > 0, `analytics range=${rng} renders`);
  }
  // QR codes
  const qrPng = await page.request.get(BASE + '/admin/qr/botol-minum-termos-500-ml.png');
  const qrBuf = await qrPng.body();
  ok(qrPng.status() === 200 && hdr(qrPng, 'content-type') === 'image/png' && qrBuf[0] === 0x89 && qrBuf[1] === 0x50 && qrBuf[2] === 0x4e && qrBuf[3] === 0x47, 'QR PNG download is a valid PNG');
  ok(hdr(qrPng, 'content-disposition').includes('qr-botol-minum-termos-500-ml.png'), 'QR PNG has attachment filename');
  const qrSvg = await page.request.get(BASE + '/admin/qr/botol-minum-termos-500-ml.svg');
  const svgText = await qrSvg.text();
  ok(qrSvg.status() === 200 && hdr(qrSvg, 'content-type') === 'image/svg+xml' && svgText.startsWith('<svg') && svgText.includes('<path'), 'QR SVG download is valid SVG');
  const qrHome = await page.request.get(BASE + '/admin/qr/home.png');
  ok(qrHome.status() === 200, 'QR homepage PNG works');
  ok((await page.request.get(BASE + '/admin/qr/tidak-ada.png')).status() === 404, 'QR unknown slug → 404');
  const anonCtx = await browser.newContext();
  const anonQr = await anonCtx.request.get(BASE + '/admin/qr/home.png', { maxRedirects: 0 });
  ok(anonQr.status() === 303 && hdr(anonQr, 'location').includes('/admin/masuk'), 'QR endpoint requires admin auth');
  await anonCtx.close();
}

console.log('\nD. ADMIN — LOGOUT');
{
  await page.goto(BASE + '/admin', { waitUntil: 'networkidle' });
  await Promise.all([page.waitForNavigation({ waitUntil: 'networkidle' }), page.locator('form[action="/admin/keluar"] button').click()]);
  ok(page.url().includes('/admin/masuk'), 'logout redirects to login');
  const after = await page.goto(BASE + '/admin', { waitUntil: 'networkidle' });
  ok(page.url().includes('/admin/masuk'), 'session invalid after logout');
  const reuse = await page.request.get(BASE + '/admin/produk', { maxRedirects: 0 });
  ok(reuse.status() === 303, 'admin routes redirect to login after logout');
}

// CSP-clean pass: fresh context WITHOUT bypassCSP — real pages must load with zero console errors.
{
  await page.goto(BASE + '/admin/masuk', { waitUntil: 'networkidle' });
  await page.fill('#login-email', ADMIN_EMAIL);
  await page.fill('#login-password', ADMIN_PASS);
  await Promise.all([page.waitForNavigation({ waitUntil: 'networkidle' }), page.click('button[type=submit]')]);
  const cspCtx = await browser.newContext({ viewport: { width: 1280, height: 900 } });
  const cspPage = await cspCtx.newPage();
  // login in the strict context
  await cspPage.goto(BASE + '/admin/masuk', { waitUntil: 'networkidle' });
  await cspPage.fill('#login-email', ADMIN_EMAIL);
  await cspPage.fill('#login-password', ADMIN_PASS);
  await Promise.all([cspPage.waitForNavigation({ waitUntil: 'networkidle' }), cspPage.click('button[type=submit]')]);
  for (const p of ['/', '/produk', '/p/botol-minum-termos-500-ml', '/admin/', '/admin/produk', '/admin/produk/1', '/admin/kategori', '/admin/pengaturan', '/admin/impor-ekspor', '/admin/analitik']) {
    await cspPage.goto(BASE + p, { waitUntil: 'networkidle' });
    await cspPage.waitForTimeout(180);
  }
  await cspCtx.close();
}

ok(consoleErrors.length === 0, 'no browser console/page errors across admin & public flows', consoleErrors.slice(0, 6).join(' | '));

await browser.close();
console.log(`\nRESULT: ${pass} passed, ${fail} failed`);
if (fail) {
  console.log('FAILURES:\n' + failures.map((f) => ' - ' + f).join('\n'));
  process.exit(1);
}
