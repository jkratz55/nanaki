# Single entry point for building, testing and checking Nanaki (SPEC §4.5).
# Needs only Go, Node, Docker and make; other tools are installed into bin/tools
# at the versions pinned below (SPEC §5.1).

SHELL := /bin/bash
.DEFAULT_GOAL := help

MODULE    := github.com/jkratz55/nanaki
BIN       := bin
TOOLS     := $(BIN)/tools
BUILDINFO := $(MODULE)/internal/buildinfo

# The commit date, not the current time, so that a commit always builds to the
# same bytes. Release builds pass VERSION.
VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
COMMIT  ?= $(shell git rev-parse HEAD 2>/dev/null || echo unknown)
DATE    ?= $(shell git log -1 --format=%cI 2>/dev/null || echo unknown)
LDFLAGS := -s -w -X $(BUILDINFO).version=$(VERSION) -X $(BUILDINFO).commit=$(COMMIT) -X $(BUILDINFO).date=$(DATE)

GOLANGCI_LINT_VERSION := v2.16.0
# The version is part of the file name, so changing it installs the new one.
GOLANGCI_LINT := $(TOOLS)/golangci-lint-$(GOLANGCI_LINT_VERSION)

CONTROLLER_GEN_VERSION := v0.23.0
CONTROLLER_GEN := $(TOOLS)/controller-gen-$(CONTROLLER_GEN_VERSION)

BUF_VERSION := v1.76.0
BUF := $(TOOLS)/buf-$(BUF_VERSION)

SQLC_VERSION := v1.31.1
SQLC := $(TOOLS)/sqlc-$(SQLC_VERSION)

KIND_VERSION := v0.33.0
KIND := $(TOOLS)/kind-$(KIND_VERSION)

# The same as the library that the Controller uses.
HELM_VERSION := v4.3.3
HELM := $(TOOLS)/helm-$(HELM_VERSION)

GOVULNCHECK_VERSION := v1.11.0
GOVULNCHECK := $(TOOLS)/govulncheck-$(GOVULNCHECK_VERSION)

# Prometheus 3.317, whose tool has another version as a Go module.
PROMTOOL_VERSION := v0.317.0
PROMTOOL := $(TOOLS)/promtool-$(PROMTOOL_VERSION)

# Everything "make generate" writes.
CHART_CRDS := charts/nanaki-cluster/templates/crds
GENERATED  := api/crds api/v1alpha1/zz_generated.deepcopy.go $(CHART_CRDS) internal/agentpb \
	internal/portal/db/dbgen internal/portal/httpapi/apigen internal/cli/apiclient web/src/api/generated

# Written by npm, so it is newer than the lock file once that is installed.
WEB_MODULES := web/node_modules/.package-lock.json

IMAGE_REPOSITORY ?= nanaki
IMAGE_TAG        ?= $(VERSION)

.PHONY: help
help: ## List the available targets
	@awk 'BEGIN {FS = ":.*## "} /^[a-z0-9-]+:.*## / {printf "  %-18s %s\n", $$1, $$2}' $(MAKEFILE_LIST)

.PHONY: generate
generate: $(CONTROLLER_GEN) $(BUF) $(SQLC) $(WEB_MODULES) ## Regenerate all generated code
	$(CONTROLLER_GEN) object crd paths=./api/... output:crd:artifacts:config=api/crds
	go run ./tools/crdwrap -in api/crds -out $(CHART_CRDS)
	$(BUF) generate
	$(SQLC) generate
	go tool oapi-codegen -config api/openapi/server.cfg.yaml api/openapi/portal.yaml
	go tool oapi-codegen -config api/openapi/client.cfg.yaml api/openapi/portal.yaml
	npm --prefix web run generate

# The result is committed. Only needed to change the chart version (SPEC §8.16).
.PHONY: vendor-chart
vendor-chart: ## Download the pinned redis-ha chart
	go run ./tools/vendor-chart

# Compares contents rather than "git status", which does not change when a file
# that is already modified is modified again.
.PHONY: verify-generate
verify-generate: ## Fail if generated code is out of date
	@checksums() { find $(GENERATED) -type f -exec cksum {} + | sort; }; \
	before="$$(checksums)"; $(MAKE) --no-print-directory generate || exit 1; \
	if [ "$$before" != "$$(checksums)" ]; then \
		echo "generated code was out of date: review and commit what 'make generate' changed"; exit 1; \
	fi

.PHONY: lint
lint: lint-code lint-layout lint-rules lint-proto lint-charts lint-alerts lint-web ## Check style and structure (faster with -j4)

# The stages are independent of each other.
.PHONY: lint-code lint-layout lint-rules lint-proto lint-charts lint-alerts lint-web
lint-code: $(GOLANGCI_LINT)
	$(GOLANGCI_LINT) run ./...
lint-layout:
	go run ./tools/filelint ./...
lint-rules: $(GOLANGCI_LINT)
	go run ./tools/lintcheck -linter $(GOLANGCI_LINT)
# Agents and Portals of neighbouring versions talk to each other, so the protocol may only
# change compatibly to the one of the last release.
RELEASED_PROTOCOL := proto/released.binpb
lint-proto: $(BUF)
	$(BUF) lint
	$(BUF) breaking --against $(RELEASED_PROTOCOL)
# What the charts contain is checked by the tests in test/integration.
lint-charts: $(HELM)
	@for values in charts/*/ci/*.yaml; do \
		$(HELM) lint "$${values%/ci/*}" --strict --quiet --values "$$values" || exit 1; \
	done
# promtool does not know the resource around the rules, so it gets only what is below "spec:".
ALERTS := $(BIN)/alerts
lint-alerts: $(PROMTOOL)
	@mkdir -p $(ALERTS)
	@for name in cluster portal; do \
		sed -e '1,/^spec:/d' -e 's/^  //' deploy/prometheus/$$name-alerts.yaml > $(ALERTS)/$$name-rules.yaml; \
	done
	@cp deploy/prometheus/alerts_test.yaml $(ALERTS)/alerts_test.yaml
	$(PROMTOOL) check rules $(ALERTS)/cluster-rules.yaml $(ALERTS)/portal-rules.yaml
	$(PROMTOOL) test rules $(ALERTS)/alerts_test.yaml
lint-web: $(WEB_MODULES)
	npm --prefix web run typecheck
	npm --prefix web run lint

# Part of every release (docs/release.md), and only then: what has not been released yet may
# still change.
.PHONY: release-protocol
release-protocol: lint-proto ## Note the protocol of the Agents as the one that is released
	$(BUF) build --exclude-source-info --output $(RELEASED_PROTOCOL)

# Not part of "make lint": it needs the internet, and can fail without any change here.
.PHONY: vulncheck
vulncheck: $(GOVULNCHECK) $(WEB_MODULES) ## Look for known vulnerabilities in what Nanaki uses
	$(GOVULNCHECK) ./...
	npm --prefix web audit --omit=dev

.PHONY: fmt
fmt: $(GOLANGCI_LINT) ## Format the code
	$(GOLANGCI_LINT) fmt ./...

.PHONY: test
test: test-go test-web ## Run unit and integration tests (faster with -j2)

.PHONY: test-go test-web
test-go:
	go test -race ./...
test-web: $(WEB_MODULES)
	npm --prefix web test

# The end-to-end tests have a stack of their own next to the development stack: they delete the
# Portal's database, among other things. It stays for the next run until "make e2e-down". The
# ports are also in test/e2e/environment/portal.yaml.
E2E_DIR := .e2e
E2E_ENV := COMPOSE_PROJECT_NAME=nanaki-e2e POSTGRES_PORT=25432 KEYCLOAK_PORT=28080 \
	STACK_NAME=nanaki-e2e STACK_DIR=$(E2E_DIR) STACK_GRPC_PORT=29090 STACK_KIND_CONFIG=test/e2e/environment/kind.yaml \
	STACK_PORTAL_CONFIG=test/e2e/environment/portal.yaml STACK_CATALOG=test/e2e/environment/catalog.yaml \
	STACK_VALUES=test/e2e/environment/nanaki-cluster.yaml

.PHONY: e2e-up e2e-down
e2e-up: $(KIND) $(HELM) ## Start the stack of the end-to-end tests
	$(E2E_ENV) docker compose --file deploy/dev/compose.yaml up --detach --wait
	$(E2E_ENV) KIND=$(KIND) HELM=$(HELM) deploy/dev/cluster/up.sh
	go build -o $(E2E_DIR)/bin/ ./cmd/portal ./tools/devsync
e2e-down: $(KIND) ## Delete the stack of the end-to-end tests with all of its data
	$(KIND) delete cluster --name nanaki-e2e --kubeconfig $(E2E_DIR)/kubeconfig
	$(E2E_ENV) docker compose --file deploy/dev/compose.yaml down --volumes
	rm -rf .e2e

# Only one test needs this image, so it is not a part of the stack.
.PHONY: e2e-portal-image
e2e-portal-image: e2e-up
	$(MAKE) --no-print-directory docker-portal IMAGE_REPOSITORY=nanaki IMAGE_TAG=dev
	$(KIND) load docker-image --name nanaki-e2e nanaki-portal:dev --quiet

.PHONY: test-e2e test-ui-e2e
test-e2e: e2e-up e2e-portal-image ## Test everything together in a kind cluster, which takes about half an hour
	E2E_DIR=$(abspath $(E2E_DIR)) HELM=$(abspath $(HELM)) go test ./test/e2e -count=1 -timeout=90m -parallel=12 -v
test-ui-e2e: e2e-up $(WEB_MODULES) ## Test the web application with the same stack, in Google Chrome
	npm --prefix web run build
	go build -tags embedweb -o $(E2E_DIR)/bin/portal-with-web ./cmd/portal
	E2E_DIR=$(abspath $(E2E_DIR)) npm --prefix web run test:e2e

.PHONY: build
build: $(WEB_MODULES) ## Build the web application and all binaries into bin/
	@mkdir -p $(BIN)
	npm --prefix web run build
	CGO_ENABLED=0 go build -trimpath -tags embedweb -ldflags "$(LDFLAGS)" -o $(BIN)/nanaki-portal ./cmd/portal
	CGO_ENABLED=0 go build -trimpath -ldflags "$(LDFLAGS)" -o $(BIN)/nanaki-controller ./cmd/controller
	CGO_ENABLED=0 go build -trimpath -ldflags "$(LDFLAGS)" -o $(BIN)/nanaki-agent ./cmd/agent
	CGO_ENABLED=0 go build -trimpath -ldflags "$(LDFLAGS)" -o $(BIN)/nanaki ./cmd/cli

.PHONY: docker
docker: docker-portal docker-controller docker-agent ## Build all container images

.PHONY: docker-portal docker-controller docker-agent
docker-portal docker-controller docker-agent: docker-%:
	docker build --file build/$*.Dockerfile --tag $(IMAGE_REPOSITORY)-$*:$(IMAGE_TAG) \
		--build-arg VERSION=$(VERSION) --build-arg COMMIT=$(COMMIT) --build-arg DATE=$(DATE) .

# Docker cannot keep an image for several platforms on every machine, so they are pushed as soon
# as they are built. The builder of "docker buildx" must know the platforms.
PLATFORMS     ?= linux/amd64,linux/arm64
PUBLISH_FLAGS ?= --push
.PHONY: publish-images publish-portal publish-controller publish-agent
publish-images: publish-portal publish-controller publish-agent ## Build images for amd64 and arm64 and push them
publish-portal publish-controller publish-agent: publish-%:
	docker buildx build --file build/$*.Dockerfile --tag $(IMAGE_REPOSITORY)-$*:$(IMAGE_TAG) \
		--platform $(PLATFORMS) $(PUBLISH_FLAGS) \
		--build-arg VERSION=$(VERSION) --build-arg COMMIT=$(COMMIT) --build-arg DATE=$(DATE) .

# Every version has a directory of its own, so that archives of several do not get mixed up.
CLI_OUT       ?= $(BIN)/cli/$(VERSION)
CLI_PLATFORMS := darwin-amd64 darwin-arm64 linux-amd64 linux-arm64 windows-amd64 windows-arm64
CLI_ARCHIVES  := $(CLI_PLATFORMS:%=nanaki-$(VERSION)-%.tar.gz)
.PHONY: package-cli $(CLI_PLATFORMS:%=package-cli-%)
package-cli: $(CLI_PLATFORMS:%=package-cli-%) ## Build the CLI for all platforms, with VERSION=v1.2.3
	@cd $(CLI_OUT) && if command -v sha256sum >/dev/null; then sha256sum $(CLI_ARCHIVES); \
		else shasum -a 256 $(CLI_ARCHIVES); fi > SHA256SUMS
	@cat $(CLI_OUT)/SHA256SUMS
$(CLI_PLATFORMS:%=package-cli-%): package-cli-%:
	@mkdir -p $(CLI_OUT)
	CGO_ENABLED=0 GOOS=$(firstword $(subst -, ,$*)) GOARCH=$(lastword $(subst -, ,$*)) \
		go build -trimpath -ldflags "$(LDFLAGS)" -o $(CLI_OUT)/build/$*/ ./cmd/cli
	@cd $(CLI_OUT)/build/$* && for file in cli*; do mv $$file nanaki$${file#cli}; done
	tar -czf $(CLI_OUT)/nanaki-$(VERSION)-$*.tar.gz -C $(CLI_OUT)/build/$* .

# One version for the images and the charts (SPEC §19.7). Charts insist on a semantic one.
CHARTS_OUT ?= $(BIN)/charts
.PHONY: package-charts
package-charts: $(HELM) ## Package the Helm charts for a release, with VERSION=1.2.3
	@mkdir -p $(CHARTS_OUT)
	$(HELM) package charts/nanaki-portal charts/nanaki-cluster --destination $(CHARTS_OUT) \
		--version $(VERSION:v%=%) --app-version $(VERSION)

# Returns when both services are ready. See deploy/dev/README.md.
.PHONY: dev-services dev-services-down
dev-services: ## Start PostgreSQL and Keycloak for development
	docker compose --file deploy/dev/compose.yaml up --detach --wait
dev-services-down: ## Stop them, but keep the database
	docker compose --file deploy/dev/compose.yaml down

# Can be run again at any time, for example to deploy a changed Controller or Agent. See
# deploy/dev/README.md.
.PHONY: dev-up dev-down
dev-up: dev-services $(KIND) $(HELM) ## Start everything for development, including a kind cluster
	KIND=$(KIND) HELM=$(HELM) deploy/dev/cluster/up.sh
dev-down: dev-services-down $(KIND) ## Delete the cluster, but keep the database and the fleet repository
	$(KIND) delete cluster --name nanaki-dev --kubeconfig .dev/kubeconfig

.PHONY: clean
clean: ## Remove build output
	rm -rf $(BIN) web/dist

$(GOLANGCI_LINT):
	@mkdir -p $(TOOLS)
	GOBIN=$(abspath $(TOOLS)) go install github.com/golangci/golangci-lint/v2/cmd/golangci-lint@$(GOLANGCI_LINT_VERSION)
	mv $(TOOLS)/golangci-lint $@

$(KIND):
	@mkdir -p $(TOOLS)
	GOBIN=$(abspath $(TOOLS)) go install sigs.k8s.io/kind@$(KIND_VERSION)
	mv $(TOOLS)/kind $@

$(HELM):
	@mkdir -p $(TOOLS)
	GOBIN=$(abspath $(TOOLS)) go install helm.sh/helm/v4/cmd/helm@$(HELM_VERSION)
	mv $(TOOLS)/helm $@

$(GOVULNCHECK):
	@mkdir -p $(TOOLS)
	GOBIN=$(abspath $(TOOLS)) go install golang.org/x/vuln/cmd/govulncheck@$(GOVULNCHECK_VERSION)
	mv $(TOOLS)/govulncheck $@

$(CONTROLLER_GEN):
	@mkdir -p $(TOOLS)
	GOBIN=$(abspath $(TOOLS)) go install sigs.k8s.io/controller-tools/cmd/controller-gen@$(CONTROLLER_GEN_VERSION)
	mv $(TOOLS)/controller-gen $@

$(BUF):
	@mkdir -p $(TOOLS)
	GOBIN=$(abspath $(TOOLS)) go install github.com/bufbuild/buf/cmd/buf@$(BUF_VERSION)
	mv $(TOOLS)/buf $@

$(PROMTOOL):
	@mkdir -p $(TOOLS)
	GOBIN=$(abspath $(TOOLS)) go install github.com/prometheus/prometheus/cmd/promtool@$(PROMTOOL_VERSION)
	mv $(TOOLS)/promtool $@

$(SQLC):
	@mkdir -p $(TOOLS)
	GOBIN=$(abspath $(TOOLS)) go install github.com/sqlc-dev/sqlc/cmd/sqlc@$(SQLC_VERSION)
	mv $(TOOLS)/sqlc $@

$(WEB_MODULES): web/package-lock.json
	npm --prefix web ci --no-fund --no-audit
	@touch $@
