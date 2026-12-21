#!/usr/bin/env bash
# Runs only in the protected deployment job. Credentials stay in the runner.
set -euo pipefail
: "${TARGET:?}" "${REVISION:?}" "${ARGOCD_SERVER:?}" "${ARGOCD_AUTH_TOKEN:?}" "${REGISTRY:?}"
[[ "$TARGET" =~ ^(staging|production)$ && "$REVISION" =~ ^[0-9a-f]{40}$ ]]
[[ "$ARGOCD_SERVER" == https://* && "$REGISTRY" =~ ^[0-9]{12}\.dkr\.ecr\.[a-z0-9-]+\.amazonaws\.com$ ]]
dir=deploy/argocd/releases
file="$dir/$TARGET.json"
root="$RUNNER_TEMP/desired"
git config user.name 'uzip-release[bot]'
git config user.email 'uzip-release[bot]@users.noreply.github.com'
if git ls-remote --exit-code --heads origin gitops >/dev/null; then
  git fetch --no-tags origin refs/heads/gitops:refs/remotes/origin/gitops
  git worktree add -b gitops "$root" origin/gitops
else
  git worktree add -b gitops "$root" HEAD
fi
mkdir -p "$root/$dir" "$root/deploy/argocd/verified"
if [[ "$TARGET" == staging ]]; then
  digests=$(jq -s 'add' "$RUNNER_TEMP"/digests/*.json)
else
  # The production job can promote only the current, healthy staging manifest.
  cmp "$root/$dir/staging.json" "$root/deploy/argocd/verified/staging.json"
  digests=$(jq -ce --arg rev "$REVISION" --arg registry "$REGISTRY" \
    'select(.revision==$rev and .overrides.global.imageRegistry==$registry) | .overrides.global.imageDigests' "$root/$dir/staging.json")
fi
jq -e 'keys==["analytics-api","control-api","dashboard","event-processor","redirect","topic-init"] and all(.[];test("^sha256:[a-f0-9]{64}$"))' <<< "$digests" >/dev/null
# Only public Terraform outputs are accepted. No connection strings or tokens.
jq -en --argjson site "$UZIP_SITE" --arg env "$TARGET" --arg registry "$REGISTRY" \
  --argjson images "$digests" --arg rev "$REVISION" '
  {environment:$env,revision:$rev,overrides:{
    global:{imageRegistry:$registry,imageDigests:$images},
    awsRegion:$site.region,serviceAccountRoleArn:$site.workload_role_arn,
    secretReaderRoleArn:$site.secret_reader_role_arn,
    config:{
      cognitoIssuer:$site.cognito_issuer,cognitoAudience:$site.cognito_client_id,cognitoDomain:$site.cognito_domain,
      redirectBaseURL:("https://"+$site.domains.redirect),dashboardOrigin:("https://"+$site.domains.dashboard),
      allowedOrigins:("https://"+$site.domains.dashboard),otelEndpoint:$site.otel_endpoint
    },
    monitoring:{serviceMonitor:($site.prometheus_operator // false),prometheusRule:($site.prometheus_operator // false)},
    ingress:{certificateArn:$site.certificate_arn,wafACLArn:$site.waf_acl_arn,hosts:{
      dashboard:$site.domains.dashboard,redirect:$site.domains.redirect,
      "control-api":$site.domains.api,"analytics-api":$site.domains.analytics
    }}
  }} | select(all(..|scalars; . != "") and ([..|nulls]|length)==0)' > "$root/$file"
jq '.overrides' "$root/$file" > "$RUNNER_TEMP/overrides.json"
git archive "$REVISION" deploy/helm/uzip | tar -x -C "$RUNNER_TEMP"
chart="$RUNNER_TEMP/deploy/helm/uzip"
helm template "uzip-$TARGET" "$chart" -n "uzip-$TARGET" -f "$chart/values-$TARGET.yaml" -f "$RUNNER_TEMP/overrides.json" >/dev/null

publish() {
  git -C "$root" add -- "$1"
  if ! git -C "$root" diff --cached --quiet; then
    git -C "$root" commit -m "$2 $TARGET $REVISION"
    git push origin refs/heads/gitops:refs/heads/gitops
  fi
}
publish "$file" "Deploy"
for _ in {1..80}; do
  if curl --fail --silent --show-error --max-time 10 -H "Authorization: Bearer $ARGOCD_AUTH_TOKEN" \
    "${ARGOCD_SERVER%/}/api/v1/applications/uzip-$TARGET?refresh=normal" |
    jq -e --arg rev "$REVISION" --slurpfile expected "$RUNNER_TEMP/overrides.json" '
      .spec.source.targetRevision==$rev and
      (.spec.source.helm.values | fromjson)==$expected[0] and
      (.status.sync.comparedTo.source.helm.values | fromjson)==$expected[0] and
      .status.sync.revision==$rev and .status.sync.status=="Synced" and
      .status.health.status=="Healthy" and .status.operationState.phase=="Succeeded" and
      .status.operationState.syncResult.revision==$rev and
      ([.status.operationState.syncResult.resources[]? | select(.hookType=="PostSync" and .hookPhase=="Succeeded")] | length)>0
    ' >/dev/null; then
    cp "$root/$file" "$root/deploy/argocd/verified/$TARGET.json"
    publish "deploy/argocd/verified/$TARGET.json" "Verify"
    echo "Argo CD verified $TARGET at $REVISION" >> "$GITHUB_STEP_SUMMARY"
    exit 0
  fi
  sleep 10
done
echo "Argo CD did not confirm a healthy sync. Inspect uzip-$TARGET before promotion." >&2
exit 1
