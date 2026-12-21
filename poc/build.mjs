#!/usr/bin/env node
// Static POC generator for the Cat-inspired online catalog.
// Usage: node poc/build.mjs   (from the project root, or run inside poc/)
// Output: index.html, catalog.html, p/<slug>.html, assets/, sitemap.xml, robots.txt

import fs from 'node:fs';
import path from 'node:path';
import { fileURLToPath } from 'node:url';
import { site, categories, products, benefits, howToSteps, faqs } from './src/data.mjs';

const ROOT = path.dirname(fileURLToPath(import.meta.url));
const SRC = path.join(ROOT, 'src');

// ───────────────────────────── helpers ─────────────────────────────

const esc = (s = '') =>
  String(s).replace(/&/g, '&amp;').replace(/</g, '&lt;').replace(/>/g, '&gt;').replace(/"/g, '&quot;');
const escXml = esc;

const formatIDR = (n) => 'Rp' + String(Math.round(n)).replace(/\B(?=(\d{3})+(?!\d))/g, '.');

const STOCK = {
  ready: { label: 'Ready Stock', cls: 'badge--ready' },
  preorder: { label: 'Pre-Order', cls: 'badge--preorder' },
  out: { label: 'Habis / Out of Stock', cls: 'badge--out' },
};

const AVAILABILITY_SCHEMA = {
  ready: 'https://schema.org/InStock',
  preorder: 'https://schema.org/PreOrder',
  out: 'https://schema.org/OutOfStock',
};

const catBySlug = Object.fromEntries(categories.map((c) => [c.slug, c]));
const productsByDate = [...products].sort((a, b) => (a.date < b.date ? 1 : a.date > b.date ? -1 : 0));
productsByDate.forEach((p, i) => (p._order = i));

const discountPct = (p) => (p.promo ? Math.round((1 - p.promo / p.price) * 100) : 0);
const effectivePrice = (p) => p.promo ?? p.price;

const abs = (relPath) => `${site.domain}/${relPath.replace(/^\.\.\//, '').replace(/^\/+/, '')}`;

function waText(p, variant, { src = 'wa', question = false } = {}) {
  const v = variant || null;
  const stock = v ? v.stock : p.stock;
  const price = v && v.price != null ? v.price : effectivePrice(p);
  const ask = question || stock === 'out';
  const lines = [
    ask
      ? `Halo ${site.brand}, saya ingin bertanya ketersediaan produk berikut:`
      : site.waGreeting,
    '',
    `• Produk: ${p.name}`,
  ];
  if (v) lines.push(`• Varian: ${v.label}`);
  lines.push(`• SKU: ${v ? v.sku : p.sku}`);
  lines.push(`• Harga: ${formatIDR(price)}`);
  lines.push(`• Status: ${STOCK[stock].label}`);
  lines.push(`• Link: ${site.domain}/p/${p.slug}?src=${src}`);
  return lines.join('\n');
}

const waHref = (text) => `https://wa.me/${site.waNumber}?text=${encodeURIComponent(text)}`;
const genericWaHref = () =>
  waHref(`Halo ${site.brand}, saya ingin bertanya tentang produk di katalog Anda.`);

// ───────────────────────────── icons ─────────────────────────────

const ICONS = {
  search: '<circle cx="11" cy="11" r="7"/><path d="m16.5 16.5 4.5 4.5"/>',
  'chevron-down': '<path d="m6 9 6 6 6-6"/>',
  'chevron-right': '<path d="m9 6 6 6-6 6"/>',
  'chevron-left': '<path d="m15 6-6 6 6 6"/>',
  'arrow-right': '<path d="M5 12h14"/><path d="m13 6 6 6-6 6"/>',
  external: '<path d="M7 17 17 7"/><path d="M8 7h9v9"/>',
  menu: '<path d="M4 7h16M4 12h16M4 17h16"/>',
  close: '<path d="M6 6l12 12M18 6 6 18"/>',
  headset:
    '<path d="M4 14v-2a8 8 0 0 1 16 0v2"/><rect x="3" y="13" width="4.5" height="7" rx="2"/><rect x="16.5" y="13" width="4.5" height="7" rx="2"/><path d="M20 20a3 3 0 0 1-3 2h-3"/>',
  whatsapp:
    '<path d="M20.5 11.6a8.5 8.5 0 0 1-12.4 7.6L3.5 20.5l1.4-4.4a8.5 8.5 0 1 1 15.6-4.5Z"/><path d="M8.8 8.4c.3-.6 1.1-.5 1.3 0l.6 1.5c.1.3 0 .6-.2.8l-.6.5c.5 1.1 1.3 1.9 2.4 2.4l.5-.6c.2-.2.5-.3.8-.2l1.5.6c.5.2.6 1 .1 1.3-.9.6-2.2.7-3.4.1a8 8 0 0 1-3.1-3.1c-.6-1.2-.5-2.4.1-3.3Z"/>',
  bag: '<path d="M5.5 8h13l1.2 12.5H4.3L5.5 8Z"/><path d="M9 8V6.5a3 3 0 0 1 6 0V8"/>',
  check: '<path d="m5 12.5 4.5 4.5L19 7.5"/>',
  copy: '<rect x="8" y="8" width="12" height="12" rx="2"/><path d="M16 8V6a2 2 0 0 0-2-2H6a2 2 0 0 0-2 2v8a2 2 0 0 0 2 2h2"/>',
  link: '<path d="M10 14a4 4 0 0 0 5.7 0l3-3a4 4 0 0 0-5.7-5.7l-1.2 1.2"/><path d="M14 10a4 4 0 0 0-5.7 0l-3 3a4 4 0 0 0 5.7 5.7l1.2-1.2"/>',
  instagram:
    '<rect x="3.5" y="3.5" width="17" height="17" rx="5"/><circle cx="12" cy="12" r="4"/><circle cx="17.2" cy="6.8" r="1" fill="currentColor" stroke="none"/>',
  tiktok:
    '<path d="M9 17.5V5.5l10-2v11.5"/><circle cx="6.5" cy="17.5" r="2.6"/><circle cx="16.5" cy="15" r="2.6"/>',
  mail: '<rect x="3" y="5" width="18" height="14" rx="2"/><path d="m3.5 7 8.5 6 8.5-6"/>',
  pin: '<path d="M12 21s7-5.6 7-11a7 7 0 1 0-14 0c0 5.4 7 11 7 11Z"/><circle cx="12" cy="10" r="2.6"/>',
  filter: '<path d="M4 6h16M7 12h10M10 18h4"/>',
  shield: '<path d="M12 3 4.5 6v5.5c0 4.6 3.2 7.9 7.5 9.5 4.3-1.6 7.5-4.9 7.5-9.5V6L12 3Z"/><path d="m9 12 2.2 2.2L15.2 10"/>',
  truck: '<path d="M3 6h11v10H3z"/><path d="M14 9h4l3 3.5V16h-7z"/><circle cx="7" cy="17.5" r="1.8"/><circle cx="17" cy="17.5" r="1.8"/>',
  off: '<path d="M18.5 5.5 5.5 18.5"/><circle cx="12" cy="12" r="9"/>',
  spark: '<path d="m12 3 2.2 6.3L20.5 12l-6.3 2.2L12 21l-2.2-6.8L3.5 12l6.3-2.7L12 3Z"/>',
  scan: '<path d="M4 8V5h3M17 5h3v3M20 16v3h-3M7 19H4v-3"/><path d="M4 12h16"/>',
};

function icon(name, size = 20, cls = '') {
  const inner = ICONS[name] || '';
  return `<svg class="icon${cls ? ' ' + cls : ''}" width="${size}" height="${size}" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true" focusable="false">${inner}</svg>`;
}

// ───────────────────── placeholder image generators ─────────────────────

function categoryIcon(name) {
  switch (name) {
    case 'bottle':
      return `
        <rect x="-30" y="-94" width="60" height="26" rx="8" fill="#111"/>
        <rect x="-22" y="-68" width="44" height="12" fill="#c9ced4" stroke="#111" stroke-width="4"/>
        <rect x="-44" y="-58" width="88" height="150" rx="20" fill="#fff"/>
        <rect x="-44" y="2" width="88" height="40" fill="#FFCD11"/>
        <circle cx="0" cy="22" r="9" fill="#111"/>
        <rect x="-44" y="-58" width="88" height="150" rx="20" fill="none" stroke="#111" stroke-width="5"/>
        <line x1="-27" y1="-30" x2="-27" y2="-2" stroke="#111" stroke-opacity=".16" stroke-width="6" stroke-linecap="round"/>`;
    case 'lamp':
      return `
        <polygon points="-34,-86 34,-86 84,12 -84,12" fill="#FFCD11" stroke="#111" stroke-width="5" stroke-linejoin="round"/>
        <rect x="-9" y="12" width="18" height="76" fill="#111"/>
        <rect x="-58" y="82" width="116" height="16" rx="8" fill="#111"/>
        <line x1="-70" y1="-66" x2="-88" y2="-84" stroke="#111" stroke-opacity=".3" stroke-width="5" stroke-linecap="round"/>
        <line x1="70" y1="-66" x2="88" y2="-84" stroke="#111" stroke-opacity=".3" stroke-width="5" stroke-linecap="round"/>
        <circle cx="0" cy="-22" r="13" fill="#fff" stroke="#111" stroke-width="4"/>`;
    case 'headphones':
      return `
        <path d="M-80 6C-80-92 80-92 80 6" fill="none" stroke="#111" stroke-width="18" stroke-linecap="round"/>
        <path d="M-64 2C-64-68 64-68 64 2" fill="none" stroke="#FFCD11" stroke-width="6" stroke-linecap="round"/>
        <rect x="-96" y="-8" width="54" height="94" rx="24" fill="#FFCD11" stroke="#111" stroke-width="5"/>
        <rect x="42" y="-8" width="54" height="94" rx="24" fill="#111"/>
        <rect x="-80" y="10" width="14" height="58" rx="7" fill="#111"/>
        <rect x="66" y="10" width="14" height="58" rx="7" fill="#FFCD11"/>`;
    case 'pump':
    default:
      return `
        <rect x="-46" y="-94" width="74" height="16" rx="5" fill="#111"/>
        <rect x="26" y="-92" width="34" height="12" rx="4" fill="#111"/>
        <rect x="-16" y="-78" width="16" height="34" fill="#111"/>
        <rect x="-28" y="-46" width="52" height="16" rx="5" fill="#c9ced4" stroke="#111" stroke-width="5"/>
        <rect x="-52" y="-30" width="104" height="118" rx="20" fill="#fff"/>
        <rect x="-34" y="-6" width="68" height="60" rx="8" fill="#FFCD11" stroke="#111" stroke-width="5"/>
        <line x1="-18" y1="16" x2="18" y2="16" stroke="#111" stroke-width="5" stroke-linecap="round"/>
        <line x1="-18" y1="30" x2="8" y2="30" stroke="#111" stroke-width="5" stroke-linecap="round"/>
        <rect x="-52" y="-30" width="104" height="118" rx="20" fill="none" stroke="#111" stroke-width="5"/>`;
  }
}

const ICON_SCALE = { bottle: 2.0, lamp: 2.0, headphones: 1.86, pump: 2.0 };

function productSvg(p, idx) {
  const iconName = catBySlug[p.category].icon;
  const base = ICON_SCALE[iconName];
  const total = 4;
  const caption = escXml(`Foto ${idx + 1} / ${total} · ${p.name}`);
  const gridLight = `<pattern id="grid" width="40" height="40" patternUnits="userSpaceOnUse"><path d="M40 0H0V40" fill="none" stroke="#000" stroke-opacity=".045"/></pattern>`;
  const gridDark = `<pattern id="grid" width="40" height="40" patternUnits="userSpaceOnUse"><path d="M40 0H0V40" fill="none" stroke="#fff" stroke-opacity=".055"/></pattern>`;

  let defs = '';
  let body = '';
  let capFill = '#6a6a6a';
  let tagFill = '#8b8b8b';

  if (idx === 0) {
    defs = `<linearGradient id="bg" x1="0" y1="0" x2="1" y2="1"><stop offset="0" stop-color="#f8f8f9"/><stop offset="1" stop-color="#e7eaee"/></linearGradient>${gridLight}`;
    body = `
      <rect width="800" height="600" fill="url(#bg)"/>
      <rect width="800" height="600" fill="url(#grid)"/>
      <path d="M800 0V96L704 0Z" fill="#FFCD11"/>
      <ellipse cx="400" cy="474" rx="178" ry="17" fill="#000" opacity=".07"/>
      <g transform="translate(400 262) scale(${(base * 1.0).toFixed(2)})">${categoryIcon(iconName)}</g>`;
  } else if (idx === 1) {
    defs = `<linearGradient id="bg" x1="0" y1="0" x2="0" y2="1"><stop offset="0" stop-color="#f5f6f8"/><stop offset="1" stop-color="#eceef1"/></linearGradient>${gridLight}`;
    body = `
      <rect width="800" height="600" fill="url(#bg)"/>
      <rect width="800" height="600" fill="url(#grid)"/>
      <circle cx="400" cy="260" r="206" fill="#FFCD11"/>
      <circle cx="400" cy="260" r="236" fill="none" stroke="#111" stroke-opacity=".16" stroke-width="3" stroke-dasharray="4 12" stroke-linecap="round"/>
      <rect x="42" y="42" width="20" height="20" fill="#111"/>
      <g transform="translate(400 262) scale(${(base * 0.86).toFixed(2)})">${categoryIcon(iconName)}</g>`;
  } else if (idx === 2) {
    defs = `<linearGradient id="bg" x1="0" y1="0" x2="1" y2="1"><stop offset="0" stop-color="#1c1c1c"/><stop offset="1" stop-color="#0c0c0c"/></linearGradient>${gridDark}`;
    capFill = '#c4c4c4';
    tagFill = '#8f8f8f';
    body = `
      <rect width="800" height="600" fill="url(#bg)"/>
      <rect width="800" height="600" fill="url(#grid)"/>
      <path d="M800 600V352L486 600Z" fill="#FFCD11"/>
      <path d="M0 0H96L0 104Z" fill="#FFCD11"/>
      <rect x="268" y="128" width="264" height="264" rx="36" fill="#fff"/>
      <ellipse cx="400" cy="400" rx="112" ry="10" fill="#000" opacity=".12"/>
      <g transform="translate(400 260) scale(${(base * 0.62).toFixed(2)})">${categoryIcon(iconName)}</g>`;
  } else {
    defs = `<linearGradient id="bg" x1="0" y1="0" x2="1" y2="0"><stop offset="0" stop-color="#f1f3f5"/><stop offset="1" stop-color="#e4e7eb"/></linearGradient>${gridLight}`;
    body = `
      <rect width="800" height="600" fill="url(#bg)"/>
      <rect width="800" height="600" fill="url(#grid)"/>
      <g transform="rotate(-24 400 300)"><rect x="-120" y="150" width="1040" height="132" fill="#FFCD11"/></g>
      <circle cx="400" cy="262" r="214" fill="#fff"/>
      <circle cx="400" cy="262" r="214" fill="none" stroke="#111" stroke-width="3" stroke-opacity=".1"/>
      <g transform="translate(400 262) scale(${(base * 0.88).toFixed(2)})">${categoryIcon(iconName)}</g>`;
  }

  return `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 800 600" width="800" height="600" role="img" aria-label="Placeholder foto produk: ${escXml(p.name)}">
  <defs>${defs}</defs>
  ${body}
  <text x="40" y="562" font-family="Arial, Helvetica, sans-serif" font-size="17" fill="${capFill}">${caption}</text>
  <text x="760" y="562" text-anchor="end" font-family="Arial, Helvetica, sans-serif" font-size="14" font-weight="700" letter-spacing="1.6" fill="${tagFill}">PLACEHOLDER</text>
</svg>
`;
}

function categoryTileSvg(cat) {
  return `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 400 250" width="400" height="250" role="img" aria-label="Ilustrasi placeholder kategori ${escXml(cat.name)}">
  <rect x="20" y="14" width="360" height="222" rx="26" fill="#f2f3f5"/>
  <circle cx="238" cy="120" r="92" fill="#FFCD11" opacity=".95"/>
  <circle cx="238" cy="120" r="112" fill="none" stroke="#111" stroke-opacity=".08" stroke-width="3" stroke-dasharray="4 10"/>
  <g transform="translate(212 128) scale(0.98)">${categoryIcon(cat.icon)}</g>
</svg>
`;
}

function heroSvg() {
  return `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 1600 900" width="1600" height="900" preserveAspectRatio="xMidYMid slice" role="img" aria-label="Placeholder gambar hero">
  <defs>
    <linearGradient id="hg" x1="0" y1="0" x2="1" y2="1"><stop offset="0" stop-color="#242424"/><stop offset="1" stop-color="#0b0b0b"/></linearGradient>
    <pattern id="hgrid" width="64" height="64" patternUnits="userSpaceOnUse"><path d="M64 0H0V64" fill="none" stroke="#fff" stroke-opacity=".05"/></pattern>
  </defs>
  <rect width="1600" height="900" fill="url(#hg)"/>
  <rect width="1600" height="900" fill="url(#hgrid)"/>
  <circle cx="1060" cy="430" r="300" fill="none" stroke="#FFCD11" stroke-width="54"/>
  <circle cx="1060" cy="430" r="300" fill="none" stroke="#fff" stroke-opacity=".12" stroke-width="2" stroke-dasharray="6 14"/>
  <g transform="rotate(-18 1080 460)">
    <rect x="760" y="330" width="600" height="260" rx="22" fill="#151515" stroke="#3a3a3a" stroke-width="3"/>
    <rect x="800" y="372" width="150" height="150" rx="18" fill="#FFCD11"/>
    <path d="M840 470l34-46 28 34 20-24 28 36Z" fill="#111"/>
    <circle cx="842" cy="410" r="12" fill="#111"/>
    <rect x="986" y="380" width="300" height="24" rx="12" fill="#fff" fill-opacity=".85"/>
    <rect x="986" y="424" width="220" height="18" rx="9" fill="#fff" fill-opacity=".35"/>
    <rect x="986" y="462" width="130" height="46" rx="8" fill="#FFCD11"/>
  </g>
  <path d="M1600 900V640L1280 900Z" fill="#FFCD11" opacity=".92"/>
  <path d="M560 0H700L560 150Z" fill="#FFCD11" opacity=".9"/>
  <text x="420" y="852" font-family="Arial, Helvetica, sans-serif" font-size="23" font-weight="700" letter-spacing="3" fill="#ffffff" fill-opacity=".55">HERO PLACEHOLDER · 1600 × 900</text>
</svg>
`;
}

// ───────────────────────────── shared chrome ─────────────────────────────

const FAVICON =
  "data:image/svg+xml,%3Csvg xmlns='http://www.w3.org/2000/svg' viewBox='0 0 64 64'%3E%3Crect width='64' height='64' rx='12' fill='%23FFCD11'/%3E%3Cpath d='M16 18h32v9H37v22H27V27H16Z' fill='%23000'/%3E%3C/svg%3E";

function logo(rel, cls = '') {
  return `<a class="logo${cls ? ' ' + cls : ''}" href="${rel}index.html" aria-label="${esc(site.brand)} — Beranda">
    <svg class="logo__mark" viewBox="0 0 28 28" width="28" height="28" aria-hidden="true"><rect width="28" height="28" rx="3" fill="#000"/><path d="M14 5.5 23.5 22.5H4.5Z" fill="#FFCD11"/></svg>
    <span class="logo__word">${esc(site.brandWordmark)}</span>
  </a>`;
}

function head({
  title,
  description,
  canonicalPath,
  rel = '',
  ogType = 'website',
  ogImage = 'assets/img/og-placeholder.svg',
  extraMeta = '',
  jsonLd = null,
  page = 'home',
  bodyAttrs = '',
}) {
  const canonical = `${site.domain}${canonicalPath}`;
  const ogImageAbs = abs(ogImage);
  return `<!doctype html>
<html lang="id">
<head>
  <meta charset="utf-8">
  <meta name="viewport" content="width=device-width, initial-scale=1">
  <title>${esc(title)}</title>
  <meta name="description" content="${esc(description)}">
  <link rel="canonical" href="${esc(canonical)}">
  <meta name="theme-color" content="#FFCD11">
  <meta name="robots" content="index,follow">
  <link rel="icon" href="${FAVICON}">
  <link rel="preconnect" href="https://fonts.googleapis.com">
  <link rel="preconnect" href="https://fonts.gstatic.com" crossorigin>
  <link rel="stylesheet" href="https://fonts.googleapis.com/css2?family=Noto+Sans:wght@400;500;600;700&family=Roboto+Condensed:wght@600;700&display=swap">
  <link rel="stylesheet" href="${rel}assets/css/styles.css">
  <meta property="og:site_name" content="${esc(site.brand)}">
  <meta property="og:locale" content="id_ID">
  <meta property="og:type" content="${ogType}">
  <meta property="og:title" content="${esc(title)}">
  <meta property="og:description" content="${esc(description)}">
  <meta property="og:url" content="${esc(canonical)}">
  <meta property="og:image" content="${esc(ogImageAbs)}">
  <meta name="twitter:card" content="summary_large_image">
  <meta name="twitter:title" content="${esc(title)}">
  <meta name="twitter:description" content="${esc(description)}">
  <meta name="twitter:image" content="${esc(ogImageAbs)}">
  ${extraMeta}
  <script defer src="${rel}assets/js/app.js"></script>${jsonLd ? `\n  <script type="application/ld+json">${JSON.stringify(jsonLd).replace(/</g, '\\u003c')}</script>` : ''}
</head>
<body data-page="${page}"${bodyAttrs ? ' ' + bodyAttrs : ''}>
  <a class="skip-link" href="#main">Lewati ke konten utama</a>`;
}

function header(rel, active = '') {
  const cats = categories
    .map((c) => {
      const count = products.filter((p) => p.category === c.slug).length;
      return `<a class="nav-dd__item" href="${rel}catalog.html?cat=${c.slug}">
        <span class="nav-dd__icon">${icon(catIconForNav(c), 20)}</span>
        <span><strong>${esc(c.name)}</strong><small>${count} produk</small></span>
      </a>`;
    })
    .join('');
  const drawerCats = categories
    .map(
      (c) =>
        `<a href="${rel}catalog.html?cat=${c.slug}">${esc(c.name)} <span>${products.filter((p) => p.category === c.slug).length}</span></a>`
    )
    .join('');
  const wa = genericWaHref();
  const cls = (key) => `nav-link${active === key ? ' is-active' : ''}`;
  return `
  <div class="utility-bar">
    <div class="container utility-bar__inner">
      <div class="utility-bar__left">${icon('pin', 14)}<span>Indonesia · Bahasa Indonesia</span></div>
      <nav class="utility-bar__links" aria-label="Tautan cepat">
        <a href="${rel}catalog.html?stock=ready">Ready Stock</a>
        <a href="${rel}index.html#cara-pesan">Cara Pesan</a>
        <a href="${rel}index.html#faq">FAQ</a>
        <a href="${wa}" target="_blank" rel="noopener noreferrer">${icon('whatsapp', 15)}<span>Hubungi Kami</span></a>
      </nav>
    </div>
  </div>
  <header class="site-header" id="top">
    <div class="container header__inner">
      <button class="icon-btn header__menu" type="button" aria-label="Buka menu" aria-expanded="false" aria-controls="mobile-drawer" data-drawer-open>${icon('menu', 26)}</button>
      ${logo(rel, 'header__logo')}
      <nav class="main-nav" aria-label="Navigasi utama">
        <ul class="main-nav__list">
          <li>
            <details class="nav-dd">
              <summary class="${cls('kategori')}">Kategori ${icon('chevron-down', 16)}</summary>
              <div class="nav-dd__panel">
                <a class="nav-dd__all" href="${rel}catalog.html">
                  <span><strong>Semua Produk</strong><small>Lihat seluruh katalog (${products.length} produk)</small></span>
                  ${icon('arrow-right', 18)}
                </a>
                <div class="nav-dd__grid">${cats}</div>
              </div>
            </details>
          </li>
          <li><a class="${cls('catalog')}" href="${rel}catalog.html">Semua Produk</a></li>
          <li><a class="${cls('featured')}" href="${rel}index.html#produk-unggulan">Produk Unggulan</a></li>
          <li><a class="${cls('ready')}" href="${rel}catalog.html?stock=ready">Ready Stock</a></li>
          <li><a class="${cls('howto')}" href="${rel}index.html#cara-pesan">Cara Pesan</a></li>
        </ul>
      </nav>
      <form class="header-search" role="search" action="${rel}catalog.html" method="get">
        <label class="sr-only" for="header-q">Cari produk atau SKU</label>
        <input id="header-q" type="search" name="q" placeholder="Cari produk atau SKU" autocomplete="off">
        <button type="submit" aria-label="Cari">${icon('search', 20)}</button>
      </form>
      <a class="header-help" href="${wa}" target="_blank" rel="noopener noreferrer">${icon('headset', 20)}<span>Butuh bantuan?</span></a>
      <a class="icon-btn header__wa" href="${wa}" target="_blank" rel="noopener noreferrer" aria-label="Hubungi kami via WhatsApp">${icon('whatsapp', 22)}</a>
    </div>
  </header>
  <div class="drawer-backdrop" data-drawer-close hidden></div>
  <aside class="drawer" id="mobile-drawer" aria-label="Menu seluler" hidden>
    <div class="drawer__head">
      ${logo(rel)}
      <button class="icon-btn" type="button" aria-label="Tutup menu" data-drawer-close>${icon('close', 24)}</button>
    </div>
    <form class="drawer__search" role="search" action="${rel}catalog.html" method="get">
      <label class="sr-only" for="drawer-q">Cari produk atau SKU</label>
      <input id="drawer-q" type="search" name="q" placeholder="Cari produk atau SKU" autocomplete="off">
      <button type="submit" aria-label="Cari">${icon('search', 20)}</button>
    </form>
    <nav class="drawer__nav" aria-label="Navigasi seluler">
      <a href="${rel}catalog.html"><strong>Semua Produk</strong>${icon('chevron-right', 18)}</a>
      <a href="${rel}index.html#produk-unggulan"><strong>Produk Unggulan</strong>${icon('chevron-right', 18)}</a>
      <a href="${rel}catalog.html?stock=ready"><strong>Ready Stock</strong>${icon('chevron-right', 18)}</a>
      <a href="${rel}index.html#cara-pesan"><strong>Cara Pesan</strong>${icon('chevron-right', 18)}</a>
      <p class="drawer__label">Kategori</p>
      ${drawerCats}
      <p class="drawer__label">Bantuan</p>
      <a href="${rel}index.html#faq"><strong>FAQ</strong>${icon('chevron-right', 18)}</a>
    </nav>
    <div class="drawer__foot">
      <a class="btn btn--primary btn--block" href="${wa}" target="_blank" rel="noopener noreferrer">${icon('whatsapp', 18)}<span>Chat via WhatsApp</span></a>
      <p>${esc(site.waHours)}</p>
    </div>
  </aside>`;
}

function catIconForNav(c) {
  return { bottle: 'bag', lamp: 'spark', headphones: 'headset', pump: 'shield' }[c.icon] || 'bag';
}

function footer(rel) {
  const wa = genericWaHref();
  const catLinks = categories
    .map((c) => `<li><a href="${rel}catalog.html?cat=${c.slug}">${esc(c.name)}</a></li>`)
    .join('');
  return `
  <footer class="site-footer">
    <div class="container">
      <div class="footer__top">
        <div class="footer__brand">
          ${logo(rel, 'footer__logo')}
          <p>Katalog online resmi ${esc(site.legalName)}. Cek produk, stok, dan harga terbaru, lalu pesan via WhatsApp atau selesaikan pembelian di ${esc(site.marketplaceName)}.</p>
          <ul class="footer__contact">
            <li>${icon('pin', 16)}<span>${esc(site.city)}, Indonesia</span></li>
            <li>${icon('headset', 16)}<span>${esc(site.waHours)}</span></li>
            <li>${icon('mail', 16)}<a href="mailto:${esc(site.email)}">${esc(site.email)}</a></li>
          </ul>
        </div>
        <nav class="footer__cols" aria-label="Tautan footer">
          <div class="footer__col">
            <h3>Kategori</h3>
            <ul>${catLinks}<li><a href="${rel}catalog.html">Semua Produk</a></li></ul>
          </div>
          <div class="footer__col">
            <h3>Katalog</h3>
            <ul>
              <li><a href="${rel}index.html#produk-unggulan">Produk Unggulan</a></li>
              <li><a href="${rel}catalog.html?stock=ready">Ready Stock</a></li>
              <li><a href="${rel}catalog.html?sort=price-asc">Harga Terendah</a></li>
              <li><a href="${rel}index.html#kategori">Jelajahi Kategori</a></li>
            </ul>
          </div>
          <div class="footer__col">
            <h3>Bantuan</h3>
            <ul>
              <li><a href="${rel}index.html#cara-pesan">Cara Pesan</a></li>
              <li><a href="${rel}index.html#faq">FAQ</a></li>
              <li><a href="${wa}" target="_blank" rel="noopener noreferrer">Chat via WhatsApp</a></li>
              <li><a href="${esc(site.marketplaceUrl)}" target="_blank" rel="noopener noreferrer">Toko ${esc(site.marketplaceName)}</a></li>
            </ul>
          </div>
          <div class="footer__col">
            <h3>Ikuti Kami</h3>
            <ul>
              <li><a href="${esc(site.instagram)}" target="_blank" rel="noopener noreferrer">Instagram</a></li>
              <li><a href="${esc(site.tiktok)}" target="_blank" rel="noopener noreferrer">TikTok</a></li>
              <li><a href="${esc(site.marketplaceUrl)}" target="_blank" rel="noopener noreferrer">${esc(site.marketplaceName)}</a></li>
              <li><a href="mailto:${esc(site.email)}">Email</a></li>
            </ul>
          </div>
        </nav>
      </div>
      <div class="footer__meta">
        <span class="footer__loc">${icon('pin', 16)} Indonesia · ${esc(site.city)}</span>
        <div class="footer__social">
          <a href="${esc(site.instagram)}" target="_blank" rel="noopener noreferrer" aria-label="Instagram">${icon('instagram', 18)}</a>
          <a href="${esc(site.tiktok)}" target="_blank" rel="noopener noreferrer" aria-label="TikTok">${icon('tiktok', 18)}</a>
          <a href="${wa}" target="_blank" rel="noopener noreferrer" aria-label="WhatsApp">${icon('whatsapp', 18)}</a>
          <a href="${esc(site.marketplaceUrl)}" target="_blank" rel="noopener noreferrer" aria-label="${esc(site.marketplaceName)}">${icon('bag', 18)}</a>
        </div>
      </div>
      <div class="footer__pay">
        <h4>Mitra & Metode Pembayaran</h4>
        <p>${esc(site.marketplaceName)} · WhatsApp · Transfer Bank · QRIS · COD (sesuai promo marketplace)</p>
      </div>
      <div class="footer__legal">
        <span>© 2026 ${esc(site.legalName)}. Semua hak dilindungi.</span>
        <span class="footer__legal-links">
          <a href="${rel}index.html#faq">FAQ</a>
          <span title="Segera hadir">Kebijakan Privasi</span>
          <span title="Segera hadir">Syarat &amp; Ketentuan</span>
        </span>
      </div>
    </div>
    <div class="footer__bar">
      <div class="container">Harga, stok, dan promo dapat berubah sewaktu-waktu. Seluruh merek dan gambar pada POC ini adalah placeholder.</div>
    </div>
  </footer>
</body>
</html>`;
}

function breadcrumb(rel, items) {
  const parts = items.map((it, i) => {
    const last = i === items.length - 1;
    const sep = i > 0 ? `<span class="crumbs__sep" aria-hidden="true">${icon('chevron-right', 14)}</span>` : '';
    if (last || !it.href) return `${sep}<span aria-current="page">${esc(it.label)}</span>`;
    return `${sep}<a href="${it.href}">${esc(it.label)}</a>`;
  });
  return `<nav class="crumbs" aria-label="Breadcrumb"><div class="container crumbs__inner">${parts.join('')}</div></nav>`;
}

// ───────────────────────────── product card ─────────────────────────────

function badgesHtml(p, { includeSale = true } = {}) {
  const s = STOCK[p.stock];
  const pct = discountPct(p);
  return `<span class="badge ${s.cls}"><span class="badge__dot" aria-hidden="true"></span>${s.label}</span>${
    includeSale && pct ? `<span class="badge badge--sale">Hemat ${pct}%</span>` : ''
  }`;
}

function productCard(p, rel, { excerpt = true, lazy = true, src = 'katalog' } = {}) {
  const cat = catBySlug[p.category];
  const url = `${rel}p/${p.slug}.html`;
  const img = `${rel}assets/img/products/${p.slug}-1.svg`;
  const now = effectivePrice(p);
  const wa = waHref(waText(p, null, { src }));
  const canOrder = p.stock !== 'out';
  const waBtn = `<a class="btn btn--sm ${canOrder ? 'btn--primary' : 'btn--outline'} p-card__cta" href="${esc(wa)}" target="_blank" rel="noopener noreferrer" data-track="wa_click" data-product="${p.slug}" data-variant="">${icon('whatsapp', 16)}<span>${canOrder ? 'Pesan' : 'Tanya Stok'}</span></a>`;
  const secondBtn = p.shopee
    ? `<a class="btn btn--sm btn--dark" href="${esc(site.marketplaceUrl)}" target="_blank" rel="noopener noreferrer" data-track="shopee_click" data-product="${p.slug}" aria-label="Beli ${esc(p.name)} di ${esc(site.marketplaceName)}">${icon('bag', 16)}<span>${esc(site.marketplaceName)}</span></a>`
    : `<a class="btn btn--sm btn--outline" href="${url}"><span>Detail</span>${icon('chevron-right', 14)}</a>`;
  const skuSearch = [p.sku, ...p.variants.map((v) => v.sku)].join(' ').toLowerCase();
  return `<article class="p-card${p.stock === 'out' ? ' p-card--out' : ''}" data-product="${p.slug}" data-name="${esc(p.name.toLowerCase())}" data-sku="${esc(skuSearch)}" data-category="${p.category}" data-stock="${p.stock}" data-price="${now}" data-date="${p.date}" data-order="${p._order}">
    <a class="p-card__media" href="${url}" tabindex="-1" aria-hidden="true">
      <img src="${img}" alt="" width="800" height="600"${lazy ? ' loading="lazy"' : ''} decoding="async">
    </a>
    <div class="p-card__body">
      <div class="p-card__badges">${badgesHtml(p)}</div>
      <p class="p-card__meta"><span>${esc(cat.name)}</span><span>${esc(p.sku)}</span></p>
      <h3 class="p-card__title"><a href="${url}">${esc(p.name)}</a></h3>
      <p class="p-card__excerpt"${excerpt ? '' : ' hidden'}>${esc(p.summary)}</p>
      <div class="p-card__price">
        <span class="price__now">${formatIDR(now)}</span>
        ${p.promo ? `<s class="price__was">${formatIDR(p.price)}</s>` : ''}
      </div>
      <div class="p-card__actions">${waBtn}${secondBtn}</div>
    </div>
  </article>`;
}

// ───────────────────────────── home page ─────────────────────────────

function renderHome() {
  const featured = productsByDate.filter((p) => p.featured).slice(0, 6);
  const title = `${site.brand} — Katalog Produk Online | Pesan via WhatsApp atau ${site.marketplaceName}`;
  const description = `Jelajahi ${products.length} produk pilihan di katalog resmi ${site.legalName}. Cek harga, status stok, dan varian, lalu pesan via WhatsApp atau beli di ${site.marketplaceName}.`;
  const jsonLd = {
    '@context': 'https://schema.org',
    '@type': 'WebSite',
    name: site.brand,
    url: site.domain + '/',
    inLanguage: 'id-ID',
    potentialAction: {
      '@type': 'SearchAction',
      target: `${site.domain}/catalog.html?q={search_term_string}`,
      'query-input': 'required name=search_term_string',
    },
  };

  const tileCount = (slug) => products.filter((p) => p.category === slug).length;
  const catTiles = categories
    .map(
      (c) => `<a class="cat-tile" href="catalog.html?cat=${c.slug}">
        <span class="cat-tile__img"><img src="assets/img/cat-${c.slug}.svg" alt="" width="400" height="250" loading="lazy"></span>
        <span class="cat-tile__name">${esc(c.name)}</span>
        <span class="cat-tile__count">${tileCount(c.slug)} produk</span>
        <span class="cat-tile__link">Lihat Kategori ${icon('chevron-right', 14)}</span>
      </a>`
    )
    .join('');

  const benefitCards = benefits
    .map(
      (b, i) => `<article class="benefit-card">
        <span class="benefit-card__num">0${i + 1}</span>
        <h3>${esc(b.title)}</h3>
        <p>${esc(b.text)}</p>
      </article>`
    )
    .join('');

  const steps = howToSteps
    .map(
      (s, i) => `<li class="step">
        <span class="step__num" aria-hidden="true">${i + 1}</span>
        <h3>${esc(s.title)}</h3>
        <p>${esc(s.text)}</p>
      </li>`
    )
    .join('');

  const faqList = faqs
    .map(
      (f, i) => `<details class="faq__item"${i === 0 ? ' open' : ''}>
        <summary>${esc(f.q)}<span class="faq__icon" aria-hidden="true"></span></summary>
        <div class="faq__answer"><p>${esc(f.a)}</p></div>
      </details>`
    )
    .join('');

  const wa = genericWaHref();
  const readyCount = products.filter((p) => p.stock === 'ready').length;

  return `${head({
    title,
    description,
    canonicalPath: '/',
    page: 'home',
    jsonLd,
  })}
${header('', '')}
  <main id="main">
    <div class="container">
      <section class="hero" aria-labelledby="hero-title">
        <div class="hero__wedge" aria-hidden="true"></div>
        <div class="hero__media" aria-hidden="true">
          <img src="assets/img/hero-placeholder.svg" alt="" width="1600" height="900">
        </div>
        <div class="hero__content">
          <p class="hero__eyebrow"><span class="hero__eyebrow-line"></span>${esc(site.hero.eyebrow)}</p>
          <h1 class="hero__title" id="hero-title">${esc(site.hero.title)}</h1>
          <span class="title-dash title-dash--light" aria-hidden="true"></span>
          <p class="hero__copy">${esc(site.hero.copy)}</p>
          <div class="hero__actions">
            <a class="btn btn--primary btn--lg" href="catalog.html"><span>Lihat Semua Produk</span>${icon('arrow-right', 18)}</a>
            <a class="btn btn--outline-light btn--lg" href="${esc(wa)}" target="_blank" rel="noopener noreferrer">${icon('whatsapp', 18)}<span>Chat WhatsApp</span></a>
          </div>
          <dl class="hero__stats">
            <div><dt>Produk</dt><dd>${products.length}</dd></div>
            <div><dt>Kategori</dt><dd>${categories.length}</dd></div>
            <div><dt>Ready Stock</dt><dd>${readyCount}</dd></div>
          </dl>
        </div>
      </section>
    </div>

    <section class="section" id="kategori" aria-labelledby="kategori-title">
      <div class="container">
        <div class="section__head">
          <div>
            <h2 class="section__title" id="kategori-title">Jelajahi Kategori</h2>
            <span class="title-dash" aria-hidden="true"></span>
          </div>
          <a class="link-more" href="catalog.html">Lihat semua produk ${icon('chevron-right', 16)}</a>
        </div>
        <div class="cat-grid">${catTiles}</div>
      </div>
    </section>

    <section class="section section--tight" id="produk-unggulan" aria-labelledby="unggulan-title">
      <div class="container">
        <div class="section__head">
          <div>
            <h2 class="section__title" id="unggulan-title">Produk Unggulan</h2>
            <span class="title-dash" aria-hidden="true"></span>
            <p class="section__lead">Pilihan terlaris dan terbaru dari tim kami — lengkap dengan harga, status stok, dan tombol pesan cepat.</p>
          </div>
          <a class="link-more" href="catalog.html">Lihat semua produk ${icon('chevron-right', 16)}</a>
        </div>
        <div class="product-grid">${featured.map((p) => productCard(p, '', { src: 'home' })).join('')}</div>
      </div>
    </section>

    <section class="dark-band" aria-labelledby="band-title">
      <div class="container dark-band__inner">
        <div class="dark-band__copy">
          <p class="eyebrow eyebrow--light">Butuh bantuan memilih produk?</p>
          <h2 id="band-title">Tanya stok, varian, atau pengiriman langsung ke tim kami.</h2>
          <p>Balasan cepat di jam operasional (${esc(site.waHours)}). Atau selesaikan pesanan Anda di ${esc(site.marketplaceName)} dengan gratis ongkir dan COD sesuai promo yang berlaku.</p>
        </div>
        <div class="dark-band__actions">
          <a class="btn btn--primary btn--lg" href="${esc(wa)}" target="_blank" rel="noopener noreferrer">${icon('whatsapp', 18)}<span>Chat via WhatsApp</span></a>
          <a class="btn btn--outline-light btn--lg" href="${esc(site.marketplaceUrl)}" target="_blank" rel="noopener noreferrer">${icon('bag', 18)}<span>Kunjungi ${esc(site.marketplaceName)}</span>${icon('external', 14)}</a>
        </div>
      </div>
    </section>

    <section class="section" id="kenapa" aria-labelledby="kenapa-title">
      <div class="container">
        <div class="section__head section__head--center">
          <div>
            <h2 class="section__title" id="kenapa-title">Kenapa Belanja Lewat Katalog Kami?</h2>
            <span class="title-dash title-dash--center" aria-hidden="true"></span>
          </div>
        </div>
        <div class="benefit-grid">${benefitCards}</div>
      </div>
    </section>

    <section class="section section--gray" id="cara-pesan" aria-labelledby="cara-title">
      <div class="container">
        <div class="section__head">
          <div>
            <h2 class="section__title" id="cara-title">Cara Pesan dalam 3 Langkah</h2>
            <span class="title-dash" aria-hidden="true"></span>
          </div>
          <p class="section__lead section__lead--right">Tanpa keranjang belanja, tanpa daftar akun. Anda tetap menyelesaikan pembayaran melalui kanal yang sudah terpercaya.</p>
        </div>
        <ol class="steps">${steps}</ol>
      </div>
    </section>

    <section class="section" id="faq" aria-labelledby="faq-title">
      <div class="container">
        <div class="section__head section__head--center">
          <div>
            <h2 class="section__title" id="faq-title">Pertanyaan yang Sering Diajukan</h2>
            <span class="title-dash title-dash--center" aria-hidden="true"></span>
          </div>
        </div>
        <div class="faq">${faqList}</div>
      </div>
    </section>
  </main>
${footer('')}`;
}

// ───────────────────────────── catalog page ─────────────────────────────

function renderCatalog() {
  const title = `Semua Produk — ${site.brand} | Katalog Online`;
  const description = `Cari produk berdasarkan kategori, nama, atau SKU. Filter hanya Ready Stock dan urutkan berdasarkan harga terbaru di katalog ${site.brand}.`;
  const jsonLd = {
    '@context': 'https://schema.org',
    '@type': 'CollectionPage',
    name: 'Semua Produk',
    url: `${site.domain}/catalog.html`,
    isPartOf: { '@type': 'WebSite', name: site.brand, url: site.domain + '/' },
  };

  const catRadios = categories
    .map((c) => {
      const count = products.filter((p) => p.category === c.slug).length;
      return `<label class="filter-opt">
        <input type="radio" name="cat" value="${c.slug}">
        <span class="filter-opt__box" aria-hidden="true"></span>
        <span class="filter-opt__label">${esc(c.name)}</span>
        <span class="filter-opt__count">${count}</span>
      </label>`;
    })
    .join('');

  const cards = productsByDate.map((p) => productCard(p, '', { src: 'katalog' })).join('');

  return `${head({
    title,
    description,
    canonicalPath: '/catalog.html',
    page: 'catalog',
    jsonLd,
  })}
${header('', 'catalog')}
  ${breadcrumb('', [{ label: 'Beranda', href: 'index.html' }, { label: 'Semua Produk' }])}
  <main id="main" class="catalog-page">
    <div class="container">
      <header class="page-head" id="catalog-top">
        <h1 class="page-title">Semua Produk</h1>
        <span class="title-dash" aria-hidden="true"></span>
        <p class="page-lead">Temukan produk yang Anda butuhkan dari ${products.length} item dalam ${categories.length} kategori. Gunakan filter kategori, pencarian nama atau SKU, dan tombol <strong>Hanya Ready Stock</strong> untuk melihat produk yang langsung tersedia.</p>
      </header>

      <div class="catalog-layout">
        <aside class="filters" aria-label="Filter produk">
          <button class="filters__toggle" id="filters-toggle" type="button" aria-expanded="false" aria-controls="filter-panel">
            <span>${icon('filter', 18)} Filter Produk</span>
            <span class="filters__toggle-meta"><span id="filters-toggle-count">Semua</span>${icon('chevron-down', 16)}</span>
          </button>
          <div class="filters__panel" id="filter-panel">
            <div class="filters__group">
              <h2 class="filters__title">Kategori</h2>
              <div class="filter-opt-list" role="radiogroup" aria-label="Kategori">
                <label class="filter-opt">
                  <input type="radio" name="cat" value="" checked>
                  <span class="filter-opt__box" aria-hidden="true"></span>
                  <span class="filter-opt__label">Semua Kategori</span>
                  <span class="filter-opt__count">${products.length}</span>
                </label>
                ${catRadios}
              </div>
            </div>
            <div class="filters__group">
              <h2 class="filters__title">Ketersediaan</h2>
              <label class="filter-opt filter-opt--check">
                <input type="checkbox" id="catalog-instock">
                <span class="filter-opt__box filter-opt__box--check" aria-hidden="true">${icon('check', 12)}</span>
                <span class="filter-opt__label">Hanya Ready Stock</span>
                <span class="filter-opt__count">${products.filter((p) => p.stock === 'ready').length}</span>
              </label>
              <p class="filters__note">Produk Pre-Order dan Habis tetap ditampilkan agar mudah Anda temukan, dengan status yang jelas.</p>
            </div>
            <div class="filters__group filters__group--last">
              <button class="btn btn--outline btn--sm btn--block" type="button" id="catalog-reset">${icon('close', 14)}<span>Reset Semua Filter</span></button>
            </div>
            <div class="filters__help">
              <p><strong>Tidak menemukan produk?</strong></p>
              <p>Tim kami siap membantu mencari varian atau ukuran yang Anda butuhkan.</p>
              <a class="btn btn--primary btn--sm btn--block" href="${esc(genericWaHref())}" target="_blank" rel="noopener noreferrer">${icon('whatsapp', 16)}<span>Tanya via WhatsApp</span></a>
            </div>
          </div>
        </aside>

        <div class="catalog-main">
          <div class="toolbar" role="search" aria-label="Cari dan urutkan produk">
            <div class="toolbar__search">
              ${icon('search', 18)}
              <label class="sr-only" for="catalog-q">Cari nama produk atau SKU</label>
              <input id="catalog-q" type="search" placeholder="Cari nama produk atau SKU, mis. TKO-DP-001" autocomplete="off">
            </div>
            <div class="toolbar__sort">
              <label for="catalog-sort">Urutkan</label>
              <select id="catalog-sort">
                <option value="newest">Terbaru</option>
                <option value="price-asc">Harga Terendah</option>
                <option value="price-desc">Harga Tertinggi</option>
              </select>
            </div>
          </div>
          <div class="toolbar__meta">
            <p class="result-count" id="result-count" aria-live="polite">Menampilkan 1–9 dari ${products.length} produk</p>
            <div class="active-chips" id="active-chips"></div>
          </div>

          <div class="product-grid" id="product-grid">${cards}</div>

          <div class="empty-state" id="empty-state" hidden>
            <span class="empty-state__icon">${icon('search', 28)}</span>
            <h2>Produk tidak ditemukan</h2>
            <p>Coba gunakan kata kunci lain, pilih kategori berbeda, atau reset semua filter.</p>
            <button class="btn btn--primary" type="button" data-reset-filters>Reset Semua Filter</button>
          </div>

          <nav class="pagination" id="pagination" aria-label="Navigasi halaman produk"></nav>
        </div>
      </div>
    </div>
  </main>
${footer('')}`;
}

// ───────────────────────────── product page ─────────────────────────────

function renderProduct(p) {
  const rel = '../';
  const cat = catBySlug[p.category];
  const url = `${rel}p/${p.slug}.html`;
  const imgRel = (i) => `${rel}assets/img/products/${p.slug}-${i + 1}.svg`;
  const now = effectivePrice(p);
  const pct = discountPct(p);
  const s = STOCK[p.stock];
  const variants = p.variants.length ? p.variants : [null];
  const defaultVariant = p.variants.length ? p.variants[0] : null;
  const defaultStock = defaultVariant ? defaultVariant.stock : p.stock;
  const title = `${p.name} — ${cat.name} | ${site.brand}`;
  const description = p.summary;
  const canonicalPath = `/p/${p.slug}`;
  const wa = waHref(waText(p, defaultVariant, { src: 'wa' }));
  const outNow = defaultStock === 'out';
  const related = productsByDate.filter((x) => x.category === p.category && x.slug !== p.slug).slice(0, 4);
  const relatedFallback = productsByDate.filter((x) => x.slug !== p.slug && x.category !== p.category);

  const jsonLd = {
    '@context': 'https://schema.org',
    '@type': 'Product',
    name: p.name,
    image: [1, 2, 3, 4].map((i) => abs(`assets/img/products/${p.slug}-${i}.svg`)),
    description: p.summary,
    sku: p.sku,
    category: cat.name,
    brand: { '@type': 'Brand', name: site.brand },
    offers: {
      '@type': 'Offer',
      url: `${site.domain}/p/${p.slug}`,
      priceCurrency: 'IDR',
      price: String(now),
      availability: AVAILABILITY_SCHEMA[defaultStock],
      itemCondition: 'https://schema.org/NewCondition',
      seller: { '@type': 'Organization', name: site.legalName },
    },
  };

  const extraMeta = `<meta property="product:price:amount" content="${now}">
  <meta property="product:price:currency" content="IDR">
  <meta property="product:availability" content="${defaultStock === 'ready' ? 'in stock' : defaultStock === 'preorder' ? 'preorder' : 'out of stock'}">`;

  const thumbs = [1, 2, 3, 4]
    .map(
      (i, idx) => `<button class="pdp-thumb${idx === 0 ? ' is-active' : ''}" type="button" data-src="${imgRel(idx)}" data-alt="${esc(p.name)} — foto placeholder ${idx + 1}" aria-label="Tampilkan foto ${idx + 1}" aria-pressed="${idx === 0}">
        <img src="${imgRel(idx)}" alt="" width="800" height="600" loading="lazy">
      </button>`
    )
    .join('');

  const specRows = p.specs
    .map(([k, v]) => `<tr><th scope="row">${esc(k)}</th><td>${esc(v)}</td></tr>`)
    .join('');

  const keySpecs = p.specs.slice(0, 3);

  const variantBlock = p.variants.length
    ? `<div class="pdp-variants">
        <p class="pdp-label">Pilih Varian: <strong id="variant-selected">${esc(p.variants[0].label)}</strong></p>
        <div class="variant-list" role="group" aria-label="Pilihan varian">
          ${p.variants
            .map(
              (v, i) => `<button class="variant${i === 0 ? ' is-selected' : ''}${v.stock === 'out' ? ' is-out' : ''}" type="button" data-variant="${i}" aria-pressed="${i === 0}">
                <span>${esc(v.label)}</span>${v.stock === 'out' ? '<small>Habis</small>' : v.stock === 'preorder' ? '<small>Pre-Order</small>' : ''}
              </button>`
            )
            .join('')}
        </div>
      </div>`
    : '';

  const pdpData = {
    slug: p.slug,
    name: p.name,
    sku: p.sku,
    price: p.price,
    promo: p.promo,
    stock: p.stock,
    variants: p.variants,
    waNumber: site.waNumber,
    brand: site.brand,
    greeting: site.waGreeting,
    domain: site.domain,
    shopee: p.shopee,
    marketplaceName: site.marketplaceName,
  };

  const hintText =
    defaultStock === 'ready'
      ? 'Biasanya dikirim dalam 1–2 hari kerja setelah pembayaran dikonfirmasi.'
      : defaultStock === 'preorder'
        ? 'Varian ini tersedia melalui pre-order (estimasi 7–14 hari kerja).'
        : 'Varian ini sedang habis. Hubungi kami via WhatsApp untuk informasi restock.';

  const shopeeBtn = p.shopee
    ? `<a class="btn btn--dark btn--lg btn--block" id="cta-shopee" href="${esc(site.marketplaceUrl)}" target="_blank" rel="noopener noreferrer" data-track="shopee_click">${icon('bag', 18)}<span>Beli di ${esc(site.marketplaceName)}</span>${icon('external', 14)}</a>`
    : '';

  const stickyShopee = p.shopee
    ? `<a class="btn btn--dark sticky-buy__shopee" id="sticky-shopee" href="${esc(site.marketplaceUrl)}" target="_blank" rel="noopener noreferrer" data-track="shopee_click" aria-label="Beli di ${esc(site.marketplaceName)}">${icon('bag', 18)}<span>${esc(site.marketplaceName)}</span></a>`
    : '';

  const relatedCards = related.length
    ? related.map((r) => productCard(r, rel, { excerpt: false, src: 'related' })).join('')
    : relatedFallback.slice(0, 4).map((r) => productCard(r, rel, { excerpt: false, src: 'related' })).join('');

  const benefitCards = benefits
    .map(
      (b, i) => `<article class="benefit-card">
        <span class="benefit-card__num">0${i + 1}</span>
        <h3>${esc(b.title)}</h3>
        <p>${esc(b.text)}</p>
      </article>`
    )
    .join('');

  return `${head({
    title,
    description,
    canonicalPath,
    rel,
    ogType: 'product',
    ogImage: imgRel(0),
    extraMeta,
    jsonLd,
    page: 'product',
    bodyAttrs: `data-slug="${p.slug}"`,
  })}
${header(rel, 'kategori')}
  ${breadcrumb(rel, [
    { label: 'Beranda', href: `${rel}index.html` },
    { label: 'Semua Produk', href: `${rel}catalog.html` },
    { label: cat.name, href: `${rel}catalog.html?cat=${cat.slug}` },
    { label: p.name },
  ])}
  <main id="main" class="pdp">
    <div class="container">
      <div class="pdp-top">
        <section class="pdp-gallery" aria-label="Galeri foto produk">
          <div class="pdp-stage" id="pdp-stage">
            <img id="pdp-main-img" src="${imgRel(0)}" alt="${esc(p.name)} — foto placeholder 1" width="800" height="600">
            <span class="pdp-stage__tag">Foto placeholder</span>
          </div>
          <div class="pdp-thumbs" role="group" aria-label="Pilih foto produk">${thumbs}</div>
          <p class="pdp-swipe-hint">${icon('scan', 15)} Geser foto untuk melihat tampilan lain</p>
        </section>

        <section class="pdp-info" aria-labelledby="pdp-title">
          <p class="pdp-cat"><a href="${rel}catalog.html?cat=${cat.slug}">${esc(cat.name)}</a></p>
          <h1 class="pdp-title" id="pdp-title">${esc(p.name)}</h1>
          <p class="pdp-sku">SKU: <span id="pdp-sku">${esc(p.sku)}</span></p>

          <div class="pdp-badges">
            <span class="badge ${STOCK[defaultStock].cls}" id="pdp-badge"><span class="badge__dot" aria-hidden="true"></span><span id="pdp-badge-text">${STOCK[defaultStock].label}</span></span>
            <span class="badge badge--sale" id="pdp-sale-badge"${pct ? '' : ' hidden'}>Hemat <span id="pdp-sale-pct">${pct}</span>%</span>
          </div>

          <div class="pdp-price" aria-live="polite">
            <span class="pdp-price__now" id="price-now">${formatIDR(now)}</span>
            <s class="pdp-price__was" id="price-was"${p.promo ? '' : ' hidden'}>${formatIDR(p.price)}</s>
            <span class="pdp-price__save" id="price-save"${p.promo ? '' : ' hidden'}>Hemat ${formatIDR(p.price - now)} (${pct}%)</span>
          </div>

          <p class="pdp-summary">${esc(p.summary)}</p>

          ${variantBlock}

          <div class="pdp-cta">
            <a class="btn btn--primary btn--lg btn--block" id="cta-wa" href="${esc(wa)}" target="_blank" rel="noopener noreferrer" data-track="wa_click">${icon('whatsapp', 18)}<span id="cta-wa-label">${outNow ? 'Tanya Ketersediaan via WhatsApp' : 'Pesan via WhatsApp'}</span></a>
            ${shopeeBtn}
            <p class="pdp-hint" id="pdp-hint">${icon('shield', 15)}<span>${hintText}</span></p>
          </div>

          <div class="pdp-keyspecs">
            <h2 class="pdp-keyspecs__title">Spesifikasi Utama</h2>
            <dl>
              <div><dt>SKU</dt><dd id="spec-sku">${esc(defaultVariant ? defaultVariant.sku : p.sku)}</dd></div>
              ${keySpecs.map(([k, v]) => `<div><dt>${esc(k)}</dt><dd>${esc(v)}</dd></div>`).join('')}
              <div><dt>Ketersediaan</dt><dd id="spec-stock">${STOCK[defaultStock].label}</dd></div>
            </dl>
          </div>

          <div class="pdp-share">
            <span class="pdp-share__label">Bagikan produk ini</span>
            <button class="btn btn--outline btn--sm" type="button" data-copy-url="${esc(site.domain)}/p/${p.slug}">${icon('link', 15)}<span data-copy-label>Salin Tautan</span></button>
            <a class="btn btn--outline btn--sm" href="${waHref(`Lihat produk ini: ${p.name} — ${formatIDR(now)} ${site.domain}/p/${p.slug}`)}" target="_blank" rel="noopener noreferrer">${icon('whatsapp', 15)}<span>Bagikan ke WhatsApp</span></a>
          </div>
        </section>
      </div>
    </div>

    <section class="section pdp-overview" aria-labelledby="deskripsi-title">
      <div class="container container--narrow">
        <h2 class="section__title section__title--center" id="deskripsi-title">Deskripsi Produk</h2>
        <span class="title-dash title-dash--center" aria-hidden="true"></span>
        <div class="prose">
          ${p.description.map((para) => `<p>${esc(para)}</p>`).join('')}
        </div>
      </div>
    </section>

    <section class="section section--gray" aria-labelledby="kenapa-produk-title">
      <div class="container">
        <div class="section__head section__head--center">
          <div>
            <h2 class="section__title" id="kenapa-produk-title">Kenapa Belanja di ${esc(site.brand)}?</h2>
            <span class="title-dash title-dash--center" aria-hidden="true"></span>
          </div>
        </div>
        <div class="benefit-grid">${benefitCards}</div>
      </div>
    </section>

    <section class="section" id="spesifikasi" aria-labelledby="spek-title">
      <div class="container container--narrow">
        <h2 class="section__title section__title--center" id="spek-title">Spesifikasi Produk</h2>
        <span class="title-dash title-dash--center" aria-hidden="true"></span>
        <div class="spec-card">
          <table class="spec-table">
            <caption class="sr-only">Spesifikasi lengkap ${esc(p.name)}</caption>
            <tbody>${specRows}</tbody>
          </table>
        </div>
        <p class="spec-note">${icon('shield', 15)}<span>Spesifikasi dan kelengkapan paket dapat berubah sewaktu-waktu. Konfirmasi detail terbaru melalui WhatsApp sebelum memesan.</span></p>
      </div>
    </section>

    <section class="section section--tight" aria-labelledby="terkait-title">
      <div class="container">
        <div class="section__head section__head--center">
          <div>
            <h2 class="section__title" id="terkait-title">Produk Terkait</h2>
            <span class="title-dash title-dash--center" aria-hidden="true"></span>
            <p class="section__lead section__lead--center">Produk lain dari kategori ${esc(cat.name)}.</p>
          </div>
        </div>
        <div class="product-grid product-grid--4 related">${relatedCards}</div>
      </div>
    </section>
  </main>

  <div class="sticky-buy" role="region" aria-label="Pesan cepat">
    <div class="sticky-buy__price">
      <span class="sticky-buy__label">Harga</span>
      <strong id="sticky-price">${formatIDR(now)}</strong>
    </div>
    <a class="btn btn--primary sticky-buy__wa" id="sticky-wa" href="${esc(wa)}" target="_blank" rel="noopener noreferrer" data-track="wa_click">${icon('whatsapp', 18)}<span id="sticky-wa-label">${outNow ? 'Tanya Stok' : 'Pesan via WA'}</span></a>
    ${stickyShopee}
  </div>

  <script id="pdp-data" type="application/json">${JSON.stringify(pdpData).replace(/</g, '\\u003c')}</script>
${footer(rel)}`;
}

// ───────────────────────────── build ─────────────────────────────

function copyDir(from, to) {
  fs.mkdirSync(to, { recursive: true });
  for (const entry of fs.readdirSync(from, { withFileTypes: true })) {
    const src = path.join(from, entry.name);
    const dest = path.join(to, entry.name);
    if (entry.isDirectory()) copyDir(src, dest);
    else fs.copyFileSync(src, dest);
  }
}

function write(relPath, content) {
  const full = path.join(ROOT, relPath);
  fs.mkdirSync(path.dirname(full), { recursive: true });
  fs.writeFileSync(full, content);
}

function build() {
  // static assets
  copyDir(path.join(SRC, 'assets'), path.join(ROOT, 'assets'));

  // placeholder images
  for (const p of products) {
    for (let i = 0; i < 4; i++) write(`assets/img/products/${p.slug}-${i + 1}.svg`, productSvg(p, i));
  }
  for (const c of categories) write(`assets/img/cat-${c.slug}.svg`, categoryTileSvg(c));
  write('assets/img/hero-placeholder.svg', heroSvg());
  write(
    'assets/img/og-placeholder.svg',
    `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 1200 630" width="1200" height="630">
  <rect width="1200" height="630" fill="#111"/>
  <path d="M1200 630V430L860 630Z" fill="#FFCD11"/>
  <path d="M0 0H160L0 170Z" fill="#FFCD11"/>
  <rect x="520" y="215" width="200" height="200" rx="28" fill="#fff"/>
  <g transform="translate(620 315) scale(1.02)">${categoryIcon('bottle')}</g>
  <text x="80" y="120" font-family="Arial, Helvetica, sans-serif" font-size="30" font-weight="700" letter-spacing="4" fill="#FFCD11">TOKO</text>
  <text x="520" y="500" text-anchor="middle" font-family="Arial, Helvetica, sans-serif" font-size="26" fill="#ffffff" fill-opacity=".8">OG IMAGE PLACEHOLDER · 1200 × 630</text>
</svg>
`
  );

  // pages
  write('index.html', renderHome());
  write('catalog.html', renderCatalog());
  for (const p of products) write(`p/${p.slug}.html`, renderProduct(p));

  // sitemap + robots
  const newest = productsByDate[0].date;
  const urls = [
    `<url><loc>${site.domain}/</loc><lastmod>${newest}</lastmod><changefreq>weekly</changefreq><priority>1.0</priority></url>`,
    `<url><loc>${site.domain}/catalog.html</loc><lastmod>${newest}</lastmod><changefreq>daily</changefreq><priority>0.9</priority></url>`,
    ...productsByDate.map(
      (p) =>
        `<url><loc>${site.domain}/p/${p.slug}</loc><lastmod>${p.date}</lastmod><changefreq>weekly</changefreq><priority>0.8</priority></url>`
    ),
  ];
  write(
    'sitemap.xml',
    `<?xml version="1.0" encoding="UTF-8"?>\n<urlset xmlns="http://www.sitemaps.org/schemas/sitemap/0.9">\n  ${urls.join('\n  ')}\n</urlset>\n`
  );
  write(
    'robots.txt',
    `User-agent: *\nAllow: /\nDisallow: /admin\nDisallow: /go/\n\n# Placeholder domain — replace with the production .id domain.\nSitemap: ${site.domain}/sitemap.xml\n`
  );

  console.log(`Built ${2 + products.length} HTML pages, ${products.length * 4 + categories.length + 2} SVG placeholders, sitemap.xml, robots.txt → ${ROOT}`);
}

build();
