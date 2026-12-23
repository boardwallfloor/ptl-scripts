#!/usr/bin/env bash
# credentials.sh - per-project credential store readable by tools and agents.
#
# Secrets are individual files under ~/.config/catalog/secrets (directory 700,
# files 600), the same convention as ~/.config/rideblitz/secrets in the rdb repo.
# Values are never committed to the repository.
#
# Usage:
#   scripts/credentials.sh init                 create the secrets dir
#   scripts/credentials.sh set KEY              prompt (hidden) or read the value from stdin
#   scripts/credentials.sh get KEY              print one value
#   scripts/credentials.sh list                 list stored key names
#   scripts/credentials.sh delete KEY           remove a key
#   scripts/credentials.sh import FILE          merge KEY=VALUE lines from FILE
#   scripts/credentials.sh export [FILE]        print KEY=VALUE lines, or write FILE with mode 600
#   scripts/credentials.sh path [KEY]           print the secrets dir or one secret's file path
#
# Environment:
#   CREDENTIALS_DIR   secrets directory (default: ~/.config/catalog/secrets)
#
# Examples:
#   scripts/credentials.sh set VPS_HOST                 # hidden prompt
#   printf '%s' "$TOKEN" | scripts/credentials.sh set CF_API_TOKEN   # no shell history
#   scripts/credentials.sh get VPS_HOST
#   scripts/credentials.sh export /tmp/catalog.env       # for systemd EnvironmentFile
#
# Prefer the prompt or a pipe over `set KEY VALUE`: a value passed as an
# argument leaks into shell history and process listings.
set -euo pipefail
umask 077

SECRETS_DIR="${CREDENTIALS_DIR:-$HOME/.config/catalog/secrets}"

die() { printf 'error: %s\n' "$*" >&2; exit 1; }

valid_key() {
  [ -n "${1:-}" ] || die "key name required"
  case "$1" in
    *[!A-Za-z0-9_-]*|.*) die "invalid key name: $1 (use letters, digits, underscore, dash)" ;;
  esac
}

ensure_dir() {
  mkdir -p "$SECRETS_DIR"
  chmod 700 "$SECRETS_DIR"
}

file_for() { printf '%s/%s' "$SECRETS_DIR" "$1"; }

cmd_init() {
  ensure_dir
  local n
  n="$(find "$SECRETS_DIR" -maxdepth 1 -type f ! -name '.tmp-*' | wc -l)"
  echo "secrets dir: $SECRETS_DIR (mode 700, $n stored)"
}

cmd_set() {
  local key="${1:-}"
  valid_key "$key"
  ensure_dir
  local value=""
  if [ $# -ge 2 ]; then
    value="$2"
  elif [ ! -t 0 ]; then
    value="$(cat)"
  else
    local a b
    printf '%s: ' "$key" >&2
    IFS= read -rs a; echo >&2
    printf 'repeat: ' >&2
    IFS= read -rs b; echo >&2
    [ "$a" = "$b" ] || die "values do not match"
    value="$a"
  fi
  [ -n "$value" ] || die "empty secret refused"
  local tmp
  tmp="$(mktemp "$SECRETS_DIR/.tmp-XXXXXX")"
  printf '%s' "$value" > "$tmp"
  chmod 600 "$tmp"
  mv -f "$tmp" "$(file_for "$key")"
  echo "stored: $(file_for "$key") (mode 600, ${#value} bytes)"
}

cmd_get() {
  local key="${1:-}"
  valid_key "$key"
  local f; f="$(file_for "$key")"
  [ -f "$f" ] || die "no such key: $key"
  cat "$f"; echo
}

cmd_list() {
  ensure_dir
  find "$SECRETS_DIR" -maxdepth 1 -type f ! -name '.tmp-*' -printf '%f\n' | sort
}

cmd_delete() {
  local key="${1:-}"
  valid_key "$key"
  local f; f="$(file_for "$key")"
  [ -f "$f" ] || die "no such key: $key"
  rm -f "$f"
  echo "deleted: $f"
}

cmd_import() {
  local file="${1:-}"
  [ -n "$file" ] && [ -f "$file" ] || die "usage: credentials.sh import FILE"
  ensure_dir
  local n=0
  while IFS= read -r line || [ -n "$line" ]; do
    case "$line" in
      ''|'#'*) continue ;;
      [A-Za-z_]*=*) ;;
      *) continue ;;
    esac
    local k="${line%%=*}" v="${line#*=}"
    case "$k" in
      *[!A-Za-z0-9_-]*) echo "skip invalid key: $k" >&2; continue ;;
    esac
    printf '%s' "$v" > "$(file_for "$k")"
    chmod 600 "$(file_for "$k")"
    n=$((n + 1))
  done < "$file"
  echo "imported: $n entries from $file"
}

cmd_export() {
  ensure_dir
  local out="${1:-}"
  local emit
  emit() {
    local f name
    for f in "$SECRETS_DIR"/*; do
      [ -f "$f" ] || continue
      name="$(basename "$f")"
      case "$name" in .tmp-*) continue ;; esac
      if [ "$(wc -l < "$f")" -gt 0 ]; then
        echo "skip multi-line value: $name" >&2
        continue
      fi
      printf '%s=%s\n' "$name" "$(cat "$f")"
    done
  }
  if [ -z "$out" ]; then
    emit
  else
    mkdir -p "$(dirname "$out")"
    emit > "$out"
    chmod 600 "$out"
    echo "wrote $out (mode 600)" >&2
  fi
}

cmd_path() {
  if [ $# -ge 1 ]; then
    valid_key "$1"
    file_for "$1"; echo
  else
    printf '%s\n' "$SECRETS_DIR"
  fi
}

case "${1:-help}" in
  init)   cmd_init ;;
  set)    shift; cmd_set "$@" ;;
  get)    shift; cmd_get "$@" ;;
  list)   cmd_list ;;
  delete) shift; cmd_delete "$@" ;;
  import) shift; cmd_import "$@" ;;
  export) shift; cmd_export "$@" ;;
  path)   shift; cmd_path "$@" ;;
  help|-h|--help) sed -n '2,31p' "$0" | sed 's/^# \{0,1\}//' ;;
  *)      die "unknown command: $1 (try: credentials.sh help)" ;;
esac
