# Package Review Log

Status: Running record of reviews and refactors of the project's documents;
append an entry per review

Last reviewed: 2026-09-07

## 2026-09-07 — Re-analysis after the Pool merge and the current-platform sync

Inputs: the seven project documents; `COPUR/daily-ev-news-serverless-go` at
`47eff50` (Pool merged, PR #2 open); `COPUR/daily-ev-news-agent` docs newly
synced (principles, CI/CD, harness, ADR series, observability, DDD/hex plan,
production readiness, security/anonymity plan, eventing guardrails).
Precedence chosen: Pool baseline normative for the target; engineering
conventions harmonized toward the current platform unless the target
architecture forbids it; refactors written in place.

### Findings

| # | Document | Finding | Action |
| --- | --- | --- | --- |
| F-1 | TENANCY_FOUNDATION.md | Superseded in substance by the Pool architecture; proposed a forbidden `platform` sentinel, `custom:tenant_id`, a `Tenant` aggregate in Identity/Administration and WP-2.9; its TEN-001..006 collide with repository TEN-001..010 | Replaced with a superseded pointer that maps every former section to its Pool or Media location and lists what survives (SEC-35..37 controls, SEC-MEDIA-001) |
| F-2 | MEDIA_AND_DOCUMENT_STORAGE_ARCHITECTURE.md | Written pre-Pool: presigned GET reads, Conditional scanning with `unscanned`, `onBehalfOfTenantId`, quotas inside Media, cost by resource tag, ADR-12..16 and BOM/DIA IDs all colliding; model D not expressed as the package's object-owning-context pattern; tenant-owned validation undefined | Rewritten as revision 2 with stable section numbering: object pattern for model D, import-to-validate or reference-only for models A/B/C (ADR-17), read adapter, platform-administration route, entitlement/DATA-12, holdings and participant lanes, usage-ledger cost, CMD-MED/EVT-MED catalogue, WP-7A.0..7A.8, non-colliding IDs |
| F-3 | MEDIA_STORAGE_PACKAGE_DELTAS.md | Every proposed ID collided with the current BOM (FN-API-09, FN-WRK-13..16, DATA-10, S3-07, Q-15..17, EDGE-12/13, RB-15..17, DIA-011, ADR-12..16); rows targeted pre-Pool section layouts; the CPO tenant-route row contradicted the `CpoExecutionShardId` rule | Rewritten as revision 2 from the actual BOM inventory (FN-API-15, FN-WRK-31..34, DATA-24, Q-33/34, SEC-35..38, NET-15, OBS-13, RB-23/24, AI-10, DIA-039); rows re-targeted to current sections; CPO row withdrawn; new documents added to the document set |
| F-4 | IMPLEMENTATION_ROADMAP.md | Referenced the old SEC-MEDIA IDs; did not know about the current-platform sync, its open readiness backlog, or the stale package copy in that repository | Updated section 1, REC-07/17/18, WP-0.0 and WP-0.1 rows, M7A rows with allocated IDs; added risks R-26 (current-platform readiness gaps during the strangler period) and R-27 (stale pre-Pool package copy); backlog now ten steps; roadmap page republished |
| F-5 | DEVELOPMENT_PLAN.md | Branch prefixes, ADR file naming and template diverged from the current platform's enforced standard; no equivalent of its repo-hygiene, dependency-allowlist and docs-integrity guardrails, `verify:fast`, harness rule or secrets recipe; release admission lacked the branch-rule fail-closed check | Adopted the branch standard (plus `infra/`, `contract/`, `ci/`, `adr/`), `ADR-NNNN-<slug>.md` with the current template order and an index, `tools/repocheck`, `make verify-fast`, harness guides/sensors and repeated-failure rule, secrets recipe (§7.8), release admission rules and 90-day receipt retention; added §13 alignment table |
| F-6 | ARCHITECTURE_PRINCIPLES.md | Lacked the current platform's compliance-first collection and local-first verification principles and an automated-verification mapping | Added P-31 (compliance-first acquisition) and P-32 (local-first verification), a mapping of the current platform's seven principles to target principles (§12) and an automated-verification table (§13) |
| F-7 | NON_FUNCTIONAL_REQUIREMENTS.md | Availability SLO lacked the burn-rate alerting and health-route exclusion the current platform already uses; cardinality policy less specific; no acquisition-compliance requirement; release-admission and receipt-retention rules absent | Harmonized NFR-AVL-001/010, NFR-OBS-003/008, NFR-SEC-006, NFR-DEP-001; added NFR-CMP-007; gate matrix updated |
| F-8 | Project knowledge base | `daily-ev-news-agent/docs/aws-serverless/` is the pre-Pool copy of the package (no tenancy, single-context cutover); two divergent copies are now searchable | Recorded as roadmap risk R-27 and backlog step 3; recommend excluding that folder from the sync or replacing it with a pointer in the repository |
| F-9 | Cross-repository ADR numbering | `ADR-0012` means the observability backend in the current platform and Pool isolation in the serverless plan | Independent sequences kept; rule added that cross-repository references name the repository |

### Verification performed

All NFR, principle, SLO, WP-7A, REC, ADR and allocated BOM IDs cited across the
seven documents resolve; Markdown tables are well formed; Media revision 2
keeps sections 1–19 so existing section references hold; the roadmap page was
republished with the same edits.

### Open items for the owners

1. Decide whether `TENANCY_FOUNDATION.md` enters the repository at all (the
   roadmap assumes it stays out; the pointer lives in the project).
2. Exclude or retire the stale `docs/aws-serverless/` copy in
   `daily-ev-news-agent` (R-27).
3. Confirm the harmonization choices that carry a cost: `tools/repocheck` as a
   Go port of four current scripts, and the 90-day receipt retention floor.
4. Draft ADR-16 and ADR-17; both now block WP-7A.0 rather than G0.

## 2026-09-07 — Second pass after additional current-platform sources were synced

New inputs since the first pass: `AGENTS.md`, `README.md`, `BACKLOG.md`,
`ROADMAP.md` and `ui/` from `daily-ev-news-agent`, plus `docs/RUNBOOK.md`
read in full. Neither repository received new commits (serverless `main` at
`47eff50`; PR #2 still open and blocked; agent `master` at `07fc717`).

### Findings

| # | Document(s) | Finding | Action |
| --- | --- | --- | --- |
| F-10 | Roadmap | The current platform tracks G0 as backlog item ARCH-001 at priority P2 behind the P0 reliability items (REL-001..003); M0 competes for the same people; PLAT-011 (explicit `schemaVersion`/`aggregateVersion`) gates the legacy envelope translator | M0 cross-referenced to ARCH-001; R-26 extended with capacity contention and PLAT-011; M4 note added; roadmap page republished |
| F-11 | Roadmap, NFR, development plan, Media | The current SPA authenticates with Keycloak OAuth 2.1 + PKCE and DPoP-bound, memory-only tokens; the target package assumes Cognito with a JWT authorizer, which cannot validate sender-constrained tokens without a Lambda authorizer | Identity-provider and token-binding continuity made an explicit ADR-6 decision (roadmap §6, NFR-SEC-001 `Decision pending`, NFR §14); SPA baseline adopted for the dashboard and Media Viewer (development plan §8.3, Media §9) |
| F-12 | Roadmap | Stale copies also include `docs/GO_AWS_SERVERLESS_REPOSITORY_PLAN.md`, and the current README, ROADMAP, BACKLOG and docs index link to them | R-27 and backlog step 3 widened to the four index files and both copies |
| F-13 | Development plan, principles | Current `AGENTS.md` change checklist (narrowest tests first, then `verify:fast`; document every new permission, secret, model or topic) and harness rules were only partly reflected | PR description items 5 and 7 added; target `AGENTS.md` extension scheduled in WP-0.0/WP-1.1; alignment table rows added |
| F-14 | Development plan, NFR | Current release workflow blocks on HIGH/CRITICAL vulnerability findings and runs admission under a protected `production-release` environment; the target only had response-time targets | NFR-SEC-010 gains the blocking rule (PLAT-009 parity); development plan §4 gains the blocking rule and protected release environment |
| F-15 | NFR, development plan, principles | RUNBOOK conventions absent from the target: public status-only `/health` and `/ready`, operations scope for verbose health and metrics, incident resolution criteria, security-denial handling rules, governed operator commands (`202`, idempotency key, reason, confirmation phrase, no cross-action authorization) | NFR-OBS-009 added; NFR-OBS-007 extended; development plan §8.4 runbooks; P-21 implications extended |
| F-16 | Development plan | `repocheck` lacked route-catalogue coverage; no counterparts of `test:uat` and `test:harness` | Added to `tools/repocheck` and the Makefile targets |

### Verification performed

All NFR (102), principle (32), SLO, WP-7A, REC, ADR and allocated BOM IDs
resolve across the seven documents; every NFR appears in the gate matrix;
tables are well formed; the roadmap page carries the same edits.

### Open items for the owners (in addition to the first pass)

5. ADR-6 must be drafted with the identity-provider continuity question
   (Keycloak/DPoP versus Cognito) as its first alternative, not as an
   afterthought; it is now a `Decision pending` NFR row.
6. Decide the priority relationship between ARCH-001 (P2) and REL-001..003
   (P0) explicitly at the first rebaseline; the roadmap assumes M0 proceeds in
   parallel with the reliability work but on the same team.

## 2026-09-07 — WP-0.0 landing pass (branch `docs/wp-0.0-package-consolidation`)

Inputs: the six root-level drafts dropped into the repository working tree
after the second review pass; `main` at `47eff50`; PR #2 open and mergeable
with no review decision. Rule applied: `AGENTS.md` and development plan §11
forbid application code, a Go module identity, IaC or AWS resources before
G0, so this pass executes roadmap section 9 steps 2 and 4 and hardens the
verification gate; it writes no Go.

### Actions

| # | Action | Result |
| --- | --- | --- |
| A-1 | Moved the principles, NFR register, development plan, roadmap (renamed from `IMPLEMENTATION_ROADMAP_1.md`), Media architecture revision 2 and this log into `docs/aws-serverless/`; added them to the package document set and the root README | Sibling links resolve; package is 36 files / 15 documents |
| A-2 | Removed the Media document's links to `TENANCY_FOUNDATION.md` and `MEDIA_STORAGE_PACKAGE_DELTAS.md`, which stay out of the repository per roadmap section 9 step 2; linked the ADR drafts instead | No broken local links |
| A-3 | Created `docs/adr/` with the template (current-platform section order plus alternatives, affected IDs, enforcement and ratifying gate), the index for 0001–0020, and `Proposed` records ADR-0016 (credential policy), ADR-0017 (validation and read path), ADR-0018 (allowlist stub, empty list), ADR-0019 (public delivery, Deferred), ADR-0020 (renderer container stub for the architecture owner) | Roadmap step 4 done; thresholds in 0016/0017 (90-day rotation, 512 MiB import bound, 1% copier trigger) are recorded before measurement as `Proposed` |
| A-4 | Created `docs/gates/` with G0 `Not held` and its twelve-row evidence checklist and sign-off table | Machine-readable G0 record |
| A-5 | Extended `scripts/verify_artifacts.py`: pre-G0 boundary (Go sources, `go.mod`, Makefile, post-G0 top-level directories, IaC templates, credential and APK file types, deployment or AWS-credential tooling in any workflow) enforced until G0 is `Approved` with every evidence row accepted and every sign-off filled; ADR name, status, date, section and index checks; `Status:`/`Last reviewed:` header checks for package and gate documents; every workflow file (not only `artifact-integrity.yml`) checked for pinning, read-only permissions and no OIDC | Required-file list and provenance counts raised to 36/15 |
| A-6 | Added the source-only proposal table (DIA-011..038 from PR #2, DIA-039 Mermaid view) to the diagram catalogue; no `.puml` or SVG path changed | Freeze intact |
| A-7 | Extended `AGENTS.md` with the working rules and change checklist (F-13) and `CONTRIBUTING.md` with the pull-request description items and ADR/gate record paths | — |
| A-8 | Updated `docs/SOURCE_PROVENANCE.md` with the consolidation section and roadmap section 1 with the new repository state | — |

### Not done in this pass and why

| # | Item | Reason | Owner action |
| --- | --- | --- | --- |
| N-1 | Apply the Media storage package deltas (revision 2) to the BOM (FN-API-15, FN-WRK-31..34, DATA-24, Q-33/34, SEC-35..38, NET-15, OBS-13, RB-23/24, AI-10), the traceability register (MEDIA-001..014, SEC-MEDIA-001, SLO-MEDIA-01..05) and the catalogue | The deltas document is not in the repository; rows cannot be reconstructed faithfully from the Media document alone | Add the deltas document to the branch or apply its rows in a follow-up pull request |
| N-2 | Author `aws-media-storage.puml` for DIA-039 | PR #2's proposal syntax gate (`verify_proposed_plantuml.sh`) is not on `main`; a source without a syntax check would be unverified | Decide PR #2 (roadmap step 1), then add the source under the proposal path |
| N-3 | Decide PR #2 | Owner decision; the branch is mergeable with no review recorded | Merge as source-only proposals or close with the catalogue carried into WP-0.7 |
| N-4 | Retire the stale package copies in `daily-ev-news-agent` (R-27) | Different repository | Roadmap step 3 |
| N-5 | Any Go code, module path, Makefile, SAM template or AWS resource | Forbidden before G0 and now rejected by the verifier | Record G0 in `docs/gates/G0.md` after M0 evidence |

### Verification performed

`python3 scripts/verify_artifacts.py --write-manifest` then
`python3 scripts/verify_artifacts.py` pass on the branch; `sh -n
scripts/verify_rendered_diagrams.sh` passes; the ten rendered SVGs and the two
current-platform snapshots are byte-unchanged; a smoke test that adds a
throwaway `go.mod`, `cmd/x/main.go` and a workflow line referencing
`configure-aws-credentials` makes the verifier fail with the expected
pre-G0 boundary errors and passes again after removal.

## 2026-09-07 — M1 foundation under the owner's pre-G0 implementation exception

Input: the repository owner's reaffirmed instruction to start implementation
before G0. Rule applied: the instruction is recorded as a bounded exception
(ADR-0021, `docs/gates/G0.md`) rather than an unrecorded waiver; the cloud
boundary stays closed; everything built is Proposed code with no authority.

### Actions

| # | Action | Result |
| --- | --- | --- |
| B-1 | Recorded the owner exception in `docs/gates/G0.md` (grantor, date, scope, exclusions, confirmation) and ADR-0021 (module identity `github.com/COPUR/daily-ev-news-serverless-go`, scope of the first slice, identifier-spelling exception, empty dependency allowlist) | `scripts/verify_artifacts.py` now runs a two-tier boundary: code tier lifted by the exception, cloud tier locked until `Status: Approved` |
| B-2 | `internal/sharedkernel`: `TenantId` (30-character grammar, exact 128-bit parse, canonical re-encode, server generation from injected clock and entropy), sealed `DataScope` with `TenantScope`/`PlatformScope` whose zero values are invalid, `GrantSet`, `ActorPrincipal`/`SystemPrincipal`, `AdmissionDecision`, immutable `TenantContext` constructible only from a verified principal plus a matching admission decision, `Clock` | Standard library only; table-driven tests for every rejected grammar variant and every construction failure; two fuzz targets with seeded corpora |
| B-3 | `internal/sharedkernel/tenanttest` paired fixtures (Tenant A, Tenant B, Platform with identical aggregate, idempotency, event and content-hash identifiers) and `test/tenantisolation` suite | Cross-tenant decision, denied decision, raw path/header/body values and zero contexts all fail closed |
| B-4 | `tools/archcheck`: layer classification, import table from development plan §2.2, cross-context, one-context-per-deployable, cmd-imports-domain, dumping-ground names, AWS SDK v1/X-Ray/cgo bans, third-party allowlists per layer, test-helper-in-production, sentinel and hard-coded tenant id literals | Table-driven fixture tests plus a repository self-test |
| B-5 | `tools/repocheck`: branch standard, user-home and Windows path literals, secret patterns, external e-mail literals, hard-coded tenant ids in production Go, `go.mod` allowlist and forbidden modules | Fixture tests plus a repository self-test; allowlist starts empty |
| B-6 | `Makefile` (`verify-fast`, `verify`, `test-unit`, `test-fuzz`, `test-tenant-isolation`, `archcheck`, `repocheck`, `tidy-check`, `coverage` ≥85% for the kernel, `build-arm64`, `docs-verify`) and `.github/workflows/pr-verify.yml` (checkout and setup-go pinned by commit SHA, read-only permissions, no OIDC) | `make verify` needs no cloud credential (P-32) |
| B-7 | `AGENTS.md`, `README.md`, naming guardrails "Go module" row, CODEOWNERS, `.gitignore`, `tools.lock.json` (Go and setup-go pins) updated | — |

### Not done in this pass and why

| # | Item | Reason | Owner action |
| --- | --- | --- | --- |
| N-6 | `cmd/` deployables, SAM baseline, OIDC roles (WP-1.4/1.5) | Cloud tier is locked until G0; a deployable is created only by its owning work package with BOM ID, role and requirement IDs | Complete M0 and record G0 |
| N-7 | `gofumpt`, `staticcheck`, `golangci-lint`, `govulncheck`, CodeQL, gitleaks in `pr-verify` | Each needs a pinned version and checksum admitted through the tool manifest; not installed locally | Admit in the tool manifest, then add the jobs |
| N-8 | `tools/tracecheck`, `requirements/requirements.yaml` (WP-1.3) | Depends on the WP-0.3 normalized register with named owners | WP-0.3 |
| N-9 | Business contexts, contracts, outbox/inbox, adapters | Need ADR-0003/0004/0012 and the WP-0.6 first-context decision | WP-0.4, WP-0.6 |

### Verification performed

`go build ./...`, `go vet ./...` and `go test -race -count=1 ./...` pass;
`make verify-fast`, `make coverage` (98% for the kernel), `make test-fuzz`,
`make test-tenant-isolation`, `make build-arm64` (no deployables) and
`go mod tidy -diff` (no diff) pass locally; the archcheck and repocheck self-tests pass against
the repository; `python3 scripts/verify_artifacts.py` passes after the
manifest is regenerated; the ten rendered SVGs and the two current-platform
snapshots are byte-unchanged.

## 2026-09-07 — Architecture principles applied as a project skillset

Input: owner request to apply the relevant principle documents as a skillset.
Rule applied: skills point at the authoritative documents (P-30) and order
the steps; they do not restate rules that live in the package.

| # | Action | Result |
| --- | --- | --- |
| C-1 | Added `.claude/skills/ev-architecture-principles` (P-01..P-32 index, application steps, refused anti-patterns, rejected language) | Loads whenever design, review, ADR or tenancy work is discussed |
| C-2 | Added `.claude/skills/ev-scope-first-go` (layers and import table, scope-first rules bound to `internal/sharedkernel`, domain modelling, Lambda composition, paired fixtures, verification sequence) | Loads for any Go change |
| C-3 | Added `.claude/skills/ev-change-governance` (two-tier boundary, branch and ID allocation, verification and manifest-last order, ADR authoring, document and diagram rules, reporting) | Loads for branches, PRs, docs, ADRs, workflows |
| C-4 | Each skill carries an `evals/evals.json` test prompt with the expected behaviour; the three prompts were run once by subagents against the skills and the outputs reviewed qualitatively | Recorded here; no quantitative benchmark was run |
| C-5 | `AGENTS.md` and `README.md` name the skillset | — |
| C-6 | First CI run of PR #3 failed in both jobs because the manifest walker had recorded a local `scripts/__pycache__` file; the walker now skips `__pycache__` and `.pyc`/`.pyo` files, the manifest was regenerated, and the Go job had otherwise passed every step | Repeated-failure rule: a check, not a reminder |

## 2026-09-07 — Skills and guardrails ported from the current platform and the banking-platform guardrails

Inputs: `daily-ev-news-agent/nodejs/config/{ddd-hex-guardrails, boundary-checklist, architecture-boundaries, dependency-guardrails, dependency-inventory, cpo-scraper-enablement}.json` and the owner's `EnhancedLoanManagement/docs/{HEXAGONAL_ARCHITECTURE_GUARDRAILS, ARCHITECTURAL_DECISIONS_EXPLANATION, ARCHITECTURAL_PROGRESS_SUMMARY}.md`. Java, JPA, Spring, SonarQube and banking-compliance specifics were not carried over; the practices were.

| # | Action | Result |
| --- | --- | --- |
| D-1 | `tools/config/dependency-inventory.json` replaces the flat allowlist: every module needs owner, admittedBy, usage prefixes and rationale; forbidden modules carry reasons; `repocheck` reports missing, incomplete and stale entries; `archcheck` rejects a third-party import from outside its usage prefixes or without an entry (port of `dependency-inventory.json` + `dependency-guardrails.json`) | Inventory starts with no admitted module |
| D-2 | `tools/config/architecture-boundaries.json`: named `forbiddenImports` rules with reasons and `*` directory wildcards, checked by `archcheck`; seeded with Workflow Operations, inbound-never-binds-outbound and model-gateway-only rules (port of `architecture-boundaries.json` + `boundary-checklist.json`; no legacy `allowImporters` debt carried over) | Fixture tests for wildcard matching, rule firing and malformed rules |
| D-3 | Skills added: `ev-dependency-admission`, `ev-hexagonal-boundaries` (review checklist by principle ID, contamination list translated to Go), `ev-architecture-audit` (drift audit procedure and report template with metrics recorded before the next measurement), `ev-source-policy-acquisition` (P-31/P-22 rules, enablement record shape from `cpo-scraper-enablement.json`, compliance attributes and fixtures) | Each with an `evals/evals.json` prompt and expected behaviour |
| D-4 | ADR-0021 §6, the `ev-scope-first-go` skill, `AGENTS.md` and `README.md` updated to the inventory and the seven-skill set | — |

Not carried over and why: ArchUnit/SonarQube/Checkstyle (replaced by `archcheck`, `repocheck` and the Go toolchain); JPA entity/mapper examples (the Go equivalent is the persistence-record-plus-mapper rule already in the development plan §7.3); PCI/SOX/GDPR sections (out of scope for this package; NFR-CMP rows govern privacy); the CPO enablement data itself (it is current-platform configuration and enters the target only through WP-0.1 capability disposition and `PlatformSourceDefinition` fixtures).

## 2026-09-07 — CPO intelligence read pilot: first functional slice under the owner exception

Input: the owner's instruction to start the functional milestones after
PR #3 landed WP-0.0 and the M1 foundation. Rule applied: the first context is
the one WP-0.6 already expects (EPDK/read projection, BOM "Read-only pilot"
row); the slice stays inside the code tier of ADR-0021 (one bounded context,
its ports, one technical platform package, one kernel value object); nothing
touches AWS, IaC, deployment or persistence; all of it is Proposed code with
no authority. Upstream evidence for the EPDK contract is the current
platform's `nodejs/src/services/epdkStations/contracts.ts`,
`epdkStationHttpAdapter.ts`, `epdkNetworkPolicy.ts` and `uiSerializers.ts`
(read, not copied).

### Actions

| # | Action | Result |
| --- | --- | --- |
| E-1 | `internal/sharedkernel/money.go`: `Currency` (ISO 4217 alphabetic, no case folding) and `Money` in integer micro units with exact decimal parsing (≤6 fractional digits, no exponent), `Add`/`Sub`/`Compare` with overflow and currency checks, `RatioBasisPoints` in exact integer arithmetic, canonical `DecimalString` (development plan §7.3, P-12) | Table-driven tests plus `FuzzParseMoneyDecimal` with an inline seed corpus; kernel coverage stays above the 85% floor |
| E-2 | `internal/platform/httpclient`: governed egress client built from one `Policy` (exact host, port, path prefix, GET/HEAD, accepted media types, honest User-Agent, size/time/in-flight bounds, TLS ≥1.2); public-unicast filtering inside the dialer, redirects refused, bodies bounded before decoding, `Retry-After` bounded, outcomes classified as `unauthorized`/`blocked`/`rate_limited`/`upstream_error`/`dns_blocked`/`tls_error`/`timeout`/`oversize`/`schema`/`policy` (security §7, P-22, NET-08, RB-07); a loopback relaxation exists only under `go test` and only for a loopback host | Hostile fixtures: 401/403 with challenge cookie, 429 seconds/date/capped, redirect, HTML body, oversize, timeout, untrusted certificate, private/metadata/loopback/empty DNS answers, path traversal and delimiter injection; no error string carries response content |
| E-3 | `internal/cpointelligence/domain`: source-qualified `StationId`/`CpoOperatorId`, `Provenance` (source, revision marker, UTC observation time, SHA-256 content hash), `StationSnapshot` (integer micro-degree coordinates, integer watts, closed socket type and status sets, bounded price and availability windows, validated external links, `Correct` → next revision only when the hash changes and time does not go backwards), `TariffSnapshot` (one currency, unique sorted line codes, `Compare` → exact `TariffDelta` with integer deltas and basis points), `OperatorProfile` (licence reference), read-side `WatchRef`, typed errors with stable codes, acceptance events named after EVT-CPO-001/005 | 98% statement coverage; every invariant has a rejecting case; `PlatformScope` is the only scope a platform fact can report |
| E-4 | `internal/cpointelligence/application`: `PlatformStationReader` and `TenantWatchReader` ports with explicit scope parameters, `StationQueries` (tenant and platform variants of get/list; admission on `TenantContext` plus the `cpo.read` grant before any port call; platform fact under an explicit `PlatformScope`, overlay under the tenant context, joined only in memory), `StationView`/`StationListView` serializer (`cpo.station.view.v1`, `cpo.station.list.v1`) with UI parity to the current serializer (socket type labels and images, status tones, marker states, power labels, sanitised links) and integer money | 100% coverage; golden fixtures under `testdata/golden` for Tenant A, Tenant B and Platform prove the platform fact is byte-identical across scopes and no view repeats a tenant identity |
| E-5 | `internal/cpointelligence/adapters/outbound/epdk`: read-only anti-corruption adapter for `GET /stations` and `GET /stations/id/{id}/{as-of}` on `sarjtr.epdk.gov.tr/sarjet/api` through the egress client; `json.Number` decoding (no float64 for money or coordinates), unknown upstream fields tolerated, closed mappings for socket types and statuses, Istanbul fixed offset for the as-of segment and local timestamps, malformed or non-http(s) links dropped, every result validated through `domain.NewStationSnapshot` before it is returned, `Outcome` ledger record returned with every call | Sanitised synthetic fixtures under `testdata/` (ART-06); contract-violation and hostile-response suites; a private DNS answer for the official host is blocked without any network |
| E-6 | `test/tenantisolation/cpo_station_view_test.go`: paired overlay test (identical watch ids in both tenants, active in A, disabled in B) and fail-closed suite (zero context, missing grant, zero platform scope, denied and forged admission) | Selected by `make test-tenant-isolation` |
| E-7 | Roadmap M3 note recording the code status of WP-3.1/WP-3.2 and what still gates the pilot | — |

### Not done in this pass and why

| # | Item | Reason | Owner action |
| --- | --- | --- | --- |
| N-10 | Persistence adapters for the platform reference family and the tenant overlay (DynamoDB), the sync command handler (CMD-CPO-001) and outbox publication of EVT-CPO-005 | Need ADR-0003 (keys/indexes), ADR-0004 (envelope/outbox) and ADR-0012 (pool key layout) and a dependency admission for the AWS SDK v2 modules | WP-0.4, then WP-3.2b |
| N-11 | ADR-0009 (network/egress and external-source compliance) | The policy constants in `httpclient` and the EPDK adapter are Proposed defaults mirroring the current platform's enforced adapter; ADR-0009 ratifies or changes them | WP-0.4 |
| N-12 | Query API deployable, opaque scope-bound pagination, geo proximity search, brands/cities/districts endpoints and `OperatorProfile` resolution from the licence catalogue | WP-3.3 and the M7 tenant CPO mutation API; a `cmd/` deployable arrives only with its BOM ID, role and requirement IDs | WP-3.3, M7 |
| N-13 | Roadmap rebaseline of the "nothing beyond WP-0.0 is authorized before G0" statement that ADR-0021 overrides for the code tier | Belongs to the package-wide rebaseline the owners run at the first G0 checkpoint, not to a context slice | Owners at the first rebaseline |
| N-14 | Source enablement record (`PlatformSourceDefinition`) for EPDK, robots status attribute and rate-limit configuration as data | Acquisition context (M4) owns the enablement aggregate; the EPDK adapter is API access with fixed bounds until then | WP-4.1 |

### Verification performed

`gofmt -l` clean; `go vet ./...`; `go test -race -count=1 ./...`; coverage
sharedkernel 98%, domain 98%, application 100%, httpclient 94%, EPDK adapter
95%; `archcheck` and `repocheck` clean; `make test-tenant-isolation`;
`make test-fuzz` targets unchanged; `go mod tidy -diff` empty (standard
library only, dependency inventory unchanged); `python3 scripts/verify_artifacts.py`
after `--write-manifest`; rendered SVGs and current-platform snapshots
byte-unchanged. The local run used the Go 1.24 toolchain available in the
authoring sandbox with an uncommitted lower `go` directive; CI runs the
pinned Go 1.27.0 from `go.mod` and is the authority.
