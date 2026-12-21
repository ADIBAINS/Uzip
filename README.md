# Uzip

[![CI](https://github.com/ADIBAINS/Uzip/actions/workflows/ci.yaml/badge.svg?branch=main)](https://github.com/ADIBAINS/Uzip/actions/workflows/ci.yaml)

Uzip is a multi-tenant short-link manager. Create a campaign, share a link or QR code, and see how human traffic changes by day, source, country and device. Follow individual requests through the redirect service, Kafka and ClickHouse in Jaeger.

## Start a workspace

Install Docker with Compose v2, Make and Python 3. Run this from the repository root.

```bash
make demo
```

Open [the dashboard](http://localhost:3000) and select **Enter demo workspace**. The [seed script](scripts/seed-demo.py) fills an empty demo tenant with 28 DevOps campaigns spanning 100 days. It generates repeat visitors, weekday traffic, bot events, milestones, edits, expired links and archives. All activity is synthetic. Existing links or events cause the loader to skip the import.

Try [the workshop link](http://localhost:8081/kube-workshop) or create your own. Open **Links**, choose a link's analytics, compare date ranges and export a CSV. Owners and admins can change destinations, expiry and redirect type, archive links, issue and revoke API keys, and review workspace activity.

| Local service | What to look for |
| --- | --- |
| [Dashboard](http://localhost:3000) | Workspace, links, analytics, notifications and administration |
| [Control API](http://localhost:8080/ready) | Link lifecycle, keys, sessions and activity |
| [Redirect](http://localhost:8081/ready) | Cache-first alias resolution and click publication |
| [Event processor](http://localhost:8082/ready) | Click enrichment, storage and notification milestones |
| [Analytics API](http://localhost:8083/ready) | Totals, time series and breakdowns |
| [Grafana](http://localhost:3001) | Request rate, latency, errors, cache and event pipeline |
| [Prometheus](http://localhost:9090/targets) | Scrape targets, recording rules and alerts |
| [Jaeger](http://localhost:16686) | Search for the redirect service and inspect a live trace |

The imported history populates the product analytics. Grafana and Jaeger show live system activity. To generate a redirect without visiting the destination, run `curl -i http://localhost:8081/kube-workshop`.

Compose binds published ports to loopback and enables development headers. Keep it private. Use `make down` to stop services and retain volumes. If ports conflict, run `docker compose --env-file .env.coexist.example up -d --build`, then `make seed` and open [port 3700](http://localhost:3700).

## Architecture

```mermaid
flowchart LR
    Browser --> Web[Next.js + GraphQL]
    Web --> Control[Control API]
    Web --> Analytics[Analytics API]
    Web --> Redis[(Redis)]
    Control --> PG[(PostgreSQL + RLS)]
    Control --> Redis
    Visitor --> Redirect[Redirect]
    Redirect --> Redis
    Redirect --> PG
    Redirect --> Kafka[Redpanda / MSK]
    Kafka --> Processor[Event processor]
    Processor --> CH[(ClickHouse)]
    Processor --> PG
    Analytics --> CH
    Analytics --> PG
    Control & Analytics & Redirect & Processor --> Collector[OpenTelemetry Collector]
    Collector --> Jaeger
    Prometheus --> Control & Analytics & Redirect & Processor
    Grafana --> Prometheus & Jaeger
```

- **Access** uses Cognito authorization code with PKCE and Redis-backed dashboard sessions. The browser receives an opaque HttpOnly cookie. Production validates JWTs and uses tenant-scoped transactions with PostgreSQL row-level security. API keys are shown once and stored as hashes.
- **Link edits** compare the last observed `updated_at` before writing. A stale edit returns 409. Management changes and audit records commit together. Versioned Redis updates protect redirects against stale cache fills.
- **Traffic** goes through a bounded asynchronous publisher. The processor filters bot traffic from human analytics, derives visitor identifiers, strips source IPs before storage and routes failed records to a dead-letter topic. Publication failures are counted separately from redirect responses.
- **Instrumentation** uses route templates for metrics, structured logs with trace IDs, Prometheus exemplars and OpenTelemetry context propagated across Kafka. Compose and Helm share [dashboard, collector and alert definitions](deploy/helm/uzip/files).

See the [REST contract](docs/openapi.yaml), [GraphQL schema](web/app/server/graphql.ts) and [operations runbook](docs/runbook.md).

## Development

Use the Go toolchain in [go.mod](go.mod) and Node 24 for host development. [Environment examples](.env.example) describe host connections. Compose sets its own container addresses. To run Next.js separately, start the stack, stop the dashboard container and run `make web-install web-dev`. This target defaults to development auth.

| Command | Purpose |
| --- | --- |
| `make dev` | Run Compose in the foreground without importing campaigns |
| `make web-install verify` | Install locked packages, run race tests and vet, compile Go and build the dashboard |
| `make integration` | Exercise PostgreSQL and Redis in a disposable Compose project |
| `make smoke` | Exercise a running local stack, including tracing and metrics |
| `make web-e2e` | Exercise desktop and mobile flows after installing Playwright Chromium in web |
| `make images` | Build and tag the six Uzip runtime images locally |
| `make platform` | Check migrations, Helm, Kubernetes schemas and alerts with Helm, kubectl, kubeconform and promtool |
| `make kind` | Build, load and install the stack in a dedicated Kind cluster and run Helm tests |
| `make kind-smoke` | Exercise Kind through temporary loopback port forwards |

Smoke and browser tests create records. Use disposable workspaces. After SQL edits run `bash scripts/sync-migrations.sh` to update the chart. The [Kind profile](deploy/helm/uzip/values-local.yaml) includes ephemeral data services and monitoring, requires Docker, Kind, kubectl and Helm, and uses a private kubeconfig. Stop Compose before forwarding the same ports.

```bash
make kind
export KUBECONFIG="$(mktemp)"
kind get kubeconfig --name uzip > "$KUBECONFIG"
kubectl -n uzip port-forward svc/uzip-dashboard 3000:80
# In another terminal using the same kubeconfig, forward svc/uzip-redirect 8081:80
```

## Delivery

The Go and Next.js multi-stage builds use pinned base images, BuildKit caches and non-root distroless runtimes. The dashboard ships the standalone server and static assets. Runtime settings allow a single image digest to move between environments.

1. [CI](.github/workflows/ci.yaml) checks Go, the dashboard, isolated integrations, Terraform, Helm, Argo CD, telemetry and dependencies. It builds and scans six images, exports CycloneDX inventories and exercises those images in Compose and Kind. Weekly runs focus on security. Use the final `gate` job for branch protection.
2. [Release](.github/workflows/release.yaml) runs manually from main after successful push CI. Staging publishes immutable images to ECR via AWS OIDC, scans their digests and commits a release manifest to the `gitops` branch.
3. [Argo CD](deploy/argocd/applications.yaml) renders [Helm](deploy/helm/uzip) from the exact source revision. The workflow waits for sync, health and the post-sync smoke job. Production reuses the verified staging digests.

A push to main does not deploy infrastructure. The optional AWS stack creates paid resources and has a cost acknowledgement lock. Read the [cost guide](docs/aws-100-credit-plan.md) and [deployment guide](docs/production-readiness.md) before provisioning.

## License

Released under the [MIT License](LICENSE).
