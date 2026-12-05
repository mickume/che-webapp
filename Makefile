IMAGE ?= quay.io/che-incubator/che-webapp
TAG   ?= next

# podman if available, docker otherwise. Override with CONTAINER_TOOL=...
CONTAINER_TOOL ?= $(shell command -v podman >/dev/null 2>&1 && echo podman || echo docker)

BINARY := bin/che-webapp

.PHONY: help
help: ## Show this help
	@awk 'BEGIN {FS = ":.*## "} /^[a-zA-Z_-]+:.*## / {printf "  %-12s %s\n", $$1, $$2}' $(MAKEFILE_LIST)

.PHONY: run
run: ## Run the server locally on http://localhost:3100
	go run ./cmd/server/

.PHONY: build
build: ## Build a static binary into bin/
	CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o $(BINARY) ./cmd/server/

.PHONY: test
test: ## Run vet and the tests
	go vet ./...
	go test -race ./...

.PHONY: image
image: ## Build the container image
	$(CONTAINER_TOOL) build -f build/Dockerfile -t $(IMAGE):$(TAG) .

.PHONY: push
push: ## Push the container image
	$(CONTAINER_TOOL) push $(IMAGE):$(TAG)

.PHONY: run-image
run-image: ## Run the container image on http://localhost:3100
	$(CONTAINER_TOOL) run --rm -it -p 3100:3100 -e CODE_HOST=0.0.0.0 $(IMAGE):$(TAG)

.PHONY: clean
clean: ## Remove build output
	rm -rf bin/
