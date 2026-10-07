# EV news agent functional requirements

Status: Proposed

Last reviewed: 2026-10-07

## 1. What this document is, and what it is not

This register refactors the operator-facing behaviour of the **current
Node.js/MongoDB news agent** into functional requirements this package can
design, build and gate against. Its source is that platform's own installation
guide, together with its architecture record: the DDD/hexagonal consolidation
plan, the EDA/DDD roadmap and backlog, and the 48-collection domain data
ownership catalogue.

Those documents describe a system that **exists and runs**. This one does not
describe a system that runs. Every row below is `Proposed` unless its status
says otherwise, and the Node platform remains the sole authority for every
binding until a named cohort passes a signed cutover gate (P-02). The Node
architecture record says the same thing from its own side: the Go/AWS
alternative "does not supersede this architecture without an approved context
cutover ADR."

The refactor is not a translation. Three things change deliberately:

1. **Operator wizards become use cases and screens, not a mode.** The Node
   dashboard has Install, Debugger and Administration wizards. Here the same
   separation is expressed as what a route will and will not do, derived from
   the aggregate that owns the fact (ADR-0033), so that a screen cannot offer a
   verb the domain refuses.
2. **Secrets, model providers and external publication are held back.** Each is
   named as a requirement with its blocker, rather than designed in outline.
   Sections 5 and 6 say which rule blocks each one and what would lift it.
3. **Tenancy is added.** The Node agent is single-tenant: a source, a profile
   and a daily post belong to the installation. Every requirement here is
   tenant-scoped, because a fact without a `TenantId` has no owner in this
   architecture (P-07).

## 2. Context ownership

The Node ownership catalogue assigns 48 collections to 12 contexts. The mapping
onto this package's bounded contexts is one-to-one for the business contexts and
deliberately absent for three platform capabilities.

| Node context | This package | Note |
| --- | --- | --- |
| Source acquisition | `internal/acquisition` | `sources` → `SourcePolicy` / `PlatformSourceDefinition`; `raw_items` → `AcquisitionRun` receipts plus a raw-item body store |
| Content and editorial | `internal/content` | `articles` → `Article` with its own transition table |
| Deduplication | `internal/dedup` | `dedup_clusters`, `dedup_runs` |
| Newsletter | `internal/newsletter` | `newsletter_documents` |
| Catalog | `internal/catalog` | `catalog_*` |
| CPO pricing | `internal/cpointelligence` | `cpo_*`; the EPDK read is implemented |
| Workflow operations | `internal/workflowops` | `pipeline_runs` and the operation command/audit trail |
| Identity and administration | `internal/tenantmanagement` | Tenant accounts, memberships, placement and entitlements. **Not** the same shape: the Node context holds installation-level auth and secrets, this one holds tenancy |
| Publishing | **none** | No context owns `daily_posts`, `posted_news` or X connection state here. See NEWS-013 |
| Model gateway and harness | **none** | See NEWS-005 and NEWS-019 |
| Event delivery | **none** | No outbox, no dead letter, no replay. P-15 is owed |
| Data migration and reconciliation | **none** | A cutover concern, not an agent one |

The three absences are the honest answer to "where is the core functionality":
the agent's publishing path, its model gateway and its event delivery have no
owner in this package at all.

## 3. Requirements

Priority follows the register's convention. `Status` is this package's, not the
Node platform's: everything below is implemented there.

### 3.1 Sources

| ID | Requirement | Priority | Status here |
| --- | --- | --- | --- |
| NEWS-001 | An operator registers a source by method, name, endpoint and polling cadence. The method is a closed set; `feed` is a document the source publishes for machines, `scrape` reads pages published for people and carries heavier obligations | P0 | Implemented — `SourcePolicy`, `Method`, `Compliance`; registered and subscribed through `FN-API-02` |
| NEWS-002 | A source is validated before it may be saved. The validation runs the connector against the real endpoint and reports what it found; it creates nothing, so a source that cannot be read is never registered | P0 | Implemented for `feed` |
| NEWS-003 | A `scrape` source honours robots.txt, is same-domain, and is refused when its robots decision is absent, stale or negative | P0 | Domain rules implemented (`RespectsRobots`, `RobotsFreshness`, `ErrRobotsDisallowed`, `ErrRobotsStale`); **no connector fetches robots.txt**, so no scrape source can satisfy them |
| NEWS-004 | Every read identifies this platform honestly and keeps the pace the policy promises | P0 | User agent implemented and enforced by the connector; the rate limit is recorded on the policy and **not yet enforced between reads** |
| NEWS-005 | Collected bytes are stored untrusted: hashed, filed under the collecting tenant, never interpreted, executed or rendered at rest (P-13) | P0 | Implemented — `RawItemStore` with a hash check on read |

### 3.2 Editorial and the model

| ID | Requirement | Priority | Status here |
| --- | --- | --- | --- |
| NEWS-006 | An editorial profile selects an output language, a length budget and an editorial persona per tenant | P1 | **Not built.** No aggregate owns an editorial profile |
| NEWS-007 | The selected language is persisted on the produced item and passed to the model with it | P1 | **Not built** |
| NEWS-008 | Model output is advisory. It cannot authorize a transition, a publication, a secret, a configuration or any irreversible action; a named person answers | P0 | Held as a principle and enforced where a model could appear (Dedup's merge proposal is answered by a person); **no model is called anywhere** |
| NEWS-022 | An approved or published article can be read aloud by a locally hosted speech model: the reading is a separate aggregate bound to the exact revision, its script is a person's editable text, the rendering is a proposal only a named person accepts or rejects, and nothing in the article's lifecycle depends on it | P2 | Implemented in the harness under [ADR-0034](../adr/ADR-0034-article-audio-readings.md); the only adapter is development-only and loopback-bound, so a deployed configuration cannot call a model |
| NEWS-009 | A collected raw item becomes a draft article through a normalization step owned by one context | P0 | Partial. Content owns it (ADR-0026 placed `NormalizeRawItem` there; [ADR-0035](../adr/ADR-0035-feed-entry-normalization-and-source-language.md), Proposed, makes the owner explicit). The step reads the JSON shape and the RSS items and Atom entries the feed connector collects, and takes the language from the item or the source's declaration, never a default. The harness relay delivers to it. No executor drives `StageNormalize` |

### 3.3 The pipeline and its human gates

| ID | Requirement | Priority | Status here |
| --- | --- | --- | --- |
| NEWS-010 | A preflight resolves required warnings before a first run is permitted | P1 | **Not built** |
| NEWS-011 | A pipeline run produces a newsletter **draft** and nothing else. Source setup, pipeline execution and draft generation never publish | P0 | Structurally true: no code in this package can publish anything |
| NEWS-012 | An editor authorizes a chosen newsletter variant explicitly, against exact bytes | P0 | Implemented — `NewsletterDocument` approval binds to a version and its hash |
| NEWS-013 | An editor approves individual items, then external publication is a separate, explicit, per-post human decision | P0 | **Not built and blocked.** No publishing context exists; see section 5 |
| NEWS-014 | A pipeline run is an auditable process with recorded stages, attempts, stalls and terminal outcomes | P1 | Implemented — `internal/workflowops`; the executor that drives it is not |

### 3.4 Operator surfaces

| ID | Requirement | Priority | Status here |
| --- | --- | --- | --- |
| NEWS-015 | Install, debugging and administration are separated so that daily editorial work needs none of the privileges administration needs | P1 | Partially implemented — the console separates the Administration stage from the editorial stages, and the platform families answer only through a wired context source |
| NEWS-016 | A debugging surface is read-only: it gathers health and evidence and mutates nothing | P1 | **Not built** |
| NEWS-017 | Every administrative mutation names the version it read and is refused when that version moved | P0 | Implemented — compare-and-set on the tenant epoch and the membership version |
| NEWS-018 | A screen offers only the verbs the aggregate allows in the current state, and says why when it offers none | P1 | Implemented — every console stage derives its verbs from a transition table |

### 3.5 Secrets and configuration

| ID | Requirement | Priority | Status here |
| --- | --- | --- | --- |
| NEWS-019 | A stored credential is never returned by the surface that stored it; only configuration state is displayed | P0 | **Not built and blocked**; see section 5 |
| NEWS-020 | The key that protects stored credentials comes from the process environment and is never accepted from a surface or a file | P0 | **Not built and blocked**; see section 5 |
| NEWS-021 | An optional model harness is default-off, holds no tools and no publication access, records redacted evidence only, and pauses after repeated provider failures | P1 | **Not built and blocked**; see section 6 |

## 4. What is implemented, in one sentence each

- A tenant is admitted, suspended and administered through Tenant Management,
  and every other context asks it on every request.
- A source policy is registered or subscribed, validated against its real
  endpoint, enabled and disabled.
- A feed is fetched over a locked-down HTTPS client and its items are recorded
  as run receipts with their bodies stored untrusted.
- An article moves from draft to archived through Content's transition table,
  with a person at every gate.
- A newsletter is assembled, versioned and approved against exact bytes.
- Nine operator screens derive their verbs from those tables.

## 5. Blocked by the pre-G0 boundary

NEWS-013, NEWS-019 and NEWS-020 all require credential material: an OAuth client
secret, a stored provider key, a master key. `scripts/verify_artifacts.py`
refuses certificate and key material, `.env` files and deployment workflows
before Gate G0, and `AGENTS.md` forbids adding provider tokens or certificates.
This is not a limitation to work around — it is the boundary doing its job.

Lifting it needs, in order: G0 approved; a secret-management decision recorded
as an ADR naming the store, the rotation and the audit; and for NEWS-013 a
publishing context with an owner, since no aggregate here holds a publication
ledger or a connection.

## 6. Blocked by the model-integration rule

NEWS-006, NEWS-007 and NEWS-021 need a model provider. `AGENTS.md` forbids "a
generic agent runtime, MCP server, autonomous infrastructure mutation, or direct
model-provider integration without an approved ADR **and product requirement**."

This document is the product requirement. The ADR for text generation is not
written. It would have to decide: which provider seam (the Node platform routes
every call through one gateway and that is the pattern to keep), what a prompt
and an output may contain, how evidence is redacted, what happens on repeated
failure, and — the load-bearing one — that a model's output enters as a
proposal a person answers, never as a transition.

One model call exists under a record that decides exactly those five things
for one task: [ADR-0034](../adr/ADR-0034-article-audio-readings.md) lets a
locally hosted speech model read an approved article aloud (NEWS-022). Its
rendering is a proposal a named person accepts or rejects, its only adapter is
development-only and loopback-bound, and it authorizes nothing, so NEWS-008 is
now enforced by a refusal in Content's use case rather than satisfied
trivially. NEWS-006, NEWS-007 and NEWS-021 stay blocked: they need text
generation, and the ADR for that is still unwritten.

## 7. What this document does not decide

- **Which context owns normalization** (NEWS-009). Proposed in
  [ADR-0035](../adr/ADR-0035-feed-entry-normalization-and-source-language.md):
  Content, with the translation of a feed entry in its inbound adapter at the
  EVT-ACQ-001 seam. The Acquisition and Content owners accept or amend it at G0.
- **Whether a publishing context is created here at all** (NEWS-013), or whether
  external publication stays with the Node platform through the cutover.
- **The event delivery capability.** The Node platform has a transactional
  outbox, dead letters and replay. This package has no outbox and declares no
  domain event type in Tenant Management, so P-15 is owed rather than designed.
- **Polling cadence enforcement** (NEWS-004). The policy records a rate limit;
  nothing schedules against it, because no scheduler exists.

## 8. Related records

- [Requirements traceability](REQUIREMENTS_TRACEABILITY.md) section 9 allocates
  the `NEWS` family.
- [Acquisition operator surface](operator-surfaces/acquisition.md) derives the
  screens for sections 3.1.
- [Architecture principles](ARCHITECTURE_PRINCIPLES.md) for every `P-nn`.
- [Gate G0](../gates/G0.md) for the boundary sections 5 and 6 name.
