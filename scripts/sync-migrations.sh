#!/usr/bin/env bash
# Helm packages must be self-contained. Keep the packaged SQL byte-for-byte
# identical to the canonical migrations. Local-only login scripts stay out.
set -euo pipefail
cd "$(dirname "$0")/.."
sync_sql() {
  local target="deploy/helm/uzip/migrations/$2"
  if [[ ${1} == *local* ]]; then exit 1; fi
  if [[ $mode == --check ]]; then
    diff -u "$1" "$target"
  else
    cp "$1" "$target"
  fi
}
mode=${1:---write}
sync_sql migrations/postgres/001_initial.sql postgres.sql
sync_sql migrations/postgres/004_link_notifications.sql notifications.sql
sync_sql migrations/postgres/005_api_key_auth.sql api-key-auth.sql
sync_sql migrations/postgres/006_activity.sql activity.sql
sync_sql migrations/clickhouse/001_initial.sql clickhouse.sql
