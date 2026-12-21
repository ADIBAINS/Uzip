#!/usr/bin/env bash
# Share BuildKit layers across all services. No registry credentials needed.
set -euo pipefail
cd "$(dirname "$0")/.."
project=${COMPOSE_PROJECT_NAME:-uzip}
tag=${UZIP_IMAGE_TAG:-dev}
docker compose -p "$project" build
for name in control-api redirect event-processor analytics-api dashboard topic-init; do
  source=$name
  if [[ "$name" == topic-init ]]; then source=kafka-init; fi
  docker tag "$project-$source:latest" "localhost/uzip-$name:$tag"
done
