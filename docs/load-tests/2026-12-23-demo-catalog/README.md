# Demo catalog VPS load test — 2026-12-23

Baseline **origin-only** stress test of `https://demo-catalog.boardwallfloor.cloud` before Cloudflare was put in front of it. All raw stage aggregates, per-path counts and 1-second VPS resource samples from the three test runs are preserved in [`raw/`](raw/), with derived CSV summaries alongside this README.

Related tooling: [`scripts/load-test.mjs`](../../../scripts/load-test.mjs), [`scripts/loadtest.go`](../../../scripts/loadtest.go), [`scripts/vps-monitor.py`](../../../scripts/vps-monitor.py). Operational summary and capacity estimate: [`docs/history/2026-12-23.md`](../../history/2026-12-23.md).

---

## 1. Test environment

### Target — demo VPS
| Property | Value |
| :--- | :--- |
| Public origin at test time | `https://demo-catalog.boardwallfloor.cloud` |
| IPv4 | `80.43.2.76` (Rumahweb KVM, Jakarta) |
| OS / kernel | Ubuntu 26.04.1 LTS; Linux `7.0.0-48-generic` |
| CPU / RAM / swap | **1 vCPU**, **453 MB visible RAM** (`MemTotal`), 1 GB swap |
| Web stack | Caddy v2.11.9 (HTTPS, TLS terminated at origin) → Go `catalog` on `127.0.0.1:8080`; Litestream v0.5.21 + rclone v1.76.1 running alongside |
| CDN / proxy | **None at test time** — DNS via Rumahweb managed DNS directly to the VPS, Caddy Let's Encrypt certificate |
| Idle baseline | load avg ~0.07, memory used ~174–181 MB, CPU ~1–4% |

### Generators
| Run | Generator host | Tool | Network path | Stages (after warmup) |
| :--- | :--- | :--- | :--- | :--- |
| 1. `wifi_public` | Local workstation (WiFi `wlo1`, link rate 78 Mbit/s rx / 52 Mbit/s tx, signal −70 dBm) | Node 22.22.2 `scripts/load-test.mjs` | Internet over WiFi, RTT ~50 ms | warmup 2×3 s; `1:5, 5:8, 10:8, 25:8, 50:8, 100:8` |
| 2. `faris_public` | Layerbeat VPS `faris` `43.173.28.57` (2 vCPU, 3654 MB RAM, Jakarta) | static Go `scripts/loadtest.go` | Internet VPS→VPS, TCP connect ~5 ms, TLS ~16 ms | warmup 2×3 s; `5:5, 10:8, 25:8, 50:8, 75:8, 100:8` |
| 3. `vps_loopback` | **On the demo VPS itself** (same 1 vCPU as the server) | static Go `scripts/loadtest.go` with `--connect-addr 127.0.0.1:443` | loopback through the real Caddy TLS listener, generator shares the 1 vCPU | warmup 2×3 s; `5:5, 10:8, 25:8, 50:8, 100:8` |
| 4. `healthz_loopback` | On the demo VPS itself | same Go generator, `/healthz` only | loopback through Caddy | warmup 2×2 s; `10:5` |

All tests were **read-only GETs**, keep-alive enabled, per-request timeout 10 s, local DNS cached, and sent `Accept-Encoding: identity` (responses uncompressed; the origin and Caddy do support gzip when asked). No cookies, no admin/login endpoints, no `/api/e` analytics POSTs.

### Workload mix
Every request chose one path by weight:

| Path | Weight | Wire size (identity, observed) | Notes |
| :--- | ---: | ---: | :--- |
| `/` | 30% | ~48 KB | home HTML |
| `/produk` | 25% | ~74 KB | catalog listing HTML |
| `/p/botol-minum-termos-500-ml` | 15% | ~45 KB | product detail HTML |
| `/healthz` | 10% | 10 B | health endpoint |
| `/static/css/site.css` | 10% | ~61 KB | immutable static asset |
| `/media/11/3500be493faa9fb1-400.webp` | 10% | ~5.3 KB | product thumbnail |

Weighted average response size ≈ 45–46 KB, matching observed throughput / RPS (e.g. 186.1 rps × 46.5 KB ≈ 8.26 MiB/s). Each HTML response was rendered from SQLite/templates with no shared HTTP cache at test time (`Cache-Control: public, max-age=0, s-maxage=300`).

### Timing (UTC / WIB)
| Run | UTC window | WIB window |
| :--- | :--- | :--- |
| `wifi_public` | 2026-12-23 08:46:17 → 08:47:11 | 15:46 → 15:47 |
| `vps_loopback` | 2026-12-23 08:49:17 → 08:49:58 | 15:49 → 15:50 |
| `healthz_loopback` | ~08:51 | ~15:51 |
| `faris_public` | 2026-12-23 08:54:38 → 08:55:28 | 15:54 → 15:55 |

---

## 2. Results

### 2.1 `faris_public` — cleanest origin capacity measurement (separate low-latency generator)

| Stage | RPS | Throughput | Latency avg | p50 | p75 | p90 | p95 | p99 | max | Requests | Errors |
| :--- | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: |
| warmup c=2 | 155.0 | 6.99 MiB/s | 12.9 ms | 12.0 | 15.4 | 19.2 | 21.7 | 31.0 | 96.2 | 467 | 0 |
| c=5 | **186.1** | **8.26 MiB/s** | 26.8 ms | 25.7 | 33.8 | 41.6 | 48.2 | 60.4 | 77.3 | 937 | 0 |
| c=10 | 180.8 | 8.13 MiB/s | 55.1 ms | 55.1 | 68.4 | 80.9 | 89.5 | 127.1 | 235.0 | 1457 | 0 |
| c=25 | 165.8 | 7.38 MiB/s | 148.9 ms | 151.7 | 187.0 | 220.5 | 251.4 | 326.9 | 409.6 | 1355 | 0 |
| c=50 | 153.7 | 6.96 MiB/s | 319.2 ms | 317.1 | 378.6 | 537.8 | 620.3 | 779.4 | 1164.9 | 1276 | 0 |
| c=75 | 168.6 | 7.49 MiB/s | 433.0 ms | 438.1 | 512.9 | 644.1 | 786.5 | 963.9 | 1121.5 | 1421 | 0 |
| c=100 | 164.9 | 7.19 MiB/s | 595.1 ms | 619.3 | 786.1 | 1042.0 | 1183.6 | 1343.2 | 1690.2 | 1410 | 0 |

All 200 OK, zero timeouts (`errorRatePct = 0`). TTFB p50 tracked latency p50 closely (e.g. 24.3 ms at c=5, 53.7 ms at c=10, 581.9 ms at c=100), confirming queueing inside the 1-vCPU server rather than response transfer.

**Demo VPS monitor during this run (1 s samples, n=55):**

| Metric | min | avg | p95 | max |
| :--- | ---: | ---: | ---: | ---: |
| CPU % | 1.0 | 87.3 | 100.0 | 100.0 |
| load1 | 0.07 | 0.81 | 1.53 | 1.53 |
| memory used MB | 181.1 | 190.3 | 203.7 | 209.8 |
| memory available MB | 243.2 | 262.7 | 271.9 | 271.9 |
| catalog RSS MB | 20.0 | 23.5 | 29.2 | 30.7 |
| caddy RSS MB | 30.3 | 36.3 | 47.5 | 52.9 |
| litestream RSS MB | 23.0 | 23.7 | 23.9 | 23.9 |
| established conns :443 | 0 | 2.1 | 3.0 | 37 |
| established conns :8080 | 1 | 42.8 | 100.0 | 101 |

CPU was ≥99% in **42/55** samples (≥80% in 48/55). No errors, OOM, or warnings; `catalog`, `caddy`, `litestream` remained active and `/healthz` returned 200 after the test.

**Generator VPS (`faris`) monitor during this run (n=54):**

| Metric | min | avg | p95 | max |
| :--- | ---: | ---: | ---: | ---: |
| CPU % | 0.0 | 9.2 | 15.2 | 34.0 |
| load1 | 0.04 | 0.14 | 0.26 | 0.26 |
| memory used MB | 794.9 | 797.8 | 800.2 | 800.2 |
| memory available MB | 2854.5 | 2856.9 | 2859.2 | 2859.8 |

`faris` (2 vCPU, running its observability stack) was nowhere near saturated; `catalog`/`litestream` RSS are 0 by design because those services do not run there.

### 2.2 `wifi_public` — first test from the workstation over WiFi

| Stage | RPS | Throughput | Latency avg | p50 | p75 | p90 | p95 | p99 | max | Requests | Errors |
| :--- | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: |
| warmup c=2 ¹ | 19.7 | — | 100.5 ms | 58.8 | — | 189.8 | 251.9 | 1153.2 | 1153.2 | 60 | 0 |
| c=1 | 23.1 | 1.00 MiB/s | 43.2 ms | 38.8 | 43.4 | 52.3 | 76.5 | 178.3 | 257.7 | 116 | 0 |
| c=5 | 44.2 | 1.97 MiB/s | 112.3 ms | 79.2 | 122.5 | 196.9 | 307.7 | 736.3 | 1389.5 | 358 | 0 |
| c=10 | 57.1 | 2.45 MiB/s | 172.4 ms | 143.3 | 203.8 | 312.2 | 390.5 | 1162.1 | 3450.1 | 468 | 0 |
| c=25 | 46.9 | 2.12 MiB/s | 496.2 ms | 333.3 | 673.9 | 1115.1 | 1393.4 | 2967.8 | 3414.7 | 418 | 0 |
| c=50 | 35.7 | 1.58 MiB/s | 1181.0 ms | 624.8 | 1199.1 | 2578.0 | 5054.0 | 9490.3 | 10005.5 | 358 | **3** |
| c=100 | 49.1 | 2.10 MiB/s | 1790.7 ms | 872.0 | 1849.4 | 5234.3 | 9999.8 | 10001.0 | 10003.4 | 493 | **25** |

¹ Warmup line preserved in [`raw/wifi-public-loadtest.txt`](raw/wifi-public-loadtest.txt); the Node JSON output stores only measured stages. Errors at c=50/100 were 10 000 ms client timeouts (`status: "ERR"`), not server 5xx responses.

**Demo VPS monitor during this run (n=58):** CPU min/avg/p95/max = **0.0 / 27.2 / 43.4 / 51.0%**; load1 max **0.77**; memory used max 185.8 MB (available min 267.2 MB); catalog RSS max 21.6 MB; caddy RSS max 37.9 MB; connections :443 max 75.

**Interpretation:** throughput plateaued around 2–2.5 MiB/s while VPS CPU never exceeded 51%. The workstation WiFi/Internet path (≈50 ms RTT, 78 Mbit/s link, local load ~4) was the bottleneck, not the demo VPS. The 3/25 timeouts at c=50/100 are client-side 10 s timeouts, caused by latency inflation on that path.

### 2.3 `vps_loopback` — generator on the demo VPS sharing its single vCPU

| Stage | RPS | Throughput | Latency avg | p50 | p75 | p90 | p95 | p99 | max | Requests | Errors |
| :--- | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: |
| warmup c=2 | 143.0 | 6.26 MiB/s | 13.9 ms | 12.3 | 16.8 | 22.2 | 27.1 | 65.9 | 88.2 | 431 | 0 |
| c=5 | 149.5 | 6.68 MiB/s | 33.4 ms | 32.6 | 43.1 | 53.1 | 59.1 | 82.2 | 95.8 | 751 | 0 |
| c=10 | 159.3 | 7.17 MiB/s | 62.6 ms | 61.9 | 80.0 | 96.3 | 107.0 | 160.2 | 200.4 | 1281 | 0 |
| c=25 | 158.4 | 7.26 MiB/s | 157.6 ms | 160.0 | 200.4 | 240.9 | 301.1 | 400.2 | 452.3 | 1275 | 0 |
| c=50 | 156.2 | 6.95 MiB/s | 314.8 ms | 326.7 | 391.4 | 480.9 | 670.7 | 753.9 | 1051.5 | 1288 | 0 |
| c=100 | 141.0 | 6.27 MiB/s | 681.4 ms | 654.7 | 806.1 | 1342.6 | 1695.3 | 1713.7 | 2146.2 | 1217 | 0 |

**Demo VPS monitor during this run (n=47):** CPU min/avg/p95/max = **1.0 / 85.4 / 100.0 / 100.0%** (≥99% in 39/47 samples); load1 max 1.47; memory used max 224.1 MB (available min 228.9 MB); catalog RSS max 28.1 MB; caddy RSS max 44.1 MB; litestream RSS 23.3–43.4 MB; established conns :8080 max 100.

This run shares the 1 vCPU between generator and server, so it understates server-only capacity somewhat; it closely matches the separate-host `faris` measurement (≈150–160 rps vs 155–186 rps), confirming the CPU-bound ceiling is real and not a network artifact.

### 2.4 `/healthz` loopback (lightweight endpoint)
Captured in [`raw/healthz-only-loopback.txt`](raw/healthz-only-loopback.txt):

| Stage | RPS | Latency avg | p50 | p95 | p99 | max | Requests | Errors |
| :--- | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: |
| warmup c=2 | 707.6 | 2.8 ms | 2.3 | 4.7 | 7.6 | 76.7 | 1416 | 0 |
| c=10 | **924.9** | 10.8 ms | 9.9 | 17.2 | 21.5 | 126.6 | 4635 | 0 |

Small/cheap endpoints are roughly 5–6× faster than the HTML-heavy mix; dynamic HTML rendering and TLS payload are the dominant cost in the main test.

---

## 3. Analysis & conclusions

1. **Ceiling:** the 1 vCPU demo VPS saturates at **~150–186 req/s** for this mixed dynamic-HTML workload. Peak observed throughput was **186.1 rps / 8.26 MiB/s** at concurrency 5 from a separate low-latency host, with zero errors.
2. **CPU-bound, not memory-bound:** during `faris_public`, CPU was pegged at 100% in 42/55 samples while memory stayed at 181–210 MB used with ≥243 MB still available. `catalog` RSS stayed under 31 MB, Caddy under 53 MB; no swap/OOM pressure.
3. **Queueing behaviour:** throughput is flat from c=5 through c=100 (154–186 rps) while p50 latency climbs roughly linearly with concurrency: 26 ms (c=5) → 55 ms (c=10) → 152 ms (c=25) → 317 ms (c=50) → 619 ms (c=100). No server errors even at c=100 on the low-latency path; latency, not error rate, degrades first.
4. **Good-experience headroom:** keeping sustained load around **100–120 req/s** (~55–65% of ceiling, ~70–85 dynamic HTML page views/s with cached assets) preserves burst headroom and low latency. At 20 s think time that maps to roughly **250–400 concurrently active visitors** for a typical mixed cold/warm mix, ~100–200 for an all-new cold-cache burst, and ~600–1,200 for cache-warm returning visitors (see capacity estimate in `docs/history/2026-12-23.md`). Real browsers add the `/api/e` analytics beacon, ~20–30 first-visit asset requests, and accept gzip — not covered by this GET-only baseline.
5. **Bottleneck validation:** the workstation WiFi run topped out at 51% VPS CPU and ~2.45 MiB/s, proving client/network limits dominate there. The clean `faris` run and the loopback run agree on the ~150–186 rps CPU ceiling, so the measurement is consistent.
6. **Before/after CDN baseline:** these tests predate Cloudflare. With Cloudflare caching public HTML (300 s), static assets/media (1 y) and terminating TLS at the edge, origin load should drop by the cache-hit ratio; re-run `faris_public` against the proxied domain to compare origin CPU, RPS, latency and `cf-cache-status` hit rate.

---

## 4. Raw data inventory

All files are in [`raw/`](raw/). They were copied verbatim from the test artifacts (or split out of the combined SSH run logs without altering values). Timestamps are Unix epoch seconds (UTC); `startedAt`/`finishedAt` are ISO-8601 UTC.

| File | Rows / size | Contents |
| :--- | :--- | :--- |
| [`raw/faris-public-loadtest.json`](raw/faris-public-loadtest.json) | 6 stages + warmup, 8.7 KB | Full Go generator results: per-stage latency percentiles, TTFB, throughput, status counts, per-path request/error counts |
| [`raw/faris-public-loadtest.txt`](raw/faris-public-loadtest.txt) | 9 lines | Generator stdout (human-readable stage rows) |
| [`raw/faris-public-demo-vps-monitor.csv`](raw/faris-public-demo-vps-monitor.csv) | 55 samples | 1 s demo VPS CPU/load/memory/RSS/TCP samples during faris test |
| [`raw/faris-public-generator-monitor.csv`](raw/faris-public-generator-monitor.csv) | 54 samples | 1 s samples of `faris` generator host during faris test |
| [`raw/wifi-public-loadtest.json`](raw/wifi-public-loadtest.json) | 6 stages, 7.5 KB | Node generator results from WiFi test (measured stages) |
| [`raw/wifi-public-loadtest.txt`](raw/wifi-public-loadtest.txt) | 9 lines | Node generator stdout including warmup row |
| [`raw/wifi-public-demo-vps-monitor.csv`](raw/wifi-public-demo-vps-monitor.csv) | 58 samples | 1 s demo VPS samples during WiFi test |
| [`raw/vps-loopback-loadtest.json`](raw/vps-loopback-loadtest.json) | 5 stages + warmup, 7.6 KB | Go generator results from VPS-local loopback test |
| [`raw/vps-loopback-loadtest.txt`](raw/vps-loopback-loadtest.txt) | 8 lines | Go stdout from loopback test |
| [`raw/vps-loopback-demo-vps-monitor.csv`](raw/vps-loopback-demo-vps-monitor.csv) | 47 samples | 1 s demo VPS samples during loopback test |
| [`raw/healthz-only-loopback.txt`](raw/healthz-only-loopback.txt) | 7 lines | Captured stdout of `/healthz`-only test (JSON was not persisted) |
| [`summary-stages.csv`](summary-stages.csv) | 19 data rows | Derived one-row-per-stage summary across all three JSON runs |
| [`summary-monitors.csv`](summary-monitors.csv) | 36 data rows | Derived min/avg/p95/max of every monitor column per run |

### Raw generator JSON schema
Top-level: `label`, `baseUrl`, `mix[]`, `timeoutMs`, `startedAt`, `finishedAt`, `stages[]` (plus `warmup` object in the Go runs). Each stage:

- `concurrency`, `seconds` (actual elapsed), `requests`, `ok`, `errors`, `errorRatePct`, `rps`, `throughputMiBs`
- `latencyMs`: `{avg, p50, p75, p90, p95, p99, max}` — total request time from send to body end
- `ttfbMs`: `{avg, p50, [p75], p90, p95, p99, max}` — time to first response byte
- `statuses`: map of HTTP status (or `"ERR"`) → count
- `errorSamples`: map of error message or `status:<code>` → count
- `perPath`: map of path → `{requests, errors}`

### Monitor CSV columns
| Column | Meaning |
| :--- | :--- |
| `epoch` | Unix seconds (float, ~1 s sampling interval) |
| `cpu_pct` | Whole-machine CPU busy % computed from `/proc/stat` ticks delta between samples (first sample 0.0) |
| `load1` | `/proc/loadavg` 1-minute load |
| `mem_used_mb` | `MemTotal − MemAvailable` (MiB) |
| `mem_avail_mb` | `/proc/meminfo` `MemAvailable` (MiB) |
| `catalog_rss_mb` | Sum RSS of processes whose `/proc/<pid>/comm == catalog` (MiB; 0 if absent) |
| `caddy_rss_mb` | Same for `caddy` |
| `litestream_rss_mb` | Same for `litestream` |
| `conn_443`, `conn_8080` | Count of ESTABLISHED TCP sockets with local port 443 / 8080 from `/proc/net/tcp` + `tcp6` (on the generator host `faris`, outbound sockets use ephemeral local ports, so both are 0) |

### Measurement caveats
- **Per-request traces were not persisted.** Both generators collect every request in memory and emit only aggregate percentiles/counts in JSON. The CSV/JSON files contain the complete raw samples that were saved; if per-request latency histograms are needed, add an output option to the generator and re-run.
- Monitor CPU is a 1 s average from `/proc/stat`; stage boundaries have ±1 s alignment uncertainty. The first sample of every monitor file is 0.0% CPU by construction (no prior tick delta).
- `conn_443` on the demo VPS during `faris_public` peaked at 37 for 100 clients because Go's HTTP/2 transport multiplexes requests over fewer TCP connections; the loopback run negotiated separately (sets `--connect-addr` and still HTTP/2; connection count reflects pools).
- The Go generator writes stage `seconds` as actual elapsed (slightly > requested duration due to final in-flight requests), while Node `seconds` includes its own slightly different drain timing.
- `healthz-only-loopback.txt` is transcribed from session stdout because the test's JSON output was not saved; values are exact as printed.
- All tests were executed before Cloudflare proxying/caching; retest after CDN enablement for the new baseline.

---

## 5. Reproduce

```bash
# Generate with Node (no build)
node scripts/load-test.mjs \
  --base-url https://demo-catalog.boardwallfloor.cloud \
  --mix "/=30,/produk=25,/p/botol-minum-termos-500-ml=15,/healthz=10,/static/css/site.css=10,/media/11/3500be493faa9fb1-400.webp=10" \
  --stages "1:5,5:8,10:8,25:8,50:8,100:8" --warmup 3 --timeout 10000 \
  --label "demo-catalog 2026-12-23" --out results.json

# Go generator (for hosts without Node; low CPU usage)
CGO_ENABLED=0 go build -trimpath -o /tmp/opencode/loadtest scripts/loadtest.go
/tmp/opencode/loadtest --base-url https://demo-catalog.boardwallfloor.cloud \
  --mix "/=30,/produk=25,/p/botol-minum-termos-500-ml=15,/healthz=10,/static/css/site.css=10,/media/11/3500be493faa9fb1-400.webp=10" \
  --stages "5:5,10:8,25:8,50:8,75:8,100:8" --warmup 3 --timeout 10 \
  --label "demo-catalog from faris 2026-12-23" --out results.json

# VPS-local loopback mode
/tmp/opencode/loadtest --base-url https://demo-catalog.boardwallfloor.cloud \
  --connect-addr 127.0.0.1:443 --mix "/=30,/produk=25,/p/botol-minum-termos-500-ml=15,/healthz=10,/static/css/site.css=10,/media/11/3500be493faa9fb1-400.webp=10" \
  --stages "5:5,10:8,25:8,50:8,100:8" --warmup 3 --timeout 10 --out results.json

# Sample target host resources every second while a test runs
ssh root@80.43.2.76 'python3 - --duration 55' < scripts/vps-monitor.py > monitor.csv
```
