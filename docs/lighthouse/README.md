# Chrome Lighthouse reports — 2026-12-24

Audited `https://demo-catalog.boardwallfloor.cloud` templates with Chrome 155 + Lighthouse 12.6.1 (`scripts/lighthouse-audit.mjs`) before and after the Phase 2 deploy.

| Directory | When |
| :--- | :--- |
| [`2026-12-24-baseline/`](2026-12-24-baseline/) | Before Phase 2 deploy (`catalog b0edb96-origincache-20261224`, Cloudflare 60 s TTL active) |
| [`2026-12-24-final/`](2026-12-24-final/) | After Phase 2 deploy (`catalog a5a3b3f-phase2-20261224`) |

Each directory contains the raw Lighthouse JSON report per template/form-factor and `summary.json` (scores + FCP/LCP/TBT/CLS/Speed Index). The summarized comparison and notes are in [`../load-tests/2026-12-24-phase2/README.md`](../load-tests/2026-12-24-phase2/README.md#6-chrome-lighthouse).

**Quick result (mobile / desktop Performance, Accessibility, Best-Practices, SEO):**

- `/`: mobile 99/96/93/69, desktop 97/96/93/61 (baseline 94/… and 90/…)
- `/produk`: mobile 99/95/93/69, desktop 100/96/93/69
- `/p/botol-ester`: mobile 98/97/93/69, desktop 100/97/93/69
- `/c/alat-dapur`: mobile 98/95/93/69, desktop 100/96/93/69
- `/admin/masuk`: mobile 99/100/93/58, desktop 100/100/93/58

SEO is suppressed by the demo's `noindex`; Best-Practices 93 is consistent across runs and is a separate audit item. All runs returned 200 with TBT 0 ms.
