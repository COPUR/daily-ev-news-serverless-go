---
name: ev-newsroom-domain-map
description: The business domain of a multi-tenant autonomous news publishing platform - what each bounded context is actually for, which subdomain role it plays, its ubiquitous language, aggregates and decisions, and which context owns a given fact. Use this whenever you are deciding where a feature or a fact belongs, naming a domain concept, reviewing a design that spans contexts, answering "who owns this", onboarding onto a context, or the user mentions editorial workflow, ingestion, media assets, publishing, newsletters, comments, reader engagement, live streaming, tenants, subscriptions or the newsroom generally - even when the word "domain" never appears.
---

# Newsroom domain map

Authoritative sources for the target platform:
`docs/aws-serverless/DOMAIN_AND_INTEGRATION_ARCHITECTURE.md` section 2
(context map) and section 3 (aggregates), `docs/aws-serverless/API_CATALOGUE.md`
(operation inventory and boundaries), `docs/aws-serverless/POOL_MULTI_TENANT_ARCHITECTURE.md`
(scope and admission), `docs/NAMING_AND_GUARDRAILS.md` (context vocabulary).
The `references/` files here carry the per-context detail; read only the one
you are working in.

This skill is the *business* half of the repository's skillset. The other
skills tell you how to build correctly; this one tells you what the thing
being built is for, so that a boundary argument can be settled by what the
business actually does rather than by whose code is closer.

## Why the boundaries fall where they do

A newsroom platform looks like one pipeline — gather, edit, publish — so the
tempting design is one service per pipeline stage. That is a *workflow*
decomposition, and it fails the moment two stages disagree about what an
article is. The boundaries below are drawn where the **language changes**:
an "article" in Acquisition is an untrusted observation with a source and a
fetch receipt; in Content it is an editable aggregate with a state machine;
in Publishing it is an immutable approved revision plus a content hash. Same
word, three meanings, three models — three contexts.

Use that test when you are unsure: if two parts of the system need the same
noun to mean different things, they are different contexts and the crossing
needs a translation, not a shared type.

## Subdomain roles

The role is a *strategic investment decision*, not a property of the
capability: Core means build it yourself and staff it well, Supporting means
build it plainly, Generic means adopt or buy unless something forces
otherwise. Roles change when the business changes.

| Context | Role | Owns the decision |
| --- | --- | --- |
| Acquisition | Core | Which sources exist, whether a fetch was compliant, what a raw item is |
| Content and editorial | Core | Whether an article is fit to publish; taxonomy and variants |
| Duplicate resolution | Supporting | Which article revision is the primary of a cluster |
| Publishing | Core | Whether an approved revision may leave the platform, and once |
| Newsletter | Supporting | Which approved articles make an edition, in what order |
| CPO intelligence | Core | What the market observation says (platform fact) and what a tenant watches (overlay) |
| Product catalog | Supporting | Which imported product version is active |
| Media and Documents | Core | Whether bytes are safe to serve, and which asset version is current |
| Tenant Management | Supporting | Whether a principal is admitted to a tenant, and on what entitlement |
| Workflow operations | Generic | Only run and stage state; it coordinates, it never decides |
| Recovery Safety Evidence | Supporting | Whether an irreversible effect has a receipt |
| Event delivery, Model gateway, Read model, Observability | Generic platform | Nothing business; transport, provider ACL, projections, telemetry |

Two entries deserve attention because they are frequently misread:

**Workflow operations coordinates and owns nothing.** It issues versioned
commands and consumes facts. The moment it reads another context's
repository or decides an editorial question, the design has grown a god
service and the boundary is gone. `tools/config/architecture-boundaries.json`
enforces the import half of this.

**Identity is a generic capability, not a business context.** Authentication
proves who a subject is. It never proves what tenant they may act in — that
is Tenant Management's `TenantAccessDecision`. Keeping them separate is what
makes a stolen or replayed token insufficient on its own.

## What each context may assume about the others

- Acquisition is **conformist** to approved feed and API contracts (it takes
  the upstream shape as given) and puts an **anti-corruption layer** around
  web sources. Dirty upstream structure never reaches Content.
- Content is a **customer** of Acquisition's facts and a **supplier** of
  approved content facts. Publishing, Newsletter and Duplicate resolution
  are its customers, and consume *facts*, never its tables.
- Publishing keeps its own ACL for each external channel. An external
  provider's vocabulary stops at that adapter.
- CPO intelligence separates a **platform fact** (an operator's observed
  tariff, owned by `PlatformScope`) from a **tenant overlay** (a watch, a
  comparison, owned by `TenantScope`). The two are never joined in one
  transaction; the read model merges them per request.
- Every context owns its own storage and publishes facts through its outbox.
  A cross-context read is a contract or a port, never a query.

The full aggregate list per context, with its invariants and the commands
and events it owns, is in `references/`:

| Read this file | When you are working on |
| --- | --- |
| `references/acquisition.md` | Sources, feeds, scraping, fetch compliance, raw items |
| `references/editorial.md` | Articles, review states, taxonomy, variants, dedup |
| `references/media.md` | Uploads, assets, versions, scanning, correlations, storage connections |
| `references/distribution.md` | Publications, approvals, external delivery, newsletters, live streams |
| `references/community-ai.md` | Reader comments, moderation, RAG answers, model tasks |
| `references/tenant-identity.md` | Tenants, memberships, entitlements, quotas, onboarding, offboarding |

## Invariants that no context may break

These are business rules, not infrastructure preferences, and they are why
the guardrails exist. The mechanism for each is in
`ev-architecture-principles` and `ev-scope-first-go`.

1. **A tenant never sees another tenant's anything.** Not articles, not raw
   feeds, not assets, not credentials, not comments, not the retrieval
   context behind an AI answer. Every tenant-owned port takes an explicit
   scope, and paired Tenant A / Tenant B / Platform fixtures prove it.
2. **Tenant identity comes only from verified admission.** A path, header,
   body field, object key or model output is at most a consistency assertion
   to be checked against the admitted context — never the source of it.
3. **An irreversible external effect happens at most once, and only after a
   receipt.** Publication, provider posts and token exchanges are the
   dangerous edge of a newsroom: a duplicate post cannot be retracted.
4. **Model output is advisory.** It can propose a headline, a translation, a
   scraper fix or a reply; it cannot approve, publish, spend, migrate or
   change configuration. A human or a rule decides.
5. **A published thing is immutable and attributable.** Approvals bind an
   exact revision and content hash; a correction is a new revision with its
   own provenance, never an edit in place.
6. **One tenant's burst cannot starve another.** Fair-share admission and
   usage reservations are part of the domain, because a shared newsroom is
   a shared resource.

## Two capabilities the target does not model yet

The directorate design study that this map draws on describes two
capabilities the target platform has no context for. Do not invent them
inside an existing context — that is how boundaries rot.

- **Live broadcast and synthetic streaming** (playlists, RTMP/HLS output,
  breaking-news tickers interrupting a running stream). Publishing owns
  *delivery of an approved revision to a channel*; a continuous stream with
  preemption is a different aggregate with a different lifetime.
- **Reader community and grounded AI replies** (comments, moderation,
  retrieval-augmented answers in the publisher's voice). Nothing in the
  target owns reader-generated content; the model gateway is a provider ACL,
  not a community context.

Both are recorded in `references/distribution.md` and
`references/community-ai.md` with the boundary each would need. Treat them
as proposals: they need a bounded-context decision and an ADR before any
code, and both carry heavy tenant-isolation obligations (a retrieval query
without a scope filter leaks one tenant's articles into another's answer).

## Where the design study is superseded

The study was written against a Java/Spring, PostgreSQL row-level-security,
`X-Tenant-Id`-header shape. The domain thinking carries over; the mechanics
do not. When you find these in a document or a proposal, correct them:

| Study says | This platform does | Why it matters |
| --- | --- | --- |
| API Gateway injects a trusted `X-Tenant-Id` header | Admission returns a `TenantAccessDecision`; the context is derived from it | A header is caller-supplied data at some hop; treating it as authority is a confused-deputy hole |
| PostgreSQL RLS or Hibernate `@TenantId` | Scope-leading keys plus explicit `DataScope` on every port | The isolation must be visible in the code path, not only in the database session |
| `s3://bucket/{tenant_id}/{asset_id}` composed by callers | Keys generated by the adapter from scope plus domain identity; callers never supply a key or prefix | A caller that can name a key can name someone else's |
| Vector search filtered by `tenant_id` metadata | Same intent, but the filter is not the boundary: retrieval runs under a scope-carrying port and is proven by paired fixtures | A metadata filter someone forgets is a silent cross-tenant leak |
| Six directorates ≈ six services | Ten business contexts plus platform capabilities; one deployable serves one context | Team shape is not context shape; the study's directorates are org units |
