# Data Key Design Implementation Plan

Status: Proposed delivery plan for the [data key design backlog](DATA_KEY_DESIGN_BACKLOG.md);
it schedules no date, allocates no requirement, BOM, DIA or ADR identifier,
authorizes no resource and moves no gate

Last reviewed: 2026-09-24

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
| DKP-01 | DKB-02, format half of DKB-06 | Platform (`internal/platform/keygrammar`, new) | Typed builders for `TENANT#<t>#<TYPE>#<id>`, `PLATFORM#<TYPE>#<id>` and child keys, taking `DataScope` and typed identifiers and never strings; one fixed-width UTC `KeyTime` formatter; one inventory-bucket function. It lives under `internal/platform`, which outbound adapters may import (`tools/config/architecture-boundaries.json`); `sharedkernel` is not used, because the domain imports it and must not know keys. A new `tools/archcheck` `key-grammar` rule refuses the string literals `TENANT#` and `PLATFORM#` outside `internal/platform/keygrammar` and `internal/sharedkernel`, and `DataScope.String()` in any outbound adapter, which is how every drifted context built its keys. In review as [COPUR/daily-ev-news-serverless-go#43](https://github.com/COPUR/daily-ev-news-serverless-go/pull/43) | A seeded violation fails `make archcheck`. A fuzz target proves that no two distinct (scope, type, id) inputs render the same key and that `KeyTime` sorts as time. Existing builders are not migrated here. The seven contexts that still build keys by hand are listed once in `keyGrammar.pendingContexts`, and a listed context that no longer draws a finding is itself a finding (`key-grammar-stale`), so the list only shrinks |
| DKP-18 | DKB-03 and DKB-04 enforcement, DKB-07 conditions | Platform (`internal/platform/memtable`, new) | One in-memory single-table model with DynamoDB's semantics, replacing the `rows` map, `rowKey` and conditional-write code each context's in-memory store carries today (five copies, found by the 2026-09-24 structure review). Items are keyed by partition and sort key. Writes support `attribute_not_exists` and an expected-version condition. A transaction is refused if it spans two scopes, exceeds 50 actions or 2 MiB, or contains an item over NFR-CAP-001's 256 KiB, estimated from the record's JSON by DynamoDB's documented attribute-size rules and re-proved against the service in WP-2.1. Queries take partition-key equality plus a `begins_with` or range sort-key condition, in order, with a bounded page. An index is declared with its key attributes and an `INCLUDE` projection. The package holds no domain knowledge: records, mappers and key choices stay in each context. In review as [COPUR/daily-ev-news-serverless-go#44](https://github.com/COPUR/daily-ev-news-serverless-go/pull/44) | Tenant A / Tenant B / Platform fixtures for every condition. An oversized item, a two-scope transaction and a 51-action transaction are each refused. An index returns only its projected attributes. Coverage at or above the `internal/platform` floor |

These are the plan's only shared-code changes. Each merges alone, before any
context slice, because every later slice imports both (see
`ev-multi-agent-ownership` on shared-kernel serialization). DKP-18 makes the
item budget a property of the store rather than of each context's fixture:
before it, no in-memory store measured item size, which is why DKB-03 and
DKB-04 were invisible. From phase 2 on, each slice also moves its context's
in-memory store onto `memtable` and deletes the context's own table code; the
one exception is Tenant Management, whose move is its own slice, DKP-20. That
also leaves WP-2.1 one seam to replace with the DynamoDB adapter instead of
seven.

### Phase 2: the High fixes

| Slice | Items | Context | Change | Fixtures | Exit evidence |
| --- | --- | --- | --- | --- | --- |
| DKP-02 | DKB-03, DKB-06 | Content | Re-key articles to `PK=TENANT#<t>#ARTICLE#<id>`: `SK=META` holds state, version and a summary of the current revision, and each revision is a child item `SK=REV#<020d>`. Bodies stay inline in their `REV#` item (ADR-0003 clause 11.2); the model provenance provider, model and mode gain byte bounds in the domain so the maximum-size fixture can pass. The state index projects summary attributes only and uses `KeyTime`; its day bucket moved to DKP-19. `toSummary` reads the index projection, never a revision. The repository moves onto `memtable`. Content stays in `keyGrammar.pendingContexts` until DKP-10, because its outbox partition is still hand-built. Draft, stacked on #43 and #44: [COPUR/daily-ev-news-serverless-go#45](https://github.com/COPUR/daily-ev-news-serverless-go/pull/45) | Tenant A article at maximum body × N revisions stays under 256 KiB per item; Tenant B cannot load Tenant A's revision by id; platform scope refused by every builder; page boundary with `…:00Z` and `…:00.5Z` on either side returns every row once | Goldens regenerated with `go test ./internal/content/adapters/outbound -update` and reviewed; `make verify` |
| DKP-03 | DKB-04 | Newsletter | Versions become child items `SK=VER#<020d>` under the document's aggregate partition, and listing becomes a named tenant-leading index (`TENANT#<t>#LIST#NEWSLETTER`). Bodies leave the table: `MaxBodyBytes` is 256 KiB, the whole item budget before any key, so they are content-addressed objects keyed by scope and hash, the S3-shaped store ADR-0005 governs. Draft, stacked on #43 and #44: [COPUR/daily-ev-news-serverless-go#56](https://github.com/COPUR/daily-ev-news-serverless-go/pull/56) | Tenant A document at 200 versions × 50 items: each item under 256 KiB; Tenant B and platform-scope negatives | New goldens; `make verify` |
| DKP-04 | DKB-05 | Tenant Management | Every current-authority record (account, membership, placement, entitlements, context authority binding, allowlist entry) files under `TENANT#<t>#AUTH#<TYPE>#<id>`, one typed builder per record; free-text subjects and allowlist values are carried as SHA-256 digests so no value can spell a namespace segment. Account `List` reads a platform registry under `PLATFORM#ORCH#TENANTS#<fixedBucket>` and loads each account by exact key; memberships list from `TENANT#<t>#LIST#MEMBERSHIP`. `TenantPartitionKey` removed; Tenant Management leaves `keyGrammar.pendingContexts`. Split on 2026-09-25: the move onto `memtable` needs Rehydrate constructors for five authority aggregates that carry fencing epochs, so it is DKP-20. Draft, stacked on #43: [COPUR/daily-ev-news-serverless-go#59](https://github.com/COPUR/daily-ev-news-serverless-go/pull/59) | An ORCH-namespace writer cannot address any AUTH key, for Tenant A or B: no AUTH key matches `TENANT#*#ORCH#*` or `PLATFORM#ORCH#*` under IAM `StringLike`, adversarial subjects included, plus a fuzz target; account listing returns Tenant A and B through the registry without walking tenants; a platform-scope registry read refuses a tenant scope | `make verify`; the key prefixes a future `LeadingKeys` policy will match are pinned in a golden |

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
| DKP-16 | DKB-09 | Content | Before recreating an article from a raw item, consult the erasure ledger port (DATA-16) and refuse an erased identifier | Tenant A: erase, then replay the same raw item, is refused; Tenant B's identical raw item id is unaffected |
| DKP-17 | DKB-12 | Content, then Workflow Operations (one slice each) | Cursors are signed and encoded at the inbound adapter; the outbound adapter never returns a raw key | Forged cursor refused; Tenant A's cursor presented under Tenant B's scope refused |
| DKP-19 | Day-bucket half of DKB-06 | Content | The state index partition gains Pool section 6's `#<day>#<bucket>` (`FixedBucket` at one). That turns "list a state" into a time-windowed query, so `ListByState` gains a named window (for example, the most recent N days walked newest first) and the `/v1` listing contract says so. The window's default and maximum are recorded before the listing fixture that uses them (P-04). Split out of DKP-02 on 2026-09-24 because it changes a port and an API, not only a key | A listing spanning a day boundary returns every row once, in time order; a window beyond the maximum is refused; Tenant A's window never reads Tenant B's day partitions |
| DKP-20 | DKB-04 enforcement for DATA-11 (SR-1) | Tenant Management | Move the in-memory store onto `memtable`. The domain gains Rehydrate constructors for `TenantAccount`, `TenantMembership`, `TenantPlacement`, `EntitlementProfile` and `TenantAuthorityBinding` that re-check every invariant the transitions keep (state, epochs, receipt sequence, residency, transfer phase), and the adapter gains records, mappers and goldens. The registry entry and the account stay separate single-scope transactions (clause 7). Split out of DKP-04 on 2026-09-25 so the authority-domain change is reviewed on its own | Every record at its maximum size stays under 256 KiB; corrupt storage (foreign scope, epoch below the receipt sequence, unknown state, a transfer phase without a successor) is refused on read; Tenant A / Tenant B / Platform fixtures from DKP-04 pass unchanged |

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
  DKP01 --> READY{both merged}
  DKP18[DKP-18 memtable] --> READY
  READY --> DKP02[DKP-02 Content]
  READY --> DKP03[DKP-03 Newsletter]
  READY --> DKP04[DKP-04 Tenant Management]
  READY --> P3[DKP-05..08 re-key]
  DKP02 --> DKP09[DKP-09 inventory]
  DKP03 --> DKP09
  DKP04 --> DKP09
  DKP02 --> DKP10[DKP-10 Content outbox/inbox]
  P3 --> P4[DKP-11..15 outboxes]
  DKP10 --> P4
  DKP02 --> DKP16[DKP-16 erasure replay]
  DKP02 --> DKP17[DKP-17 cursors]
  DKP02 --> DKP19[DKP-19 state list by day]
  DKP04 --> DKP20[DKP-20 Tenant Management onto memtable]
```

- **Serialization points:** DKP-00, DKP-01 and DKP-18, then the manifest in
  every slice. Nothing else is shared. DKP-01 and DKP-18 touch different
  packages and can be built in parallel, but a context slice starts only when
  both have merged.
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
