# PRD review — Automated News Digest (OpenCode + OpenCode Go)

**Date:** 2026-12-27 (WIB)
**PRD reviewed:** [`docs/news_digest_prd.md`](news_digest_prd.md) (Draft v1.0 — titled "Pi + OpenCode Go")
**Related:** [`docs/news-digest-faris-feasibility.md`](news-digest-faris-feasibility.md)
**Status:** Review updated with user decisions received 2026-12-27 (~01:40 WIB). **Implemented in Go and deployed on faris 2026-12-27** — see `news-digest/README.md`, `news-digest/deploy/README.md`, and the deployment entry in `docs/history/2026-12-27.md`.

## 0. Decisions incorporated (2026-12-27)

| Topic | Decision |
| :--- | :--- |
| Schedule | **07:00 and 17:00 WIB** (two runs/day, weekends included) |
| Runtime | Conservative, not `<5 min`; start early enough that the run is guaranteed finished before the notification deadline |
| Article extraction | **Remove `trafilatura`**; no arbitrary page fetching. Use RSS/Google News/Exa text only |
| Story minimums | **Minimum 5 is the target/attempt** for Geopolitics and Indonesia/ASEAN; slow-day/weekend exception still applies; do not pad |
| AI harness | **Move from Pi to OpenCode CLI (headless, one-shot)**; ensure OpenCode is not left idling and consuming memory |
| Exa | **Use Exa for now as an optional trial**; card verification may be requested (no charge); actual pricing/credits tracked |
| Finance | Known caveats accepted for now (Frankfurter = blended EOD reference, not JISDOR/live; `yfinance` = unofficial/fragile; symbol traps) — PRD/schema must state them, label values, add missing fields, and fail closed |
| Read/notify flow | **Same as planned:** validated digest → static HTTPS page/Atom feed/reader → ntfy notification with link; Telegram optional only |

## 1. Verdict

**Feasible with remaining PRD amendments — no technical blocker, core flow unchanged.**

The architecture matches our plan: deterministic collection/validation outside the LLM → normalized/clustered inputs → OpenCode synthesis only → deterministic validation → HTTPS reader page + ntfy click-through. It fits `faris` (2 vCPU / ~2.4 GiB available / 43 GB free / Docker 29.1.3) and the existing ntfy/Caddy stack.

The PRD document itself still describes the **old** design in several places (Pi harness, `trafilatura`, 06:00 single morning run, Telegram-only delivery, thin `markets.json`, "up to 5"). Those must be amended before building so implementation and acceptance tests agree with the decisions above.

| Area | Assessment |
| :--- | :--- |
| Core pipeline (ingest → normalize → dedupe → triage → synthesis → validate → deliver) | ✅ Sound; matches our plan |
| OpenCode (replacing Pi) + OpenCode Go | ✅ Feasible; use `opencode run --standalone` one-shot, no shared service; custom no-tools agent; container/user; only `OPENCODE_API_KEY` |
| Curated RSS | ✅ Feasible; ⚠️ feed health varies (BBC/Al Jazeera/Jakarta Post/Antara 200; CNBC 403 from faris); avoid unofficial mirrors |
| Google News RSS discovery | ✅ Feasible; ⚠️ encoded redirects are brittle/undocumented; rate-limit/fallback/tests needed |
| Exa (trial, optional) | ✅ Usable now; ⚠️ may ask for card verification; $10 credits/mo, Auto $7/1k + extras; 150–180 queries/mo well below $10 |
| No `trafilatura` / no page fetch | ✅ Decided; depth limited to RSS/Google News/Exa text; accept shorter stories |
| Embeddings via `qwen3-embedding-8b` | ✅ Endpoint exists on OpenCode Go; ⚠️ verify direct API usage terms/limits; title-similarity fallback remains |
| Finance APIs | ⚠️ Work for a personal digest with explicit labeling/fallback; not official/contracted market data; schema must be expanded |
| Output validation | ✅ Required; must enforce finance numbers, URLs, target story counts, fields, placeholders |
| Delivery | ✅ Primary = static page/Atom + ntfy click URL (+ optional Miniflux/mobile app); Telegram optional |
| Schedule | ✅ 07:00 + 17:00 WIB; requires slot-aware keys/windows/prompts and start-early schedule |
| Runtime | ✅ Conservative: start early (e.g. ~05:15/15:15 WIB, tune after pilot), timeout ~30 min, notify at/after ready; not `<5 min` |
| Security | ✅ OpenCode one-shot + no-tools agent + container; OpenCode Go key isolated; delivery/Exa keys outside |
| 5-day delivery estimate | ⚠️ Slightly optimistic; budget 6–8 days for OpenCode wiring, feed/decoder hardening, prompt/validation tuning |

## 2. Remaining must-fix PRD amendments

### 2.1 Schedule, slot keys, and conservative pre-deadline run

- **Requirement:** notifications at **07:00 and 17:00 WIB**. Run early enough to guarantee completion before the deadline.
- **Remaining PRD conflict:** single 06:00 WIB morning run; `data/run-YYYY-MM-DD/`, `archive/YYYY-MM-DD.md`, `run_date`-only idempotency, `WINDOW_HOURS=24`, and `when:1d` collide when two runs exist.
- **Required changes:**
  - Keys: `YYYY-MM-DD-morning` / `YYYY-MM-DD-evening` (or `am`/`pm`) in `data/run-*`, archive, contracts, and delivery dedupe. Include `slot`, `window_start`, `window_end` (UTC + WIB).
  - Windows/prompts: morning = last 12–24 h (overnight US/Europe + prior Asia day); evening = since morning (~8–10 h, Europe/Asia day + US pre-market/early session). Pass previous digest headlines/URLs to avoid repeats. Weekend = weekly close + backgrounder, no padding.
  - Timing: **run early, publish when valid, notify at 07:00/17:00 WIB** (ntfy supports scheduled delivery with `Delay`, or separate notify timer); if the run finishes late, notify immediately and flag delay. Suggested starting point: collector begins **~05:15 WIB** for the morning slot and **~15:15 WIB** for the evening slot; tune earlier after the pilot. Use generous timeout (30 min), systemd timers, single-flight lock, `OnFailure` + Uptime Kuma Push.
  - Do not leave `Persistent=true` catch-up causing a stale digest after downtime; alert instead unless intentional.

### 2.2 Remove `trafilatura` from PRD (decided)

- The PRD still specifies `trafilatura` full-text extraction in Stage 2, FR-1, sources table, and M1. **Remove it.**
- Use only feed-provided text (RSS `description`/`content:encoded`), Google News RSS descriptions, and Exa `contents.text`/highlights (capped).
- Consequences to document: stories are shorter/more summary-driven, fewer direct quotes, no paywall/bot-fetch failures from faris (CNBC 403 etc.), lower SSRF/copyright risk. Google News links still need redirect decoding; if decoding fails, skip or use the search-result link only if it resolves to the publisher.
- Google News/Exa/RSS text remains untrusted **data** — delimit in prompt, run synthesis with no tools, validate output.

### 2.3 Exa: trial only, optional, correct card/cost wording

- **Use Exa for now** as an optional source (`EXA_ENABLED`, default on for the trial; code path must still work when disabled).
- **Card:** Exa's pricing page says Starter is no-payment-method, but its docs also state **"you may be asked to add a card for account verification, but no payment is required."** Update the PRD non-goal/budget wording: card-free is **not guaranteed**; user accepts the verification risk for the trial.
- **Cost math:** Starter `$10/mo` credit; Auto `$7/1k requests` (base includes up to 10 results + page text/highlights); extra results `$1/1k`; `/contents` `$1/1k pages per content type`; AI page summaries `$1/1k pages`. `$10` ≈ 1,428 **basic** Auto calls only if no extras. For **150–180 queries/month**, base cost is ~$1.05–1.26, so even with contents/extras it should stay well under $10; for 2 runs/day (~300–360 queries/mo) base ~$2.1–2.5 — still likely under $10, but track usage per run. Log Exa request/page counts and stop using AI summaries/extra results unless needed.
- PRD should add `EXA_ENABLED`, cap results/characters, and a fallback when quota/credit runs out.

### 2.4 Switch PRD harness from Pi to OpenCode (one-shot, no idle memory)

- **User decision:** move to OpenCode. OpenCode Go remains the model provider; OpenCode CLI replaces Pi as the synthesis harness.
- **Verified locally:** `opencode v2.6.7` supports `opencode run` non-interactive mode with `--standalone`, `--model provider/model`, `--agent`, `--file`, `--format json`, `--archived`. `opencode models` lists the needed `opencode-go/*` models (`glm-5.3`, `deepseek-v4.1-flash`, `kimi-k3.1-pro`, etc.); `qwen3-embedding-8b` is available through OpenCode Go's OpenAI-compatible embeddings endpoint.
- **Remaining PRD conflict:** PRD still specifies Pi install, `pi --no-session --mode text ...`, and Pi security section. Replace with OpenCode:
  - Install a **pinned OpenCode CLI** on faris (use an official pinned release or container; faris currently lacks Node/opencode). Run in a dedicated unprivileged user/container with only the prompts + run JSON (ro), output path, and `OPENCODE_API_KEY`.
  - **One-shot invocation pattern:**
    ```bash
    opencode run --standalone \
      --model opencode-go/glm-5.3 \
      --agent digest-writer \
      --file prompts/digest.md \
      --file data/run-2026-12-27-morning/candidates.json \
      --file data/run-2026-12-27-morning/markets.json \
      --format json \
      --archived \
      "Generate today's morning news digest using ONLY the attached files."
    ```
    Parse the final response from JSON output (or use default output); redirect to staging then validate before publish.
  - **No idle OpenCode memory:** OpenCode normally starts a **shared background server** that stays alive (default location idle timeout 60 min). Do **not** use that for this service. Use `opencode run --standalone` (private server exits after the command), disable/stop the shared service on faris (`opencode service set disabled true` + `opencode service stop`), never run `opencode serve`, and verify after each run that no OpenCode/Node process remains (check `ps`/Beszel memory). Only the short-lived process should exist during a run.
  - **No-tools agent:** define `digest-writer` agent with system prompt + broad deny permissions (`{ "action": "*", "resource": "*", "effect": "deny" }`; explicitly no `shell`, `edit`, `read`, `glob`, `grep`, `webfetch`, `websearch`, `skill`, `subagent`, `question`). Inputs are attached via `--file`; output comes on stdout. This preserves the synthesis-only boundary and avoids unapproved shell/network access.
  - **Secrets:** expose only `OPENCODE_API_KEY` to the OpenCode process; Exa/finance/ntfy/delivery tokens stay in the collector/delivery scripts. Do not run as `ubuntu` with host credentials; containerize.
  - **Usage/terms:** OpenCode Go is a paid coding-agent plan with 5-hour (20% of monthly), weekly (50%), and monthly limits; docs say it is designed for OpenCode/coding agents and traffic is monitored for abuse. Verify this scheduled digest + direct Python triage/embedding usage is acceptable and within plan limits; use `GET https://opencode.ai/inference/go/v1/usage` (Go key) to monitor. Confirm the user actually has an OpenCode Go subscription + API key on faris.
  - **Triage/embeddings:** keep Stage 3 as a direct OpenCode Go API call from Python (fast model; `qwen3-embedding-8b` embeddings) with title-similarity fallback; alternatively run a second short-lived `opencode run --standalone` for triage if you want all chat calls through OpenCode. Either way, no background OpenCode server is needed. Keep model IDs in `config.yaml` and verify with `opencode models` before each deploy.

### 2.5 Finance: document limitations, expand schema, fail closed

- **Frankfurter:** free, no key, supports USD/IDR, can pin a provider with `providers=` (e.g. ECB), but it is an **end-of-day reference rate**, not live spot and not BI JISDOR. PRD must label it (source/provider, reference date) and not describe it as live/BI official. If official JISDOR is required, use the BI endpoint (needs re-verification; prior probe reset/302) or a licensed FX provider.
- **`yfinance`:** unofficial Yahoo wrapper, no SLA, may rate-limit/break on VPS IPs; PRD must list a fallback / fail-closed behavior and accept the fragility. Label instruments: `BZ=F`/`GC=F` are **front-month futures** (not spot oil/gold), and `^TNX` is the 10Y yield **×10** (raw 42.5 = 4.25%). Prefer a supported market-data API if reliability/accuracy becomes strict.
- **`markets.json` required shape (PRD currently too thin):**
  - Add `rates` (Fed funds, BI rate, US 10Y with correct units/scale) and `inflation` (US/Indonesia CPI with period + release date) — Section 3 mentions them but schema has none.
  - Per field: `value`/`close`/`rate`, `unit`, `instrument`, `source`, `as_of` (UTC + WIB), `delay_note`, `rate_type` (reference/futures/spot/official), `previous_close`, `change_pct`, and weekly `week_change_pct` for weekend mode. Global `as_of` alone is insufficient.
  - Allow explicit `null` / `{"status":"unavailable"}` + reason; validator rejects missing/zero/NaN placeholders for required fields. Fail closed: no guessed/stale numbers; omit Finance numbers with "data unavailable" or abort/notify.
  - Define weekend behavior precisely: latest Friday/last business-day close, 5-day change computed by the collector from history; holidays handled via data provider's previous close.
- **Validator:** compare every number/percent in Section 3 against `markets.json`/computed fields after format normalization; enforce source labels; reject mismatches.
- Source timestamps/providers also logged in run JSON for audit.

### 2.6 Delivery: keep ntfy + HTTPS reader flow; slot-aware idempotency

- PRD still says deliver full Markdown to **Telegram** chunked at 4,096 chars. Replace as primary with:
  - publish validated Markdown as mobile-friendly **HTTPS page** + Atom feed + archive;
  - send **ntfy** message with Title, 3-bullet snapshot, and `Click` URL to the edition (<4 KB; do not send full digest); existing `ntfy.boardwallfloor.cloud` needs a new `news-digest` topic + least-privilege token/ACL; phone app subscribes;
  - optional **Miniflux** + mobile app later, polling the digest Atom feed.
- Telegram is optional only if you still want it; do not chunk a 10–14 min read as the default notification experience. Keep bot/ntfy tokens out of OpenCode env.
- Archive/state must be slot-aware (`YYYY-MM-DD-morning|evening`) and idempotent per slot; track delivered hash/message ID; `--force` explicitly overrides. Do not double-send on retries.

### 2.7 Validation, story targets, and other PRD fixes

- **Story minimums:** replace "up to 5" with the agreed **target minimum 5** for Geopolitics and Indonesia/ASEAN (and 2–3 for Finance/AI/Tech), with the slow-day/weekend exception. Validator should check target count and log/report a shortfall; do not force padding on genuinely slow days. If below target on a normal day, flag for review (or fail if you want strict quality).
- **Validator completeness:** deterministic checks for required headings/order, word count (~2,000–2,800 for 10–14 min; 1,800 is closer to 9 min), source URLs verbatim from `candidates.json`/`markets.json` + allowed domains, multi-source links for clusters, every Finance number match, placeholder rejection, and a neutral degraded-source note (not raw errors/tokens).
- **Sources:** remove unofficial "Reuters/AP mirrors". Use official feeds; for Reuters/AP use Google News/Exa discovery resolving to the actual publisher URL + domain gating, or omit. Add per-feed health tracking (status/parse/last item age) and 429/timeout fallbacks (CNBC RSS returned 403 from faris; BBC/Al Jazeera/Jakarta Post/Antara returned 200).
- **Runtime:** remove `<5 min` hard NFR; set a conservative timeout (e.g. 30 min) and start times so generation finishes before 07:00/17:00 WIB. Measure actual times in the pilot (no local benchmark claims).
- **Idempotency:** date+slot keys; delivery state; `--force`.
- **PRD metadata/milestones/acceptance:** update title/target, architecture, FR-1/FR-3/FR-5/FR-6, schemas, security section, milestones (add OpenCode standalone/no-idle verification/Exa trial), and acceptance criteria to match these decisions.

## 3. What checks out

- OpenCode `v2.6.7` has non-interactive `opencode run --standalone`, `--model`, `--agent`, `--file`, `--format json`, `--archived`; OpenCode Go models are listed in `opencode models` and OpenCode Go docs confirm `qwen3-embedding-8b` embedding endpoint and pricing/limits.
- OpenCode agent config supports broad deny permissions, so a no-tools synthesis agent is feasible; inputs can be attached via `--file`.
- `opencode run --standalone` private server design matches the requirement to avoid idle background OpenCode service; disabling shared service/never running `opencode serve` keeps memory at zero between runs.
- Exa Starter/credits and cost model are viable for ~150–180 queries/month (card-verification risk accepted for trial).
- Frankfurter USD/IDR works without a key (probe returned a dated reference rate); yfinance works for personal use with caveats; schema/validator hardening addresses accuracy.
- RSS/Google News/Exa text ingestion without trafilatura is implementable; faris capacity is sufficient; core ntfy + HTTPS reader flow stays unchanged.

## 4. Feasibility conclusion

**Go, after amending the PRD to match the decisions above.** No blocker remains in the selected stack: OpenCode one-shot synthesis + OpenCode Go models/embeddings + RSS/Google News/Exa text + finance APIs with explicit labels/fallback + static page/Atom feed + ntfy. The main risks are now operational (OpenCode idle-service avoidance, Exa card/quota, yfinance fragility, Google News decoding, validation of long output) rather than architectural. A 3-run pilot (weekday morning, weekday evening, weekend) on faris is the right gate before enabling timers.

## 5. Sources checked

- PRD: `docs/news_digest_prd.md`; prior feasibility: `docs/news-digest-faris-feasibility.md`
- OpenCode CLI/commands docs: https://opencode.ai/docs/cli/ and https://opencode.ai/docs/cli/commands?format=md (`opencode run --standalone --agent --file --format json --archived`; shared background service vs standalone; `service set disabled true`)
- OpenCode agents/permissions docs: https://opencode.ai/docs/agents/ and https://opencode.ai/docs/permissions/ (permission rules, deny all tools, no-tools agent)
- Local CLI verification: `opencode v2.6.7`, `opencode run --help`, `opencode --help`, `opencode models` (opencode-go/glm-5.3, deepseek-v4.1-flash, kimi-k3.1-pro, etc.)
- OpenCode Go docs: https://opencode.ai/docs/go/ (plans, 5h/weekly/monthly limits, coding-agent traffic/abuse monitoring, DeepSeek Global region); embeddings docs: https://opencode.ai/docs/console/api/inference/ (`qwen3-embedding-8b`, `$0.01/1M`)
- Exa pricing: https://docs.exa.ai/reference/pricing (Starter $10/mo credit; card may be requested for verification; Auto $7/1k, Contents $1/1k pages, summaries $1/1k pages)
- Frankfurter: https://frankfurter.dev/ and `https://api.frankfurter.app/latest?from=USD&to=IDR` (reference/EOD, can pin provider)
- Faris read-only checks/probes (2026-12-27): no Node/Pi/opencode on host; BBC/Al Jazeera/Jakarta Post/Antara RSS 200; CNBC RSS 403; BI JISDOR endpoint reset/302; ~2.4 GiB RAM available, 43 GB disk free
- Miniflux/ntfy docs captured in `docs/news-digest-faris-feasibility.md`
