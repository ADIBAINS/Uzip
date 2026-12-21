# syntax=docker/dockerfile:1
FROM golang:1.26.12-alpine@sha256:4d2cf55d41880773be5cf6ad35fbdd53d3555d44e476a7892594482eac973bbe AS backend
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download && go mod verify
COPY cmd ./cmd
COPY internal ./internal
RUN --mount=type=cache,target=/root/.cache/go-build CGO_ENABLED=0 go build -mod=readonly -buildvcs=false -trimpath -ldflags="-s -w" -o /out/ \
    ./cmd/control-api ./cmd/redirect ./cmd/analytics-api ./cmd/render-gateway

FROM node:24-alpine@sha256:deb5d6677935319519001805859a80efb24b45a7e9e291f574809f3b938eba6f AS dashboard
WORKDIR /app
COPY web/package.json web/package-lock.json ./
RUN --mount=type=cache,target=/root/.npm npm ci --no-fund --no-audit
COPY web/ ./
ENV NEXT_TELEMETRY_DISABLED=1
RUN --mount=type=cache,target=/app/.next/cache npm run build

FROM alpine:3.25@sha256:deacde40308b959536d03736c06b3d40e090189155a25fe244ec5c606cf9dc2e AS sample
RUN apk add --no-cache python3
COPY scripts/seed-demo.py /scripts/seed-demo.py
RUN python3 /scripts/seed-demo.py --render /sample

# Keep the Node runtime on the builder's musl ABI without shipping npm or Yarn.
FROM alpine:3.25@sha256:deacde40308b959536d03736c06b3d40e090189155a25fe244ec5c606cf9dc2e
RUN apk upgrade --no-cache && apk add --no-cache bash tini ca-certificates libstdc++
COPY --from=dashboard /usr/local/bin/node /usr/local/bin/node
WORKDIR /app
COPY --from=backend /out/ /usr/local/bin/
COPY --from=dashboard /app/.next/standalone ./
COPY --from=dashboard /app/.next/static ./.next/static
COPY migrations/postgres/001_initial.sql migrations/postgres/004_link_notifications.sql \
    migrations/postgres/005_api_key_auth.sql migrations/postgres/006_activity.sql deploy/render/schema.sql /migrations/
COPY --from=sample /sample/ /migrations/
COPY deploy/render/demo.sql /migrations/
COPY deploy/render/start.sh /usr/local/bin/uzip-start
ENV NODE_ENV=production \
    NEXT_TELEMETRY_DISABLED=1 \
    UZIP_MIGRATION_DIR=/migrations \
    GOMEMLIMIT=48MiB
USER 65532:65532
EXPOSE 10000
ENTRYPOINT ["/sbin/tini", "--", "/bin/bash", "/usr/local/bin/uzip-start"]
