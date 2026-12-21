/* Admin panel behaviour: confirmations, variant repeater, copy helpers, slug hint. */
(() => {
  'use strict';
  const $ = (sel, root = document) => root.querySelector(sel);
  const $$ = (sel, root = document) => Array.from(root.querySelectorAll(sel));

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

  // Confirm before destructive submits (capture phase so htmx forms are unaffected unless marked).
  document.addEventListener(
    'submit',
    (e) => {
      const form = e.target.closest('form[data-confirm]');
      if (form && !window.confirm(form.dataset.confirm)) {
        e.preventDefault();
        e.stopImmediatePropagation();
      }
    },
    true
  );

  // Copy-to-clipboard buttons (promo caption, public links).
  $$('[data-copy-target]').forEach((btn) => {
    const label = btn.querySelector('[data-copy-label]');
    const original = label ? label.textContent : '';
    let timer;
    btn.addEventListener('click', async () => {
      const target = document.querySelector(btn.dataset.copyTarget);
      if (!target) return;
      const text = 'value' in target && target.value !== undefined ? target.value : target.textContent;
      const ok = await copyText(text || '');
      if (label) label.textContent = ok ? 'Tersalin!' : 'Gagal menyalin';
      clearTimeout(timer);
      timer = setTimeout(() => {
        if (label) label.textContent = original;
      }, 1800);
    });
  });

  // Variant repeater: add / remove rows.
  const rows = $('#variant-rows');
  const tpl = $('#variant-template');
  const addBtn = $('#variant-add');
  if (rows && tpl && addBtn) {
    addBtn.addEventListener('click', () => {
      const frag = tpl.content.cloneNode(true);
      rows.appendChild(frag);
      const inputs = rows.lastElementChild ? rows.lastElementChild.querySelectorAll('input, select') : [];
      if (inputs.length) inputs[0].focus();
    });
    rows.addEventListener('click', (e) => {
      const btn = e.target.closest('.variant-row__remove');
      if (!btn) return;
      const row = btn.closest('.variant-row');
      if (!row) return;
      const remaining = rows.querySelectorAll('.variant-row').length;
      if (remaining <= 1) {
        // Keep one empty row so the last variant is truly removed on save.
        row.querySelectorAll('input').forEach((inp) => {
          if (inp.name !== 'variant_stock') inp.value = '';
        });
        const stockSel = row.querySelector('select[name="variant_stock"]');
        if (stockSel) stockSel.value = 'ready';
        const idInp = row.querySelector('input[name="variant_id"]');
        if (idInp) idInp.value = '';
        row.querySelectorAll('input, select').forEach((el) => {
          el.disabled = false;
        });
        return;
      }
      row.remove();
    });
  }

  // Slug suggestion while creating (only when the slug field is empty/auto).
  const nameInput = $('#f-name');
  const slugInput = $('#f-slug');
  if (nameInput && slugInput) {
    const slugify = (s) =>
      s
        .normalize('NFD')
        .replace(/[\u0300-\u036f]/g, '')
        .toLowerCase()
        .replace(/[^a-z0-9]+/g, '-')
        .replace(/^-+|-+$/g, '')
        .slice(0, 80);
    if (!slugInput.value.trim()) {
      slugInput.dataset.auto = '1';
      nameInput.addEventListener('input', () => {
        if (slugInput.dataset.auto === '1') slugInput.value = slugify(nameInput.value);
      });
      slugInput.addEventListener('input', () => {
        slugInput.dataset.auto = slugInput.value.trim() === '' ? '1' : '0';
      });
    }
  }

  // Image upload summary.
  const fileInput = $('#image-files');
  const uploadSummary = $('#upload-summary');
  if (fileInput && uploadSummary) {
    fileInput.addEventListener('change', () => {
      const files = Array.from(fileInput.files || []);
      if (!files.length) {
        uploadSummary.textContent = 'Belum ada berkas dipilih.';
        return;
      }
      const total = files.reduce((sum, f) => sum + f.size, 0);
      uploadSummary.textContent = files.length + ' berkas dipilih (' + (total / (1024 * 1024)).toFixed(1) + ' MB). Maksimal 6 berkas per unggahan, 10 MB per berkas.';
    });
  }

  // Prevent double-submit on save buttons (nice-to-have).
  $$('form[data-single-submit]').forEach((form) => {
    form.addEventListener('submit', () => {
      const btn = form.querySelector('button[type="submit"]');
      if (btn) {
        setTimeout(() => {
          btn.disabled = true;
          btn.classList.add('is-loading');
        }, 10);
      }
    });
  });
})();
