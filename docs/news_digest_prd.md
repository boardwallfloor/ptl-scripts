# PRD: Automated Morning News Digest Service (Pi + OpenCode Go)

**Status:** Draft v1.0  
**Target Environment:** Self-hosted Linux VPS (cron / systemd timer, optional Docker isolation)  
**Primary Runtime:** Python 3.11+ (deterministic ingestion, dedup, market data, delivery) + `pi` (`@earendil-works/pi-coding-agent`) as the headless AI harness via OpenCode Go  
**Target Schedule:** Daily morning briefing (06:00–07:00 WIB / UTC+7), including weekends  
**Budget Target:** \$0 additional spend beyond existing VPS and OpenCode Go subscription (no credit-card-gated search APIs)

---

## 1. Product Goal & Problem Statement

Build a reliable, self-hosted morning news briefing (~10–14 minute read) delivered in English that combines **curated depth** (trusted RSS feeds), **broad breaking discovery** (Google News RSS + Exa free tier), and **verified structured numbers** (market/FX APIs)—synthesized through the `pi` coding agent harness backed by OpenCode Go.

### Why a hybrid pipeline beats RSS-only or prompt-only setups
- **Pure RSS** misses breaking overnight stories outside the static feed list and often serves truncated 1–2 sentence teasers.
- **Pure web search** introduces SEO noise, inconsistent domains, and repetitive hits across sources.
- **Unstructured LLM news scraping** risks hallucinated closing prices, fabricated URLs, or stale training-data context.
- **This architecture** separates deterministic data collection (Python) from editorial reasoning (`pi` + OpenCode Go), enforcing strict grounding against retrieved URLs and live market figures.

### Non-Goals
- No credit-card-required APIs (e.g., Brave Search API is explicitly excluded).
- No real-time intraday alert stream or multi-user SaaS dashboard in v1.
- No reliance on a search-less LLM to invent facts, URLs, or market closes from memory.

---

## 2. System Architecture

```text
[Scheduler: systemd timer / cron @ 06:00 WIB]
                │
                ▼
┌──────────────────────────────────────────────────────────┐
│  Stage 1 — Deterministic Ingestion (Python)              │
│  • Curated RSS (EN + Bahasa Indonesia primary sources)   │
│  • Google News RSS (1 search feed/section, when:1d)      │
│  • Exa API (Starter free tier, Auto live-crawl/section)  │
│  • Structured Market/FX API (Indices, Oil, Gold, USD/IDR)│
└──────────────────────────┬───────────────────────────────┘
                           ▼
┌──────────────────────────────────────────────────────────┐
│  Stage 2 — Normalization, Extraction & Dedup (Python)    │
│  • Time-window gate (past 12–24h; weekly on weekends)    │
│  • Decode Google News redirects + trafilatura full text  │
│  • Cluster duplicates (qwen3-embedding-8b via Go API)    │
│  • Output: data/run-YYYY-MM-DD/raw_clusters.json         │
└──────────────────────────┬───────────────────────────────┘
                           ▼
┌──────────────────────────────────────────────────────────┐
│  Stage 3 — Triage & Ranking (OpenCode Go, Fast Tier)     │
│  • Model: opencode-go/deepseek-v4.1-flash (or glm-5.3-flash)
│  • Score relevance (1–10), assign section, drop fluff    │
│  • Output: top ~20–25 clusters -> candidates.json        │
└──────────────────────────┬───────────────────────────────┘
                           ▼
┌──────────────────────────────────────────────────────────┐
│  Stage 4 — Synthesis via Pi Harness (Headless)           │
│  • Command: pi --no-session --mode text                  │
│      --model opencode-go/glm-5.3                         │
│      @prompts/digest.md @candidates.json @markets.json   │
│      -p "Generate today's morning briefing."             │
│  • Output: digest-YYYY-MM-DD.md                          │
└──────────────────────────┬───────────────────────────────┘
                           ▼
┌──────────────────────────────────────────────────────────┐
│  Stage 5 — Validation, Delivery & Archival (Python)      │
│  • Automated URL check (every link exists in input JSON) │
│  • Split & deliver to Telegram (or email/webhook)        │
│  • Persist run logs, token usage, and Markdown archive   │
└──────────────────────────────────────────────────────────┘
```

---

## 3. Data Sources & Zero-Card Budget

| Source Layer | Provider / Mechanism | Purpose | Quota / Cost Policy |
| --- | --- | --- | --- |
| **Curated RSS** | Direct RSS/Atom feeds (10–25 high-signal outlets, blogs, ministries, newsletters via kill-the-newsletter) | High-signal depth, primary policy releases, Indonesia/ASEAN coverage | Free, no account |
| **Google News RSS** | `https://news.google.com/rss/search?q=<query>+when:1d` | Zero-cost broad discovery across all 5 sections | Free, no account |
| **Exa Search API** | Starter plan (`Auto` search with text/highlights) | Live-crawled overnight coverage & clean pre-extracted text fallback | \$10/mo recurring free credit, no card (5–6 queries/day ≈ ~150–180/mo) |
| **Market & FX API** | Structured free endpoints (e.g., Frankfurter API for USD/IDR + Yahoo Finance via `yfinance` for S&P 500, Nasdaq, Euro Stoxx 50, Brent/WTI, Gold, US 10Y) | Exact, verifiable overnight closes & rates for Section 3 | Free, no card |
| **Article Extractor** | `trafilatura` (local Python) + Exa text fallback | Full body text for teaser-only RSS feeds | Free, runs locally on VPS |

### Recommended Query Allocation per Daily Run
- **Google News RSS:** 5–8 topic feeds (polled every 4–6h or once at 05:45 WIB).
- **Exa `Auto` Search:** 5–6 targeted queries (1 per digest section + 1 optional overnight US/Europe sweep) → ~180 calls/month, well within Exa's \$10/mo free Starter allowance (~1,400 Auto searches/mo).
- **Curated RSS:** Seeded with a mix of English global sources (e.g., Reuters/AP mirrors, central bank/ministry feeds, tech/AI lab blogs) and Bahasa Indonesia sources (e.g., Antara, Kontan, Kompas, Bisnis Indonesia).

---

## 4. Functional Requirements

### FR-1: Ingestion & Extraction
- Fetch all Curated RSS and Google News RSS items published within the last **24 hours** (configurable `WINDOW_HOURS=24`).
- Resolve Google News redirect tokens to canonical publisher URLs before deduplication and scraping.
- Extract full article text via `trafilatura` when RSS body length is `< 400` characters. Retain source metadata (`title`, `url`, `source_name`, `published_at`, `language`, `raw_text`, `origin`).
- Query Exa `Auto` search with `start_published_date` set to `now - 24h` and `contents.text` enabled (capped at ~1,500 chars per article to keep token usage tight).
- Pull structured overnight market snapshot into `markets.json` (on Sat/Sun, pull latest Friday close and 5-day weekly change).

### FR-2: Deduplication & Clustering
- Compute lightweight embeddings for each item's `title + lead` using `qwen3-embedding-8b` via OpenCode Go (\$0.01/1M tokens), falling back to normalized title similarity if the embedding endpoint is unavailable.
- Merge items exceeding cosine similarity threshold (`0.84`, tunable) into a single **story cluster**, retaining all unique canonical URLs and preferring the longest extracted body text as primary context.

### FR-3: Two-Stage AI Processing with Pi & OpenCode Go
- **Stage 3 (Triage):** Use a fast, high-allowance OpenCode Go model (`opencode-go/deepseek-v4.1-flash` or `opencode-go/glm-5.3-flash`) to assign each cluster to one of the 5 sections (or `drop`), score importance `1–10`, and select the top **20–25 clusters** total.
- **Stage 4 (Digest Synthesis via `pi`):** Invoke `pi` headlessly with `--no-session --mode text` using a strong writer model (`opencode-go/glm-5.3` default; `opencode-go/kimi-k3.1-pro` or `opencode-go/qwen4-max` configurable for bilingual nuance).
  - Note: OpenCode Go requires `OPENCODE_API_KEY` and sends session headers natively from `pi`.
  - DeepSeek models on OpenCode Go require `Global` enabled under Workspace **Settings › Privacy › Regions**.

### FR-4: Digest Content & Editorial Format
Every run produces one Markdown document in **English** with this exact section order:
1. **Executive Snapshot:** 3 crisp bullets — biggest geopolitical/macro takeaway, key headline numbers, and main risk/event to watch today.
2. **Section 1 — Global Geopolitics (up to 5 stories):** Active conflicts, diplomacy, sanctions, tariffs/trade disputes, elections, alliances, and Asia/global trade knock-on effects.
3. **Section 2 — Indonesia & ASEAN (up to 5 stories):** Indonesian domestic politics, policy, infrastructure, regional diplomacy, and major Southeast Asian developments. Translate Bahasa Indonesia sources naturally while preserving official agency names and IDR figures.
4. **Section 3 — Finance & Markets (2–3 stories + plain-English snapshot):** Grounded strictly in `markets.json` + relevant articles. US/Europe closes, oil, gold, USD/IDR, and interest rates/inflation. Strictly plain English—no unexplained jargon/acronyms (e.g., `"0.25% rate cut"` instead of `"25 bps dovish pivot"`). On weekends, show latest weekly close and themes ahead.
5. **Section 4 — AI (2–3 stories):** New models, products/agents, research breakthroughs, enterprise adoption, regulation/safety.
6. **Section 5 — Tech (2–3 stories):** Hardware, semiconductors, consumer apps/platforms, startups, cybersecurity, big tech business/legal moves.
7. **Day-Ahead Watch:** Brief list of key data releases, summits, policy announcements, or events expected in the next 12–24 hours (**only** items explicitly stated in retrieved sources).

**Per-story format (mandatory):**
- **(a)** Headline with core numbers up front.
- **(b)** 1 concise paragraph of context and what happened.
- **(c)** 1–2 sentences on why it matters and what to watch next.
- **(d)** Verified source links copied verbatim from input JSON (multiple links when clustered).

**Slow-day / Weekend rule:** Never pad with minor filler just to hit a count. If a section has fewer high-impact stories, output fewer stories or include one deeper backgrounder/follow-up on an ongoing major story.

### FR-5: Grounding & Output Validation
- Before delivery, run a deterministic post-check script on `digest-YYYY-MM-DD.md`:
  - Extract every URL in the generated Markdown and verify it exists verbatim in `candidates.json` (or `markets.json` source list). Strip or flag any unrecognized URL.
  - Ensure all 7 required headings are present and total word count is within target range (~1,800–2,800 words for a 10–14 min read).

### FR-6: Delivery & Failure Handling
- Deliver the validated briefing to Telegram (auto-chunking at Telegram's 4,096-character limit on section boundaries) and archive to `archive/YYYY-MM-DD.md`.
- If one ingestion source fails (e.g., Exa timeout or Google News 429), log the warning, continue with the remaining sources, and append a 1-line footnote in the digest noting the degraded source.
- If `pi` fails or returns empty output, retry once with a configured fallback model (e.g., `opencode-go/glm-5.3` → `opencode-go/qwen4-max`), then send an error notification instead of a blank digest.

---

## 5. Data Contracts (Schemas)

### `candidates.json` (input to `pi`)
```json
{
  "run_date": "2026-12-27",
  "window_hours": 24,
  "is_weekend": true,
  "clusters": [
    {
      "cluster_id": "c_014",
      "suggested_section": "indonesia_asean",
      "importance_score": 8,
      "primary_title": "Original headline",
      "language": "id",
      "body_excerpt": "Extracted full text or truncated summary (max ~1,500 chars)",
      "sources": [
        {
          "name": "Kontan",
          "url": "https://...",
          "published_at": "2026-12-26T22:15:00Z",
          "origin": "curated_rss"
        }
      ]
    }
  ]
}
```

### `markets.json` (injected verbatim into Section 3)
```json
{
  "as_of": "2026-12-26T21:00:00Z",
  "mode": "weekly_close",
  "indices": {
    "sp500": {"close": 0, "change_pct": 0.0},
    "nasdaq": {"close": 0, "change_pct": 0.0},
    "euro_stoxx_50": {"close": 0, "change_pct": 0.0}
  },
  "commodities": {
    "brent_usd": {"price": 0.0, "change_pct": 0.0},
    "gold_usd": {"price": 0.0, "change_pct": 0.0}
  },
  "fx": {
    "usd_idr": {"rate": 0, "change_pct": 0.0}
  }
}
```

---

## 6. Headless Pi Harness Configuration & Security

### Installation & Auth (on VPS)
```bash
# Requires Node.js 22.19+
npm install -g --ignore-scripts @earendil-works/pi-coding-agent
export OPENCODE_API_KEY="oc_sk_..."
```

### Headless Invocation Pattern
```bash
pi --no-session \
   --mode text \
   --model opencode-go/glm-5.3 \
   @prompts/digest.md \
   @data/run-2026-12-27/candidates.json \
   @data/run-2026-12-27/markets.json \
   -p "Generate today's morning news digest using ONLY the attached files." \
   > data/run-2026-12-27/digest.md
```

### Security & Sandboxing Requirements
- `pi` has **no built-in sandbox or interactive permission prompts** and runs with the OS permissions of the invoking user.
- For unattended VPS cron execution:
  1. Run under a dedicated unprivileged user (e.g., `digest`) or inside a read-only/minimal Docker container mounting only `prompts/` (ro) and `data/run-YYYY-MM-DD/` (rw).
  2. Never pass Telegram bot tokens or admin SSH credentials into `pi`'s environment—only `OPENCODE_API_KEY`. Handle Telegram delivery strictly in the outer Python script after `pi` exits.

---

## 7. Non-Functional Requirements

- **Runtime budget:** Entire daily run finishes in `< 5 minutes`.
- **Reliability:** Idempotent per date (re-running overwrites `run-YYYY-MM-DD/` safely without duplicate sends unless `--force` is passed).
- **Observability:** Structured JSON log per run recording item counts per source, cluster count, triage pass rate, model used, wall-clock duration, and URL validation failures.
- **Maintainability:** All feeds, Google News queries, Exa queries, and model IDs live in one `config.yaml` file.

---

## 8. Implementation Milestones

1. **M1 — Ingestion & Market Snapshot (Day 1–2):** Build `config.yaml`, RSS + Google News RSS fetcher (with redirect decoding + `trafilatura`), Exa `Auto` client, and `markets.json` script. Verify raw JSON output.
2. **M2 — Clustering & Triage (Day 3):** Add `qwen3-embedding-8b` clustering and Stage 3 triage scoring to produce `candidates.json`. Tune similarity threshold so duplicates collapse cleanly.
3. **M3 — Pi Harness Integration & Prompt Tuning (Day 4):** Wire headless `pi` call using the rewritten grounded prompt (`prompts/digest.md`), run URL validator, and manually review 2 weekday + 1 weekend output.
4. **M4 — Containerized VPS Deployment & Delivery (Day 5):** Add Telegram delivery, wrap `pi` in an isolated container/user, configure systemd timer (`06:00 WIB`), and enable failure alerting.

---

## 9. Acceptance Criteria

- [ ] Runs end-to-end unattended on the VPS at 06:00 WIB with zero credit-card-required search APIs.
- [ ] Every URL in the delivered digest matches a canonical URL from `candidates.json` (0 hallucinated links).
- [ ] Finance & Markets numbers match `markets.json` verbatim with plain-English explanations.
- [ ] Duplicate stories across Curated RSS, Google News RSS, and Exa are merged into single entries with multiple source links.
- [ ] Bahasa Indonesia sources appear cleanly translated into English without losing official names or IDR values.
- [ ] `pi` executes in an isolated environment without access to delivery tokens or unrelated VPS files.
