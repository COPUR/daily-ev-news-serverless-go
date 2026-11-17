# Duplicate resolution: operator surface

Status: Proposed

Last reviewed: 2026-09-24

Everything in this document is derived from code written under the owner's
pre-G0 implementation exception (`docs/gates/G0.md`: `Status: Not held`,
`Implementation exception: Granted`, ADR-0021). It is not gate evidence, it
describes no deployed or live surface, and it cedes no binding from the
Node.js/MongoDB platform (P-02, P-03). It follows ADR-0033 decision 3: the
surface is read off the code, a verb, state, role or code absent from the code
is absent here, and the document is what the §8.3 SPA would be built from, not
a substitute for it. ADR-0033 and ADR-0024 are both `Proposed`; nothing here
marks either accepted.

Pipeline position: DEDUPLICATE. Context: `internal/dedup`. The context's
inbound HTTP adapter exists at `internal/dedup/adapters/inbound`
(`handler.go`, `problem.go`, `response.go`, with `TestTenantIsolation*`
fixtures through the routes); no `cmd/` deployable composes it. The local
console at `test/localconsole` admits through Tenant Management's real use
case over its in-memory store; a stage for this context mounts the adapter's
`Routes()` when it is added.

## 1. Purpose

Duplicate resolution decides, deterministically, which of a tenant's articles
are the same story told twice, and which one is the one to use. An operator
touches it in three ways and no more: a pass is started and read back; the
decisions a pass recorded are read; and the questions a model has left open
are answered by a person. The last is the reason the context exists as a
separate thing (ADR-0024 decision 4; P-23; AI-005): a model may propose a
merge, and only a named human may answer.

This document records which of those journeys have an aggregate and a use case
behind them, which have a route to cite, which are harness-only, and what has
no code at all. It does not report a percentage.

## 2. Authoritative sources

Code (read before the prose; the documents are Proposed, the code is what a
browser receives):

- `internal/dedup/domain/run.go` — `DedupRun`, the `runTransitions` table, `AcceptRun`, `Start`, `Complete`, `Fail`, `MaxCandidatesPerRun`.
- `internal/dedup/domain/proposal.go` — `MergeProposal`, the `decide` guard, `Confirm`, `Reject`, `AsCluster`.
- `internal/dedup/domain/cluster.go` — `DuplicateCluster` (no state machine),
  `MinimumClusterSize`, `requireTenantScope`.
- `internal/dedup/domain/candidate.go` — `ArticleRef`, `Threshold` (0..16 bits,
  default 3), `sortCandidates` (the primary rule).
- `internal/dedup/domain/errors.go` — the domain register (fifteen codes).
- `internal/dedup/application/errors.go` — the application register (eight codes).
- `internal/dedup/application/service.go` — grants, `scopeFor`, the seven use cases (`GetCluster` added), `translate`.
- `internal/dedup/application/commands.go`, `ports.go` — command and result shapes.
- `internal/dedup/adapters/outbound/memory.go`, `keys.go` — not-found and
  conflict behaviour, cursor shape, the member reservation row.
- `internal/dedup/adapters/inbound/handler.go` — `Routes()`, the request
  bodies, the bounded decoder and its `allowEmpty` rule.
- `internal/dedup/adapters/inbound/problem.go` — the closed refusal set, the
  `resource` a route names for a not-found or a collision, and `statusFor`.
- `internal/platform/httpjson` — the bounded strict decoder (whose
  `ErrBodyEmpty` is what `allowEmpty` accepts), the response headers, the
  logged-cause rendering (`causeFor` in `problem.go` names this context's
  typed errors) and the page-limit parser every adapter shares.
- `internal/dedup/adapters/inbound/response.go` — the wire types.
- `internal/dedup/adapters/inbound/tenant_isolation_test.go` — the paired
  fixtures through the routes.
- `internal/dedup/adapters/inbound/article.go` — the EVT-CNT-001 projector,
  which is not a route.
- `internal/platform/httpauth/tenant.go` — `TenantContextFor`, the 401/403 collapse.
- `internal/content/adapters/inbound/{handler.go,problem.go,response.go}` —
  the route-shape and refusal-set precedent every context's adapter follows
  (ADR-0033 decision 2).
- `test/localconsole/{console.go,stages.go,admission.go,stage_session.go,stage_review.go}`
  — the harness the screens below are specified for.

Tests that make the claims below checkable: `domain/run_test.go`
`TestTheRunStateTableIsTheSpecification` (all sixteen ordered pairs),
`domain/proposal_test.go` `TestAModelMayProposeButNeverDecide`,
`adapters/outbound/slice_test.go` `TestEachUseCaseRequiresItsOwnGrant`,
`adapters/outbound/proposal_test.go`.

Documents: `docs/adr/ADR-0024-duplicate-resolution-context.md`,
`docs/adr/ADR-0033-operator-surfaces-and-the-local-console.md`,
`docs/adr/ADR-0022-content-editorial-vertical-slice.md` (decision 3, route shape),
`docs/aws-serverless/DOMAIN_AND_INTEGRATION_ARCHITECTURE.md` §5 (CMD-DED-001), §6 (no dedup operation row), §7 (EVT-DED-001), §12,
`docs/current-platform/ROUTE_TO_OPERATION_DISPOSITION.md` §5.3,
`docs/aws-serverless/TENANT_ACCESS_IMPLEMENTATION_PLAN.md` §3.3
and the grant register, `docs/api/API_CATALOGUE.md`,
`docs/aws-serverless/BILL_OF_MATERIALS.md` (FN-API-01, FN-WRK-05, Q-04),
`docs/NAMING_AND_GUARDRAILS.md` (`drn_`, `dcl_` grammar), `docs/gates/G0.md`.

Requirements and principles cited: TEN-002, UX-001, UX-002, AI-005, DDD-003;
P-03, P-07, P-14, P-21, P-23.

### 2.1 Divergences from the earlier design

This document was first derived at an earlier commit, before the adapter
existed. Re-derived against this branch, the following changed:

- `internal/dedup/adapters/inbound/handler.go` and `problem.go` now exist.
  The seven routes, their statuses and the fourteen codes below were checked
  against them and match the earlier design. Two decoder details are the
  adapter's, not the design's: the start and the two answer routes accept an
  absent body (`allowEmpty`), because every field of theirs is optional, while
  a truncated or malformed body is still refused; and a not-found or a
  collision is named by the route's `resource`, so the answer routes report
  `proposal_not_found` and the start route `run_already_exists` without
  parsing the use case's detail text.
- `invalid_member` is answered on the create route for a domain
  `ErrInvalidMember` even when the application wrapped it as a refusal; on
  the answer routes the same domain code can only mean a corrupt stored row
  and stays under `refused`.
- The console no longer refuses everything through a placeholder admission
  source. `test/localconsole/admission.go` seeds Tenant Management's
  in-memory store and answers admission through its real use case, one
  source per bounded context, and `dedup` is among the contexts it seeds
  authority for. The Dedup stage itself is not mounted yet, so the screens
  below remain a specification.

## 3. Actors

Grants are stated by Tenant Management on the admission decision; this context
declares three and uses no other (`service.go`). The 403 is flat by
design (`scopeFor` comment): a missing grant is refused exactly
like a failed admission so a caller cannot learn its own membership by
comparing errors. Capability-shaped UI therefore comes from the membership
projection the session already holds, never from a refusal.

| Actor | What the platform can prove | What they reach |
| --- | --- | --- |
| Pipeline reader | Membership carrying `pipeline:read` (`GrantRead`, `service.go`; register `TENANT_ACCESS_IMPLEMENTATION_PLAN.md`) | `dedup.runs.get`, `dedup.clusters.list`, `dedup.proposals.list` on HTTP routes, plus `GetCluster` in `application`. No verbs: a read-only membership sees the record and nothing that would fail. |
| Pipeline operator | Membership carrying `pipeline:run` (`GrantRun`, `service.go`: "machine work: neither decides anything a person has to stand behind") | `dedup.runs.start` (Start a pass), `dedup.proposals.propose` (the harness stand-in for the model gateway). Not the reads: a run-only membership is refused on `ListClusters` (`slice_test.go`), so the POST body is its only view of the pass it started. |
| Editor | Membership carrying `editorial:review` (`GrantReview`, `service.go`: "a merge changes what readers see, so it is an editorial act"). The actor recorded is `tctx.Subject` (`commands.go`; ADR-0024 decision 5). | Confirm or reject a proposal in `OPEN`. To see one it also needs `pipeline:read` (`ListProposals`, `service.go`); whether one membership carries both is Tenant Management's register, not this code. |
| Chief editor | Nothing distinguishes them in code. A narrower grant is a WP-0.3 proposal with a named owner; G0 evidence row 5 is `No` (`G0.md`). | Same as Editor. |
| Tenant admin | `tenant:memberships:admin` (Tenant Management) | Nothing here. |
| Platform operator | `PlatformScope`. Refused at `scopeFor` (`service.go`: "duplicate decisions are tenant-owned; a platform context cannot act here") and by `requireTenantScope` (`cluster.go`). | Nothing. The platform-administration route of DIA §6 is not built; no acting-tenant banner is drawn against code that does not exist. |
| System service | `IsSystem`: no membership, so no grants; `scopeFor` skips the grant check and confines it to the admitted scope (`service.go`). Wider in code than intent: P-07 allowlists a system principal to one command family, and that is not implemented here. | Today every read, `RunDedup` and `ProposeMerge`. Never an answer: `AnswerProposal` refuses it with `model_may_not_decide` (`service.go`; `proposal_test.go`). |
| Model | Not a principal. Reaches `ProposeMerge` only through a `pipeline:run` or system context; its name is mandatory on the proposal (`proposal.go`). P-23, AI-005. | A proposal, rendered beside the decision and never as one. Never an answer, never a cluster, never published (ADR-0024 decision 8). |
| Reader | Not modelled in the target. | Nothing; no screens. |

## 4. The state machine is the interface

### DedupRun — `internal/dedup/domain/run.go`

```go
var runTransitions = map[RunState]map[RunState]struct{}{
	StateAccepted:   {StateClustering: {}, StateFailed: {}},
	StateClustering: {StateCompleted: {}, StateFailed: {}},
	// Both terminal. A pass is immutable evidence once it ends; another attempt
	// is another pass with its own identity and its own recorded threshold.
	StateCompleted: {},
	StateFailed:    {},
}
```

| from \ to | ACCEPTED | CLUSTERING | COMPLETED | FAILED |
| --- | --- | --- | --- | --- |
| ACCEPTED | — | `Start(candidateCount)` (run.go) | — | `Fail(reason)` (run.go) |
| CLUSTERING | — | — | `Complete(clusters)` (run.go) | `Fail(reason)` (run.go) |
| COMPLETED | — | — | — | — |
| FAILED | — | — | — | — |

Four legal pairs of sixteen, every self-transition absent, tested over all
sixteen in `run_test.go`. What it means for a screen:

- **No run transition is an operator verb.** `Start`, `Complete` and `Fail` all
  happen inside `RunDedup` in one call (`service.go`); no use case
  exposes any of them. The operator's only run command is the constructor,
  `AcceptRun` (run.go) — Start a pass — and it is always a new identity.
- **`COMPLETED` and `FAILED` are terminal.** No resume, no re-run of the same
  pass; do not draw one. `Fail` clears clusters and duplicates (run.go):
  a failed pass decided nothing, and the screen says so.
- **A repeated command is refused, not absorbed.** Every illegal pair is
  `CodeIllegalTransition`, which `translate` maps to `dedup_version_conflict`
  (`service.go`), so on the wire a stale retry is `version_conflict`.
- **`ACCEPTED` and `CLUSTERING` are real states a reader can meet** only if a
  pass stopped without a terminal record (`service.go`); the detail
  screen renders them and says the pass cannot be resumed.
- The run records the threshold it was admitted under, never the current
  policy (run.go); the screen shows that number as the run's, not as a
  setting.

### MergeProposal — `internal/dedup/domain/proposal.go`

There is no map named `transitions`; the guard is `decide`:

```go
func (p *MergeProposal) decide(to ProposalState, actor string, now time.Time) error {
	if p.state != ProposalOpen {
		return newError(CodeIllegalTransition,
			"the proposal was already answered; a second answer is refused rather than overwriting the first")
	}
	...
}
```

| from \ to | OPEN | CONFIRMED | REJECTED |
| --- | --- | --- | --- |
| OPEN | — | `Confirm(actor)` (proposal.go) | `Reject(actor)` (proposal.go) |
| CONFIRMED | — | — | — |
| REJECTED | — | — | — |

- Both answers require a non-empty actor (`CodeModelMayNotDecide`,
  proposal.go); the application supplies `tctx.Subject` and
  refuses a system principal before the aggregate is loaded (`service.go`).
- There is no version field. Concurrency is state-based: the store refuses a
  `Save` when the stored row is not `OPEN` (`memory.go`), so two
  editors answering at once produce `version_conflict`, never a silent overwrite.
- **A confirmation records an answer, not a merge.** `AsCluster`
  (proposal.go) is the only path from a confirmed proposal to a cluster and
  it has no caller outside tests; `AnswerProposal` saves the answer and stops
  (`service.go`). The Confirm copy must not say "merged".

### DuplicateCluster — `internal/dedup/domain/cluster.go`

No state machine. An immutable recorded decision: scope, `dcl_` id, primary,
members (at least two, `MinimumClusterSize`), `decidedAt`. The primary
is the oldest member, ties by lowest article id then lowest revision
(`candidate.go`) — a stated rule, not a per-cluster choice. `Members`
returns a copy; a reader cannot add to a decision. The list and
detail screens carry no state column and no verbs.

### Three state axes, all real

A DedupRun's `COMPLETED` is not the article's editorial state
(`internal/content/domain/state.go`) and not the Workflow pipeline run's state
(DIA §4 "Pipeline run"; ADR-0027). A "Status" column that mixes them recreates
the ambiguity ADR-0022 was written to end; every state on these screens is
labelled with the aggregate it belongs to.

## 5. Routes

Tenant-owned routes are under `/v1/tenants/{tenantId}/...` (ADR-0022 decision
3; ADR-0033 decision 2). `{tenantId}` is an assertion checked against the
admitted context by `tctx.AssertTenant` (`service.go`;
`sharedkernel/tenantcontext.go`) and can only reject; it never selects the
tenant (P-07, TEN-002). Bodies are bounded, strict JSON with unknown fields
refused (`decode` in `handler.go`); the start and the two answer routes also
accept no body at all, since every field of theirs is optional. Every success
and refusal carries `Cache-Control: no-store` (`write` in `problem.go`).

| Operation | Method and path | Use case | Grant | Success | Request | Response | Refusals | BOM row |
| --- | --- | --- | --- | --- | --- | --- | --- | --- |
| `dedup.runs.start` | `POST /v1/tenants/{tenantId}/dedup-runs` | `RunDedup` (service.go) | `pipeline:run` | `201` with the run (see note) | `runId`? (`drn_`, idempotency identity), `thresholdBits`? (`*int` 0..16, absent = 3), `candidateLimit`? (≤0 or >500 = 200). No `expectedVersion`, no `actorId`. | `runId`, `state`, `thresholdBits`, `candidateCount`, `clusterCount`, `duplicateCount` | `unauthenticated`, `not_admitted`, `invalid_request_body`, `invalid_request`, `invalid_threshold`, `run_already_exists`, `version_conflict`, `refused`, `internal_error` | harness-only |
| `dedup.runs.get` | `GET /v1/tenants/{tenantId}/dedup-runs/{runId}` | `GetRun` (service.go) | `pipeline:read` | `200` | path `runId` | as above | `unauthenticated`, `not_admitted`, `invalid_request`, `run_not_found`, `version_conflict`, `refused`, `internal_error` | FN-API-01 `query-api` (target operation) |
| `dedup.clusters.list` | `GET /v1/tenants/{tenantId}/clusters?limit&cursor` | `ListClusters` (service.go) | `pipeline:read` | `200` | `limit` (25/100 clamp), `cursor` (verbatim) | `items[]{clusterId, primaryId, memberIds[], size}`, `nextCursor` | `unauthenticated`, `not_admitted`, `refused`, `internal_error` | FN-API-01 `query-api` (target operation) |
| `dedup.proposals.list` | `GET /v1/tenants/{tenantId}/merge-proposals?limit&cursor` | `ListProposals` (service.go) | `pipeline:read` | `200` | `limit`, `cursor` | `items[]{proposalId, leftId, rightId, model, rationale, state, decidedBy}`, `nextCursor` | `unauthenticated`, `not_admitted`, `refused`, `internal_error` | harness-only |
| `dedup.proposals.propose` | `POST /v1/tenants/{tenantId}/merge-proposals` | `ProposeMerge` (service.go) | `pipeline:run` | `201` | `proposalId`? (`dcl_`), `leftId`, `leftRevision`, `rightId`, `rightRevision`, `model` (mandatory), `rationale` | `proposalId`, `leftId`, `rightId`, `model`, `rationale`, `state`, `decidedBy` | `unauthenticated`, `not_admitted`, `invalid_request_body`, `invalid_request`, `invalid_member`, `model_may_not_decide`, `proposal_already_exists`, `refused`, `internal_error` | harness-only |
| `dedup.proposals.confirm` | `POST /v1/tenants/{tenantId}/merge-proposals/{proposalId}/confirmation` | `AnswerProposal{Confirm: true}` (service.go) | `editorial:review` | `200` | empty body | as propose, `state: CONFIRMED`, `decidedBy` = admitted subject | `unauthenticated`, `not_admitted`, `model_may_not_decide`, `invalid_request_body`, `invalid_request`, `proposal_not_found`, `version_conflict`, `refused`, `internal_error` | harness-only |
| `dedup.proposals.reject` | `POST /v1/tenants/{tenantId}/merge-proposals/{proposalId}/rejection` | `AnswerProposal{Confirm: false}` (service.go) | `editorial:review` | `200` | empty body | as propose, `state: REJECTED` | as confirm | harness-only |

Notes on the table:

- **Why `201` and not `202` for the start.** The task and the target contract
  say CMD-DED-001 answers `202` and the outcome arrives as EVT-DED-001
  (disposition; DIA §5; P-21, UX-001). The Go use case does
  not do that: it runs accept → load candidates → start → cluster → save →
  complete in one call and returns terminal state (`service.go`). A
  `202` over a body that already says `COMPLETED` would misdescribe the code;
  `201` says a run now exists and the body is its state. The `202` shape needs
  a `dedup.run.requested.v1` contract type, a queue adapter and the
  FN-WRK-05 worker, none of which exist in Go. The divergence is reported here,
  not resolved.
- **A FAILED pass is answered as `refused`.** `abandon` returns the `RunResult`
  in `FAILED` together with `dedup_refused` (`service.go`). Following
  Content's `respond` (`problem.go`), the error wins and the body is
  `{code, message}` with no run id. The pass is recorded and readable by id —
  but only if the client named `runId`. That is the idempotency identity the
  disposition already requires of CMD-DED-001; the stage panel mints it as a
  hidden field. Without it, and without `dedup.runs.list` (G-09), a failed pass
  is unreadable.
- **Empty answer bodies are deliberate.** `MergeProposal` has no version, so
  there is no `expectedVersion`; the command has no actor field, so there is no
  `actorId` (`commands.go`). A body that could name its own actor would
  let one person record a decision as another (ADR-0024 decision 5).
- **Two sub-resources, one use case.** `AnswerProposal` takes `Confirm bool`;
  `/confirmation` and `/rejection` follow Content's `/approval` and
  `/rejection` (`handler.go`) so the verb is in the route pattern the
  refusal log records, not hidden in a body boolean.
- **`thresholdBits` must be a pointer on the wire.** `0` is a valid threshold
  (URL equality only) and `HasThreshold` is set only when the field is present
  (`commands.go`; `service.go`).
- **Cursors are not opaque here.** The memory adapter's `nextCursor` is the
  sort key `CLUSTER#<dcl>` or `PROPOSAL#<dcl>` (`memory.go`;
  `keys.go`), plain text, no tenant in it — the tenant is in the partition
  key the service derives from the admitted scope. Pass it back verbatim, never
  render it, drop it on tenant switch.
- **Path family divergence.** DIA §6 has no dedup operation row; the catalogue
  puts `dedup-runs.request` at `POST /v1/dedup-runs` and `clusters.get` at
  `GET /v1/clusters/{clusterId}` (API_CATALOGUE.md). The slice's
  tenant-addressable family differs. That divergence is real for Content too;
  it is reported, not quietly picked.
- **Grant divergence.** For the same operations the disposition and
  catalogue say `news:read`; the catalogue says
  `editorial:admin` for starting a run; `TENANT_ACCESS_IMPLEMENTATION_PLAN.md`
  and the application say `pipeline:read` / `pipeline:run` /
  `editorial:review`. This document uses only what the application declares.

Gaps with no use case behind them (named, not drawn):

- `dedup.runs.list` (G-09): `DedupRunRepository` has no `List` (`ports.go`);
  "latest run" is not answerable.
- `dedup.clusters.get` (G-08): `GetCluster` exists in `application` (`service.go`)
  returning `ClusterView` (id, forming `runId`, primary member, full member
  revisions, `decidedAt`) under `pipeline:read`, with no HTTP route or `cmd/`
  handler wired yet; the cluster detail screen still renders the list item it
  holds (`ClusterSummary`).
- No single-proposal read: same shape as G-08.
- No state filter on `ListProposals`: every state is returned (`memory.go`).

## 6. Refusal set

Closed, in `internal/dedup/adapters/inbound/problem.go`, in the shape of
Content's. The body is `{"code","message"}`; the message is fixed and carries no input, key,
prompt or article body; the cause goes to the log with the tenant as an
attribute. Presentation is keyed on `code`, never on the message string.

| Code | Status | Message | From |
| --- | --- | --- | --- |
| `unauthenticated` | 401 | the request carries no verified principal | `httpauth.TenantContextFor` principal failure (`tenant.go`). The only refusal that means re-authenticate. |
| `not_admitted` | 403 | the principal is not admitted to act on this resource | `httpauth` admission or `NewTenantContext` failure (`tenant.go`, whose own fixed string is "the principal is not admitted to this tenant"); `application.ErrNotAdmitted` from `scopeFor` (unset scope, platform scope, `{tenantId}` mismatch, missing grant on a non-system membership, `service.go`); `sk.ErrScopeMismatch`; `domain.ErrInvalidScope` translated (`service.go`). Flat by design. |
| `run_not_found` | 404 | no such dedup run | `application.ErrNotFound` from `Runs.Load` (`memory.go`). A run that exists for another tenant is indistinguishable. |
| `proposal_not_found` | 404 | no such merge proposal | `application.ErrNotFound` from `Proposals.Load` / `Save` (`memory.go`). |
| `run_already_exists` | 409 | a dedup run with that identifier already exists | `application.ErrAlreadyExists` from `Runs.Create` (`memory.go`). |
| `proposal_already_exists` | 409 | a merge proposal with that identifier already exists | `application.ErrAlreadyExists` from `Proposals.Create` (`memory.go`). |
| `version_conflict` | 409 | the record has changed since it was read; read it again before deciding | `application.ErrVersionConflict` from `Runs.Save` with a stale expected version (`memory.go`) and `Proposals.Save` on a row not `OPEN` (`memory.go`); `domain.ErrIllegalTransition` translated (`service.go`: proposal already answered, run already closed); `domain.ErrVersionConflict` translated (`RehydrateRun` version 0, `run.go`). |
| `invalid_threshold` | 422 | a similarity threshold is 0 to 16 bits | `domain.ErrInvalidThreshold` (`candidate.go`), wrapped as `application.ErrInvalidCommand` (`service.go`) and matched through `Unwrap` before `invalid_request`. A correction beside the field. |
| `invalid_member` | 422 | a proposal names two distinct articles, each by an opaque article id and a revision above zero | `domain.ErrInvalidMember` from `NewArticleRef` (`candidate.go`, wrapped `service.go`) and from `domain.ProposeMerge` when left and right are one article (`proposal.go`, translated to `dedup_refused` with the cause); matched through `Unwrap`. |
| `model_may_not_decide` | 422 | a model may propose a merge; only a named person may answer one, and a proposal names the model that made it | `application.ErrModelMayNotDecide` raised directly for a system principal or empty subject on the answer routes (`service.go`); `domain.ErrModelMayNotDecide` for an empty model on propose (`proposal.go`, translated `service.go`). Not an admission failure: no grant exists that lets a machine answer (ADR-0024 decision 4; application `errors.go`). Content uses 409 for its state-based cause; here nothing moved, so 422. |
| `invalid_request` | 400 | the request is not a valid dedup command | `application.ErrInvalidCommand` for a malformed `drn_`/`dcl_` id (`service.go`); any unrecognised `*domain.Error` (Content precedent `problem.go`). |
| `invalid_request_body` | 400 / 413 | the request body could not be read as this operation's contract | The adapter's bounded strict decoder (Content `handler.go`): malformed JSON, unknown field, second document; over `DefaultMaxBodyBytes` answers 413 with the same code. |
| `refused` | 503 | the request could not be completed; nothing was decided | `application.ErrRefused` from `abandon` (`service.go`: `CANDIDATES_UNREADABLE`, `COMPARE_FAILED`, `STORE_FAILED` — the pass is recorded `FAILED` with that closed `domain.FailureReason`); `translate`'s default for a port failure, an outbound `KeyError`, or an id outside the grammar (`service.go`); domain codes reachable only on rehydration or invalid failure reasons (`ErrClusterTooSmall`, `ErrDuplicateMember`, `ErrNoPrimary`, `ErrUnknownState`, `ErrInvalidFailureReason`, `ErrInvalidId`). |
| `internal_error` | 500 | the request could not be completed | `application.ErrMisconfigured` (`service.go`; unreachable once wired); anything no case recognises. |

What is deliberately absent, and why:

- **`illegal_transition`.** The task template lists it. This context's
  application collapses `CodeIllegalTransition` into `dedup_version_conflict`
  on purpose (`service.go`: "every illegal transition in this context
  means the aggregate moved on since the caller read it"), and no route path
  returns it un-collapsed. Surfacing it would reverse an application decision
  by matching the wrapped cause; that is the context owner's call, not the
  surface's. On these screens a stale second click is `version_conflict`, and
  the copy says "answered by someone else since the page loaded", which is
  what the code means.
- Domain codes with no route path: `CodeInvalidUrl`, `CodeInvalidFingerprint`
  (raised in the projector, not over HTTP), `CodeInvalidTitle` and
  `CodeRunImmutable` (declared, no raise site), `CodeUnknownState`,
  `CodeInvalidFailureReason`, `CodeClusterTooSmall`, `CodeDuplicateMember`,
  `CodeNoPrimary` (rehydration of stored rows or invalid `FailureReason`).
  They fall under `refused`; none gets a wire code of its own because no caller
  can trigger one.
- `refused` at 503 groups a recorded `FAILED` pass, a port failure and
  rehydration corruption under one code. The handler cannot separate them by
  `errors.Is` (one sentinel). Whether that should split is a P-14 contract
  question for the owner. The only retry the console offers is "start another
  pass" — a new identity, never a blind resend (P-21).

## 7. Screens

Screens are specified for the local operator console (ADR-0033 decision 4;
`test/localconsole`), which mounts each context's real `Routes()` and does
not mount this context's yet. They follow `stage_review.go`: verbs are read
from the guard at request time, never from a hand-kept list (`verbsFor`);
every page acts only by issuing a request to a mounted `/v1` route; refusal
copy is keyed on `code` (`console.go`). No script anywhere; the CSP
allows none. Model rationale is rendered by `html/template` as escaped text,
never as HTML (DEVELOPMENT_PLAN §8.3; UX-002).

Tenancy on every screen (TEN-002, P-07): the operator is one verified
membership in one tenant. Switching tenant is obtaining a new context —
`GET /v1/session/memberships` then `POST /v1/session/tenant-selections` in the
target (DIA §6); in the harness the operator page and the Session stage, which
posts the selection route (the memberships list is not mounted) — never a
dropdown that re-filters loaded data and never a URL edit. On switch the console drops every
held run id, cursor, list and open detail. A raw `TenantId` is never rendered
as a name. 401 and 403 are two screen states with two recoveries (pick an
operator; ask Tenant Management) and neither says which check failed.

### Stage panel: Dedup

- **Purpose.** The DEDUPLICATE position in the console's pipeline order. Holds
  the id of the pass this operator last started in this session and renders it
  through `dedup.runs.get`; offers Start a pass; links to the clusters and
  proposals lists. The state shown is the DedupRun's and is labelled as such.
- **Reads.** `dedup.runs.get` for the session-held id. Nothing else: there is no
  run listing (G-09).
- **Commands.** `dedup.runs.start`. Form: `thresholdBits` optional, shown with
  the default 3 and the bound 0..16; `candidateLimit` optional; `runId` minted
  by the page as a hidden idempotency identity so a double submit collides as
  `run_already_exists` and a failed pass can be read back. The operator never
  types an id. Offered whenever the session's membership projection carries
  `pipeline:run`, independent of any run's state: Start is a constructor, and
  another attempt is another pass.
- **Verbs by state (held run).** `ACCEPTED`: none. `CLUSTERING`: none.
  `COMPLETED`: none. `FAILED`: none.
- **Empty state.** "No pass has been started from this console yet. A pass is
  reachable only by the id its start answered with; there is no run listing
  (gap G-09). Start a pass to compare this tenant's candidates under the
  recorded threshold."
- **Conflict state.** "The pass this panel holds moved on under another writer.
  Read it again by its id. Do not resend the start: a resend is a new pass with
  a new identity, never a retry of this one."
- **Refusal copy.** `invalid_threshold`: "The threshold must be 0 to 16 bits.
  The default is 3; a wider one is a calibration decision (ADR-0024 decision
  3), not a bigger number." `run_already_exists`: "A pass with this identity
  was already started. Read it by its id; nothing was started twice."
  `refused`: "The pass stopped without deciding, or the store could not answer.
  If the panel holds the run id, read it: a stopped pass is recorded FAILED
  with its reason. Start another pass if you need a decision; this one cannot
  be resumed." `not_admitted`: "This operator is not admitted to act in this
  tenant right now. Tenant Management decides that; the console cannot say
  which check failed." `unauthenticated`: "No operator is selected, or the
  selection has expired. Pick an operator to continue." `version_conflict`,
  `invalid_request`, `invalid_request_body`, `internal_error`: as the
  console's shared copy.
- **Success copy.** "Pass completed: N candidates, M clusters, D duplicates
  under T bits." Never "accepted" — the route is synchronous and the body is
  terminal state. If the start route ever moves to the `202` shape, this copy
  changes to "pass accepted" and the outcome comes from `dedup.runs.get`
  (UX-001, P-21).

### Run detail

- **Purpose.** One pass by its `drn_` id: state, the threshold it decided
  under, candidate, cluster and duplicate counts. `terminalReason`, timestamps
  and the cluster ids the pass formed are on the aggregate (`run.go`)
  but not on `RunResult` (`ports.go`): the screen cannot show why a
  pass failed or link to its clusters, and says so rather than implying it.
- **Reads.** `dedup.runs.get`.
- **Commands.** None.
- **Verbs by state.** `ACCEPTED`: none. `CLUSTERING`: none. `COMPLETED`: none.
  `FAILED`: none. Every run transition is internal to `RunDedup`; the terminal
  states are immutable evidence.
- **Empty state.** "Counts are zero until the pass ends. A pass still shown as
  ACCEPTED or CLUSTERING after its start has answered stopped without a
  terminal record; it cannot be resumed, and a new pass has its own identity."
- **Conflict state.** "This pass moved on since the page loaded. Reload it.
  Nothing on this page can be resent: a pass has no operator verbs."
- **Refusal copy.** `run_not_found`: "No pass with that id exists in this
  tenant. An id that exists for another tenant looks exactly the same."
  `invalid_request`: "That is not a well-formed run id." `refused`: "The store
  could not answer for this pass. Try the read again later; nothing was
  changed." Others as the shared copy.

### Clusters list

- **Purpose.** The tenant's recorded decisions, one page at a time. Each item
  says which articles are one story and which is the one to use. No state
  column, no verbs: a cluster is an immutable value record. Page size is a
  bounded choice, not a free-text field, because the service
  clamps and `httpjson.PageLimit`'s ceiling is not a size bound.
- **Reads.** `dedup.clusters.list`.
- **Commands.** None.
- **Verbs by state.** No states; no verbs.
- **Empty state.** "No duplicate decisions have been recorded for this tenant.
  A cluster is formed only by a completed pass; start one from the Dedup stage."
- **Conflict state.** Not a state of this screen: a read of an immutable record
  cannot conflict. If `version_conflict` ever appears here, the page is calling
  a route it was not written against.
- **Refusal copy.** `refused`: "The decisions could not be listed. Try again
  later; nothing was changed." Others as the shared copy.

### Cluster detail

- **Purpose.** One decision, rendered from the list item the page already
  holds until a route is wired over `GetCluster` (G-08 has the application use
  case returning `ClusterView` with primary, member revisions, `decidedAt`, and
  forming `runId`, with no HTTP route yet). Shows the primary and states the
  rule that chose it (oldest, then lowest id), the members, and the size;
  `ClusterSummary` does not yet include member revisions, `decidedAt`, or
  `runId`. No verbs: a cluster cannot be edited, split or unmerged; if a
  correction is ever needed that is an ADR, not a button.
- **Reads.** The `dedup.clusters.list` item held by the list page (no HTTP
  route exposes `GetCluster` yet).
- **Commands.** None.
- **Verbs by state.** No states; no verbs.
- **Empty state.** "This cluster is not in the page the list loaded. No HTTP
  route exposes `GetCluster` yet (G-08 route pending); go back to the list and
  reload it."
- **Conflict state.** Not a state of this screen.
- **Refusal copy.** As the clusters list.

### Proposals list

- **Purpose.** The questions a model has put to a person. The listing carries
  every state mixed (no state parameter exists), so "open questions" is a
  client-side filter within the loaded page and a page walk beyond it — the
  screen says so instead of drawing an inbox. Every row names the model that
  proposed it and renders the rationale as escaped text. Verbs on an `OPEN`
  row appear only when the session's membership projection carries
  `editorial:review`; the 403 stays flat. The harness form "Record a model's
  proposal" stands in for the model gateway that is not built and is labelled
  as a stand-in; it requires `pipeline:run` and a model name.
- **Reads.** `dedup.proposals.list`.
- **Commands.** `dedup.proposals.propose` (harness stand-in);
  `dedup.proposals.confirm` and `dedup.proposals.reject` on an `OPEN` row.
- **Verbs by state.** `OPEN`: confirm, reject. `CONFIRMED`: none. `REJECTED`:
  none.
- **Empty state.** "No model has proposed a merge for this tenant. Proposals
  are recorded by the model gateway, which is not built; on this harness the
  form below records one so the answer routes can be exercised."
- **Conflict state.** "A proposal on this page was answered since it loaded.
  The first answer stands — a second answer never overwrites it. Reload to see
  who answered and how."
- **Refusal copy.** `invalid_member`: "A proposal names two different
  articles, each by its opaque id and a revision above zero."
  `model_may_not_decide`: "A proposal names the model that made it; without a
  model name it cannot be recorded. A service principal cannot answer a
  proposal — only a named person can." `proposal_already_exists`: "A proposal
  with this identity already exists. Nothing was recorded twice."
  `version_conflict`: "This proposal was answered since the page loaded. The
  first answer stands; reload to see it." `refused`: "The proposals could not
  be listed or recorded. Try again later; nothing was changed." Others as the
  shared copy.

### Proposal detail

- **Purpose.** One question, rendered from the list item (no single-proposal
  read). Shows the two articles by opaque id, the model (visibly a machine's
  opinion), the rationale as escaped text, the state, and `decidedBy` once
  answered. The page shows the admitted subject as who will be recorded,
  because that is what the code records (`service.go`). Left and right
  revisions are on the aggregate but not on `ProposalSummary`, so the screen
  cannot show which exact revisions the question binds — it says so.
- **Reads.** The `dedup.proposals.list` item held by the list page.
- **Commands.** `dedup.proposals.confirm`, `dedup.proposals.reject`.
- **Verbs by state.** `OPEN`: confirm, reject. `CONFIRMED`: none. `REJECTED`:
  none. An answered proposal shows the answer and who gave it, and no verbs.
- **Success copy.** Confirm: "Confirmed. Your answer is recorded under your
  subject. This records the answer only: shipped code does not form the
  cluster from a confirmation." Reject: "Rejected. Your answer is recorded
  under your subject."
- **Empty state.** "This proposal is not in the page the list loaded. Go back
  to the list and reload it."
- **Conflict state.** "Someone answered this proposal since the page loaded.
  Their answer stands; yours was not recorded. Reload to see who answered and
  how. The page does not resend."
- **Refusal copy.** `model_may_not_decide`: "Only a named person can answer a
  proposal. This session is a service principal or names nobody, so no answer
  can be recorded under it." `proposal_not_found`: "No proposal with that id
  exists in this tenant." `refused`: "The answer could not be recorded. Try
  again after reloading; nothing was changed." Others as the proposals list.

### What has no screen

- A runs list: no use case (G-09).
- An HTTP route for a single cluster or single proposal: `GetCluster` exists in
  `application` with no HTTP route yet; single-proposal read has no use case.
- Unmerge, split, edit a cluster, resume a pass: no transition, no method.
- Any reader, comment or community surface: no context owns it.
- Accessibility: no NFR row exists (the families are AVL, CAP, CMP, CST, DAT,
  DEP, MED, MNT, OBS, REC, SEC, TEN). Not cited; designed to anyway —
  keyboard-reachable verbs, labelled controls, state never encoded by colour
  alone.

## 8. What is harness-only and why

ADR-0033 decision 2: a route no BOM row serves is marked harness-only in the
context's surface document and never presented as a target route. The dedup
context has no `FN-API-*` row of its own; the reads have target operations on
FN-API-01 `query-api` (BILL_OF_MATERIALS.md), the run command is CMD-DED-001
to Q-04 `dedup-run` consumed by FN-WRK-05 `dedup-worker`, and
neither has a `cmd/` deployable — `cmd/` holds `content-editorial-api`
(FN-API-16) only.

- `POST /v1/tenants/{tenantId}/dedup-runs`: synchronous in Go; the target is a
  queued command with `202` and EVT-DED-001, whose contract type, handler and
  queue adapter do not exist; the acceptance route's deployable and grant
  differ across API_CATALOGUE.md (FN-API-03, `editorial:admin`),
  TENANT_ACCESS_IMPLEMENTATION_PLAN.md (FN-API-08, `pipeline:run`) and the
  application (`pipeline:run`).
- `GET /v1/tenants/{tenantId}/merge-proposals`: `proposals.list` is "new" with
  no deployable (TENANT_ACCESS_IMPLEMENTATION_PLAN.md); no DIA §6 row.
- `POST /v1/tenants/{tenantId}/merge-proposals`: the model gateway's act (P-23),
  recorded in-process in the target; no operation id anywhere. On the harness
  it is the only way to put a question in front of an editor.
- `POST .../merge-proposals/{proposalId}/confirmation` and `.../rejection`:
  `proposals.answer` is "new" with no deployable.
- The console's "Record a model's proposal" form and the page-minted `runId`.
- The `ArticleProjector` (`adapters/inbound/article.go`): consumes EVT-CNT-001,
  wired only in `test/pipeline`; not a route, no HTTP/SQS/Lambda adapter.
- The inbound HTTP adapter itself is Proposed (ADR-0024 decision 10 owed it;
  ADR-0033 decision 2 shaped it). Everything above is WP-1.6 harness material
  and G1 candidate evidence, not evidence that any gate passed.

The reads `dedup.runs.get` and `dedup.clusters.list` name FN-API-01 as the row
that serves the operation in the target, with a caveat: that row's stated
content is "read model and prebuilt safe-view objects only", and these routes
read the context's own repository. The projection FN-API-01 would serve does
not exist. The row serves the operation; it does not serve this adapter.

## 9. What this does not decide

Each item below is a decision for a named owner, recorded here so it is not
taken by drawing a screen.

- **`201` versus `202` for starting a pass**, and with it whether `RunDedup`
  becomes a queued CMD-DED-001 with a worker (ADR-0024 backlog WP-5.3). Owner:
  the context owner, by ADR amendment.
- **Whether a confirmation forms the cluster.** `AsCluster` has no application
  caller; `AnswerProposal` records the answer only. The service comment says
  "on a confirmation, the merge"; the code does not do it. Owner: context
  owner. Until decided, the Confirm copy says "answer recorded".
- **Grant naming across four documents** (`news:read`, `editorial:admin`,
  `pipeline:*`). This document uses what the application declares; WP-0.3
  owns the register, and G0 evidence row 5 is `No`.
- **Path family**: `/v1/tenants/{tenantId}/...` (ADR-0022 decision 3) versus
  the catalogue's `/v1/dedup-runs` and `/v1/clusters`. Reported for Content
  too; not picked here.
- **G-08 and G-09**: `dedup.runs.list` (G-09) has no use case. `GetCluster` now
  exists in `internal/dedup/application` (G-08 application read), while exposing
  an HTTP route for it remains separate owner work.
- **Wire shapes missing what the aggregate holds** (P-14, DDD-003):
  `RunResult` without `terminalReason`, timestamps or cluster ids;
  `ProposalSummary` without revisions or timestamps; no state filter on
  proposals. Contract changes for the owner; not inferred from elsewhere.
- **A `FAILED` pass is published on EVT-DED-001, but nothing relays or
  consumes it yet.** `ToIntegrationEvent` (`integration.go`) maps both
  `RunCompleted` and `RunFailed` to `dedup.run.completed.v1`. A failed pass
  carries `outcome: FAILED`, a closed `terminalReason` (`domain.FailureReason`
  on `DedupRun.Fail`: `CANDIDATES_UNREADABLE`, `COMPARE_FAILED`, or
  `STORE_FAILED`, passed by the three `abandon` paths in `service.go` and
  checked by `ToIntegrationEvent`), the threshold it was admitted under, its
  candidate count, and zero cluster and duplicate counts; the run id is the
  idempotency key for either ending (`DedupRunCompletedV1`,
  `contracts/events/payloads.go`, unchanged). Still open: no relay reads this
  context's outbox (`cmd/pipeline-worker` holds the store only), and no
  Content or Workflow consumer reads `outcome`. Both are owner work.
- **Status for `model_may_not_decide`** (422 here; 409 in Content for a
  different, state-based cause) and **for `refused`** (503 grouping retryable
  and non-retryable causes). Owner: context owner.
- **The system principal's breadth.** P-07 allowlists it to one command family;
  `scopeFor` does not narrow it. Not drawn as if narrowed.
- **A chief editor or any narrower grant.** WP-0.3, with a named owner.
- **The threshold default.** 3 bits is a hypothesis until a measured corpus
  replaces it (ADR-0024 decision 3; P-04). The screen shows the default and the
  bound and offers no wider default.
- **Reader, comment and community surfaces.** No context owns them; proposing
  one needs a bounded-context decision and an ADR.
- **The cloud data tier**, unchanged and locked until `docs/gates/G0.md` reads
  `Status: Approved`. Everything above runs over the in-memory adapters.
