#!/usr/bin/env bash
# /usr/local/bin/catalog-media-backup — weekly one-way sync of /var/lib/catalog/media to Cloudflare R2.
# Requires rclone configured with a remote named `r2` (see deploy/RUNBOOK.md §Backups).
set -euo pipefail
BUCKET="${R2_BUCKET:-NAMA-BUCKET-R2}"
rclone sync /var/lib/catalog/media "r2:${BUCKET}/media" --fast-list --transfers 4 --checkers 8
