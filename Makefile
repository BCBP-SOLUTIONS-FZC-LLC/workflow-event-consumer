SHELL := /bin/bash

ifneq ($(wildcard .env),)
  include .env
  export
endif

GOLANGCI_VERSION    := v2.16.0
GOVULNCHECK_VERSION := v1.11.0
HADOLINT_VERSION    := v2.12.0
TRIVY_VERSION       := 0.71.2
KUBECONFORM_VERSION := 0.8.0
ACTIONLINT_VERSION  := v1.7.12
GOARCHLINT_VERSION  := v1.15.0
OASDIFF_VERSION     := v1.32.1

TESTCONTAINERS_FLOCI_IMAGE := floci/floci:2.6.0-compat

TOOLS_DIR    := .tools
BIN_DIR      := bin
COVERAGE_DIR := .coverage
MODULE       := github.com/BCBP-SOLUTIONS-FZC-LLC/workflow-events-consumer

GOLANGCI    := $(TOOLS_DIR)/golangci-lint
GOVULNCHECK := $(TOOLS_DIR)/govulncheck
GOARCHLINT  := $(TOOLS_DIR)/go-arch-lint
HADOLINT    := $(TOOLS_DIR)/hadolint
TRIVY       := $(TOOLS_DIR)/trivy
KUBECONFORM := $(TOOLS_DIR)/kubeconform
ACTIONLINT  := $(TOOLS_DIR)/actionlint
OASDIFF     := $(TOOLS_DIR)/oasdiff
HELM        ?= helm

BUILD_VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo "dev")
LDFLAGS       := -X main.version=$(BUILD_VERSION)

COVER_PROFILE   := $(COVERAGE_DIR)/coverage.out
COVER_HTML      := $(COVERAGE_DIR)/coverage.html
COVER_THRESHOLD := 97
# Per-package floors; a package not listed must meet COVER_THRESHOLD.
# cmd/event-consumer: main, the logger-failure branch of run and the health-server shutdown error.
# internal/observability: the platform-events error and warning branches of InitTelemetry (process-global).
COVER_PKG_FLOORS := cmd/event-consumer:94 internal/observability:93
PROMTOOL_IMAGE  ?= prom/prometheus:v3.15.0
COVER_PKGS      := ./internal/...,./cmd/event-consumer

.PHONY: contract-check contract-check-test metrics-lint metrics-inventory helm-lint helm-test lint-workflows pin-base-images all tools tools-integration setup install-hooks build test test-integration test-ci \
        merge-coverage cover cover-func cover-html cover-check cover-gate cover-gate-pkg alerts-test fuzz \
        tidy fmt-check fix check lint lint-fix arch-lint platform-guards vuln \
        docker-build docker-build-mock-downstream docker-lint docker-trivy docker-check \
        clean help

all: build

## setup: Copy .env.example -> .env (if missing) and install git hooks
setup:
	@[ -f .env ] || cp .env.example .env
	@$(MAKE) install-hooks

## install-hooks: Install .githooks/pre-commit and pre-push into .git/hooks
install-hooks:
	@mkdir -p .git/hooks
	@for hook in pre-commit pre-push; do \
		cp .githooks/$$hook .git/hooks/$$hook && chmod +x .git/hooks/$$hook; \
	done
	@echo "✓ Installed git hooks (pre-commit, pre-push)"

## tools: Install dev tooling into .tools/
tools:
	@mkdir -p $(TOOLS_DIR)
	@curl -sSfL https://raw.githubusercontent.com/golangci/golangci-lint/HEAD/install.sh \
		| sh -s -- -b $(PWD)/$(TOOLS_DIR) $(GOLANGCI_VERSION)
	GOBIN=$(PWD)/$(TOOLS_DIR) go install golang.org/x/vuln/cmd/govulncheck@$(GOVULNCHECK_VERSION)
	GOBIN=$(PWD)/$(TOOLS_DIR) go install github.com/fe3dback/go-arch-lint@$(GOARCHLINT_VERSION)
	GOBIN=$(PWD)/$(TOOLS_DIR) go install github.com/oasdiff/oasdiff@$(OASDIFF_VERSION)
	@OS=$$(uname -s); ARCH=$$(uname -m); \
	if [ "$$OS" = "Darwin" ]; then \
	    if command -v brew >/dev/null 2>&1; then \
	        brew install hadolint >/dev/null && cp "$$(brew --prefix)/bin/hadolint" $(TOOLS_DIR)/hadolint; \
	    else \
	        echo "hadolint: brew not found on macOS — install manually: brew install hadolint"; exit 1; \
	    fi; \
	else \
	    curl -sLo $(TOOLS_DIR)/hadolint \
	      "https://github.com/hadolint/hadolint/releases/download/$(HADOLINT_VERSION)/hadolint-$$OS-$$ARCH" && \
	    chmod +x $(TOOLS_DIR)/hadolint; \
	fi
	@OS=$$(uname -s); ARCH=$$(uname -m); \
	if [ "$$OS" = "Darwin" ] && [ "$$ARCH" = "arm64" ]; then TRIVY_OS_ARCH="macOS-ARM64"; \
	elif [ "$$OS" = "Darwin" ]; then TRIVY_OS_ARCH="macOS-64bit"; \
	elif [ "$$ARCH" = "aarch64" ] || [ "$$ARCH" = "arm64" ]; then TRIVY_OS_ARCH="Linux-ARM64"; \
	else TRIVY_OS_ARCH="Linux-64bit"; fi; \
	curl -sLo /tmp/trivy.tar.gz \
	  "https://github.com/aquasecurity/trivy/releases/download/v$(TRIVY_VERSION)/trivy_$(TRIVY_VERSION)_$$TRIVY_OS_ARCH.tar.gz" && \
	tar -xzf /tmp/trivy.tar.gz -C $(TOOLS_DIR) trivy && rm /tmp/trivy.tar.gz
	GOBIN=$(PWD)/$(TOOLS_DIR) go install github.com/rhysd/actionlint/cmd/actionlint@$(ACTIONLINT_VERSION)
	@OS=$$(uname -s | tr '[:upper:]' '[:lower:]'); ARCH=$$(uname -m); \
	if [ "$$ARCH" = "aarch64" ]; then ARCH="arm64"; fi; \
	if [ "$$ARCH" = "x86_64" ]; then ARCH="amd64"; fi; \
	curl -sLo /tmp/kubeconform.tar.gz \
	  "https://github.com/yannh/kubeconform/releases/download/v$(KUBECONFORM_VERSION)/kubeconform-$$OS-$$ARCH.tar.gz" && \
	tar -xzf /tmp/kubeconform.tar.gz -C $(TOOLS_DIR) kubeconform && rm /tmp/kubeconform.tar.gz
	@echo "✓ tools installed to $(TOOLS_DIR)/"

## tools-integration: Pre-pull the Docker image used by the Floci integration test
tools-integration:
	docker pull $(TESTCONTAINERS_FLOCI_IMAGE)

## build: Compile the event-consumer and mock-downstream binaries to bin/
build:
	@mkdir -p $(BIN_DIR)
	go build -ldflags "$(LDFLAGS)" -o $(BIN_DIR)/event-consumer ./cmd/event-consumer
	go build -ldflags "$(LDFLAGS)" -o $(BIN_DIR)/mock-downstream ./cmd/mock-downstream
	@echo "✓ binaries: $(BIN_DIR)/event-consumer, $(BIN_DIR)/mock-downstream"

## dev: Run the service locally (requires .env populated with queue URLs and service addrs)
dev:
	go run ./cmd/event-consumer

## test: Run unit tests with race detector and coverage
test:
	@mkdir -p $(COVERAGE_DIR)
	go test -race -count=1 \
	    -coverpkg=$(COVER_PKGS) \
	    -coverprofile=$(COVERAGE_DIR)/unit.out -covermode=atomic \
	    ./internal/... ./cmd/event-consumer/... ./test/contract/... ./test/monitoring/...
	@go tool cover -func=$(COVERAGE_DIR)/unit.out | awk '/^total:/{print "total:", $$NF}'

## test-integration: Run the Floci (SNS/SQS) integration test — requires Docker
test-integration:
	@mkdir -p $(COVERAGE_DIR)
	AWS_ACCESS_KEY_ID=test \
	AWS_SECRET_ACCESS_KEY=test \
	AWS_EC2_METADATA_DISABLED=true \
	TESTCONTAINERS_RYUK_DISABLED=true \
	go test -race -count=1 -tags integration \
	    -coverpkg=$(COVER_PKGS) \
	    -coverprofile=$(COVERAGE_DIR)/integration.out -covermode=atomic \
	    ./test/integration/...
	@go tool cover -func=$(COVERAGE_DIR)/integration.out | awk '/^total:/{print "total:", $$NF}'

## merge-coverage: Merge unit + integration profiles into coverage.out
merge-coverage:
	@python3 .github/scripts/merge_coverage.py $(COVERAGE_DIR)/unit.out $(COVERAGE_DIR)/integration.out > $(COVER_PROFILE)

## test-ci: Run unit + integration suites and merge coverage
test-ci:
	@$(MAKE) -j2 $(if $(filter 3.%,$(MAKE_VERSION)),,--output-sync=target) test test-integration
	@$(MAKE) merge-coverage
	@go tool cover -func=$(COVER_PROFILE) | awk '/^total:/{print "total:", $$NF}'

## cover: Print total coverage from the last test-ci run
cover:
	@[ -f $(COVER_PROFILE) ] || { echo "no profile — run 'make test-ci' first"; exit 1; }
	@go tool cover -func=$(COVER_PROFILE) | awk '/^total:/{print "total:", $$NF}'

## cover-func: Print per-function coverage breakdown
cover-func:
	@[ -f $(COVER_PROFILE) ] || { echo "no profile — run 'make test-ci' first"; exit 1; }
	@go tool cover -func=$(COVER_PROFILE)

## cover-html: Open an HTML coverage report
cover-html:
	@[ -f $(COVER_PROFILE) ] || { echo "no profile — run 'make test-ci' first"; exit 1; }
	go tool cover -html=$(COVER_PROFILE) -o $(COVER_HTML)
	@open $(COVER_HTML) 2>/dev/null || xdg-open $(COVER_HTML) 2>/dev/null || true

## cover-gate: Gate on the global coverage threshold using the last test-ci profile
cover-gate:
	@[ -f $(COVER_PROFILE) ] || { echo "no profile — run 'make test-ci' first"; exit 1; }
	@pct=$$(go tool cover -func=$(COVER_PROFILE) | awk '/^total:/{gsub("%","",$$NF); print $$NF}'); \
	echo "total: $$pct% (threshold $(COVER_THRESHOLD)%)"; \
	awk -v p="$$pct" -v t="$(COVER_THRESHOLD)" 'BEGIN { exit !(p+0 >= t+0) }' || \
	  { echo "✗ coverage below threshold"; exit 1; }
	@echo "✓ coverage ok"
	@$(MAKE) cover-gate-pkg

## cover-gate-pkg: Fail if a package is below its floor in COVER_PKG_FLOORS, or below COVER_THRESHOLD when not listed (run 'make test-ci' first)
cover-gate-pkg:
	@[ -f $(COVER_PROFILE) ] || { echo "no profile — run 'make test-ci' first"; exit 1; }
	@awk -v module="$(MODULE)/" -v floors="$(COVER_PKG_FLOORS)" -v global="$(COVER_THRESHOLD)" ' \
	  BEGIN { n=split(floors,pairs," "); for(i=1;i<=n;i++){split(pairs[i],kv,":"); floor[kv[1]]=kv[2]+0} } \
	  /^mode:/ { next } \
	  { key=$$1; stmts[key]=$$2+0; if($$3>0) hit[key]=1; p=key; sub(/:.*$$/,"",p); sub(module,"",p); sub(/\/[^\/]+$$/,"",p); pkg[key]=p } \
	  END { \
	    for(k in stmts){ tot[pkg[k]]+=stmts[k]; if(hit[k]) cov[pkg[k]]+=stmts[k] } \
	    fail=0; \
	    for(p in tot){ if(tot[p]==0) continue; pct=cov[p]*100/tot[p]; f=(p in floor)?floor[p]:global; \
	      if(pct<f){ printf "✗  %-30s %5.1f%% (floor %d%%)\n",p,pct,f; fail=1 } else { printf "✓  %-30s %5.1f%%\n",p,pct } } \
	    exit fail }' $(COVER_PROFILE)

## cover-check: Run test-ci and gate on the global and per-package coverage floors
cover-check: test-ci cover-gate

## fuzz: Fuzz the topology loader, the target address check and the message handler, FUZZTIME each (default 1m); the seed inputs run in every `make test`
FUZZTIME ?= 1m
fuzz:
	go test -run '^$$' -fuzz '^FuzzLoad_' -fuzztime $(FUZZTIME) ./internal/topology/
	go test -run '^$$' -fuzz '^FuzzResolveTargets_' -fuzztime $(FUZZTIME) ./internal/topology/
	go test -run '^$$' -fuzz '^FuzzMakeHandler_' -fuzztime $(FUZZTIME) ./internal/consumer/

## alerts-test: Unit-test the alert rules with promtool (a local promtool, else the Prometheus image)
alerts-test:
	@if command -v promtool >/dev/null 2>&1; then promtool test rules deploy/monitoring/app-alerts.test.yml; \
	else docker run --rm --entrypoint promtool -v "$(CURDIR)/deploy/monitoring:/rules:ro" -w /rules \
		$(PROMTOOL_IMAGE) test rules app-alerts.test.yml; fi

## tidy: Run go mod tidy
tidy:
	go mod tidy

## fmt-check: Verify gofmt formatting (read-only)
fmt-check:
	@files=$$(gofmt -l cmd/ internal/ test/); if [ -n "$$files" ]; then echo "gofmt violations (run 'make fix'):"; echo "$$files"; exit 1; fi

## fix: Auto-fix formatting and lint issues
fix:
	gofmt -w cmd/ internal/ test/
	$(GOLANGCI) run --build-tags=integration --fix ./...

## check: Full local CI pass — fmt, lint, vet, coverage-gated tests
check:
	@$(MAKE) fmt-check
	$(GOLANGCI) run --build-tags=integration ./...
	go vet ./cmd/... ./internal/...
	@$(MAKE) arch-lint
	@$(MAKE) platform-guards
	@$(MAKE) metrics-lint
	@$(MAKE) design-sync-check-test
	@$(MAKE) contract-check-test
	@$(MAKE) helm-lint
	@$(MAKE) alerts-test
	@$(MAKE) cover-check
	@echo "✓ all checks passed"

## lint: Run golangci-lint (read-only), including integration-tagged files
lint:
	$(GOLANGCI) run --build-tags=integration ./...

## arch-lint: Enforce the import-direction rules between internal packages
arch-lint:
	$(GOARCHLINT) check --project-path .

## platform-guards: Source scans that keep the service off any database and every SQS consume, dead-letter and envelope on platform-events (complements the depguard lint rules)
platform-guards:
	@bash .github/scripts/check-database-access.sh
	@bash .github/scripts/check-events-platform.sh

## lint-fix: Run golangci-lint with auto-fix
lint-fix:
	$(GOLANGCI) run --build-tags=integration --fix ./...

## contract-check: Fail if a copied contract in api/contracts differs from its source; the source ref is the same-named branch of the source repo if it exists, else main (CONTRACT_SRC_REF overrides, CONTRACT_SRC_DIR=<checkout> CONTRACT_SRC_REPO=<owner/repo> reads one source locally)
contract-check:
	@OASDIFF=$(OASDIFF) .github/scripts/contract-check.sh

## contract-check-test: Test the contract-check script against throwaway repositories
contract-check-test:
	@OASDIFF=$(OASDIFF) .github/scripts/contract-check_test.sh

## metrics-lint: Observability standard: collector naming, metricslint on a real scrape, alert and doc references, inventory drift
metrics-lint:
	@bash .github/scripts/check-metric-naming.sh
	@bash .github/scripts/metricslint.sh

## metrics-inventory: Regenerate docs/observability/metric-registry.md from the registry and a real scrape
metrics-inventory:
	@METRICS_INVENTORY_WRITE=1 bash .github/scripts/metricslint.sh

## lint-workflows: Lint GitHub Actions workflow YAML
lint-workflows:
	$(ACTIONLINT)

## helm-test: Decode the rendered chart and check the fixed names and that no token is named (needs helm)
helm-test:
	go test -count=1 ./test/chart/...

## helm-lint: Lint the Helm chart and validate its rendered manifests against the Kubernetes API schema
helm-lint:
	$(HELM) lint deploy/helm
	@mkdir -p $(TOOLS_DIR)
	$(HELM) template deploy/helm > $(TOOLS_DIR)/helm-rendered.yaml
	$(KUBECONFORM) -strict -skip ServiceMonitor $(TOOLS_DIR)/helm-rendered.yaml
	@$(MAKE) helm-test
	@echo "✓ helm chart valid"

## pin-base-images: Resolve current digests for the Dockerfile base images and pin them
pin-base-images:
	@for image in golang:1.27-alpine gcr.io/distroless/static-debian12:nonroot alpine:3.20; do \
	  digest=$$(docker buildx imagetools inspect $$image | awk '/^Digest:/{print $$2; exit}'); \
	  escaped=$$(printf '%s' "$$image" | sed 's/[.]/\\./g'); \
	  sed -E -i.bak "s|^(FROM $$escaped)(@sha256:[0-9a-f]+)?( AS [A-Za-z0-9_-]+)?$$|\\1@$$digest\\3|" Dockerfile; \
	done; rm -f Dockerfile.bak; echo "Pinned base images"

## vuln: Run govulncheck against dependencies
vuln:
	$(GOVULNCHECK) ./...

IMAGE_TAG ?= local

## docker-build: Build the event-consumer container image (requires GO_PRIVATE_TOKEN in env)
docker-build:
	docker buildx build \
	  --target event-consumer \
	  --secret id=go_private_token,env=GO_PRIVATE_TOKEN \
	  --build-arg BUILD_VERSION=$(IMAGE_TAG) \
	  --load \
	  -t workflow-events-consumer:$(IMAGE_TAG) .

## docker-build-mock-downstream: Build the docker-compose-only mock-downstream image
docker-build-mock-downstream:
	docker buildx build \
	  --target mock-downstream \
	  --secret id=go_private_token,env=GO_PRIVATE_TOKEN \
	  --load \
	  -t workflow-events-consumer-mock-downstream:$(IMAGE_TAG) .

## docker-lint: Lint the Dockerfile with hadolint
docker-lint:
	$(HADOLINT) --config .hadolint.yaml Dockerfile
	@.github/scripts/dockerfile-credentials-check.sh

## docker-trivy: Scan source and dependencies for HIGH/CRITICAL CVEs
docker-trivy:
	$(TRIVY) fs . --severity HIGH,CRITICAL --ignore-unfixed --exit-code 1

## smoke-test: Build the images, start the docker-compose stack and check one event end to end (requires GO_PRIVATE_TOKEN in env)
smoke-test:
	bash .github/scripts/smoke-test.sh

## docker-check: Dockerfile lint + dependency CVE scan (no image build required)
docker-check: docker-lint docker-trivy
	@echo "✓ all container checks passed"

## clean: Remove build and coverage artifacts
clean:
	rm -rf $(BIN_DIR) $(COVERAGE_DIR)

## help: Show this help
help:
	@grep -E '^## ' Makefile | sed 's/## /  /'

.PHONY: design-sync-check design-sync-check-test smoke-test

## design-sync-check: Fail if a document kept in the design repository too differs (DESIGN_DIR=<checkout> reads it locally, else GH_TOKEN reads Haroon-BCBP/design)
design-sync-check:
	@.github/scripts/design-sync-check.sh

## design-sync-check-test: Test the design-sync-check script against throwaway directories
design-sync-check-test:
	@.github/scripts/design-sync-check_test.sh
