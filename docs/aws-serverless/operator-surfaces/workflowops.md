# Workflow operations — operator surface

Status: Proposed

Last reviewed: 2026-09-24

Everything here is derived from Proposed code written under the
ADR-0021 exception, per ADR-0033 decision 3. `docs/gates/G0.md` reads `Status: Not held`. Nothing in this
document is evidence that any gate passed, that any route is deployed, or that
the Node.js/MongoDB platform has ceded authority for any binding (P-02, P-03).

## 1. Purpose

This is the surface document ADR-0033 decision 3 asks for: the Workflow
operations context's operator surface, derived from its code rather than from a
mock. It reproduces the `PipelineRun` transition table, lists the routes the
inbound adapter exposes with their use case, grant, success status and
BOM row, gives the closed refusal set with the domain and application errors
each code maps from, names the actors and what the platform can prove about
them, and specifies one list screen, one detail screen and a stage panel for
the local operator console (`test/localconsole`) with verbs by state.

A verb, state, role or code absent from the code is absent from this surface.
The context's inbound HTTP adapter exists at
`internal/workflowops/adapters/inbound` (`handler.go`, `problem.go`,
`response.go`, with `TestTenantIsolation*` fixtures through the routes); it
has no `cmd/` deployable and no OpenAPI. The local console at
`test/localconsole` admits through Tenant Management's real use case over its
in-memory store; a stage for this context mounts the adapter's `Routes()`
when it is added.

## 2. Authoritative sources

| What | File |
| --- | --- |
| The transition table (the specification) | `internal/workflowops/domain/state.go` |
| The aggregate, its guards and its attempt budget | `internal/workflowops/domain/run.go` |
| The stage order (`ACQUIRE → NORMALIZE → DEDUPLICATE → REVIEW → ASSEMBLE`) | `internal/workflowops/domain/stage.go` |
| Domain error register | `internal/workflowops/domain/errors.go` |
| Use cases, grants, commands, `translate` | `internal/workflowops/application/service.go` |
| Application error register | `internal/workflowops/application/errors.go` |
| Ports and result shapes | `internal/workflowops/application/ports.go` |
| In-memory repository, cursor semantics, optimistic lock | `internal/workflowops/adapters/outbound/memory.go` |
| Sealed page cursors: the key ring port, seal and open (DKP-17) | `internal/platform/cursor/{keyring.go,token.go}`; fixtures in `internal/workflowops/adapters/inbound/cursor_test.go` |
| Routes, request bodies and the bounded decoder | `internal/workflowops/adapters/inbound/handler.go` |
| The closed refusal set and `statusFor` | `internal/workflowops/adapters/inbound/problem.go` |
| Wire types | `internal/workflowops/adapters/inbound/response.go` |
| Isolation fixtures through the routes | `internal/workflowops/adapters/inbound/tenant_isolation_test.go` |
| Route shape, decoder and refusal-set precedent | `internal/content/adapters/inbound/{handler.go,problem.go,response.go}` |
| Transport admission refusals (401/403) | `internal/platform/httpauth/tenant.go` |
| Bounded strict decode, response headers, logged-cause rendering, page limit | `internal/platform/httpjson` (`causeFor` in `problem.go` names this context's typed errors) |
| The console the screens belong to | `test/localconsole/{console.go,stages.go,admission.go,stage_session.go,stage_review.go,templates.go}` |
| Decisions | `docs/adr/ADR-0027-workflow-operations-context.md`, `docs/adr/ADR-0033-operator-surfaces-and-the-local-console.md`, ADR-0022 decision 3 |
| Target operations and dispositions | `docs/aws-serverless/DOMAIN_AND_INTEGRATION_ARCHITECTURE.md` §6, §10; `docs/api/API_CATALOGUE.md`; `docs/current-platform/ROUTE_TO_OPERATION_DISPOSITION.md` §5.8 |

### 2.1 Divergences from the earlier design

This document was first derived at an earlier commit, before the adapter
existed. Re-derived against this branch, the following changed:

- `internal/workflowops/adapters/inbound` now exists. The ten routes, their
  statuses and the nine codes below were checked against `Routes()` and
  `problem.go` and match the earlier design. Two details are the adapter's:
  a body is required on every command, so an absent body is refused as
  `invalid_request_body` rather than read as every field at its zero value;
  and a decoder failure is logged under one of seven fixed causes, never the
  decoder's own text, which would repeat a field name or a character a caller
  wrote. Since SR-2 those causes are `httpjson.Decode`'s typed refusals, which
  generalised this adapter's `decodeCause`.
- The console no longer refuses everything through a placeholder admission
  source, and `session-api` is no longer wholly absent: Tenant Management's
  selection route is mounted by the console's Session stage and returns the
  membership's grants. No console page holds that projection between
  requests, so verbs are still shaped by state only. The Runs stage itself is
  not mounted yet, so the screens below remain a specification.

## 3. Actors

Grants are stated by Tenant Management on the admission decision and never by
the token or the caller (TEN-002, P-07). The application declares three
(`service.go`) and this surface uses no other.

| Actor | What the platform can prove | What they reach |
| --- | --- | --- |
| Pipeline reader | Membership carrying `pipeline:read` (`GrantRead`) | List runs, read a run |
| Pipeline driver | Membership carrying `pipeline:run` (`GrantRun`) | Start a run; begin, complete and fail a stage; fail a run. Not retry, resume or abandon (`slice_test.go`: "a run grant resumed a run" is refused) |
| Recovery operator | Membership carrying `pipeline:recover` (`GrantRecover`) | Retry a stalled stage, resume a run awaiting a person, abandon a run. Not begin a stage (`slice_test.go`). Needs `pipeline:read` too to see the run; which combinations a membership carries is Tenant Management's (`TENANT_ACCESS_IMPLEMENTATION_PLAN.md`) |
| System service | `IsSystem`, no membership, so no grants; `scopeFor` skips the grant check (`service.go`) | Today every command except resume and abandon, which refuse it before scope derivation (`service.go`). **Wider than intent:** a worker may retry a stalled stage and fail a run, although ADR-0027 decision 7 calls retry an operator's decision. Reported, not drawn as narrowed |
| Platform operator | `PlatformScope` | Nothing: "pipeline runs are tenant-owned; a platform context cannot act here" (`service.go`) |
| Tenant admin | `tenant:memberships:admin` | No pipeline aggregate |
| Unverified principal | No verified principal | `401 unauthenticated`; the only refusal that means re-authenticate |
| Reader / community | Not modelled | Nothing; no screens |

The console does not shape verbs by grant: the Session stage shows the grants
a selection returned, but no page holds that projection between requests, so
verbs are shaped by state only and a missing grant is learned as the flat
`403 not_admitted` at the route. That flatness is
deliberate (`scopeFor`'s comment, `service.go`).

## 4. The state machine is the interface

Reproduced from `internal/workflowops/domain/state.go`. A pair
absent from the table is illegal, including every self-transition, so a
repeated command is refused rather than absorbed. `TestTheRunStateTableIsTheSpecification`
and `TestEveryRunCanReachATerminalState` (`run_test.go`) hold it down.

| From | To | Produced by | Route (this surface) | Grant |
| --- | --- | --- | --- | --- |
| ACCEPTED | RUNNING | `Begin` (`run.go`) | `POST .../stage-attempts` (harness-only) | `pipeline:run` |
| ACCEPTED | FAILED | `Fail(reason)` (`run.go`) | `POST .../failure` (harness-only) | `pipeline:run` |
| ACCEPTED | ABANDONED | `Abandon(actor, reason)` (`run.go`) | `POST .../abandonment` | `pipeline:recover` |
| RUNNING | AWAITING_REVIEW | `CompleteStage` when the next stage `NeedsAPerson` (DEDUPLICATE → REVIEW) | `POST .../stage-completions` (harness-only) | `pipeline:run` |
| RUNNING | STALLED | `StageFailed(reason)` with attempts left | `POST .../stage-failures` (harness-only) | `pipeline:run` |
| RUNNING | COMPLETED | `CompleteStage` at ASSEMBLE | `POST .../stage-completions` (harness-only) | `pipeline:run` |
| RUNNING | FAILED | `Fail(reason)`, or `StageFailed` at the fifth attempt (`run.go`) | `POST .../failure` or `.../stage-failures` (harness-only) | `pipeline:run` |
| RUNNING | ABANDONED | `Abandon` | `POST .../abandonment` | `pipeline:recover` |
| STALLED | RUNNING | `Retry` → `Begin` (`run.go`) | `POST .../stage-retries` | `pipeline:recover` |
| STALLED | FAILED | `Fail(reason)` | `POST .../failure` (harness-only) | `pipeline:run` |
| STALLED | ABANDONED | `Abandon` | `POST .../abandonment` | `pipeline:recover` |
| AWAITING_REVIEW | RUNNING | `Resume(actor)` → `Begin` (`run.go`) | `POST .../resumption` | `pipeline:recover`, person only |
| AWAITING_REVIEW | ABANDONED | `Abandon` | `POST .../abandonment` | `pipeline:recover` |
| AWAITING_REVIEW | FAILED | `Fail(reason)` | `POST .../failure` (harness-only) | `pipeline:run` |
| COMPLETED, FAILED, ABANDONED | — | Terminal: "a finished run is evidence; another attempt is another run" | none | — |

Two things the table alone does not say, both in `run.go`:

- **A machine-to-machine advance is a stage move, not a state transition.**
  `CompleteStage` from ACQUIRE, NORMALIZE or REVIEW leaves the state RUNNING and
  advances the stage; `CheckTransition` is bypassed because `to == r.state`, and monotonicity is checked by rank. The
  screens show State and Stage as two columns for this reason.
- **Entering a machine stage is an attempt** whether by `Begin` or by
  `CompleteStage` into it; arriving at REVIEW is not, the attempt starts on
  resume (`TestEnteringAStageCountsAsAnAttemptHoweverTheRunGotThere`).
  `MaxAttemptsPerStage = 5`. The fifth failure fails the run rather
  than leaving it stalled (ADR-0027 decision 4), so a run built through the
  aggregate is never STALLED with a spent budget.

Every mutation carries `expectedVersion`; the version advances on every state
advance (`advance`). A conflict says only that you lost: the
application's message is fixed and the screen must re-read to find what moved.

## 5. Routes

Tenant-owned routes are under `/v1/tenants/{tenantId}/...` (ADR-0022 decision 3,
ADR-0033 decision 2). The `{tenantId}` is an assertion checked against the
admitted context and can only reject (`tctx.AssertTenant`, `service.go`);
it never selects the tenant (P-07). One command, one sub-resource, as in
Content's `Routes`.

Base: `/v1/tenants/{tenantId}/runs`

| Operation | Method and path | Use case | Grant | Success | Request | BOM row |
| --- | --- | --- | --- | --- | --- | --- |
| `runs.start` | `POST /runs` | `StartRun` | `pipeline:run` | `202`; `reused: true` on a key replay (no `runId`, or the run's own), same 202; `409 idempotency_conflict` when the key already names a different run | `idempotencyKey` (required), `runId` (optional, never offered on screen) | FN-API-08 `operations-api` (DIA §6; catalogue) |
| `runs.list` (gap G-41) | `GET /runs?limit&cursor` | `ListRuns` | `pipeline:read` | `200` | `limit` clamped 25/100; `cursor` opaque, sealed and bound to the tenant (DKP-17) | FN-API-01 `query-api` (catalogue, NEW); absent from DIA §6 |
| `runs.get` | `GET /runs/{runId}` | `GetRun` | `pipeline:read` | `200` | — | FN-API-08 (DIA; catalogue) |
| `runs.retry-stage` | `POST /runs/{runId}/stage-retries` | `RetryStage` | `pipeline:recover` | `202` | `expectedVersion` | FN-API-08 (DIA; catalogue; CMD-WFL-002) |
| `runs.resume` (proposed; no operation ID) | `POST /runs/{runId}/resumption` | `ResumeRun` | `pipeline:recover`, person only | `202` | `expectedVersion`; no `actorId` — the actor is the admitted subject (ADR-0027 decision 8) | FN-API-08 by ADR-0027 decision 7; ID allocation owed |
| `runs.abandon` (proposed; no operation ID) | `POST /runs/{runId}/abandonment` | `AbandonRun` | `pipeline:recover`, person only | `200` | `expectedVersion`, `reason` (optional) | FN-API-08 by ADR-0027 decisions 6-8; ID allocation owed |
| harness-only | `POST /runs/{runId}/failure` | `FailRun` | `pipeline:run` | `200` | `expectedVersion`, `reason` (required) | harness-only |
| harness-only | `POST /runs/{runId}/stage-attempts` | `BeginStage` | `pipeline:run` | `202` | `expectedVersion` | harness-only |
| harness-only | `POST /runs/{runId}/stage-completions` | `CompleteStage` | `pipeline:run` | `200` | `expectedVersion` | harness-only |
| harness-only | `POST /runs/{runId}/stage-failures` | `FailStage` | `pipeline:run` | `200` | `expectedVersion`, `reason` (required) | harness-only |

Success status rule: `202` where the command starts an attempt and leaves the
run RUNNING with the stage's work outstanding (`start` per DIA §6; `begin`,
`retry` and `resume`, which are all `Begin`) — a receipt of committed intent
whose outcome arrives as EVT-WFL-001/002 (P-21, UX-001); `200` where the
command's own effect is the whole effect (`complete`, `fail-stage`, `fail`,
`abandon`).

Response shape for every run route, mapped from `application.RunResult`
(`ports.go`) in a wire type of its own (DDD-003, P-14): `runId`,
`idempotencyKey`, `state`, `stage`, `attempts` (at the current stage),
`needsAPerson`, `version`, `reason`, `endedBy`, `reused`. The list returns
`items[]` of `RunSummary` (no `reason`, `endedBy`, `reused`) and `nextCursor`.

Divergences reported, not resolved here:

- **Path family.** DIA §6 and the catalogue convention put tenant-member routes
  at `/v1/runs` with no tenant segment; ADR-0022 decision 3 and ADR-0033
  decision 2 put them at `/v1/tenants/{tenantId}/runs`. The catalogue records
  the same divergence for Media as finding F-1.
- **`runs.retry-stage` body.** The DIA row wants failed stage identity,
  actor, reason and idempotency; the use case takes only `RunId` and
  `ExpectedVersion`, ignores `Reason`, records no actor on retry, and has no
  idempotency key — the version is what makes a repeated retry refuse.
- **Idempotency key placement.** The catalogue carries an `Idempotency-Key`
  header; `StartRunCommand.IdempotencyKey` is a field. The console posts a body
  field, as Content's console posts bodies.
- **`runs.list` filter and owner.** No state filter exists (`PageRequest` is
  `{Limit, Cursor}`); the catalogue lists `state?` and puts the operation on
  `query-api`. The store's own cursor is the runs index sort key,
  `STARTED#<KeyTime>#RUN#<runId>` (DKP-07), and the store accepts only one it
  would render. It never leaves the inbound adapter (NFR-CAP-009; DKP-17):
  `listRuns` seals it with `internal/platform/cursor` into unpadded base64url
  of a version byte, the signing key's id, the inner cursor and an
  HMAC-SHA256 over the version, the key id, the admitted scope, the listing
  name `workflowops.runs.list` and the inner cursor, and opens an incoming
  one under the admitted scope before the use case runs. A forged,
  truncated, non-canonical or garbage cursor, one issued to another tenant or
  for another listing, and one signed by a key the ring has retired are all
  `invalid_request` and never reach the store. The adapter requires a key
  ring (`Options.CursorKeys`); no deployable serves this route today, and the
  console's ring is `CONSOLE_CURSOR_KEY` / `CONSOLE_CURSOR_PREVIOUS_KEYS` or a
  per-process key. Pass the cursor back verbatim, never render or parse it,
  drop it on tenant switch.
- **`expectedVersion` 0.** The application treats 0 as unchecked
  (`service.go`), unlike Content, where 0 is a deterministic conflict.
  Whether the adapter should refuse 0 on run mutations is the context owner's.
  The console always sends the version it read.
- **`events.replay`.** Owed to `operations-api` under `events:replay` (DIA; disposition names CMD-EVT-001). This context declares no such
  grant, no use case and no contract type, and no Event delivery Go package
  exists. There is no route to derive; drawing one would be an invented use
  case.

## 6. Refusal set

Closed, in `internal/workflowops/adapters/inbound/problem.go`, in the shape
of Content's: the body is `{code, message}`,
`Cache-Control: no-store`, the message fixed and free of any input, the cause
in the log with the tenant as an attribute. Presentation is keyed on the code.

| Code | Status | Message | Maps from |
| --- | --- | --- | --- |
| `unauthenticated` | 401 | the request carries no verified principal | `httpauth.TenantContextFor`: no principal (`tenant.go`) |
| `not_admitted` | 403 | the principal is not admitted to act on this resource | `httpauth` Admit / `NewTenantContext` failure (its own fixed message is "the principal is not admitted to this tenant"); `application.ErrNotAdmitted` from `scopeFor` (unset scope, platform scope, tenant mismatch, missing grant), from the system-principal guards on resume/abandon, from `load`'s foreign-scope re-check; `sk.ErrScopeMismatch`; `domain.ErrInvalidScope` via `translate` |
| `run_not_found` | 404 | no such run | `application.ErrNotFound` from Load, from Save when the row is gone, from `StartRun`'s race re-read. A run another tenant owns is the same answer |
| `version_conflict` | 409 | the run has changed since the version this request names | `application.ErrVersionConflict` from `Service.load` (`ExpectedVersion != 0` and differs, `service.go`) and from the adapter's Save (`memory.go`); `domain.ErrVersionConflict` (storage) |
| `illegal_transition` | 409 | the run's state does not allow this operation | `domain.ErrIllegalTransition` (`CheckTransition`; the `CompleteStage`/`StageFailed`/`Retry`/`Resume` guards); `domain.ErrStageNotMonotonic` (defensive). **Ordering rule:** `translate` wraps both as `workflow_version_conflict` (`service.go`) and `Error.Unwrap` exposes the cause, so the adapter matches the domain sentinel *before* `application.ErrVersionConflict`, or every illegal transition reads as a version conflict |
| `idempotency_conflict` | 409 | this idempotency key was already used for a different run; a new run needs a new key | `application.ErrIdempotencyMismatch` (`workflow_idempotency_mismatch`) from `runs.start`: `StartRun`'s `replayOf` (`service.go`), on the key lookup and on the race re-read, when the command names a `runId` other than the run the key already holds in the admitted tenant; `domain.ErrIdempotencyMismatch` via `translate`. The catalogue's code (`API_CATALOGUE.md`, Idempotency row), in this adapter's `{code, message}` shape; the runs path family is still unreconciled (§9). The body and the log name neither run nor the key. Keys are per tenant, so another tenant's use of the same key is never a conflict. The claim also stores the first request's fingerprint (`RequestFingerprint`, DKP-07, DKB-13) as a record of it; the fingerprint does not decide a replay |
| `retry_exhausted` | 409 | the stage has used its attempt budget; end the run | `domain.ErrRetryExhausted` from `Begin` (`run.go`) via begin, retry, resume; wrapped as `workflow_refused` |
| `reason_required` | 422 | failing a stage or a run records why | `domain.ErrInvalidReason` from `StageFailed` and `Fail`; wrapped as `workflow_refused` |
| `invalid_request` | 400 | the request is not a valid pipeline command | `application.ErrInvalidCommand` (idempotency key; supplied run id — read before the key lookup, so a malformed one is refused on a replay too; path run id; a `runs.list` cursor that does not open under the admitted scope and listing: forged, truncated, another tenant's, another listing's, or signed by a retired key, DKP-17); `domain.ErrInvalidId` |
| `invalid_request_body` | 400 / 413 | the request body could not be read as this operation's contract | the bounded strict decoder: an absent body, a truncated one, malformed JSON, a wrong-typed field, an unknown field, a second document; 413 over `DefaultMaxBodyBytes`. Each is logged under a fixed cause (`decodeCause`) |
| `internal_error` | 500 | the request could not be completed | `application.ErrRefused` wrapping a port failure; `application.ErrMisconfigured`; `domain.ErrInvalidActor` (unreachable by a caller — `NewTenantContext` refuses an empty subject, `tenantcontext.go`); `domain.ErrInvalidStage`, `domain.ErrUnknownState` (storage); anything unmatched |

Two-step conflict, as in Content: a stale screen's second click is
`version_conflict` (the version check runs first in `load`); `illegal_transition`
appears only once the client has re-read and sent the current version with a
verb the state forbids. Both are screen states; neither is auto-retried.

Declared and deliberately absent from the wire: `workflow_already_exists`
(consumed by `StartRun`'s race branch, never returned).
`workflow_idempotency_mismatch` is produced by `runs.start` and reaches the
wire as `idempotency_conflict` (above); the only parameter a start carries
besides its key is `runId`, so comparing it is the whole of `run.go`'s "same
key, different parameters is refused" rule. `retry_exhausted` cannot be
produced on a run built only through the aggregate; it is kept because the domain declares it and three routes can
return it from a stored record.

## 7. Screens

Screens belong to the local operator console (`test/localconsole`, ADR-0033
decision 4): stdlib `html/template`, no script, strict CSP, and every page acts
only by issuing a request to a mounted `/v1` route, so what an operator sees is
keyed on the real status and `{code, message}`. The operator picks a subject and
a tenant on the console's operator page; the tenant cookie is "a navigation
choice only: every route re-derives the tenant from admission"
(`operator.go`). Switching operator or tenant drops every list, cursor
and open detail. A raw tenant id is an identifier, never a label.

Verbs come from `domain.ReachableFrom(state)` read at request time and mapped
to routes, the way `verbsFor` in `stage_review.go` reads Content's table; the
console test that proves the review stage's verbs equal the table's is the
pattern this context's stage must repeat. A verb the table forbids is absent,
not disabled. A terminal run gets no verbs at all.

### `runs_list`

- Reads `GET /v1/tenants/{tenantId}/runs?limit=50[&cursor=…]`.
- Columns: run id (opaque, a link), **State**, **Stage**, attempts *n* of 5 at
  the stage, "needs a person" from `needsAPerson`, version. Two axes, two
  columns; never one "Status".
- No state filter exists, so the page shows the tenant's runs in start-time
  order (the runs index, oldest first) with a "more" link carrying the sealed `nextCursor` verbatim. A "waiting for a
  person" view is a filter over fetched pages and the page says so.
- Command: **Start run** (`POST /runs` → 202). The form carries a hidden
  idempotency key minted when the page rendered, so a double submit returns the
  same run with `reused: true`; a re-rendered page mints a new key. No version
  control on the create form.
- Verbs by state: collection → `start_run`; every state → none (rows open the
  detail).
- Empty: "No runs for this tenant. A run exists only once something starts one
  with an idempotency key; nothing is placed here directly."
- Conflict: not applicable; the list names no version.

### `runs_detail`

- Reads `GET /v1/tenants/{tenantId}/runs/{runId}`.
- Shows state, stage, attempts *n* of 5, version, idempotency key, the reason
  (STALLED, FAILED, ABANDONED) and `endedBy` (ABANDONED).
- "What can happen next" offers the recovery decisions (`pipeline:recover`):

| State | Verbs |
| --- | --- |
| ACCEPTED | `abandon_run` |
| RUNNING | `abandon_run` |
| STALLED | `retry_stage`, `abandon_run` |
| AWAITING_REVIEW | `resume_run`, `abandon_run` |
| COMPLETED, FAILED, ABANDONED | none — "Nothing. {STATE} is terminal: a finished run is evidence; another attempt is another run." |

- Every form carries the version the page read as `expectedVersion`. Abandon
  takes an optional reason. Resume and abandon carry no actor field: the
  actor is the admitted subject.
- Conflict (`version_conflict`): "The run moved on since this page was loaded.
  Reload it and decide again against the current version." Keep any typed
  reason; never resubmit with the newer version. After reload the verb may be
  gone — that is the table.
- Refusal copy by code: `unauthenticated` → pick an operator; `not_admitted` →
  "This operator is not admitted to act on runs in this tenant right now.
  Tenant Management decides that; the console cannot say which check failed.";
  `run_not_found` → "No run with that id exists for this tenant. A run another
  tenant owns looks exactly the same."; `illegal_transition` → "The run's
  current state does not allow this action. The page you acted from was stale;
  reload it to see what can happen next."; `retry_exhausted` → "This stage has
  used all five attempts. Retrying is not a plan: end the run, and start
  another if the work still matters."

### `stage_panel` (a section of `runs_detail`, marked harness-only)

- Reads the same run. Draws the five stages from `domain.AllStages` in order,
  marks the current one, shows attempts *n* of `MaxAttemptsPerStage`. For
  AWAITING_REVIEW it says the run rests at REVIEW waiting for a person and that
  arriving there was not an attempt.
- Shows no facts, logs, prompts or content (UX-002): the outbox is not on a
  route and `PendingFacts` is not a port.
- Verbs are the driving commands (`pipeline:run`) a developer steps by hand,
  as `test/pipeline`'s drive loop does from the composition-root position:

| State | Verbs |
| --- | --- |
| ACCEPTED | `begin_stage`, `fail_run` |
| RUNNING | `complete_stage`, `fail_stage` (reason required), `fail_run` (reason required) |
| STALLED | `fail_run` |
| AWAITING_REVIEW | `fail_run` |
| COMPLETED, FAILED, ABANDONED | none — "No stage is in progress. The run ended at {STAGE} as {STATE}." |

- `fail_run` is labelled as an incident record with a reason, distinct from
  abandon, which is a decision (ADR-0027 decision 6).
- Conflict and refusal copy as `runs_detail`, plus `reason_required` → "Failing
  a stage or a run records why. Give a reason so a retry is a decision rather
  than a reflex." and `illegal_transition` → "Only a RUNNING stage can be
  completed or fail; only ACCEPTED, STALLED or AWAITING_REVIEW can begin."

Accessibility has no requirement row (no NFR-ACC exists); design to it anyway:
keyboard-reachable verbs, labelled controls, both themes (the console's CSS
already defines both), and state never encoded by colour alone — seven states
and ten codes make colour the last channel.

## 8. What is harness-only and why

| Route | Use case | Why no BOM row serves it |
| --- | --- | --- |
| `POST /runs/{runId}/stage-attempts` | `BeginStage` | In the target the pipeline starter (Q-01) / Step Functions command adapter (DIA §10) begins a stage; no HTTP operation exists |
| `POST /runs/{runId}/stage-completions` | `CompleteStage` | The machine's report; same |
| `POST /runs/{runId}/stage-failures` | `FailStage` | The machine's report; same |
| `POST /runs/{runId}/failure` | `FailRun` | No target operation names a person failing a run; the table allows it, so the console offers it on the stage panel |

The console itself is harness-only: no BOM ID, never built by
`make build-arm64`, refuses to start under a deployed-runtime marker
(`main.go`, `TestTheConsoleRefusesToStartInADeployedRuntime`), not the
§8.3 dashboard. ADR-0027 decision 10 is why the panel exists: the process
manager "records where a run is, and something still has to do the work"; in
the harness a developer is that something.

## 9. What this does not decide

- Whether the path family is `/v1/tenants/{tenantId}/runs` or `/v1/runs`; the
  contract owner reconciles it as F-1 is to be reconciled for Media.
- Operation IDs for resume and abandon, and whether `FailRun` deserves one; a
  WP-0.1 disposition, allocated from `main`.
- Whether the adapter refuses `expectedVersion` 0, and whether the idempotency
  key travels as a header or a field; ADR-0027's owner.
- Whether a system principal should be able to retry a stalled stage or fail a
  run; ADR-0027 decision 7's wording says an operator, the code says either.
- `runs.list`'s owner (`query-api` per the catalogue, this context per the
  slice) and its missing state filter (gap G-41).
- `events.replay`: no grant, use case or contract type in this context; it
  needs its owner and an ADR before a route exists.
- The idempotency window (the catalogue's 24 h) and the catalogue's
  `(tenantId, subject, operation)` key scope; the Proposed in-memory adapter
  (`memory.go`) keys per tenant with no expiry. `409 idempotency_conflict` for a key naming a different run
  is produced (§6) and is not reopened here.
- How long an idempotency claim is kept. The DATA-08 row records no
  retention for it and ADR-0003 clause 8's TTL list does not name idempotency
  claims; the catalogue's 24-hour window is a client contract. The adapter
  names an `expiresAt` attribute and leaves it unset until the table row
  records the retention and its mechanism (P-04).
- The membership projection a capability-shaped UI needs; the selection route
  returns the grants, but until a page holds them between requests, verbs are
  by state and the 403 stays flat.
- No grant, role or state is proposed here. New ones are WP-0.3 proposals with
  a named owner, and G0 evidence row 5 is still `No`.
- Nothing here is ratified: ADR-0027 and ADR-0033 are Proposed; the adapters
  and console are WP-1.6 harness material and G1 candidate evidence, not
  evidence that any gate passed.
