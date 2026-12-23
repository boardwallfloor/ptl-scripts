# Demo catalog VPS stress test after feature changes + Cloudflare — 2026-12-23/24

Post-change stress test of `https://demo-catalog.boardwallfloor.cloud` with Cloudflare in front, plus direct-origin and loopback controls, and an authenticated admin-area run to measure the activity-log write path. Raw generator JSON, 1-second VPS monitors, cache-status samples and DB deltas are preserved in [`raw/`](raw/); derived tables are in `raw/summary-stages.csv` and `raw/summary-monitors.csv`.

Related tooling: [`scripts/load-test.mjs`](../../../scripts/load-test.mjs), [`scripts/loadtest.go`](../../../scripts/loadtest.go), [`scripts/vps-monitor.py`](../../../scripts/vps-monitor.py), [`scripts/loadtest-summary.py`](../../../scripts/loadtest-summary.py). Previous pre-CDN baseline: [`../2026-12-23-demo-catalog/`](../2026-12-23-demo-catalog/README.md).

---

## 1. Environment

| Property | Value |
| :--- | :--- |
| Target | `https://demo-catalog.boardwallfloor.cloud` (Cloudflare proxied; HTML bypass, `/static/*` + `/media/*` edge-cached 1 y) |
| Origin | `80.43.2.76` (Rumahweb KVM, Jakarta), 1 vCPU, 453 MB RAM, 1 GB swap |
| Live binary | `catalog 53284d0-settings-tabs-20261223` |
| Generator | Layerbeat VPS `faris` `43.173.28.57` (2 vCPU, 3.6 GB, Jakarta), static Go generator |
| TLS | Origin presents Cloudflare Origin CA ECC cert; direct runs used the Origin CA root via `SSL_CERT_FILE` (no verification disabled) |
| Monitors | `scripts/vps-monitor.py` on the origin and on the generator, 1 s samples |

Workload mixes (all read-only GETs, keep-alive, `Accept-Encoding: identity`, 10 s timeout):

- **mixed** (baseline-comparable): `/`=30, `/produk`=25, `/p/botol-ester`=15, `/healthz`=10, `/static/css/site.css`=10, `/media/21/2fcc7ad236b4fa7f-400.webp`=10
- **static**: `/static/css/site.css`=50, media thumbnail=50
- **html**: `/`=40, `/produk`=30, `/p/botol-ester`=30
- **admin** (authenticated session cookie): `/admin/`=50, `/admin/produk`=25, `/admin/pengaturan`=25

## 2. Runs

| # | Generator → target | Mix | Warmup | Stages |
| :-- | :--- | :--- | :--- | :--- |
| R1 | faris → Cloudflare | mixed | 3 s | 5, 10, 25, 50, 75, 100 (8 s each) |
| R2 | faris → origin direct (`--connect-addr 80.43.2.76:443`) | mixed | 3 s | 5, 10, 25, 50, 75, 100 |
| R3 | faris → Cloudflare | static | 3 s | 10, 25, 50, 100 |
| R4 | faris → Cloudflare | html | 3 s | 5, 10, 25, 50 |
| R5 | demo VPS loopback (`127.0.0.1:443`) | mixed | 3 s | 5, 10, 25, 50, 100 |
| R6 | demo VPS loopback | `/healthz` | 2 s | 10 |
| R7 | faris → Cloudflare | admin | 2 s | 3, 5, 10 (5 s each) |

All runs returned **100 % 2xx** (no 5xx, no timeouts). An initial R1 attempt was discarded because it used a PDP slug that no longer exists on the live catalog (404s).

## 3. Results

### R1 — Cloudflare, mixed

| Stage | rps | MiB/s | p50 ms | p95 ms | p99 ms |
| ---: | ---: | ---: | ---: | ---: | ---: |
| warmup c=2 | 36.2 | 1.71 | 52.6 | 93.0 | 174.5 |
| 5 | 86.5 | 4.22 | 55.0 | 91.4 | 213.0 |
| 10 | 96.6 | 4.69 | 87.6 | 235.0 | 514.3 |
| 25 | 125.2 | 6.03 | 197.6 | 421.2 | 575.9 |
| 50 | 127.9 | 6.22 | 418.8 | 756.3 | 964.4 |
| 75 | 136.9 | 6.65 | 573.2 | 1166.1 | 1413.2 |
| 100 | **139.5** | **6.73** | 681.3 | 1488.0 | 1731.5 |

Origin monitor: CPU avg 65.9 %, p95 100 %; memory used avg 253 MB (max 284); catalog RSS ≤ 32.6 MB; Caddy RSS avg 108 MB (max 130).

### R2 — origin direct, mixed (control)

| Stage | rps | MiB/s | p50 ms | p95 ms |
| ---: | ---: | ---: | ---: | ---: |
| warmup c=2 | 76.9 | 3.69 | 22.1 | 47.6 |
| 5 | 126.2 | 6.05 | 36.5 | 74.5 |
| 10 | **142.6** | 6.79 | 67.2 | 127.5 |
| 25 | 77.5 | 3.70 | 178.1 | 1731.1 |
| 50 | 66.2 | 3.21 | 601.2 | 1909.8 |
| 75 | 29.0 | 1.41 | 2708.1 | 4507.9 |
| 100 | 88.6 | 4.31 | 1088.6 | 1892.5 |

The c≥25 instability is **not** a server limit: origin CPU was 27–62 % during those stages, generator CPU stayed ≤ 21 %, and Caddy-side request durations were equally inflated. It matches TCP retransmission stalls on the direct faris↔origin path (multi-second p95 with idle CPU), and did not reproduce through Cloudflare or on loopback.

### R3 — Cloudflare, static/media only

| Stage | rps | p50 ms | p95 ms |
| ---: | ---: | ---: | ---: |
| 10 | **250.4** | 30.2 | 73.4 |
| 25 | 33.0 ¹ | 27.3 | 7546.5 |
| 50 | 243.8 | 237.4 | 310.4 |
| 100 | 119.3 ¹ | 454.4 | 4801.1 |

¹ A few requests stalled ~7.5 s (TCP RTO backoff), again with the origin at **2.3 % average CPU**: static files are served by the Cloudflare edge, `cf-cache-status: HIT` 10/10 per path. The stalls are on the generator↔edge path, not the origin.

### R4 — Cloudflare, HTML only

| Stage | rps | p50 ms | p95 ms |
| ---: | ---: | ---: | ---: |
| 5 | 76.9 | 55.0 | 84.0 |
| 10 | 98.4 | 94.6 | 157.6 |
| 25 | **100.5** | 233.3 | 411.0 |
| 50 | 92.9 | 499.1 | 906.2 |

All-HTML throughput is lower than the mixed run by design (no cheap `/healthz`/static requests).

### R5/R6 — origin loopback (app capacity)

| Run | warmup | c=5 | c=10 | c=25 | c=50 | c=100 |
| :--- | ---: | ---: | ---: | ---: | ---: | ---: |
| R5 mixed now | 124.5 | 129.8 | 131.1 | 135.4 | 129.3 | **137.6** |
| baseline mixed | 143.0 | 149.5 | 159.3 | 158.4 | 156.2 | 141.0 |
| R6 healthz now | 660.3 | — | **842.7** | — | — | — |
| baseline healthz | 707.6 | — | 924.9 | — | — | — |

The app is stable and CPU-bound; capacity is ~10–15 % below the pre-change baseline (consistently in mixed and healthz loopback).

### R7 — authenticated admin area through Cloudflare

| Stage | rps | p50 ms | p95 ms | p99 ms |
| ---: | ---: | ---: | ---: | ---: |
| warmup c=2 | 31.3 | 61.0 | 107.8 | 128.0 |
| 3 | 45.7 | 52.9 | 72.6 | 790.5 |
| 5 | 79.4 | 57.0 | 97.5 | 166.8 |
| 10 | **89.4** | 90.8 | 225.4 | 512.9 |

Every admin GET writes one `activity_logs` row. Over the run: `activity_logs` 133 → 1288 (+1155 rows for 1155 requests), `audit_logs` unchanged (26, GETs only), DB 344 KB → 790 KB. All requests 200, no SQLite lock errors or warnings; origin CPU avg 34 % (p95 99 %). Activity logging keeps up at ~90 req/s on the 1 vCPU box.

## 4. Findings

1. **Cloudflare fronting:** HTML/healthz are `DYNAMIC` (bypass, as configured) and still hit the origin; static/media are edge `HIT` after the first request, leaving the origin essentially idle (2.3 % CPU) during the static run. The CDN removes origin work for assets but not for HTML.
2. **HTML capacity:** through Cloudflare, the mixed workload tops out at ~140 rps / 6.7 MiB/s with 100 % success; all-HTML at ~100 rps. Origin CPU-bound.
3. **Origin capacity ~10–15 % lower than the pre-change baseline** (loopback mixed 137.6 vs 141.0–159.3; healthz 842.7 vs 924.9). Plausible contributors: additional home sections/settings, per-section font CSS, larger templates/CSS. Still comfortably above real traffic needs, but worth watching.
4. **Admin logging cost is acceptable:** ~90 admin req/s at c=10 with synchronous activity-log writes, no errors; DB grows ~370 bytes/request (plus WAL).
5. **Generator-path stalls:** occasional multi-second TCP stalls on faris↔origin/direct and faris↔edge runs (idle origin CPU) are network artifacts; loopback runs are stable. Treat faris p95 outliers at high concurrency with that caveat.
6. **Memory:** origin used up to ~284 MB during R1 with the 453 MB box; Caddy RSS grew to ~130 MB (monitor shows ~50 MB idle). No OOM or swap thrash.

## 5. Raw data inventory

| File | Contents |
| :--- | :--- |
| `R1-cf-mixed.json`, `R2-origin-mixed.json`, `R3-cf-static.json`, `R4-cf-html.json`, `R5-loopback-mixed.json`, `R6-loopback-healthz.json`, `R7-cf-admin.json` | Full generator output per run (stages, percentiles, statuses, per-path counts) |
| `mon-demo-R*.csv` | Origin 1 s samples (CPU, load, memory, RSS, connections) |
| `mon-faris-R*.csv` | Generator 1 s samples for R1–R4 |
| `cf-cache-status.txt` | 10 header samples per path (DYNAMIC/HIT) |
| `R7-db-before.txt`, `R7-db-after.txt` | activity/audit row counts and DB size around the admin run |
| `summary-stages.csv`, `summary-monitors.csv` | Derived tables (see `scripts/loadtest-summary.py`) |
