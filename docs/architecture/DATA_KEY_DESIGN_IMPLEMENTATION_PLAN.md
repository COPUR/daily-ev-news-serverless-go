# Data Key Design Implementation Plan

Status: Proposed delivery plan for the [data key design backlog](DATA_KEY_DESIGN_BACKLOG.md);
it schedules no date, allocates no requirement, BOM, DIA or ADR identifier,
authorizes no resource and moves no gate

Last reviewed: 2026-09-25

Implementation status (2026-09-25): slices DKP-01..DKP-17 are implemented,
Proposed, in the stacked pull requests #60..#68 (section 9). A parallel stack
for DKP-01..DKP-04 (#43, #45, #56 and #59) was closed as superseded on the
owner's decision; its content-addressed Newsletter body store (#56) and its
digest keys for Tenant Management (#59) were ported into the stack first.
DKP-18 (#44) and DKP-20 are follow-ups, and DKP-19 was folded into DKP-02.

## 1. What this plan covers and what it does not

It turns backlog items DKB-01..DKB-13 into an ordered set of pull requests.
Each pull request is called a *slice* here and has an identifier `DKP-nn`,
local to this plan. Every slice changes one bounded context, or the one shared
package that must come first, and names its files, fixtures and exit evidence.

In scope, all under the owner's implementation exception (ADR-0021) and all
Proposed:

- the key builders, persistence records and golden records in each context's
  `internal/<context>/adapters/outbound/` package;
- the in-memory repositories, which model DynamoDB's semantics: keys,
  conditional writes and one-scope transactions;
- tests, fixtures, fuzz targets and `tools/archcheck` rules that lock the
  grammar in.

Out of scope, and why:

- **A real DynamoDB adapter.** That is WP-2.1. It needs ADR-0003 accepted and
  `github.com/aws/aws-sdk-go-v2/service/dynamodb` admitted through
  `tools/config/dependency-inventory.json`, which names ADR-0003 as the
  admitting record. It is not in the inventory today.
- **Tables, IAM policies, `dynamodb:LeadingKeys` conditions, alarms and
  infrastructure templates.** These belong to the cloud tier, which stays
  closed until `docs/gates/G0.md` reads `Status: Approved`. Where a slice
  prepares for one of them, for example DKP-04 for DATA-11's IAM split, it
  proves the key shape the policy will rely on, not the policy.
- **Proving DynamoDB's own limits.** The in-memory adapters cannot do this.
  Size fixtures measure record bytes against NFR-CAP-001's recorded 256 KiB
  budget; the service limit itself is confirmed in WP-2.1.

## 2. Entry conditions

1. The backlog is merged ([COPUR/daily-ev-news-serverless-go#41](https://github.com/COPUR/daily-ev-news-serverless-go/pull/41)).
2. DKP-00 has recorded the grammar decision. No slice that changes a key
   starts before it.
3. Each slice branches from the latest `main`, as
   `feature/<context-shorthand>-<slug>` or `adr/<slug>`, using the shorthands
   in `docs/NAMING_AND_GUARDRAILS.md`.

## 3. The decision that gates everything: DKP-00 (DKB-01)

ADR-0003 is Proposed. Its clause 2 binds the Pool section 6 grammar,
`PK=TENANT#<tenantId>#<TYPE>#<aggregateId>` with `SK=META` or
`SK=<CHILD>#...`. Every context's code instead files a tenant, or a tenant's
context, under one partition.

| Option | What it means | Consequence for the slices |
| --- | --- | --- |
| **A. Apply clause 2 as written (recommended)** | One partition per aggregate; child items (`REV#`, `VER#`) under it; tenant-wide listings go through a tenant-leading GSI or the `INVENTORY` index, never the base table | Every context re-keys once. Listing by tenant needs a named index per query, which ADR-0003 clause 5 already demands |
| B. Amend clause 2 to allow a tenant-wide partition | Keep today's shape for named contexts | Needs, before the amendment, the named query, fixture and write-skew estimate clause 5 requires. No such estimate exists, and writing one after seeing the code's shape would breach P-04. Clause 10 then leaves a hot tenant with no remedy until measured |

The plan recommends A because it is what the ADR already says, and because B
cannot be evidenced honestly today. The data architecture owner decides. The
choice is recorded in a pull request against ADR-0003 on an `adr/` branch.
Because ADR-0003 is still Proposed, that pull request edits the ADR and does
not add a new one. Pool section 6 and ADR-0004 already name the state list
key (with its day and bucket), the inbox key and the outbox discovery index.
The amendment records only the forms nobody had written down, so that no
slice chooses them itself. This is its new clause 11:

- child sort keys `REV#<020d>` and `VER#<020d>`, with count and byte bounds on
  every list attribute;
- revision bodies inline in their child item. The 200,000-byte domain bound
  fits the 256 KiB budget once the model provenance fields gain byte bounds,
  so no S3 offload is needed;
- `INCLUDE` projections on tenant-facing GSIs;
- the fixed-width key time format (`2006-01-02T15:04:05.000000000Z`) and the
  `YYYY-MM-DD` day bucket;
- the co-located semantic outbox sort key
  `OUTBOX#V#<020d aggregateVersion>#<03d ordinal>` and the ADR-0004 clause 5
  sparse pending-index attributes;
- every fixed bucket segment present from the first schema version with a
  count of one;
- the inventory attribute on every tenant-owned item.

It also writes into clause 2 the Tenant Management `ORCH` and `AUTH`
namespaces, which DATA-11 already requires.

**Exit evidence:** the ADR-0003 pull request merged with the decision and the
forms above, and with the named reviewers recorded. Acceptance of the ADR
itself stays at its gate.

## 4. Slices

Phases run in order. Slices inside one phase touch different bounded contexts
and can run in parallel, including by separate agents or sessions.

### Phase 1: the guardrail first (repeated-failure rule)

| Slice | Items | Context | Change | Exit evidence |
| --- | --- | --- | --- | --- |
| DKP-01 | DKB-02, format half of DKB-06 | Platform (`internal/platform/keygrammar`, new) | Typed builders for `TENANT#<t>#<TYPE>#<id>`, `PLATFORM#<TYPE>#<id>` and child keys, taking `DataScope` and typed identifiers and never strings; one fixed-width UTC `KeyTime` formatter; one inventory-bucket function. It lives under `internal/platform`, which outbound adapters may import (`tools/config/architecture-boundaries.json`); `sharedkernel` is not used, because the domain imports it and must not know keys. A new `tools/archcheck` `key-literal` rule refuses string literals spelling `TENANT#`, `PLATFORM#` or an upper-case key segment outside `internal/platform/keygrammar`, `internal/sharedkernel` and test files, which is how every drifted context built its keys. In review as [COPUR/daily-ev-news-serverless-go#60](https://github.com/COPUR/daily-ev-news-serverless-go/pull/60); the parallel slice #43 was closed as superseded | A seeded violation fails `make archcheck`. A fuzz target proves that no two distinct (scope, type, id) inputs render the same key and that `KeyTime` sorts as time. Existing builders are not migrated here. The contexts that still build keys by hand are listed once in `keyLiterals.pendingMigration`, one entry per context, and an entry that no longer covers a literal is itself a finding (`key-literal-exemption-stale`), so the list only shrinks; it is empty at the top of the stack |
| DKP-18 | DKB-03 and DKB-04 enforcement, DKB-07 conditions | Platform (`internal/platform/memtable`, new) | One in-memory single-table model with DynamoDB's semantics, replacing the `rows` map, `rowKey` and conditional-write code each context's in-memory store carries today (five copies, found by a 2026-09-24 structure review recorded on the closed #41). Items are keyed by partition and sort key. Writes support `attribute_not_exists` and an expected-version condition. A transaction is refused if it spans two scopes, exceeds 50 actions or 2 MiB, or contains an item over NFR-CAP-001's 256 KiB, estimated from the record's JSON by DynamoDB's documented attribute-size rules and re-proved against the service in WP-2.1. Queries take partition-key equality plus a `begins_with` or range sort-key condition, in order, with a bounded page. An index is declared with its key attributes and an `INCLUDE` projection. The package holds no domain knowledge: records, mappers and key choices stay in each context. Open as [COPUR/daily-ev-news-serverless-go#44](https://github.com/COPUR/daily-ev-news-serverless-go/pull/44). **Moved after the stack on 2026-09-25:** it no longer gates the context slices, and it is rebased onto #60..#68 once the owner decides clause 7's transaction limit, which Dedup's `SaveCompleted` (about 1,002 actions for a 500-candidate pass) and a 1,000-product Catalog reclassification (1,006 actions) exceed and `memtable` would refuse | Tenant A / Tenant B / Platform fixtures for every condition. An oversized item, a two-scope transaction and a 51-action transaction are each refused. An index returns only its projected attributes. Coverage at or above the `internal/platform` floor |

DKP-01 is the only shared-code change the context slices depend on. It merges
alone, before any of them, because every later slice imports it (see
`ev-multi-agent-ownership` on shared-kernel serialization).

DKP-18 was planned as a second prerequisite; the implemented stack went ahead
without it. Each context's in-memory store measures its own items and
transactions, which is how the stack found a maximum-size Newsletter body over
the item budget (review log SP-3) and the transaction sizes above. DKP-18 now
follows the stack. It makes the item and transaction budgets properties of one
store instead of seven, moving each context onto `memtable` is a follow-up per
context (Tenant Management's is DKP-20), and WP-2.1 is left one seam to
replace with the DynamoDB adapter instead of seven.

### Phase 2: the High fixes

| Slice | Items | Context | Change | Fixtures | Exit evidence |
| --- | --- | --- | --- | --- | --- |
| DKP-02 | DKB-03, DKB-06 | Content | Re-key articles to `PK=TENANT#<t>#ARTICLE#<id>`: `SK=META` holds state, version and a summary of the current revision, and each revision is a child item `SK=REV#<020d>`. Bodies stay inline in their `REV#` item (ADR-0003 clause 11.2); the model provenance provider, model and mode gain byte bounds in the domain so the maximum-size fixture can pass. The state index projects summary attributes only, uses `KeyTime` and carries the day bucket (DKP-19, folded back in). `toSummary` reads the index projection, never a revision. Content's `pendingMigration` entry narrows to its outbox file until DKP-10. In review as [COPUR/daily-ev-news-serverless-go#61](https://github.com/COPUR/daily-ev-news-serverless-go/pull/61); the parallel slice #45 was closed as superseded | Tenant A article at maximum body × N revisions stays under 256 KiB per item; Tenant B cannot load Tenant A's revision by id; platform scope refused by every builder; page boundary with `…:00Z` and `…:00.5Z` on either side returns every row once | Goldens regenerated with `go test ./internal/content/adapters/outbound -update` and reviewed; `make verify` |
| DKP-03 | DKB-04 | Newsletter | Versions become child items `SK=VER#<020d>` under the document's aggregate partition, and listing becomes a named tenant-leading index (`TENANT#<t>#NEWSLETTERS#<fixedBucket>`). Bodies leave the table: `MaxBodyBytes` is 256 KiB, the whole item budget before any key, so they are content-addressed objects under the tenant-leading key `tenant/<t>/newsletter/body/sha256/<hex>`, in the S3-shaped store ADR-0005 governs (clause 2(a)). In review as [COPUR/daily-ev-news-serverless-go#63](https://github.com/COPUR/daily-ev-news-serverless-go/pull/63), which ported this approach from #56 (closed as superseded) | Tenant A document at 200 versions × 50 items: each item under 256 KiB; a maximum-size body round-trips as an object and adds no item; Tenant B and platform-scope negatives | New goldens; `make verify` |
| DKP-04 | DKB-05 | Tenant Management | Every current-authority record (account, membership, placement, entitlements, context authority binding, allowlist entry) files under `TENANT#<t>#AUTH#<TYPE>#<id>`, one typed builder per record; free-text subjects and allowlist values are carried as SHA-256 digests so no value can spell a namespace segment. Account `List` reads a platform registry under `PLATFORM#ORCH#TENANTS#<fixedBucket>` and loads each account by exact key; memberships list from the tenant-leading `TENANT#<t>#MEMBERSHIP#<fixedBucket>` index, in subject-digest order. `TenantPartitionKey` removed. The move onto `memtable` needs Rehydrate constructors for five authority aggregates that carry fencing epochs, so it is DKP-20, after DKP-18. In review as [COPUR/daily-ev-news-serverless-go#62](https://github.com/COPUR/daily-ev-news-serverless-go/pull/62), which ported the digest keys from #59 (closed as superseded) and also carries tenant id never-reuse (ADR-0013 clause 8), the gap DKP-16 found | An ORCH-namespace writer cannot address any AUTH key, for Tenant A or B: no AUTH key matches `TENANT#*#ORCH#*` or `PLATFORM#ORCH#*` under IAM `StringLike`, adversarial subjects included, plus a fuzz target; paging memberships returns each exactly once; account listing returns Tenant A and B through the registry without walking tenants; a platform-scope registry read refuses a tenant scope | `make verify`; the key prefixes a future `LeadingKeys` policy will match are pinned in a golden |

### Phase 3: re-key the remaining contexts (option A)

Each slice re-keys one context to the clause 2 grammar and adds the
`INVENTORY` attribute to every tenant-owned record (the record half of
DKB-08). Doing both in one pull request means each context's golden records
change once, not twice.

| Slice | Items | Context | Also carries |
| --- | --- | --- | --- |
| DKP-05 | DKB-01 (A), DKB-08 | Acquisition | DKB-11: platform definitions move behind their own port and store (`PLATFORM#SOURCE#<definitionId>`, DATA-13); receipts become findable through the inventory, without listing runs first |
| DKP-06 | DKB-01 (A), DKB-08, DKB-10 | Duplicate Resolution | `ARTICLE#<id>` pointer item written in the same transaction as the candidate, under a revision condition. The oldest-500 ordering question is answered in ADR-0024 first; this slice does not change the ordering |
| DKP-07 | DKB-01 (A), DKB-08, DKB-13 | Workflow Operations | Idempotency key `TENANT#<t>#IDEMPOTENCY#<operation>#<key>` with a stored request fingerprint; a reused key with a different body is refused; retention recorded on the table row in ADR-0003 |
| DKP-08 | DKB-01 (A), DKB-08 | Catalog | — |
| DKP-09 | DKB-08 | Content, Newsletter, Tenant Management | The inventory attribute only, for the three contexts re-keyed in phase 2 |

**Fixtures for every phase 3 slice:** enumerating Tenant A's inventory
returns every Tenant A item and no Tenant B or platform item. Every builder
refuses the platform scope, or, for platform facts, a tenant scope. Each slice
removes its context from the archcheck exemption list.

### Phase 4: outbox and inbox (aligned with WP-2.2)

Content goes first as the reference; the other contexts follow its shape.

| Slice | Items | Context | Change |
| --- | --- | --- | --- |
| DKP-10 | DKB-07, inbox half of DKB-08 | Content | Outbox rows co-located in the aggregate partition and keyed `OUTBOX#V#<020d aggregateVersion>#<03d ordinal>`, written with `attribute_not_exists` in the aggregate's one-scope transaction; sparse pending-index attributes set at commit and removed on dispatch; the adapter-held `sequence` counter and the `Delivered` filter are removed. An inbox builder `TENANT#<t>#INBOX#<consumer>` with a claim key per event id |
| DKP-11 | DKB-07 | Workflow Operations | Same shape, and `appendOutbox` stages every event before writing any (fixes the partial write) |
| DKP-12 | DKB-07 | Catalog | Same shape |
| DKP-13 | DKB-07 | Acquisition | Same shape, for tenant and platform outboxes separately |
| DKP-14 | DKB-07 | Duplicate Resolution | Same shape |
| DKP-15 | DKB-07 | Newsletter | Same shape |

**Fixtures for every phase 4 slice:**

- Two concurrent commits on different aggregates of Tenant A both land, with no
  key collision.
- A duplicate commit of the same aggregate version is refused by the condition.
- The relay finds Tenant A's pending facts through the sparse index without
  reading Tenant B's.
- A redelivered event is claimed once by the inbox and its effect is applied
  once. Delivery stays at least once; nothing here claims exactly once.

### Phase 5: remaining Medium and Low items

| Slice | Items | Context | Change | Fixtures |
| --- | --- | --- | --- | --- |
| DKP-16 | DKB-09 | Content (evidence only) | **Closed by evidence, as the owner decided; no Content code change.** No erasure ledger port is added to Content: erasure is whole-tenant (ADR-0013), and admission refuses a tenant in any state but active, so a raw-item replay for an erased tenant has no admitted context. Article-level erasure is not a capability today and needs a product requirement and an ADR before any code | `TestTenantIsolationAnErasedTenantsRawItemCannotBeReplayed` in `test/pipeline/erasure_replay_test.go`: Tenant A normalizes a raw item, reaches its tombstone through Tenant Management's administration use case and account transitions, and the same envelope (same event id) is refused at admission for the member and the relay at every step, writing nothing; Tenant B's identical raw item id normalizes to the same derived article id in its own scope; the platform scope is refused; and re-provisioning Tenant A's erased identifier is refused by the exact tenant-id check and the bootstrap transaction, against the DATA-16 never-reuse ledger (ADR-0013 clause 8) |
| DKP-17 | DKB-12 | Content, then Workflow Operations (one slice each) | Cursors are signed and encoded at the inbound adapter; the outbound adapter never returns a raw key | Forged cursor refused; Tenant A's cursor presented under Tenant B's scope refused |
| DKP-19 | Day-bucket half of DKB-06 | Content | **Folded into DKP-02 (#61).** The state index partition carries Pool section 6's `#<day>#<bucket>` (`FixedBucket` at one), and `ListByState` walks a window of UTC days, newest first: 31 by default and at most 31 (`ListWindowDays`). That number was chosen by the slice rather than recorded before its fixture, so it is open for the owner to confirm or replace (P-04) | A listing spanning a day boundary returns every row once, in time order; a window beyond the maximum is refused; Tenant A's window never reads Tenant B's day partitions |
| DKP-20 | DKB-04 enforcement for DATA-11 (SR-1) | Tenant Management | Follow-up after DKP-18 (#44). Move the in-memory store onto `memtable`. The domain gains Rehydrate constructors for `TenantAccount`, `TenantMembership`, `TenantPlacement`, `EntitlementProfile` and `TenantAuthorityBinding` that re-check every invariant the transitions keep (state, epochs, receipt sequence, residency, transfer phase), and the adapter gains records, mappers and goldens. The registry entry and the account stay separate single-scope transactions (clause 7). Split out of DKP-04 on 2026-09-25 so the authority-domain change is reviewed on its own | Every record at its maximum size stays under 256 KiB; corrupt storage (foreign scope, epoch below the receipt sequence, unknown state, a transfer phase without a successor) is refused on read; Tenant A / Tenant B / Platform fixtures from DKP-04 pass unchanged |

## 5. Definition of done for every slice

A slice is done when all of the following are true:

1. It changes one bounded context, or the one package of DKP-01 or DKP-18.
2. It has Tenant A, Tenant B and platform-scope positive and negative fixtures
   for every key it adds or changes.
3. Its golden records were regenerated with `-update` and the diff was
   reviewed, not merely accepted.
4. `make verify` passes. That covers format, vet, race tests, `archcheck`,
   `repocheck`, tidy, coverage, fuzz, tenant isolation, the arm64
   cross-compile, the Python script tests and the documentation checks.
5. Its backlog row is updated with the merged pull request, and a dated entry
   is appended to `docs/aws-serverless/PACKAGE_REVIEW_LOG.md`.
6. `python3 scripts/verify_artifacts.py --write-manifest` ran last, after the
   final rebase. `ARTIFACT_MANIFEST.sha256` conflicts between parallel slices
   are resolved by regenerating it, never by hand.

## 6. Dependencies and parallel work

```mermaid
flowchart LR
  DKP00[DKP-00 ADR-0003 decision] --> DKP01[DKP-01 keygrammar + archcheck rule]
  DKP01 --> DKP02[DKP-02 Content]
  DKP01 --> DKP03[DKP-03 Newsletter]
  DKP01 --> DKP04[DKP-04 Tenant Management]
  DKP01 --> P3[DKP-05..08 re-key]
  DKP02 --> DKP09[DKP-09 inventory]
  DKP03 --> DKP09
  DKP04 --> DKP09
  DKP02 --> DKP10[DKP-10 Content outbox/inbox]
  P3 --> P4[DKP-11..15 outboxes]
  DKP10 --> P4
  DKP02 --> DKP16[DKP-16 erasure replay]
  DKP02 --> DKP17[DKP-17 cursors]
  P4 --> DKP18[DKP-18 memtable, after the stack]
  DKP18 --> DKP20[DKP-20 Tenant Management onto memtable]
```

- **Serialization points:** DKP-00 and DKP-01, then the manifest in every
  slice. DKP-18 follows the stack and is its own serialization point: it lands
  alone, then each context moves onto it in its own slice.
- **Parallel work:** DKP-02, DKP-03 and DKP-04 are independent contexts.
  DKP-05..08 are independent of each other and of phase 2.
- **One owner per context:** a context's re-key slice and its outbox slice
  should have the same owner, because the second builds on the first's goldens.

## 7. How progress is reported

Progress is reported as backlog items closed by merged evidence, High first,
never as a percentage. The isolation indicator for every slice is the same:
the tenant-isolation gate passes with the slice's new negatives in it.

## 8. Risks

| Risk | Effect | Mitigation |
| --- | --- | --- |
| DKP-00 is deferred | Every key-changing slice waits; code keeps drifting | DKP-01's archcheck rule can merge with an exemption list for every context before the decision, so no new context adds a raw key literal meanwhile |
| Golden churn hides a regression | A reviewer accepts a large golden diff unread | Each slice's pull request states the old and new key shape per record type in its description |
| In-memory semantics diverge from DynamoDB | A slice passes locally but fails on the service in WP-2.1 | Size fixtures measure attribute bytes; conditional-write and one-scope-transaction rules are enforced by the in-memory repositories; WP-2.1 repeats the fixtures against the service |
| The model provenance byte bounds (DKP-02) are picked after the size fixture runs | Voids the evidence (P-04) | The bounds are written into the Content domain and its pull-request description before the fixture is added |

## 9. Where each slice landed

The stack is merged in order, each pull request based on the one before it,
and its review-log entries are in [COPUR/daily-ev-news-serverless-go#68](https://github.com/COPUR/daily-ev-news-serverless-go/pull/68).

| Slice | Pull request | Note |
| --- | --- | --- |
| DKP-00 | [COPUR/daily-ev-news-serverless-go#60](https://github.com/COPUR/daily-ev-news-serverless-go/pull/60) | The ADR-0003 amendment; #42, which carried it alone, was closed as redundant |
| DKP-01 | [COPUR/daily-ev-news-serverless-go#60](https://github.com/COPUR/daily-ev-news-serverless-go/pull/60) | With the pending-index forms, the DATA-16 ledger namespace and the cursor package |
| DKP-02, DKP-10 | [COPUR/daily-ev-news-serverless-go#61](https://github.com/COPUR/daily-ev-news-serverless-go/pull/61) | DKP-19 folded in; DKP-09 and DKP-17 for Content too |
| DKP-04 | [COPUR/daily-ev-news-serverless-go#62](https://github.com/COPUR/daily-ev-news-serverless-go/pull/62) | Digest keys from #59; DKP-09, DKP-16's evidence test and tenant id never-reuse too |
| DKP-03, DKP-15 | [COPUR/daily-ev-news-serverless-go#63](https://github.com/COPUR/daily-ev-news-serverless-go/pull/63) | Body store from #56; DKP-09 for Newsletter too |
| DKP-05, DKP-13 | [COPUR/daily-ev-news-serverless-go#64](https://github.com/COPUR/daily-ev-news-serverless-go/pull/64) | The platform pending form's grammar is in #60 |
| DKP-06, DKP-14 | [COPUR/daily-ev-news-serverless-go#65](https://github.com/COPUR/daily-ev-news-serverless-go/pull/65) | |
| DKP-07, DKP-11 | [COPUR/daily-ev-news-serverless-go#66](https://github.com/COPUR/daily-ev-news-serverless-go/pull/66) | DKP-17 for Workflow Operations too; the replay rule follows #58 (review log SP-2) |
| DKP-08, DKP-12 | [COPUR/daily-ev-news-serverless-go#67](https://github.com/COPUR/daily-ev-news-serverless-go/pull/67) | Empties the `key-literal` pending list |
| DKP-18 | [COPUR/daily-ev-news-serverless-go#44](https://github.com/COPUR/daily-ev-news-serverless-go/pull/44) | Open; follows the stack |
| DKP-20 | not started | Follows DKP-18 |
