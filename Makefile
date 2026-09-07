# Repository verification targets (development plan section 2.3). Every
# target runs without cloud credentials. `verify-fast` is the pre-integration
# check; `verify` is everything a pull request runs.

GO ?= go
PKGS := ./...
KERNEL := ./internal/sharedkernel/
BUILD_DIR := build
COVERAGE_MIN := 85

.PHONY: verify-fast verify fmt-check vet test-unit test-fuzz test-tenant-isolation \
	archcheck repocheck tidy-check coverage build-arm64 docs-verify clean

verify-fast: fmt-check vet test-unit archcheck repocheck

verify: verify-fast tidy-check coverage test-fuzz test-tenant-isolation build-arm64 docs-verify

fmt-check:
	@unformatted=$$(gofmt -l $$(git ls-files '*.go' 2>/dev/null || find . -name '*.go' -not -path './build/*')); \
	if [ -n "$$unformatted" ]; then echo "gofmt required:"; echo "$$unformatted"; exit 1; fi

vet:
	$(GO) vet $(PKGS)

test-unit:
	$(GO) test -race -count=1 $(PKGS)

test-fuzz:
	$(GO) test -run '^$$' -fuzz 'FuzzParseTenantId' -fuzztime 10s $(KERNEL)
	$(GO) test -run '^$$' -fuzz 'FuzzTenantIdRoundTrip' -fuzztime 10s $(KERNEL)

test-tenant-isolation:
	$(GO) test -count=1 -run 'TenantIsolation' ./test/tenantisolation/

archcheck:
	$(GO) run ./tools/archcheck

repocheck:
	$(GO) run ./tools/repocheck

tidy-check:
	$(GO) mod tidy -diff

coverage:
	@mkdir -p $(BUILD_DIR)
	$(GO) test -count=1 -coverprofile=$(BUILD_DIR)/coverage.out $(KERNEL)
	@total=$$($(GO) tool cover -func=$(BUILD_DIR)/coverage.out | awk '/^total:/ {sub("%","",$$3); print $$3}'); \
	echo "sharedkernel coverage: $$total% (minimum $(COVERAGE_MIN)%)"; \
	awk -v t="$$total" -v m="$(COVERAGE_MIN)" 'BEGIN { exit (t+0 >= m+0) ? 0 : 1 }'

# Cross-compile every deployable under cmd/ as a static Arm64 bootstrap.
# No deployable exists before its owning work package creates it.
build-arm64:
	@mkdir -p $(BUILD_DIR)
	@found=0; for dir in cmd/*/; do \
	  [ -d "$$dir" ] || continue; found=1; name=$$(basename "$$dir"); \
	  echo "building $$name"; \
	  GOOS=linux GOARCH=arm64 CGO_ENABLED=0 $(GO) build -trimpath -tags lambda.norpc \
	    -ldflags="-s -w" -o $(BUILD_DIR)/$$name/bootstrap ./cmd/$$name || exit 1; \
	done; \
	if [ "$$found" = 0 ]; then echo "build-arm64: no deployables yet (cmd/ is created by its owning work package)"; fi

docs-verify:
	python3 scripts/verify_artifacts.py

clean:
	rm -rf $(BUILD_DIR)
