#!/usr/bin/env bash
# /usr/local/bin/catalog-maintenance — prune old raw analytics events + remove orphaned media files.
# Run weekly via catalog-maintenance.timer (or cron) as the `catalog` user.
set -euo pipefail
set -a
# shellcheck disable=SC1091
source /etc/catalog/catalog.env
set +a
/usr/local/bin/catalog prune
/usr/local/bin/catalog cleanup
