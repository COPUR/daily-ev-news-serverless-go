# ADR-0031: General-purpose news, the tenant persona and its editorial remit

Status: Proposed

Date: 2026-09-19

## Context

The platform is a multi-tenant autonomous news publishing platform. Until now
its subject matter has been an unexamined platform property: electric vehicles,
inherited from the current platform and visible in the repository name. The
owner has decided that the platform is **general-purpose news**, and that
subject scope is differentiated per tenant rather than fixed by the platform.

That decision exposes a fact with no owner. Every context can already answer a
question about a tenant: Tenant Management answers *may this tenant act, and how
much*; Acquisition answers *what may be collected, from where, lawfully*;
Content answers *is this article fit to publish*. Nothing answers **what is this
newsroom about**. There is no `Topic`, `Tag`, `Category` or `Section` type
anywhere in `internal/content/domain`, and no aggregate in any context carries a
subject standard. A general-purpose platform without that fact has no way to
tell an on-brief story from an off-brief one, and no way to onboard a newsroom
that is not about cars.

The owner has also decided that **tenant persona** is a first-class named
concept — the thing an operator points at when they say what a customer's
newsroom is. The pressure that creates is the reason this record is long: a
concept named after a noun attracts a bounded context named after the same noun,
and then that context acquires every tenant-shaped fact in the platform. Two of
the three candidate designs judged for this decision did exactly that.

This record frames itself against [Bounded context extraction order and data
ownership](ADR-0002-bounded-context-extraction-order-and-data-ownership.md),
whose register of eleven fact-owning contexts it does not re-open; [Pool
isolation](ADR-0012-pool-isolation.md) clauses 4 and 5, which fix scope and key
shapes; [Tenant lifecycle, offboarding and
placement](ADR-0013-tenant-lifecycle-offboarding-and-placement.md) clauses 4 and
5, which require a holding before a copy exists; [Content and editorial vertical
slice](ADR-0022-content-editorial-vertical-slice.md), whose aggregate and event
set this amends; [Acquisition context](ADR-0023-acquisition-context.md), whose
subscription binding this deliberately inverts; [Pipeline
seams](ADR-0026-pipeline-seams.md), which made the raw-item-to-article seam
real; and [Workflow operations
context](ADR-0027-workflow-operations-context.md), whose coordinator this record
refuses to give a business fact to. The [Domain and integration
architecture](../aws-serverless/DOMAIN_AND_INTEGRATION_ARCHITECTURE.md) and
[Architecture principles](../aws-serverless/ARCHITECTURE_PRINCIPLES.md) supply
the grants, event catalogue and principle IDs.

The work package that cannot proceed without this record is WP-5.2
(deterministic normalization), because the admit rule lands inside
`NormalizeRawItem`; WP-5.1 and WP-5.6 carry the `Article` value and the
review-state consequences, and WP-4.4 delivers the acquisition facts the rule is
applied to. Onboarding a non-EV tenant is blocked behind it.

This is Proposed code under the
[ADR-0021](ADR-0021-go-module-identity-and-pre-g0-implementation-start.md)
implementation exception recorded in [G0](../gates/G0.md). It carries no
authority: the current Node.js/MongoDB platform remains the sole authority for
every binding, and the cloud tier stays locked.

### Numbers this record relies on

Each was read out of the code before it was written down.

| Number | Value | Where it is verified |
| --- | --- | --- |
| Attempts before a stage terminates a run | 5 | `MaxAttemptsPerStage`, `internal/workflowops/domain/run.go` |
| Activation history a catalogue accepts | 200 | `MaxActivations`, `internal/catalog/domain/catalog.go` |
| Versions a newsletter document retains | 200 | `MaxVersionsPerDocument`, `internal/newsletter/domain/value.go` |
| Locales Content can render today | 2 (`en`, `tr`) | `supportedLocales`, `internal/content/domain/value.go` |
| Non-test packages under `internal/` naming electric vehicles, charging or batteries | 2, both under `internal/cpointelligence` | case-insensitive search of `internal/` excluding `_test.go` |
| Packages that define a remit, a persona or a subject term today | 0 | case-insensitive search of `internal/`, `cmd/`, `contracts/`, `tools/` |

## Decision

1. **The platform is general-purpose news. Subject scope is a tenant-owned
   editorial standard, not a platform property.** The bounded scope of this
   clause is product framing and the domain model. The Go module path
   `github.com/COPUR/daily-ev-news-serverless-go` is **unchanged** and remains
   an opaque identifier, as ADR-0021 clause 2 fixed it. Renaming it is
   repository-wide churn for no domain gain, and the module is private and
   unpublished, so the path is read by the toolchain and by nobody else.

2. **Content and editorial gains two aggregates: `EditorialRemit` (TenantScope)
   and `RemitTemplate` (PlatformScope).** No new bounded context is created.
   ADR-0002's register stays closed at eleven fact-owning contexts; this is an
   amendment to its aggregate-to-context mapping, not to the register. Bounded
   scope: `internal/content/domain`, `internal/content/application`, and the
   outbound adapters that persist them.

3. **`TenantPersona` is the first-class published name of the concept, and it
   owns nothing.** It is a Read model projection — the capability ADR-0002
   clause 2(d) already names as a rebuildable join and never a context API
   (DDD-002) — assembled per request from the tenant's remit (Content), its
   source inventory (Acquisition's existing `PolicySummary`) and its entitlement
   view (Tenant Management). It has no writer, no authoritative table, no
   command and no event of its own. It is rebuildable and disposable. It is
   deliberately **not** a directory under `internal/`, because `tools/archcheck`
   treats every `internal/<dir>` as a bounded context, and a directory would
   manufacture the boundary this record exists to refuse.

4. **`EditorialRemit` is the sole authority for what a newsroom is about**: its
   `PersonaName`, its required subject terms, its excluded subject terms, the
   subset of Content's supported locales it publishes in, its `RemitVersion`,
   and its state, `Advisory` or `Enforcing`. It carries no allowance, no source,
   and no number that is a limit.

5. **The admit rule is pure, deterministic, and enforced in exactly one place**:
   Content, per item, at the moment a raw item becomes a draft. Verdicts are
   `Admitted` or `OutOfRemit{clause}`, where clause is one of *no required term
   matched*, *an excluded term matched*, *locale not published*. No clock, no IO
   — for the reason `internal/dedup/domain/run.go` already gives for holding the
   threshold a run was admitted under: an editor asking why two articles were
   merged last week gets last week's answer.

6. **An out-of-remit verdict is a successful outcome, never an error.**
   `NormalizeRawItem` returns an `ArticleResult` carrying the `OutOfRemit`
   verdict with a nil error, and the inbound adapter at
   `internal/content/adapters/inbound/rawitem.go` acknowledges the delivery.
   Granularity is per item, not per stage. This is load-bearing rather than
   stylistic: `internal/workflowops/domain/run.go` caps attempts per stage (see
   the numbers table), and a deterministic rule returning an error would fail
   identically on every attempt and terminate a tenant's whole pipeline run over
   one off-topic story. Bounded scope: Content's application contract and the
   `StageNormalize` outcome.

7. **The remit never re-decides an article that already exists.** Ordering
   inside `NormalizeRawItem` is fixed: parse and derive the article id through
   the existing `articleIdFor` substitution, evaluate the remit, then — on
   `Admitted` — `Create` with the existing `ErrAlreadyExists` branch unchanged;
   on `OutOfRemit` — `Load(scope, id)` first and return the existing article
   when its `Origin` matches, and return the refusal only when nothing exists.
   Without this clause a redelivery of an already-drafted item would be refused
   by a revised remit, breaking both the at-least-once contract documented on
   `NormalizeRawItem` in `internal/content/application/service.go` and this
   record's own immutability rule in clause 8.

8. **`Article` gains one immutable value, `RemitDecision{remitVersion, verdict,
   clause}`, set at draft, with no setter**, through a third constructor
   alongside `DraftArticle` and `DraftArticleFrom`. It is the construction of
   `Origin` and it carries its reason verbatim: a claim that can be attached
   later is a claim made by whoever attached it. An article with no recorded
   remit decision stays a legitimate state — it is one a person typed.

9. **A refusal is recorded as bounded evidence, and it is final.** Content owns
   a `RemitRefusal` record: raw item id, derived article id, source hash, remit
   version, clause, decided-at. No headline and no body — copying tenant text
   into a second store with its own retention is exactly what `RawItemReceipt`
   already refuses, holding the hash of the bytes that were read and never the
   bytes. Because refusal is final, **the Advisory phase is mandatory**: no
   tenant reaches `Enforcing` without a shadow period under clause 15.
   Re-admission of a refused item is explicitly not decided here.

10. **`RemitVersion` versions the rule, not the record.** It advances only when
    a clause that can change a verdict changes — terms, locales, state. Renaming
    the newsroom advances the aggregate's optimistic-concurrency `version` and
    nothing else. The two-number shape is already in this codebase:
    `SourcePolicy`'s version beside `Subscription`'s, and `AcquisitionRun`'s
    beside the policy version it pinned.

11. **`RemitTemplate` is copied at remit creation and never bound.** There is
    deliberately no `Subscription`-shaped type and no re-bind command. This is
    the considered inversion of `internal/acquisition/domain/sourcepolicy.go`: a
    subscription binds an exact definition version because the platform is
    accountable to a source operator for lawfulness, so a silent change must be
    impossible. A template carries no such accountability, and a live binding
    would hand the platform a lever over a tenant's editorial line. Revising a
    template changes no tenant's remit, and no command exists by which it could.

12. **A template may name suggested source keys; a tenant's remit may not.**
    `RemitTemplate` carries a bounded list of canonical source keys as an
    onboarding recommendation. They are not copied into the `EditorialRemit`,
    can never cause a fetch, never enable a policy, never fence a run, and are
    compared to a tenant's actual sources by no aggregate. Acquisition remains
    the sole authority for what is collected. This is the one place a
    remit-family record names a source; it is PlatformScope, and it is discarded
    at copy time. It is stated explicitly because it is the line that keeps
    persona from collapsing back into a set of source subscriptions.

13. **The remit holds subject *terms*, not a taxonomy.** A subject term is a
    matching term in a refusal rule; it is never rendered to a reader and never
    published as a category. Content owns taxonomy per the domain map and owns
    the remit, so there is no second claimant either way. When a taxonomy
    aggregate is eventually built — none exists today — remit terms may be
    expressed over it without moving a boundary.

14. **Three locale questions, three authorities, fixed now so a fourth never
    appears.** *Capability* — which locales the platform can render — is
    Content's `supportedLocales` allowlist. *Choice* — which of them this
    newsroom publishes in — is the remit, which may only narrow. *Entitlement* —
    if a locale ever becomes a tier feature — is an `EntitlementProfile` feature
    key, never a remit field and never a second allowlist.

15. **Migration is expand, migrate, contract, and absence is made impossible
    rather than interpreted.** Backfill one `Advisory` remit per existing
    tenant, copied from the seeded `ev-mobility` template, with `PersonaName`
    taken from the tenant's own newsroom name. Advisory records a decision on
    every draft and refuses nothing. Enforcing is per tenant, explicit, and
    fenced on the expected version exactly as `SourcePolicy`'s enable path is;
    relaxing mirrors disable and never re-checks, because stopping is always
    allowed. Only once every active tenant is `Enforcing` does the draft path
    require a remit. **No source policy row, platform source definition version
    or subscription is touched.**

16. **Two holdings are registered before any copy exists**, per ADR-0013 clause
    4 — the remit store (authoritative, TenantScope) and the refusal-evidence
    store — each with a retention reference and a participant entry, each
    condition-registering one expected holding and advancing one checklist
    revision per clause 5. Any cache of the persona view acquires its own
    holding before it caches anything. `sharedkernel.NewTenantContext` admits
    only an active lifecycle, so a tenant already in offboarding freeze can
    never acquire a new holding: the backfill excludes offboarding and suspended
    tenants, which need no remit because nothing may be admitted for them.

17. **One new integration fact: `editorial.remit.activated.v1`, allocated
    EVT-CNT-003.** It carries the remit version, term counts, the template key
    it derived from, who activated it, and whether it is enforcing — never the
    terms themselves, which is the discipline the catalogue's existing
    activation facts already follow. ADR-0022 clause 2, which says EVT-CNT-001
    and EVT-CNT-002 remain the only facts this context publishes to other
    contexts, is amended in the same pull request as this record.

18. **Prohibitions, permanent.**
    - `sk.AdmissionDecision` gains no `RemitVersion` and no `PersonaVersion`.
      That is the exact place two competing tenant-shape concepts would collide:
      a second staleness fence beside the entitlement version, in the shared
      kernel, on every context's admission path, for every request.
    - The remit gains no settings map, no extensions field and no JSON blob. A
      bag has no invariant, no ceiling and no owner.
    - Workflow operations never reads the remit.
    - Tenant Management never reads the remit.

## The persona concept

The published concept is **TenantPersona**. Its one owned part is
**EditorialRemit**, in Content and editorial. Its platform catalogue of named
starting points is **RemitTemplate**, each with a persona key — `ev-mobility`,
`energy-policy`, `sports-desk` — so that "adopt the `sports-desk` persona" is
sayable in the ubiquitous language. The owner's decision that persona be
first-class is honoured by naming: an aggregate, a template key, a projection
and an event field all carry it. It is not honoured by a bounded context named
after a noun, because a persona's every consequential invariant is enforced
where it already belongs.

### What it owns

Sole authority; nothing else may write these.

- The newsroom's `PersonaName` — the human-readable identity of this newsroom.
- The required subject terms and the excluded subject terms — together, the
  answer to "is this story ours?".
- The locale subset it publishes in, selected from Content's allowlist.
- `RemitVersion`, and the state `Advisory` or `Enforcing`, starting `Advisory` —
  mirroring the house rule that a platform source definition and a source policy
  both start disabled. A remit existing is not a decision to refuse anything.
- The verdict of the admit rule, and its immutable record on the `Article`.
- `RemitTemplate`: the platform's per-vertical starter remits, PlatformScope and
  tenant-immutable, taking `internal/acquisition/domain/platformsource.go`'s
  posture — a tenant subscribes to one rather than defining it — adjusted so
  that a tenant *copies* one.

### What it references

Named, never owned, never mirrored.

- The entitlement version — only the one `sk.AdmissionDecision` already carries
  in `internal/sharedkernel/tenantcontext.go`. No second read, no second
  instant, no stored copy.
- The template key and template version — provenance of the copy only. No
  re-bind exists.
- **Source policies and platform definitions: nothing.** Not by id, not by key.
  A tenant's remit and a source key never appear in the same aggregate. A
  template's suggested keys are a PlatformScope recommendation discarded at copy
  time.
- Locale — parsed through Content's existing `ParseLocale`. The remit stores
  validated value objects, never raw strings, and may never extend the
  allowlist.
- Lifecycle, placement, residency, memberships, holdings, receipts — Tenant
  Management's. The remit holds no copy.
- Article revisions, dedup clusters, newsletter item references, workflow runs
  and stages, CPO and EPDK material — referenced by nothing. The planned
  extraction of the CPO/EPDK intelligence capability into a separate product
  (ADR-0031) costs this design nothing, and this design does not block it.
- The projection additionally reads, per request and read-only, the source
  inventory as `PolicySummary` already publishes it, and the entitlement view.
  It stores neither and derives nothing from them.

### The line against the entitlement profile

`EntitlementProfile` answers **may you, and how much** — a ceiling the platform
imposes on the tenant. `EditorialRemit` answers **what counts as news here** — a
standard the tenant imposes on itself.

Two operational tests, either of which a reviewer can apply to a field nobody
has proposed yet.

| Test | Answer | Owner |
| --- | --- | --- |
| Can the tenant's own editor change it today, without the platform's agreement? | Yes | `EditorialRemit` |
| Can the tenant's own editor change it today, without the platform's agreement? | No | `EntitlementProfile` |
| If you removed the fact, would *what the publication is about* change? | Yes | `EditorialRemit` |
| If you removed the fact, would *how much and how fast the tenant may act* change? | Yes | `EntitlementProfile` |

Worked examples: "at most forty source policies" is an entitlement. "May use the
model gateway" is an entitlement. "Turkish-language energy-policy coverage,
never motorsport" is a remit. "Model-drafted articles need two reviewers" is
neither — that is editorial process, and if it is ever needed it is a separate
Content-owned policy.

The line is made **unrepresentable, not documented**. `EditorialRemit` has no
feature key, no quota map, no budget policy reference and no counter: the fields
do not exist, and the type declares no `sharedkernel.Money` and no
`time.Duration`. This is how the codebase already defends the same line one
level up — `TenantAccount` carries no entitlement policy version because an
account that also held it would be a second authority on what a tenant is
approved for (P-01), and `BudgetPolicyRef` is a reference and not an amount
because carrying a figure there would make that aggregate a second authority.
Both sentences are inherited rather than re-decided.

Where the two meet, the direction is fixed. *How many terms may this tenant
declare* is not remit state and not a constant. If a tier ever differentiates on
it, it is a feature key on the existing `EntitlementProfile` — for example
`editorial-subject-terms` or `editorial-locales` — asked through a gate port at
the moment of the write using the already-built `PermitsAmount`, never stored
and never cached. That is **zero new types in Tenant Management**, and the fact
that the line can be drawn with no new type is the proof that persona need not
carry entitlements. Entitlement is checked at the write and never re-evaluated
against a stored copy, which is why there is no ownerless "the tenant lost the
feature" invariant to enforce later: a downgrade narrows the next write and
never retroactively invalidates a published remit. The unconditional domain
ceilings in the aggregate table below are editorial and universal and apply
regardless; a write must satisfy both, and neither is derivable from the other,
which is why neither aggregate can absorb the other. Check order is fixed:
entitlement first (may you at all), remit second (should this story be ours). A
remit never widens an entitlement; an entitlement never narrows a remit. Absence
is a refusal in both, and the remit reaches that position only at the end of
migration, once every tenant demonstrably has one.

## Aggregates

| Aggregate | Scope and identity | Invariant it protects | Growth ceiling |
| --- | --- | --- | --- |
| `EditorialRemit` (new, `internal/content/domain/remit.go`) | TenantScope. Exactly one per tenant; identity **is** the `DataScope`, with no separate id, following `catalog.NewCatalog(scope, now)` — a tenant has one. A tenant-scope guard refuses PlatformScope: the platform is not a master key over a newsroom's editorial line | No article enters this tenant's editorial pipeline except under a remit decision recorded against the exact remit version that made it, and a remit revision never retroactively re-decides an article already drafted. Secondary: locales are a subset of Content's allowlist; the remit carries no allowance; `RemitVersion` only increases, and only on a rule-clause change | Instance count equals tenant count; no per-article, per-run or per-day term anywhere in it. Within the aggregate: at most 64 required terms, 32 excluded terms (a real newsroom remit runs 10 to 40), 8 locales and 200 activation entries — matching `MaxActivations` and `MaxVersionsPerDocument`, where a tenant revising weekly for three years reaches about 156. 99th-percentile item 8 to 12 KB, hard ceiling about 30 KB. Superseded remit **text** lives in the activation event stream, not the aggregate — the one term that would otherwise make it unbounded |
| `RemitTemplate` (new, `internal/content/domain/remittemplate.go`) | PlatformScope, tenant-immutable, id prefix `rmt_`. Content now holds one platform-scope aggregate beside its tenant-scope ones, exactly as `internal/acquisition` already does. The tension with `Article`'s refusal — editorial work is tenant-owned and never held in platform scope — is resolved by noting that the refusal is on the `Article` aggregate: a template is a reference fact, not editorial work | A published template version is immutable; a change is a new version. A template is a seed and never an authority: nothing about it constrains a remit after the copy, and no template edit can reach into a tenant's standard | About 30 persona keys at launch, 99th-percentile about 120 in three years, bounded by a human curating a catalogue rather than by tenant traffic. At most 50 retained versions each, superseded versions readable by id and not listable. Each version carries the same 64, 32 and 8 term ceilings plus at most 64 suggested source keys, about 6 KB. Listing is paged and clamped in the service, as `ListPolicies` already is |
| `Article` (existing, extended — **not** a new aggregate) | TenantScope, unchanged. Identity, state machine, revision history and every existing invariant untouched | Unchanged. It gains `RemitDecision{remitVersion, verdict, clause}`, set at draft, with no setter — the `Origin` construction, for the `Origin` reason | No growth effect: a fixed-size value, one per article, not a collection |
| `RemitRefusal` (new evidence record, **not** an aggregate) | TenantScope. No version, no optimistic-concurrency guard, no invariant of its own. It is evidence, which ADR-0002 clause 2(c) keeps with its producing context | None | About 500 B per record, one per refused raw item, listed only paginated and never loaded in bulk. Item count is bounded by the retention window times the tenant's acquisition quota: at 5,000 items a day, 40 per cent refused, a 30-day window, about 60,000 items and about 30 MB — an inert bounded store |
| `TenantPersona` | **Deliberately not an aggregate.** No owned scope, no repository with a create or save method, no version, nothing to concur over | It enforces none. Its defining property is a prohibition: it is forbidden to decide anything. It re-shapes and labels facts its owners already published; it never derives a new one. Enforced by structure — query-only ports, view-only return types — not by a comment | Response bounded by its inputs: at most 64 plus 32 terms, 8 locales, and a source inventory capped at 200 lines, beyond which it reports a count rather than scanning (P-16) |

## Context map

| Crossing | Relationship | What stops the upstream model leaking |
| --- | --- | --- |
| Acquisition to Content (raw item) | Customer–supplier over EVT-ACQ-001, with an anti-corruption layer at `adapters/inbound/rawitem.go` | Unchanged. The adapter fetches bytes, checks them against the receipt hash, and translates to headline, body and locale; nothing else survives the crossing. The remit check happens **after** that translation, inside the use case, so a remit never sees an untrusted shape |
| Content to Acquisition | **Separate ways. No edge at all** | Named in advance because this is where "persona equals a set of sources" would re-enter. Content's application layer declares no Acquisition port and imports nothing of it; archcheck's `cross-context` rule fires automatically on any import between differing contexts, so this is enforced on day one with no config change |
| `RemitTemplate` (PlatformScope) to `EditorialRemit` (TenantScope) | Copy, not binding — a **deliberate inversion** of `Subscription` | No subscription type, no version pin and no re-bind command exists. The counterfactual is the argument: a subject tag on a platform source definition would bump the definition version, every subscriber's `Matches` check would return false, and run acceptance would refuse every run until every tenant re-subscribed. ADR-0012 clause 4 already blesses the shape chosen instead — a tenant subscription, filter, editorial decision, alert or publication derived from a platform fact is a new tenant-owned aggregate |
| Content to Tenant Management | Customer–supplier: `sk.AdmissionDecision` in, an entitlement-gate port out | The remit stores no entitlement of any kind. The gate is asked at the write and its answer is used and discarded; the entitlement version comes from the admitted context, never from a second read at a different instant. Content never imports `tenantmanagement/domain` |
| Tenant Management to Content | **None.** One-directional by decision | `internal/tenantmanagement/domain/vocabulary.go` states that it owns no business fact and is not a tenant or a super-domain. An account that learned about briefs would become an editorial authority. Publishing a remit is a step of the provisioning *workflow*, never a precondition `TenantAccount` enforces |
| Workflow operations to Content | Coordinator: issues versioned commands, consumes facts | Pre-refused in both directions. Workflow operations never reads the remit and holds no remit version. `PipelineRun` pins no policy version and no entitlement version today, deliberately; the domain map classifies it generic — only run and stage state, coordinating and never deciding (DDD-004). An "opaque token" there does not survive the next question: if something reads it, a generic coordinator is serving a business fact. The refusal reaches it as a per-item stage **outcome**, which workflow operations owns |
| Content to Newsletter, Duplicate resolution, Publishing | Customer–supplier, facts only | They consume EVT-CNT-002 and the article's stamped remit version; none reads the remit, and none needs to. An edition that wants to state the remit it was assembled under reads the version off its items rather than off the remit |
| Content to Media and Documents | Unchanged (`MediaGateway.IsCoverAssetValidated`) | Untouched by this decision |
| Read model to Content, Acquisition, Tenant Management | Rebuildable read-model projection, explicitly blessed by ADR-0002 clause 2(d) | Assembled **under the caller's own admitted `TenantContext`**, never a system context: `internal/content/application/service.go` checks `!tctx.IsSystem() && !tctx.HasGrant(required)`, so a system context would skip every grant check and hand a caller with no grants the entitlement figures and the full source inventory. Each read goes through the owning context's own port and grant — `news:read`, `sources:read` — and a caller lacking one gets a persona view without that panel, never an escalation |
| Content to CPO intelligence | Separate ways | No remit term, template or persona field names CPO, EPDK, a station, an operator or a tariff. Re-verified: `internal/cpointelligence` is the only non-test package under `internal/` carrying those terms |

## Consequences

### Positive

- No source policy data moves, is re-keyed, or changes meaning — not one field,
  not one version bump, no backfill, no dual write. That is designed rather than
  lucky, and the counterfactual in the context map proves it.
- The one fact with no owner anywhere in the tree acquires exactly one owner,
  and the six facts a persona would otherwise gather keep theirs (P-01).
- "Is this article on-brief?" becomes askable for the first time, and it becomes
  askable in the context that already owns "fit to publish", so nothing has to
  read anyone else's data to answer it.
- The taxonomy collision that sank two of the three candidate designs does not
  arise: the remit lives where taxonomy already belongs.
- A general-purpose newsroom becomes onboardable — a named template catalogue,
  copied rather than bound, so the platform can ship opinionated starting points
  without acquiring a lever over any tenant's editorial line.
- The EV framing stops being the platform and becomes one tenant's remit, in the
  same migration step that backfills everyone else, with the module path
  untouched.
- The entitlement line is drawn with no new type in Tenant Management and no new
  fence in the shared kernel.
- Offboarding gains one registered holding and no new lifecycle state, and
  because no PlatformScope record references a tenant persona, there is no
  dangling platform reference to resolve.
- The design is buildable in one context's vertical slice, by one agent, without
  a coordinated change.

### Negative and accepted risks

- **A narrowing mid-run costs quota and egress.** Acquisition's run is fixed at
  acceptance so that a policy change mid-run cannot turn a bounded read into a
  crawl, and it keeps fetching and emitting for items Content will now refuse.
  That is the honest price of separate ways, and it is preferred to the
  alternative of auto-disabling a source because a brief narrowed. Compliance
  revision's auto-disable is justified by a legal breach; an editorial mismatch
  is not a breach, and the asymmetry is written down here so that nobody later
  "fixes the inconsistency".
- **No run-level remit fence. Accepted, with the reason stated.** One
  normalization pass can emit articles decided under two remit versions. A dedup
  run and an acquisition run pin at acceptance because a run is a bounded
  resource consumption whose limits must not move in flight, and because a
  clustering outcome is relative to the whole set. A remit verdict is per item
  and independent of the other items in the pass, so reproducing it needs only
  the version stamped on the article. If per-pass reproducibility is ever
  wanted, the fix is a Content-owned normalization pass that reads the remit
  once — never a version passed down by workflow operations, which would put a
  business fact on a generic coordinator.
- **A refusal is final.** The raw body is not retained by Content, the
  acquisition and workflow runs are terminal, and a re-fetch would mint a new
  raw item id — and `articleIdFor` derives the article id from it, so a naive
  retry would land at a different article id and become Duplicate resolution's
  problem. Rather than pretend otherwise, this record makes refusal terminal,
  makes the Advisory shadow phase mandatory before Enforcing, and names
  re-admission as undecided.
- **The persona view can be correct and misleading at the same time.** After a
  platform definition changes shape, subscriptions go stale and runs are refused
  at authorisation, while `PolicySummary` — which carries id, key, method,
  source type, enabled, subscription flag and version, and deliberately omits
  configuration — still reports the policy as enabled. The persona cannot fix
  this without deriving a decision its own rule forbids. The fix is one field on
  Acquisition's `PolicySummary` and belongs to Acquisition; until it lands, the
  view is honest about what it does not know.
- **The remit's locale clause is nearly vacuous today.** With the allowlist at
  two entries there is exactly one meaningful narrowing, and the *locale not
  published* verdict is unreachable for anything outside that set because
  `ParseLocale` rejects first. Widening the allowlist is the one change the
  owner's general-purpose decision actually requires, and this record does not
  make it.
- **`PersonaName` is a display label living in a rule-bearing aggregate.** The
  version split in clause 10 removes its mechanical harm; it remains the field
  most likely to attract company, which is why the settings-bag prohibition in
  clause 18 is permanent rather than advisory.
- **A template names source keys.** This is the one place the otherwise absolute
  rule — a remit term and a source key never appear in the same aggregate — is
  deliberately relaxed, for onboarding. The guards are that it is PlatformScope,
  discarded at copy time, causes no fetch, and is compared to nothing by any
  aggregate. The tripwire: if anyone proposes comparing a tenant's enabled
  sources to a template's suggestions *inside an aggregate*, or pinning a remit
  to a source key, the boundary has been breached, and clause 12 is why.
- **The rollout needs a cross-tenant enumeration.** "Which tenants are still
  Advisory" is exactly the query ADR-0012 clause 5 forbids a business adapter to
  make. It runs over the existing sparse tenant inventory — ADR-0012's accepted
  risk R-18, which exists because export, legal hold, restore and offboarding
  cannot otherwise avoid a scan — under a named worker role with fixed shards, a
  bounded horizon and paired-tenant tests. Naming it here is the point; leaving
  it to whoever implements the rollout is how the scope rule rots.
- **Isolation cost.** Two new tenant-owned stores mean two more holdings, two
  more checklist revisions across every active tenant, and two more paired
  Tenant A / Tenant B / Platform fixtures that must prove a remit read without a
  scope cannot compile.
- **This record is Proposed code under the ADR-0021 exception.** It carries no
  authority; the Node.js/MongoDB platform remains the sole authority for every
  binding, and the cloud tier stays locked.

### Alternatives considered

| Alternative | Why rejected or deferred |
| --- | --- |
| **A new bounded context — "Editorial Remit" or "Editorial Identity" — owning a persona catalogue and a tenant remit. This is the boundary nearly drawn** | The most attractive and the most expensive mistake available here. Three signals genuinely support it: the language, the clock and the failure appetite all differ from Acquisition's. But ADR-0002 closes the register at eleven fact-owning contexts and fixes an authority order; the context's every consequential invariant would be enforced elsewhere — the admit rule in Content, collection in Acquisition, allowance in Tenant Management — leaving a versioned configuration store with a boundary drawn round it; and its central field, subject terms, collides with the domain map's existing grant of taxonomy to Content, which would force either a second taxonomy authority or a Content-to-remit dependency reversing the stated direction. A wrong boundary becomes a deployment topology, a data-ownership model and an on-call rota. When you cannot find a meaning change between two candidates, you have one context and a premature split |
| Persona as a set of source subscriptions, or a source manifest on the tenant's remit | Re-classifying a source would bump the definition version, every subscriber's `Matches` check would return false, and run authorisation would refuse every run until each tenant re-subscribed — a platform-wide collection stop for a cosmetic re-tag. It also collapses the concept back into what already exists |
| Persona in Tenant Management | `vocabulary.go` states that it owns no business fact. An editorial standard there makes the tenant registry an editorial authority and manufactures the two-competing-tenant-shapes problem |
| Persona in Acquisition | Opposite failure appetite in one aggregate: a wrong compliance promise is a legal breach that auto-disables collection; a wrong brief is off-brief and must never stop collection. Two rules with opposite failure behaviour do not share an aggregate. It would also give two contexts a reason to refuse the same item, and put subject matter inside the compliance aggregate |
| Persona as a pure projection with no new aggregate | Of the facts a persona gathers, six already have owners and exactly one — what this newsroom is about — has none. A projection of a fact that exists nowhere is a name with no referent |
| Persona carries entitlements: quotas, features, budgets | Two aggregates would both answer "may this tenant do X" (P-01). A tier change would need an editorial review and an editorial change a billing write, and the owner would be reconciling them within a quarter |
| `EntitlementProfile` carries subject terms | A per-tenant editorial decision inside a commercial policy versioned by a different team on a different clock; every brief edit would bump the version that fences admission, invalidating live tenant contexts for an editorial typo |
| `RemitVersion` or `PersonaVersion` on `sk.AdmissionDecision` | A business type and a second staleness fence in the shared kernel, on every context's admission path, for every request. The kernel stays tiny and universal |
| Absence of a remit means admit everything | Contradicts the house rule the codebase states explicitly — the absence of a quota is a refusal and never an unlimited allowance — and would make the exception permanent |
| Absence of a remit means refuse everything | Stops every existing tenant's pipeline on ship day. The Advisory backfill makes absence impossible instead of choosing between two bad readings of it |
| A settings map, an extensions field or a JSON blob on the remit, under the pressure that every tenant's persona is bespoke | No invariant, no ceiling, no owner. Permanently refused by clause 18 |
| Auto-disabling out-of-appetite source policies when a remit narrows | Right for compliance, wrong for editorial. A narrowing emits a fact and surfaces a review list for a human; it never reaches into Acquisition |
| Renaming the Go module to match the product | Out of scope by the owner's decision; the path is an opaque identifier and changing it is repository-wide churn for no domain gain |

### Affected requirement, NFR and principle IDs

Principles P-01 (one named authority per fact), P-06 (scope explicit
everywhere), P-11 and P-12 (context ownership, dependencies inward), P-14
(contracts first), P-16 (access patterns before tables), P-26 (fixed cost waits
for a measured trigger). Requirements DDD-001, DDD-002, DDD-004, EVT-002,
DATA-001, DATA-002, TEN-001, TEN-003. Non-functional requirements NFR-DAT-001,
NFR-TEN-003, NFR-CAP-001, NFR-MNT-003. Events EVT-CNT-001 and EVT-CNT-002
(ADR-0022, amended by clause 17), EVT-CNT-003 (allocated by this record),
EVT-ACQ-001 (consumed unchanged). Grants `news:read` and `editorial:review` in
`internal/content/application/service.go`, and `sources:read` in
`internal/acquisition/application/service.go`, all read and none invented here.

### Enforcement

**What already exists and would police part of this today.** Each rule below was
read out of `tools/` before it was named.

| Guard | Rule | What it holds |
| --- | --- | --- |
| `tools/archcheck` | `cross-context` | Fires on any import between two differing `internal/<context>` trees. This is what makes "Content declares no Acquisition port", "Workflow operations never imports the remit" and "Tenant Management never imports the remit" mechanical on day one, with no config change |
| `tools/archcheck` | `scope-parameter` | A repository port that does not take a `DataScope` is a finding. This is what makes "a remit read without a scope cannot compile" enforceable rather than asserted |
| `tools/archcheck` | `layer`, `layer-position`, `boundary` | The layers table and the `forbiddenImports` list in `tools/config/architecture-boundaries.json`. A remit repository in `domain`, or an application package naming its own adapter, is a finding |
| `tools/archcheck` | `third-party-in-core`, `domain-tags` | The remit aggregate may import neither a third-party package nor a serialization struct tag, so the record shape stays in the outbound adapter |
| `tools/archcheck` | `tenant-sentinel`, `context-value` | No hard-coded tenant id in a remit fixture; no tenant identity smuggled through a context value |
| `scripts/verify_artifacts.py` | ADR structure, link resolution, pre-G0 boundary | Polices this record itself: its file name, its single status line, its date, its required sections, and that every local link resolves |
| `tools/tracecheck` | `nfr`, `requirement`, `bom` | Every NFR, requirement and BOM id cited above must have a row in its register |
| `tools/covercheck` | per-layer coverage floors | The new domain and application code must meet the floor its layer already carries |

**What has no guardrail today. Stated rather than implied.**

- **Nothing prevents a field being added to `sk.AdmissionDecision`.** No
  analyzer rule reads a struct's field set, and a named prohibition in
  `architecture-boundaries.json` expresses an import ban, not a field ban.
  Clause 18's first prohibition is today a review rule plus a test that asserts
  the type's fields; neither exists yet. This is the single most important gap
  in this record, because it guards the collision the whole design is shaped to
  avoid.
- **Nothing prevents a settings map, a `sharedkernel.Money` field, a
  `time.Duration` or a counter on `EditorialRemit`.** `domain-tags` forbids
  struct tags only. The settings-bag prohibition and the "no number that is a
  limit" rule are enforceable only as tests over the constructed type, and a new
  archcheck rule if the repository later wants them mechanical.
- **Nothing prevents a remit version travelling to workflow operations on a
  `contracts/` type.** Every adapter layer may import `contracts`, and
  `cross-context` does not read field names. The prohibition in clause 18 is a
  review rule at the contract boundary.
- **`tools/repocheck` polices nothing in this decision.** Its rules are
  `branch-name`, `compiled-binary`, `dependency-inventory`, `non-text-file`,
  `secret-literal`, `jwt-literal`, `forge-token`, `aws-key`, `signed-url`,
  `absolute-home-path` and `external-email`. None of them bears on a remit. It
  is named here only so that a later reader does not assume it does.
- **No test named below exists.** A case-insensitive search of `internal/`,
  `cmd/`, `contracts/` and `tools/` finds no remit, persona or subject-term
  symbol at all. Every name in the next list is work the implementing change
  must deliver, not evidence this record can lean on.

**The tests that would prove each invariant**, following the naming already used
in `internal/content` and `internal/acquisition`. The implementing pull request
delivers all of them, and each must be shown to fail against the pre-change
behaviour before it is trusted.

| Clause | Test |
| --- | --- |
| 4, 5 | `TestTheAdmitRuleIsPureAndReturnsTheClauseThatDecidedIt` |
| 6 | `TestAnOutOfRemitItemIsAcknowledgedAndNeverRetried` |
| 7 | `TestARevisedRemitNeverReDecidesAnArticleThatAlreadyExists` |
| 8 | `TestTheRemitDecisionIsStampedAtDraftAndHasNoSetter` |
| 9 | `TestARefusalRecordsEvidenceAndNeverTheBody` |
| 10 | `TestRenamingTheNewsroomDoesNotAdvanceTheRemitVersion` |
| 11 | `TestATemplateIsCopiedAndRevisingItChangesNoTenantsRemit` |
| 12 | `TestATenantsRemitCannotNameASourceKey` |
| 14 | `TestARemitMayOnlyNarrowTheSupportedLocales` |
| 15 | `TestAdvisoryRecordsADecisionAndRefusesNothing` and `TestEnforceIsFencedOnTheExpectedVersionAndRelaxIsNot` |
| 16 | `TestABackfillSkipsOffboardingAndSuspendedTenants` |
| 17 | `TestTheActivationFactCarriesCountsAndNeverTheTerms` |
| 18 | `TestAdmissionDecisionCarriesNoRemitOrPersonaVersion` and `TestTheRemitDeclaresNoAllowanceAndNoLimitShapedNumber` |
| Isolation | `TestTenantIsolationARemitIsReadableOnlyInsideItsOwnTenant` and `TestTenantIsolationARemitWriteUnderAForeignScopeIsRefused` |
| Projection | `TestThePersonaViewIsAssembledUnderTheCallersOwnContextAndNeverASystemOne` |

Verified by `make verify`. The guarded claim in clause 6 is the one to break
first: raise the stage attempt cap or make the out-of-remit path return an
error, and `TestAnOutOfRemitItemIsAcknowledgedAndNeverRetried` must fail. A gate
that stays green when the thing it guards is broken is guarding nothing.

### Ratified at

G0. The reviewers are those named in the development plan review table for the
Content and editorial context and for tenancy.

## What this record does not decide

- **Re-admission of a refused item.** Whether a widened remit can re-normalize
  items refused under an earlier version, from a retained collected object and
  the same raw item id. It needs its own record, and it is where Duplicate
  resolution has to be consulted.
- **The widened locale allowlist.** Which locales the platform supports, and the
  rendering, golden-fixture and review obligations each one carries. A Content
  platform change with its own pull request — the one change the general-purpose
  decision most obviously requires.
- **Whether any tier differentiates on remit size.** The mechanism is fixed here
  — a feature key asked through the gate at write time, never stored — and the
  values and the tiers are the owner's.
- **The staleness field on Acquisition's `PolicySummary`.** Acquisition's own
  change, an ADR-0023 amendment, and the prerequisite for the persona view
  telling the whole truth about a tenant's sources.
- **The grant register.** Remit reads use `news:read` and remit writes
  `editorial:review` provisionally; whether remit administration deserves a
  narrower grant is a WP-0.3 question for the register's owner, and
  `internal/content/application/service.go` already says why inventing one here
  would be wrong.
- **Whether the subject rule stays term-matching.** A classifier-assisted
  relevance judgement would be model output, which is advisory and can only
  propose; making it part of a refusal rule is a separate decision with its own
  model-gateway and reproducibility obligations.
- **Where the persona projection is built and deployed.** Today only
  `cmd/content-editorial-api` exists; the Read model capability has no
  deployable, and a materialized projection waits for a measured trigger (P-26).
  Per-request assembly is assumed until then.
- **The CPO and EPDK extraction to a separate product.** It has its own record,
  ADR-0031. This design costs it nothing and is not blocked by it.
- **Anything about how a persona shapes public rendering** — site sections,
  branding, tone, notification defaults, timezone. Publishing and Media do not
  exist yet as code, and these are exactly the fields that would turn a remit
  into an entity service. They must not accrete here; when they are needed they
  get their own aggregate and their own record.

## Related backlog items

**Work packages.** WP-5.2 (deterministic normalization, enrichment and
localization pre- and postconditions) carries the admit rule and is the package
blocked without this record. WP-5.1 (article and variant aggregate) carries the
`RemitDecision` value. WP-5.6 (editorial review state and traceability) carries
the refusal evidence and the Advisory measurement. WP-4.4 (outbox facts into
Content) supplies the raw-item fact the rule is applied to. WP-2.5A (tenant
lifecycle and fence) carries the two holding registrations and the checklist
revisions required by clause 16. WP-2.2 (outbox and inbox) carries EVT-CNT-003.
WP-0.3 (requirements baseline) owns the grant register question left open above.
All are named in [the implementation project
plan](../aws-serverless/IMPLEMENTATION_PROJECT_PLAN.md).

**Records this one depends on or amends.** ADR-0002 (its aggregate-to-context
mapping is amended; its register is not), ADR-0012 (scope, key shapes, and the
tenant-owned-aggregate rule in clause 4), ADR-0013 (the holding registrations in
clauses 4 and 5), ADR-0021 (the module path and the pre-G0 implementation
exception), ADR-0022 (clause 2 amended by clause 17), ADR-0023 (the subscription
binding this inverts, and the `PolicySummary` field left to its owner), ADR-0026
(the raw-item-to-article seam the rule sits in), ADR-0027 (the coordinator that
must not learn the remit), and ADR-0031 (the CPO and EPDK extraction, which this
neither blocks nor depends on).

**RAID.** Risk R-18 in ADR-0012 is the accepted risk the rollout's cross-tenant
enumeration runs under.

**Registry edits this record must carry with it**, none of which are decided by
writing the record alone: the ADR-0002 aggregate-mapping amendment; the ADR-0022
clause 2 amendment plus the EVT-CNT-003 allocation; the `rmt_` prefix row in the
aggregate-id table in [Naming and guardrails](../NAMING_AND_GUARDRAILS.md); and
the ADR-0013 required-holding manifest and checklist revision. Per this
repository's own recorded lesson — three gates green while checking nothing —
each of these needs its guard broken once before it is trusted.
