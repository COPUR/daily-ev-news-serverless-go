# API Inventory Rework: Reconciliation, Assessment and Migration Sequence

Status: Proposed reconciliation of two parallel API inventories; it authorizes
no route, operation, retirement or cutover, and it is a decision input with a
deliberately short life — once its resolutions are applied to the target
catalogue and its generator inventory, this document becomes the review record
for that change

Last reviewed: 2026-09-10 (revision 2: bound to the requirement register,
per-operation obligations added in section 6A, internal counts reconciled)

## 1. What this document is, and why it is not a third catalogue

The obvious reading of "rework the API inventory" is to re-cut the 129 current
endpoints against the target contexts and write the result down. That work has
been done — twice, in parallel, on two branches that have never seen each
other. Doing it a third time would produce a third answer.

So this document does the thing that is actually missing: it **reconciles the
two inventories into one**, names every place they disagree, resolves what can
be resolved from evidence, marks what only the owners can decide, and puts the
refactor and migration work in an order that survives the fact that five pull
requests are open against the same base commit.

| Artefact | Where | Evidence date | What it is |
| --- | --- | --- | --- |
| **T** — target catalogue | `docs/api/API_CATALOGUE.md`, pull request #5, branch `docs/api-catalogue-v1` | 2026-09-07 | 139 `/v1` operations with signatures, 8 security profiles, an OpenAPI 3.1 skeleton in 12 path files, and a generator under `scripts/api_catalogue/`. Maps **128** current routes and capabilities |
| **C** — current inventory | `docs/current-platform/API_CATALOGUE_BY_BOUNDED_CONTEXT.md`, pull request #7 | 2026-09-08, `daily-ev-news-agent` @ `07fc717` | 129 REST endpoints, 6 listeners, 11 MCP tools, 16 topics, 48 collections, 3 jobs, 30 adapters, re-cut by owning context |
| **D** — disposition | `docs/current-platform/ROUTE_TO_OPERATION_DISPOSITION.md`, pull request #7 | 2026-09-09 | Disposition for all **129**, 17 findings (A-1..A-17), 47 claimed BOM gaps, refactor items RF-1..RF-9, migration waves W-0..W-8 |
| **S** — frozen snapshot | `docs/current-platform/API_CATALOGUE.md`, on `main`, SHA-pinned by the verifier | 2026-08-27 | The route-level snapshot **T** was built from |

Companion documents produced with this revision:
`docs/architecture/C4_AND_SEQUENCE_VIEWS.md` (DIA-040..052, source-only views
of the operations described here) and
`docs/architecture/DEVELOPMENT_SPRINTS_AND_SQUADS.md` (who does the work in
section 7 and in what order).

Precedence is unchanged: `POOL_MULTI_TENANT_ARCHITECTURE.md` (identity, scope,
admission) and `DOMAIN_AND_INTEGRATION_ARCHITECTURE.md` (operation BOM,
commands, events) are normative. Where **T** and **D** disagree, this document
says which one this package should follow and why.

## 2. Why the inventory exists twice

**T** was branched from `main` at `03e24def` on 2026-09-08. **D** was branched
from the same commit on 2026-09-09. Neither branch merged, so **D** could not
see **T**: it read the operation BOM in `DOMAIN_AND_INTEGRATION_ARCHITECTURE.md`
section 6, found 37 operation families, and concluded that 47 more were needed.
**T** had already added 67. About four fifths of **D**'s "missing operations"
list was closed a day before it was written, under different names.

This is not a mistake by either author. It is the failure mode
`ev-multi-agent-ownership` names directly:

> Does anything appear twice under two names because two agents solved the same
> problem independently? That is the most common artefact of fan-out and the
> easiest to fix early.

and it happened for the reason that skill gives: **a contract is a
serialization point.** The rule is *kernel and tooling first, then contracts,
then the parallel context slices, then documents and the manifest*. Here the
API contract was not a serialization point; it was a branch. Six pull requests
are open, five of them cut from `main` at `03e24def` (#2 is older) and one
chained to another branch:

| PR | Branch | Base | Touches |
| --- | --- | --- | --- |
| #2 | `codex/pool-usecase-diagrams` | `main` | Diagram proposals |
| #4 | `feature/cpointelligence-epdk-read-pilot` | `main` | Go code, CPO read pilot |
| #5 | `docs/api-catalogue-v1` | `main` | **The contract** (`docs/api/`, OpenAPI, generator) |
| #6 | `docs/newsroom-domain-and-multi-agent-skillset` | `main` | Skills |
| #7 | `docs/wp-0.1-route-to-operation-disposition` | `main` | Current-platform evidence and disposition |
| #8 | `docs/aws-well-architected-and-saas-tenancy-skills` | **#6** | Skills (chained; #6 must merge first) |

Every one of them changes `ARTIFACT_MANIFEST.sha256`, which conflicts on every
concurrent branch by construction. That is expected and is handled by
regenerating on the rebased tip. The contract divergence is the one that is not
self-correcting, because two merged catalogues do not produce one contract —
they produce two, and the first client to be written picks one at random.

**Rule proposed for the rest of the programme:** the API contract, the
shared kernel, `tools/config/*.json` and identifier allocation land alone and
everyone rebases. No branch proposes an operation name that is not in the
contract inventory on `main`.

## 3. How far apart the two inventories are

**T** counts 128 rows; **C**/**D** count 129 REST endpoints. The numbers are
not comparable as printed, and the reconciliation is exact:

| | Rows |
| --- | ---: |
| **T** section 10 total | 128 |
| less 4 MCP capability rows and 1 `/api` second-mount row | −5 |
| **T** REST endpoints | **123** |
| **D** REST endpoints | **129** |
| **Endpoints absent from T** | **6** |

The six are `POST /pipeline/operations/preview`, `POST /pipeline/operations/prepare`,
`POST /pipeline/operations/accept`, `GET /pipeline/operations/{commandId}/status`,
`GET /ready` and `GET /metrics`. All six exist in the current platform; four of
them are the *governed operator command* path — preview, prepare with a
digest-bound confirmation phrase, atomic accept, caller-bound status — which is
the single most target-shaped thing the current platform does. They are absent
from **T** because **S**, the frozen snapshot it was built from, was reviewed on
2026-08-27 — twelve days before the by-context evidence was gathered on
2026-09-08.

Across the 129 endpoints:

| Class | Endpoints | What differs |
| --- | ---: | --- |
| A | 22 | **Disposition** — the two documents assign a different one of the six words |
| B | 7 | **Owning context** — same disposition, different context owns the target operation |
| C | 8 | **Target operation semantics** — same owner, materially different operation |
| D | 6 | **Absent from T** |
| E | 26 | **Name only** — same disposition, owner and semantics, different operation name |
| — | 60 | Agree in substance and in name |
| **Total** | **129** | |

**69 of 129 endpoints (53%) are catalogued differently by the two branches**, of
which 43 differ substantively. That is the number that matters for the contract
freeze: it is not a tidy-up, it is the contract.

Method: classes A–D were enumerated endpoint by endpoint and every row is named
in section 5. Class E lists every naming difference found in a row-by-row
comparison of the two disposition tables; if RW-2 finds a further one it moves
from the balance into class E without changing classes A–D or the substantive
count of 43.

## 4. Which artefact wins, and the rule behind it

Neither wins outright. The rule that settles it cleanly:

> **The artefact with the executable generator wins the naming. The artefact
> with the fresher evidence wins the facts.**

- **T** owns names, paths, profiles and signatures, because its inventory is
  already mechanized (`scripts/api_catalogue/generate.py` regenerates both the
  Markdown and the OpenAPI skeleton) and because WP-1.3's `repocheck` route
  coverage will read that inventory. A name that is not in the generator is a
  name that will drift.
- **C**/**D** own the current-platform facts: the endpoint set, the effect
  column, the security posture and the boundary violations. **T**'s snapshot is
  twelve days older and provably incomplete.

Applying the rule mechanically resolves all 26 class-E naming conflicts (adopt
**T**'s name) and all 6 class-D absences (add them to **T** from **D**'s rows).
Classes A, B and C need judgement, and section 5 separates the clerical ones
from the ones that are genuinely the owners'.

## 5. Conflict register

**Clerical** means one side is demonstrably stale, internally inconsistent, or
misusing the fixed disposition vocabulary; the resolution follows from evidence
and needs no owner decision. **Judgement** means both readings are defensible
and the resolution is an owner decision — a recommendation is given, but it is
a recommendation.

### 5.1 Class A — different disposition (22 endpoints)

| # | Endpoint | T | D | Kind | Resolution |
| --- | --- | --- | --- | --- | --- |
| K-01 | `GET /x/preview` | retire → "publications.prepare output" | port → Acquisition `CMD-ACQ-002` dry-run | **Judgement** | **Port to Acquisition.** The fact produced is a fetched raw item from a source, and Acquisition owns what a raw item is. **T** maps an acquisition preview onto a *publication* preview — the same word meaning two different things in two contexts, which the domain map's boundary test says is exactly when you must not share the type. The current route also returns a dedup result; that is Duplicate resolution's decision and does not port |
| K-02 | `POST /x/api-request` | companion | retire | **Clerical** | **Retire.** In the fixed vocabulary `companion` means "needs a runtime the Lambda path does not provide; a separate deployment decision". An unsigned request builder needs no runtime. If an operator wants to keep the script it is a `retain`ed local tool, which is not a platform disposition |
| K-03 | `POST /cpo-pricing-engine/pipeline/tenants/run` | retire | edge-alias to `cpo.sync` | **Judgement** | **Edge-alias with a published removal date, unless the caller check (section 7, RW-1) finds no caller — then retire.** The word *tenant* in this path is the most misleading string in the current contract, and a silent 404 to an unknown caller is worse than a translated alias for one window |
| K-04 | `POST /pipeline/run/async` | port → `runs.start` | retire | **Clerical** | **Retire.** It is a compatibility alias for governed acceptance. **T** ports it only because its snapshot has no `/pipeline/operations/*` rows at all (class D); once those exist, `runs.start` is reached through `accept` and the alias has no target |
| K-05 | `GET /health/verbose` | retire | port `health.verbose` minus the active probes | **Judgement** | **Recommend port under a platform-operations grant, with the outbound probes removed.** The probes are egress in a request path (P-22, NET-08) and become scheduled synthetic checks either way. The real question is whether operators get one authenticated dependency view or only CloudWatch; **T**'s "dependency detail never leaves the platform" is a sound instinct, but the grant, not the absence of a route, is the control |
| K-06 | `GET /system/metrics` | retire | port → read-model projection | **Clerical** | **Port as one projection.** **T** retires this while keeping `stats.get`, which is the same kind of derived counter read. Retiring one and keeping the other is an inconsistency, not a decision |
| K-07 | `GET /system/recovery` | retire | port → read-model projection | **Clerical** | **Port into the same projection as K-06** |
| K-08..K-10 | `GET /pipeline/runs/{runId}/logs/page`, `GET /system/logs/page`, `GET /system/logs/recent` | retire → CloudWatch | port → `logs.list` under Observability | **Judgement** | **Recommend retire, keeping `runs.trace` as the redacted evidence read.** Raw run logs carry prompts, upstream bodies and error text; a product route that streams them to a browser is a data-minimization problem before it is an operability one. If the owners want an in-product log view it needs its own grant and a redaction contract, which neither document has written |
| K-11..K-15 | `GET /auth/passkeys/status`, `POST /auth/passkeys/registration/options`, `/registration/verify`, `/authentication/options`, `/authentication/verify` | retire → Cognito WebAuthn | port → "Cognito hosted flow" | **Clerical** | **Retire.** **D**'s own vocabulary defines `port` as "becomes a `/v1` operation owned by a target context". A Cognito hosted flow is not a `/v1` operation. The capability continues; the endpoint does not |
| K-16..K-22 | 7 × `/local-llm/*` | companion | retain | **Clerical** | **Retain.** Both documents mean the same thing — it stays in the Node platform and on the operator workstation — but `companion` is reserved for something needing a separate cloud runtime and its own ADR. Using it here would put seven routes on a deployment decision they do not need |

### 5.2 Class B — different owning context (7 endpoints)

Every row here is the same question: which context owns the *fact*, not which
router the route currently sits in.

| # | Endpoint | T owner | D owner | Kind | Resolution |
| --- | --- | --- | --- | --- | --- |
| K-23 | `GET /taxonomy/packs` | Acquisition | Content and editorial | **Judgement** | **Content and editorial.** Content owns taxonomy and variants; Acquisition consumes packs for signal scoring but does not author them. The packs are `PlatformScope` reference facts, so the read is a platform reference read served from the read model either way — the owner decides who may change them |
| K-24 | `POST /articles/enrich/backfill` | Content (`articles.enrichments.backfill`) | Workflow (`CMD-WFL-001`) | **Judgement** | **Workflow issues the run; Content owns the per-article command.** A bounded backfill over a day window is a run with progress, retry and a receipt — that is Workflow's aggregate. Keeping it as a Content API call means Content grows a run model it does not own, which is `ev-ddd-context-design`'s "invariant with no owner". Practically: `runs.start` with a backfill run type, fanning out `CMD-CNT-001` |
| K-25 | `POST /newsletter/{id}/news/{articleId}/approval` | Newsletter (`newsletters.items.approval`) | Publishing (`publications.approve`) | **Judgement** | **Newsletter.** This is the one where the newer document is the one that erred. Newsletter owns *which approved articles make an edition, in what order*; Publishing owns *whether an approved revision may leave the platform*. Approving an item inside a newsletter is edition membership. The current platform already draws this line: it catalogues this route under Newsletter and `approve-and-post-to-x` under Publishing |
| K-26 | `POST /newsletter/{id}/manual-posted` | Newsletter (`newsletters.manual-posted`) | Publishing (`publications.record-external-effect`) | **Judgement** | **Split — neither document proposes this.** The route does two things owned by two contexts: it moves the newsletter's lifecycle to posted *and* records that an irreversible external effect happened. The first is Newsletter's, the second is Publishing's delivery ledger. One call, two authorities, is precisely the pattern finding A-6 exists to remove |
| K-27, K-28 | `PUT /cpo-pricing-engine/source-configs/{cpoKey}`, `POST .../toggle` | CPO (`platform.cpo.source-configs.change`) | Acquisition (`platform.sources.change`) | **Clerical** | **CPO intelligence.** **D** maps a CPO source config onto Acquisition's platform *source definition* operation. Those are different aggregates in different contexts with separately permissioned tables and roles (FN-API-12A versus FN-API-12B, DATA-13 versus DATA-14); the BOM forbids either from touching the other's table |
| K-29 | `GET /pipeline/runs/{runId}/output` | Workflow (`runs.get`) | read model | **Judgement** | **Read model, with Workflow keeping identity references.** Both are half right. The current route joins `daily_posts`, `articles` and `newsletter_documents`, which is finding A-11 and must not port. **T**'s "output references are part of the run resource" is correct for the *references*; the *join* is a projection. Say both explicitly or an implementer will rebuild the join inside `runs.get` |

### 5.3 Class C — different target operation semantics (8 endpoints)

| # | Endpoint | T | D | Kind | Resolution |
| --- | --- | --- | --- | --- | --- |
| K-30 | `GET /cpo-pricing-engine/cpos/{cpoKey}/latest` | `cpo.operators.get` | `cpo.reviews.get` | **Clerical** | **A review read.** The current route returns "the latest persisted review for a CPO", not the operator. Mapping it to `operators.get` loses the review aggregate |
| K-31 | `GET /cpo-pricing-engine/cpos/{cpoKey}/history` | `cpo.operators.tariffs.list` | `cpo.reviews.list` | **Clerical** | **A review list.** Same reason. A tariff list and a review history are different aggregates with different provenance |
| K-32 | `GET /cpo-pricing-engine/results/latest` | `cpo.comparisons.latest` | `cpo.reviews.list` | **Clerical** | **A review aggregation.** The current route aggregates results per shard/CPO; a comparison is a separate persisted aggregate produced by `CMD-CPO-002` |
| K-33 | `GET /epdk/brands` | `cpo.operators.list` | `cpo.reference.brands` | **Judgement** | **Keep them separate.** `/epdk/brands` returns network-operator brands from the EPDK upstream; `/cpo-pricing-engine/cpos` returns the canonical local CPO registry seeded from the EPDK licence CSV. Two reference families, two provenances, two refresh paths. Collapsing them into one operation destroys the ability to say *which upstream said so*, which is the whole point of an anti-corruption read facade |
| K-34 | `GET /cpo-pricing-engine/pipeline/sources/plan` | folded into `platform.cpo.source-configs.list` | own operation `platform.cpo.syncs.plan` | **Clerical** | **Own operation.** A plan is derived from configurations *plus* shard lease and schedule state; a client asking "what will run" is not asking "what is configured". **T** itself hedges this row with "separate route only if WP-0.1 keeps it" |
| K-35, K-36 | `GET /posts/latest`, `GET /posts/{postDate}` | `daily-publications.latest` / `.get` | `publications.list` filters | **Clerical** | **Adopt T's dedicated family.** A daily composition is its own aggregate with a rendered body; expressing it as a filter over the per-item publication ledger makes the most-called read on the platform a query against a different aggregate |
| K-37 | `POST /newsletter/{id}/approve-convert-tr` | `newsletters.approve` with `locale=tr` | `CMD-AI-001` then `newsletters.approve` (split) | **Judgement** | **Split, as D says.** The current route runs a model conversion *and* an approval in one call. Model output is advisory and cannot advance a version by itself; folding it into the approval body makes an approval that depends on an inline model call. **D** also records that this route calls `markSourcesFetchedForRun` in Workflow through an injected dependency and that the call does not port — **T** does not record it, and it is a boundary violation that must not survive |

### 5.4 Class D — absent from T (6 endpoints)

| # | Endpoint | Resolution |
| --- | --- | --- |
| K-38 | `POST /pipeline/operations/preview` | Add as `runs.preview` — read-only policy preview, creates nothing |
| K-39 | `POST /pipeline/operations/prepare` | Add as `runs.prepare` — returns the digest-bound confirmation phrase. This is the governed-operator-command pattern the target keeps deliberately; losing it would be the single worst regression in the migration |
| K-40 | `POST /pipeline/operations/accept` | Maps to the existing `runs.start`; the alias rows K-04 and `POST /pipeline/run` resolve to retire once this is present |
| K-41 | `GET /pipeline/operations/{commandId}/status` | Maps to the existing `commands.get` family (`GET /v1/{family}/commands/{commandId}`), which **T** already defines. Caller-bound, minimized projection |
| K-42 | `GET /ready` | Add as `health.ready` — status-only, 200/503, no dependency detail. `health.get` is liveness and does not answer readiness; a load balancer and a deployment gate need the second one |
| K-43 | `GET /metrics` | Retire. CloudWatch and OTel replace the scrape endpoint; both documents agree on the substance, **T** simply has no row |

### 5.5 Class E — name only (26 endpoints)

Adopt **T**'s name in every case, per section 4. The mapping to retire from
**D**'s prose:

| D name | T name (canonical) |
| --- | --- |
| `sources.runs.list` | `sources.health.get` |
| `sources.change` (lifecycle `retired`) | `sources.retire` |
| `articles.variants.list` / `.get` | `article-variants.list` / `.get` |
| `dedup.clusters.get` | `clusters.get` |
| `dedup.runs.list` | `dedup-runs.latest` |
| `publishers.connections.start` / `.complete` / `.get` / `.refresh` / `.revoke` | `publishing.connections.x.connect` / `.callback` / `.get` / `.refresh` / `.revoke` |
| `newsletters.change-lifecycle` | `newsletters.delete` |
| `platform.cpo.sources.list` | `platform.cpo.source-configs.list` |
| `cpo.stations.price-bounds` | `cpo.price-bounds.get` |
| `cpo.reference.cities` / `.districts` | `cpo.reference.cities.list` / `.districts.list` |
| `cpo.notifications.list` / `.ack` | `cpo.alerts.list` / `.acknowledge` |
| `cpo.comparisons.get` | `cpo.comparisons.latest` |
| `catalog.migrations.create` | `catalog.reclassify` |
| `schedules.list` / `.change` | `run-schedules.list` / `.change` |
| `runs.preflight` / `runs.trace` | `runs.preflight.get` / `runs.trace.get` |
| `runs.start` reached through `/scheduler/jobs/{id}/run` | `run-schedules.trigger` |
| `newsletters.create-version` for `/newsletter/{id}/rollback` | `newsletters.rollback` |

One caveat on `newsletters.delete`: the operation is a lifecycle transition
with evidence, not a removal (finding A-12). The **T** name is kept for
mechanical consistency; the **D** semantics are kept, and the operation note
must say so.

## 6. What is missing from both

These survive the reconciliation. They are not naming disputes; nobody has done
them.

| # | Gap | Why it matters | Owner |
| --- | --- | --- | --- |
| M-1 | **No client-to-route usage map.** Neither document records which client — bundled dashboard, decoupled SPA, Codex MCP servers, Prometheus, the in-process scheduler, CLI scripts — calls which route | 22–32 retirements and at least one edge alias need a caller check *before* the switch, not after. Without it, M8 cannot compute a per-cohort blast radius and every retirement is a guess | WP-0.1 |
| M-2 | **No client scope migration** (NFR-SEC-001, NFR-TEN-004). Today the SPA requests `OAUTH2_REQUIRED_SCOPES_CSV` (`openid`, `profile`, `email`) and gets `baseline` on every read. In the target every read carries a named grant, so 46 of 129 endpoints change auth class | The identity-provider client configuration and the SPA's token request both change; nothing schedules that work, and it blocks the first tenant-facing read at G3 | WP-0.1, ADR-0006 |
| M-3 | **No closed grant registry.** The reconciled contract needs more than forty distinct named grants across sixteen families. They are currently spelled inline in two documents, in two spellings (finding F-2 in **T**: colon versus dot form) | A grant set that lives only in prose grows silently, which is how `pipeline:operate` came to cover `/system/logs/*`. One enumerated registry plus a `repocheck` rule is the fix, per the repeated-failure rule | WP-0.3, WP-1.3 |
| M-4 | **The read model has no per-operation projection owner.** After the rework, roughly fifty read operations are served by one `query-api` (FN-API-01) across eleven contexts | One deployable reading eleven contexts' data is the "shared database boundary" failure mode unless each read has a named projection with an owning context that writes it. **T** already fences this correctly (FN-API-01 reads only the read model and prebuilt safe views, and authoritative reads stay on the owning command API) — what is missing is the projection-per-operation list that makes the fence checkable | WP-1.3 |
| M-5 | **Evidence reads are not distinguished from projection reads.** Run traces, dedup runs, CPO reviews, proposals and newsletter versions are immutable evidence owned by the producing context; copying them into a shared projection duplicates the authority | Decide per operation: served from the read model, or from the owning context's own read adapter. **T** marks a few (`runs.get`, `catalog.imports.get`, upload status); the rest are unmarked | WP-1.3 |
| M-6 | **The 128 versus 129 discrepancy is unexplained in the frozen snapshot.** **S** is SHA-pinned by `scripts/verify_artifacts.py`, so it cannot be corrected in place | The six missing endpoints (class D) must be recorded as a dated addendum rather than an edit, or the verifier's frozen-snapshot check fails | WP-0.1 |

## 6A. What every ported operation acquires

The conflict register answers *where does this route go*. It does not answer
*what does porting it cost*, and that omission makes the work invisible in
every estimate built from it. Ninety-nine operations do not simply move; each
one acquires the obligations below, and none of the three documents states them
per operation.

### 6A.1 Tenancy obligations

| Obligation | Applies to | Requirement |
| --- | --- | --- |
| Derive `TenantContext` from a verified admission decision before any repository or provider call; a path tenant value is a consistency assertion only | Every tenant-member operation | NFR-SEC-001, P-07 |
| Carry an explicit `DataScope` on the key, GSI partition, object key, cache key, event, idempotency claim, usage record and model task | Every operation that touches data | NFR-TEN-003 |
| Ship paired Tenant A / Tenant B / Platform positive and negative fixtures that fail when the scope is removed | Every behavioural boundary | NFR-TEN-001, SLO-ISO-01 |
| Reserve usage before any capability or budgeted work, and settle or expire it | Every command that spends | NFR-TEN-005 |
| Block new commands within the staleness window after a membership removal, suspension or entitlement reduction | Every operation behind admission | NFR-TEN-004 |
| Preserve evidence under suspension; register a holding before any copy exists | Every store an operation writes | NFR-TEN-006, P-10 |

Two consequences worth pricing. **The 46 endpoints moving from `baseline` to a
named read grant (M-2) each need a grant, a client-scope change and an IDOR
fixture** — that is three artefacts per endpoint, not a configuration edit. And
`platform.*` operations acquire more, not less: an explicit target resolved
through Tenant Management, a required reason, MFA and TTL policy, and an
immutable audit record naming actor, target scope and reason
(NFR-SEC-012, NFR-SEC-014).

### 6A.2 Data-design obligations

| Obligation | Applies to | Requirement |
| --- | --- | --- |
| A named query with a fixture, selectivity and skew estimate **before** the key or GSI exists | Every read | P-16 |
| A scope-qualified idempotency identity with the canonical request hash; a replay returns the original outcome | Every create | NFR-DAT-003 |
| An expected version on every change; a strong reload before a command decides | Every mutation | NFR-DAT-001 |
| Aggregate state and outbox intent in one transaction; a durable inbox claim committed with every consumer effect | Every operation that emits or consumes | NFR-DAT-002 |
| Item, transaction, payload and envelope sizes inside the internal budgets | Every operation | NFR-CAP-001 |
| A named projection with an owning context, or `authoritative` plus the owning command API | Every read served by `query-api` | M-4, M-5 |
| A receipt before the effect, ordered per connection, with `uncertain` as an outcome rather than a retry | Every irreversible external effect | NFR-SEC-013, SLO-PUB-01 |

The `→202` reshapes in **D** are the visible half of this. The invisible half
is that an accepted command needs a durable intent committed **before** the
queue send, a status resource a caller can poll, and a worker that claims each
unit — three components where the current route had one handler.

### 6A.3 What the requirement register cannot currently verify

Two of the reconciled contract's own rules have no requirement to cite, which
matters because W-0's new "one contract" criterion is meant to be checkable:

- **No requirement bounds page size.** The API conventions specify `limit`
  1–100 and an opaque signed cursor, but nothing in the register makes an
  unbounded list a violation.
- **No requirement is named "route coverage."** `NFR-MNT-003` requires every
  API to map to a BOM ID, IaC unit and requirement, enforced by `tracecheck` —
  that is traceability, not enumeration. The `repocheck` route-coverage rule in
  RW-4 therefore enforces a rule that no requirement states.

Both belong in WP-0.3 as new rows rather than being cited from the register as
it stands.

## 7. Refactor plan

Each item removes a row from the conflict register or removes a risk from it.
**RW-** items are new here; **RF-** items are **D**'s and are listed only where
this reconciliation changes their order or their content.

| # | Change | Where | Blocks |
| --- | --- | --- | --- |
| RW-1 | **Build the client-to-route usage map** (M-1) from the dashboard bundle, `ui/`, the three MCP servers, the k8s Prometheus scrape config and `package.json` scripts | Current platform | K-03, every retirement, W-8 |
| RW-2 | **Apply the clerical resolutions to T**: 25 class-E names adopted, 6 class-D endpoints added, K-02, K-04, K-06, K-07, K-11..K-22, K-27, K-28, K-30, K-31, K-32, K-34, K-35, K-36 | `docs/api/API_CATALOGUE.md` and `scripts/api_catalogue/inventory.py`, regenerated | Contract freeze |
| RW-3 | **Take the twelve judgement decisions** (K-01, K-03, K-05, K-08..K-10 as one, K-23, K-24, K-25, K-26, K-29, K-33, K-37) and record them, then apply | Owner decision, then RW-2's files | Contract freeze |
| RW-4 | **Publish the grant registry** (M-3) as data — one file, one spelling, one owner per grant — and add the `repocheck` rule that every operation's grant resolves in it | `tools/config/`, WP-1.3 | G1 evidence |
| RW-5 | **Add the projection-owner column** (M-4, M-5) to the inventory: for every read operation, the projection it reads and the context that writes it, or `authoritative` plus the owning command API | `scripts/api_catalogue/inventory.py` | G2 fixtures |
| RW-6 | **Schedule the client scope migration** (M-2) as a work package with an owner, sequenced before G3 | Roadmap, ADR-0006 | First tenant-facing read |
| RW-7 | **Record the six-endpoint addendum** to the frozen snapshot (M-6) as a dated note in the disposition document rather than an edit to **S** | `docs/current-platform/` | WP-0.1 sign-off |
| RF-4′ | **D**'s "retire the four compatibility stubs" grows to five: `POST /pipeline/run` and `POST /pipeline/run/async`, the two `post-to-x` 409 stubs, and `POST /x/api-request` once K-02 resolves it to `retire` | Current platform | W-3, W-5 |
| RF-8′ | **D**'s ADR amendment for the five unowned surfaces must also adopt the seven class-B ownership resolutions in section 5.2 | `docs/adr/` | G0 |

## 8. Migration sequence

**D**'s waves W-0..W-8 stand; the bounded-context map is still what makes them
independent, and nothing in this reconciliation changes a gate. What changes is
what has to be true before W-0 closes, and the merge order that gets there.

### 8.1 Merge order

This is the part that cannot be parallelised, and the reason is in section 2.

1. **#7** (current-platform evidence and disposition) — touches no contract; it
   is the fresher evidence and everything else cites it.
2. **#6**, then **#8** (skills) — #8 is chained to #6 and must follow it.
3. **This reconciliation** — merges as the decision record once section 5's
   judgement calls are answered.
4. **#5** (the contract) — **last, with RW-2 and RW-3 applied**. One contract
   change, one author, one review. Everyone else rebases onto it.
5. **#4** (Go code) and **#2** (diagrams) — independent of the contract; merge
   whenever reviewed.

Regenerate `ARTIFACT_MANIFEST.sha256` on each rebased tip, never merge two
manifests, and allocate requirement, BOM and ADR identifiers from `main`
immediately before opening each pull request.

### 8.2 What W-0 must now produce

| W-0 exit criterion | Status after this reconciliation |
| --- | --- |
| 100% disposition, no omission | **Not met** until the six class-D endpoints are in the disposition of record and the 43 substantive conflicts are resolved |
| Named owners | Unchanged; still open |
| Five ownership assignments adopted by ADR | Grows to twelve: **D**'s five plus the seven class-B resolutions (RF-8′) |
| Drift reconciled | Unchanged (**D** finding A-15) plus M-6, the frozen-snapshot addendum |
| One contract | **New criterion.** One operation inventory on `main`, generated, with a grant registry and a projection owner per read |
| Per-operation obligations stated | **New criterion.** Every ported operation carries its admission, scope, usage, fixture and idempotency obligations (section 6A), so that the migration can be estimated rather than guessed |
| Traceability spine | **New criterion.** Every operation maps to a BOM ID, IaC unit and requirement per NFR-MNT-003, and the two missing requirement rows in section 6A.3 are raised |

### 8.3 Agent ownership for the remaining work

Partition by context, as `ev-multi-agent-ownership` requires — but note that
most of the work above is *not* context-partitionable, which is itself the
finding:

| Work | Parallelisable? | Why |
| --- | --- | --- |
| RW-1 client usage map | Yes — one agent per client (dashboard, SPA, MCP servers, Prometheus, CLI) | Same procedure over many inputs; the classic good fan-out case |
| RW-2 clerical resolutions | **No** | One contract, one author, one review. Three agents editing one inventory file produce three inventories |
| RW-3 judgement decisions | **No** | The boundary is what is being decided; parallel agents produce parallel opinions, not faster convergence |
| RW-4 grant registry | **No** | It is a serialization point by definition — it binds every agent at once |
| RW-5 projection owners | Yes, after RW-2 — one agent per context, each naming its own context's projections | Genuinely independent slices, agreed against a frozen contract |
| Wave build work W-1..W-8 | Yes, one context per agent inside a wave | Unchanged from **D** section 10 |

The handoff artefact between all of these is the contract, not a pointer into
anyone's draft: an agent starting a context slice takes the generated inventory
and OpenAPI path file for its family, and builds against the golden fixtures
generated from them.

## 9. Assessment findings

Findings from the reconciliation itself. **D**'s A-1..A-17 and **T**'s F-1..F-9
stand and are not restated.

| # | Class | Finding | Evidence | Answered by |
| --- | --- | --- | --- | --- |
| C-1 | process | The API contract diverged into two inventories because it was worked on two branches from the same base with no serialization point. 69 of 129 endpoints are catalogued differently; 43 substantively | Sections 2, 3 | Section 8.1 merge order; the contract-lands-alone rule |
| C-2 | evidence | **T**'s disposition covers 123 of 129 current endpoints. Six are absent because the frozen snapshot it was built from predates them by twelve days, including the whole governed-operator-command path | Section 3, class D | RW-2, RW-7 |
| C-3 | evidence | **D**'s "47 missing operation families" is stale: **T** had already allocated 67 new operations a day earlier. The gap list must not drive WP-0.1 allocation as written | Sections 2, 4 | Section 4's precedence rule |
| C-4 | shape | Two naming schemes exist for the same 25 operations. Only one is mechanized | Section 5.5 | Adopt **T**; RW-2 |
| C-5 | authority | Seven endpoints are assigned to different owning contexts by the two documents, and one (`manual-posted`) is owned by two contexts at once and needs a split neither proposes | Section 5.2, K-26 | RF-8′ ADR amendment |
| C-6 | shape | Four CPO reads are mapped to operations about a different aggregate — reviews read as operators, results read as comparisons, EPDK brands collapsed into the local CPO registry. Each one loses provenance | Section 5.3, K-30..K-33 | RW-2, RW-3 |
| C-7 | authority | No closed grant registry exists, in either spelling. More than forty distinct grants live inline in two documents, in two spellings | M-3 | RW-4 plus a `repocheck` rule, not a reminder |
| C-8 | shape | Roughly fifty read operations land on one `query-api` across eleven contexts. The fence is written correctly but is not checkable without a projection owner per read | M-4, M-5 | RW-5 |
| C-9 | evidence | No client-to-route usage map exists, so no retirement has a caller check and no cohort has a blast radius | M-1 | RW-1 |
| C-10 | evidence | 46 of 129 endpoints move from `baseline` to a named read grant, and no work package owns the resulting client and identity-provider configuration change | M-2 | RW-6 |
| C-11 | shape | The register records where each route goes but not what porting it costs. Ninety-nine ports each acquire an admission step, an explicit `DataScope`, a usage reservation, paired isolation fixtures and — for a `→202` — a durable intent, a status resource and a claiming worker. None of the three documents states this per operation, so the work is absent from every estimate built from them | Section 6A | RW-5 extended with a per-operation obligation column; the sprint map in `DEVELOPMENT_SPRINTS_AND_SQUADS.md` |
| C-12 | evidence | Two rules the reconciled contract relies on have no requirement to cite: nothing bounds page size, and nothing is named route coverage (`NFR-MNT-003` is traceability, not enumeration). W-0's new "one contract" criterion is therefore not mechanically checkable against the register as it stands | Section 6A.3 | Two new rows raised in WP-0.3 |

The distribution is worth reading as a whole. Ten findings: five are process
and evidence problems created by parallel work, three are shape problems that a
single reviewer of a single contract would have caught, and two are the
authority and checkability gaps that only appear when you try to enforce the
contract mechanically rather than read it. None of them is a disagreement about
the architecture. That is the reassuring part: the two branches agree on the
Pool baseline, the context map and every principle. They disagree about the
inventory because nobody owned it.

## 10. Open decisions for the owners

1. **Answer the twelve judgement calls in section 5** — K-01, K-03, K-05,
   K-08..K-10 (as one decision), K-23, K-24, K-25, K-26, K-29, K-33, K-37.
   Four of them (K-23, K-24, K-25, K-26) are context-ownership decisions and
   belong in the RF-8′ ADR amendment with **D**'s original five.
2. **Confirm the merge order in section 8.1**, in particular that #5 merges
   last with the resolutions applied rather than first. Merging the contract
   before the reconciliation means the divergence lands on `main`.
3. **Adopt the contract-lands-alone rule** (section 2) for the rest of the
   programme, or say explicitly that parallel contract branches are acceptable
   and that reconciliation passes like this one are the cost.
4. **Decide whether in-product log reading exists at all** (K-08..K-10). This
   is the only conflict where the two documents disagree about what the product
   *is*, not about where a route lives.
5. **Own the client scope migration** (M-2, RW-6). It is the only item here
   that blocks a gate — G3, the first tenant-facing read — and it currently
   has no work package and no owner.
