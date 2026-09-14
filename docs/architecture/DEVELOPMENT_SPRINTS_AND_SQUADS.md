# Development Sprints and Traceable Squads

Status: Proposed delivery instrument; it schedules no date, authorizes no
resource and moves no gate. Milestones, work packages, gates and workstreams
are taken from `IMPLEMENTATION_PROJECT_PLAN.md`, `IMPLEMENTATION_ROADMAP.md`
and `DEVELOPMENT_PLAN.md` and are not restated as new identifiers

Last reviewed: 2026-09-10

## 1. The tension you should read first

The roadmap defines **six workstreams** (S1..S6) with distinct ownership. The
project plan sizes the programme at **one cross-functional team**:

> "One cross-functional delivery team … two to four Go engineers, one
> platform/SRE engineer, shared security, data, QA, product, and
> editorial/CPO domain owners."

Six streams and one team is not a contradiction — the roadmap says explicitly
that "one person may hold more than one stream" — but it does mean **a squad
here is a role assignment, not a headcount**. This document defines squads so
that (a) every work package has one accountable owner today, at current
capacity, and (b) if the organisation funds more people, the split is already
drawn along boundaries that do not collide.

Reading it any other way produces the failure this programme has already had
once: two groups working the same artefact in parallel with no serialization
point, and a contract that diverged on 69 of 129 endpoints.

## 2. What a sprint is here

A sprint is **two weeks** and its output is **gate evidence**, not merged code.
That follows P-03 and the roadmap's own rule: "a gate is not passed by merged
code but by accepted evidence."

| Element | Rule |
| --- | --- |
| Cadence | Two weeks, fixed. Milestones span whole sprints; a milestone never ends mid-sprint |
| Entry | The definition of ready in `DEVELOPMENT_PLAN.md` §9.1 — requirement, NFR and principle IDs named with an accountable owner; contexts, aggregates and authority written down; fixtures specified including Tenant A / Tenant B / Platform negatives; gate and ADR dependencies satisfied or waived by ADR |
| Exit | The definition of done in `IMPLEMENTATION_PROJECT_PLAN.md` §8 (12 items) as made concrete in `DEVELOPMENT_PLAN.md` §9.2 (8 items). Both are reused verbatim; this document adds none of its own |
| Reporting | Gate evidence accepted, never percentage complete or calendar burn-down |
| Estimates | Elapsed engineering ranges from the project plan, converted to sprint counts. They are ranges, not dates, and external identity, EPDK, provider access, security review and AWS account work extend them |

**The governance backstop applies to every sprint** and is quoted from the
project plan and roadmap unchanged:

> "No schedule pressure changes an authority, security, recovery, or
> irreversible publication gate without an explicit, owned risk acceptance
> recorded in the RAID register."

## 3. Sprint map

Sprint counts are derived from the project plan's elapsed ranges at two weeks
per sprint. **M7A has no published range** — the roadmap states "Estimates are
deliberately absent" and the project plan does not contain M7A at all — so it
is sized against M6 as a planning placeholder and marked accordingly.

| Sprint | Milestone | Work packages | Exit evidence | Gate |
| --- | --- | --- | --- | --- |
| S01–S02 | M0 *(2–4 weeks)* | WP-0.0 close-out, WP-0.1, WP-0.2, WP-0.3, WP-0.4, WP-0.5, WP-0.6, WP-0.7 | The twelve G0 rows in `docs/gates/G0.md`, all currently `Accepted: No` | **G0** |
| S03–S04 | M1 *(2–3 weeks)* | WP-1.1, WP-1.2, WP-1.3, WP-1.4, WP-1.5, WP-1.6 | Static Arm `bootstrap` runs; analyzer, contracts, OIDC, SAM, canary and rollback pass; `TenantId`/`DataScope` fitness and paired fixtures pass | **G1** |
| S05–S07 | M2 *(3–5 weeks)* | WP-2.1, WP-2.2, WP-2.3, WP-2.4, WP-2.5, WP-2.5A, WP-2.6, WP-2.7, WP-2.8 | One scoped effect under duplicate and crash; tenant-bound auth; fair queues and admission; safety lanes; tenant-selective restore; signed promotion | **G2** |
| S08–S09 | M3 *(2–3 weeks)* | WP-3.1, WP-3.2, WP-3.3, WP-3.4 | Tenant A/B/Platform EPDK parity plus cloud-measured latency, skew and cost against pre-recorded thresholds | **G3** |
| S10–S11 | M4 *(3–4 weeks)* | WP-4.1, WP-4.2, WP-4.3, WP-4.4, WP-4.5 | Source policy and receipt parity; error classification; DLQ, replay and reconciliation | **G4** |
| S12–S14 | M5 *(4–6 weeks)* | WP-5.1..WP-5.6 | Content and dedup parity; model schema, DLP and budget evidence; no autonomous loop; the object gate rerun | **G5** |
| S15–S17 | M6 *(4–6 weeks)* | WP-6.1..WP-6.6 | Approval hash, OAuth scope, receipt-before-provider, monotonic FIFO order, **zero duplicate publication**, `uncertain` reconciliation | **G6** |
| S15–S17 ∥ | **M7A** *(no published range; sized as M6)* | WP-7A.0..WP-7A.8 | Zero cross-tenant object or secret access; no credential value in any store, log, event or response; abort cleanup; confirmed-only correlation; SLO-MEDIA-01..05 instrumented | **G7A** |
| S18–S20 | M7 *(3–5 weeks)* | WP-7.1, WP-7.2, WP-7.3, WP-7.3A, WP-7.4, WP-7.5 | Every remaining capability implemented or dispositioned; money, provenance and catalog activation invariants; **no broad admin API**; G7A accepted | **G7** |
| S21+ | M8 *(2–4 weeks per cohort)* | WP-8.x.1..WP-8.x.8, repeated per tenant/platform cohort and context | Scope, snapshot, delta and epoch reconciliation to zero unexplained difference; exactly one writer; rehearsed tenant-safe rollback | **G8** per cohort |
| Final | M9 *(variable)* | WP-9.1..WP-9.6 | SLO and noisy-neighbour soak; isolation, offboarding and selective restore drills; cost, quota and canary approval; legacy retention then removal | **G9** |

M6 and M7A are the **only** milestone pair on the critical path allowed to run
concurrently, and only after G5. They share the dashboard build slot and
security review capacity (R-24), so the slot is scheduled explicitly at the G5
rebaseline; **if capacity is short, M6 precedes M7A**.

Two sequencing facts that change the shape of the plan and are easy to miss:
G5 releases both M6 and M7A, and **G7 now depends on G7A**, so Media cannot be
deferred past the full-capability gate without moving that gate.

## 4. Squads

Each squad instantiates one roadmap workstream. The workstream is the source of
truth for ownership; the squad is who holds it this quarter.

| Squad | Stream | Owns | Bounded contexts | Consumes | Hands off |
| --- | --- | --- | --- | --- | --- |
| **SQ-DEC** Decision and evidence | S1 | WP-0.0..0.7, G0 preparation, ADR authoring, the rebaseline after every gate | None — governance | Current-platform telemetry, product scope | Thresholds, ADRs and the requirements register to every squad |
| **SQ-PLAT** Platform substrate | S2 | WP-1.1, 1.4, 1.5, 1.6, 2.1..2.4, 2.6..2.8, 9.1..9.3 | Event delivery, Read model, Observability | S1 thresholds; account approvals | The object-owning-context pattern, scoped outbox and queues, the promotion pipeline |
| **SQ-TEN** Tenancy and lifecycle | S3 | WP-1.2, 1.3, 2.5, 2.5A, 7.3A, placement drills in 9.3 | Tenant Management, Recovery Safety Evidence, Identity | S2 substrate | `TenantAccessDecision`, entitlement schema, holding registry, export and erasure lane contracts |
| **SQ-BIZ** Business contexts | S4 | M3..M7 work packages | Acquisition, Content and editorial, Duplicate resolution, Publishing, Newsletter, CPO intelligence, Product catalog, Workflow operations | S2, S3 | Correlation target identities and the approval-hash schema; shadow facts |
| **SQ-MED** Media and Documents | S5 | WP-7A.0..7A.8; drafts ADR-16..19 with SQ-DEC | Media and Documents | S2 object pattern, S3 lifecycle contracts, S4 targets | Confirmed correlation facts, Media participant lanes, cost inputs |
| **SQ-MIG** Migration and cutover | S6 | Cohort scope classification, WP-8.x per cohort, WP-9.4..9.6 | None — crosses all | Every context gate, S3 authority bindings | Signed authority switches, decommission approvals |

### What one squad may change alone

This is `ev-multi-agent-ownership` applied to people rather than agents; the
table is the same because the collision is the same.

| Change | Alone? | Why |
| --- | --- | --- |
| Anything inside one context's `internal/<context>/**`, with its tests and fixtures | Yes | The boundary exists so that this is safe |
| A new adapter behind an existing port | Yes | The port is the contract |
| A document section that squad owns, with its review-log entry | Yes | Governance covers it |
| `internal/sharedkernel/**` | **No** | Every context depends on it; lands alone, everyone rebases |
| The API contract inventory and OpenAPI files | **No** | One change, one author, one review — see section 5 |
| `tools/config/*.json`, analyzer rules, the Makefile, workflows | **No** | These bind every squad at once |
| Requirement, BOM, `DIA-` or `ADR-` identifiers | **No** | Allocated from `main` after rebasing; parallel allocation collides silently |
| A gate record or an ADR status | **No** | Owner decision; no squad records a gate outcome |

## 5. Serialization points, and who holds each

Five artefacts cannot be worked in parallel. Each one now has a named holder,
because "everybody owns it" is how the API contract came to exist twice.

| Artefact | Holder | Rule |
| --- | --- | --- |
| **The API contract** — the generator inventory and the OpenAPI files | SQ-DEC until G1, then SQ-PLAT | Lands alone; everyone rebases. No branch proposes an operation name absent from the inventory on `main` |
| **The shared kernel** `internal/sharedkernel/**` | SQ-PLAT | A kernel change ships in its own pull request before the features that need it |
| **Analyzer and tooling configuration** | SQ-PLAT | A new `archcheck` or `repocheck` rule lands separately so a failure is attributable to the rule |
| **Identifier allocation** — requirement, BOM, DIA, ADR numbers | SQ-DEC | Allocated from `main` immediately before opening a pull request, re-checked after any rebase, never reused |
| **`ARTIFACT_MANIFEST.sha256`** | Whoever rebases last | Regenerated on the rebased tip. Two manifests are never merged |

The ordering that keeps these from queueing behind each other: **kernel and
tooling first, then contracts, then the parallel context slices, then documents
and the manifest.**

## 6. Traceability

Every work package resolves to one squad, one or more requirement or NFR
identifiers, and one gate. This is the spine `tracecheck` will enforce under
NFR-MNT-003 ("every deployable, table, queue, event, API, role and alarm maps
to a BOM ID, IaC unit and requirement; the `tracecheck` command fails
otherwise").

| Milestone | Squad | Representative NFR evidence at the gate |
| --- | --- | --- |
| M0 → G0 | SQ-DEC | Thresholds recorded (NFR-TEN-002, NFR-CAP-003, NFR-CAP-006, NFR-AVL-009 are all `Proposed` until then); NFR-CMP-001 classification; NFR-REC-009 identity-DR decision |
| M1 → G1 | SQ-PLAT, SQ-TEN | NFR-MNT-001..008, NFR-DEP-001/005/006, NFR-OBS-001/002/004/009, NFR-SEC-003/010, NFR-CAP-001, NFR-CMP-006 |
| M2 → G2 | SQ-PLAT, SQ-TEN | NFR-TEN-001/003/004/005, NFR-DAT-001..005, NFR-SEC-001..007/012/014, NFR-AVL-003/005/006/007/008/010/012, NFR-DEP-002/003/004/007/008 |
| M3 → G3 | SQ-BIZ | NFR-AVL-001/002/009/011, NFR-SEC-005/008, NFR-CST-004 |
| M4–M5 → G4, G5 | SQ-BIZ | NFR-AVL-004/012, NFR-CMP-002/005/007, NFR-CST-005 |
| M6 → G6 | SQ-BIZ | NFR-SEC-013 with SLO-PUB-01 at zero duplicate publications; NFR-AVL-012; NFR-REC-008 |
| M7A → G7A | SQ-MED | NFR-MED-001..007, NFR-CAP-005, NFR-SEC-006/008/009/012/014, NFR-DAT-004/007, NFR-CMP-004/005 |
| M7 → G7 | SQ-BIZ, SQ-TEN | NFR-TEN-006, NFR-DAT-006, NFR-CMP-003/004 |
| M8 → G8 | SQ-MIG | NFR-DAT-001/005/007, NFR-REC-007, NFR-TEN-008 |
| M9 → G9 | SQ-PLAT, SQ-MIG | NFR-AVL-001/006, NFR-CAP-002/003/006/007, NFR-TEN-002/006/007/008, NFR-SEC-011, NFR-REC-001..006, NFR-OBS-005/007, NFR-CST-001..003, NFR-CMP-003 |

Two cautions when using this table as evidence:

- The gate matrix in `NON_FUNCTIONAL_REQUIREMENTS.md` §15 is a **summary, not a
  complete inverse** of the per-row Gate column. NFR-TEN-001 and NFR-SEC-006
  each say "G1–G9" in their own row while the matrix lists them under one gate.
  Cite the row, not the matrix, when a single requirement is the question.
- **No requirement bounds page size, and none is named "route coverage."**
  If either is needed as evidence, it has to be raised as a new row in WP-0.3,
  not cited from the current register.

## 7. What blocks sprint one today

The plan above starts at S01, and S01 cannot start cleanly until these are
resolved. None is a scheduling problem; all four are ownership problems.

| # | Blocker | Owner |
| --- | --- | --- |
| B-1 | **No named owners anywhere.** Every RACI row is unfilled, which G0 row 10 makes an explicit blocker. Squads in section 4 are roles, not names | Product owner |
| B-2 | **The API contract exists twice**, diverging on 69 of 129 endpoints with twelve open judgement calls. SQ-DEC holds the contract from section 5, and the merge order in `API_INVENTORY_REWORK.md` §8.1 has to be confirmed before any squad builds against it | Architecture owner |
| B-3 | **Zero ADRs are accepted.** ADR-0001..0015 are not recorded at all; ADR-0016..0021 are `Proposed`. NFR-SEC-001/002, NFR-TEN-004 and NFR-SEC-009 depend on ADRs that do not exist, so the token class, token lifetime, staleness window and capability TTLs are open | SQ-DEC, WP-0.4 |
| B-4 | **The client scope migration has no work package and no owner.** 46 of 129 endpoints move from `baseline` to a named read grant; the identity-provider client configuration and the SPA token request both change; it blocks G3, the first tenant-facing read | Proposed as a new M0 work package, allocated from `main` by SQ-DEC |

A fifth item is not a blocker but will become one: **M0 capacity is contended.**
R-26 records that the current platform ranks G0 (its backlog item ARCH-001) at
P2 behind three P0 reliability items (REL-001 MongoDB HA, REL-002 TLS/auth,
REL-003 PITR and restore) — and REL-003 is what a cutover rollback window
depends on. The product owner sequences those against M0 explicitly at the
first rebaseline.

## 8. Overlaps, and who may invoke them

The roadmap permits seven overlaps. Each needs a named invoker and a
rebaseline record; none of them moves a gate.

| Overlap | Invoker | Condition |
| --- | --- | --- |
| WP-0.1 and WP-0.2 start while WP-0.0 is in review | Delivery lead | They read the current platform, not the package |
| WP-1.4 accounts and OIDC start on G0 day | Platform owner | Depends only on account approvals |
| WP-2.8 promotion runs alongside WP-2.1..2.7 | SRE owner | Needs WP-1.4/1.5 only |
| **M6 and M7A after G5** | Product owner and delivery lead | Distinct contexts, no shared table; the dashboard slot is scheduled |
| WP-7A.1 adapter fixtures as pre-work after G2 | Delivery lead | Fixture-only. No Media table, queue or bucket before G2 and the M7A entry conditions, regardless of spare capacity |
| Acquisition cohort cutover after G4 rather than G7 | Product/domain owner with data and SRE owners | Rebaseline record, named migration lead, proof that M5+ capacity is unaffected |
| M9 drills rehearsed per gate | SRE owner | Canary rollback and restore drills are already required at G1, G2 and G9 |

## 9. How to run a sprint against this

1. **Pick work packages, not stories.** The work package is the unit that has a
   definition of done, a gate and a requirement mapping. A sprint that closes
   no work package has produced no gate evidence.
2. **Check the definition of ready first** (`DEVELOPMENT_PLAN.md` §9.1). The
   most commonly missing item is the accountable owner, which is also B-1.
3. **Assign each work package to exactly one squad**, using section 4. If two
   squads both need to change something, it is a serialization point — check
   section 5 before splitting it.
4. **Land shared changes alone.** Kernel, tooling and contract changes get
   their own pull request, reviewed once, that everyone rebases onto.
5. **Close with evidence, not a demo.** The gate accepts the artefacts named in
   section 3, stored where the requirements register says.
6. **Rebaseline after every gate.** The roadmap requires it; SQ-DEC owns it,
   and it is where overlaps, capacity contention and threshold changes are
   recorded rather than absorbed silently.
