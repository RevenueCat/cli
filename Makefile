.PHONY: build test check fmt fmt-check vet lint cover install-hooks gen

build:
	go build ./...

test:
	go test -race ./...

cover:
	go test -coverprofile=coverage.out ./...
	go tool cover -func=coverage.out

fmt:
	gofmt -w ./internal ./cmd

fmt-check:
	@out=$$(gofmt -l ./internal ./cmd); \
	if [ -n "$$out" ]; then \
		echo "unformatted files:"; echo "$$out"; exit 1; \
	fi

vet:
	go vet ./...

lint:
	@command -v golangci-lint >/dev/null || { echo "golangci-lint not installed: go install github.com/golangci/golangci-lint/v2/cmd/golangci-lint@v2.12.2"; exit 1; }
	golangci-lint run ./...

# Runs lint too so the forbidigo bans (e.g. huh.NewSelect) fire on pre-commit,
# not just in CI. Skips gracefully when golangci-lint isn't installed — CI still
# enforces it.
check: fmt-check vet test
	@if command -v golangci-lint >/dev/null 2>&1; then \
		golangci-lint run ./...; \
	else \
		echo "golangci-lint not installed — skipping lint locally; CI enforces it (install: go install github.com/golangci/golangci-lint/v2/cmd/golangci-lint@v2.12.2)"; \
	fi

tidy:
	go mod tidy

install-hooks:
	@command -v lefthook >/dev/null || go install github.com/evilmartians/lefthook@latest
	@if command -v lefthook >/dev/null; then \
		lefthook install; \
	else \
		PATH="$(shell go env GOPATH)/bin:$$PATH" lefthook install; \
	fi

# Keep the code generator and the advisory report on the same YAML loader.
SPEC_PYTHON = $(shell if python3 -c "import yaml" 2>/dev/null; then echo python3; else echo /tmp/pyyaml-env/bin/python3; fi)

.PHONY: spec-deps api-quality test-spec
spec-deps:
	@if ! $(SPEC_PYTHON) -c "import yaml" 2>/dev/null; then \
		python3 -m venv /tmp/pyyaml-env && /tmp/pyyaml-env/bin/pip install -q pyyaml; \
	fi

gen: spec-deps ## Regenerate API types, client, CLI bindings and offline catalog
	@set -e; tmp=$$(mktemp -d); trap 'rm -f "$$tmp/spec.yaml"; rmdir "$$tmp"' EXIT; \
	$(SPEC_PYTHON) scripts/preprocess-spec.py docs/specs/openapi-cli.yaml "$$tmp/spec.yaml" codegen/bindings.txt internal/cli/api_operations_gen.go internal/apispec/catalog.json.gz; \
	for config in oapi-codegen.yaml oapi-codegen-client.yaml; do \
		go run github.com/oapi-codegen/oapi-codegen/v2/cmd/oapi-codegen --config $$config "$$tmp/spec.yaml"; \
	done

test-spec: spec-deps ## Test the spec tooling with the generator's Python environment
	$(SPEC_PYTHON) -m unittest discover -s scripts -p 'test_*.py'

api-quality: spec-deps ## Show documentation gaps and binding limitations (FORMAT=json for agents)
	@$(SPEC_PYTHON) scripts/api_quality.py $(if $(filter json,$(FORMAT)),--json)

preview: ## Render output snapshots to SVGs in docs/previews (brew install charmbracelet/tap/freeze)
	./scripts/preview.sh

.PHONY: api-coverage
api-coverage: ## Compare generated API contracts to BASE (default HEAD) and list missing commands
	@go run ./cmd/rc api list --json | python3 scripts/api_coverage.py
