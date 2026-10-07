# Development Plan

Status: Proposed engineering practice for the `daily-ev-news-serverless-go`
repository from WP-1.1 onward; documentation-only rules apply now; no
application code, AWS resource or module identity is created before Gate G0

Last reviewed: 2026-09-24

This plan describes how the solutionized target is built: repository and module
structure, branching and review, environments and promotion, the test strategy,
quality gates and tooling, coding standards for Go on Lambda, the contract and
infrastructure workflow, and the definitions of ready and done. It contains no
calendar dates. Where the current platform repository
(`COPUR/daily-ev-news-agent`) already has a working engineering convention, this
plan adopts it unless the serverless architecture forbids it; section 13 lists
what was adopted and what deliberately differs. Sequencing comes from the
[Implementation roadmap](IMPLEMENTATION_ROADMAP.md) and the
[Implementation project plan](IMPLEMENTATION_PROJECT_PLAN.md); quality targets
come from the [Non-functional requirements](NON_FUNCTIONAL_REQUIREMENTS.md);
the rules behind every practice are the
[Architecture principles](ARCHITECTURE_PRINCIPLES.md) (cited as `P-nn`).

## 1. Ways of working at a glance

| Topic | Practice |
| --- | --- |
| Trunk | `main` is protected; all work lands through short-lived branches and pull requests with CODEOWNER approval; no direct, force or unsigned pushes |
| Unit of work | A work package (`WP-x.y`) decomposes into pull requests that each keep the build green and the previous binary compatible; a pull request never spans two bounded contexts' authority |
| Acceptance | A work package is accepted by gate evidence, not by merge (P-03, P-29) |
| Environments | Local deterministic → pull-request verification (no AWS) → ephemeral preview → `dev` → `stage` → `prod`; `recovery-safety` (ORG-11) promoted separately |
| Artifacts | Built once per protected commit, signed, promoted by hash (P-27) |
| Data | Synthetic Tenant A, Tenant B and Platform fixtures everywhere below production; production data never leaves production |
| Decisions | ADRs for anything in the change-gate list; thresholds recorded before measurement (P-04, P-05) |
| Documentation | Architecture, contracts and diagrams are verified artifacts changed in the same pull request as the code they describe (P-30) |
| Harness | Guides steer a change before implementation (`AGENTS.md`, principles, ADRs, task specs); sensors produce evidence after it (build, tests, analyzers, scans, cloud suites). When a defect repeats, add a fixture, test, guardrail or guide rather than a reminder (repeated-failure rule, adopted from the current platform's engineering harness) |

## 2. Repository and module plan

### 2.1 Identity and layout

- Repository: `COPUR/daily-ev-news-serverless-go`, private, `main` protected.
- Go module path: **undecided until G0** by rule; WP-1.1 records it in the
  scaffold ADR and `go.mod`. It is never reserved or published earlier.
- The canonical tree is the one in project plan section 5. After G0, WP-1.1
  scaffolds only shared foundations and the approved pilot paths:

```text
cmd/                    composition roots, one per deployable (added by its work package)
internal/<context>/     domain/ application/ adapters/{inbound,outbound}
internal/sharedkernel/  DataScope, TenantId, TenantContext, money, clock, correlation
internal/platform/      auth, config, eventing, telemetry, httpclient, awsclient (technical only)
contracts/              openapi/ commands/ events/ results/ (versioned transport contracts)
requirements/           requirements.yaml (generated from the Markdown baseline at WP-1.3)
infra/                  template.yaml, stacks/, policies/, environments/
migrations/             persisted-item migrators and legacy envelope translators
test/                   fixtures/ contract/ integration/ e2e/ fault/ migration/ tenantisolation/ skew/
tools/                  archcheck/ tracecheck/ releasecheck/ repocheck/
docs/                   architecture/ adr/ runbooks/ threat-model/ plus the existing package
.github/workflows/      pr-verify, preview, release, promote, rollback, teardown-preview, scheduled-assurance
```

- A `cmd/<deployable>` directory is created only by the work package that owns
  it, with its BOM ID, IaC function, execution role and requirement IDs in the
  same pull request (P-13). Empty or broadly permissioned deployables are never
  pre-created.
- Generic FN-EVT-01/02 outbox binaries, safety-intent dispatchers and Tenant
  Management fact dispatchers are reusable code; SAM deploys one immutable
  function and role per context, lane or fact. Shared packages are allowed,
  shared roles are not.

### 2.2 Package and dependency rules

| Layer | May import | Must not import |
| --- | --- | --- |
| `internal/<context>/domain` | Standard library; `internal/sharedkernel` primitives (opaque IDs, `DataScope`, money, locale, clock, correlation) | AWS SDK, Lambda events, `net/http`, JSON/DynamoDB annotations, provider SDKs, another context |
| `internal/<context>/application` | Its domain; its own port interfaces; shared kernel | AWS SDK, Lambda/API Gateway/SQS types, persistence records, HTTP DTOs, other contexts' internals |
| `internal/<context>/adapters/inbound` | Application commands/queries; `contracts/*`; `internal/platform` | Other contexts; outbound adapter internals |
| `internal/<context>/adapters/outbound` | Application ports; `internal/platform`; AWS SDK v2 minimal service modules | Domain mutation outside a port; other contexts |
| `internal/platform` | Standard library, AWS SDK v2, OpenTelemetry | Any business context |
| `cmd/<deployable>` | One context's inbound adapters plus platform composition | Business logic of any kind |

- Cross-context contracts live under `contracts/` and use primitive or contract
  types, never domain objects.
- Dependency admission (NFR-MNT-004): owner, license, vulnerability status,
  update cadence, binary-size and cold-start impact, and a written reason the
  standard library or a small local package is insufficient. No AWS SDK v1, no
  X-Ray SDK in new code, no CGO without an ADR.
- Exact versions everywhere: `go.mod` toolchain directive, `go.sum` committed,
  `go mod tidy` produces no diff, tool checksums in the tool manifest, GitHub
  Actions by full commit SHA.

### 2.3 Repository-owned tools

| Tool | Purpose | Introduced |
| --- | --- | --- |
| `tools/archcheck` | Syntax-only fitness analyzer (`go/parser`, no type information): import rules, cycles, context isolation, deployable mapping, scope-first ports, forbidden dumping grounds, `ObjectStorage` adapter placement | WP-1.2 |
| `tools/tracecheck` | Generates the traceability report from `requirements/requirements.yaml`; fails on orphan IDs, missing owners, unreferenced deployables/tables/queues/roles/alarms, missing `DataScope` on tenant-facing contracts | WP-1.3 |
| `tools/releasecheck` | Verifies bundle manifest, hashes, signatures, SBOM/provenance subjects and exact release SHA before promotion | WP-2.8 |
| `tools/repocheck` | Branch-naming standard, repository hygiene (user-home path literals, external e-mail literals, secret-like literals), dependency allowlist/forbidden list and inventory, documentation integrity including route-catalogue coverage (every `/v1` route appears in the API operation BOM and OpenAPI); the Go port of the current platform's `check_branch_naming`, `check_repo_hygiene`, `check_dependency_guardrails` and `check_docs_integrity` | WP-1.1 |
| `Makefile` | `verify-fast` (pre-integration: format, vet, unit, analyzer, repocheck; mirrors the current platform's `verify:fast`), `verify` (everything a pull request runs, locally), `test-unit`, `test-fuzz`, `test-tenant-isolation`, `test-contract`, `test-adapter`, `test-uat` (cloud smoke on a preview stack, the counterpart of the current `test:uat`), `test-harness` (model-gateway evaluation fixtures, the counterpart of `test:harness`), `build-arm64`, `package`, `sam-validate`, `preview-up` / `preview-down`, `docs-verify` | WP-1.1, WP-1.6 |

`make verify` on a clean clone must pass without cloud credentials (G1
evidence).

## 3. Branching, commits, reviews and decisions

### 3.1 Branches and commits

- Branch names follow the current platform's standard, enforced by
  `tools/repocheck`: the only long-lived branch is `main` (`master` and
  `develop` are not used in this repository); allowed prefixes are `feature/`,
  `bugfix/`, `hotfix/`, `release/`, `chore/`, `docs/`, `refactor/`, `test/`,
  `codex/`, `claude/` and `dependabot/`, plus the repository-specific `infra/`,
  `contract/`, `ci/` and `adr/`. Slugs are lowercase segments with digits and
  the separators `.`, `_`, `-` and `/`; start the slug with the bounded-context
  shorthand from the naming guardrails where one applies. Example:
  `feature/acquisition-source-policy-aggregate`.
  `codex/` and `claude/` are the two coding-agent prefixes and exist for the
  same reason: a branch opened by an agent session is named by its harness
  before any work is chosen, so the slug carries no bounded-context shorthand
  and the prefix is what identifies the origin. Everything else about the
  standard applies to them unchanged — same slug grammar, same one-branch
  one-pull-request rule, same review.
- Commit subjects use the same type prefix already in the repository history
  (`docs:`, `ci:`); imperative mood; body states the requirement IDs touched.
  Pull requests are squash-merged so `main` carries one commit per reviewed
  change with the pull-request number.
- A branch lives for one pull request. Long-running feature branches are not
  used; incomplete behaviour ships dark behind configuration that defaults off
  and is covered by tests in both states.

### 3.2 Pull requests

Every pull request states, in its description (from `CONTRIBUTING.md`):

1. Affected bounded context(s) and work package.
2. Requirement, NFR and principle IDs touched.
3. Authority implications: which writer, which scope, which epoch.
4. Failure modes introduced or changed and the fixtures that cover them.
5. Contract, persistence, IaC, IAM, alarm, runbook and cost impact, and every
   new infrastructure permission, secret, model, queue or bus topic (the
   current platform's change-checklist rule).
6. Evidence needed for acceptance and where it will be stored.
7. Confirmation that the narrowest relevant tests ran first, then
   `make verify-fast`, before the pull request was opened.

The target repository's `AGENTS.md` gains the same "Working rules" and
"Change checklist" sections as the current platform's, adapted to Go, Lambda and
the scope-first rules, in WP-0.0 (documentation) and WP-1.1 (enforcement).

Size guidance: one reviewable change, ideally under 400 changed lines of
non-generated code; contract or fixture additions may be larger when they are
mechanical. Generated files (contracts, renders, manifests) change in the same
pull request as their source.

### 3.3 Review rules

| Change touches | Required reviewers | Additional evidence |
| --- | --- | --- |
| Any code | One CODEOWNER for the path | Green `pr-verify`; evidence summary |
| Domain invariants or aggregate boundaries | Domain architecture owner | Table-driven transition tests |
| Tenant scope, `TenantContext`, keys, GSIs, object keys, cache or model keys | Tenant platform owner and security owner | Tenant A/B/Platform fixtures, analyzer clean |
| IAM, KMS, secrets, network egress, WAF, identity | Security owner and platform owner | Policy simulation and real-credential negatives |
| Contracts (OpenAPI, commands, events, results, persisted items) | Domain architecture owner and every consuming context owner | Compatibility report; migrator fixtures |
| Publication, OAuth, erasure, placement, restore (irreversible effects) | Security owner, SRE owner, product/domain owner | Receipt-before-effect and crash-window fixtures |
| Model tasks, prompts, gateway policy | AI/content owner and security owner | Schema, DLP, budget and hostile-corpus tests |
| IaC, workflows, promotion, rollback | SRE owner and platform owner | Change-set review; drift and rollback evidence |
| Architecture documents, diagrams, ADRs | Architecture owner | `verify_artifacts.py` clean; manifest regenerated last |

A reviewer approves against the principles by ID; a conflict is resolved by ADR
or amendment, never by waiver in a comment (P-05).

### 3.4 Decision records

- ADRs live in `docs/adr/` as `ADR-NNNN-<lower-kebab-slug>.md` from
  `docs/adr/template.md`, numbered to match the required-ADR register
  (0001–0015 existing decisions, 0016–0019 Media, renderer-container ADR next
  free) and indexed in `docs/adr/README.md` like the current platform's index.
  Status is `Proposed`, `Accepted`, `Superseded by ADR-NNNN` or `Rejected`.
- The template follows the current platform's section order — Status, Date,
  Context, Decision, Consequences, Related backlog items — and adds, under
  Consequences and Related items, the alternatives considered, the affected
  requirement/NFR/principle IDs, the fitness rule or fixture that enforces the
  decision, and the gate at which it is ratified.
- The two repositories keep independent ADR sequences; a cross-repository
  reference always names the repository (for example "serverless ADR-0012 Pool
  isolation", not to be confused with the current platform's ADR-0012
  observability backend).
- Numbers are allocated from `main` after rebasing; two open branches never
  claim the same number (roadmap risk R-25).

## 4. Environments and promotion

| Environment | Purpose | Provisioned by | Data | AWS authority |
| --- | --- | --- | --- | --- |
| Local | Unit, property, contract, adapter tests with DynamoDB Local or testcontainers where useful; deterministic clock and IDs | `make verify` | Fixtures only | None |
| Pull-request verification | Full deterministic job DAG, Arm cross-compile, package inspection, local smoke | `pr-verify.yml` | Fixtures only | None |
| Preview | Ephemeral tagged stack per trusted branch with cloud integration, fault, tenant-isolation and teardown tests; TTL enforced | `preview.yml`, `teardown-preview.yml` | Synthetic tenants A/B/Platform | Development preview role only |
| `dev` | First promotion of a release candidate; contract, migration dry-run, observability and teardown-safety tests | `promote.yml` | Synthetic | Development deploy role |
| `stage` | Production-like configuration; load, skew, memory tuning, duplicate/crash/replay, backup/restore, dependency denial, cost ceiling, offboarding, placement and rollback rehearsals; soak | `promote.yml` with protected approval | Production-shaped synthetic; no production secrets | Staging deploy role |
| `prod` | Canary through CodeDeploy on immutable versions and `live` aliases; signed deployment receipt | `promote.yml` with human approval | Production | Production workload deploy role |
| `recovery-safety` (ORG-11) | Q-30 lanes, FN-WRK-26, S3-02, DATA-20, SEC-32; deployed first in any safety-contract change | Separately protected environment | Evidence only | Recovery-safety deploy role |

Rules:

- Promotion consumes a release ID and hashes; nothing is rebuilt (P-27).
- Rollback is `rollback.yml` shifting the alias to the recorded prior version;
  data repair is a domain-owned runbook (P-28).
- A preview stack that outlives its TTL is an incident (NFR-DEP-006).
- Release admission, as in the current platform's release workflow, requires
  the release commit to equal the protected `main` tip, reads the effective
  branch rules (review with stale-review dismissal, strict required checks,
  force-push and deletion prevention) and fails closed if they are absent;
  candidate objects live under a `candidate/` prefix that is never a promotion
  input, and an existing release locator is never overwritten with different
  content (NFR-DEP-001).
- Deployment and promotion receipts and their verification output are retained
  for at least 90 days and, in production, for the package audit retention
  period.
- Release admission blocks on any HIGH or CRITICAL vulnerability finding in the
  bundle's modules or SBOM unless a reviewed exception with an expiry exists
  (the current platform's PLAT-009 policy; NFR-SEC-010).
- Release admission runs under a protected GitHub environment with required
  human reviewers and no administrator bypass, as the current platform's
  `production-release` environment does; that environment approves the
  package, and a separate protected environment approves each deployment.
- Each environment's log retention, alarms, budgets and quotas are explicit in
  IaC (NFR-OBS-004, NFR-CST-003).

## 5. Test strategy

### 5.1 Test families

| Family | Location | Proves | Runs in | Gate |
| --- | --- | --- | --- | --- |
| Unit | Package `_test.go` | Aggregate transitions and invariants, table-driven, deterministic clock and IDs; application orchestration with fake ports | Local, PR | G1 |
| Property and fuzz | Package tests with seeded corpora | URLs, money, Unicode/X length, state machines, serializers, event decoding, pagination tokens, `TenantId` grammar (128-bit parse, canonical re-encode, rejected variants) | Local, PR | G1 |
| Architecture fitness | `tools/archcheck` | Import rules, cycles, context isolation, deployable mapping, scope-first ports | PR | G1 |
| Contract | `test/contract` | OpenAPI lint and breaking-change comparison, JSON Schema compatibility, golden serializers for UI and providers, result-vector canonicalization, persisted-item migrators readable by current and rollback binaries, legacy envelope translation | PR | G1 |
| Adapter | `test/integration` (local emulators) | Repository, outbox/inbox, queue and object adapters against DynamoDB Local or testcontainers, with documented emulator gaps | Local, PR | G1, G2 |
| Tenant isolation | `test/tenantisolation` | Paired Tenant A / Tenant B / Platform fixtures through DTO, port, repository, event, queue, object, cache/model, projection and response mappings; identical IDs across tenants stay distinct; every negative selector fails closed | PR, preview | G1–G9 |
| Fault | `test/fault` | Duplicate, out-of-order, stale version, crash-before-ack, crash-after-effect, replay, lost stream wake, receipt-window crashes; one authoritative effect | PR (in-process), preview (cloud) | G2 |
| Cloud integration (UAT smoke) | `test/e2e` on preview stacks | The required cloud list in CI/CD §4: API/JWT allow-deny, Cognito and WAF, DynamoDB transactions and streams, EventBridge/SQS partial batches and DLQs, KMS denial, object validation chain, safety receipts, alarms and hooks, stack deletion | Preview, `dev` | G1, G2 |
| Load and skew | `test/skew` | One tenant dominating traffic, queue work, hot keys and model budget while conforming tenants meet NFR-TEN-002; drain under peak plus replay | `stage` | G2, G3, G9 |
| Migration | `test/migration` | Snapshot, transform, delta replay, count/hash/reference reconciliation, freeze, switch, rollback deltas, scope coverage | Preview, `stage` | G8 |
| Drills | Runbook-driven | Restore per tier, projection rebuild, key and secret rotation, offboarding and erasure, placement, canary rollback, break-glass | `stage`, `prod` game days | G2, G9 |

### 5.2 Fixture policy

- Fixtures are sanitized, deterministic and owned; the WP-0.2 dataset manifest
  is signed and names sampling limits. No production record, credential,
  publishing capability or model payload enters a fixture (NFR-CMP-006).
- Every behavioural boundary ships with Tenant A, Tenant B and Platform
  positive and negative fixtures (P-08). Missing, forged, stale, suspended,
  wrong-placement and mixed-scope cases are mandatory negatives.
- Golden files are regenerated only through the documented command and reviewed
  as a diff; a golden change without a contract-version change is a defect.
- Seeded fuzz corpora are committed; a fuzz failure adds its input to the
  corpus permanently.
- A cross-tenant effect, duplicate irreversible effect or credential leak is a
  release-blocking failure, never quarantined as flaky (NFR-TEN-001).

### 5.3 Coverage and quality thresholds

| Measure | Threshold | Source |
| --- | --- | --- |
| Domain package line coverage | ≥85% per package | NFR-MNT-002 (proposed, fixed at WP-1.1) |
| Application package line coverage | ≥75% per package | NFR-MNT-002 |
| Adapters | Covered by contract and cloud integration suites; no line target | NFR-MNT-002 |
| Architecture fitness | Zero violations | NFR-MNT-001 |
| Contract compatibility | Zero breaking changes without a new major version | NFR-DEP-008 |
| Race detector | `go test -race ./...` clean on the runner architecture (not an Arm execution test) | CI/CD §3.2 |
| Pull-request wall time | ≤20 minutes for the standard DAG | NFR-DEP-005 |

## 6. Quality gates and tooling

### 6.1 Pull-request job DAG

```text
metadata/hygiene
  ├─ go-quality (gofmt, gofumpt, go vet, staticcheck, golangci-lint, unit/fuzz/race, coverage gates)
  ├─ architecture-fitness (archcheck)
  ├─ tenant-isolation (paired fixtures, static scope rules)
  ├─ contract-compatibility (OpenAPI, JSON Schema, golden, migrators, result vectors)
  ├─ security-scan (govulncheck, CodeQL, gitleaks, dependency/license, IaC scan)
  ├─ docs-and-diagrams (verify_artifacts, links, manifest, catalogue IDs)
  └─ iac-policy (cfn-lint, Guard, role matrix, SEC-34, retain policies, default-bus denial)
         ↓
cross-compile-all-arm64 (GOOS=linux GOARCH=arm64 CGO_ENABLED=0, -trimpath -tags lambda.norpc -ldflags "-s -w")
         ↓
package-inspect-and-local-smoke (ELF AArch64 static, bootstrap at ZIP root, size budgets, no stray files, SAM template references)
         ↓
pr-evidence-summary (machine-readable, keyed by requirement IDs and commit)
```

Hygiene rejects: non-conforming branch names, `go mod tidy` drift, orphan or
missing requirement/BOM/ADR/diagram IDs, legacy CPO `tenantId` used as
`TenantId`, `global` or nullable tenant fallbacks, tenant identity in pooled
physical resource names, user-home path and external e-mail literals,
secret-like values, dependencies outside the allowlist, production identifiers
and unsafe example endpoints.

### 6.2 Toolchain

| Concern | Tool (BOM ID) | Pinning |
| --- | --- | --- |
| Build/test | Go toolchain (SW-01); `gofmt`/`go vet` (TOOL-03) | `go.mod` toolchain directive |
| Style and static analysis | `gofumpt`, `staticcheck`, `golangci-lint` (TOOL-04) | Exact versions and checksums |
| Vulnerabilities and secrets | `govulncheck` (TOOL-05), CodeQL Go (TOOL-06), gitleaks (TOOL-07) | Exact versions; action commit SHAs |
| SBOM and provenance | Syft or CycloneDX tool (TOOL-08), attestation tooling (TOOL-09) | One selected by ADR |
| Signing | AWS Signer (TOOL-10) | Signer profile and code-signing config |
| IaC | SAM CLI (TOOL-01), AWS CLI v2 (TOOL-02), `cfn-lint` and CloudFormation Guard (TOOL-11) | Exact versions; rule-pack hash |
| Diagrams | PlantUML (TOOL-12) via the pinned renderer container | `tools.lock.json` JAR checksum and image digest |
| Sizing | Lambda Power Tuning (TOOL-13) | Pinned deployment, deleted after use |
| Workflow building blocks | `actions/checkout`, `actions/setup-go`, artifact actions (TOOL-14); `configure-aws-credentials` (TOOL-15) | Full commit SHAs |
| Dependency updates | Dependabot/Renovate policy (TOOL-16) | Grouped, tested, runtime-lifecycle issues automated |
| Repository hygiene | `tools/repocheck` (branch naming, anonymity and secret literals, dependency allowlist, docs integrity) | Repository-owned and tested; rule files versioned beside it |

### 6.3 Scheduled assurance

Independent of pull requests: dependency, action-SHA and `provided.al2023`
lifecycle checks; CodeQL, secret, license and vulnerability rescans of active
releases; synthetic API/auth/source checks without publication side effects;
monthly IAM Access Analyzer and cost review; contract replay and projection
rebuild; result-signature and key-rotation vectors; SEC-34 delivery and Q-32
health; safety-receipt cross-account health; quarterly restore, erasure-ledger
and placement rehearsals; Power Tuning after material changes; expired-preview
deletion with residual-resource alarms.

## 7. Coding standards for Go on Lambda

### 7.1 Composition and lifecycle (P-24)

- `cmd/<deployable>/main.go` builds configuration, AWS SDK v2 clients, HTTP
  transports, serializers and the handler once, outside the handler function,
  and injects them. Nothing request-, user-, tenant- or secret-specific is
  stored in package-level state.
- Configuration is loaded once into an immutable typed struct; secrets are
  fetched by exact ARN at initialization or on first use with a bounded cache
  lifetime, never embedded in environment variables or logs.
- Every handler respects `context.Context` cancellation; function timeout is
  shorter than the SQS visibility timeout and every upstream budget, with room
  for retry variance.
- Build command for every deployable:

```bash
GOOS=linux GOARCH=arm64 CGO_ENABLED=0 \
  go build -trimpath -tags lambda.norpc -ldflags="-s -w" \
  -o build/<handler>/bootstrap ./cmd/<handler>
```

### 7.2 Scope-first APIs (P-06, P-07)

- Every tenant-owned application command, query, repository method, object
  reference, cache key and model task takes `TenantContext` or `DataScope` as an
  explicit parameter; there are no scope-less overloads.
- `TenantId` is a validated value type constructed only by the shared-kernel
  parser (`^tnt_[0-7][0-9A-HJKMNP-TV-Z]{25}$`, 128-bit parse, canonical
  re-encode); raw strings never cross a port boundary.
- Keys are built by adapter functions from scope plus aggregate identity; no
  caller supplies a raw partition key, S3 key or prefix.
- Platform reference reads take an explicit immutable version-bound reference;
  a tenant transaction never writes platform scope.

### 7.3 Domain modelling (P-11, P-12)

- Aggregates expose intention-revealing methods that return domain events or
  typed errors; invariants are enforced inside the aggregate, not in handlers.
- Domain types carry no serialization tags; persistence records, HTTP DTOs,
  event contracts, UI serializers and provider DTOs are separate types with
  explicit mapping functions and golden tests.
- Money is integer minor or micro units plus currency; never floating point.
- Time comes from an injected clock in UTC; IDs come from an injected generator;
  both are deterministic in tests.
- State machines are explicit types with a transition table and a test that
  enumerates every legal and illegal transition.

### 7.4 Errors, logging and telemetry (P-25)

- Errors are typed and carry a stable `errorCode`; wrapping preserves the
  chain; payloads, prompts, tokens and article bodies never appear in error
  strings.
- Logging uses `log/slog` with the required JSON field set (NFR-OBS-001);
  correlation and causation IDs propagate through every hop; tenant work logs
  the opaque `tenantId`, `cellId`, scope kind and epochs.
- An error reaches a log as the stable codes and details of the typed errors
  in its chain, never as its `Error()` text, which at a transport is often
  the caller's (a JSON decoder names the unknown field it refused). Inbound
  adapters render a cause through `internal/platform/httpjson.Cause`;
  `archcheck` rule `log-cause` refuses `Error()` text or an error value
  handed to a log call in `adapters/inbound` (SR-2).
- An error that an inbound adapter's `typedCause` cannot name, because it is
  declared in `adapters/outbound` or in a package the adapter may not import,
  implements `httpjson.Coded`: a stable `CauseCode()` and a `CauseDetail()`
  written in this repository from constants, never the input it refused.
  `httpjson.Cause` renders it as `code: detail` and its cause by the same
  rules (N-67).
- Metrics use bounded dimensions only; per-tenant analysis goes through the
  usage ledger and structured logs, never a metric dimension.
- Traces use OpenTelemetry/ADOT; the X-Ray SDK is not added to new code.

### 7.5 Serialization and contracts (P-14)

- JSON decoding is strict: unknown fields are rejected on contracts with a
  closed schema; numbers that represent money or counts decode into integer
  types; sizes are bounded before decoding.
- Every contract type has an explicit major version in its name, a schema file
  under `contracts/` and a compatibility test; discriminated unions carry
  `DataScope` and, where required, authority and placement epochs.
- Pagination tokens, presign tokens and idempotency keys are opaque, scoped
  and signed or generated server-side.

### 7.6 Concurrency, retries and idempotency (P-15, P-21)

- Concurrency is bounded and cancellable; no unbounded goroutine fan-out inside
  a handler.
- SDK retries are bounded and explicit; provider `create` operations that are
  irreversible have retries disabled and go through the reservation and
  `uncertain` ledger.
- SQS handlers return partial-batch failures naming only the failed item; a
  transport batch may hold independent tenants, an application batch never
  mixes scopes.
- Inbox claims are committed with the effect; duplicate deliveries are
  idempotent no-ops proven by tests.

### 7.7 Testing conventions

- Table-driven tests with named cases; one assertion concern per case; no
  sleeps or real clocks; no network calls in unit tests.
- Paired-tenant helper builds Tenant A, Tenant B and Platform fixtures with
  identical aggregate, idempotency, event and content-hash IDs.
- Golden files under `testdata/` with a documented regeneration command.
- Emulator gaps (IAM, streams semantics, KMS, CodeDeploy) are documented next
  to the adapter test and covered in the preview cloud suite.

### 7.8 Secrets recipe (adopted from the current platform)

- `.env.example` and local configuration carry only non-secret defaults; a real
  secret never lives in a local `.env`, in source or in an environment variable
  committed anywhere.
- Runtime secrets are read by exact ARN from Secrets Manager or Parameter Store
  at initialization or first use with a bounded cache; list and read APIs return
  masked values only.
- Never print a secret; log key names and metadata only.
- On any exposure (chat, commit, CI log, screenshot, issue) rotate immediately,
  then revoke the old credential and confirm dependent services recover.
- If it is unclear whether a value is secret, treat it as secret until reviewed.
- gitleaks, the secret-pattern gate and `tools/repocheck` enforce the recipe in
  CI; the current platform's `/system/secrets` runtime API pattern is replaced by
  Secrets Manager with workload identity (its PLAT-005 target state).

## 8. Contract and infrastructure workflow

### 8.1 Contract changes

1. Propose the change in `contracts/` with schema, examples and the consuming
   contexts named; discriminate scope, authority and placement fields.
2. Run compatibility: additive changes keep the major version; breaking changes
   create a new major with an overlap window and consumer migration plan.
3. Update golden serializers, migrators and translation fixtures; prove the
   rollback binary still reads active versions (NFR-DAT-005).
4. Producers deploy before consumers only when consumers tolerate the additive
   schema; otherwise expand → migrate → contract (P-28).
5. Retire the old major only after replay, DLQ and retention windows expire,
   in a separately approved release.

### 8.2 Infrastructure changes

- Stack units follow the solution deployment architecture: `foundation`,
  `edge-identity`, `tenant-control`, `data-<context>`, `eventing`, `workflow`,
  `compute-<context>`, `observability`, `recovery-safety`, `recovery`. Each
  resource carries owner, deletion policy, data class, recovery rule, cost tag
  and least-privilege role.
- Every function declares runtime `provided.al2023`, architecture `arm64`,
  memory, timeout, ephemeral storage, reserved or maximum concurrency, SQS batch
  and visibility settings, tracing, log group and retention (except FN-WRK-21,
  which must have none), version, alias, CodeDeploy preference and code-signing
  config.
- Policy checks reject wildcard IAM without a documented exception, missing
  retain policies, AWS-owned keys on EventBridge targets, default-bus workload
  access, missing Cognito WAF association and deletion protection, and any
  physical resource name that contains a tenant identifier.
- Change sets are reviewed before execution; GSI backfills are observed
  separately from traffic shifts; `UPDATE_ROLLBACK_FAILED` follows the
  protected runbook, never a blanket retry.
- Sizing starts from the initial hypotheses (API 512 MB/10 s; scheduler
  256 MB/10 s; source fetch 512–1,024 MB/60 s; content 1,024–1,769 MB/120 s;
  outbox/projection 256–512 MB/30 s; publication 512 MB/30 s) and is replaced
  by Power Tuning evidence.

### 8.3 Dashboard and Viewer front end

The target dashboard, including the Media Viewer and Manager (WP-7A.6), is
built on the current platform's decoupled SPA baseline rather than a new
stack:

- Vite + TypeScript, `vitest`, `tsc --noEmit`, and a build that runs typecheck,
  tests and the DOM XSS sink guard (`test:security`) before bundling; Node 24 LTS
  for tooling.
- Authorization code + PKCE only; access, refresh and ID tokens and any
  sender-constraining key are held in memory and never serialized to browser
  storage; a reload requires a new login; proof injection, nonce retry and 401
  refresh live in one token manager. Whether the target keeps DPoP-bound tokens
  is decided in ADR-6 (NFR-SEC-001).
- Strict CSP; no inline HTML or SVG rendering of tenant content; previews come
  from renditions or the read adapter; no storage key or capability is held
  client-side except the ADR-17 exception.
- The SPA is deployed from S3/CloudFront as static assets (S3-03) and versioned
  with the same release bundle so UI and contract versions promote together.

### 8.4 Runbooks

Every alarm names a runbook (NFR-OBS-005). Runbooks follow the current
platform's structure: triage steps that start from the firing rule and its
labels, the dashboards and traces to open, the smallest bounded fix, explicit
resolution criteria (the SLI stays below threshold for its full evaluation
window; delayed outbox items are dispatched or dead letters have an audited
outcome), and forbidden actions — never broaden CORS, scopes, origins or proxy
ranges to clear an alert, never copy tokens, proofs or secret values into a
ticket, never replay a dead letter outside the audited replay path, and never
repair data outside a domain-owned command. Operator commands that mutate
authority (manual runs, retries, source disablement, Media revoke or hard
delete) require an idempotency key, a reason and an explicit human confirmation
bound to the exact command; approval for one action never authorizes another.

## 9. Definitions of ready and done

### 9.1 Definition of ready (before a work package starts)

- Requirement, NFR and principle IDs are named, with an accountable owner.
- Bounded context, aggregates, invariants, commands, facts and authority are
  written down; scope classification (tenant or platform) is explicit.
- Contracts affected are identified; consumers are named.
- Fixtures exist or are specified, including Tenant A/B/Platform negatives.
- Failure modes, rollback behaviour and reconciliation are described.
- IaC, IAM, KMS, alarm, runbook, data-class and cost impact are known.
- Dependencies on gates and ADRs are satisfied or explicitly waived by ADR.

### 9.2 Definition of done (from project plan §8, made concrete)

- Unit, property, contract, adapter and fault tests pass; coverage thresholds
  met; architecture fitness, tenant isolation, security and secret gates clean.
- Contracts, migrators and compatibility reports updated; rollback binary
  compatibility proven.
- IaC merged with explicit limits, roles, alarms and retention; policy checks
  clean; change set reviewed.
- Traceability updated: code, ADR, diagrams, tests, gate and evidence linked;
  `tracecheck` clean.
- Cost, capacity, data classification, retention, admission/usage and
  offboarding/restore impact updated.
- Rollback and reconciliation exercised in preview or staging as the gate
  requires.
- Documentation source and render synchronized; manifest regenerated last.
- No production credential, data or external publication used anywhere.

## 10. Practice by milestone

| Milestone | Engineering deliverables that must exist | Work packages |
| --- | --- | --- |
| M0 | Documentation-only rules (this plan, principles, NFR register); ADR template usage; ID discipline; fixture manifest specification | WP-0.0, WP-0.2, WP-0.3 |
| M1 | Module identity; scaffold with governance files (CODEOWNERS, CONTRIBUTING, SECURITY, `.tool-versions`, `tools.lock.json`, dependabot policy, branch/ruleset and release policies); `archcheck`; contract toolchain and `tracecheck`; OIDC roles; SAM baseline with health/query function, canary and rollback; developer harness and `make verify` | WP-1.1–1.6 |
| M2 | Fault, tenant-isolation and skew suites; outbox/inbox and queue test harnesses; identity fixtures; observability schema enforcement; backup/restore drill automation; `releasecheck` and the build-once promotion pipeline with signed receipts | WP-2.1–2.8 |
| M3 | Cloud benchmark harness; Power Tuning procedure; golden serializer suite for EPDK/CPO; hostile-endpoint fixtures | WP-3.1–3.4 |
| M4–M6 | Per-context fixture families; parity comparison tooling against Node; model gateway eval corpus; publication fault harness with non-production channel | WP-4.x–6.x |
| M7A | `ObjectStorage` adapter contract suite and probe fixtures (including hostile S3-compatible endpoints); Media state-machine tests; drift-classification fixtures | WP-7A.0–7A.8 |
| M7 | Catalog and CPO invariants suites; lifecycle drill automation with Media participant lanes | WP-7.1–7.5 |
| M8 | Migration fixtures per cohort: snapshot, transform, delta replay, reconciliation, rollback translator | WP-8.x |
| M9 | Game-day runbooks, scheduled assurance fully active, cost and quota review automation | WP-9.1–9.6 |

## 11. Pre-G0 rules that apply now

Until Gate G0 is recorded, `AGENTS.md` governs: no application code, AWS
credential, deployment workflow, provider token, certificate, APK material,
production payload or live runtime data; status vocabulary preserved; frozen
diagram paths untouched; every documentation change verified with
`python3 scripts/verify_artifacts.py` and `scripts/verify_rendered_diagrams.sh`,
manifest regenerated last, CODEOWNER approval obtained. This plan becomes
executable in WP-1.1 and is rebaselined at every gate together with the
roadmap.

## 12. Risks to the development process

| Risk | Mitigation |
| --- | --- |
| Gates become box-ticking under schedule pressure | Evidence is machine-readable and keyed by requirement ID; a gate cannot pass without it; schedule pressure never moves a security, authority or recovery gate (P-03) |
| Analyzer and fixture suites grow slower than the code they protect | Fitness and isolation rules are part of the definition of done for the work package that introduces the pattern, not a later hardening task |
| Emulator gaps hide cloud behaviour | Every adapter test documents its gap and the preview suite covers it; preview is part of the merge gate for trusted branches |
| Two teams allocate the same IDs or contract majors | Allocate from `main` after rebasing; hygiene job rejects duplicates |
| Rollback compatibility eroded by "small" schema changes | Migrator fixtures and the rollback-binary read test run on every pull request touching persistence |
| Pull-request time grows past the budget and reviewers batch changes | Parallel DAG, cached toolchains and a wall-time alarm at NFR-DEP-005; slow suites move to preview or scheduled assurance with an explicit gate mapping |

## 13. Alignment with the current platform's engineering conventions

The current platform repository is authoritative for how this team already
works. The table records what this plan adopts from it and what deliberately
differs because the serverless architecture requires it.

| Convention in `daily-ev-news-agent` | Adopted here | Difference and reason |
| --- | --- | --- |
| Branch naming standard and `check_branch_naming` | Yes (section 3.1, `tools/repocheck`) | `master`/`develop` are not used; `infra/`, `contract/`, `ci/`, `adr/` prefixes added for IaC, contract and decision work |
| Repository hygiene: anonymity and secret-literal guard | Yes (section 6.1) | Same rule set, Go implementation |
| Principles verified by script (`verify_principles.mjs`) | Yes: principles doc section 13 maps every principle to a check | Checks are `archcheck`, `tracecheck`, `repocheck`, `verify_artifacts.py` rather than a single script |
| Dependency guardrails: allowlist, forbidden packages, inventory | Yes (sections 2.2, 6.1) | MongoDB/messaging policy checks do not apply; AWS SDK v2 minimal-module rule replaces them |
| Architecture, boundary and DDD/hex guardrails | Yes (`archcheck`) | Scope-first `TenantContext`/`DataScope` rules added; no Mongoose/Express equivalents |
| Documentation integrity guardrail (links, terminology, PlantUML blocks) | Yes (`verify_artifacts.py`, `repocheck`) | Render provenance and byte-for-byte checks are stronger and gated by the renderer-container ADR |
| `verify:fast` before integration; full CI after | Yes (`make verify-fast` / `make verify`) | — |
| Engineering harness: guides and sensors; repeated-failure rule | Yes (section 1) | — |
| Secrets recipe | Yes (section 7.8) | Runtime secret API replaced by Secrets Manager with workload identity |
| ADR template (Status, Date, Context, Decision, Consequences, Related backlog items) and `ADR-NNNN` file naming with an index | Yes (section 3.4) | Independent numbering per repository; cross-references name the repository |
| Release admission: exact protected tip, branch-rule verification fail closed, quarantine candidate namespace, no locator overwrite, 90-day receipt retention, build once and promote by digest | Yes (section 4) | Artifacts are signed ZIP bundles in a content-addressed bucket promoted by hash, not container images by digest |
| Service-level TDD/coverage guards, UAT smoke, harness evaluation fixtures | Yes (sections 5.1, 5.3; model eval corpus in M4–M6) | Coverage thresholds are per Go package |
| Observability cardinality policy and SLO burn-rate alerting | Yes (NFR-OBS-003, NFR-AVL-001) | CloudWatch/EMF and OpenTelemetry/ADOT instead of Prometheus/Loki/Tempo |
| Local-first operation (replica-set MongoDB, Compose) | Partially: local deterministic harness with DynamoDB Local or testcontainers, `make verify` without cloud credentials | IAM, streams, KMS and CodeDeploy semantics cannot be proven locally; preview stacks are part of the merge gate for trusted branches |
| Eventing guardrails (MongoDB outbox, Kafka/RabbitMQ) | Semantics adopted (transactional outbox, at-least-once, durable inbox); transport differs | DynamoDB Streams, EventBridge and SQS replace MongoDB/Kafka/RabbitMQ; the legacy envelope is translated at the boundary |
| Backlog ID families (`DDD-EDA-`, `PLAT-`, `REL-`, `HARN-`, `ARCH-`) | Referenced as program dependencies (roadmap R-26); M0/G0 is the current backlog's ARCH-001 | Target work is tracked as `WP-x.y` against gates; the two ID spaces are not merged |
| `AGENTS.md` working rules and change checklist | Yes (section 3.2; target `AGENTS.md` extended in WP-0.0/WP-1.1) | Rules reference Go packages, Lambda and scope-first ports instead of Express, Mongoose and Kubernetes clients |
| Decoupled SPA: Vite/TypeScript, memory-only tokens, PKCE, DPoP, DOM XSS sink guard | Yes (section 8.3) | Identity provider and token binding are settled by ADR-6; static hosting on S3/CloudFront instead of a Compose/Kubernetes service |
| Runbook structure, incident resolution criteria, security-denial handling, governed operator commands (`202`, idempotency key, reason, confirmation phrase) | Yes (section 8.4) | Kubernetes and MongoDB-specific steps do not carry over; the same rules apply to Lambda aliases, DynamoDB outbox and SQS DLQs |
| Vulnerability blocking (npm audit high, Trivy HIGH/CRITICAL) and protected release environment | Yes (section 4; NFR-SEC-010) | govulncheck and SBOM scanning of Go modules replace image scanning |

