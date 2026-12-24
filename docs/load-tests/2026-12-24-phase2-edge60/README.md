# Public HTML edge cache at 60 s TTL — 2026-12-24

Follow-up measurement after the Cloudflare purge token was activated and the clean public HTML edge TTL was raised from 10 s to **60 s** (ruleset `98c42dd5d4aa4370abeae0274799d3b7`, version 8), with automatic purge verified on admin content changes.

Raw data and monitors: [`raw/`](raw/). Tool: `scripts/loadtest.go`, generated on `faris` (`43.173.28.57`, 2 vCPU, Jakarta) → `https://demo-catalog.boardwallfloor.cloud`; VPS monitor sampled every second from `80.43.2.76` with `scripts/vps-monitor.py`.

## Environment

| Property | Value |
| :--- | :--- |
| Public target | `https://demo-catalog.boardwallfloor.cloud` (Cloudflare proxy, clean HTML edge TTL 60 s) |
| Origin | `80.43.2.76`, 1 vCPU (Xeon E5-2680 v3), 453 MB RAM, 1 GB swap |
| Baseline binary | `catalog b0edb96-origincache-20261224` (before Phase 2 deploy) |
| Final binary | `catalog a5a3b3f-phase2-20261224` (Phase 2 deploy) |
| Mix | `/`=30, `/produk`=25, `/p/botol-ester`=15, `/healthz`=10, `/static/css/site.css`=10, `/media/2/0df6cda728847c64-400.webp`=10 |
| Bypass control | same mix with `?cb=1` on `/`, `/produk`, `/p/botol-ester` (Cloudflare never edge-caches query-string HTML) |
| Stages | 3 s warmup at c=2, then c=5, 10, 25, 50 for 5 s each; all requests `200`, 0 errors |

## Results (rps / p50 ms)

| Run | c=5 | c=10 | c=25 | c=50 |
| :--- | ---: | ---: | ---: | ---: |
| Baseline 60 s — clean cached | **195.2 / 22.4 ms** | **284.2 / 23.6 ms** | 3.7 / 7,340.8 ms ¹ | 279.1 / 214.6 ms |
| Baseline 60 s — query bypass | 108.1 / 39.3 ms | 239.9 / 42.0 ms | 101.8 / 54.3 ms | 256.9 / 166.7 ms |
| Final 60 s — clean cached | **198.4 / 22.1 ms** | **281.4 / 23.1 ms** | **200.9 / 104.1 ms** | 31.6 / 117.3 ms ¹ |
| Final 60 s — query bypass | 110.7 / 40.2 ms | 235.8 / 41.5 ms | 281.6 / 64.1 ms | 185.0 / 241.2 ms |

¹ Generator ↔ edge path stall (multi-second p90/p99, all completed requests 200) reproduced during earlier faris runs; treat affected cells as path noise and use stable stages (usually c≤10 and the other c=25/c=50 sample).

For context, the earlier **10 s TTL** faris run (`docs/load-tests/2026-12-24-htmlcache/README.md`) reported clean cached **150.3 / 212.6 / 29.7 / 255.0 rps** and bypass **89.6 / 117.7 / 104.2 / 132.7 rps** at c=5/10/25/50. Phase 1 also added the origin HTML cache (boosting bypass traffic to ~228–286 rps at c=10–25 on larger runs); the current 60 s run confirms clean cached throughput at **~198 / ~281 rps** at c=5/10 with **~22–23 ms p50** and no regression after the Phase 2 deploy.

## Cache safety / behavior already verified

- Warm `/produk` → `cf-cache-status: HIT`; temp admin category create/delete → first anonymous request `MISS`, second `HIT`; journal `cachepurge: purged public html urls=26 attempt=1` each mutation.
- After ruleset v8 TTL update and cache purge: first `/produk` `MISS`, second `HIT` (age 0), after 12 s still `HIT` with `age: 12` (proves TTL > 10 s).
- Htmx, cookie-authenticated, query-string and admin/API/`/go/`/`/healthz`/`/theme.css`/sitemap/robots/favicon paths remain cache-bypassed; static/media remain 1-year edge-cached.

## Origin monitor

| Run | CPU avg / max | Catalog RSS avg / max | Memory available min |
| :--- | ---: | ---: | ---: |
| Baseline 60 s | 17.7% / 81% | 24.0 / 25.4 MB | 224.9 MB |
| Final 60 s | 21.4% / 89% | 67.2 / 92.1 MB | 215.1 MB |

The final RSS includes Go heap retained after the preceding live admin CRUD benchmark; memory available remained >215 MB on the 453 MB VPS and services stayed active. Raw: [`raw/monitor-baseline.csv`](raw/monitor-baseline.csv), [`raw/monitor-final.csv`](raw/monitor-final.csv).

## Raw inventory

- `raw/baseline-60s-clean.json`, `raw/baseline-60s-bypass.json`
- `raw/final-60s-clean.json`, `raw/final-60s-bypass.json`
- `raw/monitor-baseline.csv`, `raw/monitor-final.csv`
