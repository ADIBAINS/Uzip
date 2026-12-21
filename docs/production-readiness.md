# Delivering Uzip with GitHub Actions and Argo CD

Use [Compose or Kind](../README.md#start-a-workspace) for a local demo. The AWS path creates paid EKS, NAT, MSK, RDS, Redis, storage and ingress resources. Review [the cost guide](aws-100-credit-plan.md) first. Budget notifications do not stop spending. The stack defaults to `allow_expensive_stack = false`. CI validates code without applying Terraform. Publishing to main alone does not release anything to AWS.

## 1. Prepare the environments

Use separate Terraform state keys, clusters, domains and GitHub environments for staging and production. The release workflow assumes both share an ECR registry in the same account and region. Use the default project name `uzip`. Review [all inputs](../infra/terraform/variables.tf) and [versions](../infra/terraform/versions.tf).

1. Bootstrap encrypted state and locking once with [infra/bootstrap](../infra/bootstrap). Copy [backend.tf.example](../infra/terraform/backend.tf.example) to the ignored file `infra/terraform/backend.tf` in each deployment checkout. Set the bucket, region and table from bootstrap outputs. Use distinct keys such as `uzip/staging/terraform.tfstate` and `uzip/production/terraform.tfstate`.
2. Provide variables through protected inputs or ignored tfvars files. Use `environment = "staging"`, `domain_name = "staging.example.com"` and `manage_release_resources = true` for the first stack. Set `github_repository = "ADIBAINS/Uzip"` with the exact GitHub owner and repository spelling. If the GitHub OIDC provider or repositories already exist, reconcile ownership before applying.
3. Use `environment = "production"`, a distinct base domain and `manage_release_resources = false` for the second stack. Supply a TLS-enabled managed ClickHouse native endpoint including port 9440, its user and password. Use provider-managed replication, retention and backups. Staging uses a single ClickHouse StatefulSet with a retained encrypted gp3 volume. Leave its managed endpoint unset.
4. Set the Route 53 hosted zone ID, region, alert email, monthly budget and OTLP/gRPC endpoint in both environments. Review access to the cluster API, workload capacity, backup retention and pricing before explicitly accepting the cost lock. Use `terraform init`, `terraform plan -var-file=ENV.tfvars -out=reviewed.tfplan` and `terraform apply reviewed.tfplan` in the appropriate checkout. Protect plans and state as secrets. Confirm the SNS email subscription.
5. Confirm AWS Load Balancer Controller, ExternalDNS, External Secrets v1, Metrics Server, VPC CNI network policies and staging EBS CSI are ready. DNS hosts use app, api, analytics and u subdomains. ACM and WAF identifiers flow into the ALB ingress. Limit access to pods to the trusted ingress and monitoring paths when trusting forwarded addresses.

## 2. Connect observability

Compose and Kind ship a local Prometheus, Grafana, OpenTelemetry Collector and Jaeger. For managed clusters, run the monitoring services independently in the `monitoring` namespace with authenticated access and durable storage. The bundled profile enables anonymous viewing and is restricted to local use.

- Send traces to `otel_endpoint`, defaulting to `http://otel-collector.monitoring.svc:4317`. Adapt [collector.yaml](../deploy/helm/uzip/files/collector.yaml) to your Jaeger backend, TLS and retention policies. The local example uses plaintext inside the demo network.
- With the Prometheus Operator installed, set `prometheus_operator = true`. Allow discovery of the Uzip namespaces and resources labeled `app.kubernetes.io/instance=uzip-ENV`. The chart supplies a ServiceMonitor, PrometheusRule and dashboard ConfigMap. Enable exemplar storage and configure Alertmanager routing. With standalone Prometheus, scrape the four annotated Go workloads under job `uzip` with service and namespace labels and load [the rules](../deploy/helm/uzip/files/rules.yaml).
- Provision Grafana data sources with UIDs `uzip-prometheus` and `uzip-jaeger`. Use the [provisioning files](../deploy/helm/uzip/files/grafana) or discover ConfigMaps labeled `grafana_dashboard=1`. Keep the request latency exemplar label `trace_id` mapped to Jaeger.

## 3. Bootstrap Argo CD

Install Argo CD in each target cluster. Check the selected context before applying resources. Grant read access to the source repository and the gitops branch. Forks must update both repo URLs in [applications.yaml](../deploy/argocd/applications.yaml).

```bash
kubectl config current-context
helm upgrade --install argocd argo-cd --repo https://argoproj.github.io/argo-helm \
  -n argocd --create-namespace --version 10.20.12 --wait
# Select the matching cluster overlay in each context.
kubectl apply -k deploy/argocd/staging
```

Use `deploy/argocd/production` on the production cluster. Each overlay limits the project destination and generator to its own environment. The base file alone watches both environments on one cluster. The first staging release creates the gitops branch. A generator waiting for that branch has no release to deploy yet.

The ApplicationSet reads `deploy/argocd/releases/ENV.json` from gitops, then fetches the Helm chart at the source SHA recorded in that file. Sync waves establish identities and secret references, start dependencies, run SQL and Kafka jobs, roll out applications and configure ingress. A PostSync Job checks readiness and unauthenticated access. Automated sync prunes removed resources and repairs drift. The HPA owns replicas.

## 4. Configure GitHub

Protect main and the gitops branch. Permit the release workflow to update gitops, restrict other writers, and require CI's gate on main. Restrict deployments to main in the GitHub environments and require production reviewers. Allow the deploy job to write repository contents. Configure these settings without putting credentials in manifests.

| Scope | Setting | Source |
| --- | --- | --- |
| Repository variable | `AWS_REGION`, `AWS_ACCOUNT_ID` | Shared ECR region and 12-digit account |
| Repository variable | `AWS_RELEASE_ROLE_ARN` | Owning stack's `github_actions_role_arn` output |
| Repository variable | `ARGOCD_RUNNER` | Optional runner label for private Argo CD connectivity, default ubuntu-latest |
| Each environment variable | `UZIP_SITE` | Only the result of `terraform output -json uzip_site` in that environment |
| Each environment variable | `ARGOCD_SERVER` | Argo CD HTTPS base URL reachable by the deploy runner |
| Each environment secret | `ARGOCD_AUTH_TOKEN` | Read-only access to get the matching Uzip Application |
| Staging variable | `REDIRECT_DOMAIN` | Hostname from `application_domains.redirect`, without a scheme |
| Production variables | `AWS_RESTORE_ROLE_ARN`, `RDS_IDENTIFIER`, `DB_SUBNET_GROUP` | Outputs `restore_drill_role_arn`, `rds_identifier`, `db_subnet_group` |
| Production variables | `DATA_SECURITY_GROUP_ID`, `APPLICATION_SECRET_ID` | Outputs `data_security_group_id`, `application_secret_arn` |

The release manifest is public repository configuration. Never paste a full Terraform output dump, database URL or secret into UZIP_SITE. The AWS publisher trusts the main ref and can publish to the six Uzip repositories. The restore role trusts the protected production environment. External Secrets reads the environment's application secret with its own service account. Application pods receive only their required keys.

## 5. Release and promote

1. Wait for successful push CI on main. In [Release](../.github/workflows/release.yaml), choose main and staging. The workflow builds six linux/amd64 images with provenance and SBOMs, publishes unique immutable ECR tags, scans each digest and renders the chart before committing the manifest.
2. Argo CD must report the expected SHA, Helm values, Synced, Healthy and a successful PostSync hook. The deploy job then records the verified manifest. A timeout leaves the desired revision in Git. Investigate before retrying or rolling back.
3. For the first workspace, create a tenant in PostgreSQL using the administrative connection, record its UUID, then assign that UUID to the Cognito user's `custom:tenant_id` and grant the appropriate `custom:role` of owner, admin or member. Keep those attributes administrator-controlled. Log in through the registered dashboard callback and check the workspace.
4. Inspect staging traffic, error rates, consumer delay, dead letters and tenant boundaries. The optional Staging Load Test workflow accepts an existing alias. Use redirect mode for normal traffic and throttle mode to exercise rate limits.
5. Choose production and supply the full 40-character staged source SHA. Production requires the current staging manifest to match the verified copy byte for byte. It promotes the same six digests with production settings. Review and approve the GitHub environment deployment, then follow the [runbook](runbook.md).

Keep previously deployed digests available for rollback. The registry lifecycle currently expires older images. Review retention against release frequency before relying on long rollback windows.
