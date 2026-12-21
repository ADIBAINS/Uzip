#!/usr/bin/env bash
# Use a private kubeconfig to avoid mutating or deploying to the current context.
set -euo pipefail
cd "$(dirname "$0")/.."
work=$(mktemp -d)
trap 'rm -f "$work/config"; rmdir "$work"' EXIT
cluster=${KIND_CLUSTER_NAME:-uzip}
namespace=${UZIP_NAMESPACE:-uzip}
export KUBECONFIG="$work/config"
if kind get clusters | grep -Fxq "$cluster"; then
  kind get kubeconfig --name "$cluster" > "$KUBECONFIG"
else
  kind create cluster --name "$cluster" --wait 150s
fi
tag=${UZIP_IMAGE_TAG:-dev}
images=()
for name in control-api redirect event-processor analytics-api dashboard topic-init; do
  images+=("localhost/uzip-$name:$tag")
done
kind load docker-image --name "$cluster" "${images[@]}"
chart=deploy/helm/uzip
helm upgrade --install uzip "$chart" --namespace "$namespace" --create-namespace \
  -f "$chart/values-local.yaml" --set-string global.imageTag="$tag" \
  --wait --wait-for-jobs --timeout 8m
helm test uzip -n "$namespace" --timeout 2m
