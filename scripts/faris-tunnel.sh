#!/usr/bin/env bash
# faris-tunnel.sh - open/stop persistent SSH tunnels to loopback-only services on faris.
#
# Purpose: Beszel/Uptime Kuma/Umami dashboards and Memos/Actual bind to 127.0.0.1 on
# faris (43.173.28.57); this maps them to localhost on this workstation via one
# ControlMaster SSH connection (daemonized with `ssh -fN`, never blocks the terminal).
#
# Usage:
#   ./scripts/faris-tunnel.sh start [profile ...]   # default: all profiles
#   ./scripts/faris-tunnel.sh stop
#   ./scripts/faris-tunnel.sh status
#   ./scripts/faris-tunnel.sh list
#
# Profiles:
#   beszel  127.0.0.1:8090 -> http://127.0.0.1:8090  (Beszel hub)
#   kuma    127.0.0.1:3001 -> http://127.0.0.1:3001  (Uptime Kuma)
#   umami   127.0.0.1:3000 -> http://127.0.0.1:3000  (Umami dashboard)
#   memos   127.0.0.1:5230 -> http://127.0.0.1:5230  (Memos)
#   actual  127.0.0.1:5006 -> http://127.0.0.1:5006  (Actual Budget)
#
# Requirements:
#   - ssh client; faris SSH key loaded in ssh-agent (passphrase-protected key
#     ~/.ssh/id_ed25519). The script auto-uses /tmp/opencode/ssh-agent.sock when
#     the current agent has no identities: load the key once with
#     SSH_AUTH_SOCK=/tmp/opencode/ssh-agent.sock ssh-add ~/.ssh/id_ed25519
#   - Overrides: FARIS_HOST (default ubuntu@43.173.28.57),
#     FARIS_TUNNEL_SOCKET (default /tmp/opencode/faris-tunnel.sock),
#     FARIS_TUNNEL_STATE (default /tmp/opencode/faris-tunnel.profiles)
#
# Safety/gotchas:
#   - Binds only 127.0.0.1 locally; never public interfaces.
#   - `start` replaces any existing tunnel started by this script (restarts with
#     the requested profile set); `stop` closes it cleanly via ssh control socket.
#   - Ports 8090/3001/3000/5230/5006 must be free locally; ssh exits on forward
#     failure and the script reports FAIL (exit 1).
#   - Never prints secrets; only tells you which credential-store key to read.
set -euo pipefail

SCRIPT_DIR="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)"
REPO_DIR="$(cd -- "$SCRIPT_DIR/.." && pwd)"
HOST="${FARIS_HOST:-ubuntu@43.173.28.57}"
SOCKET="${FARIS_TUNNEL_SOCKET:-/tmp/opencode/faris-tunnel.sock}"
STATE="${FARIS_TUNNEL_STATE:-/tmp/opencode/faris-tunnel.profiles}"
CREDS="$REPO_DIR/scripts/credentials.sh"

# Profiles: name|port|label|hint
PROFILES=(
  "beszel|8090|Beszel|login takhassunafz@gmail.com; password: $CREDS get BESZEL_ADMIN_PASSWORD"
  "kuma|3001|Uptime Kuma|login admin; password: $CREDS get UPTIME_KUMA_ADMIN_PASSWORD"
  "umami|3000|Umami dashboard|see local credential store for Umami admin secrets"
  "memos|5230|Memos|login admin; password: $CREDS get MEMOS_ADMIN_PASSWORD"
  "actual|5006|Actual Budget|server password: $CREDS get ACTUAL_SERVER_PASSWORD"
)

profile_line() {
  local name="$1" p
  for p in "${PROFILES[@]}"; do
    if [ "${p%%|*}" = "$name" ]; then
      printf '%s\n' "$p"
      return 0
    fi
  done
  return 1
}

all_profiles() {
  local p
  for p in "${PROFILES[@]}"; do
    printf '%s\n' "${p%%|*}"
  done
}

resolve_profiles() {
  local -n out_ref="$1"; shift
  out_ref=()
  if [ "$#" -eq 0 ]; then
    while IFS= read -r name; do out_ref+=("$name"); done < <(all_profiles)
    return 0
  fi
  local arg name
  for arg in "$@"; do
    if [ "$arg" = "all" ]; then
      while IFS= read -r name; do out_ref+=("$name"); done < <(all_profiles)
      continue
    fi
    if ! profile_line "$arg" >/dev/null; then
      printf 'error: unknown profile %q (see: %s list)\n' "$arg" "$0" >&2
      return 1
    fi
    out_ref+=("$arg")
  done
  if [ "${#out_ref[@]}" -eq 0 ]; then
    printf 'error: no profiles selected\n' >&2
    return 1
  fi
}

ensure_agent() {
  # Prefer the current ssh-agent if it has at least one identity; otherwise
  # fall back to the shared agent socket used in this workspace.
  if [ -n "${SSH_AUTH_SOCK:-}" ] && [ -S "${SSH_AUTH_SOCK}" ] && ssh-add -l >/dev/null 2>&1; then
    return 0
  fi
  if [ -S /tmp/opencode/ssh-agent.sock ] && SSH_AUTH_SOCK=/tmp/opencode/ssh-agent.sock ssh-add -l >/dev/null 2>&1; then
    export SSH_AUTH_SOCK=/tmp/opencode/ssh-agent.sock
    return 0
  fi
  printf 'error: no SSH identity available in ssh-agent.\n' >&2
  printf 'Load the faris key once:\n  SSH_AUTH_SOCK=/tmp/opencode/ssh-agent.sock ssh-add ~/.ssh/id_ed25519\n' >&2
  return 1
}

is_running() {
  [ -S "$SOCKET" ] && ssh -S "$SOCKET" -O check "$HOST" >/dev/null 2>&1
}

stop_tunnel_quiet() {
  if [ -S "$SOCKET" ]; then
    ssh -S "$SOCKET" -O exit "$HOST" >/dev/null 2>&1 || true
  fi
  rm -f "$SOCKET" "$STATE"
}

print_profile_urls() {
  local name line port label hint
  for name in "$@"; do
    line="$(profile_line "$name")"
    IFS='|' read -r _ port label hint <<<"$line"
    printf '  %-7s http://127.0.0.1:%s  (%s)\n' "$name" "$port" "$label"
    printf '          %s\n' "$hint"
  done
}

cmd_list() {
  printf '%-8s %-8s %-16s %s\n' "PROFILE" "PORT" "URL" "NOTES"
  local p name port label hint
  for p in "${PROFILES[@]}"; do
    IFS='|' read -r name port label hint <<<"$p"
    printf '%-8s %-8s %-16s %s\n' "$name" "$port" "http://127.0.0.1:$port" "$label — $hint"
  done
  printf '\nFARIS TUNNEL STATUS: PASS\n'
}

cmd_start() {
  local profiles=()
  resolve_profiles profiles "$@"
  ensure_agent
  stop_tunnel_quiet

  local -a forward_args=()
  local name line port
  for name in "${profiles[@]}"; do
    line="$(profile_line "$name")"
    IFS='|' read -r _ port _ _ <<<"$line"
    forward_args+=("-L" "127.0.0.1:${port}:127.0.0.1:${port}")
  done

  if ! ssh -M -S "$SOCKET" -fN \
      -o BatchMode=yes \
      -o ExitOnForwardFailure=yes \
      -o ServerAliveInterval=15 \
      -o ServerAliveCountMax=4 \
      -o ConnectTimeout=10 \
      "${forward_args[@]}" "$HOST"; then
    rm -f "$SOCKET"
    printf 'error: failed to open tunnel to %s (check ssh-agent key and whether local ports are free)\n' "$HOST" >&2
    printf 'FARIS TUNNEL STATUS: FAIL (exit 1)\n'
    exit 1
  fi
  printf '%s\n' "${profiles[@]}" > "$STATE"
  chmod 600 "$STATE" 2>/dev/null || true

  printf 'Tunnel open to %s (control socket: %s)\n' "$HOST" "$SOCKET"
  print_profile_urls "${profiles[@]}"
  printf 'Stop with: %s stop\n' "$0"
  printf 'FARIS TUNNEL STATUS: PASS\n'
}

cmd_stop() {
  if is_running; then
    ssh -S "$SOCKET" -O exit "$HOST" >/dev/null 2>&1 || true
  fi
  rm -f "$SOCKET" "$STATE"
  printf 'Tunnel stopped.\n'
  printf 'FARIS TUNNEL STATUS: PASS\n'
}

cmd_status() {
  if is_running; then
    printf 'Tunnel active to %s (socket: %s)\n' "$HOST" "$SOCKET"
    local -a profiles=()
    if [ -f "$STATE" ]; then
      while IFS= read -r line; do [ -n "$line" ] && profiles+=("$line"); done < "$STATE"
    fi
    if [ "${#profiles[@]}" -gt 0 ]; then
      print_profile_urls "${profiles[@]}"
    fi
    local p line port
    for p in "${profiles[@]}"; do
      line="$(profile_line "$p")"
      IFS='|' read -r _ port _ _ <<<"$line"
      if command -v curl >/dev/null 2>&1; then
        code="$(curl -sS -m 2 -o /dev/null -w '%{http_code}' "http://127.0.0.1:${port}/" 2>/dev/null || true)"
        printf '  %-7s local http=%s\n' "$p" "${code:-unreachable}"
      fi
    done
    printf 'FARIS TUNNEL STATUS: PASS\n'
  else
    printf 'Tunnel not running.\n'
    printf 'FARIS TUNNEL STATUS: PASS\n'
  fi
}

cmd_help() {
  sed -n '2,30p' "${BASH_SOURCE[0]}" | sed 's/^# \{0,1\}//'
  printf '\nFARIS TUNNEL STATUS: PASS\n'
}

main() {
  local cmd="${1:-help}"
  shift || true
  case "$cmd" in
    start|up) cmd_start "$@" ;;
    stop|down) cmd_stop ;;
    status) cmd_status ;;
    list|profiles) cmd_list ;;
    help|-h|--help) cmd_help ;;
    *) printf 'error: unknown command %q\n\n' "$cmd" >&2; cmd_help >&2; exit 2 ;;
  esac
}

main "$@"
