#!/usr/bin/env bash
set -euo pipefail

# Every run owns its containers, ports and data, even on a shared runner.
compose=(docker compose -p "uzip-test-$$" -f tests/integration/compose.yaml)
cleanup() { "${compose[@]}" down -v; }
trap cleanup EXIT
"${compose[@]}" up -d --wait --wait-timeout 100
pg=$("${compose[@]}" port postgres 5432)
redis=$("${compose[@]}" port redis 6379)
export TEST_DATABASE_URL="postgres://uzip_app:change-me-in-production@$pg/uzip?sslmode=disable"
export TEST_DATABASE_ADMIN_URL="postgres://postgres:postgres@$pg/uzip?sslmode=disable"
export TEST_REDIS_URL="redis://$redis/0"
go test -race -tags=integration ./internal/store -count=1
