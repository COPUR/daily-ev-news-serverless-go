# Package Review Log

Status: Running record of reviews and refactors of the project's documents;
append an entry per review

Last reviewed: 2026-09-09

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

## 2026-09-09 — Route-to-operation disposition for the current API inventory (WP-0.1)

Input: the owner's `API_CATALOGUE_BY_BOUNDED_CONTEXT.md` (evidence date
2026-09-08, `daily-ev-news-agent` at `07fc717`) — 129 REST endpoints, 6
auxiliary listeners, 11 MCP tools with 2 prompts and 1 resource, 16 broker
topics, 48 collections, 3 scheduled jobs and 30 outbound adapters — with a
request to rework the inventory against the target architecture, assess it,
and plan the refactor and migration. Rule applied:
`DOMAIN_AND_INTEGRATION_ARCHITECTURE.md` §6 requires WP-0.1 to give every
current route one of `port`, `edge-alias`, `retain`, `companion`, `defer` or
`retire`, and §12 adds that omission is not a disposition; the six words are
used as given rather than extended.

### Findings

| # | Finding | Action |
| --- | --- | --- |
| H-1 | The inventory had never been cut by *target* context. Six of thirteen current contexts map cleanly, but seven surfaces belong to a different owner than the router file they live in, and three target contexts — Tenant Management, Media and Documents, Recovery Safety Evidence — have no current surface at all | `docs/current-platform/ROUTE_TO_OPERATION_DISPOSITION.md` re-cuts all 129 endpoints by owning context: 99 `port`, 22 `retire`, 7 `retain`, 1 `edge-alias`, with per-context tables and a change column |
| H-2 | Five authority patterns would be unsafe to carry into a pooled cell: identity from the `X-Catalog-Actor-Id` header; authorization from network position on 88 of 129 endpoints; approval and irreversible X delivery in one call; an AI proposal that queues an implementation command; HTTP-mutable runtime configuration and secrets | Findings A-1, A-6, A-8, A-9 and section 6.3, each bound to the principle it breaks (P-07, P-21, P-23, P-20) and to what the target does instead |
| H-3 | The current platform has no tenant model anywhere. The only occurrences of the word are CPO worker partitioning, which REC-14 and R-19 fix as `CpoExecutionShardId` | A-2; every ported operation acquires an admission step and every migrated record a scope; `/cpo-pricing-engine/pipeline/tenants/run` is the matrix's only `edge-alias`, with a required removal date |
| H-4 | The target API operation BOM is rich in commands and thin in queries: 47 operation families needed by ported routes do not exist in §6, and 32 of them are reads | Gap register G-01..G-47 by context (section 8); open decision 2 asks the owners to allocate them before the contract freeze |
| H-5 | Eight EPDK reads carry `Effect: X` — a GET that performs a live upstream call, coupling the platform's read availability to a third party's | A-7; the target answers from a projection refreshed by CMD-CPO-001, with egress in a governed worker (P-22, NET-08) |
| H-6 | Nine refactor items inside the current platform gate the migration, and four of them are already on that platform's backlog under roadmap risk R-26 | RF-1..RF-9 (section 9), each with what it blocks |
| H-7 | A first draft claimed the waves W-2..W-7 were parallelisable. Roadmap §3.1 keeps the path linear at the gate level and §3.2 admits exactly one milestone overlap (M6 with M7A after G5) | Corrected: the waves are gate-serialised and parallelism belongs inside a wave, one agent per context slice with contracts agreed first |

### Verification performed

The document was checked twice by an adversarial reviewer subagent working
from the evidence file and the package, with instructions to report defects
only. The first pass returned 33 defects and the second returned 9 more after
the fixes; all 42 are corrected. They were overwhelmingly arithmetic and
citation errors in prose rather than in tables — miscounted scope totals (60
claimed against 46 actual for `baseline`; 96 against 88 for the
private-network rows), a wave table that omitted the CPO platform reference
lane's 16 endpoints, a `news:write` split that did not cover the routes it
claimed to, an event ID pointing at `EVT-CPO-004` where the fact is
`EVT-CPO-002`, `EVT-TEN-016` cited in a range where no such contract exists,
and three principle citations that did not say what they were used to say.
Endpoint coverage is byte-exact against the evidence in both directions: 129
rows, none missing, none invented, none duplicated, parameters matching the
route registrations. The disposition tally (99/22/7/1), the per-context
counts, the wave coverage (122 in exactly one wave plus 7 retained in none)
and the gap sequence G-01..G-47 all reconcile.

`python3 scripts/verify_artifacts.py` passes after `--write-manifest`. The
two frozen current-platform snapshots are byte-unchanged, the rendered SVGs
are untouched, and no Go, tool or workflow file was modified. The new
inventory enters the repository byte-identical to the evidence it came from.

### Not done in this pass and why

| # | Item | Reason | Owner action |
| --- | --- | --- | --- |
| N-15 | Promoting the disposition matrix into `docs/aws-serverless/` as a package document | The package is count-checked at 36 files / 15 documents by `scripts/verify_artifacts.py`, with matching prose markers in `docs/SOURCE_PROVENANCE.md`; raising those counts is a tooling change that should land on its own | Decide at G0 whether WP-0.1's output is a package document |
| N-16 | Allocating the 47 missing operation families into the §6 BOM | Identifier allocation happens from `main` immediately before a pull request, and 47 operations across nine contexts is not one reviewable change | Open decision 2; one pull request per context |
| N-17 | The ADR amendment adopting the five ownership assignments | An assignment proposed by a catalogue is not authoritative until a decision record adopts it | RF-8; open decision 1 |
| N-18 | Fixing the two current-platform drift items (eventing catalogue two topics short, 47 against 48 collections) | Different repository | RF-7 |

### Open items for the owners

9. Adopt or reject the five ownership assignments (A-4) and confirm the
   published window and removal date for the single `edge-alias`.
10. Decide the Streamable HTTP MCP companion (App Runner or Fargate) or
    accept that the Grok custom-MCP integration ends at cutover; three of the
    six auxiliary listeners depend on it and it currently has no date.
11. Confirm the ten retirements in Identity and administration. Each is a
    capability an operator uses today, and the replacement is a different
    tool rather than a different route.
12. Sequence RF-9 (REL-001..003) against waves W-7 and W-8 explicitly. A
    cutover whose rollback depends on unproven MongoDB PITR has no rollback,
    and the current backlog ranks those items P0 while G0 is P2 on the same
    team.
