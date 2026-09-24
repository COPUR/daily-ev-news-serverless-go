# Data Key Design Backlog

Status: Proposed findings and remediation backlog; it allocates no requirement,
BOM, DIA or ADR identifier, authorizes no resource and moves no gate. Every key
builder it cites is Proposed code written under the owner's implementation
exception (ADR-0021) and backed only by in-memory adapters

Last reviewed: 2026-09-24

## 1. Why this exists

A read-only data-architecture review, dated 2026-09-24, compared the proposed DynamoDB key design
in the in-memory adapters against
[ADR-0003](../adr/ADR-0003-dynamodb-keys-indexes-consistency-and-retention.md)
(itself Proposed), [ADR-0004](../adr/ADR-0004-integration-event-envelope-outbox-and-inbox.md),
[ADR-0012](../adr/ADR-0012-pool-isolation.md), section 6 of the
[Pool multi-tenant architecture](../aws-serverless/POOL_MULTI_TENANT_ARCHITECTURE.md)
and the [bill of materials](../aws-serverless/BILL_OF_MATERIALS.md). Each
finding below was re-checked against the cited file before it was recorded
here.

The review found no path by which one tenant reads another tenant's rows. The
`DataScope` type is sealed, every key builder refuses an unset or platform
scope where a tenant scope is required, and aggregate identifiers use a
grammar with no `#`, so one identifier cannot be spliced into another's key
(P-06, P-07). What it did find is that the key *layout* has drifted from
ADR-0003 in every context, and that two record shapes cannot stay within the
DynamoDB item budget.

Nothing is persisted and every record is `schemaVersion=1`. The items below are
cheap before WP-2.1 (DynamoDB/S3 adapters) pins the golden records and
expensive after it. That ordering, not a date, is the backlog's urgency.

## 2. How to read and work the backlog

- **Priority** is by authority and blast radius: High breaks an invariant or a
  hard platform limit; Medium makes a documented access pattern unimplementable
  on DynamoDB without a Scan or a race; Low is a contract or hygiene gap.
- **One item, one bounded context, one pull request** (`AGENTS.md`). An item
  that names several contexts is split into one pull request per context, in
  the order given.
- **Exit evidence** is what a reviewer accepts; an item is closed by that
  evidence merged, never by a percentage.
- Every item that changes a key or record carries Tenant A, Tenant B and
  platform-scope positive and negative fixtures, and regenerates its golden
  records with its source. `make verify` passes and the manifest is regenerated
  last.
- A decision item (`DKB-01`) is the owner's call. Items that depend on it wait
  for it; they are not started on a guess.

## 3. Backlog

| ID | Priority | Context(s) | Finding (evidence) | Recommended change | Principles, ADR, NFR, BOM | Depends on |
| --- | --- | --- | --- | --- | --- | --- |
| DKB-01 | High | Data architecture owner (decision) | The base partition layout contradicts ADR-0003 clause 2, which binds `PK=TENANT#<t>#<TYPE>#<aggregateId>` with `SK=META` or `SK=<CHILD>#...`. Every builder instead files a whole tenant, or a whole tenant's context, under one partition: Content `PK=TENANT#<t>` `SK=ARTICLE#<id>` (`internal/content/adapters/outbound/keys.go:19`, pinned in `testdata/article_record.golden.json`), Acquisition (`internal/acquisition/adapters/outbound/keys.go:20-21`), Duplicate Resolution, Newsletter, Workflow Operations and Catalog. A large tenant then meets the per-partition throughput ceiling as a tenant, and clause 10 forbids sharding until heat is measured | Decide once for all contexts: adopt the clause 2 grammar as written, or amend ADR-0003 with the named query, fixture and skew estimate that justify a tenant-wide partition (clause 5). Record the decision before any context changes its keys | P-04, P-05, P-16; ADR-0003 clauses 2, 5, 10 | — |
| DKB-02 | High | Shared kernel, then every context | The same drift appeared independently in six contexts, and nothing failed. Timestamp rendering in keys also differs by context (see DKB-06) | Add the guardrail before the fixes (repeated-failure rule): one typed key-grammar helper and one fixed-width UTC key-time formatter, plus a conformance test that fails when a context's key builder emits a shape ADR-0003 does not name. The shared-kernel change is its own pull request | P-16, P-30; ADR-0003 clause 2 | DKB-01 |
| DKB-03 | High | Content | An article keeps every revision, full body included, inside one item (`internal/content/adapters/outbound/record.go:27`). A body may be 200,000 bytes (`internal/content/domain/value.go:15`), so two maximum-size revisions exceed NFR-CAP-001's 256 KiB internal item budget and the DynamoDB item limit. Tenant A's next edit to such an article then fails on every retry. `toSummary` reads the last revision (`internal/content/adapters/outbound/memory.go:194`), which forces an ALL projection and copies bodies into the state index | Store revisions as child items (`SK=REV#<020d>`), keep a summary of the current revision on `META`, move large bodies to S3 by exact version and hash, and project only summary attributes into the state index. Add a size fixture at the maximum body and revision count | P-16, P-17, P-24; ADR-0003; ADR-0005; NFR-CAP-001 | DKB-01 |
| DKB-04 | High | Newsletter | A document keeps up to 200 versions (`internal/newsletter/domain/value.go:20`) of up to 50 items each (`value.go:16`) as one list inside one item (`internal/newsletter/adapters/outbound/record.go:40`). The domain bounds counts, not bytes | Store versions as child items (`SK=VER#<020d>`) and add a byte-size fixture at the maximum counts, measured against NFR-CAP-001's recorded 256 KiB budget | P-16, P-24; NFR-CAP-001 | DKB-01 |
| DKB-05 | High | Tenant Management | `TenantPartitionKey` renders a bare `TENANT#<id>` for every record the context owns (`internal/tenantmanagement/adapters/outbound/memory.go:43`). DATA-11 requires physically distinct namespaces, `TENANT#<id>#ORCH#...` for API writes and a protected `TENANT#<id>#AUTH#...` that only FN-WRK-29 writes, so that `dynamodb:LeadingKeys` can keep API roles out of authority data. A persistent adapter built on this key would let any role able to write Tenant A's orchestration items rewrite Tenant A's authority binding. Account `List` (`memory.go:363`) walks every tenant with no index behind it | One typed builder per namespace (`ORCH`, `AUTH`); a platform-scope account registry under `PLATFORM#ORCH#...` for listing; a negative fixture proving an ORCH-namespace writer cannot address an AUTH key | P-01, P-06, P-19; ADR-0012; DATA-11, FN-API-09, FN-WRK-29 | DKB-01 |
| DKB-06 | Medium | Content | State-index sort keys embed `time.RFC3339Nano` (`internal/content/adapters/outbound/record.go:104`, `keys.go:93`), which drops trailing zeros, so `...:00Z` sorts after `...:00.5Z`. `ListByState` returns rows out of order and the `GSI1SK > cursor` page walk (`memory.go:161`) can skip or repeat rows at a page boundary. The index key also lacks ADR-0003's day bucket, so one `STATE#PUBLISHED` partition grows without limit. Duplicate Resolution already uses a fixed-width format (`internal/dedup/adapters/outbound/candidates.go:51`) | Use the DKB-02 fixed-width formatter; add a fixture with sub-second and whole-second timestamps on one page boundary; add `#<dayBucket>` to `GSI1PK` | P-16; ADR-0003 clause 3; NFR-CAP-009 | DKB-02 |
| DKB-07 | Medium | Content, then Workflow Operations, Catalog, Acquisition | Outbox sort keys are `SEQ#<020d>` from a counter held in adapter memory (`internal/content/adapters/outbound/memory.go:28`, `internal/workflowops/adapters/outbound/memory.go:383`, `internal/catalog/adapters/outbound/memory.go:219`). Concurrent functions share no such counter; a counter item is either a cross-scope transaction, which ADR-0003 clause 7 forbids, or a per-tenant hot key. Pending facts are found by filtering a `Delivered` flag after the read (`internal/content/adapters/outbound/record.go:101`), and no record carries ADR-0004's sparse `CELL#<cell>#OUTBOX#<timeBucket>#<fixedShard>` index, so a relay cannot discover pending work without a Scan. In Workflow Operations, `appendOutbox` writes earlier events before checking a later event's scope (`memory.go:379-393`), leaving a partial outbox | Key outbox rows by aggregate version in the aggregate's own partition (`SK=OUTBOX#V#<020d>#<03d>`, ADR-0004 clause 5) with `attribute_not_exists`; set the sparse pending-index attributes at commit and remove them on dispatch; stage every event before writing any. Delivery stays at least once with idempotent effects | P-15, P-16, P-21; ADR-0003 clause 7; ADR-0004 clause 5 | DKB-01 |
| DKB-08 | Medium | Every context, starting with Acquisition | No record carries the `TENANT#<t>#INVENTORY#<fixedBucket>` attribute that ADR-0003 clause 9 needs for tenant-selective restore, export and offboarding; Acquisition receipts under `TENANT#<t>#RUN#<id>` (`internal/acquisition/adapters/outbound/keys.go:22`) can be found only by listing runs first. No inbox key builder exists in any context | Add the inventory attribute to every tenant-owned record and an inbox builder beside each outbox builder; add a fixture that enumerates Tenant A's inventory and finds no Tenant B or platform item | P-10, P-18; ADR-0003 clause 9; ADR-0004 | DKB-01 |
| DKB-09 | Medium | Content | Draft creation from a raw item gets its idempotency from a deterministic article identifier. That is correct for a duplicate delivery. The concern was that after an article is erased, replaying the same raw item recreates it. That replay needs an erasure that removes one article while its tenant can still act, and none exists: erasure is whole-tenant only (ADR-0013: offboarding, export, erasure, tombstone), and Tenant Management's admission refuses every lifecycle state but active, for a member and for an allowlisted service alike, so a redelivered raw-item fact for an erased tenant has no admitted context to be handled under | **Closed by evidence (DKP-16); no Content code change.** `TestTenantIsolationAnErasedTenantsRawItemCannotBeReplayed` (`test/pipeline/erasure_replay_test.go`) takes Tenant A through offboarding and erasure to its tombstone and shows the same envelope, redelivered, refused at admission for the member and the relay at every step, with nothing written; Tenant B's identical raw item id still normalizes; the platform scope cannot normalize. Article-level erasure is not a capability today: no Content use case, requirement or ADR defines it, and it needs a product requirement and an ADR before any code, which would reopen the erasure-ledger check first proposed here. The same test also shows ADR-0013 clause 8's never-reuse rule, which that argument depends on: once Tenant A is tombstoned, re-provisioning its `TenantId` is refused by the exact tenant-id check and by the bootstrap transaction, because Tenant Management's store now keeps the DATA-16 ledger (`TENANT#<t>#ERASURE#...`: a create-once reservation written in the bootstrap transaction and a create-once tombstone written in the terminal transaction, neither in the tenant inventory), and admission reads that ledger too | P-07, P-10, P-15; ADR-0013; DATA-16 | DKB-03 |
| DKB-10 | Medium | Duplicate Resolution | `Candidates.Offer` looks an article up through a sort key that starts with `publishedAt` (`internal/dedup/adapters/outbound/candidates.go:51-80`), so on DynamoDB it must read and filter the whole candidate partition. Open question: runs read the oldest 500 candidates (`internal/dedup/domain/run.go:12`); are newer candidates ever compared unless the pool is pruned? | Add an `ARTICLE#<id>` pointer item written in the same transaction under a revision condition; answer the ordering question in the context's ADR before changing it | P-16; ADR-0024 | DKB-01 |
| DKB-11 | Medium | Acquisition | Platform source definitions and their outbox (`PLATFORM#SOURCE`, `PLATFORM#SOURCE#OUTBOX`; `internal/acquisition/adapters/outbound/keys.go:24,31`) share one store with tenant policies. ADR-0003 clause 1 and DATA-13 put them in a separate `acquisition-reference` table with its own role, and the grammar is `PLATFORM#<TYPE>#<id>` | Split the platform-definition repository onto its own port and store; re-key as `PLATFORM#SOURCE#<definitionId>` | P-01, P-06, P-19; ADR-0003 clause 1; DATA-13, FN-API-12A | DKB-01 |
| DKB-12 | Low | Content, Workflow Operations | Page cursors are raw sort keys (`internal/content/adapters/outbound/memory.go:177`). The server builds the partition key, so this does not cross tenants, but it breaks NFR-CAP-009's opaque signed cursor and exposes the key layout to callers | Sign and encode cursors at the inbound adapter; add a forged-cursor negative fixture | NFR-CAP-009 | DKB-06 |
| DKB-13 | Low | Workflow Operations | The idempotency key is `SK=KEY#<idempotencyKey>` under `TENANT#<t>#WORKFLOW#KEY` (`internal/workflowops/adapters/outbound/memory.go:22`) with no operation segment and no request fingerprint, and its retention is not stated. The Pool grammar is `TENANT#<t>#IDEMPOTENCY#<operation>#<key>` | Add the operation segment and a request fingerprint that rejects a reused key with a different body; record the retention on the table row | P-15, P-21; ADR-0003 clause 8 | DKB-01 |

## 4. Suggested order

The [implementation plan](DATA_KEY_DESIGN_IMPLEMENTATION_PLAN.md) turns this
order into pull-request slices with files, fixtures and exit evidence.

1. DKB-01: the owner's grammar decision. Nothing that changes a key starts
   before it.
2. DKB-02: the guardrail, so the remaining items cannot drift again.
3. DKB-05, DKB-03 and DKB-04: the three High fixes, each its own pull request.
4. DKB-07 and DKB-08: outbox, inbox and inventory, one context per pull request,
   aligned with WP-2.2.
5. DKB-06, DKB-09, DKB-10, DKB-11, then the Low items.

## 5. Not assessed and why

- DynamoDB service limits (item size, per-partition throughput, `LeadingKeys`
  behaviour) are cited from general knowledge; confirm them against current AWS
  documentation before any threshold depends on them (P-04).
- Read and write capacity, cost per tenant and skew were not estimated: no
  named-query estimate exists yet, and choosing numbers now would set them
  before the measurement.
- S3 prefixes, Media, CPO Intelligence and the current Node.js/MongoDB
  platform were out of scope.

## 6. Verification performed

Each finding was traced to the cited source line, and to the ADR clause or BOM row it
is compared against, on `main` at `bf57f43`. No code was changed by this
document.
