# Operations runbook

## First response

Check the application revision, affected tenants, request rate, p95 and 5xx ratio before scaling or reverting. Separate a broken redirect from a delayed analytics event. Use the relevant namespace and cluster context.

```bash
ns=uzip-staging
kubectl -n "$ns" get pods,jobs,hpa,ingress
kubectl -n "$ns" get events --sort-by=.lastTimestamp | tail -30
kubectl -n "$ns" logs -l app.kubernetes.io/name=redirect --since=15m --prefix
kubectl -n argocd get application "$ns" -o yaml
```

For local incidents use `docker compose ps -a` and `docker compose logs --since 10m redirect event-processor otel-collector`. Each Go service exposes `/live`, `/ready` and `/metrics`. Keep these endpoints off the public ingress. Readiness failures require checking dependencies and logs. Restart loops warrant inspection of the previous container logs and limits.

## Follow a request

1. Open [Grafana](http://localhost:3001) and narrow the time range. Inspect request rate, 5xx errors, latency, cache outcomes and delivery errors. Compare the same period in [Prometheus](http://localhost:9090/alerts).
2. Generate a live GET against an active short link. Seeded rows bypass Kafka. They produce historical product data only.
3. Follow a latency exemplar or copy the structured log's `trace_id` into [Jaeger](http://localhost:16686). Check redirect resolution, publication and the consumer's insert. A trace can be absent when sampled out. Local Compose defaults to full sampling and supports `UZIP_TRACE_RATIO`.
4. Missing data across all services points to [Prometheus targets](http://localhost:9090/targets), ServiceMonitor discovery, the namespace network policy or collector errors. The collector needs a reachable Jaeger OTLP endpoint. The Grafana data source uses the Jaeger query endpoint.

## Alerts and mitigation

| Symptom | First actions |
| --- | --- |
| Unavailable or missing services | Inspect endpoints, ready pods, rollout events and scrape labels. Check failures in secret synchronization and migration jobs. |
| Redirect p95 above 50 ms or elevated 5xx | Compare Redis and PostgreSQL latency and connection counts. Cache failure increases database load. Verify database headroom before adding replicas. |
| Edit conflict or propagation error | A 409 means the saved link changed or was archived. Reload before editing. A 503 after a saved edit means Redis confirmation failed. Check the persisted destination and cache expiry before retrying. A client can retain a cached 301. |
| Click loss | Inspect publisher queue pressure, broker reachability, IAM and delivery errors. Redirect responses can succeed while publication fails. A dropped event that never reached Kafka cannot be replayed from it. |
| High event age or consumer errors | Compare Kafka group lag, partitions, ClickHouse insert latency and disk capacity. Scale consumers only up to partition count. Check notification processing separately. |
| Dead letters | Inspect the failure class and fix schema or storage issues. Replay a bounded sample to `clicks.raw.v1` with original `event_id` values. Confirm deduplication and counts before resuming. Protect any raw event data. |

The exact thresholds and durations live in [rules.yaml](../deploy/helm/uzip/files/rules.yaml). Configure Alertmanager receivers in the managed monitoring stack. Local Prometheus evaluates the rules without paging anyone.

## Release recovery

Follow the [release guide](production-readiness.md). If a sync fails, inspect the ExternalSecret, PostgreSQL, ClickHouse and topic jobs, Deployment events and the PostSync smoke job in order. A failed workflow can leave Argo CD reconciling the requested revision.

To roll back, identify the previous healthy manifest for the affected environment on the **gitops** branch. Confirm its six ECR digests still exist and the current schema supports that revision. In a separate checkout of gitops, restore only the desired release file and publish a reviewed commit. For example, after setting `GOOD` to the known-good gitops commit for production, run

```bash
git restore --source="$GOOD" -- deploy/argocd/releases/production.json
git add deploy/argocd/releases/production.json
git commit -m "Restore previous production release"
git push origin gitops
```

Leave verification markers under workflow control. Confirm Argo CD reports the restored source revision, Synced, Healthy and successful hooks. Watch latency, errors, lag and dead letters for 30 minutes. Prefer backward-compatible schema changes and schedule destructive cleanup separately. A Git rollback cannot restore deleted data.

## Backups and drills

Use the protected RDS Restore Drill workflow on a private Linux runner with AWS CLI, jq and psql. It requests a temporary point-in-time restore, counts tenants and links and requests deletion on exit. Confirm the temporary instance disappears even if the run is interrupted. Record recovery time and compare counts to a known baseline. Use the managed ClickHouse provider's restore process in an isolated target and compare representative daily totals. Staging volumes use a Retain policy and may require separate cleanup. A retained disk alone is insufficient for disaster recovery.

Keep database credentials, Terraform plans and state private. After secret rotation check the ExternalSecret status and roll affected workloads so environment variables refresh. Confirm successful reconnection before revoking old credentials.

## Dashboard sessions and notifications

The dashboard calls `POST /api/graphql` on its own origin. The gateway also accepts Cognito bearer tokens for programmatic GraphQL requests when development auth is disabled. Queries include `links`, `link`, `linkStats`, `activity`, `apiKeys`, `notifications`, `analyticsSummary`, `analyticsTimeseries`, and `analyticsBreakdown`. Management mutations include `createLink`, `updateLink`, `archiveLink`, `createAPIKey` and `revokeAPIKey`. See the [GraphQL schema](../web/app/server/graphql.ts).

Set the dashboard's server-side `CONTROL_API_URL`, `ANALYTICS_API_URL`, and `REDIS_URL`. In production, set `DEV_AUTH=false`, `UZIP_DASHBOARD_ORIGIN`, `REDIRECT_BASE_URL`, `COGNITO_DOMAIN` and `COGNITO_AUDIENCE`. Register the origin with `/auth/callback` for login and the bare origin for logout. Set `COGNITO_ISSUER` on the Go APIs. Restart pods after rotating environment-based credentials. Workspace administrators assign the tenant ID and role in Cognito. For local development with a custom host, set `UZIP_DASHBOARD_ORIGIN` to the exact origin used to open the dashboard.

The Notifications page shows successful link creation, declined alias conflicts, milestones at 100 and 1,000 human clicks, and reminders in the 24 hours before an active link expires. Links created after applying migration `004_link_notifications.sql` have creator metadata for these events. The production event processor consumes Kafka in a separate notification group; the Render demo generates milestones from its PostgreSQL click ingestion.

Optional outbound delivery uses `NOTIFICATION_WEBHOOK_URL` (HTTPS) and `NOTIFICATION_WEBHOOK_TOKEN` (bearer authentication). The control service sends a JSON POST with `id`, `tenant_id`, `recipient_id`, `recipient_email` (a verified email or empty), `alias`, `kind`, `created_at`, and applicable `link_id`, `milestone`, or `expires_at`. A delivery provider can route the event to the recipient's configured email, SMS, or push channel. Acknowledge success with a 2xx and deduplicate retried deliveries using the `Idempotency-Key` header. Notifications also appear in the dashboard inbox without a provider.

For direct Novu delivery, set `NOTIFICATION_WEBHOOK_FORMAT=novu` and put the Novu environment key in `NOTIFICATION_WEBHOOK_TOKEN`. Publish the workflows `uzip-link-created`, `uzip-link-creation-failed`, `uzip-link-click-milestone`, and `uzip-link-expiring`. Configure each workflow's email, SMS, or push steps in Novu. Subscribers are keyed by Cognito user ID, and Novu needs a phone number or registered device for SMS or push. The worker sends the notification ID as both the idempotency key and transaction ID. [Novu trigger API](https://docs.novu.co/api-reference/events/trigger-event)
