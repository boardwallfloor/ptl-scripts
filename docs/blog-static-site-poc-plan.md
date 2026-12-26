# Static Blog Service — Plan & Working POC

**Date:** 2026-12-26 (refined 2026-12-27 — see §1.1)
**Status:** Plan + working proof of concept (`blog-poc/` v0.2.0, 2026-12-27): writer-first v2 implemented per §1.1 (English-only, Save = draft only, explicit Go Live = automatic build + atomic VPS release deploy)
**Goal:** Plan a service that creates a static blog website with two main articles, supporting text articles, photo-only showcases, and combined text+photo articles, authored in a WYSIWYG editor (no Markdown), with a separate CMS side and public side — and, per the 2026-12-27 refinement, **zero-friction writer-first authoring with automatic static build + deploy on save**.

---

## 1. Short answer / recommendation

Build it as **two decoupled sides**:

1. **CMS side (private):** a small headless CMS with a real WYSIWYG editor, media library, login, and SQLite database.
   - **TipTap 3** (ProseMirror-based, React bindings) for WYSIWYG; content stored as structured JSON, not Markdown.
   - **Express 5 + SQLite (`better-sqlite3`)** for the API, auth, sessions and content storage.
   - **Sharp** for image validation/processing (JPEG/PNG/WebP → WebP + thumbnail).
   - **React 19 + Vite 8** for the admin UI.
2. **Public side (static):** an **Astro 6** site generated at build time from a published-only JSON export.
   - No CMS, database, or server runtime is needed to serve the public site.
   - Works on any static host (Cloudflare Pages, S3/R2 + CDN, Nginx/Caddy, GitHub Pages).

Both sides are joined by one read-only boundary: `GET /api/public/export` plus `/media/*`. Publishing is **draft → publish in CMS → rebuild static site → deploy `dist/`** — made automatic in the 2026-12-27 refinement (§1.1): **Save always writes a draft; an explicit Go Live publishes → build worker → atomic deploy → live**.

A **working POC is implemented in `blog-poc/`** with:

- Two published main articles: one **mixed** (long-form WYSIWYG text + inline photos + 3-photo gallery) and one **photo-only** (5-photo mosaic gallery, no body text).
- One **draft text-only** article to prove draft isolation.
- A CMS admin where you can log in, edit rich text, insert photos into text, add/remove/reorder gallery photos, upload new photos, create a new article, publish/unpublish, and rebuild the public site.
- Browser + API + static-output verification (see §9).

### Why not just install an existing CMS?

A ready-made platform (Payload, Strapi, Directus, WordPress headless) would give more features out of the box, but the POC question is narrower: *does WYSIWYG → structured content → static export work for text, photo-only, and mixed posts?* A thin TipTap + Astro POC answers that with very little operational surface, and the content model/export boundary remains portable if we later move to a full CMS. If the project becomes a multi-author production blog with revisions and workflows, **Payload CMS 3 is the strongest "buy" candidate** (see §3).

---

## 1.1 Writer-first refinement (2026-12-27)

The owner clarified the real product: **a custom writer-first CMS whose main value is zero friction while writing** — not a generic CMS or block editor. The earlier platform alternatives (Payload, Keystatic, etc.) are not the default path any more: they would bring back blocks/taxonomies/Markdown files/frontmatter or extra admin fields. This refinement **supersedes the block-editor and manual publish/rebuild UX described in the rest of this document**, and is **implemented in `blog-poc/` v0.2.0 (2026-12-27)** — English-only writer UI/public copy, Save = draft only, explicit Go Live = automatic build + VPS atomic release deploy (see §1.1 implementation status below; the earlier v1 POC remains in commit `9c4b53a`).

### Product principle

Open the CMS URL → cursor is already in a blank writing canvas → write text, or drop a batch of photos for a showcase → **Save** writes the draft (nothing public, no build) → when ready, press the explicit **Go Live** action → the site rebuilds and deploys automatically → status shows **Live** in the same screen. No Markdown, no tags, no frontmatter, no required metadata forms, no manual build/deploy commands, no block cards. Save never publishes or deploys; Go Live is always a separate explicit action.

### Writing experience (one canvas, not blocks)

| Situation | What the author does | What the CMS does automatically |
| :--- | :--- | :--- |
| Text article | Types in one continuous TipTap WYSIWYG surface; optional bold/italic/headings/lists/links via a minimal toolbar or selection bubble | Stores one TipTap JSON document; derives title, slug, excerpt, reading time, publish date |
| Text + photos | Keeps typing and pastes/drops photos anywhere in the text (or uses a small “+ Foto” action) | Uploads in the background (Sharp → WebP), inserts images inline, auto-sizes layout, derives cover from first image |
| Photo-only showcase | Opens the blank canvas and drops/selects many images at once (or starts from a “Foto” tab/empty dropzone); optionally adds a one-line caption by clicking a photo | Creates an image-only document, uploads all photos, **auto-lays them out as justified mosaic rows** (edge-to-edge rows fitted to equal height; widths proportional to aspect ratio) by count/aspect ratio; no layout picker; no body text required |
| Mixed article | Types text and drops photos wherever they belong | Same single document; auto-layout applies only to image groups, inline images stay in reading flow |

- **No block editor and no image-group nodes:** remove the multiple `Teks`/`Galeri foto` cards, move up/down/delete-block chrome, per-block layout selects, and separate “add block” controls. There is one document with paragraphs, headings, marks, and plain inline `image` nodes. Photo-only and mixed are derived from what is in the document, not chosen from a template; when a document has photos and no text (`kind = photos`), the public renderer auto-lays out those image nodes as the showcase.
- **No required form fields:** title is a borderless line at the top (autofocused, optional — fall back to the first heading/paragraph or `Catatan <tanggal>`); no visible slug/excerpt/cover/tag/category fields. Advanced overrides can exist behind a collapsed “Opsional” menu but must never block writing.
- **Auto metadata (derived, never typed):**
  - `title`: explicit title line if filled, otherwise first heading/first ~80 chars, otherwise date-based default
  - `slug`: auto-slug from title, unique suffix on collision
  - `excerpt`: first ~160 plain-text characters, or for photo-only `N foto · <formatted date>`; optional first-photo caption can win
  - `cover`: first image in the document (or first image group); no cover picker
  - `kind`: derived as `text` / `photos` / `mixed` / `empty` from the document
  - `published_at`: set only when the explicit Go Live action publishes the draft; `updated_at` on every Save. Public export reads only the last published snapshot, never the current draft.
  - **No tags, categories, frontmatter, SEO fields or reading lists to maintain** for the MVP. Organization comes from date/archive + automatic kind labels; search/RSS/sitemap can be generated from the same data later without author input.
- **Captions/alt are optional, not chores:** captions and alt text live behind a subtle click-on-photo popover; defaults are empty alt (decorative) and no caption. Nothing in the main flow asks for them.
- **Image upload ergonomics:** drag-and-drop, clipboard paste (screenshots/images), and file-picker multi-select all funnel into one uploader; optimistic local previews and background upload progress; failures stay inline and retryable; ordering follows drop/file order with drag reorder if needed. Uploads are deduplicated by content hash and normalized to WebP.

### Auto layout for photo showcases

No manual “grid / mosaic / stack” selector. Photo-only posts use a **justified-row mosaic** planner at Astro build time (like a photo gallery: rows packed edge-to-edge with 4px gutters, all photos in a row share the same height, widths proportional to aspect ratio; no client JS, no inline styles):

- **Row planning:** dynamic programming partitions the ordered photos into rows (1–6 photos per row) minimizing `(rowHeight / 200px - 1)^2` for a 1560px-wide desktop canvas. All-landscape photos fit in one row (5 photos → one 5-across row; 8 photos → balanced 4+4 rows; 16 → 4 rows). `PhotoStory.astro` exposes `data-layout="justified"`, `data-photo-count`, `data-row-count`.
- **Fitting without inline styles (strict CSP):** each photo gets an aspect bucket class `.photo-story__item--ar-{round(aspect*100)}` (generated `photo-ratios.css`, 381 rules, clamps 20–400) whose `flex-grow` is the aspect value; flex-basis 0 + 4px gap makes widths proportional to aspect so every image in a row naturally resolves to the same height with `height:auto`. Do **not** add a base `flex-grow: 1` on `.photo-story__item` — it has equal specificity and, being later, would override the aspect classes.
- **Desktop canvas:** `.article--photos .article__body` breaks out to `min(1560px, calc(100vw - 2rem))` centered (header stays in the reading column), with a `#111` container + 4px padding/gap for tight dark gutters like a photo mosaic; 5 landscape photos fill a wide row, mixed portrait/landscape get width ratios 2:2:1 etc. while sharing row height.
- **Mobile (`<= 900px`):** `.photo-story` switches to a 2-column grid (`.photo-story__row { display: contents }`, odd count's last photo spans both columns), preserving natural aspect ratios; no horizontal overflow at 390px.

The layout is a pure presentation decision; the stored document only holds ordered image references. If the author reorders/removes images, the layout updates automatically.

### Simplified data model

```text
posts
  id, title, slug (unique; generated on first Go Live, frozen thereafter),
  document_json (current draft, single TipTap doc),
  draft_revision INTEGER NOT NULL, published_revision INTEGER NULL,
  published_snapshot_json (last Go Live snapshot; NULL = never published),
  published_at, created_at, updated_at

media
  id, filename (<hash>.webp), thumb_filename, original_name,
  alt, caption, width, height, bytes, created_at

deploy_runs
  id, requested_at, started_at, finished_at, trigger ('go_live'|'manual'),
  status ('queued'|'building'|'deploying'|'live'|'failed'|'superseded'),
  release_dir, error, log_excerpt

site_state
  live_release_dir, previous_release_dir, last_deploy_id
```

- Replace `article_blocks` with one `document_json` on `posts`, containing only normal TipTap nodes: paragraphs, headings, lists, quotes, marks, links, and plain `image` nodes. No custom gallery/imageGroup node is needed — for `kind = photos` the exporter collects the image nodes in document order (`photos` array) and Astro's `PhotoStory` component auto-lays them out; for text/mixed posts the sanitized document HTML renders inline images where they were dropped.
- **Draft vs published snapshot are separate.** Save only updates `document_json` / `title` and increments `draft_revision`; public export reads only `published_snapshot_json` (copied from the draft when Go Live runs). Editing and saving a live article therefore never changes the public site until Go Live is pressed again; UI status derives `Draft` (`published_snapshot_json IS NULL`), `Live` (`published_revision = draft_revision`), or `Changes not live yet` (`draft_revision > published_revision`).
- `slug` is generated from the title on first Go Live and then frozen to avoid link rot; changing a live URL later would require an explicit redirect (post-MVP). `kind`, excerpt, cover, rendered HTML (`html`) and image list (`photos`) are derived and captured into the published snapshot at Go Live / export time. No tags/categories/frontmatter tables for the MVP. Public routes are English: `/`, `/articles/`, `/articles/<slug>/`.
- Keep the existing TipTap JSON allowlist validation + `generateHTML` + `sanitize-html`, Sharp media pipeline, SQLite, and static export boundary unchanged.

### Save (draft) vs Go Live (publish → auto build → auto deploy)

**Save is always a draft. Go Live is a separate explicit action.** Saving never changes the public site and never queues a build. No Ctrl+S publish shortcut and no autosave-to-live; normal Save (button, and Ctrl/Cmd+S if wired as a convenience) only writes the draft. If a background crash-recovery autosave is added later, it is also draft-only. When the author is ready to publish, they press the explicit Go Live button.

```text
Writer presses Save
  └─ PUT /api/posts/:id (or POST /api/posts for a new post)
       → draft saved (draft_revision++, updated_at=now)
       → no build, no public change, no deploy
       → status: Draft (never published) / Live / Changes not live yet

Writer presses Go Live (separate explicit primary action)
  └─ POST /api/posts/:id/go-live
       ├─ validate draft; copy published snapshot; published_revision=draft_revision;
       │  published_at=now (first Go Live also freezes slug)
       ├─ returns 202 immediately with { post, deploy }
       └─ enqueue deploy job (single-flight, one queued follow-up max)
            └─ build worker (same VPS / systemd service)
                 1. snapshot GET /api/public/export + media (reads published snapshots only)
                 2. Astro builds into project-local staging; copy to releases/<release-id>/
                 3. atomic symlink switch: current → new release; update site_state
                 4. mark deploy_runs live; keep previous release + last KEEP_RELEASES
```

- **Save = draft, always:** saving a new article leaves it visible only in the CMS (`Draft`, `published_snapshot_json` NULL). Saving edits to an already-live article keeps the previous published snapshot public (`Changes not live yet`) until Go Live is pressed again.
- **Go Live = only publish/deploy trigger:** the explicit Go Live action persists the current draft first, validates it (must have text or photos), writes the published snapshot, then auto-builds and deploys. The editor shows `Draft → Building site… → Live` plus last published time/error; a failed build never replaces the live release and keeps the published snapshot safe for **Retry deploy**.
- **Queue rules:** only one build runs at a time; multiple Go Live presses during a build coalesce into one queued follow-up build (latest published snapshot wins); the previous release is retained (no one-click UI rollback button yet — rollback is a manual symlink repoint on the VPS).
- **No manual terminal commands** for normal use: no `npm run build:public`, no deploy script, no Git operation by the author. The CMS/worker owns the whole pipeline after Go Live.
- **Build speed budget:** current Astro build is under ~1 s for the small site, so a same-host worker reaches **Live within a few seconds** of Go Live; `tsx`/Node start and Astro build dominate. The worker copies the staged build to the release dir to avoid Astro's cross-filesystem rename (`EXDEV`) failure when `/opt/blog-poc` and `/srv/blog` are different mounts.

### Deployment options for auto-deploy

**Chosen for v2 (2026-12-27): single VPS — CMS + build worker, Caddy serving atomic static releases. No Cloudflare/CI dependency.**

| Option | How it works | Pros | Cons | Verdict |
| :--- | :--- | :--- | :--- | :--- |
| **CMS + build worker on one small VPS; Caddy serves static releases (self-hosted)** | Go Live enqueues a local worker; Astro builds into project-local staging, copies to `/srv/blog/releases/<id>/`; atomically repoint `/srv/blog/current` symlink; Caddy (`root * /srv/blog/current`) serves it | Fastest Go Live→live (seconds), no Cloudflare/CI/GitHub/token dance, fully self-hosted VPS, previous releases retained for symlink rollback, fits Caddy/systemd | CMS and public static share a host (acceptable for a personal blog; add a CDN in front only if needed later) | **Chosen and implemented** in `blog-poc/` v0.2.0 (`deploy/Caddyfile.example`, `deploy/blog-cms.service`) |
| **CMS/worker on VPS → Cloudflare Pages Direct Upload** | Same worker runs Astro build after Go Live, then uploads `dist/` via Pages API/Wrangler with a scoped token | Global CDN, Pages deploy history/rollback, no static files on VPS | Extra deploy API/token + network latency; Pages upload bundle semantics; slightly more ops | Good if Cloudflare Pages hosting is required |
| **Go Live calls GitHub Actions/Pages deploy hook** | Go Live triggers webhook; CI checks out/fetches export; builds and deploys | No worker on CMS host; CI history/audit | 30–90 s latency, CI/GitHub dependency, CMS export must be reachable from CI, more moving parts to debug | Not recommended for zero-friction personal blog |
| **Git-based CMS (Keystatic/Decap) + host Git integration** | Editor commits files; host rebuilds | No CMS server/DB | Reintroduces Markdown-family files / Git workflow / frontmatter-ish config; not the chosen custom writer path | Rejected per 2026-12-27 direction |

### What this changes in the current POC (`blog-poc/`)

Keep:
- TipTap 3 + shared schema + strict JSON validation/sanitization.
- Express 5 + SQLite + session/CSRF auth (harden later).
- Sharp media normalization + content-addressed files.
- Astro 6 static public site + strict CSP + `GET /api/public/export` + `/media` boundary.
- API/e2e test approach and seeded two-main-article demo content.

**Implemented in POC v0.2.0 (2026-12-27, all English):**
1. **Editor:** replaced the ordered block list with one continuous TipTap editor, a borderless autofocused optional title line, and a compact toolbar. No image-group node: plain TipTap `image` nodes; photo-only layout is decided at render time from content kind + image count/aspect. Removed layout selects/add-block buttons.
2. **Upload:** drag-drop/paste/multi-select directly in the canvas (`Add photos` appends at the end; drop inserts at cursor coords; paste inserts at selection); uploads run in parallel with count/error status; Sharp → WebP; auto-layout rendering in Astro (`PhotoStory.astro`: justified mosaic rows via DP + aspect-ratio flex-grow classes in `photo-ratios.css`; mobile 2-col grid).
3. **Metadata/UI:** removed required slug/excerpt/cover/tags/frontmatter UI; metadata derived; two explicit actions — **Save** (draft only) and **Go Live** (publish + auto-deploy) — plus status pill (`New draft` / `Unsaved draft` / `Draft` / `Changes not live yet` / `Building site…` / `Live` / `Deploy failed`). No Ctrl+S publish binding.
4. **Save semantics:** `PUT /api/posts/:id` (or `POST /api/posts` for new) saves the draft only and never builds/deploys; `POST /api/posts/:id/go-live` copies the draft into `published_snapshot_json` and enqueues build+deploy; `/api/public/export` reads only published snapshots, so saved edits never leak before Go Live. Slug freezes after first Go Live.
5. **Auto-deploy:** `deploy.ts` in-process single-flight worker + SQLite `deploy_runs`/`site_state`; builds into project-local staging then copies to `<releases>/<release-id>/`, atomically switches `<current>` symlink (Caddy root), keeps previous release + last `KEEP_RELEASES`; `/api/deploy/status` + `/api/deploy/retry`; UI shows building/live/failed + Retry deploy. Gitignore staging dir; `.build-staging/`.
6. **Tests & deploy artifacts:** `tests/api.test.mjs` (8 tests) + `scripts/e2e.mjs` (75 checks) cover single-doc text/photo/mixed, justified-row geometry (5-photo row fills wide canvas at matching heights; mixed-aspect 3-photo row keeps height with 2:2:1 widths; mobile 2-column grid), auto metadata, photo upload/drop input, Save-writes-draft-no-build, live edits private until Go Live, Go Live-triggers-build+atomic release switch, failed build keeps previous live release semantics (retry path), and public CSP/mobile/images. `deploy/Caddyfile.example`, `deploy/blog-cms.service`, `deploy/blog-cms.env.example` added.

### Decisions resolved for POC v2 (2026-12-27)

1. **Deploy target:** **VPS with CMS + build worker and Caddy serving atomic static releases** (no Cloudflare/CI/GitHub dependency). Implemented in `blog-poc/deploy/`.
2. **Save / Go Live semantics:** Save always writes a draft only (no public change, no build/deploy). Go Live is a separate explicit action that snapshots the draft, publishes, and triggers auto build/deploy. No Ctrl+S publish shortcut; no autosave-to-live.
3. **Title behavior:** optional borderless title with fallback from first content/date (implemented). Captions/alt click popovers deferred; no required metadata fields.
4. **Post organization:** no tags/frontmatter for now; kind + date only (implemented).
5. **Access:** single owner account; no multi-author/RBAC in v2 (implemented as POC).

---

## 2. Architecture

```
┌───────────────────── PRIVATE / CMS SIDE ─────────────────────┐
│                                                              │
│  Admin browser (React + TipTap 3 WYSIWYG)                    │
│      │  /admin/  (served by CMS)                             │
│      ▼                                                       │
│  Express 5 API  ──  auth/session/CSRF, validation            │
│      │                                                       │
│      ├── SQLite (articles, article_blocks, media, users,     │
│      │           sessions)              better-sqlite3       │
│      └── /data/media  (content-addressed WebP + thumbnails)  │
│                     Sharp: validate → resize → WebP           │
└──────────────────────────┬───────────────────────────────────┘
                           │  GET /api/public/export (published only)
                           │  GET /media/<hash>.webp
                           ▼
┌───────────────────── BUILD (CI or local) ────────────────────┐
│  scripts/build-public.mjs                                    │
│   1. fetch published JSON + media                           │
│   2. write public-site/src/data/site.json + public/media/*  │
│   3. astro build → public-site/dist/                         │
└──────────────────────────┬───────────────────────────────────┘
                           │  static files only (HTML/CSS/WebP)
                           ▼
┌───────────────────── PUBLIC / STATIC SIDE ───────────────────┐
│  CDN / static host (Cloudflare Pages, Caddy, nginx, …)       │
│  /  /artikel/  /artikel/<slug>/  /media/*  /_astro/*         │
│  strict CSP: script-src 'none'; style-src 'self'; img-src 'self' │
└─────────────────────────────────────────────────────────────┘
```

### Key design decisions

| Decision | Choice | Why |
| :--- | :--- | :--- |
| Editor | TipTap 3 (headless, JSON) | True WYSIWYG, popular/open-source core, same schema can render HTML server-side, no Markdown in the authoring experience or storage |
| CMS backend | Express 5 + SQLite | Small POC, synchronous simple data model, single file DB easy to back up; can swap for Postgres later |
| Public generator | Astro 6 (`output: 'static'`) | Content-site-focused SSG, component model, plain JSON data import, no need for Markdown/MDX; static output is easy to host |
| Content model | POC v1: ordered blocks (`richtext`, `gallery`); **v2 (§1.1): single TipTap document with plain image nodes; photo-only auto-layout derived from kind + count/aspect** | Maps naturally to text-only, photo-only and mixed posts; kind is derived from content instead of hard-coded |
| Export | Published-only JSON + media copy | Clear boundary; public site has no runtime dependency on CMS; easy to preview, cache, and replace |
| Images | Sharp → WebP (≤1600 px) + 480 px thumbnail | Consistency, size reduction, strips metadata, safe filename allowlist |
| Styling | Plain CSS, no third-party fonts/scripts | Keeps strict CSP possible; POC deliberately does not focus on visual design |

---

## 3. Tool selection (currently available & popular)

### 3.1 WYSIWYG editor

| Option | Strengths | Watch-outs | Verdict |
| :--- | :--- | :--- | :--- |
| **TipTap 3** | Headless, React/Vue/Vanilla bindings, ProseMirror schema, JSON output, `@tiptap/html` server rendering, large ecosystem | Some advanced extensions are paid Pro; you own toolbar UX; upgrade API occasionally changes | **Selected** — best balance of control, popularity and server-side consistency |
| Lexical | Meta-backed, JSON model, extensible, framework-agnostic | More low-level wiring for toolbar/nodes; server rendering less turnkey; fewer blog-oriented examples | Strong alternative |
| Quill 2 | Simple, widely used, good basic toolbar | Custom blocks/galleries are more awkward; HTML/Delta less clean than schema JSON | Too limited for photo blocks |
| TinyMCE / CKEditor 5 | Mature, full-featured, familiar toolbar | Premium features/licensing, heavier bundle, cloud/service upsell, harder to fully self-host without care | Good if paying for a classic editor |
| Editor.js | Clean block-based writing, JSON output | Block-based (not a continuous rich-text surface); inline formatting requires plugins; closer to block editor than classic WYSIWYG | Not chosen for mixed inline formatting |
| Native `contenteditable` | No dependency | Schema sanitization, selection, paste, undo, collaboration all become our problem | Reject |

**TipTap specifics in the POC**

- Shared extension schema (`cms/shared/extensions.ts`) used by both browser editor and server HTML generation: `StarterKit` (headings limited to H2/H3, lists, blockquote, code block, bold/italic/strike/code, link, undo/redo), `Image` (no base64, block images, lazy/async attributes), `underline` disabled.
- Toolbar: Undo/redo, Paragraph/H2/H3, Bold, Italic, Strike, inline code, bullet/ordered list, blockquote, code block, horizontal rule, Link (prompt), **Sisipkan foto** (media picker).
- Content is **TipTap JSON**; no Markdown is written or shown.
- The server does **not** trust the editor: a strict validator checks allowed nodes/marks/attrs, heading levels, link protocols and media URLs/existence; then `generateHTML` and `sanitize-html` produce the exported HTML.

### 3.2 CMS platform alternatives (buy vs build)

| Option | Fit for a static blog | Trade-offs |
| :--- | :--- | :--- |
| **Custom thin CMS (selected for POC)** | Exact content model (blocks, photo-only), smallest moving parts, full control of export | We own auth hardening, revisions, media lifecycle, upgrades, admin UX; sensible for POC/single-author, needs hardening for a team |
| **Payload CMS 3** (Next.js) | Excellent "buy" option: built-in admin, Lexical WYSIWYG, uploads/media, auth/RBAC, drafts/versions, REST/GraphQL, SQLite/Postgres | Larger Next.js footprint; custom rich blocks/export still need work; heavier deployment; best if production timeline is short |
| **Strapi 5** | Mature admin, media library, WYSIWYG (CKEditor), REST/GraphQL, roles | Heavy Node stack; custom gallery/block modelling and static preview need effort; upgrades/plugins maintenance |
| **Directus** | No-code data platform, WYSIWYG field, file library, fine-grained permissions | Heaviest stack for this problem (Node + DB, optional Redis); more generic data tool than focused blog editor |
| **Keystatic / Decap CMS / TinaCMS** (Git-based) | Simple static blogs, WYSIWYG writes to Git, no DB, good Astro/GitHub fit | Authoring/content in Git (Markdown/MDX/YAML underneath), auth usually tied to GitHub or cloud service; complex structured photo blocks and non-Git authors are less flexible |
| **WordPress headless** | Familiar block editor, huge ecosystem | PHP/MySQL/plugin maintenance/security; overkill for a static two-article blog |
| **Ghost** | Great built-in editor and publishing UX | Not static-first; running Node/MySQL and membership features; custom photo-only content model less direct |

**Recommendation:** keep the custom POC for validating the workflow and as a reference implementation. Before a multi-author production launch, benchmark **Payload CMS 3** against hardening this stack; both can feed the same static build through the export boundary.

### 3.3 Static site generator

| Option | Why / why not |
| :--- | :--- |
| **Astro 6** (selected) | Built for content sites, static output by default, component-based, supports plain JSON imports without requiring Markdown; easy strict CSP because no client JS is needed |
| Next.js `output: 'export'` | Very popular, but heavier, React Server Component/build model, API routes/separation add complexity for a small static blog |
| Eleventy (11ty) | Lightweight and template-agnostic; good alternative, less component ergonomics than Astro |
| Hugo | Extremely fast single binary; Go templates and less natural collaboration if team is JS/React-oriented |

**Version note:** Astro 7.5.x requires Node ≥ 22.23.4; this workstation has Node 22.22.2, so the POC pins Astro 6.4.x (requires Node ≥ 22.12). Upgrade to Astro 7 after updating Node.

Other libraries used: Express 5.3, `better-sqlite3` 13.2, `sharp` 0.35, `sanitize-html` 2.19, React 19.3, Vite 8.4, `playwright-core` 1.66 (system Chrome), TypeScript 7.1.

---

## 4. Content model

### 4.1 Articles and blocks

```text
articles
  id, title, slug (unique), excerpt, cover_media_id, status ('draft'|'published'),
  published_at, created_at, updated_at

article_blocks (ordered by position, unique per article)
  id, article_id, position, type ('richtext' | 'gallery')
  text_json      -- TipTap JSON document, when type = richtext
  gallery_json   -- { layout: 'grid'|'mosaic'|'stack',
                 --   images: [{ mediaId, alt, caption }] }, when type = gallery

media
  id, filename (<16-hex>.webp), thumb_filename (<16-hex>-thumb.webp),
  original_name, alt, caption, mime, width, height, bytes, created_at
```

### 4.2 How the three article formats are represented

| Format | Blocks | Derived kind | Seed example |
| :--- | :--- | :--- | :--- |
| Text article | `richtext` block(s) with no images | `text` → **Teks** | Draft: *Catatan Transit di Bandara* (text only) |
| Photo-only showcase | `gallery` block(s) with photos; no text blocks (or no text content) | `photos` → **Foto** | *Pasar Tradisional dalam Bingkai* (one mosaic gallery, 5 photos) |
| Combined / mixed | text block(s) and photos — either inline images inside `richtext`, gallery blocks, or both | `mixed` → **Teks + Foto** | *Menjelajah Pagi di Danau Toba* (2 text blocks + inline photo + 3-photo gallery) |

**Derived kind logic** (`analyzeRichText` + `deriveKind` in `cms/server/src/articles.ts`):

- text node with non-whitespace text → `hasText`
- inline `image` node or non-empty gallery → `hasPhotos`
- both → `mixed`; photos only → `photos`; text only → `text`; neither → `empty`
- publishing an `empty` article is rejected (422).

This keeps the authoring model flexible: an author never has to pick a rigid template first; they just write text and/or add photos, and the public site adapts the layout class (`article--text|photos|mixed`). The POC home page shows the two published main articles; the draft is excluded from the export.

### 4.3 Validation and sanitization

- **Rich text validator:** TipTap doc must start with `doc`; only allowlisted nodes/marks (`paragraph`, `heading` level 2/3, `bulletList`, `orderedList`, `listItem`, `blockquote`, `codeBlock`, `hardBreak`, `horizontalRule`, `image`, `text`; marks `bold`, `italic`, `strike`, `code`, `link`) are accepted; limits: 512 KB JSON, 2,000 nodes, depth 20, 20k chars per text node.
- **Links:** only `http(s)://`, `mailto:`, root-relative `/…` and `#…`; protocol-relative `//…`, whitespace/control chars and `javascript:` are rejected. Output links get `rel="noopener noreferrer nofollow"`.
- **Images inside text:** only `/media/<16hex>.webp` URLs that exist in the `media` table; external/tracking URLs and base64 are rejected.
- **HTML rendering:** TipTap `generateHTML` (shared schema) → `sanitize-html` allowlist of tags/attrs (`p`, `h2`, `h3`, `strong`, `em`, `s`, `code`, `pre`, lists, `blockquote`, `hr`, `br`, `a[href,rel]`, `img[src,alt,loading,decoding]`), no `<script>`, no inline styles, no external image sources. Literal text like `<script>alert(1)</script>` is escaped as text.
- **Gallery:** layout allowlist (`grid|mosaic|stack`), max 24 images per gallery, every `mediaId` must exist, alt ≤300 chars, caption ≤500 chars.
- **Article metadata:** title 1–160 chars, slug unique `[a-z0-9-]` 2–80 chars (auto-generated from title when blank), excerpt ≤280 chars, cover must exist in media.

### 4.4 Media pipeline

- Upload accepts raw JPEG/PNG/WebP up to 12 MB (typed body, optional `name`, `alt`, `caption` query params); rejected formats/bytes return 415.
- Sharp decodes (`failOn: 'error'`, 40 MP pixel limit), applies EXIF rotation, resizes to fit 1600×1600 without enlargement, encodes WebP (q82); thumbnail 480 px WebP (q78).
- Files are content-addressed by SHA-256 prefix; duplicates reuse existing media row; original filename is sanitized for display only; no user-controlled path reaches disk.
- Metadata (`alt`, `caption`) is editable via PATCH. POC has no media delete/orphan cleanup UI yet (production roadmap item).
- Seeded demo photos are procedural SVG scenes rendered to PNG/WebP at seed time via Sharp, so no binary fixtures are committed.

---

## 5. CMS side (author experience)

Routes in `blog-poc/cms/`:

- `/admin/login` — email/password login; demo credentials `admin@contoh.id` / `admin12345` are seed-only.
- `/admin/` — article list with cover thumbnails, derived kind badges, draft/published badges, block/photo counts, update time, create/delete.
- `/admin/articles/:id` — editor:
  - title, slug (optional; auto from title), excerpt, cover picker;
  - ordered **block list** with move up/down/remove;
  - **Teks (WYSIWYG)** blocks: TipTap toolbar + content area; insert photo from library at cursor; link prompt;
  - **Galeri foto** blocks: layout select, add photos (multi-select from library or upload), per-photo alt/caption, reorder/remove;
  - Save, Publish (draft → published), Unpublish (published → draft); clear Indonesian validation errors and success notices.
- `/admin/media` — library grid with upload, dimensions/size, alt/caption editing.
- **Media picker modal** — reusable single (insert inline/cover) and multi (gallery) selection, with upload-from-picker.

### Auth & security in the POC

- Passwords hashed with Node `scrypt` (random salt, timing-safe compare); seeded admin only.
- Server-side sessions in SQLite: random 32-byte token; only SHA-256 hash stored; `HttpOnly`, `SameSite=Lax` cookie, `Secure` via `COOKIE_SECURE=1`, 7-day expiry.
- CSRF token per session returned by login/`/api/auth/me`, required in `X-CSRF-Token` on all mutating API calls; API is same-origin only.
- Login rate limit: 5 failed attempts per IP+email per 10 minutes (in-memory).
- Security headers on CMS/admin: `X-Content-Type-Options: nosniff`, `X-Frame-Options: DENY`, `Referrer-Policy`, CSP on `/admin` (`script-src 'self'`, `style-src 'self' 'unsafe-inline'` for the admin UI).
- Production gaps and hardening steps are listed in §8.

---

## 6. Public side (static build)

### 6.1 Export + build flow

1. `GET /api/public/export` (no auth, `no-store`) returns:
   ```json
   {
     "site": { "title": "...", "description": "...", "baseUrl": "https://...", "generatedAt": "..." },
     "articles": [
       {
         "slug": "menjelajah-pagi-di-danau-toba",
         "title": "...", "excerpt": "...", "kind": "mixed", "kindLabel": "Teks + Foto",
         "publishedAt": "...", "updatedAt": "...",
         "cover": { "url": "/media/....webp", "width": 1600, "height": 1000, "alt": "..." },
         "blocks": [
           { "type": "html", "html": "<p>...</p>..." },
           { "type": "gallery", "layout": "mosaic", "images": [{ "url": "/media/....webp", "alt": "...", "caption": "...", "width": 1600, "height": 1000 }] }
         ]
       }
     ]
   }
   ```
   Only `status = 'published'` rows are included, ordered by `published_at` descending. Drafts are never exported.
2. `scripts/build-public.mjs` fetches export JSON and downloads every referenced `/media/<hash>.webp` (strict URL regex allowlist) to `public-site/public/media/`, then writes `public-site/src/data/site.json`.
3. Astro builds static HTML:
   - `/` home — main article cards (seeded: 2 published).
   - `/artikel/` — archive.
   - `/artikel/<slug>/` — article page; renders `html` blocks via `set:html` (server-sanitized), gallery blocks as `<figure>` grids with captions; article class/attribute reflects `kind`.
   - `/404.html`, `/robots.txt`, `/favicon.svg`, `_headers`.
4. Output `public-site/dist/` contains only static files (HTML, one external CSS bundle, WebP images, `_headers`, `robots.txt`, favicon). No SQLite, Node, API calls, or client JS required at runtime.

### 6.2 Strict CSP and static hosting

`public-site/public/_headers` (Cloudflare Pages/Netlify-style) and the preview static server apply:

```
Content-Security-Policy: default-src 'self'; img-src 'self'; style-src 'self'; script-src 'none'; base-uri 'self'; form-action 'self'; frame-ancestors 'none'
```

- Astro config sets `build.inlineStylesheets: 'never'` so CSS is an external `/_astro/*.css` file; generated HTML has no `<script>` or `<style>` tags and no inline `style=` attributes.
- `/_astro/*` and `/media/*` can be cached immutably; HTML revalidates.
- Deployment is just uploading `public-site/dist/` (e.g. `wrangler pages deploy`, `rclone sync` to R2, or pointing Caddy/nginx at the folder). Rebuild/redeploy after publishing.

### 6.3 Rebuild triggers (production plan)

- **Phase 1 manual/CI:** run `npm run build:public` with `CMS_URL` + `PUBLIC_SITE_URL` in CI or on the CMS host; publish `dist/` atomically.
- **Phase 2 webhook:** on publish/unpublish/update, CMS calls a CI/CD build hook (or queues a job) so the static site rebuilds automatically. Debounce edits to avoid a build per save; keep a manual "Rebuild" button and build status/log.
- Never build half-published content: export is a single transactional snapshot per request (SQLite read); use a build ID/artifact for rollback.
- Draft preview before publishing: future signed preview builds or rendering preview pages in CMS using the same TipTap HTML renderer.

---

## 7. POC scope, setup and what was verified

### 7.1 Run it

```bash
cd blog-poc
npm install
npm run seed          # demo DB + 9 procedural photos + 3 English posts (2 live, 1 draft)
npm run build:admin
npm run start:cms     # http://127.0.0.1:8787/admin/ (admin@contoh.id / admin12345)
# Wait for "[deploy] live …" in the CMS log (bootstrap release, ~1–2s), then in another terminal:
cd blog-poc && npm run serve:public   # serves data/current at http://127.0.0.1:4321/
```

No manual `build:public` step is needed: pressing **Go Live** in the writer runs the build worker and atomically switches `data/current` to the new release automatically. Full instructions, routes, env vars and VPS/Caddy/systemd deployment (`deploy/`): `blog-poc/README.md`.

### 7.2 Implemented POC checklist

| Requirement | POC evidence |
| :--- | :--- |
| WYSIWYG, no Markdown | TipTap toolbar + JSON storage; no Markdown files/parser anywhere; editor flow exercised in browser E2E |
| Text article | Draft text-only article; text kind derived; WYSIWYG new article can be published as text-only |
| Photo-only article | *Pasar Tradisional dalam Bingkai*: one gallery block, zero text blocks, kind `photos`; public page renders gallery without `.prose` |
| Combined article | *Menjelajah Pagi di Danau Toba*: 2 TipTap blocks (incl. inline image) + 3-photo gallery, kind `mixed`; new article can combine text block + gallery |
| Two main articles | Seed publishes exactly two articles; home renders both as main cards |
| CMS side | Login, article list, editor, block add/remove/reorder, TipTap editing/formatting/photo insertion, gallery editor, upload, publish/unpublish, media page |
| Public static side | Astro `dist/` pages, external CSS only, WebP media, canonical/OG tags, strict CSP, 404, robots, `_headers`; no server runtime |
| WYSIWYG safety | Schema allowlist + `generateHTML` + `sanitize-html`; XSS/javascript-link/external-image tests pass |
| Draft isolation | Draft absent from export JSON and static output; direct URL returns 404 |
| Media | JPEG/PNG/WebP validation, Sharp normalization to WebP + thumbnail, alt/caption edit, content-addressed filenames |

### 7.3 Verification results (2026-12-26)

Commands run from `blog-poc/`:

| Check | Command | Result |
| :--- | :--- | :--- |
| TypeScript | `npm run typecheck` | **PASS** (server + admin, 0 errors) |
| API integration | `npm run test:api` | **PASS — 7/7 tests** (auth/CSRF guards, seed kinds, unsafe payload 422s, publish/export filtering, XSS escaping, gallery block, media upload/WebP, 404, login rate limit) |
| Browser E2E | `npm run test:e2e` | **PASS — 73 checks** (login, WYSIWYG edits, bold, inline photo, gallery upload, new mixed article, publish, logout, Astro rebuild from CMS, public desktop/mobile, strict CSP, image loads, no overflow, 404 for draft) |
| Static build | `CMS_URL=… npm run build:public` | **PASS** — Astro 6 built pages `/`, `/artikel/`, both seeded articles (+ new article in E2E) into `public-site/dist/` |

**POC v1 historical verification (2026-12-26):** E2E ended with `BLOG_POC_E2E STATUS: PASS (73 checks)` for the earlier block-based POC (`9c4b53a`).

**POC v2 writer-first verification (2026-12-27, current):** final `cd blog-poc && npm test` **PASS** — typecheck 0 errors, API 8/8 tests, browser E2E `BLOG_POC_E2E STATUS: PASS (75 checks)` covering Save = draft only (no deploy), Go Live auto build + atomic release switch, live-edit privacy until Go Live, justified-row photo-only auto-layout (5-photo wide row, mixed-aspect 3-photo ratio, mobile 2-col grid), English writer/public copy, CSP/no-script public pages, mobile 390px overflow, and draft 404. Screenshots preserved under [`docs/screenshots/blog-poc/`](screenshots/blog-poc/) (`writer-blank.png`, `writer-photo-showcase.png`, `writer-changes-not-live.png`, `posts-list.png`, `public-home.png`, `public-mixed-seed.png`, `public-photo-seed.png`, `public-photo-new.png`); the full set including mobile is regenerated under `blog-poc/artifacts/screenshots/` on each E2E run.

---

## 8. Production hardening checklist (what the POC does not do yet)

The POC proves the workflow; it is **not production-ready** as-is. Before exposing it to real users/content:

### Auth & access
- Replace single seeded admin + scrypt with Argon2id (or bcrypt), password policy, forced first-login change; add OIDC/Passkey/2FA options.
- Add multi-user accounts + RBAC (admin/editor/author), audit log of logins and content changes; revoke sessions on password change; rotate CSRF/session tokens.
- Persistent/distributed login rate limiting and account lockout; HTTPS-only cookies (`COOKIE_SECURE=1`), HSTS at the proxy; keep admin behind VPN/Cloudflare Access if possible.
- Move secrets (`ADMIN_PASSWORD`, session signing, etc.) to a secret manager / environment file with 600 permissions; never ship default demo credentials.

### Content workflow
- Revisions/history + autosave + conflict handling; scheduled publishing; preview links for drafts; duplicate article; trash/restore.
- Media deletion with reference checks/orphan cleanup; image `srcset`/responsive sizes, crop/focal point, width/height for all images, format fallback if needed; alt-text reminders; upload quotas.
- Embeds (YouTube/Instagram/maps) as a first-class block with safe iframe policy; tags/categories, series, search, related posts, pagination, RSS/Atom, sitemap.xml, JSON-LD, per-article SEO fields.
- Author-facing copy/validation localization if the audience is not Indonesian.

### Static pipeline & ops
- CI/CD (e.g. GitHub Actions/Cloudflare Pages build hook) triggered on publish/unpublish/update; build status + failure notifications; artifact retention/rollback; preview deploys per branch.
- Set final `PUBLIC_SITE_URL` before build so canonical/OG/sitemap URLs are correct; rewrite/serve clean URLs (`/artikel/<slug>/`); configure 404 and cache headers at the host.
- Backups: SQLite online backup/Litestream or `VACUUM INTO`, media sync to object storage (B2/R2/S3), restore drills; monitoring/uptime/error tracking; log retention.
- Horizontal concerns if moving beyond single VPS: shared session/auth store, Postgres, object storage for media, build workers; or migrate CMS to Payload/Strapi/Directus while keeping the export/static boundary.

### Security review items for current code
- Admin CSP currently allows `style-src 'unsafe-inline'` (for admin UI convenience); review whether CSSOM-only approach can tighten it, and remove `window.prompt` for links in favor of a proper link popover.
- `GET /api/public/export` is intentionally public and includes full published content; keep it rate-limited/cached or serve export via a build token if unpublished metadata ever appears there.
- Ensure reverse proxy forwards only expected hosts/headers; set body size limits at proxy too; serve media with immutable cache + `nosniff`; never expose `/data` or SQLite file via web server.

---

## 9. Phased delivery plan

| Phase | Scope | Effort (rough) | Exit criteria |
| :--- | :--- | :--- | :--- |
| **Phase 0 — POC (done)** | Custom CMS + TipTap WYSIWYG + media library + SQLite + Astro static export; 2 published main articles (mixed + photo-only) + 1 draft; API/E2E tests | Done | E2E + API + static build pass; author can create/edit/publish all three formats and rebuild public site |
| **Phase 0.5 — Writer-first POC v2 (done 2026-12-27, §1.1)** | Collapsed blocks into one TipTap document with plain image nodes + kind-driven PhotoStory auto-layout; removed metadata/frontmatter/tags UI; optional borderless title; drag-drop/paste/multi-image upload; Save always writes draft (no build); explicit Go Live → queued build → atomic VPS release deploy + status/retry; English-only CMS/public copy; deploy examples; updated API/E2E (8 + 75 checks) | Done | Author writes/drops images, Save keeps draft private, explicit Go Live makes it live automatically with auto metadata/layout; previous release retained; tests pass |
| **Phase 1 — Single-author production (1–3 days)** | Harden auth (Argon2id/passkey/OIDC/2FA if needed), backups/restore, media delete/cleanup, responsive images/srcset, sitemap/RSS/SEO auto-generated, monitoring, real deployment + domain + TLS, deploy worker service hardening/rollback drill | 1–3 days | Backup/restore + rollback tested; save-to-live reliable; no default credentials; security checklist signed off |
| **Phase 2 — Editorial growth (3–5 days)** | Tags/categories, search, related posts, scheduled publishing, multi-author roles, preview links, embeds, analytics, newsletter/contact links, pagination | 3–5 days | Team can run the blog without developer involvement; publish-to-live under a few minutes |
| **Phase 3 — Scale or buy decision** | Evaluate Payload CMS 3 / Strapi / Directus against hardened custom stack; if migrating, reuse export schema/static site; add build cache/incremental builds, object-storage media, CDN cache purge on deploy | 2–5 days (spike + decision) | Documented decision; migration path preserves URLs/content; operational cost understood |

### Open decisions for the next phase

1. **Writer-first custom CMS is chosen (2026-12-27):** keep and harden the custom TipTap writer rather than adopting Payload/Keystatic/Directus, because their block/taxonomy/Markdown file models conflict with the zero-friction goal. Revisit only if multi-author workflows become required.
2. **Deploy target (resolved 2026-12-27):** VPS with CMS + build worker + Caddy serving atomic releases (`current` symlink) — implemented in `blog-poc/deploy/`; no Cloudflare/CI dependency. Cloudflare Pages remains an optional future target, not part of v2.
3. **Save semantics (resolved 2026-12-27):** Save always writes a draft only — never publishes or builds/deploys. Go Live is a separate explicit action that snapshots the draft, publishes, and triggers auto build+deploy. Edited live posts keep their previous published snapshot public until Go Live is pressed again. Implemented and tested in v0.2.0.
4. **Title/captions:** recommended optional borderless title with fallback from first line/date, captions/alt only on click; no required metadata fields. Alternative force a title field.
5. **Audience:** single author initially (no RBAC/multi-author in v2); revisit if an editorial team appears.
6. **Content extras deferred:** no tags/search/RSS/newsletter/analytics UI in v2; auto-generate sitemap/RSS/social metadata and keep organization by date + derived kind only.

---

## 10. Why this proves the concept

The POC demonstrates the complete loop end-to-end with real tools, not mockups:

1. An author logs into the CMS and edits an existing article in a **TipTap WYSIWYG** surface (no Markdown).
2. The author inserts a photo from the library into rich text, adds a new text block with bold formatting, and edits a photo-only article's gallery (including uploading a new photo).
3. The CMS stores structured TipTap JSON + ordered gallery blocks in SQLite; validation rejects unsafe HTML/links/images.
4. Publishing exposes the article through a published-only export; drafts stay private.
5. One build command fetches the export + WebP media and runs Astro to emit a self-contained static site with strict CSP.
6. The public site shows the two main articles (mixed and photo-only) plus newly published content, on desktop and mobile, with no backend at runtime.

That validates the architecture and content model. The remaining work is production hardening and editorial features, not proving feasibility.
