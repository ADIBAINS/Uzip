#!/usr/bin/env bash
# Run against an explicitly selected local Kind cluster only.
set -euo pipefail
cluster=${KIND_CLUSTER_NAME:-uzip}
namespace=${UZIP_NAMESPACE:-uzip}
work=$(mktemp -d)
pids=()
cleanup() {
  for pid in "${pids[@]}"; do kill "$pid" 2>/dev/null || true; done
  wait || true
  rm -f "$work"/*.log "$work/config"
  rmdir "$work"
}
trap cleanup EXIT
kind get kubeconfig --name "$cluster" > "$work/config"
export KUBECONFIG="$work/config"

forward() {
  local name=$1 service=$2 port=$3 log="$work/$1.log" local_port
  kubectl -n "$namespace" port-forward --address 127.0.0.1 "svc/uzip-$service" ":$port" >"$log" 2>&1 &
  pids+=("$!")
  for _ in {1..100}; do
    local_port=$(sed -nE 's/^Forwarding from 127.0.0.1:([0-9]+) .*/\1/p' "$log" | head -1)
    if [[ -n "$local_port" ]]; then
      export "UZIP_${name}_PORT=$local_port"
      return
    fi
    sleep 0.1
  done
  cat "$log" >&2
  exit 1
}
forward DASHBOARD dashboard 80
forward ANALYTICS analytics-api 80
forward CONTROL control-api 80
forward REDIRECT redirect 80
forward PROCESSOR event-processor 80
if [[ ${UZIP_CHECK_TELEMETRY:-true} == true ]]; then
  forward PROMETHEUS prometheus 9090
  forward JAEGER jaeger 16686
  forward GRAFANA grafana 3000
fi
python3 scripts/smoke.py
