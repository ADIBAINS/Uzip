.PHONY: dev demo seed down images kind kind-smoke smoke platform integration \
        test vet build fmt web-install web-dev web-build web-e2e verify

dev:
	docker compose up --build

demo:
	docker compose up --build -d
	python3 scripts/seed-demo.py

seed:
	python3 scripts/seed-demo.py

down:
	docker compose down

images:
	bash scripts/build-images.sh

kind:
	export UZIP_IMAGE_TAG="$${UZIP_IMAGE_TAG:-$$(date +%s)}" && \
		bash scripts/build-images.sh && bash scripts/kind-deploy.sh

kind-smoke:
	bash scripts/kind-smoke.sh

smoke:
	python3 scripts/smoke.py

platform:
	bash scripts/validate-chart.sh
	promtool test rules observability/rules.test.yml

integration:
	bash scripts/test-integration.sh

test:
	go test -race ./...

vet:
	go vet ./...

build:
	go build ./cmd/...

fmt:
	gofmt -w cmd internal

web-install:
	cd web && npm ci

web-dev:
	cd web && DEV_AUTH="$${DEV_AUTH:-true}" npm run dev

web-build:
	cd web && npm run lint && npm run build

web-e2e:
	cd web && npm run test:e2e

verify: test vet build web-build
