// Package keygrammar renders every DynamoDB key form that ADR-0003 clauses 2
// and 11 name, from a sharedkernel.DataScope and typed segments, and nothing
// else.
//
// Status: Proposed. It is written under the owner's implementation exception
// (ADR-0021, docs/gates/G0.md) and has authority over nothing. No table exists;
// the in-memory adapters that will call it model DynamoDB's key semantics
// offline. It is the data key design plan's slice DKP-01 (backlog DKB-02 and
// the format half of DKB-06).
//
// # Why one package renders every key
//
// Six contexts each wrote their own key builder, and each drifted from
// ADR-0003 clause 2 in the same way without anything failing. This package is
// the guardrail the repeated-failure rule asks for: the forms are written once,
// and tools/archcheck's key-literal rule refuses a hand-built key anywhere
// else. It lives under internal/platform, not the shared kernel, because the
// domain imports the kernel and must not know a key; outbound adapters may
// import internal/platform (tools/config/architecture-boundaries.json).
//
// # The forms
//
//	aggregate      TENANT#<tenantId>#<TYPE>#<aggregateId>              TenantPartition
//	platform fact  PLATFORM#<TYPE>#<aggregateId>                       PlatformPartition
//	DATA-11 ORCH   TENANT#<tenantId>#ORCH#<TYPE>#<aggregateId>         TenantOrchPartition
//	DATA-11 AUTH   TENANT#<tenantId>#AUTH#<TYPE>#<aggregateId>         TenantAuthPartition
//	DATA-16 ledger TENANT#<tenantId>#ERASURE#<TYPE>#<id>               TenantErasurePartition
//	platform ORCH  PLATFORM#ORCH#<TYPE>#<aggregateId>                  PlatformOrchPartition
//	inbox          TENANT#<tenantId>#INBOX#<CONSUMER>#<KIND>#<msgId>   TenantInboxPartition
//	               PLATFORM#INBOX#<CONSUMER>#<KIND>#<msgId>            PlatformInboxPartition
//	idempotency    TENANT#<tenantId>#IDEMPOTENCY#<OPERATION>#<key>     TenantIdempotencyPartition
//	meta           META                                                Meta
//	child          <LABEL>#<020d ordinal>                              ChildSortKey
//	composite      <LABEL>#<value>[#<LABEL>#<value>...]                SortKeyOf
//	outbox         OUTBOX#V#<020d aggregateVersion>#<03d ordinal>      OutboxSortKey
//	tenant GSI     TENANT#<tenantId>#<QUERY>[#<qualifier>...]#<bucket> TenantIndexPartition
//	platform GSI   PLATFORM#<QUERY>[#<qualifier>...]#<bucket>          PlatformIndexPartition
//	inventory      TENANT#<tenantId>#INVENTORY#<fixedBucket>           InventoryPartition
//	               <TYPE>#<aggregateId>#<basePK>#<baseSK>              InventoryEntry
//	key time       2006-01-02T15:04:05.000000000Z (30 bytes, UTC)      KeyTime
//	day bucket     YYYY-MM-DD (UTC)                                    DayBucket
//	pending outbox CELL#<cellId>#OUTBOX#<timeBucket>#<fixedShard>      CellOutboxPartition
//	  (worker-only) <key time>#TENANT#<tenantId>#<eventId>             CellOutboxSortKey
//	platform       PLATFORM#OUTBOX#<timeBucket>#<fixedShard>           PlatformOutboxPartition
//	  pending outbox <key time>#<eventId>                              PlatformOutboxSortKey
//	time bucket    YYYY-MM-DD under TimeBucketSchemeV1 (one UTC day)   TimeBucketScheme.BucketOf
//
// # What makes a rendering injective
//
// Every segment is either the scope prefix, a token of upper-case A-Z, 0-9 and
// underscore, a fixed-width number, a fixed-width time, or an identifier that
// is non-empty, bounded, valid UTF-8 and free of '#', control characters and
// white space. No input can therefore contribute a separator, and each form has
// a fixed number of segments. The tokens that open a structural form (ORCH,
// AUTH, ERASURE, INBOX, IDEMPOTENCY, INVENTORY; OUTBOX for listings; META and
// OUTBOX for sort keys) are reserved, so the generic builders cannot render a
// prefix of a structural form either. That is what lets a future dynamodb:LeadingKeys condition on
// TENANT#<t>#AUTH# match the protected namespace and nothing else.
//
// Each namespace has its own function and its own key type, because clause 2
// says a builder that renders both ORCH and AUTH from one function does not
// conform: a writer typed on OrchPartitionKey cannot be handed an AUTH key.
// The DATA-16 erasure ledger follows the same rule with a third type,
// ErasurePartitionKey, which is also not a BaseKey, so no inventory entry can
// name a ledger item (ADR-0013 clause 8: the ledger is excluded from every
// tenant deletion role and outlives the tenant's data).
//
// The tenant prefix is rendered from the scope's TenantId, never from
// DataScope.String, so the rendering this package pins does not move if the
// kernel's log rendering does.
//
// # Errors
//
// Every builder returns a typed *Error with a stable Code and never panics.
// A detail never repeats the rejected input: an identifier may be a tenant's
// data. An unset scope also matches sharedkernel.ErrScopeMissing through
// errors.Is.
//
// # What this package does not decide
//
// Bucket counts above one (clause 10 and 11.6), GSI projections (clause
// 11.3), attribute names and per-query item-size budgets are left to the
// context slices and WP-2.1 that own them. The time-bucket width of the
// pending outbox index is decided, one UTC day (TimeBucketSchemeV1, ADR-0003
// clause 11.5, data key design slice DKP-10); the width of any other worker
// cell index is decided by the slice that adds it, as a new scheme.
//
// # The cell index is routing, not scope
//
// CellOutboxPartition is the one builder whose partition does not lead with
// a scope. It names a cell, which is platform-generated routing (ADR-0004
// clause 2), and it has its own key type, CellIndexKey, with no Scope method,
// so it cannot stand in for a tenant or platform index key. Every entry's sort
// key carries its tenant, and the worker that reads the index reloads the
// tenant-leading base item under that tenant's scope before any effect
// (ADR-0003 clause 3).
package keygrammar
