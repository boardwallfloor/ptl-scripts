# PRD: `invcli` — CLI-Only Invoice Generation & Management

**Status:** Draft v1.0  
**Stack:** Go, SQLite (single local file), external/pluggable PDF renderer (e.g., Typst or HTML/Gotenberg)  
**Target Users:** Solo developers, freelancers, and small studios who prefer terminal workflows, Git-friendly specs, and zero-bloat local storage.

---

## 1. Problem & Goal
Self-hosted invoicing tools (such as Invoice Ninja) are often too heavy for workflows that only need invoice creation, lifecycle tracking, PDF generation, and accountant exports.

**Goal:** Build a fast, deterministic, CLI-only invoicing tool backed by a single SQLite database with exact money math, immutable issued records, and scriptable I/O.

**Non-Goals (v1):**
* Web UI, client portals, multi-tenant auth, or online checkout/gateway webhooks
* Double-entry accounting (chart of accounts, journals), inventory, or purchase orders
* Drag-and-drop template editors

---

## 2. User Personas & Core Jobs
* **Solo Contractor:** Draft an invoice from a YAML/TOML spec or CLI flags, render a PDF, mark it paid or partially paid, and export CSV at tax time.
* **Automation / Script User:** Query unpaid balances with `--json` and clone last month's invoice in scripts or CI.

---

## 3. Functional Requirements

### 3.1 Configuration & Seller Profile
* Read `~/.config/invcli/config.toml` (override via `--config`).
* Store seller identity, tax ID, default currency, payment terms, numbering pattern (e.g., `INV-{YYYY}-{0000}`), and PDF renderer command.

### 3.2 Client Management
* Commands: `client add`, `client list`, `client show`, `client edit`.
* Fields: `id`, `code`, `name`, `email`, `tax_id`, `billing_address`, `default_currency`, `notes`.

### 3.3 Invoice Lifecycle & Immutability
* States: `draft` -> `sent` -> `partially_paid` / `paid` (plus `void`, and `overdue` derived from `due_date` when unpaid).
* **Drafts** are editable.
* **Issuing (`send`)** assigns a sequential, gap-aware number, locks issue/due dates, and **snapshots** seller + client details and totals onto the invoice so later edits never alter history.
* **Voiding (`void`)** requires a reason and preserves the record (no silent deletes of issued invoices).
* **Cloning (`clone`)** creates a new `draft` from an existing invoice with fresh dates and optional item overrides.

### 3.4 Line Items & Money Math
* Store monetary amounts as **integer minor units** (e.g., cents, sen, or rupiah) plus `currency` (ISO-4217) and `minor_unit_scale` (e.g., `2` or `0`).
* Support per-line `quantity` (decimal), `unit_price_minor`, optional `discount_minor` or basis points, and `tax_rate_bps` with explicit rounding mode (default: half-up).

### 3.5 Payments (Append-Only)
* Commands: `pay add <invoice> --amount ...`, `pay list <invoice>`, `pay void <payment_id>`.
* Compute `balance_due_minor = total_minor - sum(active_payments)`. Automatically transition `sent` -> `partially_paid` / `paid`.

### 3.6 PDF Generation & Exports
* `pdf <invoice> [-o out.pdf]`: Render invoice data + snapshot to PDF via configured renderer; record artifact hash/path.
* `export csv` / `export json`: Filter by date range, status, or client for bookkeeping handoff.
* `report summary`: Open receivables, overdue count, and collected totals by currency/period.

---

## 4. CLI Command Surface
```text
invcli init
invcli client (add|list|show|edit)
invcli new [--from file.yaml] [--client CODE] [--issue ...] [--due ...]
invcli edit <INV-ID> [--from file.yaml]
invcli send <INV-ID>
invcli list [--status ...] [--client ...] [--overdue] [--json]
invcli show <INV-ID> [--json]
invcli clone <INV-ID>
invcli void <INV-ID> --reason "..."
invcli pay (add|list|void) ...
invcli pdf <INV-ID> [-o path]
invcli export (csv|json) --from YYYY-MM-DD --to YYYY-MM-DD [-o path]
invcli report summary [--json]
```
* Conventions: Exit codes (`0` OK, `2` usage/validation, `3` state conflict, `4` DB/IO error); `--json` on read/summary commands; `--dry-run` on `send`, `pay add`, and `void`.

---

## 5. Data Model (SQLite)
* `clients`: master client records.
* `invoices`: `id`, `number` (unique when issued), `status`, `currency`, `minor_scale`, `issue_date`, `due_date`, `seller_snapshot_json`, `client_snapshot_json`, `subtotal_minor`, `tax_minor`, `discount_minor`, `total_minor`, `void_reason`, timestamps.
* `invoice_items`: `id`, `invoice_id`, `position`, `description`, `quantity_milli`, `unit_price_minor`, `tax_bps`, `line_total_minor`.
* `payments`: `id`, `invoice_id`, `paid_at`, `amount_minor`, `method`, `reference`, `voided_at`.
* `sequences`: atomic counter per prefix/year inside a SQLite transaction.

---

## 6. Non-Functional Requirements
* **Reliability:** WAL mode, `PRAGMA foreign_keys = ON`, `busy_timeout`, atomic transactions for `send` and `pay add`.
* **Portability:** Single static Go binary; DB backup is copying `invcli.db` (plus optional PDF folder).
* **Performance:** Under 50 ms for `list`/`show` up to 10k invoices.
* **Security:** Restrictive file permissions (`0600`) on config/DB if bank details are stored; parameterized SQL only.

---

## 7. Milestones & Acceptance Criteria
1. **M1 — Core DB & CLI:** Schema migrations, `client`, `new`, `edit`, `send`, `list`, `show`, `clone`, `void` with unit tests for rounding and state transitions.
2. **M2 — Payments & Reporting:** Append-only `pay` commands, overdue calculation, `report summary`, `--json` outputs.
3. **M3 — PDF & Exports:** Pluggable PDF renderer integration, `export csv`/`json`, backup/restore verification test.