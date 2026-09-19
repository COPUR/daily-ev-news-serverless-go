# ADR-0022: Content and Editorial vertical slice

Status: Proposed

Date: 2026-09-13

## Context

The Content and editorial context was contributed as a complete Go module
declaring this repository's module path: domain, application, inbound and
outbound adapters, a composition root, an end-to-end suite and its own
guardrail tools. It builds and tests offline with no dependency outside the
standard library, and it carries twenty-five tenant-isolation tests.

Landing it raises five questions the package documents already answer
differently, or do not answer at all. This record settles them so the
divergence is written down rather than discovered later by a reviewer reading
two contradictory documents. It also records what the slice deliberately does
not do.

The slice is Proposed code under the ADR-0021 exception. It has no authority;
the Node.js/MongoDB platform remains the sole authority for every binding.

## Decision

1. **The editorial lifecycle supersedes the pipeline state list for the
   `Article` aggregate.** The aggregate's states are `DRAFT → UNDER_REVIEW →
   APPROVED → PUBLISHED → ARCHIVED`, with rejection and withdrawal returning to
   `DRAFT` and `ARCHIVED` terminal. The state list in
   [Domain and integration architecture](../aws-serverless/DOMAIN_AND_INTEGRATION_ARCHITECTURE.md)
   section 4 (`accepted → normalized → enriched → deduped → review_needed →
   approved`) describes the **acquisition and processing pipeline** a raw item
   moves through, not the editorial decision an article carries. The two are
   different axes and both are real: the pipeline states become
   `AcquisitionRun` and `RawItemReceipt` progress in the Acquisition context,
   and the editorial states live on `Article`. Section 4 is updated in the same
   pull request to say so.
2. **The context publishes nine context-local domain events**, named
   `content.article.*.v1`. They are the aggregate's own facts, committed in the
   same transaction as the state they announce. They are **not** integration
   events: the catalogue's `article.normalized.v1` (EVT-CNT-001) and
   `article.review.state.changed.v1` (EVT-CNT-002) remain the only facts this
   context publishes to other contexts.

   *Amended 2026-09-13:* the mapping onto EVT-CNT-002 is implemented in
   `adapters/outbound/integration.go`. Six of the nine events announce an
   editorial transition and become that fact; the other three stay local. The
   six now carry a `StateChange`, because an event named for a state change
   that does not say which change it was forces every consumer to re-derive it
   from the event name, and one transition cannot be derived at all: `ARCHIVED`
   is reachable from both `DRAFT` and `PUBLISHED`.

   **EVT-CNT-001 cannot be emitted yet, and the reason is a modelling gap, not
   an omission.** Its payload names the raw item and the source hash the
   article was normalized from, and the `Article` aggregate holds neither. It
   gains them when Acquisition exists and a raw item becomes an article
   (WP-4.x). Publishing the fact with those fields empty would assert
   provenance the context does not have, so it is not published at all.

   *Amended 2026-09-19:* two further corrections to this clause, found while
   checking it. The paragraph above headed "EVT-CNT-001 cannot be emitted yet"
   was true when written and is not true now:
   [ADR-0026](ADR-0026-pipeline-seams.md) clause 1 gave `Article` an `Origin`
   holding the raw item and the source policy it was collected under, and
   `adapters/outbound/integration.go` renders EVT-CNT-001 through
   `normalizedFact` for an article that carries one — its own comment reads
   "is now emittable". An article a person typed has no origin and still
   publishes no EVT-CNT-001, which is the original reasoning surviving rather
   than being overturned. Consequently the 2026-09-13 amendment's count is also
   stale: six of the nine events become EVT-CNT-002, `ArticleDrafted` becomes
   EVT-CNT-001 when the article has an origin, and two — revision and
   enrichment proposal — never leave the context.

   *Amended 2026-09-19:* the first paragraph's closing claim — that EVT-CNT-001
   and EVT-CNT-002 "remain the only facts this context publishes to other
   contexts" — is no longer true.
   [ADR-0031](ADR-0031-general-purpose-news-and-tenant-persona.md) allocates a
   third Content integration fact, EVT-CNT-003 `editorial.remit.activated.v1`,
   the fact that a tenant's editorial remit has been activated. A
   general-purpose news platform needs it because news scope is differentiated
   per tenant rather than fixed by the product, so the remit in force is a fact
   other contexts must be told about rather than infer. The facts this context
   publishes to other contexts are EVT-CNT-001, EVT-CNT-002 and EVT-CNT-003.
   The clause's rule is what survives the correction and is unchanged: a
   `content.article.*` event is the aggregate's own fact and is never exported,
   and a fact leaves this context only by being in the catalogue. EVT-CNT-003's
   payload, its consumers and the transaction that emits it are ADR-0031's to
   state and section 7 of
   [Domain and integration architecture](../aws-serverless/DOMAIN_AND_INTEGRATION_ARCHITECTURE.md)
   to record; ADR-0031 is Proposed, and this amendment is no evidence that it
   was accepted.
3. **Routes are `/v1/tenants/{tenantId}/articles/...`**, matching the canonical
   `/v1/...` rule in [Naming and guardrails](../NAMING_AND_GUARDRAILS.md) and
   the shape the Media architecture already uses. The tenant in the path is a
   consistency assertion checked against the admitted context and can only
   reject; it never selects the tenant.
4. **Content depends on Media through a port, not an adapter.** Approving an
   article for publication requires a cover asset, and the application asks the
   `MediaGateway` port whether that correlation is a validated asset *in the
   same scope*. Media is milestone M7A, so the only implementation is an
   in-memory stub; the real adapter arrives with ADR-0017's read path. The
   dependency is deliberately a question Content asks, never a key Content
   builds or bytes Content validates.
5. **Two named identifier grammars.** `TenantId` keeps the uppercase Crockford
   Base32 ULID grammar that the naming guardrails make normative for the
   customer boundary. Aggregate identifiers (`art_`, `mca_`) use 22 lower-case
   Crockford characters, stated by `sharedkernel.ValidateOpaqueId`. Both
   alphabets exclude the ambiguous glyphs, so no identifier can be
   mistranscribed into a different one. The naming guardrails gain the
   aggregate row.
6. **The shared kernel's principal model is the verified-subject shape**
   (`Principal{Subject, SessionId, Verified, Placement}`) with the grant set
   carried on the **admission decision** rather than the principal. A grant is
   an authorization fact only Tenant Management can state; a claim copied into
   a token is a copy of that fact, not the fact. `ActorPrincipal`,
   `SystemPrincipal` and the sealed `PrincipalContext` are retired.

## Consequences

### Positive

- The editorial decision is a table that can be read in one place and is tested
  exhaustively over all twenty-five ordered state pairs, including the refusal
  of every self-transition, so a retried command cannot be silently absorbed.
- Tenant identity has one derivation with nine ordered fail-closed checks, and
  every admission failure returns the same refusal, so a caller cannot probe
  which check refused it.
- The port to Media exists before Media does, so M7A implements an interface
  its consumer has already proven it can fail closed against.

### Negative and accepted risks

- **Grants are enforced, but only at two levels of granularity.** *Amended
  2026-09-13:* the admission contract now carries a `grants` array in the
  register's colon grammar, and `scopeFor` requires `news:read` to read and
  `editorial:review` to change anything. A read grant does not imply a write
  grant and a membership with no grants can do nothing. Whether approval and
  publication deserve a narrower grant than drafting is a WP-0.3 question;
  inventing one here would have added to the register without its owner. How a
  **token** conveys grants remains ADR-0006's decision: this record only fixes
  the contract between a business context and Tenant Management.
- **A system principal is exempt from the grant check**, because it holds no
  membership and so can hold no grant. Its authority is the service allowlist
  and the single command family it may issue. It stays confined to the scope it
  names, which is tested, but this context does not yet narrow it to a command
  family: a reconciler scoped to one tenant can currently read and write that
  tenant's editorial state.
- **The composition root verifies no token.** It wires no authorizer, so as
  composed it refuses every request. That is the safe direction, but it means
  the deployable is not runnable end to end.

  *Amended 2026-09-19:* measured — the deployable answered `401
  unauthenticated` on all eleven routes and no request reached Tenant
  Management. [ADR-0029](ADR-0029-local-development-principal-source.md) adds a
  development-only principal source that is off unless named exactly, so the
  slice can be exercised end to end on a clean clone. The default composition
  is unchanged and still refuses every request; the production authorizer
  remains ADR-0006's WP-2.5 work.
- The repository is in-memory. There is no DynamoDB adapter, so nothing
  persists, and the transactional outbox is proven only against a map.
- Two `ContentHash` types exist, one in the kernel (`sha256:<64 hex>`) and one
  in the content domain (bare 64 hex). Unifying them is a contract change and
  is deliberately not attempted here.
- Carrying both the pipeline and the editorial state model means a reader must
  know which axis a "state" refers to. Section 4 names both.

### Alternatives considered

| Alternative | Why rejected |
| --- | --- |
| Rewrite the aggregate onto the documented pipeline states | Conflates what the pipeline did to a raw item with what an editor decided about an article; the approval, withdrawal and publication transitions have no pipeline equivalent |
| Keep the contributed routes without the `/v1` prefix | Contradicts the canonical path rule and would need a time-bounded alias later for no benefit |
| Drop the Media port until M7A | The cover-asset invariant is a business rule; removing it to avoid naming a port would move the rule into a later, larger change |
| Enforce grants now by inventing a grants claim | The admission contract is a cross-context contract; widening it belongs with the identity decision in ADR-0006, not here |
| Publish the nine domain events as integration facts | Exports this context's internal steps as another context's dependency, which the event catalogue deliberately refuses |

### Affected requirement, NFR and principle IDs

USR-DDD-001, DDD-001..004, TEN-001..004, EVT-002, EVT-003, NFR-MNT-001,
NFR-MNT-002, NFR-TEN-001, NFR-TEN-003; P-06, P-07, P-08, P-11, P-12, P-13,
P-14, P-17, P-23, P-32.

### Enforcement

- `tools/archcheck`: layer positions, the import table, cross-context imports,
  serialization tags in domain types, and tenant sentinels or hard-coded tenant
  identifiers in shipped code. Every rule has a fixture test that proves it
  fires.
- `tools/covercheck`: per-layer coverage floors of 85% for domain and the
  shared kernel, 75% for application and 70% for adapters.
- `make test-tenant-isolation` runs every `TestTenantIsolation*` across the
  module and fails if fewer than twenty run, so the gate cannot pass vacuously.
- The state machine's transition table is proven exhaustive over all ordered
  pairs; the approval and publication invariants each have a named test listed
  in [Invariants and boundaries](../aws-serverless/INVARIANTS_AND_BOUNDARIES.md).

### Ratified at

Reviewed at WP-0.4 with the other decisions; accepted or rejected at G0. The
slice itself is G1 candidate evidence and is not evidence that any gate passed.

## Related backlog items

WP-1.1, WP-1.2, WP-5.1 (Content context), WP-7A.4 (the Media read path this
port waits for), ADR-0006 (identity, grants and the admission contract),
ADR-0017, ADR-0021; roadmap risk R-26.
