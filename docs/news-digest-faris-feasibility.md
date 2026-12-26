# News digest service on faris — feasibility assessment

**Date:** 2026-12-27 (WIB)
**Status:** Feasibility assessment (initial). **Implemented in Go and deployed on faris 2026-12-27** — see `news-digest/README.md`, `news-digest/deploy/README.md`, and `docs/history/2026-12-27.md`.
**Server:** `faris` (`43.173.28.57`, Layerbeat, Ubuntu 26.04.1, 2 vCPU / 4 GB RAM / 60 GB SSD)
**Scope:** Twice-daily English news digest (07:00 and 17:00 WIB), generated with Pi, delivered with ntfy, readable on mobile via a reader/app or an HTTPS link.

## 1. Bottom line

**Feasible — recommended with guardrails, not as a direct host install.**

The whole chain can run on `faris` with its current capacity and Docker/Caddy/ntfy/Authelia stack:

- **Pi** (the `pi.dev` coding agent, `@earendil-works/pi-coding-agent`) runs headless with `pi -p` and supports providers including OpenCode Go, ChatGPT/Codex, Anthropic, Google and others. It is **not installed today**, and `faris` has **no Node.js and no LLM provider credential**.
- **Data comes from two controlled sources outside Pi (user decision, 2026-12-27):** (1) a deterministic **RSS/Atom collector** polling an allowlist of trusted news feeds, and (2) **direct finance APIs** for exact, timestamped market and macro numbers. Pi receives one normalized `inputs.json` snapshot and only synthesizes the digest; it gets **no generic webfetch, no browser, no RSS/network tools, no bash**, and only an output writer. This separates data provenance from the LLM and makes finance figures verifiable.
- Pi is an autonomous agent with shell/file tools and **no built-in sandbox**. RSS summaries/feed content are still untrusted text and could contain prompt injection, but removing arbitrary page fetching and network tools from Pi removes the biggest untrusted-content and exfiltration surface. Run Pi in a locked-down container with a dedicated work directory, no host secrets, no Docker socket, and only the output writer plus LLM provider egress.
- **ntfy already works** at `https://ntfy.boardwallfloor.cloud`, but it is auth-required (`deny-all`) and web-root disabled. A **new dedicated topic** (for example `news-digest`) and sender/read ACL are needed; the notification carries a short snapshot + `Click` URL, not the full digest (default message limit is 4 KB).
- **Mobile reader is feasible but has caveats.** A self-hosted **Miniflux** instance can serve a responsive web reader and third-party mobile apps via the Fever or Google Reader API (e.g. Reeder, NetNewsWire, Unread, FeedMe, FocusReader). There is **no official Miniflux mobile app**, setup uses app-specific credentials, and wrapping the whole site in Authelia `forward_auth` would break mobile API clients. **FreshRSS** is an alternative but needs PHP 8.2+ and a web server (not installed on faris); **Miniflux + the existing PostgreSQL 15** is the lighter fit.
- The guaranteed fallback is simpler and should be part of the design from day one: publish each digest as a mobile-friendly **HTTPS page** (plus an Atom/RSS feed) and make the **ntfy `Click` URL open that page**. Mobile RSS apps can subscribe directly to the feed, or read the page in a browser/PWA. Adding Miniflux is then an optional upgrade for server-side read/unread sync.

**Recommendation:** Treat it as a two-step build. First prove the **RSS + finance API collector → Pi synthesis → static archive page/Atom feed → ntfy click-through** pipeline with a short trial. Then add Miniflux only if read/unread sync in a native-style app is worth the extra service, database, auth and backup surface.

## 2. What was verified on faris (read-only, 2026-12-27 ~00:35–00:40 WIB)

| Check | Result |
| :--- | :--- |
| OS / timezone | Ubuntu 26.04.1 LTS; timezone `Asia/Jakarta` (WIB), so `OnCalendar=*-*-* 07,17:00:00` is directly usable |
| CPU / memory | 2 vCPU; 3.6 GiB RAM, ~1.1 GiB used, **~2.4 GiB available**; 2 GiB swap, load ~0.13–0.19 |
| Disk | 59 GB total, 14 GB used, **43 GB available** (25%) |
| Runtime present | Python 3.14.4, Docker 29.1.3, Docker Compose 2.40.3, Caddy active; **no Node/npm/npx, PHP, Go, sqlite3, pi, uv/pip3** |
| Containers | 12 running: actual-server, memos, authelia + redis, beszel hub/agent, docker-socket-proxy, homepage, umami + postgres 15.20, uptime-kuma, ntfy v2.39.0 |
| Ports | Public only 22/80/443; all app UIs loopback-only (3000, 3001, 3002, 5006, 5230, 8090, 9091, 2586, etc.) |
| Existing DB | PostgreSQL 15.20 (`umami-db-1`), database `umami`; a second database/role is possible, or a separate small Postgres container |
| Existing ntfy | v2.39.0, `https://ntfy.boardwallfloor.cloud`, `auth-default-access: deny-all`, `web-root: disable`; topics `vps-critical`/`vps-warning`/`vps-info` have a Caddy GET/HEAD 403 guard; failure hook `notify-failure@` posts to `vps-critical` |
| Pi state | `~/.pi` and `/root/.pi` absent; no `pi` binary; **no provider/API-key environment variables** found on host |
| Egress | HTTP 200 from faris to `pi.dev`, `pi.dev/install.sh`, `registry.npmjs.org`, `api.tavily.com` |
| Data source probe (read-only) | From faris: BBC World RSS, Al Jazeera all RSS, Jakarta Post home RSS, Antara terkini RSS → **200 XML**; CNBC World RSS → **403** (bot block). BI BIMA `Jisdor` endpoint → **connection reset / 302** from both faris and workstation; needs alternate official access/headers or a licensed FX fallback. Proves each feed/API must be validated from the target server before allowlisting. |
| Repo-side checks | No `pi` installed locally; no provider key exposed in the local shell environment |

Existing service memory at inspection time: Homepage ~229 MiB (limit 256m), Umami ~259 MiB (limit 512m), Uptime Kuma ~162 MiB (limit 256m), ntfy ~71 MiB (limit 128m), Postgres ~54 MiB; total host available remains ~2.4 GiB. Any new containers should have explicit memory limits and stay loopback-only.

## 3. Reference architecture (feasible target)

```text
systemd timer (06:20 / 16:20 WIB, or 07:00 / 17:00 if delivery should start then)
        │
        ▼
Stage 1 — deterministic collector (host Python 3.14 stdlib or Go; no LLM, no Pi)
  ├─ RSS/Atom: fixed allowlist of trusted feeds, per-section mapping
  │     parse title/link/publisher/published_at/summary-or-content,
  │     strip HTML, dedupe, enforce time window + per-outlet cap, size caps
  ├─ Finance APIs: indices, commodities, USD/IDR, rates/inflation
  │     raw symbol/value/unit/as_of UTC+WIB/source/delay, weekly close + change
  ├─ validate freshness/coverage; write immutable snapshot inputs/<slot>.json
  └─ fail closed on stale/missing finance API (retry, then alert; never guess)
        │
        ▼
Stage 2 — Pi container (pinned Node + @earendil-works/pi-coding-agent, non-root)
  ├─ LLM provider credential only; network egress limited to LLM provider
  ├─ reads inputs/<slot>.json read-only; no webfetch/browser/RSS/bash/edit
  ├─ prompt template: morning / evening / weekend, previous-digest summary
  └─ writes Markdown/JSON digest to a dedicated staging path
        │
        ▼
Stage 3 — validator + publisher
  ├─ required sections/counts, reading-time range, source URLs from snapshot, no duplicates
  ├─ all Finance numbers/percent changes must match snapshot values (fail closed otherwise)
  ├─ sanitize HTML, render mobile-friendly page
  ├─ append entry to Atom/RSS feed + archive
  └─ atomically publish only if validation passes
        │
        ├──► Caddy: https://digest.boardwallfloor.cloud (or similar)  ← ntfy Click URL
        │         └─ optional: Miniflux polls feed → mobile app via Fever/Google Reader API
        │
        └──► ntfy POST /news-digest (dedicated token)
                  Title: "Morning Brief — 07:00 WIB"
                  Click: https://digest.boardwallfloor.cloud/2026-12-27/morning
                  Body: 3-bullet snapshot + "Open full digest"
                  Headers: Tags: newspaper, Priority: default, no full digest body
```

No new public port is required: Caddy already owns 443 and all app ports stay on loopback. DNS would be a new Cloudflare DNS-only `A` record to `43.173.28.57` (same pattern as memos/budget/auth/home), with Caddy issuing Let's Encrypt TLS.

## 4. Component feasibility

### 4.1 Pi (coding agent)

- **Version/requirements checked:** npm latest `@earendil-works/pi-coding-agent` is **1.12.0** (2026-12-27); requires **Node.js ≥ 22.19**. Installer `pi.dev/install.sh` or npm (`npm install -g --ignore-scripts @earendil-works/pi-coding-agent`). Pi is MIT-licensed.
- **Headless operation:** `pi -p` / `--print` runs once and exits; `--mode json` emits JSONL events; `--tools` allowlists tools; `--no-session` or a dedicated `--agent-dir`/session directory controls persisted state. Suitable for a systemd one-shot job.
- **Providers:** Pi supports API keys and subscription sign-ins for many providers, including **OpenCode Go** (`OPENCODE_API_KEY`), ChatGPT/Codex, GitHub Copilot, Google AI Ultra, Anthropic, Google Gemini, OpenRouter, DeepSeek, etc. On a headless server, OAuth/device flows can be completed by pasting a redirect URL/code, but some subscriptions expire or require re-login (for example Google AI Ultra sign-in expires after 7 days). For unattended 07:00/17:00 runs, a **dedicated API key** (or a plan explicitly safe for server-side automation) is more reliable than an interactive OAuth token.
- **No LLM credential exists on faris yet.** This is the primary user-supplied prerequisite. If the current OpenCode Go plan provides an API key, Pi can use it; otherwise choose a provider/model with a spending limit.
- **No Node on faris:** do **not** install Node globally for this; run Pi inside a pinned `node:24-bookworm-slim`-style container (or the installer's pinned bundle in a dedicated container), mounting only the digests workspace and passing credentials via env/secret file. Disk cost is modest (one Node image + package), and idle RAM cost can be zero with `docker run --rm` one-shots.
- **Sessions/prompts:** store the digest prompt as a prompt template or skill; keep a fresh session per run and pass the previous digest's headlines/URLs to avoid repetition. Pi is **synthesis-only** here: it does not need a search API key, only the LLM provider credential and the read-only `inputs.json` snapshot.

### 4.2 Data ingestion: trusted RSS feeds + direct finance APIs

**Decision (user, 2026-12-27): news comes from RSS across reliable, trusted sources; finance numbers come directly from APIs.** Both are fetched **before** Pi runs, by a deterministic collector outside the model. Pi never invents or fetches numbers or arbitrary pages.

**RSS/Atom collector**

- **Source list:** a fixed allowlist of official feeds, mapped to sections (global geopolitics, Indonesia/ASEAN, AI, tech, plus general business headlines). Each entry records feed URL, outlet, section(s), and trust tier. No arbitrary URLs from the model; no HTML page scraping.
- **Normalization:** parse RSS 2.0/Atom/JSON Feed fields (title, canonical link, publisher, `published_at`, description/content), strip HTML/scripts to text, cap item size/count, dedupe by canonical URL + title similarity, enforce the 12–24 h window, and cap items per outlet so one source cannot dominate a section. Output is a versioned `inputs/<slot>.json` with feed/source metadata; keep the raw feed snapshot for audit.
- **Feed reality check:** a read-only probe from faris on 2026-12-27 returned 200 XML for BBC World, Al Jazeera all, Jakarta Post home, and Antara terkini; CNBC World returned 403 (bot block). Not every major outlet still offers public RSS: Reuters' old public feeds no longer resolve, and AP direct RSS is limited; do **not** silently substitute unofficial scrapers or aggregator feeds unless you explicitly accept them. Check each feed's official ownership, terms, update frequency, whether it is reachable from faris, and whether links point directly to the publisher.
- **Depth trade-off:** with no page fetch, story depth is bounded by what the feed exposes (`description` or `content:encoded`). Summary-only feeds yield shorter stories; choose feeds with richer summaries when available, and accept that “deep dives” will be shorter than full-article reading unless a feed carries full content. Every story still carries its publisher URL from the feed.
- **Security:** RSS text is still untrusted and can contain prompt injection. Feed content is parsed to plain text, delimited as data in the prompt, and never treated as instructions; Pi runs without shell/network tools in the container. A malicious/compromised trusted outlet feed is still a risk, so the allowlist, no-tool boundary, and output validator matter.
- **Freshness/quality:** check `published_at`; undated or stale items are excluded. Two runs can repeat stories: pass prior digest headline/URLs into the prompt and ask for new/updated items since the last edition.

**Direct finance API collector**

- **Why API:** finance numbers must be exact, timestamped, and traceable. The collector fetches structured values and computes changes; the LLM only writes plain-English narrative from those values. No parsing market numbers out of RSS prose, and no LLM arithmetic.
- **USD/IDR:** Bank Indonesia publishes **JISDOR**, the official USD/IDR reference rate; BI's BIMA endpoint returns JSON with date and `Kurs` (e.g. `https://bi.go.id/bimawebservice/api/Statistik/Jisdor`). It is a daily business-day reference (latest business day on weekends/holidays), not live spot — label it as JISDOR and include its date. **Probe caveat:** on 2026-12-27 this endpoint returned connection reset/302 from both faris and the workstation; before relying on it, verify the current official endpoint/headers from faris, or use a licensed FX API (with timestamp/delay label) as fallback.
- **Macro (rates/inflation):** **FRED API** for US series (Fed funds rate, CPI, etc.; free API key); Bank Indonesia/BPS official releases or APIs for BI rate/Indonesia CPI (verify machine-readable endpoint or maintain a small scheduled cache); ECB for euro-area policy rates/CPI. Macro series change slowly, so cache last-known-good values with their release dates.
- **Indices/commodities:** use a market data API that covers the required symbols: S&P 500, Nasdaq, Dow, STOXX 600, FTSE 100, DAX, Nikkei 225, Hang Seng, IHSG, Brent/WTI, gold. Coverage/licensing vary widely: free tiers are often US-centric, limited on indices/commodities, delayed, or restricted to personal use (for example, provider limits cited in 2026 reviews: Twelve Data ~8 req/min and 800/day, Finnhub ~60 calls/min, Alpha Vantage ~25 req/day — confirm current terms). Batch symbol requests to stay inside quotas; a low-cost paid plan may be needed for reliable global index/commodity coverage. Compare providers against the exact symbol list before choosing.
- **Accuracy/validation rules:** each finance value carries `symbol`, `value`, `unit`, `as_of` (UTC + WIB), `source`, `delay`, and previous close/change. Weekends use the latest weekly close and a **collector-computed** weekly change. The validator compares every number/percent in the Finance & Markets section against the snapshot/computed values and rejects mismatches. If a required API is stale or missing, retry once, then **fail closed** (no unverified Finance numbers; alert instead of publishing guesses).
- **Prompt adaptation for 17:00 is required.** The supplied prompt is written as a "morning" digest ("overnight US/Europe"). For 17:00 WIB (10:00 UTC), the run should cover what happened since the morning edition, the European/Asian day, US pre-market/early session, and what to watch into the US session and Asia tomorrow. The morning run (07:00 WIB = 00:00 UTC) covers the prior 12–24 h of US/Europe overnight news and the day ahead. Weekend editions use weekly closes and a deeper backgrounder instead of hitting minimum counts with filler, as requested.
- **Cost/quota:** RSS feeds are free to fetch (subject to outlet terms); FRED and BI endpoints are free with attribution/terms; market data may need a paid tier. Two runs/day is light for quotas because the collector makes batched calls and Pi only reads a compact JSON snapshot; LLM cost is for synthesis only.

### 4.3 Scheduling at 07:00 and 17:00 WIB

- **Feasible with systemd timers** (host timezone already `Asia/Jakarta`). A single templated pipeline or two units can run at 07:00 and 17:00; the collector must finish before Pi starts.
- **Generation takes minutes**, not seconds: RSS/API collection + LLM synthesis may take ~1–10 minutes depending on model latency and source volume. Decide whether the user wants:
  - **Ready at 07:00/17:00:** start the collector around 06:20–06:30 and 16:20–16:30 WIB (buffer depends on measured runtime), publish + notify when ready; or
  - **Start at 07:00/17:00:** expect the digest notification a few minutes later.
- Use `TimeoutStartSec` (e.g. 15–20 min), a lock so runs cannot overlap, one retry on transient failure, and never publish an invalid/partial digest. `OnFailure=notify-failure@%N.service` already exists and can alert `vps-critical`. Add an Uptime Kuma Push monitor (expected every 12 h / timeout ~13–26 h) so a silent timer failure is caught.
- **Persistent=true** on timers should be considered carefully: after downtime it could generate a stale "morning" digest late; a missed-run alert may be preferable to a catch-up run.

### 4.4 ntfy notification

- Existing ntfy is suitable. Required additions: a **dedicated topic** (e.g. `news-digest`), a **dedicated sender token** with publish-only access (least privilege), and a read/subscribe permission for the user's phone app (admin account or read token). Because `auth-default-access: deny-all`, ACL entries must explicitly allow the topic; `web-root: disable` means the phone app is the reading/notification surface, and links should open the digest site (not ntfy web).
- **Message design:** use `Title`, `Click: <digest URL>`, `Tags: newspaper`, default priority, and a body with the Executive Snapshot bullets + "Open full digest". Keep under the default 4 KB message limit; do not send the full 2,000–2,800-word digest in the notification. Attachments expire (default 3 h) and are unsuitable as the archive.
- **Deep links:** ntfy `Click` supports arbitrary URI schemes, but an HTTPS URL is the reliable cross-platform choice and gives the fallback the user asked for. It opens the digest web page even if the reader app is not installed/configured; an optional Action button can point to the reader web UI. App-specific deep links (e.g. `ntfy://`, reader schemes) are inconsistent across iOS/Android and should not be the only path.
- **Phone action still needed:** the ntfy app on the phone must subscribe to the new topic (and use the `https://ntfy.boardwallfloor.cloud` server). Existing observability README notes mobile push subscription is a user action.

### 4.5 Reader / mobile app options

| Option | What runs on faris | Mobile experience | Pros | Cons / verdict |
| :--- | :--- | :--- | :--- | :--- |
| **A. Static digest page + Atom feed** | Caddy serving static HTML + `feed.xml` (could sit behind Authelia, with a tokenized feed URL for apps) | Browser/PWA; any RSS app (Reeder, NetNewsWire, Read You, FeedMe) can subscribe directly to the Atom feed | Smallest attack surface, zero extra runtime/DB, instant ntfy fallback, strict CSP-friendly, easy backup (just files) | No server-side read/unread sync; feed URL/auth must be designed so apps can fetch; “reader” is the phone app, not a hosted service |
| **B. Miniflux + Postgres** | Miniflux container (loopback) + DB (reuse existing Postgres 15 with separate DB/role, or its own small Postgres) | Responsive web UI + third-party apps via **Fever** or **Google Reader API** (Reeder, NetNewsWire, Unread, FeedMe, FocusReader, etc.) | True self-hosted reader with read/unread state, stars, categories, REST API, OIDC/passkey/auth-proxy support; lightweight Go binary; fits current resources | **No official mobile app**; mobile setup needs separate integration credentials; wrapping whole site in Caddy `forward_auth` breaks API clients; another service/DB/backup/monitor to maintain; third-party apps may be paid or have quirks |
| **C. FreshRSS** | PHP 8.2+ app (Docker image bundles nginx/PHP) + SQLite/Postgres | Responsive web UI + Google Reader/Fever apps | Mature, supports SQLite (single-file backup), broad app compatibility | PHP/web-server stack not present on faris; heavier surface than Miniflux; more maintenance; not preferred here |
| **D. Existing Memos** | Already running at `/opt/memos` | Memos web/PWA or third-party clients | No new service | Not a feed/digest reader; long-form reading and archive/feed semantics are wrong; do not overload it |

**How Miniflux would receive digests:** the publisher writes the digest into the static archive and updates an Atom feed. Miniflux subscribes to that feed (one feed, not one per story). Because Miniflux blocks private/loopback feed URLs by default (`FETCHER_ALLOW_PRIVATE_NETWORKS=0`), the feed should be reachable over its public HTTPS URL (optionally a hard-to-guess token path) or the private-network setting must be deliberately enabled. Miniflux polls feeds on a schedule (default 60 min); set polling shorter (e.g. 5 min) or trigger refresh via its API after publish so the mobile app sees it promptly. Set `CLEANUP_ARCHIVE_READ_DAYS=-1` / `CLEANUP_ARCHIVE_UNREAD_DAYS=-1` if the archive must be kept (defaults delete read after 60 days / unread after 180 days).

**Auth nuance for Miniflux:** Miniflux supports generic OIDC, so web login could use Authelia OIDC. Mobile apps need the Fever/Google Reader integration username/password (or REST API key). Do not put Caddy `forward_auth` in front of the whole Miniflux host; either let Miniflux handle auth itself or exempt its API/app paths. If app setup is too much friction, the web UI itself is responsive and the **static page + ntfy link** already satisfies reading.

### 4.6 Security, reliability, and operations

- **Pi sandbox is mandatory:** run as non-root in Docker with read-only root filesystem where practical, a dedicated writable directory, no `/opt`, no Docker socket, no host SSH keys, no `/etc/observability` secrets, no CAP_SYS_ADMIN; pass only the LLM key and mount only `inputs/<slot>.json` + the output path. Allowlist only the write-output tool (**no generic webfetch/browser, no RSS/network tools, no `bash`/`edit`**). The RSS/finance collector runs separately, fetches only allowlisted feed URLs/API endpoints, enforces timeouts/byte caps/SSRF protections, strips HTML, and never gives Pi shell access. Pin Pi and extension versions; review extension code or write a minimal one. Pi's own docs warn that prompt injection from untrusted content is outside the safety boundary; removing arbitrary page fetch/network tools reduces but does not eliminate that risk.
- **Secrets:** store the LLM provider key, finance API key(s), and ntfy sender token in the local credential store and remote root-only 600 files / systemd `LoadCredential`/env; never in git or prompt. The LLM key goes only to Pi; finance keys go only to the collector. Rotate on leak.
- **Output integrity:** publish atomically (write to temp, validate, rename/symlink switch), keep previous editions, and sanitize HTML. Reject run on section/count/word-count/source-URL validation failure; retry once; notify failure.
- **Backups:** include `/opt/news-digest` (prompts, configs, archive, feed) and Miniflux DB/volume if added in the existing daily backup pattern; old digest text is tiny (~tens of KB/day). Current faris backups are local-only; off-box copy remains a residual risk.
- **Monitoring:** Uptime Kuma Push monitor per edition or a single 12 h heartbeat, Beszel container alert, `OnFailure` to ntfy `vps-critical`, and a health page for the digest site. Check TLS cert expiry via existing Kuma pattern.
- **Resource fit:** at 2 vCPU / ~2.4 GiB available / 43 GB free, a one-shot Pi container plus Miniflux fits with headroom, but must be verified with live measurements (no local benchmark claims). Homepage is already near its 256m limit, so new containers need their own limits and should not pressure it.
- **Network:** existing Cloudflare DNS-only pattern + Caddy LE cert works; no firewall change needed (443 already open). Pi container needs outbound internet only to the LLM provider; the collector needs outbound internet to allowlisted RSS feeds and finance APIs.

## 5. Cost and effort (rough, to validate in pilot)

- **Pilot (recommended before full build):** install nothing persistent on faris yet; or run a disposable collector + Pi container for 3 dry runs using chosen provider and finance data source. Measure wall time, tokens/cost, RSS coverage/depth, finance API coverage/latency, citation quality, section counts, and repeat rate. Effort to build the RSS/API collector + static-page/ntfy pipeline: roughly **1 day** plus prompt tuning.
- **Reader upgrade (Miniflux):** roughly **0.5–1 day** including DNS/TLS, DB/role, auth/app integration, backup/monitor, and mobile verification.
- **Recurring cost:** depends on LLM provider/model plus any paid market data API plan; RSS, FRED, and BI endpoints are free subject to terms. Synthesis from a compact snapshot is cheaper and faster than agentic page fetching, but two 10–14 minute digests/day is still a meaningful token workload; pick a budget cap or cheaper model and verify provider terms before committing.

## 6. Decisions needed before implementation

1. **Provider/model:** Which LLM account/API key should Pi use? (OpenCode Go key, ChatGPT/Codex plan, Anthropic, Gemini, OpenRouter, etc.) Confirm it is acceptable for unattended server use and set a monthly cap.
2. **Finance data provider plan:** which market data API/plan should cover global indices + commodities + FX (and is a paid tier acceptable for reliable coverage)? Confirm the exact symbol list and whether BI JISDOR is the preferred USD/IDR source (daily reference) or a live FX quote is required. FRED/BI/BPS/ECB for rates/inflation uses free official sources.
3. **RSS source allowlist:** approve the initial trusted feed list per section (and whether a feed's summary-only depth is acceptable). Note any outlets that must be included or excluded; confirm whether aggregator/Google News RSS is acceptable for outlets without official feeds (e.g. Reuters/AP), or only direct official publisher feeds.
3. **Reader path:** start with static page + Atom feed + ntfy link (recommended), or add Miniflux immediately? Which phone OS/app (e.g. iOS Reeder/NetNewsWire vs Android FeedMe/FocusReader) should be verified?
4. **Timing semantics:** digest **ready/notified by** 07:00/17:00 WIB (start ~30 min earlier) or generation **starts at** 07:00/17:00 (notification arrives a few minutes later)?
5. **Site access:** new subdomain name, and should the web archive sit behind Authelia SSO or be an unguessable URL? How should the Atom feed be exposed to the reader without breaking SSO?
6. **ntfy topic/name and payload:** new `news-digest` topic; confirm snapshot bullets + “Open full digest” is enough (full digest stays on the page).
7. **Retention/backups:** keep all editions indefinitely or prune; is a later off-box backup needed?

## 7. Verdict

| Area | Verdict |
| :--- | :--- |
| Pi on faris | ✅ Feasible in Docker; no Node today; **needs LLM credential** |
| News data / digest quality | ✅ Feasible **trusted RSS allowlist (no generic webfetch) + direct finance APIs**; ⚠️ feed depth varies (summary-only feeds), some feeds block faris (e.g. CNBC 403), Reuters/AP official RSS limited; needs pilot/source allowlist |
| Finance accuracy | ✅ Direct API collector + snapshot validation is stronger than LLM/web data; ⚠️ global indices/commodities may need a paid market-data tier; BI JISDOR endpoint needs re-verification or fallback |
| 07:00 + 17:00 WIB schedule | ✅ Feasible with systemd timers (host TZ Asia/Jakarta); allow generation lead time |
| ntfy notification + URL | ✅ Feasible on existing ntfy; add dedicated topic/ACL; HTTPS `Click` URL |
| Mobile reader app | ✅ Feasible via Miniflux + third-party apps; ⚠️ no first-party app, auth/setup caveats; static page/feed is guaranteed fallback |
| Resource capacity | ✅ Fits current headroom (~2.4 GiB RAM, 43 GB disk); verify with live trial |
| Security | ⚠️ Requires container isolation + narrow tools + secret separation; do not run Pi directly as `ubuntu` |
| Cost | ⚠️ Unknown until LLM provider and market-data plan chosen; measure in a 3-run trial |

**No blocking technical issue found.** The genuine prerequisites are (a) an LLM provider credential/plan, (b) a market-data API plan covering the required global indices/commodities (and a verified USD/IDR source), (c) the approved trusted RSS feed allowlist, and (d) an explicit choice between “static page + feed + ntfy link” and “Miniflux + mobile app” (or both). A short pilot should run before installing a persistent service so feed depth, finance API coverage, synthesis quality, runtime, and monthly cost are measured on `faris` itself.

## 8. Sources reviewed

- Pi repository / README: https://github.com/earendil-works/pi (formerly `badlogic/pi-mono`)
- Pi CLI / modes / providers / subscriptions / security / containerization docs: `packages/coding-agent/docs/{cli,providers,subscriptions,security,containerization}.md` in the Pi repo
- npm package metadata: https://registry.npmjs.org/@earendil-works/pi-coding-agent/latest (v1.12.0, Node ≥ 22.19)
- Pi web access extension (not recommended for this design): https://github.com/nicobailon/pi-web-access
- Bank Indonesia JISDOR / BIMA endpoint: https://www.bi.go.id/en/statistik/informasi-kurs/jisdor and https://bi.go.id/bimawebservice/api/Statistik/Jisdor (probe returned reset/302 on 2026-12-27)
- FRED API: https://fred.stlouisfed.org/docs/api/fred/
- Market-data provider limits reviewed (verify current terms): https://twelvedata.com/docs, https://finnhub.io/docs/api, https://www.alphavantage.co/documentation/
- Miniflux README/configuration: https://github.com/miniflux/v2 and https://miniflux.app/docs/configuration.html
- Miniflux mobile APIs: https://miniflux.app/docs/google_reader.html, https://miniflux.app/docs/fever.html, https://miniflux.app/docs/apps.html
- FreshRSS requirements and mobile access: https://github.com/FreshRSS/FreshRSS and https://freshrss.github.io/FreshRSS/en/users/06_Mobile_access.html
- ntfy publishing (`Click`, actions, message/attachment limits): https://docs.ntfy.sh/publish/
- Live read-only SSH checks of `faris` (2026-12-27 ~00:35–00:40 WIB) and existing faris docs: `observability/README.md`, `docs/LESSONS.md`

## 9. Update after PRD review (2026-12-27, ~01:45 WIB)

The PRD review and user decisions updated the target design; see [`docs/news-digest-prd-review.md`](news-digest-prd-review.md) for the full list.

- **Schedule confirmed:** 07:00 and 17:00 WIB. Run conservatively early (e.g. ~05:15/15:15 WIB, tune after pilot) with a generous timeout, publish when valid, and notify at 07:00/17:00 WIB. Use slot-aware keys (`YYYY-MM-DD-morning|evening`), per-slot windows/prompts, and slot-aware idempotency.
- **AI harness switched from Pi to OpenCode CLI:** one-shot `opencode run --standalone` (verified OpenCode v2.6.7 locally; faris has no opencode/Node/Pi yet). Use a no-tools `digest-writer` agent (deny all permissions), `--file` inputs, `--format json`, `--archived`, only `OPENCODE_API_KEY`, container/dedicated user. Disable/stop OpenCode's shared background service (`opencode service set disabled true` + `opencode service stop`), never run `opencode serve`, and verify no OpenCode/Node process remains after a run so it does not idle-consume memory. Triage/embeddings can stay direct OpenCode Go API calls (or a second standalone run for triage) with title-similarity fallback.
- **No `trafilatura` / no page fetch:** use RSS content, Google News RSS descriptions, and Exa text/highlights only; accept shorter depth. Exa is an **optional trial** for now (may ask for card verification; $10/mo credit; Auto $7/1k + contents/summary charges; 150–180 queries/mo is well below $10). Finance caveats accepted but must be labeled with expanded `markets.json` (rates/inflation, per-field provenance/as_of/instrument/delay/weekly change, null/unavailable + fail-closed).
- **Story target:** minimum 5 is the attempt for Geopolitics and Indonesia/ASEAN (plus slow-day/weekend exception; no padding). **Core read/notify flow unchanged:** static HTTPS page + Atom feed/reader + ntfy click URL; Telegram optional only.
