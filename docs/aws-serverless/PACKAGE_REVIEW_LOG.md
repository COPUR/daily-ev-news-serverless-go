# Package Review Log

Status: Running record of reviews and refactors of the project's documents;
append an entry per review

Last reviewed: 2026-09-10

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

## 2026-09-10 — API inventory rework: reconciling two parallel inventories

Input: the owner's request to rework the current API inventory, assess it and
plan the refactor and migration. Rule applied: the work had already been done
twice, on two unmerged branches, so the pass reconciles them rather than
producing a third answer; where the two disagree, the artefact with the
executable generator wins the naming and the artefact with the fresher evidence
wins the facts.

### Findings

| # | Class | Finding | Action |
| --- | --- | --- | --- |
| H-1 | process | The API contract diverged into two inventories — `docs/api/API_CATALOGUE.md` (pull request #5, 139 operations, OpenAPI skeleton and generator) and `docs/current-platform/ROUTE_TO_OPERATION_DISPOSITION.md` (pull request #7) — because both were cut from `03e24def` with no serialization point. 69 of 129 endpoints are catalogued differently; 43 substantively | Conflict register with a resolution per endpoint; a contract-lands-alone rule proposed for the rest of the programme |
| H-2 | evidence | Pull request #5's disposition covers 123 of the 129 current endpoints. Six are absent because its frozen snapshot was reviewed twelve days earlier: the four `/pipeline/operations/*` governed-operator-command routes, `GET /ready` and `GET /metrics` | Recorded as class D with target operations; `runs.prepare`'s digest-bound confirmation phrase is named as the thing that must not be lost |
| H-3 | evidence | Pull request #7's "47 missing operation families" is stale; pull request #5 had allocated 67 new operations a day earlier under different names | Precedence rule recorded so WP-0.1 does not allocate against the stale list |
| H-4 | authority | Seven endpoints are assigned to different owning contexts by the two documents, and `POST /newsletter/{id}/manual-posted` is owned by two at once — it moves a newsletter lifecycle *and* records an irreversible external effect | Resolutions recorded; the ADR amendment for unowned surfaces grows from five to twelve |
| H-5 | shape | Four CPO reads are mapped to operations about a different aggregate: reviews read as operators, results read as comparisons, EPDK brands collapsed into the local CPO registry. Each loses the provenance an anti-corruption facade exists to keep | Resolved to separate operations |
| H-6 | authority | No closed grant registry exists in either document; more than forty distinct grants live inline, in two spellings | Registry proposed as data with a `repocheck` rule (repeated-failure rule: a check, not a reminder) |
| H-7 | shape | Roughly fifty read operations land on one `query-api` across eleven contexts. The fence is written correctly but is not checkable without a projection owner per read, and evidence reads are not distinguished from projection reads | Projection-owner column proposed for the generator inventory |
| H-8 | evidence | No client-to-route usage map exists, so no retirement has a caller check and no cutover cohort has a blast radius; and 46 of 129 endpoints move from `baseline` to a named read grant with no work package owning the client and identity-provider change | Both recorded as refactor items with owners; the scope migration blocks G3 |

### Verification performed

Class totals reconcile to 129 endpoints (22 disposition conflicts, 7 ownership,
8 semantic, 6 absent, 26 naming, 60 in agreement); every conflict identifier
K-01..K-43 resolves; every Markdown table is well formed; the reconstruction of
`main`'s review log used for this branch hashes byte-exactly to the manifest
entry. `python3 scripts/verify_artifacts.py` passes after `--write-manifest`;
no `.puml` or rendered SVG path is touched and the current-platform snapshots
are byte-unchanged; no Go, tool or workflow file changed.

### Open items for the owners

9. Answer the twelve judgement calls in the conflict register; four of them are
   context-ownership decisions and belong in the ADR amendment with the five
   already recorded.
10. Confirm the merge order: #7, then #6 and #8, then this reconciliation, then
    #5 last with the resolutions applied. Merging the contract first puts the
    divergence on `main`.
11. Own the client scope migration. It is the only item here that blocks a
    gate — G3, the first tenant-facing read — and has no work package.

## 2026-09-10 — Architecture views, sprint model and the API rework revision 2

Input: the owner's request to refactor the API inventory rework against the
current skillset and the multi-tenant NFR register, and to produce C4, sequence
and flow views plus a sprint and squad model. Rule applied: the WP-0.4 freeze
holds, so every new view is a source-only Mermaid proposal and no `.puml` or
rendered SVG path is touched; the roadmap's existing workstreams S1..S6 are the
ownership model, so squads instantiate them rather than introducing a second
taxonomy.

### Findings

| # | Class | Finding | Action |
| --- | --- | --- | --- |
| I-1 | evidence | The rework document contained six internal inconsistencies against its own tables: class E counted 25 in two places and 26 in a third, the snapshot age read eleven days in one section and twelve in another, the grant count read 30 against 40, the read-operation count read 40 across nine contexts against 50 across eleven, RW-3 said eight judgement decisions and listed twelve, and the RF-4′ row was garbled and named the wrong method for `/x/api-request` | All six corrected; the substantive count of 43 conflicting endpoints is unchanged |
| I-2 | shape | The conflict register records where each route goes but not what porting it costs. Ninety-nine ports each acquire an admission step, an explicit `DataScope`, a usage reservation, paired isolation fixtures and — for a `→202` — a durable intent, a status resource and a claiming worker | New section 6A states the tenancy and data-design obligations per operation, bound to NFR-TEN-001/003/004/005/006, NFR-SEC-001/012/013/014, NFR-DAT-001/002/003 and NFR-CAP-001 |
| I-3 | evidence | Two rules the reconciled contract relies on have no requirement to cite: nothing in the register bounds page size, and nothing is named route coverage — `NFR-MNT-003` is traceability, not enumeration. W-0's "one contract" criterion is therefore not mechanically checkable as it stands | Recorded as C-12 and as two new rows to raise in WP-0.3 |
| I-4 | process | The roadmap defines six workstreams while the project plan sizes the programme at one cross-functional team. Read as six teams, the plan reproduces the failure that produced two API contracts | The squad model states explicitly that a squad is a role assignment at current capacity, and names one holder for each of the five serialization points |
| I-5 | shape | Thirteen architecture views (DIA-040..052) did not exist in any form: no C4 level, no sequence view of admission, the outbox, the publication receipt path, provisioning or object promotion, and no flow view of the pipeline, a cutover wave or the scaling ladder | Added as source-only Mermaid under `docs/architecture/`; every block parses and renders under the pinned mermaid-cli |
| I-6 | evidence | Four sequence diagrams failed to parse because a semicolon inside a message terminates the statement in Mermaid — a silent failure that would have shipped as a broken render | Corrected, and the whole set is now validated mechanically rather than by eye |

### Verification performed

All 13 Mermaid blocks parse and render under `@mermaid-js/mermaid-cli` 11.14.0
with the pinned Chromium; 54 cited NFR and SLO identifiers and 12 principle
identifiers resolve against the register and the principles document; DIA-040
to DIA-052 are allocated from the first free block after DIA-039 and collide
with nothing in the diagram catalogue; every Markdown table in the three
documents is well formed; no local Markdown link points at an unmerged file.
No file was added under `docs/aws-serverless/`, so the verifier's 36-file
package count is unchanged; no `.puml` or `rendered/` path is touched and the
two SHA-pinned current-platform snapshots are byte-unchanged; the manifest was
regenerated last.

### Open items for the owners

12. Confirm that the thirteen views are wanted as Mermaid, or direct them into
    PlantUML once ADR-0020 is accepted — WP-0.7 is where they would become
    rendered artifacts rather than gate input.
13. Decide whether the squad model is a role assignment over one team or a
    funding request for six. The plan is written for the first reading.
14. Raise the two missing requirement rows (page bounds and route coverage) in
    WP-0.3, or accept that the `repocheck` route-coverage rule enforces a rule
    no requirement states.
