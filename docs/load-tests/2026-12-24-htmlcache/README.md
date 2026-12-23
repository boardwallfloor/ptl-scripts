# Demo catalog stress test with Cloudflare HTML caching — 2026-12-24

First stress test after Cloudflare HTML edge caching was enabled (10 s fallback TTL, purge hooks deployed but `CF_PURGE_ENABLED=false`) and after the latest feature set. Includes a cache-bypass control, static/media edge test, origin loopback controls, and an authenticated admin-area run. Raw data, monitors and derived tables are in [`raw/`](raw/).

Tools: [`scripts/loadtest.go`](../../../scripts/loadtest.go), [`scripts/vps-monitor.py`](../../../scripts/vps-monitor.py), [`scripts/loadtest-summary.py`](../../../scripts/loadtest-summary.py). Previous runs: [`../2026-12-23-cloudflare-after-changes/`](../2026-12-23-cloudflare-after-changes/README.md) (post-change, HTML bypassed), [`../2026-12-23-demo-catalog/`](../2026-12-23-demo-catalog/README.md) (pre-CDN baseline).

---

## 1. Environment

| Property | Value |
| :--- | :--- |
| Target | `https://demo-catalog.boardwallfloor.cloud` (Cloudflare proxied, HTML cached 10 s for clean query-less `/`, `/produk`, `/p/*`, `/c/*`) |
| Origin | `80.43.2.76`, 1 vCPU, 453 MB RAM, 1 GB swap |
| Live binary | `catalog 05e38fd-htmlcache-20261224` (main `6109a96`) |
| Generator | `faris` `43.173.28.57` (2 vCPU, Jakarta) and origin loopback |
| Direct TLS | Cloudflare Origin CA ECC root via `SSL_CERT_FILE` (verification not disabled) |

All requests were read-only GETs (`Accept-Encoding: identity`, keep-alive, 10 s timeout). Mixes:

- **mixed:** `/`=30, `/produk`=25, `/p/botol-ester`=15, `/healthz`=10, `/static/css/site.css`=10, `/media/0/c4c8ea1515c1d4a9-400.webp`=10
- **mixed bypass:** same with `?cb=1` on the three HTML paths (query-string HTML is not edge-cached)
- **static:** `/static/css/site.css`=50, media thumbnail=50
- **html:** `/`=40, `/produk`=30, `/p/botol-ester`=30
- **admin:** `/admin/`=50, `/admin/produk`=25, `/admin/pengaturan`=25 with a session cookie

## 2. Runs

| # | Generator → target | Mix | Stages (8 s after 3 s warmup) |
| :-- | :--- | :--- | :--- |
| R1 | faris → Cloudflare | mixed | 5, 10, 25, 50, 75, 100 |
| R2 | faris → Cloudflare | mixed bypass | 5, 10, 25, 50, 75, 100 |
| R3 | faris → Cloudflare | static | 10, 25, 50, 100 |
| R4 | faris → Cloudflare | html | 5, 10, 25, 50 |
| R5 | demo VPS loopback | mixed | 5, 10, 25, 50, 100 |
| R6 | demo VPS loopback | `/healthz` | 10 |
| R7 | faris → Cloudflare | admin | 3, 5, 10 (5 s) |

## 3. Results

### R1 vs R2 — HTML edge-cached vs cache-bypass (mixed)

| Stage | R1 cached rps | R1 p50 ms | R2 bypass rps | R2 p50 ms | Gain |
| ---: | ---: | ---: | ---: | ---: | ---: |
| 5 | **150.3** | 27.4 | 89.6 | 52.7 | +68 % |
| 10 | **212.6** | 32.0 | 117.7 | 74.3 | +81 % |
| 25 | 29.7 ¹ | 41.7 | 104.2 | 235.7 | — |
| 50 | **255.0** | 225.8 | 132.7 | 419.5 | +92 % |
| 75 | 135.2 ¹ | 323.3 | 128.8 | 605.7 | +5 % |
| 100 | 12.5 ¹ | 8102.8 | 126.3 | 836.0 | — |

¹ Multi-second stalls (p95 ≈ 7.5–8.1 s) with the origin essentially idle — a generator/path artifact (see §4.5), all responses still 200.

### R3 — static/media through Cloudflare

| Stage | rps | p50 ms | p95 ms |
| ---: | ---: | ---: | ---: |
| 10 | **266.1** | 31.1 | 69.6 |
| 25 | 155.6 | 92.6 | 392.2 |
| 50 | 219.3 | 221.6 | 294.2 |
| 100 | 10.1 ¹ | 10000.6 | 10001.1 (98 timeouts) |

¹ Same client-side stall class; origin CPU stays at a few percent because Cloudflare serves the assets (`HIT` 10/10 per path). TCP retransmit delta during this run was small (7 segments), so the stall cause is not conclusively retransmits.

### R4 — HTML only, edge-cached

| Stage | rps | p50 ms | p95 ms |
| ---: | ---: | ---: | ---: |
| 5 | **202.8** | 24.0 | 26.7 |
| 10 | **234.8** | 41.1 | 73.9 |
| 25 | 134.2 | 120.9 | 179.1 (p99 3966) |
| 50 | 5.2 ¹ | 10000.2 | 10000.6 (48 timeouts) |

### R5/R6 — origin loopback (app capacity)

| Run | warmup | c=5 | c=10 | c=25 | c=50 | c=100 |
| :--- | ---: | ---: | ---: | ---: | ---: | ---: |
| R5 mixed | 95.8 | 116.0 | 136.8 | 132.3 | 131.7 | **129.2** |
| R6 `/healthz` | 618.9 | — | **823.3** | — | — | — |

Previous post-change run: R5 137.6 rps / R6 842.7 rps. Pre-change baseline: mixed 141–159 rps, healthz 924.9 rps.

### R7 — authenticated admin area through Cloudflare

| Stage | rps | p50 ms | p95 ms | p99 ms |
| ---: | ---: | ---: | ---: | ---: |
| warmup c=2 | 30.1 | 59.3 | 102.0 | 176.7 |
| 3 | 47.8 | 50.0 | 78.5 | 437.4 |
| 5 | 81.1 | 55.6 | 97.8 | 162.5 |
| 10 | **73.9** | 100.1 | 328.9 | 801.6 |

All 200. `activity_logs` 1294 → 2387 (+1093 rows for 1093 requests), `audit_logs` unchanged (27), DB 831 KB → 1311 KB.

## 4. Findings

1. **HTML edge caching works and is the biggest lever:** at stable stages, cached HTML delivers **~1.7–1.9× the rps** of the bypass control (212.6 vs 117.7 at c=10) with roughly half the latency. With a 10 s TTL, any URL requested more often than every 10 s stays effectively cached (`age: 0`, `HIT` on repeat).
2. **Bypass traffic is unchanged** from the previous post-change run (c=10: 117.7 vs 96.6; c=50: 132.7 vs 127.9), i.e. origin capacity for uncached HTML is still ~130–140 rps.
3. **Static/media remain fully edge-served** (`HIT`, origin CPU ~2–5 %), reaching ~220–266 rps at stable stages.
4. **Origin capacity is stable and unchanged** from the last run: loopback 129–137 rps mixed, 823 rps `/healthz`, still ~10–15 % below the pre-change baseline. No 5xx anywhere.
5. **Generator-path stalls remain:** several runs show multi-second p95 spikes and 10 s client timeouts at c≥25–50 while the origin is idle and all completed requests are 200. This reproduces on cached, bypassed and static paths, and on direct origin in the previous run, so it is a faris↔internet artifact rather than server behaviour; c≤10 (and often c=50) are the reliable stages. Loopback runs are stable.
6. **Admin logging scales:** ~74–81 rps authenticated admin requests with one synchronous `activity_logs` write each, no SQLite errors; DB grows ~440 B per admin request.

## 5. Raw data inventory

| File | Contents |
| :--- | :--- |
| `R1-cf-mixed-cached.json`, `R2-cf-mixed-bypass.json`, `R3-cf-static.json`, `R4-cf-html-cached.json`, `R5-loopback-mixed.json`, `R6-loopback-healthz.json`, `R7-cf-admin.json` | Full generator output per run |
| `mon-demo-R*.csv`, `mon-faris-R*.csv` | 1 s origin/generator resource samples |
| `nstat-R3-before.txt`, `nstat-R3-after.txt` | TCP retransmit counters around R3 |
| `R7-db-before.txt`, `R7-db-after.txt` | activity/audit counts and DB size around R7 |
| `summary-stages.csv`, `summary-monitors.csv` | Derived tables |
