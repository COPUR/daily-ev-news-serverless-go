---
name: ev-saas-tenancy-models
description: How to reason about SaaS multi-tenancy in this platform - the isolation ladder from shared hardware down to a key prefix, silo versus pool versus bridge and why this platform chose pool, hard versus soft multi-tenancy, stateless isolation, the tenant-of-a-tenant problem, noisy neighbours, tiering and entitlements, per-tenant cost attribution, onboarding and offboarding, and the measured trigger that would move a tenant to its own cell. Use this whenever you are choosing or defending an isolation model, arguing about whether something should be shared, sizing a tenant's blast radius, designing onboarding, offboarding, export or erasure, reviewing a proposal that mentions tenant IDs or per-customer anything, reading an external SaaS guide or vendor document, or the user mentions multi-tenancy, tenant isolation, silo, pool, bridge, noisy neighbour, tiering, per-tenant pricing, tenant onboarding or "can it do multi-tenant" - even when they only say "one customer needs their own database".
---

# Choosing and defending a tenancy model

Authoritative source: `docs/aws-serverless/POOL_MULTI_TENANT_ARCHITECTURE.md`
— the decision, the scope vocabulary, the invariants, the persistence and
event model, and the verification gates. `NON_FUNCTIONAL_REQUIREMENTS.md`
NFR-TEN-001..008 are the measurable targets. `ARCHITECTURE_PRINCIPLES.md`
P-06..P-10 are the rules.

That document says *what this platform decided*. This skill is about *how to
think about the decision* — so that a proposal to share something, split
something, or add a per-customer feature can be argued on its merits instead
of by whoever quotes the architecture document loudest.

Companion skills: `ev-architecture-principles` (the rules), `ev-scope-first-go`
(how scope is expressed in Go), `ev-aws-well-architected` (how a design is
reviewed, including the SaaS lens).

## The isolation ladder

"Multi-tenant" is not one thing. It is a position on a ladder, and every rung
is a different answer to *where is the boundary enforced*:

| Rung | Shared | Boundary enforced by | Cost of a defect |
| --- | --- | --- | --- |
| Separate hardware | nothing | physics | none |
| Separate account or VM | hypervisor | provider isolation | very low |
| Separate OS or container | kernel | namespaces, cgroups, seccomp | low, but kernel escapes exist |
| Separate runtime instance | orchestrator | process and network policy | moderate |
| Separate database | engine | connection and credential | moderate |
| Separate schema | database | schema grants | high |
| **Shared table, scope-leading key** | everything above | **application code plus IAM conditions** | **total, if the code path is wrong** |
| Shared table, filter in the query | everything above | one `WHERE` clause someone must remember | total, and silent |

This platform sits on the second-to-last rung deliberately, and the last rung
is forbidden. The difference between them is the whole argument: a
scope-leading key makes the tenant part of the identity of the row, so a
query that forgets scope cannot be written; a filter makes it part of the
question, so a query that forgets scope returns someone else's data and looks
fine.

When someone proposes "we'll just add a tenant column", they are proposing
the last rung. That is the single most common way a multi-tenant system leaks.

## Silo, pool, and bridge

| Model | Shape | Buys | Costs |
| --- | --- | --- | --- |
| **Silo** | One stack per tenant | Simple isolation story, per-tenant tuning and residency, easy exit | Cost per tenant, N deployments to patch, slow onboarding, drift |
| **Pool** | One stack, all tenants | Onboarding in seconds, one deployment, best economics, one place to fix a bug | Blast radius, noisy neighbours, isolation depends on code, harder per-tenant compliance claims |
| **Bridge** | Pool with silos for named tenants or named components | Fits reality: most tenants pooled, a few isolated | Two operational models to keep honest; the split has to be justified per tenant, not per anxiety |

**This platform's decision is Pool as the default and Silo as Conditional** —
permitted only after a *measured* trigger, with a placement and fencing ADR,
reconciliation and rollback evidence. Both use the same contracts and the same
opaque `TenantId`, which is what makes the promotion possible at all.

The stated trade-off is worth quoting when someone forgets it: application
defects or unconstrained workloads *can* affect more than one tenant, and IAM
and infrastructure isolation in the first cell sit mostly at the environment
and context level. That is why application-enforced isolation and adversarial
verification are **release gates rather than optional hardening**.

### The argument for pool, honestly stated

Pool is not chosen because it is safer. It is chosen because a silo per
tenant means every fix ships N times, every tenant drifts, and onboarding
takes a deployment. For a platform expecting many publishers of varying size,
the operational cost of silos is paid every day and the isolation benefit is
paid once. Pool moves that cost into code, where it can be tested by fixtures
that fail when isolation is removed — which is a thing you can actually
verify, unlike "we are sure the deployments are identical".

### When the decision should be revisited

Not on request, and not on nervousness. Revisit when a **measured trigger**
fires:

- a tenant's workload demonstrably degrades quiet tenants beyond NFR-TEN-002
  after fair-share admission has been tuned;
- a contractual or regulatory residency requirement cannot be met by a
  pooled cell in the required Region;
- one tenant's data volume or cardinality breaks a shared access pattern
  (NFR-CAP-006, NFR-CAP-007);
- a compliance regime requires an isolation claim the pool cannot evidence.

"A large customer asked" is a commercial input, not a trigger. It becomes one
when it turns into a measurement or a contract term.

## Hard and soft multi-tenancy

The literature distinguishes **hard** multi-tenancy — every tenant is treated
as potentially hostile — from **soft**, where tenants belong to one
organisation and are assumed non-malicious.

**This platform is hard multi-tenant.** Tenants are unrelated publishers;
one of them may be compromised, and a tenant's users include people who
leave. Two design consequences follow, and they are the ones soft designs get
wrong:

1. **Every boundary is adversarial**, not merely tidy. An input from one
   tenant is untrusted with respect to another, which is why model retrieval,
   caches and search indexes are scoped rather than filtered.
2. **Departure is part of the threat model.** A user with valid credentials
   yesterday is an attacker today, so membership version and authorization
   staleness (NFR-TEN-004) are correctness properties, not hygiene.

## Stateless isolation

A request may be served by any instance, and no instance holds a session that
remembers which tenant it is serving. Isolation is therefore **re-derived per
request** from the verified token plus the admission decision — never held in
process state, a thread local, a connection pool binding or a cached client.

This is why "set the tenant at the start of the request and the rest of the
code inherits it" is a design smell here: it works until something runs
outside the request — a retry, a worker, a scheduled reconciler, a batch —
and then inherits nothing. Ports take an explicit scope so the compiler asks
the question every time.

## The tenant-of-a-tenant problem

A publisher who resells to sub-publishers — a **lodger**, in the literature —
is a genuinely different model, not a bigger tenant. It needs a second level
of scope, a delegation story for grants, an answer to whose entitlement is
consumed, and a rule for what the parent may see of the child.

**This platform does not model it**, and it must not be grown implicitly. The
tell is a proposal that adds a "parent tenant" or "organisation" field to an
existing aggregate. That is a bounded-context decision and an ADR before any
code, because retrofitting a second scope level onto a
`TenantScope | PlatformScope` sealed type touches every port in the system.

## Noisy neighbours are designed for, not responded to

In a pool, one tenant's burst is another tenant's latency unless something
stops it. The mechanisms are admission (hard, before work is accepted), usage
reservation (idempotent reserve and settle), fair-share scheduling on shared
queues, and per-tenant concurrency caps — with NFR-TEN-002 (quiet-tenant
impact) as the target and a soak test as the evidence.

Two things that are *not* noisy-neighbour controls, though they get proposed
as such: autoscaling (it lets the loud tenant buy more of the shared
resource) and retries (they amplify). If a design's answer to fairness is
"it scales", it has no answer.

## Tiering, entitlements and the business model

The isolation model and the pricing model are the same conversation. An
entitlement profile is where the two meet: quotas, limits, feature access and
placement eligibility live there, and the application asks the entitlement
rather than hard-coding a tier name.

Two rules keep this from rotting:

- **Tier names never appear in domain code.** A tier is a bundle of
  entitlement values chosen commercially; code asks "may this tenant do X,
  and how much" and stays out of the pricing argument.
- **A tier is not an isolation boundary** unless placement says so. Selling
  "enterprise = dedicated" creates a silo commitment, and that is a placement
  ADR with an operational cost, not a feature flag.

## Onboarding, offboarding and erasure are first-class

They are usually the last thing designed and the first thing that fails an
audit. In this platform they are lifecycle transitions with receipts:
provisioning, suspension, placement change, export, erasure and restore each
have a fence, a holding registry entry and a receipt (P-10, NFR-TEN-006/007).

The questions worth asking of any design that stores tenant data:

- **Onboarding:** can a tenant exist before its first business write, and is
  the identifier server-generated? Client-supplied tenant identifiers are the
  original sin of multi-tenant systems.
- **Suspension:** does it block new commands without destroying in-flight
  work, and can it be reversed?
- **Export:** can this store produce one tenant's data, and only that
  tenant's, on request?
- **Erasure:** can it prove deletion happened — an erasure receipt, not an
  assertion — including from backups, projections, caches and search indexes?
- **Restore:** can one tenant be restored without touching the others? This
  is the question that most often exposes a shared-table design that has no
  per-tenant recovery path.

## Per-tenant cost in a pool is an estimate, and saying so is the honest answer

Pooled compute, tables, queues and buckets have no true per-tenant cost. What
a pool can produce is a **scoped usage ledger** — requests, items, bytes,
queue operations, model tokens, all recorded with scope — plus an **approved
allocation policy** for the shared remainder (NFR-CST-004).

Resist two temptations: a per-tenant cost-allocation tag on every resource
(pooled resources are not per-tenant, so the tag lies), and a per-tenant
metric dimension (unbounded cardinality, and NFR-OBS-003 forbids it). Tenant
identity is an *attribute* in logs and ledger records, not a dimension in
metrics.

## Where external SaaS material is superseded

Vendor guides and survey papers bring useful vocabulary and some mechanics
that do not survive contact with this baseline. Correct these on sight:

| External material says | This platform does | Why |
| --- | --- | --- |
| "Assign unique tenant IDs" and share a schema | `tnt_` + 26-character Crockford Base32 ULID, server-generated, never client-supplied, in a sealed `DataScope` | An identifier a caller can choose is an identifier a caller can forge |
| Isolation by a `tenant_id` column and a query filter | Scope-leading keys plus an explicit `DataScope` parameter on every port | A filter is a thing someone forgets; a key prefix is a thing the query cannot omit |
| Multi-tenant means one shared database, multi-instance means one per customer | Pool and Silo, with the same contracts and the same `TenantId`, and Bridge as the honest middle | The instance count is an outcome of the placement decision, not the decision itself |
| A platform or system tenant for shared data | `PlatformScope` as a distinct type; `global`, `public`, `platform` and empty tenant are forbidden sentinels | A magic tenant is a tenant every wildcard query can reach |
| "Multi-tenancy is cheaper, single-tenancy is more secure" | Both are true in the abstract and neither settles a case; the trade is operational cost against blast radius, decided per measured trigger | The framing invites a security-versus-cost argument that has no evidence in it |
| Kubernetes namespaces (or equivalent) as the tenant boundary | Application-enforced scope with paired fixtures; infrastructure isolation is environment and context level in the first cell | Orchestrators are not multi-tenant by default; namespace isolation is a construction, and the platform does not run one |
| Per-tenant cost from resource tags | Scoped usage ledger plus an approved allocation policy | Pooled resources have no per-tenant cost to tag |

## How to argue a tenancy proposal

1. **Name the rung.** Where exactly is the boundary enforced in this
   proposal? If the answer is "in the query", stop there.
2. **Name what is shared and what a defect in it reaches.** Blast radius is
   the currency of this conversation.
3. **Name the evidence.** Isolation claims are proven by paired Tenant A /
   Tenant B / platform fixtures that fail when the isolation is removed
   (NFR-TEN-001). A design with no such fixture has an opinion, not a
   property.
4. **Name the cost of the alternative**, operationally and per day. Silo
   arguments usually skip the patching, drift and onboarding cost; pool
   arguments usually skip the blast radius.
5. **Name the trigger** that would change the answer later, and how it would
   be measured. A decision with no revisit condition is a decision nobody can
   revisit.

## Failure modes worth naming on sight

- **"We'll add tenancy later."** Retrofitting scope means touching every key,
  index, event, object, cache entry and port, and migrating every row with no
  authoritative answer for the ambiguous ones. It is the most expensive
  deferral available in a SaaS platform.
- **Tenant identity from transport.** A header, path segment, subdomain,
  object key or model output deciding whose data is touched.
- **A sentinel tenant** for shared data.
- **Isolation by convention** — a filter, a naming rule, a code review habit.
- **A cache added for speed that is not scoped.** This is the usual mechanism
  of a real cross-tenant leak: nobody adds a cache intending to share data.
- **Per-tenant metric dimensions**, which work in testing with three tenants
  and fail in production with three thousand.
- **An admin path with no tenant**, where a platform operator's route quietly
  becomes the way features get built because it is easier than admission.
- **One shared credential** to an external provider, so per-tenant revocation
  and per-tenant blame are both impossible.
