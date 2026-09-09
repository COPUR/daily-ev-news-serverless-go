# Tenant Management, and why identity is separate

The study's "Tenant & Identity Directorate" is one unit holding two things
the target deliberately keeps apart:

| Study | Target | Role |
| --- | --- | --- |
| Authentication, RBAC | Identity and administration | **Generic capability — not a business bounded context** |
| Tenants, subscriptions, quotas, provisioning | Tenant Management | Supporting |

The study also calls the combined unit the *Core SaaS Domain*. The target
classifies Tenant Management as Supporting. Both readings are defensible and
the distinction is worth understanding: if you sell a multi-tenant platform,
tenancy is table stakes that must be flawless but does not win deals —
journalism and market intelligence do. Supporting means *build it plainly
and correctly*, not *build it carelessly*; the tenancy invariants are the
strictest in the platform.

## Why the split matters

Authentication answers **who is this subject**. Tenant Management answers
**may this subject act in this tenant, right now, with what entitlement and
where**. Collapsing them produces the single most common multi-tenant
vulnerability: a valid token treated as sufficient authority.

Keeping them apart is what makes these all fail closed:

- a token that is genuine but whose membership was revoked a minute ago,
- a token for tenant A replayed against tenant B's resource,
- a token issued before a lifecycle suspension,
- a token valid in one cell presented in another,
- a platform operator's token used on a tenant-member route, or the reverse.

## Ubiquitous language

- **Tenant** — the customer boundary; identified only by an opaque,
  server-generated `TenantId`. Never a name, domain, email or account
  number.
- **Membership** — the versioned link between a subject and a tenant,
  carrying tenant-level grants.
- **Entitlement profile** — the tier's limits expressed as data: request
  and command budgets, storage bytes, object counts and sizes, media
  classes, model spend, concurrency.
- **Admission decision** (`TenantAccessDecision`) — the server-side answer
  that a principal may act in a tenant now, carrying membership version and
  the lifecycle, authority, placement and recovery epochs. It is the *only*
  source of tenant identity in a request.
- **Epoch** — a monotonic fence. When lifecycle, authority, placement or
  identity recovery changes, the epoch moves and every context derived
  before it is stale.
- **Placement** — which cell serves a tenant. Routing metadata, never
  business authority.
- **Usage reservation** — capacity claimed *before* budgeted work starts,
  so that a burst is refused up front rather than discovered halfway.

## Aggregates and invariants

| Aggregate | Invariant that must hold |
| --- | --- |
| `TenantAccount` | Lifecycle transitions are explicit and epoch-fenced; a suspended tenant's requests stop before any business code |
| `TenantMembership` | Versioned; a stale version cannot build a context |
| `EntitlementProfile` | Versioned policy; a command names the version it was admitted under |
| `TenantPlacement` | Epoch-fenced; a wrong-cell request fails closed rather than being helpfully rerouted mid-flight |
| `TenantUsageReservation` | Claimed before the work, released or settled after; the hard admission boundary |

## The lifecycle the business actually needs

Onboarding, provisioning (scoped keys, storage prefixes, defaults),
tier changes, suspension, and offboarding with data export and erasure.
Offboarding is the part most designs skip and the part regulators ask
about: a deletion decision is a step-up, destructive-profile command that
commits an immutable intent, and no destructive effect happens before the
matching receipt.

The study is right that this is GDPR/KVKK territory. The mechanism is
`ev-architecture-principles` and the Pool document's lifecycle section; the
business point is that "delete my data" must be answerable with evidence,
not with an assurance.

## Business competencies this context needs

- Tier design: what genuinely differentiates Basic from Pro from
  Enterprise, and which limits are honest rather than arbitrary.
- Cost attribution: per-tenant usage is derived from a usage ledger and
  structured logs — never from a metric dimension, which is how cardinality
  explodes — and it informs pricing without being presented as billing
  truth.
- Fair-share thinking: one tenant's legitimate burst must not degrade
  another's floor. This is a product promise as much as an engineering one.

## Frequently proposed, frequently wrong

- **"The gateway injects `X-Tenant-Id`, so the service can trust it."** No.
  At the receiving end that is caller-supplied data. Derive the context
  from the admission decision; treat any tenant value in a path, header or
  body as an assertion to be checked against it.
- **"Cache the admission decision for the session."** Bounded caching is
  fine (minutes, per the staleness NFR); caching it for a session defeats
  revocation, which is the point of having it.
- **"Let a tenant administrator manage their own placement or entitlement."**
  Those are platform-operator decisions with an audited target and a
  reason. A tenant administrator can never acquire a platform grant.
