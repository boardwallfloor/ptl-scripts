# PRD: Self-Hosted Observability & Alerting (Personal 4 GB VPS)

**Version:** 1.1  
**Date:** December 23, 2026  
**Owner:** Personal Infrastructure  
**Status:** Draft for Implementation  

---

## 1. Overview & Goals

This document defines a clean, self-hosted observability and alerting stack for a **personal 4 GB RAM VPS** (e.g., 2 vCPU / 4 GB RAM / 60 GB SSD running personal apps, experiments, reverse proxy, and background jobs).

### Primary Goals
1. **Complete visibility on one box** — CPU, RAM, disk, network, Docker/service health, HTTP uptime, SSL expiry, and backup/cron jobs.
2. **Self-hosted push alerts** via **ntfy** (free, single Go binary, Android + iOS, dead-simple `curl`/HTTP API).
3. **Low overhead & low maintenance** — keep the observability stack under ~250–350 MB RAM total so most of the 4 GB remains free for actual apps.
4. **No blind spot if the VPS dies** — add one free external dead-man's switch watching the VPS from outside.

### Non-Goals
- No heavy enterprise stacks (ELK/OpenSearch, Kubernetes, or full Prometheus HA).
- No paid alerting SaaS required for day-to-day notifications.
- No PII, API keys, or secrets inside notification payloads.

---

## 2. Target Architecture

```text
[External Check (1x Free Tier)]
   └── pings https://<vps-domain>/health ──► Email or random ntfy.sh topic (no sensitive data)

[Personal VPS — 2 vCPU / 4 GB RAM / 60 GB SSD]
 ├── Caddy (TLS reverse proxy, automatic HTTPS)
 ├── ntfy (self-hosted push alerts, auth locked down)
 ├── Beszel Hub + Agent (host & container metrics + threshold alerts)
 ├── Uptime Kuma (HTTP, SSL expiry, Push monitors for backups/crons)
 ├── Dozzle [optional] (lightweight live container log viewer)
 ├── Tailscale [optional] (private admin access without exposing UIs)
 └── Your Personal Apps & Cron Jobs ──► POST /alerts to ntfy or Push URL to Uptime Kuma
```

### Component Stack & Resource Budget (out of 4 GB RAM)

| Component | Est. RAM | Role |
| :--- | :--- | :--- |
| **ntfy** | 15–30 MB | Self-hosted notification server (Android/iOS/Desktop) |
| **Beszel Hub + Agent** | 40–75 MB | Host & Docker container metrics + alert rules |
| **Uptime Kuma** | 80–150 MB | HTTP checks, SSL expiry, cron/backup Push heartbeats |
| **Dozzle** *(optional)* | 15–25 MB | Zero-storage live Docker log viewer in browser |
| **Tailscale** *(optional)* | 25–40 MB | Private access to dashboards instead of exposing them publicly |
| **Total Overhead** | **~175–320 MB** | Leaves **> 3.5 GB RAM** free for your actual workloads |

*Optional Phase 3 (only if needed later):* **VictoriaMetrics + Grafana** (for custom app metrics like HTTP latency, goroutines, or queue depth) and **VictoriaLogs** (for searchable log retention).

---

## 3. Functional Requirements

### 3.1 Self-Hosted Notifications (`ntfy`)
- Run `ntfy` behind Caddy with automatic HTTPS (`ntfy.<yourdomain>`).
- Lock down access in `server.yml`:
  - `auth-default-access: "deny-all"`
  - `enable-login: true`
  - Dedicated bearer token(s) for automated senders (Beszel, Uptime Kuma, cron, systemd, personal apps).
- Topic naming by severity:
  - `vps-critical` (Priority 5 / urgent — service down, disk > 90%, backup missed)
  - `vps-warning` (Priority 3 / default — RAM > 85%, disk > 80%, SSL < 14 days)
  - `vps-info` (Priority 2 / low — deploy finished, routine confirmations)
- **iOS background push note:** Set `upstream-base-url: "https://ntfy.sh"` in `server.yml` so iOS wakes reliably (only a generic wakeup ping goes upstream; actual alert content stays on your VPS). Android connects directly via WebSocket.

### 3.2 Host & Container Metrics (`Beszel`)
- Run both **Beszel Hub** and **Beszel Agent** on the personal VPS (socket-mounted to read Docker container stats if using Docker).
- Connect Beszel notifications directly to `ntfy`:
  - `ntfy://<token>@ntfy.<yourdomain>/vps-critical`
- Default alert rules:

| Metric | Warning | Critical | Duration |
| :--- | :--- | :--- | :--- |
| **Disk usage** (60 GB SSD) | > 80% | > 90% | 5 min |
| **Memory usage** (4 GB RAM) | > 85% | > 95% | 5 min |
| **CPU usage** (2 vCPU) | > 85% | > 95% | 10 min |
| **Container / system offline** | — | Immediate | 2 min |

### 3.3 Service Uptime, SSL & Backup Heartbeats (`Uptime Kuma`)
- **HTTP checks** every 60 seconds against each app's public URL or `/healthz` endpoint (require `2` consecutive failures before alerting to suppress brief restarts).
- **SSL certificate expiry alerts** at **14 days** (warning) and **7 days** (critical).
- **Push (dead-man's switch) monitors** for silent cron/backup failures:
  - Any scheduled backup (e.g., DB dump/Litestream check to Backblaze B2) pings its Uptime Kuma Push URL when it exits `0`.
  - Missing ping past interval + grace window (e.g., 26 hours for a daily job) fires `vps-critical` to `ntfy`.

### 3.4 Crash, Disk & Log Hygiene
- Cap `journald` disk usage so logs can't silently fill the SSD:
  - `SystemMaxUse=200M` in `/etc/systemd/journald.conf.d/size.conf`.
- Cap Docker container logs (in `/etc/docker/daemon.json`):
  - `"max-size": "10m"`, `"max-file": "3"`.
- For non-Docker `systemd` services, add `OnFailure=notify-failure@%n.service` to POST crash details (unit name, exit code, timestamp) to `ntfy` topic `vps-critical`.
- Optionally add **Dozzle** to inspect live container logs quickly without storing a second copy on disk.

### 3.5 External Dead-Man's Switch (VPS Self-Check)
Because `ntfy` and `Uptime Kuma` live on the same VPS they monitor, a full VPS outage silences them. Add **one** free external monitor (e.g., UptimeRobot or Better Stack):
- Polls `https://ntfy.<yourdomain>/v1/health` (or a tiny Caddy `200 OK` route) every 5 minutes.
- Sends the alert **off-box** — via email or a separate unguessable public `ntfy.sh/<random-topic>` with a plain `"personal-vps unreachable"` message (no sensitive data).

---

## 4. Security & Privacy Requirements

1. **Private dashboards:** Bind Beszel Hub, Uptime Kuma, and Dozzle to `127.0.0.1` or `tailscale0` (or protect behind Caddy + strong auth). Only `ntfy` (locked down with auth) and your public apps need public HTTPS.
2. **Sanitized alert payloads:** Send only hostname, service/container name, metric %, status, and timestamp — never secrets, tokens, DB contents, or private request bodies.
3. **Zero anonymous ntfy access:** Anonymous `GET`/`POST` to any `ntfy` topic must return `401/403`.
4. **TLS everywhere:** Caddy manages automatic HTTPS certificates.

---

## 5. Alert Noise Control

- Alert on **sustained conditions**, not one-off spikes (e.g., CPU > 85% for 10 min, HTTP down for 2 consecutive checks).
- Send recovery and deployment notices to low-priority `vps-info` so they don't trigger urgent notifications.
- Use `vps-critical` strictly for things requiring action (app/VPS down, disk > 90%, missed backup).

---

## 6. Verification & Acceptance Criteria

- [ ] **ntfy auth:** Anonymous `GET` / `POST` to `ntfy.<yourdomain>/vps-critical` returns `401/403`.
- [ ] **Mobile push:** Priority-5 test alert arrives on phone with screen locked over cellular.
- [ ] **Resource alert:** Confirm Beszel reports CPU/RAM/disk/containers and delivers a test alert to `ntfy`.
- [ ] **HTTP + SSL check:** Temporarily stop a test service and confirm Uptime Kuma alerts within ~2–3 minutes and sends recovery when restarted.
- [ ] **Backup Push check:** Skip a test Push ping and confirm Uptime Kuma alerts after the grace period.
- [ ] **Crash hook:** Trigger a dummy failing `systemd` unit (or container restart) and verify alert fires.
- [ ] **Log caps active:** Verify `journalctl --disk-usage` and Docker `log-opts` are enforced.
- [ ] **External blind-spot test:** Briefly block/pause the external check URL and confirm the off-box email/`ntfy.sh` alert arrives.

---

## 7. Implementation Phases

### Phase 1 — Core Stack (~1 hour)
- Deploy `ntfy` (auth locked down), `Beszel Hub + Agent`, and `Uptime Kuma` via a single Docker Compose stack behind Caddy.
- Enable log caps (`journald` `200M`, Docker `10m × 3`).
- Set up **1 external monitor** watching `ntfy.<yourdomain>/v1/health`.

### Phase 2 — App & Job Alerts (~45 min)
- Add HTTP + SSL monitors in Uptime Kuma for all personal apps/services.
- Add Push monitors for daily backups/cron jobs.
- Add `OnFailure=notify-failure@%n.service` for any host `systemd` services.
- Run the Section 6 verification checklist.

### Phase 3 — Optional Expansions (Only When Needed)
- **Custom app metrics:** Add **VictoriaMetrics + Grafana** if you want Go runtime, latency, or business-metric dashboards.
- **Extra log search:** Add **Dozzle** (live) or **VictoriaLogs** (retained search).
- **Other servers later:** Install only the lightweight `Beszel Agent` (~10–15 MB RAM) on any external/client VPS and connect it back to this hub over **Tailscale**.