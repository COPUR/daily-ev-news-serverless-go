# Acquisition operator surface

Status: Proposed

Last reviewed: 2026-09-24

This document is derived from the Acquisition context's code under
[ADR-0033](../../adr/ADR-0033-operator-surfaces-and-the-local-console.md)
(Proposed), decision 3. The code was written under the ADR-0021
implementation exception; `docs/gates/G0.md` reads `Status: Not held`.
Nothing here is live, deployed or gate evidence, and the Node.js/MongoDB
platform remains the sole authority for every binding (P-02, P-03). A verb,
state, role or code absent from the code is absent from this surface.

Pipeline position: ACQUIRE. BOM deployable: FN-API-02 `source-api`
(`docs/aws-serverless/BILL_OF_MATERIALS.md`, FN-API row), which has no
composition root: `cmd/` holds only `content-editorial-api`. The context's
inbound HTTP adapter exists at `internal/acquisition/adapters/inbound`
(`handler.go`, `problem.go`, `response.go`, with `TestTenantIsolation*`
fixtures through the routes) and is what this document describes. The local
console at `test/localconsole` admits through Tenant Management's real use
case over its in-memory store; a stage for this context mounts the adapter's
`Routes()` when it is added.

## 1. Purpose

Acquisition holds a tenant's decision to collect from a source
(`SourcePolicy`), the platform's shared definitions a tenant may subscribe to
(`PlatformSourceDefinition`), and the immutable receipt of what one bounded
run collected (`AcquisitionRun` holding `RawItemReceipt`s). Collection is
done as a polite, identifiable, policy-respecting client, and that is a
business rule in the aggregate, not an operational preference
(`internal/acquisition/domain/errors.go`). The operator's job on this
surface is therefore to state promises, switch collection on and off with
those promises re-checked at the moment of acting, and read what a run
produced. The operator never fetches: in the target a worker does, and in the
harness the console stands in for that worker through routes that are marked
harness-only.

## 2. Authoritative sources

| Kind | Path |
| --- | --- |
| Run transition table (the specification) | `internal/acquisition/domain/state.go` |
| SourcePolicy guards and commands | `internal/acquisition/domain/sourcepolicy.go` |
| PlatformSourceDefinition guards | `internal/acquisition/domain/platformsource.go` |
| AcquisitionRun and RawItemReceipt | `internal/acquisition/domain/run.go` |
| Value rules (key, method, endpoint, rate limit, user agent, robots, compliance, batch limit) | `internal/acquisition/domain/value.go` |
| Domain error register | `internal/acquisition/domain/errors.go` |
| Use cases, grants, scope entry | `internal/acquisition/application/service.go` |
| Command and result shapes | `internal/acquisition/application/commands.go` |
| Ports and the list projection | `internal/acquisition/application/ports.go` |
| Application error register | `internal/acquisition/application/errors.go` |
| Memory adapter (list cursor, definition seeding) | `internal/acquisition/adapters/outbound/memory.go` |
| Routes, request bodies and the bounded decoder | `internal/acquisition/adapters/inbound/handler.go` |
| The closed refusal set and its mapping order | `internal/acquisition/adapters/inbound/problem.go` |
| Wire types | `internal/acquisition/adapters/inbound/response.go` |
| Isolation fixtures through the routes | `internal/acquisition/adapters/inbound/tenant_isolation_test.go` |
| Transport admission collapse | `internal/platform/httpauth/tenant.go` |
| Bounded strict decode, response headers, logged-cause rendering, page limit | `internal/platform/httpjson` |
| Route-shape and refusal-set precedent | `internal/content/adapters/inbound/{handler.go,problem.go,response.go}` |
| Grant semantics | `internal/sharedkernel/grants.go`, `internal/sharedkernel/tenantcontext.go` |
| Target operations | `docs/aws-serverless/DOMAIN_AND_INTEGRATION_ARCHITECTURE.md` section 6; `docs/api/API_CATALOGUE.md` 4.6 |
| Current-surface disposition | `docs/current-platform/ROUTE_TO_OPERATION_DISPOSITION.md` 5.1; `docs/aws-serverless/TENANT_ACCESS_IMPLEMENTATION_PLAN.md` 3.1 |
| Rule for deriving a surface | `.claude/agents/ev-ux-researcher.md`, `.claude/agents/ev-ui-designer.md`; ADR-0033 |
| The console this feeds | `test/localconsole/{console.go,stages.go,admission.go,operator.go,stage_session.go,stage_review.go}` |

### 2.1 Divergences from the earlier design

This document was first derived at an earlier commit, before the adapter
existed. Re-derived against this branch, the following changed:

- `internal/acquisition/adapters/inbound` now exists. Every route in section
  5 and every code in section 6 was checked against its `Routes()` and
  `problem.go`; the route table, statuses and codes the earlier design
  proposed are what the adapter serves, with one addition: a stored run or
  policy whose state no longer parses (`domain.ErrUnknownState`) is answered
  as `internal_error`, matched before the generic domain fallthrough.
- The console no longer refuses everything through a placeholder admission
  source. `test/localconsole/admission.go` seeds Tenant Management's
  in-memory store and answers admission through its real use case, one
  source per bounded context, and `acquisition` is among the contexts it
  seeds authority for, and the Acquisition stage is mounted.
- The catalogue exists. The earlier design and the first console stage
  built no subscribe screen because no route listed platform definitions.
  `PlatformSourceRepository` gained `List`, the tenant-admitted read
  `sources.definitions.list` and the platform family `platform.sources.list`
  were added (section 5), the console seeds an enablement record and offers
  a Subscribe form per definition (section 7.4), and the Acquisition stage is
  mounted in the console.
- The adapter logs the admitted tenant as an attribute on a refusal and
  renders a cause chain from typed codes only (`causeFor`), so a decoder's
  mention of an unknown field name never reaches the log. Since SR-2 the
  rendering, the bounded decoder, the response headers and the page-limit
  parser are `internal/platform/httpjson`, shared with every context;
  `causeFor` supplies only this context's typed errors.

## 3. Actors

The application declares two grants and no more
(`application/service.go`): `GrantRead = "sources:read"` and
`GrantAdmin = "sources:admin"`. Every mutation requires the admin grant;
the list requires the read grant. `GrantSet.Has` is an exact lookup
(`sharedkernel/grants.go`): the code says "a read grant never implies
a write grant" (`service.go`), and the converse is equally
unimplemented, so a membership holding only `sources:admin` can act on a
policy it cannot list. Inventing a third grant, or an implication between
these two, is a WP-0.3 proposal with a named owner; G0 evidence row 5 is
still `No`.

| Actor | What the platform can prove | What they reach |
| --- | --- | --- |
| Source administrator | Membership carrying `sources:admin` (`service.go`), stated by Tenant Management on the admission decision (ADR-0022 decision 6), checked in `scopeFor` (`service.go`) | Register, subscribe, enable, disable, revise compliance (private policies only), and the harness-only run commands. The list only if the same membership also carries `sources:read` |
| Source reader | Membership carrying `sources:read` (`service.go`) | The inventory: key, method, source type, enabled, subscription flag, version. No endpoint, no user agent (`ports.go`), no verbs |
| Tenant admin | `tenant:memberships:admin` (Tenant Management) | No acquisition aggregate; refused flat `403` |
| Platform source operator | `platform:sources:admin` (DIA section 6 `platform.sources.change`, FN-API-12A) | Nothing here. A platform context is refused: "a source policy is tenant-owned; a platform context cannot act here" (`service.go`). Definitions are written only by `outbound.Store.PutDefinition`, which is not a port: "platform administration, which this context does not yet expose as a route" (`memory.go`) |
| System service (FN-WRK-02 scheduler, FN-WRK-03 fetch worker) | `IsSystem` (`tenantcontext.go`); no membership, so no grants (`tenantcontext.go`). `scopeFor` skips the grant check: "its authority is the service allowlist. It is still confined to the scope it names" (`service.go`) | Today every command in the scope it names. P-07 says system principals are allowlisted to one command family; no such narrowing exists in this package. The row is wider in code than in intent, and this document says so rather than drawing it as already scoped to the run commands |
| Local console operator (harness) | ADR-0029 local development credential: subject and session, no authority (`test/localconsole/operator.go`). Admission is Tenant Management's real use case over the store the console seeds at start (`test/localconsole/admission.go`): every configured subject is a member of every configured tenant, carrying `tenanttest.FullGrants` or, for a subject whose name contains "reader", only the `:read` grants | Whatever the seeded membership carries: both grants for an ordinary subject, `sources:read` alone for a reader |
| Reader | Not modelled in the target | Nothing; no screens |

## 4. The state machine is the interface

### 4.1 `AcquisitionRun` (`internal/acquisition/domain/state.go`)

Reproduced from the code. The file's own comment: "the table below is the
whole specification: a pair absent from it is illegal, including every
self-transition, so a retried command is refused rather than absorbed and an
operator never believes a run advanced when it did not."

```go
var runTransitions = map[RunState]map[RunState]struct{}{
	StateAccepted: {
		StateFetching: {},
		// A run can fail before it reads anything: the source may be
		// unreachable, or its policy may have been disabled in between.
		StateFailed: {},
	},
	StateFetching: {
		StateCompleted: {},
		StateFailed:    {},
	},
	// Both terminal. A run is immutable evidence once it ends; another attempt
	// is another run with its own identity.
	StateCompleted: {},
	StateFailed:    {},
}
```

| From | To | Command | Route on this surface |
| --- | --- | --- | --- |
| (none) | `ACCEPTED` | `AcceptRun` (`run.go`) | none alone; see next row |
| `ACCEPTED` | `FETCHING` | `Start` (`run.go`) | `StartRun` commits both in one `Create` (`service.go`), so the operator never observes `ACCEPTED` |
| `ACCEPTED` | `FAILED` | `Fail` (`run.go`) | unreachable through routes for the same reason |
| `FETCHING` | `FETCHING` | `AcceptItem` (`run.go`): not a table entry; an explicit `state != StateFetching` check at `run.go`, version bump only | items (harness-only) |
| `FETCHING` | `COMPLETED` | `Complete` (`run.go`) | completion (harness-only) |
| `FETCHING` | `FAILED` | `Fail` with a required reason (`run.go`) | failure (harness-only) |
| `COMPLETED`, `FAILED` | anything | none: terminal | no verbs |

Guards every command runs first: `expected != version` is
`CodeVersionConflict` (`run.go`), evaluated before the transition,
so a second click from a stale page is `version_conflict` and only a re-read
page can produce `illegal_transition`. The batch limit is fixed at
acceptance (`run.go`, `MaxBatchLimit = 500` at `value.go`) and a
policy change mid-run cannot raise it (`run.go`). The same source
item is never recorded twice in one run (`run.go`).

### 4.2 `SourcePolicy` (`internal/acquisition/domain/sourcepolicy.go`)

There is no table: the state is the `enabled` flag, and the specification
is the pair of guards. Both start disabled: "a policy existing is not a
decision to collect" (`sourcepolicy.go`).

| From | To | Command | Guard, in order |
| --- | --- | --- | --- |
| (none) | disabled, version 1 | `RegisterPrivateSourcePolicy` | tenant scope; id, key, endpoint, compliance present; method and source type in their closed sets |
| (none) | disabled, version 1 | `SubscribeToPlatformSource` | tenant scope; definition is platform-scoped; `NewSubscription` binds exact id and version |
| disabled | enabled | `Enable(expected, now)` | version; not already enabled (`CodeIllegalTransition`); `NewCompliance` re-run now with `hasIssuedCredential=true` |
| enabled | enabled | `Enable` | refused `CodeIllegalTransition`: "a repeated command is refused rather than ignored" |
| enabled | disabled | `Disable(expected, now)` | version; not already disabled. No recheck: "stopping is always allowed" |
| disabled | disabled | `Disable` | refused `CodeIllegalTransition` |
| either | same | `ReviseCompliance(c, expected, now)` | version; not a subscription (`CodeSubscriptionStale`); non-zero compliance. The aggregate's auto-disable branch is unreachable through `Service.ReviseCompliance`, which validates the promises under the stored method before the aggregate runs (`service.go`) |
| any | (question) | `AuthoriseRun(definition, now)` | disabled -> `CodePolicyDisabled`; subscription with nil or moved-on definition -> `CodeSubscriptionStale`; disabled definition -> `CodePolicyDisabled`; private policy given a definition -> `CodeSubscriptionStale`; promises re-checked now |

### 4.3 `PlatformSourceDefinition` (`internal/acquisition/domain/platformsource.go`)

Same shape: `DefinePlatformSource` (, PlatformScope only), `Enable`
(, recheck first refuses already-enabled), `Disable` ( refuses already-disabled), `ReviseCompliance` (, may emit
`compliance_revised.v1` then `disabled.v1` in one command when the new
promises fail `recheck`). No application use case writes or lists a
definition; there is no route and no screen for it on this surface.

### 4.4 What the tables imply

- Every self-transition is refused, so the console prevents a second send
  locally and otherwise renders the real refusal; it never debounces into a
  silent success.
- `COMPLETED` and `FAILED` get no verbs. A policy that is enabled gets
  Disable; disabled gets Enable. Nothing is greyed out with a promise.
- Revise compliance is absent on a subscription, not disabled: the aggregate
  refuses it with `subscription_stale` and "re-subscribe" is the only path.
- `ReviseCompliance` and `AcceptItem` both advance the version without
  changing state, so every other open screen for that aggregate goes stale
  behind them.

## 5. Routes

Tenant-owned routes are under `/v1/tenants/{tenantId}/...` (ADR-0022
decision 3; ADR-0033 decision 2). `{tenantId}` "is an assertion checked
against the admitted context, never the thing that selects the tenant"
(`handler.go`, `Routes`; P-07; TEN-002). Every command body is decoded
strictly and bounded (unknown field or second document is
`invalid_request_body`, over 512 KiB is `413` with the same code). Success
statuses follow the precedent: `201` for a create, `202` for accepted but
not complete, `200` otherwise.

| Operation | Method and path | Use case | Grant | Success | Request | Response | Refusals | Target BOM row |
| --- | --- | --- | --- | --- | --- | --- | --- | --- |
| `sources.list` (G-01) | `GET .../sources` | `ListPolicies` (`service.go`) | `sources:read` | 200 | `limit` (clamped 25/100), `cursor` | `items[{sourcePolicyId, key, method, sourceType, language?, enabled, isSubscription, version}]`, `nextCursor` | unauthenticated, not_admitted, internal_error | FN-API-01 `query-api` in the target (`API_CATALOGUE.md` 4.6; TAIP 3.1); the context's own read serves the harness |
| `sources.create` | `POST .../sources` | `RegisterPrivateSource` | `sources:admin` | 201 | `sourcePolicyId?`, `key`, `method`, `endpoint`, `sourceType`, `language?` (BCP 47, canonicalised; ADR-0035), `compliance{fetchIntervalSeconds, requestsPerHour, userAgent, robotsAllowed, robotsCheckedAt, requiresCredential, hasIssuedCredential}` | `sourcePolicyId, key, enabled=false, version=1` | unauthenticated, not_admitted, invalid_request_body, invalid_request, invalid_id, invalid_source_key, invalid_method, invalid_endpoint, invalid_source_type, invalid_rate_limit, invalid_user_agent, robots_stale, robots_disallowed, access_wall_bypass, source_policy_already_exists, internal_error | FN-API-02 |
| `sources.create.subscription` | `POST .../sources/subscriptions` | `Subscribe` | `sources:admin` | 201 | `sourcePolicyId?`, `definitionId` | as above; `key` inherited | unauthenticated, not_admitted, invalid_request_body, invalid_request, invalid_id, platform_source_not_found, subscription_stale, source_policy_already_exists, internal_error | FN-API-02 |
| `sources.definitions.list` (Proposed name; no catalogue operation) | `GET .../sources/definitions` | `ListPlatformSources` (`service.go`) | `sources:read` | 200 | `limit` (clamped 25/100), `cursor` | `items[{definitionId, key, method, endpoint, sourceType, language?, enabled, version}]`, `nextCursor` | unauthenticated, not_admitted, internal_error | FN-API-02; the same platform-scope read `Subscribe` performs for one definition, offered as a page so a tenant discovers a definition id rather than typing one |
| `platform.sources.list` | `GET /v1/platform/sources` | `ListPlatformSourcesForPlatform` (`service.go`), `PlatformHandler` (`platform.go`) | `platform:sources:read` in the catalogue; in code, a system context in the platform scope, which the kernel builds only for an allowlisted service | 200 | `limit`, `cursor` | `PlatformSourcePage`: the same shape as the row above | unauthenticated, not_admitted, internal_error | FN-API-12A `platform-source-api` (DIA-041 platform reference plane). Answers only where a composition root wires a `PlatformContextSource`; every deployable's default is none, so the family refuses everything until the platform operator's client and grant exist. The console wires one in process (harness-only) |
| `sources.change.enable` | `POST .../sources/{sourcePolicyId}/enablement` | `Enable` | `sources:admin` | 200 | `expectedVersion` | `PolicyResult` | unauthenticated, not_admitted, invalid_request_body, invalid_request, invalid_id, source_policy_not_found, version_conflict, illegal_transition, robots_stale, robots_disallowed, internal_error | FN-API-02 |
| `sources.change.disable` | `DELETE .../sources/{sourcePolicyId}/enablement` | `Disable` | `sources:admin` | 200 | `expectedVersion` (bodied DELETE, after Content's `DELETE .../approval`) | `PolicyResult` | unauthenticated, not_admitted, invalid_request_body, invalid_request, invalid_id, source_policy_not_found, version_conflict, illegal_transition, internal_error | FN-API-02 |
| `sources.change.compliance` | `POST .../sources/{sourcePolicyId}/compliance-revisions` | `ReviseCompliance` | `sources:admin` | 200 | `expectedVersion`, `compliance{...}` | `PolicyResult` | unauthenticated, not_admitted, invalid_request_body, invalid_request, invalid_id, source_policy_not_found, invalid_rate_limit, invalid_user_agent, robots_stale, robots_disallowed, access_wall_bypass, version_conflict, subscription_stale, internal_error | FN-API-02 |
| `acquisition.runs.start` | `POST .../acquisition-runs` | `StartRun` | `sources:admin` | 202 | `sourcePolicyId`, `runId?`, `batchLimit` | `runId, sourcePolicyId, state=FETCHING, itemCount=0, language?, version=2, terminalReason=""` | unauthenticated, not_admitted, invalid_request_body, invalid_request, invalid_id, source_policy_not_found, policy_disabled, subscription_stale, invalid_batch_limit, robots_stale, robots_disallowed, run_already_exists, internal_error | harness-only |
| `acquisition.runs.record-item` | `POST .../acquisition-runs/{runId}/items` | `RecordItem` | `sources:admin` | 200 | `expectedVersion`, `rawItemId`, `sourceItemId`, `contentHash`, `objectClass`, `fetchedAt` | `RunResult` | unauthenticated, not_admitted, invalid_request_body, invalid_request, invalid_id, run_not_found, version_conflict, illegal_transition, invalid_receipt, duplicate_item, batch_limit_exceeded, internal_error | harness-only |
| `acquisition.runs.complete` | `POST .../acquisition-runs/{runId}/completion` | `CompleteRun` | `sources:admin` | 200 | `expectedVersion` (no reason field) | `RunResult` state `COMPLETED` | unauthenticated, not_admitted, invalid_request_body, invalid_request, invalid_id, run_not_found, version_conflict, illegal_transition, internal_error | harness-only |
| `acquisition.runs.fail` | `POST .../acquisition-runs/{runId}/failure` | `FailRun` | `sources:admin` | 200 | `expectedVersion`, `reason` | `RunResult` state `FAILED`, `terminalReason` | unauthenticated, not_admitted, invalid_request_body, invalid_request, invalid_id, run_not_found, version_conflict, illegal_transition, invalid_reason, internal_error | harness-only |

Notes that bind the routes:

- **202 on run start** (P-21, UX-001): the response is a receipt of a
  committed run, not a claim that anything was read. The copy says
  "started", never "fetched"; the outcome arrives as the run's terminal
  state.
- **No `GET` on a policy or a run.** There is no single-policy read use case
  and `AcquisitionRunRepository` has no `List` (`ports.go`). A run
  cannot be re-read; a policy is re-read by re-listing.
- **The `sourcePolicyId` for a run start is a body field**, because the
  command holds it and the use case checks it; a path segment the use case
  ignored would be a lie waiting to happen.
- **The family is `acquisition-runs`** to avoid colliding with Workflow's
  `/v1/runs/{runId}` (`runs.get`, FN-API-08), a different aggregate.
- **Cursor** on the list is the memory adapter's last sort key
  `POLICY#<id>` (`memory.go`): plain text, no tenant in it (the tenant is
  in the partition key derived from the admitted scope). Pass it back
  verbatim, never render it, never carry it across a tenant switch.

Divergences reported, not resolved:

1. DIA section 6 and `API_CATALOGUE.md` 4.6 address sources at
   `/v1/sources/{sourceId}`; ADR-0022 decision 3 and ADR-0033 decision 2 put
   tenant-owned routes under `/v1/tenants/{tenantId}/...`. This document
   follows ADR-0033 and reports the difference.
2. `TENANT_ACCESS_IMPLEMENTATION_PLAN.md` 3.1 says a tenant
   subscribes "through `sources.change`". In code `Subscribe` calls
   `policies.Create` and returns version 1 (`service.go`): it is a
   create.
3. DIA section 6 has one `sources.change` (`PATCH`) with an expected policy
   version; the slice has three commands with their own events, and the
   disposition already says enablement is not a separate verb but
   a field. This document exposes three sub-resources under the one operation
   family and reports the shape difference.
4. DIA section 6 requires an idempotency key on `sources.create`; the slice
   has only the optional client-supplied `sourcePolicyId`, whose collision is
   `409 source_policy_already_exists`.
5. `sources.retire`, `sources.probe`, `sources.get`, `sources.health.get`,
   `sources.runs.list` (G-02), `platform.sources.list` and
   `platform.sources.change` have no use case and therefore no route.

### 5.4 The connector routes

Added 2026-09-21 with the first connector that reads a source. Neither has a
BOM row: in the target a collection is FN-WRK-03's work as a system principal
on a schedule, and the API catalogue names no operation for validation. They
are Proposed, and both answer only where a composition root wired a connector —
every deployable's default is none, so mounting the handler without one yields
two routes that refuse.

| Operation | Method and path | Use case | Grant | Success | Notes |
| --- | --- | --- | --- | --- | --- |
| `sources.validate` (Proposed name; NEWS-002) | `POST /v1/tenants/{tenantId}/sources/validations` | `ValidateSource` | `sources:admin` | `200` | Reads the endpoint the body names and **creates nothing**, which is why it answers 200 and not 201. The response carries each item's source-minted identifier, title, link, date and body **size** — never the body, because a preview that rendered untrusted bytes would be the first thing in this platform to interpret them (P-13) |
| `runs.collect` (Proposed name) | `POST /v1/tenants/{tenantId}/acquisition-runs/collections` | `Collect` | `sources:admin` | `200` | Starts a run through the ordinary use case, so a disabled policy and a stale subscription refuse exactly as they do for a hand-started run. Stores each body before recording its receipt, and always ends the run |

Reading a source needs `sources:admin` and not `sources:read`: it makes this
platform issue a request to a host an operator chose, which has an effect
outside the platform even when it stores nothing.

## 6. Refusal set

Closed, in `internal/acquisition/adapters/inbound/problem.go`: the body is
`{"code","message"}` with `Cache-Control: no-store`; the message is
fixed and carries no input; the cause goes to the log with the tenant as an
attribute, never as a metric dimension. Presentation is keyed on the code.

Mapping order is load-bearing: `application.Error.Unwrap` exposes the domain
cause to `errors.Is` (`application/errors.go`), so
`errors.Is(err, application.ErrRefused)` and
`errors.Is(err, domain.ErrRobotsStale)` are both true for one error.
`statusFor` tests admission, not-found, already-exists and version conflict,
then the finer domain sentinels, then `domain.ErrUnknownState` as
`internal_error`, then `application.ErrInvalidCommand`, then any other
`*domain.Error` as `invalid_request`, and anything else as `internal_error`.
Which aggregate a not-found or a collision names is the route's knowledge
(`resource` in `problem.go`), not the use case's.

| Code | Status | Message | From |
| --- | --- | --- | --- |
| `unauthenticated` | 401 | the request carries no verified principal | `httpauth.TenantContextFor` principal error (`tenant.go`) |
| `not_admitted` | 403 | the principal is not admitted to act on this resource | transport `Admit` or `NewTenantContext` failure (`tenant.go`; transport message "the principal is not admitted to this tenant", same code); `application.ErrNotAdmitted` from `scopeFor` (`service.go`: invalid scope, platform scope, asserted mismatch, missing grant) and the foreign-scope defence; `sk.ErrScopeMismatch`; `domain.ErrInvalidScope` (unreachable past `scopeFor`) |
| `source_policy_not_found` | 404 | no such source policy | `application.ErrNotFound` from `policies.Load` on enablement, compliance-revisions, run start. A policy for another tenant is the same answer (`errors.go`) |
| `platform_source_not_found` | 404 | no such platform source definition | `application.ErrNotFound` from `definitions.Load` on subscriptions (`service.go`) |
| `run_not_found` | 404 | no such acquisition run | `application.ErrNotFound` from `runs.Load` (`service.go`) |
| `source_policy_already_exists` | 409 | a source policy with that identifier already exists | `application.ErrAlreadyExists` from `policies.Create` |
| `run_already_exists` | 409 | an acquisition run with that identifier already exists | `application.ErrAlreadyExists` from `runs.Create` |
| `version_conflict` | 409 | the source policy or run has changed since the version this request names | `application.ErrVersionConflict` (`refusal` re-wrapping the domain guard, `service.go`; `Store.Save`, `memory.go`); `domain.ErrVersionConflict` |
| `illegal_transition` | 409 | the current state does not allow this operation | `domain.ErrIllegalTransition`: already enabled/disabled (`sourcepolicy.go`); pair absent from `runTransitions` (`state.go`); `AcceptItem` outside `FETCHING` (`run.go`) |
| `policy_disabled` | 409 | the policy, or the platform definition it follows, is disabled; a disabled policy collects nothing | `domain.ErrPolicyDisabled` from `AuthoriseRun` (`sourcepolicy.go`) |
| `subscription_stale` | 409 | the policy follows a platform definition; re-subscribe to take its current promises rather than editing or running against a stale set | `domain.ErrSubscriptionStale`: `ReviseCompliance` on a subscription; `AuthoriseRun`; `NewSubscription` (, unreachable through stored data) |
| `duplicate_item` | 409 | this run already accepted that source item | `domain.ErrDuplicateItem` (`run.go`) |
| `batch_limit_exceeded` | 409 | the run reached the batch limit fixed when it was accepted | `domain.ErrBatchLimitExceeded` (`run.go`) |
| `invalid_rate_limit` | 422 | the stated pace is not one this platform will promise | `domain.ErrInvalidRateLimit` via `Service.compliance` (`service.go`; `value.go`); `ReviseCompliance` zero compliance (`sourcepolicy.go`) |
| `invalid_user_agent` | 422 | the stated identification is not honest or not contactable | `domain.ErrInvalidUserAgent` (`service.go`; `value.go`) |
| `robots_stale` | 422 | a scrape policy needs a robots.txt decision no older than 24 hours | `domain.ErrRobotsStale` (`value.go`); `Enable` and `AuthoriseRun` re-running `NewCompliance` |
| `robots_disallowed` | 422 | robots.txt refuses this path; a source that says no is not read | `domain.ErrRobotsDisallowed` (`value.go`) |
| `access_wall_bypass` | 422 | the source is behind a paywall or login and has issued no credential for this use | `domain.ErrAccessWallBypass` (`value.go`); register and revise only, since `Enable` and `AuthoriseRun` pass `hasIssuedCredential=true` |
| `invalid_batch_limit` | 422 | a batch limit is between 1 and 500 items | `domain.ErrInvalidBatchLimit` (`run.go`) |
| `invalid_receipt` | 422 | a receipt needs an item id, a source item id, an object class, the hash of the bytes read and the time they were read | `domain.ErrInvalidReceipt` (`run.go`) |
| `invalid_reason` | 422 | a failed run records why | `domain.ErrInvalidReason` (`run.go`) |
| `invalid_source_key` | 400 | the source key is not in canonical form | `domain.ErrInvalidSourceKey` via `ErrInvalidCommand` (`service.go`) |
| `invalid_endpoint` | 400 | the endpoint is not a usable HTTPS host | `domain.ErrInvalidEndpoint` via `ErrInvalidCommand` (`service.go`) |
| `invalid_method` | 400 | the method is not one of feed, api or scrape | `domain.ErrInvalidMethod` via `ErrInvalidCommand` (`service.go`) |
| `invalid_source_type` | 400 | the source type is not one of official, aggregator or community | `domain.ErrInvalidSourceType` via `ErrInvalidCommand` (`service.go`) |
| `invalid_id` | 400 | an identifier is not in the opaque grammar | `domain.ErrInvalidId` via `ErrInvalidCommand` for a client-supplied `src_`/`psd_`/`run_`/`raw_` id (`value.go`) |
| `invalid_request` | 400 | the request is not a valid acquisition command | `application.ErrInvalidCommand` with no finer cause (unusable content hash `service.go`; a reason on completion; a malformed source `language`, ADR-0035); any unmatched `*domain.Error` |
| `invalid_request_body` | 400 / 413 | the request body could not be read as this operation's contract | transport decode; over `DefaultMaxBodyBytes` is 413 with the same code |
| `internal_error` | 500 | the request could not be completed | `application.ErrMisconfigured`; `ErrRefused` wrapping a non-domain cause (outbound `KeyError`, `ErrUnscoped`); `domain.ErrUnknownState` from rehydration; anything unrecognised |

The status rule, stated so it can be checked: `400` means the request does
not parse as this operation's contract (shape, grammar, closed set); `422`
means it parses but states something the policy will not promise or the run
will not accept; `409` means state or version; `404` means not in this
scope, which is indistinguishable from not anywhere.

Admission collapse is deliberate and not softened: a revoked membership, a
suspended tenant, a scope mismatch and a missing grant are one `403`
(`service.go`: so a caller cannot "learn its own membership by
comparing errors"). The console cannot build "you lack `sources:admin`"
from it; capability-shaped UI comes from the membership projection the
session holds, and the 403 stays flat.

### 6.1 Connector outcomes

Added with the connector routes. A source this platform tried and could not use
is never an internal error: the request was understood, the read was attempted,
and the outcome is the answer. `statusFor` checks the connector's reason before
the generic codes so that a read which was made is never reported as one that
was not.

One code per reason, because each is a different thing for an operator to do.
The reasons are Acquisition's own vocabulary (`application.FetchReason`), not
the transport's — the adapter translates, so a use case never learns that a web
client was involved and the next connector need not pretend to be one.

| Code | Status | Meaning |
| --- | --- | --- |
| `source_refused` | 502 | The source answered and refused this platform. Recorded, never worked around (SEC-EPDK-001) |
| `source_unreachable` | 502 | Did not resolve, did not answer, or could not be trusted |
| `source_rate_limited` | 503 | The source asked for a slower pace |
| `source_unreadable` | 422 | The answer is not readable as the method promised |
| `source_too_large` | 413 | More than this connector reads in one pass |
| `source_timed_out` | 504 | No answer within the connector's budget |

A request this platform declined to make — a plaintext endpoint, an endpoint
carrying a query, a method the connector does not implement, a blank user agent
— is `invalid_request` at 400: the caller's to fix, and never the source's
fault.

## 7. Screens

Screens are for the local console (`test/localconsole`), which serves
`html/template` pages with no client-side script and acts only by issuing
requests to the mounted `/v1` routes (ADR-0033 decision 4). Each screen's
verbs are read from the guards and the table above, never from a hand-kept
list. Refusal copy is keyed on the code; the six codes the console's shared
`refusalCopy` already maps (`console.go`) keep their existing copy, and a
stage adds the operator's words for its own codes through `RefusalCopy()`.
A code with no copy shows the generic line, so a new code is never hidden.

### 7.1 `acquire.sources.list`: source policies

- Reads: `GET .../sources?limit&cursor`. The only read of a policy the
  context offers; every other source screen's "reload" lands here.
- Commands: Register private source; Subscribe to platform definition; Next
  page (cursor passed back verbatim, never rendered, dropped on tenant switch).
- Verbs by state: `disabled` -> Open; `enabled` -> Open. Enable and Disable
  live on the detail, where a refusal renders in place and one page is the
  place to re-read.
- Columns: key, method, source type, enabled, subscription or private,
  version. No endpoint, no user agent, no raw tenant id anywhere.
- Empty: "No source policies in this tenant. A policy existing is not a
  decision to collect: register a private source or subscribe to a platform
  definition, then enable it."
- Conflict: none of its own; a page showing an older version than a command
  just returned is re-fetched, never patched.

### 7.2 `acquire.sources.detail`: one policy

- Reads: the matching row of the list (re-listed on every reload; there is
  no `GET /{sourcePolicyId}`) plus the last `PolicyResult` this session
  received for it. Endpoint, user agent and robots decision are not shown
  because no read returns them.
- Verbs by state:
  - `disabled / private`: Enable, Revise compliance
  - `disabled / subscription`: Enable
  - `enabled / private`: Disable, Revise compliance, Start run (harness-only)
  - `enabled / subscription`: Disable, Start run (harness-only)
- Revise compliance is a "state new promises" form, not an edit: it cannot
  pre-fill from stored values. The application checks the promises before
  the aggregate checks the version, so bad promises are refused before a
  stale version is noticed; the copy for both is field-adjacent, not a toast.
- Start run carries a bounded `batchLimit` (1..500) chosen from a fixed set,
  never free text; it answers `202` and the copy says "started".
- Empty: "This policy is not in the current list for this tenant. A policy
  that exists for another tenant looks exactly the same from here."
- Conflict (`version_conflict`): show the version the page acted with,
  re-list, re-render, preserve unsent compliance fields, never auto-retry. A
  second Enable from a stale page is `version_conflict`; after reload the
  same click is `illegal_transition` ("already enabled"). Both are states.

### 7.3 `acquire.sources.register`: register a private source

- Reads nothing. No version control: a create names no prior version.
- Verb: Register -> `POST .../sources` -> 201 -> open the detail.
- Field hints carry `value.go`'s rules verbatim in operator words: key 2-64
  lower-case with interior hyphens; HTTPS public host, no credentials, no IP,
  no localhost; method feed/api/scrape (scrape needs a robots decision within
  24 hours); interval at least 30 s; hourly cap 1..120 consistent with the
  interval; user agent naming `daily-ev-news` with a contact; "has issued
  credential" is an assertion the operator can be held to
  (`commands.go`).
- Refusals beside the field they name: `invalid_source_key`,
  `invalid_endpoint`, `invalid_method`, `invalid_source_type`,
  `invalid_rate_limit`, `invalid_user_agent`, `robots_stale`,
  `robots_disallowed`, `access_wall_bypass`. `source_policy_already_exists`
  says the earlier request succeeded.

### 7.4 `acquire.sources.subscribe`: the platform source catalogue

- Reads: `GET .../sources/definitions` (section 5), one page of the platform
  catalogue under this tenant's admission. Each row shows the key, the
  method, the endpoint, the source type, whether the platform has enabled
  the definition, and its version; the platform's promises to the source
  (user agent, robots decision) are not shown. The definition id is a hidden
  field of the row's Subscribe form and is never typed.
- Verb: Subscribe -> `POST .../sources/subscriptions` -> 201 -> the new
  policy's detail with the notice "Subscribed. The policy follows the
  definition's current version and inherits its promises; it starts
  disabled". A subscription's detail offers Enable and Disable, never Revise
  compliance: it has no promises of its own.
- A disabled definition may be subscribed to and the subscription enabled;
  a run under it is refused with `policy_disabled` until the platform
  enables the definition. The panel says so.
- Empty: "No platform definitions were seeded into this harness, so there
  is nothing to subscribe to. The catalogue is data: a source enablement
  record, default off, filed by platform administration."
- Refusals: `platform_source_not_found`, `subscription_stale`,
  `source_policy_already_exists`, and the flat `not_admitted` for a reader.
- Harness-only companion `GET /acquire/platform`: the same catalogue as
  `platform-source-api` serves it (`GET /v1/platform/sources`) under the
  system context the console builds, with the enablement record it was
  seeded from beside it (version, default off, enabled keys, aliases).

### 7.5 `acquire.runs.list`: runs this session

- Reads nothing from the context: no run list or read exists. The console
  keeps the last `RunResult` per run it started. Empty after a restart, and
  the page says so. This is not `sources.runs.list` (G-02).
- Verbs by state: `FETCHING`, `COMPLETED`, `FAILED` -> Open. `ACCEPTED` is
  never seen.
- Empty: "No runs were started from this console in this session. Runs are
  not listed by the context; what you see here is what this console
  started."

### 7.6 `acquire.runs.detail`: one run

- Reads: the last `RunResult` for this run. There is no `GET`; a run cannot
  be re-read, only acted on.
- Verbs by state, from `runTransitions` plus the `AcceptItem` guard:
  - `ACCEPTED`: none (unreachable through routes)
  - `FETCHING`: Record item (harness-only), Complete run, Fail run
  - `COMPLETED`: none
  - `FAILED`: none. `terminalReason` is shown; receipts collected before the
    failure remain counted (`run.go`).
- Record item: the page mints the `raw_` id and hashes a fixture body it
  never stores; the route receives the hash only. No raw content in any
  activity view (UX-002).
- Conflict (`version_conflict`): most often an item recorded from another
  page, since every receipt advances the version. With no read to re-fetch,
  the page shows the version it acted with and keeps the unsent form; it
  never resubmits on its own.
- Refusals: `illegal_transition` (terminal or not fetching),
  `invalid_receipt`, `duplicate_item`, `batch_limit_exceeded`,
  `invalid_reason`.

### 7.7 `acquire.stage`: the ACQUIRE stage panel

- Reads: the first page of the list (counts are of the page, marked "first
  25 of more" when a cursor is present) and the session-held runs.
- Two facets, never one "Status" column (ADR-0022 decision 1; DIA section
  4): policies are enabled or disabled; runs are `FETCHING`, `COMPLETED` or
  `FAILED`. The acquisition pipeline list in DIA section 4 is not the run
  table and is not shown here.
- No verbs: links to 7.1 and 7.5 only.
- Empty: "No source policies in this tenant and no runs this session.
  Nothing is collected because a policy exists; register or subscribe,
  enable, then start a run from the policy."

### 7.9 `acquire.sources.validate`: validate before registering — exists

`test/localconsole/stage_acquisition.go` and `stage_acquisition_validate.go`.
The current platform's operator guide makes this step 2 of a first run, and the
order is the point: a source is proved readable before it can be registered.

- **Reads**: nothing stored. The form carries an endpoint, the closed method
  list, and a pre-filled honest user agent naming this platform and where to
  complain (P-31). The page says that only `feed` is implemented and why a
  scrape is not.
- **Verb**: Validate source. It posts to the route above and renders the answer
  **on this page** rather than on the refusal page, because here the outcome —
  readable or refused — is what the operator came for.
- **Readable**: a table of each item's source-minted identifier, title, link,
  date and body size, with a line saying the bodies are deliberately not shown.
- **Empty**: the source answered and no item carried a usable identifier, which
  would register a source that collects nothing.
- **Refused**: the code, the route's fixed message, and the stage's copy for
  that code. `source_refused` tells the operator to check for a credential or a
  block; `source_unreadable` tells them the URL may be the page that links to
  the feed rather than the feed.

### 7.8 Tenancy on every screen

- The acting tenant is a banner, never a dropdown that re-filters loaded
  data. Switching tenant is obtaining a new admission: the console's tenant
  cookie is "a navigation choice only: every route re-derives the tenant
  from admission" (`operator.go`). On switch, drop every list, cursor,
  form and session-held run (TEN-002, P-07).
- Never render a raw tenant id as a name.
- `401 unauthenticated` means pick an operator again; `403 not_admitted` is
  flat and says only that Tenant Management did not admit this action.

## 8. What is harness-only and why

| Item | Why no BOM row serves it |
| --- | --- |
| `POST .../acquisition-runs` (StartRun) | The target's operator-facing fetch is `sources.probe` (202, FN-API-02 -> Q-02, "nothing persisted"; `API_CATALOGUE.md` 4.6; TAIP 3.1), which has no domain or application representation: `AcceptRun` has no dry-run mode and nothing decodes `AcquisitionRunRequestedV1`. The scheduled path is FN-WRK-02 `source-scheduler` emitting CMD-ACQ-002 to FN-WRK-03 `source-fetch-worker`, which calls `StartRun` as a system principal. The console needs to move a story past ACQUIRE with no fetch worker, because egress is cloud-tier and locked pre-G0 |
| `POST .../acquisition-runs/{runId}/items` (RecordItem) | FN-WRK-03 records a receipt after it read the bytes. A human-recorded receipt is not evidence; the page mints the id and hashes a fixture body, standing in for the worker |
| `POST .../acquisition-runs/{runId}/completion`, `/failure` | FN-WRK-03 ends a run. There is no `sources.runs.cancel` operation |
| The runs list screen's read | Session-held results; `AcquisitionRunRepository` has no `List` and no run read use case exists (G-02) |
| The catalogue's contents | Seeded by the console's composition root from `test/localconsole/testdata/platform-sources.json`, a source enablement record (default off, canonical keys, aliases), through `outbound.Store.PutDefinition`; `platform.sources.change` (CMD-ACQ-003) has no use case, so nothing defines a source over a route |
| `GET /v1/platform/sources` in the console | The route is FN-API-12A's and is a target route; what is harness-only is the context it answers under. No human principal can reach the platform scope, so the console hands the adapter a system context built in process (`acquirePlatformContexts`), exactly as the CPO stage does for its platform family |

None of these is presented as a target route. Each carries the label
"harness-only" on its page and in this document.

## 9. What this does not decide

- **The path family.** `/v1/tenants/{tenantId}/sources` (ADR-0033) versus
  `/v1/sources` (DIA section 6). Reported in section 5; the owner of DIA
  section 6 decides.
- **Whether `Subscribe` is `sources.create` or `sources.change`.** The code
  makes it a create; TAIP 3.1 says otherwise. Reported.
- **A single-policy read (`sources.get`) and a run read or list
  (`sources.runs.list`, G-02).** Without them the detail screens are built
  from a list row and from command results, and the compliance form cannot
  pre-fill. Adding either is a use case the Acquisition context owner adds
  (WP-4.1), not something this surface draws.
- **The run-start not-found ambiguity.** On a subscription whose definition
  is absent, `StartRun` returns `application.ErrNotFound` from the
  definition load, which the adapter cannot tell from a missing policy; the
  operator sees `source_policy_not_found` for a stale subscription. Mapping a
  missing definition to `subscription_stale` is an application change for the
  context owner.
- **A dry-run mode and `sources.probe`.** No aggregate representation
  exists; the disposition's `→202` receipt-and-preview shape is
  owed, not designed here.
- **A retire or lifecycle state.** `sources.retire` (`API_CATALOGUE.md`
  4.6) has no state in the aggregate; the surface offers Disable only.
- **A narrower system-principal allowlist.** P-07 intends one command
  family; `scopeFor` implements none. Reported as wider than intent.
- **Any implication between `sources:read` and `sources:admin`.** The
  register is Tenant Management's and WP-0.3's.
- **Platform source administration.** `platform.sources.list` (FN-API-12A)
  now has a use case and a handler, answered only under a system context;
  `platform.sources.change` has none, and no platform screen
  is drawn.
- **Wiring an acquisition stage into `test/localconsole`.** The admission
  source it will receive already exists (`admissions.For("acquisition")` in
  `test/localconsole/admission.go`); the stage, its pages and the test that
  proves its verbs equal the guards above are WP-1.6 harness work, and this
  document is what they are built from.
- **The section 8.3 SPA.** This document is input to it, not a substitute
  (ADR-0033 decision 3).

No gate outcome is claimed. G0 is `Not held`; the adapters and console are
WP-1.6 harness material and G1 candidate evidence, and none of it is
evidence that any gate passed.
