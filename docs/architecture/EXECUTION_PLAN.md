# Execution Plan: Ordered Work, Named Owners and Gate Evidence

Status: Proposed execution instrument. It defines no milestone and no gate,
authorizes no route, resource, retirement or cutover, and moves no gate. It
sequences work that `IMPLEMENTATION_ROADMAP.md`,
`IMPLEMENTATION_PROJECT_PLAN.md`, `DEVELOPMENT_PLAN.md`,
`API_INVENTORY_REWORK.md` and `DEVELOPMENT_SPRINTS_AND_SQUADS.md` already
define; it records twelve judgement decisions as `Proposed` so that the
contract freeze has something to freeze; and it proposes exactly three new
identifiers, all in section 5, each `Proposed` and each allocated from `main`

Last reviewed: 2026-09-11

## 1. Why a fifth plan is a risk, and what keeps this one from becoming one

The package already holds four planning documents. `IMPLEMENTATION_ROADMAP.md`
says which milestones exist and in what order. `IMPLEMENTATION_PROJECT_PLAN.md`
holds the work breakdown, the elapsed ranges, the RACI and the RAID register.
`DEVELOPMENT_PLAN.md` says how a work package is built and what done means.
`DEVELOPMENT_SPRINTS_AND_SQUADS.md` says who holds which stream and at what
cadence. `API_INVENTORY_REWORK.md` §2 diagnoses exactly what happens when a
fifth document re-decides something a fourth already decided: two answers, and
the first client to be written picks one at random.

So this document is deliberately thin in the places the others are thick. It
defines **no** milestone, **no** gate criterion and **no** estimate, and it
re-titles nothing that already has a title. What it contains is the part that is
genuinely missing: an ordered list of the work that stands between today and
G0, each item with an owning squad, an entry condition, a named exit artefact
and the G0 evidence row it closes — plus the twelve judgement decisions the
reconciliation left open, taken and written down, because an unanswered
judgement call is not a scheduling problem and cannot be sequenced around.

Precedence is unchanged. `POOL_MULTI_TENANT_ARCHITECTURE.md` and
`DOMAIN_AND_INTEGRATION_ARCHITECTURE.md` are normative. Where this plan and a
package document disagree, the package document wins and this plan is wrong.
The three new identifiers this plan proposes are listed once, in section 5, and
nowhere else.

## 2. The critical path, in one reading

Four facts determine the order of everything below, and three of them are
easy to miss.

**The contract is the constraint, not the schedule.** 69 of 129 endpoints are
catalogued differently by two branches, 43 of them substantively. No squad can
build a context slice, write a fixture or name a grant until one inventory
exists on `main`. Every item in stage 1 exists to make the contract freeze
possible; nothing in stages 2 and 3 can start before it.

**Twelve judgement calls sit in front of the freeze.** They are not clerical,
so no evidence resolves them; RW-3 *is* taking them, and five of the twelve
change which context owns a target operation. Section 4 takes all twelve as
`Proposed` decisions. That is the single highest-leverage
action available today, and it is reversible: a `Proposed` decision that the
owner overturns costs one inventory regeneration, whereas an open decision
costs every squad that has to guess around it.

**G7 now depends on G7A.** Media cannot be deferred past the full-capability
gate without moving that gate, and G5 releases both M6 and M7A into the same
dashboard build slot and security review capacity (R-24). The slot is scheduled
explicitly at the G5 rebaseline; if capacity is short, M6 precedes M7A.

**The client scope migration blocks G3 and has no owner.** 46 of 129 endpoints
move from `baseline` to a named read grant. It is the only open item that
blocks a gate, it needs identity-provider configuration and an SPA token-request
change, and no work package owns it. Section 5 proposes one.

A fifth fact is not on the critical path but sets its pace: **M0 capacity is
contended.** R-26 records that the current platform ranks G0 (its backlog item
ARCH-001) at P2 behind three P0 reliability items, and REL-003 (PITR and
restore) is what a cutover rollback window depends on. The product owner
sequences those against M0 explicitly at the first rebaseline. Nothing in this
plan changes that ranking, and nothing in it should be read as assuming it away.

## 3. Stage map

Three stages, then the existing wave and sprint machinery takes over unchanged.

| Stage | What closes it | Sprint | Gate |
| --- | --- | --- | --- |
| **Stage 0** — Decisions | Twelve judgement calls recorded; twelve ownership assignments drafted into an ADR | Before S01, or S01 week 1 | — |
| **Stage 1** — W-0 closure | RW-1, RW-2, RW-3, RW-6, RW-7, RF-7 and RF-8′ complete; B-1..B-4 resolved; the twelve G0 evidence rows pointed at accepted evidence | S01–S02 | **G0** |
| **Stage 2** — Contract freeze | One operation inventory on `main`, generated, with every judgement and clerical resolution applied; merge order in section 7 executed | S02–S03 | G0 exit, G1 entry |
| **Stage 3** — Build and cutover | RW-4 and RW-5 at their own gates, RF-4′ as its callers move, then the sprint map and waves W-1..W-8 as already published | S03 onward | G1..G9 |

One conflict inside the reconciliation is resolved here rather than inherited,
because it changes what stage 1 has to contain. §8.2 lists a grant registry and
a projection owner per read as part of W-0's new "one contract" exit criterion,
which would put RW-4 and RW-5 inside stage 1; §7 blocks RW-4 at **G1 evidence**
and RW-5 at **G2 fixtures**, which puts them in stage 3. The later reading is
the one this plan follows, for a mechanical reason: RW-5 needs a frozen contract
to name projections against, and RW-4's `repocheck` rule needs the closed grant
set that only a frozen contract produces. W-0 therefore closes on *one
generated inventory with every resolution applied*; the registry and the
projection owners are the first two things built on top of it. An owner who
prefers §8.2's reading moves both items into stage 1 and G0 waits for them.

Stage 0 and stage 1 overlap by design: RW-1 (the client usage map) is pure
evidence gathering and does not wait for a decision, while RW-2 and RW-3 do.

## 4. Stage 0 — the twelve judgement decisions

Each row below is recorded as **`Proposed`**, with the reasoning that produced
it, so that an owner who disagrees can overturn one row without reopening the
reconciliation. `Proposed` here carries the package's own meaning: a hypothesis
introduced to close a gap, confirmed or replaced at G0. Five of these are
context-ownership decisions and do not stand alone — they belong in the ADR in
section 5.3, together with the two clerical class-B rows and the disposition's
original five unowned surfaces, for twelve assignments in one record.

| # | Endpoint or group | Decision (`Proposed`) | Why this and not the alternative | Recorded by |
| --- | --- | --- | --- | --- |
| **K-01** | `GET /x/preview` | **Port to Acquisition** as a `CMD-ACQ-002` dry-run. The dedup result the current route returns does **not** port | The fact produced is a fetched raw item, and Acquisition owns what a raw item is. Mapping an acquisition preview onto a *publication* preview puts one word on two meanings in two contexts, which is the boundary test's stop condition. The dedup result is Duplicate resolution's decision | SQ-DEC, with the Acquisition domain owner |
| **K-03** | `POST /cpo-pricing-engine/pipeline/tenants/run` | **Edge-alias with a published removal date**, conditional on RW-1 finding a caller; **retire** if RW-1 finds none | A silent `404` to an unknown caller is worse than a translated alias for one window. The word *tenant* in this path is the most misleading string in the current contract and must not survive the window. This is the only `edge-alias` in the disposition | SQ-DEC after RW-1; Product owner confirms the removal date |
| **K-05** | `GET /health/verbose` | **Port as `health.verbose`** under a platform-operations grant, with the outbound probes removed and reissued as scheduled synthetic checks | The probes are egress in a request path (P-22) and become synthetic checks either way. The control that matters is the grant, not the absence of a route. NFR-OBS-009 already requires verbose health to sit behind an operations scope | Security owner with the API owner |
| **K-08..K-10** | `GET /pipeline/runs/{runId}/logs/page`, `GET /system/logs/page`, `GET /system/logs/recent` | **Retire all three.** `runs.trace.get` is kept as the redacted evidence read | Raw run logs carry prompts, upstream bodies and error text; streaming them to a browser is a data-minimization problem (NFR-CMP-002) before it is an operability one. An in-product log view would need its own grant and a redaction contract, and neither document has written one. One decision, three rows | Product owner with the security owner; it is open decision 4 in `API_INVENTORY_REWORK.md` §10 |
| **K-23** | `GET /taxonomy/packs` | **Content and editorial owns it** | Content owns taxonomy and variants; Acquisition consumes packs for signal scoring but does not author them. The packs are `PlatformScope` reference facts, so the read is served from the read model either way — what the decision settles is who may change them. This is the one of the five unowned surfaces that the re-cut *moves* | ADR, section 5.3 |
| **K-24** | `POST /articles/enrich/backfill` | **Split by layer: Workflow issues the run** (`runs.start` with a backfill run type), **Content owns the per-article command** (`CMD-CNT-001` fan-out) | A bounded backfill over a day window is a run with progress, retry and a receipt — Workflow's aggregate. Keeping it a Content API call grows a run model inside Content that Content does not own, which is an invariant with no owner | ADR, section 5.3 |
| **K-25** | `POST /newsletter/{id}/news/{articleId}/approval` | **Newsletter owns it** (`newsletters.items.approval`) | Newsletter owns which approved articles make an edition and in what order; Publishing owns whether an approved revision may leave the platform. Approving an item inside a newsletter is edition membership. The current platform already draws this line and catalogues the route under Newsletter | ADR, section 5.3 |
| **K-26** | `POST /newsletter/{id}/manual-posted` | **Split into two operations in two contexts**: Newsletter's lifecycle transition, and Publishing's `publications.record-external-effect` | The route does two things owned by two contexts: it moves the newsletter to posted *and* records that an irreversible external effect happened. One call, two authorities, is the pattern finding A-6 exists to remove. Neither source document proposes this split — it is the one row where the reconciliation's own answer is new | ADR, section 5.3 |
| **K-29** | `GET /pipeline/runs/{runId}/output` | **The join moves to the read model; Workflow keeps identity references only** — say both explicitly in the operation note | The current route joins `daily_posts`, `articles` and `newsletter_documents`, which is finding A-11 and must not port. Output *references* are part of the run resource; the *join* is a projection. Left implicit, an implementer rebuilds the join inside `runs.get` | ADR, section 5.3 |
| **K-33** | `GET /epdk/brands` versus `GET /cpo-pricing-engine/cpos` | **Keep them as two operations** — `cpo.reference.brands` and `cpo.operators.list` | `/epdk/brands` returns network-operator brands from the EPDK upstream; the other returns the canonical local CPO registry seeded from the EPDK licence CSV. Two reference families, two provenances, two refresh paths. Collapsing them destroys the ability to say which upstream said so, which is the point of an anti-corruption read facade | SQ-DEC with the CPO domain owner |
| **K-37** | `POST /newsletter/{id}/approve-convert-tr` | **Split**: `CMD-AI-001` model conversion, then `newsletters.approve`. The `markSourcesFetchedForRun` call into Workflow does **not** port | Model output is advisory and cannot advance a version by itself (P-23); folding it into the approval body makes an approval that depends on an inline model call. The cross-context call through an injected dependency is a boundary violation that must not survive the port | SQ-DEC with the Newsletter and Workflow domain owners |

Two cautions on using this table.

- **K-03 is conditional, and the condition is RW-1.** It is the one decision
  here that cannot be closed by reasoning. Recording it as "edge-alias unless
  no caller exists" is the decision; RW-1 supplies the fact. Do not apply it to
  the inventory before RW-1 reports.
- **K-08..K-10 is the only conflict where the two source documents disagree
  about what the product *is*,** not about where a route lives. The
  recommendation above is defensible and is not obviously correct; it is the
  row most likely to be overturned, and overturning it is cheap while the
  contract is still unfrozen and expensive afterwards.

## 5. New identifiers this plan proposes

Three, and no more. All are allocated from `main` immediately before the pull
request that introduces them, re-checked after any rebase, and never reused. If
a concurrent branch has taken a number, the number changes and the content does
not.

### 5.1 One M0 work package — client scope migration

`API_INVENTORY_REWORK.md` M-2 and RW-6 identify work that blocks G3, the first
tenant-facing read, and that no work package owns. B-4 records the same thing
from the delivery side. M0's published packages run WP-0.0 through WP-0.7, so
the next free number is **WP-0.8**.

| Field | Value |
| --- | --- |
| Proposed ID | **WP-0.8 Client scope migration** |
| Milestone | M0 |
| Squad | SQ-DEC allocates; the security owner and the API owner hold it jointly |
| Why it is M0 and not M2 | It changes the identity-provider client configuration and the SPA token request, both of which are decided by the identity ADR and must be settled before any grant is spelled into the contract |
| Scope | For each of the 46 endpoints moving from `baseline` to a named read grant: the grant itself, the client-scope change, and an IDOR fixture. Three artefacts per endpoint, not a configuration edit |
| Depends on | The identity ADR (serverless ADR-0006 in file numbering, decision 6 in the roadmap register), because the grant model follows the token model |
| Blocks | **G3.** It is the only item in the reconciliation that blocks a gate |
| Closes in M0 | The grant per endpoint, the client-scope change and the identity-provider configuration decision |
| Proves at G3 | The 46 reads answer under their named grants against a live tenant, with paired Tenant A / Tenant B / Platform fixtures that fail when the grant is removed. An M0 package whose proof arrives at M3 is normal here — G0 accepts the decision and the configuration, G3 accepts the measurement |
| Requirements | NFR-SEC-001, NFR-TEN-004, NFR-TEN-001 |

### 5.2 Two requirement rows, raised in WP-0.3

Both come from `API_INVENTORY_REWORK.md` §6A.3: the reconciled contract relies
on two rules that no requirement states, so W-0's new "one contract" criterion
is not mechanically checkable against the register as it stands.

| Proposed ID | Row | Why it does not exist today | Family position |
| --- | --- | --- | --- |
| **NFR-CAP-009** | Page and result-set bounds — every list operation bounds `limit` (1–100) and returns an opaque signed cursor; an unbounded list is a violation | NFR-CAP-001 bounds *bytes* (API body and payload DTO ≤256 KiB), never *records*. The API conventions specify the limit; nothing makes exceeding it a violation | CAP currently runs 001..008 |
| **NFR-MNT-009** | Route and operation coverage — every `/v1` route resolves to exactly one operation in the generated inventory and one OpenAPI path entry; `repocheck` fails otherwise | NFR-MNT-003 requires every API to map to a BOM ID, IaC unit and requirement, enforced by `tracecheck`. That is traceability, not enumeration. `repocheck`'s route-catalogue coverage rule therefore enforces a rule no requirement states | MNT currently runs 001..008 |

One honest gap, recorded here because it affects both rows: **the register
documents how to change a row's value and not how to add a row.** §16 governs
`Stated` values, `Proposed`-to-`Stated` promotion, relaxation and measured
results; §1 names WP-0.3 as where owners are assigned. The only intake path the
register shows by example is the MED family, which entered through WP-0.0 from
an upstream package document with the source updated in the same pull request.
These two rows follow that example inside WP-0.3, the requirements baseline
package, and the intake gap itself is worth a line in WP-0.3's own output.

A third defect belongs in the same WP-0.3 pass but gets no identifier here,
because it is a miscitation rather than a missing rule.
`API_INVENTORY_REWORK.md` §6A.2 cites NFR-DAT-001 for "an expected version on
every change; a strong reload before a command decides". NFR-DAT-001 states
single authority — exactly one writer per scope, context and epoch — and says
nothing about optimistic concurrency. Either a row states the rule or §6A.2
cites a different one; section 8 flags it at the point of use.

### 5.3 One ADR — the ownership assignments

RF-8′ calls for an "ADR amendment", which presumes an ADR to amend. None of
serverless ADR-0001..0015 is recorded, so there is nothing to amend yet. The
assignments belong in the decision that already owns the subject: **decision 2
in the roadmap register, bounded-context extraction order and data ownership**,
authored by WP-0.4 and needed by G0. A new number would put context ownership
in two places.

It carries **twelve** ownership assignments:

| Source | Count | Rows |
| --- | --- | --- |
| The disposition's five unowned surfaces (A-4) | 5 | `/taxonomy/packs`, `/stats`, `/scheduler/jobs/*`, `/epdk/*`, `/x/api-request` |
| Class-B ownership resolutions from the reconciliation | 7 | K-23, K-24, K-25, K-26, K-27, K-28, K-29 |

Five of the seven class-B rows are judgement calls (K-23, K-24, K-25, K-26,
K-29) and two are clerical (K-27, K-28: a CPO source config is not Acquisition's
platform source definition — different aggregates, different contexts,
separately permissioned tables and roles). `API_INVENTORY_REWORK.md` §10.1
names four rather than five because K-29 assigns a read to the read model
rather than to a business context; §8.2's count of twelve is the one to use,
and the difference is worth stating in the ADR so that a reviewer does not
reconcile it twice.

Note that `/taxonomy/packs` is the one of the five that the re-cut **moves**
(Acquisition to Content, per K-23); the other four are confirmations. And the
three log routes moving from Workflow to Observability are a re-cut of an
already-owned surface, not one of the five — they need the owning contexts'
agreement, not an ADR, and under K-08..K-10 they retire instead.

## 6. Stage 1 — the ordered work that closes W-0 and G0

The order below is the dependency order, not a wish. Items with the same rank
are genuinely independent and can run together.

| Rank | Item | Squad | Entry condition | Exit artefact | Closes |
| --- | --- | --- | --- | --- | --- |
| 1 | **RW-1** Client-to-route usage map — dashboard bundle, `ui/`, the three MCP servers, the Prometheus scrape config, `package.json` scripts | SQ-DEC, fanned out one agent or engineer per client | None. This is evidence gathering and blocks on nothing | A caller list per route, in `docs/current-platform/` | G0 row 3; unblocks K-03, every retirement, W-8 blast radius |
| 1 | **B-1** Name a person against every RACI row | Product owner | None. Nothing here can substitute for it | Named people with on-call and approval identity | **G0 row 10** |
| 1 | **RF-7** Reconcile the two drift items — add `catalog.product.changed` and `pipeline.operation.requested.v1` to the eventing catalogue; reconcile 47 against 48 collections | SQ-DEC | None | Corrected current-platform evidence | G0 row 3 (A-15) |
| 2 | **Stage 0 decisions recorded** — section 4, all twelve | SQ-DEC | None; section 4 is the draft | Twelve `Proposed` decisions with rationale and owner | Unblocks RW-2, RW-3 |
| 2 | **RW-7** Six-endpoint addendum to the frozen snapshot, as a dated note rather than an edit | SQ-DEC | None | A dated addendum in `docs/current-platform/` | WP-0.1 sign-off; keeps the verifier's frozen-snapshot check green |
| 3 | **RW-3** Apply the twelve judgement decisions | SQ-DEC | Stage 0 recorded; K-03 additionally waits on RW-1 | Decisions applied to the inventory | Contract freeze |
| 3 | **RF-8′ / ADR** Twelve ownership assignments — section 5.3 | SQ-DEC, architecture owner | K-23..K-26, K-29 decided | One ADR record, `Proposed` then accepted at G0 | **G0 rows 3 and 6**; W-0 exit criterion 3 |
| 3 | **B-3** Author ADR-0001..0015; review ADR-0016..0020 | SQ-DEC, WP-0.4 | None, but the identity ADR gates WP-0.8 | ADR records with status | **G0 row 6.** Until the identity ADR is recorded, NFR-SEC-001 stays `Stated / Decision pending (binding model)` and NFR-SEC-002, NFR-TEN-004 and NFR-SEC-009's TTL values stay `Proposed` — so the token class, token lifetime, staleness window and capability TTLs are all open |
| 4 | **RW-2** Apply the clerical resolutions to the target catalogue: 26 class-E names adopted, 6 class-D endpoints added, K-02, K-04, K-06, K-07, K-11..K-22, K-27, K-28, K-30..K-32, K-34..K-36 | SQ-DEC — **lands alone** | RW-3 decided, so one edit pass applies both | One regenerated inventory and OpenAPI skeleton | **Contract freeze.** W-0 exit criterion "one contract" |
| 4 | **B-4 / WP-0.8** Client scope migration — allocate, own, schedule | SQ-DEC allocates; security and API owners hold | Identity ADR drafted | A work package with a named owner in the roadmap | **G3** |
| 5 | **WP-0.3 rows** Raise NFR-CAP-009 and NFR-MNT-009 | SQ-DEC | RW-2 applied, so the rules the rows describe have a subject | Two register rows, `Proposed`, with owners | **G0 row 5**; makes "one contract" checkable |
| 6 | **B-2** Confirm the merge order in section 7 and execute it | Architecture owner | Ranks 1–5 complete | One contract on `main` | **G0 row 1** |

Ranks 1 and 2 need no decision and no merge and can start the day this plan is
read. Rank 3 is the gate: everything after it waits on twelve sentences that
only an owner can write.

One correction to carry into RW-2: **the class-E count is 26, not 25.**
`API_INVENTORY_REWORK.md` RW-2 reads "25 class-E names adopted", while §3's
class table, §4's precedence rule and §5.5's mapping all say 26. §5.5's
seventeen rows expand to twenty-six operations, because the five
publisher-connection names and five paired rows each cover more than one
operation. Twenty-six is the figure to apply, and two rows carry the stale
figure and need the fix: RW-2's own text and finding C-4.

### The three items that follow the freeze

These belong to stage 3 and are listed here because their dependency runs
through the table above, not because G0 waits for them. Reading them as G0 work
is the §8.2-versus-§7 conflict resolved in section 3.

| Item | Squad | Entry condition | Exit artefact | Gate |
| --- | --- | --- | --- | --- |
| **RW-4** Grant registry as data — one file, one spelling, one owner per grant — plus the `repocheck` rule that every operation's grant resolves in it | SQ-PLAT, `tools/config/` | RW-2 merged, so the grant set is closed | One enumerated registry and one check | **G1 evidence.** NFR-MNT-009 |
| **RW-5** Projection-owner and obligation columns — for every read, the projection it reads and the context that writes it, or `authoritative` plus the owning command API; plus the per-operation obligations in section 8 | SQ-BIZ and SQ-MED, one squad per context, against a frozen contract | RW-2 merged. Genuinely parallel only after that | Two new inventory columns, complete for every operation | **G2 fixtures.** Answers C-8 and C-11 |
| **RF-4′** Retire five compatibility stubs: `POST /pipeline/run`, `POST /pipeline/run/async`, the two `post-to-x` 409 stubs, and `POST /x/api-request` | SQ-MIG, current platform | RW-1 confirms no caller, and the caller has moved | Stubs removed | W-3 and W-5, so M4 and M6 |

### What stage 1 does not close

Seven of the twelve G0 evidence rows are untouched by everything above, and
naming them prevents a false reading of progress: row 2 (PR #2 disposition),
row 4 (workload dataset manifest with tenant skew and Media dimensions,
recorded *before* the benchmarks), row 7 (compute and TCO benchmark against
pre-recorded thresholds), row 8 (first-context go/no-go), row 9 (current
source and render views under the pinned renderer), row 11 (cost worksheet) and
row 12 (repository licence). `docs/gates/G0.md` assigns them to WP-0.0, WP-0.2,
WP-0.4, WP-0.5, WP-0.6 and WP-0.7, except row 12, which it assigns to the owner
directly; all seven are unaffected by the contract reconciliation. G0 opens
when all twelve rows point at accepted evidence and every RACI row has a name —
not when the contract is frozen.

## 7. Stage 2 — merge order

This is the part that cannot be parallelised, and it is the direct remedy for
the failure that produced two inventories. Pull request numbers are the live
ones in `COPUR/daily-ev-news-serverless-go`, where **seven** requests are open:
five are cut from `main` at the same base commit, #8 is chained to #6, and #2
predates them. `API_INVENTORY_REWORK.md` §2 counts six because it was written
before #9 — the reconciliation's own pull request — existed; the order below is
its §8.1 order with that number filled in.

| Order | Pull request | Why here |
| --- | --- | --- |
| 1 | **#7** current-platform evidence and disposition | Touches no contract; it is the fresher evidence and everything else cites it |
| 2 | **#6**, then **#8** skills | #8 is chained to #6 and must follow it |
| 3 | **#9** the reconciliation, and this plan chained to it | Merges as the decision record once section 4's judgement calls are answered |
| 4 | **#5** the contract — **last, with RW-2 and RW-3 applied** | One contract change, one author, one review. Everyone else rebases onto it |
| 5 | **#4** Go code and **#2** diagrams | Independent of the contract; merge whenever reviewed |

Three mechanical rules travel with this order and are not negotiable at any
rank. `ARTIFACT_MANIFEST.sha256` is regenerated on each rebased tip and two
manifests are never merged — every concurrent branch conflicts on it by
construction, which is expected. Requirement, BOM, `DIA-` and `ADR-`
identifiers are allocated from `main` immediately before opening each pull
request and re-checked after any rebase. And no branch proposes an operation
name that is not in the contract inventory on `main`.

**The rule to adopt for the rest of the programme, or to reject explicitly:**
the API contract, the shared kernel, `tools/config/*.json` and identifier
allocation land alone and everyone rebases. The alternative is not "faster" —
it is reconciliation passes like this one as a recurring cost.

## 8. What every ported operation acquires — the runnable form

`API_INVENTORY_REWORK.md` §6A states the obligations in prose and observes
(C-11) that no document states them per operation, so the work is absent from
every estimate built from them. RW-5 adds the column; this is the checklist
that column encodes. It is an extension of the definition of ready in
`DEVELOPMENT_PLAN.md` §9.1 applied at operation granularity, and it adds no
requirement of its own — every line that can cite a row cites one, and the four
that cannot are marked.

**Every tenant-member operation** — all six of §6A.1

- `TenantContext` derived from a verified admission decision before any
  repository or provider call; a path tenant value is a consistency assertion
  only — NFR-SEC-001, P-07
- An explicit `DataScope` on the key, GSI partition, object key, cache key,
  event, idempotency claim, usage record and model task — NFR-TEN-003
- Paired Tenant A / Tenant B / Platform positive and negative fixtures that
  fail when the scope is removed — NFR-TEN-001, SLO-ISO-01
- A usage reservation before any capability or budgeted work, settled or
  expired — NFR-TEN-005
- New commands blocked within the staleness window after a membership removal,
  suspension or entitlement reduction — NFR-TEN-004
- Evidence preserved under suspension, and a holding registered before any copy
  exists — NFR-TEN-006, P-10
- Item, transaction, payload and envelope sizes inside the internal budgets —
  NFR-CAP-001

**Every read**, additionally

- A named query with a fixture, selectivity and skew estimate **before** the key
  or GSI exists — P-16
- A named projection with an owning context that writes it, or `authoritative`
  plus the owning command API — M-4, M-5; RW-5 is what adds the column
- Evidence reads declared as evidence: run traces, dedup runs, CPO reviews,
  proposals and newsletter versions are immutable evidence owned by the
  producing context, and copying them into a shared projection duplicates the
  authority — M-5, no requirement row today
- Bounded page size and an opaque signed cursor — NFR-CAP-009 once raised

**Every command**, additionally

- A scope-qualified idempotency identity with the canonical request hash; a
  replay returns the original outcome — NFR-DAT-003
- An expected version, and a strong reload before the command decides —
  §6A.2 cites NFR-DAT-001, which states single authority and carries no
  optimistic-concurrency rule. The obligation is right and the citation does
  not support it; raise the mismatch in WP-0.3 rather than propagating it
- Aggregate state and outbox intent in one transaction; a durable inbox claim
  committed with every consumer effect — NFR-DAT-002, P-15

**Every `→202` reshape**, additionally — this is the invisible half

- A durable intent committed **before** the queue send — §6A.2, no requirement
  row today
- A status resource the caller can poll — §6A.2, no requirement row today
- A worker that claims each unit — §6A.2, and NFR-DAT-002 for the claim itself

Three components where the current route had one handler. Every port carries
the first group plus the group for its kind, with two carve-outs the
disposition states explicitly: the bounded public health surfaces and the
identity-protocol surfaces are not tenant-member operations and acquire the
first group only where it applies. The `→202` rows carry the fourth group on
top, and it is the group missing from every estimate built from the register as
it stands.

One contradiction to settle rather than inherit, because an implementer will
hit it on the first status route. `API_INVENTORY_REWORK.md` K-41 describes the
command-status read as a **caller-bound, minimized projection**, and
`C4_AND_SEQUENCE_VIEWS.md` DIA-045 annotates the same read as
**`CommandStatus` (authoritative, not a projection)**. Both cannot hold. The
resolution belongs with the projection-owner column in RW-5 and not in either
document's prose: the status read is the one read whose freshness is part of
its contract, so if it is served from a projection the projection's freshness
bound is the answer, and if it is authoritative the owning command API serves
it. Pick one per operation and write it in the column.

**Every irreversible external effect**, additionally: a receipt before the
effect, ordered per connection, with `uncertain` as an outcome rather than a
retry — NFR-SEC-013, SLO-PUB-01.

**Every `platform.*` operation** acquires more, not less: an explicit target
resolved through Tenant Management, a required reason, MFA and TTL policy, and
an immutable audit record naming actor, target scope and reason —
NFR-SEC-012, NFR-SEC-014.

## 9. Stage 3 — where the remaining items land

The sprint map and the waves are unchanged. This table only places the
reconciliation's own items on them; everything else is already published.

| Sprint | Milestone | Reconciliation items landing here | Gate |
| --- | --- | --- | --- |
| S01–S02 | M0 | Stage 0 decisions; RW-1, RW-3, RW-7, RF-7, RF-8′ ADR, B-1, B-3; WP-0.8 allocated and owned | **G0** |
| S02–S03 | M0 exit, M1 entry | RW-2, B-2 merge order, the WP-0.3 rows | Contract freeze |
| S03–S04 | M1 | RW-4 grant registry and its `repocheck` rule | **G1** |
| S05–S07 | M2 | RW-5 projection owners and obligations, per context | **G2** |
| S08–S09 | M3 | WP-0.8 **proved** — the 46 reads answer under their named grants against a live tenant | **G3** |
| S10–S11 | M4 | K-01's Acquisition preview built; RF-4′ retirements begin as callers move (W-3) | **G4** |
| S12–S14 | M5 | K-24's Workflow-issued backfill run, fanning out the Content command | **G5** |
| S15–S17 | M6 ∥ M7A | K-25, K-26 and K-37 built as decided; RF-4′ completes (W-5) | G6, G7A |
| S18–S20 | M7 | K-03's alias removal date reached or the row retired; K-05 and K-33 land in the CPO and operations surfaces | **G7** |
| S21+ | M8 | RW-1's caller map supplies each cohort's blast radius | **G8** per cohort |

Two placements are worth stating rather than inferring. **RW-5 is the only
genuinely parallelisable piece of the contract work** — one agent or engineer
per context, each naming its own context's projections against a frozen
contract. RW-2, RW-3 and RW-4 are not: one contract with three authors produces
three contracts, the boundary is what RW-3 is deciding, and RW-4 is a
serialization point by definition because it binds every squad at once. And
**K-03's removal date is the only item on this plan with an external deadline
shape**; it is set when the alias ships, not when it is removed.

## 10. What would make this plan wrong

- **B-1 is unresolved and nothing here substitutes for it.** Squads are role
  assignments, not names. Every ownership column above reads as a role, which
  G0 row 10 makes an explicit blocker. If the programme runs stage 1 with
  unfilled RACI rows it will produce artefacts without accountable owners,
  which is the same failure in a different costume.
- **Twelve `Proposed` decisions are not twelve accepted decisions.** They are
  reversible on purpose. If the owner overturns several, RW-2 and RW-3 are
  reapplied as one pass, not renegotiated row by row.
- **RW-1 may change K-03 and several retirements.** Between twenty-two and
  thirty-two retirements and at least one edge alias currently have no caller
  check; the range is wide precisely because the judgement calls move rows into
  and out of `retire`. If RW-1 finds a caller where none was assumed, the
  disposition changes and the RF-4′ row moves with it.
- **M0 capacity is contended and the ranking is not this plan's to set.** R-26
  names REL-001, REL-002 and REL-003 as P0 ahead of G0's own backlog item, on
  the same team. REL-003 is what a rollback window depends on.
- **R-24 is scheduled, not solved.** M6 and M7A share the dashboard build slot
  and security review capacity after G5. The slot is scheduled at the G5
  rebaseline; if capacity is short, M6 precedes M7A.
- **Gate citation ambiguity survives.** The gate matrix in
  `NON_FUNCTIONAL_REQUIREMENTS.md` §15 is a summary and not a complete inverse
  of the per-row Gate column — NFR-TEN-001 and NFR-SEC-006 each say "G1–G9" in
  their own row while the matrix lists them under one gate. Cite the row, not
  the matrix, when a single requirement is the question.

Nothing above is a disagreement about the architecture. The two branches agree
on the Pool baseline, the context map and every principle; the whole of this
plan exists because nobody owned the inventory. Section 7's rule is the part
that stops it recurring, and it is the only part of this document that is worth
adopting even if every other row is rewritten.

## 11. Verification performed

- Every work package, gate, milestone, wave, finding, conflict, refactor,
  risk and principle identifier cited here resolves to a row in
  `IMPLEMENTATION_ROADMAP.md`, `IMPLEMENTATION_PROJECT_PLAN.md`,
  `DEVELOPMENT_PLAN.md`, `ARCHITECTURE_PRINCIPLES.md`,
  `NON_FUNCTIONAL_REQUIREMENTS.md`, `ROUTE_TO_OPERATION_DISPOSITION.md` or
  `API_INVENTORY_REWORK.md`. No allocated identifier is invented except the
  three in section 5, each marked `Proposed` and each carrying its allocation
  rule. Pull request numbers are read from the repository, not from a document.
- Requirement statuses follow the register's own vocabulary — `Stated`,
  `Proposed`, `Decision pending`. The register has no `Accepted` status and
  none is used here for a requirement.
- The twelve G0 evidence rows are checked against `docs/gates/G0.md`, which
  records `Status: Not held` with every row `Accepted: No`; section 6 and its
  closing subsection distinguish the rows this plan's work closes from the
  seven it does not.
- WP-2.9 is not cited: the roadmap states it is not created and M7A is the only
  new milestone. WP-0.8 is proposed as the next free M0 number after WP-0.7.
- ADR references name their numbering space. The serverless repository files run
  `ADR-0001..ADR-0021`, of which `ADR-0016..0021` exist today; the roadmap's
  decision register uses bare `ADR-1..ADR-19`; the current platform keeps an
  independent accepted `ADR-0001..ADR-0021` series on its own subjects, of
  which `ADR-0015..0021` govern the MCP capabilities WP-0.1 must disposition.
- Four inherited defects are recorded rather than propagated: the class-E count
  of 25 in RW-2 and C-4 against 26 everywhere else; `NFR-DAT-001` cited in §6A.2
  for an obligation it does not state; the §8.2-versus-§7 disagreement over
  whether RW-4 and RW-5 are W-0 exit criteria; and K-41 against DIA-045 on
  whether a command-status read is authoritative or a projection. Each is
  named where it bites, with the reading this plan follows and why.
- No `.puml` file and no file under `diagrams/rendered/` is added or changed,
  and no file is added under `docs/aws-serverless/`, so the package-provenance
  count that `scripts/verify_artifacts.py` asserts (36 files, 15 documents, 1
  catalogue, 10 PlantUML sources, 10 rendered SVGs), the frozen source and
  render pairs and the SHA-pinned current-platform snapshots are unaffected.
  `ARTIFACT_MANIFEST.sha256` is regenerated on the rebased tip, last.
- This document contains no Markdown link, so it adds no local-link surface to
  the integrity check; document references are inline paths.
