# ADR-0015: EventBridge delivery: keys, exact-rule policies and durable failure capture

Status: Proposed

Date: 2026-09-11

## Context

Row 15 of the decision register in `docs/aws-serverless/IMPLEMENTATION_ROADMAP.md`
section 6 is the event-transport decision — "EventBridge delivery: SEC-34 keys,
exact-rule policies, durable Q-32" — needed by WP-2.3 (cell custom bus,
producer-bound rules, target and DLQ encryption, fair queues and work classes,
fan-out planners). ADR-0004 already decided the envelope, the semantic outbox,
the inbox claim, ordering and the authorization path for replay. What it
deliberately did not decide is the wire between a published fact and the
consumer that must see it: which key encrypts the target, how narrow a rule
pattern may be, what a target is allowed to be, and what happens to a fact when
a rule or a target is wrong. This record decides that wire and pairs with
ADR-0004 rather than restating its envelope.

The substance is settled in fragments across
`docs/aws-serverless/BILL_OF_MATERIALS.md` (EVT-01, EVT-02, EVT-03, EVT-08,
EVT-10, SEC-31, SEC-34, Q-10, Q-11, Q-13, Q-20, Q-29, Q-32),
`docs/aws-serverless/SECURITY_RELIABILITY_OPERATIONS.md` sections 5, 9, 12 and
13, `docs/aws-serverless/DOMAIN_AND_INTEGRATION_ARCHITECTURE.md` section 7, and
requirements EVT-001, EVT-002, EVT-004 and SEC-EVT-001. Three things are not
settled anywhere and are decided here: the silent-drop class (EventBridge
accepts a `PutEvents` and delivers nothing when no rule matches, so there is no
target DLQ entry to alarm on), the EVT-01 "archive decision" that the bill of
materials requires per bus without constraining, and route coverage as a
checkable property rather than a review habit. Until this record exists WP-2.3
has no binding key, rule or target shape to build IaC policy against, and
evidence row 6 in `docs/gates/G0.md` stays `Accepted: No`.

## Decision

1. **One customer-managed key per approved environment and data class; no
   AWS-owned or SQS-default key anywhere on the delivery path.** Every
   EventBridge SQS target and every target dead-letter queue names the SEC-34
   customer-managed symmetric key. The key policy grants
   `events.amazonaws.com` only `kms:Decrypt` and `kms:GenerateDataKey`,
   conditioned on the allowlisted source account and rule family; each queue
   policy grants `sqs:SendMessage` only for its exact rule ARN plus
   `aws:SourceAccount`. An omitted key ID, an SQS-managed default or an
   AWS-owned key is an IaC rejection, not a warning. Key rotation and scheduled
   deletion are gated, and Config or drift detection fails the route closed: a
   route that cannot deliver stays failed and alarms, and no fallback queue,
   unencrypted queue or default key is ever substituted (NFR-SEC-004).
2. **Exact source and detail-type per rule; no wildcard subscription.** One
   EVT-02 rule per fact-to-consumer route, naming the exact `source`, the exact
   `detail-type` set and the contract major version, with one named SQS target.
   No prefix, suffix, "anything-but", empty-pattern or catch-all rule exists on
   any workload bus. A new consumer is a new rule, never a widened pattern, and
   a rule is never edited to serve a second consumer.
3. **Matching a rule is routing, not authorization.** EventBridge does not
   authenticate `detail` fields (SEC-31), so the rule-side counterpart to the
   producer binding decided in ADR-0004 clause 5 is this: each route is an
   immutable triple of rule ARN, target queue ARN and one contract major
   version, recorded against the ART-03 registry and checked in clause 7. A
   consumer binds its queue ARN to exactly one triple at cold start and rejects
   the whole batch, before parsing `detail`, if the delivered `source`,
   `detail-type` or major version is not the one its triple names; only then
   does it revalidate producer, bounded context, authority epoch, scope and
   schema against the closed contract. The producer side — exact bus ARN,
   explicit `EventBusName`, `ForAllValues:StringEquals` over the dispatcher's
   fixed source and detail-type sets, workload denial of the default bus
   including the omitted-name fallback — is ADR-0004 clause 5 and BOM SEC-31
   and is not re-decided here.
4. **A workload-bus fact target is a durable queue owned by exactly one
   consumer, never a Lambda function.** Two consumers of the same fact are two
   rules, two queues and two inbox claims (the Q-11 one-queue-per-consumer
   shape). The publication route is the recorded instance of the rule:
   EVT-PUB-001 targets the durable Standard Q-32
   `publication-command-router-input`, and EventBridge never targets Q-10 or
   the FN-EVT-12 router function directly. A Lambda target would make
   EventBridge's own retry the only durability for accepted work, and a shared
   queue would make one consumer's poison record another consumer's outage. The
   single exception is the EVT-10 operational-status rule on the account and
   Region default bus, whose `PlatformScope` status output targets the OBS-08
   incident topic; it carries no business fact and no tenant-scoped work.
5. **Every target has a dead-letter queue, and the DLQ is not a recycle bin.**
   EVT-03 provides one target DLQ per critical target or rule group under the
   same SEC-34 key with its own exact-rule and source-account policy, plus the
   consumer-side redrive DLQ on each queue (Q-32 carries one). DLQ depth above
   zero and redrive failure are alarms with an owner and a runbook (RB-02).
   Operators never edit a payload in place in a DLQ; a redrive returns the
   unchanged message to the same consumer queue and to no other.
6. **Durable failure capture: the outbox record, not the bus, is the authority
   for whether a fact still owes delivery.** A `PutEvents` that no rule matches
   is accepted and delivered nowhere, invoking no target and therefore filling
   no target DLQ; a rule pointing at a deleted or misconfigured target fails
   the same way from the consumer's side. Therefore a successful `PutEvents`
   advances only the dispatcher's own publish record and never marks a fact
   consumed; the context outbox record stays authoritative for the approved
   replay window and is exported to immutable S3 with schema, hashes, counts
   and manifest evidence before table retention expires. A fact stays
   recoverable for as long as its producer-side record does: inside the
   approved replay window from the outbox record, and after it from the
   immutable S3 export, which is the replay source in clause 8. A
   misconfiguration window that outlives both is a loss case, which is why the
   clause 7 route-coverage failure and the clause 5 DLQ-depth alarm must fire
   inside the replay window rather than inside an operator's review habit;
   WP-2.3 records the detection budget against that window before the drain
   fixtures measure it (P-04).
7. **Route coverage is a checked property.** Every registered ART-03 event
   contract resolves to at least one rule, and every rule resolves to a live
   target queue and a live DLQ. A contract with no route and a rule with no
   live target are both build failures, not review findings.
8. **Replay re-publishes persisted bytes through the same exact rule.**
   ADR-0004 clause 9 owns authorization (CMD-EVT-001 `event.replay.requested.v1`
   on the Q-13 replay work class); this record fixes the bytes and the path.
   Replay re-emits the identical persisted outbox record or its S3 export —
   never a reconstructed or edited payload, never an EventBridge archive — into
   the same rule the original fact used, so the consumer's inbox claim
   suppresses the repeated effect. Replay runs in the separate replay work
   class so it cannot starve interactive work, and a replay burst is expected to
   drain within the NFR-CAP-003 design factor, whose numbers are recorded in
   advance and remain Proposed.
9. **The EVT-01 archive decision is constrained, defaults to off, and is never
   the replay authority.** An EventBridge archive, where enabled, is an
   investigation aid only. It is an additional copy that offboarding, export,
   legal hold and erasure would have to enumerate, so a bus carrying
   tenant-scoped facts gets an archive only when its retention is recorded
   against the data class and the copy is registered as a holding before it
   exists (NFR-DAT-006, NFR-TEN-006, P-10). The proposed default for every cell
   workload bus is no archive.
10. **Scope never rides on a rule.** No rule pattern filters on a tenant value,
    no per-tenant rule and no per-tenant bus exist; a rule count that grows with
    the tenant count is a defect. A literal `global`, `public`, `platform` or
    empty scope value in a rule pattern is a forbidden sentinel and a build
    failure (REC-02, P-06). Tenant fan-out from a `PlatformScope` fact is an
    ordinary clause 2 rule whose single target is Q-20
    `platform-fanout-<context>`; the FN-WRK-17 `platform-fanout-planner-<context>`
    consumer then reads the worker-only subscription index and emits bounded
    fair tenant commands. Fan-out is a planner behind a queue, never an
    EventBridge rule set, and a consumer never relabels a platform fact as
    tenant data.
11. **Cross-cell and cross-account facts use named scoped custom-bus routes
    only.** The account and Region default bus is reserved for native AWS
    service delivery, has no cross-account `PutEvents` grant, and carries only
    the two EVT-10 GuardDuty rules: the exact object-result rule, whose sole
    target is that context's Q-29 under a queue and KMS policy naming that one
    rule ARN plus `aws:SourceAccount`; and the operational-status rule, whose
    protection-plan and tag-failure output is `PlatformScope` operational input
    to the OBS-08 incident topic and the security circuit only, never Q-29 and
    never a tenant queue or result.
    Platform-reference replication (EVT-08) is one-way, allowlisted by source
    context, authority epoch and revision, with its own target queue, DLQ, lag
    alarm and rebuild watermark; a replica is never an authority.
12. **Left open, and who closes it.** (a) Target retry attempts, maximum event
    age, DLQ retention and maximum receive count per route are numbers WP-2.3
    records before the poison, redrive and drain fixtures measure them (P-04);
    they are Proposed until then. (b) Archive enablement per bus and its
    retention is decided in WP-2.3 with the data owner against the ADR-0005
    classes. (c) Whether the fan-out planner input needs a separate work class
    per fact family is decided in WP-2.3 from the WP-0.2 distributions. (d) The
    DATA-23 bootstrap-lane question in `docs/gates/G0.md` evidence row 6 is not
    decided here. (e) Bus topology beyond the second cell follows the placement
    decision in ADR-0013; this record fixes only the per-cell shape.

## Consequences

### Positive

- The silent-drop class becomes recoverable for a bounded, stated window: the
  producer-side record outlives a rule or target misconfiguration for as long
  as the replay window and its export retention run, so a route repaired inside
  that window is followed by an audited replay rather than by an apology.
- Encryption, queue policy and rule narrowness become one IaC policy surface
  when WP-2.3 writes the templates, so a widened pattern or a default key fails
  the build instead of passing review.
- One queue per consumer keeps a poison record, a redrive and a consumer outage
  inside one blast radius, and lets each consumer own its own dwell objective
  (NFR-AVL-006).

### Negative and accepted risks

- Rule and queue count grows with contracts times consumers, adding IaC volume,
  account-quota pressure and per-queue cost; the alternative table explains why
  the fan-out rule was refused anyway, and WP-0.2 sizes the count before G0.
- A route that fails closed on key or policy drift is an outage for that route
  by design; recovery depends on the SEC-34 repair runbook and on DLQ retention
  exceeding operational response time, which is the (a) residue above.
- Keeping outbox records and their S3 exports authoritative for the replay
  window extends tenant-owned data that export, legal hold, restore and
  offboarding must enumerate; retention travels with the item under ADR-0003
  and ADR-0005, not independently here.
- Refusing a bus archive by default means an investigation of a delivery
  incident depends on the outbox export rather than on a transport-level
  recording, which is slower for an operator.

### Alternatives considered

| Alternative | Why rejected or deferred |
| --- | --- |
| Let EventBridge invoke the consumer Lambda directly | Makes the bus's own retry the only durability for accepted work, and loses queue-level batching, dwell measurement, fairness and redrive; the publication route refuses it explicitly in Q-32 and Q-10 |
| One broad rule per bus fanning out to many targets | A pattern wide enough to match future facts also matches facts a consumer must not see; it turns routing into implicit authorization and breaks the one-queue-per-consumer blast radius |
| Rule patterns that filter on the tenant value | Creates per-tenant infrastructure, leaks scope into a transport resource and hits rule quotas as tenants grow; scope is an envelope type validated by the consumer (P-06, NFR-TEN-003) |
| The AWS-owned or SQS-managed key on the target queue | Removes the key policy as an enforcement point, makes the `events.amazonaws.com` grant unauditable and is rejected outright by SEC-34 |
| An EventBridge archive with replay as the recovery mechanism | The archive holds transport copies with no transactional relation to the aggregate, cannot be enumerated for erasure, and would become a second, unregistered holding (P-10) |
| Rely on the target DLQ alone as the delivery-failure record | A non-matching or mispointed rule produces no target invocation and therefore no DLQ entry; the durable record must sit on the producer side |
| A fallback queue or a temporary unencrypted target when delivery fails | Substitutes a lower-assurance path exactly when a control has failed; the failure matrix requires the route to stay failed and alarm |

### Affected requirement, NFR and principle IDs

EVT-001, EVT-002, EVT-004, SEC-EVT-001, DATA-001, DATA-002, SEC-PUB-001;
NFR-DAT-002, NFR-DAT-003, NFR-DAT-006, NFR-SEC-003, NFR-SEC-004, NFR-AVL-005,
NFR-AVL-006, NFR-AVL-012, NFR-CAP-003, NFR-OBS-005, NFR-TEN-003, NFR-TEN-006;
P-04, P-06, P-10, P-11, P-13, P-15, P-19, P-25, P-30, P-32; REC-02, REC-18; BOM
`EVT-01`, `EVT-02`, `EVT-03`, `EVT-08`, `EVT-10`, `SEC-31`, `SEC-34`, `Q-10`,
`Q-11`, `Q-13`, `Q-20`, `Q-29`, `Q-32`, `FN-EVT-12`, `FN-WRK-17`, `ART-03`,
`ART-15`,
`ART-19`, `OBS-06`, `OBS-08`, `RB-02`, `RB-03`, `RB-19`.

### Enforcement

- An IaC policy job that rejects, per route: an AWS-owned, SQS-default or
  omitted key on any EventBridge SQS target or target DLQ; a queue policy
  without its exact rule ARN and `aws:SourceAccount`; a wildcard, prefix,
  suffix or empty pattern on `source` or `detail-type`; a Lambda target; a
  target with no DLQ; a tenant value or forbidden sentinel inside a pattern; a
  workload role holding `events:PutEvents` on the default-bus ARN or with
  `EventBusName` omitted. **No IaC tree exists on this branch** and `pr-verify`
  runs one job today, `go-quality`; the job and the templates are WP-2.3
  deliverables and this record states the rule the job must enforce, not a
  check that already runs.
- A route-coverage check over the ART-03 registry proving clause 7 in both
  directions: no registered contract without a rule, no rule without a live
  target and DLQ. **No such check exists yet:** there is no ART-03 registry and
  no `contracts/` tree, and `tools/repocheck` runs exactly five checks today —
  branch name, working-tree hygiene, committed compiled binaries, non-text content and
  the dependency inventory. WP-1.3 builds
  the contract toolchain that registers the schemas and WP-2.3 the rules and the
  check; G2 is the gate at which it becomes evidence.
- Real temporary-credential probes at G2, which are the SEC-34 delivery probe
  named in NFR-SEC-004: a real encrypted target delivery and a forced
  target-DLQ delivery both succeed; a foreign rule ARN attempting
  `SendMessage` and a workload role attempting default-bus `PutEvents` both
  receive `AccessDenied`.
- A fault fixture family per route at G2: poison record with partial batch
  response; a deleted or mispatterned rule proving the fact is recovered from
  the outbox and that the dispatcher record never read as consumed; target-DLQ
  redrive; Q-32 router crash before and after the Q-10 send with stable-ID
  redrive; duplicate, delayed and out-of-order delivery; cross-lane producer
  impersonation; replay of an already-claimed message.
- Paired Tenant A / Tenant B / `PlatformScope` fixtures proving no cross-scope
  route, redrive or replay, and that a mixed-scope batch is rejected. **Exists
  today.** `internal/sharedkernel/tenanttest` supplies the Tenant A / Tenant B /
  Platform triple and `test/tenantisolation` runs it under
  `make test-tenant-isolation`. **To be added by the package that introduces the
  pattern.** The ART-15 corpus and the route, redrive and replay fixtures that
  extend that triple do not exist yet; they are WP-2.3 deliverables due at G2.
- Runtime fitness signals from the alarm catalogue: EventBridge failed
  invocation, target DLQ depth, customer-key or queue-policy drift, and Q-32
  input age and DLQ, each naming its runbook (OBS-06, RB-02, RB-03). **No alarm,
  runbook or alarm catalogue exists in this repository yet** and no AWS account
  or stack emits these signals; they are WP-2.3 deliverables first evidenced at
  G2.
- `python3 scripts/verify_artifacts.py` and `make verify` on every pull
  request, without cloud credentials (P-32).

### Ratified at

G0 ratifies this record as part of evidence row 6 in `docs/gates/G0.md`; it is
reviewed again at G2 for the reliability substrate, where the encrypted rule
targets, DLQs and fault fixtures are the acceptance evidence, and at G6 for the
publication route. Reviewers per `docs/aws-serverless/DEVELOPMENT_PLAN.md`
section 3.3: the architecture owner for the record; the security owner and
platform owner for the IAM, KMS and queue-policy clauses, with policy
simulation and real-credential negatives; the SRE owner and platform owner for
the IaC, alarm and rollback clauses, with change-set review and drift evidence;
the domain architecture owner and every consuming context owner for the
route-per-contract rules, with a compatibility report; the event platform owner
as named owner of NFR-DAT-003 and NFR-AVL-005 and the consumer owners for
NFR-AVL-006. Authoring is not acceptance.

## Related backlog items

WP-2.3 (primary), WP-2.2 (envelope, outbox and inbox recorded in ADR-0004),
WP-2.1 (key grammar and retention recorded in ADR-0003), WP-2.7 (recovery,
reconciliation and the outbox export this record depends on), WP-0.2 (rule,
queue and replay-burst sizing), WP-6.2–6.5 (the EVT-PUB-001 to Q-32 to Q-10
route); G0 evidence row 6; roadmap section 6 register row 15; roadmap risk R-26,
whose `PLAT-002` durable-inbox item in `COPUR/daily-ev-news-agent` is a program
dependency for any route whose consumer is still the Node platform.
