# Deploy and operate Uzip

Use `make kind` for a local Kubernetes installation. The [local profile](helm/uzip/values-local.yaml) includes ephemeral data stores, development authentication and anonymous monitoring. It disables ingress. To use the dashboard, stop any conflicting port forwards or Compose services, then run

```sh
export KUBECONFIG="$(mktemp)"
kind get kubeconfig --name uzip > "$KUBECONFIG"
kubectl -n uzip port-forward svc/uzip-redirect 8081:80 &
kubectl -n uzip port-forward svc/uzip-dashboard 3000:80
```

## AWS setup

EKS nodes, NAT, MSK, RDS, Redis, load balancers and storage incur charges. Keep `allow_expensive_stack = false` until you have reviewed costs. Budget notifications do not cap spending. A push to main does not provision infrastructure.

1. Bootstrap [encrypted remote state](../infra/bootstrap) once. Configure the [S3 backend](../infra/terraform/backend.tf.example) in an ignored backend.tf per deployment checkout. Use distinct state keys, domains, clusters and GitHub environments for staging and production. Keep plans, state and secrets private.
2. Review [Terraform variables](../infra/terraform/variables.tf). Use project `uzip`, the exact GitHub repository name, Route 53 domain and zone ID, region, alert email, budget and OTLP endpoint. Both clusters use one ECR registry. Set `manage_release_resources=true` on the first stack and false on the other. Import existing shared resources before applying. Staging uses retained encrypted gp3 storage. Production needs a managed ClickHouse native TLS endpoint including port 9440, credentials and backups.
3. Run `terraform init`, `terraform plan -var-file=ENV.tfvars -out=reviewed.tfplan` and, after review, `terraform apply reviewed.tfplan` under infra/terraform. Confirm the SNS subscription. Check ALB, ExternalDNS, External Secrets v1, network policies, Metrics Server and staging EBS CSI. Limit trusted proxy traffic to the ingress path.
4. Install Argo CD in namespace `argocd` on each cluster. Authorize read access to the repository, updating URLs in [the base](argocd/base/applications.yaml) for forks. Check `kubectl config current-context`. From the repo root, apply only the matching overlay with `kubectl apply -k deploy/argocd/staging` or `kubectl apply -k deploy/argocd/production`. The first staging release creates the gitops branch.
5. In the monitoring namespace, send [collector](helm/uzip/files/collector.yaml) traces to Jaeger using your TLS and retention settings. Set `prometheus_operator=true` when ServiceMonitor and PrometheusRule CRDs are present. Discover Uzip namespaces, route [alerts](helm/uzip/files/rules.yaml) to Alertmanager and enable exemplars. Provision [Grafana](helm/uzip/files/grafana) with UIDs `uzip-prometheus` and `uzip-jaeger` and dashboard discovery by `grafana_dashboard=1`. Restrict access to telemetry.

## Release settings

Protect main and gitops. Require the CI gate on main and allow the release workflow to update gitops. Limit both GitHub environments to main and require production approval.

| Scope | GitHub Actions settings |
| --- | --- |
| Repository variables | `AWS_REGION`, `AWS_ACCOUNT_ID`, `AWS_RELEASE_ROLE_ARN` from github_actions_role_arn and optional `ARGOCD_RUNNER` for private connectivity |
| Each environment | `UZIP_SITE` from only `terraform output -json uzip_site`, HTTPS `ARGOCD_SERVER` and a read-only application token in the secret `ARGOCD_AUTH_TOKEN` |
| Staging load tests | `REDIRECT_DOMAIN` as a hostname and an existing staging alias |
| Production restore drill | `AWS_RESTORE_ROLE_ARN`, `RDS_IDENTIFIER`, `DB_SUBNET_GROUP`, `DATA_SECURITY_GROUP_ID` and `APPLICATION_SECRET_ID` from the corresponding outputs |

After successful main CI, run [Release](../.github/workflows/release.yaml) for staging. The workflow publishes and scans six images, records digests in gitops and waits for Argo CD to report the exact revision, healthy sync and a successful PostSync job. Check staging traffic and authentication. To promote, select production and enter the verified 40-character staging SHA. The workflow reuses the same digests.

For the first tenant, create the PostgreSQL tenant and assign its UUID and role through the administrator-controlled Cognito attributes `custom:tenant_id` and `custom:role`. Use owner, admin or member. Set `DEV_AUTH=false` and register the dashboard origin for logout and its `/auth/callback` path for login. Rotate credentials in Secrets Manager, confirm ExternalSecret reconciliation and roll affected pods.

## Recovery

- Inspect pods, jobs, events and ingress in `uzip-staging` or `uzip-production`. Check the matching Argo CD Application, secret synchronization, SQL migrations and topic jobs before retrying a sync.
- Use the structured log's `trace_id` in Jaeger. For slow redirects, check cache latency and database headroom. A 409 on edit requires a refresh. A 503 after saving means cache confirmation failed. Read back the persisted link before retrying.
- For delayed analytics check Kafka lag and ClickHouse insert errors. Replay repaired dead letters in small batches with original event IDs. Dropped events that never reached Kafka cannot be replayed.
- To roll back, verify the prior digests and schema compatibility. In a gitops checkout restore only `deploy/argocd/releases/ENV.json` from the last healthy commit and publish a reviewed change. Leave verification markers to the workflow. Confirm the revision, sync, hooks, latency and errors. Git does not reverse database changes.
- Use a private Linux runner with AWS CLI, jq and psql for the [RDS drill](../.github/workflows/rds-restore-drill.yaml). Confirm temporary instance deletion even on failure. Restore ClickHouse into an isolated target and compare daily totals. Keep previous release digests available throughout the rollback window.
