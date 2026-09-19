# ADR-0012: Pool isolation: identity, scope, keys, epochs, admission and platform separation

Status: Proposed

Date: 2026-09-11

## Context

WP-1.2 builds the tenancy fitness analyzer and WP-2.1 builds the scope-first
DynamoDB and S3 adapters; neither can proceed while the isolation model is
unrecorded. `docs/aws-serverless/IMPLEMENTATION_ROADMAP.md` section 6 row 12
fixes this record's subject — identity and membership, `DataScope`, keys, GSIs,
S3, cache, epochs, admission and fairness, telemetry, platform separation — its
"Needed by" as WP-1.2 and WP-2.1, and its note that this record with ADR-0013
satisfies what the extension documents called the "ADR-12 tenancy model"
(REC-16).

Most of the model is settled in
`docs/aws-serverless/POOL_MULTI_TENANT_ARCHITECTURE.md` and is recorded here
rather than re-decided: section 1 selects one pooled cell per environment and
Region, section 3 fixes the shared-kernel grammar and eight invariants, section
4 classifies every capability by scope, section 5 request propagation and the
platform-administration exception, section 6 the key table and port shapes,
section 7 object, cache and model scoping, section 8 admission and fairness,
section 11 telemetry cardinality, section 12 the promotion path. `AGENTS.md` and
P-06, P-07 and P-08 carry the same rules into review; REC-02 rejects a sentinel
`platform` tenant, REC-03 fixes the identifier grammar, REC-07 holds session-tag
ABAC to a Media-specific control, REC-14 keeps the legacy CPO `tenantId` a CPO
execution shard rather than SaaS identity, REC-19 keeps tenancy in the existing
work packages.

What is open is the binding between those rules and the code that must obey
them. Under the owner's recorded implementation exception in `docs/gates/G0.md`
(ADR-0021) the shared kernel, the fitness tools and the paired fixtures already
exist, so this record names an executable enforcement path rather than a prose
intention. Adjacent decisions are not reopened: ADR-0006 owns token classes,
claim spellings, lifetimes and the staleness window; ADR-0013 lifecycle,
offboarding, restore, cell sizing and placement; ADR-0003 per-context keys,
indexes, consistency and retention; ADR-0004 the event envelope and
outbox/inbox; ADR-0016 the session-tag ABAC control.

## Decision

1. **Pool is the default isolation model; silo is Conditional.** One pooled cell
   per environment and Region, `cell-01`, is the tenant business data plane.
   Another cell or a silo is a measured promotion, never a default topology or a
   sales-tier claim. The triggers are the ones in Pool section 12 — sustained
   share of cell requests, concurrency, write capacity, queue dwell or model
   spend; measurable p95/p99 impact on conforming tenants; a residency boundary;
   a customer-owned KMS or account requirement; a stricter RPO/RTO — and their
   numeric values are recorded by WP-0.2 before the measurement that uses them
   (P-04), staying Proposed until G0 accepts them. A promotion additionally needs
   the placement and fencing evidence owned by ADR-0013 (TEN-010, NFR-TEN-008).
2. **`TenantId` grammar.** A tenant identifier is `tnt_` plus a canonical
   26-character uppercase Crockford Base32 ULID, regular expression
   `^tnt_[0-7][0-9A-HJKMNP-TV-Z]{25}$`, exactly 30 ASCII characters,
   server-generated before the prospective-ID receipt and never client-supplied.
   Parsing consumes exactly 128 bits and must re-encode to the identical string;
   decoder truncation or aliasing is rejected. It is not a customer name, e-mail
   domain, identity-provider username, AWS account ID or storage key, is never
   reused, and is immutable across migration and placement. In code it is an
   opaque value type: a raw string never crosses a port boundary.
3. **`DataScope` is an explicit, sealed type on every path.** `DataScope` is
   `TenantScope(TenantId)` or `PlatformScope` and nothing else, and it appears
   explicitly on the table partition key, every tenant-facing GSI partition key,
   the object key, the cache key, the event scope fragment, the idempotency
   claim, the inbox and outbox record, the usage record, the model task, the
   audit record and the response assertion. A missing, zero, malformed or
   conflicting scope fails closed before any repository or provider call.
4. **`PlatformScope` is distinct and every sentinel is forbidden.** The strings
   `global`, `public`, `platform`, an empty tenant and any fabricated platform
   tenant are forbidden in keys, claims, fixtures and code. Platform reference
   authority — EPDK observations, the public reference glossary and taxonomy, and
   approved public source definitions classified as shared at creation — lives in
   a separately permissioned context table or family and under a
   `platform/<context>/...` prefix no tenant wildcard reaches, and is immutable to
   tenant commands. A source definition private to or configured by one tenant is
   tenant-scoped; classification is explicit at creation, cannot silently change,
   and a public data class does not by itself imply `PlatformScope` (Pool section
   4). A tenant subscription, filter, editorial decision, alert or publication
   derived from a platform fact is a new tenant-owned aggregate.
5. **Key shapes are binding.** The key table in Pool section 6 is the key
   grammar: `TENANT#<tenantId>#<TYPE>#<aggregateId>` and its children,
   `PLATFORM#<TYPE>#<aggregateId>`, the tenant and platform GSI forms, the fixed
   sparse tenant inventory and the worker-only `CELL#<cellId>#...` operations and
   subscriber indexes. No business adapter exposes `Get(id)`, a table scan or an
   unscoped query; ports take the shape `Load(TenantScope, ArticleId)` or
   `List(PlatformScope, TariffQuery)` and key builders accept `DataScope` and
   typed IDs rather than strings. A tenant-facing GSI without tenant scope in its
   partition key is rejected at review; the analyzer rule that would fail the
   build is a WP-1.2 deliverable due at G1. `CELL` is routing metadata, never
   `PlatformScope` and never business authority; a cell-operations index also
   requires a named worker role, fixed shards, a bounded horizon, projected
   tenant scope, a fair lease and paired-tenant tests. Final attribute names,
   bucket counts and index projections stay open to the WP-2.1 cardinality,
   skew, selectivity, item-size and cost fixtures (NFR-CAP-001).
6. **Tenant identity comes only from a verified admission decision.**
   `TenantContext` is immutable and request-local and is built only from a
   verified principal plus a `TenantAccessDecision` returned by the internal
   `tenant-admission-api` (FN-API-11) over its bounded DATA-11 read; the shared
   kernel carries that contract as `AdmissionDecision`
   (`internal/sharedkernel/tenantcontext.go`), and the two names denote one
   decision. A body, path, query, header, object key, broker payload or model
   output never grants authority; a tenant value retained in a URL is a
   consistency assertion that must equal the verified decision. The one narrow
   exception is the platform-administration route, whose separately granted
   adapter resolves the explicit target from Tenant Management, requires reason,
   MFA and TTL policy and audits the target: the platform-operator grant stays on
   the principal while the scope stays `TenantScope(targetTenantId)`. Principal
   privilege never changes data ownership. Token classes and claim spellings
   belong to ADR-0006.
7. **Epochs fence stale authority.** Every tenant context carries
   `MembershipVersion` and `EntitlementVersion` (actor branch only) and an
   `Epochs` struct holding `Lifecycle`, `Authority`, `Placement` and `Recovery`;
   a missing, zero, stale or mismatched value fails closed before a repository
   or provider call. The decision is also dated, and `NewTenantContext` refuses
   one older than the caller's staleness bound or dated in the future, so a
   cached decision cannot outlive a revocation. `TenantAuthorityBinding` plus the authority epoch names exactly
   one writer per tenant and bounded context, so a pooled table holding
   authoritative rows for one binding and shadow rows for another never changes
   an authority phase by co-location (P-01). The staleness window (NFR-TEN-004)
   and token lifetime (NFR-SEC-002) are recorded at their current `Proposed`
   status and promoted by ADR-0006 at G0, not here.
8. **Admission is hard, reserved and tenant-fair.** Every tenant-facing operation
   passes the layered controls of Pool section 8 before it reaches business code:
   WAF plus per-tenant authenticated request limits at the edge;
   entitlement-based operation, payload, import, run, in-flight and daily budget
   reservations through the narrow `TenantUsagePort` and `TenantUsageReservation`
   (DATA-12, reconciled by Q-17); fairness keys, bounded batches and backlog
   circuits on queues; scoped keys and bounded pages on data; per-tenant and cell
   ceilings on model and provider spend. A layer that is absent is a missing
   control, not a deferred one. Reserved Lambda concurrency is a
   workload control and usage plans are tier shaping; neither is isolation or
   admission. Scheduling uses weighted or deficit fairness so one tenant cannot
   occupy every work slot. An over-limit command receives a stable throttled or
   deferred result with retry guidance and already accepted work stays durable.
   The quiet-tenant objective (NFR-TEN-002) is recorded by WP-0.2 before the skew
   test and stays Proposed until G0.
9. **Telemetry carries scope without cardinality.** `tenantId`, `cellId`, scope
   kind, epochs and policy versions are structured log and trace attributes and
   never custom-metric dimensions; there is no unbounded per-tenant metric. Cost
   and usage attribution comes from the scoped usage ledger under an approved
   allocation policy and is an estimate, never billing authority. The FN-WRK-21
   sandbox keeps its deliberate absence of an application log channel; that named
   exception is preserved, never generalized into a logging policy.
10. **One transaction, one scope; delivery is at least once with idempotent
    effects.** A transaction cannot mix two tenants or tenant and platform
    authority; the single named exception is Tenant Management's closed
    `TENANT_BOOTSTRAP_TRANSITION`. Every uniqueness and idempotency identity
    includes `TenantId`, so identical aggregate IDs, idempotency keys, event IDs,
    content hashes and cursors in two tenants never collide. Every asynchronous
    consumer revalidates envelope scope against its destination and its scoped
    command before application code; broker routing is not authorization.
11. **Shared infrastructure is never the isolation proof.** A shared execution
    role, table or bucket proves nothing about row isolation; application and
    repository design plus adversarial tests are the control, and IAM stays least
    privilege at context, table and prefix level as defence in depth. Per-request
    tenant-tagged STS sessions with `dynamodb:LeadingKeys` remain Conditional and
    Media-specific per REC-07 and ADR-0016. Every behavioural boundary ships
    Tenant A, Tenant B and Platform positive and negative fixtures, and a
    confirmed cross-tenant read, write, event, cache, object, model or response
    is a release-blocking security incident, never a flaky test.
12. **Explicitly left open, with its closer.** Final key attribute names and
    bucket counts close in WP-2.1 at G2; quiet-tenant numbers and promotion
    triggers in WP-0.2 at G0; staleness window, token lifetime and capability
    TTLs in ADR-0006 at G0; lifecycle, offboarding, restore and placement in
    ADR-0013; the analyzer rules for key builders, GSIs, object keys and cache
    keys in WP-1.2 at G1. Until each closes, the register row keeps its status.

## Consequences

### Positive

- Scope becomes a type rather than a convention: on any signature that takes
  `DataScope`, an omission is already a compile failure rather than a review
  comment, and the key, GSI, object-key and cache-key omissions become analyzer
  failures when WP-1.2 adds those rules at G1 (P-06, NFR-TEN-003).
- WP-1.2 and WP-2.1 inherit a fixed key grammar, a fixed identity source and an
  existing fixture family, so their definition of done is checkable on day one.
- The pool default keeps fixed cost low for an unmeasured early workload while
  preserving a promotion path that changes neither `TenantId` nor any contract.

### Negative and accepted risks

- Isolation is application-enforced in the first cell, so one defect can affect
  more than one tenant (R-16); that is the accepted pool trade-off and is why the
  adversarial fixtures are release gates rather than hardening.
- The sentinel rule is a literal check: it catches written sentinels and
  hard-coded identifiers but cannot prove a computed string is not one. The
  sealed `DataScope` type and the opaque `TenantId` remain the real control.
- Noisy-neighbour protection is designed but not built; until the WP-2.6
  reservations and WP-0.2 skew evidence exist, NFR-TEN-002 is a hypothesis
  (R-17).
- Every tenant-owned base item carries a fixed sparse inventory entry, costing
  write capacity on each mutation, accepted because export, legal hold, restore
  and offboarding cannot otherwise avoid a scan (R-18).
- Numbers stay Proposed: NFR-TEN-002, NFR-TEN-004, NFR-TEN-007 and NFR-SEC-002
  are not promoted here, because P-04 requires each threshold to be recorded
  before the benchmark, load test or drill that measures it, and a threshold
  changed after measurement voids the evidence. WP-0.2 and WP-0.4 write the
  quiet-tenant, skew and recovery numbers first and G0 accepts them; ADR-0006
  records the staleness window and token lifetime.

### Alternatives considered

| Alternative | Why rejected or deferred |
| --- | --- |
| Silo every tenant from launch | Strongest isolation, but fixed cost and operational cardinality are unjustified for an unmeasured early workload |
| A bridge model with selected silo tenants from the start | Deferred: Conditional on a measured trigger and the ADR-0013 placement evidence |
| One table per tenant, or one table for every context and tenant | Rejected: the first undermines pooling by resource cardinality, the second couples context ownership, transactions, IAM and blast radius |
| Sentinel tenant `platform` for shared editorial data (extension option A, REC-02) | Rejected: hides the scope decision, defeats the analyzer and puts platform facts inside tenant-wildcard reach |
| Client-supplied `X-Tenant-ID`, or a path tenant value as authority | Rejected: a confused-deputy and IDOR surface; the admission decision is the only source |
| Scan the pooled table and filter by tenant | Rejected: leaks timing and capacity and can return foreign rows; scope belongs in the key |
| Treat the shared execution role or `dynamodb:LeadingKeys` as the isolation proof | Rejected as a foundation: infrastructure sharing proves nothing about rows; session-tag ABAC stays Conditional and Media-specific (REC-07, ADR-0016) |
| A per-tenant CloudWatch metric dimension for all telemetry | Rejected: unbounded cardinality and cost; the scoped usage ledger and top-N reports carry attribution |
| A global cache or cross-tenant semantic memory | Rejected: authority and disclosure risk; explicit platform reference data is the only shared namespace |

### Affected requirement, NFR and principle IDs

TEN-001..TEN-006, TEN-008, TEN-009, TEN-010; NFR-TEN-001..NFR-TEN-005,
NFR-TEN-008, NFR-SEC-001, NFR-SEC-002, NFR-SEC-003, NFR-CAP-001, NFR-DAT-002,
NFR-MNT-001, NFR-OBS-001, NFR-OBS-003; P-01, P-04, P-06, P-07, P-08, P-09, P-12,
P-15, P-16, P-25, P-26, P-32. BOM DATA-11, DATA-12, FN-API-11, FN-WRK-21, Q-17,
S3-09, SEC-21, OBS-03, OBS-12. Reconciliations REC-02, REC-03, REC-04, REC-05,
REC-07, REC-11, REC-13, REC-14, REC-16, REC-17, REC-19. Risks R-16, R-17, R-18,
R-19.

### Enforcement

**Exists today**, under the ADR-0021 exception, running with no cloud credential
(P-32):

- `internal/sharedkernel/tenantid.go` makes `TenantId` an opaque struct;
  `ParseTenantId` enforces the 30-character grammar and the re-encode identity
  and returns `ErrTenantIdInvalid` for a lowercase, Unicode, whitespace,
  wrong-length or overflowing value. `make test-fuzz` runs `FuzzParseTenantId`
  and `FuzzTenantIdRoundTrip` against the parser.
- `internal/sharedkernel/scope.go` makes `DataScope` an opaque struct with
  unexported fields, so the only ways to obtain one are `TenantScope(id)` and
  `PlatformScope()` and the zero value is a scope that names nothing.
  `DataScope.Validate` fails closed on the zero value, on an unknown kind and on
  a tenant scope holding no tenant, and `DataScope.Equal` treats an invalid
  scope as equal to nothing, including itself.
- `internal/sharedkernel/tenantcontext.go` builds `TenantContext` only through
  `NewTenantContext` or `NewSystemTenantContext`. The actor branch takes a
  verified `Principal` and an `AdmissionDecision` and refuses an unverified
  principal, a decision for another subject, a tenant in any lifecycle but
  active, a zero membership version, a placement the request was not served by
  and a decision outside the staleness bound, returning `ErrPrincipalUnverified`,
  `ErrAdmissionDenied`, `ErrTenantSuspended`, `ErrMembershipStale`,
  `ErrPlacementMismatch` or `ErrAdmissionStale`. The system branch takes a
  service name and a scope, refuses any service outside the kernel allowlist
  with `ErrSystemActorForbidden`, and produces a context carrying no membership
  and no tenant grant.
- `tools/archcheck` fails the build on the rules `tenant-sentinel` (it compares
  each string literal for exact equality against the four in
  `tools/config/architecture-boundaries.json` — `global`, `public`,
  `TENANT#platform` and `default-tenant` — and flags any literal beginning
  `tnt_`; there is no regular expression, so a near miss such as `TENANT#global`
  or `TENANT#public`, a bare `platform` or an empty literal is not caught),
  `layer`, `layer-position`,
  `boundary`, `cross-context`, `package-name`, `domain-tags`,
  `third-party-in-core`, `forbidden-dependency`, `dependency-admission`,
  `dependency-usage`, `scope-parameter` and `context-value`, with the named
  prohibitions in `tools/config/architecture-boundaries.json` and the tool's own
  self-tests.
- `tools/repocheck` runs the `jwt-literal`, `aws-key`, `forge-token`,
  `signed-url`, `secret-literal`, `absolute-home-path` and `external-email`
  content checks, the `compiled-binary` and `non-text-file` checks, plus the
  branch standard and the dependency inventory, each with its own negative
  fixture. `compiled-binary` reads leading bytes rather than file names, because
  the content checks only open files whose extension they recognise and a build
  output has none — which is how four of them sat in the tree while this tool
  reported clean. `non-text-file` closes what reading leading bytes leaves open:
  a payload behind a text header walks past a magic-number test, so what is
  refused is content review cannot read at all. Every tracked file in this
  repository is valid UTF-8 with no NUL byte, diagrams included, because they
  are SVG; the rule states that measured property rather than an aspiration, and
  its exception list is empty. What is exempt is what `git check-ignore` says is
  exempt, not a list of directory names: skipping `.github/` and `.claude/` by
  their leading dot left two directories of committed source unread. The two
  rules hand off to each other, and that handoff leaked until N-48:
  `non-text-file` defers anything `looksExecutable` accepts to
  `compiled-binary`, which read 68 bytes and so could not confirm a Windows PE
  whose signature offset is 0x80, as every Go-emitted PE's is, so such a file
  was reported by neither. `compiled-binary` now follows the DOS header's
  `e_lfanew` into the file rather than bounding where a signature may sit. The
  hard-coded tenant identifier is caught by archcheck's `tenant-sentinel` rule
  rather than here.
- `internal/sharedkernel/tenanttest` builds the Tenant A / Tenant B / Platform
  fixtures with deliberately identical `SharedAggregateId`,
  `SharedIdempotencyKey` and `SharedContentHash`, so a passing test proves
  isolation by scope alone, and exposes a `Negatives` table of constructions
  that must each fail closed with a named error.
- The isolation suite runs across every package rather than from one directory:
  `make test-tenant-isolation` selects tests by the `TestTenantIsolation` name
  prefix over the whole module and fails if fewer than twenty run, so pointing
  the gate at a directory that tests nothing cannot make it pass.
- `make verify` runs format, vet, race unit tests, `archcheck`, `repocheck`,
  `go mod tidy -diff`, the per-layer coverage floors of ADR-0022 over every
  package, the fuzz targets, the tenant-isolation suite,
  `tracecheck-registers`, the Arm64 cross-compile target (which now builds
  `cmd/content-editorial-api`), the `unittest` suite over `scripts/` (N-46: the
  artifact check is written in Python and was the one gate here with no tests)
  and `python3 scripts/verify_artifacts.py`, which
  refuses to manifest content that is not text for the same reason `repocheck`
  refuses to commit it: at `08516fd` the manifest pinned all three compiled
  binaries then present and the check passed at 169 files, so it was asserting
  they belonged rather than catching them. The two apply the same byte test and
  now agree on scope: both exempt what git would refuse to commit, and both
  carry a reviewed, empty exception list. They remain separate implementations
  that can drift (N-47), and the script additionally skips `.claude/worktrees/`
  and `settings.local.json`, which `.gitignore` does not name.

**To be added by the package that introduces the pattern.** The analyzer now
carries the `scope-parameter` rule, which fails any application-layer function
holding a request context without naming its scope, exempting only the two
admission results a scope comes from. It also carries `domain-tags`, which fails a
storage tag on a domain type. What it still has no rule for is the key layout
itself: nothing fails a build for a key, GSI, object key or cache key built
without a scope, for a `Scan`, or for a `Get(id)`. The key builders in the
outbound adapters are tenant-leading and take a scope today, and the record
types carry `dynamodbav` tags, but the stores behind them are in-memory, so
there is no adapter against a real table for such a rule to be calibrated
against. WP-1.2 adds them with their negative fixtures at G1 and WP-2.1 adds
the key and index fixtures at G2; until both land, clauses 3 and 5 are enforced
by review against this record, and nothing in this repository fails a build for
a missing scope in a key, GSI, object key or cache key.

### Ratified at

G0 ratifies this record as part of evidence row 6 in `docs/gates/G0.md`, with
the workload distributions, tenant-impact objective, classification table and
promotion thresholds that Pool section 13 lists as the G0 tenancy exit evidence.
Per the review table in `docs/aws-serverless/DEVELOPMENT_PLAN.md` section 3.3, a
change to tenant scope, `TenantContext`, keys, GSIs, object, cache or model keys
requires the tenant platform owner and the security owner with Tenant A /
Tenant B / Platform fixtures and a clean analyzer, and the architecture owner
reviews the record itself; named people for those roles are themselves a G0
blocker (WP-0.3). G1 then ratifies the kernel types and the analyzer against
negative fixtures, and G2 the tables, indexes, objects, events, caches, quotas
and fairness.

## Related backlog items

WP-1.2 and WP-2.1 (the "Needed by" packages), WP-1.3, WP-2.2, WP-2.5, WP-2.5A,
WP-2.6, WP-2.8; WP-0.2 for the skew and quiet-tenant dimensions, WP-0.3 for named
owners and deduplicated TEN rows, WP-0.4 for acceptance. G0 evidence rows 4, 5
and 6; roadmap section 9 step 5, which names ADR-12 as a consumer of the WP-0.2
fixture manifest. Reconciliations REC-02, REC-03, REC-07, REC-14, REC-16, REC-17
and REC-19; RAID risks R-16, R-17, R-18 and R-19. No current-platform backlog
item changes: the Node/MongoDB platform remains the sole authority for every
binding until its named cohort and context pass a signed cutover gate.
