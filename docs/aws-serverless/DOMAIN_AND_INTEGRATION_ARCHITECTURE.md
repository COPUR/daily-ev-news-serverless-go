# Domain and Integration Architecture

Status: Proposed DDD baseline for the new Go repository

Last reviewed: 2026-09-19

## 1. Domain design principles

1. A bounded context owns its language, aggregates, invariants, commands,
   persistence records, and published facts.
2. A context changes only its own authority. Cross-context work uses an explicit
   application port, a named command, or a versioned integration event.
3. Platform mechanisms—Lambda, Step Functions, EventBridge, SQS, DynamoDB
   Streams, model providers, projections, logs, and caches—have no business
   authority.
4. Domain types contain no Lambda, HTTP, JSON, DynamoDB, AWS SDK, provider, or
   UI annotations. Domain, persistence, HTTP, event, UI, and provider models are
   distinct mappings.
5. Aggregate state and required outbox facts commit in one context-local
   transaction. Cross-context and external side effects never share a database
   transaction.
6. Delivery is at least once. A mutating consumer commits its durable inbox claim
   with its business effect; a broker acknowledgement or consumer offset is not
   idempotency authority.
7. AI output is an untrusted proposal. It cannot approve, publish, administer,
   deploy, rotate a secret, or migrate data.
8. `DataScope` is a shared-kernel value object with exactly
   `TenantScope(TenantId)` or `PlatformScope`. Missing scope or a magic tenant
   such as `global` is invalid.
9. Every tenant-owned aggregate identity, port, uniqueness rule, command, event,
   idempotency/inbox/outbox claim, object/cache reference and projection is
   tenant-qualified. One transaction never mixes scopes except the single named
   `TENANT_BOOTSTRAP_TRANSITION` defined below; no other command, batch, adapter,
   or effect may use that exception.
10. Authentication creates a subject; Tenant Management binds
    that subject to an active tenant/grant/placement. Business contexts receive
    a verified immutable `TenantContext`, never identity persistence models.

The frozen PlantUML view below predates the pooled-tenancy decision and is
historical context, not evidence for the normative context catalogue or TEN
requirements. The catalogue in this document and the source-only view in the
pool architecture are authoritative until the renderer-container ADR permits a
coordinated PlantUML/SVG update.

![DDD context map](diagrams/rendered/AwsServerlessDomainMap.svg)

## 2. Context map

| Type | Bounded context/capability | Upstream/downstream relationship | Authority |
| --- | --- | --- | --- |
| Core | Acquisition | Conformist only to approved feed/API contracts; ACL for web sources; upstream of Content | Source policy, acquisition run, raw-item receipt |
| Core | Content and editorial | Customer of Acquisition facts; supplier of approved content facts; sole enforcement point of the tenant's editorial remit, applied per item where a raw item becomes a draft | Article, localized variant, editorial state, editorial remit and its platform remit-template catalogue |
| Supporting | Duplicate resolution | Customer of Content command; supplier of cluster decision | Dedup run, cluster, membership |
| Core | Publishing | Customer of approved Content; separate external X ACL | Daily publication, approval, delivery attempt, token connection state |
| Supporting | Newsletter | Customer of approved Content; supplier of newsletter publication facts | Newsletter document and immutable versions |
| Core | CPO intelligence | ACL around EPDK/CPO sources; supplier of price/station facts | Operator, tariff/station snapshot, comparison/review |
| Supporting | Product catalog | ACL around vendor/import contracts; supplier of product projections | Product, import, migration/rollback evidence |
| Generic | Workflow operations | Process manager issuing versioned commands and consuming facts | Pipeline run/process state only |
| Generic capability | Identity and administration | Authentication and platform-operator grant boundary | Identity subject references, platform-operator grants, approved configuration references; not a business bounded context |
| Supporting | Tenant Management | Customer of Identity subject; supplier of access/entitlement/placement decisions | Tenant lifecycle, membership, entitlement profile, cell/silo placement epoch |
| Supporting | Recovery Safety Evidence (`recovery-safety`) | Customer of canonical safety intents from named source contexts; supplier of signed persistence receipts and restore deny/reconcile evidence | Immutable Object-Lock safety intent, monotonic recovery index and receipt only; no source business/security transition or provider authority |
| Generic platform | Event delivery | Transports owner-created facts and commands | Outbox dispatch, DLQ/replay evidence; no business fact ownership |
| Generic platform | Model gateway | Provider ACL and task policy | Invocation policy/evidence; no editorial authority |
| Generic platform | Read model | Consumes facts from all contexts; assembles the `TenantPersona` view per request under the caller's own admitted `TenantContext` | Rebuildable projections only; `TenantPersona` owns no business fact |
| Generic platform | Observability | Receives sanitized signals | Telemetry only |

Acquisition does not own overall pipeline progression. Workflow Operations does
not own articles or source receipts. Content owns editorial variants; Publishing
owns the approval and irreversible delivery ledger. Newsletter owns newsletter
versions but not article truth or X authorization.
Tenant Management cannot mutate any business aggregate. `PlatformScope` facts
remain owned by their business context; it is not a super-domain or tenant.

This platform publishes general-purpose news, and what a newsroom is about is
a tenant-owned editorial standard rather than a platform property; the Go
module path is an opaque identifier and is unchanged (ADR-0021, ADR-0031). The
published name for that standard assembled with the rest of a newsroom's shape
is `TenantPersona`, and it is a read-model projection, not a bounded context:
the decision adds no row to this table. It is assembled per request from the
tenant's `EditorialRemit` (Content), its source inventory as Acquisition's
existing `PolicySummary` projection publishes it, and its entitlement view
(Tenant Management). It has no writer, no authoritative table, no command and
no event of its own, and it derives no fact its owners have not already
published; it is rebuildable and disposable. The one fact it names that had no
owner — what counts as news here — is owned by `EditorialRemit` in Content and
editorial, which is why that row gains the remit and this table gains no
context (ADR-0031).

## 3. Aggregate and invariant catalogue

| Context | Aggregate | Critical invariants | Local transaction contents |
| --- | --- | --- | --- |
| Acquisition | `SourcePolicy` | `TenantScope`; private/subscribed source method/rate/access policy is versioned and approved; a subscription to a `PlatformSourceDefinition` binds an exact reference/version and disabled policy cannot receive fan-out | Tenant policy/version plus its fixed-shard platform-reference subscription-index item and audit/outbox in one transaction; removal disables/removes the index item atomically |
| Acquisition | `PlatformSourceDefinition` | `PlatformScope`; licensed/shared source method/rate/access/provenance is versioned and tenant-immutable | Platform definition/version plus audit/outbox in the reference family |
| Acquisition | `AcquisitionRun` | Immutable `DataScope` inherited from the source; one idempotent run identity; bounded batch; terminal reason explicit | One-scope run transition plus inbox/outbox; receipts are separate aggregate transactions |
| Acquisition | `RawItemReceipt` | Immutable `DataScope` inherited from the run; stable source/content identity and S3 hash provenance | One-scope receipt/reference plus inbox/outbox |
| Content | `Article` | Valid lifecycle transition; source revision and normalized hash preserved; approved state cannot be silently replaced | Article/variant changes plus inbox/outbox |
| Content | `EditorialRemit` | `TenantScope`; identity is the scope itself and a tenant has exactly one. Sole authority for what this newsroom is about: newsroom name, required and excluded subject terms, published locales and `Advisory`/`Enforcing` state. No article enters this tenant's pipeline except under a remit decision recorded against the exact remit version that made it, and a revision never re-decides an article already drafted. Published locales are a subset of Content's supported-locale allowlist and may only narrow it; `RemitVersion` increases only when a clause that can change a verdict changes, never on a rename. It carries no allowance, quota, budget, feature key, source key or settings bag | Remit revision or state transition plus audit/outbox in one transaction; a remit write asks the Tenant Management entitlement gate at the write and stores no answer. The per-item verdict commits on the `Article` it decided; a refusal commits as a bounded evidence record holding raw-item ID, derived article ID, source hash, remit version, clause and decided-at, never headline or body |
| Content | `RemitTemplate` | `PlatformScope`, tenant-immutable, id prefix `rmt_`; a published version is immutable and a change is a new version. A template is a seed and never an authority: it is copied into a remit at creation and never bound, so no template edit reaches a tenant's editorial standard and no re-bind command exists. Its suggested canonical source keys are an onboarding recommendation, discarded at copy time; they can never cause a fetch, enable a policy or fence a run, and no aggregate compares them to a tenant's actual sources | Platform template/version plus audit/outbox in the reference family; a tenant's copy is a separate one-scope `EditorialRemit` transaction that shares no transaction with it |
| Duplicate resolution | `DedupRun` | Input revision set frozen; algorithm/policy version recorded; terminal summary references bounded cluster decisions | Run transition/summary plus inbox/outbox |
| Duplicate resolution | `DedupCluster` | Membership changes are bounded; one primary decision per article revision | One bounded cluster/membership unit plus inbox/outbox |
| Publishing | `DailyPublication` | Draft/approval binds date, locale, content revision and hash; expired approval cannot deliver | Draft/approval plus inbox/outbox |
| Publishing | `PublicationAttempt` | Unique `(tenantId, channel, publisherConnectionId, contentHash, approvalId)`; a source-monotonic `PublisherConnection` safety sequence and canonical `pub_...` group are immutable; `posting` is unreachable until the matching SEC-32 receipt is condition-claimed as the next sequence; no transition out of `posted`; `uncertain` requires reconciliation; a tenant/context fence cannot acknowledge while an effect lease is unresolved | Receipt claim, next-sequence advance, reservation/lease, `posting`, sequence-conditioned DATA-19 checkpoint and audit commit together before one provider call; result settlement appends the next checkpoint. Closing a fence blocks new leases but permits exact existing-lease settlement |
| Publishing | `ExternalEffectRecoveryRecord` | Every accepted, leased, attempted and resolved non-idempotent provider or OAuth exchange/refresh transition has one immutable minimal checkpoint; tenant/connection/intent/safe-request-or-content-hash/state/sequence are complete and no credential/body is stored | The `PublicationAttempt` or `PublisherConnection` transition and sequence-conditioned DATA-19 checkpoint commit in the same Publishing transaction; current state derives from the latest valid sequence |
| Publishing | `PublisherConnection` | OAuth exchange follows `callback_received → safety_dispatch_pending → safety_receipt_pending → exchanging → active\|uncertain\|failed`; refresh follows the same barriers and encrypted token version rotation is monotonic. One canonical `pub_...` group and source-monotonic safety sequence span publication effects plus exchange/refresh even when their FIFO lanes differ. The API atomically persists DATA-04 pending plus a stable metadata-only DATA-21 safety-intent outbox/returns `202` and has no Q-30 permission; exact FN-EVT-10/11 deliver/recover Q-30 and FN-WRK-28 alone condition-claims the next Q-31 sequence before provider interaction | Short-lived encrypted code/token envelope metadata, DATA-21 safety-intent metadata, SEC-32 receipt, next-sequence claim, sequence-conditioned DATA-19 checkpoint and audit/outbox; no code/token in DATA-21/Q-30/31/S3-02 |
| Newsletter | `NewsletterDocument` | Versions are immutable; item approval references an exact article revision | New version/approval plus inbox/outbox |
| CPO intelligence | `OperatorProfile` | `PlatformScope`; license/source identity and provenance remain explicit | Platform profile plus outbox |
| CPO intelligence | `StationSnapshot` | `PlatformScope`; station/operator identity, coordinates, socket set, availability, source revision/time/hash and provenance are immutable; a correction creates a new revision | One bounded station revision plus inbox/outbox; sockets are versioned child values, not independently mutable aggregates |
| CPO intelligence | `TariffSnapshot` | `PlatformScope`; money is integer minor/micro units plus currency; source/time/hash immutable | Platform snapshot plus inbox/outbox |
| CPO intelligence | `CpoWatch` | `TenantScope`; one approved operator/station/filter target, freshness policy and notification rule per bounded watch; disabled/deleted watches cannot receive fan-out | Tenant watch plus its fixed-shard platform-reference subscription-index item and outbox in one transaction |
| CPO intelligence | `TariffComparison` | `TenantScope`; exact active `CpoWatch` ID/version/policy and immutable platform snapshot revision are bound | Consumer transaction condition-checks current watch active + exact version while claiming inbox and writing comparison/review/outbox; never shares the platform snapshot transaction |
| Product catalog | `CatalogImport` | Import is idempotent; chunk validation completes before an atomic active-version pointer switch; rollback target remains immutable | Import/chunk status or active-version pointer plus inbox/outbox |
| Product catalog | `CatalogProduct` | Product identity/version/provenance is stable within one import revision | One product revision plus inbox/outbox; never the whole import |
| Workflow operations | `PipelineRun` | Command idempotency; stage transitions monotonic; every run reaches a terminal or review state | Run/command audit plus inbox/outbox |
| Tenant Management | `TenantProvisioningRequest` | PlatformScope request binds closed DATA-11/16/18, approved tenant-control DATA-21 holdings, minimal `tenant.provisioned` DATA-23 lane holding and an immutable required-holding count/hash before receipt; no TenantScope/data exists first | After RES-TEN-002 only FN-WRK-29 bootstrap alias executes. Compiled base/holdings/conditions/audit ≤32 actions/1 MiB; cap passes/+1 fails before intent/ID receipt. Each initial holding-registration alias conditionally advances a versioned coverage checklist; the last registration transaction atomically activates and writes EVT-TEN-011. Later DATA-21/22/23 lanes register individually. No business record, second tenant or fan-out |
| Tenant Management | `TenantAccount` | Opaque immutable ID; lifecycle/fence transitions are monotonic and audited; tombstoned ID cannot reactivate or be reused. Suspension cannot enter `suspending` or issue a context fence until the exact `LIFECYCLE_START_FENCE` receipt is claimed, and cannot become `suspended` until the separate final `SECURITY_NEGATIVE` receipt is claimed | Start-receipt claim plus lifecycle command/outbox; later final-receipt claim plus lifecycle/epoch, DATA-18 and audit/outbox. Reactivation is a separate one-scope increase only after every current fence/readiness condition passes |
| Tenant Management | `TenantMembership` | Subject/tenant/grants/validity bind one membership; change increments membership version. Add/grant is an access increase; revoke or grant reduction cannot publish `changed` before exact receipt | Continuation may invoke only its FN-WRK-29 alias; broker alone commits increase or receipt-conditioned reduction plus DATA-18/audit/outbox |
| Tenant Management | `TenantPlacement` | One active cell/silo and placement epoch; at most one placement accepts commands. Exact start receipt precedes source fences; `activating` remains non-serving until final commit. The compiled final placement/authority cohort must fit ≤32 transaction actions/≤1 MiB; cap passes, +1 blocks activation and requires an ADR/contract redesign, never partial authority | After all target evidence and final negative receipt, FN-WRK-29 placement-final alias alone advances placement, bounded authority bindings, DATA-18, ORCH completion, semantic outbox and at most one DATA-22 control in one transaction |
| Tenant Management | `EntitlementProfile` | Versioned features, quotas and budgets; no implicit unlimited tier. A reduction cannot publish `changed` before exact receipt | Continuation may invoke only its FN-WRK-29 alias; broker alone commits monotonic increase or receipt-conditioned reduction plus DATA-18/audit/outbox |
| Tenant Management | `TenantAuthorityBinding` | Exactly one writer and authority epoch for one tenant/context; placement change cannot create a second writer; a proposed target epoch is not authoritative until the placement activation transaction commits | Binding/fence transition plus audit/outbox; the complete bounded move set advances with `TenantPlacement` in the final DATA-11 transaction |
| Tenant Management | `TenantUsageReservation` | Reserve/settle is idempotent; expiry and reconciliation are explicit; never commercial billing authority | One DATA-12 reservation transition plus inbox and co-located safe EVT-TEN-007 outbox in the same transaction; its scoped FN-EVT-01/02 deployment cannot access DATA-11/16/18 |
| Tenant Management | `TenantDataHolding` | Every authority/copy and tenant-scoped DATA-21 safety, DATA-22 command or DATA-23 semantic-fact lane is registered before first write. Initial control DATA-21 + minimal provisioned-fact DATA-23 are bootstrap-bound; later lanes require `HOLDING_REGISTRATION`. No registration after offboarding freeze | DATA-21/22/23 pending/delivered/claimed/terminal/retained inventory is explicit; current safety/command/fact evidence cannot erase itself; independent absence/retention closes holding |
| Tenant Management | `TenantSecurityRecoveryRecord` | Immutable sequenced recovery entry captures every account lifecycle, membership/grant, entitlement, placement/authority, recovery-auth epoch and holding registration/closure transition; no payload/business data and no sequence gap | The DATA-11 security/holding transition and one DATA-18 append/sequence condition commit in the same Tenant Management transaction |
| Tenant Management | `TenantOffboardingRun` | Versioned required set is frozen; export precedes staged erase/cleanup/absence; legal hold blocks erase; receipts gate destructive/terminal progress. N-target commands use one fan-out control plus paged DATA-22 leaves; final commit references one immutable complete manifest rather than updating N holdings | Holdings close individually before terminal. FN-WRK-29 terminal alias commits a fixed cohort ≤16 actions/≤512 KiB (run summary, DATA-16 tombstone, DATA-18, ORCH, audit/outbox); cap/+1 rejects before terminal intent, never partial completion |
| Tenant Management | `TenantExportRun` | One immutable export-only run freezes the registered holding/participant/runtime set; every ack uses a unique idempotent conditional claim before completion; it can never enter erasure/cleanup/tombstone/offboarding terminal | DATA-11 ORCH run/ack set and immutable export manifest; CMD-TEN-008 enters export-start and EVT-TEN-008 emits through DATA-23 |
| Tenant Management | `TenantErasureRecord` | After the PlatformScope provisioning request receives its tenant-ID RES-TEN-002, the immutable ID reservation is conditionally created with `TenantAccount`; legal-hold/retention/deletion decisions are append-only sequenced entries, terminal tombstone is unique, and the ID is never reused | The exact receipt is condition-checked in the reservation/account/DATA-18 transaction; an orphan receipt still denies reuse during recovery and no local reservation can precede it. FN-WRK-18A may invoke only named nonterminal broker aliases; FN-WRK-18B may invoke only its receipt-gated start/terminal alias. FN-WRK-29 alone appends protected DATA-16/18 state and the terminal tombstone. Current state derives from the highest valid sequence |
| Recovery Safety Evidence | `SafetyRecoveryIntent` | Identity is scope-discriminated: TenantScope uses authoritative TenantId plus tenant/lifecycle and source-authority epochs; the sole PlatformScope `TENANT_BOOTSTRAP` variant uses prospectiveTenantId, provisioning-request version/hash and source-control-plane authority epoch and never coerces the prospective ID into TenantScope. Both variants bind the canonical SafetyLaneId and its immutable `(intentClass, sourceContext, sourceAction, laneVersion)` tuple, sequence-or-effect ID and intent hash; an exact retry returns the same evidence, cross-action/version substitution conflicts, stage/sequence is monotonic, retention cannot decrease and receipt cannot precede S3-02 Object Lock plus DATA-20 | Exact FN-WRK-26 lane role persists the immutable S3 object, conditionally advances DATA-20 and signs RES-TEN-002 over the full lane tuple/ID; there is no transaction or permission on source DATA-11/16/18/19, business aggregates or providers |
| Platform-owning context | `PlatformAuthorityBinding` | Exactly one writer and authority epoch for that context's `PlatformScope` cohort | Context-local binding/fence plus audit/outbox |

`TENANT_BOOTSTRAP_TRANSITION` is the only mixed-scope transaction shape. The
FN-WRK-27 adapter supplies one immutable PlatformScope provisioning-request key,
version and hash, one matching SEC-32 receipt and its server-generated
prospective ID, then invokes only FN-WRK-29's bootstrap alias. That alias alone
may condition-complete the request while creating one TenantScope cohort containing only
the closed DATA-16 reservation, DATA-11 account/membership/entitlement, first
DATA-18 entry, manifest-bound tenant-control DATA-21 holdings and the minimal
`tenant.provisioned` DATA-23 **holding registration only**, audit and pending
outbox records. Every item must bind the same prospective ID/request/receipt;
there is no business data, derived copy, second tenant/request, provider effect,
cross-context write or event fan-out. Static analyzers and transaction builders
reject every other PlatformScope/TenantScope mix.

Tenant Management separates orchestration writes from protected authority at
the DynamoDB partition-key boundary, never only by sort key or state attribute.
API and pre-receipt A roles may write only `PLATFORM#ORCH#...` or
`TENANT#<tenantId>#ORCH#...` partitions under `dynamodb:LeadingKeys`; they have
no raw write on `TENANT#<tenantId>#AUTH#...`, `...#ERASURE#...` or
`...#SECJOURNAL#...`. Q-31 continuations also have no raw protected write.
The sole protected writer is FN-WRK-29 `tenant-control-mutation-broker`, exposed
only through immutable action-specific Lambda aliases. The invoked alias ARN
selects one typed transition before payload parsing; each API/B role may invoke
only its named alias, while unqualified/version/other-alias invocation is denied.
The broker strongly reloads orchestration/current state, classifies increases
versus reductions, verifies SafetyLaneId/SEC-32 where required, and conditionally
writes protected DATA-11/16/18 plus orchestration completion, zero or one alias-
defined metadata-only DATA-23 semantic-fact item and at most one single-target or frozen-
manifest fan-out-control DATA-22 item in one transaction. It cannot create/send Q-30,
call providers, issue fences or mutate business data. FN-WRK-30 alone pages a
fan-out control into stable target leaves; FN-EVT-13/14 read one physical DATA-22
lane, strongly reload exact ORCH/frozen-manifest metadata, reconstruct a closed command and deliver
only the fixed queue. They never read the DATA-11 stream/protected images or
forward raw stream bytes; the effect-side worker verifies current protected
phase. A/B/broker/planner cannot direct-send command lanes.
Tenant Management facts never use a DATA-11 stream mapping: FN-EVT-15/16 can
read only one physical DATA-23 fact lane and publish one fixed source/detail-
type/custom bus. Thus no event publisher can receive AUTH/ERASURE/SECJOURNAL
stream images or use them as an exfiltration payload.
For provisioning, each exact holding-registration alias conditionally adds one
manifest member and advances a versioned coverage checklist. The transaction
whose post-state matches the frozen count/hash also writes protected `active`
and stable EVT-TEN-011 to the bootstrap-registered DATA-23 lane. A version
conflict is retried after a strong read; Q-31 redelivery after commit is a no-op.
No separate provisioning finalizer identity or lost-wake path exists. The R1
DATA-12 usage family is the explicit safe Tenant Management exception: its
reservation transaction writes a local EVT-TEN-007 outbox atomically and a
DATA-12-scoped FN-EVT-01/02 deployment has no DATA-11/16/18 access.

No aggregate grows without bound. Large memberships and version histories use
bounded child items or S3 evidence, with domain limits and pagination.
Every aggregate has an explicit or immutably inherited `DataScope`; a
tenant-owned identity starts with `TenantId`, while a platform aggregate is held
in its separately permissioned reference family. Shared source and CPO observations are explicit platform aggregates;
tenant subscriptions, filters, comparisons, alerts and editorial decisions are
separate tenant aggregates referencing an immutable platform fact. A private
source remains tenant-scoped.

## 4. State models

### Article

Two different state axes exist and both are real. The first is what the
acquisition and processing pipeline did to the raw item; the second is what an
editor decided about the article. Confusing them is how a "state" becomes
ambiguous, so they are named separately (ADR-0022).

Pipeline progress, carried by `AcquisitionRun` and `RawItemReceipt` in
Acquisition and by the processing steps in Content:

```text
accepted → normalized → enriched → deduped → review_needed → approved
                  ↘ rejected                 ↘ rejected
```

Editorial decision, carried by the `Article` aggregate itself:

```text
DRAFT → UNDER_REVIEW → APPROVED → PUBLISHED → ARCHIVED
   ↖ reject ──┘            ↖ withdraw ─┘
```

`ARCHIVED` is terminal, every self-transition is absent so a repeated command
is refused rather than absorbed, and an approval binds an exact revision and
its content hash: withdrawal and a new revision both discard it. The
transition table is the specification and is tested over all twenty-five
ordered pairs.

Reprocessing creates a new revision or explicit supersession. It does not mutate
already approved evidence invisibly.

### Pipeline run

A `PipelineRun` in Workflow operations carries two things: the state of the run
and the stage it has reached (ADR-0027). The stages are an ordered list, and a
run only moves forward through it:

```text
ACQUIRE → NORMALIZE → DEDUPLICATE → REVIEW → ASSEMBLE
```

The run's state, as every legal transition:

| From | To |
| --- | --- |
| `ACCEPTED` | `RUNNING`, `FAILED`, `ABANDONED` |
| `RUNNING` | `AWAITING_REVIEW`, `STALLED`, `COMPLETED`, `FAILED`, `ABANDONED` |
| `STALLED` | `RUNNING` (retry), `FAILED`, `ABANDONED` |
| `AWAITING_REVIEW` | `RUNNING` (a person resumes), `FAILED`, `ABANDONED` |
| `COMPLETED`, `FAILED`, `ABANDONED` | none |

`COMPLETED`, `FAILED` and `ABANDONED` are terminal, and no state transitions to
itself, so a repeated command is refused rather than absorbed. A run rests in
`AWAITING_REVIEW` because the `REVIEW` stage declares that it needs a person,
not because a caller stopped it. A stage failure moves the run to `STALLED`, so
that a retry is a visible transition; a run whose retry budget is spent is
failed, not left stalled. `ABANDONED` is a person deciding to stop, and is
reported apart from `FAILED`. Retrying a stalled stage, resuming a run awaiting
review and abandoning a run need the `pipeline:recover` grant, and a service
principal can neither resume nor abandon.

The transition table in `internal/workflowops/domain/state.go` is the
specification, and the table above is a copy of it.
`TestEveryRunCanReachATerminalState` checks that every non-terminal state can
reach a terminal one.

### Daily publication approval

```text
drafted → pending_approval → approved
            ├→ rejected
            └→ expired
```

### Publication attempt

```text
requested → safety_receipt_pending → posting → posted
                                            ├→ failed
                                            └→ uncertain → reconciled_posted
                                                         └→ reconciled_not_posted
```

An attempt can be created only from a hash-bound, unexpired approval. Only
`reconciled_not_posted` can produce a separately approved new attempt. The
`safety_receipt_pending → posting` transition condition-claims the matching
SEC-32 receipt, identical canonical publication group and exact next
PublisherConnection safety sequence in the same transaction as the effect lease
and DATA-19 checkpoint; no earlier state may call the provider.

### Tenant account and placement

```text
provisioning request: prospective_id_pending → id_receipt_pending → tenant_committed
tenant account:       provisioning → holding_receipt_pending → active → lifecycle_start_receipt_pending
                                                                        → suspending → final_security_receipt_pending → suspended
                                                  → reactivating → active
                                                  └→ offboarding_requested → fencing
                                                       → start_receipt_pending → export_pending
                                                       → deleting → verifying
                                                       → terminal_receipt_pending → tombstoned

pool(cell, epoch) → promoting(fenced) → pool(new cell, epoch+1)
                                   └→ silo(epoch+1)
                                   └→ rollback(source, epoch+1)
```

Offboarding begins only from the fenced `suspended` state; reactivation and
offboarding are mutually exclusive transitions. Only one placement epoch accepts
commands. Placement does not change domain IDs, contracts, or release artifacts.

## 5. Command catalogue

Commands are imperative, have one target owner, carry a stable command ID and
idempotency key, and are delivered to a named application handler/queue.

| Contract ID | Command | Owner | Produced by | Result/fact |
| --- | --- | --- | --- | --- |
| CMD-ACQ-001 | `source.policy.change.requested.v1` | Acquisition | `source-api` | policy changed/rejected |
| CMD-ACQ-002 | `acquisition.run.requested.v1` | Acquisition | Scheduler/Workflow | run accepted/completed/failed |
| CMD-ACQ-003 | `platform.source.definition.change.requested.v1` | Acquisition | `platform-source-api` | platform definition changed/rejected |
| CMD-CNT-001 | `content.process.requested.v1` | Content | `content-worker` for same-tenant receipt or `platform-fanout-planner-acquisition` for an approved platform receipt subscription | article normalized/rejected |
| CMD-DED-001 | `dedup.run.requested.v1` | Duplicate resolution | Content/Workflow | dedup completed/failed |
| CMD-AI-001 | `model.task.requested.v1` | Model gateway | Content/Newsletter | model task completed/rejected/failed |
| CMD-PUB-001 | `publication.prepare.requested.v1` | Publishing | Workflow/operator | publication prepared/rejected |
| CMD-PUB-002 | `publication.approve.requested.v1` | Publishing | authenticated operator | publication approved/rejected |
| CMD-PUB-003 | `publication.delivery.requested.v1` | Publishing | FN-EVT-12 `publication-command-router` consuming `publication.approved.v1`; consumed by FN-WRK-11A from Q-10 | delivery posted/failed/uncertain only after FN-WRK-11B receipt continuation/provider settlement |
| CMD-NWS-001 | `newsletter.build.requested.v1` | Newsletter | Workflow/operator | version created/failed |
| CMD-CPO-001 | `cpo.sync.requested.v1` | CPO intelligence | `platform-cpo-api`/platform scheduler | snapshot accepted/blocked/failed |
| CMD-CPO-002 | `cpo.comparison.requested.v1` | CPO intelligence | `platform-fanout-planner-cpo` from a tenant watch/subscription; carries watch/subscription ID and version | comparison accepted/reviewed/rejected after current active-watch/version condition check |
| CMD-CPO-003 | `cpo.watch.change.requested.v1` | CPO intelligence | tenant operator through `cpo-api` | watch changed/rejected; subscription index changes atomically |
| CMD-CPO-004 | `cpo.watch.remove.requested.v1` | CPO intelligence | tenant operator through `cpo-api` | watch removed/rejected; subscription index removed atomically |
| CMD-CAT-001 | `catalog.import.requested.v1` | Product catalog | operator | import validated/activated/rejected |
| CMD-WFL-001 | `pipeline.run.requested.v1` | Workflow operations | `operations-api`/Scheduler | run accepted/terminal |
| CMD-WFL-002 | `pipeline.stage.retry.requested.v1` | Workflow operations | authorized operator | retry accepted/rejected |
| CMD-EVT-001 | `event.replay.requested.v1` | Event delivery | authorized operator | replay completed/rejected |
| CMD-TEN-001 | `tenant.membership.change.requested.v1` | Tenant Management | `tenant-api` for the authenticated current-tenant administrator only | Add/grant is a current-lifecycle one-scope increase. Revoke/grant reduction atomically persists the expected-version pending delta plus metadata-only DATA-21 `SECURITY_NEGATIVE`, returns `202`, and becomes changed only when exact FN-WRK-27 claims Q-31; rejection never exposes a partial reduction. No body/query target or platform-operator alias exists on this route |
| CMD-TEN-002 | `tenant.lifecycle.change.requested.v1` | Tenant Management | `tenant-api`/platform operator | Suspension commits ORCH pending + DATA-21 and returns `202`. Exact start B invokes only broker start alias; broker enters `suspending` and atomically creates one DATA-22 start/fan-out control. FN-WRK-30/FN-EVT-13/14 deliver signed-receipt-bound work; each effect boundary re-verifies SEC-32/current phase. After drains, exact final B invokes only broker final alias before protected suspended/epoch state. Reactivation uses monotonic-increase alias |
| CMD-TEN-003 | `tenant.placement.change.requested.v1` | Tenant Management | audited `tenant-api`/platform operator through exact DATA-22/Q-18 control lane; consumed by FN-WRK-15A | API commits ORCH + one control intent and returns `202`; placement changed/rejected after FN-WRK-15A/B, broker aliases and per-context receipt/fence/readiness orchestration |
| CMD-TEN-004 | `tenant.entitlement.change.requested.v1` | Tenant Management | `tenant-api`/platform operator | Feature/quota/budget increase is a current-lifecycle one-scope change. Any reduction atomically persists the expected-policy-version pending delta plus metadata-only DATA-21 `SECURITY_NEGATIVE`, returns `202`, and becomes changed only when exact FN-WRK-27 claims Q-31 |
| CMD-TEN-005 | `tenant.usage.reserve.requested.v1` | Tenant Management | named business context through internal `TenantUsagePort`/`tenant-admission-api` | reservation accepted/rejected |
| CMD-TEN-006 | `tenant.usage.settle.requested.v1` | Tenant Management | named business context through internal `TenantUsagePort` or usage reconciler | reservation settled/expired/rejected |
| CMD-TEN-007 | `tenant.context.fence.requested.v1` | Named mutating business context in its current authority runtime | Receipt-bound lifecycle fan-out leaf through exact FN-EVT-13/14 Q-15 lane; reviewed legacy adapter while Node remains authoritative | Before any fence, target independently verifies full SEC-32 `LIFECYCLE_START_FENCE`, frozen-set membership/context/epochs/wave and current broker-protected `suspending` phase; ORCH assertion alone is insufficient. Then local gate drains/reconciles and commits fence/outbox ack |
| CMD-TEN-008 | `tenant.export.requested.v1` | Tenant Management | `tenant-api`/platform operator commits the producer-bound DATA-22 intent; FN-EVT-13/14 alone deliver the fixed Q-23 export-start lane | Creates one idempotent `TenantExportRun`, freezes the current registered holding/participant/runtime set, and emits only participant export commands. Complete/rejected is explicit; this contract cannot select an erasure/cleanup worker, mutate DATA-16/18 or change lifecycle |
| CMD-TEN-009 | `tenant.context.placement.prepare.requested.v1` | Named target business context/cell | FN-WRK-15A; consumed by `tenant-placement-data-worker-<context>` | target prepared/rejected with exact-tenant snapshot/delta reconciliation evidence |
| CMD-TEN-010 | `tenant.provision.requested.v1` | Tenant Management | `tenant-api`/platform operator | PlatformScope request binds DATA-11/16/18, approved control DATA-21 holdings, minimal provisioned-fact DATA-23 holding and frozen required-holding count/hash. Bootstrap creates only registrations/control records. Every initial holding uses an exact receipt-bound broker alias; the last conditionally successful registration also commits protected `active` + DATA-23 EVT-TEN-011. Conflicts/redelivery retry idempotently; no separate finalizer. Later DATA-21/22/23 lanes require registration; client ID/second scope/premature data/fan-out rejected |
| CMD-TEN-011 | `tenant.data-participant.export.requested.v1` | Registered participant | Export-run DATA-22 fan-out leaf through exact Q-22/FN-EVT-13/14 lane | FN-EVT-06A exports bounded inventory/immutable manifest; actual credential is denied delete/abort/erasure/cleanup and body cannot select another worker |
| CMD-TEN-012 | `tenant.data-participant.erasure.requested.v1` | Registered participant | Broker receipt-gated DATA-22 fan-out leaf through exact Q-22/FN-EVT-13/14 lane | FN-EVT-06B independently verifies full SEC-32 `ERASURE_START_FENCE`, frozen participant/current protected phase and stable ID before staged deletion; residual marker remains for central ack |
| CMD-TEN-013 | `tenant.context.placement.source.fence.requested.v1` | Named source business context/cell | Broker placement-start DATA-22 fan-out leaf through exact placement Q-15 dispatcher | Target independently verifies full SEC-32 `PLACEMENT_START_FENCE`, frozen-set membership/context/epochs/current protected phase before drain/fence; ack binds receipt, continuation manifest and final watermark |
| CMD-TEN-014 | `tenant.context.placement.finalize.requested.v1` | Named target business context/cell | FN-WRK-15A after source-fence acknowledgement | final deltas through source-fence watermark applied and target ready/rejected |
| CMD-TEN-015 | `tenant.data-participant.cleanup.requested.v1` | Registered tenant-data participant | Staged-ack DATA-22 fan-out leaf through exact cleanup Q-22/FN-EVT-13/14 lane | FN-EVT-06C idempotently deletes only enumerated residual lifecycle inbox/outbox/marker identities; no business/object/cache/token/connection delete and no local completion ack |
| CMD-TEN-016 | `tenant.data-participant.absence.verify.requested.v1` | Read-only verifier for one registered participant/holding | FN-WRK-18A after cleanup attempt | deterministic absence verified/not-ready result sent directly to central Q-23 |
| CMD-TEN-017 | `tenant.data-holding.register.requested.v1` | Tenant Management | tenant provisioning/context-feature activation or approved migration/restore/placement workflow before creating a copy | holding registered/conflict/rejected with immutable participant/location/purpose and expected lifecycle/tenant epoch. During initial provisioning only, the conditionally last expected registration completes frozen checklist count/hash and atomically activates + writes EVT-TEN-011 |
| CMD-TEN-018 | `tenant.context.placement.activate.requested.v1` | Named target business context/cell | FN-WRK-15A after all source-fenced/final-ready evidence and central `activating` state; consumed from Q-24 by `tenant-placement-data-worker-<context>` | pending records/indexes activated under the new local placement fence or rejected |
| CMD-TEN-019 | `tenant.recovery.reconcile.requested.v1` | Tenant Management recovery application port | approved restore workflow/SEC-07 operator role while all affected writers remain fenced | sequence/checkpoint-bound DATA-16/18/19 replay, RecoveryAuthEpoch advance, holding/effect reconciliation and recovery reconciled/blocked |
| CMD-TEN-020 | `tenant.erasure.decision.record.requested.v1` | Tenant Management offboarding application port | `tenant-api` commits exact DATA-22/Q-23 decision intent after explicit reason/approval; consumed by FN-WRK-18A | FN-WRK-18A may invoke only the named nonterminal FN-WRK-29 alias; broker alone appends protected DATA-16/18 and matching run/audit/outbox. No destructive command exists before later erasure-start receipt; conflict/rejected explicit |
| CMD-TEN-021 | `tenant.safety-recovery.intent.persist.requested.v1` | `recovery-safety` evidence port/FN-WRK-26 | Exact source/action FN-EVT-10/11 for HTTP-origin tenant/OAuth actions, or exact retrying lifecycle/placement/offboarding/recovery, legacy Node or external-effect controller role for durable SQS-origin work, through its dedicated Q-30 lane | Closed intent enum: `TENANT_BOOTSTRAP`, `HOLDING_REGISTRATION`, `LIFECYCLE_START_FENCE`, `SECURITY_NEGATIVE`, `EXTERNAL_EFFECT`, `PLACEMENT_START_FENCE`, `ERASURE_START_FENCE`, `ERASURE_TERMINAL_INTENT`. Only `TENANT_BOOTSTRAP` uses PlatformScope with prospective ID/request and complete bounded initial DATA-11/16/18 plus approved tenant-control DATA-21 lane holding IDs/versions/hash; every post-creation class uses TenantScope/epochs. A lifecycle-start receipt precedes `suspending` and every fence; its separate final negative receipt precedes the public suspended/epoch transition. Receipt never performs source transition/effect; HTTP APIs never send Q-30 directly |
| CMD-TEN-022 | `tenant.lifecycle.fence-wave.start.requested.v1` | Tenant Management lifecycle orchestration/FN-WRK-13A | FN-WRK-29 lifecycle-start alias atomically creates one DATA-22 single-target intent after exact `LIFECYCLE_START_FENCE`; FN-EVT-13/14 alone deliver Q-16 | Full signed SEC-32 receipt, stable wave ID, tenant/expected/fence epochs and frozen context-set hash are mandatory. FN-WRK-13A independently verifies receipt/current protected phase before one fan-out control; this internal command is distinct from semantic EVT-TEN-002 |
| CMD-OBJ-001 | `object.candidate.scan.requested.v1` | Originating context's object-validation application port/FN-WRK-23 | `object-upload-api-<context>` after multipart completion | exact quarantine bucket/key/version/checksum/size, tenant/context epochs and validation-profile version scanned; never a business aggregate command |
| CMD-OBJ-002 | `object.candidate.validation.deadline.reached.v1` | Originating context's object-validation application port/FN-WRK-23 | FN-WRK-20 after a conditional bounded validation-deadline claim | stable ID binds exact candidate/version/hash/profile/deadline and current attempt; duplicate/late signals cannot override a resolved result and unresolved work becomes signed `unknown`/non-serving |

All commands carry target `DataScope`, correlation/causation, a separate
`ActorContext` or trusted system identity, stable command ID, and scope-qualified
idempotency. Platform maintenance of platform-owned data uses `PlatformScope`.
A platform operator changing a tenant lifecycle targets
`TenantScope(targetTenantId)` while authorization comes from its separate
platform-operator grant; a missing tenant is never promoted to platform
authority.

The provisioning exception is explicit and closed: CMD-TEN-010 and only the
`TENANT_BOOTSTRAP` class of CMD-TEN-021/RES-TEN-002 use `PlatformScope` before
a tenant exists. Their payload/evidence carries a server-generated
`prospectiveTenantId`, expected `TenantProvisioningRequest` version and request
hash and the current Tenant Management `sourceControlPlaneAuthorityEpoch`, but
no tenant/placement epoch and no client-selectable ID. CMD-TEN-021 still names the target `recovery-safety` authority
epoch and `targetControlPlaneId`; its immutable Q-30 ARN/IaC pins the recovery
account/Region. The lane binds this class and source before parsing. Only the receipt-
conditioned bounded transaction creates the DATA-16 reservation, DATA-11
TenantAccount/membership/entitlement plus every manifest-bound control-plane
`TenantDataHolding`, and first DATA-18 entry. It creates `TenantScope` but emits
no business/derived copy-producing fact; all later commands/results require that
authoritative scope. Wrong-scope, premature-
TenantScope, client-ID and receipt/request-version mismatch vectors are mandatory.

### Operational result messages

Read-only sensors, service-input normalizers and policy supervisors do not own
domain facts. They emit the deterministic authenticated operational results
below to their named result queues. A
transactional consumer claims the stable message ID and evidence hash before
any local state transition. Tenant Management alone later emits the durable
`tenant.erasure.completed.v1` business fact with the terminal tombstone; an
object-owning context alone later exposes a validated object reference.

| Result ID | Message | Producer | Transactional consumer |
| --- | --- | --- | --- |
| RES-TEN-001 | `tenant.data-participant.absence.verified.v1` | Read-only verifier for one registered holding/participant | TenantOffboardingRun inbox/evidence claim in DATA-11; message carries offboarding run, tenant/holding/participant/location, verifier policy/version and stable-empty evidence hash; SEC-27 attestation |
| RES-TEN-002 | `tenant.safety-recovery.intent.receipted.v1` | Exact `safety-evidence-writer-<SafetyLaneId>` role after S3-02 Object-Lock persistence and monotonic DATA-20 advance | Immutable Q-30/Q-31 ARNs and the lane manifest bind canonical SafetyLaneId plus `(intentClass, sourceContext, sourceAction, laneVersion)` before parsing; those exact fields are inside the signed unsigned payload, must recompute/match, and cannot grant authority. Exact source continuation receives the matching Q-31. Receipt binds environment, source account/Region and exactly one provenance variant: (`sourceCellId`, `sourceContextAuthorityEpoch`) or (`sourceControlPlaneId`, `sourceControlPlaneAuthorityEpoch`). Expected tenant placement cell/epoch is separate evidence. TenantScope also binds authoritative tenant/lifecycle epochs; PlatformScope bootstrap instead binds prospective tenant ID/request version, retains the source-control-plane authority epoch and omits only tenant/placement epochs. Sequence/effect ID, expected DATA/request versions, intent hash, S3 version/checksum/retention, DATA-20 revision and SEC-32 attestation are mandatory. The source condition-checks it locally and performs no protected action without it |
| RES-OBJ-001 | `object.candidate.scan.completed.v1` | Non-parsing scan supervisor after the broker-reconstructed exact-candidate sanitized DTO plus normalized RES-OBJ-002 service verdict; raw sandbox output is never an input | Non-parsing promoter's context-local inbox/status claim only while reservation remains `pending_validation` at the exact current attempt/deadline/profile with no terminal result/promotion; deterministic ID binds tenant/context/candidate key+version/hash, validation/engine/service-verdict versions and attempt/deadline, deliberately excluding outcome so disagreeing evidence collides and fails closed; SEC-29 attestation, no raw finding/body |
| RES-OBJ-002 | `object.candidate.malware.verdict.normalized.v1` | FN-WRK-25 after exact AWS-reserved default-bus service source/rule ACL, worker-index lookup and strong tenant-leading candidate reload | FN-WRK-23 status/inbox claim; stable ID binds account/Region/protection-plan, tenant/context/candidate key+version/eTag/hash and service/profile version while EventBridge event ID and verdict remain evidence, so multiple/disagreeing deliveries for one logical scan collide. Only the Q-26 service-verdict lane admits FN-WRK-25; its event-source ARN is bound to this schema before parsing, with no raw body/finding or key/tag-derived authority |

Operational results use a third, non-domain-fact envelope:

```json
{
  "resultId": "deterministic-opaque-id",
  "resultType": "tenant.data-participant.absence.verified.v1",
  "schemaVersion": 1,
  "scope": {"kind": "tenant", "tenantId": "opaque-id", "tenantEpoch": 9},
  "routing": {
    "targetService": "tenant-offboarding-safety-intent-producer",
    "targetControlPlaneId": "tenant-management",
    "targetAuthorityEpoch": 5
  },
  "principal": {
    "kind": "system",
    "serviceId": "tenant-erasure-verifier-content",
    "policyVersion": 2
  },
  "correlationId": "opaque-id",
  "causation": {"kind": "command", "id": "opaque-id"},
  "occurredAt": "RFC3339 timestamp",
  "evidence": {
    "offboardingRunId": "opaque-id",
    "holdingId": "opaque-id",
    "participant": "content",
    "location": "cell-01",
    "verificationRound": 3,
    "verifierPolicyVersion": 2,
    "stableEmptyHash": "sha256"
  },
  "attestation": {
    "algorithm": "ECDSA_SHA_256",
    "keyId": "approved-kms-key-id",
    "signature": "base64"
  }
}
```

`resultId` is deterministic over the result type's declared identity fields. For
RES-TEN-001 those are offboarding-run/holding/participant/location,
verification round and verifier-policy version; for RES-TEN-002 they are
SafetyLaneId plus intent class/source context/source action/lane version,
authoritative tenant or pre-authority prospective tenant
ID, monotonic sequence or stable effect ID, expected
source versions, intent hash, S3 object version/checksum/retention and DATA-20
revision; for RES-OBJ-001 they are
context/candidate key+version/hash, validation/engine/service-verdict versions,
attempt and deadline; for RES-OBJ-002 they are account/Region/protection-plan,
tenant/context/candidate key+version/eTag/hash and service/profile version.
Outcomes, verdicts and the transport EventBridge event ID remain canonical
evidence but are excluded from the ID so conflicting or repeated deliveries for
one logical scan collide and fail closed. Result routing is target-authority-
discriminated, not inferred from DataScope. A workload-context result carries
`targetCellId`, target context-authority and, for TenantScope, placement epoch.
A Tenant Management result—including RES-TEN-001 and lifecycle/placement/
offboarding/recovery RES-TEN-002—uses
`targetControlPlaneId=tenant-management` plus its authority epoch; tenant
placement/cell may appear only as expected evidence. PlatformScope prospective-
ID RES-TEN-002 additionally carries `sourceControlPlaneAuthorityEpoch` and no
tenant/placement epoch. The immutable Q-31 ARN pins source account/Region/action.
The consumer strongly reloads and condition-checks the applicable authority
before its effect. Q-23 uses separate control, participant export, participant erasure and
SEC-27 absence-result queues; their event-source ARN binds one producer/
participant/schema before parsing. Q-31 similarly accepts only the exact
`safety-evidence-writer-<SafetyLaneId>` role and SEC-32 RES-TEN-002 for one
source action; immutable ARN plus manifest select the tuple/schema. Q-28
accepts only the exact non-parsing supervisor role and SEC-29 key; Q-26 uses
separate candidate, deadline and service-verdict queues. The service-verdict
queue accepts RES-OBJ-002 only from FN-WRK-25, and FN-WRK-23 binds that queue's
AWS event-source ARN to the RES-OBJ-002 schema before deserializing. For an
attested result, the consumer canonicalizes the unsigned result payload plus
fixed attestation metadata (`algorithm`, `keyId`, `policyVersion`) and verifies
the signature over those exact bytes under the active key policy. Its conflict/
idempotency `evidenceDigest` is SHA-256 of those same canonical unsigned bytes;
the ECDSA signature bytes are deliberately excluded after verification because
a valid retry may re-sign identically meaningful bytes with a different ECDSA
encoding. Any issued/signed time is part of the persisted unsigned payload and
cannot change on retry. It then claims
`(scope, consumer, result, resultId)` with that evidence digest. RES-OBJ-002 relies
on its AWS-reserved service source/rule ACL, Q-29 consumer and dedicated Q-26
service-verdict sender/queue/consumer-lane binding rather than KMS signing;
RES-TEN-001/RES-TEN-002/RES-OBJ-001 require the shown SEC-27/32/29 attestation. A
result has no aggregate authority and cannot be published as a domain fact.

## 6. Target API operation BOM

The target publishes one `/v1` contract. These operation families are the
baseline; WP-0.1 maps every current route to one operation, temporary edge alias,
retained capability, companion, deferment, or retirement before G0.

| Operation ID | Method/path family | Type/function | Required scope | Idempotency/consistency |
| --- | --- | --- | --- | --- |
| `health.get` | `GET /v1/health` | platform read | public bounded response | No dependency details/secrets |
| `articles.list` | `GET /v1/articles` | query / `query-api` | `news:read` | Eventual projection; signed pagination token/freshness |
| `articles.get` | `GET /v1/articles/{articleId}` | query / `query-api` | `news:read` | Eventual projection plus exact revision |
| `cpo.stations.list` | `GET /v1/cpo/stations` | query / `query-api` | `cpo:read` | Eventual projection; bounded geo/filter page |
| `cpo.stations.get` | `GET /v1/cpo/stations/{stationId}` | query / `query-api` | `cpo:read` | Exact projection revision/freshness |
| `cpo.watches.change` | `PUT /v1/cpo/watches/{watchId}` | command / `cpo-api` | `cpo:watches:write` | Required idempotency/expected version; exact platform reference and freshness policy; DATA-06 transaction |
| `cpo.watches.remove` | `DELETE /v1/cpo/watches/{watchId}` | command / `cpo-api` | `cpo:watches:write` | Expected version/idempotency; watch and fan-out subscription index disabled/removed together |
| `sources.create` | `POST /v1/sources` | command / `source-api` | `sources:admin` | Required idempotency key; Acquisition transaction |
| `sources.change` | `PATCH /v1/sources/{sourceId}` | command / `source-api` | `sources:admin` | Expected policy version |
| `platform.sources.change` | `PUT /v1/platform/sources/{sourceId}` | platform command / `platform-source-api` | `platform:sources:admin` | PlatformScope definition/version, explicit method/provenance, reason/audit |
| `articles.review` | `POST /v1/articles/{articleId}/reviews` | command / `content-api` | `editorial:review` | Article revision and unique review command |
| `publications.prepare` | `POST /v1/publications` | command / `publishing-api` | `publication:prepare` | Content revision/hash and idempotency key |
| `publications.approve` | `POST /v1/publications/{id}/approvals` | command / `publishing-api` | `publication:approve` | Exact content hash/version/expiry; actor-bound |
| `publications.get` | `GET /v1/publications/{id}` | query / `query-api` | `publication:read` | Projection with authoritative status link |
| `newsletters.create-version` | `POST /v1/newsletters/{id}/versions` | command / `newsletter-api` | `newsletter:edit` | Base version + idempotency key |
| `newsletters.approve` | `POST /v1/newsletters/{id}/approvals` | command / `newsletter-api` | `newsletter:approve` | Exact version/item revisions |
| `cpo.sync` | `POST /v1/platform/cpo/syncs` | platform command / `platform-cpo-api` | `platform:cpo:admin` | `202`, PlatformScope source/idempotency key; no tenant overlay write |
| `catalog.import` | `POST /v1/catalog/imports` | command / `catalog-api` | `catalog:admin` | `202`, immutable object hash/import ID |
| `runs.start` | `POST /v1/runs` | command / `operations-api` | `pipeline:run` | `202`, required idempotency key/status URL |
| `runs.get` | `GET /v1/runs/{runId}` | query / `operations-api` | `pipeline:read` | Authoritative Workflow run state |
| `runs.retry-stage` | `POST /v1/runs/{runId}/stage-retries` | command / `operations-api` | `pipeline:recover` | Failed stage identity, actor/reason/idempotency |
| `events.replay` | `POST /v1/event-replays` | command / `operations-api` | `events:replay` | Original event reference, reason, target, unique replay ID |
| `tenants.provision` | `POST /v1/platform/tenants` | platform command / `tenant-api` | `platform:tenants:admin` | Returns `202` only after DATA-11 `PLATFORM#ORCH#...` pending plus DATA-21 `TENANT_BOOTSTRAP` commit. API has orchestration-prefix write only. FN-WRK-27 verifies Q-31 and may invoke only FN-WRK-29 bootstrap alias; broker alone executes `TENANT_BOOTSTRAP_TRANSITION`, creating protected DATA-16 reservation, DATA-11 account/membership/entitlement/holdings, first DATA-18 and ORCH completion. Client ID, raw protected write, API wait, reservation before receipt and replacement after conflict are forbidden |
| `session.memberships.list` | `GET /v1/session/memberships` | bootstrap query / `session-api` | authenticated subject bootstrap | Exact verified subject against separate derived membership projection; no tenant business data |
| `session.tenant.select` | `POST /v1/session/tenant-selections` | identity bootstrap / `session-api` | authenticated subject bootstrap | DATA-15 only proposes a candidate; FN-API-11 authoritatively verifies exact subject/tenant membership, lifecycle and versions in DATA-11 before the identity-ADR token flow; bootstrap token receives no business authority |
| `tenants.memberships.change` | `POST /v1/tenant/memberships` | command / `tenant-api` | `tenant:memberships:admin` | API writes ORCH only. Add/grant invokes monotonic broker alias. Reduction commits ORCH+DATA-21 and returns `202`; exact FN-WRK-27 only invokes receipt alias, and broker alone commits protected state + semantic outbox publishing `changed` |
| `tenants.lifecycle.change` | `POST /v1/platform/tenants/{tenantId}/lifecycle` | platform command / `tenant-api` | `platform:tenants:admin` | Suspend commits ORCH+DATA-21 and returns `202`. Start B invokes broker alias; broker enters `suspending` and commits DATA-22 lifecycle-start control. FN-WRK-13A verifies receipt, fences/drains, and persists final negative; final B invokes broker final alias. Reactivate uses increase alias |
| `tenants.entitlements.change` | `PUT /v1/platform/tenants/{tenantId}/entitlements` | platform command / `tenant-api` | `platform:tenants:admin` | API writes ORCH only. Increase invokes monotonic broker alias. Reduction commits ORCH+DATA-21 and returns `202`; exact FN-WRK-27 only invokes receipt alias, and broker alone commits protected state + semantic outbox publishing `changed` |
| `tenants.placement.change` | `POST /v1/platform/tenants/{tenantId}/placements` | platform command / `tenant-api` | `platform:tenants:place` | `202` after idempotent ORCH + exact DATA-22 Q-18-control intent commit; expected epochs/cell/fence/audit bind status, never direct queue send |
| `tenants.exports.create` | `POST /v1/platform/tenants/{tenantId}/exports` | platform command / `tenant-api` | `platform:tenants:export` | `202` after idempotent ORCH + exact DATA-22 Q-23 export-start intent commit, without waiting on SQS. Status covers dispatch/run creation. FN-WRK-18A creates only `TenantExportRun`; completion emits EVT-TEN-008. Destructive decisions are never inferred |
| `tenants.offboarding-decisions.create` | `POST /v1/platform/tenants/{tenantId}/offboarding-decisions` | destructive platform command / `tenant-api` | `platform:tenants:offboard` | Explicit reason, decision kind, legal-hold/retention/deletion policy version, approval references and idempotency hash commit ORCH + exact DATA-22 Q-23 CMD-TEN-020 intent, then `202`. FN-WRK-18A may invoke only nonterminal broker alias; no erasure before later SEC-32 receipt |
| `uploads.create.<context>` | `POST /v1/<approved-context>/uploads` | command / `object-upload-api-<context>` | context-specific write grant | Required idempotency/request hash; verified TenantContext, purpose, media type and bounded total size create a durable reservation, generated key and server-owned multipart ID; no create/complete/general-put S3 capability returned |
| `uploads.authorize-part.<context>` | `POST /v1/<approved-context>/uploads/{uploadId}/part-authorizations` | command / `object-upload-api-<context>` | context-specific write grant | Exact part number, signed content length/checksum headers, byte quota and unexpired reservation create a durable lease and a very short-lived presigned `UploadPart` URL for that one key/upload/part only |
| `uploads.complete.<context>` | `POST /v1/<approved-context>/uploads/{uploadId}/completion` | command / `object-upload-api-<context>` | context-specific write grant | Rechecks lifecycle/quota/parts, records durable `completing`, completes S3, then conditionally stores exact quarantine version/hash as `pending_validation` with stable CMD-OBJ-001 outbox; returns status only |
| `uploads.get.<context>` | `GET /v1/<approved-context>/uploads/{uploadId}` | query / `object-upload-api-<context>` | context-specific write grant | Bounded status: pending/validating/validated/rejected/expired; only `validated` exposes an opaque exact object reference claimable by that context |
| `uploads.abort.<context>` | `DELETE /v1/<approved-context>/uploads/{uploadId}` | command / `object-upload-api-<context>` | context-specific write grant | Idempotent reservation/lease fence and broker-owned multipart abort; never accepts a client key or S3 upload ID |
| `objects.read-range.<context>` | `GET /v1/<approved-context>/objects/{objectRef}` | bounded read / `object-read-api-<context>` | context-specific read grant | Opaque validated exact key/version reference plus one server-capped Range; current admission/lifecycle checked on every request, safe response headers, no S3 URL/key/list authority |

Mutating APIs accept small metadata/typed references only. Large import/content
objects use a separately authorized, bounded upload flow and content hash; a
client never selects an arbitrary S3 key. Every command returns explicit
accepted/duplicate/conflict/validation/dependency outcomes.
`<approved-context>` is documentation shorthand for separately declared OpenAPI
paths and deployments such as `content` or `catalog`; it is never a free-form
runtime selector. Control DTOs stay within the normal API budget; unbounded/full
object bodies never cross Lambda's synchronous envelope. Only FN-API-14 returns
one capped Range below tested API Gateway/Lambda binary-response limits. The only client-to-S3 write
capability is the exact, short-lived `UploadPart` URL; the broker alone creates,
completes and aborts multipart candidates after current lifecycle/quota/lease
checks. A static bucket-policy signature-age limit and signed checksum/length
headers bind replay to the same reserved part. Reads use bounded authenticated
Lambda Range responses with validated media/security headers, not S3
capabilities. Each object-owning context owns its reservation/lease records,
generated prefix, claim operation, reconciler and upload/read adapters. There is
no generic object-transfer bounded context or cross-context authority.
Completion is an explicit external-effect protocol: the reservation first enters
`completing`; after `CompleteMultipartUpload`, the broker HEADs the generated key
and commits exact version/checksum, `pending_validation` and a stable
CMD-OBJ-001 outbox together. A crash between S3 completion and that transaction
is recovered by FN-WRK-20 from the bounded `completing` index: it HEADs only the
reservation's generated key, verifies reservation metadata/hash, then adopts
and emits the same command or rejects/deletes the orphan. Normal context outbox
dispatch plus its scheduled reconciler makes the Q-26 candidate-lane handoff
durable. CMD-OBJ-002 and RES-OBJ-002 arrive on separate deadline and service-
verdict queues; each queue has one producer class and the supervisor maps its
event-source ARN to one closed schema before body parsing.
Completed bytes remain under a separately permissioned quarantine prefix/bucket
and are not claimable or readable through business paths. After a service-clean
normalized RES-OBJ-002 GuardDuty result is durably joined, a non-parsing
capability broker reloads the
exact pending candidate, mints a short bucket/key/version presigned GET and
passes it directly to a no-NAT hostile-input sandbox. The sandbox has no runtime
AWS application/data/log permission and returns at most 4 KiB of untrusted
output. The broker alone strict-validates a closed fixed-field schema and exact
nonce/hash/profile and reconstructs a sanitized DTO; invalid output is discarded
without logging and becomes fixed unknown. URL, bytes and raw output never
transit the non-parsing supervisor, which alone joins sanitized policy inputs
and signs RES-OBJ-001. A separate non-parsing promoter
verifies the signature and conditionally claims/copies only while the reservation
is still `pending_validation` at the exact current attempt/deadline/profile,
with current tenant fence/quota and no prior terminal result/promotion. Failure,
unknown, timeout or late clean output remains non-serving; copy-before-pin is
reconciled. GuardDuty/scan admission reduces risk but does not remove downstream
parser sandboxing.
Except bounded public health/reference operations, every tenant-member business
API derives `TenantContext` from verified access-token membership. If its path
contains a tenant ID, it must equal that context; request input never chooses
it. A separately granted platform-administration adapter may accept an explicit
target tenant path only after resolving current lifecycle/placement/context
epochs in Tenant Management, constructing trusted `TenantScope(targetTenantId)`
and auditing actor, target and reason; the path value alone grants nothing.

## 7. Integration event catalogue

Facts are past tense and owned by the context whose transaction made them true.
The initial catalogue is deliberately small; internal step details remain local.
Content's nine `content.article.*.v1` domain events are local in exactly that
sense: they commit with the state they announce and are not published to other
contexts. EVT-CNT-001 and EVT-CNT-002 were the only facts Content exported
(ADR-0022) until the editorial remit added EVT-CNT-003 (ADR-0031); those three
are what it exports, and the nine domain events stay local. Acquisition's
thirteen domain events are local in the same sense, and it exports only
EVT-ACQ-001 and EVT-ACQ-002 (ADR-0023). Duplicate resolution's
eight are local and it exports only EVT-DED-001; in particular a model's merge
proposal is never published, because a suggestion another service consumes is a
decision (ADR-0024). Newsletter exports only EVT-NWS-001: who approved an issue
and when is the tenant's own record, and a context consuming it would make an
editorial judgement its own dependency (ADR-0025).

| Contract ID | Fact | Owner | Typical consumers | Ordering key |
| --- | --- | --- | --- | --- |
| EVT-ACQ-001 | `raw.item.accepted.v1` | Acquisition | same-tenant Content inbound adapter or platform Acquisition fan-out planner, audit projection | raw item ID. Carries an optional `locale`: the language the source declared, snapshotted when the run was accepted; additive, so still `v1` (ADR-0035) |
| EVT-ACQ-002 | `acquisition.run.completed.v1` | Acquisition | Workflow, operations projection | run ID |
| EVT-CNT-001 | `article.normalized.v1` | Content | Dedup, read model | article ID |
| EVT-CNT-002 | `article.review.state.changed.v1` | Content | Publishing/Newsletter projections | article ID |
| EVT-CNT-003 | `editorial.remit.activated.v1` | Content | Read model, operations/audit projection | tenant ID. Carries the remit version, the required and excluded term counts, the template key and version the remit was copied from, who activated it and whether it is enforcing, never the terms themselves — the discipline EVT-DED-001 and EVT-CAT-001 already follow (ADR-0031) |
| EVT-DED-001 | `dedup.run.completed.v1` | Duplicate resolution | Content, Workflow | run ID. Carries counts and the threshold the pass decided under, not membership: a consumer needing the membership reads the clusters the run recorded (ADR-0024). `outcome` is `COMPLETED` or `FAILED`; a `FAILED` fact carries `terminalReason` and zero cluster and duplicate counts |
| EVT-PUB-001 | `publication.approved.v1` | Publishing | FN-EVT-12 `publication-command-router`, audit | Closed event carries immutable TenantId, channel, publisherConnectionId, publicationId, approvalId/version, contentHash and stable event ID; router derives the per-connection FIFO group without a table read. Q-10 consumer reloads DATA-04 and condition-matches every field before state change |
| EVT-PUB-002 | `publication.delivery.resolved.v1` | Publishing | Workflow, read model, audit | delivery ID |
| EVT-NWS-001 | `newsletter.version.created.v1` | Newsletter | Workflow/read model | newsletter ID. Carries the version number, its content hash, its item count and whether a model produced it, never the body (ADR-0025) |
| EVT-CPO-001 | `cpo.tariff.snapshot.accepted.v1` | CPO intelligence | platform CPO fan-out planner/read model/editorial | operator ID |
| EVT-CPO-002 | `cpo.price.change.reviewed.v1` | CPO intelligence | tenant read-model/in-app alert and editorial projections | review ID |
| EVT-CPO-003 | `cpo.watch.changed.v1` | CPO intelligence | tenant read model/audit | watch ID |
| EVT-CPO-004 | `cpo.watch.removed.v1` | CPO intelligence | tenant read model/audit | watch ID |
| EVT-CPO-005 | `cpo.station.snapshot.accepted.v1` | CPO intelligence | platform CPO fan-out planner/read model | station ID |
| EVT-CAT-001 | `catalog.import.activated.v1` | Product catalog | read model/audit | import ID. Carries counts and the version replaced, never the products, and distinguishes a rollback from a promotion (ADR-0028). It is the only fact this context exports; a per-product change fact is deliberately not in the catalogue |
| EVT-WFL-001 | `pipeline.run.progressed.v1` | Workflow operations | progress/read model | run ID. Names both the stage left and the stage reached, so a consumer can tell a retry from an advance (ADR-0027) |
| EVT-WFL-002 | `pipeline.run.terminated.v1` | Workflow operations | operations/read model | run ID. Distinguishes completed, failed and abandoned: a run someone stopped on purpose is not an incident (ADR-0027) |
| EVT-TEN-001 | `tenant.membership.changed.v1` | Tenant Management | identity/access projections, audit | tenant ID + subject ID |
| EVT-TEN-002 | `tenant.suspending.v1` | Tenant Management | access/routing projections and audit | Semantic fact emitted from FN-WRK-29's protected transition through the metadata-only Tenant Management semantic outbox; it never enters Q-16 or commands FN-WRK-13A. Internal work uses CMD-TEN-022 |
| EVT-TEN-003 | `tenant.context.fenced.v1` | Named mutating business context in Go or the still-authoritative legacy runtime | tenant lifecycle controller, audit | tenant ID + context + authority runtime/contract version; payload binds fence tenant epoch and context authority epoch |
| EVT-TEN-004 | `tenant.lifecycle.changed.v1` | Tenant Management | access/routing projections, audit | tenant ID |
| EVT-TEN-005 | `tenant.placement.changed.v1` | Tenant Management | trusted routing/access projections, audit | tenant ID |
| EVT-TEN-006 | `tenant.entitlement.changed.v1` | Tenant Management | admission/access projections, audit | tenant ID |
| EVT-TEN-007 | `tenant.usage.reservation.changed.v1` | Tenant Management | requesting context, usage projection/audit | tenant ID + reservation ID; the DATA-12 reserve/settle transaction atomically writes a safe co-located outbox item, and only its scoped FN-EVT-01/02 deployment publishes it |
| EVT-TEN-008 | `tenant.export.completed.v1` | Tenant Management | lifecycle controller, audit | tenant ID + export ID |
| EVT-TEN-009 | `tenant.context.placement.fenced.v1` | Named mutating business context/cell | tenant placement controller, audit | tenant ID + context; expected/new placement epochs and source/target cells |
| EVT-TEN-010 | `tenant.context.placement.target.prepared.v1` | Named target business context/cell | tenant placement controller, audit | tenant ID + context + target cell + authority runtime/contract version; expected/new placement epochs and pre-copy reconciliation evidence |
| EVT-TEN-011 | `tenant.provisioned.v1` | Tenant Management | identity/access/lifecycle projections, audit | Emitted only by the final `active` transaction after every initial derived/context holding has its independent receipt and DATA-11 registration; tenant ID plus initial policy/membership/placement versions. The earlier ID-reservation/account transaction emits no copy-producing fact |
| EVT-TEN-012 | `tenant.data-participant.export.completed.v1` | Registered business or platform-data lifecycle participant in its current runtime | tenant offboarding controller, audit | tenant ID + participant ID/kind + runtime/contract version + immutable export manifest/hash/counts |
| EVT-TEN-013 | `tenant.data-participant.erasure.staged.v1` | Registered business or platform-data lifecycle participant in its current runtime | tenant offboarding controller, audit | tenant ID + holding/participant ID/kind + runtime/contract version + deleted counts and residual lifecycle marker hash |
| EVT-TEN-014 | `tenant.erasure.completed.v1` | Tenant Management | access/audit/erasure projections | tenant ID + offboarding run + signed aggregate deletion manifest + exact SEC-32 `ERASURE_TERMINAL_INTENT` receipt/object/index references; no deleted payload and impossible before that receipt |
| EVT-TEN-015 | `tenant.context.placement.target.ready.v1` | Named target business context/cell | tenant placement controller, audit | tenant ID + context + target cell + source-fence event/watermark + final counts/hashes/references; exact expected/new placement epochs |
| EVT-TEN-017 | `tenant.data-holding.changed.v1` | Tenant Management | placement/migration/offboarding audit | tenant ID + holding ID + participant/location/purpose + authority phase/disposition; no business payload |
| EVT-TEN-018 | `tenant.context.placement.activated.v1` | Named target business context/cell | tenant placement controller, audit | tenant ID + context + target cell + new placement epoch + activated index/root manifest; local fence revision |
| EVT-TEN-019 | `tenant.recovery.reconciled.v1` | Tenant Management | restore workflow/audit only | recovery run, affected scope, DATA-16/18/19 checkpoints, RecoveryAuthEpoch, holding/effect manifests and blocked/ready outcome; never enables traffic by itself |

For tenant facts, every ordering key is evaluated within `TenantScope`; FIFO
groups use `tenantId#<ordering-key>` when ordering is required. Standard shared
worker queues use `tenantId` as their fair-queue group. Platform facts have a
separate scope and never acquire a tenant ordering lock.

A `PlatformScope` fact is never relabeled as tenant data by a consumer. A named
`platform-fanout-planner-<context>` queries only the fixed-shard, worker-only
`CELL#cellId#PLATFORMREF#context#referenceId#fixedShard` subscription index,
applies tenant
lifecycle/placement/admission and fair leases, and emits one tenant-scoped target
command with the immutable platform fact ID/revision and current target-context
authority. Stable
`(platformFactId, platformFactRevision, tenantId, subscriptionId,
subscriptionVersion, commandType)` idempotency prevents duplicate fan-out
without collapsing later fact revisions or two valid watches for one tenant. A
missing subscription or target binding yields no command.

## 8. Canonical integration envelope

The Go design does not carry the Node envelope's ambiguous `version` field. A
migration adapter explicitly interprets legacy events by topic/producer and emits
the new envelope. Shadow compatibility tests cover every legacy producer.

```json
{
  "eventId": "opaque-id",
  "eventType": "article.normalized.v1",
  "schemaVersion": 1,
  "scope": {
    "kind": "tenant",
    "tenantId": "opaque-id",
    "tenantEpoch": 7
  },
  "authority": {
    "context": "content",
    "epoch": 3
  },
  "routing": {
    "producerCellId": "cell-01"
  },
  "aggregateType": "Article",
  "aggregateId": "opaque-id",
  "aggregateVersion": 12,
  "occurredAt": "RFC3339 timestamp",
  "producer": "content",
  "correlationId": "opaque-id",
  "causation": {"kind": "command", "id": "opaque-id"},
  "idempotencyKey": "stable-domain-key",
  "dataClassification": "internal",
  "payload": {}
}
```

A command uses the same base fields but has command identity and destination
routing rather than fact identity/provenance:

```json
{
  "commandId": "opaque-id",
  "commandType": "content.process.requested.v1",
  "schemaVersion": 1,
  "scope": {"kind": "tenant", "tenantId": "opaque-id", "tenantEpoch": 7},
  "authority": {"context": "content", "epoch": 4},
  "routing": {"targetCellId": "cell-02", "placementEpoch": 4},
  "principal": {
    "kind": "system",
    "serviceId": "platform-fanout-planner-acquisition",
    "policyVersion": 3
  },
  "correlationId": "opaque-id",
  "causation": {"kind": "fact", "id": "opaque-id"},
  "idempotencyKey": "stable-domain-key",
  "dataClassification": "internal",
  "payload": {}
}
```

Rules:

- `eventType` or `commandType` contains the contract major version.
  `schemaVersion` supports
  validation/migration tooling and never means aggregate version.
- `aggregateVersion` protects stale/out-of-order effects where relevant.
- Every command has a discriminated `principal`: either an actor reference with
  subject/client/authentication/grant versions or an allowlisted system service
  with policy version. An async system principal has no `ActorSubjectId` or
  membership privilege; its handler/command allowlist plus `TenantAccessDecision`
  supplies authorization. Principal identity is auditable but cannot alter
  `DataScope`.
- `scope` is a discriminated union: tenant scope requires `tenantId` and
  `tenantEpoch`; platform scope forbids tenant lifecycle and placement fields.
  A workload fact carries a platform-controlled `producerCellId`; a Tenant
  Management fact uses `producerControlPlaneId=tenant-management`. A workload
  command carries `targetCellId`; a Tenant Management command uses
  `targetControlPlaneId=tenant-management`. `authority` always
  qualifies the epoch with a bounded context. On a fact it identifies the
  producing authority; on a command it identifies the target authority. A fact
  named consumer's inbound adapter validates the producer binding and cutover
  watermark, then materializes a target command using the target context's
  current trusted binding/epoch in the same worker. It
  never compares a producer epoch to an unrelated consumer context. On facts,
  the cell/control-plane discriminator is immutable provenance. On tenant
  workload commands, `routing.targetCellId` and `placementEpoch` select/fence
  the destination. Tenant Management commands use its control-plane ID and
  authority epoch; tenant placement is only expected evidence. Participant-
  runtime commands additionally bind the exact participant/location through
  their physical queue ARN;
  ordinary workload platform commands use `targetCellId` plus target context/
  authority epoch without a tenant placement epoch. The only non-cell variant is
  CMD-TEN-021 targeting `recovery-safety`: it uses
  `targetControlPlaneId=recovery-safety` plus that context's authority epoch,
  while the immutable Q-30 ARN/IaC pins recovery account/Region and
  `sourceEvidence` uses either source cell or source control-plane discriminator
  plus source authority. Tenant Management sources separately carry expected
  tenant placement cell/epoch as evidence. Its PlatformScope prospective-ID
  class has request version and `sourceControlPlaneAuthorityEpoch` but no tenant/
  placement epoch. No other platform command may omit
  `targetCellId` or invent a control-plane route.
  A cross-cell transport wrapper may add `deliveryCellId` without rewriting the
  fact. Routing is platform-generated metadata and cannot grant access. The
  outbox key, aggregate scope,
  envelope and queue group must agree.
- `eventId`, `commandId` and operational `resultId` are mutually exclusive. The
  normalized message identity is `(kind, eventId|commandId|resultId)`; it and the
  idempotency key are unique within scope. A consumer claims
  `(scope, consumer, kind, messageId)` with its effect. One SQS delivery may
  contain records from multiple tenant fair-queue groups; the adapter validates
  and processes each record independently, never shares mutable request state or
  combines scopes in one domain/DynamoDB transaction, and returns only failed
  item IDs. A single envelope or application/repository batch that internally
  mixes scopes is rejected. The only transaction-builder exception is the
  closed Tenant Management `TENANT_BOOTSTRAP_TRANSITION` shape defined in the
  aggregate catalogue; it is not a general mixed-scope envelope or batch.
- Causation, replay-original and supersession references use typed
  `{kind: fact|command|result, id}` values; an opaque ID is never interpreted
  without its message kind.
- The maximum event is deliberately below EventBridge/SQS limits. Large data is
  an immutable S3 reference with hash, media type, size, and data class.
- Unknown fields follow each contract's compatibility policy; invalid envelopes
  are quarantined before business code.
- Events contain no secret, access token, cookie, raw prompt, or unrestricted
  article body.

## 9. Package and compile-time boundaries

```text
cmd/<deployable>            composition only
  ↓
internal/<context>/adapters/inbound
  ↓
internal/<context>/application
  ↓
internal/<context>/domain

internal/<context>/adapters/outbound → application-owned ports
internal/platform/*                    reusable technical adapters only
contracts/*                            versioned transport contracts
```

Allowed domain dependencies are the standard library and explicitly accepted
shared-kernel primitives: opaque IDs, currency/money, locale, clock abstractions,
and correlation metadata. Context packages cannot import another context's
`internal` packages. Cross-context contracts live under `contracts` and use
primitive/contract types, not domain objects.

A repository-owned fitness command, `tools/archcheck`, fails CI for the items
below. It is syntax-only: it reads source with `go/parser` and has no type
information, so it recognises import paths, declarations and names rather than
resolved types. It does not yet check every item: direct EventBridge/SQS/provider
calls outside adapters, business behavior in a `cmd` package, and raw table
scans, keys, GSI partitions, S3 keys and cache/model keys remain Proposed checks.
Package cycles are refused by the Go toolchain itself.

- AWS SDK, Lambda events, `net/http`, DynamoDB record, or provider SDK imports in
  domain/application packages.
- Context-to-context internal imports.
- Direct EventBridge/SQS/provider calls outside adapters.
- Persistence records or HTTP DTOs used as domain objects.
- Generic `utils`, `helpers`, `common`, `models`, or `services` dumping grounds.
- Package cycles or a `cmd` package containing business behavior.
- Scope-less tenant repository methods, raw table scans/keys, tenant-less GSI
  partitions, arbitrary S3 keys, or cache/model keys lacking `DataScope`.

## 10. Physical ownership mapping

| Context/capability | Inbound adapters | Application/domain | Outbound adapters | Authority |
| --- | --- | --- | --- | --- |
| Acquisition | `source-api`, `platform-source-api`, scope-specific schedulers/queues | policy/run/receipt use cases | DynamoDB/S3, HTTP sources, outbox | tenant acquisition table + separately permissioned platform-reference table/S3 family and roles |
| Content | `content-api`, content queue | article/variant transitions | DynamoDB/S3, dedup/model command ports, outbox | content table + content S3 |
| Duplicate resolution | dedup queue | run/cluster decisions | DynamoDB, outbox | dedup table |
| Publishing | `publishing-api`, FIFO queue, exact DATA-21 `safety-intent-outbox-dispatcher/reconciler-*`, `publishing-oauth-safety-continuation-*` | approval/delivery/OAuth ledger plus external-effect recovery checkpoints | DATA-04/DATA-19 DynamoDB, metadata-only DATA-21, Q-30/31 safety receipt, KMS, X adapter, semantic outbox | publishing authority plus separately retained DATA-19 and separately permissioned per-action DATA-21; API atomically persists source pending+DATA-21/returns `202`, exact FN-EVT-10/11 hand off Q-30, and the exact Q-31 continuation independently receipts/checkpoints each provider intent before its call |
| Newsletter | `newsletter-api`, queue | document/version behavior | DynamoDB/S3, model port, outbox | newsletter table + S3 |
| CPO intelligence | `cpo-api`, `platform-cpo-api`, platform sync and tenant comparison queues | platform operator/station/tariff snapshots plus tenant watch/comparison behavior in separate transactions | DynamoDB/S3, EPDK/CPO ACL, outbox | tenant CPO-overlay table + separately permissioned platform-reference table/evidence S3 and roles |
| Product catalog | `catalog-api`, import queue | import/product lifecycle | DynamoDB/S3, vendor ACL, outbox | catalog table + evidence S3 |
| Workflow operations | `operations-api`, pipeline starter | run/process manager | DynamoDB, Step Functions command adapter, outbox | workflow table |
| Tenant Management | `tenant-api`, FN-WRK-29 aliases, FN-WRK-30 planners, exact DATA-21/22/23 dispatch/reconcile, lifecycle/placement/offboarding/recovery continuations | account/membership/entitlement/placement/usage/fence/holding/export/erasure/recovery | DATA-11 ORCH/AUTH, DATA-12/16/18, physical DATA-21 safety, DATA-22 command and DATA-23 fact lanes, Q-30/31 | API/A ORCH only; B exact alias; broker sole protected writer. DATA-22 dispatcher fixed queue/no protected read; effect target verifies phase. DATA-23 dispatcher fixed fact/bus and never receives DATA-11 stream. Real credentials prove boundaries |
| Recovery Safety Evidence | `safety-evidence-writer-<SafetyLaneId>` in ORG-11 plus read-only restore adapter | immutable safety-intent persistence, monotonic receipt/index and recovery deny/reconcile evidence only | One function/role/ESM per source-action Q-30 lane, S3-02 Object Lock, DATA-20, SEC-32, exact matching Q-31 lane | independently administered `recovery-safety` authority epoch; immutable ARN/manifest binds intent/context/action/version before parsing; no source business/tenant transition, provider, credential or receipt-bypass authority |
| Read model | query API and projection queues | projection reducers | DynamoDB/S3 safe views | read-model table; rebuildable |

These stores become authoritative one tenant/platform scope cohort and context
at a time. Before that binding's signed cutover, its AWS table/S3 objects are
shadow evidence and Node/MongoDB remains authoritative. A pooled table can
therefore hold different authority phases by tenant/context; the authoritative
writer and epoch are explicit data, not inferred from the table name.

For every approved object-owning context, separately deployed
`object-upload-api`, `object-read-api`, upload reconciler, service-event
normalizer, credentialless hostile-input scan sandbox, non-parsing scan
capability broker, non-parsing scan supervisor and non-parsing promoter are
inbound/operational adapters of that same context. Raw default-bus GuardDuty
object results enter only Q-29; the normalizer validates their AWS origin and
schema, resolves a worker-only candidate digest, strongly reloads the
tenant-leading reservation, and emits canonical RES-OBJ-002 only to the tenant-
fair Q-26 service-verdict lane. Candidate and deadline inputs have separate
queues, producer policies and event-source mappings, and the supervisor binds
each queue ARN to its one message schema before parsing. The broker passes a nonce-bound exact-version capability directly to
the sandbox using the strongly resolved tenant as Lambda's required tenant-ID.
The sandbox has immutable `PER_TENANT` execution-environment isolation; that
selector grants no domain authority. Its output is capped at 4 KiB; the broker
alone closed-schema validates exact nonce/hash/profile, reconstructs a new
fixed-field DTO, and drops invalid output without logs/state. Neither component
can sign or send a result. The supervisor joins only the sanitized DTO or fixed
unknown with the normalized service verdict and never receives URL/bytes/raw
output; the
promoter alone copies an exact attested version. Their split roles own no domain
truth and cannot claim/read a reference for another aggregate, context or tenant.

## 11. DynamoDB access-pattern catalogue

| Query/command | Key/index design | Consistency/bound |
| --- | --- | --- |
| Aggregate by ID | `PK=TENANT#<tenantId>#<TYPE>#<id>`, `SK=META`; platform equivalent starts `PLATFORM` | Strong for command reload; one item/bounded family |
| Tenant-control orchestration | `PK=TENANT#<tenantId>#ORCH#<action>#<requestId>` or pre-authority `PLATFORM#ORCH#<action>#<requestId>` | API/A `LeadingKeys` allow only these partitions; pending/manifests/outbox metadata, never current authority |
| Tenant-control protected authority | `PK=TENANT#<tenantId>#AUTH#<aggregate>#<id>`; erasure/security journal use `...#ERASURE#...` / `...#SECJOURNAL#...` partition namespaces, never only an SK discriminator | FN-WRK-29 is sole raw writer. Invoked alias ARN selects schema; broker condition-checks state/receipt and may complete ORCH. API/A/B raw Update/TransactWrite is denied |
| Tenant command intent/fan-out | One physical DATA-22 lane per origin action/target. Leaf `PK=TENANT#<tenantId>#COMMAND#<stableCommandId>`; control `...#FANOUT#...`; tenant-leading reverse inventory. Worker-only pending GSI is `LANE#<action>#<target>#PENDING#<timeBucket>#<fixedShard>` with next-attempt/TenantId/stableId SK | Origin creates one control/single leaf atomically. FN-WRK-30 pages stable manifest; FN-EVT-13/14 query bounded fixed lane buckets with fair leases, then strongly reload exact tenant ORCH/frozen metadata. They never read protected state; effect-side target does. No Scan, PlatformScope variant, raw protected image or data-selected destination |
| Tenant semantic-fact outbox | One physical DATA-23 lane per fact. `PK=TENANT#<tenantId>#EVENT#<stableEventId>` plus tenant reverse inventory; fixed-fact/time-bucket/shard pending GSI contains TenantId/eventId in SK | Origin transition writes safe closed DTO/reference atomically. FN-EVT-15/16 read only this table/stream and publish one fixed fact/bus; no DATA-11 stream/protected read or Scan. Transition↔event recovery is bidirectional |
| Aggregate versions/children | same PK, typed time/version SK | Bounded page; eventual for history |
| Tenant due-work discovery | worker-only `GSI1PK=CELL#<cellId>#DUE#<timeBucket>#<fixedShard>`, SK includes due time and tenant | Eventual; fixed horizon/page, fair lease, tenant/fence reload; `CELL` is routing not PlatformScope |
| Platform due sources | `GSI1PK=PLATFORM#DUE#<timeBucket>#<bucket>` | Platform-owned schedules only; fixed horizon/page |
| Raw receipts by source/time | `GSI2PK=TENANT#<tenantId>#SOURCE#<id>#<month>` or platform equivalent | Eventual; time-bounded |
| Articles by state/time | `TENANT#<tenantId>#STATE#<state>#<day>#<bucket>` | Eventual; read-model preferred for UI |
| API idempotency | conditional item `TENANT#<tenantId>#IDEMPOTENCY#<operation>#<keyHash>` with canonical request hash | Same key/different request conflicts |
| Publication uniqueness | conditional item `TENANT#<tenantId>#DELIVERY#<channel>#<publisherConnectionId>#<contentHash>#<approvalId>` | Strong conditional write |
| CPO tariff history | `PK=PLATFORM#OPERATOR#<id>`, `SK=TARIFF#<observedAt>#<snapshotId>` for approved shared fact | Eventual history; tenant overlay is a separate tenant key |
| Workflow status/history | `GSI=TENANT#<tenantId>#RUNSTATUS#<state>#<day>#<bucket>` | Eventual; bounded time window |
| Pending tenant outbox recovery | worker-only `GSI=CELL#<cellId>#OUTBOX#<timeBucket>#<fixedShard>`, SK includes next attempt, tenant and event | Per-context role; bounded fair query, scope reload and conditional claim |
| Inbox claim | `PK=TENANT#<tenantId>#INBOX#<consumer>#<kind>#<messageId>`, where message ID is `eventId`, `commandId` or `resultId`, unique conditional put | Same transaction as effect; fact, command and operational-result IDs cannot collide by kind |
| Tenant inventory | every base item projects to `TENANT#<tenantId>#INVENTORY#<fixedBucket>` with base PK/SK | Fenced export/delete; query every fixed bucket to stability; privileged export/scan proves absence |
| DATA-21 safety inventory | tenant-scoped items and a reverse inventory start with canonical `TENANT#<tenantId>` after bootstrap; the bounded PlatformScope bootstrap item uses `PROSPECTIVE#<prospectiveTenantId>` and its manifest-bound lane version | One source/action table; holding must be active before any post-bootstrap write. Pending/current terminal intent cannot be erased; terminal+receipt/source-commit+retention permits participant cleanup and independent absence verification |
| DATA-22 command inventory | each physical lane uses tenant-leading control/leaf keys and reverse inventory; a separately permissioned fixed-lane/time-bucket/shard worker pending GSI includes TenantId in its SK | Holding must be active before first intent. Worker GSI is no-Scan recovery only and strongly reloads scope. Pending/current offboarding command cannot be erased; target claim + controller coverage/terminal state + retention permits independent cleanup. No cleanup command creates a holding after freeze |
| DATA-23 fact inventory | each physical fact lane uses tenant-leading base/reverse inventory and fixed-fact worker pending GSI | Holding precedes first event; pending/current terminal fact stays until published/source-terminal/retention and independent absence. No fact creates a holding after freeze |
| Membership bootstrap | separate derived `SUBJECT#<actorSubjectId>` access projection | Exact authenticated subject only; no arbitrary tenant selector or business data |
| Cell routing before cell 2 | strong exact-key DATA-11 `TenantPlacement`/lifecycle read by placement-router role | Verified membership/token expected versions; no Scan, client cell authority or separate routing store |
| Platform fact subscribers | worker-only `CELL#<cellId>#PLATFORMREF#<context>#<referenceId>#<fixedShard>`, SK includes tenant/subscription/version | Named fan-out planner only; bounded pages, fair leases, lifecycle/placement/admission reload; emits tenant command, never changes fact scope |
| Quarantine candidate service join | tenant-leading candidate base item transactionally maintains sparse worker-only `GSI...PK=CELL#<cellId>#OBJECTCANDIDATE#<sha256(bucket\0key\0version)>`; remove on terminal state plus bounded TTL | FN-WRK-25 exact query only; returned tenant/candidate identity is untrusted until a strong tenant-leading base reload exactly matches plan/profile, bucket/key/version/eTag/hash/state; early events retry only to candidate deadline/queue age; no Scan or key/tag authority |

Exact attribute names, volume estimates, key buckets, and item-size budgets are
completed per context in Phase 0/1. No GSI is approved without its query fixture,
selectivity/skew estimate, and load test.
Every tenant-facing GSI is scope-leading and no tenant port may `Scan`. A named
cell scheduler/reconciler can use a bounded cross-tenant operations index only
through its own non-tenant adapter/role and must reload tenant lifecycle/fence
before work. `PlatformScope` indexes are reserved for platform-owned facts, not
as a label for cross-tenant tenant work.

## 12. Current capability disposition

| Current capability | Target disposition | Reason/condition |
| --- | --- | --- |
| Dashboard static UI | Build separately; host on S3/CloudFront | Keeps backend repository Go-native |
| Existing REST/API route aliases | Map to canonical `/v1` at edge during a published window | Avoid permanent duplicate contracts |
| MongoDB authority | Retain until each tenant/platform cohort and context passes migration gate | No second writer/big bang |
| Passkeys | Migrate to Cognito WebAuthn after RP/origin/account-linking tests | AWS-native JWT path; explicit identity migration |
| Internal JWT/admin auth | Replace with Cognito scopes/operator grants | No shared application admin secret |
| DPoP | Retain only if threat/contract ADR requires it; implement conditional replay claim | JWT alone may be sufficient; no silent downgrade |
| X OAuth2 | Port into Publishing with KMS-encrypted dynamic token envelope | Token lifecycle must stay with delivery authority |
| Local LM Studio/Qwen | Retain as local development adapter | AWS must not depend on workstation/LAN |
| Hosted model providers | Port through model gateway; Bedrock preferred AWS adapter | Central policy/DLP/budget |
| Kafka/RabbitMQ | Replace target integration path with EventBridge/SQS | No measured MSK need; current Node remains unchanged until cutover |
| Redis/Elasticsearch projections | Do not port initially; rebuildable DynamoDB read model | Add only after measured query need |
| Business Intelligence MCP | Retain in Node/local read-only adapter or rebuild against read API later | No need for MCP in Lambda core |
| Editorial/Pipeline MCP STDIO | Retain as local operator adapters invoking versioned APIs | Preserves governed workflows without cloud MCP runtime |
| Stateful Streamable HTTP MCP | Companion App Runner/Fargate decision; deferred | Sessions/sampling/progress do not fit stateless Lambda path |
| Scraper improvement proposals | Port proposal-only model task; no implementation/deploy authority | Keeps AI advisory |
| Browser scraping | Isolated Fargate adapter if feed/API/HTTP path fails | Lambda package/duration/reliability boundary |
| EPDK read facade | First read-only pilot through strict ACL | Low-risk parity and security evidence |
| Pipeline scheduler | EventBridge Scheduler plus Workflow process manager | Durable accepted commands and explicit state |
| CPO `/pipeline/tenants/run` and CPO `tenantId` | Time-bounded alias; translate to CPO source batch / `CpoExecutionShardId` | It is current worker partitioning, not a SaaS tenant or membership |

The current [API catalogue](../current-platform/API_CATALOGUE.md) seeds a generated
route-to-operation migration matrix in Phase 0. Every route receives one of:
`port`, `edge-alias`, `retain`, `companion`, `defer`, or `retire`; omission is not
a disposition.

## 13. Collection-to-target migration map

The detailed map is generated from the authoritative collection inventory before
cutover. The context-level baseline is:

Every tenant-owned current record is assigned the approved canonical legacy
`TenantId`; truly shared licensed/reference facts receive explicit
`PlatformScope`. Missing or ambiguous ownership is quarantined, not defaulted at
runtime. The offline migrator alone may apply the versioned legacy-tenant rule.

| Current MongoDB family | Target owner/store | Migration/reconciliation unit |
| --- | --- | --- |
| `sources`, raw items, source-worker receipts | Acquisition DynamoDB + raw S3 | policy versions, source IDs, raw hashes, acquisition terminal states |
| `articles` and editorial evidence | Content DynamoDB + content S3 | article ID/revision/hash/status/source reference |
| `dedup_*` | Dedup DynamoDB | run policy/version, cluster identity/membership hashes |
| `daily_posts`, `posted_news`, X approval/OAuth state | Publishing DynamoDB with KMS envelope + DATA-19 | content/approval hash, delivery ID/status/provider ID/token version plus per-PublisherConnection safety-sequence high-water/next value, unresolved Q-10/Q-30/Q-31 IDs/receipts, effect leases/uncertain outcomes, semantic idempotency and DATA-19 checkpoints |
| `newsletter_documents` | Newsletter DynamoDB + S3 | document/version/item revision/approval hashes |
| `cpo_*` | CPO platform-reference and tenant-overlay DynamoDB/S3 families | Translate legacy CPO `tenantId` to `CpoExecutionShardId`; reconcile operator/license IDs, scope, money/currency, observed time and source hash |
| `catalog_*` | Catalog DynamoDB + evidence S3 | import/product identity, activation and rollback evidence |
| `pipeline_runs`, pipeline command/audit state | Workflow DynamoDB | workflow run/stage/command IDs and terminal outcomes |
| outbox/dead-letter/replay collections | Context outbox/inbox plus AWS queues/audit export | event ID/schema/aggregate version/delivery/replay outcome |
| read/search/cache projections | Rebuildable target read-model table | source event/revision and projection version |

Per-context migration is: snapshot → transform with versioned code → write to an
isolated target → replay legacy deltas → shadow reads → freeze the single writer
briefly → drain/reconcile → switch authority → retain rollback delta/export →
close the rollback window. A transformation report records counts, hashes,
references, rejects, `TenantId`/`PlatformScope` coverage, authority/placement
epoch, versions, timings, and approvers. Migration and rollback fence one tenant
and context cohort at a time. A fact qualifies its producer authority epoch; a
target command qualifies its target context epoch. No two cells accept the same
tenant placement epoch.

Publishing/effect cutover adds a signed per-connection
`PublisherEffectHandoffManifest`. Before Go enablement, both old Node producer
and continuation identities/routes are fenced. Each visible, in-flight or DLQ
Q-10/Q-30/Q-31 item receives a durable source disposition keyed by stable ID;
transfer is at least once through a source outbox and target conditional inbox/
import claim, duplicates are semantic no-ops, and source deletion/permanent epoch
fence follows durable target acknowledgement. Every accepted lease or uncertain
provider outcome is reconciled. The manifest proves zero unresolved source items
and binds signed counts/hash/high-water plus source/target
authority epochs, canonical PublisherConnection safety-sequence high-water and
next value, semantic idempotency IDs, provider result IDs, unresolved receipt
disposition, DATA-19-compatible checkpoint hash/count and credential-envelope
version. Go imports/condition-checks that state before either new identity is
enabled. A delayed old receipt/result with the old authority epoch is
quarantined, never allowed to advance the new sequence or repeat an effect.
Rollback performs the same at-least-once/idempotent signed handoff in reverse
after fencing both Go identities; it never resets sequence/idempotency. Crash tests cover every
freeze, inventory, drain/transfer, reconcile, import, epoch-switch and role-
enable boundary.

## 14. Contract compatibility and evolution

- HTTP contracts use explicit operation IDs and semantic compatibility tests.
- Event/command major versions appear in names. Additive compatible changes keep
  the major version; breaking semantics use a new contract and overlap window.
- Persisted item versions have deterministic migrators and golden fixtures.
- Producers deploy before consumers only when old consumers tolerate the new
  additive schema. Breaking changes use expand/migrate/contract.
- A Lambda rollback is permitted only while the older binary can read the active
  item/event versions.
- The legacy Node envelope translator is temporary, observable, and removed only
  after all required replay windows expire.

## 15. Domain verification gates

- Table-driven aggregate transition/invariant tests with deterministic clock and
  IDs.
- Property/fuzz tests for URLs, Unicode, X length, money, state machines, event
  decoding, and pagination tokens.
- Architecture/import fitness checks and cross-context IAM negative tests.
- Event transport tests prove every application dispatcher names the exact
  custom bus and uses `ForAllValues:StringEquals` for its context source/detail-
  type sets; a mixed allowed/foreign PutEvents batch and default-bus omission
  fail. Direct SQS producer classes cannot cross Q-26 candidate,
  deadline or service-verdict lanes, and queue-ARN/schema mismatch fails before
  body deserialization.
- Paired Tenant A/Tenant B/platform-scope property and fuzz tests proving no
  cross-scope API, repository, GSI, object, cache, event, WebSocket, model,
  credential, audit, usage, or response access.
- Contract compatibility tests for every API, command, event, persisted item,
  UI serializer, and legacy envelope translation.
- Duplicate, out-of-order, stale-version, crash-before-ack, crash-after-effect,
  and replay tests proving one authoritative effect.
- Migration fixtures proving counts, hashes, references, rejects, freeze, switch,
  scope coverage, authority/placement epochs, tenant-safe restore, pool-to-silo
  switch, and rollback behavior.
- Skew tests proving one noisy tenant cannot consume quiet-tenant latency,
  queue-dwell, provider, concurrency or spend budgets; suspension/offboarding,
  erasure-ledger and isolated tenant restore drills.
- Model output cannot directly invoke an aggregate mutation; publication tests
  prove no model call occurs after approval.
