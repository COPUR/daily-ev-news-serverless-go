---
name: ev-scope-first-go
description: Coding standards for Go on AWS Lambda in this repository, scope-first tenancy included. Use this whenever you write, refactor, review, or test Go code here (any file under internal/, cmd/, tools/, test/, contracts/), design a package layout, add a port, repository method, key, cache entry, event or model task, write Tenant A / Tenant B / Platform fixtures, or run make verify. Trigger even for "small" Go changes: the analyzer and isolation rules apply to every line.
---

# Scope-first Go on Lambda

Authoritative sources: `docs/aws-serverless/DEVELOPMENT_PLAN.md` sections 2
(repository and dependency rules), 5 (test strategy), 7 (coding standards) and
9 (definitions of ready and done); `docs/aws-serverless/POOL_MULTI_TENANT_ARCHITECTURE.md`
section 3 (scope vocabulary and invariants); `docs/NAMING_AND_GUARDRAILS.md`.
The shared kernel that implements the vocabulary is
`internal/sharedkernel` (read `doc.go` first); the paired fixtures are
`internal/sharedkernel/tenanttest`.

## Before writing code

- Locate the layer: `internal/<context>/domain`, `application`,
  `adapters/inbound`, `adapters/outbound`, `internal/sharedkernel`,
  `internal/platform`, `cmd/<deployable>`, `tools/<tool>`, `test/...`.
  `tools/archcheck` rejects any other position, so an unfamiliar directory is
  a design question, not a naming choice.
- Check the import table (development plan §2.2). Domain imports only the
  standard library and the shared kernel. Application imports its own domain
  and application packages. Adapters may import `internal/platform` and their
  layer's dependency allowlist (AWS SDK v2 outbound, Lambda events inbound).
  `cmd` composes exactly one context and never imports its domain. No AWS SDK
  v1, no X-Ray SDK, no cgo, no package named `utils`, `helpers`, `common`,
  `models`, `services`, `misc`, `shared`, `base` or `lib`.
- A new dependency needs an entry in `tools/config/dependency-inventory.json`
  (owner, admittedBy, usage prefixes, rationale) before `go get`; see the
  `ev-dependency-admission` skill.
- A `cmd/<deployable>` is created only by the work package that owns it, in
  the same pull request as its BOM ID, IaC function, execution role and
  requirement IDs. Never pre-create an empty deployable.

## Scope-first rules (the ones that cause cross-tenant defects when skipped)

- Every tenant-owned command, query, repository method, object reference,
  cache key and model task takes `sharedkernel.TenantContext` or a
  `sharedkernel.DataScope` as an explicit parameter. No scope-less overload,
  no scope in a struct field that a caller can forget, no scope in
  `context.Context` values.
- `TenantId` exists only through `sharedkernel.ParseTenantId` (or
  `GenerateTenantId` on the server). Raw strings never cross a port boundary;
  a path or header value is a consistency assertion checked against the
  verified context, never a source of authority.
- `TenantContext` is built only by `sharedkernel.NewTenantContext` (actor) or
  `NewSystemTenantContext` (allowlisted service) from a verified principal and
  Tenant Management's `AdmissionDecision`. Nothing downstream reconstructs it.
- Keys, GSI partitions, S3 keys and cache keys are built by adapter functions
  from scope plus aggregate identity. Tenant-facing partitions are
  tenant-leading. Worker-only fixed-shard `CELL#` indexes are the only
  exception and are separately permissioned.
- Platform reference facts are read through an explicit immutable
  version-bound reference; a tenant transaction never writes platform scope.
  The single mixed-scope exception is Tenant Management's
  `TENANT_BOOTSTRAP_TRANSITION`; do not create a second.
- The literals `"global"`, `"public"`, `TENANT#platform` and any hard-coded
  `tnt_...` value are rejected by `archcheck` outside tests; a legitimate
  need means the design is wrong, not the analyzer.

## Domain modelling and serialization

- Aggregates expose intention-revealing methods returning domain events or
  typed errors; invariants live inside the aggregate. State machines are
  explicit types with a transition table and a test that enumerates every
  legal and illegal transition.
- Domain types carry no serialization tags. Persistence records, HTTP DTOs,
  event contracts, UI serializers and provider DTOs are separate types with
  explicit mapping functions and golden tests.
- Money is integer minor or micro units plus currency. Time comes from an
  injected `sharedkernel.Clock` in UTC; IDs from an injected generator; both
  deterministic in tests.
- JSON decoding is strict on closed contracts; sizes bounded before decoding;
  every contract type has a major version in its name and a schema under
  `contracts/`.
- Errors are typed with a stable `errorCode`; payloads, prompts, tokens and
  article bodies never appear in error strings or logs. Logging is `log/slog`
  JSON; tenant IDs are log attributes, never metric dimensions. An inbound
  adapter logs a cause through its `causeFor` (`internal/platform/httpjson`),
  never `err.Error()`; decodes with `httpjson.Decode` and writes with
  `httpjson.Write`. `archcheck` rule `log-cause` enforces the first
  (development plan §7.4).

## Lambda composition

- `cmd/<deployable>/main.go` builds configuration, AWS clients, transports
  and the handler once outside the handler function. Nothing request-, user-,
  tenant- or secret-specific lives in package state.
- Every handler honours `context.Context` cancellation; function timeout is
  shorter than the SQS visibility timeout. SQS handlers return partial-batch
  failures naming only the failed item; an application batch never mixes
  scopes.
- Provider `create` operations that are irreversible have retries disabled and
  go through the reservation and `uncertain` ledger. Inbox claims commit with
  the effect; duplicates are idempotent no-ops proven by tests.
- Build: `GOOS=linux GOARCH=arm64 CGO_ENABLED=0 go build -trimpath -tags
  lambda.norpc -ldflags="-s -w" -o build/<name>/bootstrap ./cmd/<name>`
  (`make build-arm64`).

## Tests

- Table-driven, named cases, deterministic clock and IDs, no sleeps, no
  network in unit tests. Domain packages ≥85% line coverage, application
  ≥75%.
- Every behavioural boundary ships with Tenant A, Tenant B and Platform
  positive and negative fixtures from `tenanttest.Paired`. The two tenants
  share identical aggregate, idempotency, event and content-hash IDs so that
  only scope can separate them. Mandatory negatives: missing, forged, stale,
  suspended, wrong-placement and mixed-scope contexts.
- Tests proving isolation are named `TestTenantIsolation...` so
  `make test-tenant-isolation` selects them. A cross-tenant effect, duplicate
  irreversible effect or credential leak is release-blocking, never
  quarantined as flaky.
- Fuzz targets for grammars and decoders keep their seed corpus in the test
  file; a fuzz failure adds its input permanently.
- Golden files live under `testdata/` with a documented regeneration command;
  a golden change without a contract-version change is a defect.

## Verification sequence

Run the narrowest tests first, then `make verify-fast` (gofmt, vet, race
tests, `archcheck`, `repocheck`), then `make verify` before opening a pull
request. `make verify` needs no cloud credential; if something only passes
against a live account, the design violates P-32.
