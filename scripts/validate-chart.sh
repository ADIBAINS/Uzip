#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."
chart=deploy/helm/uzip
work=$(mktemp -d)
trap 'rm -f "$work"/*.yaml; rmdir "$work"' EXIT
bash scripts/sync-migrations.sh --check

for env in local staging production; do
  args=(-f "$chart/values-$env.yaml")
  if [[ "$env" != local ]]; then args+=(-f tests/helm/ci.yaml); fi
  if [[ "$env" == staging ]]; then args+=(--set clickhouse.backup.enabled=true --set clickhouse.backup.bucket=test-bucket); fi
  helm lint --strict "$chart" "${args[@]}"
  helm template uzip "$chart" -n "uzip-$env" "${args[@]}" > "$work/$env.yaml"
  if [[ "$env" != local ]]; then
    test "$(grep -Ec 'image: .*uzip-[a-z-]+@sha256:' "$work/$env.yaml")" -eq 6
    ! grep -q 'secretRef:' "$work/$env.yaml" || { echo "Do not expose the entire Secret" >&2; exit 1; }
  fi
done

reject() {
  if helm template uzip "$chart" "$@" >/dev/null 2>&1; then
    echo "Unsafe chart configuration accepted: $*" >&2
    exit 1
  fi
}
reject -f "$chart/values-production.yaml" --set config.devAuth=true -f tests/helm/ci.yaml
reject -f "$chart/values-local.yaml" --set ingress.enabled=true
reject -f "$chart/values-production.yaml" -f tests/helm/ci.yaml --set global.imageDigests.redirect=latest
reject -f "$chart/values-production.yaml" -f tests/helm/ci.yaml --set global.imageDigests.control-api=null

for env in staging production; do
  kubectl kustomize "deploy/argocd/$env" > "$work/argo-$env.yaml"
  grep -Fq "deploy/argocd/releases/$env.json" "$work/argo-$env.yaml"
  test "$(grep -c 'path: deploy/argocd/releases/' "$work/argo-$env.yaml")" -eq 1
done

# The custom resources belong to external controllers. Validate their CRDs
# with the registry in addition to the native Kubernetes schemas.
kubeconform -strict -summary -kubernetes-version 1.36.0 \
  -schema-location default \
  -schema-location 'https://raw.githubusercontent.com/datreeio/CRDs-catalog/main/{{.Group}}/{{.ResourceKind}}_{{.ResourceAPIVersion}}.json' \
  "$work"/*.yaml deploy/argocd/base/applications.yaml
