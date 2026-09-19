# ADR-0032: CPO/EPDK intelligence extraction, and the evidence each phase owes

Status: Proposed

Date: 2026-09-19

## Context

The platform is being positioned as general-purpose news rather than EV news,
and the CPO/EPDK charging-intelligence capability is planned for extraction into
a separate product. This record plans that extraction.

It authorises nothing. No code moves under it, no identifier is retired by it
and nothing is provisioned: the repository is pre-G0, [G0](../gates/G0.md)
records `Not held`, and the cloud tier stays locked. What it does is state the
order the work must happen in and, for each phase, the evidence that would show
the phase actually finished — so that the expensive half is not discovered
halfway through.

**This context has never had a decision record of its own, and that is the first
thing to say plainly.** The architecture audit found `internal/cpointelligence`
to be the only coded bounded context in this repository without one. Content,
Acquisition, Duplicate resolution, Newsletter, Workflow operations and Product
catalog each have a context record
([ADR-0022](ADR-0022-content-editorial-vertical-slice.md),
[ADR-0023](ADR-0023-acquisition-context.md),
[ADR-0024](ADR-0024-duplicate-resolution-context.md),
[ADR-0025](ADR-0025-newsletter-context.md),
[ADR-0027](ADR-0027-workflow-operations-context.md),
[ADR-0028](ADR-0028-product-catalog-context.md)); Tenant Management's decisions
sit in [ADR-0012](ADR-0012-pool-isolation.md) and
[ADR-0013](ADR-0013-tenant-lifecycle-offboarding-and-placement.md). CPO
intelligence appears only as a clause inside
[ADR-0021](ADR-0021-go-module-identity-and-pre-g0-implementation-start.md),
which admitted "the cloud-free part of the CPO intelligence read pilot" under
the owner's pre-G0 implementation exception.

The roadmap supplies the provenance that the ADR set does not: this context is
the cloud-free part of WP-3.1 and WP-3.2 in milestone M3, the read-only
EPDK/query pilot, whose order runs WP-3.1 through WP-3.4. WP-3.3 (the query API
deployable) and WP-3.4 (the cloud benchmark) are untouched, as are the entry
gate, the egress record and the persistence adapters. Extraction therefore does
not carry away a finished capability; it carries away a pilot with two thirds of
its milestone unstarted, and the destination inherits the remainder.

So this record is in the odd position of stating a context's first decision and
having that decision be its departure. The consequence is practical rather than
tidy: there is no prior record to supersede, no earlier rationale to honour, and
therefore nothing that tells a future reader why this context was built the way
it was. Whatever is not written here is not written anywhere.

### The code seam is already cut, and this was verified rather than assumed

Every figure below was measured on this branch. The commands are given so a
reviewer can re-run them rather than trust the table.

| Seam fact | Measured | Command |
| --- | --- | --- |
| Production importers of `internal/cpointelligence` | 0 | `grep -rn 'cpointelligence' --include='*.go' internal/ cmd/ contracts/ tools/ test/ \| grep -v '^internal/cpointelligence/'` |
| Importers of any kind | 1 test file | same command; the only hits are `test/tenantisolation/cpo_station_view_test.go:11-12` |
| Deployables in `cmd/` | 1 | `find cmd -name '*.go'` — only `cmd/content-editorial-api/main.go` |
| Deployables wiring this context | 0 | as above; the context is in no composition root |
| Driven ports declared | 2 | `grep -n 'interface {' internal/cpointelligence/application/ports.go` — `PlatformStationReader`, `TenantWatchReader` |
| Production adapters implementing them | 0 | `grep -rn 'PlatformStationReader\|TenantWatchReader' --include='*.go' .` — implementations exist only in `application/fixtures_test.go` |
| Persistence adapters | 0 | `grep -rilE 'dynamo\|aws-sdk\|s3' internal/cpointelligence/` — one test file only |
| Repository-internal import targets | 4 | `grep -rhoE '"github.com/COPUR/daily-ev-news-serverless-go/[^"]+"' internal/cpointelligence \| sort -u` |
| Production lines | 2,865 | `find internal/cpointelligence -name '*.go' ! -name '*_test.go' -exec cat {} + \| wc -l` |
| Lines including tests | 4,974 | `find internal/cpointelligence -name '*.go' -exec cat {} + \| wc -l` |

The four import targets are `internal/sharedkernel` (16 occurrences), the
context's own `domain` (9), `internal/sharedkernel/tenanttest` (2, test-only)
and `internal/platform/httpclient` (2).

Two qualifications matter more than the zeroes. First, no shared table or bucket
has to be divided, because there is nothing persisted to divide — the ports are
satisfied by test fakes. Second, and against the comfort the table gives:
nothing enforces any of this. `tools/config/architecture-boundaries.json`
contains no `cpo` string (`grep -ci 'cpo' tools/config/architecture-boundaries.json`
returns 0) and names only `internal/platform` and `internal/sharedkernel`
explicitly. The clean seam is a fact about today's code, not a guarantee about
tomorrow's. This repository has already recorded the lesson that a guardrail can
be green while checking nothing, which is why Phase 0 exists and why its exit
evidence requires the new rule to be deliberately broken before it is believed.

### The naming trap: there are two catalogues and they are not the same one

Anyone asked "who owns the catalogue after extraction" must be told which
catalogue is meant, because the obvious reading is the wrong one.

| Name | What it actually is | Where |
| --- | --- | --- |
| `internal/catalog` | A **product** catalogue — SKU, vendor, warehouse, unit count, import chunks and activations | `internal/catalog/domain` (`CatalogProduct`, `Sku`, `CatalogImport`), recorded in [ADR-0028](ADR-0028-product-catalog-context.md) |
| `PlatformSourceDefinition` | The **source** catalogue — the platform-curated definitions a tenant binds a `SourcePolicy` to | `internal/acquisition/domain/platformsource.go:15`, recorded in [ADR-0023](ADR-0023-acquisition-context.md) |

A discussion that reaches for `internal/catalog` when it means source curation
will reason about vendor product files and reach a confident, irrelevant answer.
The EPDK sub-question in the open list below is a source-catalogue question.

### `internal/platform/httpclient` reads as genuinely general, but nothing proves it

Its `doc.go` states the package "is technical only. It imports the standard
library and the shared kernel; it knows nothing about a bounded context, a
tenant or a source catalogue." The body of the doc comment backs that up with
properties that are platform-wide security concerns rather than CPO ones: policy
naming the exact HTTPS host, port, path prefix and methods; DNS answers filtered
to public unicast inside the dialer so a poisoned answer cannot become SSRF;
redirects never followed; TLS 1.2 floor with normal certificate validation;
bounded connect, header and total timeouts and maximum response size; and
outcome classes kept distinct rather than collapsed, with no body, header,
cookie or challenge material of a failed request retained or returned.

So the reading is that it is general. The two CPO traces in it are citations in
prose, not couplings: `doc.go:2` cites the security document's "Source and EPDK
adapters" section, and `client.go:34` cites SEC-EPDK-001.

What is not true is that anything demonstrates the generality. Its only importer
in the repository is `internal/cpointelligence/adapters/outbound` — production
at `client.go:12`, test at `client_test.go:20`. Extraction therefore leaves a
governed egress client with zero callers here. That is a package which quietly
rots or gets deleted, and then has to be rebuilt the first time Acquisition
needs exactly it. Its DNS filtering, redirect refusal, size bounds and outcome
classification are non-trivial security work that should not be lost by
omission. Whether it is general or CPO's is an owner decision, listed below, and
deciding it after the move is the expensive order.

### `CpoExecutionShardId` is a documentary rule, not a Go type

This changes the shape of the extraction, so it is stated precisely.

| Claim | Finding |
| --- | --- |
| `CpoExecutionShardId` exists as a Go type | No. `grep -rn 'CpoExecutionShardId' --include='*.go' .` returns nothing |
| Where it appears | 7 documents, plus one comment at `internal/cpointelligence/domain/ids.go:109` |
| The actual Go type | `CpoOperatorId` at `internal/cpointelligence/domain/ids.go:110`, a source-qualified `<source>:<key>` identity |

The comment at `ids.go:109` says `CpoOperatorId` "is distinct from TenantId,
PublisherConnectionId and the legacy CPO execution shard (naming guardrails)" —
that is the code correctly deferring to a documentary rule, not implementing it.
The rule itself lives in [naming and guardrails](../NAMING_AND_GUARDRAILS.md):
the current CPO snapshot's `tenantId` means CPO/source work partitioning, never
a subscribing SaaS tenant, and migration must not copy the legacy value into
`TenantId`. It is backed by R-19 in the RAID register
([implementation project plan](../aws-serverless/IMPLEMENTATION_PROJECT_PLAN.md)),
which names mis-migrating the legacy CPO `tenantId` as SaaS identity as a live
risk, and by REC-14 in the
[implementation roadmap](../aws-serverless/IMPLEMENTATION_ROADMAP.md).

The consequence for extraction: the distinction is enforced by nothing except
prose, so it is exactly the kind of rule that evaporates during a move and is
noticed only once identity data has already been corrupted. It must travel with
a named owner or be retired with a stated reason. It must not be left ambiguous.

### The documentary half is the larger half

Measured on 2026-09-19 over `docs/` excluding this record and ADR-0031, which
are themselves about CPO and would otherwise inflate their own evidence. The
Markdown rows reproduce with `find docs -name '*.md' | wc -l` and
`grep -rliw cpo docs --include='*.md' | wc -l`; including the two new records
the first three rows read 65, 34 and 33.

| Documentary fact | Count |
| --- | --- |
| Markdown files under `docs/` | 63 |
| Of those, mentioning CPO | 32 |
| Of those, mentioning EPDK | 31 |
| All files under `docs/` (including OpenAPI and diagrams) | 124 |
| Of those, mentioning CPO | 42 |
| Of those, mentioning EPDK | 40 |
| CPO/EPDK hits in `docs/api/contracts/paths/cpo.yaml` | 110 |
| `cpo_*` collections in the authoritative ownership register | 11 |

Against 2,865 production lines of code, that ratio is the whole risk. The
failure mode is a half-finished separation in which the code is gone but the
bill of materials, the traceability register and the API catalogue still promise
CPO capabilities — which artifact verification surfaces at the worst moment.

Three kinds of documentary coupling behave differently and need separating in
the plan:

| Kind | Items | Why it behaves this way |
| --- | --- | --- |
| Separable wholesale | [`docs/api/contracts/paths/cpo.yaml`](../api/contracts/paths/cpo.yaml) (referenced from [`openapi-v1.yaml`](../api/contracts/openapi-v1.yaml)); the `CMD-CPO-001..004` and `EVT-CPO-001..005` namespaces | Standalone files and namespaces that appear nowhere outside CPO contexts |
| Interleaved inside shared tables | FN-API-06, FN-API-12B, FN-WRK-09, FN-WRK-16, DATA-06, DATA-14, Q-08, Q-19 and the CPO mention in S3-01, all in [the bill of materials](../aws-serverless/BILL_OF_MATERIALS.md) | Rows sit in tables shared with non-CPO resources; lifting a row is an edit to a shared artifact, not a file move |
| Woven through prose | SEC-EPDK-001 across [principles](../aws-serverless/ARCHITECTURE_PRINCIPLES.md), [NFRs](../aws-serverless/NON_FUNCTIONAL_REQUIREMENTS.md), [traceability](../aws-serverless/REQUIREMENTS_TRACEABILITY.md), the diagrams README and [ADR-0009](ADR-0009-network-egress-and-external-source-compliance.md); NET-08, RB-07, ART-06 | Named for EPDK but stating general governed-egress obligations |

Two `cpo_*` names are not collections and need their own disposition rather than
travelling with the eleven: `cpo_snapshot` is a media `targetType` value, and
`cpo_sources_hourly` is a schedule.

Three ADRs carry CPO/EPDK reasoning that extraction would partly invalidate:
[ADR-0009](ADR-0009-network-egress-and-external-source-compliance.md) (egress
and source compliance), [ADR-0002](ADR-0002-bounded-context-extraction-order-and-data-ownership.md)
(which states the execution-shard rule) and
[ADR-0012](ADR-0012-pool-isolation.md). One diagram,
[`aws-domain-map.puml`](../aws-serverless/diagrams/aws-domain-map.puml), names
CPO. None is amended by this record.

## Decision

Extraction proceeds as ordered phases. **Each phase is gated on evidence, never
on a date**, and a phase is not finished because time passed — it is finished
when the evidence in its row exists. The order is chosen so that the cheap
physical move happens last, after the expensive documentary work has made it
safe.

1. **Phase 0 — make the existing seam enforced rather than merely true.** Add a
   named prohibition in `tools/config/architecture-boundaries.json` forbidding
   any `internal/*` package from importing `internal/cpointelligence`, carrying
   the reason a reviewer reads. Nothing moves in this phase.

2. **Phase 1 — cut the shared-kernel fixture coupling.** `FullGrants` in
   `internal/sharedkernel/tenanttest/paired.go` enumerates the CPO-specific
   grant `cpo:read`. The grant constant itself is correctly context-local
   (`GrantCpoRead` in `internal/cpointelligence/application/ports.go`), so this
   is a fixture leak rather than a kernel design failure — but the fixture
   package is imported widely, which makes that one list a serialization point.
   The departing tests build the grant locally through the existing
   `Fixture.WithGrants`. **This phase runs alone**; concurrent work on the same
   list will collide.

3. **Phase 2 — resolve `internal/platform/httpclient`'s status before anything
   moves.** Gated on the owner decision below. If it is general, the generality
   its `doc.go` already claims is proved by giving it a second, non-CPO
   consumer; Acquisition is the natural one, since `PlatformSourceDefinition`
   and `SourcePolicy` already carry endpoint, method and compliance and the
   client is exactly the governed egress they imply. If it is CPO's, it travels.

4. **Phase 3 — documentary separation**, sequenced before the physical move so
   the move does not strand identifiers. Lift the interleaved bill-of-materials
   rows into a clearly-marked CPO annex; detach `cpo.yaml` from the OpenAPI
   root; mark the `CMD-CPO-*` and `EVT-CPO-*` namespaces as belonging to the
   departing product so they are never reallocated; and decide per item whether
   NET-08, RB-07, ART-06 and SEC-EPDK-001 are CPO-specific or general egress
   rules wearing an EPDK name. Every retired or renamed identifier records its
   old ID so existing references still resolve.

5. **Phase 4 — the physical code move**, including
   `test/tenantisolation/cpo_station_view_test.go`. This phase is cheap
   precisely because the earlier ones did the work. The paired-tenant isolation
   proof that test provides must run in the destination: extraction must not
   silently drop an isolation test.

6. **Phase 5 — reconcile the inherited legacy migration programme.** The WP-8.x
   CPO cohort work packages, the eleven `cpo_*` collections, the two
   non-collection `cpo_*` names, the `/cpo-pricing-engine/pipeline/tenants/run`
   edge alias and
   the `CpoExecutionShardId` guardrail exist only as documents describing a
   migration this repository has not started. Each is explicitly moved or
   explicitly retired, never left ambiguous, because R-19 exists precisely
   because an unowned shard/tenant rule causes identity mis-migration.

### Exit evidence

| Phase | Exit evidence |
| --- | --- |
| 0 | The rule is in `tools/config/architecture-boundaries.json`; `make verify` reports no findings; and archcheck **demonstrably fails** when a throwaway import of `internal/cpointelligence/domain` is added to another context, and stops failing when it is removed. The gate is broken on purpose before it is trusted |
| 1 | `grep -riE '\b(cpo\|epdk)\b' internal/sharedkernel/` returns nothing; `go build ./... && make verify` clean across every importer of the fixture package; the CPO application tests still prove the refusal path (a context lacking `cpo:read` is refused), confirmed by running them rather than by reading them |
| 2 | An ADR recording the decision and its reason; the EPDK citations at `httpclient/doc.go:2` and `client.go:34` either removed (general) or retained as the product's own (travels); if general, a non-CPO caller exists and its tests pass |
| 3 | `scripts/verify_artifacts.py` reports no findings; `ARTIFACT_MANIFEST.sha256` regenerated and consistent; the traceability register holds no dangling or orphaned CPO identifier; every renamed requirement records its old ID |
| 4 | `go build ./... && go test ./... && make verify` clean here with the package absent, and clean in the destination; `grep -rn 'cpointelligence' --include='*.go' .` returns zero here; manifest regenerated; the paired-tenant isolation proof runs in the destination |
| 5 | A record stating the disposition of each inherited item; ADR-0002, ADR-0009 and ADR-0012 superseded or annotated where their CPO clauses no longer apply; the naming guardrails document either keeps the `CpoExecutionShardId` rule with a named owner or drops it with a stated reason; the package review log records the review |

### What this record does not decide

It does not move code, retire an identifier, amend a bill-of-materials row,
supersede another ADR or lift any pre-G0 restriction. Phases 4 and 5 move
artifacts and retire requirement IDs, which is beyond what the recorded
implementation exception covers; whether any phase may begin is the owner's
call, recorded in [G0](../gates/G0.md), with the cloud tier left locked.

### Open decisions reserved to the owner

These are **OPEN**. They are listed rather than answered deliberately, because
each is a product or programme call rather than a technical one, and a wrong
default here is expensive.

| # | Open question | Why it is not resolved here |
| --- | --- | --- |
| 1 | **Separate repository or separate Go module in this repository?** | The code seam supports either. The answer turns on release cadence, access control and whether the two products share a CI and gate process — none of which is visible from the code |
| 2 | **What does the shared kernel become if two products need it** — vendored copy, published module, or duplicate-and-diverge? | The kernel is small, stable and free of business types, which makes it a good publishing candidate; but publishing makes every kernel change a cross-product coordinated change. `internal/platform/httpclient` shares the "technical, knows nothing about a context" property and probably wants the same answer |
| 3 | **Is `internal/platform/httpclient` general or CPO's?** | Its `doc.go` claims generality and its security properties support the claim, but its single consumer means nothing proves it. Gates Phase 2 |
| 4 | **Who owns which catalogue after extraction?** | Note the naming trap above before answering. The specific sub-question is EPDK: it is a charging-station API for CPO, but a public regulator's register is also a legitimate general news source. If EPDK remains a `PlatformSourceDefinition` here while the new product also needs it, two products curate overlapping source definitions and the compliance obligation needs one named owner |
| 5 | **Does the WP-8.x legacy CPO migration programme travel or is it retired here?** | This is the largest hidden commitment in the extraction. Moving it makes the new product responsible for a legacy platform migration; retiring it discards work that may still be needed. Gates Phase 5 |
| 6 | **Are NET-08, RB-07, ART-06 and SEC-EPDK-001 CPO-specific, or general egress requirements wearing an EPDK name?** | Moving them with the product would silently delete the platform's own egress compliance requirements — the opposite of the intended change. The traceability consequences of renaming versus moving are the owner's to weigh |
| 7 | **Is the current platform's EV cohort affected?** | Extraction removes a charging-intelligence capability, not a news capability, so the expectation is no change to any tenant's collected sources. That has to be confirmed rather than assumed, and if a change is acceptable the owner says which |

Nothing in this record should be read as an answer to any of the seven.

## Consequences

### Positive

- The context acquires the decision record it never had, so a future reader
  finds a stated rationale rather than inferring one from a pilot clause.
- The order is stated with the cheap step last, which is what stops the
  documentary half being discovered after the code has already moved.
- The zero-importer property stops being an accident of history and becomes a
  rule that fires, and the rule is proved to fire before anyone relies on it.
- The two catalogues and the shard-versus-tenant distinction are written down
  where an extraction reviewer will look, rather than left as folklore.

### Negative and accepted risks

- The plan commits to a serialized Phase 1. The fixture grant list is imported
  widely, so that phase cannot be parallelised and will hold up work that wants
  the same file.
- Phases 0 to 3 produce no visible product change while consuming real effort.
  The temptation will be to skip to Phase 4 because the code move is easy, which
  is precisely the failure this ordering exists to prevent.
- Extraction leaves `internal/platform/httpclient` with no consumer in this
  repository until open decision 3 is answered and Phase 2 acts on it. A package
  with no callers is a package that rots.
- Retiring or freeing the `CMD-CPO-*`, `EVT-CPO-*` and BOM identifiers invites
  the re-allocation collision already recorded as finding F-3 in the
  [package review log](../aws-serverless/PACKAGE_REVIEW_LOG.md), where proposed
  identifiers in a contributed package collided with the current bill of
  materials. Recording each freed ID as retired is what prevents the repeat.
- This record supersedes nothing, so the CPO clauses in ADR-0002, ADR-0009 and
  ADR-0012 continue to read as current until Phase 5 addresses them. Anyone
  reading those records between now and then will see reasoning that this plan
  intends to change.
- Nothing here has been proved by running the extraction. Every figure is a
  measurement of today's tree, and a measurement is not a rehearsal.

### Alternatives considered

| Alternative | Why rejected or deferred |
| --- | --- |
| Move the code first, fix the documents afterwards | The code move is the cheap half. Doing it first strands the identifiers and leaves the bill of materials and traceability register promising capabilities that no longer exist |
| Treat the zero-importer property as sufficient and skip Phase 0 | Zero importers is true today and enforced by nothing; the boundaries file contains no `cpo` string. A property nothing defends is not a seam |
| Add the enforcement rule and trust it without breaking it | This repository has already recorded gates that were green while checking nothing. An unbroken guardrail is an untested one |
| Decide `httpclient`'s fate after the move | It is the order that costs money: after the move the package has no consumer here, and the decision gets made by neglect |
| Move NET-08, RB-07, ART-06 and SEC-EPDK-001 with the product because they name EPDK | They state general governed-egress obligations. Moving them would delete the platform's egress compliance requirements by accident |
| Let the `CpoExecutionShardId` guardrail lapse, since it is only prose | R-19 identifies mis-migrating a legacy shard as a SaaS `TenantId` as a live risk. A documentary rule with no owner is the kind that is noticed after identity data is corrupted |
| Resolve the seven open questions here to keep the plan self-contained | They are product and programme calls, not technical ones. A record that quietly decides them would be making the owner's decisions under cover of planning |
| Leave this context without a record, as today | It is the only coded context in that position, and the decision to remove it is exactly the one that most needs a stated rationale |

### Affected requirement, NFR and principle IDs

Principles P-06 (explicit scope), P-07 (verified identity), P-11 (contexts own their facts), P-12 (dependencies inward), P-22 and P-32 (governed egress, no credential in the
pre-G0 slice). Requirements NET-08, RB-07, ART-06 and NFR-CMP-007, plus
SEC-EPDK-001 — all four named in open decision 6 and none reclassified here.
Bill-of-materials rows FN-API-06, FN-API-12B, FN-WRK-09, FN-WRK-16, DATA-06,
DATA-14, Q-08, Q-19 and S3-01. Namespaces CMD-CPO-001..004 and
EVT-CPO-001..005. Grant `cpo:read`. Risk R-19 and roadmap reconciliation row
REC-14. Records [ADR-0021](ADR-0021-go-module-identity-and-pre-g0-implementation-start.md)
(the exception that admitted this context),
[ADR-0002](ADR-0002-bounded-context-extraction-order-and-data-ownership.md),
[ADR-0009](ADR-0009-network-egress-and-external-source-compliance.md) and
[ADR-0012](ADR-0012-pool-isolation.md) (CPO clauses to be addressed in Phase 5).

### Enforcement

This record plans work rather than constraining code, so its enforcement path is
the evidence table above: each phase names the command or fixture that shows it
finished, and no phase is complete on assertion.

Two enforcement points are load-bearing and worth naming separately. First, the
Phase 0 rule in `tools/config/architecture-boundaries.json` is the only thing
that would make the seam a guarantee instead of a coincidence, and its exit
evidence requires a deliberate violating import to fail archcheck and a clean
tree to pass — the rule is not believed until it has refused something. Second,
the Phase 1 grep over `internal/sharedkernel/` is what proves the kernel came
out clean, and the CPO refusal tests must be run rather than inspected.

Until Phase 0 lands, the claims in this record are re-checkable but not
enforced: every command in the Context tables can be re-run against the tree,
and a reviewer who doubts a figure should re-run it rather than trust the row.

### Ratified at

G0, which records `Not held`. The reviewers are the ones named in the
development plan review table. No phase of this plan is authorised by this
record being written.

## Related backlog items

WP-3.1 and WP-3.2, whose cloud-free parts are the code this record plans to
extract, and WP-3.3 and WP-3.4, the unstarted remainder of milestone M3 that
travels with them — WP-3.3 being the query API work package the context's
`MaxPageSize` comment already defers to. WP-7.1 (`CpoWatch`, the tenant-scoped
CPO feature). The WP-8.x CPO cohort work packages together with the eleven
`cpo_*` collections, whose disposition is open decision 5. RAID risk R-19 and
roadmap reconciliation row REC-14 (legacy CPO `tenantId` versus SaaS identity).
Package review log finding
F-3 (identifier collision on re-allocation). The general-purpose news
positioning record being prepared alongside this one supplies the product
framing that makes the extraction coherent; the Go module path
`github.com/COPUR/daily-ev-news-serverless-go` is unchanged and remains an
opaque identifier, so no phase here depends on renaming it.
