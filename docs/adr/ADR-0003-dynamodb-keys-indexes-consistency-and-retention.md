# ADR-0003: DynamoDB keys, indexes, consistency, retention and restore per context

Status: Proposed

Date: 2026-09-11

## Context

Row 3 of the decision register in `docs/aws-serverless/IMPLEMENTATION_ROADMAP.md`
section 6 is the persistence decision, needed by WP-2.1, the scope-first DynamoDB
and S3 adapter package; its note adds that the WP-0.0 Media access patterns are
reviewed here. Until it is recorded, WP-2.1 has no binding key grammar to build a
repository against, WP-2.2's outbox and inbox claims have no partition namespace,
and evidence row 6 in `docs/gates/G0.md` stays `Accepted: No`.

The substance is largely settled and scattered: the table model, critical query
plan, transaction boundary and restore path in
`docs/aws-serverless/POOL_MULTI_TENANT_ARCHITECTURE.md` sections 6 and 10; the
access-pattern catalogue in
`docs/aws-serverless/DOMAIN_AND_INTEGRATION_ARCHITECTURE.md` section 11; the
table register DATA-01..DATA-23 in `docs/aws-serverless/BILL_OF_MATERIALS.md`
section 4.1; and the data classes, recovery tiers and single-tenant restore
paragraph in `docs/aws-serverless/SECURITY_RELIABILITY_OPERATIONS.md` sections 2
and 14. Missing is one record that binds ADR-0012's grammar to each context's
table row, fixes the command-path consistency rule, ties retention and recovery
tier to that row, names the tenant-selective restore path, and states the order
rule of P-16: the query comes before the key.

ADR-0012 owns the cross-cutting isolation grammar — `DataScope`, the forbidden
sentinels, the Pool section 6 key shapes, the no-`Scan` port rule and the
one-transaction-one-scope rule — and is not reopened; clauses 2, 3, 4 and 7
restate it only to bind it per context and are subordinate to ADR-0012 where the
two differ. ADR-0004 owns the event envelope, outbox and inbox; ADR-0005 owns S3
classification and lifecycle; ADR-0013 owns lifecycle, offboarding and placement.
This record re-decides nothing else.

## Decision

1. **One business-authority table per bounded context.** A bounded context owns
   one tenant-owned business-authority table. Additional tables for that context
   are permitted only where BOM section 4.1 already records them with the
   reason — a separately permissioned platform-reference table (Acquisition, CPO
   intelligence), a separately retained effect journal (DATA-19), a
   metadata-only per-action lane (DATA-21) or a metadata-only physical lane
   family (DATA-22, DATA-23) — and a new one enters only as a BOM row carrying
   its reason plus an amendment here, approved under
   `docs/aws-serverless/DEVELOPMENT_PLAN.md` section 3.3 by the domain
   architecture owner with every consuming context owner. Approved platform
   reference authority lives in a separate context-owned table with its own role
   so a tenant wildcard cannot reach it. BOM section 4.1 is the register (P-01,
   P-11, P-13, NFR-DAT-001).
2. **The key grammar is binding and typed.** Every context uses the Pool
   section 6 forms unchanged: `PK=TENANT#<tenantId>#<TYPE>#<aggregateId>` with
   `SK=META` or `SK=<CHILD>#...`, and `PK=PLATFORM#<TYPE>#<aggregateId>` for
   platform reference facts. `PLATFORM` denotes the distinct `PlatformScope`
   type; `global`, `public`, `platform` and empty are forbidden sentinels
   (REC-02, P-06). Key builders take a `DataScope` and typed identifiers, never
   strings, so identical aggregate, idempotency, inbox, uniqueness and connection
   identifiers in two tenants cannot collide (TEN-003, NFR-TEN-003).
   **Amended 2026-09-24** (proposed; data key design backlog DKB-01): the
   base-table partition is the aggregate, never the tenant or the tenant's
   context. A partition keyed `TENANT#<tenantId>` or
   `TENANT#<tenantId>#<CONTEXT>` that holds every aggregate of that tenant
   does not conform. A tenant-wide listing is a named query answered by a
   tenant-leading GSI or the inventory index of clause 9, under clause 5. The
   in-memory adapters written under ADR-0021 each file a tenant, or a tenant's
   context, under one partition today. They conform when their context is
   re-keyed, and that happens before WP-2.1 pins their golden records. Clause 11
   records the child, time and bucket forms the re-keying needs. The one named
   namespace segment is DATA-11's: Tenant Management keys are
   `TENANT#<tenantId>#ORCH#<TYPE>#<aggregateId>` and
   `TENANT#<tenantId>#AUTH#<TYPE>#<aggregateId>`, plus `PLATFORM#ORCH#...` for
   platform orchestration. These physically distinct namespaces let
   `dynamodb:LeadingKeys` keep API roles out of `AUTH`, which FN-WRK-29 alone
   writes. A key builder that renders both namespaces from one function does
   not conform.
3. **GSI partitions lead with scope.** Every tenant-facing GSI partition key
   starts `TENANT#<tenantId>#` and every platform GSI partition key starts
   `PLATFORM#`; a tenant-facing GSI without tenant scope in its partition is a
   rejected change, not a finding to triage. Three worker-only prefixes are the
   closed exception set already registered in BOM section 4.1:
   `CELL#<cellId>#...` operations and subscriber indexes, DATA-22
   `LANE#<action>#<target>#PENDING#<timeBucket>#<fixedShard>` and DATA-23
   `FACT#<fact>#PENDING#<timeBucket>#<fixedShard>`. Each carries `TenantId` in
   its sort key and strongly reloads tenant scope from the tenant-leading base
   item before any effect; a fourth prefix enters only as a BOM row plus an
   amendment here. Worker-only due and outbox discovery indexes keyed
   `CELL#<cellId>#<WORK>#<timeBucket>#<fixedShard>` are routing and never
   `PlatformScope`; each needs a named worker role, fixed shards, a bounded
   horizon or page, projected and revalidated tenant scope, a fair lease and
   paired-tenant tests. A worker-only cell index a package document already
   records in another shape keeps that shape: the sparse
   `CELL#<cellId>#OBJECTCANDIDATE#<digest>` quarantine join in BOM section 4.1
   is an exact single-item query removed on terminal state plus TTL, with no
   time bucket, no sweep horizon and no lease to be fair about, and the Media
   sweeper and scheduler indexes in
   `docs/aws-serverless/MEDIA_AND_DOCUMENT_STORAGE_ARCHITECTURE.md` section 12
   carry their fixed shard in the leading segment and their horizon in the hour
   bucket. Each still needs its named worker role, separate permissioning, a
   strong tenant-leading base reload before any effect and paired-tenant tests;
   the fair lease binds wherever the index is a contended discovery sweep (P-08,
   TEN-003). The WP-0.0 Media access patterns are reviewed here and conform: in
   that Media section the DATA-24 tenant-facing
   `GSI1PK=TENANT#<t>#STATE#<s>#<dayBucket>` and
   `GSI2PK=TENANT#<t>#TARGET#<type>#<id>` are tenant-leading, and the
   sweeper and scheduler indexes named above are
   `GSI3PK=CELL#<shard>#UPLOAD#EXPIRES#<hourBucket>` and
   `GSI4PK=CELL#<shard>#CONN#PROBE#<hourBucket>`; their attribute-level detail
   stays WP-7A.0.
4. **No tenant-facing Scan and no unscoped read.** No business adapter exposes
   `Get(id)`, a table scan or an unscoped query; ports take the shape
   `Load(TenantScope, ArticleId)` or `List(PlatformScope, TariffQuery)`. `Scan`
   survives in two places only: the separately authorized, time-bounded absence
   proof after an offboarding inventory drain, and the recovery role on a
   quarantine restore table. Every list operation stays bounded and cursor-paged
   (NFR-CAP-009).
5. **The named-query rule (P-16): query, fixture, estimate, then key.** A key or
   GSI may exist only after its named operation has a fixture, a selectivity
   estimate, a skew estimate and an item-size budget, all recorded before the
   measurement that uses them (P-04). No GSI is approved without its query
   fixture. Distributions come from WP-0.2; the 24-month growth projection and
   the hot-key test at 10× the top-tenant share are NFR-CAP-007 and stay
   `Proposed` until WP-0.2 records them and G2 and G9 measure them. Section 14 of
   `docs/aws-serverless/NON_FUNCTIONAL_REQUIREMENTS.md` does not yet name a
   recorder for that threshold; WP-0.3 adds the row in the same pull request that
   records the projection (P-04). This record states no growth or skew number of
   its own.
6. **Strong read before a command decides; expected version on every change.** A
   command strongly reads its aggregate by exact key, decides, then writes
   conditionally on the expected aggregate version; a failed condition is a
   retryable conflict, never a blind overwrite. Query and UI paths use bounded,
   versioned eventual reads and surface freshness. No requirement or NFR row
   states this optimistic-concurrency rule: section 16 of
   `docs/aws-serverless/NON_FUNCTIONAL_REQUIREMENTS.md` records that citing
   NFR-DAT-001 for it is a defect, because that row states single authority only.
   The rule is therefore stated here in prose and cited to no ID; WP-0.3 either
   raises a row for it or repoints the citation.
7. **The transaction boundary is recorded, not widened.** One
   `TransactWriteItems` may carry the tenant aggregate transition, its scoped
   idempotency or inbox claim, a context-local usage claim belonging to the same
   invariant, and its scoped outbox records. It may not touch another tenant,
   another bounded context, a central usage aggregate or a platform fact; the one
   named exception is Tenant Management's closed `TENANT_BOOTSTRAP_TRANSITION`,
   unavailable to business repositories and generic batch APIs. Budgets are the
   internal ones, not service maxima: item ≤256 KiB, generic transaction ≤50
   actions and 2 MiB (NFR-CAP-001). Cross-context delivery stays at least once
   with idempotent effects (NFR-DAT-003, EVT-001).
8. **Retention, TTL, protection and recovery tier belong to the table row.** Each
   DATA row's protection column binds: point-in-time recovery, a customer-managed
   KMS key and a stream where the row names them; DATA-09 read models may trade
   PITR against a proven rebuild RTO, and DATA-10 connections are Conditional and
   TTL-expirable with no business authority. Retention follows the data class in
   security section 2 and the owning domain's decision. TTL is permitted only for
   expirable connections, challenges, caches and inbox claims where delayed
   physical deletion is acceptable, never as the sole legal deletion or
   audit-retention mechanism (NFR-DAT-006); inbox TTL exceeds the maximum replay
   and DLQ window. Every table carries one recovery tier from security section 14
   (R0A, R0B, R1, R2, R3); the NFR-REC-001..005 values stay proposals until
   WP-2.7 and WP-9.3 confirm them at representative volume.
9. **Tenant-selective restore is quarantine-and-repair, never overwrite.** PITR
   restores a whole shared table to a new table; an in-place single-tenant
   rollback does not exist. A tenant restore lands in an isolated quarantine
   table, enumerates exact tenant-prefixed items through every fixed
   `TENANT#<tenantId>#INVENTORY#<fixedBucket>` value to a stable result, proves
   no foreign scope, reconciles S3 versions and event evidence, transforms under
   a versioned tool, and imports through fenced idempotent domain repair commands
   or an approved offline migrator. The former writer is fenced and the authority
   epoch advanced before anything serves (P-18, NFR-REC-007), and the immutable
   erasure ledger is replayed from an independently retained copy — never the
   same recovery point as the table under repair — so a backup cannot resurrect a
   deleted or fenced tenant. Whole-cell and single-tenant restores are separate
   drill evidence (NFR-TEN-006, NFR-REC-006).
10. **A fixed-count, schema-versioned bucket is the only sanctioned write-heat
    remedy.** The first release carries no application sharding. If a measured
    hot key appears, the only available remedy is a fixed-count, deterministic,
    schema-versioned bucket suffix fixed per table version that keeps the
    inventory and export path deterministic, introduced after the measured
    evidence and by its own ADR amendment, never in the pull request that
    discovers the heat. Random suffixes, unbounded or runtime-variable shard
    counts, per-tenant physical tables, split-for-heat, another cell and a silo
    are each unavailable without that trigger and record. No bucket count is
    chosen here, because fixing one now would set a number before the measurement
    that justifies it (P-04).
11. **Child items, key times and fixed buckets have one form.** *Added
    2026-09-24 (proposed; data key design backlog DKB-01, DKB-03, DKB-04,
    DKB-06, DKB-07, DKB-08):* these forms were implied by clauses 2, 3, 7 and 9
    and by Pool section 6 but not written down. Each context therefore
    invented its own, and three of the inventions break a clause.
    1. *History is child items, never a growing list.* An aggregate's history
       lives in child items under the aggregate partition,
       `SK=<CHILD>#<020d ordinal>`: Content revisions `SK=REV#<020d>`,
       Newsletter versions `SK=VER#<020d>`. `SK=META` carries the aggregate's
       state, expected version and a summary of its current child, so a
       command reload and a list read never read history. No item holds a list
       attribute bounded only by count: every list attribute has a count bound
       and a byte bound. A maximum-size fixture proves the item stays within
       clause 7's 256 KiB budget (NFR-CAP-001).
    2. *A revision body is stored inline in its child item.* Content's domain
       bounds a body at 200,000 bytes (`MaxBodyBytes`). That leaves more than
       60,000 bytes of the 262,144-byte budget for the revision's other
       attributes. The headline (200 runes), the actor (200 bytes) and the
       locale (a closed set) are already bounded. The model provenance
       provider, model and mode are checked only for being non-empty today,
       and they gain byte bounds in the same change that re-keys Content. With
       those bounds, the maximum-size fixture proves the item fits, and no S3
       offload is adopted.
       Raising the domain bound so a body no longer fits is itself an
       amendment here, and one that moves bodies to an S3 reference under
       ADR-0005 by exact version and hash (P-17).
    3. *GSIs project named attributes.* A tenant-facing GSI uses an `INCLUDE`
       projection of the attributes its named query returns, never `ALL`, so no
       body or history is copied into an index.
    4. *Time in a key is fixed width.* A time in any key or GSI key is
       rendered in UTC as `2006-01-02T15:04:05.000000000Z` (Go layout; 30
       bytes), so byte order is time order. A day bucket is `YYYY-MM-DD` in
       UTC. `time.RFC3339Nano` is not a key format, because it drops trailing
       zeros and `...:00Z` then sorts after `...:00.5Z`.
    5. *The semantic outbox item is co-located and version-keyed.* Per ADR-0004
       clause 5 the context semantic outbox lives in its aggregate's partition,
       as `SK=OUTBOX#V#<020d aggregateVersion>#<03d ordinal>`. It is written with
       `attribute_not_exists(SK)` in the aggregate's transaction and ordered by
       aggregate version. No process-local or cross-aggregate sequence counter
       exists. The sparse `CELL#<cellId>#OUTBOX#<timeBucket>#<fixedShard>`
       attributes are set at commit and removed on dispatch, so pending work is
       found without a filter or a `Scan`. The inbox key is ADR-0004 clause 6's
       `TENANT#<tenantId>#INBOX#<consumer>#<kind>#<messageId>`, unchanged.
       *Amended 2026-09-24 (proposed; data key design slice DKP-10):* the
       pending index's `<timeBucket>` is the UTC day of the entry's next
       attempt, rendered `YYYY-MM-DD`, and its `<fixedShard>` count is one;
       both are schema-versioned constants (`keygrammar.TimeBucketSchemeV1`,
       `keygrammar.BucketSchemeV1`), so a different width or count is a new
       scheme plus an amendment here, never a key-shape change.
       *Amended 2026-09-24 (proposed; data key design slice DKP-13):* a
       platform-scope outbox row is co-located in its platform aggregate
       partition under the same `SK=OUTBOX#V#...` form, carries no inventory
       attribute, and while pending carries the sparse platform index
       `PLATFORM#OUTBOX#<timeBucket>#<fixedShard>` with sort key
       `<next attempt key time>#<eventId>` under the same two schemes
       (`keygrammar.PlatformOutboxPartition`), never the tenant-only `CELL#`
       index.
    6. *A fixed bucket starts at one.* Every fixed bucket or shard segment Pool
       section 6 names — the state list's `#<bucket>`, `INVENTORY#<fixedBucket>`,
       `MEMBERSHIP#<fixedBucket>`, a cell index's `<fixedShard>` — is present in
       the key from the first schema version. Its count is a schema-versioned
       constant whose first value is 1, which is no application sharding. A
       count above 1 is a clause 10 amendment made after measured evidence.
       The segment's presence is fixed now, so that raising the count later
       changes a constant, not a key shape.
    7. *Every tenant-owned item carries its inventory attribute.* Each
       tenant-owned base item carries the clause 9
       `TENANT#<tenantId>#INVENTORY#<fixedBucket>` GSI key from its first write,
       so restore, export and offboarding enumerate a tenant without knowing
       each context's partition shapes.
       *Amended 2026-09-24 (proposed; ADR-0013 clause 8, DATA-16):* the one
       exception is the DATA-16 erasure ledger,
       `TENANT#<tenantId>#ERASURE#<TYPE>#<id>` (the never-reuse reservation
       and the tombstone), which carries no inventory attribute. The inventory
       is what the erasure and restore workers enumerate; ADR-0013 clause 8
       excludes the ledger from every tenant deletion role, and clause 9 above
       replays it from an independently retained copy rather than restoring it
       with the tenant. `keygrammar.ErasurePartitionKey` is not a
       `keygrammar.BaseKey`, so no inventory entry can name a ledger item.

**Left open, with the package that closes it.** Exact attribute names, bucket
counts above clause 11's first value of one, per-query item-size budgets and per-context volume estimates remain Phase 0 and
Phase 1 work, driven by WP-0.2 distributions and delivered in WP-2.1; the WP-0.0
Media access patterns are reviewed in clause 3 and their attribute-level detail
is WP-7A.0; the optimistic-concurrency requirement row is WP-0.3; RPO and RTO
confirmation is WP-2.7 and WP-9.3, with NFR-TEN-007's single-tenant restore
objective `Proposed` until the G9 drill. No residue blocks WP-2.1 from building
against clauses 2–7.

## Consequences

### Positive

- WP-2.1 builds one key builder, one repository shape and one conditional-write
  helper for every context instead of eleven per-context inventions.
- Isolation becomes a property of the key, provable offline by paired fixtures,
  rather than a property of a role or a runtime filter (P-08, P-32).
- Retention, PITR and recovery tier are read off the same table row a reviewer is
  already looking at, so a new table cannot arrive without a tier.
- Ruling out unsanctioned sharding now keeps the deterministic export and erasure
  path intact and avoids the far more expensive un-sharding later.

### Negative and accepted risks

- Tenant-leading keys concentrate one large tenant's writes on one partition; the
  mitigation is measurement (NFR-CAP-007) and clause 10, not a pre-emptive shard.
  R-02 stays open until G2 and G9.
- A strong read before every command costs read capacity and latency. Accepted: a
  stale read followed by a write is how a second writer appears.
- Selective restore is a tool-and-drill path, not a service feature, so its
  duration is dominated by rehearsal quality; NFR-TEN-007 stays `Proposed`.
- Worker-only cell indexes are a real cross-tenant read surface, accepted only
  with a named role, fixed shards, revalidated scope and, where the index is a
  contended discovery sweep, a fair lease; a missing one is a release blocker,
  not a finding (R-16).

### Alternatives considered

| Alternative | Why rejected or deferred |
| --- | --- |
| One platform-wide single-table design | Couples release, rollback, retention, PITR and IAM across contexts and makes one context's hot partition every context's outage (P-11, P-13) |
| Tenant identifier as a non-leading attribute with a post-query filter | A filter is not isolation: the read still crosses tenants and `dynamodb:LeadingKeys` cannot constrain it (P-08, NFR-TEN-003) |
| A physical table per tenant | Contradicts the Pool default (TEN-001) and multiplies tables, streams, backups and quota against NFR-CAP-006 for isolation the application check already gives; a silo stays Conditional on a measured trigger (TEN-010) |
| A fabricated platform tenant as the platform prefix | Forbidden sentinel (REC-02, P-06); it puts platform authority inside tenant-wildcard reach |
| Eventually consistent read on the command path | A stale read plus an unconditional write produces silent divergence no reconciliation fully repairs (P-01) |
| A tenant-wide or context-wide base partition (`PK=TENANT#<tenantId>` holding every aggregate; considered 2026-09-24) | Puts one tenant's whole write rate on one partition, which clause 10 then gives no remedy for until it is measured. It lets a history list grow inside one item. It hides tenant-wide listing inside the base table instead of naming it as a query (clause 5). Keeping it would need a named-query skew estimate that does not exist, and writing one after seeing the code's shape would breach P-04 |
| An S3 reference for every revision body (considered 2026-09-24) | Adds an object write, a hash check and a second failure mode to every edit, although the 200,000-byte domain bound already fits the item budget (clause 11.2). It stays the named remedy if that bound is raised |
| Random or hash-of-identifier write sharding adopted up front | Fixes a shard count before the measurement that justifies it (P-04), breaks the deterministic inventory and export path, and cannot be reversed cheaply |
| In-place single-tenant PITR rollback | PITR restores a whole table to a new table; overwriting the live pool would discard other tenants' accepted writes |
| TTL as the deletion mechanism for retention obligations | TTL deletion is asynchronous and unproven; NFR-DAT-006 forbids it as the sole legal deletion or audit-retention mechanism |

### Affected requirement, NFR and principle IDs

DATA-001, DATA-002, DATA-003, DATA-004, EVT-001, EVT-004, TEN-001, TEN-003,
TEN-007, TEN-009, TEN-010, QUOTA-003, MIG-001, DR-001. NFR-CAP-001, NFR-CAP-002,
NFR-CAP-006, NFR-CAP-007, NFR-CAP-009, NFR-TEN-001, NFR-TEN-003, NFR-TEN-006,
NFR-TEN-007, NFR-DAT-001..007, NFR-REC-001..007, NFR-MNT-001. P-01, P-04, P-06,
P-08, P-11, P-12, P-13, P-14, P-15, P-16, P-17, P-18, P-28, P-29, P-30, P-32. BOM rows
DATA-01..DATA-23. Reconciliations REC-02 and REC-07.

### Enforcement

- **Exists today.** `tools/archcheck` fails a build on a forbidden tenant
  sentinel literal (its `sentinel-tenant` rule covers `global`, `public` and
  `TENANT#platform`-shaped strings) and on layer and cross-context imports, with
  a repository self-test. `internal/sharedkernel/tenanttest` supplies the Tenant
  A / Tenant B / Platform triple whose aggregate, idempotency, event and
  content-hash identifiers are deliberately identical, so a test proves isolation
  by scope alone, and `test/tenantisolation` runs it. `make verify-fast` and
  `make verify` run both with no cloud credential (P-32).
- **To be added by the package that introduces the pattern.** The key-shape rule
  (tenant-facing partition and GSI partition keys must lead with
  `TENANT#<tenantId>#`), the `DataScope`-parameter rule on repository ports, the
  no-`Scan` and no-`Get(id)` adapter rules and the cell-index checklist are not
  in `tools/archcheck` yet; they are WP-1.2 and WP-2.1 deliverables and belong in
  the definition of done of the package that first writes a repository (P-29).
- **Added by this record.** `tools/repocheck` gains a `gsi-fixture` rule: a pull
  request that adds or changes a GSI key-shape constant under
  `internal/*/adapters/dynamodb/` without a matching entry in that package's
  `access_patterns.json` — named query, fixture path, selectivity estimate, skew
  estimate and item-size budget — fails `make verify-fast`. The rule and its
  self-test ship with WP-2.1's first repository, so clause 5 has a mechanical
  check rather than a reviewer's judgement alone; its absence is a WP-2.1
  definition-of-done failure, not a review comment (P-29, P-30).
- **Added by the 2026-09-24 amendment.** One typed key-grammar package under
  `internal/platform/` renders every clause 2 and clause 11 form, and a new
  `tools/archcheck` rule refuses the literals `TENANT#` and `PLATFORM#` in any
  other package except `internal/sharedkernel`. That makes a hand-built key a
  build failure instead of a review finding. It ships in the data key design
  plan's first code slice (DKP-01) with a seeded-violation self-test and a fuzz
  target: no two distinct scope, type and identifier inputs render the same key,
  and every clause 11.4 key time sorts as time. Until each context is re-keyed,
  the rule carries an explicit exemption per context, and each context's
  re-keying removes its own entry. Each re-keyed context also carries a
  maximum-size fixture for clause 11.1 and 11.2 and a Tenant A / Tenant B /
  Platform inventory fixture for clause 11.7 (P-29, P-30).
- **Review rule.** Per `docs/aws-serverless/DEVELOPMENT_PLAN.md` section 3.3, a
  change touching tenant scope, keys, GSIs, object, cache or model keys requires
  the tenant platform owner and the security owner with Tenant A / Tenant B /
  Platform fixtures and a clean analyzer. A GSI presented without its named
  query, fixture, selectivity and skew estimate is rejected at that review.
- **Gate evidence.** WP-2.1's acceptance evidence at G2 is the fixture family
  that proves the clauses: cross-tenant, no-Scan, conflict and orphan tests and a
  tenant-selective restore. `python3 scripts/verify_artifacts.py` keeps this
  record's status, date, sections and index row honest (P-30).

### Ratified at

G0 ratifies this record as part of the ADR-0001..0015 disposition in evidence row
6 of `docs/gates/G0.md`; acceptance is the owner's act at the gate, and authoring
is not acceptance. The reviewers are those named in
`docs/aws-serverless/DEVELOPMENT_PLAN.md` section 3.3: the architecture owner for
the record, the tenant platform owner and security owner for the key, GSI and
scope clauses, the domain architecture owner with every consuming context owner
for the persisted-item contract clauses, and, because restore is an irreversible
effect, the security owner, the SRE owner and the product/domain owner for
retention, recovery tier and the tenant-selective restore path, with
receipt-before-effect and crash-window fixtures. G2 ratifies the key, index,
consistency and restore behaviour in evidence; G9 ratifies the growth, skew and
drill numbers this record leaves to WP-0.2, WP-2.7 and WP-9.3.

## Related backlog items

WP-2.1 (needed by), WP-0.2, WP-0.3, WP-0.4, WP-1.2, WP-2.2, WP-2.5A, WP-2.7,
WP-9.3; the data key design backlog DKB-01..DKB-13 and its implementation plan
slice DKP-00 (the 2026-09-24 amendment), recorded in
[COPUR/daily-ev-news-serverless-go#41](https://github.com/COPUR/daily-ev-news-serverless-go/pull/41);
G0 evidence row 6 and gates G2, G8, G9; roadmap section 6 row 3;
reconciliations REC-02 and REC-07; RAID risks R-02, R-09, R-16, R-18.
