/* Storefront behaviour: progressive enhancement over server-rendered HTML + htmx. */
(() => {
  'use strict';

  const $ = (sel, root = document) => root.querySelector(sel);
  const $$ = (sel, root = document) => Array.from(root.querySelectorAll(sel));
  const body = document.body;
  const page = body.dataset.page || '';
  const params = new URLSearchParams(location.search);
  const srcParam = params.get('src') || '';
  const reducedMotion = window.matchMedia('(prefers-reduced-motion: reduce)').matches;

  const formatIDR = (n) => 'Rp' + String(Math.round(Number(n))).replace(/\B(?=(\d{3})+(?!\d))/g, '.');

  // ── header: mobile drawer + category dropdown ────────────────────────────
  const drawer = $('#mobile-drawer');
  const backdrop = $('.drawer-backdrop');
  const drawerOpenBtn = $('[data-drawer-open]');

  function setDrawer(open) {
    if (!drawer) return;
    drawer.hidden = !open;
    if (backdrop) backdrop.hidden = !open;
    body.classList.toggle('no-scroll', open);
    if (drawerOpenBtn) drawerOpenBtn.setAttribute('aria-expanded', String(open));
    if (open) {
      const closeBtn = $('[data-drawer-close]', drawer);
      if (closeBtn) closeBtn.focus();
    } else if (drawerOpenBtn && drawer.contains(document.activeElement)) {
      drawerOpenBtn.focus();
    }
  }

  if (drawerOpenBtn && drawer) {
    drawerOpenBtn.addEventListener('click', () => setDrawer(true));
    $$('[data-drawer-close]').forEach((el) => el.addEventListener('click', () => setDrawer(false)));
    $$('.drawer__nav a, .drawer__foot a', drawer).forEach((a) => a.addEventListener('click', () => setDrawer(false)));
  }

  document.addEventListener('click', (e) => {
    $$('.nav-dd[open]').forEach((d) => {
      if (!d.contains(e.target)) d.removeAttribute('open');
    });
  });

  document.addEventListener('keydown', (e) => {
    if (e.key !== 'Escape') return;
    if (drawer && !drawer.hidden) setDrawer(false);
    $$('.nav-dd[open]').forEach((d) => d.removeAttribute('open'));
  });

  // ── catalog listing: htmx swaps the results; URL state is managed here ────
  function initCatalog() {
    const form = $('#filter-form');
    const results = $('#catalog-results');
    if (!form || !results || page !== 'catalog') return;

    const qInput = $('#catalog-q');
    const sortSelect = $('#catalog-sort');
    const inStock = $('#catalog-instock');
    const catRadios = $$('input[name="cat"]', form);
    const toggleBtn = $('#filters-toggle');
    const filterPanel = $('#filter-panel');
    let lastURL = location.pathname + location.search;
    let pushNext = true;
    let pendingScroll = false;

    const cleanParams = (u) => {
      const clean = new URLSearchParams();
      const q = (u.searchParams.get('q') || '').trim();
      if (q) clean.set('q', q);
      if (form.dataset.mode === 'all') {
        const c = u.searchParams.get('cat') || '';
        if (c) clean.set('cat', c);
      }
      if (u.searchParams.get('stock') === 'ready') clean.set('stock', 'ready');
      const s = u.searchParams.get('sort');
      if (s === 'price-asc' || s === 'price-desc') clean.set('sort', s);
      const pg = parseInt(u.searchParams.get('page') || '1', 10);
      if (pg > 1) clean.set('page', String(pg));
      const qs = clean.toString();
      return u.pathname + (qs ? '?' + qs : '');
    };

    const syncControls = () => {
      const p = new URLSearchParams(location.search);
      const q = p.get('q') || '';
      if (qInput && qInput.value !== q) qInput.value = q;
      if (sortSelect) {
        const s = p.get('sort');
        const v = s === 'price-asc' || s === 'price-desc' ? s : 'newest';
        if (sortSelect.value !== v) sortSelect.value = v;
      }
      if (inStock) inStock.checked = p.get('stock') === 'ready';
      const cat = p.get('cat') || '';
      catRadios.forEach((r) => {
        r.checked = r.value === cat;
      });
    };

    const urlFromRequest = (detail) => {
      const rc = detail.requestConfig || {};
      let u;
      try {
        u = new URL(rc.path || location.pathname, location.origin);
      } catch {
        return null;
      }
      // htmx passes the complete submitted query for GET requests (form fields or link query).
      if (rc.verb === 'get' && rc.parameters && typeof rc.parameters === 'object') {
        for (const [k, v] of Object.entries(rc.parameters)) {
          if (v === '' || v === null || v === undefined) u.searchParams.delete(k);
          else u.searchParams.set(k, String(v));
        }
      }
      if (u.origin !== location.origin || u.pathname !== location.pathname) return null;
      return cleanParams(u);
    };

    document.body.addEventListener('htmx:beforeRequest', (e) => {
      // Typing in the search box replaces the current entry instead of pushing one per request.
      const elt = e.detail && e.detail.elt;
      pushNext = !(elt && elt.id === 'catalog-q');
    });

    document.body.addEventListener('htmx:afterRequest', (e) => {
      if (!e.detail || !e.detail.successful) return;
      const url = urlFromRequest(e.detail);
      if (!url) return;
      const cur = location.pathname + location.search;
      if (url === cur) return;
      try {
        if (pushNext) history.pushState({ catalog: true }, '', url);
        else history.replaceState({ catalog: true }, '', url);
      } catch {
        /* ignore */
      }
      lastURL = url;
    });

    document.body.addEventListener('htmx:afterSettle', (e) => {
      if (!e.target || e.target.id !== 'catalog-results') return;
      syncControls();
      lastURL = location.pathname + location.search;
      if (pendingScroll) {
        pendingScroll = false;
        const top = $('#catalog-top');
        if (top) {
          const reduce = window.matchMedia('(prefers-reduced-motion: reduce)').matches;
          top.scrollIntoView({ behavior: reduce ? 'auto' : 'smooth', block: 'start' });
        }
      }
    });

    // Scroll back to the top of the listing after pagination clicks.
    document.addEventListener('click', (e) => {
      const a = e.target.closest('#pagination a.page-btn');
      if (a) pendingScroll = true;
    });

    // Initial load: strip noisy params (q=&cat=&sort=newest) from the URL.
    try {
      const initial = cleanParams(new URL(location.href));
      if (initial !== location.pathname + location.search) history.replaceState(history.state, '', initial);
    } catch {
      /* ignore */
    }

    // Back/forward: reload the server-rendered page for the restored URL (htmx history is disabled).
    window.addEventListener('popstate', () => {
      if (location.pathname + location.search !== lastURL) location.reload();
    });

    // Mobile filter panel: collapsed by default on small screens.
    function setFilterOpen(open) {
      if (!filterPanel || !toggleBtn) return;
      filterPanel.classList.toggle('is-collapsed', !open);
      toggleBtn.setAttribute('aria-expanded', String(open));
    }
    if (toggleBtn && filterPanel) {
      toggleBtn.addEventListener('click', () => setFilterOpen(toggleBtn.getAttribute('aria-expanded') !== 'true'));
      setFilterOpen(false);
    }
  }

  // ── product detail: gallery, variants, copy link, view beacon ─────────────
  function initProduct() {
    const dataEl = $('#pdp-data');
    if (!dataEl || page !== 'product') return;
    let data;
    try {
      data = JSON.parse(dataEl.textContent);
    } catch {
      return;
    }
    const byId = (id) => document.getElementById(id);
    const variants = data.variants || [];
    let selected = variants.length ? 0 : -1;

    const mainImg = byId('pdp-main-img');
    const stage = byId('pdp-stage');
    const thumbs = $$('.pdp-thumb');
    const variantBtns = $$('.variant');
    const ctaWa = byId('cta-wa');
    const ctaWaLabel = byId('cta-wa-label');
    const stickyWa = byId('sticky-wa');
    const stickyWaLabel = byId('sticky-wa-label');
    const shopeeBtns = [byId('cta-shopee'), byId('sticky-shopee')].filter(Boolean);
    const hintEl = byId('pdp-hint');
    const badgeEl = byId('pdp-badge');
    const badgeTextEl = byId('pdp-badge-text');
    const saleBadge = byId('pdp-sale-badge');
    const salePctEl = byId('pdp-sale-pct');
    const priceNow = byId('price-now');
    const priceWas = byId('price-was');
    const priceSave = byId('price-save');
    const variantLabelEl = byId('variant-selected');
    const skuEl = byId('pdp-sku');
    const specSku = byId('spec-sku');
    const specStock = byId('spec-stock');
    const stickyPrice = byId('sticky-price');

    const STOCK_LABEL = { ready: 'Ready Stock', preorder: 'Pre-Order', out: 'Habis / Out of Stock' };
    const STOCK_CLASS = { ready: 'badge--ready', preorder: 'badge--preorder', out: 'badge--out' };

    const currentVariant = () => (selected >= 0 ? variants[selected] : null);
    const currentStock = () => {
      const v = currentVariant();
      return v ? v.stock : data.stock;
    };

    function priceInfo() {
      const v = currentVariant();
      if (v && v.price != null) return { now: Number(v.price), was: 0 };
      if (data.promo != null) return { now: Number(data.promo), was: Number(data.price) };
      return { now: Number(data.price), was: 0 };
    }

    function applyVariant(index) {
      selected = index;
      const v = currentVariant();
      const stock = currentStock();
      const info = priceInfo();
      const label = v ? v.label : '';

      variantBtns.forEach((btn, i) => {
        const on = i === selected;
        btn.classList.toggle('is-selected', on);
        btn.setAttribute('aria-pressed', String(on));
      });

      if (variantLabelEl) variantLabelEl.textContent = label;
      const sku = v ? v.sku : data.sku;
      if (skuEl) skuEl.textContent = sku;
      if (specSku) specSku.textContent = sku;

      if (badgeEl) {
        badgeEl.classList.remove('badge--ready', 'badge--preorder', 'badge--out');
        badgeEl.classList.add(STOCK_CLASS[stock] || 'badge--out');
      }
      if (badgeTextEl) badgeTextEl.textContent = STOCK_LABEL[stock] || STOCK_LABEL.out;
      if (specStock) specStock.textContent = STOCK_LABEL[stock] || STOCK_LABEL.out;

      if (priceNow) priceNow.textContent = formatIDR(info.now);
      if (stickyPrice) stickyPrice.textContent = formatIDR(info.now);

      const hasWas = info.was > info.now;
      if (priceWas) {
        priceWas.hidden = !hasWas;
        if (hasWas) priceWas.textContent = formatIDR(info.was);
      }
      const pct = hasWas ? Math.round((info.was - info.now) * 100 / info.was) : 0;
      if (saleBadge) saleBadge.hidden = !pct;
      if (salePctEl) salePctEl.textContent = String(pct);
      if (priceSave) {
        priceSave.hidden = !pct;
        priceSave.textContent = pct ? 'Hemat ' + formatIDR(info.was - info.now) + ' (' + pct + '%)' : '';
      }

      const isOut = stock === 'out';
      const href = data.waBase + '?src=' + encodeURIComponent(data.waSrc) + (v ? '&v=' + v.id : '');
      const waLabel = (data.waLabels && data.waLabels[stock]) || (isOut ? 'Tanya Ketersediaan via WhatsApp' : 'Pesan via WhatsApp');
      if (ctaWa) {
        ctaWa.href = href;
        ctaWa.dataset.variant = label;
      }
      if (ctaWaLabel) ctaWaLabel.textContent = waLabel;
      if (stickyWa) {
        stickyWa.href = href;
        stickyWa.dataset.variant = label;
      }
      if (stickyWaLabel) stickyWaLabel.textContent = isOut ? 'Tanya Stok' : 'Pesan via WA';
      shopeeBtns.forEach((b) => {
        b.dataset.variant = label;
      });
      if (hintEl) {
        const span = hintEl.querySelector('span');
        if (span) span.textContent = (data.hints && data.hints[stock]) || '';
      }
    }

    variantBtns.forEach((btn) => btn.addEventListener('click', () => applyVariant(Number(btn.dataset.variant))));

    // gallery
    let activeThumb = 0;
    function setImage(index) {
      if (!thumbs.length) return;
      activeThumb = ((index % thumbs.length) + thumbs.length) % thumbs.length;
      const t = thumbs[activeThumb];
      if (mainImg) {
        mainImg.src = t.dataset.src;
        mainImg.alt = t.dataset.alt || '';
      }
      thumbs.forEach((b, i) => {
        const on = i === activeThumb;
        b.classList.toggle('is-active', on);
        b.setAttribute('aria-pressed', String(on));
      });
    }
    thumbs.forEach((b, i) => b.addEventListener('click', () => setImage(i)));

    // touch swipe
    let startX = null;
    let startY = null;
    if (stage) {
      stage.addEventListener(
        'touchstart',
        (e) => {
          const t = e.changedTouches[0];
          startX = t.clientX;
          startY = t.clientY;
        },
        { passive: true }
      );
      stage.addEventListener(
        'touchend',
        (e) => {
          if (startX == null) return;
          const t = e.changedTouches[0];
          const dx = t.clientX - startX;
          const dy = t.clientY - startY;
          startX = null;
          startY = null;
          if (Math.abs(dx) > 42 && Math.abs(dx) > Math.abs(dy) * 1.4) {
            setImage(activeThumb + (dx < 0 ? 1 : -1));
          }
        },
        { passive: true }
      );
    }

    // copy link
    async function copyText(text) {
      try {
        if (navigator.clipboard && window.isSecureContext) {
          await navigator.clipboard.writeText(text);
          return true;
        }
      } catch {
        /* fall through */
      }
      try {
        const ta = document.createElement('textarea');
        ta.value = text;
        ta.setAttribute('readonly', '');
        ta.style.position = 'fixed';
        ta.style.top = '0';
        ta.style.opacity = '0';
        document.body.appendChild(ta);
        ta.select();
        const ok = document.execCommand('copy');
        ta.remove();
        return ok;
      } catch {
        return false;
      }
    }

    $$('[data-copy-url]').forEach((btn) => {
      const label = btn.querySelector('[data-copy-label]');
      const original = label ? label.textContent : 'Salin Tautan';
      let timer;
      btn.addEventListener('click', async () => {
        const ok = await copyText(btn.dataset.copyUrl || location.href);
        if (label) label.textContent = ok ? 'Tersalin!' : 'Gagal menyalin';
        btn.classList.toggle('is-copied', ok);
        clearTimeout(timer);
        timer = setTimeout(() => {
          if (label) label.textContent = original;
          btn.classList.remove('is-copied');
        }, 1800);
      });
    });

    // initial sync (static markup already matches; this keeps links consistent if data changed)
    applyVariant(selected);

    // view beacon (never blocks rendering; server dedupes per visitor/day)
    if (body.dataset.preview !== '1' && navigator.sendBeacon) {
      try {
        const payload = JSON.stringify({ s: data.slug, src: srcParam || '' });
        navigator.sendBeacon('/api/e', new Blob([payload], { type: 'application/json' }));
      } catch {
        /* ignore */
      }
    }
  }

  // smooth focus for skip link only when needed (no-op placeholder for reduced motion)
  void reducedMotion;

  initCatalog();
  initProduct();
})();
