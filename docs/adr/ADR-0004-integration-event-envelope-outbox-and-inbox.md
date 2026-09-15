# ADR-0004: Integration event envelope, outbox, inbox, ordering and replay

Status: Proposed

Date: 2026-09-11

## Context

Row 4 of the decision register in `docs/aws-serverless/IMPLEMENTATION_ROADMAP.md`
section 6 is the asynchronous integration decision, needed by WP-2.2 (context
semantic outbox and inbox, DATA-21 safety lanes, physical DATA-22 command and
DATA-23 fact lanes, scoped envelopes, exact bus and queue binding). Its note adds
that Media events carry tenant ID, asset ID, version, hash, MIME class, size and
state and never storage keys, ETags or endpoints. Without this record WP-2.2 has
no binding envelope to generate `ART-02`/`ART-03` schemas from, WP-2.3 has no
ordering or replay rule to route against, and evidence row 6 in `docs/gates/G0.md`
stays `Accepted: No`.

The substance is settled and scattered across
`docs/aws-serverless/DOMAIN_AND_INTEGRATION_ARCHITECTURE.md` sections 7, 8 and 14,
`docs/aws-serverless/POOL_MULTI_TENANT_ARCHITECTURE.md` section 6,
`docs/aws-serverless/BILL_OF_MATERIALS.md`, NFR-DAT-002/003 and P-14/P-15. Missing
is one record that makes the envelope binding for every context, states the
durability trade plainly, fixes the ordering default, and turns replay and schema
evolution into reviewable rules. It re-decides nothing already settled — the
transaction boundary and key grammar stay owned by ADR-0003, restated here only
where the envelope depends on them — and names its residue.

## Decision

1. **One canonical envelope, three message kinds.** Facts, commands and
   operational results share the base envelope in the domain document section 8,
   distinguished by mutually exclusive identity (`eventId`, `commandId`,
   `resultId`). Required everywhere: identity; `eventType`/`commandType` carrying
   the contract major version; `schemaVersion`; the `scope` union; `authority`
   (context plus epoch); `routing`; `occurredAt`; `correlationId`; typed
   `causation` (`{kind: fact|command|result, id}`); `idempotencyKey`;
   `dataClassification`. Facts add `producer`, `aggregateType`, `aggregateId` and
   `aggregateVersion`; commands add a discriminated `principal`. The Node
   envelope's ambiguous `version` field is not carried forward; a temporary,
   observable translator interprets legacy producers (EVT-003, P-14).
2. **Scope is a type on the envelope, never a string.** `scope` is a discriminated
   union of tenant scope (`tenantId` plus `tenantEpoch`) and `PlatformScope`;
   platform scope forbids tenant lifecycle and placement fields, and `global`,
   `public`, `platform` or empty is a forbidden sentinel (REC-02, P-06). One
   envelope never mixes scopes; one SQS delivery may carry records from several
   tenant fair-queue groups, and the adapter processes each independently, sharing
   no mutable request state and never combining scopes in one transaction.
   `producerCellId`, `targetCellId` and any transport-only `deliveryCellId` are
   platform-generated routing metadata and grant no access.
3. **Identity and idempotency key.** The normalized identity is
   `(kind, eventId|commandId|resultId)`; it and `idempotencyKey` are unique within
   scope. The idempotency key is a stable semantic key derived from persisted
   state, never a broker message ID, receipt handle or delivery sequence, so a
   redelivery and a deterministic reconstruction produce the same key (P-15).
4. **The semantic outbox commits in the aggregate's transaction.** One
   `TransactWriteItems` holds the aggregate transition, its scoped idempotency or
   inbox claim, a context-local usage claim where that is the same invariant, and
   its scoped outbox records — nothing belonging to another tenant, context or
   platform fact. The single recorded exception is Tenant Management's closed
   `TENANT_BOOTSTRAP_TRANSITION`, unavailable to this generic path and owned by
   ADR-0003 clause 7, where the boundary itself is recorded; it is restated here
   only because the outbox commit depends on it (Pool section 6; domain
   section 8; DATA-001, NFR-DAT-002). Stated plainly: putting the outbox item
   inside the transaction converts "possibly lost" into "possibly twice". No
   queue message is ever the sole record of accepted work, and no
   external effect or cross-context call shares a database transaction (P-15).
5. **Four outbox families, one dispatch rule.** The context semantic outbox is
   co-located with its aggregate; DATA-21 carries metadata-only HTTP-origin safety
   intents, DATA-22 physical tenant command lanes, DATA-23 Tenant Management
   control facts from protected state. Each is dispatched only by its named
   deployment: the context semantic outbox by `FN-EVT-01`/`FN-EVT-02`, DATA-21 by
   `FN-EVT-10`/`FN-EVT-11`, DATA-22 by `FN-EVT-13`/`FN-EVT-14`, DATA-23 by
   `FN-EVT-15`/`FN-EVT-16`. A bus-publishing dispatcher (`FN-EVT-01`/`FN-EVT-02`,
   `FN-EVT-15`/`FN-EVT-16`) names the exact custom bus with an explicit
   `EventBusName` and set-safe `ForAllValues:StringEquals` over its fixed source
   and detail-type sets, and is denied the default bus (SEC-EVT-001, SEC-31,
   EVT-01, EVT-02). A queue-target dispatcher (`FN-EVT-10`/`FN-EVT-11` to one
   fixed Q-30 ARN, `FN-EVT-13`/`FN-EVT-14` to one fixed command queue) holds no
   EventBridge permission at all. Streams wake the dispatcher; a scheduled
   reconciler over that family's worker-only pending index —
   `CELL#cell#OUTBOX#timeBucket#fixedShard` for the context semantic outbox, the
   bounded overdue GSI for DATA-21,
   `LANE#<action>#<target>#PENDING#<timeBucket>#<fixedShard>` for DATA-22 and
   `FACT#<fact>#PENDING#<timeBucket>#<fixedShard>` for DATA-23 — with a bounded
   page and a fair conditional lease, recovers beyond stream retention with no
   `Scan` (EVT-004, P-16). Source state missing its outbox item is reconstructed
   only from the persisted stable ID, hash and lane version; an outbox item with
   no source is quarantined. The reconciler must prove recovery of a wake lost
   for longer than the 24-hour DATA-22 horizon in BOM section 4.1; that horizon
   is Proposed and is fixed before the fixture that measures it (P-04).
6. **Every mutating consumer commits a durable inbox claim with its effect.** A
   conditional put at `PK=TENANT#<tenantId>#INBOX#<consumer>#<kind>#<messageId>`
   (key grammar per ADR-0003 clause 2), with a distinct platform equivalent, in
   the same transaction as the business effect (DATA-002, NFR-DAT-002). A broker
   acknowledgement, consumer offset or queue deduplication interval is not
   idempotency authority. The claim is what makes the duplicate produced by
   clause 4 harmless: the second delivery loses the conditional write and
   performs no second effect.
7. **Delivery is at least once with idempotent effects.** Consumers tolerate
   duplicate, delayed, reordered, misrouted and replayed messages and yield one
   authoritative effect (EVT-001, NFR-DAT-003). Stale effects are fenced by
   `aggregateVersion` or an equivalent expected-version condition, and a command
   handler strongly reloads its aggregate before deciding. No requirement or NFR
   row states this optimistic-concurrency rule; section 16 of
   `docs/aws-serverless/NON_FUNCTIONAL_REQUIREMENTS.md` records that citing
   NFR-DAT-001 for it is a defect, so the rule is stated here in prose and cited
   to no ID (ADR-0003 clause 6). WP-0.3 either raises a row for it or repoints
   the citation.
8. **Ordering is unordered by default, FIFO only where an invariant demands it.**
   No tenant holds a global ordering lock. Where SQS fair queues are supported
   and validated for the selected queue, standard queues use the 30-character
   canonical `TenantId` as fair-queue group — fairness, not a quota and not
   order (Pool section 8). Ordering keys are evaluated within scope; a tenant
   FIFO group is `tenantId#<ordering-key>`. The recorded per-connection instance
   is `pub_` plus uppercase Base32 SHA-256 over the canonical length-prefixed
   `(TenantId, channel, publisherConnectionId)` tuple, bounded at 56 characters,
   deterministic and collision-tested, never raw concatenation. Separate FIFO
   lanes do not order one another, so each continuation condition-claims the exact
   next source-monotonic sequence before taking an effect lease, writing a
   checkpoint or calling a provider. A FIFO handler stops at the first failed
   record in a group and returns it plus every later unprocessed record.
9. **Replay is an audited command over unchanged bytes.** Replay enters only
   through CMD-EVT-001 `event.replay.requested.v1` on the `events.replay`
   operation (`POST /v1/event-replays`, scope `events:replay`) with the original
   message reference, reason, target and a unique replay ID, on the separate
   replay work-class queue. It re-delivers the identical persisted envelope —
   payload and identity fields are never edited — so the clause 6 claim suppresses
   the repeated effect. A replay authorized for one tenant can never target
   another. Historical inbox and outbox state is evidence, never replayable target
   intent, and a receipt-bound negative result never authorizes a create replay.
10. **Schema compatibility policy.** The contract major version lives in
    `eventType`/`commandType`; `schemaVersion` serves validation and migration
    tooling and never means aggregate version (EVT-003, P-14). Additive changes
    keep the major; breaking semantics require a new contract and a recorded
    overlap window under expand → migrate → contract (NFR-DEP-008). A producer
    deploys before its consumers only where the old consumer tolerates the
    additive schema, and a binary rollback is permitted only while the older
    binary reads every active item and event version (NFR-DAT-005). Unknown
    fields follow the contract's declared policy; an invalid envelope is
    quarantined before business code runs. Every contract is registered as
    `ART-02` or `ART-03` with examples.
11. **Payload content is bounded and reference-based.** No secret, access token,
    cookie, raw prompt or unrestricted article body appears in any message. Large
    or immutable bodies are an immutable S3 reference with exact version, content
    hash, media type, size and data class (DATA-003, NFR-DAT-004). Media events
    EVT-MED-001..EVT-MED-008 carry tenant ID, asset ID, version, content hash,
    MIME class, size and state, never storage keys, ETags, provider IDs or
    endpoints.
12. **Left open, and who closes it.** The maximum envelope byte ceiling is
    already recorded: NFR-CAP-001 and security section 15 bind SQS and event
    contracts to ≤64 KiB or an S3 reference, below the AWS maxima. WP-2.2
    measures against that recorded number and does not choose a new one (P-04);
    the loose prose in domain section 8 is repointed to NFR-CAP-001 by the same
    work package. The DATA-23 bootstrap-lane question in `docs/gates/G0.md`
    evidence row 6 is not decided here. The removal window for the legacy Node
    translator depends on the current platform's open `PLAT-011` item (risk
    R-26) and is set in WP-1.3 with WP-4.4.

## Consequences

### Positive

- One envelope, one identity rule and one claim rule for every context: no
  per-context variant to learn, one shape for the analyzer to check.
- The durability trade is explicit. The transaction removes the lost-message
  class, the inbox claim removes the duplicate-effect class, and neither depends
  on a broker feature.
- Replay needs no special consumer code, being byte-identical to the original
  delivery and meeting the same claim.

### Negative and accepted risks

- Two writes per effect (state plus outbox, effect plus claim) raise item count,
  transaction size and cost against the internal budgets in NFR-CAP-001 (item
  ≤256 KiB, generic transaction ≤50 actions / 2 MiB), recorded in ADR-0003
  clause 7; WP-0.2 sizes it before G0.
- Inbox claims accumulate as tenant-owned data that export, legal hold, restore
  and offboarding must enumerate; retention travels with the table row in
  ADR-0003, not independently here.
- A FIFO lane that stops at a failed record trades throughput for order and can
  stall one group; alarm and redrive are WP-2.3 work.
- The legacy translator keeps a second interpretation of the same facts alive
  until every replay window expires (risk R-26).

### Alternatives considered

| Alternative | Why rejected or deferred |
| --- | --- |
| Publish to the bus directly from the command handler, no outbox | Reintroduces the lost-message class on a crash between commit and publish; violates P-15 and DATA-001 |
| Rely on broker deduplication or a consumer offset for idempotency | Both are transport facts with no transactional relation to the effect; NFR-DAT-002 requires the claim to commit with the effect |
| Change data capture from the DynamoDB stream as the integration contract | Leaks persistence shape as a public contract, cannot express a semantic fact, and would expose the protected images the DATA-23 lane exists to keep out |
| Global per-tenant ordering (one FIFO group per tenant) | Serializes a tenant behind its slowest message and hands it a global lock; Pool section 8 refuses it |
| A central schema registry as runtime authority | Adds a runtime dependency on the publish path; the owning context plus `ART-02`/`ART-03` fixtures and the contract-compatibility gate, once WP-1.3 builds them, give the same guarantee at build time |
| Reshaping a payload during replay to correct a bad event | Breaks message identity, defeats the inbox claim and makes the audit trail unreliable; a correction is a new fact with its own identity |

### Affected requirement, NFR and principle IDs

DATA-001, DATA-002, DATA-003, DATA-004, EVT-001, EVT-002, EVT-003, EVT-004,
DDD-002, SEC-EVT-001, NFR-CAP-001, NFR-DAT-002..005, NFR-DEP-008, NFR-SEC-004,
NFR-TEN-003, P-04, P-06, P-11, P-12, P-13, P-14, P-15, P-16, P-32; REC-02,
REC-18; BOM `EVT-01`, `EVT-02`, `EVT-03`, `FN-EVT-01`, `FN-EVT-02`,
`FN-EVT-10`..`FN-EVT-16`, `DATA-21`, `DATA-22`, `DATA-23`, `Q-10`, `Q-13`,
`Q-30`, `Q-31`, `Q-32`, `SEC-31`, `ART-02`, `ART-03`.

### Enforcement

- A contract-compatibility job over the `ART-02` command and `ART-03` event
  schemas, their examples and golden serializers, so that a missing required
  envelope field, a breaking change reusing a major version, or `schemaVersion`
  conflated with `aggregateVersion` fails the build (NFR-DEP-008). **Neither the
  job nor the schemas exist yet**: `pr-verify` runs one job today, `go-quality`,
  which runs `make verify`, and there is no `contracts/` tree. Both are WP-1.3
  (contract toolchain) deliverables and G1 evidence, and belong in the definition
  of done of the package that first publishes an envelope; this record states the
  rule the job must enforce, not a check that already runs.
- **Exists today.** `tools/archcheck` fails a build on a forbidden tenant
  sentinel literal — its `sentinel-tenant` rule matches `global`, `public`,
  `TENANT#global|public|platform`-shaped and `tnt_`-shaped string literals — and
  on its `layer`, `transport-in-core` and configured `boundary` rules, each with
  a repository self-test; `make verify-fast` and `make verify` run it.
- **To be added by the package that introduces the pattern.** The rule that makes
  an envelope or command type constructed without a `DataScope` value a violation
  **does not exist yet**: `sentinel-tenant` reads string literals only, and no
  rule inspects a constructor's parameters. It extends the WP-1.2 analyzer, is a
  WP-2.2 deliverable and G2 evidence, and ships with a repository self-test as
  the existing rules do.
- **To be added.** A fault fixture family per consumer: duplicate delivery,
  out-of-order delivery, stale `aggregateVersion`, crash before acknowledgement,
  crash after effect, replay of an already-claimed message, and a lost stream
  wake recovered by the reconciler — each proving one authoritative effect. The
  `test/fault` tree named in `docs/aws-serverless/DEVELOPMENT_PLAN.md` section 5
  does not exist yet; the family is WP-2.2 and WP-2.3 acceptance evidence at G2.
- **Exists today, in part.** `internal/sharedkernel/tenanttest` supplies the
  paired Tenant A / Tenant B / `PlatformScope` triple and `test/tenantisolation`
  runs it under `make test-tenant-isolation` and `make verify` with no cloud
  credential; today it proves that the paired scopes stay distinct and that a
  cross-tenant admission decision cannot build a `TenantContext`. The envelope
  cases — no cross-scope inbox claim, outbox read, fan-out command or replay, and
  rejection of a mixed-scope envelope or batch — **do not exist yet**, there
  being no envelope type in the repository; they are WP-2.2 deliverables and G2
  evidence.
- **To be added.** Transport tests proving each dispatcher names the exact custom
  bus with `ForAllValues:StringEquals` over its source and detail-type sets, that
  a mixed allowed/foreign `PutEvents` batch fails, that the default bus is
  denied, and that no EVT-MED field can hold a storage key, ETag, provider ID or
  endpoint. **None exist yet**: the repository has no `cmd/` deployable, no bus
  and no infrastructure template. They are WP-2.2 (bus and queue binding) and
  WP-2.3 (rules, targets and keys) acceptance evidence at G2.
- **Exists today, but proves nothing about this decision.** `pr-verify`'s single
  `go-quality` job runs `make verify` and its `docs-verify` target runs
  `python3 scripts/verify_artifacts.py` without cloud credentials (P-32); that is
  the documentation gate, not an envelope check. Of the rules that exist today,
  only `archcheck`'s `sentinel-tenant` bites on a clause of this record
  (clause 2). Every other clause is enforced by the WP-1.3, WP-2.2 and WP-2.3
  deliverables above, at G1 and G2.

### Ratified at

G0 ratifies this record as part of evidence row 6 in `docs/gates/G0.md`; it is
reviewed again at G1 for contract fitness and at G2 for the reliability
substrate, where the fixtures above are the acceptance evidence. Reviewers per
`docs/aws-serverless/DEVELOPMENT_PLAN.md` section 3.3: the architecture owner for
the record; the domain architecture owner and every consuming context owner for
the contract change, with a compatibility report and migrator fixtures; the
tenant platform owner and security owner for the scope, key and claim rules, with
Tenant A/B/Platform fixtures and a clean analyzer; the event platform owner as
named owner of NFR-DAT-003, the platform owner for the NFR-CAP-001 byte ceiling
and the data owner for NFR-DAT-005. Authoring is not acceptance.

## Related backlog items

WP-2.2 (primary), WP-2.1 (key grammar, recorded in ADR-0003), WP-2.3
(EventBridge, SQS, DLQ, fan-out planners), WP-2.7 (recovery and reconciliation),
WP-1.3 and WP-4.4 (legacy envelope translator), WP-0.2 (envelope and item size
fixtures); G0 evidence row 6; roadmap section 6 register row 4; roadmap risks
R-20 and R-26. Current-platform readiness items `PLAT-002`, `PLAT-011` and
`DDD-EDA-025`/`DDD-EDA-029` in `COPUR/daily-ev-news-agent` are program
dependencies for any cohort cutover relying on this envelope.
