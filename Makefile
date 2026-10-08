# Verification runs on a clean clone with no cloud credential. If something only
# passes against a live account, the design is wrong, not the target (P-32).

GO ?= go
PKGS := ./...
BUILD_DIR := build

.PHONY: help
help: ## List the targets
	@grep -hE '^[a-zA-Z_-]+:.*?## ' $(MAKEFILE_LIST) | awk 'BEGIN{FS=":.*?## "}{printf "  \033[36m%-24s\033[0m %s\n", $$1, $$2}'

.PHONY: fmt
fmt: ## Format the module
	gofmt -w $(shell find . -name '*.go' -not -path './build/*' -not -path './.*')

.PHONY: fmt-check
fmt-check: ## Fail if anything is unformatted
	@unformatted=$$(gofmt -l $$(git ls-files '*.go')); \
	if [ -n "$$unformatted" ]; then echo "gofmt required:"; echo "$$unformatted"; exit 1; fi
	@echo "gofmt: clean"

.PHONY: vet
vet: ## Run go vet
	$(GO) vet $(PKGS)

.PHONY: test-unit
test-unit: ## Run the unit tests under the race detector
	$(GO) test -race -count=1 $(PKGS)

.PHONY: test-fuzz
test-fuzz: ## Run the seeded fuzz targets briefly
	$(GO) test -run '^$$' -fuzz 'FuzzParseTenantId' -fuzztime 10s ./internal/sharedkernel/
	$(GO) test -run '^$$' -fuzz 'FuzzTenantIdRoundTrip' -fuzztime 10s ./internal/sharedkernel/
	$(GO) test -run '^$$' -fuzz 'FuzzDistinctInputsRenderDistinctKeys' -fuzztime 10s ./internal/platform/keygrammar/
	$(GO) test -run '^$$' -fuzz 'FuzzKeyTimeSortsAsTime' -fuzztime 10s ./internal/platform/keygrammar/
	$(GO) test -run '^$$' -fuzz 'FuzzPendingOutboxKeysAreInjectiveAndRoundTrip' -fuzztime 10s ./internal/platform/keygrammar/
	$(GO) test -run '^$$' -fuzz 'FuzzOpenNeverPanicsNorAcceptsAMutation' -fuzztime 10s ./internal/platform/cursor/
	$(GO) test -run '^$$' -fuzz 'FuzzPageLimit' -fuzztime 10s ./internal/platform/httpjson/
	$(GO) test -run '^$$' -fuzz 'FuzzCauseOfAnUnknownFieldIsFixed' -fuzztime 10s ./internal/platform/httpjson/
	$(GO) test -run '^$$' -fuzz 'FuzzTranslateFeedEntry' -fuzztime 10s ./internal/content/adapters/inbound/

# The isolation tests live in several packages, so this runs across the module.
# Pointing it at one directory is how the gate passes while testing nothing.
.PHONY: test-tenant-isolation
test-tenant-isolation: ## Run only the tenant isolation gate
	@count=$$($(GO) test -race -count=1 -run 'TestTenantIsolation' -v $(PKGS) 2>/dev/null | grep -c '^=== RUN   TestTenantIsolation' || true); \
	echo "tenant isolation: $$count test(s)"; \
	if [ "$$count" -lt 20 ]; then echo "expected at least 20 isolation tests; the gate is not running what it claims"; exit 1; fi
	$(GO) test -race -count=1 -run 'TestTenantIsolation' $(PKGS)

.PHONY: archcheck
archcheck: ## Enforce the layer positions, the import table and dependency admission
	$(GO) run ./tools/archcheck .

.PHONY: repocheck
repocheck: ## Enforce repository hygiene, the branch standard and the dependency inventory
	$(GO) run ./tools/repocheck .

.PHONY: hooks
hooks: ## Run the hygiene gate before each commit (opt-in; writes git config)
	@git config core.hooksPath tools/githooks
	@echo "core.hooksPath: tools/githooks — 'git commit --no-verify' skips it"

.PHONY: hooks-off
hooks-off: ## Stop running the hygiene gate before each commit
	@git config --unset core.hooksPath || true
	@echo "core.hooksPath: unset"

.PHONY: tracecheck
tracecheck: ## Resolve every cited BOM, NFR and requirement identifier
	$(GO) run ./tools/tracecheck

.PHONY: tracecheck-registers
tracecheck-registers: ## The subset that is clean today, so a regression is caught
	$(GO) run ./tools/tracecheck -exclude bom

.PHONY: tidy-check
tidy-check: ## Fail if go.mod or go.sum would change
	$(GO) mod tidy -diff

.PHONY: cover
cover: ## Enforce the per-layer coverage floors
	@mkdir -p $(BUILD_DIR)
	@$(GO) test -coverpkg=./internal/... -coverprofile=$(BUILD_DIR)/coverage.out $(PKGS) > $(BUILD_DIR)/cover-test.log 2>&1 || \
		{ echo "cover: tests failed under coverage; failing output from $(BUILD_DIR)/cover-test.log:"; \
		  grep -E '^(--- FAIL|FAIL|panic:)|_test\.go:[0-9]+:' $(BUILD_DIR)/cover-test.log | head -200; exit 1; }
	$(GO) run ./tools/covercheck $(BUILD_DIR)/coverage.out

.PHONY: build-arm64
build-arm64: ## Build every deployable for Lambda
	@mkdir -p $(BUILD_DIR)
	@found=0; for dir in cmd/*/; do \
	  [ -d "$$dir" ] || continue; found=1; name=$$(basename "$$dir"); \
	  echo "building $$name"; \
	  GOOS=linux GOARCH=arm64 CGO_ENABLED=0 $(GO) build -trimpath -tags lambda.norpc \
	    -ldflags="-s -w" -o $(BUILD_DIR)/$$name/bootstrap ./cmd/$$name || exit 1; \
	done; \
	if [ "$$found" = 0 ]; then echo "build-arm64: no deployables yet (cmd/ is created by its owning work package)"; fi

# The local operator console is a developer harness (ADR-0033), not a
# deployable: it lives under test/, has no BOM row, is never built by
# build-arm64, and refuses to start where a deployed-runtime marker is set.
# CONSOLE_TENANTS names the tenant ids the in-memory Tenant Management store
# is seeded with; the signing key is generated per process unless
# CONSOLE_LOCAL_KEY is set (ADR-0029), and so is the page-cursor key unless
# CONSOLE_CURSOR_KEY is set (DKP-17). Nothing here reaches a cloud service.
CONSOLE_TENANTS ?= tnt_01JBQZ3F7K29QD8M4XZ6B1VN5H
.PHONY: run-console
run-console: ## Serve the local operator console on 127.0.0.1:8090 (developer harness, ADR-0033)
	CONSOLE_TENANTS=$(CONSOLE_TENANTS) $(GO) run ./test/localconsole

# run-local is run-console with everything the whole business story needs on
# one laptop: two seeded tenants, so the isolation of every page can be seen
# rather than assumed; one validated cover asset, without which approval is
# unreachable (as in cmd/content-editorial-api); and a data directory under
# build/ for the collected bodies and anything else the harness keeps on disk,
# so a restart does not lose them and git never sees them. The data directory
# also holds the console's journal: every command a route accepted and every
# relay press, replayed through the same routes at the next start, so the
# console comes back where it was left (test/localconsole/journal.go). The
# walk-through is docs/LOCAL_DEVELOPMENT.md. Still a developer harness:
# in-memory stores, a per-process signing key, no cloud service.
LOCAL_TENANTS ?= tnt_01JBQZ3F7K29QD8M4XZ6B1VN5H,tnt_01JBQZ9W2MD6K4Z8QX3B7V1N5H
LOCAL_COVER_ASSETS ?= mca_2m9q4x7k3b8vn5htgpr61z
LOCAL_DATA_DIR ?= $(BUILD_DIR)/localconsole
# LOCAL_TTS_ENDPOINT connects the audio reader (ADR-0034) to a speech model the
# developer runs on loopback, for example http://127.0.0.1:8765/tts. Empty, the
# reader works and every synthesis request answers speech_unavailable.
LOCAL_TTS_ENDPOINT ?=
.PHONY: run-local
run-local: ## Serve the console with two tenants, a cover asset and a data directory under build/ (developer harness, ADR-0033)
	mkdir -p $(LOCAL_DATA_DIR)
	CONSOLE_TENANTS=$(LOCAL_TENANTS) CONSOLE_COVER_ASSETS=$(LOCAL_COVER_ASSETS) CONSOLE_DATA_DIR=$(LOCAL_DATA_DIR) CONSOLE_TTS_ENDPOINT=$(LOCAL_TTS_ENDPOINT) $(GO) run ./test/localconsole

# run-local-reset forgets everything run-local remembered: the journal, the
# collected bodies and the audio. It deletes only a directory under build/,
# so a LOCAL_DATA_DIR pointed anywhere else, or climbing out with "..", is
# refused rather than removed.
.PHONY: run-local-reset
run-local-reset: ## Forget what run-local remembered: delete its data directory under build/ (developer harness, ADR-0033)
	@case "$(LOCAL_DATA_DIR)" in \
	  *..*) echo "run-local-reset: $(LOCAL_DATA_DIR) climbs out of $(BUILD_DIR)/; delete it yourself" >&2; exit 1 ;; \
	  $(BUILD_DIR)/*) rm -rf -- "$(LOCAL_DATA_DIR)" && echo "run-local-reset: removed $(LOCAL_DATA_DIR)" ;; \
	  *) echo "run-local-reset: $(LOCAL_DATA_DIR) is not under $(BUILD_DIR)/; delete it yourself" >&2; exit 1 ;; \
	esac

.PHONY: docs-verify
docs-verify: ## Verify the documentation artifacts and the manifest
	python3 scripts/verify_artifacts.py

# The artifact check is the one gate here written in Python, and until N-46 it
# was the one gate with no tests. Standard library only, like the script.
.PHONY: test-scripts
test-scripts: ## Run the tests for the Python verification scripts
	python3 -m unittest discover -s scripts -t scripts -p 'test_*.py'

.PHONY: verify-fast
verify-fast: fmt-check vet test-unit archcheck repocheck ## The pre-integration gate

.PHONY: verify
verify: verify-fast tidy-check cover test-fuzz test-tenant-isolation tracecheck-registers build-arm64 test-scripts docs-verify ## The pre-pull-request gate
	@echo "verify: all gates passed"

.PHONY: clean
clean: ## Remove build output
	rm -rf $(BUILD_DIR)
