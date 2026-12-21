/* Katalog POC behaviour — progressive enhancement only.
   In production these interactions are server-rendered (Go html/template + HTMX);
   outbound clicks are tracked via /go/wa/{slug} and /go/shopee/{slug} redirects. */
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
  const safeStore = {
    get(key, fallback) {
      try {
        const raw = localStorage.getItem(key);
        return raw ? JSON.parse(raw) : fallback;
      } catch {
        return fallback;
      }
    },
    set(key, value) {
      try {
        localStorage.setItem(key, JSON.stringify(value));
      } catch {
        /* storage unavailable (private mode / file://) */
      }
    },
  };

  if (srcParam) {
    try {
      sessionStorage.setItem('toko_src', srcParam);
    } catch {
      /* ignore */
    }
  }

  // ── click analytics stub ────────────────────────────────────────────────
  // POC: logs to console + localStorage so you can inspect events in DevTools:
  //   JSON.parse(localStorage.getItem('toko_poc_events'))
  // Production: GET /go/wa/{slug}?v={variantId}&src= and /go/shopee/{slug}?src=
  // record a click_events row, then 302 to the destination.
  const track = (type, data = {}) => {
    const evt = Object.assign({ type, page: location.pathname, ts: new Date().toISOString() }, data);
    const list = safeStore.get('toko_poc_events', []);
    list.push(evt);
    safeStore.set('toko_poc_events', list.slice(-200));
    console.debug('[catalog-track]', evt.type, evt);
  };

  document.addEventListener('click', (e) => {
    const el = e.target.closest('[data-track]');
    if (!el) return;
    track(el.dataset.track, {
      slug: el.dataset.product || body.dataset.slug || '',
      variant: el.dataset.variant || '',
      src: srcParam || 'direct',
    });
  });

  // ── header: mobile drawer + category dropdown ───────────────────────────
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

  // ── catalog listing ──────────────────────────────────────────────────────
  function initCatalog() {
    const grid = $('#product-grid');
    if (!grid || page !== 'catalog') return;

    const cards = $$('.p-card', grid);
    const qInput = $('#catalog-q');
    const sortSelect = $('#catalog-sort');
    const inStock = $('#catalog-instock');
    const catRadios = $$('input[name="cat"]', $('.filters'));
    const countEl = $('#result-count');
    const chipsEl = $('#active-chips');
    const pagEl = $('#pagination');
    const emptyEl = $('#empty-state');
    const resetBtns = [$('#catalog-reset'), ...$$('[data-reset-filters]')].filter(Boolean);
    const toggleBtn = $('#filters-toggle');
    const filterPanel = $('#filter-panel');
    const toggleCount = $('#filters-toggle-count');
    const PAGE_SIZE = 9;
    const SORTS = ['newest', 'price-asc', 'price-desc'];
    const catNames = {};
    catRadios.forEach((r) => {
      if (!r.value) return;
      const label = r.closest('label');
      const span = label ? label.querySelector('.filter-opt__label') : null;
      catNames[r.value] = span ? span.textContent.trim() : r.value;
    });

    const state = { q: '', cat: '', stock: false, sort: 'newest', page: 1 };

    function readUrl() {
      const p = new URLSearchParams(location.search);
      state.q = (p.get('q') || '').trim();
      const cat = p.get('cat') || '';
      state.cat = catNames[cat] ? cat : '';
      state.stock = ['ready', '1', 'true'].includes(p.get('stock') || '');
      const sort = p.get('sort') || 'newest';
      state.sort = SORTS.includes(sort) ? sort : 'newest';
      state.page = Math.max(1, parseInt(p.get('page') || '1', 10) || 1);
    }

    function writeUrl() {
      const p = new URLSearchParams();
      if (state.q) p.set('q', state.q);
      if (state.cat) p.set('cat', state.cat);
      if (state.stock) p.set('stock', 'ready');
      if (state.sort !== 'newest') p.set('sort', state.sort);
      if (state.page > 1) p.set('page', String(state.page));
      const qs = p.toString();
      const url = location.pathname + (qs ? '?' + qs : '') + location.hash;
      try {
        history.replaceState(null, '', url);
      } catch {
        /* file:// or sandboxed origins may refuse — filtering still works */
      }
    }

    function syncControls() {
      if (qInput) qInput.value = state.q;
      if (sortSelect) sortSelect.value = state.sort;
      if (inStock) inStock.checked = state.stock;
      catRadios.forEach((r) => {
        r.checked = r.value === state.cat;
      });
      if (toggleCount) {
        toggleCount.textContent = state.cat ? catNames[state.cat] : state.stock ? 'Ready Stock' : 'Semua';
      }
    }

    function removeFilter(key) {
      if (key === 'q') state.q = '';
      if (key === 'cat') state.cat = '';
      if (key === 'stock') state.stock = false;
      state.page = 1;
      syncControls();
      apply();
    }

    function resetAll() {
      state.q = '';
      state.cat = '';
      state.stock = false;
      state.sort = 'newest';
      state.page = 1;
      syncControls();
      apply();
    }

    function renderChips() {
      if (!chipsEl) return;
      chipsEl.innerHTML = '';
      const items = [];
      if (state.q) items.push({ key: 'q', label: `Kata kunci: “${state.q}”` });
      if (state.cat) items.push({ key: 'cat', label: `Kategori: ${catNames[state.cat]}` });
      if (state.stock) items.push({ key: 'stock', label: 'Hanya Ready Stock' });
      items.forEach((item) => {
        const btn = document.createElement('button');
        btn.type = 'button';
        btn.className = 'chip';
        btn.dataset.chip = item.key;
        btn.setAttribute('aria-label', `Hapus filter ${item.label}`);
        const txt = document.createElement('span');
        txt.textContent = item.label;
        const x = document.createElement('span');
        x.setAttribute('aria-hidden', 'true');
        x.textContent = '×';
        btn.append(txt, x);
        btn.addEventListener('click', () => removeFilter(item.key));
        chipsEl.appendChild(btn);
      });
      if (items.length > 1) {
        const clear = document.createElement('button');
        clear.type = 'button';
        clear.className = 'chip';
        clear.textContent = 'Hapus semua';
        clear.addEventListener('click', resetAll);
        chipsEl.appendChild(clear);
      }
    }

    function renderPagination(total, pages) {
      if (!pagEl) return;
      pagEl.innerHTML = '';
      if (total === 0 || pages <= 1) {
        pagEl.hidden = true;
        return;
      }
      pagEl.hidden = false;

      const addBtn = ({ label, target, active = false, disabled = false, ariaLabel = '' }) => {
        const b = document.createElement('button');
        b.type = 'button';
        b.className = 'page-btn' + (active ? ' is-active' : '');
        b.textContent = label;
        if (active) b.setAttribute('aria-current', 'page');
        if (ariaLabel) b.setAttribute('aria-label', ariaLabel);
        if (disabled) {
          b.disabled = true;
        } else {
          b.addEventListener('click', () => {
            state.page = target;
            apply();
            const top = $('#catalog-top');
            if (top) top.scrollIntoView({ behavior: reducedMotion ? 'auto' : 'smooth', block: 'start' });
          });
        }
        pagEl.appendChild(b);
      };

      addBtn({ label: '‹ Sebelumnya', target: state.page - 1, disabled: state.page === 1, ariaLabel: 'Halaman sebelumnya' });

      const nums = [];
      if (pages <= 7) {
        for (let i = 1; i <= pages; i++) nums.push(i);
      } else {
        nums.push(1);
        if (state.page > 3) nums.push('…');
        for (let i = Math.max(2, state.page - 1); i <= Math.min(pages - 1, state.page + 1); i++) nums.push(i);
        if (state.page < pages - 2) nums.push('…');
        nums.push(pages);
      }
      nums.forEach((n) => {
        if (n === '…') {
          const span = document.createElement('span');
          span.className = 'page-ellipsis';
          span.textContent = '…';
          pagEl.appendChild(span);
        } else {
          addBtn({ label: String(n), target: n, active: n === state.page, ariaLabel: `Halaman ${n}` });
        }
      });

      addBtn({ label: 'Berikutnya ›', target: state.page + 1, disabled: state.page === pages, ariaLabel: 'Halaman berikutnya' });
    }

    function apply() {
      const q = state.q.toLowerCase();
      const matched = cards.filter((card) => {
        if (state.cat && card.dataset.category !== state.cat) return false;
        if (state.stock && card.dataset.stock !== 'ready') return false;
        if (q && !(card.dataset.name.includes(q) || card.dataset.sku.includes(q))) return false;
        return true;
      });

      matched.sort((a, b) => {
        const byOrder = Number(a.dataset.order) - Number(b.dataset.order);
        if (state.sort === 'price-asc') return Number(a.dataset.price) - Number(b.dataset.price) || byOrder;
        if (state.sort === 'price-desc') return Number(b.dataset.price) - Number(a.dataset.price) || byOrder;
        return b.dataset.date.localeCompare(a.dataset.date) || byOrder;
      });

      const total = matched.length;
      const pages = Math.max(1, Math.ceil(total / PAGE_SIZE));
      if (state.page > pages) state.page = pages;
      const start = (state.page - 1) * PAGE_SIZE;
      const visible = new Set(matched.slice(start, start + PAGE_SIZE));
      const pool = new Set(matched);

      matched.forEach((card) => grid.appendChild(card));
      cards.forEach((card) => {
        if (!pool.has(card)) grid.appendChild(card);
        card.hidden = !visible.has(card);
      });

      if (countEl) {
        countEl.textContent =
          total === 0
            ? 'Tidak ada produk yang cocok'
            : `Menampilkan ${start + 1}–${Math.min(start + PAGE_SIZE, total)} dari ${total} produk`;
      }
      if (emptyEl) emptyEl.hidden = total !== 0;
      grid.hidden = total === 0;

      renderChips();
      renderPagination(total, pages);
      writeUrl();
    }

    if (qInput) {
      let qTimer;
      qInput.addEventListener('input', () => {
        clearTimeout(qTimer);
        qTimer = setTimeout(() => {
          state.q = qInput.value.trim();
          state.page = 1;
          apply();
        }, 140);
      });
    }
    if (sortSelect) {
      sortSelect.addEventListener('change', () => {
        state.sort = SORTS.includes(sortSelect.value) ? sortSelect.value : 'newest';
        state.page = 1;
        apply();
      });
    }
    if (inStock) {
      inStock.addEventListener('change', () => {
        state.stock = inStock.checked;
        state.page = 1;
        apply();
      });
    }
    catRadios.forEach((r) =>
      r.addEventListener('change', () => {
        if (!r.checked) return;
        state.cat = r.value;
        state.page = 1;
        apply();
      })
    );
    resetBtns.forEach((btn) => btn.addEventListener('click', resetAll));

    // mobile filter panel (collapsed by default on small screens; CSS ignores the class on desktop)
    function setFilterOpen(open) {
      if (!filterPanel || !toggleBtn) return;
      filterPanel.classList.toggle('is-collapsed', !open);
      toggleBtn.setAttribute('aria-expanded', String(open));
    }
    if (toggleBtn) {
      toggleBtn.addEventListener('click', () => setFilterOpen(toggleBtn.getAttribute('aria-expanded') !== 'true'));
      setFilterOpen(false);
    }

    window.addEventListener('popstate', () => {
      readUrl();
      syncControls();
      apply();
    });

    readUrl();
    syncControls();
    apply();
  }

  // ── product detail ───────────────────────────────────────────────────────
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
    const HINT = {
      ready: 'Biasanya dikirim dalam 1–2 hari kerja setelah pembayaran dikonfirmasi.',
      preorder: 'Varian ini tersedia melalui pre-order (estimasi 7–14 hari kerja).',
      out: 'Varian ini sedang habis. Hubungi kami via WhatsApp untuk informasi restock.',
    };
    // Attribution carried into the pre-filled message URL (?src=qr stays qr, default wa).
    const attribution = srcParam || 'wa';

    const currentVariant = () => (selected >= 0 ? variants[selected] : null);
    const currentStock = () => {
      const v = currentVariant();
      return v ? v.stock : data.stock;
    };

    function priceInfo() {
      const v = currentVariant();
      if (v && v.price != null && v.price !== '') return { now: Number(v.price), was: null };
      if (data.promo != null) return { now: Number(data.promo), was: Number(data.price) };
      return { now: Number(data.price), was: null };
    }

    function buildWaText(variant, stock, price) {
      const ask = stock === 'out';
      const lines = [
        ask ? `Halo ${data.brand}, saya ingin bertanya ketersediaan produk berikut:` : data.greeting,
        '',
        `• Produk: ${data.name}`,
      ];
      if (variant) lines.push(`• Varian: ${variant.label}`);
      lines.push(`• SKU: ${variant ? variant.sku : data.sku}`);
      lines.push(`• Harga: ${formatIDR(price)}`);
      lines.push(`• Status: ${STOCK_LABEL[stock]}`);
      lines.push(`• Link: ${data.domain}/p/${data.slug}?src=${attribution}`);
      return lines.join('\n');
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

      const hasWas = info.was != null && info.was > info.now;
      if (priceWas) {
        priceWas.hidden = !hasWas;
        if (hasWas) priceWas.textContent = formatIDR(info.was);
      }
      const pct = hasWas ? Math.round((1 - info.now / info.was) * 100) : 0;
      if (saleBadge) saleBadge.hidden = !pct;
      if (salePctEl) salePctEl.textContent = String(pct);
      if (priceSave) {
        priceSave.hidden = !pct;
        priceSave.textContent = pct ? `Hemat ${formatIDR(info.was - info.now)} (${pct}%)` : '';
      }

      const isOut = stock === 'out';
      const href = `https://wa.me/${data.waNumber}?text=${encodeURIComponent(buildWaText(v, stock, info.now))}`;
      const waLabel = isOut ? 'Tanya Ketersediaan via WhatsApp' : 'Pesan via WhatsApp';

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
        if (span) span.textContent = HINT[stock] || HINT.ready;
      }
    }

    variantBtns.forEach((btn) =>
      btn.addEventListener('click', () => applyVariant(Number(btn.dataset.variant)))
    );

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

    // touch swipe on the stage (mobile)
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

    // copy product link
    async function copyText(text) {
      try {
        if (navigator.clipboard && window.isSecureContext) {
          await navigator.clipboard.writeText(text);
          return true;
        }
      } catch {
        /* fall through to legacy copy */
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
        if (ok) track('share_copy', { slug: data.slug });
        clearTimeout(timer);
        timer = setTimeout(() => {
          if (label) label.textContent = original;
          btn.classList.remove('is-copied');
        }, 1800);
      });
    });

    // initial sync from the embedded product data (also refreshes price/stock per variant)
    applyVariant(selected);

    // page view event (POC stub — production records server-side, deduped per visitor/day)
    track('view', { slug: data.slug, src: srcParam || 'direct' });
  }

  initCatalog();
  initProduct();
})();
