#!/usr/bin/env bash
# credentials.sh - passphrase-locked per-project credential vault.
#
# Secrets are GPG-symmetric-encrypted files under ~/.config/catalog/secrets
# (directory 700, *.gpg files 600). Plaintext files are never left at rest
# after `init`/`migrate`. The vault passphrase is cached only in the kernel
# user keyring (keyctl) with a short TTL; the agent shell is non-TTY, so the
# user must run `unlock` in their own terminal. While locked, reads fail with
# a clear instruction instead of prompting inside a background command.
#
# Usage:
#   scripts/credentials.sh init                      initialize an empty vault (TTY passphrase prompt)
#   scripts/credentials.sh migrate [--keep-plaintext] encrypt existing plaintext secrets (TTY prompt if new vault)
#   scripts/credentials.sh unlock [--ttl 15m|600|10m|1h] prompt passphrase in your terminal and cache access
#   scripts/credentials.sh lock                       forget the cached passphrase immediately
#   scripts/credentials.sh status                     show initialized/locked state and TTL (no secrets)
#   scripts/credentials.sh list                       list stored key names (works while locked)
#   scripts/credentials.sh set KEY                    prompt (hidden) or read the value from stdin
#   scripts/credentials.sh get [--optional] KEY       print one decryptable value (raw bytes; newline on TTY)
#   scripts/credentials.sh delete KEY                 remove one encrypted secret
#   scripts/credentials.sh import FILE                merge KEY=VALUE lines from FILE
#   scripts/credentials.sh export [FILE]              print KEY=VALUE lines, or write FILE with mode 600
#   scripts/credentials.sh run KEY[=ENV]... -- CMD    run CMD with decrypted secrets in the environment
#   scripts/credentials.sh path [KEY]                 print vault dir; KEY path is unavailable (encrypted)
#   scripts/credentials.sh help
#
# Environment:
#   CREDENTIALS_DIR       vault directory (default ~/.config/catalog/secrets)
#   CREDENTIALS_KEYRING   kernel keyring (default @u; tests may override)
#   CREDENTIALS_TTL       default unlock TTL in seconds (default 900 = 15m)
#   CREDENTIALS_TMPDIR    short-lived GPG passphrase temp dir (default /dev/shm)
#
# Security rules:
#   - Never pass a secret value as a CLI argument; use stdin or the hidden prompt.
#   - unlock requires a real TTY (agent background commands cannot prompt).
#   - When locked, reads fail telling the agent to ask the user to run `unlock`.
#   - Use `run` (env injection) or `export FILE` instead of printing secrets.
set -euo pipefail
umask 077

SECRETS_DIR="${CREDENTIALS_DIR:-$HOME/.config/catalog/secrets}"
KEYRING="${CREDENTIALS_KEYRING:-@u}"
DEFAULT_TTL="${CREDENTIALS_TTL:-900}"
VAULT_HASH="$(printf '%s' "$SECRETS_DIR" | sha256sum | awk '{print $1}' | cut -c1-16)"
PASS_DESC="catalog-vault-pass-$VAULT_HASH"
EXP_DESC="catalog-vault-exp-$VAULT_HASH"
VERIFIER="$SECRETS_DIR/.vault-check.gpg"

die() { printf 'error: %s\n' "$*" >&2; exit 1; }

require_tools() {
  command -v gpg >/dev/null 2>&1 || die "gpg is required for the encrypted credential vault"
  command -v keyctl >/dev/null 2>&1 || die "keyctl (util-linux) is required for the unlock cache"
}

valid_key() {
  [ -n "${1:-}" ] || die "key name required"
  case "$1" in
    .*|*[!A-Za-z0-9._-]*) die "invalid key name: $1 (use letters, digits, underscore, dash, dot; no leading dot or slash)" ;;
  esac
}

ensure_dir() {
  mkdir -p "$SECRETS_DIR"
  chmod 700 "$SECRETS_DIR"
}

file_for() { printf '%s/%s.gpg' "$SECRETS_DIR" "$1"; }

plain_files() {
  [ -d "$SECRETS_DIR" ] || return 0
  find "$SECRETS_DIR" -maxdepth 1 -type f ! -name '.*' ! -name '*.gpg' -printf '%f\n' | sort
}

encrypted_keys() {
  [ -d "$SECRETS_DIR" ] || return 0
  find "$SECRETS_DIR" -maxdepth 1 -type f -name '*.gpg' ! -name '.vault-check.gpg' -printf '%f\n' \
    | sed 's/\.gpg$//' | sort
}

parse_ttl() {
  local raw="${1:-}" n unit
  case "$raw" in
    '') die "empty TTL" ;;
    *s) n="${raw%s}"; unit=1 ;;
    *m) n="${raw%m}"; unit=60 ;;
    *h) n="${raw%h}"; unit=3600 ;;
    *)  n="$raw"; unit=1 ;;
  esac
  case "$n" in ''|*[!0-9]*) die "invalid TTL: $raw (use seconds, 15m, or 1h)" ;; esac
  local out=$(( n * unit ))
  [ "$out" -gt 0 ] || die "TTL must be greater than 0"
  printf '%s' "$out"
}

# --- GPG helpers (passphrase only via stdin, never argv/env) -----------------

_gpg_with_pass() { # runs gpg with passphrase in a 600 temp file via --passphrase-file
  local pf
  pf="$(mktemp "${CREDENTIALS_TMPDIR:-/dev/shm}/cred-pass-XXXXXX" 2>/dev/null || mktemp "${TMPDIR:-/tmp}/cred-pass-XXXXXX")"
  chmod 600 "$pf"
  printf '%s' "${VAULT_PASS:?vault passphrase not loaded}" > "$pf"
  local rc=0
  gpg --batch --yes --quiet --no-tty --pinentry-mode loopback --no-symkey-cache \
    --passphrase-file "$pf" "$@" </dev/null >/dev/null 2>/dev/null || rc=$?
  rm -f "$pf"
  return "$rc"
}

encrypt_file() { # $1=plain input path, $2=encrypted output path, passphrase in VAULT_PASS
  local plain="$1" out="$2"
  _gpg_with_pass --symmetric --cipher-algo AES256 --s2k-mode 3 \
    --s2k-digest-algo SHA512 --s2k-count 1048576 --output "$out" "$plain"
}

decrypt_file() { # $1=encrypted path, $2=plain output path, passphrase in VAULT_PASS
  local src="$1" out="$2"
  _gpg_with_pass --decrypt --output "$out" "$src"
}

verify_passphrase() { # checks passphrase against .vault-check.gpg
  [ -f "$VERIFIER" ] || return 1
  local tmp
  tmp="$(mktemp "$SECRETS_DIR/.tmp-XXXXXX")"
  if decrypt_file "$VERIFIER" "$tmp" >/dev/null 2>&1; then
    rm -f "$tmp"
    return 0
  fi
  rm -f "$tmp"
  return 1
}

# --- Kernel keyring unlock cache --------------------------------------------

key_id() {
  keyctl search "$KEYRING" user "$1" 2>/dev/null || true
}

remove_key() {
  local id
  id="$(key_id "$1")"
  if [ -n "$id" ]; then
    keyctl unlink "$id" "$KEYRING" >/dev/null 2>&1 || keyctl revoke "$id" >/dev/null 2>&1 || true
  fi
}

store_pass() {
  local pass="$1" ttl="$2"
  local old
  old="$(key_id "$PASS_DESC")"
  [ -z "$old" ] || keyctl unlink "$old" "$KEYRING" >/dev/null 2>&1 || true
  old="$(key_id "$EXP_DESC")"
  [ -z "$old" ] || keyctl unlink "$old" "$KEYRING" >/dev/null 2>&1 || true
  local pid eid expires
  pid="$(printf '%s' "$pass" | keyctl padd user "$PASS_DESC" "$KEYRING")"
  keyctl timeout "$pid" "$ttl" >/dev/null
  expires=$(( $(date +%s) + ttl ))
  eid="$(printf '%s' "$expires" | keyctl padd user "$EXP_DESC" "$KEYRING")"
  keyctl timeout "$eid" "$ttl" >/dev/null
}

load_pass() {
  local id
  id="$(key_id "$PASS_DESC")"
  if [ -z "$id" ]; then
    die "credential vault is locked. Ask the user to run in their terminal: $0 unlock"
  fi
  VAULT_PASS="$(keyctl print "$id")"
  [ -n "$VAULT_PASS" ] || die "cached vault passphrase is empty; run $0 unlock"
}

prompt_existing_pass() { # prompts once on a TTY; writes passphrase to stdout
  [ -t 0 ] || die "unlock requires an interactive terminal; ask the user to run: $0 unlock"
  local pass
  printf 'Vault passphrase: ' >&2
  IFS= read -rs pass
  printf '\n' >&2
  [ -n "$pass" ] || die "empty passphrase refused"
  printf '%s' "$pass"
}

prompt_new_pass() { # prompts twice on a TTY; writes passphrase to stdout
  [ -t 0 ] || die "setting a vault passphrase requires an interactive terminal (run this in your own terminal)"
  local a b
  printf 'New vault passphrase: ' >&2
  IFS= read -rs a
  printf '\n' >&2
  printf 'Repeat passphrase: ' >&2
  IFS= read -rs b
  printf '\n' >&2
  [ -n "$a" ] || die "empty passphrase refused"
  [ "$a" = "$b" ] || die "passphrases do not match"
  [ "${#a}" -ge 8 ] || die "passphrase must be at least 8 characters"
  printf '%s' "$a"
}

write_secret() { # $1=key, $2=value; requires VAULT_PASS loaded and unlocked
  local key="$1" value="$2"
  valid_key "$key"
  ensure_dir
  local plain enc check
  plain="$(mktemp "$SECRETS_DIR/.tmp-XXXXXX")"
  enc="$(mktemp "$SECRETS_DIR/.tmp-XXXXXX")"
  check="$(mktemp "$SECRETS_DIR/.tmp-XXXXXX")"
  chmod 600 "$plain" "$enc" "$check"
  printf '%s' "$value" > "$plain"
  if ! encrypt_file "$plain" "$enc" 2>/dev/null; then
    rm -f "$plain" "$enc" "$check"
    die "encryption failed"
  fi
  if ! decrypt_file "$enc" "$check" >/dev/null 2>&1 || ! cmp -s "$plain" "$check"; then
    rm -f "$plain" "$enc" "$check"
    die "encryption verification failed"
  fi
  chmod 600 "$enc"
  mv -f "$enc" "$(file_for "$key")"
  rm -f "$plain" "$check"
}

decrypt_to_tmp() { # $1=key, $2=out tmp path; returns 1 if missing
  local key="$1" out="$2" src
  src="$(file_for "$key")"
  [ -f "$src" ] || return 1
  if ! decrypt_file "$src" "$out" 2>/dev/null; then
    return 1
  fi
  chmod 600 "$out"
  return 0
}

# --- Commands ---------------------------------------------------------------

cmd_init() {
  [ $# -eq 0 ] || die "usage: $0 init"
  require_tools
  ensure_dir
  if [ -f "$VERIFIER" ]; then
    echo "vault already initialized: $SECRETS_DIR (secrets: $(encrypted_keys | wc -l | tr -d ' '))"
    return 0
  fi
  if [ -n "$(plain_files)" ]; then
    die "plaintext secrets found in $SECRETS_DIR; run: $0 migrate"
  fi
  local pass
  pass="$(prompt_new_pass)"
  local VAULT_PASS="$pass"
  local plain enc check
  plain="$(mktemp "$SECRETS_DIR/.tmp-XXXXXX")"
  enc="$(mktemp "$SECRETS_DIR/.tmp-XXXXXX")"
  check="$(mktemp "$SECRETS_DIR/.tmp-XXXXXX")"
  chmod 600 "$plain" "$enc" "$check"
  printf '%s' 'catalog-vault-v1' > "$plain"
  encrypt_file "$plain" "$enc" 2>/dev/null || { rm -f "$plain" "$enc" "$check"; die "vault verification file encryption failed"; }
  if ! decrypt_file "$enc" "$check" >/dev/null 2>&1 || ! cmp -s "$plain" "$check"; then
    rm -f "$plain" "$enc" "$check"
    die "vault verification failed"
  fi
  chmod 600 "$enc"
  mv -f "$enc" "$VERIFIER"
  rm -f "$plain" "$check"
  echo "initialized encrypted vault: $SECRETS_DIR (locked; run: $0 unlock)"
}

cmd_migrate() {
  local keep_plaintext=0
  while [ $# -gt 0 ]; do
    case "$1" in
      --keep-plaintext) keep_plaintext=1; shift ;;
      *) die "usage: $0 migrate [--keep-plaintext]" ;;
    esac
  done
  require_tools
  ensure_dir
  local -a files=()
  while IFS= read -r name; do [ -n "$name" ] && files+=("$name"); done < <(plain_files)
  if [ -f "$VERIFIER" ]; then
    if [ -n "$(key_id "$PASS_DESC")" ]; then
      load_pass
    else
      local pass
      pass="$(prompt_existing_pass)"
      VAULT_PASS="$pass"
      verify_passphrase || die "wrong passphrase for existing vault"
    fi
  else
    local pass
    pass="$(prompt_new_pass)"
    VAULT_PASS="$pass"
  fi

  # Make sure the vault verifier exists before encrypting secrets.
  if [ ! -f "$VERIFIER" ]; then
    local plain enc check
    plain="$(mktemp "$SECRETS_DIR/.tmp-XXXXXX")"
    enc="$(mktemp "$SECRETS_DIR/.tmp-XXXXXX")"
    check="$(mktemp "$SECRETS_DIR/.tmp-XXXXXX")"
    chmod 600 "$plain" "$enc" "$check"
    printf '%s' 'catalog-vault-v1' > "$plain"
    encrypt_file "$plain" "$enc" 2>/dev/null || { rm -f "$plain" "$enc" "$check"; die "vault verification file encryption failed"; }
    if ! decrypt_file "$enc" "$check" >/dev/null 2>&1 || ! cmp -s "$plain" "$check"; then
      rm -f "$plain" "$enc" "$check"
      die "vault verification failed"
    fi
    chmod 600 "$enc"
    mv -f "$enc" "$VERIFIER"
    rm -f "$plain" "$check"
  fi

  local count=0
  local name
  for name in "${files[@]}"; do
    valid_key "$name" || die "cannot migrate file with invalid key name: $name"
    local plain="$SECRETS_DIR/$name"
    local target
    target="$(file_for "$name")"
    local dec
    dec="$(mktemp "$SECRETS_DIR/.tmp-XXXXXX")"
    chmod 600 "$dec"
    if [ -f "$target" ]; then
      if ! decrypt_file "$target" "$dec" >/dev/null 2>&1 || ! cmp -s "$plain" "$dec"; then
        rm -f "$dec"
        die "existing encrypted secret $name.gpg does not match plaintext $name"
      fi
    else
      local enc
      enc="$(mktemp "$SECRETS_DIR/.tmp-XXXXXX")"
      chmod 600 "$enc"
      if ! encrypt_file "$plain" "$enc" 2>/dev/null; then
        rm -f "$dec" "$enc"
        die "encryption failed for $name"
      fi
      if ! decrypt_file "$enc" "$dec" >/dev/null 2>&1 || ! cmp -s "$plain" "$dec"; then
        rm -f "$dec" "$enc"
        die "encryption verification failed for $name"
      fi
      chmod 600 "$enc"
      mv -f "$enc" "$target"
    fi
    rm -f "$dec"
    count=$((count + 1))
  done
  if [ "$keep_plaintext" -eq 0 ]; then
    for name in "${files[@]}"; do
      rm -f "$SECRETS_DIR/$name"
    done
  fi
  echo "migrated $count secrets into encrypted vault: $SECRETS_DIR ($([ "$keep_plaintext" -eq 0 ] && echo 'plaintext removed' || echo 'plaintext kept'))"
}

cmd_unlock() {
  local ttl="$DEFAULT_TTL"
  while [ $# -gt 0 ]; do
    case "$1" in
      --ttl) [ $# -ge 2 ] || die "usage: $0 unlock [--ttl 15m]"; ttl="$(parse_ttl "$2")"; shift 2 ;;
      *) die "usage: $0 unlock [--ttl 15m]" ;;
    esac
  done
  require_tools
  ensure_dir
  [ -f "$VERIFIER" ] || die "vault is not initialized; run: $0 init (or migrate)"
  local pass
  pass="$(prompt_existing_pass)"
  VAULT_PASS="$pass"
  verify_passphrase || die "wrong passphrase or corrupted vault"
  store_pass "$pass" "$ttl"
  echo "vault unlocked for ${ttl}s (run: $0 lock to lock now)"
}

cmd_lock() {
  require_tools
  remove_key "$PASS_DESC"
  remove_key "$EXP_DESC"
  echo "vault locked"
}

cmd_status() {
  require_tools
  local count=0
  if [ -d "$SECRETS_DIR" ]; then
    count="$(encrypted_keys | wc -l | tr -d ' ')"
  fi
  if [ -f "$VERIFIER" ]; then
    echo "vault: $SECRETS_DIR"
    echo "initialized: yes"
    echo "secrets: $count"
    local id eid exp
    id="$(key_id "$PASS_DESC")"
    if [ -n "$id" ]; then
      eid="$(key_id "$EXP_DESC")"
      if [ -n "$eid" ]; then
        exp="$(keyctl print "$eid" 2>/dev/null || true)"
        echo "locked: no (expires_at=${exp:-unknown})"
      else
        echo "locked: no"
      fi
    else
      echo "locked: yes"
    fi
  else
    echo "vault: $SECRETS_DIR"
    echo "initialized: no"
    local plain
    plain="$(plain_files | wc -l | tr -d ' ')"
    echo "plaintext_files: $plain"
    echo "locked: n/a"
  fi
}

cmd_set() {
  [ $# -ge 1 ] && [ $# -le 2 ] || die "usage: $0 set KEY [VALUE] (prefer stdin or hidden prompt)"
  local key="$1" value=""
  valid_key "$key"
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
  require_tools
  load_pass
  write_secret "$key" "$value"
  echo "stored: $(file_for "$key") (mode 600, ${#value} bytes)"
}

cmd_get() {
  local optional=0
  while [ $# -gt 0 ]; do
    case "$1" in
      --optional) optional=1; shift ;;
      --) shift; break ;;
      -*) die "unknown option: $1" ;;
      *) break ;;
    esac
  done
  [ $# -eq 1 ] || die "usage: $0 get [--optional] KEY"
  local key="$1"
  valid_key "$key"
  require_tools
  local src
  src="$(file_for "$key")"
  if [ ! -f "$src" ]; then
    if [ "$optional" -eq 1 ]; then
      return 0
    fi
    die "no such key: $key"
  fi
  load_pass
  ensure_dir
  local tmp
  tmp="$(mktemp "$SECRETS_DIR/.tmp-XXXXXX")"
  chmod 600 "$tmp"
  if ! decrypt_to_tmp "$key" "$tmp"; then
    rm -f "$tmp"
    die "failed to decrypt key: $key"
  fi
  cat "$tmp"
  if [ -t 1 ] && [ -n "$(tail -c 1 "$tmp" 2>/dev/null || true)" ]; then
    printf '\n'
  fi
  rm -f "$tmp"
}

cmd_list() {
  ensure_dir
  {
    encrypted_keys
    plain_files
  } | sort -u
}

cmd_delete() {
  [ $# -eq 1 ] || die "usage: $0 delete KEY"
  local key="$1"
  valid_key "$key"
  require_tools
  load_pass
  local src
  src="$(file_for "$key")"
  [ -f "$src" ] || die "no such key: $key"
  rm -f "$src"
  echo "deleted: $src"
}

cmd_import() {
  [ $# -eq 1 ] || die "usage: $0 import FILE"
  local file="$1"
  [ -f "$file" ] || die "file not found: $file"
  require_tools
  load_pass
  local n=0 key value
  while IFS= read -r line || [ -n "$line" ]; do
    case "$line" in
      ''|'#'*) continue ;;
      [A-Za-z_]*=*) ;;
      *) continue ;;
    esac
    key="${line%%=*}" value="${line#*=}"
    case "$key" in
      *[!A-Za-z0-9_-]*) echo "skip invalid key: $key" >&2; continue ;;
    esac
    [ -n "$value" ] || { echo "skip empty value: $key" >&2; continue; }
    write_secret "$key" "$value"
    n=$((n + 1))
  done < "$file"
  echo "imported: $n entries from $file"
}

cmd_export() {
  [ $# -le 1 ] || die "usage: $0 export [FILE]"
  require_tools
  load_pass
  local out="${1:-}"
  local emit
  emit() {
    local key src tmp
    while IFS= read -r key; do
      [ -n "$key" ] || continue
      src="$(file_for "$key")"
      tmp="$(mktemp "$SECRETS_DIR/.tmp-XXXXXX")"
      chmod 600 "$tmp"
      if ! decrypt_to_tmp "$key" "$tmp"; then
        rm -f "$tmp"
        die "failed to decrypt key: $key"
      fi
      if [ "$(wc -l < "$tmp")" -gt 0 ]; then
        echo "skip multi-line value: $key" >&2
        rm -f "$tmp"
        continue
      fi
      printf '%s=%s\n' "$key" "$(cat "$tmp")"
      rm -f "$tmp"
    done < <(encrypted_keys)
  }
  if [ -z "$out" ]; then
    emit
  else
    mkdir -p "$(dirname "$out")"
    local tmpout
    tmpout="$(mktemp "$(dirname "$out")/.credentials-export-XXXXXX")"
    chmod 600 "$tmpout"
    emit > "$tmpout"
    mv -f "$tmpout" "$out"
    chmod 600 "$out"
    echo "wrote $out (mode 600)" >&2
  fi
}

cmd_run() {
  local -a specs=()
  while [ $# -gt 0 ]; do
    case "$1" in
      --) shift; break ;;
      *) specs+=("$1"); shift ;;
    esac
  done
  [ "${#specs[@]}" -gt 0 ] || die "usage: $0 run KEY[=ENV]... -- CMD [ARGS...]"
  [ $# -gt 0 ] || die "usage: $0 run KEY[=ENV]... -- CMD [ARGS...]"
  require_tools
  load_pass
  ensure_dir
  local spec key env_name src tmp value
  local -a assign=()
  for spec in "${specs[@]}"; do
    key="${spec%%=*}"
    if [ "$key" = "$spec" ]; then env_name="$key"; else env_name="${spec#*=}"; fi
    valid_key "$key"
    case "$env_name" in
      ''|[0-9]*|*[!A-Za-z0-9_]*) die "invalid environment variable name for $key: $env_name" ;;
    esac
    src="$(file_for "$key")"
    [ -f "$src" ] || die "no such key: $key"
    tmp="$(mktemp "$SECRETS_DIR/.tmp-XXXXXX")"
    chmod 600 "$tmp"
    if ! decrypt_to_tmp "$key" "$tmp"; then
      rm -f "$tmp"
      die "failed to decrypt key: $key"
    fi
    value="$(cat "$tmp")"
    rm -f "$tmp"
    assign+=("$env_name=$value")
  done
  for spec in "${assign[@]}"; do
    export "$spec"
  done
  exec "$@"
}

cmd_path() {
  if [ $# -ge 1 ]; then
    valid_key "$1"
    die "encrypted vault has no plaintext path for $1; use: $0 run $1 -- CMD, $0 get $1, or $0 export FILE"
  fi
  ensure_dir
  printf '%s\n' "$SECRETS_DIR"
}

cmd_help() {
  awk 'NR>1 && /^set -euo pipefail/{exit} NR>1{sub(/^# ?/,""); print}' "$0"
}

case "${1:-help}" in
  init)    shift; cmd_init "$@" ;;
  migrate) shift; cmd_migrate "$@" ;;
  unlock)  shift; cmd_unlock "$@" ;;
  lock)    shift; cmd_lock "$@" ;;
  status)  shift; cmd_status "$@" ;;
  set)     shift; cmd_set "$@" ;;
  get)     shift; cmd_get "$@" ;;
  list)    shift; cmd_list "$@" ;;
  delete)  shift; cmd_delete "$@" ;;
  import)  shift; cmd_import "$@" ;;
  export)  shift; cmd_export "$@" ;;
  run)     shift; cmd_run "$@" ;;
  path)    shift; cmd_path "$@" ;;
  help|-h|--help) cmd_help ;;
  *)       die "unknown command: $1 (try: $0 help)" ;;
esac
