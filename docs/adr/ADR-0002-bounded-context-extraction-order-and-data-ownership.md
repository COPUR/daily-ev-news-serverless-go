# ADR-0002: Bounded-context extraction order and data ownership

Status: Proposed

Date: 2026-09-11

## Context

Row 2 of the decision register in `docs/aws-serverless/IMPLEMENTATION_ROADMAP.md`
section 6 is the ownership and extraction decision, needed by G0 and the M8
order, and its note requires Media's position in the authority order. Until it
is recorded, evidence row 6 in `docs/gates/G0.md` cannot close, WP-0.6 has no
frame in which to pick a first cohort, and the M8 sequence is only "suggested"
there and in `docs/aws-serverless/IMPLEMENTATION_PROJECT_PLAN.md`.

Most of the substance is settled but scattered across sections 2, 3 and 10 of
`docs/aws-serverless/DOMAIN_AND_INTEGRATION_ARCHITECTURE.md`, section 4 of
`docs/aws-serverless/POOL_MULTI_TENANT_ARCHITECTURE.md`, section 4.1 of
`docs/aws-serverless/MEDIA_AND_DOCUMENT_STORAGE_ARCHITECTURE.md`, REC-01 and
REC-02, and `docs/current-platform/CURRENT_DOMAIN_DATA_OWNERSHIP.md`. Missing is
one record naming the owning set, the rule that resolves a contested fact, the
cutover order including Media, and the line between a projection switch and an
authority switch (P-01, P-02, MIG-001).

## Decision

This record takes as given, and does not re-open, the context register. Eleven
contexts own facts: Acquisition, Content and editorial, Duplicate resolution,
Publishing, Newsletter, CPO intelligence, Product catalog, Media and Documents,
Workflow operations, Tenant Management, Recovery Safety Evidence. Event
delivery, Model gateway, Read model and Observability own no business fact and
are never an authority (DDD-002); Identity and administration is not a business
bounded context at all (domain section 2 context map). Aggregates map to
contexts by the domain section 3 catalogue plus Media section 4.2.

*Amended 2026-09-19:*
[ADR-0030](ADR-0030-general-purpose-news-and-tenant-persona.md) adds two
aggregates to Content and editorial, `EditorialRemit` and `RemitTemplate`, and
adds no context. The register above is unchanged and stays closed: the same
eleven contexts own facts, the contexts that own no business fact still own
none, and Identity and administration is still not a business bounded context.
The aggregate-to-context mapping is the domain section 3 catalogue plus Media
section 4.2 plus those two, which Content and editorial owns as it owns
`Article`. The tenant persona that ADR-0030 names owns no fact: it is a
projection, so it is not an aggregate, takes no `DataScope` and takes no
authority binding. Clause 1 applies to both added aggregates without change —
each has one owning context, one `DataScope` and one authority epoch — and this
record does not restate them, because the record that introduces an aggregate is
where its scope and invariants are stated. Because no context was added, the
clause 4 extraction order and the clause 5 Media position are untouched.
Reframing the product as general-purpose news, with news scope differentiated
per tenant, moves no ownership here: a remit is a Content and editorial fact in
the same way the article it governs is. Whether the CPO intelligence context
later leaves this platform for a separate product is ADR-0031's question and not
this amendment's; until that record decides it, the register keeps its CPO
intelligence row.

1. **One writer per fact.** Every fact has exactly one owning context, one
   `DataScope` and one authority epoch, named by `TenantAuthorityBinding` or the
   owning context's `PlatformAuthorityBinding` (P-01, DDD-001, NFR-DAT-001).
   Scope follows the Pool section 4 table: shared licensed reference
   observations are `PlatformScope`; article, editorial, dedup, newsletter,
   publication, watch, import, run and Media facts are `TenantScope`. A tenant
   fact derived from a platform fact is a separate tenant aggregate bound to an
   immutable platform revision (REC-02). The sealed `DataScope` type, with
   `PlatformScope` distinct and `global`, `public`, `platform` and empty
   forbidden as sentinels, is decided by ADR-0012 clauses 3 and 4; this record
   adds only the per-fact ownership binding.
2. **Ownership rule for a contested surface.** Where two contexts both claim one,
   resolve in order and record the outcome: (a) a fact belongs to the context
   that owns what the fact *is*, not to the one that first observes, schedules,
   renders or reports it; (b) one call doing two things owned by two contexts is
   split into two operations with one owner each — never shared, never resolved
   by letting one context write another's record (P-11, EVT-002); (c) an evidence
   read — run log, counter, receipt, attempt history — stays with its producing
   context and reaches a consumer as a versioned fact or an explicit port, never
   a foreign repository; (d) a join across two contexts is a rebuildable
   read-model projection, never a context API (P-01, DDD-002); (e) Workflow
   Operations issues commands and keeps run and identity references only
   (DDD-004); (f) a legacy CPO `tenantId` is an execution shard, never SaaS
   tenancy (REC-14).
3. **The twelve route-ownership assignments are an amendment, not this record.**
   Clause 2 applied to the current route inventory yields twelve assignments,
   provisionally five surfaces no context claims today and seven where two
   contexts both have a claim; the split is fixed by the amendment, not by this
   record. Their source documents — the route-to-operation disposition and the
   API inventory reconciliation — sit in open pull requests, not on this branch,
   and no branch may propose an operation name absent from the contract
   inventory on `main`. The twelve are therefore a recorded amendment to this ADR
   in the pull request following those two merges, in the fixed merge order, so
   the rule is reviewed once here and the names once against that inventory
   rather than reconciled twice.
4. **Extraction order is not authority order, and the M8 order is decided.**
   Contexts are built in Go in the roadmap's milestone order; building one grants
   no authority and stays Proposed until its cohort's signed switch. Authority
   moves one tenant or platform scope cohort and one context at a time
   (P-02): Acquisition → Content and editorial with Duplicate resolution → CPO
   intelligence and Product catalog → Newsletter → Media and Documents →
   Publishing → Workflow Operations, G8 entry per cohort unchanged at "the
   relevant context gate plus G2". Duplicate resolution never precedes Content,
   whose revisions its clusters bind; Publishing is late for its approvals,
   dynamic credentials and irreversible effects; Workflow Operations is last
   because its run references point into every other context.
5. **Media's position.** Media and Documents cuts over after Newsletter and
   before Publishing, and only if the WP-0.1 disposition assigns current
   attachment or document records to it. If it assigns none, Media has no M8
   cohort: it is greenfield, its first authority is its own from G7A, and the
   order closes up without a rebaseline. Media never precedes Content, because a
   confirmed `DocumentCorrelation` binds one asset version to one opaque target
   revision and Publishing's approval hash takes that asset content hash as an
   input (Media section 4.2, WP-7A.5); a target revision that moves after the
   switch invalidates the approval.
6. **Platform cohorts move separately.** A `PlatformScope` cohort (EPDK
   observations, approved public source definitions, shared reference data)
   advances its owning context's `PlatformAuthorityBinding` and fence separately
   from that context's tenant cohort.
7. **A projection switch is never an authority switch.** Moving read traffic to a
   proven projection or the read-only EPDK facade at M3 changes no writer.
   Authority moves only when WP-8.x.7 completes: brief freeze of the single
   writer, drain, reconciliation of counts, hashes, references, outbox and scope
   coverage, then the signed switch advancing the epoch. The one-active-writer
   rule, the authority epoch, and the rule that a pooled table may hold
   authoritative rows for one binding and shadow rows for another without
   co-location changing authority phase, are ADR-0010 clause 1 and Pool
   section 3 invariant 8; this record adds only that a projection switch does
   not advance the epoch. Delivery stays at least once with idempotent effects.
8. **Explicit residue.** Left open: the clause 3 assignments, closed before G0
   row 6 is accepted; which cohort goes first, which is WP-0.6's record; the
   per-cohort reconciliation evidence, whose acceptance criterion NFR-DAT-007
   already fixes at zero unexplained difference and whose per-cohort snapshot,
   delta and count dimensions are WP-8.x.2 and WP-8.x.4 inputs recorded before
   the WP-8.x.7 measurement that uses them (P-04); the Acquisition-cohort
   overlap after G4, invocable only with a rebaseline and a named migration
   lead; and whether each still-authoritative Node context carries the versioned
   fence command with durable inbox and outbox acknowledgement (roadmap
   section 8 proposed addition R-26).

## Consequences

### Positive

- A contested route or record has a rule that decides it, so ownership resolves
  against clause 2 rather than against seniority.
- The M8 order stops being advisory: WP-0.6 chooses inside a decided sequence, a
  reordering becomes a recorded rebaseline, and separating projection from
  authority switches removes the likeliest route to a second writer (R-01).

### Negative and accepted risks

- The unclaimed surfaces stay formally unowned until the clause 3 amendment
  lands, so MIG-003's disposition report is incomplete until then.
- A fixed order constrains parallelism: a context ready early waits unless an
  overlap is invoked in writing.
- The order depends on current-platform readiness this repository does not
  control: a cohort whose Node context lacks the fence and inbox adapter cannot
  reach G8 (roadmap section 8 proposed addition R-26); Media consumers inherit
  M7A's contention (proposed addition R-24).

### Alternatives considered

| Alternative | Why rejected or deferred |
| --- | --- |
| Name the twelve assignments here | Their source documents are not on `main`; proposing operation names absent from the contract inventory breaks the merge-order rule and forces a second reconciliation |
| Extract by technical layer (all APIs, then all workers) | Splits one fact across two runtimes and forces a dual writer (P-01, P-02, R-01) |
| Cut Publishing over first for product value | Irreversible effects, dynamic credentials and approvals need the generic substrate proven first (P-21) |
| Let Workflow Operations own the cross-context run-output join | Makes a process manager a super-domain; the join is a read-model projection (DDD-004, P-01) |
| Cut Media over with Content | A confirmed correlation binds one asset version to one opaque target revision and Publishing's approval hash takes that asset content hash as an input (Media section 4.2, WP-7A.5); Media follows its targets and G7A |
| Decide the order gate by gate | An authority change as a pull-request side effect is what P-05 forbids, and G0 row 6 stays open |

### Affected requirement, NFR and principle IDs

USR-DDD-001, DDD-001, DDD-002, DDD-004, DATA-001, DATA-002, EVT-002, EVT-003,
TEN-010, MIG-001, MIG-003, NFR-DAT-001, NFR-DAT-005, NFR-DAT-007, NFR-TEN-001,
NFR-TEN-003, NFR-MNT-001, NFR-MNT-003, NFR-MNT-009, NFR-DEP-008, P-01, P-02,
P-04, P-05, P-11, P-15, P-21, P-32.

### Enforcement

- **Exists today.** `tools/archcheck` rejects a context-to-context internal
  import with its `cross-context` finding (P-11), and the single `pr-verify`
  job runs it through `make verify`.
  `tools/config/architecture-boundaries.json` carries three named prohibitions
  today — Workflow Operations to any outbound adapter (DDD-004), inbound to
  outbound adapters, and any context to the model-gateway providers — and gains
  one per boundary as each new context package introduces the boundary it
  protects.
- The route-coverage rule that would make an unowned or double-owned surface
  fail the build **does not exist yet**, and clause 3 depends on it. `repocheck`
  today runs five checks — branch naming, hygiene including hard-coded tenant
  identifiers, committed compiled binaries, non-text content, and dependency admission — and none
  of them reads a route
  catalogue. NFR-MNT-009, raised as `Proposed` in WP-0.3, is the row that
  requires the rule, because NFR-MNT-003 requires traceability to a BOM ID, IaC
  unit and requirement rather than enumeration. The rule is built against the
  frozen operation inventory and is G1 evidence; `tools/tracecheck` (WP-1.3)
  does not exist either, and is the command that will fail on an orphan ID, a
  deployable mapping to no BOM component, or a tenant-facing contract without
  `DataScope`. Until both exist, clause 3's amendment is reviewed by a person
  against the merged inventory, and this record says so rather than implying a
  check already catches it.
- **Exists today.** `internal/sharedkernel/tenanttest` supplies the Tenant A /
  Tenant B / Platform triple and `test/tenantisolation` runs the isolation
  suite, which `make test-tenant-isolation` and `make verify` execute with no
  cloud credential (P-32); `PlatformScope` is already a distinct sealed type in
  `internal/sharedkernel`, so a platform cohort cannot be named by a tenant
  value.
- **To be added by the package that introduces the pattern.** The
  authority-binding and migration-reconciliation fixtures that prove one writer
  per cohort, shadow rows non-authoritative and no epoch advance on a projection
  switch do not exist yet, in the Tenant A / Tenant B / Platform family or any
  other: the fence fixtures are a WP-2.5A deliverable and the authority-binding
  tests are G2 evidence under NFR-DAT-001, whose delivering work package WP-0.3
  has not yet assigned; the per-cohort snapshot, delta-replay and reconciliation
  fixtures are WP-8.x deliverables and G8 evidence. Until they exist, no check
  in this repository distinguishes a projection switch from an authority switch;
  clause 7 is held by the gate review.

### Ratified at

G0 ratifies clauses 1–2 and 4–8 as evidence row 6, signed off by the
architecture, product, security, platform and data owners; development plan
section 3.3 additionally names the domain architecture owner for aggregate
boundaries, the tenant platform and security owners for scope, and every
consuming context owner for contracts. Clause 3's amendment is ratified by the
architecture and domain architecture owners before G0 closes; each cohort's G8
ratifies its switch with the domain, data, SRE and security owners.

## Related backlog items

WP-0.1, WP-0.2, WP-0.4, WP-0.6, WP-1.2, WP-1.3, WP-2.4, WP-2.5A, WP-7.3A,
WP-7A.0, WP-7A.5, WP-7A.8, WP-8.x.1–WP-8.x.8, WP-9.4–WP-9.6; G0 evidence rows 3
and 6; roadmap REC-01, REC-02, REC-14 and decision-register row 2; RAID R-01
and R-15, plus roadmap section 8 proposed additions R-24 and R-26, which stay
Proposed until the first rebaseline accepts them; current-platform backlog
items DDD-EDA-029, PLAT-011 and
REL-003, which gate M8 reconciliation and rollback evidence.
