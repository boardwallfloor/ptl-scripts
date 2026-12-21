// E2E checks for the static catalog POC (run: node test.mjs)
import { chromium } from 'playwright-core';
import fs from 'node:fs';
import path from 'node:path';
import { fileURLToPath } from 'node:url';

const BASE = process.env.POC_URL || 'http://127.0.0.1:8765';
const POC = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '..');
const CHROME = process.env.CHROME_PATH || '/usr/bin/google-chrome';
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

const browser = await chromium.launch({ executablePath: CHROME, args: ['--no-sandbox'] });
const context = await browser.newContext({ viewport: { width: 1440, height: 900 } });
const errors = [];
context.on('weberror', (e) => errors.push(String(e.error())));

// block real external navigation (wa.me / shopee / fonts are fetched but not needed for logic)
async function newPage(url) {
  const page = await context.newPage();
  page.on('pageerror', (e) => errors.push(`${url}: ${e.message}`));
  page.on('console', (m) => {
    if (m.type() === 'error' && !m.text().includes('fonts.g') && !m.text().includes('ERR_')) errors.push(`${url}: ${m.text()}`);
  });
  await page.goto(BASE + url, { waitUntil: 'domcontentloaded' });
  await page.waitForTimeout(150);
  // block popups + external navigation from CTA clicks so tests stay offline
  await page.evaluate(() => {
    document.addEventListener(
      'click',
      (e) => {
        const a = e.target.closest('a');
        if (a && a.target === '_blank') e.preventDefault();
      },
      true
    );
  });
  return page;
}

// ─────────────────────────── HOME ───────────────────────────
console.log('\nHOME');
{
  const page = await newPage('/index.html');
  ok((await page.title()).includes('Katalog Produk Online'), 'home title');
  ok((await page.locator('.p-card:visible').count()) === 6, 'home shows 6 featured product cards');
  ok((await page.locator('.cat-tile').count()) === 4, 'home shows 4 category tiles');
  ok(await page.locator('.hero__title').isVisible(), 'hero visible');
  const overflow = await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth);
  ok(overflow <= 0, 'no horizontal overflow on desktop home', `overflow=${overflow}`);
  await page.click('details.nav-dd > summary');
  ok(await page.locator('.nav-dd__panel').isVisible(), 'category dropdown opens');
  ok((await page.locator('.nav-dd__item').count()) === 4, 'dropdown lists 4 categories');
  await page.keyboard.press('Escape');
  ok(!(await page.locator('.nav-dd').evaluate((d) => d.open)), 'Escape closes category dropdown');
  await page.close();
}

// ─────────────────────────── CATALOG ───────────────────────────
console.log('\nCATALOG');
{
  const page = await newPage('/catalog.html');
  const visible = () => page.locator('.p-card:visible').count();
  const countText = () => page.locator('#result-count').textContent();
  const firstTitle = () => page.locator('.p-card:visible .p-card__title').first().textContent();

  ok((await visible()) === 9, 'initial page shows 9 of 20 products');
  ok((await countText()).includes('1–9 dari 20'), 'initial count text', await countText());
  ok((await page.locator('#pagination .page-btn').count()) === 5, 'pagination has prev + 3 pages + next');
  ok((await firstTitle()).trim() === 'Kotak Makan Sekat 3', 'default sort is newest first');

  // pagination
  await page.locator('#pagination .page-btn', { hasText: /^2$/ }).click();
  ok((await visible()) === 9, 'page 2 shows 9 products');
  ok((await countText()).includes('10–18 dari 20'), 'page 2 count text', await countText());
  ok(page.url().includes('page=2'), 'page 2 reflected in URL');
  ok((await firstTitle()).trim() === 'Rak Serbaguna 3 Tingkat', 'page 2 starts with 10th newest (Rak Serbaguna 3 Tingkat)', await firstTitle());
  await page.locator('#pagination .page-btn', { hasText: 'Berikutnya' }).click();
  ok((await visible()) === 2, 'page 3 shows remaining 2 products');
  ok(await page.locator('#pagination .page-btn', { hasText: 'Berikutnya' }).isDisabled(), 'next is disabled on last page');

  // category filter
  await page.locator('label.filter-opt', { hasText: 'Aksesori Gadget' }).click();
  await page.waitForTimeout(80);
  ok((await visible()) === 5, 'category filter: Aksesori Gadget → 5 products');
  ok((await countText()).includes('1–5 dari 5'), 'category count text', await countText());
  ok((await page.locator('#pagination').isHidden()), 'pagination hidden for single page');
  ok(page.url().includes('cat=aksesori-gadget'), 'category reflected in URL');
  ok((await page.locator('.chip').first().textContent()).includes('Kategori: Aksesori Gadget'), 'active filter chip rendered');

  // in-stock only
  await page.locator('label.filter-opt', { hasText: 'Hanya Ready Stock' }).click();
  await page.waitForTimeout(80);
  ok((await visible()) === 3, 'Ready Stock + Gadget → 3 products');
  ok((await page.locator('.p-card:visible[data-stock="out"]').count()) === 0, 'no out-of-stock in Ready Stock filter');

  // sort price asc within filter
  await page.selectOption('#catalog-sort', 'price-asc');
  await page.waitForTimeout(80);
  ok((await firstTitle()).trim() === 'Kabel Data USB-C 1 m', 'price-asc first is cheapest (Rp39.000)');
  ok(page.url().includes('sort=price-asc'), 'sort reflected in URL');

  // reset
  await page.locator('#catalog-reset').click();
  await page.waitForTimeout(80);
  ok((await visible()) === 9, 'reset restores 9 visible of 20');
  ok((await page.locator('.chip').count()) === 0, 'reset clears chips');
  ok((await page.locator('#catalog-instock').isChecked()) === false, 'reset unchecks Ready Stock');

  // SKU + variant SKU search
  await page.fill('#catalog-q', 'TKO-DP-00');
  await page.waitForTimeout(300);
  ok((await visible()) === 5, 'SKU prefix search TKO-DP-00 → 5 Alat Dapur products', `got ${await visible()}`);
  await page.fill('#catalog-q', 'HTM');
  await page.waitForTimeout(300);
  ok((await visible()) === 5, 'variant SKU search HTM → 5 products', `got ${await visible()}`);
  await page.fill('#catalog-q', 'termos');
  await page.waitForTimeout(300);
  ok((await visible()) === 1 && (await firstTitle()).trim() === 'Botol Minum Termos 500 ml', 'name search "termos" → 1 product');

  // empty state
  await page.fill('#catalog-q', 'zzzzzz');
  await page.waitForTimeout(300);
  ok(await page.locator('#empty-state').isVisible(), 'empty state shown for no matches');
  ok((await countText()).includes('Tidak ada produk'), 'empty count text');
  await page.locator('#empty-state button').click();
  await page.waitForTimeout(80);
  ok((await visible()) === 9, 'empty-state reset button restores listing');

  // price desc
  await page.selectOption('#catalog-sort', 'price-desc');
  await page.waitForTimeout(80);
  ok((await firstTitle()).trim() === 'Headphone Wireless Over-Ear', 'price-desc first is most expensive');

  // URL state restore
  await page.goto(BASE + '/catalog.html?cat=perawatan-diri&stock=ready', { waitUntil: 'domcontentloaded' });
  await page.waitForTimeout(200);
  ok((await page.locator('.p-card:visible').count()) === 3, 'URL state cat=perawatan-diri&stock=ready → 3 products');
  ok(await page.locator('#catalog-instock').isChecked(), 'URL state restores Ready Stock checkbox');
  ok(await page.locator('input[name="cat"][value="perawatan-diri"]').isChecked(), 'URL state restores category radio');
  await page.goto(BASE + '/catalog.html?q=termos', { waitUntil: 'domcontentloaded' });
  await page.waitForTimeout(200);
  ok((await page.locator('.p-card:visible').count()) === 1, 'URL state q=termos → 1 product');

  // chip removal
  await page.goto(BASE + '/catalog.html?cat=alat-dapur&stock=ready', { waitUntil: 'domcontentloaded' });
  await page.waitForTimeout(200);
  await page.locator('.chip', { hasText: 'Kategori: Alat Dapur' }).click();
  await page.waitForTimeout(100);
  ok((await page.locator('.p-card:visible').count()) === 9, 'removing category chip → 9 Ready Stock products on page 1');
  await page.close();
}

// mobile catalog behaviour
{
  const ctx = await browser.newContext({ viewport: { width: 390, height: 844 }, isMobile: true, hasTouch: true });
  const page = await ctx.newPage();
  page.on('pageerror', (e) => errors.push(`mobile catalog: ${e.message}`));
  await page.goto(BASE + '/catalog.html', { waitUntil: 'domcontentloaded' });
  await page.waitForTimeout(200);
  ok(await page.locator('#filter-panel').isHidden(), 'mobile: filter panel collapsed by default');
  await page.locator('#filters-toggle').click();
  ok(await page.locator('#filter-panel').isVisible(), 'mobile: filter toggle opens panel');
  await page.locator('#filters-toggle').click();
  ok(await page.locator('#filter-panel').isHidden(), 'mobile: filter toggle closes panel');
  const dir = await page.locator('.p-card').first().evaluate((el) => getComputedStyle(el).flexDirection);
  ok(dir === 'row', 'mobile: product cards switch to horizontal layout', dir);
  const overflow = await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth);
  ok(overflow <= 0, 'mobile: no horizontal overflow on catalog', `overflow=${overflow}`);
  // mobile drawer
  await page.locator('[data-drawer-open]').click();
  ok(await page.locator('#mobile-drawer').isVisible(), 'mobile: drawer opens');
  await page.locator('#mobile-drawer [data-drawer-close]').last().click();
  ok(await page.locator('#mobile-drawer').isHidden(), 'mobile: drawer closes');
  await ctx.close();
}

// ─────────────────────────── PDP ───────────────────────────
console.log('\nPRODUCT DETAIL');
{
  const page = await newPage('/p/botol-minum-termos-500-ml.html');
  const href = (sel) => page.locator(sel).getAttribute('href');
  const decode = (h) => decodeURIComponent((h || '').split('text=')[1] || '');

  ok((await page.locator('#price-now').textContent()) === 'Rp99.000', 'default price shows promo Rp99.000');
  ok((await page.locator('#price-was').textContent()).trim() === 'Rp129.000', 'strike-through base price shown');
  ok((await page.locator('#pdp-badge-text').textContent()) === 'Ready Stock', 'default stock badge Ready Stock');
  ok((await page.locator('#pdp-sku').textContent()) === 'TKO-DP-001-HTM', 'default SKU reflects first variant');
  let wa = decode(await href('#cta-wa'));
  ok(wa.includes('Botol Minum Termos 500 ml') && wa.includes('Varian: Hitam') && wa.includes('SKU: TKO-DP-001-HTM') && wa.includes('Harga: Rp99.000') && wa.includes('Ready Stock'), 'WA prefill contains name, variant, SKU, price, status', wa);
  ok((await href('#cta-wa')).startsWith('https://wa.me/6281234567890?text='), 'WA number uses placeholder number');
  ok(wa.includes('https://www.tokocontoh.id/p/botol-minum-termos-500-ml?src=wa'), 'WA prefill includes product URL with src=wa');

  // variant switch (in stock)
  await page.locator('.variant', { hasText: 'Krem' }).click();
  ok((await page.locator('#variant-selected').textContent()) === 'Krem', 'variant selected label updates');
  ok((await page.locator('#pdp-sku').textContent()) === 'TKO-DP-001-KRM', 'SKU updates on variant switch');
  wa = decode(await href('#cta-wa'));
  ok(wa.includes('Varian: Krem') && wa.includes('SKU: TKO-DP-001-KRM'), 'WA link updates for Krem variant');

  // variant switch (out of stock)
  await page.locator('.variant', { hasText: 'Hijau Army' }).click();
  ok((await page.locator('#pdp-badge-text').textContent()) === 'Habis / Out of Stock', 'OOS variant shows Habis badge');
  ok((await page.locator('#cta-wa-label').textContent()) === 'Tanya Ketersediaan via WhatsApp', 'OOS variant changes WA CTA label');
  wa = decode(await href('#cta-wa'));
  ok(wa.includes('Varian: Hijau Army') && wa.includes('Status: Habis / Out of Stock') && wa.includes('bertanya ketersediaan'), 'OOS WA message asks availability');
  ok((await page.locator('#sticky-wa-label').textContent()) === 'Tanya Stok', 'sticky bar label updates for OOS');
  ok((await page.locator('#spec-stock').textContent()) === 'Habis / Out of Stock', 'key specs stock updates');

  // back to ready variant
  await page.locator('.variant', { hasText: 'Hitam' }).click();
  ok((await page.locator('#cta-wa-label').textContent()) === 'Pesan via WhatsApp', 'switching back restores WA label');

  // gallery
  ok((await page.locator('#pdp-main-img').getAttribute('src')).endsWith('-1.svg'), 'main image starts on photo 1');
  await page.locator('.pdp-thumb').nth(2).click();
  ok((await page.locator('#pdp-main-img').getAttribute('src')).endsWith('-3.svg'), 'thumbnail click switches main image');
  ok((await page.locator('.pdp-thumb').nth(2).getAttribute('aria-pressed')) === 'true', 'active thumbnail aria-pressed');

  // copy link
  await page.locator('[data-copy-url]').click();
  await page.waitForTimeout(120);
  const copyLabel = await page.locator('[data-copy-label]').textContent();
  ok(copyLabel === 'Tersalin!' || copyLabel === 'Gagal menyalin', 'copy link gives feedback', copyLabel);

  // tracking stub
  const evts = await page.evaluate(() => JSON.parse(localStorage.getItem('toko_poc_events') || '[]'));
  ok(evts.some((e) => e.type === 'view' && e.slug === 'botol-minum-termos-500-ml'), 'view event recorded (stub)');
  await page.locator('#cta-wa').click();
  await page.waitForTimeout(80);
  const evts2 = await page.evaluate(() => JSON.parse(localStorage.getItem('toko_poc_events') || '[]'));
  ok(evts2.some((e) => e.type === 'wa_click' && e.variant === 'Hitam'), 'wa_click event recorded with variant', JSON.stringify(evts2[evts2.length - 1]));
  await page.locator('#cta-shopee').click();
  await page.waitForTimeout(80);
  const evts3 = await page.evaluate(() => JSON.parse(localStorage.getItem('toko_poc_events') || '[]'));
  ok(evts3.some((e) => e.type === 'shopee_click' && e.variant === 'Hitam'), 'shopee_click event recorded');
  ok((await href('#cta-shopee')) === 'https://shopee.co.id/tokocontoh' && (await page.locator('#cta-shopee').getAttribute('target')) === '_blank', 'Shopee CTA opens external marketplace in new tab');
  ok((await page.locator('#cta-shopee').getAttribute('rel')) === 'noopener noreferrer', 'Shopee CTA has rel=noopener noreferrer');
  await page.close();
}

// variant price override + no shopee link
{
  const page = await newPage('/p/kabel-data-usbc-1-m.html');
  ok((await page.locator('#price-now').textContent()) === 'Rp39.000', 'kabel default price Rp39.000');
  await page.locator('.variant', { hasText: '2 m' }).click();
  ok((await page.locator('#price-now').textContent()) === 'Rp54.000', 'variant price override updates price to Rp54.000');
  ok(await page.locator('#price-was').isHidden(), 'no strike-through when variant override has no promo');
  ok(await page.locator('#sticky-price').textContent() === 'Rp54.000', 'sticky price updated');
  const wa = decodeURIComponent((await page.locator('#cta-wa').getAttribute('href')).split('text=')[1]);
  ok(wa.includes('Varian: 2 m') && wa.includes('SKU: TKO-AG-002-2M') && wa.includes('Harga: Rp54.000'), 'WA prefill uses variant override price + SKU', wa);
  await page.close();
}
{
  const page = await newPage('/p/sendok-takar-set-5.html');
  ok((await page.locator('#cta-shopee').count()) === 0, 'Shopee CTA hidden when product has no marketplace link');
  ok((await page.locator('#sticky-shopee').count()) === 0, 'sticky Shopee hidden when no link');
  const wa = decodeURIComponent((await page.locator('#cta-wa').getAttribute('href')).split('text=')[1]);
  ok(wa.includes('SKU: TKO-DP-005') && wa.includes('Harga: Rp35.000'), 'no-variant product uses base SKU/price');
  await page.close();
}
{
  const page = await newPage('/p/jam-dinding-minimalis-30-cm.html');
  ok((await page.locator('#pdp-badge-text').textContent()) === 'Habis / Out of Stock', 'OOS product shows Habis badge');
  ok((await page.locator('#cta-wa-label').textContent()) === 'Tanya Ketersediaan via WhatsApp', 'OOS product CTA asks availability');
  await page.close();
}
{
  const page = await newPage('/p/headphone-wireless-over-ear.html');
  await page.locator('.variant', { hasText: 'Putih' }).click();
  ok((await page.locator('#pdp-badge-text').textContent()) === 'Pre-Order', 'pre-order variant shows Pre-Order badge');
  ok((await page.locator('#pdp-hint').textContent()).includes('pre-order'), 'pre-order variant shows pre-order hint');
  ok((await page.locator('#price-now').textContent()) === 'Rp329.000', 'pre-order variant keeps promo price');
  await page.close();
}
{
  const page = await newPage('/p/botol-minum-termos-500-ml.html?src=qr');
  const wa = decodeURIComponent((await page.locator('#cta-wa').getAttribute('href')).split('text=')[1]);
  ok(wa.includes('?src=qr'), '?src=qr is preserved in WA prefill attribution', wa);
  const evts = await page.evaluate(() => JSON.parse(localStorage.getItem('toko_poc_events') || '[]'));
  ok(evts.some((e) => e.type === 'view' && e.src === 'qr'), 'view event records src=qr');
  await page.close();
}
{
  // swipe gallery on mobile PDP
  const ctx = await browser.newContext({ viewport: { width: 390, height: 844 }, isMobile: true, hasTouch: true });
  const page = await ctx.newPage();
  page.on('pageerror', (e) => errors.push(`mobile pdp: ${e.message}`));
  await page.goto(BASE + '/p/botol-minum-termos-500-ml.html', { waitUntil: 'domcontentloaded' });
  await page.waitForTimeout(200);
  const sticky = await page.locator('.sticky-buy').evaluate((el) => getComputedStyle(el).display);
  ok(sticky === 'flex', 'mobile: sticky buy bar visible on PDP');
  await page.evaluate(() => {
    const stage = document.getElementById('pdp-stage');
    const mk = (type, x) => {
      const t = new Touch({ identifier: 1, target: stage, clientX: x, clientY: 300 });
      stage.dispatchEvent(new TouchEvent(type, { bubbles: true, cancelable: true, touches: type === 'touchend' ? [] : [t], changedTouches: [t] }));
    };
    mk('touchstart', 300);
    mk('touchend', 180);
  });
  ok((await page.locator('#pdp-main-img').getAttribute('src')).endsWith('-2.svg'), 'mobile: swipe left advances gallery image');
  const overflow = await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth);
  ok(overflow <= 0, 'mobile: no horizontal overflow on PDP', `overflow=${overflow}`);
  await ctx.close();
}

// ─────────────────────────── SITE-WIDE ───────────────────────────
console.log('\nSITE-WIDE');
{
  const htmlFiles = [];
  (function walk(dir) {
    for (const f of fs.readdirSync(dir, { withFileTypes: true })) {
      const p = path.join(dir, f.name);
      if (f.isDirectory()) {
        if (['assets', 'src'].includes(f.name)) continue;
        walk(p);
      } else if (f.name.endsWith('.html')) htmlFiles.push(p);
    }
  })(POC);

  let internalLinks = new Set();
  let missingAlt = [];
  let h1Counts = {};
  let jsonLdProducts = 0;
  for (const f of htmlFiles) {
    const html = fs.readFileSync(f, 'utf8');
    const rel = path.relative(POC, f);
    h1Counts[rel] = (html.match(/<h1[\s>]/g) || []).length;
    for (const m of html.matchAll(/<img\b[^>]*>/g)) {
      if (!/\balt=/.test(m[0])) missingAlt.push(rel);
    }
    for (const m of html.matchAll(/href="([^"]+)"/g)) {
      const h = m[1];
      if (/^(https?:|mailto:|tel:|#|data:)/.test(h)) continue;
      internalLinks.add(path.posix.normalize(path.posix.join(path.posix.dirname(rel), h)).replace(/^\.\//, ''));
    }
    for (const m of html.matchAll(/<script type="application\/ld\+json">([\s\S]*?)<\/script>/g)) {
      const ld = JSON.parse(m[1]);
      if (ld['@type'] === 'Product') jsonLdProducts++;
    }
  }
  ok(htmlFiles.length === 22, '22 HTML pages generated (home + catalog + 20 PDP)', String(htmlFiles.length));
  ok(missingAlt.length === 0, 'every <img> has an alt attribute', missingAlt.join(','));
  ok(Object.values(h1Counts).every((n) => n === 1), 'every page has exactly one <h1>', JSON.stringify(Object.entries(h1Counts).filter(([, n]) => n !== 1)));
  ok(jsonLdProducts === 20, '20 product pages contain valid JSON-LD Product', String(jsonLdProducts));

  const broken = [];
  for (const link of internalLinks) {
    const p = path.join(POC, link.split('?')[0].split('#')[0]);
    if (!fs.existsSync(p)) broken.push(link);
  }
  ok(broken.length === 0, `all ${internalLinks.size} internal link targets exist`, broken.slice(0, 5).join(', '));

  // pages fetch 200 + sitemap/robots
  const sm = await (await fetch(BASE + '/sitemap.xml')).text();
  const smUrls = [...sm.matchAll(/<loc>([^<]+)<\/loc>/g)].map((m) => m[1]);
  ok(smUrls.length === 22, 'sitemap.xml lists 22 URLs', String(smUrls.length));
  ok(smUrls.some((u) => u.endsWith('/p/botol-minum-termos-500-ml')) && !smUrls.some((u) => /\/p\/[^/]+\.html|\?src=/.test(u)), 'sitemap product URLs are clean (/p/{slug}) without ?src');
  const rb = await fetch(BASE + '/robots.txt');
  const rbt = await rb.text();
  ok(rb.status === 200 && rbt.includes('Sitemap: https://www.tokocontoh.id/sitemap.xml') && rbt.includes('Disallow: /admin'), 'robots.txt returns 200 with sitemap + admin disallow');

  let non200 = [];
  for (const u of smUrls) {
    const relUrl = u.replace('https://www.tokocontoh.id', '').replace(/^\/$/, '/index.html').replace(/^\/(p\/[^/.]+)$/, '/$1.html').replace(/\/catalog(\.html)?$/, '/catalog.html');
    const res = await fetch(BASE + relUrl);
    if (res.status !== 200) non200.push(relUrl + ' ' + res.status);
  }
  ok(non200.length === 0, 'all 22 sitemap URLs resolve with 200 locally', non200.join(', '));
}
{
  // SEO tags on a product page
  const html = await (await fetch(BASE + '/p/botol-minum-termos-500-ml.html')).text();
  ok(/<title>Botol Minum Termos 500 ml — Alat Dapur \| TOKO<\/title>/.test(html), 'PDP has per-product <title>');
  ok(/<meta name="description" content="Termos stainless 500 ml/.test(html), 'PDP has meta description');
  ok(/property="og:title"/.test(html) && /property="og:description"/.test(html) && /property="og:image"/.test(html) && /property="og:url"/.test(html), 'PDP has OpenGraph tags');
  ok(/name="twitter:card" content="summary_large_image"/.test(html), 'PDP has Twitter card tags');
  ok(/rel="canonical" href="https:\/\/www.tokocontoh.id\/p\/botol-minum-termos-500-ml"/.test(html), 'PDP canonical URL');
  const ld = JSON.parse(html.match(/<script type="application\/ld\+json">([\s\S]*?)<\/script>/)[1]);
  ok(ld['@type'] === 'Product' && ld.sku === 'TKO-DP-001' && ld.offers.price === '99000' && ld.offers.priceCurrency === 'IDR' && ld.offers.availability === 'https://schema.org/InStock', 'JSON-LD Product fields (name, sku, IDR price, availability)');
  const oos = await (await fetch(BASE + '/p/jam-dinding-minimalis-30-cm.html')).text();
  const ldOos = JSON.parse(oos.match(/<script type="application\/ld\+json">([\s\S]*?)<\/script>/)[1]);
  ok(ldOos.offers.availability === 'https://schema.org/OutOfStock', 'JSON-LD availability OutOfStock for OOS item');
  const pre = await (await fetch(BASE + '/p/kotak-makan-sekat-3.html')).text();
  const ldPre = JSON.parse(pre.match(/<script type="application\/ld\+json">([\s\S]*?)<\/script>/)[1]);
  ok(ldPre.offers.availability === 'https://schema.org/PreOrder', 'JSON-LD availability PreOrder for pre-order item');
  ok(!/src="assets\//.test(pre) && /src="\.\.\/assets\//.test(pre), 'PDP asset paths are relative ../assets');
}

ok(errors.length === 0, 'no JavaScript/console errors during all checks', errors.slice(0, 5).join(' | '));

await browser.close();
console.log(`\nRESULT: ${pass} passed, ${fail} failed`);
if (fail) {
  console.log('FAILURES:\n' + failures.map((f) => ' - ' + f).join('\n'));
  process.exit(1);
}
