# The six pillars against this platform's own targets

Read the section for the pillar you are reviewing. Each one gives the answer
this platform has already committed to, the requirement IDs that are the
evidence, what to check in a design, and the failure mode that shows up most
often. The claims in `SOLUTION_ARCHITECTURE.md` §11 are the summary; these
are the tests of those claims.

Every pillar has a tenancy overlay. In a pooled cell there is no such thing
as a purely technical pillar question — reliability, performance, cost and
operations all become "for which tenant, and at whose expense".

---

## 1. Operational excellence

**Committed answer:** infrastructure as code, immutable artifacts promoted by
hash, structured JSON telemetry with propagated correlation and causation,
runbooks per alarm, deployment receipts, and governed operator commands that
are attributable, idempotent and confirmed.

**Evidence IDs:** NFR-OBS-001 (log schema), NFR-OBS-002 (correlation and
tracing), NFR-OBS-005 (SLO and alarm completeness), NFR-OBS-007 (incident
response), NFR-OBS-008 (deployment evidence), NFR-OBS-009 (health and
readiness endpoints), NFR-DEP-002 (progressive delivery), NFR-DEP-005
(verification determinism and time), NFR-MNT-006 (documentation parity),
NFR-REC-006 (drill success). Principles P-03, P-21, P-25, P-30.

**Check:**

- Can an operator answer "which tenant is affected" from the telemetry
  without a tenant ID appearing as a metric dimension? Attributes yes,
  dimensions no (NFR-OBS-003).
- Does every alarm name a runbook, and does every runbook step that causes an
  irreversible effect require an idempotency key, a reason and a confirmation?
- Is there a receipt for the deployment as well as for the effect? A rollback
  that cannot be proven to have happened is not a rollback.
- Are the health and readiness routes status-only, with verbose diagnostics
  behind an operations grant?

**Failure mode:** telemetry that is rich about the system and silent about
the tenant. The incident then becomes "the queue is slow" when the true
finding is "one tenant's backfill is consuming the shared concurrency".

---

## 2. Security

**Committed answer:** multi-account separation (ORG-01..ORG-11), OIDC for CI
with no long-lived keys, Cognito-issued business tokens, least privilege per
deployable with permission boundaries, KMS with class-specific keys, secrets
that never travel, WAF at a Regional REST edge, allowlisted bounded egress,
untrusted bytes quarantined and scanned before serving, and AI output treated
as advisory.

**Evidence IDs:** NFR-SEC-001..014 in full, NFR-TEN-001 (cross-tenant
isolation), NFR-TEN-003 (scope everywhere), NFR-TEN-004 (authorization
staleness), NFR-CMP-001..003 (classification, minimization, erasure proof).
Principles P-06, P-07, P-08, P-17, P-19, P-20, P-21, P-22, P-23.

**Check:**

- **Where does authority come from on this path?** The only acceptable answer
  is a verified token plus a Tenant Management admission decision. A header,
  a path segment, a network position, an object key or a model output is at
  most a consistency assertion to be checked against the admitted context.
- Is every denial *proven* rather than asserted (P-19)? A least-privilege
  claim with no policy simulation and no negative test is a claim.
- Do bytes from outside reach a parser before a scan? Scan before serve is
  not negotiable, and it is why quarantine exists.
- Are secrets write-once with no read-back path, including through logs,
  events, URLs and error strings?
- Does anything cache an authorization decision beyond the approved staleness
  window (NFR-TEN-004)?

**Failure mode:** the confused deputy. Something that is not identity —
usually a header or a key name the caller supplied — is allowed to select
whose data is touched. Every occurrence looks locally reasonable.

---

## 3. Reliability

**Committed answer:** one named authority per fact, local transactions with
an outbox in the same commit, at-least-once delivery with idempotent effects,
SQS backpressure and dead-letter queues with replay evidence,
reconciliations, point-in-time recovery, rehearsed restores and canaries.

**Evidence IDs:** NFR-AVL-001..012, NFR-DAT-001 (single authority),
NFR-DAT-002 (atomic intent), NFR-DAT-003 (delivery semantics), NFR-DAT-007
(reconciliation), NFR-REC-001..009, NFR-DEP-003 (rollback time), NFR-DEP-004
(rollback compatibility). Principles P-01, P-15, P-18, P-21, P-28.

**Check:**

- **What happens when the effect succeeded and the acknowledgement did not?**
  This single question finds most reliability defects in this platform,
  because the dangerous operations — publication, provider posts, token
  exchange, erasure — cannot be retried blindly.
- Is the outbox intent committed in the same local transaction as the state
  change, or is there a window where one exists without the other?
- Does the design claim exactly-once anywhere? It is at least once with
  idempotent effects; the phrase "exactly once" is a defect in the document.
- Is there a fence before restore (NFR-REC-007), and does the restore path
  handle one tenant without touching the others?
- Can the previous binary read the item and event versions the new one
  writes? A rollback that cannot is not available when needed.

**Failure mode:** a design that is correct on the happy path and silent about
the crash-after-effect boundary. The test that finds it is the one that kills
the process between the provider call and the receipt.

---

## 4. Performance efficiency

**Committed answer:** Go on `provided.al2023` for `linux/arm64` with static
binaries and `CGO_ENABLED=0`, asynchronous work off the request path,
per-worker sizing, on-demand capacity, and tuning driven by benchmarks whose
thresholds were written down first.

**Evidence IDs:** NFR-CAP-001 (internal budgets below AWS maxima),
NFR-CAP-002 (headroom and quota discipline), NFR-CAP-003 (peak and replay
design factor), NFR-CAP-004 (worker concurrency caps), NFR-CAP-006 (tenant
cardinality per cell), NFR-CAP-007 (data growth and skew), NFR-AVL-002
(query/read latency), NFR-AVL-003 (command acceptance latency), NFR-AVL-009
(cold start), NFR-AVL-011 (read-model freshness). Principles P-04, P-16,
P-24.

**Check:**

- Were the targets recorded before the benchmark (P-04)? A number chosen
  after the results are visible voids the evidence, and no amount of
  re-analysis repairs it.
- Is **skew** measured, not assumed? A mean latency that is fine while one
  tenant's p99 is not is a pooled-system failure, and NFR-TEN-002
  (quiet-tenant impact) is the requirement it breaks.
- Is every access pattern derived from a named query with a fixture and a
  skew estimate before the key or index exists (P-16)?
- Are internal budgets set *below* the AWS maxima, so the system degrades
  against its own limit rather than against a service quota?
- Does anything synchronous do unbounded work — a fan-out, a full scan, an
  upstream fetch on a GET?

**Failure mode:** optimising the aggregate. Pool performance is judged by the
worst-served tenant, not the average, and averages hide exactly the tenant
who is about to complain.

---

## 5. Cost optimization

**Committed answer:** no idle clusters, conditional NAT, provisioned
concurrency, search and cache only on a measured trigger, budgets and
anomaly monitors per account (ORG-10), and cost expressed per outcome rather
than per resource.

**Evidence IDs:** NFR-CST-001 (cost per outcome), NFR-CST-002 (fixed-cost
discipline), NFR-CST-003 (budget alarms), NFR-CST-004 (tenant attribution),
NFR-CST-005 (AI spend bounds), NFR-CAP-002 (headroom and quota discipline).
Principle P-26.

**Check:**

- Is there a **cost per outcome** — per published article, per acquisition
  run, per model task — or only a monthly total? A total tells you nothing
  about which feature to change.
- Does the estimate include the parts people forget: API and WAF requests,
  log ingestion and retention, data transfer, queue and bus operations,
  workflow state transitions, identity, secrets, backup and restore?
- Is per-tenant cost described honestly as an **estimate from a scoped usage
  ledger and an approved allocation policy** (NFR-CST-004)? A pooled resource
  has no true per-tenant cost, and a design that promises one from tags is
  promising something the model cannot produce.
- Are model and provider budgets bounded per tenant and globally, with a
  refusal rather than an overrun (NFR-CST-005)?

**Failure mode:** a cost review that finds savings by removing the thing that
provided isolation — a shared cache, a merged table, one queue for everyone.
Cost gaps in a pooled system turn into isolation gaps more often than into
outages.

---

## 6. Sustainability

**Committed answer:** bounded execution, an Arm baseline, no permanently
unused compute, and retention and right-sizing that were chosen rather than
inherited.

**Evidence IDs:** NFR-CST-002 (fixed-cost discipline), NFR-DAT-006
(retention and deletion), NFR-OBS-004 (observability retention), NFR-MNT-007
(binary budget), NFR-CAP-002 (headroom and quota discipline).

**Check:**

- Is anything running that no request needs — a warm pool sized for a peak
  that has not happened, a NAT gateway for an egress path nobody uses, a
  search cluster with no measured query need?
- Are derived artifacts produced eagerly and never fetched? Media renditions
  are the usual example: most derived formats are never requested, and the
  cheapest optimisation is generating fewer of them rather than generating
  them faster.
- Is retention a decision with an owner and a number, or a default? Log and
  evidence retention is the largest quiet consumer in a system like this.

**Failure mode:** treating sustainability as a separate initiative. Every
finding in this pillar is also a cost finding and usually a performance one;
review it as the same conversation, not as a postscript.

---

## Using the pillar review as gate evidence

Gate evidence is not "we did a review". It is a numbered finding, its target,
its severity and its disposition. The gates that most often consume a review:

| Gate | What a review contributes |
| --- | --- |
| G0 | Thresholds recorded before measurement; capability disposition complete |
| G1 | Analyzer and static-binary evidence; IaC policy |
| G2 | One scoped effect under duplicate and crash; tenant-bound auth |
| G3 | Latency, skew, cost and availability targets met in the cell |
| G7A | Zero cross-tenant object or secret access; no credential values anywhere |
| G9 | SLO and noisy-neighbour soak; isolation, offboarding and selective restore |

A finding with no gate is a finding with no deadline. Give every one of them
a gate, or say explicitly that it is a backlog item outside the gate set.
