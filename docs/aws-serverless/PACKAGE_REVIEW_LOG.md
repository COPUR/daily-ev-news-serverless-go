# Package Review Log

Status: Running record of reviews and refactors of the project's documents;
append an entry per review

Last reviewed: 2026-10-07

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

## 2026-09-08 — Tenant access implementation plan

Input: the current-platform API catalogue artifact (13 contexts, 129 REST
endpoints, 11 MCP tools, 16 topics, 48 collections, 3 schedules, two
authentication modes) and the owner's request to plan business functionality
per tenant access.

| # | Action | Result |
| --- | --- | --- |
| E-1 | Added `TENANT_ACCESS_IMPLEMENTATION_PLAN.md`: six target access classes (tenant-member, platform reference read, platform administration, bootstrap, system principal, unauthenticated bounded), the tenant onboarding order, a route-to-operation matrix covering every catalogued surface with disposition, operation, class, grant and work package, a grant register seeding WP-0.3, a slice sequence by access class aligned to G1–G8, and the retire/defer/companion/retain summary | Seeds the WP-0.1 disposition report; no route omitted |
| E-2 | Grant grammar decision proposed: colon grammar from the API operation BOM is canonical; Media dot names and the `content.read` fixture are to be normalised in WP-0.3 and recorded in ADR-0006 | Open item 4 of the Slack decision register now has a proposal |
| E-3 | Shared-kernel additions landed for the next code slice: opaque id grammar and generators, `ContentHash`, `Correlation`; versioned `contracts/events` and `contracts/commands` with strict decoding, size bounds and a golden test | Business-context code (Acquisition, Content) is the next slice under ADR-0021 |

## 2026-09-09 — Business, DDD and architecture skillset for multi-agent sessions

Input: the owner's directorate design study (six "directorate" briefs in
Turkish and English, the FRD with its five-context API catalogue, and two
multi-tenant guardrail notes), with a request to analyse the business, DDD
and software-architecture knowledge in it and publish it as skills that
several agents can learn from. Rule applied: the study's *domain* thinking
is carried over; its stack mechanics are superseded by the Pool baseline and
the difference is written down rather than silently dropped.

### Findings

| # | Finding | Action |
| --- | --- | --- |
| G-1 | The existing seven-skill set is entirely technical and governance-focused; nothing carried the business domain, so every session re-derived "what is this context for" from the architecture documents | Added `ev-newsroom-domain-map` with a reference file per bounded context (acquisition, editorial, media, distribution, community-ai, tenant-identity) |
| G-2 | The study classifies news gathering as Supporting where the target calls it Core, and media storage as Generic where the Media architecture §4.1 calls it Core with a stated reason. Both are genuine strategic disagreements, not errors | Recorded in the skill with the reasoning on both sides; used as the worked example that a subdomain role is an investment decision, revisited when the business changes |
| G-3 | The study derives tenant identity from an `X-Tenant-Id` header injected at the gateway, uses PostgreSQL RLS, and has callers compose `s3://bucket/{tenant_id}/{asset_id}` keys. All three conflict with P-06/P-07 and the object-owning-context pattern | A supersession table in `ev-newsroom-domain-map` names each one, what this platform does instead, and why the difference matters; agents correct these on sight |
| G-4 | Two capabilities in the study have no context in the target: 24/7 live and synthetic broadcast, and reader community with grounded AI replies | Documented as proposals with the aggregates and open decisions each would need, and an explicit instruction not to grow them inside Publishing or Content. Both are ADR-shaped questions; the RAG one carries a silent cross-tenant disclosure risk that a metadata filter does not close |
| G-5 | No skill covered how a boundary is *derived* — `ev-hexagonal-boundaries` enforces one that already exists and `ev-architecture-audit` finds ones that rotted | Added `ev-ddd-context-design`: the language test, subdomain classification, context-map relationships, aggregate sizing and eight failure modes |
| G-6 | Several sessions and subagent fleets now work this repository at once, with no written protocol; the collision points (shared kernel, contracts, identifier allocation from `main`, the artifact manifest) are real and were being discovered at merge time | Added `ev-multi-agent-ownership`: partition by context, contract-first handoff, the four serialization points and their ordering, and when not to parallelise |
| G-7 | A first draft of `ev-newsroom-domain-map` classified Media and Documents as Supporting, contradicting `MEDIA_AND_DOCUMENT_STORAGE_ARCHITECTURE.md` §4.1 | Caught by the skill's own test run (eval 1) before publication and corrected to Core with the document's stated reason; recorded here because the failure mode — a skill that quietly disagrees with the document it points at — is the main risk this skill format carries |

### Verification performed

Each skill was exercised on one realistic prompt by a subagent that had the
skill, against a baseline subagent working from a copy of the repository
with the three new skills removed. Assertions were graded mechanically:
with-skill 22/22, baseline 21/22 — near parity, because the package
documents are thorough enough that a capable agent finds most of this by
reading. The measurable difference is cost: 148k versus 187k tokens
(−21%) and 500 s versus 654 s (−24%) mean per task, plus consistency, since
the skill does not depend on the agent choosing to search well. The first
baseline run was discarded: it had read the new skills out of the working
tree, which is why the clean copy exists. Results and the review viewer are
in the session workspace, not the repository.

`python3 scripts/verify_artifacts.py` passes after `--write-manifest`; the
rendered SVGs and current-platform snapshots are byte-unchanged; no Go, tool
or workflow file was touched.

### Open items for the owners

7. Decide whether live broadcast and the reader-community/RAG capability
   enter the roadmap at all. Both need a bounded-context ADR before code,
   and the community one needs an entitlement, retention and erasure story
   because reader traffic and token spend are unbounded by nature.
8. Reconcile the Media subdomain role across documents if Supporting was
   ever intended; §4.1 says Core and the skills now follow it.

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

## 2026-09-10 — AWS Well-Architected and SaaS tenancy skills

Input: the owner's request for a skillset covering the AWS Well-Architected
approach and multi-tenant SaaS application architecture, with three
references — a peer-reviewed systematic mapping study of multi-tenancy in
cloud-native architecture, a vendor SaaS multi-tenancy guide, and the AWS
Control Tower controls reference. Rule applied: the same one as the previous
skills pass — external material's *thinking* is carried over, its mechanics
are superseded by the Pool baseline where they disagree, and the difference
is written down rather than silently dropped.

### Findings

| # | Finding | Action |
| --- | --- | --- |
| J-1 | The package claims Well-Architected alignment in `SOLUTION_ARCHITECTURE.md` §11 as one line per pillar, and has no procedure for testing those claims. A generic review of a platform with 102 NFRs, 32 principles and ten gates produces advice, not evidence | Added `ev-aws-well-architected`: the review's job is to find where a design fails a target this project already committed to, and to give every finding an ID, a severity and a gate. A finding an owner cannot accept, reject or schedule is not a finding |
| J-2 | Nothing in the package maps its components to landing-zone controls. The BOM names SCPs (ORG-08) and an AWS Config recorder (SEC-16) but nothing says which controls a Control Tower landing zone would apply to the services actually in the design | Added `references/landing-zone-controls.md`: the behaviour model (preventive by policy, detective by Config rule, proactive by CloudFormation hook) and guidance model (mandatory, strongly recommended, elective), plus the 81 proactive controls that touch BOM components, grouped by component |
| J-3 | **Five real conflicts between AWS controls and this repository's own rules**, the sharpest being `CT.APIGATEWAY.PR.2` (X-Ray tracing on a REST stage) against the outright X-Ray SDK ban in `tools/archcheck` and the dependency inventory. Others: Lambda-in-VPC, a one-year CloudWatch retention floor against per-class retention, S3 Object Lock (right for the ORG-11 safety lane, wrong for quarantine), API Gateway cache encryption | Each recorded with what it requires, what this platform says, and the resolution needed. All five need an ADR that either adopts the control or records it as not enabled with the compensating evidence; deciding at deployment time, silently, is the outcome to avoid |
| J-4 | Proactive controls are CloudFormation hooks, so a non-compliant resource is never created. A design that assumes it can be fixed after deployment cannot be | Stated as the reason to read the controls at design time, pre-G0, rather than at G1 |
| J-5 | No skill covered how an isolation model is *chosen*. `POOL_MULTI_TENANT_ARCHITECTURE.md` is the decision and the principles are the rules, but neither teaches the reasoning, so every proposal to share or split something was argued by quotation | Added `ev-saas-tenancy-models`: the isolation ladder from shared hardware to a key prefix, silo/pool/bridge with what each buys and costs, the measured triggers that would revisit the decision, and the five-step way to argue a tenancy proposal |
| J-6 | The academic study supplies vocabulary the package lacked names for: **hard versus soft multi-tenancy** (this platform is hard — tenants are unrelated publishers and a departing user is a threat), **stateless isolation** (isolation re-derived per request, never held in process state), and the **lodger** or tenant-of-a-tenant problem | All three carried into the skill. The lodger case is flagged as unmodelled and ADR-shaped: the tell is a proposal adding a "parent tenant" or "organisation" field, and a second scope level touches every port and the sealed `DataScope` |
| J-7 | The vendor guide's mechanics conflict with the baseline in seven places — client-assigned tenant IDs, isolation by a `tenant_id` column and query filter, a platform/system tenant for shared data, namespace-as-boundary, per-tenant cost from resource tags, and the framing of multi-tenancy as cheap versus single-tenancy as secure | A supersession table names each one and what this platform does instead, so an agent reading that material corrects it on sight |

### Verification performed

Each skill was exercised on one realistic prompt by a subagent that had it,
against a baseline subagent working from a copy of the repository with both
new skills removed. Graded mechanically with explicit required-group and
any-alternative semantics: **with-skill 16/16, baseline 14/16**.

Fourteen of the sixteen assertions are non-discriminating — the package
documents are thorough enough that a capable agent finds most of this by
reading, which is the same result the previous skills pass recorded. The two
that discriminate are exactly what the skills add: a landing-zone control
identifier (not present anywhere in the repository) and the discipline of
stating what a review did not cover. Both baseline misses were checked by
hand against the output rather than trusted to the regex.

The measurable difference is cost and consistency: 125,365 versus 160,630
tokens (−22%) and 301 s versus 328 s (−8%) mean per task. The consistency
number is the more interesting one — with-skill token use across two
unrelated tasks varied by 93 tokens against the baseline's 4,040, because the
skill does not depend on the agent choosing to search well.

`python3 scripts/verify_artifacts.py` passes after `--write-manifest`; the
rendered SVGs and the frozen current-platform snapshots are byte-unchanged;
no Go, tool or workflow file was touched.

### Not done in this pass and why

| # | Item | Reason | Owner action |
| --- | --- | --- | --- |
| N-19 | ADRs for the five control conflicts (J-3) | Each is an owner decision about what this landing zone will enable, and identifiers are allocated from `main` immediately before the pull request that carries them | One ADR per conflict, or one covering the control-set choice |
| N-20 | A control-objective-to-NFR mapping table in the package itself | The skill can point at the join; making it normative is a package document change with its own review | Decide at G0 whether the landing-zone control set is package material |
| N-21 | The lodger / tenant-of-a-tenant bounded-context decision | Unmodelled by design; a second scope level touches every port | ADR before any code, if resale enters the roadmap |

### Open items for the owners

13. Decide the five control conflicts in J-3. The X-Ray one is the most
    urgent because it is a strongly-recommended control against an outright
    ban, and the two positions cannot both survive into G1.
14. Decide whether the landing-zone control set is a package document or
    stays skill material (N-20).

## 2026-09-13 — Content and Editorial vertical slice merged

Input: a contributed Go module declaring this repository's module path (58
files, ~10k lines, standard library only, green standalone with 166 tests of
which 25 are `TestTenantIsolation*`) and its specification. It overlapped three
things the repository already had, so this was a merge with kernel surgery, not
a copy-in. Four decisions were taken by the owner before any code moved.

| # | Action | Result |
| --- | --- | --- |
| F-1 | Shared kernel: the incoming sealed **value** `DataScope` and the nine ordered fail-closed admission checks became the base; this repository's uppercase Crockford ULID `TenantId` grammar was kept because the naming guardrails make it normative. `ids.go`, `hash.go` and `correlation.go` were ported; `GrantSet` returned in `grants.go` and now rides on the admission decision rather than the principal | `DataScope.Equal` rewritten so platform equals platform and two unset scopes never do; `DataScope.String` and `AssertTenant` routed through `TenantId`; one `IdGenerator`; fixtures reissued in the canonical grammar with the ambiguous-glyph negatives rebuilt for I, L, O, U |
| F-2 | Content and Editorial context landed as authored apart from two edits: routes moved under `/v1`, and the two golden records regenerated because they embed tenant ids | 25 ordered state pairs proven exhaustively; approval binds an exact revision and content hash; a cover asset must be validated in the same scope |
| F-3 | Tools merged rather than replaced (ADR-0022, decision 4). Running the incoming archcheck against this tree produced 23 findings, which sized the work exactly: 4 because `contracts/` was not a legal layer position, 19 because it did not skip dot-directories and walked a nested git worktree | Both sets of rules now hold: nine config-driven rules plus dependency admission and usage; repocheck keeps its line scanner, waiver syntax, branch standard and go.mod inventory checks; covercheck replaces the single-package coverage gate with per-layer floors |
| F-4 | `make test-tenant-isolation` pointed at a directory that the merge empties. Left alone the gate would have passed while running nothing | It now runs across the module and fails if fewer than twenty isolation tests run |
| F-5 | Governance: ADR-0022 records the editorial lifecycle superseding the pipeline state list, the nine context-local events, the route shape, the Media port and the two identifier grammars; ADR-0021 and the G0 exception scope amended to name `contracts/` and the one deployable; FN-API-16 added with its execution role and requirement IDs (P-13) | Domain document section 4 now names both state axes; section 7 records that the local events are not integration facts |
| F-6 | `scripts/verify_artifacts.py` now skips machine-local paths: nested git worktrees and `.claude/settings.local.json`. The walk is over the filesystem rather than over git, so a per-machine file was pinned into the manifest and then failed in CI, which cannot have it | Local verification had been failing with 106 errors from a `.claude/worktrees/` copy; CI was unaffected because it checks out clean |

### Not done in this pass and why

| # | Item | Reason |
| --- | --- | --- |
| N-10 | No route enforces a grant | The admission contract carries none. `TenantContext` now exposes `HasGrant` so the check has somewhere to land; widening the contract belongs to ADR-0006 |
| N-11 | The composition root verifies no token | No authorizer is wired, so as composed it refuses every request. That is the safe direction but the deployable is not runnable end to end |
| N-12 | Persistence is in memory | No DynamoDB adapter and no outbox relay deployable; the transactional outbox is proven against a map |
| N-13 | Two `ContentHash` types, one per package | Unifying them is a contract change; recorded in ADR-0022 rather than attempted here |
| N-14 | Media adapter | M7A. The port exists and is stubbed, so the consumer already proves it fails closed |

### Verification performed

`make verify` passes offline: gofmt, `go vet`, race tests, archcheck clean,
repocheck clean, `go mod tidy -diff` clean, per-layer coverage floors (shared
kernel 96.8%, domain 95.3%, application 90.4%, adapters 83.2% and 85.3%), both
fuzz targets, 49 isolation test runs, the Arm64 cross-compile producing a
statically linked `bootstrap`, and `verify_artifacts.py` with the manifest
regenerated last. The dependency-admission and dependency-usage rules were
checked by building a fixture module with an unadmitted import and confirming
both archcheck and repocheck refuse it.

## 2026-09-13 — Grant enforcement closed on the Content slice

Input: the top gap recorded by ADR-0022 the same day — the Content context
admitted a member to a tenant but enforced no capability, so any admitted
member could perform every editorial action in that tenant.

| # | Action | Result |
| --- | --- | --- |
| G-1 | `contracts/tenant-admission.v1.json` carries a required `grants` array in the register's colon grammar. This is the contract between a business context and Tenant Management; how a **token** conveys grants stays ADR-0006's decision | The vocabulary is settled, so ADR-0006 is left with the claim format and staleness window rather than the grammar |
| G-2 | `scopeFor` requires `news:read` to read and `editorial:review` to change anything, at the use-case boundary rather than in the handler, so every entry point inherits it | A read grant does not imply a write grant; a membership with no grants can do nothing |
| G-3 | A missing grant is refused identically to a foreign tenant | Distinguishing them would tell an unauthorized caller which tenants it belongs to. Proven by comparing the two error codes in a test |
| G-4 | A system principal is exempt: it holds no membership and so can hold no grant, and its authority is the service allowlist | Surfaced by an existing test, which failed the moment the check landed: a reconciler scoped to one tenant could no longer read it |
| G-5 | `tenanttest` fixtures carry the two grants and gained `WithGrants`, so a boundary can build the same admission minus one capability | The only difference between the happy path and the refusal is the grant |
| G-6 | Fixed a latent fixture bug the merge introduced: the counting id generator was seeded with a 26-character tenant body, so it minted article ids no aggregate parser accepts | Seed is now a 22-character aggregate-id body |

### Not done and why

| # | Item | Reason |
| --- | --- | --- |
| N-15 | A narrower grant for approval and publication than for drafting | The register gives Content one write grant. Inventing `editorial:approve` here would add to the register without its owner; it is a WP-0.3 question |
| N-16 | Narrowing a system principal to one command family | The kernel has the service allowlist but no command-family check at the use-case boundary. A reconciler scoped to a tenant can currently read and write that tenant's editorial state |

### Verification performed

`make verify` passes. The gate was checked by breaking it: disabling the grant
check fails one isolation test and reverts to zero. The isolation suite is now
55 runs, up from 49.

## 2026-09-13 — Integration facts mapped out of the Content context

Input: the follow-up ADR-0022 recorded the same day — nine context-local domain
events existed with no mapping onto the two facts the integration catalogue
gives Content, and `contracts/events` had no producer at all.

| # | Action | Result |
| --- | --- | --- |
| H-1 | The six events that announce an editorial transition now carry a `StateChange{From, To}` | An event named for a state change that does not say which change it was makes every consumer re-derive it from the event name, and `ARCHIVED` cannot be derived: it is reachable from `DRAFT` and from `PUBLISHED`. Proven by two archival cases |
| H-2 | `adapters/outbound/integration.go` maps those six onto EVT-CNT-002 `article.review.state.changed.v1`, and only those | Drafted, revised and enrichment-proposed stay local. Exporting an internal step would make it another context's dependency, which is what the deliberately small catalogue prevents |
| H-3 | The mapper checks the event's own scope against the scope it is being published under, and refuses an unset or platform scope | A fact published into the wrong tenant is the defect the whole layer exists to prevent, so the scope is checked rather than trusted |
| H-4 | The idempotency key is the aggregate id and the version that produced the fact | A redelivery of the same transition carries the same key, so a consumer drops it without reading a clock; two different transitions never share one |
| H-5 | The envelope round-trips through the contract's own strict decoder, and the payload is asserted to carry no field the contract does not name | `contracts/events` now has a producer and a consumer in the same test |

### Not done and why

| # | Item | Reason |
| --- | --- | --- |
| N-17 | EVT-CNT-001 `article.normalized.v1` | Its payload names the raw item and source hash the article was normalized from, and the `Article` aggregate holds neither. It gains them when Acquisition exists (WP-4.x). Publishing the fact with those fields empty would assert provenance the context does not have, so it is not published at all |
| N-18 | A relay deployable that puts these on the bus | Publishing to EventBridge needs the AWS SDK, which needs an inventory entry and ADR-0003/0004. The mapping is transport-free and waits behind that decision rather than for it |

### Verification performed

`make verify` passes. The isolation suite is 56 runs. Coverage floors hold with
the shared kernel at 97.2% and the domain at 95.4%.

### Follow-up closed the same day

The `layers` key in `tools/config/architecture-boundaries.json` was
documentation mirroring a hard-coded table, and it had already drifted: it
omitted `contracts` from what an adapter may import while the analyzer allowed
it. The table now drives the analyzer. A position with no entry is refused
rather than left unrestricted, and a test proves that narrowing the table
narrows what is allowed, which is the difference between a rule and a comment.

## 2026-09-13 — Acquisition context: the policy under which collection is allowed

Input: the roadmap's next business context after Content (WP-4.1), and the one
piece of backend business functionality that needs no owner decision: no cloud
resource, no new dependency, no identity decision.

The context exists to answer one question before any outbound request is made:
is this platform allowed to collect from this source, right now, under promises
someone can be held to. That is a business rule, so it lives in the aggregate
where no entry point can route around it.

| # | Aggregate | What it holds |
| --- | --- | --- |
| I-1 | `PlatformSourceDefinition` (PlatformScope) | A source the platform operates for every tenant. Tenant-immutable and versioned, so changing it never silently changes what a tenant agreed to collect |
| I-2 | `SourcePolicy` (TenantScope) | A tenant's decision to collect, either private or a subscription binding an **exact** definition version. Starts disabled: a policy existing is not a decision to collect |
| I-3 | `AcquisitionRun` | One bounded attempt, inheriting its scope from the policy rather than choosing one, with the batch limit fixed at acceptance |
| I-4 | `RawItemReceipt` | Immutable evidence of one item, carrying the hash of exactly the bytes read. The hash is what later lets a context say an article came from these bytes and no others |

### The compliance rules, and where they bite

| Rule | Enforced at | Proven by |
| --- | --- | --- |
| A source whose robots.txt says no is not read | `NewCompliance` refuses it for a scrape | `TestRobotsDisallowIsRefusedForAScrape` |
| A robots check never made and one made too long ago are the same thing | `RobotsDecision.FreshAt`, 24-hour window | `TestAScrapeNeedsAFreshRobotsDecision` |
| A paywall or login with no issued credential is an unconfigured connector, not a workaround target | `NewCompliance` | `TestAnAccessWallIsNeverBypassed` |
| The user agent names this platform, offers contact, and imitates no browser or crawler | `ParseUserAgent` | `TestTheUserAgentIsHonestAndContactable` |
| The pace has a floor and cannot contradict itself | `NewRateLimit` | `TestTheRateLimitIsAPromiseNotATuningKnob` |
| An endpoint is HTTPS, a public host, and carries no credential | `ParseEndpoint` | `TestTheEndpointIsPublicHttpsAndCarriesNoSecret` |
| Every human spelling is an alias, so a source is never enabled twice | `ParseSourceKey` | `TestASourceKeyIsCanonical` |
| Promises that stop holding stop the collection in the same command | `ReviseCompliance` disables | `TestRevisingPromisesThatNoLongerHoldDisablesThePolicy` |
| A stale subscription or a disabled definition stops the subscriber | `AuthoriseRun` | `TestASubscriptionBindsAnExactDefinitionVersion`, `TestADisabledDefinitionStopsItsSubscribers` |
| A bounded read never becomes a crawl | batch limit fixed at acceptance | `TestTheBatchLimitIsFixedAtAcceptance` |

Run states are `ACCEPTED → FETCHING → COMPLETED | FAILED`, with both terminal
and every self-transition absent, tested over all sixteen ordered pairs. A
failed run keeps its receipts: what was read was read.

### A guardrail gap this surfaced and closed

`tools/covercheck` named contexts in its floors, so the new context was
ungated and the gate passed because it never looked. The floors are now by
layer (`internal/*/domain` 85%, `internal/*/application` 75%,
`internal/*/adapters` 70%), with a literal pattern still beating a wildcard, so
a bounded context is gated the day it appears. `TestANewContextIsGatedWithoutBeingNamed`
holds it down.

### Not done and why

| # | Item | Reason |
| --- | --- | --- |
| N-19 | A deployable for Acquisition | The use cases and adapters landed the same day (entry J below). A deployable waits for the identity decision, like Content's |
| N-20 | An actual fetcher | An outbound HTTP client belongs to an adapter, and the egress controls it must honour are a cloud-tier concern |

### Verification performed

`make verify` passes. Acquisition domain coverage is 87.6% against the 85%
floor for a domain package.

## 2026-09-13 — Acquisition use cases, storage and the two catalogued facts

Completes the vertical slice begun the same day. The domain held the
compliance rules; this is the layer that makes them reachable and the storage
that keeps two tenants apart.

| # | Action | Result |
| --- | --- | --- |
| J-1 | Application layer: register a private source, subscribe to a platform definition, enable, disable, revise promises, start a run, record an item, complete or fail it, list policies | `sources:read` to read and `sources:admin` to change, checked where the scope is derived so every entry point inherits it. A system principal is exempt, holding no membership |
| J-2 | Every use case rechecks the stored aggregate's scope after loading it | Defence in depth: even an adapter that returned a foreign aggregate is refused by the use case |
| J-3 | Key layout: tenant rows lead with `TENANT#<tenantId>`, platform definitions with `PLATFORM#SOURCE`, and a run's receipts hang under the tenant partition | The two scopes never share a partition, and a query that forgot its scope has nothing to build a key from. Asserted directly over the stored rows |
| J-4 | Records are separate types carrying the tags the domain refuses, revalidated through the domain's own constructors on the way back | Rehydration deliberately does not re-run the robots freshness rule: a stale policy must stay readable to be fixable, and `AuthoriseRun` is where staleness is caught |
| J-5 | Both catalogued facts are emitted: EVT-ACQ-001 `raw.item.accepted.v1` and EVT-ACQ-002 `acquisition.run.completed.v1`. Every other domain event stays local, including every policy change | Unlike Content, nothing is blocked: the aggregates hold everything the payloads name. What a tenant decided about a source is that tenant's business |
| J-6 | The raw-item fact now names the item. It carried the run as its aggregate and never named the item itself | A fact about an item that does not name the item is not usable by a consumer |
| J-7 | The in-memory store returns the port's own error type for not-found rather than a bespoke one | The port's contract is that a caller can test for it; an adapter inventing its own type would make that contract false |
| J-8 | `tenanttest.FullGrants` now carries the grants every context requires | A fixture that predates a context silently stops exercising the path it was written for |

### Verification performed

`make verify` passes. Coverage: acquisition domain 88.4%, application 76.4%,
adapters 78.1%, each against the per-layer floor. The end-to-end test drives
register, enable, run, collect and complete through the real store, then
replays the events through the integration mapper and decodes each envelope
with the contract's own strict decoder.

## 2026-09-13 — Duplicate resolution, and two records that were missing

Two pieces of work in one entry. The second is a correction.

### K. The Duplicate resolution context (ADR-0024)

The first context where a language model is genuinely useful, and the first
where letting one decide would be a defect. The design answer is that the
automatic decision is deterministic and model-free, and anything looser is a
question put to a person.

| # | Action | Result |
| --- | --- | --- |
| K-1 | Clustering is a pure function of the candidates and the threshold, using union-find over every pair | Independent of arrival order, proven over 40 shuffles. The primary is the oldest member, lowest article id breaking a tie, so "which one is the real one" has the same answer every time |
| K-2 | Two articles are the same story when their canonical URLs match exactly, or when their fingerprints differ by no more than the run's threshold | A URL match is decisive on its own: the same address is the same article, whatever the text does |
| K-3 | The default threshold was measured rather than asserted | At three bits of sixty-four: identical-after-normalization text is 0 bits apart, a four-word trailing attribution 5, a one-word rewrite 7, an unrelated story 33. So the fingerprint rule merges republication and nothing looser. The doc comment claimed "close enough" and now states the measured figures |
| K-4 | A model may propose; only a person may confirm | Enforced three times on purpose: the aggregate refuses an empty actor, there is no method from proposal to cluster without a confirmation, and the use case refuses a system principal outright with its own code, `dedup_model_may_not_decide` |
| K-5 | The actor is the admitted subject, never a command field | A command that named its own actor would let one person record a decision as another, and a worker record one as a person |
| K-6 | A confirmation is bound to the exact revisions it answered | An article that moved on is a different question |
| K-7 | The run records the threshold it decided under | A later policy change cannot silently re-explain an earlier decision |
| K-8 | One fact crosses the boundary: EVT-DED-001, carrying counts and the threshold, not membership | A proposal is never published. A suggestion another service consumes is a decision |
| K-9 | A member reservation row makes "an article is in at most one cluster" a storage fact | A second cluster claiming an article already spoken for collides on a key that exists, where a real conditional write would refuse it |
| K-10 | Grants: `pipeline:read` to read, `pipeline:run` to run a pass or record a suggestion, `editorial:review` to answer one | Both machine acts sit under the pipeline grants; answering is an editorial act because a merge changes what readers see |
| K-11 | Every illegal transition in this context now maps to a conflict rather than a generic refusal | The only illegal transitions here are "already answered" and "already closed", which are exactly what a stale caller should see as 409 |

### The gates were broken to check they bite

| Break | Failures | Reverted |
| --- | --- | --- |
| Remove the tenant from the dedup partition key | 2 (`TestTenantIsolationOnePassNeverSeesAnotherTenantsArticles`, `TestTenantIsolationAProposalIsAnsweredOnlyInsideItsOwnTenant`) | yes, back to 0 |
| Disable the system-principal refusal in `AnswerProposal` | 1 (`TestTheServiceThatProposesAMergeCannotAnswerIt`) | yes, back to 0 |

### L. Two governance records that did not exist

Acquisition landed earlier the same day with no ADR, and the `Scope:` paragraph
of `docs/gates/G0.md` still named only the shared kernel, the contracts and the
Content slice. A context that exists in code and in no record is precisely the
silent inconsistency the review process exists to prevent, so:

- **ADR-0023** records the Acquisition context: compliance-first collection, the
  expiring robots decision, the subscription binding an exact definition
  version, the batch limit fixed at acceptance, and the two exported facts.
- **ADR-0024** records Duplicate resolution as above.
- The G0 exception scope now names both, and notes that neither has a deployable.

### Not done and why

| # | Item | Reason |
| --- | --- | --- |
| N-21 | An inbound adapter or deployable for Duplicate resolution | Waits on the identity decision (ADR-0006), like Content's and Acquisition's |
| N-22 | A calibrated similarity threshold | The number would come from four hand-written examples. A calibration claim needs a measured corpus; the current figures are recorded in ADR-0024 so the next person starts from evidence |
| N-23 | A model adapter that actually produces proposals | The proposal path is proven end to end through a service principal. Which model, and where it runs, is a cloud-tier and ADR-0006 question |

### Verification performed

`make verify` passes. Coverage: dedup domain 97.2%, application 87.8%, adapters
80.5%, each against its per-layer floor. The module-wide isolation suite is 40
`TestTenantIsolation*` tests. The end-to-end test drives a pass through the real
store, replays the outbox through the integration mapper, and asserts that
exactly one fact of the four recorded crosses the context boundary.

## 2026-09-13 — Newsletter: immutable versions and an approval that cannot migrate (ADR-0025)

The last step before content reaches readers directly. Two properties decide
whether the record is trustworthy afterwards: whether what was approved can
still be identified, and whether the person named on an approval saw what was
sent.

| # | Action | Result |
| --- | --- | --- |
| M-1 | Versions are append-only and immutable; there is no method that edits one | A revision is a new version, a rollback is a new version derived from an earlier one, and a delete is archival. Removing versions would destroy the evidence of what readers were sent |
| M-2 | A version records the hash of exactly its content, computed by the use case at the moment of writing | The caller never supplies a hash. The body lives behind its own port addressed by that hash, so storing it is idempotent, and a body read back is re-hashed before it is returned |
| M-3 | An approval binds one exact version, its exact content hash and its exact article revisions | All three are stated by the approver and all three are checked. An approval given against a stale view is refused rather than applied to whatever is there now |
| M-4 | A new version after approval drops the approval and emits `newsletter.approval.superseded.v1` | Content nobody approved must not inherit somebody's name, and an audit asks when an approval stopped being true |
| M-5 | A model may draft; only a person may approve or send | A model-written version records both the model and the person who asked, on the version, so an approver sees what they are approving. `Service.person` refuses a system principal on every path that ends with readers receiving something |
| M-6 | Drafting and approving are separate grants | That separation is the whole value of an approval: someone other than the drafter can be required to give it. A drafter approving their own issue is refused |
| M-7 | What was sent takes no new versions and no second send | A correction is a new issue |
| M-8 | One fact crosses the boundary: EVT-NWS-001, carrying the version's identity, hash, item count and author, never the body | Approval, supersession, sending and archival stay local |
| M-9 | `tenanttest.FullGrants` gained the three newsletter grants | The fixture refused the happy path until it did, which is the fixture working as documented |

### The gates were broken to check they bite

| Break | Failure | Reverted |
| --- | --- | --- |
| Drop the tenant from the newsletter partition key | `TestTenantIsolationANewsletterIsReadableOnlyInsideItsOwnTenant` | yes |
| Let a service principal approve | `TestAModelMayDraftAnIssueButNeverApproveOne` | yes |
| Let an approval survive a new version | `TestANewVersionAfterApprovalDropsTheApproval` | yes |

### Not done and why

| # | Item | Reason |
| --- | --- | --- |
| N-24 | Delivery to readers | Sending is recorded, not performed. The provider integration is a cloud-tier concern excluded from the G0 exception |
| N-25 | The model-gateway call behind `refine` | The authorship and refusal paths are proven; which model and where it runs is an ADR-0006 and cloud-tier question |
| N-26 | An inbound adapter or deployable | Waits on the identity decision, like the three contexts before it |

### Verification performed

`make verify` passes. Coverage: newsletter domain 92.3%, application 85.0%,
adapters 77.8%, each against its per-layer floor. The end-to-end test drives
draft, revise, approve, send and read-back through the real store, then replays
the outbox through the integration mapper and asserts that exactly two of the
five recorded facts cross the context boundary.

## 2026-09-13 — The pipeline seams, and a guardrail that was never running (ADR-0026)

Four contexts existed and none was connected to another. This entry closes the
seams and records the defect that closing them uncovered.

### N. The seams

| # | Action | Result |
| --- | --- | --- |
| P-1 | An article records its origin: the raw item, the source policy, and the hash of exactly the bytes collected. Set at creation, no setter | EVT-CNT-001 is emittable, closing the gap ADR-0022 recorded. An article a person typed has no origin and produces no such fact |
| P-2 | Normalization is idempotent through identity: the article id is derived from the raw item id by prefix substitution | Redelivery collides on an existing key instead of producing a second article. No de-duplication table to keep consistent |
| P-3 | The fetched body is re-hashed against the receipt before anything is built from it | Without it the recorded origin would assert a link nobody verified, and the receipt would stop being evidence |
| P-4 | Both new inbound handlers take their scope from the admitted context and check the envelope's tenant against it | A fact is data. A handler taking its scope from the payload would let a fact choose whose data it becomes |
| P-5 | Duplicate resolution keeps its own candidate projection, fed by EVT-CNT-001 | It never queries Content. A candidate is dated by when the platform learned of it, not by a source's claim, so a back-dated story cannot take over every cluster |
| P-6 | The candidate pool port moved to `application` | An inbound projection writes it and an outbound store implements it; declaring it in either adapter made the two import each other |
| P-7 | Content's and Acquisition's outbox rows now carry the event they announce | A row that records that a fact happened but cannot rebuild the fact is a log line, not an outbox. Recorded as a stand-in: a durable outbox stores the rendered envelope at commit time |
| P-8 | `test/pipeline` drives source → collection → article → dedup → newsletter through real adapters and real facts, delivering every fact twice | The first test that proves the contexts compose rather than that each works alone |

### O. A guardrail that was never running

`tools/archcheck` skipped any directory whose name starts with a dot, so it
would not walk `.git` or a stray `.claude/worktrees` copy. The root is passed as
`.`, and `.` starts with a dot. The analyzer skipped the root on its first step
and reported **a clean tree over zero files, on every run, including in CI**.

Every test in its own suite passed an absolute temporary directory. That is
precisely why none caught it: the analyzer was proven against an invocation
nobody uses. `tools/repocheck` guards its root explicitly and was unaffected.

With the walk repaired the analyzer immediately found two real violations:

| Violation | Disposition |
| --- | --- |
| `internal/dedup/adapters/outbound` imported `internal/dedup/adapters/inbound` | Introduced by this work. Fixed by moving the port to `application` |
| `internal/content/application/grant_test.go` imported `internal/content/adapters/outbound` | Pre-existing. The layer table already names `test/` as the only position allowed to wire real adapters to real use cases, so the file moved to `test/editorial` |

A rule forbidding the mirrored direction was added, and
`TestTheAnalyzerScansWhenTheRootIsADot` now runs the analyzer from `.` and fails
if it reports a clean tree. It fails against the previous behaviour.

This is the second vacuous gate found in this repository, after
`test-tenant-isolation` pointed at a directory a merge had emptied. Both were
green. The lesson recorded in both: a gate must be proven against the invocation
that is actually used, and the way to prove it is to break the thing it guards
and watch it go red.

### The seams were broken to check they bite

| Break | Failures | Reverted |
| --- | --- | --- |
| Mint a fresh article id per delivery instead of deriving it | `TestAStoryTravelsFromSourceToNewsletter`, `TestRedeliveryOfOneCollectedItemProducesOneArticle` | yes |
| Skip the body hash check in the normalizer | `TestASubstitutedCollectedItemIsRefused` | yes |

A first attempt at the identity break substituted one deterministic derivation
for another and the suite stayed green. That is recorded because it is the
failure mode of mutation testing: a mutation that preserves the property proves
nothing, and reading it as "the test does not bite" would have been wrong.

### Not done and why

| # | Item | Reason |
| --- | --- | --- |
| N-27 | An outbox relay deployable | Ordering, retries, poison messages and delivery marking are a cloud-tier concern. The test relay delivers each fact twice and is not adversarial |
| N-28 | A durable outbox storing the rendered envelope | Belongs with the storage adapter (ADR-0003/0004). Until then pending facts are lost on restart |

### Verification performed

`make verify` passes, now for the first time with `archcheck` actually scanning.
Coverage holds against every per-layer floor, with the two new inbound adapters
at 81.9% (content) and 100% (dedup).

## 2026-09-13 — Workflow operations, and a rule that was wrong (ADR-0027)

The four contexts compose, and nothing orchestrated them. This is the process
manager: it records where a pass got to, and it decides nothing about content.

| # | Action | Result |
| --- | --- | --- |
| W-1 | Starting a run requires a caller-supplied idempotency key, written as a row in the same commit as the run | Two concurrent requests with one key produce one run; the loser reads the winner rather than refusing. Keys are per tenant, so two tenants may use the same one |
| W-2 | Stages are an ordered list and monotonicity is checked against rank | `ACQUIRE → NORMALIZE → DEDUPLICATE → REVIEW → ASSEMBLE`, forward only |
| W-3 | A run rests at `REVIEW` because the stage declares it needs a person | Reached by the pipeline's shape, not by a caller remembering to stop |
| W-4 | A failed stage stalls the run; a spent retry budget fails it | A run whose only legal next step is one nobody will take is a stuck run with extra steps |
| W-5 | "Every run reaches a terminal or review state" is checked over the transition graph | `TestEveryRunCanReachATerminalState` walks from every state. Reading the table and believing it is how the property gets quietly lost |
| W-6 | Abandoning is a separate outcome from failing, with its own state and its own field on the fact | A run someone stopped on purpose is not an incident; reporting it as one teaches an operations team to ignore the alert that matters |
| W-7 | `pipeline:recover` is separate from `pipeline:run`, and a service principal can do neither of the recovery decisions | A run awaiting a human decision that a worker could resume was never waiting for one |
| W-8 | Two facts cross the boundary: EVT-WFL-001 naming both stages, EVT-WFL-002 naming which of three outcomes | Acceptance stays local: a run that has done nothing is not yet news |

### A guardrail rule that was wrong

A rule forbade `internal/workflowops` from importing `internal/*/adapters/outbound`,
reasoning that "a process manager never reads a foreign repository". It had
never fired, because the analyzer was scanning nothing until the previous entry.

Repaired and with this context landed, it fired on Workflow Operations importing
**its own** outbound adapter, which is how it stores its own runs. The intent is
about foreign repositories, and the `cross-context` rule already enforces that
independently. That was verified directly, by importing another context's
outbound adapter and watching `cross-context` refuse it, before the redundant
rule was removed.

Removed rather than allowlisted; the reason is in the config's own comment; and
`TestAContextMayImportItsOwnOutboundAdapter` pins the distinction.

That is three guardrail defects found in this repository, all of them green:
a vacuous isolation target, an analyzer scanning zero files, and a rule that
forbade the wrong thing. Each was found by writing code the rule should have had
an opinion about, and none by reading the rules.

### The gates were broken to check they bite

| Break | Failures | Reverted |
| --- | --- | --- |
| Drop the tenant from the idempotency key partition | `TestTenantIsolationTwoTenantsMayUseTheSameIdempotencyKey` | yes |
| Let a service principal resume a run awaiting a person | `TestRecoveryIsAnOperatorsDecisionAndNotAWorkers` | yes |
| Remove the retry bound | `TestAStalledRunIsRetriedThenEnded`, `TestRetryingAStageIsBoundedThenTheRunIsEnded` | yes |

### Not done and why

| # | Item | Reason |
| --- | --- | --- |
| N-30 | A backoff policy and per-stage retry budgets | Five attempts is a bound, not a tuning. A measured policy needs production behaviour to measure |
| N-31 | A deadline on a stalled run | Making a stalled run visible is an alarm, which is cloud-tier work |
| N-32 | A deployable | Waits on ADR-0006, like the four contexts before it |

### Driving the pipeline with it found an off-by-one

`test/pipeline` now drives the whole editorial pipeline through the process
manager, with the orchestration in the composition-root position rather than
inside the context.

Doing that found a defect the unit tests had not: a stage reached by completing
the one before it recorded no attempt, because only `Begin` counted. Every stage
after the first had one more execution than its budget named, and the defect was
invisible until a stage failed repeatedly, which is exactly when a retry bound
matters. Entering a machine stage now counts as an attempt; arriving at a stage
that needs a person does not, because the attempt starts when somebody resumes.

That is the argument for integration tests that exercise a failure path rather
than only a happy one. The unit tests were thorough and green, and the property
they were checking was the wrong shape.

### Verification performed

`make verify` passes. Coverage: workflow domain 93.9%, application 86.0%,
adapters 75.6%, each against its per-layer floor. `test/pipeline` drives the
pipeline through the process manager, including a stage that always fails and a
stage that fails once and recovers.

## 2026-09-14 — Branch consolidation onto one shared kernel

Inputs: every open branch and pull request in `COPUR/daily-ev-news-serverless-go`.
Seven documentation branches (PRs #2, #5, #6, #7, #8, #9, #10), the
implementation line carrying five bounded contexts with their adapters and one
deployable (PRs #13 and #14), and the line carrying Tenant Management, the
WP-0.4 ADRs, `tools/tracecheck` and two archcheck rules (PR #11).

### What the consolidation found

| # | Finding | Action |
| --- | --- | --- |
| C-01 | Two lines had independently built the platform on **incompatible shared kernels**. One makes `DataScope` a sealed interface with `TenantScope`/`PlatformScope` structs, an `ActorSubjectId`, and `NewTenantContext(actor, decision)`. The other makes `DataScope` an opaque struct with `TenantScope(id)`/`PlatformScope()` as constructors, a plain verified `Principal`, an allowlisted `SystemService`, `Epochs`, typed `Code` errors, `ValidateOpaqueId`, `Correlation` and `ContentHash`, and `NewTenantContext(principal, decision, now, maxStaleness)`. Neither could compile against the other. | The struct kernel is adopted. Tenant Management, `tracecheck` and the two archcheck rules are rewritten against it; the five contexts, their adapters and the deployable land unchanged. |
| C-02 | `AdmitService` returned an `AdmissionDecision`, but the adopted kernel admits a system actor to a `TenantContext` directly — a service holds no membership, so a decision's subject and membership version would have to be invented for it, and inventing them is what would let a worker be mistaken for a member. | `AdmitService` returns a `TenantContext` built by `NewSystemTenantContext`. Its tenant checks are unchanged, and the kernel's own service allowlist must now admit it as well as this context's. |
| C-03 | The admission decision was bound to a request nonce. The adopted kernel has no field for one and bounds reuse by dating the decision instead. | The nonce stays a request-shape requirement and the claim that it binds the decision is withdrawn. Staleness is what makes a decision short-lived, and the code says so. `AdmissionService` now takes a clock, because the thing that dates a decision has to be substitutable in a test. |
| C-04 | `archcheck`'s `scope-parameter` rule exempted only a function returning an `AdmissionDecision`, so C-02's signature would have been pushed into taking the scope it exists to derive. | The exemption names both admission results. Failing test first. |
| C-05 | `repocheck`'s `absolute-home-path` rule read the `/users/` segment of a documented remote endpoint as a developer's home directory, failing the build on the API catalogue. | The rule now ignores `http(s)` URL paths and still catches a home path written as a `file:` URL. Failing test first; the guardrail was narrowed to what it means, not relaxed to let the artefact pass. |
| C-06 | `repocheck`'s branch standard did not admit the `claude/` prefix, which fails CI before it reaches any content. | Ported, with the development plan's prose on why the two coding-agent prefixes exist. Failing test first. |
| C-07 | Four **compiled guardrail binaries** were committed at the repository root — `covercheck` and `repocheck` as macOS arm64 from one line, `archcheck` and `tracecheck` as Linux ELF, both put there by this consolidation's own previous commit — and the artifact manifest pinned three of the four names, never `tracecheck`, with the `archcheck` line still holding the hash of a superseded Mach-O build. `make` runs these with `go run`. | Removed and ignored. A machine-specific binary is not an artefact. |
| C-08 | `scripts/verify_artifacts.py` had been merged into unparseable Python: two provenance-count blocks interleaved, an `errors.append(` never closed, and a duplicated entry in `REQUIRED_FILES`. | Repaired to one coherent provenance assertion over the measured counts; `validate_workflow` keeps both sides — this line's loop over every workflow plus the other's comment stripping, job-level permissions rule and diagram-freeze assertion. |
| C-09 | The documentation merges resurrected nine Go files from an earlier era of `main`, redeclaring `Grant`, `GrantSet`, `inventoryEntry`, `isStdlib`, `branchRe` and `CheckBranchName` and breaking the build. | Deleted. |
| C-10 | `IMPLEMENTATION_PROJECT_PLAN.md` carried **two WP-0.7 rows** after the merges, an older one shadowed by the current one. | The stale row is dropped and WP-0.8 takes its place in the M0 table. |
| C-11 | ADR-0012's "Exists today" section described the kernel that lost: `sealedScope()`, `ValidateScope`, `SameScope`, `ErrInvalidTenantId`, archcheck rule names that no longer exist, a `SharedEventId` fixture that does not exist, and a `test/tenantisolation` directory that the isolation gate no longer reads from. | Rewritten against the tree that exists, including the epoch field names and the analyzer's real gap: key builders and `dynamodbav` records exist, a rule enforcing them does not, and the stores behind them are in-memory. |
| C-12 | `docs/wp-0.0-package-consolidation` is PR #13's base but has no open pull request of its own, and its content already reached `main` through PR #3. PR #13 is stacked on an orphan. PR #12 duplicates a branch-prefix change already carried elsewhere. | Recorded here for the owner; no branch is deleted by this consolidation. |

### A sixth context found late

`feature/cpointelligence-epdk-read-pilot` was not in the original consolidation
plan and turned out to be a whole sixth bounded context: forty-one files, the
CPO intelligence domain, application and EPDK anti-corruption adapter, a
governed egress client at `internal/platform/httpclient`, `sharedkernel.Money`,
and a tenant-isolation suite. It is included.

It cost far less to port than Tenant Management did, because it touches the
kernel in only a few places. Three decisions were not mechanical:

| # | Finding | Action |
| --- | --- | --- |
| C-13 | The context used a distinct `PlatformScope` **type**, so a parameter or a fake said "platform" by itself. Under the adopted kernel both scopes are one type, and a straight substitution would have left `platformScopeFor`, both platform-reader fakes and two isolation assertions accepting a tenant scope on a platform-owned read while still passing. | Each of them now asserts `IsPlatform` and not merely validity. The guarantee the type used to give for free is now stated explicitly, in the five places that depended on it. |
| C-14 | `ScopeKind` had no `String`, and the view serializer needs the kind alone — a tenant view must not repeat the tenant identity in its body. | `ScopeKind.String` added to the kernel, failing test first. The unset and any unknown kind render as `"unset"` rather than defaulting to a named kind, so a forgotten scope is never labelled as a platform read. |
| C-15 | `TestDoTimesOut` in the egress client was genuinely flaky under a loaded `-race` run of the whole module, and failed once here. Its handler blocked on the **request** context, so the client's own timeout cancelled the request, the handler returned, and the server wrote an implicit empty 200 that could reach the client before its deadline error surfaced — reported as a schema failure instead of a timeout. | The handler now blocks on a channel the test releases on the way out, so the server never responds and the only reachable outcome is the timeout. Not a re-run: the race was in the test. |

The adapter was checked against the standing EPDK constraint before being
taken. It is read-only by policy: GET and HEAD are the only methods the policy
validator accepts, the host, port, path prefix and media types are exact, the
User-Agent is required and honest, there is no credential anywhere in it, and
the only TLS relaxation is a loopback test pool refused unless `testing.Testing()`
is true and the policy host is itself loopback. Nothing imitates a client
identity and nothing bypasses TLS.

One structural change: the adapter lived at `adapters/outbound/epdk/`, a
nesting the adopted line's new `layer-position` rule does not allow, and the
rule's own reasoning is that an unfamiliar directory is a design question. The
other five contexts keep their outbound adapters flat, so this one was
flattened to match rather than the rule widened. Nothing imported it yet.

### Ported into the consolidated line

ADR-0001..ADR-0015 with their index rows; the WP-0.8 client scope migration
allocation in the roadmap and the project plan; the NFR intake-path rule and
the NFR-DAT-001 citation defect; `tools/tracecheck` and its two Makefile
targets; the `scope-parameter` and `context-value` archcheck rules; the
fourteen Tenant Management aggregates and the admission use case.

`TenantAccount.KernelLifecycle` projects fifteen lifecycle states onto the
kernel's four. It is lossy on purpose and conservative in one direction only:
each step of a suspension reads as suspended, each step of the terminal path as
offboarding, and `LifecycleUnknown` maps to the empty lifecycle, which the
kernel treats as inadmissible rather than as any named state. `CellId` moves
into the Tenant Management vocabulary, because the kernel flattens placement to
a bare string that a consuming context only compares.

### Not done, and why

The coverage floors on the consolidated line are 85% domain, 75% application
and 70% adapters. The line being retired had raised its floors to 90/90, but it
only had to carry two contexts at that bar. Raising the floor here today would
fail `acquisition/application` at 77.3% and `acquisition/domain` at 88.4% — a
real gap in another context's tests, not a consolidation question. The floors
are left where they are and the gap is recorded for whoever raises them.

`make tracecheck` still reports 137 unresolved BOM citations over 26 distinct
identifiers. Most are the Media delta identifiers `IMPLEMENTATION_ROADMAP.md`
REC-18 records as allocated but never added to the bill of materials, whose
application is WP-0.0's act; the WP-0.4 records ported here cite the same
unallocated identifiers again, which is why the count is higher than the
identifier count. `make verify` runs `tracecheck-registers`, the subset that is
clean, so a regression is caught while the backlog stays visible.

`claude/sweet-bassi-1e982b` carries only the `claude/` branch-prefix change,
which is already in this line by another route, so it is consolidated by
content and nothing of it is lost.

### Verification

`go build`, `go vet` and `go test` are clean across the module. `archcheck`,
`repocheck`, the per-layer coverage floors, `test-tenant-isolation` and
`tracecheck-registers` pass. Tenant Management covers 97.0% (domain) and 86.8%
(application). `ARTIFACT_MANIFEST.sha256` is regenerated last.

## 2026-09-14 — Product catalog, and a contradiction between two package documents (ADR-0028)

The domain document states three invariants for `CatalogImport` in one sentence.
Each fails differently if taken loosely, so each is made checkable here rather
than promised.

| # | Action | Result |
| --- | --- | --- |
| R-1 | An import's retry identity is a source digest the caller declares before any chunk arrives | The chunks read must combine to it: each chunk carries the digest of the bytes it was parsed from, and the import checks the total wherever it is treated as finished. A fabricated digest and a second file's chunks are both refused. The source row is written with the import, so a second offer of the same declaration collides. Keys are per tenant |
| R-2 | An import declares its chunk count up front | Without it completeness is unanswerable: a file that stopped early looks finished. A missing chunk and a failed chunk fail the same check |
| R-3 | A chunk is accounted for once | Re-reading one lets a second attempt change what an earlier check approved: the immutability defect, one step earlier |
| R-4 | The active-version pointer lives on the `Catalog`, not the import | Switching it is one write. An import that could mark itself active makes activation two writes, with a no-active or two-active state between them. The repository commits both aggregates together, checking both expected versions first |
| R-5 | An activated import is terminal | It takes no more chunks and cannot be rejected. That is exactly what makes it a rollback target: a target that could change is not one |
| R-6 | A rollback target must be a version this catalogue actually served | Rolling back to something merely validated would point at a version nobody saw and which is not frozen |
| R-7 | Product rows are keyed import-first | A newer version writes different rows rather than overwriting older ones. The immutability rule is a key layout, not a promise |
| R-8 | A reclassification derives a new validated version and does not activate it | A migration is two decisions, and the version it came from is untouched |
| R-9 | Governed commands preview, then require a phrase derived from that preview's digest | A phrase cannot be learned once and reused, nor replayed once the catalogue has moved on. A migration that would change nothing is refused rather than run |
| R-10 | A service principal is refused every path that changes what readers see | A worker doing that unattended is how a bad vendor file becomes everybody's problem at three in the morning |

### A contradiction between two package documents

The tenant access plan §3.7 ports the current platform's `catalog.product.changed`
topic to a `catalog.product.changed.v1` tenant fact. The integration event
catalogue in §7 of the domain document lists only EVT-CAT-001 for this context,
and its own preamble says internal step details stay local.

The domain document wins. A fact per product for a whole import is an unbounded
fan-out of internal steps, and an activation already tells a read model that
everything it holds for this tenant is superseded. The plan's row is amended in
the same change, so the two documents agree rather than one silently losing.

This is the second documented contradiction resolved by amending rather than
by choosing silently; the first was the editorial lifecycle against the pipeline
state list in ADR-0022.

### The gates were broken to check they bite

| Break | Failures | Reverted |
| --- | --- | --- |
| Drop the tenant from the catalogue partition | `TestTenantIsolationACatalogueIsReadableOnlyInsideItsOwnTenant` | yes |
| Remove the chunk completeness check | `TestAFileBecomesTheCatalogueOnlyAfterItIsWholeAndChecked`, `TestNothingIsVisibleUntilEveryChunkHasBeenChecked`, `TestStoredStateIsRecheckedWhenItIsReadBack` | yes |
| Skip the confirmation comparison | `TestAnEarlierVersionIsUnchangedAndRollingBackRestoresIt` | yes |

### Not done and why

| # | Item | Reason |
| --- | --- | --- |
| N-33 | Chunked derivation for a reclassification | It restates the live version into one chunk, capping a reclassifiable catalogue at the per-chunk product bound. A larger catalogue needs chunked derivation |
| N-34 | Reading a superseded version's products | The rows remain and are addressable, but no use case exposes them. What that should be for is a product question, not a storage one |
| N-35 | Rate limiting on confirmation phrases | The phrase prevents mistakes and replay, not a determined operator. Rate limiting is an edge concern |
| N-36 | A deployable | Waits on ADR-0006, like the five contexts before it |

### Verification performed

`make verify` passes. Coverage: catalog domain 95.0%, application 82.3%,
adapters 76.7%, each against its per-layer floor.

## 2026-09-15 — Seven records that described a tree that is not there

Before the consolidated branch was offered for review, every checkable factual
claim in its description was put to an adversarial pass: one reader per claim,
asked to disprove it against the repository rather than confirm it, and to treat
an unverifiable claim as refuted. Eighteen claims survived. What did not
survive is below. Two of the seven are defects in the records themselves rather
than in the description, which is why they are recorded here.

| # | Claim as written | What the tree says |
| --- | --- | --- |
| V-1 | ADR-0028 decision 1, its alternatives table, review-log row R-1 and the `RequestImportCommand` comment: an import's retry identity is the hash of the file, so a caller cannot supply a key that disagrees with the bytes | It is a caller-supplied key. `SourceHash` is a string on the command; `sk.ParseContentHash` matches `^sha256:[0-9a-f]{64}$` and nothing else, and no file bytes ever reach the context. A probe against the real service accepted a fabricated digest, collapsed two different files declared under one digest into one import, and made two imports out of one file declared under two. The alternatives table rejected "a caller-supplied idempotency key" on a distinction the code does not draw |
| V-2 | ADR-0028 decision 9: a rollback or a reclassification with no confirmation reports how many products it affects | Only a reclassification counts. The rollback preview passes the literal `1` and names the two versions; nothing in `RollBack` loads the live import's products |
| V-3 | ADR-0012: the `tenant-sentinel` rule's regular expression covers `global`, `public`, `TENANT#global`, `TENANT#public` and `TENANT#platform`-shaped strings | There is no regular expression: `tools/archcheck` does exact equality against four literals in `architecture-boundaries.json` — `global`, `public`, `TENANT#platform`, `default-tenant` — plus a `tnt_` prefix test. A probe containing `TENANT#global` and `TENANT#public` passed unflagged; `default-tenant` was caught and the record never named it |
| V-4 | ADR-0012: `make verify` runs the shared-kernel coverage floor and an Arm64 target that reports no deployables until `cmd/` exists | It runs the per-layer floors over every package, `tracecheck-registers`, and an Arm64 target that now builds `cmd/content-editorial-api` |
| V-5 | ADR-0021: the Product catalog context "holds an object reference and a content hash" | That describes the retired implementation. The adopted import holds a declared source digest and the chunks a reader hands it; nothing in `internal/catalog` mentions an object reference |
| V-6 | This log, 2026-09-14: `make tracecheck` reports 117 unresolved BOM citations, all pre-existing | 137 at the time it was written, over 26 distinct identifiers, and not all pre-existing: the WP-0.4 records ported in the same pass cite the same unallocated identifiers again |
| V-7 | The `Q-1`..`Q-8` row labels of the workflow-operations entry above | `Q` is a bill-of-materials prefix, so `tracecheck` read eight table labels as citations of queue identifiers that do not exist. Relabelled `W-1`..`W-8`, which is outside every BOM namespace. The count falls to 131 over 20 identifiers, all of them genuine unresolved citations. The "129 over 18" first written here was wrong when written — `go run ./tools/tracecheck` reports 131 over 20 at that commit and at every commit since — and is corrected in the 2026-09-18 entry below |

### Not done and why

| # | Item | Reason |
| --- | --- | --- |
| N-37 | Verifying a declared source digest against the file | The component that reads vendor files is not in this slice, and it is the only place the bytes exist. Recorded as an accepted risk on ADR-0028 rather than papered over: until it exists, "import is idempotent" holds against the declaration, not the file |
| N-38 | A `tracecheck` rule that would have caught V-7 | A table label that happens to match a register prefix is indistinguishable from a citation without knowing the table. Choosing labels outside the namespaces is cheaper than teaching the tool about tables |

### Verification performed

`make verify` passes. `go run ./tools/tracecheck` reports 131 findings over 20
identifiers, down from 137 over 26, with no rule newly excluded. (The figure
first recorded here, 129 over 18, was wrong; see V-7 and the 2026-09-18 entry.)

## 2026-09-15 — A guardrail that makes C-07 impossible rather than fixed

C-07 recorded four compiled guardrail binaries committed at the repository
root. The consolidation removed them and added `.gitignore` entries, which
fixes the four that were there and nothing about the fifth. The Product catalog
branch, whose content was otherwise adopted whole on 2026-09-14, had since
force-updated to carry a structural fix instead. It is ported here.

The reason the existing checks missed them is the point: `repocheck`'s content
scanner opens files whose extension it recognises, and a Go build output has no
extension at all. A name-based rule would have the same hole. The ported check
reads leading bytes, so an executable is refused whatever it is called.

| # | Action | Result |
| --- | --- | --- |
| X-1 | `repocheck` gains `compiled-binary`, matching leading bytes against the formats a Go toolchain emits | ELF, five Mach-O variants, WebAssembly and `ar`. A build output committed under any name is refused |
| X-2 | Exemption is git's answer, not a list of directory names | The ported form skipped every dot-directory, `vendor` and `node_modules` by name. An adversarial pass built the real arm64 deployable and planted it at `.github/actions/verify/evcheck` and `.claude/hooks/evcheck` — 38 tracked files live under those two — and `repocheck` reported clean. The walk now descends everywhere but `.git`, and `git check-ignore` decides what is exempt, so building stays legal and committing the output does not |
| X-3 | PE is identified by its signature, not by the two bytes `MZ` | `MZ` is the ISO 3166 code for Mozambique and the opening of one base64 blob in 4096. The ported form refused `countries.csv` as "a compiled executable", and the inline `repocheck:allow` waiver could not reach it: that is read per line by the content scanner, and this rule runs outside it. The DOS header's `e_lfanew` is now followed to a real `PE\0\0` |
| X-4 | The rule ships with the negative fixtures it lacked on the branch it came from | Nine executable formats must each fire; twelve legitimate files must not, including the three `MZ` collisions. Four committable directories must be read and `.git` must not. A rule that flagged real content is one a reviewer learns to skip, which is how the four survived the checks already here |
| X-5 | One record was wrong about what was found, and correcting it introduced a second error | The branch's own comment said three, because `tracecheck` did not exist when it was written. C-07 already had it right at "two macOS arm64, two Linux ELF", and the first attempt at this port overwrote that with a false "three Mach-O, one ELF" — read off the commit that *added* `archcheck` rather than the tree that *held* it, which `617b7b7` had since rebuilt from Mach-O to ELF. The tree at `53d9d97^` is `covercheck` and `repocheck` Mach-O, `archcheck` and `tracecheck` ELF. C-07 is restored |
| X-6 | ADR-0012's `repocheck` rule list names it | The list omitting a rule is how a record goes stale one rule at a time, which V-3 and V-4 already showed on this same section |

### Not done and why

| # | Item | Reason |
| --- | --- | --- |
| N-39 | Refusing a file that opens with `#!` and carries an executable further in | Proved reachable: a 31-byte shebang header hid a 7.2 MB arm64 ELF from every gate here. It is not fixed by reading further, because a shell script legitimately embeds arbitrary data; catching it means deciding what a script is allowed to contain, which is a different rule with a different argument. Recorded rather than left unsaid |
| N-40 | Making `scripts/verify_artifacts.py` refuse to manifest a binary | The manifest was no backstop: it pinned three of the four names and its `archcheck` line was stale against the tree. That is a second hole in a second tool. `compiled-binary` fails the build before the manifest is reached, so this is the smaller half |
| N-41 | Removing the three binaries still committed at the tips of `feature/content-editorial-slice` and `feature/workflow-operations` | They are gone from `main` and from this line. Rewriting two branches this pull request does not own is the owner's call, not a consolidation act |

### The rule was attacked before it was trusted

The first form of this port passed its own tests and `make verify`, and was
wrong in three ways that only an attack found. Thirty-two claimed defects were
raised against it and each was given to a second reader asked to refute it by
execution; seventeen were refuted, seven were blocking.

The attack that mattered built this repository's real arm64 deployable and
planted it at `.github/actions/verify/evcheck` and `.claude/hooks/evcheck`.
Both gates passed: `repocheck: clean`, and after the routine
`--write-manifest` step the artifact check passed at 418 files with a 7.2 MB
ELF pinned in the tree. That is verbatim the failure this rule exists to
prevent, reproduced against the rule itself.

Against the current form the same attack yields three findings and exits 1,
`docs/countries.csv` opening `MZ,Mozambique` is not flagged, and
`build/bootstrap` still is not. `make verify` passes.

## 2026-09-17 — Closing N-37: a declared digest that now has to be true

N-37 recorded that nothing verified a catalogue import's declared source digest
against the vendor file, because the component that reads the file is not in
this slice and is the only place the bytes exist. That was accurate and it was
a property `main` claimed and did not have: ADR-0028 said an import was
idempotent, and three probes showed a fabricated `sha256:aaaa…` accepted and
activated, two different files under one declared digest collapsing into one
import, and one file under two digests making two.

The fix does not wait for the reader. It changes what the reader must say.

| # | Action | Result |
| --- | --- | --- |
| Y-1 | A chunk carries the digest of the bytes it was parsed from | The context still never holds bytes. The only component that does now states what it read, which is the smallest honest contract that makes the claim checkable here |
| Y-2 | The declared source digest is the combination of the chunk digests, in ascending order, one per line as `<number>:<digest>` | Stated exactly in ADR-0028 because a caller must compute the same value. A caller chunks the file to send it, so it has every part |
| Y-3 | The check runs inside `requireComplete` | So validating, activating and rehydrating all ask it. Storage is not trusted to have kept the claim true — a stored import whose chunks no longer combine to its declared digest fails to load |
| Y-4 | Order is inside the digest | The same parts in a different order are a different file. A test pins that two orderings do not produce one digest |
| Y-5 | A derived import builds its source digest by the same rule | A reclassification reads no file, so its one chunk's digest names what produced it — the version it came from and the move — and the source digest is combined from that. The check asks one question of every import rather than exempting derived ones, and two identical migrations remain one import |

### What this does not do, stated plainly

A reader that computes its digests from bytes it invented, consistently across
every chunk, is believed. No design inside a context that never sees the file
can refuse that. What changed is that the trust is now in one named component
holding the file, rather than spread across every caller of every command, and
that a caller who declares one file and loads another is refused.

### Not done and why

| # | Item | Reason |
| --- | --- | --- |
| N-42 | A reader that computes the declared digest from the file | It is the same component N-37 named and it still does not exist. What exists now is the contract it must satisfy and the check that catches it not satisfying it |
| N-43 | Migrating imports stored before this change | The in-memory store holds nothing across a restart, so there is nothing to migrate. A persistent adapter (ADR-0003) lands with the chunk digest in its record from the start; the record already carries the field |

### Verification performed

The three probes that established N-37 were replayed against the fix. The
fabricated digest and the swapped file are both refused at validation, before
anything becomes visible, and the honest path activates unchanged. They are
kept as `TestADeclaredFileMustBeTheFileActuallyLoaded` rather than discarded.
`make verify` passes.

## 2026-09-18 — Closing N-39: what a magic number cannot see

N-39 recorded that a file opening with `#!` and carrying an executable further
in walks past `compiled-binary`, which reads leading bytes. It was proved
reachable when that rule was written: a 31-byte shebang header hid a 7.2 MB
arm64 ELF, `repocheck` reported clean, and the artifact manifest pinned it.

The entry said reading further is not the answer, because a shell script may
legitimately contain anything, and catching it means deciding what a script is
allowed to hold. That framing was the obstacle. The question is not what a
script may contain; it is what this repository commits.

It commits text. That is measured, not asserted: every one of the tracked files
is valid UTF-8 with no NUL byte, diagrams included, because they are SVG.

| # | Action | Result |
| --- | --- | --- |
| Z-1 | `repocheck` gains `non-text-file`: a committable file whose contents are not valid UTF-8, or that holds a NUL byte, is refused | The NUL test is the one that matters — no text format here contains one and every executable format does. A payload behind any header, not only `#!`, is caught |
| Z-2 | The rule states a property this repository has rather than one it wants | Its exception list is empty and named in code, so adding a binary file is a change a reviewer sees. A binary file here is a design question, as an unfamiliar directory is for `layer-position` |
| Z-3 | A build output is left to `compiled-binary` | One file under two rules teaches a reader that the second is noise. `non-text-file` skips what `looksExecutable` already claims, so each finding says the most specific true thing |
| Z-4 | Exemption is `git check-ignore`'s answer, as it is for `compiled-binary` | `build/` stays legal. The blind spot that rule had under `.github/` and `.claude/` is not re-introduced: the smuggler planted at `.github/actions/x/hook.sh` is refused |
| Z-5 | Eight ADRs, `INVARIANTS_AND_BOUNDARIES.md` §3.2 and ADR-0012's rule list are updated in the same change | They said "four checks" and named four. A count without the name is worse than a stale count, and this is the third time this set has had to be corrected rather than written correctly |

### What this does not catch, stated rather than implied

A payload encoded as text — base64 behind the same shebang — is text, and
passes. That is a different defect: this rule is about opacity, and base64 is
not opaque so much as tedious. A reviewer can see it and ask. Nothing here
claims to stop obfuscation, and a rule that tried would start refusing the
manifest, the lockfile and every legitimate encoded blob.

### Not done and why

| # | Item | Reason |
| --- | --- | --- |
| N-44 | Refusing a text-encoded payload | It is readable, which is the property this rule exists to protect. Catching it means judging intent from content, which is a different argument and a much worse false-positive profile |
| N-45 | A size bound on committed files | A 7.2 MB file is suspicious and this rule now catches the one that mattered, but "too large" is a threshold nobody can defend and a large legitimate document is plausible here |

### Verification performed

Proved red before green, with the real deployable rather than a fixture: the
arm64 build of `cmd/content-editorial-api` behind a `#!/bin/sh` header gave
`repocheck: clean` on `main` at `7237f30`, and gives
`zz_smuggler.sh:0: [non-text-file] this file is not text` here. The same
payload planted at `.github/actions/x/hook.sh` is refused, and under `build/`
it is not. `make verify` passes.

## 2026-09-18 — Closing N-40: a manifest that guaranteed what it should have refused

N-40 recorded that `scripts/verify_artifacts.py` would still manifest a binary
if asked. C-07 already recorded that the manifest pinned three of the four
names. What neither said is that the gate went green on it. At `08516fd` the
three compiled binaries then at the repository root — `archcheck`, `covercheck`
and `repocheck`, 11.42 MB, all three macOS arm64 — each carried a manifest line
matching the bytes committed, and the script reported **"artifact verification
passed: 169 files"**. The integrity check was not missing them; it was
asserting they belonged. A manifest that ignores a build output is incomplete.
One that guarantees it is worse than having none.

The tree C-07 itself describes, `53d9d97^` = `617b7b7`, is one day later and a
different picture, which the first draft of this entry got wrong: a fourth
binary (`tracecheck`) had arrived with no manifest line, and `archcheck` had
been rebuilt as Linux ELF (`ea6005ab…`) while its manifest line still held the
superseded macOS digest (`4facc168…`). Of the four, two pins held. The script
fails there — 95 errors, most of them unrelated staleness — so the sentence
"it pinned three of them, so the integrity check was asserting that 11 MB of
somebody else's architecture belonged" is true of `08516fd` and false of the
commit it was written about. X-5 exists because an earlier pass miscounted
Mach-O against ELF in this same place; naming the commit is what stops it
happening a third time.

Reproduced on `main` at `e47b193` before changing anything. A 7.2 MB arm64
build placed at `docs/zz_binary` failed validation only as "file missing from
manifest" — and the documented remedy for that is `--write-manifest`, which
pinned it and made the next run report **"artifact verification passed: 421
files ... manifest valid"**. The same `--write-manifest` also pinned a
*git-ignored* build output at `./archcheck`, which `.gitignore` names
explicitly as an accident to expect.

| # | Action | Result |
| --- | --- | --- |
| AA-1 | `validate_committed_content` refuses a file that is not text, before the manifest is written | `--write-manifest` writes only when there are no errors, so the refusal is what stops the pin. Both paths now exit 1 and nothing is written |
| AA-2 | A build output in one of the listed formats is named as one | Leading bytes matching ELF, five Mach-O variants, WebAssembly or `ar` report "compiled executable, which the manifest must never pin"; anything else non-text reports "not text". The test is a byte-0 prefix match and the script has no shebang handling, so a `#!/bin/sh` header, a BOM or a single space demotes the same payload to the generic message a PNG would get. Both stop the pin, so a wrapped executable is refused just as firmly; it is named less precisely. A `GOOS=windows` PE is also refused as "not text" rather than named, since PE is a signature the DOS stub points at rather than a prefix |
| AA-3 | The rule is duplicated from `repocheck` rather than delegated to it | The artifact-integrity workflow installs no Go toolchain: no `setup-go` step and no `go` command. Its three steps are `actions/checkout`, then `python3 scripts/verify_artifacts.py` with `sh scripts/verify_proposed_plantuml.sh` and `sh -n scripts/verify_rendered_diagrams.sh`, then `python3 scripts/verify_svg_change_policy.py` — `python3` and `sh`, not `python3` alone, as this row first said. Go is set up only in `pr-verify`, whose `go-quality` job runs `make verify`. Two implementations of one rule is a cost; a gate that cannot run in its own job is a bigger one. The duplication is recorded here rather than discovered later |
| AA-4 | ADR-0012 and the change-governance skill say what the script refuses | The skill restates the `--write-manifest` step rather than owning it: `AGENTS.md` step 7 and `README.md` have carried that instruction since the repository's first commit, and the skill names `AGENTS.md` as authoritative. This change adds the refusal to the skill's boundary section only. Those two higher-authority copies still present `--write-manifest` as the remedy for a missing-from-manifest failure without the refusal or its remedy — N-50 |

### Not done and why

| # | Item | Reason |
| --- | --- | --- |
| N-46 | A test harness for `scripts/verify_artifacts.py` | It has none, and nothing in `make verify` runs Python tests. This rule is proved by execution against the real payload rather than by a fixture, which is weaker than every Go guardrail here and is worth saying rather than leaving for someone to notice. Adding one is a new gate with its own argument |
| N-47 | Reconciling the two text checks | `repocheck` and this script now implement the same byte test separately, and they already disagree in three ways: `repocheck` exempts every path `git check-ignore` matches and this does not; `repocheck` carries a reviewed `textExceptions` allowlist and this has none; and a Windows PE is refused here and missed there (N-48). A shared definition would need one of them to call the other, which the workflow layout forbids, or a third artefact both read. Neither is this change |
| N-48 | `repocheck` misses a Windows PE entirely | `FindNonTextFiles` hands the whole file to `looksExecutable`, which confirms a PE by following `e_lfanew` wherever it points, and defers the file to the compiled-binary rule. That rule reads only `headerLength` = 68 bytes and `isPE` refuses to guess past what it was given, so it cannot confirm a PE whose `e_lfanew` exceeds 64 — which is every PE a Go toolchain emits (0x80). Reproduced: a 1,575,936-byte `GOOS=windows GOARCH=amd64 go build` next to a control ELF gives `repocheck: clean` for the PE and a `compiled-binary` finding for the ELF. `scripts/verify_artifacts.py` refuses the same file as "not text". `main_test.go` exercises ELF payloads only, so nothing there catches it. Raising `headerLength` changes what a gate accepts and is its own change with its own argument |
| N-49 | This script has no git-ignore exemption and no allowlist | `repository_files()` walks the filesystem and never consults git; it skips only `.git`, `__pycache__`, `build/`, `.claude/worktrees`, `settings.local.json` and `*.pyc`/`*.pyo`. `repocheck` deliberately does the opposite — "building is not the offence, putting the result somewhere it would be committed is". So a git-ignored build output at `./archcheck`, exactly the accident `.gitignore` lines 17-21 anticipate, is `repocheck: clean` and is now refused here, and `--write-manifest` refuses with it until the file is deleted. Before this change the same file was silently *pinned*, which is worse, so this is not a regression — but the remedy is "delete the file", and neither the error text nor the skill says so |
| N-50 | `AGENTS.md` and `README.md` still document `--write-manifest` without the refusal | Both carry the instruction, `AGENTS.md` step 7 since the repository's first commit, and the skill names `AGENTS.md` as authoritative over itself. Only the skill's boundary section was amended here, so the documentation hole is closed where an agent reads second, not first |

### Verification performed

Proved red before green by hand, against a real arm64 build rather than a
fixture — because there is no harness to hold one (N-46). On `main` at
`e47b193`: `--write-manifest` pinned `docs/zz_binary` and validation then
passed at 421 files. Here, both the bare binary and the same payload behind a
`#!/bin/sh` header are refused, `--write-manifest` exits 1, and
`ARTIFACT_MANIFEST.sha256` is left unwritten — `grep -c zz_
ARTIFACT_MANIFEST.sha256` returns 0. On a tree with no non-text file outside
`build/` the script exits 0. `make verify` passes.

Two qualifications the first draft of this section left out. The shebang
smuggler was pinnable at `e47b193` only at a path whose suffix is outside
`TEXT_SUFFIXES`: `docs/zz_smuggler` was pinned, while `docs/zz_smuggler.sh` —
the name the N-39 entry above uses — was already refused there by the
pre-existing `validate_text_hygiene` as "text file is not UTF-8", and
`--write-manifest` already exited 1. And the plain run exited 1 at `e47b193`
too; what changes for it is the reason, not the exit code. Only
`--write-manifest` changes exit code, 0 to 1.

Where the new failure surface lands: CI runs this on a fresh `actions/checkout`,
which has no untracked or git-ignored file, so the N-49 false-positive path
cannot be reached there. It is reachable only by a local `make verify`, which
nothing tests (N-46). That is the concrete cost of N-46, and a stronger reason
for it than "weaker than every Go guardrail here".

## 2026-09-18 — Correcting the N-40 record: an adversarial pass I first declared dead

The entry above was verified after it merged, by eighteen agents each asked to
refute one claim of it. I had declared that run failed on a zero-byte output
file and an empty journal, reported "nothing to correct", and re-run a smaller
fleet that returned ten green verdicts. The first run had not failed. It was
still going, and it came back with nine refutations. Both the entry above and
the pull-request body for `b77d9d6` carried claims that do not survive reading
the repository. Every refutation below was re-derived here before being acted
on, because two of them are themselves wrong.

| # | Finding | Correction |
| --- | --- | --- |
| AB-1 | "It pinned three of them, so the integrity check was asserting that 11 MB of somebody else's architecture belonged" was written about `53d9d97^` = `617b7b7`, where it is false: `archcheck`'s manifest line held a superseded digest and `tracecheck` had none, so two pins held and the script fails there with 95 errors | True of `08516fd` instead — three binaries, all macOS arm64, 11.42 MB, every pin matching, `artifact verification passed: 169 files`. The claim needed a commit named, not retracting. Both the refuting agent ("only two pins ever held") and the sweep ("no size for the pinned three is recoverable") were wrong about this; `git show 08516fd:<name>` recovers all three |
| AB-2 | "The `artifact-integrity` workflow … its only steps are `actions/checkout` and `python3`", in the pull-request body, in row AA-3 and in the `validate_committed_content` docstring | The job has three steps and runs two `sh` scripts as well, one of them a real PlantUML check that needs the runner's Java. The load-bearing half — no `setup-go`, no `go` command, so this script cannot delegate to `repocheck` — holds. Corrected in all three places |
| AB-3 | "The bare binary and the shebang smuggler get different, true messages", read as a distinction the script draws | It is a byte-0 prefix match with no shebang handling. A BOM, a space or a newline ahead of the same ELF produces the same generic message, as does a PNG. Both still stop the pin. Recorded as the limit of a magic-byte test rather than presented as a feature |
| AB-4 | The `main` column of the shebang row, "pinned" | Pinned only at a path outside `TEXT_SUFFIXES`. `docs/zz_smuggler.sh` was already refused at `e47b193` by `validate_text_hygiene`; `docs/zz_smuggler` was pinned. `tools/repocheck/text.go` carried the same overstatement and is corrected with it |
| AB-5 | "`str.decode` from the standard library" | `str` has no `decode` in Python 3. The call is `bytes.decode` on what `Path.read_bytes()` returned. The conclusion — no import added — holds |
| AB-6 | "the 129 BOM citations", and V-7's "129 over 18" above | `go run ./tools/tracecheck` reports 131 over 20 identifiers, and reports the same at `65bdec3`, the commit that wrote "129 over 18". The figure was wrong when written, not drifted. Both places corrected |
| AB-7 | "`P-32`. No ID is raised or retired" and "No record changes status", four lines under "Closes N-40" | The change closes N-40 and raises N-46 and N-47. The narrow readings hold — no ADR or gate record changes status — and are now said narrowly |
| AB-8 | "Records updated: ADR-0012 … and the change-governance skill" | Omits `PACKAGE_REVIEW_LOG.md`, which carries 38 of the changed lines and is where N-46 and N-47 are defined |
| AB-9 | "`repocheck` enforces the same property in Go, and this duplicates it" | The same byte test, not the same rule. Three verified disagreements, now listed in N-47: git-ignore exemption, `textExceptions`, and a Windows PE that `repocheck` misses entirely |

### Not done and why

| # | Item | Reason |
| --- | --- | --- |
| N-48 | Making `repocheck` confirm a Go-emitted PE | Reproduced and recorded in the entry above; the comment at the constant now says so instead of claiming the length is sufficient. It changes what a gate accepts, and a guardrail's threshold is not a side effect of a documentation pass. **Closed the same day — see the entry below.** |
| N-49 | A git-ignore exemption for `scripts/verify_artifacts.py` | Recorded above. Adding one makes this script consult git, which is a new dependency for a check whose value is that it needs nothing |
| N-50 | Amending `AGENTS.md` step 7 and `README.md` | Both still document `--write-manifest` with no mention of the refusal or its remedy. They are the authoritative copies the skill defers to, so amending them is worth its own change rather than a footnote to this one |
| — | The sweep's remaining stylistic objections | Twenty-eight were raised; the nine above are the ones that are wrong on the facts. "Worse than having none" and "certified" were called unearned rhetoric. Both are defended: a manifest that pins a build output records it as expected content, and `--write-manifest` is what made the gate report green over one. They are kept |

### Verification performed

`GITHUB_HEAD_REF=claude/sharp-cerf-luemdj make verify` passes.
`python3 scripts/verify_artifacts.py` passes. The manifest was regenerated
**last**. Every figure quoted above was re-derived from `git show` and from
running the tools, not carried over from the verification report: the four
blobs at `617b7b7` (4,587,949 ELF / 2,517,842 Mach-O / 4,512,370 Mach-O /
3,166,653 ELF), the three at `08516fd` (11,420,342 bytes, all Mach-O arm64),
the manifest outcome at each of `5c8b5e9`, `62ee659`, `08516fd` and `617b7b7`,
the `.sh` versus extension-less smuggler at `e47b193`, the git-ignored
`./archcheck` before and after, and a 1,575,936-byte `GOOS=windows` build
against `repocheck`.

## 2026-09-18 — Closing N-48: a rule that read 68 bytes and called it the whole file

`repocheck` passed a Windows executable. `FindNonTextFiles` hands the whole
file to `looksExecutable`, which confirms a PE by following the DOS header's
`e_lfanew` wherever it points, and defers the file to the compiled-binary rule
so one file is not reported under two rules. That rule read `headerLength` =
`0x40 + 4` = 68 bytes, and `isPE` refuses to guess past what it was given, so
it could not confirm a PE whose signature sits at 0x80 — which is where every
`GOOS=windows` Go build puts it. The file fell between the two rules and
nothing reported it.

The existing `pe` case passed throughout, because `pePreamble` puts `e_lfanew`
at 0x40 exactly: the one offset that fits in the header. A fixture built to the
shape of the implementation rather than the shape of the artefact proves the
implementation consistent with itself.

Writing the failing test surfaced a second defect in the same eight lines.
`e_lfanew` is a `uint32` a crafted file chooses, and `offset+4 > uint32(len)`
wraps: `0xffffffff` computes to 3, passes the bounds test, and then slices
`header[4294967295:3]`. A 68-byte file beginning `MZ` panicked the run, so a
guardrail reported nothing at all about any file in the tree. This is not
reachable by an honest build output, but it is reachable by anything a
contributor commits.

| # | Action | Result |
| --- | --- | --- |
| AC-1 | `looksExecutableFile` follows the DOS stub into the file | A file beginning `MZ` costs one four-byte `ReadAt` at the offset it names; every other file costs nothing. Exact rather than a larger header for the whole tree, and `headerLength` now bounds what is read rather than where a signature may sit |
| AC-2 | `peSignatureOffset` returns an `int64` and `isPE` compares in `int64` | The wrap is unrepresentable rather than guarded against. An offset past the end returns false, which is what "not a PE this can confirm" means |
| AC-3 | The handoff between the two rules is intact | A Go-emitted PE is reported once, by `compiled-binary`, and `FindNonTextFiles` still returns nothing for it. Verified by a subtest asserting both directions |
| AC-4 | Red proved before green against a real build output | A 1,575,936-byte `GOOS=windows GOARCH=amd64 go build` next to a control ELF gave `repocheck: clean` for the PE before, and a `compiled-binary` finding for both after. The crafted-offset subtest panicked the test binary before and passes now |

### Not done and why

| # | Item | Reason |
| --- | --- | --- |
| N-49 | A git-ignore exemption for `scripts/verify_artifacts.py` | Unchanged by this: the script still walks the working tree rather than git, so a git-ignored `./archcheck` blocks `--write-manifest` until it is deleted. Adding one makes this script consult git, which is a new dependency for a check whose value is that it needs nothing. **Closed the next day — see the entry below, which answers that objection rather than overriding it.** |
| N-50 | Amending `AGENTS.md` step 7 and `README.md` | Unchanged by this. Both still document `--write-manifest` with no mention of the refusal or its remedy |
| — | A PE that begins with something other than `MZ` | A DOS header is how a PE is identified, and a file that does not carry one is not one this rule claims to find. Nothing here claims to stop deliberate obfuscation; the non-text rule is what catches opaque content whatever its leading bytes |

### Verification performed

`GITHUB_HEAD_REF=claude/sharp-cerf-luemdj make verify` passes.
`python3 scripts/verify_artifacts.py` passes and the manifest was regenerated
**last**. `go test ./tools/repocheck/` passes, including the five new subtests
of `TestTheCompiledBinaryRuleConfirmsAGoEmittedPE`: a signature past the header
is confirmed, the non-text rule still defers it, an offset the file does not
reach is not a PE, a `0xffffffff` offset neither panics nor is confirmed, and
prose beginning `MZ` is still left alone.

## 2026-09-19 — Closing N-49: asking git what it would refuse to commit

`scripts/verify_artifacts.py` walked the filesystem and never consulted git, so
a build output at a path `.gitignore` names explicitly — `/archcheck`,
`/covercheck`, `/repocheck`, `/tracecheck`, `build/`, `coverage.out` — was
treated as repository content. Before N-40 it was silently **pinned**; after
N-40 it was **refused**, and `--write-manifest` refused with it. That is the
step `AGENTS.md` mandates after every artifact change, so a developer who ran
`go build ./tools/archcheck` could not regenerate the manifest until they
worked out which file to delete, with nothing saying so. `repocheck` has always
taken the opposite position, and states it: building is not the offence,
putting the result somewhere it would be committed is.

N-49 was held back on the ground that consulting git is "a new dependency for a
check whose value is that it needs nothing". That objection is answered rather
than overridden. When git cannot answer — not installed, not a repository, an
error, a non-zero exit that is not `check-ignore`'s "nothing matched" — nothing
is exempt and the walk is exactly what it was. The script still runs with no
git at all; git widens the exemption, and the check does not depend on it.
`scripts/verify_svg_change_policy.py` already shells to git in the same CI job,
and `subprocess` is standard library, so no module is added.

| # | Action | Result |
| --- | --- | --- |
| AD-1 | `git_refuses_to_commit` exempts untracked paths that `git check-ignore` matches | One `ls-files` and one `check-ignore --stdin`, both NUL-separated, for the whole walk. A stray `./archcheck` and anything under `.idea/`, `.cache/` or `*.log` is left alone instead of refused |
| AD-2 | A tracked file is never exempt, whatever `.gitignore` says | Corrected on 2026-09-19 by the mutation testing in the N-46 entry below. This row said "`check-ignore` answers about ignore rules and not about tracking", and that is wrong: it consults the index unless given `--no-index`, so a tracked path is already reported as not ignored. The property holds and the probe that demonstrated it was sound; the mechanism was misattributed to a hand-written `ls-files` filter, which was a second implementation of a guarantee git already gives and has been removed |
| AD-3 | `CONTENT_EXCEPTIONS`, empty, mirrors repocheck's `textExceptions` | A named file may hold something other than text, and an entry is a change to this script a reviewer sees. A compiled executable is never exempt: the magic-byte branch returns before the list is consulted, so an entry admits content review cannot read, not a build output |
| AD-4 | The machine-local list stays | Asking git does not subsume it. Neither `.claude/worktrees/` nor `settings.local.json` is in `.gitignore`, so git would commit both; the two exemptions answer different questions. It is also the floor when git cannot answer |

### Not done and why

| # | Item | Reason |
| --- | --- | --- |
| N-46 | A test harness for `scripts/verify_artifacts.py` | **Closed the same day — see the entry below.** Still none at the time of writing, and this was the **third** behaviour change to this script proved only by hand — N-40, N-48's sibling corrections, and this. The repeated-failure rule in `AGENTS.md` says to add a check rather than a reminder, and this is the reminder. What makes it its own change rather than a line here: `make verify`'s step list is documented in `AGENTS.md`, ADR-0012 and `INVARIANTS_AND_BOUNDARIES.md`, so adding a Python test step edits the gate and the records that describe it |
| N-50 | Amending `AGENTS.md` step 7 and `README.md` | Unchanged. Both still document `--write-manifest` with no mention of the refusal. The skill's boundary section now also says a git-ignored build output does *not* trip it, which is one more thing those two do not say |
| — | Reconciling the two implementations (N-47) | They now agree on the git-ignore exemption and both carry an empty exception list, so two of the three recorded disagreements are gone. They are still separate objects that can drift, and the machine-local paths remain a genuine difference |

### Verification performed

`GITHUB_HEAD_REF=claude/sharp-cerf-luemdj make verify` passes and the manifest
was regenerated **last**. Proved by five reproductions, since there is no
harness to hold them (N-46):

1. **Nothing committed was dropped.** On a clean tree `--write-manifest` still
   writes 420 entries, and the file differs from its predecessor in exactly one
   line: this script's own digest.
2. **The N-49 case.** A gitignored ELF at `./archcheck` — `git check-ignore`
   says ignored, `git status --porcelain` says nothing — now gives "artifact
   verification passed: 420 files", `--write-manifest` writes 420 entries, and
   `archcheck` has no manifest line.
3. **The rule still bites.** The same ELF at `docs/zz_probe_bin`, untracked and
   not ignored, still gives "compiled executable, which the manifest must never
   pin" and `--write-manifest` still exits 1 writing nothing.
4. **Tracked beats ignored.** `docs/zz_tracked.log` matches `*.log` and
   `check-ignore` says ignored before it is tracked; `git add -f` makes it
   tracked, and it is manifested — 421 entries including it. The sentence that
   followed here, "without the `ls-files` guard it would have been dropped", was
   wrong: git's own index check is what holds the property, as the N-46 entry
   below establishes by mutation.
5. **Git unreachable.** With `PATH` holding no git (`shutil.which("git")` is
   `None`), the same `./archcheck` is refused again: nothing is exempt and the
   behaviour is what it was before this change.

## 2026-09-19 — Closing N-46: the gate that checked everything and was checked by nothing

`scripts/verify_artifacts.py` is the gate that refuses a compiled binary, holds
the pre-G0 boundary and owns the integrity manifest. Nothing tested it. Three
behaviour changes to it — N-40's content rule, the corrections that followed,
and N-49's git exemption — were each proved by running it by hand and reading
the output, and each time this log recorded that as a weakness and moved on.
`AGENTS.md` says that when a finding repeats, add a check rather than a
reminder. Written three times, the reminder became `scripts/test_verify_artifacts.py`.

This is a change to the gate, not only an addition beside it, which is why it
was held as its own item: `make verify`'s step list is stated in `AGENTS.md`,
ADR-0012 and `INVARIANTS_AND_BOUNDARIES.md`, and all three are corrected here.

| # | Action | Result |
| --- | --- | --- |
| AE-1 | 25 tests over `unittest`, standard library only | No dependency, matching the script's own argument for existing. The script is loaded by path, because `scripts/` is not a package. `ROOT` and `MANIFEST` are read at call time, so each test points them at a tree of its own |
| AE-2 | `make test-scripts`, wired into `make verify` before `docs-verify` | `python3 -m unittest discover -s scripts -t scripts`. The top-level directory is `scripts` itself so no `__init__.py` is needed, and any future `test_*.py` beside it is picked up without a Makefile change |
| AE-3 | The claims previously made by hand are now assertions | A bare ELF is named; a payload behind a shebang, a BOM, a space or a newline is refused as "not text"; a Go-shaped Windows PE (`e_lfanew` 0x80) is refused though not named; non-UTF-8 is refused; text passes. `CONTENT_EXCEPTIONS` admits a PNG and never an executable, and its emptiness is itself asserted |
| AE-4 | N-49's silent failure mode has a test | `test_a_tracked_path_is_never_exempt`: a tracked file matching `*.log` is not exempt. Also covered: untracked-and-ignored is exempt, untracked-and-not-ignored is not, outside a repository nothing is, with `subprocess.run` raising `OSError` nothing is, and an empty walk consults git not at all |
| AE-5 | The write gate is tested end to end, against the real repository | `--write-manifest` writing only when the error list is empty lives in `main()`, beside validators a synthetic tree cannot satisfy. So those three tests run the real script here: the manifest is saved and restored whatever happens, probes are removed on cleanup, and the two that need the write to *succeed* skip when the tree is already red. The one that needs it to *fail* runs regardless, because it asserts on its own probe's error |
| AE-6 | The harness immediately found that N-49 shipped a redundant filter and a wrong explanation | The first mutation run removed `git_refuses_to_commit`'s hand-written `ls-files` filter and **every test still passed**. `git check-ignore` consults the index unless given `--no-index`, so a tracked path is already reported as not ignored — git gives the guarantee the filter was written to give. The filter is removed, the docstring now names `--no-index` as the flag deliberately not passed, and AD-2 and probe 4 of the N-49 entry above are corrected. This is the case for a harness, made by the harness on its first run |

### Not done and why

| # | Item | Reason |
| --- | --- | --- |
| — | Coverage measurement for Python | `tools/covercheck` enforces per-layer floors for Go. A second coverage mechanism for one script is a gate with its own threshold argument (P-04: the number goes in a record before it is measured), and 25 tests over four public functions is not the case that needs one |
| — | Tests for the other three scripts | `verify_svg_change_policy.py`, `verify_proposed_plantuml.sh` and `verify_rendered_diagrams.sh` have none. `test_*.py` beside them would be discovered without a Makefile change, so the harness is in place; writing them is not this change |
| N-50 | Amending `AGENTS.md` step 7 and `README.md` | Unchanged. Both still document `--write-manifest` with no mention of the refusal or its remedy |
| N-47 | Reconciling the two text implementations | Unchanged: they agree on the git-ignore exemption and both carry an empty exception list, and the machine-local paths remain a genuine difference |

### Verification performed

`GITHUB_HEAD_REF=claude/sharp-cerf-luemdj make verify` passes, with
`test-scripts` reporting 25 tests, 2 skipped. `python3 scripts/verify_artifacts.py`
passes and the manifest was regenerated **last**.

A harness that passes proves nothing about a harness that bites, so each claim
above was checked by breaking the thing it covers and watching the right test
fail:

| Mutation | Result |
| --- | --- |
| Remove the `ls-files` filter from `git_refuses_to_commit` | **All 25 passed** — the finding in AE-6. The filter was redundant and is gone |
| Pass `--no-index` to `check-ignore`, which turns off the index check the property actually relies on | `test_a_tracked_path_is_never_exempt` fails |
| Delete the `CONTENT_EXCEPTIONS` check | `test_a_named_exception_is_honoured` fails |
| Disable the `EXECUTABLE_MAGIC` branch | Three fail, including `test_an_exception_never_admits_a_compiled_executable` and the end-to-end `test_an_error_leaves_the_manifest_untouched` |
| Return `b""` instead of `None` when git raises `OSError` | All 25 passed, and this one is an equivalent mutant rather than a gap: with a single `check-ignore` call, "git could not answer" and "git matched nothing" both give the empty set |

Directly established: `git check-ignore` reports a path matching `*.log` as
ignored before `git add -f` and not ignored after it, and reports it as ignored
either way under `--no-index` (git 2.43.0).

## 2026-09-19 — The CI/CD topology was already written; what was missing was the decision

Asked to consolidate the branch and environment model into CI/CD, the first
finding was that most of it exists. `CI_CD_ARCHITECTURE.md` has carried the
seven-workflow catalogue, the build-once release bundle, the OIDC role model,
dev/staging/production promotion, rollback and the acceptance gates since
2026-09-01, in 797 lines. `ARCHITECTURE_PRINCIPLES.md` P-27 states build-once
promotion as a principle. Writing a second topology document would have produced
the failure this log keeps recording under other names: two records describing
one thing, drifting apart, with no rule saying which wins.

What was genuinely absent was the decision connecting two documents that already
agreed. `CI_CD_ARCHITECTURE.md` describes environments; `DEVELOPMENT_PLAN.md`
section 3.1 says `main` is the only long-lived branch. Both are true and
consistent, and nothing stated the relationship, so "which branch does
production deploy from" had an answer nobody had written down. WP-0.4 lists
promotion among the decisions it must record, and the ADR index says a decision
whose context exists in the package documents but which no record has authored
is exactly that work.

| # | Action | Result |
| --- | --- | --- |
| AF-1 | **ADR-0030** records the decision rather than restating the pipeline | An environment is a promotion target selected by a release ID and never a branch; `main` stays the only long-lived branch, section 3.1 unamended; local is not a deployment target but the P-32 clean-clone check; what differs between environments is configuration, approval and evidence, never the revision or the artifact bytes |
| AF-2 | The per-environment-branch model is recorded as the rejected alternative, not omitted | It would need a section 3.1 amendment in the same change, and it makes the promoted artifact a function of a branch tip rather than a release ID, which breaks build-once the first time a merge lands on `staging` that is not byte-identical to what `main` built. Three further alternatives are recorded with their reasons, one of them deferred rather than rejected |
| AF-3 | `CI_CD_ARCHITECTURE.md` gains the two things it did not say | "What an environment is, and is not", stating the branch relationship at the point a reader asks; and "What exists today", naming the two workflows that exist against the seven catalogued, and the five that `scripts/verify_artifacts.py` refuses until G0 is Approved |
| AF-4 | The document says plainly that it is a specification | Sections 7 to 12 are written in the present tense and describe nothing that is running. That is now stated rather than left for a reader to infer from the status header |
| AF-5 | The record was allocated 0029, then renumbered to 0030 before merge | PR #22 (`feature/content-local-token-middleware`) was opened eight minutes earlier against the same `main` and had already taken 0029 for a local development principal source. Neither was merged, so nothing was allocated yet and this is not a renumbering of an allocated identifier — it is two branches reading the same `main` and reaching the same next number. The earlier pull request keeps 0029. `docs/adr/README.md` is the serialisation point the multi-agent ownership skill names, and this is what colliding on it looks like: cheap to fix while both are open, a conflict on `main` if neither side looks |

### Not done and why

| # | Item | Reason |
| --- | --- | --- |
| — | The five missing workflows | `release.yml`, `promote.yml`, `rollback.yml`, `preview.yml` and `teardown-preview.yml` are cloud-tier artifacts. `docs/gates/G0.md` reads `Status: Not held`; the implementation exception opens code, not cloud. The artifact check refuses the deploy verbs, credential keys, `infra/`, `.tf`, `template.yaml` and `samconfig.toml` outright, so this is a boundary, not a preference |
| — | Consolidating `pr-verify.yml` and `artifact-integrity.yml` | Offered and not taken in this pass. It would let the artifact check delegate to `repocheck` instead of duplicating its byte test (N-47), which is the one real argument for it; against that, the artifact job needs no Go toolchain today and gains a dependency by merging. It is a change with a trade-off, so it is a change with its own record |
| — | A mechanical check that `promote.yml` rebuilds nothing | Named in the ADR's Enforcement section as not yet enforceable, because the workflow does not exist. Recording an enforcement path that cannot run yet is better than discovering later that there was never one |
| N-47, N-50 | Unchanged | Neither is touched by this pass |

### Verification performed

`GITHUB_HEAD_REF=claude/sharp-cerf-luemdj make verify` passes and the manifest
was regenerated **last**. `python3 scripts/verify_artifacts.py` accepts ADR-0030
against the required-section list and the index, and `go run ./tools/tracecheck`
reports 131 findings over 20 identifiers, unchanged — the ADR cites P-27, P-32,
NFR-DEP-001, NFR-DEP-002, NFR-DEP-005, NFR-SEC-010 and NFR-OBS-008, each
confirmed present in its register before being cited.

## 2026-09-19 — Closing N-50: the remedy where an agent reads first

`scripts/verify_artifacts.py` has refused non-text content since N-40 and
exempted what git would refuse to commit since N-49. Neither change reached the
two documents that instruct the step it refuses on. `AGENTS.md` step 7 said
"Run `python3 scripts/verify_artifacts.py --write-manifest` last" and nothing
more; `README.md` gave the two commands and nothing more. The
change-governance skill carried the refusal and its remedy, and named
`AGENTS.md` as authoritative over itself — so the repository's own precedence
order had the explanation in the file that defers and not in the files
deferred to.

That mattered concretely. Before N-49 a stray `./archcheck` blocked
`--write-manifest`, and the only instruction an agent had said to run the
command that was refusing. After N-49 that particular case is exempt, but a
non-text file git would commit still stops the regeneration, and the remedy was
still unwritten where it is read first.

| # | Action | Result |
| --- | --- | --- |
| AG-1 | `AGENTS.md` step 7 carries the refusal and the remedy | `--write-manifest` writes only when there are no errors, so refused content stops the regeneration instead of being pinned; delete the file rather than re-running the flag, which refuses with it |
| AG-2 | Both documents name the escape hatch and its limit | If the content genuinely belongs, its path goes in `CONTENT_EXCEPTIONS` — a reviewed change to the script, never available to a compiled executable, which the magic-byte branch refuses before the list is consulted |
| AG-3 | Both state the N-49 exemption, so the common case is not mistaken for the refusal | A build output `git check-ignore` matches and git does not already track is exempt: a stray `./archcheck` or anything under `build/` is left alone |
| AG-4 | The skill stops claiming the two lack it | Its boundary paragraph pointed at N-50 by name. It now says the two carry the same remedy and that it restates them, which is the precedence the skill's own preamble declares |

### Not done and why

| # | Item | Reason |
| --- | --- | --- |
| N-51 | `README.md`'s CI-workflow paragraph is garbled | *Corrected on 2026-09-19 by the entry below: the attribution here is wrong. `28f45cf` wrote those sentences cleanly; the garbling came from `65bdec3`, the seven-branch consolidation in this session.* A sentence breaks mid-clause at "Pull requests cannot change rendered SVGs until the architecture owner" and the next line resumes "action, and no AWS credentials or deployment permissions. Its portable diagram gate…", repeating most of a paragraph already above it. It is a bad edit rather than a wrong statement, and it is about the diagram gate rather than the manifest, so it is not this change's subject. Recorded rather than folded in, because one pull request is one reviewable change |
| N-47 | Reconciling the two text implementations | Unchanged: they agree on the git-ignore exemption and both carry an empty exception list; the machine-local paths remain a genuine difference |

### Verification performed

`GITHUB_HEAD_REF=claude/sharp-cerf-luemdj make verify` passes, `test-scripts`
reporting 25 tests, and the manifest was regenerated **last**. No behaviour
changes here: every statement added to `AGENTS.md` and `README.md` is asserted
by an existing test in `scripts/test_verify_artifacts.py` — the write gate by
`test_an_error_leaves_the_manifest_untouched`, the exception list and its limit
by `test_a_named_exception_is_honoured` and
`test_an_exception_never_admits_a_compiled_executable`, and the git-ignore
exemption by `test_a_gitignored_build_output_does_not_block_the_write` and
`test_an_untracked_ignored_path_is_exempt`. The documents were written from the
tests rather than from memory of the code.

## 2026-09-19 — The editorial deployable could not serve a request

Inputs: `cmd/content-editorial-api` at `db44c0e`; ADR-0022's accepted risk "the
composition root verifies no token"; ADR-0006 clauses 3, 5 and 7; a local run of
the deployable against a stub Tenant Management responder implementing
`contracts/tenant-admission.v1.json`.

### Findings

The risk ADR-0022 recorded was measured rather than reasoned about. Built and
run locally, the deployable started, listened, and shut down cleanly on
`SIGTERM`, and answered `401 unauthenticated` to all eleven routes under
`/v1/tenants/{tenantId}/articles` — for every credential shape a client could
present. The stub admission responder logged no request from the API at all, so
nothing below the handler was reachable: not admission, not a use case, not the
aggregate. `inbound.WithVerifiedPrincipal` is the only way to establish a
principal, and it had no caller outside its own test.

A second finding came out of the same run and is **not** fixed here. Approval is
unreachable in the shipped wiring for an unrelated reason: `NewStaticMediaGateway()`
starts with no validated cover asset, `Validate` has no production caller, and
there is no Media context, so `approve` answers `422 cover_asset_required`
always. The editorial lifecycle therefore dead-ends at `UNDER_REVIEW`. That is
ADR-0022 decision 4 working as recorded — the port exists before Media does —
but it means the lifecycle cannot complete until WP-7A.4.

| # | Action | Result |
| --- | --- | --- |
| AC-1 | ADR-0029 records a third, development-only credential class | Off unless `CONTENT_API_LOCAL_PRINCIPAL` equals the literal `enabled`; enabling it without at least 32 hex-encoded key bytes, or in a Lambda runtime, is a startup failure |
| AC-2 | `internal/content/adapters/inbound/localtoken.go` verifies it | HMAC-SHA256, one fixed algorithm, a domain separator, signature checked before the payload is parsed, `hmac.Equal` for the comparison, standard library only |
| AC-3 | The payload is closed and carries no authority | Subject and session only; a tenant, grant, membership or placement claim is a refused credential rather than an ignored field. Placement comes from the runtime |
| AC-4 | The lifetime bound is on issue, not on use | `expiry - issued` above fifteen minutes is refused, so a credential minted to live a year is refused while still fresh rather than accepted for its last fifteen minutes |
| AC-5 | Every failure produces the one existing refusal | Absent, malformed, unsigned, wrongly signed, expired and over-claiming credentials all reach the handler with no principal and get `401 unauthenticated`; the caller never learns which check refused it |
| AC-6 | ADR-0022's risk bullet amended, BOM FN-API-16 amended | The standing FN-API-16 clause and its execution role are unchanged; no new BOM identifier allocated and no SEC-nn control claimed |

### Not done and why

| # | Item | Reason |
| --- | --- | --- |
| N-51 | ADR-0006's Lambda authorizer adapter | Needs the cloud tier of G0 — an authorizer template, a Cognito client, a credential — which is locked until the owner records G0 as Approved |
| N-52 | Sender-constrained binding for the local credential | ADR-0006 clause 5 retains the binding and this deviates from it; there is nothing local to bind to. Recorded as a deviation in ADR-0029 rather than silently adopted |
| N-53 | An amendment to ADR-0006 clause 3's "two token classes, and only two" | ADR-0006 is `Proposed` and owned by the architecture owner; ADR-0029 names the deviation and G0 decides whether clause 3 is amended or ADR-0029 rejected |
| N-54 | The unreachable approval path | A separate finding, above; it is WP-7A.4's Media read path, not this change's scope |
| N-55 | A compilation-level fence for the local source | The only tag in use is `lambda.norpc`, which `make build-arm64` passes and a plain `go build` does not, so the untagged developer build would be the permissive one. An honest configuration fence beats a fail-open one presented as stronger |

### Verification performed

`make verify` passes, including `make test-tenant-isolation`. Each of the seven
guarantees this change adds was proved by breaking it in the source and
confirming the suite fails: the signature check, the expiry check, the
issued-lifetime bound, the closed payload, the trailing-document check, the
exact-spelling comparison in `loadConfig` and the key-length floor. All seven
were caught. `python3 scripts/verify_artifacts.py` passes and the manifest was
regenerated **last**.

## 2026-09-19 — The one route a principal did not make reachable

Inputs: the local run recorded in the previous entry; ADR-0022 decision 4 (the
Media port exists before Media does); ADR-0029 decisions 1-7;
`internal/content/adapters/outbound/memory.go`.

### Findings

Establishing a verified principal made ten of the eleven editorial routes
reachable and left one that still could not be exercised at all. Approval binds
a validated cover asset; `StaticMediaGateway` starts with an empty per-scope
map, its `Validate` method has no caller outside a test, and there is no Media
and Documents context — so `approve` answers `422 cover_asset_required` for
every article, and the lifecycle dead-ends at `UNDER_REVIEW`. This was finding
N-54 in the previous entry, carried forward and now closed for development.

| # | Action | Result |
| --- | --- | --- |
| AC-1 | `DevelopmentMediaGateway` stands in for Media | Answers for an allowlist of `mca_` correlations named at startup, each parsed through the domain's grammar so a malformed one fails startup rather than never matching |
| AC-2 | The port's contract is unchanged | An unusable scope is still `ErrUnscoped`, so the scope argument stays load-bearing and the real WP-7A.4 adapter drops in without any caller changing |
| AC-3 | ADR-0029 amended rather than a second record opened | Decision 8, the per-tenant deviation as an accepted risk, the enforcement tests, and the rejected alternative of calling `Validate` from the composition root |
| AC-4 | One deployed-runtime guard now covers every development-only mechanism | Previously only the principal source checked the Lambda markers; the cover allowlist is fenced by the same check |

### Not done and why

| # | Item | Reason |
| --- | --- | --- |
| N-56 | A per-tenant development cover gateway | It would be inventing the per-tenant fact only Media holds. The stand-in answers the same for every tenant and ADR-0029 records that as its honest difference |
| N-57 | The Media and Documents read path | WP-7A.4 and ADR-0017; unchanged by this |

### Verification performed

`make verify` passes. The three guarantees were proved by breaking each in the
source and confirming the suite fails: the scope check in the gateway, the
allowlist lookup, and the deployed-runtime guard. All three were caught.
`python3 scripts/verify_artifacts.py` passes and the manifest was regenerated
**last**.

## 2026-09-19 — General-purpose news positioning, the tenant persona, and the CPO extraction

Inputs: the owner's decision that the platform is general-purpose news with
tenant-differentiated scope; three competing persona designs, each judged
against the context-design skill's failure modes; a functional analysis and
architecture audit of the whole repository.

### Findings

The news core is already domain-neutral. `internal/content`, `acquisition`,
`dedup`, `newsletter`, `workflowops`, `catalog` and `tenantmanagement` contain
no electric, vehicle or charging term; `Article` is headline, body and locale.
The EV-ness of the platform lives in the product name, the documents, and one
genuinely vertical context.

The deeper finding is that the codebase has no concept of subject matter at
all. `SourceType` is provenance — official, aggregator, community — not
subject; dedup works on fingerprints; Content holds article, variant and
origin. There is no `Topic`, `Tag`, `Category` or `Section` type anywhere in
`internal/content/domain`. The platform is domain-neutral because it never had
to name what a publication is about, so today a tenant's news scope is an
emergent side effect of which `SourcePolicy` rows it enabled. That is the gap
the persona fills, and it is why the pivot is additive rather than a rewrite.

| # | Action | Result |
| --- | --- | --- |
| AC-1 | ADR-0031 records the positioning and the persona | `TenantPersona` is the first-class published name and owns nothing — a read-model projection. `EditorialRemit` (TenantScope) and `RemitTemplate` (PlatformScope) are the owned aggregates and they live in Content and editorial; no new bounded context, so ADR-0002's register stays closed |
| AC-2 | The entitlement collision is closed by prohibition | `sk.AdmissionDecision` gains no `RemitVersion` — the one place two competing tenant-shape concepts would collide, in the kernel, on every context's admission path. The remit carries no allowance and no number that is a limit |
| AC-3 | Templates are copied, never bound | The deliberate inversion of `Subscription`: a subscription binds an exact version because the platform is accountable to a source operator for lawfulness; a template carries no such accountability, and a live binding would hand the platform a lever over a tenant's editorial line |
| AC-4 | ADR-0032 plans the CPO and EPDK extraction | The seam is clean — zero production importers, no `cmd` wiring, no persistence adapter. Phases carry exit evidence, and the decisions that are the owner's are listed as open rather than taken |
| AC-5 | ADR-0022 clause 2 and ADR-0002 amended in the same change | EVT-CNT-003 makes three Content integration facts, so clause 2's "only facts" claim was corrected rather than left false |
| AC-6 | Two stale claims in ADR-0022 corrected while checking it | Its "EVT-CNT-001 cannot be emitted yet" paragraph was overtaken by ADR-0026, which gave `Article` an `Origin`; `integration.go` now renders the fact through `normalizedFact` and its own comment reads "is now emittable". The 2026-09-13 event count was stale for the same reason |
| AC-7 | A verified README contradiction fixed | It said the ADR-0021 exception covered "the shared kernel and repository tools only" while `docs/gates/G0.md` grants eight contexts and a deployable, and the tree matches G0.md. The README now agrees with the governing record without widening the exception |
| AC-8 | A pre-existing splice in README removed | A sentence broken mid-clause with a duplicated fragment after it, reported by the architecture audit; the sentence is rejoined |

### Not done and why

| # | Item | Reason |
| --- | --- | --- |
| N-58 | Any code for `EditorialRemit` or `RemitTemplate` | ADR-0031 is `Proposed`. Code follows an accepted record, not a proposed one |
| N-59 | The module path and repository rename | Explicitly out of scope by the owner's decision: both stay as opaque identifiers |
| N-60 | The 60 findings of the architecture audit | Only the three touching files this change already edits were fixed. The rest are their own work |
| N-61 | `DOMAIN_AND_INTEGRATION_ARCHITECTURE.md` section 4's superseded pipeline states | Reported by the audit and by this change's author; ADR-0027 superseded the model and the section was never updated. Out of scope here |
| N-62a | The ADR-0030 collision | Recorded rather than hidden: this change first allocated ADR-0030 and ADR-0031 from `origin/main` at `35dbcb2`. While it was open, #23 merged and took ADR-0030 for the environment promotion and branch model. This is roadmap risk R-25 — two branches claiming one identifier — and it happened because `git fetch` had been aborting on a malformed local ref, so `origin/main` was stale here. The records were renumbered to ADR-0031 and ADR-0032 before merge; no allocated identifier was reused and main's ADR-0030 is untouched |
| N-62 | An ADR for the CPO intelligence context itself | It remains the only coded context with no decision record of its own. ADR-0032 plans its extraction; it does not retrospectively record its design |

### Verification performed

`make verify` passes. Every authored file was independently fact-checked
against the repository: structural ADR rules, every local link resolved from
its own directory, `repocheck`'s line rules, and every cited identifier
grepped. Eleven false or half-right claims were found and corrected before
commit, including a work-package identifier in the ADR index that named a real
but wrong package — `internal/cpointelligence` implements the cloud-free parts
of WP-3.1 and WP-3.2, not WP-7.4. `python3 scripts/verify_artifacts.py` passes
and the manifest was regenerated **last**.

## 2026-09-19 — Closing N-51: prose the consolidation broke, in two files rather than one

N-51 recorded a garbled paragraph in `README.md` and blamed `28f45cf`. Reading
the history before repairing it showed that attribution is wrong. `28f45cf`
("ci: make diagram provenance checks portable") extended the paragraph cleanly,
in one hunk that reads correctly. The garbling came from `65bdec3`,
"Consolidate every open branch onto one shared kernel" — this session's own
seven-branch consolidation — which merged that text against `6ca8c84`'s
pinned-download wording and kept a fragment of each. So the defect was mine,
recorded against someone else's commit, and the row above is corrected.

Repairing it raised the obvious question: if one paragraph was mangled in that
consolidation, what else was. A line-level duplicate scan over every tracked
Markdown file found nothing but legitimate repeats, because the damage is a
*re-wrapped* duplicate rather than an identical line. A sentence-level scan
found nothing either, because the first copy is truncated mid-clause and so does
not match. A scan for adjacent sentences sharing a 50-character opening found
it — and found a second one.

**`AGENTS.md` was broken the same way, in the same commit.** The artifact-change
steps carried two items numbered `2`, the first of them a sentence that breaks
at "edit reviewed PlantUML source, never a" and resumes with the tail of item 1.
That is the repository's own authoritative rules file, read into every session,
and it had been wrong for eighteen days.

| # | Action | Result |
| --- | --- | --- |
| AH-1 | `README.md`'s CI-workflow paragraph reads as one paragraph again | The duplicated block is removed and the over-long line reflowed. Both gates it describes — the pinned PlantUML download and the portable diagram check — survive, because each side of the botched merge contributed one and neither was lost |
| AH-2 | `AGENTS.md`'s artifact-change steps are one list, numbered 1 to 9 | The debris in the first item `2` duplicated item 1's tail and item 3's opening, both of which are present and correct elsewhere, so nothing is lost by deleting it. The second item `2` is `65bdec3^`'s item 2 intact and becomes item 3 |
| AH-3 | The live cross-reference follows the renumbering | `--write-manifest` moves from step 7 to step 8. The change-governance skill cited "step 7" and now cites step 8. The `step 7` mentions in this log's earlier entries are **not** changed: they record what was true when written, and rewriting them would be falsifying the record rather than correcting it |
| AH-4 | The scan that found it is recorded, not just its result | Line-level and sentence-level duplicate detection both missed this defect class. What catches it is adjacent sentences sharing a leading substring, which survives re-wrapping and truncation. Three runs over every tracked Markdown file; everything else it flagged is table rows and repeated table headers |

### Not done and why

| # | Item | Reason |
| --- | --- | --- |
| — | A guardrail for this defect class | The prefix scan is a throwaway, not a check. Making it a rule means choosing a threshold that does not fire on the repeated table headers in `ROUTE_TO_OPERATION_DISPOSITION.md` and `API_CATALOGUE.md`, which are legitimate — P-04 says that number is written down before it is measured, so it is its own change with its own argument. Recorded as N-52 |
| N-52 | A `repocheck` or `verify_artifacts.py` rule for merge-garbled prose | As above. Worth having: this consolidation garbled two files and neither was noticed for eighteen days by any gate, by review, or by the several passes that read both files for other reasons |
| N-47 | Reconciling the two text implementations | Unchanged |

### Verification performed

`GITHUB_HEAD_REF=claude/sharp-cerf-luemdj make verify` passes, `test-scripts`
reporting 25 tests, and the manifest was regenerated **last**. The repaired text
was reconstructed from `git show 65bdec3^:README.md` and
`git show 65bdec3^:AGENTS.md` against the current files, so both sides of the
merge are accounted for rather than one being guessed at.

Re-running the prefix scan after the repair leaves six matches, each checked
rather than assumed: four are table rows whose long first cell repeats (in
`BILL_OF_MATERIALS.md`, `DOMAIN_AND_INTEGRATION_ARCHITECTURE.md` and twice in
`REQUIREMENTS_TRACEABILITY.md`), and two are legitimate prose repeats — two
provenance entries in `docs/SOURCE_PROVENANCE.md` each closing with the same
standing assurance that the frozen snapshots are unchanged, and two list items
in `API_CATALOGUE_BY_BOUNDED_CONTEXT.md` citing the same source document before
diverging. The provenance one is worth noting for whoever writes N-52: a
line-based `grep` finds it once, because the second copy is wrapped differently,
so a rule built on lines would disagree with a rule built on sentences.

## 2026-09-19 — N-51 in a third file, and the guardrail N-52 deferred

Opening the pull request for the entry above meant reading `CONTRIBUTING.md`
for its checklist. Its change workflow numbers 1, 2, 3, 4, 5, 4, 5, 6, 7, 8.
The same commit, `65bdec3`, inserted a rewritten items 4–5 pair above the pair
it replaced instead of over it, and both survived. So the count is three files,
not two, and the scan recorded above did not find the third one.

That matters more than the third repair does. The two duplicated openings share
a seventy-four character prefix, half again the fifty the scan used, so it is
not that the rule was too strict. They sit at lines 13 and 22 with the rest of
item 4 and all of item 5 between them, and the scan compared *adjacent*
sentences. Adjacency is what let it through, and the previous entry reported its
six matches as if the scan had been exhaustive. It had not been.

**The deferral of N-52 was reasoning about the wrong rule.** It argued that a
guardrail needs a similarity threshold chosen before it is measured (P-04), and
that the threshold is hard to set without firing on the legitimate repeated
table headers. That is true of a prose-similarity rule. It is not true of the
defect these three files actually share, which is not similar prose but a
numbered list that uses one number twice. Numbering is structure, not a
measurement: there is no threshold to write down, no legitimate case to tune
around, and the check is exact.

| # | Action | Result |
| --- | --- | --- |
| AI-1 | `CONTRIBUTING.md`'s change workflow is one list, numbered 1 to 8 | The surviving items 4–5 are `65bdec3`'s rewritten pair, which is strictly more specific than the `47eff50` pair it replaced — it names the proposal directory, the no-SVG rule and `verify_proposed_plantuml.sh`, all of which the older wording lacks. Deleting the older pair loses no instruction |
| AI-2 | `scripts/verify_artifacts.py` refuses a repeated number in an ordered list | `validate_markdown_ordered_lists` counts items per indent within one list. A blank line followed by unindented prose starts a new list, so a document may number as many lists as it likes; fenced blocks are skipped, because a numbered line in a code sample is a sample. A fence at column 0 ends the list around it and one indented into a list item does not, so a checklist that shows a command between two steps stays one list and a repeat after the command is still caught. It names the file and both line numbers |
| AI-3 | The check is tested, and the tests were shown to bite | Twelve cases in `scripts/test_verify_artifacts.py`, two of them the `AGENTS.md` and `CONTRIBUTING.md` garbling reduced to its shape. Seven mutations of the validator — never recording a seen item, not skipping fences, never ending a list, ignoring indent, reading every text file rather than Markdown, and clearing the count on every fence or on none — each kill at least one test. The harness now reports 37 |
| AI-4 | The repository passes the new check as it stands | After AI-1, `verify_artifacts.py` reports nothing but the expected manifest mismatches. No existing document is grandfathered and no exception list was added |

### Not done and why

| # | Item | Reason |
| --- | --- | --- |
| N-52 | A rule for merge-garbled *prose* | **Still open, and narrowed.** AI-2 closes the list-numbering half, which covers the `AGENTS.md` and `CONTRIBUTING.md` instances. It does not cover the `README.md` instance, which is a garbled paragraph with no list in it — there is no structure there to check, only similarity, and the P-04 threshold argument above stands unchanged for that half |
| — | Re-running the prefix scan with a wider window | It would very likely find more, and each hit needs reading rather than counting. That is a survey, not this repair, and it belongs with whatever closes the rest of N-52 |
| N-47 | Reconciling the two text implementations | Unchanged |

### Verification performed

`GITHUB_HEAD_REF=claude/sharp-cerf-luemdj make verify` passes, `test-scripts`
reporting 37 tests, and the manifest was regenerated **last**. The repaired
`CONTRIBUTING.md` text was reconstructed by reading `git blame` over the list
and confirming which commit wrote each of the two pairs, so the pair that was
kept is the one the consolidation intended to keep rather than the one that
happened to come first.

**Correction to AH-1, made before this change merged.** `main` moved three
times while this was open, and `633c9e1` (#26) rewrote the same `README.md`
section for its own reasons, removing the duplicated block independently. AH-1
claimed a repair that landed on `main` by another route; what survives of it
here is the reflow of one paragraph and nothing else. The `AGENTS.md` and
`CONTRIBUTING.md` repairs and the check in AI-2 are unaffected. Recorded rather
than quietly dropped, because the row as written would otherwise read as this
change's result.

## 2026-09-20 — Sync duplicates: not the files that were reported, and a rule for the ones that were missed

This change was opened against a report: roughly forty-eight untracked files
whose names end in a space and a `2` before the extension, left by desktop file
sync, breaking `go build ./...` with a package-clause collision in
`internal/sharedkernel` and inflating `tracecheck` from 131 findings against the
committed tree to 180 against the checkout.

**Neither harm reproduces, and no such file exists.** All three worktrees report
an empty `git status --porcelain --untracked-files=all`; `git ls-files` holds no
path of that shape; `go build ./...` and `go vet ./...` pass. The checkout and
`git archive HEAD` are 441 files each and `tracecheck` reports 138 findings on
both, so the 180-against-131 divergence is not a property of this tree. Nothing
matching the report was deleted, because no such file was there to delete.

**Sync debris was there all the same, in the one form both the report and the
first search missed.** Twenty-three empty directories carried the index instead:
`internal/content/domain 2`, `internal/catalog/adapters 2`,
`docs/api/contracts 2` and twenty more, one beside almost every context package.
Three things hid them at once. Git names no empty directory, so `git status` had
nothing to say. They hold no `.go` file, so the loader never saw a second
package clause and the build stayed green. And a directory name has no
extension, so the `* 2.*` glob that the report and the first search both used
cannot match one.

That is the shape of a duplication that was partly cleaned: the files went, the
shells stayed. It is also the reason the rule below judges directories and not
only files — a decision that looked like over-reach when it was written and was
the only part of it that found anything.

### Findings

| # | Action | Result |
| --- | --- | --- |
| AJ-1 | The reported state was measured before anything was deleted | No file of that shape in any worktree, by index and by filesystem walk, and both reported harms absent. Deleting forty-eight files on the strength of the report would have been deleting unread |
| AJ-2 | The harm was reproduced on a copy instead | A tracked copy of the tree plus untracked duplicates of `money.go` and `kernel_values_test.go` reproduces the reported message exactly: `found packages sharedkernel (clock.go) and sharedkernel_test (kernel_values_test 2.go)`. A duplicate of a `_test.go` file carries the `_test` variant of the package clause, which is why one stray copy stops the whole build and not one package |
| AJ-3 | `repocheck` gains `sync-duplicate`: an untracked path whose name ends in a sync tool's index is refused | The index must be the whole final token of the stem, so `FAPI 2.0 + DPoP.svg` and `go 1.22.md` are left alone; ` 1` is not matched, because sync tools start at 2 and a name ending in ` 1` is more often deliberate. Being tracked is the exemption, so a file the repository genuinely calls `chapter 2.md` passes once it is added. A directory is judged on its whole name, since a directory's last dot is not an extension, and a duplicated one is reported once and not descended into |
| AJ-4 | The rule deliberately does not subtract what `.gitignore` covers | This is where it departs from `compiled-binary` and `non-text-file`, and the difference is the point. Measured on the reproduction: with `* 2.*` ignored, `git status --untracked-files=all` reports zero and `go build ./...` fails with the identical message. Ignoring the pattern deletes the evidence, not the defect |
| AJ-5 | The twenty-three empty directories were removed, and only then | Found by running the new rule against the working copy rather than by the search that preceded it. Removed with `rmdir`, which refuses a directory that holds anything, so emptiness was enforced by the tool rather than asserted by this record. Both checkouts then report `repocheck: clean` |
| AJ-6 | The rule is tested, and the tests were shown to bite | Seven cases in `tools/repocheck/duplicates_test.go`, including the real filenames from AJ-2 and a fixture that proves `git check-ignore` really is hiding the file before asserting the rule still fires. Stubbing `FindSyncDuplicates` to return nothing fails five of them; the two that stay green are the false-positive guards, which is the correct behaviour for a neutered rule |

### Not done and why

| # | Item | Reason |
| --- | --- | --- |
| — | Adding the pattern to `.gitignore` | Refused on the measurement in AJ-4 rather than on taste. The Go loader does not read `.gitignore` and neither does a filesystem-walking gate, so the entry would buy a quiet `git status` over an unchanged build failure — the same breakage with its only signal suppressed. The empty directories in AJ-5 make the point twice over: git was already silent about them without any help from `.gitignore` |
| N-63 | A sync duplicate whose name carries no index | Dropbox writes `money (conflicted copy 2026-09-20).go` and a manual save writes `money copy.go`. Both break the build the same way and neither matches this rule. The shape checked here is the one that was reported and the one macOS and OneDrive produce; widening it to `copy` and `conflicted` is a different rule with its own false positives, and guessing at them before seeing one is how a guardrail gets tuned around |
| N-64 | CI cannot be the enforcement point for this rule | A workflow clones fresh, so the debris is never there and `sync-duplicate` will never fire in CI. It fires only for whoever runs `make verify-fast` on the affected working copy — which is exactly where the build breaks, but it means this is a rule that helps a developer rather than one that defends `main` |
| — | Explaining where the reported files went | Not knowable from here. They were cleaned before this change opened, or the report was taken against a different tree; the empty directories are consistent with the first and prove neither. Recorded as unresolved rather than reasoned into a story |
| — | `tools/tracecheck` and `tools/config/traceability-baseline.json` | Untouched, as instructed. The unfiltered run reports 138 findings on the checkout and the same 138 on `git archive HEAD`, so nothing here bears on that repair. `make verify` runs `tracecheck -exclude bom`, which is clean |

### Verification performed

`make verify` passes end to end: `fmt-check`, `vet`, `test-unit`, `archcheck:
clean`, `repocheck: clean`, `tidy-check`, `cover`, the fuzz and tenant-isolation
suites, `tracecheck-registers`, `build-arm64`, 37 script tests and
`docs-verify`. `repocheck` was also run against the main checkout, where it
found the twenty-three directories and, after AJ-5, reports clean. The
reproduction in AJ-2 and AJ-4 was built outside the repository and deleted
afterwards, so no fixture of the defect was left in the tree. The manifest was
regenerated last.

## 2026-09-20 — A pre-commit hook for the half of `sync-duplicate` that announces nothing

Follow-up to the entry above. `sync-duplicate` landed on `main` in #30 and fires
only where `repocheck` is run, which N-64 recorded as its limit: CI clones fresh,
so the rule never has anything to find there. This adds the missing place to run
it.

**What a pre-commit hook does not buy, said first.** It does not make the loud
case earlier. A duplicated `.go` file stops `go build ./...` the moment anyone
builds, which is long before anyone commits; a hook that fires at commit time is
strictly behind that. Anyone expecting this to prevent the reported breakage
should expect the wrong thing.

What it buys is the other class, and that class is why #30 existed at all. The
twenty-three empty `* 2` directories broke no build, showed in no `git status`
because git names no empty directory, and matched no `* 2.*` search because a
directory name has no extension. Nothing in the ordinary loop would ever have
surfaced them; `make verify-fast` would, but it runs before integration rather
than before each commit. A hook closes the window in which a working copy is
quietly not a clean clone (P-32).

Its identifiers were allocated from `main` when it merged. It was written as
AK-1..AK-6 and N-65, which `main` had since given to other findings (the prose
repeat check and the register-indexing note), so it carries AS-1..AS-6 and N-66.
No accepted identifier was renumbered.

Merging it onto `main` also broke two of its own tests without touching them.
`repocheck` on `main` reads `tools/config/committed-content.json` from the
repository it checks and refuses to run without it, and the hook tests build a
fresh repository that had none, so both hook tests failed on the missing policy
rather than on anything about the hook. The test now copies the real policy into
that repository. Making the hook `exit 0` still fails the refusal test, so the
copy did not turn it into one that passes whatever the hook does.

### Findings

| # | Action | Result |
| --- | --- | --- |
| AS-1 | The hook ships in `tools/githooks/pre-commit`, not a new top-level `.githooks/` | The pre-G0 exception in `docs/gates/G0.md` enumerates its scope, and `tools/` and the Makefile are both named in it while a new top-level directory is named nowhere. Putting it where the grant already reaches avoids widening the exception in prose to accommodate a convenience |
| AS-2 | Installation is opt-in: `make hooks` sets `core.hooksPath`, `make hooks-off` unsets it | The target writes to the developer's git config, which is not something a checkout should do to someone silently. `git commit --no-verify` skips one commit, deliberately — a hook that cannot be bypassed mid-bisect or mid-conflict is a hook that gets uninstalled instead of overridden |
| AS-3 | The refusal carries the remedy, not just the finding | It repeats that the fix is deletion and that `.gitignore` would hide the finding and change nothing else, because that is the wrong turn a reader takes when a tool refuses a file they did not create. Asserted by test, so the guidance cannot quietly drop out of the message |
| AS-4 | The hook's own test runs the shipped file verbatim | A `REPOCHECK` variable overrides the command the script invokes, so the test redirects the gate to a prebuilt binary without editing the script under test. The default stays `go run ./tools/repocheck`. A hook tested in paraphrase is a hook nobody has tested |
| AS-5 | Four tests, each shown to bite | Making the hook `exit 0` fails the refusal test; clearing the executable bit in the index fails the mode test; pointing `make hooks` at a different directory fails the agreement test. The fourth asserts a clean tree still commits, because a guardrail that refuses clean trees is uninstalled the same afternoon |
| AS-6 | The executable bit is asserted against the git index, not the filesystem | A hook committed `100644` is silently never run, which is the worst outcome available here: a guardrail everyone believes is on. `git ls-files -s` is the only place that answers what other clones will get |

### Not done and why

| # | Item | Reason |
| --- | --- | --- |
| N-66 | The hook is unenforceable, and deliberately so | Opt-in installation and `--no-verify` together mean no reviewer may treat "the hook would have caught it" as evidence. It is a convenience on top of `make verify-fast` and CI, which remain the gates. Recorded so a later reader does not promote it |
| — | Making the hook prevent the build break | It cannot; the build breaks first. See the opening paragraph. The rule in #30 is what names the cause when it does break, and this only shortens the silent case |
| — | Widening N-64 | Unchanged. CI still clones fresh and `sync-duplicate` still finds nothing there. This adds a local place to run the gate; it does not make CI able to observe a working copy it never sees |
| — | Installing the hook for anyone but the person who asks | `make hooks` is a target, not a step in `make verify`. Wiring it into an existing target would make a clone mutate git config as a side effect of verification |

### Verification performed

`make verify` passes end to end. The hook was installed with `make hooks` in
this working copy and the commit for this change was written through it, so the
shipped path ran once for real and not only in a temporary repository. The
manifest was regenerated last.

## 2026-09-20 — Closing N-47: one definition of acceptable content, read twice

N-47 has been carried "unchanged" through six entries. It records that
`tools/repocheck` and `scripts/verify_artifacts.py` implement the same byte
test in two languages and can drift apart, and it named the two ways out:
one calls the other, or a third artefact both read. The first is closed —
the artifact-integrity workflow installs no Go toolchain, so the Python gate
cannot shell out to `repocheck`, and `repocheck` must run with no Python
assumption — so the second is the whole of it. This does that.

The pattern was already here and unused for this: `tools/archcheck` and
`tools/repocheck` both read `tools/config/dependency-inventory.json`. The new
`tools/config/committed-content.json` carries the executable magic, the PE
parameters and the exception list, and both gates load it. Neither keeps a
private copy, so neither can disagree with the other about what a compiled
executable is.

Three disagreements were recorded when N-47 was raised. Two closed earlier:
the git-ignore exemption (N-49) and the exception list, which became two empty
lists that happened to agree. The third closes here.

| # | Action | Result |
| --- | --- | --- |
| AJ-1 | `tools/config/committed-content.json` is the definition, and both gates read it | Eight executable formats, the DOS/e_lfanew/PE parameters, and the exception list, each with the rationale a reviewer needs beside it. `tools/repocheck/policy.go` and `load_content_policy` in the Python script are two readers of one file, not two copies of one list |
| AJ-2 | The Python gate names a Windows PE instead of calling it "not text" | The last of the three recorded disagreements. `repocheck` has followed `e_lfanew` since N-48; this did not, so a Go-emitted PE was refused here under the wrong name. Both now read the same offsets from the shared file. A PE was always *refused* here — its DOS header is full of NUL bytes — so this corrects a report, not a hole |
| AJ-3 | An unreadable policy stops both gates rather than narrowing them | Missing, unparseable, wrong `schemaVersion`, no formats, bad hex, a magic under four bytes, an exception without a reason: each is an error in both implementations, never a fallback. The built-in copy a fallback would reach for is the second definition this change removes |
| AJ-4 | The remaining difference is written into the file as deliberate | `verify_artifacts.py` also skips `.claude/worktrees/` and `settings.local.json`, which `repocheck` scans. That is not drift: the two answer different questions — what the manifest may pin, and what the working tree may hold — and a per-machine file is legitimately outside the first and inside the second |
| AJ-5 | The four live documents that named the old constant now name the file | `README.md`, `AGENTS.md`, the change-governance skill and the `ev-technology-architect` agent definition. The `CONTENT_EXCEPTIONS` and `textExceptions` mentions in this log's earlier entries are **not** changed: they record what was true when written |

### Verification performed

`GITHUB_HEAD_REF=claude/sharp-cerf-luemdj make verify` passes at 444 files,
`test-scripts` reporting 41, and the manifest was regenerated **last**. The
count is 444 rather than the 442 this pass first measured because `2dc7ef5`
(#30) landed while this was open and was merged in; `tools/repocheck/main.go`
took both changes cleanly, loading the shared policy before the two rules that
need it and leaving the new sync-duplicate rule beside them.

Written test-first in both languages: the Go tests named `contentPolicy` before
it existed and failed to compile, and the Python PE expectation was flipped to
"compiled executable" and failed before `looks_executable` followed the offset.

Seven mutations, each killed by at least one test. Python: never following the
PE offset; falling back to a built-in list when the policy is unreadable;
consulting the exception list before the executable branch. Go: returning a
default policy instead of an error; a `headerLength` that ignores the PE
parameters; a loader that drops the exception list; an unchecked
`schemaVersion`. The sixth of those **survived the first run** — the shipped
exception list is empty, and the test set `Exceptions` on the struct rather
than loading a file that had one, so nothing proved the loader read the list at
all. `policyFromFile` now builds a policy through the real loader, and the
mutation dies.

### Not done and why

| # | Item | Reason |
| --- | --- | --- |
| — | Consolidating `pr-verify.yml` and `artifact-integrity.yml` | Still not taken, and now with less reason to be. It was offered before as the way to let the artifact gate delegate to `repocheck` instead of duplicating its byte test — that was the one real argument for it, and a shared definition answers it without giving the artifact job a Go toolchain it does not otherwise need |
| — | The machine-local paths | See AJ-4. Unifying them would mean either the manifest pinning per-machine files or `repocheck` ignoring a directory a binary could sit in; both are worse than the asymmetry |
| N-52 | A rule for merge-garbled prose | Unchanged: the list half closed with the ordered-list check, and the prose half still needs a similarity threshold written down before it is measured (P-04) |

## 2026-09-20 — N-52, part one: the rule and its threshold, written before the measurement

This entry is committed **before** the check exists and before it has been run
over the repository. P-04 says a threshold is written down before the
measurement that uses it, and the reason N-52 was deferred three times is that
its rule needs a number. Fixing the number afterwards, once the repository's
results are visible, would void the evidence. So the number is here, with its
argument, and the next entry reports what it found.

### What the defect actually looks like

From `git show 65bdec3:README.md`, the only instance of this class that is not
a list (the two list instances closed with the ordered-list check):

- One paragraph, no blank line through it, in which a span reappears verbatim.
- The repeated span is **about 235 characters**: it begins mid-sentence
  ("decodes each SVG's embedded PlantUML source…"), closes that sentence, and
  runs into the opening of the next ("Pull requests cannot change rendered SVGs
  until the architecture owner") without closing it.
- Both copies are re-wrapped differently, which is why a line-level scan found
  nothing.

Two consequences for the rule, both of which rule out the obvious designs:

1. **A sentence-count threshold does not work.** The repeated span contains one
   sentence *ending* and one sentence *opening* and no whole sentence between
   them. "Two consecutive sentences repeated" would miss the only defect it is
   being written for.
2. **A line-level or sentence-level comparison does not work.** Both were tried
   in the N-51 pass and both found nothing, for the wrapping and truncation
   above.

### The rule

Within one Markdown document, for each **body paragraph** taken separately:
normalise whitespace, then refuse if any substring of **200 characters or more**
occurs twice inside that paragraph.

A body paragraph excludes headings, table rows, fenced code, list items and
blockquotes. That exclusion is structural rather than a tuning knob, and it is
what removes the false positives the N-51 pass already catalogued by hand: four
table rows whose long first cell repeats, and two list items citing the same
source document. Numbered lists are already checked structurally by
`validate_markdown_ordered_lists`, so excluding list items here loses no
coverage of the instances that are known.

### Why 200

The number has to sit above the longest span a writer would deliberately repeat
and below the span this defect produces.

- **Below the defect:** the observed repeat is about 235 characters, so 200
  catches it with margin, and would still catch a merge that kept slightly less.
- **Above deliberate repetition:** the unit a writer repeats on purpose is a
  sentence. The one prose refrain the N-51 pass identified as legitimate — two
  entries in `docs/SOURCE_PROVENANCE.md` closing with the same standing
  assurance — is a single sentence. Prose sentences in this package run to
  roughly 100–180 characters, so 200 is above a long one and below two.

200 is therefore a bound between two measured shapes, not a value chosen to make
a particular run pass.

### What happens if the repository fails this

The threshold does **not** move. `AGENTS.md` says a check is not weakened to
make an invalid artifact pass, and a number revised upward because the run was
red is exactly the thing this entry exists to prevent. Each hit gets read: it is
either a real garbling, which is repaired, or genuinely intentional, which gets
a reviewed exception naming the path and the reason. The next entry reports
which, and how many of each.

### What this rule does not claim

It compares a paragraph against itself, so a span duplicated across two
paragraphs is outside it. The observed defect is within one paragraph — the
merge left no blank line — and a cross-paragraph rule would need a different
false-positive argument than the one above. Said here rather than discovered
later.

## 2026-09-20 — N-52, part two: what the rule found, and an identifier collision

The entry above fixed the rule and the number before any of this ran. This one
reports the measurement. The threshold did not move, and no exception was added.

| # | Action | Result |
| --- | --- | --- |
| AK-1 | `validate_markdown_prose_repeats` refuses a body paragraph that repeats 200 normalised characters of itself | Headings, table rows, fenced code, list items and blockquotes are not prose. A paragraph containing any such line is dropped whole rather than partially, because a table whose rows are separated by a blank line is still a table |
| AK-2 | It catches the defect it was written for | Run against `git show 65bdec3:README.md`, it reports line 97. Run against `65bdec3:AGENTS.md` and `65bdec3:CONTRIBUTING.md` it reports nothing, which is correct: those are list garblings, already closed structurally by the ordered-list check, and list items are not prose here |
| AK-3 | The repository passes at 200 | Zero findings across all Markdown at `e95baf9`, with nothing grandfathered and no exception list. The four repeated table rows and the two list-item citations the N-51 pass catalogued by hand cannot fire, because the exclusions remove them structurally rather than by tuning |
| AK-4 | The fixture is the real paragraph, not a reduction of it | `RepeatedProseSpans.GARBLED` is `65bdec3:README.md` lines 97–111 verbatim. `REPAIRED` is the same paragraph as `main` carries it now and must pass, so the check is shown to refuse the defect without refusing the fix |
| AK-5 | Windows are kept by text rather than by hash | Hashing is cheaper, but two colliding windows would let the first hide a genuine repeat of the second, and `hash` is seeded per process, so which finding a run reported would depend on the run. A gate whose findings vary on identical input is not one a reviewer can act on |
| AK-6 | Seven mutations, each killed | Not normalising whitespace; raising the threshold to 240; lowering it to 120; treating tables and lists as prose; not skipping fences; never splitting on a blank line; reading every text file rather than Markdown. **Both threshold directions fail**, so 200 is pinned from above and below rather than merely asserted |

### An identifier collision, found while reading the register

Answering "fix N-52" meant finding N-52, and there are two:

- **N-52**, "Sender-constrained binding for the local credential", raised by the
  entry for #22.
- **N-52**, "A `repocheck` or `verify_artifacts.py` rule for merge-garbled
  prose", raised by the N-50 pass.

N-51 is the same story: "ADR-0006's Lambda authorizer adapter" against
"`README.md`'s CI-workflow paragraph is garbled". Two parallel lines of work
each allocated from their own base, and both bases said the next free number was
51. It is the hazard `ev-multi-agent-ownership` names as a serialization point,
and `AGENTS.md` already says identifiers are allocated from `main` after
rebasing — the rule was right and the practice did not follow it.

A scan for rows whose identifier is shared by two different subjects finds the
same pattern at **N-15 through N-21**, from an earlier pair of passes. So this
is not a one-off, and the register currently cannot be indexed by identifier.

Nothing is renumbered here. `AGENTS.md` says an allocated identifier is never
reused or renumbered, and rewriting merged records to resolve a collision is a
change with its own argument, its own blast radius across 2,000 lines of
accepted record, and no reason to ride along with a guardrail. Raised as
**N-65**, allocated from `main` at `e95baf9`, where 64 was the highest in use.

### Not done and why

| # | Item | Reason |
| --- | --- | --- |
| N-65 | Two findings share N-51, two share N-52, and seven share N-15..N-21 | The register cannot be indexed by identifier until this is resolved, and resolving it means either renumbering accepted records — which `AGENTS.md` forbids — or a scheme that disambiguates without renumbering, such as qualifying an identifier by the entry that raised it. That is a decision about the record's own format, so it belongs to the architecture owner and not to this pass |
| — | A cross-paragraph version of this rule | Declared out of scope in the threshold entry before measuring, not discovered afterwards. The observed defect is within one paragraph because the merge left no blank line in it; a cross-paragraph rule needs its own false-positive argument, since a document may legitimately restate a passage in a later section |
| — | A `repocheck` implementation of the same rule | The artifact gate walks every Markdown file already and needs no Go toolchain, which is where this belongs. Duplicating it in Go would recreate exactly the two-implementation problem N-47 has just finished removing |

### Verification performed

`GITHUB_HEAD_REF=claude/sharp-cerf-luemdj make verify` passes at 444 files,
`test-scripts` reporting 53, and the manifest was regenerated **last**.

The threshold entry is commit `90a5c78`, which contains the rule, the number and
its argument and no check and no scan. The implementation and this entry come
after it, so the ordering P-04 requires is in the history rather than claimed
here.

## 2026-09-21 — Every pipeline component gets a transport, a surface and a console stage

The owner asked for the project to be finished across backend, data and
frontend, with a UI and a UX for each pipeline component. Under the pre-G0
boundary that request has one honest reading, and this entry records the
reading it was built under: the code tier is open by the ADR-0021 exception,
the cloud tier is not, and nothing built here is deployed or authoritative.
"Backend" is an inbound HTTP adapter per bounded context against the BOM row
already allocated for it. "Data" is Tenant Management's in-memory store, the
one store the platform still lacked, behind the ports the admission use case
declares; the DynamoDB tier stays locked. "Frontend" is a surface document
derived from each context's code and a local operator console that serves
stdlib HTML over the real routes, which ADR-0033 records as a developer
harness and not as the dashboard of the development plan's section 8.3. The
decisions are in ADR-0033 (Proposed); this entry is the evidence for them.

| # | Action | Result |
| --- | --- | --- |
| AL-1 | The transport's admission ports move to `internal/platform/httpauth` | `PrincipalSource`, `AdmissionSource`, the request-context key and `TenantContextFor` live once. Content keeps its names as aliases; its wire output is byte-identical. `TestTenantIsolationEveryAdmissionNegativeCollapsesToOneRefusal` ranges over every paired negative and requires the same 403 |
| AL-2 | An inbound adapter per context: acquisition, dedup, newsletter, workflowops, catalog, cpointelligence and tenantmanagement | Each has `Routes()`, a closed refusal set in `problem.go`, wire types in `response.go`, strict bounded decoding and paired `TestTenantIsolation*` fixtures through the routes. Routes that no BOM row serves are marked harness-only in the adapter's package comment and in the surface document |
| AL-3 | Tenant Management's adapters, the slice every other one depends on | `POST /v1/session/tenant-selections` (FN-API-10, session.tenant.select) and the FN-API-11 decision route answering `contracts/tenant-admission.v1.json` field for field. Both run the decision through the kernel at the transport's clock and re-assert the requested tenant before relaying it, so nothing the kernel would refuse leaves the context as a yes. Twelve codes, seven of them reserved for routes no use case serves yet, with a test that says which. `InProcessAdmission` is the use case as an `httpauth.AdmissionSource`; `MemoryStore` files every record under a `TENANT#` partition and refuses the platform and an unset scope as a defect, never as not-found |
| AL-4 | The console admits through the real use case | `newAdmissions` seeds the store from the process configuration: an active account, a placement in the console's cell, an entitlement profile, an authority binding per bounded context and one membership per subject, read-only for a subject named reader. Each stage receives the in-process source for its own bounded context. The Session stage is the tenant switcher: its page posts the operator's choice to the real selection route and shows what came back, the grants and versions on a 200 or the one flat refusal. Picking an operator lands there |
| AL-5 | Eight console stages in pipeline order: Session, Acquire, Deduplicate, Review, Assemble, Runs, Catalog, CPO stations | Every page acts only by issuing a request to a mounted `/v1` route with the operator's credential; no page reads a service, a repository or the domain for state. Verbs are derived from each domain's transition table at request time, and where an aggregate has only a guard, from that guard, with the derivation tested against the table in every stage. Refusal copy is keyed on the code and kept per stage, because a generic code such as `refused` means one thing at the Deduplicate route and another at the Catalog route. No script, and the page CSP allows none |
| AL-6 | One shared test harness over the seeded store | No stage test stands in for admission. Every stage proves the no-tenant redirect, the reader refused on a mutation with the code the route returned, Tenant A's records invisible to Tenant B through the pages, and a stale page receiving `version_conflict` and then `illegal_transition` where the adapter has those codes. The CPO stage, which has no mutation, proves the refusal with a tenant nobody seeded instead and says so |
| AL-7 | Surface documents under `docs/aws-serverless/operator-surfaces/` | One per context and an index, derived from the code on this branch: purpose, authoritative sources, actors, the transition table reproduced from the domain file it cites, routes with use case, grant, status and BOM row, the refusal set with the errors each code maps from, one screen per aggregate list and detail with verbs by state, what is harness-only and why, and what the document does not decide |
| AL-8 | `make run-console` and the ADR index row | The one way the console is started; it names the seeded tenant and no cloud service. ADR-0033 is indexed and its enforcement section now names the seeded-store tests |

### Deviations from the designs, recorded rather than resolved

The stage builders worked from surface designs drafted before the adapters
existed. Where a design and the code disagreed, the code won, and the
disagreement is written at the top of the stage file. The ones that matter:

- Acquisition's subscribe screen is not built: no route lists platform
  definitions and the repository port is load-only. The subscriptions route
  is mounted; no page posts to it, and the list page says so.
- Acquisition and Catalog have no single-record read, so a detail page pages
  the listing until it finds the id, bounded, and an id on no page renders the
  adapter's not-found code with the console's own honest words.
- Dedup's candidate pool starts empty in the console, so a pass compares
  nothing; offering candidates is the projector's job over Content's facts,
  and a page may not touch the store. The run page states this plainly.
- Workflow operations offers `begin_stage` from ACCEPTED only, as the drive
  loop in `test/pipeline` does, although the route would also accept it from
  STALLED and AWAITING_REVIEW; retry and resume cover those two, and the
  table test proves every legal pair is reachable through some offered verb.
- Newsletter's page refuses a POST whose `expectedVersion` is missing or
  zero, because in that application zero means "whatever is there now" and a
  page must never act on a version it did not read. Whether the adapter
  should refuse zero is the context owner's contract question.
- CPO intelligence has no in-memory reader in its outbound package, only the
  EPDK client, so the stage holds a seeded station reader and watch reader of
  its own, both failing closed on a foreign scope. The platform family is
  reached through a system context the stage builds in process; no human
  principal can reach it, and the page says so.
- No stage overrides the shared copy for `not_admitted`, `unauthenticated`,
  `invalid_request`, `invalid_request_body`, `version_conflict` or
  `illegal_transition`, although several designs asked for per-screen
  wording. The flat refusal is the point (P-07), and the copy stays flat.

### Not done and why

| # | Item | Reason |
| --- | --- | --- |
| — | The section 8.3 Vite and TypeScript SPA | It is a separate repository by the domain and integration architecture's section 12, and ADR-0033 leaves open whether the console's page structure seeds its information architecture. Building it here would put a second front end in a repository whose gate has not opened |
| — | Tenant Management's nine owed operations (lifecycle, membership, placement, offboarding) | Each lacks a use case and a save port; the codes are reserved in the adapter's register so that a later route cannot re-use one with another meaning. The surface document lists them |
| — | Moving `LocalTokenVerifier` from Content to `httpauth` | ADR-0033 decision 5 leaves it open on purpose; the console reaches it through Content's package, which is a harness import and not a shipped one |
| — | A DynamoDB store behind Tenant Management's ports | Cloud tier; closed until `docs/gates/G0.md` reads Approved. The partition key the memory store files under is the one that store would use |
| — | The Content and editorial adapter's rework | It was already the shape the others copy; only its ports moved |

### Verification performed

`GITHUB_HEAD_REF=claude/sharp-cerf-luemdj make verify` passes; the manifest
was regenerated **last**. `test-tenant-isolation` reports 465 runs across the
module. Tenant Management's two adapter packages carry 34 tests and the
console 49, all over the seeded store. The console binary was started on a
loopback port, an operator picked, and every stage page answered 200 with no
error logged; the build remains outside `make build-arm64`.

## 2026-09-21 — The platform source catalogue and the subscribe page, held to DIA-041

The owner asked where the scrapers and the hosts to be fetched are, and then
for the catalogue and the subscribe page to be built so that the
implementation fits `docs/architecture/C4_AND_SEQUENCE_VIEWS.md`. The
answer to the first question is recorded in the operator-surface document:
the connectors and the hosts live in the current Node.js platform, which
stays the authority; this repository holds the policy model and now a
catalogue. This entry records the second.

| # | Action | Result |
| --- | --- | --- |
| AM-1 | `PlatformSourceRepository` gains `List` | The platform scope is named explicitly on the port, as `Load` already required. The memory store lists under the platform partition in key order with the inventory's opaque cursor; a tenant scope is refused at the key and reads nothing |
| AM-2 | Two use cases, one per plane of DIA-041 | `ListPlatformSources` is the tenant-side read on `source-api`: tenant admission, the read grant, and a read of the platform scope, the same read `Subscribe` performs for one definition. `ListPlatformSourcesForPlatform` is `platform.sources.list` on `platform-source-api`: it refuses anything but a system context in the platform scope before any port is read |
| AM-3 | The routes | `GET /v1/tenants/{tenantId}/sources/definitions` on the tenant handler, Proposed name `sources.definitions.list` because the API catalogue names no discovery operation (F-1 reports the gap). `GET /v1/platform/sources` on a second handler in the same package, `PlatformHandler`, which answers only where a composition root wires a `PlatformContextSource`; every deployable's default is none, so it refuses everything until the platform operator's client and grant exist |
| AM-4 | The wire shape carries the endpoint | A definition is the platform's published offer and a subscriber is entitled to know which host it would be reading. The user agent and the robots decision stay the platform's, and a test proves they never appear |
| AM-5 | The console seeds an enablement record | `test/localconsole/testdata/platform-sources.json` follows the source enablement pattern: version, default off, enabled keys, aliases that resolve to a canonical key and are never a second key. The hosts are the ones the repository's own documents already name: the EPDK station register the current platform's facade reads, and the ZES tariff page from the pattern's example; a third is a fixture host so a feed subscription can be walked end to end. A loader refuses a record that enables by default |
| AM-6 | The subscribe page | The Acquire inventory shows the catalogue with one Subscribe form per row; the definition id is a hidden field the route listed, never typed. The subscription's detail offers Enable and Disable, never Revise compliance. A subscription to a disabled definition can be enabled and its run is refused with `policy_disabled`; the panel says so before the operator learns it from the route |
| AM-7 | The platform family in the console | `GET /acquire/platform` shows the catalogue as `platform-source-api` serves it, under a system context built in process for the scheduler, with the enablement record beside it, labelled harness-only in the same way as the CPO stage's platform family |
| AM-8 | The C4 view and the implementation held together | A paragraph under DIA-041 states how the platform-reference plane is exercised in code: `source-api` reads the platform reference table for a subscription and the catalogue and never writes it; `platform-source-api` lists it and will be its only writer; the `platformOperator` client and grant drawn in the view do not exist in code |

### Fixtures

Through the adapter: an admitted tenant lists the catalogue with the endpoint
and without the platform's promises; the catalogue is byte-identical for
Tenant A and Tenant B while A's subscription is invisible to B; A's member
under B's path is refused; a membership without the read grant is refused
like a foreign tenant; the platform family refuses with no source wired, a
refusing source, a tenant context and a zero context, answers under a system
context, and verifies the operator's credential before asking the seam.
Through the console: the seeded record's enablement and alias resolution;
the full subscribe story including the stale-promise refusal and the
disabled-definition run refusal; the reader seeing the catalogue and refused
on subscribe; two tenants reading one catalogue and each subscribing to its
own policy.

### Not done and why

| # | Item | Reason |
| --- | --- | --- |
| — | `platform.sources.change` (CMD-ACQ-003) | No use case, no save port for a definition, no platform-operator admission; a definition is still filed by platform administration outside any route, which in the harness is the composition root |
| — | A single-definition read on the platform family | Not needed by any screen yet; the catalogue page is the read |
| — | The real hosts of the current platform's `sources` collection | Not in this repository; their migration into `PlatformSourceDefinition` and `SourcePolicy` records is a WP-8 cohort with reconciliation and rollback, not a seed |
| — | An operation identifier for the tenant-side catalogue read | Allocated in the API catalogue by its owner; the surface document carries the Proposed name |

### Verification performed

`GITHUB_HEAD_REF=claude/sharp-cerf-luemdj make verify` passes and the
manifest was regenerated **last**.

## 2026-09-21 — The tenant administration page, and five reserved codes get producers

The owner asked for the tenant administration page. Until this change Tenant
Management could only answer questions about tenants; it could not change
one. The account lifecycle, the membership that admits anyone, the placement
and the entitlement profile were all read-only ports behind one use case
whose whole job was admission. This entry records the second use case, the
platform family that serves it, and the page.

The scope is the account lifecycle and memberships. Provisioning, entitlement
revision, placement change, exports and offboarding decisions are not in it,
and the reason is the same for each: they need a security receipt that the
recovery journal issues and the broker consumes, or a step-up authentication,
and this slice has neither lane. Building them would have meant a page whose
buttons the aggregates refuse.

| # | Action | Result |
| --- | --- | --- |
| AN-1 | A second use case, not a wider first one | `AdministrationService` (`application/administration.go`) is separate from `AdmissionService` because the two serve different principals and therefore owe different refusals. Admission collapses every failure onto one 403 so a caller cannot learn which tenants exist; administration answers a platform principal who can already list them, so an absent record is a 404 that saves them a typo and reveals nothing. One service doing both would have had to pick one vocabulary |
| AN-2 | Two ports, both compare-and-set | `AccountAdministration` and `MembershipAdministration` add a listing and a write to the ports admission already declares. The account's `tenantEpoch` guards a lifecycle change and the membership's `version` guards a membership change, because those are the values an already-issued context is fenced against: a write that did not name the version it read would un-fence contexts an operator never saw. The comparison happens twice — in the use case before the aggregate is asked to transition, and in the port under its own lock — so a stale caller is told the record moved rather than being told the transition was illegal, which would be true and would send them to re-read the wrong thing |
| AN-3 | The read-only ports stay read-only | Placement and entitlements are the ports admission declares, reused and not widened. This use case shows both and changes neither, so a save port for either would be authority it must not have |
| AN-4 | A lifecycle step table, checked against the aggregate | Three of `TenantAccount`'s fifteen transitions are an operator's; the rest are the broker's, four of them receipt-gated. `lifecycleStepTable` names those three with the state each is legal from and the state it reaches, and `StepsFrom` filters it. `TestTheStepTableMatchesTheAggregate` walks every state and every row: a step the table offers must be one the aggregate performs to the state the table names, and a step it withholds must be one the aggregate refuses. The table cannot drift from `account.go` without that test failing |
| AN-5 | The guard §7.2 recorded as owed is closed | `TenantMembership` permits `ChangeGrants` and a second `Revoke` on a revoked membership and advances the version each time. The operator-surface document recorded that a use case owes a guard, because an operator told their change succeeded on a membership that admits nobody has been told something untrue. Both are now refused as `illegal_transition`, and a test proves the version does not move |
| AN-6 | Five reserved refusal codes get producers | `illegal_transition`, `version_conflict`, `tenant_not_found` and `membership_not_found` were allocated in this context's register with no producer, precisely so a later route could not re-use them with another meaning. This is that route, and each carries the meaning it was reserved with. `membership_exists` is newly allocated: a second grant for one subject would restart the version at 1 and un-fence every context issued against the first, which is not a version conflict and not a malformed request. `run_not_found` is the last code with no producer |
| AN-7 | The platform family, gated on a seam that is nil everywhere | `AdministrationHandler` follows the precedent `platform-source-api` and the CPO platform view already set: it answers only where a composition root hands it an `AdministrationContextSource`, and every deployable's default is none, so mounting it by accident yields a family that refuses everything. The handler verifies the principal, asks the seam, and then checks that what came back is a system context in the platform scope — three steps, none trusting the one before it, and the use case checks again |
| AN-8 | Two divergences from the catalogue, recorded rather than hidden | A membership change answers 200 whether it adds or reduces: ADR-0013 decision 2's 202-for-a-reduction is about a receipt this slice has no lane for, and a 202 would promise a fence that is never applied. A lifecycle change answers 202 with no command status URL: the 202 is honest, because the transition genuinely does not complete without the broker's receipt, but `commands.get` has no producer here |
| AN-9 | The page derives its verbs and shares the store | `test/localconsole/stage_admin.go` renders exactly `steps[]`, which is the use case's table filtered by the current state, and each form carries the epoch the page was drawn with. It is built over the same `MemoryStore` the console admits through, so a suspension made on the page is a 403 at every other stage on the next request — which is the point of the page, and what a second store would have turned into a simulation |
| AN-10 | The page says whose identity it is borrowing | No platform principal exists: `httpauth` derives tenant contexts only and the kernel's one platform-scoped constructor takes an allowlisted `SystemService`. The stage mints a context for `sk.ServiceReconciler` and carries a labelled panel saying so. Inventing a `SystemService` for tenant administration would have been a shared-kernel change made in passing |

### Fixtures

Through the use case: every read and every command refuses the zero context,
a tenant context and a system context under a tenant scope; the step table
against the aggregate; a suspension request reaching the waiting state and
not `suspended`; a stale epoch and a stale version; a revoked membership
refusing both commands without moving the version; an absent placement and
profile reported as absent rather than failing the read; a port failure
passed through and never reported as an absent record. Tenant A, Tenant B and
the platform scope: each tenant lists only its own membership, A's subject is
not a member of B, suspending A leaves B admitting, and an account filed
under another tenant's scope is refused as a scope mismatch.

Through the routes: the whole family refusing with no seam wired; an
unverified principal refused before the seam is asked; a seam that yields a
tenant context refused; the 202 carrying the state the aggregate reached;
each refusal code at its status; an unknown field and a second document; a
refusal body carrying no tenant and no subject.

Through the store: the accounts listing refusing a tenant scope and an unset
scope; paging without repeating or skipping; the epoch and version
comparisons including a replayed write; a foreign record refused; and the
administration and admission ports proven to read the same records.

Through the console: the operator with no credential redirected; an active
tenant offering one verb and a waiting tenant none; the suspension refused at
the Review and Session stages afterwards; a stale epoch rendered as
`version_conflict` with the code on the page; a form with no epoch refused
before the route is called; the membership story from grant to revocation
including the second-grant and second-revoke refusals; a membership granted
in Tenant A invisible in Tenant B.

### Not done and why

| # | Item | Reason |
| --- | --- | --- |
| — | `tenants.provision` | `RequestProvisioning` is gated on a `TENANT_BOOTSTRAP` receipt and nothing issues one |
| — | `tenants.entitlements.change`, `tenants.placement.change` | `Revise` has no use case; `BeginPlacementChange` is gated on a placement start fence receipt. Both are shown read-only, with the panel saying why there is no verb |
| — | `tenants.exports.create`, `tenants.offboarding-decisions.create` | Both need SP-PD step-up authentication, which this harness cannot perform, and the offboarding run has no repository port |
| — | An outbox for the four commands | Tenant Management declares no domain event type, so there is no fact to publish. P-15 stays owed, and this change does not pretend otherwise |
| — | A declared grant | `platform:tenants:*` and `tenant:memberships:admin` are documented and undeclared. Declaring them is WP-0.3's with a named owner; until then the family enforces one granularity and cannot tell a reader from an administrator |
| — | A BOM row for the family | No deployable carries it. The catalogue puts the reads on FN-API-01 `query-api` (NEW) and leaves the commands unhomed; allocating a platform tenant-administration deployable is the technology architect's |
| — | The index the accounts listing reads | A platform-scope read across tenant-leading partitions is an index read in DynamoDB, not a scan. No DATA row allocates one; the memory store walks its keys and says so |

### Verification performed

`GITHUB_HEAD_REF=claude/sharp-cerf-luemdj make verify` passes and the
manifest was regenerated **last**.

## 2026-09-21 — The news agent's functional requirements, and the connector that reads a source

The owner supplied the current Node.js platform's installation guide together
with its architecture record — the DDD/hexagonal consolidation plan, the
EDA/DDD roadmap and backlog, and the 48-collection domain data ownership
catalogue — and asked for the functional requirements to be refactored and an
EV news agent created from them.

Two things came out of that. The first is a requirements register this package
did not have: it holds architecture, NFRs and principles, and held no statement
of what the product is supposed to *do*. The second is the first connector that
reads a source, which is what turns Acquisition from a context that models
reading into one that reads.

The order matters. `AGENTS.md` forbids a direct model-provider integration
"without an approved ADR **and product requirement**". The product requirement
did not exist, so no amount of code could have been legitimate. Writing it is
what makes the ADR writable.

| # | Action | Result |
| --- | --- | --- |
| AO-1 | A functional requirements document derived from the Node install guide | `NEWS_AGENT_FUNCTIONAL_REQUIREMENTS.md` refactors the operator guide into 21 requirements, each with the context that would own it and this package's honest status. It is explicit that the Node platform's version of every one of them already works, and that the Node architecture record says from its own side that this package supersedes nothing without a cutover ADR |
| AO-2 | The `NEWS` family allocated in the register | Section 9 of `REQUIREMENTS_TRACEABILITY.md` holds NEWS-001..021. `tracecheck` resolves the family and counts 197 requirement identifiers where it counted 176 |
| AO-3 | Three absences named rather than glossed | The Node catalogue's publishing, model gateway and event delivery contexts have **no owner in this package at all**. That is the factual answer to where the core functionality is, and it is in the document rather than in a conversation |
| AO-4 | Two connector ports | `SourceFetcher` reads; `RawItemStore` keeps what was read. They are separate because a receipt and a body have different lifetimes and different trust: a receipt is immutable evidence, a body is untrusted input that is stored, hashed and never interpreted (P-13, NEWS-005) |
| AO-5 | An RSS and Atom connector over the existing HTTPS client | `FeedFetcher` adds no network behaviour of its own: `internal/platform/httpclient` already gives HTTPS only, one exact host and path, no redirects, public unicast addresses, a bounded body and deadline, and an accepted media type. That is what makes it safe to point at a tenant-supplied URL. **Zero new dependencies**: `encoding/xml` parses the feed and `go.mod` stays empty |
| AO-6 | An item's identity is the source's, never this platform's | A guid or an entry id, falling back to the link. An item offering none is dropped and counted rather than given a synthetic id, which would make it new on every read and defeat the run's own duplicate guard |
| AO-7 | The transport's vocabulary stops at the port | `archcheck` caught the first draft importing `httpclient` into the application layer, which was correct: a use case that switched on a status code would make the next connector pretend to be a web client. The adapter now translates into `FetchReason` — unreachable, refused by the source, rate limited, unreadable, too large, timed out, refused locally — and the use case knows only whether a source could be read, whose refusal it was, and whether retrying is worth it |
| AO-8 | Validation that creates nothing | `ValidateSource` is the operator guide's step 2 (NEWS-002): it runs the connector against the real endpoint, returns the items' titles, links and dates, and stores nothing. It returns no bodies — handing an operator's screen the untrusted bytes would make the preview the first thing to render them |
| AO-9 | Collection that always ends its run | `Collect` starts a run through the ordinary use case, so a disabled policy and a moved subscription refuse exactly as they do for a hand-started run. A connector failure fails the run with the connector's reason, never the upstream's words. The body is stored before the receipt, because a body with no receipt is an orphan a sweep can find and a receipt with no body is evidence pointing at nothing |
| AO-10 | The seam is nil by default | Both use cases refuse with `misconfigured` unless a composition root passed `WithConnector`. A deployable that does not read sources is built without one rather than with one it never calls — the same shape the two platform families already use |

### Fixtures

The connector is exercised against a real TLS server over the real client, not
a stubbed transport: RSS and Atom read; the batch limit honoured and what it
dropped reported; an item with no identifier of its own dropped; an undated
item collected once with one warning; a document that is not a feed refused as
unreadable; four upstream statuses translated into Acquisition's words with
their retryability, and the check that no transport wording travels on the
reason; every pre-send refusal classified as local; the promised user agent
proven to be what the source actually sees.

The store: a round trip; durability across a reopen; a tampered body refused on
read; a caller's wrong hash refused on write; Tenant A, Tenant B and both
unscoped alternatives.

The use cases: validation that creates nothing and warns on an empty source;
collection that stores every body and completes; a failed run carrying the
connector's reason and not the transport's; a body that cannot be stored
stopping the collection; both use cases refusing with no connector wired;
both requiring the administration grant rather than the read grant; and Tenant
A collecting from its own policy while Tenant B and a platform context cannot.

Coverage for `internal/acquisition/application` moved from 65% to 86.4%.

### Not done and why

| # | Item | Reason |
| --- | --- | --- |
| — | The console cannot yet validate or collect | The two use cases exist and are tested; no route and no page calls them. That is the next change, and it is small |
| — | A scrape connector (NEWS-003) | The domain's robots rules are complete and nothing fetches robots.txt. A scrape source cannot satisfy them today, which is the correct failure |
| — | Rate limiting between reads (NEWS-004) | The policy records the pace; nothing schedules against it because no scheduler exists |
| — | Normalization, the model, publishing (NEWS-006..009, NEWS-013) | Two are blocked by the pre-G0 credential boundary and two by the model-integration rule; the requirements document names the blocker and what would lift it for each |
| — | An outbox | Unchanged: no context here declares an integration event lane. P-15 stays owed |

### Verification performed

`GITHUB_HEAD_REF=claude/sharp-cerf-luemdj make verify` passes and the manifest
was regenerated **last**.

## 2026-09-21 — The connector reaches the console, and a 500 that was a lie

The connector's use cases existed and no page called them. This wires them,
and running the result found a defect the tests had not.

| # | Action | Result |
| --- | --- | --- |
| AP-1 | Two routes on Acquisition's inbound adapter | `POST .../sources/validations` answers 200 because it creates nothing, and `POST .../acquisition-runs/collections` runs one collection. Neither has a BOM row; both are Proposed and both refuse unless a composition root wired a connector |
| AP-2 | A validation screen that reads before anything is registered | The current platform's guide makes this step 2 of a first run, and the order is the point. The page renders the outcome on itself rather than on the refusal page: an operator came to find out whether a source can be read, so that answer is the content and not an interruption of it |
| AP-3 | The preview shows sizes, never bodies | An item's title, link, date and body size. Rendering the bytes would make the preview the first thing in this platform to interpret input it does not trust (P-13), and a test asserts the body text is absent from the page |
| AP-4 | Reading a source needs the administration grant | Not the read grant. A validation stores nothing and still makes this platform issue a request to a host an operator chose, which is an effect outside the platform. `op-reader` is refused, and a test proves the connector is never reached |
| AP-5 | **A 500 that was a lie, found by running it** | Pointed at a real EV news feed, the page answered `500 internal_error` — "The route could not complete the request. Nothing was decided." Every word of that was wrong: the request was understood, the read was attempted, and the source refused us. `statusFor` simply had no case for a connector refusal and fell through to the internal-error default |
| AP-6 | Six codes, one per reason | `source_refused` (502), `source_unreachable` (502), `source_rate_limited` (503), `source_unreadable` (422), `source_too_large` (413), `source_timed_out` (504). One per reason rather than one for all six, because each is a different thing for an operator to do: chase a credential, fix a URL, wait, or accept that the endpoint is a bulk export. A request this platform declined to make stays `invalid_request` at 400 — the caller's to fix, never the source's fault |
| AP-7 | The closed-set test was closed over them | The existing test builds its set from the cases it exercises, so six new codes passed it without being covered. The cases are added and the designed list extended; without that the register was closed in name only |

### What the tests can and cannot reach, written down

The console tests deliberately do not reach a served feed, and the reason is in
a comment at the head of the file because it looks like a gap. Two guards make
it impossible and both are right: `domain.ParseEndpoint` refuses an endpoint
naming an IP address or localhost, so a policy can never point at an httptest
server, and `httpclient.WithLoopbackForTests` accepts its relaxation only for a
loopback host, so a test server can never wear a public name. Reaching a served
feed through the console would mean relaxing one of them, which is weakening a
control to make a test pass.

The real fetch is therefore proven where it belongs: the connector's own tests
serve RSS and Atom over a real TLS server and read them through the real
client. The console's tests prove the wiring, using a host that cannot resolve
— which exercises the page, the route, the use case, the connector and the
failure path end to end without asking anything to pretend.

### Verification performed

`GITHUB_HEAD_REF=claude/sharp-cerf-luemdj make verify` passes and the manifest
was regenerated **last**. The console was also run and driven in a browser; the
502 above is that run's finding.

## 2026-09-22 — A skill that restated a standard it no longer matched

A containment audit of the repository's stale branches found one line of real
drift rather than unlanded work. The branch that raised it is recorded here so
the finding survives the branch.

| # | Action | Result |
| --- | --- | --- |
| AQ-1 | Fourteen non-`main` branches were checked for content `main` lacks | Each branch was trial-merged against `main` with `git merge-tree --write-tree`, and every file it touched since its merge base was then compared blob-by-blob against `main`. Twelve carried nothing `main` lacks: their distinctive files are byte-identical and the rest are shared churn files `main` has moved past |
| AQ-2 | Four branches appeared to hold files `main` does not have | All four were renames `main` landed elsewhere — `cpointelligence/adapters/outbound/epdk/` moved up one directory, `content/adapters/inbound/principals_test.go` became `platform/httpauth/principal_test.go`, and WP-0.0's `archcheck/check.go`, `sharedkernel/principal.go` and `repocheck/checks.go` were each split. `main` is the richer side in every case: ten archcheck rules against three, and a `tenanttest` pairing with an epoch fence and a negative set the original fixtures never had |
| AQ-3 | **One line of drift, in a skill rather than in code** | `claude/` was admitted as a branch prefix in `DEVELOPMENT_PLAN.md` section 3.1 and in `tools/repocheck` (`module.go`'s `branchRe`), but `.claude/skills/ev-change-governance/SKILL.md` still listed the prefix set without it. The skill restated a standard the standard had already changed — the failure mode the working rules name when they say a rule changes in the document first and the skill second |
| AQ-4 | The skill follows the document, and says why the prefix exists | The list now matches `branchRe` term for term and in its order, and adds that `codex/` and `claude/` are the coding-agent prefixes and that neither carries authority of its own. No document changed: `DEVELOPMENT_PLAN.md` was already correct and remains the source of truth |

### Why this was not caught by a check

Nothing compares a skill's restatement of a rule against the rule. The skills
point at the authoritative documents rather than restating them precisely so
this cannot happen, and this line was a restatement. A check that parsed
`branchRe` and asserted the skill's list matches it would close this one
instance; whether the repeated-failure rule is triggered by a single instance
is the architecture owner's call, and no such check is added here.

### Verification performed

`python3 scripts/verify_artifacts.py` passes and the manifest was regenerated
**last**. No Go source changed, so no gate that reads Go source is implicated.

## 2026-09-22 — Two findings from the review of the pipeline-worker composition root

Reviewing the `cmd/pipeline-worker` composition root found no blocking defect
and two that were worth fixing before it lands. Both were reproduced by a
failing test before the change.

| # | Action | Result |
| --- | --- | --- |
| AR-1 | **A step budget that was set but malformed became the default** | `envInt` returned the default for `abc`, `0`, `-3`, `12s` and ` 40` alike, while the doc comment above `loadConfig` said a bad value is a startup failure. A typo in `PIPELINE_WORKER_STEP_BUDGET` would have run with 40 steps and nobody told. `stepBudgetFrom` now keeps the default for an unset value only, and refuses anything set that is not a positive integer. The comment now says which value has a default and why |
| AR-2 | **The article-text port answered for a revision it was not asked about** | Duplicate resolution keys a candidate by article and revision and fingerprints the text it is handed. `articleTexts` ignored the revision and returned the current one, so a fact naming revision N after the article moved on would have recorded revision N under revision N+1's fingerprint. Content's read model exposes only the current revision, so there is no right text for any other: the port now refuses with `errRevisionNotCurrent`, which the projector's `%w` wrap keeps recognisable. The test also reads the same article id under Tenant B's scope and under the platform scope, and both are refused |

### What this does not change

The same port implementation still exists in `test/pipeline/pipeline_test.go`,
where it was lifted from. There it is a test fake whose articles are never
revised, so it is left as it is rather than widened into this change.

EVT-CNT-001 is produced when an article is first drafted from a raw item and
not on a later revision, so no newer fact follows a refused one. That is why
the port refuses and names the reason instead of claiming the next fact will
correct it.

### Verification performed

`GITHUB_HEAD_REF=claude/sharp-cerf-luemdj make verify` passes and the manifest
was regenerated **last**.

## 2026-09-24 — Application architecture review: the findings fixed without an ADR

An application-architecture review of the whole implementation at `bf57f43`
reported one blocking finding and nine that should be fixed. The blocking one
and the four that need no new decision are fixed here; the rest need an ADR
first and are listed below with the reason.

| # | Action | Result |
| --- | --- | --- |
| AAR-1 | **Content recorded whichever actor the request body named** | Every Content command carried `actorId`, and nothing compared it with the admitted subject, so a member holding `editorial:review` could record an approval or a publication as someone else. A system context could also approve or publish. The actor is now the admitted subject; `person(tctx)` refuses a service principal on every transition; a body naming `actorId` is refused as `invalid_request_body` (P-07, P-21, P-23; the rule ADR-0025 decision 7 set for Newsletter) |
| AAR-2 | **Normalization was recorded as human authorship** | A normalized article carried human provenance under `svc_content_normalizer`, and whether text was a person's was whatever the caller declared. Content gains `ProvenanceService`; normalization records it by construction of the use case, and a service principal's draft records it from the context (P-23) |
| AAR-5 | **The pipeline worker approved its own output** | One run resumed its own review rest, approved the article and approved the issue under the context that started it. The drive now stops at `AWAITING_REVIEW`; REVIEW only reads that a person approved the article through Content; ASSEMBLE drafts the issue and leaves its approval to a person (P-21; ADR-0025 decisions 5 and 6) |
| AAR-7 | **Dedup wrote clusters and their facts in separate writes** | A failure between `SaveAll` and the run's completion left clusters no fact announced and a run stuck in `STARTED`; a retry minted a second primary decision. `SaveCompleted` now commits the clusters, the completion and its events in one validated write, and cluster ids derive from the run (P-15) |
| AAR-10 | **archcheck missed violations of rules the documents state** | A planted `net/http` import in a domain, an aliased `context` import, a port method without a context, a case or concatenation variant of a tenant sentinel, `.Value` on a context field or `r.Context()`, and shipped code importing `tenanttest` all reported clean. Each now fires, with a positive and a negative test; the real tree stayed clean, so no code needed changing and no waiver was added. The documents now call the analyzer syntax-only and say which listed checks are still Proposed |

### What this does not change, and why

- **AAR-3, a system context built from a bare scope in the worker's
  article-text port**, and **AAR-4, Dedup reading Content synchronously**:
  the fix is to replace that port with a Dedup-owned projection over a
  versioned Content read contract, which amends ADR-0026 decision 6.
- **AAR-6, five contexts in one deployable and one execution role**: turning
  `pipeline-worker` into a test harness or into per-context workers driven by
  `contracts/commands` is a choice between two shapes and needs an ADR.
- **AAR-8, Newsletter accepting articles Content never approved**: it needs a
  new seam, a Newsletter projection over `article.review.state.changed.v1`, and
  the store it keeps.
- **AAR-9, tenant authority forgeable by construction in the shared kernel**:
  sealing `Principal` and `AdmissionDecision`, narrowing a system context to one
  command family and confining `NewSystemTenantContext` revisit ADR-0022.
- The archcheck rules that police those constructors, and the unimplemented
  checks for business behaviour in `cmd`, raw keys and bus calls outside
  adapters, belong with the same decisions.

### Verification performed

`make verify` passes and the manifest was regenerated **last**.

---

## 2026-09-24 — The DynamoDB key design against ADR-0003

A read-only data-architecture review compared the proposed key builders and
golden records in every context's in-memory outbound adapter against
ADR-0003, ADR-0004, ADR-0012, Pool section 6 and BOM DATA-11/13. Its findings
are recorded as a remediation backlog in
[`docs/architecture/DATA_KEY_DESIGN_BACKLOG.md`](../architecture/DATA_KEY_DESIGN_BACKLOG.md)
(DKB-01..DKB-13) rather than fixed here, because nearly every fix changes a key
and waits on one grammar decision by the data architecture owner (DKB-01).

| # | Finding | Backlog |
| --- | --- | --- |
| DK-1 | No cross-tenant read path and no identifier-splicing path: `DataScope` is sealed, builders refuse unset and platform scope, identifiers exclude `#` | — (no action) |
| DK-2 | Every context files a tenant, or a tenant's context, under one partition instead of ADR-0003 clause 2's per-aggregate `PK=TENANT#<t>#<TYPE>#<aggregateId>` | DKB-01, DKB-02 |
| DK-3 | Article revisions and newsletter versions grow as lists inside one item and can exceed NFR-CAP-001's 256 KiB item budget | DKB-03, DKB-04 |
| DK-4 | Tenant Management merges DATA-11's ORCH and protected AUTH namespaces under one bare `TENANT#<id>` | DKB-05 |
| DK-5 | Content's state-index sort key uses `RFC3339Nano`, which does not sort as text, and lacks the day bucket | DKB-06 |
| DK-6 | Outbox keys depend on an in-memory counter, pending work is found by filtering, and ADR-0004's sparse pending index is absent | DKB-07 |
| DK-7 | Inventory attribute, inbox builders, erasure-aware replay, a Duplicate Resolution pointer item, Acquisition's DATA-13 split, signed cursors and an idempotency key with operation and fingerprint are missing | DKB-08..DKB-13 |

### Not done and why

No key, record or golden file was changed. Changing them before DKB-01 would
set the grammar by pull request instead of by ADR (P-05), and each fix belongs
to one bounded context's pull request. Capacity, skew and cost were not
estimated, because no named-query estimate exists yet (P-04).

### Verification performed

Each finding was traced to its source line and the ADR clause or BOM row it is
compared against, on `main` at `bf57f43`. `python3 scripts/verify_artifacts.py`
passes and the manifest was regenerated **last**.

---

## 2026-09-24 — DKP-01: one key grammar, and a rule that refuses keys built by hand

Slice DKP-01 of the [data key design plan](../architecture/DATA_KEY_DESIGN_IMPLEMENTATION_PLAN.md)
(backlog DKB-02 and the format half of DKB-06), built against ADR-0003's
proposed 2026-09-24 amendment (clause 2 and new clause 11). It is Proposed code
under the ADR-0021 exception, has no authority, and migrates no context's
builders. It is not merged, so the backlog row is not updated here (plan
section 5 item 5).

| # | Change | Evidence |
| --- | --- | --- |
| DKP1-1 | New package `internal/platform/keygrammar` renders every ADR-0003 clause 2 and clause 11 form from a `DataScope` and typed segments: aggregate and platform partitions, DATA-11 `ORCH` and `AUTH` namespaces as separate functions returning separate key types, ADR-0004 clause 6's inbox key, Pool section 6's idempotency key, `META`, `<LABEL>#<020d>` children, composite sort keys, `OUTBOX#V#<020d>#<03d>`, tenant-leading and platform GSI listings with a mandatory fixed bucket, and the clause 9 inventory pair. `KeyTime` is fixed at 30 bytes in UTC; `DayBucket` is the UTC day. `BucketSchemeV1` has a count of one (clause 11.6). Tokens are upper-case, identifiers carry no `#`, control character or white space, and the tokens that open a structural form are reserved, so no generic key is a prefix of an `AUTH`, `ORCH`, inbox, idempotency or inventory key | `TestEveryFormRendersItsNamedShape` pins each rendering; six `TestTenantIsolation...` tests with Tenant A, Tenant B and platform positives and negatives; `FuzzDistinctInputsRenderDistinctKeys` and `FuzzKeyTimeSortsAsTime` in `make test-fuzz`. Removing the `#` check from identifiers makes the first fuzz target fail within a second |
| DKP1-2 | New archcheck rule `key-literal`, configured as `keyLiterals` in `tools/config/architecture-boundaries.json`. It refuses string literals, and all-literal concatenations, that contain `TENANT#` or `PLATFORM#` or match an upper-case key segment joined by `#`, outside `internal/platform/keygrammar`, `internal/sharedkernel` and `_test.go` files | A seeded `"TENANT#"` in Tenant Management's outbound adapter and a seeded `"#ORCH"` in CPO Intelligence's each fail `make archcheck`; `tools/archcheck/keyliteral_test.go` has positive, negative, exemption and real-tree cases |
| DKP1-3 | The rule's exemption list, `pendingMigration`, holds one entry per context that still spells keys: Acquisition, Catalog, Content, Duplicate Resolution, Newsletter and Workflow Operations, each with the plan slices that remove it. An entry whose path still exists but no longer covers a key literal is reported as `key-literal-exemption-stale`, so the list can only shrink | `TestKeyLiteralPendingMigrationIsPerPathAndShrinks`, `TestTheRealTreeHonoursTheKeyLiteralRule` |
| DKP1-4 | `cmd/pipeline-worker`'s in-memory collected-body map was keyed by `scope.String() + "#RAWITEM#" + id`. It is now keyed by a comparable struct of scope and raw item id, so a composition root spells no storage key and needs no exemption | `TestTenantIsolationACollectedBodyIsReachableOnlyInItsOwnScope` |

### Decisions a reviewer should check

- **The rule is wider than the ADR's wording.** ADR-0003's amendment names the
  literals `TENANT#` and `PLATFORM#`. Every context renders its scope through
  `DataScope.String()` and appends segments to it, so only Acquisition spells
  `TENANT#` or `PLATFORM#` at all. A rule that looked for those two alone
  would exempt one context and leave five unguarded, which is the drift
  DKB-02 exists to stop. The added segment pattern makes the rule match the
  amendment's stated intent: a hand-built key fails the build. The ADR text
  is unchanged; the owner may narrow the pattern, or record the wider rule in
  the amendment.
- **Each exemption names two slices, not one.** The plan has each re-key
  slice (DKP-02..08) remove its context's entry, but every context's legacy
  `SEQ#` outbox is replaced by a later outbox slice (DKP-10..15). An entry
  therefore names both. The re-key slice narrows the entry's path to the one
  file still holding the outbox key; the outbox slice deletes it.
- **Tenant Management has no entry.** Its key is `DataScope.String()`
  without any literal, which a syntax-only rule cannot see. DKP-04 still
  removes `TenantPartitionKey`. After the context slices land, a shared-kernel
  change can stop `DataScope.String()` rendering a key-shaped value.
- **The inbox key follows ADR-0004 clause 6, not the plan.** DKP-10's row reads
  `TENANT#<t>#INBOX#<consumer>` with a claim key per event id. ADR-0003 clause
  11.5 keeps ADR-0004's one claim per partition,
  `TENANT#<t>#INBOX#<consumer>#<kind>#<messageId>`, and that is what is
  built. The inbox kind is the closed set `FACT`, `COMMAND`, `RESULT` from
  Pool section 6's note on message ids.
- **Forms chosen here because no document fixes them.** A bucket renders as a
  three-digit index (`000`), so counts up to 1000 keep the key's shape. The
  inventory bucket is chosen by hashing the base partition, so all items of one
  aggregate share a bucket. An outbox key refuses aggregate version zero.
- **Not built: the cell outbox index.** No document fixes the width of
  `CELL#<cellId>#OUTBOX#<timeBucket>#<fixedShard>`'s time bucket (hour, day,
  or another width), and choosing it would decide DKP-10's sizing before its
  named query exists (P-04, clause 5). DKP-10 records the width and adds the
  builder.

### Not done and why

- No context's key builders were changed. Each context's own slice does that.
- `docs/aws-serverless/INVARIANTS_AND_BOUNDARIES.md` section 3.2 still lists
  nine archcheck rules. It already predated `stdlib-in-core` and
  `test-only-import`, and the context slices will update it along with their
  own rows.

### Verification performed

`gofmt`, `go vet ./...`, `go test -race ./...` and `go run ./tools/archcheck .`
are clean. `make verify` passes, and the manifest was regenerated **last**.

## 2026-09-24 — SR-2, step 1: one safe rendering of a logged cause

Structure review finding SR-2 (recorded on the data-key branch) found the
inbound transport helpers copied into all eight contexts, and Acquisition's
log-safety fix in none of the other seven. This entry records the first of
the steps SR-2 proposed: the shared package, before any context moves onto it.

| # | Action | Result |
| --- | --- | --- |
| HJ-1 | **One rendering of an error for a log line** | `internal/platform/httpjson.Cause` generalises Acquisition's `causeFor`. It walks `errors.Unwrap` and a multi-error's branches, bounded at 32 links, and keeps only what the typed errors in the chain carry: a context's own application and domain errors through a `Typed` hook the context supplies, `sharedkernel.Error` and the new `DecodeError` as code and detail, an `httpauth.Refusal` as its code. The decoder's `json: unknown field "…"` is reduced to its fixed prefix; anything else is its Go type. A caller's field name, quoted value or header therefore has no path into a log line (P-25) |
| HJ-2 | **A strict bounded decode whose refusal carries no caller text** | `Decode` reads one document under `http.MaxBytesReader` with `DisallowUnknownFields`, and answers 413 or 400 with a `DecodeError` of a closed code set (too large, empty, truncated, malformed, wrong type, unknown field, second document). The refusal does not wrap the decoder's error, so no walk reaches its text. A type error's `Field` is dropped too: under a map-typed contract field it is a path through keys the caller chose, which is what Newsletter's `decodeCause` logs today |
| HJ-3 | **One `Write`** | Sets `Content-Type`, `Cache-Control: no-store` and `X-Content-Type-Options: nosniff`, and returns an encoding failure for the caller to log through `Cause` rather than logging `err.Error()` itself |
| HJ-4 | **One page-limit parser** | `PageLimit` answers ASCII decimal digits as their number, saturated at 1,000,000, and anything else as 0, which every use case reads as the default page. The five bounded copies accepted seven digits and zeroed eight; Newsletter's `strconv.Atoi` copy accepted `+5` and any size; Tenant Management trims spaces and passes a negative through. Each context's adoption states which of these it changes |
| HJ-5 | Tests | Every `DecodeError` code and status; a request whose unknown field is named with caller text, served through `Decode`, `Cause`, `Write` and a captured `slog` JSON handler, leaves the name in neither the log nor the body; an encoding failure renders as its type. Two fuzz targets join `make test-fuzz`: `FuzzCauseOfAnUnknownFieldIsFixed` (any key renders to the same fixed text) and `FuzzPageLimit` |

### What this does not change

No context imports the package yet; each adopts it in its own pull request
and deletes its copies there, so this change moves no refusal, no status and
no response byte. Each context keeps its `statusFor` and its closed problem
set: mapping its domain errors onto answers is its own language, not shared
knowledge. CPO Intelligence's strict `limit` parameter, which is refused
rather than defaulted, is a different contract and is not a copy of
`atoiOrZero`.

### Verification performed

`go test -race` and both fuzz targets for the new package, then `make verify`;
`python3 scripts/verify_artifacts.py --write-manifest` was run **last**.

## 2026-09-24 — SR-2, step 2: Acquisition adopts httpjson

Acquisition is the context whose `causeFor` the shared renderer generalises,
so it moves first: its behaviour is the reference the other seven are moved
towards.

| # | Action | Result |
| --- | --- | --- |
| HJ-6 | Copies deleted | `decode`, both `write` methods (`Handler` and `PlatformHandler`), `atoiOrZero` and the body of `causeFor` are gone from `internal/acquisition/adapters/inbound`. `causeFor` remains as a one-line call to `httpjson.Cause` with a hook naming `application.Error` and `domain.Error`, the two types the platform package cannot import |
| HJ-7 | What a log line now says for a decode refusal | The refusal's typed code and a fixed detail (for example `request_body_unknown_field: the body names a field this contract does not have`) where it said `*errors.errorString` or `json: unknown field`. A second document is `request_body_second_document` rather than the untyped `errSecondDocument`, which is deleted |
| HJ-8 | Page limit | Unchanged for every value up to 1,000,000; a limit of eight or more digits is now the ceiling, which the use case clamps to `MaxPageLimit`, where it was 0, which the use case read as the default page |

### What this does not change

The closed problem set, `statusFor`, `resource`, `sourceProblem` and every
response byte. `TestRefusalsCarryNoCallerText`, the handler tests and every
`TestTenantIsolation…` test pass unchanged; the first already sends an
unknown field named with caller text and asserts that neither the body nor
the captured log repeats it.

### Verification performed

`go test -race ./internal/acquisition/...`, then `make verify`;
`python3 scripts/verify_artifacts.py --write-manifest` was run **last**.

## 2026-09-24 — SR-2, step 3: Catalog adopts httpjson

| # | Action | Result |
| --- | --- | --- |
| HJ-9 | **The leak, reproduced and closed** | `TestTheRefusalLogCarriesNoCallerText` posts a body naming a field with caller text. Against the adapter before this change it fails: `refuse` logged `cause.Error()`, which is `json: unknown field "<the caller's text>"`. It now logs `request_body_unknown_field` and a fixed detail through `causeFor`, which is `httpjson.Cause` with a hook for Catalog's `application.Error` and `domain.Error` |
| HJ-10 | Copies deleted | `decode`'s body, `write`'s headers and encoder, and `atoiOrZero`. The encoding-failure log line now renders its cause through `causeFor` too, under the key `cause` rather than `error` |
| HJ-11 | A second document now names its cause | It was refused with a `nil` cause, so the log said nothing about why; it now logs `request_body_second_document`. Its response message is unchanged |
| HJ-12 | Page limit | As Acquisition (HJ-8): unchanged up to 1,000,000; eight or more digits is now the ceiling, clamped by the use case to `MaxPageLimit`, where it was the default page |

### What this does not change

The closed problem set, `statusFor` and every response byte; the handler
tests and every `TestTenantIsolation…` test pass unchanged. The test rig
gained `newRigLogging`, which `newRig` now calls with `io.Discard`.

### Verification performed

The new test was run against the adapter before this change and failed on
the caller's field name in the log; `go test -race ./internal/catalog/...`,
then `make verify`; `python3 scripts/verify_artifacts.py --write-manifest`
was run **last**.

## 2026-09-24 — SR-2, step 4: Content adopts httpjson

| # | Action | Result |
| --- | --- | --- |
| HJ-13 | **The leak, reproduced and closed** | `TestTheRefusalLogCarriesNoCallerText` in `test/editorial` (where Content's handler is wired to real adapters) drafts an article with one extra field named with caller text. Against the adapter before this change it fails on the name in the warning log; it now logs `request_body_unknown_field` through `causeFor`, `httpjson.Cause` with a hook for Content's `application.Error` and `domain.Error` |
| HJ-14 | Copies deleted | `decode`'s body, `write`'s headers and encoder, and `atoiOrZero`. A second document now logs `request_body_second_document` where it logged no cause; its response message is unchanged. The encoding-failure line logs under `cause` rather than `error` |
| HJ-15 | **The local credential's refusal reason** | `LocalTokenVerifier.Middleware` logged `err.Error()` at debug level. Every reason `verify` returns was already fixed text, so nothing leaked, but the line was the one `err.Error()` in the adapter's logging that the renderer did not own. The reasons are now a `credentialRefusal` type the hook names (`local_credential_refused: <reason>`), so the next reason added cannot quote a claim without a reviewer seeing a type change |
| HJ-16 | Page limit | As Acquisition (HJ-8) |

### What this does not change

The closed problem set, `statusFor` and every response byte; the handler
tests in `test/editorial`, `localtoken_test.go` and every
`TestTenantIsolation…` test pass unchanged. The `test/editorial` rig gained
`newRigLogging`, which `newRig` now calls with `io.Discard`.

### Verification performed

The new test was run against the adapter before this change and failed on
the caller's field name in the log; `go test -race ./internal/content/...
./test/editorial/ ./test/localconsole/`, then `make verify`;
`python3 scripts/verify_artifacts.py --write-manifest` was run **last**.

## 2026-09-24 — SR-2, step 5: CPO Intelligence adopts httpjson

| # | Action | Result |
| --- | --- | --- |
| HJ-17 | No leak found, and one test now proves it | CPO decodes no body, and every cause its adapter logged was a constant or a domain error with a fixed detail, so no caller text reached the log before this change. `TestTheRefusalLogCarriesNoCallerText` now sends caller text as a query key, as the value of each checked parameter and in a station id, and asserts the log carries a `cpo.` code and never the text |
| HJ-18 | Copies deleted | `write`'s headers and encoder. `refuse` and the encoding-failure line log through `causeFor`, `httpjson.Cause` with a hook for `application.Error`, `domain.Error` (its `Field` is a contract name and is kept) and `adapterCause` |
| HJ-19 | The adapter's own refusals keep their text | The seven `errors.New` sentinels in `handler.go` are now an `adapterCause` string type, rendered as `cpo.inbound.refused: <text>`. Left untyped, the renderer would have logged each as `*errors.errorString` |
| HJ-20 | **One existing assertion changed, deliberately** | `TestTheCauseGoesToTheLogAndNotTheBody` asserted that a port's untyped error text (`dynamodb: throttled`) reached the log. That is the behaviour SR-2 removes: an untyped error from a port may name a key or quote a value, and the renderer logs it by type. The test now asserts the typed chain (`cpo.query.read_failed: platform station read failed <- *errors.errorString`) and that the untyped text is absent. The rest of the test — status, code, route, scope, and nothing in the body — is unchanged |

### What this does not change

The six-code problem set, `statusFor` and every response byte; every other
handler test and every `TestTenantIsolation…` test pass unchanged. The
strict `limit` parameter, which is refused rather than defaulted, is kept:
it is not a copy of `atoiOrZero`.

### What this costs

A port failure is now logged as its type, not its message, until the
outbound adapter returns a typed error. That is the trade Acquisition made
first; an operator diagnosing a `read_failed` has the application code, the
detail and the kind of the underlying error, and the outbound adapter is
where a richer typed cause belongs.

### Verification performed

`go test -race ./internal/cpointelligence/...`, then `make verify`;
`python3 scripts/verify_artifacts.py --write-manifest` was run **last**.

## 2026-09-24 — SR-2, step 6: Deduplication adopts httpjson

| # | Action | Result |
| --- | --- | --- |
| HJ-21 | **The leak, reproduced and closed** | `TestTheRefusalLogCarriesNoCallerText` posts a field named with caller text to a required body and to an optional one, and a second document carrying it. Against the adapter before this change all three fail: `refuse` logged `cause.Error()`, and for a trailing document the decoder's syntax error. They now log `request_body_unknown_field` or `request_body_second_document` through `causeFor`, `httpjson.Cause` with a hook for Dedup's `application.Error` and `domain.Error` |
| HJ-22 | Copies deleted | `decode`'s body, `write`'s headers and encoder, and `atoiOrZero`. `allowEmpty` now accepts `httpjson.ErrBodyEmpty`, which is exactly the `io.EOF` it accepted before: an empty or whitespace-only body. The encoding-failure line logs under `cause` rather than `error` |
| HJ-23 | Page limit | As Acquisition (HJ-8) |

### What this does not change

The closed problem set, `resource`, `statusFor` and every response byte; the
handler tests and every `TestTenantIsolation…` test pass unchanged. The
article-normalized event handler (`article.go`) logs nothing and is not
touched.

### Verification performed

The new test was run against the adapter before this change and failed on
the caller's field name in the log; `go test -race ./internal/dedup/...`,
then `make verify`; `python3 scripts/verify_artifacts.py --write-manifest`
was run **last**.

## 2026-09-24 — SR-2, step 7: Newsletter adopts httpjson

Newsletter had already closed the decode leak its own way: `decodeCause`
rebuilt a decoder failure's cause from its structure, which is the idea
`httpjson.Decode` generalises. It had not closed the rest.

| # | Action | Result |
| --- | --- | --- |
| HJ-24 | Copies deleted | `decode`'s body, `decodeCause`, `errUnreadableBody`, `write`'s headers and encoder, and `atoiOrZero`. `refuse` and the encoding-failure line log through `causeFor`, `httpjson.Cause` with a hook for Newsletter's `application.Error` and `domain.Error`. `TestRefusalsLogTheCauseAndTheTenantButNeverTheBody` already sends a field named with caller text and passes unchanged |
| HJ-25 | **`refuse` still logged `cause.Error()` for everything else** | A port's or a use case's error was logged as its text. It is now the typed chain, with an untyped error by its kind |
| HJ-26 | **One existing assertion changed, deliberately** | `TestAPortFailureIsAnInternalErrorWithNoDetail` asserted that a port's untyped error text (`table TENANT#missing is unreachable`) reached the log — a text that names a key. It now asserts a cause is logged and that the untyped text is not, as CPO's did (HJ-20). The status, the code and the absence of the text from the body are unchanged |
| HJ-27 | **Page limit, the drift SR-2 named** | `atoiOrZero` here was `strconv.Atoi` with no upper bound, accepting `+5` as 5. It is now `httpjson.PageLimit`: a signed value is 0, the default page, and a value over 1,000,000 is the ceiling; both are clamped by the use case as before. `-3`, `abc`, `0` and `1000`, the cases `TestListPagesInIdOrderAndClampsTheLimit` sends, answer as they did |
| HJ-28 | A second document now names its cause | It was refused with a `nil` cause; it now logs `request_body_second_document`. Its response message (`messageSecondDocument`) is unchanged |

### What this does not change

The closed problem set, `statusFor` and every response byte; every other
handler test and every `TestTenantIsolation…` test pass unchanged.

### Verification performed

`go test -race ./internal/newsletter/...`, then `make verify`;
`python3 scripts/verify_artifacts.py --write-manifest` was run **last**.

## 2026-09-24 — SR-2, step 8: Tenant Management adopts httpjson

| # | Action | Result |
| --- | --- | --- |
| HJ-29 | **The leak, reproduced and closed, in both families** | `TestTheRefusalLogCarriesNoCallerText` sends a field named with caller text to the admission family's selection route and to the platform administration family's lifecycle route. Against the adapter before this change both fail: each `refuse` logged `cause.Error()`. They now log `request_body_unknown_field` through `causeFor` |
| HJ-30 | Copies deleted | `decodeStrict`'s body (it remains as the one place both families choose `invalid_request_body`, now over `httpjson.Decode`), `writeJSON`, and the `strconv.Atoi` limit parse in `pageRequestOf` |
| HJ-31 | **The domain's untyped errors keep their names** | Tenant Management's domain declares 36 errors with `errors.New` and no code. A renderer that logs untyped errors by type would have reduced every one of them to `*errors.errorString`, which would have made an `invalid_request` or `illegal_transition` refusal undiagnosable from its log line. `domainRefusals` names each sentinel by identity — never by text — and the hook renders it as `tenantmanagement_domain: <its constant text>`. `TestEveryDomainRefusalIsRenderedByName` parses the domain's declarations and fails when one is missing from the list; removing one entry was checked to fail it |
| HJ-32 | Page limit | `pageRequestOf` trimmed spaces and passed a negative through; it is now `httpjson.PageLimit`, so ` 5` and `+5` are the default page rather than 5. A negative was already the default, because the use case replaces any limit at or below 0. `?limit=lots` answers the default page as `TestPlatformTenantsListTreatsANonsenseLimitAsTheDefault` asserts. The cursor is still trimmed |
| HJ-33 | A second document now names its cause | It was an untyped `errors.New`, logged by its text; it is now `request_body_second_document` |

### What this does not change

The closed refusal register, `refuseWith`, `statusFor` and every response
byte; the handler, administration and admission tests and every
`TestTenantIsolation…` test pass unchanged. The rigs gained
`newRigLogging` and `newAdminRigLogging`, which the existing constructors
call with `io.Discard`.

### Verification performed

The new log test was run against the adapter before this change and failed
in both families; `go test -race ./internal/tenantmanagement/...`, then
`make verify`; `python3 scripts/verify_artifacts.py --write-manifest` was
run **last**.

## 2026-09-24 — SR-2, step 9: Workflow Operations adopts httpjson

Workflow Operations, like Newsletter, had closed the decode leak its own way:
`decodeCause` classified a decoder failure into one of seven fixed causes,
which is the set `httpjson.Decode` now answers with.

| # | Action | Result |
| --- | --- | --- |
| HJ-34 | Copies deleted | `decode`'s body, `decodeCause` and its seven `errBody…` sentinels, `write`'s headers and encoder, and `atoiOrZero`. `refuse` and the encoding-failure line log through `causeFor`, `httpjson.Cause` with a hook for Workflow Operations' `application.Error` and `domain.Error` |
| HJ-35 | **`refuse` still logged `cause.Error()` for everything else** | A port's or a use case's error was logged as its text. It is now the typed chain, with an untyped error by its kind |
| HJ-36 | The decode causes gain codes | They were untyped `errors.New` values, logged by text; they are now `request_body_*` codes with a fixed detail |
| HJ-37 | **One existing test removed, deliberately** | `TestDecodeCauseNeverRepeatsTheBody` called `decodeCause`, which no longer exists. The property it held — a decoder failure's cause never repeats the body — is held for every context by `internal/platform/httpjson`'s `TestAnUnknownFieldNamedByTheCallerNeverReachesTheLog` and `FuzzCauseOfAnUnknownFieldIsFixed`, and for this adapter end to end by `TestRefusalsCarryNoInternalDetailAndLogsCarryNoBodyText`, which sends an unknown field and a syntax error and passes unchanged |
| HJ-38 | Page limit | As Acquisition (HJ-8) |

### What this does not change

The closed problem set, `statusFor` and every response byte; the handler
tests and every `TestTenantIsolation…` test pass unchanged.

### Verification performed

`go test -race ./internal/workflowops/...`, then `make verify`;
`python3 scripts/verify_artifacts.py --write-manifest` was run **last**.

## 2026-09-24 — SR-2, step 10: a check, so the leak cannot come back

SR-2 is a repeated failure in the sense the working rules use: Acquisition's
fix existed, and seven adapters written after it repeated the defect. The
rule is that a repeated finding gets a check, not a reminder.

| # | Action | Result |
| --- | --- | --- |
| HJ-39 | **`archcheck` rule `log-cause`** | In a non-test file of a layer named in the new `loggedCauses` section of `tools/config/architecture-boundaries.json` (today `adapters/inbound`), a log call — any `slog` function, or a `Debug`/`Info`/`Warn`/`Error`/`…Context`/`Log`/`LogAttrs` method call with arguments — may not carry an `Error()` call anywhere in its arguments, nor an error-named value (`err`, `cause`, `…Err`) handed to it or to `fmt` inside it. A value passed through any other function first, as `causeFor(err)` is, is not flagged. The reason the finding prints cites P-25 and SR-2 |
| HJ-40 | The rule was shown to fire on the defect it exists for | Run against `main` before SR-2, it reports exactly the sixteen lines this change removed: `refuse` and `write` in seven `problem.go` files, the administration family's `refuse`, and the local credential's debug line. On this branch it reports nothing. Fixture tests prove five shapes fire, an attribute built into a slice before the call fires, and a rendered cause, an outbound adapter and a test file do not |
| HJ-41 | The standard is written down first | Development plan §7.4 now says an error reaches a log as its typed codes and details, never its `Error()` text, and names the rule; the `ev-scope-first-go` skill points at it |

### What this does not cover, and why

The rule reads syntax, not types: an error held in a variable with another
name and handed straight to a log call is not seen. Type-aware checking
would need `go/types` and a loaded module, which `archcheck` does not do
today. `cmd/*` and `test/localconsole` log `err.Error()` for start-up
failures, which carry configuration rather than request text; they are
outside the configured layers and are not changed here. Outbound adapters
log nothing today; adding `adapters/outbound` to `loggedCauses.layers` is a
one-line change when one does.

### Verification performed

`go test ./tools/archcheck/`, `archcheck` against `main` and this branch,
then `make verify`; `python3 scripts/verify_artifacts.py --write-manifest`
was run **last**.

## 2026-09-24 — DKP-02..09: every context re-keyed to the aggregate partition

The data key design plan's phases 2 and 3 are implemented on the owner's
choice of option A (the ADR-0003 clause 2 amendment and clause 11 drafted in
pull request #42). Every context now renders its base keys through
`internal/platform/keygrammar`; the `key-literal` exemption list names only
each context's legacy outbox file, which phase 4 removes. All of it is
Proposed code under ADR-0021, backed by in-memory adapters.

| Slice | Backlog | Context | Result |
| --- | --- | --- | --- |
| DKP-02 | DKB-03, DKB-06 | Content | `TENANT#<t>#ARTICLE#<id>` with `META` and `REV#<020d>` children, bodies inline; state index `TENANT#<t>#STATE#<s>#<day>#000` with a fixed-width `KeyTime` sort key and a summary-only projection. Model provenance bounded at 64/128/64 bytes before the size fixture; the largest revision item at a 200,000-byte body is 201,427 attribute bytes |
| DKP-03 | DKB-04 | Newsletter | `TENANT#<t>#NEWSLETTER#<id>` with `META` and `VER#<020d>` children; bodies `TENANT#<t>#BODY#<hash>` (moved out of the table on 2026-09-25, SP-3); one version's item list bounded at 64 KiB. At 200 versions × 50 items the largest version item is 4,667 bytes |
| DKP-04 | DKB-05 | Tenant Management | `TenantPartitionKey` removed; AUTH and ORCH keys have separate types and store paths, and the ORCH path provably holds no AUTH path; account listing reads `PLATFORM#ORCH#TENANTS#000` through the existing bootstrap transition; subjects, services and command families keyed by digest from 2026-09-25 (SP-4) |
| DKP-05 | DKB-01, DKB-08, DKB-11 | Acquisition | Receipts are `RECEIPT#<020d>` children of their run; platform source definitions moved to their own reference store (`PLATFORM#SOURCE#<id>`, DATA-13) |
| DKP-06 | DKB-01, DKB-08, DKB-10 | Duplicate resolution | An `ARTICLE#<id>` pointer makes a repeated offer one exact read; candidate order is byte-identical to before |
| DKP-07 | DKB-01, DKB-08, DKB-13 | Workflow Operations | `TENANT#<t>#IDEMPOTENCY#START_RUN#<key>` with a request fingerprint; a reused key with another body is `409 idempotency_conflict` instead of a 500 |
| DKP-08 | DKB-01, DKB-08 | Product Catalog | Chunks, products and activations are child items; source-digest uniqueness is its own conditional item |
| DKP-09 | DKB-08 | Content, Newsletter, Tenant Management | The inventory attribute on every tenant-owned base item; Tenant Management's inventory reader is unreachable from the ORCH path |

Every slice carries Tenant A, Tenant B and platform-scope positive and
negative fixtures, and its goldens were regenerated and reviewed. The same
work fixed one of the two paths behind `TestDoTimesOut`, which failed about
one run in ten: the client's transport timers and its context deadline are the
same policy timeout, and a timer that fired first dropped the deadline cause.
The second path was found on 2026-09-25 (entry below).

### Open for the owner (no number was chosen here, P-04)

- Byte bounds are missing for Acquisition `sourceItemId` and `objectClass`,
  Workflow Operations `Reason` and `EndedBy`, Catalog chunk `Problem` and
  rejection `Reason`, and Content's enrichment `Proposal` (DKP-10 must bound
  it). Until they exist those items have no maximum-size fixture.
- Newsletter `MaxActorBytes` and `MaxModelBytes` (256) were chosen by the
  slice before its fixture ran; confirm or replace them.
- No retention is recorded for idempotency claims; the TTL attribute is named
  and unset. It belongs on the DATA-08 row (ADR-0003 clause 8).
- Dedup `SaveCompleted` (up to about 500 reservations) and a Catalog chunk (up
  to 1,000 products) exceed clause 7's 50-action transaction; decide before
  WP-2.1.
- Content's command reload and an Acquisition run's reload read their
  history, against clause 11.1; closing Content's needs a domain change.
- Tenant Management operator verbs still write AUTH directly where FN-API-09
  expects an ORCH pending record and FN-WRK-29; whether the registry entry is
  the bootstrap's one platform item is ADR-0013's call.
- DKP-01's `key-literal` rule also refuses hand-built segments such as
  `ARTICLE#`, which is wider than ADR-0003's text; record it there or narrow
  the rule.

### Verification performed

`make verify` passes on the integrated branch and the manifest was
regenerated **last**.

## 2026-09-24 — DKP-10..17: outboxes, inboxes and cursors, and DKB-09 closed by evidence

Phases 4 and 5 of the data key design plan. All of it is Proposed code under
ADR-0021, backed by in-memory adapters.

| Slice | Backlog | Context | Result |
| --- | --- | --- | --- |
| DKP-10 | DKB-07, DKB-08 | Content, keygrammar | Outbox rows co-located in the article partition as `OUTBOX#V#<020d>#<03d>`, one per event, written in the aggregate's transaction with the catalogued fact rendered at commit from the admitted fences and the cell; a worker-only pending index `CELL#<cell>#OUTBOX#<day>#<shard>` replaces the adapter-held counter and the `Delivered` filter; the relay pages the index, reloads each row under its own tenant and marks what it delivered. The raw-item normalizer claims each message (`TENANT#<t>#INBOX#CONTENT_NORMALIZER#FACT#<id>`) in the same transaction as its effect. The pending-index time bucket is one UTC day and the enrichment proposal is bounded at 32,768 bytes, both fixed before any fixture ran |
| DKP-11 | DKB-07 | Workflow Operations | Same shape; a batch with a foreign-scope event now writes no row (the old partial outbox) |
| DKP-12 | DKB-07 | Product Catalog | Same shape in the import and catalogue partitions |
| DKP-13 | DKB-07 | Acquisition, keygrammar | Same shape for the tenant outbox, with a deterministic event id that replaces the relay's per-mapping random id; a platform outbox in the definition partition with its own pending index `PLATFORM#OUTBOX#<day>#<shard>` |
| DKP-14 | DKB-07 | Duplicate resolution | Same shape inside `SaveCompleted`'s one write; the article projector claims each Content fact |
| DKP-15 | DKB-07 | Newsletter | Same shape; only EVT-NWS-001 pends (ADR-0025 decision 9). Two domain fixes: every fact of one change carries that change's version, and the fallback expected version is one step back |
| DKP-16 | DKB-09 | Content (evidence only) | Closed by evidence: erasure exists only per tenant (ADR-0013), and `TestTenantIsolationAnErasedTenantsRawItemCannotBeReplayed` shows a raw-item redelivery for an erased tenant is refused at admission for both a member and the relay, while Tenant B with the identical raw item id is unaffected. Article-level erasure is not a capability today |
| DKP-17 | DKB-12 | Content, Workflow Operations, `internal/platform/cursor` | Listing cursors are sealed at the inbound adapter with HMAC-SHA256 over the scope, the listing and its filter, through a rotatable key ring; forged, cross-tenant and cross-query cursors are `400 invalid_request`. Local runs read `CONTENT_API_CURSOR_KEY`; a deployed runtime refuses to start until a secret-store key ring exists |

After DKP-15 the `key-literal` exemption list is empty: no context spells a key
by hand.

### Found, not fixed here

- **Tenant id never-reuse is not enforced** (ADR-0013 clause 8).
  `MemoryStore.PutAccount` replaces an existing account, `TenantErasureRecord`
  has no store and admission does not read it, so a tombstoned tenant id could
  be provisioned and activated again. Tenant Management owns the fix.
- Listing cursors in Acquisition, Catalog, Duplicate resolution, Newsletter and
  Tenant Management are still raw keys; the sealed cursor is encoded, not
  encrypted, so its inner key is readable though not forgeable.
- No domain byte bound exists for Workflow Operations `Reason`/`EndedBy`,
  Newsletter `Archived.Reason`/`ArchivedBy`/`SentBy`, Catalog problem and
  reason text and the activating actor, Dedup merge-proposal model and
  rationale, or Acquisition `sourceItemId`/`objectClass`. The 64 KiB message cap
  and the 256 KiB item budget refuse oversized rows at commit.
- `tenantEpoch` on rendered facts is read as the Lifecycle epoch in every
  context; the event contract owner should confirm it.
- Claims carry no TTL, because the replay and DLQ window is not recorded.

### Verification performed

`make verify` passes on the integrated branch and the manifest was
regenerated **last**.

## 2026-09-24 — A tenant id is never reused (ADR-0013 clause 8)

DKP-16 found that nothing enforced ADR-0013 clause 8: `PutAccount` replaced an
existing account, `TenantErasureRecord` had no store, admission did not read
it, and `ReserveTenantId` recorded a check nobody performed. A tombstoned
tenant id could be provisioned and activated again.

| # | Action | Result |
| --- | --- | --- |
| NR-1 | **A DATA-16 ledger namespace** | `TENANT#<t>#ERASURE#<TYPE>#<id>` is its own key type from its own builder, is not a `BaseKey` (so no inventory entry can be made for it), and `ERASURE` is a reserved token the generic, ORCH, AUTH and index builders refuse |
| NR-2 | **Reservation at bootstrap, tombstone at the end** | The existing `TENANT_BOOTSTRAP_TRANSITION` now writes the never-reuse reservation with the account and the registry entry, create-only; an id with a reservation, a tombstone or an account is refused as `tenantmanagement_tenant_id_not_reusable` and nothing is written. The terminal use case writes the tombstoned account and the `TenantErasureRecord` together, once. The ledger has `create` and `get` and nothing else |
| NR-3 | **Admission reads the ledger** | An account under a tombstoned or never-reserved id is refused even when an account record is present |
| NR-4 | **The ledger is outside the inventory** | Erasure, export and restore workers enumerate the clause 9 inventory, and clause 8 excludes the ledger from every deletion role; recorded as a dated, Proposed exception to ADR-0003 clause 11.7 |

A simulated erasure worker that deletes everything in Tenant A's inventory
removes the account and leaves the reservation and tombstone, and re-provisioning
stays refused. `TestTenantIsolationAnErasedTenantsRawItemCannotBeReplayed` now
also asserts that. Disabling the bootstrap's three reuse checks fails four
ledger tests and the DKP-16 pipeline test. This is the in-memory harness only;
the real-credential negatives of ADR-0013 stay with WP-2.5A.

### Verification performed

`make verify` passes and the manifest was regenerated **last**.

## 2026-09-25 — The stack split per bounded context, the second `TestDoTimesOut` path, #58, Newsletter bodies and digest keys

The combined change was split, at the owner's request, into one pull request
per bounded context over a platform base, stacked in merge order: platform
(key grammar, cursors, analyzer rules, the data key documents), Content,
Tenant Management, Newsletter, Acquisition, Duplicate resolution, Workflow
Operations with `cmd/pipeline-worker`, Product Catalog, and this log. Each
commit kept its content. Two things changed in the split. The platform key
grammar part of DKP-13 moved to the platform base. `cmd/pipeline-worker`'s
unused event-id and fence helpers now go with the Acquisition relay, the
change that leaves them unused. The code at the top of the stack matches the
combined branch except for the fix below.

| # | Finding | Action |
| --- | --- | --- |
| SP-1 | `make verify` on the Catalog branch failed in `make cover`, which named `TestDoTimesOut`: `deadline cause not preserved: httpclient: transport: timeout`. This is the intermittent coverage-step failure left unexplained on 2026-09-24. net/http's response-header timeout matches `context.DeadlineExceeded` through its `Is` method, so `classifyTransportError` took the context branch and recorded `ctx.Err()`, which is still nil when the transport's timer fires a moment before the context does. The earlier regression test used a test double without that `Is` method, so it exercised the other branch | `timeoutCause` returns the context's error once it has one, otherwise the context error the transport's error matches. The test double now has net/http's `Is` method, so the regression test fails deterministically without the fix. A cancellation reported before the context's keeps `context.Canceled` as its cause. Not a re-run: the defect was in the classifier |
| SP-2 | #58 merged into `main` while the stack was open. It refuses a start-run replay whose idempotency key names a different run, and announces a failed deduplication pass on EVT-DED-001. DKP-07 had already refused a reused key, but it judged "the same request" by the stored request fingerprint, which also refused a replay that dropped or added the run id. #58's tests pin its looser rule. Its Dedup and Workflow Operations tests were written against the stores as they were before DKP-07 and DKP-14 | The owner chose #58's rule. `StartRun` judges a replay by the run id it names (`replayOf`). The claim still stores the fingerprint as a record of the first request, but the fingerprint no longer decides, and `RequestFingerprint.Replays` is removed. DKB-13's stricter reading, which refuses any replay whose body differs, is not enforced; that stays open for the owner. #58's tests were adapted to the co-located outboxes and to DKP-07's port. They now read what a relay reads, through the pending index and the run partitions' outbox rows, and still pin #58's behaviour |
| SP-3 | Comparing this stack with the parallel one (#43, #44, #45, #56, #59) found that DKP-03 left rendered Newsletter bodies in the table as `TENANT#<t>#BODY#<hash>` items. A body may be `MaxBodyBytes`, 256 KiB, which is the whole item budget before any key. Measured: a maximum-size body rendered as a 350,092-byte item. The in-memory store only held outbox rows to the budget, so it accepted a write the table would refuse, and DKB-04 was not closed | Ported #56's approach. Each body is a content-addressed object keyed `tenant/<t>/newsletter/body/sha256/<hex>`, adapter-generated and tenant-leading as ADR-0005 clause 2(a) requires. Bodies are not table items, so the inventory no longer lists them; `BodyObjectPrefix` is what an erasure or export lane enumerates. Registering that prefix as a `TenantDataHolding` stays with WP-2.1's object adapter. New fixtures: a maximum-size body round-trips and adds no item; a mismatched hash is refused; Tenant A, Tenant B and platform-scope isolation |
| SP-4 | The same comparison found that DKP-04 parsed a membership subject, a system service and a command family as key identifiers. A value holding '#', white space, a control character or more than 256 bytes could not be stored. A subject is whatever the identity provider issues, and the other two are free text | Ported #59's approach. Each value is keyed by a length-prefixed SHA-256 digest, 64 lower-case hex characters, so no value can contain a separator or spell a namespace segment; records keep the values. Porting it found a paging bug: the membership index is now in digest order, but `List` still turned the caller's subject cursor into a raw-subject sort key, and paging two at a time returned 2 of 8 memberships. The cursor is now digested the same way. New fixtures: adversarial subjects and families are stored, read back and invisible to Tenant B; no stored key spells a value or reaches another namespace; paging covers every subject exactly once |

### Verification performed

The regression tests fail on the old classifier and pass on the new one.
`TestDoTimesOut` passed 300 consecutive runs. After `main` (#58) was merged
up the stack, `make verify` passes on every branch, and each branch's
manifest was regenerated **last**.

## 2026-09-29 — DKP-20: Tenant Management's store on memtable

The memtable follow-up to DKP-04, split out on
COPUR/daily-ev-news-serverless-go#59 and stacked on
COPUR/daily-ev-news-serverless-go#62. It is Proposed code under the
ADR-0021 exception, has no authority, and changes no key: the DATA-11 and
DATA-16 key goldens are byte-unchanged. It is not merged, so no backlog row
is updated here (plan section 5 item 5).

| # | Change | Evidence |
| --- | --- | --- |
| DKP20-1 | Tenant Management's outbound store replaces its hand-rolled item maps with three `memtable` tables: ORCH, AUTH (with the MEMBERSHIP listing and clause 9 inventory indexes) and the DATA-16 ledger. Each namespace keeps its own key type and table, so the orchestration path holds no reference from which an AUTH or ledger item can be reached | `TestTenantIsolationOrchPathHoldsNoAuthPath` and `TestTenantIsolationLedgerIsUnreachableFromOrchAuthAndErasurePaths` walk the types and parse the files, as before; the second now also proves the only item removal in the package is the compensating undo |
| DKP20-2 | Every item is a persistence record with a schema version and its tenant, mapped to the domain only through new `Rehydrate*` constructors that refuse state no transition could produce (`domain.ErrInvalidStoredRecord`) | `TestGoldenRecords` pins every record, including the in-flight placement, authority transfer and tombstone forms; `TestTenantIsolationRecordsReadBackOnlyUnderTheirOwnTenant` reads each Tenant A and Tenant B record back, and refuses it under the other tenant, the platform scope, another schema or an unknown state |
| DKP20-3 | ADR-0003 clause 7's item budget (NFR-CAP-001) now applies to this context. A subject, service or command family is kept verbatim, so free text could grow an item past 256 KiB; the old maps accepted it | `TestTenantIsolationAnItemOverTheBudgetIsRefusedAndWritesNothing`, for Tenant A and Tenant B |
| DKP20-4 | The mixed-scope bootstrap and the terminal transaction are staged in full, then written in order under the store lock by `commit`, which undoes every earlier write if a later one is refused. `memtable` still refuses a transaction that spans two scopes; WP-2.1's DynamoDB adapter writes each as one `TransactWriteItems` | `TestTenantIsolationARefusedCommitUndoesEveryEarlierWrite`, shown to fail when the undo is removed; the existing bootstrap and tombstone tests pass unchanged |
| DKP20-5 | `memtable` returns each item's key in the index an index read used, and a test-only `memtabletest` package reads a whole table. `archcheck` keeps `memtabletest` out of shipped code, since a shipped caller would hold a Scan (clause 4) | `TestTheTableAuditIsTestOnly`; the inventory, ORCH and ledger audits read whole tables through it |

### What this does not change

No key, index name, projection or IAM prefix changes. An oversized subject
is refused by the store as it is written; bounding the subject's length in
the domain or at the inbound contract is a separate decision and is not made
here. The harness still emulates one cross-table transaction with several
single-scope ones under one lock, which a concurrent reader cannot observe
because every read takes the same lock.

### Verification performed

`go test -race ./internal/tenantmanagement/... ./internal/platform/memtable/...
./test/...`, then `make verify`; `python3 scripts/verify_artifacts.py
--write-manifest` was run **last**.

## 2026-09-29 — SR-2 follow-up: typed errors from outbound adapters (N-67 opened)

SR-2 (#46–#55, on `main` at `cc45d03`) renders every logged cause through
`httpjson.Cause`, which keeps the codes and details of typed errors and
reduces anything untyped to its Go type. That closed the leak, and three
entries above record what it costs: a port failure from an outbound adapter
now reads as `*errors.errorString` or `*fmt.wrapError` (HJ-20, HJ-26, and
CPO Intelligence's "What this costs"). An operator diagnosing a `read_failed`
has the application's code and detail but not what failed underneath. The
entries all name the remedy, typed errors from the outbound adapters, and
none of them owns it. This entry opens the work item so it is owned.

Inventory at `cc45d03`: `errors.New` and `fmt.Errorf` constructions in
non-test files under each context's `adapters/outbound`. A construction is
not yet a finding: one wrapped by a typed error before it crosses the port is
already rendered by code. Tracing each to the port boundary is the item's
first step.

| Context | Untyped constructions | What is already known |
| --- | --- | --- |
| Acquisition | 19 | The feed connector wraps its failures in `application.FetchError`, whose `Reason` is a closed set and whose `Retryable` is the adapter's judgement. That is the reference shape. The raw item store (`rawitems.go`) returns `fmt.Errorf` over filesystem errors, which render as `*fmt.wrapError` |
| Content | 11 | The admission client (`admission.go`) returns untyped errors for a transport failure, a non-200 answer and a response outside the v1 contract. These are the likeliest to be met in operation |
| CPO Intelligence | 9 | All in `dto.go` parse helpers, which `mappingErr` wraps with the field name before they leave the adapter. Probably already typed at the port; to be confirmed rather than assumed |
| Tenant Management | 3 | `ErrUnscoped` is `errors.New`; the other five contexts declare the same sentinel as a `KeyError` |
| Catalog, Dedup, Newsletter, Workflow Operations | 0 | Their only declared outbound error is `KeyError` |

`KeyError` is declared in six contexts' outbound adapters, and no inbound
adapter's `typedCause` hook names it. It therefore renders as
`*outbound.KeyError`: a type name, not a code. It is in scope below.

### Not done and why

| # | Item | Reason |
| --- | --- | --- |
| N-67 | **Typed errors from outbound adapters, so a port failure is logged by stable code** | Opened here and not started. **Goal:** every error an outbound adapter returns through a port is, or is wrapped by, a port error its context's application declares, with a reason from a closed set, so `causeFor` renders `code: fixed detail` where it now renders a Go type. **Constraints:** the rendered detail is a constant, never a key, tenant id, URL, path or upstream response text (P-25, NFR-OBS-001); the wrapped cause stays reachable through `errors.Is` and is not rendered; whether a failure is retryable is the adapter's judgement, as in `FetchError`; response bodies stay byte-identical; no new module. **Scope:** Content's admission client, Acquisition's raw item store, Tenant Management's `ErrUnscoped`, confirming CPO Intelligence's `mappingErr` path, and a decision on `KeyError`: named in each context's `typedCause` hook, or replaced by the port error. **Shape:** each context declares its own port error in `application`, following `FetchError`. `sharedkernel.Error`, which `httpjson.Cause` already renders, is the alternative; it is not the default, because a shared-kernel change serializes every context behind it. The first pull request records the choice. **Acceptance, per context:** a test drives a real adapter failure through the inbound adapter and asserts that the log carries the stable code and not the adapter's text. The Tenant A, Tenant B and platform-scope fixtures each assert their own scope on the line and never the other tenant's. HJ-20's assertion on `*errors.errorString` (CPO Intelligence's `TestTheCauseGoesToTheLogAndNotTheBody`) is replaced by the code, which also removes a test coupled to a Go runtime type name. HJ-26's test asserts only that the text is absent and gains the code assertion. **Delivery:** one pull request per bounded context, WP-1.6, Proposed code under the ADR-0021 exception. **Guardrail:** under the repeated-failure rule, an `archcheck` check that refuses an untyped error returned across a port from `adapters/outbound` is added only if the defect recurs after N-67 closes, and that decision is recorded when N-67 closes |

### Verification performed

The inventory counts are `grep` over `internal/*/adapters/outbound` at
`cc45d03`, excluding `_test.go`. The `KeyError` and `typedCause` findings come
from reading each context's `keys.go` or `memory.go` and `problem.go`. No
code changed. `python3 scripts/verify_artifacts.py --write-manifest` was run
**last**.

## 2026-10-07 — The whole pipeline on a laptop, and an audio reader (ADR-0034)

Two changes on `feature/local-dev`, both asked for by the owner: that the
consolidated branch run the business story end to end on one machine, and
that a Turkish article can be read aloud by a locally hosted speech model, with
an operator surface to edit what is read and to decide on the result.

**The Relay stage.** The console composed every context's adapter, but no fact
crossed between them: a collected item never became a draft, and a dedup pass
compared nothing. `test/localconsole/stage_relay.go` is the harness-only
stand-in for FN-EVT-01/FN-EVT-02. It walks Acquisition's and Content's
pending outbox indexes for the operator's tenant, delivers EVT-ACQ-001 to
Content's normalizer and EVT-CNT-001 to Duplicate resolution's projector, and
marks each row dispatched — the contract `cmd/pipeline-worker` runs inline.
The hand-fed item form now stores the `{headline, body, locale}` document the
normalizer verifies by hash. `make run-local` and `docs/LOCAL_DEVELOPMENT.md`
make it one command. Known gap, not fixed: connector-collected feed entries are
not that document, so their delivery is refused and they stay pending; the
shape decision belongs to the Acquisition and Content owners.

**ADR-0034, article audio readings.** A reading is a second Content aggregate
(`internal/content/domain/reading.go`), bound to an approved revision and
never re-pointed, with the table `SCRIPT → PROPOSED → ACCEPTED | REJECTED`.
The model's rendering is a proposal; only a named person with
`editorial:review` accepts or rejects it, and a service principal is refused.
One port, `SpeechSynthesizer`, has one development-only adapter, a loopback
HTTP client bounded in deadline, bytes and redirects, which pauses after
repeated failures. Bytes are hashed on receipt, stored under the tenant's
scope and never decoded. New identifiers: NEWS-022, AI-007, UX-003,
NFR-SEC-015, NFR-CAP-010, NFR-CMP-008, and the `ard_` prefix. The numbers in
ADR-0034 decision 11 were written before anything was measured (P-04). The
console's Reader page offers exactly the verbs the reading's table allows and
says a rendering is model-generated and unreviewed until a person accepts it.

The owner suggested LM Studio or ComfyUI for the compute. Neither can serve
the named model (EMA Lightning): LM Studio serves text models only, and no
ComfyUI node loads it. The runbook ships a loopback wrapper over the model's
own package instead, and says so.

### Not done and why

| # | Item | Reason |
| --- | --- | --- |
| N-68 | **Register `article.reading.synthesize.v1` in the model task registry, with its DLP, budget and quality fixtures** | Opened here. ADR-0007 decision 2 requires a registered task before any provider call, and the registry has no package yet; WP-5.4 owns it. Until it exists the only adapter is development-only and default-off, and ADR-0034 is Proposed: `AGENTS.md` asks for an approved ADR before a model integration, so the owner's acceptance of ADR-0034 is what this slice waits on |

### Verification performed

Domain, use-case, adapter and console tests for readings, including
`TestTenantIsolation*` at the use case, the repository and the audio store
(Tenant A and Tenant B hold the same article and reading ids; the platform
scope is refused). The loopback adapter is tested against real `httptest`
servers: non-loopback endpoints, redirects, oversized and mistyped answers,
deadlines and the failure pause. The console's reader story runs against a
loopback stand-in model, and the relay story against every stage it crosses.
`python3 scripts/api_catalogue/generate.py` regenerated the catalogue with
eight `article-readings.*` rows (no other change), and
`python3 scripts/verify_artifacts.py --write-manifest` was run **last**.

## 2026-10-07 — ADR-0034 accepted by the owner

The owner accepted ADR-0034 (article audio readings) in the session that
built it. It is the first record in `docs/adr/` with `Status: Accepted`.
The index's status rule said every record stays `Proposed` until the named
gate ratifies it, which would have made the acceptance impossible to record
before G0; the rule now also admits an explicit owner acceptance, provided
the record's "Ratified at" section says when and what it covers. ADR-0034's
says: the decisions are accepted; the code stays Proposed under the
implementation exception; the adapter stays development-only and default-off;
a production provider stays WP-5.4's at G5; G0 still reviews the record.

This closes the part of N-68 that waited on the owner. The rest of N-68 —
registering `article.reading.synthesize.v1` in the model task registry with
its DLP, budget and quality fixtures — stays open with WP-5.4. Nothing else
changed: no code, no route, no identifier.

## 2026-10-07 — Feed entries reach Content (ADR-0035)

The owner asked for the known gap recorded in the entry above to be closed.
Items the feed connector collected were refused at Content because they were
the raw inner XML of an RSS item or Atom entry, not the `{headline, body,
locale}` document the normalizer read, so they stayed pending on the relay.

**Where the translation lives.** In Content's raw item adapter, after the hash
check (`internal/content/adapters/inbound/feedentry.go`). The connector still
stores exactly the bytes it read, so the receipt hash stays evidence of what
the source served (ADR-0026 decision 4, NEWS-005). The reader is
`encoding/xml` in non-strict mode with HTML entities and no auto-close: auto-
closing made `<link>` void and refused every real RSS item, which the first
pipeline test caught. Markup is reduced to text; `script`, `style`, frames and
embedded documents are dropped with their content; `<` opens a tag only before
a letter, `/`, `!` or `?`, so prose such as `5 < 6` survives.

**Where the language comes from.** A source policy or platform definition may
declare a BCP 47 language; a subscription inherits the definition's; a run
snapshots it; EVT-ACQ-001 carries it as an additive, omitted-when-empty
`locale`, so the contract stays `v1`. Content takes the item's own language
first (`xml:lang`, `dc:language`, the JSON `locale`), then the source's, and
otherwise refuses. There is no default: one deployment serves tenants that
collect in different languages, and a default would mislabel one of them.

This is one change across two contexts' authority, which `AGENTS.md` asks a
pull request not to be. It is split into one commit per context (Acquisition
and the contract; Content and the pipeline test; the console and documents)
so each owner reviews only their own, and ADR-0035 is Proposed for both owners
at G0.

### Verification performed

`TestTenantIsolationTheDeclaredLanguageTravelsFromRegistrationToTheFact`
(Tenant A declares `TR-tr`, stored `tr-TR`; Tenant B declares nothing and its
fact carries nothing). `test/pipeline/feed_test.go` reads a served TLS feed
through the real connector and turns two Turkish RSS items into drafts with
recorded origins; Tenant B's Atom entry normalizes in its own `xml:lang` and
is invisible to Tenant A; a source with no language is refused for both
entries. The console's register form, inventory and catalogue carry the
language, with a Tenant B negative. `FuzzTranslateFeedEntry` ran about
405,000 inputs without a failure; it is not added to the `make verify` fuzz
list in this change. `python3 scripts/verify_artifacts.py --write-manifest`
was run **last**.

## 2026-10-07 — The feed entry fuzz target joins `make verify`

The entry above left `FuzzTranslateFeedEntry` out of the `make verify` fuzz
list. It is now in `test-fuzz`, ten seconds like the others, so the gate runs
the translation of untrusted feed bytes on every pull request instead of only
when someone remembers to (repeated-failure rule). The target's comment
claimed it checked for tags left in a headline; it never did, and a headline
may rightly hold a literal `<` decoded from `&lt;`, so the comment now states
what is asserted: no panic, a headline and a body, valid UTF-8. A local
10-second run made about 316,000 executions without a failure.
`python3 scripts/verify_artifacts.py --write-manifest` was run **last**.

## 2026-10-07 — N-67, step 1: Content's admission client reports by code

The first of N-67's per-context pull requests. Content's admission client
(`internal/content/adapters/outbound/admission.go`) returned untyped errors
for every way Tenant Management can fail to admit, and the editorial refusal
line logged them as `not_admitted <- *fmt.wrapError <- …`: the code of the
refusal, and only the Go type of what went wrong behind it.

**The shape, recorded as N-67 asks of its first pull request.** Each context
declares its own port error in `application`; `sharedkernel.Error` is not
extended. Content already has one, `application.Error`, which its inbound
`typedCause` renders by code and detail, so no new type is introduced: four
codes join its closed set, and `application.PortError(code, cause)` is the
only constructor an outbound adapter uses. The detail is looked up from the
code, so an adapter cannot write one, and the cause is kept for `errors.Is`
and `errors.As` without its text entering the message.

| Code | Detail (fixed) | Was |
| --- | --- | --- |
| `editorial_admission_principal_unverified` | admission was asked for an unverified principal | `errors.New` |
| `editorial_admission_unavailable` | tenant management did not answer | `fmt.Errorf` over the transport error, whose text quotes the URL with the subject and tenant in its query; a refused redirect is this code too |
| `editorial_admission_refused` | tenant management answered other than 200 | `fmt.Errorf` with the status |
| `editorial_admission_malformed` | the admission answer is outside the v1 contract | `fmt.Errorf` over the decoder's refusal, the bare `sk.ParseTenantId` error, and two `errors.New` |

**What did not change.** The caller's answer: every admission failure is still
the one 403 `not_admitted` from `httpauth.TenantContextFor`, and the new test
compares it byte for byte with a stubbed denial. The admission port is still
`httpauth.AdmissionSource`; only what the Content adapter returns through it
changed. `NewHTTPAdmission`'s own errors are configuration refusals at
composition time, not failures through the port, and are out of scope.

**Retryable is not carried.** N-67 says retryability is the adapter's
judgement, as in `FetchError`. No caller retries admission: anything but a
clear yes is a no within the request. A `Retryable` field would have no
reader, so it is added when one exists, not before.

**The fixtures, and one deviation from N-67's wording.** N-67 asks each of
Tenant A, Tenant B and platform scope to assert its own scope on the line.
An admission refusal happens before any scope is admitted, so the line has
none to assert, and logging the asserted tenant would log the caller's
input. `TestTenantIsolationAnAdmissionFailureIsLoggedByCodeAlone`
(`test/editorial/admission_log_test.go`) instead drives the real client
against a real far side for each fixture — Tenant A against a 503, Tenant B
against an answer naming Tenant A, the platform path against an answer naming
the magic tenant `global` — and asserts the stable code and detail are on the
line while neither tenant's id, `global`, the subject, the far side's URL or
its text is. `TestAnUnreachableAdmissionIsLoggedByCodeAlone` does the same
for a far side that is not there. Both fail on the code at `5de2786` and
pass on this change.

### Not done and why

| # | Item | Reason |
| --- | --- | --- |
| N-67 | Acquisition's raw item store, Tenant Management's `ErrUnscoped`, confirming CPO Intelligence's `mappingErr` path, the `KeyError` decision, and HJ-20's and HJ-26's assertions | Still open. N-67 delivers one pull request per bounded context, and this one is Content's admission client only. Content's other outbound constructions (`integration.go`, `outbox.go`, `readings.go`) were not traced to the port boundary here |

### Verification performed

`go test ./internal/content/... ./test/editorial/...`, with the new tests also
run against the unchanged adapter to confirm they fail there. `make verify`,
and `python3 scripts/verify_artifacts.py --write-manifest` was run **last**.

## 2026-10-07 — N-67, step 2: Acquisition's raw item store fails in its own words

The raw item store returned `fmt.Errorf` over filesystem errors. When the
collect use case could not store a body, the log read
`acquisition_refused: storing a collected body <- *fmt.wrapError <- *fs.PathError <- syscall.Errno`.
That line could not tell a full disk from a missing partition, an unreadable
stored object or a hash mismatch. The store's own hash-mismatch sentinel was
`errors.New`, so it rendered as `*errors.errorString`.

| # | Action | Result |
| --- | --- | --- |
| RS-1 | **`application.RawItemStoreError`, declared beside the port** | `RawItemStore` is Acquisition's own port, so its error follows `FetchError` in the same package, as N-67's default shape asks. The type has a `Reason` from a closed set of five (`raw_item_unsafe_identifier`, `_write_failed`, `_read_failed`, `_unreadable`, `_hash_mismatch`) with a fixed `Detail`. `Is` matches on the reason |
| RS-2 | **Every failure of `FileRawItemStore` past the scope check returns one** | Making the partition, writing and committing a body are `raw_item_write_failed`. Reading is `raw_item_read_failed`. An object that does not decode, or carries no usable hash, is `raw_item_unreadable`. The filesystem's error stays the cause and renders by type only: its text is the path, which names the tenant and the raw item. `ErrRawItemHashMismatch` and `ErrUnsafeIdentifier` keep their names and become typed values, and every `errors.Is` against them still holds |
| RS-3 | **Acquisition's `typedCause` names it** | The same refusal now logs `acquisition_refused: storing a collected body <- raw_item_write_failed: the body could not be written to the raw item store <- *fs.PathError <- syscall.Errno`. The new `causeFor` case was run without the hook and fails, so the rendering is proven by the test and not assumed |
| RS-4 | Fixtures | `TestRawItemStoreNamesEachFailure` drives each reason through a real filesystem failure. It uses structural failures (a file where the tenant's directory belongs, a directory where the body belongs) rather than permission bits, so the result does not depend on the user the test runs as. `TestTenantIsolationRawItemStoreFailuresStayInTheirPartition` covers the scopes: a failure in Tenant A's partition names neither tenant and leaves Tenant B's writes and reads untouched, and the platform scope is refused as an unscoped key before the store is asked |

### What this does not change

`NewFileRawItemStore`'s start-up errors stay untyped, as Content's
`NewHTTPAdmission`'s did in step 1. `ErrUnscoped` stays a `KeyError`, which is
the separate `KeyError` decision in N-67's scope. `FetchError` is still not
named by Acquisition's `typedCause`. The collect use case already writes the
fetch reason into its own refusal's detail, so the log line names it, and this
step does not widen into it. Response bodies and statuses are unchanged.

### Not done and why

| # | Item | Reason |
| --- | --- | --- |
| N-67 | Typed errors from outbound adapters | **Open.** Step 1, Content's admission client, merged as COPUR/daily-ev-news-serverless-go#72. This entry is step 2. Remaining: Tenant Management's `ErrUnscoped`, confirming CPO Intelligence's `mappingErr` path, and the `KeyError` decision |

### Verification performed

`go test -race` on `./internal/acquisition/...`. The new `causeFor` case was
run against the hook without the new type and failed, then passed with it.
Then `make verify-fast`, `python3 scripts/verify_artifacts.py
--write-manifest` **last**, and `make verify`.

## 2026-10-07 — N-67, step 3: Tenant Management's store refusals have reasons

N-67's inventory at `cc45d03` counted three untyped constructions in Tenant
Management's outbound adapter, and named `ErrUnscoped`. Since DKP-20 moved the
store onto `memtable`, the adapter holds nine: `ErrUnscoped` and seven more
sentinels of the same shape (`errPlatformScope`, `errUnkeyable`,
`errKeyNotBuilt`, `errStoredRecord`, `errRecordScope`, `errNoReservation` and
`errInventoryEntry`), plus an inline `errors.New` for a blank allowlist
entry. Each rendered as `*errors.errorString`. A 500 from Tenant Management
therefore logged `internal_error` with no way to tell a forgotten scope from a
corrupt record or a missing never-reuse reservation. This step types all of
them, because typing `ErrUnscoped` alone would have left its siblings exactly
as broken.

| # | Action | Result |
| --- | --- | --- |
| TS-1 | **`application.StoreError`, declared beside the repositories** | The ports are Tenant Management's own (`admission.go` and the provisioning, termination and administration stores), so the error is too, as in step 2. It has a `Reason` from a closed set of nine, prefixed `tenantmanagement_store_`, with a fixed `Detail`, and `Is` matches on the reason. It is deliberately not an `application.Error`: `statusFor` maps several of those to caller statuses, and every store refusal is a defect on this side that must stay `internal_error` |
| TS-2 | **Every sentinel keeps its name and becomes a typed value** | Every `errors.Is` against them in the adapter and its tests still holds. The existing Tenant Management suite, the `TestTenantIsolation…` tests included, passes unchanged. HTTP statuses and response bodies are unchanged |
| TS-3 | **Tenant Management's `typedCause` names it** | A store refusal now logs, for example, `tenantmanagement_store_platform_scope: the platform scope has no tenant partition`. `TestAStoreRefusalIsLoggedByReason` fails with the hook's new case removed and passes with it, and asserts the status stays 500 `internal_error` |
| TS-4 | **A check, not a reminder** | Untyped outbound errors in this adapter grew from three to nine between N-67's inventory and this step. Under the repeated-failure rule, `TestNoUntypedErrorIsConstructedInThisAdapter` parses the package's non-test files and fails on any `errors.New` or `fmt.Errorf`. It was shown to fail on a planted `errors.New`. It covers this adapter only; N-67's closing decision on an `archcheck` rule is unchanged |
| TS-5 | Fixtures | `TestTenantIsolationStoreRefusalsNameNoTenant`: Tenant A's and Tenant B's scopes pass the scope check. A blank allowlist entry under either tenant is refused with the same reason and the same detail. The platform scope and the unset scope are refused by reason, and no detail carries either tenant's id or subject. `TestEveryStoreRefusalHasItsReason` maps each sentinel to its reason |

### What this does not change

`tenantKeyError` and `platformKeyError` still pass a `keygrammar` error through
unchanged when it is none of the three they translate. That error is
`keygrammar`'s own type and part of the `KeyError` decision that N-67 still
holds open.

### Not done and why

| # | Item | Reason |
| --- | --- | --- |
| N-67 | Typed errors from outbound adapters | **Open.** Step 1 (Content's admission client) merged as COPUR/daily-ev-news-serverless-go#72, step 2 (Acquisition's raw item store) is in review as COPUR/daily-ev-news-serverless-go#76, and this entry is step 3. Remaining: confirming CPO Intelligence's `mappingErr` path, and the `KeyError` decision |

### Verification performed

`go test -race ./internal/tenantmanagement/...`. The rendering case was run
without the hook and failed, and the source guard was run against a planted
`errors.New` and failed; both then passed. Then `make verify-fast`, `python3
scripts/verify_artifacts.py --write-manifest` **last**, and `make verify`.

## 2026-10-07 — N-67, step 4: CPO Intelligence's `mappingErr` path, confirmed and not changed

N-67 listed CPO Intelligence's nine `errors.New` constructions in
`adapters/outbound/dto.go` as "probably already typed at the port; to be
confirmed rather than assumed". This entry is that confirmation, read on
`main` at `0c450fb`. No code changes.

| # | Finding | Evidence |
| --- | --- | --- |
| CM-1 | **The EPDK client has no caller, so none of its errors reaches a log line** | Nothing outside `internal/cpointelligence/adapters/outbound` imports the package: no `cmd/`, no application port implemented by it, no test harness. `test/localconsole/stage_cpo.go` records that the console must not call it. The context's ports (`PlatformStationReader`, `TenantWatchReader`) are store readers, not this client |
| CM-2 | **At its own boundary every failure is already typed** | The nine sentinels in `positiveInt`, `parseDecimalScaled` (reached through `scaledInt`) and `parseTime` never leave the adapter bare: every caller wraps them. `mappingErr`, `schemaErr` and the transport paths wrap each in the client's `Error`, with a closed `Kind` (schema, mapping, request, transport), a field name and, for transport, an `httpclient.Class` |
| CM-3 | **`mappingErr` copies its cause's text into `Detail`, and today that text is constant** | Its causes are those sentinels and CPO domain errors, whose details are all literals (`domain/errors.go`, `invalid(code, field, detail)` called with constants). `dto.go` calls no shared-kernel constructor whose detail interpolates a value. No upstream value can reach `Detail` on any current path |

### What this leaves for the future, and why it is recorded here

`Error` is declared in `adapters/outbound`, and an inbound adapter may not
import an outbound one. When a worker wires this client behind an
application port, that port must declare its own error, as Acquisition's
`FetchError` does, and the client must return it. Otherwise the log line
would read `*outbound.Error`, a type name with no kind or field. That is
a condition on the wiring change, not work for an unwired adapter. The same
change should stop `mappingErr` deriving `Detail` from its cause, because a
future cause need not be constant.

### Not done and why

| # | Item | Reason |
| --- | --- | --- |
| N-67 | Typed errors from outbound adapters | **Open.** Step 1 merged as COPUR/daily-ev-news-serverless-go#72, and steps 2 and 3 are in review as COPUR/daily-ev-news-serverless-go#76 and #77. This entry closes the CPO Intelligence item without a code change, on CM-1..CM-3 and the wiring condition above. Remaining: the `KeyError` decision |

### Verification performed

`grep` over the repository for importers of the package, and reading
`client.go`, `dto.go` and `domain/errors.go` at `0c450fb`. No code
changed. `python3 scripts/verify_artifacts.py --write-manifest` was run
**last**.

## 2026-10-07 — N-67, step 5a: the `KeyError` decision, and `httpjson.Coded`

N-67's last item was what to do about `KeyError`. Six contexts (Acquisition,
Catalog, Content, Dedup, Newsletter and Workflow Operations) each declare one
in `adapters/outbound`, with a stable code in its `Error()` text (for example
`acquisition_key_unscoped`) and a detail written as a literal at each of
about 290 construction sites. No inbound adapter's `typedCause` names it, so
a key refusal logs as `*outbound.KeyError`.

A one-line case in each context's `typedCause` was considered first and is
not possible. An inbound adapter may not import an outbound one
(`architecture-boundaries.json`, `adapters/inbound`), so the hook cannot name
the type. The same wall is what step 4 recorded for CPO Intelligence's
`outbound.Error`.

| # | Decision or action | Result |
| --- | --- | --- |
| KD-1 | **The owner chose a platform interface** | The options were the interface, moving each `KeyError` into its context's application layer (the step 2 and step 3 shape, about 290 sites over six pull requests), or accepting `*outbound.KeyError` and closing N-67. The interface was chosen: the smallest change that gives every such error its code and detail, and the one that also serves CPO Intelligence's client when it is wired |
| KD-2 | **`httpjson.Coded`: `CauseCode()` and `CauseDetail()`** | `Cause` renders an error that implements it as `code: detail`, after a context's own hook and the concrete platform types, and renders its cause by the same rules. Implementing it is the promise a `Typed` hook makes: a stable code, and a detail written in this repository from constants. The method names avoid colliding with the `Code` and `Detail` fields the existing typed errors carry |
| KD-3 | **The standard is written down first** | Development plan §7.4 now says that an error an inbound adapter's `typedCause` cannot name implements `httpjson.Coded` |
| KD-4 | Tests | Three `Cause` cases: a coded error renders its code and detail and never its `Error()`; a coded error under a wrap renders its cause by type; a context's hook wins over `Coded` for the same error. The first two were run without the new `case Coded:` and failed, rendering `*httpjson.coded` |
| KD-5 | **`keygrammar.Error` implements `Coded` too** | A probe of each context's key builders under Tenant A, Tenant B, the platform scope and no scope found that Acquisition's, Catalog's and Newsletter's builders refuse with `keygrammar.Error` itself (`key_scope_wrong`, `key_scope_missing`), not their `KeyError`. That type is no hook's to name either, so it would have stayed `*keygrammar.Error` after every context's `KeyError` was done. Its `Detail` is already documented as never containing the rejected input; every constructor builds it from constants and fixed labels. A fourth `Cause` case pins it, and the compile-time assertion lives in `httpjson`'s test so `keygrammar` imports nothing new |

### What this does not change

No `KeyError` implements the interface yet, so no log line changes in this
pull request. Each context's `KeyError` gains the two methods in its own
pull request, under the one-context-per-change rule, with a `causeFor` case
proving its line. Step 1 (COPUR/daily-ev-news-serverless-go#72) reports through
Content's own `application.Error`, which Content's `typedCause` hook already
names, so it needs no `Coded` method.

### Not done and why

| # | Item | Reason |
| --- | --- | --- |
| N-67 | Typed errors from outbound adapters | **Open.** Step 1 merged as COPUR/daily-ev-news-serverless-go#72, and steps 2 to 4 are in review as COPUR/daily-ev-news-serverless-go#76, #77 and #78. The `KeyError` decision is made (KD-1). Remaining: one pull request per context making its `KeyError` implement `httpjson.Coded`, for Acquisition, Catalog, Content, Dedup, Newsletter and Workflow Operations |

### Verification performed

`go test -race ./internal/platform/httpjson/`, with the new cases run without
the `case Coded:` branch first. Then `make verify-fast`, `python3
scripts/verify_artifacts.py --write-manifest` **last**, and `make verify`.

## 2026-10-07 — N-67, step 5b (Acquisition): `KeyError` implements `httpjson.Coded`

| # | Action | Result |
| --- | --- | --- |
| KE-1 | **Acquisition's `KeyError` gains `CauseCode()` and `CauseDetail()`** | The code is `acquisition_key_unscoped`, the one its `Error()` leads with. The detail is written at each construction site from constants, which an AST scan of the package's non-test files confirmed. A key refusal now logs as `acquisition_key_unscoped: <detail>` instead of `*outbound.KeyError`. `TestAKeyRefusalIsLoggedByCodeAndDetail` pins that line, and the compile-time assertion `var _ httpjson.Coded = (*outbound.KeyError)(nil)` sits in the test, so the adapter imports nothing new. `TestTenantIsolationKeyRefusalsAreLoggedByCodeAndNameNoTenant` covers the scopes: Tenant A and Tenant B each get their own key, and the platform scope and no scope are refused with a line that leads with `key_scope_wrong` or `key_scope_missing` and names neither tenant |

### Verification performed

On COPUR/daily-ev-news-serverless-go#79's branch, which this builds on:
`go test -race` on the package, `make verify-fast`, `python3
scripts/verify_artifacts.py --write-manifest` **last**, and `make verify`.

## 2026-10-07 — N-67, step 5b (Dedup): `KeyError` implements `httpjson.Coded`

| # | Action | Result |
| --- | --- | --- |
| KE-4 | **Dedup's `KeyError` gains `CauseCode()` and `CauseDetail()`** | The code is `dedup_key_unscoped`, the one its `Error()` leads with. The detail is written at each construction site from constants, which an AST scan of the package's non-test files confirmed; `keyError` appends `keygrammar`'s own detail, which is built from constants and fixed labels. A key refusal now logs as `dedup_key_unscoped: <detail>` instead of `*outbound.KeyError`. `TestAKeyRefusalIsLoggedByCodeAndDetail` pins that line, and the compile-time assertion `var _ httpjson.Coded = (*outbound.KeyError)(nil)` sits in the test, so the adapter imports nothing new. `TestTenantIsolationKeyRefusalsAreLoggedByCodeAndNameNoTenant` covers the scopes: Tenant A and Tenant B each get their own key, and the platform scope and no scope are refused with a line that leads with `dedup_key_unscoped` or `dedup_key_unscoped` and names neither tenant |

### Verification performed

On COPUR/daily-ev-news-serverless-go#79's branch, which this builds on:
`go test -race` on the package, `make verify-fast`, `python3
scripts/verify_artifacts.py --write-manifest` **last**, and `make verify`.

## 2026-10-07 — N-67, step 5b (Catalog): `KeyError` implements `httpjson.Coded`

| # | Action | Result |
| --- | --- | --- |
| KE-2 | **Catalog's `KeyError` gains `CauseCode()` and `CauseDetail()`** | The code is `catalog_key_unscoped`, the one its `Error()` leads with. The detail is written at each construction site from constants, which an AST scan of the package's non-test files confirmed. A key refusal now logs as `catalog_key_unscoped: <detail>` instead of `*outbound.KeyError`. `TestAKeyRefusalIsLoggedByCodeAndDetail` pins that line, and the compile-time assertion `var _ httpjson.Coded = (*outbound.KeyError)(nil)` sits in the test, so the adapter imports nothing new. `TestTenantIsolationKeyRefusalsAreLoggedByCodeAndNameNoTenant` covers the scopes: Tenant A and Tenant B each get their own key, and the platform scope and no scope are refused with a line that leads with `key_scope_wrong` or `key_scope_missing` and names neither tenant |

### Verification performed

On COPUR/daily-ev-news-serverless-go#79's branch, which this builds on:
`go test -race` on the package, `make verify-fast`, `python3
scripts/verify_artifacts.py --write-manifest` **last**, and `make verify`.

## 2026-10-07 — N-67, step 5b (Content): `KeyError` implements `httpjson.Coded`

| # | Action | Result |
| --- | --- | --- |
| KE-3 | **Content's `KeyError` gains `CauseCode()` and `CauseDetail()`** | The code is `editorial_key_unscoped`, the one its `Error()` leads with. The detail is written at each construction site from constants, which an AST scan of the package's non-test files confirmed. A key refusal now logs as `editorial_key_unscoped: <detail>` instead of `*outbound.KeyError`. `TestAKeyRefusalIsLoggedByCodeAndDetail` pins that line, and the compile-time assertion `var _ httpjson.Coded = (*outbound.KeyError)(nil)` sits in the test, so the adapter imports nothing new. `TestTenantIsolationKeyRefusalsAreLoggedByCodeAndNameNoTenant` covers the scopes: Tenant A and Tenant B each get their own key, and the platform scope and no scope are refused with a line that leads with `editorial_key_unscoped` or `editorial_key_unscoped` and names neither tenant |

### Verification performed

On COPUR/daily-ev-news-serverless-go#79's branch, which this builds on:
`go test -race` on the package, `make verify-fast`, `python3
scripts/verify_artifacts.py --write-manifest` **last**, and `make verify`.

## 2026-10-07 — N-67, step 5b (Newsletter): `KeyError` implements `httpjson.Coded`

| # | Action | Result |
| --- | --- | --- |
| KE-5 | **Newsletter's `KeyError` gains `CauseCode()` and `CauseDetail()`** | The code is `newsletter_key_unscoped`, the one its `Error()` leads with. The detail is written at each construction site from constants, which an AST scan of the package's non-test files confirmed. A key refusal now logs as `newsletter_key_unscoped: <detail>` instead of `*outbound.KeyError`. `TestAKeyRefusalIsLoggedByCodeAndDetail` pins that line, and the compile-time assertion `var _ httpjson.Coded = (*outbound.KeyError)(nil)` sits in the test, so the adapter imports nothing new. `TestTenantIsolationKeyRefusalsAreLoggedByCodeAndNameNoTenant` covers the scopes: Tenant A and Tenant B each get their own key, and the platform scope and no scope are refused with a line that leads with `key_scope_wrong` or `key_scope_missing` and names neither tenant |

### Verification performed

On COPUR/daily-ev-news-serverless-go#79's branch, which this builds on:
`go test -race` on the package, `make verify-fast`, `python3
scripts/verify_artifacts.py --write-manifest` **last**, and `make verify`.

## 2026-10-07 — N-67, step 5b (Workflow Operations): `KeyError` implements `httpjson.Coded`

| # | Action | Result |
| --- | --- | --- |
| KE-6 | **Workflow Operations's `KeyError` gains `CauseCode()` and `CauseDetail()`** | The code is `workflow_key_unscoped`, the one its `Error()` leads with. The detail is written at each construction site from constants, which an AST scan of the package's non-test files confirmed. A key refusal now logs as `workflow_key_unscoped: <detail>` instead of `*outbound.KeyError`. `TestAKeyRefusalIsLoggedByCodeAndDetail` pins that line, and the compile-time assertion `var _ httpjson.Coded = (*outbound.KeyError)(nil)` sits in the test, so the adapter imports nothing new. `TestTenantIsolationKeyRefusalsAreLoggedByCodeAndNameNoTenant` covers the scopes: Tenant A and Tenant B each get their own key, and the platform scope and no scope are refused with a line that leads with `workflow_key_unscoped` or `workflow_key_unscoped` and names neither tenant |

### Verification performed

On COPUR/daily-ev-news-serverless-go#79's branch, which this builds on:
`go test -race` on the package, `make verify-fast`, `python3
scripts/verify_artifacts.py --write-manifest` **last**, and `make verify`.

## 2026-10-07 — N-61 closed: section 4's pipeline run follows ADR-0027

`DOMAIN_AND_INTEGRATION_ARCHITECTURE.md` section 4 still drew the pipeline
run as `accepted → running(stage) → completed` with `needs_review`, `failed →
recovering` and `cancelled`, under a note that ADR-0027 had superseded it.
None of those states exists in the code. The section now carries ADR-0027's
model: the ordered stage list `ACQUIRE → NORMALIZE → DEDUPLICATE → REVIEW →
ASSEMBLE`, the seven run states as a transition table copied from
`internal/workflowops/domain/state.go`, `STALLED` as the visible retry,
`ABANDONED` apart from `FAILED`, and the `pipeline:recover` grant. The note
that the section was stale is removed.

The table was read against the transition map in `state.go` at `305ade9`,
pair by pair. The code is unchanged, and the document now names that map as
the specification, as ADR-0027 decision 5 does.

### Not done and why

| # | Item | Reason |
| --- | --- | --- |
| — | The domain events' names | `internal/workflowops/domain/events.go` names its events `workflow.run.*.v1`, while section 7 and `contracts/events/envelope.go` name the integration events `pipeline.run.*.v1`. That may be the intended split between a domain event and its integration contract, or a drift. Deciding which is the Workflow operations owner's, and this change does not touch either name |

### Verification performed

`python3 scripts/verify_artifacts.py --write-manifest` was run **last**, then
`python3 scripts/verify_artifacts.py`.

## 2026-10-08 — The local console remembers across restarts

The owner asked for the console's session output and data to be kept, so
that `make run-local` comes back to them. The stores behind every stage are
in memory, so a restart, or the two-hour limit of a background process, lost
everything. Restoring a story meant typing it again.

**What changed.** With a data directory (which `make run-local` sets), the
console keeps a journal (`test/localconsole/journal.go`). It holds every
command a page sent that a route accepted, and every relay press, and it is
replayed before the first page is served:

- **Through the routes.** A replay never writes into a store, so admission,
  validation and refusals apply as the first time (ADR-0033).
- **Under a fresh credential.** Each command is re-sent under a credential
  minted for the subject who sent it. No credential is written down
  (ADR-0029).
- **At the recorded instant.** The clock is at the instant the command was
  first sent, one nanosecond further per read, so the order the stores keep
  at nanosecond precision survives.
- **Under the same identities.** The use cases are handed the identities they
  minted the first time.
- **Without reaching outside.** What a collection read and what a speech
  model rendered are kept beside the journal and handed back, so a replay
  never reads a source or calls a model again.

A journal this console cannot replay faithfully stops the start with the
reason; a route's refusal during replay is logged and the replay goes on.
`make run-local-reset` starts empty and deletes only a directory under
`build/`. The stage constructors now share one option type (an id generator,
the speech synthesizer, a connector wrapper), replacing the Review stage's own
option and the Acquire stage's never-used HTTP client options.

It is harness-only. No context, contract, route, store or identifier
changed. The journal is not an event store or evidence, lives under `build/`
and is never committed. ADR-0033 decision 4 stands: the console is a
developer harness, not the dashboard.

### Verification performed

Tests in `test/localconsole/journal_test.go`:

- **The story survives two restarts.** A console runs the business story, a
  second console over the same directory replays it to the same articles,
  issue, run memory and pending facts under the same identities, and a third
  start replays a command sent after the second.
- **Isolation.** `TestTenantIsolationAReplayRestoresEachTenantToItsOwn`
  replays Tenant A's collection and platform subscription and Tenant B's
  hand-drafted article each into its own tenant.
- **Refusals.** A replay is refused for an unknown operator, a page path, a
  source validation, a read, a relay press for the platform scope or a magic
  tenant, an unknown kind, and instants out of order or ahead of the clock.
- **Not remembered, not stopped.** A refused command is not remembered, and a
  refusal during replay does not stop it.
- **Torn and corrupt lines.** A torn last line is cut off; an unreadable line
  stops the start.
- **No outside calls.** The connector and the speech model are never called
  on replay, and their refusals replay as the same refusals.

The console suite passes three times under `-race`. `python3
scripts/verify_artifacts.py --write-manifest` was run **last**.

## 2026-10-10 — The agent harness routes work by model tier

The owner asked for the agent harness to be redesigned with specific models
for each kind of work, and for work to be planned so that it costs less.

**What was wrong.** Six of the eight agents in `.claude/agents/` said
`model: inherit` and two said `opus`. Every delegation therefore ran at the
calling session's model or at the deep tier. A reading-heavy inventory cost
what a design decision costs, and nothing in the repository said which work
belonged on which tier.

**What changed.**

- **Authority.** `docs/AGENT_HARNESS.md` is the authority for the three tiers,
  each named by its Claude Code family alias: clerk `haiku`, builder `sonnet`,
  deep `opus`. It carries the roster (every agent's tier and effort), the
  routing of task classes to tiers with each class's acceptance check, the
  batching rules and the brief order.
- **Constitution.** `main-constitution-project` gains §13 (tiers and spend), a
  re-test trigger for a tier or effort change, and a §10 note on the two
  agents that own no question.
- **Agents.** The data architect stays at the deep tier. The other seven
  existing agents move to the builder tier. Three agents are added: the
  project manager, which closes the gap `skillset-agent` §4.1 recorded; a Go
  implementer; and a repository clerk at the clerk tier.
- **Skills and pointers.** `pm-dispatch-and-serialize` routes each task by its
  class, gathers tasks into sized batches and records spend. `skillset-agent`
  §4.1 and `ev-multi-agent-ownership` point at the routing, and `AGENTS.md`
  points at the harness document.
- **Prices.** No price and no versioned model identifier is written into the
  repository. Prices are re-derived from the `claude-api` skill when a batch
  is planned.

**Enforcement.** `validate_agent_roster` in `scripts/verify_artifacts.py`
refuses an agent whose `model` or `effort` differs from its roster row, an
agent that says `inherit` or names a versioned model, an agent with no row,
and a row with no agent. It has eleven tests (`AgentRoster`). The break-it
test was run on the real tree: `ev-ux-researcher` was set back to `inherit`,
the verifier refused it, and the file was restored.

**Facts confirmed from Claude Code's documentation** by an agent pinned to
the clerk tier:

- The frontmatter keys are `model` and `effort`.
- An Agent call's own `model` and `effort` override the frontmatter.
- `CLAUDE_CODE_EFFORT_LEVEL` and `CLAUDE_CODE_SUBAGENT_MODEL_FORCE` override
  both.
- A fork runs on the calling session's model and ignores the roster.
- On Bedrock, Google Cloud and Foundry the aliases can resolve to models that
  take no effort setting.

That lookup is the first measured run under the new routing: 169,665 tokens,
25 tool calls and 416 s. The second was the backlog inventory behind the plan
that goes with this change, also on the clerk tier: 235,222 tokens, 49 tool
calls and 467 s. Both returned every fact with the command behind it.

### Not done and why

| # | Item | Reason |
| --- | --- | --- |
| — | **Re-test each re-tiered lane on its new tier** | Constitution §7 now requires the lane's known-bad eval case to run on the new tier before its result is trusted. Seven agents changed tier; none has been re-tested yet. This is the first batch of the plan that goes with this change. No N-number is allocated here; the project manager proposes one from `main` |
| — | **Budgets per size class** | The owner records them (`docs/AGENT_HARNESS.md` §6). Until then S and M batches proceed and report their spend, and L batches wait |

### Verification performed

`python3 -m unittest discover -s scripts -t scripts -p 'test_*.py'` passes,
including the eleven `AgentRoster` tests. `make verify` passes.
`python3 scripts/verify_artifacts.py --write-manifest` was run **last**.

## 2026-10-10 — Eleven open pull requests consolidated, and the owner's answers on batches and budgets

The owner asked for the open branches to be consolidated into one pull request
and answered the four decisions the harness plan put to them:

1. Merge the other session's eleven open pull requests into this branch: **yes**.
2. One pull request for this branch, carrying the console's memory, the
   harness and the consolidation: **one PR**.
3. Budgets per size class: **"All"**. This is the owner's go-ahead for S, M
   and L batches. No numeric limit was given and none is recorded here.
4. Batches 2 and 3 of the plan: **approved**.

**What was merged.** Each pull request was merged with a merge commit, at the
head it had when merged. Eight heads had moved since the plan, and each had
moved by fast-forward only (`git merge-base --is-ancestor`), so no history was
rewritten.

| PR | Step | Head | Merge commit |
| --- | --- | --- | --- |
| COPUR/daily-ev-news-serverless-go#76 | N-67 step 2: Acquisition's raw item store | `037520bdc` | `462439f` |
| COPUR/daily-ev-news-serverless-go#77 | N-67 step 3: Tenant Management's store refusals | `54c8b0a13` | `e19eb81` |
| COPUR/daily-ev-news-serverless-go#78 | N-67 step 4: CPO Intelligence's `mappingErr`, confirmed | `83095904e` | `b6d7d1d` |
| COPUR/daily-ev-news-serverless-go#79 | N-67 step 5a: `httpjson.Coded` | `f22d5a3a3` | `6ec4244` |
| COPUR/daily-ev-news-serverless-go#81 | N-67 step 5b: Acquisition | `5e84b81ef` | `dfe9120` |
| COPUR/daily-ev-news-serverless-go#82 | N-67 step 5b: Dedup | `6ee52ca19` | `ec818a1` |
| COPUR/daily-ev-news-serverless-go#83 | N-67 step 5b: Catalog | `8ebba1464` | `4dd2001` |
| COPUR/daily-ev-news-serverless-go#84 | N-67 step 5b: Content | `bc38af1a5` | `ef2bd6f` |
| COPUR/daily-ev-news-serverless-go#85 | N-67 step 5b: Newsletter | `36f86ec2b` | `184746a` |
| COPUR/daily-ev-news-serverless-go#86 | N-67 step 5b: Workflow Operations | `83244cd37` | `da96c2a` |
| COPUR/daily-ev-news-serverless-go#87 | N-61: section 4 follows ADR-0027 | `acefdbaa2` | `d5e4328` |

**How the conflicts were resolved.** Only `ARTIFACT_MANIFEST.sha256` and this
log conflicted.
- The manifest took this branch's side and was regenerated last, inside each
  merge commit.
- This log was merged entry by entry, from the base, ours and theirs versions
  that git keeps during a merge:
  - an entry only one side changed takes that side's text;
  - an incoming entry goes after the last entry dated on or before it;
  - nothing is dropped, and anything else stops for a person.
- That rule exists because the merge for #72 once dropped two entries, which
  #88 restored.
- After the eleventh merge, no heading from `main` or from any merged branch
  was missing, and the headings' dates never went backwards.

**Not merged.** Four pull requests were opened after the plan was put to the
owner, so they are outside the approved eleven.

- **COPUR/daily-ev-news-serverless-go#90** sets `model` and `effort` on every
  agent and adds the project-manager agent.
  - The owner closed #89 in its favour at 15:25 on 2026-10-10; this branch's
    harness was committed at 15:44.
  - It collides with this branch: both add `.claude/agents/ev-project-manager.md`.
  - They differ on two tiers. The application and technology architects run at
    `opus` in #90 and at `sonnet` here.
  - Merging it here went beyond the approved set, and this session's
    permission check refused it. The merge was aborted and nothing was
    changed. The owner decides.
- **#91** (draft, ADR-0037 for N-62), **#92** (draft, CI on a self-hosted
  runner) and **#93** (the pipeline worker's BOM comment) are left to their
  author.

**Budgets.** `docs/AGENT_HARNESS.md` §6 records a budget as a dated review-log
entry naming the size class and the limit; this is that entry.
- S, M and L batches have the owner's go-ahead.
- No numeric limit is recorded. Until the owner records one, no batch is over
  budget, and every batch still reports its spend here (§4 rule 8).

**Batches run under the harness.**

| Batch | Size | Run | Tier, effort | Tokens | Tool calls | Time | Check first time |
| --- | --- | --- | --- | --- | --- | --- | --- |
| 2, superseded branches | S | `ev-repo-clerk` inventory | `haiku`, `low` | 89,871 | 17 | 190 s | Passed, with one gap: its reading list was missing (below) |
| 3, N-items closed in practice | S | `ev-repo-clerk` inventory | `haiku`, `low` | 78,369 | 12 | 158 s | Passed. It found a flaw in the brief's class rule and reported it instead of choosing |
| 2 and 3, drafts | (shared, §4 rule 1) | `ev-project-manager` proposals from both inventories | `sonnet`, `medium` by its roster row; the agent reported `low`, and no override variable is set, so the effort is unverified | 87,986 | 23 | 199 s | Passed. Every proposal cites a log line, a commit, a pull request or a command |

**Lesson.** Batch 2's clerk ran with worktree isolation, which checked out
`main` rather than this branch. `docs/AGENT_HARNESS.md` exists only on this
branch, so the clerk could not read its own reading list. Batch 3's brief
pinned a commit and read every source with `git show <sha>:<path>`, and it
worked. `docs/AGENT_HARNESS.md` §5 now requires briefs to read at a pinned
commit.

**What the inventories found.** Every number below is re-derived by the
command in the clerk's report.
- **Branches (batch 2).** 48 refs: 15 belong to open pull requests, 29 to
  closed ones (many are a local and a remote copy of one branch), 2 add
  nothing to `main`, and 2 are local with no pull request. Nothing was
  deleted. Each deletion needs the owner's approval, branch by branch.
- **N-items (batch 3).** 67 numbers are used and N-29 is not.
  - Read with "a row with no status word is open", 5 have a recorded
    closure: N-40, N-46, N-48, N-49 and N-61. N-61's closure arrives with #87,
    in this branch.
  - 3 are candidates (N-14, N-52, N-67), and 59 are open.
  - Collisions go beyond those N-65 records: N-47..N-50 and N-67 also have
    more than one title.
  - No identifier was allocated or renumbered, and nothing was closed.

### Not done and why

| # | Item | Reason |
| --- | --- | --- |
| — | **#90 against this branch's harness** | The owner's decision. The two disagree on the application and technology architects' tiers, and both add the project-manager agent; only one can merge as written |
| — | **Branch deletions and N-item closures** | The project manager drafted them from the two inventories, and they went to the owner. They are 22 branch deletions and one branch held until #90 is decided, and closures for N-10 (Content only), N-11 (the development half), the second N-20 and the second N-52. N-67 is not closable yet. HJ-20's and HJ-26's assertions are unchanged, and the guardrail decision it asks for at closure is not recorded. The drafts also found "Closing" entries for N-37, N-39, N-47, N-50 and N-51, which the register does not count as closed (N-65). The owner approves each item, and nothing is recorded as closed here until accepted |
| — | **Re-test each re-tiered lane** | Batch 5. The owner's go-ahead now covers it; it has not run |

### Verification performed

After each merge: `python3 scripts/verify_artifacts.py --write-manifest`, then
the verifier without the flag, then `go build ./...`. After the eleventh, the
heading and date checks described above. `make verify` was run once, on the
final tree.

## 2026-10-10 — The pull-request checks can run on a runner the owner owns

Since 09:28 UTC today GitHub has refused every job in this private
repository: "The job was not started because recent account payments have
failed or your spending limit needs to be increased." The checks draw on the
account's included Actions minutes, and one push costs about seven billable
minutes (`go-quality` about five, `artifact-integrity` about sixteen seconds,
each job rounded up to a whole minute). The owner declined to pay. Of four
options (fewer runs, a public repository, a runner on the owner's own
computer, local checks only) they chose a self-hosted runner on their Mac,
run as a separate standard user that holds no credential.

**The change.** Both jobs run on `${{ vars.CI_RUNNER || 'ubuntu-24.04' }}`.
The default is unchanged. Setting the repository variable `CI_RUNNER` to
`self-hosted` moves both jobs, and clearing it moves them back without a pull
request. Every other line of both workflows is byte-identical, so the
checks, `contents: read`, the pinned actions, `persist-credentials: false`
and the diagram-freeze step are untouched. `docs/LOCAL_DEVELOPMENT.md` gains
the setup and the reason the runner is its own user: it executes
pull-request code, agent-written code included, before review. ADR-0008
decision 1 (Proposed) already allows no static credential in a runner image.

**The approval.** The agent's permission check refused the first attempt at
this edit as a security weakening, because the instruction came from another
agent, and it was not retried by another route. The owner then approved it
on a decision card that named the risk ("Approve running every PR's checks,
agent-written code included, on your Mac?"), choosing the separate-user
option.

**Not proven yet.** `make verify` has not run on macOS arm64 in CI, because
no runner exists until the owner registers one. Nothing in the Makefile or
`scripts/` uses a GNU-only flag, and `vermin` puts the scripts' minimum
Python at 3.9, the version the Xcode command line tools ship, but the first
run on the Mac is the evidence. Nor is it known whether GitHub dispatches
self-hosted jobs while it refuses hosted ones for billing. GitHub announced
a per-minute charge for self-hosted runners on private repositories in
December 2025 and then postponed it, and its current documentation is
outside this environment's network policy.

### Verification performed

`make verify`, and `python3 scripts/verify_artifacts.py --write-manifest` was
run **last**.

## 2026-10-10 — `cmd/pipeline-worker` already has its bill-of-materials row

The composition root carried `TODO(Technology seat): this deployable has no
bill-of-materials component`. That was never true. The pull request that added
the deployable (#35) added FN-WRK-31 `pipeline-worker` to
`BILL_OF_MATERIALS.md` in the same commit. The row records the function, its
execution role and its requirement IDs (USR-DDD-001, DDD-001..004,
TEN-001..004), and `tracecheck` maps `cmd/pipeline-worker` to it
(NFR-MNT-003). The TODO had been the repository's only one since.

| ID | Finding | Change |
| --- | --- | --- |
| PW-1 | A TODO claimed a missing BOM row that exists | The comment now names FN-WRK-31 and what the row records. No code changes |
| PW-2 | The pre-G0 exception's scope paragraph in `docs/gates/G0.md` names only `cmd/content-editorial-api` (FN-API-16), "as of 2026-09-14". FN-WRK-31 arrived on 2026-09-22 and is not listed | Not changed here. A gate record changes only by CODEOWNER-approved pull request, so this is left for the record's owners. The exception's rule already admits a `cmd/` deployable whose BOM ID, execution role and requirement IDs are recorded, and FN-WRK-31 records them |

`python3 scripts/verify_artifacts.py --write-manifest` was run **last**.

## 2026-10-11 — The pull-request checks run on the owner's runner, never on billed minutes

The owner, on 2026-10-11: "I do not want you to use CI billing, solve it on
local premise."

**Why the checks stopped.** GitHub has refused every job in this private
repository since 09:28 UTC on 2026-10-10; the last successful run was on
2026-10-08. Its annotation on each refused job reads: "The job was not
started because recent account payments have failed or your spending limit
needs to be increased." A refused job ends in about two seconds, with
`runner_id: 0` and no steps. Branch protection on `main` requires
`artifact-integrity`, so no pull request can pass, including
COPUR/daily-ev-news-serverless-go#94.

**The change.** It is ported from COPUR/daily-ev-news-serverless-go#92 (a
draft from another session), with one difference: the default.
- Both jobs run on `${{ vars.CI_RUNNER || 'self-hosted' }}`.
  - #92 kept `ubuntu-24.04` as the default, so a hosted runner was still
    requested until someone set the variable.
  - Here the default is the owner's runner. No job asks for billed minutes
    unless the owner names a hosted runner in `CI_RUNNER`.
- Every other line of both workflows is unchanged, including:
  - the job names, so the required `artifact-integrity` check keeps its name;
  - `contents: read`, the pinned actions and `persist-credentials: false`;
  - the diagram-freeze step.
- `docs/LOCAL_DEVELOPMENT.md` gains #92's setup for a runner on the owner's
  Mac. The runner runs as its own standard user and holds no credential.
  #92's last step, setting the variable, is dropped: the new default makes
  it unnecessary.

**Not proven yet.**
- **No runner is registered.** Only the owner can register one, from the
  repository's settings, and the registration token never passes through an
  agent. Until then the checks wait in the queue instead of failing. A job
  that no runner takes within 24 hours fails.
- **macOS has not run the checks.** `make verify` has not yet run on macOS
  arm64 in CI; the first run on the Mac is that evidence. #92 found no
  GNU-only flag in the Makefile or `scripts/`, and the scripts need at least
  Python 3.9.
- **Dispatch under a billing lock.** Nothing read here says whether GitHub
  dispatches self-hosted jobs while the account's payments are failing.
- **The postponed charge.** Self-hosted runner minutes are free today. In
  December 2025 GitHub announced a per-minute platform charge for
  self-hosted runners on private repositories. It postponed the charge
  without cancelling it. This comes from secondary sources read on
  2026-10-11; GitHub's own changelog was not read.

**#92.** It changed the same two lines with the other default, and it merged
into `main` first, as `cc58e7f`. Merging `main` into this branch kept the
self-hosted default and this setup section. `main` gets both when
COPUR/daily-ev-news-serverless-go#94 merges.

### Verification performed

- `python3 scripts/verify_artifacts.py`. Its workflow rules check for
  read-only `contents`, no `pull_request_target`, no OIDC or write
  permission, and pinned actions.
- The Python script tests, then `make verify`.
- `python3 scripts/verify_artifacts.py --write-manifest`, run **last**.

## 2026-10-11 — The first checks ran on the owner's runner

The owner registered a self-hosted runner on their Mac. The checks queued on
COPUR/daily-ev-news-serverless-go#94 at `3c6b38a` ran on it after waiting about
37 minutes:

| Check | Result | Ran (UTC) | Time |
| --- | --- | --- | --- |
| `artifact-integrity` | success | 02:21:01 to 02:21:21 | 20 s |
| `go-quality` (`make verify`) | success | 02:21:24 to 02:27:03 | 5 min 39 s |

This settles three of the four items the previous entry left unproven:

- **A runner exists**, and it picked up jobs that had waited in the queue.
- **GitHub dispatches self-hosted jobs** while it refuses hosted ones for the
  account's billing.
- **The checks pass on macOS arm64.** `make verify` passes there in full:
  race tests, fuzz targets, the tenant-isolation gate and the `linux/arm64`
  cross-compile. The PlantUML proposal syntax gate also ran, because
  `scripts/verify_proposed_plantuml.sh` exits with an error when Java is
  missing and the step succeeded.

The fourth item is unchanged: GitHub's postponed platform charge for
self-hosted minutes.

### Verification performed

The results above are GitHub's own, for every job and step on `3c6b38a`, from
`gh api repos/COPUR/daily-ev-news-serverless-go/actions/runs?head_sha=3c6b38a34ffac65eaf0cdb8fa3bceb88d5bda968`
and each run's `jobs`. `python3 scripts/verify_artifacts.py --write-manifest`
was run **last**.

## 2026-10-24 — Batch 6: a known-bad eval case for each ev- skill

The owner approved every batch size on 2026-10-10. This is batch 6 of the plan
that followed the harness redesign: each of the twelve `ev-` skills gets the
known-bad eval case that `how-to-learn-and-develop-skills` §4.2 asks for. The
other five cases per skill (known good, no data, stale data, partial failure,
re-run) are not written. This branch restarts from `main`, which carries the squash-merge of
COPUR/daily-ev-news-serverless-go#94 (`c7acde9`). The owner chose that merge on
2026-10-11 ("Merge #94, then continue"). It was made on this date, once its
checks had passed on the owner's runner at `0abdf95`.

**What was added.** Case id 2 in each `.claude/skills/ev-*/evals/evals.json`.
Each prompt is a realistic request that plants the failure the skill exists to
catch. Each expected output names the behaviour that must appear and the
behaviour that must not, and cites the sentence of that skill's `SKILL.md` that
rules the failure out. The failures are: a tenant taken from a request body,
a magic `global` tenant, `exactly once` delivery, a sign-off that defers
encryption, an ADR marked accepted by its author, a four-service split on one
shared `Article` type, a test-only module added without an inventory entry, an
`archcheck` allowlist, branch-derived identifiers, an in-place correction to a
published article, and a legacy CPO `tenantId` mapped onto `TenantId`.

**Checked before writing.** Each quoted sentence was searched for in its
`SKILL.md` at `main` with line breaks normalised. All twelve are present. The
skill text is hard-wrapped, so a quote can break across lines.

**What is not yet shown.** A known-bad case is evidence only once a run shows
the skill catching its failure (`how-to-learn-and-develop-skills` §4.1, the
break-it test). None of the twelve has been run against an agent. Until a run
does, each case is a proposal.

**Re-test.** `docs/AGENT_HARNESS.md` §7 asks that a lane's known-bad case run on
its tier before the lane's result is trusted. These cases are the input to that
run. The run itself is not done, so no lane is yet re-tested on its tier.

**Spend** (`docs/AGENT_HARNESS.md` §4 rule 8).

| Run | Tier, effort | Tokens | Tool calls | Time | Check first time |
| --- | --- | --- | --- | --- | --- |
| Known-bad cases for the twelve skills (`ev-test-engineer`) | builder tier, `high` per its roster row; the applied effort was not checked | 99,100 | 14 | 185 s | Passed: twelve keys, twelve distinct prompts, every value with its four fields, no model identifier or price. Each anchor was then checked by a search of the skill text |

The run's tier and effort come from the roster row. No effort-override
variable was checked in this run, so the effort it actually used is unverified.

### Verification performed

- The twelve case files parse, each holds ids 1 and 2, and each new case has a
  `files` list.
- Nine of the files are one-line JSON. Each changed by one line, so their diffs
  show one line removed and one added. The other three are indented, and
  their diffs only add lines.
- `python3 -m unittest discover -s scripts -t scripts -p 'test_*.py'` passes.
- `python3 scripts/verify_artifacts.py --write-manifest` was run **last**, and
  `python3 scripts/verify_artifacts.py` passes after it.
