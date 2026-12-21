# Uzip

[![CI](https://github.com/ADIBAINS/Uzip/actions/workflows/ci.yaml/badge.svg?branch=main)](https://github.com/ADIBAINS/Uzip/actions/workflows/ci.yaml)

Uzip is a multi-tenant URL shortener with campaign analytics. Create and edit short links, share QR codes, track human visits by source and device, and export daily traffic as CSV. Workspace admins can manage API keys and review changes in the activity log.

## Run locally

With Docker Compose v2, Make and Python 3 installed, run

```sh
make demo
```

Open [localhost:3000](http://localhost:3000) and select **Enter demo workspace**. The [seed script](scripts/seed-demo.py) adds 28 campaigns and 100 days of synthetic history to an empty workspace. It leaves existing links and events alone. Run `make down` to stop the stack and keep the data.

Compose binds to loopback and enables development authentication. Keep it private. For alternate ports use `docker compose --env-file .env.coexist.example up -d --build`, then `make seed` and open [localhost:3700](http://localhost:3700).

## How it works

The Next.js dashboard calls a same-origin [GraphQL gateway](web/app/server/graphql.ts). The Go control API stores tenant-scoped links in PostgreSQL with row-level security. Redis caches redirects and dashboard sessions. The redirect service publishes clicks asynchronously through Kafka to an event processor. The analytics API queries ClickHouse. See the [REST API](api/openapi.yaml) for endpoints and permissions.

| Service | Local address |
| --- | --- |
| Control, redirect, processor and analytics | [8080](http://localhost:8080/ready) · [8081](http://localhost:8081/ready) · [8082](http://localhost:8082/ready) · [8083](http://localhost:8083/ready) |
| Monitoring | [Grafana](http://localhost:3001) · [Prometheus](http://localhost:9090/targets) · [Jaeger](http://localhost:16686) |

Run `curl -i http://localhost:8081/kube-workshop` to generate a live trace. OpenTelemetry carries the request context across Kafka. Grafana links latency exemplars to Jaeger. Historical demo events only populate product analytics.

## Development

Use the Go version in [go.mod](go.mod) and Node 26. See [.env.example](.env.example) for host connections. To develop the dashboard separately, stop its Compose container and run `make web-install web-dev`.

| Command | Purpose |
| --- | --- |
| `make dev` | Start Compose in the foreground without loading demo data |
| `make web-install verify` | Install locked dependencies, run Go race tests and vet, type-check and build |
| `make integration` | Test tenant isolation, keys, caching and notifications in disposable PostgreSQL and Redis |
| `make smoke` | Exercise the running local stack, including metrics and traces |
| `make web-e2e` | Run desktop and mobile flows after installing Playwright Chromium in web |
| `make platform` | Validate Helm, Kubernetes, Argo CD and alerts with Helm, kubectl, kubeconform and promtool |
| `make kind kind-smoke` | Build all six images and exercise a dedicated ephemeral Kind cluster |

Smoke and browser tests create records. Use disposable workspaces. Run `bash scripts/sync-migrations.sh` after editing SQL migrations.

[CI](.github/workflows/ci.yaml) builds, scans and exercises the stack on pull requests and pushes to main. [Releases](.github/workflows/release.yaml) are manual. Read the [deployment guide](deploy/README.md) before using the paid AWS stack.

[MIT License](LICENSE)
