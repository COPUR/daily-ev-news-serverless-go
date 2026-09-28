# Newsletter operator surface (ASSEMBLE)

Status: Proposed

Last reviewed: 2026-09-24

Derived from the code built under the owner's implementation exception (`docs/gates/G0.md`, ADR-0021, ADR-0025) per ADR-0033 decision 3; G0 is `Not held` (`docs/gates/G0.md`). Nothing here is gate evidence. No route in this document is deployed: `cmd/` holds `content-editorial-api` only. The context's inbound HTTP adapter exists at `internal/newsletter/adapters/inbound` (`handler.go`, `problem.go`, `response.go`, with `TestTenantIsolation*` fixtures through the routes), as ADR-0033 decision 2 asks; ADR-0033 is itself Proposed. The local console at `test/localconsole` admits through Tenant Management's real use case over its in-memory store; a stage for this context mounts the adapter's `Routes()` when it is added. The Node.js/MongoDB platform remains the sole authority for every newsletter binding until a signed cutover (P-02).

## 1. Purpose

This is the operator surface for the Newsletter bounded context, the ASSEMBLE position of the pipeline (`internal/workflowops/domain` `StageAssemble`; `test/pipeline/orchestrated_test.go`), derived the way `.claude/agents/ev-ux-researcher.md` and `.claude/agents/ev-ui-designer.md` require: every verb a screen offers comes from the domain's state table or a named method guard, every refusal presentation is keyed on a stable code the domain or application actually returns, every grant is one the application declares, and no state, verb, role or code is invented. It records the routes the context's inbound adapter exposes, the closed refusal set, the actors and what the platform can prove about them, and the screens the local operator console (`test/localconsole`, ADR-0033 decision 4) should give this stage. It is what the §8.3 SPA would be built from; it is not a substitute for it (ADR-0033 decision 3).

The BOM deployable is FN-API-05 `newsletter-api` (`docs/aws-serverless/BILL_OF_MATERIALS.md`; DIA §10). It has no composition root; per P-13 it is created only by the work package that owns it, with its IaC function, execution role and requirement IDs in the same pull request.

## 2. Authoritative sources

Read the code before the prose: the documents are Proposed, the code is what a browser would receive.

- `internal/newsletter/domain/state.go` — the transition table, `IsTerminal`, `CheckTransition`. The specification, not a summary of one; held by `TestTheDocumentStateTableIsTheSpecification` (`domain/document_test.go`).
- `internal/newsletter/domain/document.go` — `Draft`, `Rehydrate`, `AddVersion`, `RollBackTo`, `append`, `Approve`, `MarkSent`, `Archive`, `checkApprovalStillBinds`, `requireTenantScope`.
- `internal/newsletter/domain/value.go` — bounds, `ParseNewsletterId`, `ParseTitle`, `NewItemRef`, `ByPerson`/`ByModel`, `NewVersion`, `HoldsExactly`.
- `internal/newsletter/domain/errors.go` — the fifteen domain codes and sentinels.
- `internal/newsletter/application/service.go` — page limits, the three grants, `scopeFor`, `person`, the nine use cases, `load`, `commit`, `versionInputs`, `translate`.
- `internal/newsletter/application/commands.go` — the six command shapes; `MaxBodyBytes`; no command names its actor.
- `internal/newsletter/application/errors.go` — the eight application codes, `Unwrap`, sentinels.
- `internal/newsletter/application/ports.go` — `PageRequest`, `DocumentSummary`, `DocumentResult`, `VersionResult`.
- `internal/newsletter/adapters/outbound/{keys.go,memory.go,record.go}` — key layout (keys.go), `Load`/`Create`/`Save`/`List` (memory.go), `Bodies.Get` not-found (memory.go).
- `internal/newsletter/adapters/inbound/handler.go` — `Routes()`, the request bodies and the bounded decoder.
- `internal/platform/httpjson` — the bounded strict decoder, whose typed refusal is rebuilt from a decoder failure's structure so a field name a caller wrote never reaches the log (this context's `decodeCause`, generalised), the response headers, the logged-cause rendering (`causeFor` in `problem.go` names this context's typed errors) and the page-limit parser every adapter shares.
- `internal/newsletter/adapters/inbound/problem.go` — the closed refusal set and `statusFor`.
- `internal/newsletter/adapters/inbound/response.go` — the wire types.
- `internal/newsletter/adapters/inbound/tenant_isolation_test.go` — the paired fixtures through the routes.
- `internal/platform/httpauth/tenant.go` — the two admission refusals every adapter answers with.
- Precedent: `internal/content/adapters/inbound/handler.go` (routes, decode, the 202 comment on publication), `problem.go` (`statusFor`), `response.go`.
- `docs/adr/ADR-0025-newsletter-context.md` (decisions 1-10), `docs/adr/ADR-0022-content-editorial-vertical-slice.md` (decision 3), `docs/adr/ADR-0033-operator-surfaces-and-the-local-console.md` (decisions 2-4).
- `docs/aws-serverless/DOMAIN_AND_INTEGRATION_ARCHITECTURE.md` §6, §10, §12.
- `docs/current-platform/ROUTE_TO_OPERATION_DISPOSITION.md` §5.5, gap table, A-12.
- `docs/api/API_CATALOGUE.md` §4.12 — the target catalogue's newsletter rows, several marked NEW with no use case behind them.
- `docs/aws-serverless/TENANT_ACCESS_IMPLEMENTATION_PLAN.md` — the grant register rows.
- `test/localconsole/{console.go,operator.go,admission.go,stage_session.go,stage_review.go,stages.go,templates.go}` — the harness shape a stage plugs into.

### 2.1 Divergences from the earlier design

This document was first derived at an earlier commit, before the adapter existed. Re-derived against this branch, the following changed:

- `internal/newsletter/adapters/inbound` now exists. The nine routes, their statuses (201 for create, new version and rollback; 200 for the rest) and the fourteen codes below were checked against `Routes()` and `problem.go` and match the earlier design. One detail is the adapter's: a second JSON document after the first is refused under `invalid_request_body` with its own fixed message ("the request body carries more than one document"), as Content does.
- The console no longer refuses everything through a placeholder admission source. `test/localconsole/admission.go` seeds Tenant Management's in-memory store and answers admission through its real use case, one source per bounded context, and `newsletter` is among the contexts it seeds authority for. The Session stage shows the grants a selection returned; no console page shapes verbs by grant. The Assemble stage itself is not mounted yet, so the screens below name no page paths.

## 3. Actors

Grants are stated by Tenant Management on the admission decision (TEN-002, P-07). This context declares exactly three (`service.go`); none is added here.

| Actor | What the platform can prove | What they reach | Citation |
| --- | --- | --- | --- |
| Newsletter editor | Membership carrying `newsletter:edit` | create, new version, roll back, archive. Not approve, not record-as-sent. Reads only if the membership also carries `newsletter:read` — commands do not imply reads | `service.go`; register `TENANT_ACCESS_IMPLEMENTATION_PLAN.md` |
| Newsletter approver | Membership carrying `newsletter:approve` | approve, record as sent. Not create, version, roll back or archive. Needs `newsletter:read` to see the items an approval must name. Nothing in code stops one subject holding both grants and approving its own draft: the separation "can be required" (`service.go`) but is not enforced — a WP-0.3 register question | `service.go`; ADR-0025 decision 6 |
| Newsletter reader | Membership carrying `newsletter:read` | list, get, get version. No verbs — but the console does not hide them by grant: a missing grant is the same flat 403 as a failed admission (`service.go`), and although the Session stage shows the grants a selection returned, no console page holds a membership projection between requests | `service.go` |
| Tenant admin | `tenant:memberships:admin` (Tenant Management) | Memberships; no newsletter aggregate checks that grant | DIA §6 |
| Platform operator | `PlatformScope` | Refused on every route: "newsletters are tenant-owned; a platform context cannot act here". No `/v1/platform/...` route exists for this context and none is proposed | `service.go`; `document.go`; `keys.go` |
| System service | `IsSystem`, no membership, no grants | Reads only, confined to the scope it names (`scopeFor` skips `HasGrant`). Every one of the six commands — including create, new version, roll back and archive — is refused `model_may_not_approve` by `person`. Narrower than Content, where a system context reaches every command; stated as the code has it | `service.go` |
| Model | Not a principal | Authorship of a version only, via the `model` field, recorded with the person who asked ("a model never acts unasked"). Never an approval, send or archival (P-23, AI-005) | `value.go`; `document.go` |
| Newsletter recipient / reader community | Not modelled | Nothing. No screens. "There is no delivery. Sending is recorded, not performed" | ADR-0025 consequences |

## 4. The state machine is the interface

Reproduced from `internal/newsletter/domain/state.go`. "The table below is the whole specification: a pair absent from it is illegal, including every self-transition, so a retried command is refused rather than absorbed and an editor never believes an issue advanced when it did not" (`state.go`).

| From \ To | DRAFT | APPROVED | SENT | ARCHIVED |
| --- | --- | --- | --- | --- |
| DRAFT | — | legal (`Approve`) | — | legal (`Archive`) |
| APPROVED | legal (`AddVersion` / `RollBackTo`, via `append`) | — | legal (`MarkSent`) | legal (`Archive`) |
| SENT | — | — | — | legal (`Archive`) |
| ARCHIVED | — | — | — | — |

Four states (`state.go`): `DRAFT`, `APPROVED`, `SENT`, `ARCHIVED`. `ARCHIVED` is terminal (`IsTerminal`): no unarchive, and none is drawn. Versions stay readable after archival, "because deleting the record of what was sent would destroy the evidence" (`state.go`). `SENT` is terminal except for archival: "what readers received cannot be unsent, and a correction is a new issue" (`state.go`).

What the table does not say, and the screens must:

- **Two verbs are not transitions.** `AddVersion` (`document.go`) and `RollBackTo` on a `DRAFT` keep it `DRAFT` — `DRAFT → DRAFT` is absent from the table, and `append` assigns state directly without `CheckTransition`. Their legality is the guard at the top of each method in `document.go`: refused with `CodeVersionImmutable` on `SENT` and `ARCHIVED`. So they are offered on `DRAFT` and `APPROVED`, absent on `SENT` and `ARCHIVED`, and on `APPROVED` their effect is the table's `APPROVED → DRAFT`. This is the same exception the Content console makes for `revise` (`test/localconsole/stage_review.go`), and a console test for this stage must check both sources.
- **A new version after approval drops the approval and says so.** `append` withdraws the approval, returns to `DRAFT`, and emits `newsletter.approval.superseded.v1`: "content nobody approved must not inherit somebody's name" (`document.go`; ADR-0025 decision 4). The form says this before the button.
- **Approval binds exact bytes and exact items.** `Approve` checks the named version is the latest, the hash equals the stored hash, and the items `HoldsExactly` the version's (`document.go`). The interaction is "approve what I just read": the control carries the version number, hash and items read from the version route, read-only.
- **Every self-transition is absent.** The version check runs first in `load` (`service.go`) and the transition check second in the aggregate, so a second click from an unrefreshed page is `version_conflict`; `illegal_transition` appears only after the client re-read and acted again. Both are screen states; neither is optimistic success.
- **Every mutation of an existing document carries `expectedVersion`.** Create does not (`commands.go`): a create names no prior version, and the create form has no version control. In this application `expectedVersion: 0` skips the check and `commit` derives the expected value (`service.go`) — it means "whatever is there now", unlike Content's deterministic conflict. The console always sends the version it read; whether the adapter should refuse `0` is the context owner's contract question.
- **A conflict says only that you lost.** The application's detail names nothing the client sees; the wire message is fixed. The screen re-reads to find the difference and never auto-retries.
- **Recording a send answers 200, not 202.** Nothing is performed (ADR-0025: "Sending is recorded, not performed"); the commit is complete when the route answers. Copy says "recorded as sent", never "sent" (P-21).
- **Roll back is history, not deletion.** A rollback is a new version holding what an earlier one held, `derivedFrom` recorded (`document.go`); rolling back to the latest is refused because it "would change nothing".
- **Bounds the forms hold before the button goes live:** title 1..200 runes, one line (`value.go`); body 1..262144 bytes (`commands.go`); items 1..50, each an `art_` opaque id with a revision above 0, no article twice (`value.go`); at most 200 versions per document (`value.go`); ids are `nws_` + 22 lower-case Crockford characters (`docs/NAMING_AND_GUARDRAILS.md`), server-generated, never typed as navigation.

Two state axes exist and both are real (ADR-0022, DIA §4): the acquisition pipeline's run states and the editorial decision on `Article` are not this table. A "Status" column that mixed them with `DocumentState` would recreate the ambiguity ADR-0022 ended; the list shows only `DocumentState`.

## 5. Routes

Base path: `/v1/tenants/{tenantId}/newsletters`. The `{tenantId}` is an assertion checked against the admitted context by `AssertTenant` (`sharedkernel/tenantcontext.go`, `service.go`); it can only reject and never selects the tenant (ADR-0022 decision 3, P-07). Every route derives its context through `httpauth.TenantContextFor` and refuses identically (ADR-0033 decision 1). Bodies are strict, bounded JSON with unknown fields refused (Content precedent `handler.go`). No request carries an actor: the actor is the admitted subject (`commands.go`, ADR-0025 decision 7). Every response carries `Cache-Control: no-store`.

| Operation | Method and path | Use case | Grant | Success | Request | Response | Refusals | BOM row |
| --- | --- | --- | --- | --- | --- | --- | --- | --- |
| `newsletters.create` | `POST /` | `CreateNewsletter` | `newsletter:edit` | 201 | `title`, `newsletterId`?, `body`, `items[]{articleId,revision}`, `model`? — no `expectedVersion` | document | `unauthenticated`, `not_admitted`, `model_may_not_approve`, `invalid_request`, `invalid_request_body`, `newsletter_already_exists`, `internal_error` | **harness-only** (see below) |
| `newsletters.list` (G-17) | `GET /` | `ListNewsletters` | `newsletter:read` | 200 | `limit`? (25 default, 100 max), `cursor`? (verbatim) — no state filter | `items[]{newsletterId,title,state,latestVersion,versionCount,approvedBy,version}`, `nextCursor`? | `unauthenticated`, `not_admitted`, `internal_error` | FN-API-05 context path; target read on FN-API-01 (`API_CATALOGUE.md`) |
| `newsletters.get` (G-18) | `GET /{newsletterId}` | `GetNewsletter` | `newsletter:read` | 200 | — | document | `unauthenticated`, `not_admitted`, `invalid_request`, `newsletter_not_found`, `internal_error` | FN-API-05 context path; target read on FN-API-01 |
| `newsletters.versions.get` (unallocated) | `GET /{newsletterId}/versions/{number}` | `GetVersion` | `newsletter:read` | 200 | — | `number`, `contentHash`, `items[]`, `actor`, `model`, `byModel`, `derivedFrom`, `body` | `unauthenticated`, `not_admitted`, `invalid_request`, `invalid_version` (404 here), `newsletter_not_found`, `internal_error` | FN-API-05 context path; the catalogue allocates only `versions.list` |
| `newsletters.create-version` | `POST /{newsletterId}/versions` | `AddVersion` | `newsletter:edit` | 201 | `expectedVersion`, `body`, `items[]`, `model`? | document (state `DRAFT`, approval dropped) | `unauthenticated`, `not_admitted`, `model_may_not_approve`, `invalid_request`, `invalid_request_body`, `newsletter_not_found`, `version_conflict`, `version_immutable`, `invalid_version` (422: 200-version cap), `internal_error` | FN-API-05 (DIA §6) |
| `newsletters.rollback` | `POST /{newsletterId}/rollbacks` | `RollBack` | `newsletter:edit` | 201 | `expectedVersion`, `toVersion` | document (state `DRAFT`) | as create-version; `invalid_version` (422: no such version, or already latest) | FN-API-05 (`API_CATALOGUE.md`; disposition  folds it into create-version) |
| `newsletters.approve` | `POST /{newsletterId}/approval` | `Approve` | `newsletter:approve` | 200 | `expectedVersion`, `versionNumber`, `contentHash`, `items[]` | document (state `APPROVED`, `approvedBy` = subject) | `unauthenticated`, `not_admitted`, `model_may_not_approve`, `invalid_request`, `invalid_request_body`, `newsletter_not_found`, `version_conflict`, `illegal_transition`, `approval_stale`, `invalid_version`, `internal_error` | FN-API-05 (DIA §6, spelled `/approvals` there) |
| `newsletters.change-lifecycle` (G-20, sent) | `POST /{newsletterId}/sending` | `MarkSent` | `newsletter:approve` | 200 | `expectedVersion` | document (state `SENT`) | `unauthenticated`, `not_admitted`, `model_may_not_approve`, `invalid_request`, `invalid_request_body`, `newsletter_not_found`, `version_conflict`, `illegal_transition`, `approval_stale`, `not_approved`, `internal_error` | FN-API-05 (the catalogue's `manual-posted`) |
| `newsletters.change-lifecycle` (G-20, archived) | `POST /{newsletterId}/archival` | `Archive` | `newsletter:edit` | 200 | `expectedVersion`, `reason` | document (state `ARCHIVED`) | `unauthenticated`, `not_admitted`, `model_may_not_approve`, `invalid_request`, `invalid_request_body`, `newsletter_not_found`, `version_conflict`, `illegal_transition`, `internal_error` | FN-API-05 (the catalogue's `delete`; A-12) |

"document" is the wire shape of `DocumentResult` (`ports.go`): `newsletterId`, `title`, `state`, `latestVersion`, `latestHash`, `versionCount`, `approvedVersion`, `approvedBy`, `version`. It carries no timestamps although the aggregate holds them (`document.go`, `resultOf` at `service.go`) — a P-14 contract question for the context owner, not drawn here. Wire types are their own structs, separate from application results and domain aggregates (DDD-003; `response.go`).

Not a route, because no use case exists: `newsletters.versions.list` (G-19) — `GetVersion` returns one version, `DocumentResult` carries only `latestVersion` and `versionCount`, and `NewsletterDocument.Versions` (`document.go`) is unsurfaced. A history view is `versionCount` calls to the version route, and this document says so rather than drawing one box. Likewise absent: a `state` filter on the list, `newsletters.latest`, `newsletters.refine`, `newsletters.items.approval`, `newsletters.build` (`API_CATALOGUE.md`).

Divergences reported, not resolved: the tenant-addressable path family here (ADR-0022 decision 3; ADR-0033 decision 2) versus DIA §6's `/v1/newsletters/{id}`; `/approval` singular (Content precedent, one `Approval` value on the aggregate) versus `/approvals`; reads on the context path versus the catalogue's allocation to FN-API-01; `AddVersion` at 201 (the catalogue's ) versus Content's `/revisions` at 200.

## 6. Refusal set

The body is `{"code","message"}`, the message fixed and carrying no input, the cause in the log with the tenant as an attribute and never in the body (`problem.go`). Presentation is keyed on the code. Order in `statusFor` matters: the domain sentinels are matched before `application.ErrVersionConflict` and `application.ErrRefused`, because `translate` wraps `illegal_transition`, `approval_stale` and `version_immutable` under one application code (`service.go`) and `application.Error.Unwrap` exposes the cause to `errors.Is` (`application/errors.go`).

| Code | Status | Message | From |
| --- | --- | --- | --- |
| `unauthenticated` | 401 | the request carries no verified principal | `httpauth/tenant.go` (no or expired credential; a credential naming no subject) |
| `not_admitted` | 403 | the principal is not admitted to act on this resource (`httpauth`'s pre-handler text: "…to this tenant", `tenant.go`) | `httpauth.Refusal` (Admit or `NewTenantContext` failed); `application.ErrNotAdmitted` from `scopeFor` (unusable scope, `PlatformScope`, `AssertTenant` mismatch, missing grant) and `load` (scope mismatch); `domain.ErrInvalidScope` via `translate`; `sk.ErrScopeMismatch` |
| `newsletter_not_found` | 404 | no such newsletter in this scope | `application.ErrNotFound`: `Documents.Load` (`memory.go`, foreign tenant indistinguishable), `Documents.Save` row gone, `Bodies.Get` absent body (, integrity case) |
| `newsletter_already_exists` | 409 | a newsletter with that identifier already exists | `application.ErrAlreadyExists` (`memory.go`) |
| `version_conflict` | 409 | the newsletter has changed since the version this request names | `application.ErrVersionConflict` with no domain cause: `load` (`service.go`), `Documents.Save` (`memory.go`); `domain.ErrVersionConflict` (`Rehydrate`, stored version 0) |
| `illegal_transition` | 409 | the newsletter's state does not allow this operation | `domain.ErrIllegalTransition` from `CheckTransition` in `Approve`, `MarkSent`, `Archive`; `Rehydrate` of `SENT` without `sentAt` |
| `version_immutable` | 409 | a sent or archived newsletter takes no new versions; a correction is a new issue | `domain.ErrVersionImmutable` (`document.go`) |
| `approval_stale` | 409 | the version, content hash or items named are not what this newsletter holds | `domain.ErrApprovalStale` (`document.go`; `RehydrateApproval`) |
| `not_approved` | 409 | an unapproved newsletter cannot be recorded as sent | `domain.ErrNotApproved` (`document.go`; `Rehydrate`). Unreachable through a route while `Rehydrate` holds; kept so a domain change never falls to `internal_error` |
| `model_may_not_approve` | 403 | deciding what readers receive is a person's decision; no service principal holds that capability | `application.ErrModelMayNotApprove` from `person` on every command (`service.go`); `domain.ErrModelMayNotApprove` (`document.go`). 403 with its own code: the application says it "is not that the caller lacks a capability; it is that no capability exists" (`application/errors.go`), and the distinction leaks nothing about tenants. Unreachable from the console, whose credentials always name a subject |
| `invalid_version` | 422 on commands, 404 on `GET …/versions/{number}` | the version named does not exist, is already the latest, or the newsletter can hold no more versions | `domain.ErrInvalidVersion` (`document.go`; `Rehydrate` sequence). One code, two statuses — the `invalid_request_body` 400/413 precedent |
| `invalid_request` | 400 | the request is not a valid newsletter command | `application.ErrInvalidCommand` (id, title, body size, items, content-hash grammar, authorship); `domain.ErrInvalidId`, `ErrInvalidTitle`, `ErrInvalidItem` (already wrapped); `domain.ErrEmptyVersion` (0 or > 50 items), `ErrDuplicateItem` (matched by sentinel through `translate`'s default); `ErrInvalidActor` (not caller-triggerable) |
| `invalid_request_body` | 400 / 413 | the request body could not be read as this operation's contract | adapter decode: malformed JSON, unknown field, second document; `http.MaxBytesError` → 413 over 512 KiB. The version body bound (262144 bytes) is smaller, so an oversized body is normally `invalid_request` |
| `internal_error` | 500 | the request could not be completed | `application.ErrMisconfigured`; `application.ErrRefused` with no caller-attributable cause (`ContentStore` Put/Get, `Documents.List`, `outbound.KeyError`, the `GetVersion` body-hash mismatch at `service.go`); `domain.ErrUnknownState`; anything unmatched |

Admission failure collapses on purpose, into 403 and into 404 (`service.go`; `application/errors.go`). The UI must not compose them into "you lack `newsletter:approve`" or "this belongs to another tenant": that rebuilds the oracle the collapse removes. One sentence, one route back. Only `unauthenticated` means re-authenticate. There is no retryable-unchanged refusal on this surface (Content's `media_unavailable` has no counterpart here); `internal_error` is the only one that is not the operator's to fix, and it earns "try again" with the cause in the log — redacted per UX-002, never the body, never a prompt.

## 7. Screens

Screens are for the local operator console (`test/localconsole`, ADR-0033 decision 4): stdlib `html/template` pages, no client-side script, a strict CSP, every action a request to a mounted `/v1` route through `Console.call` (`console.go`), and every refusal rendered from the code the route answered (`refusalCopy`, `console.go`, plus whatever the stage adds through `RefusalCopy()`). The console mounts this context's `Routes()` when its stage is added; the stage's slug and page paths are the harness's choice and are not named here. The tenant never appears in a page path; it appears only in the `/v1` route the page calls, as the assertion, taken from the operator's navigation choice that admission re-derives on every request (`operator.go`). Switching tenant is picking another operator (a new credential): on switch, every cached list, cursor and open detail is dropped (TEN-002). The banner renders the chosen tenant id in code font as an identifier (`templates.go`), never as a name; no aggregate carries a tenant display name.

Verbs are read from the domain at request time — `domain.AllDocumentStates` and `domain.CheckTransition(from, to) == nil` for the table pairs, plus the two version-append verbs where the aggregate's guard would not refuse — never from a hand-kept list. An action that would be refused by state is not offered: an `ARCHIVED` newsletter gets no verbs, not four disabled buttons. Grant-shaped hiding is not done today (flat 403; no page holds a membership projection), so a read-only membership sees state-derived verbs and receives `not_admitted` — said on the stage panel.

### `assemble_stage` — the stage panel

Purpose: the ASSEMBLE entry in the pipeline navigation (Acquire, Normalize, Deduplicate, Review, Assemble). It names the context, reproduces the four states and the legal pairs from the domain package, links to the list, and states what evidence is missing: a console test proving its verbs equal the table's pairs plus the two guarded version verbs. It issues no command.

Reads: none. Commands: none.

Verbs by state (informational, from the table plus guards): `DRAFT` — approve, archive, new version, roll back (when `versionCount >= 2`); `APPROVED` — record as sent, archive, new version (→ `DRAFT`, drops the approval), roll back (→ `DRAFT`, same); `SENT` — archive; `ARCHIVED` — none.

Empty state: "No operator is selected. Reads and commands both need one: a route with no verified principal answers 401 unauthenticated." Conflict state: not applicable; the panel issues no command.

### `assemble_list` — newsletters

Purpose: one page of this tenant's newsletters, every state together, ordered by opaque id (the route offers no state filter and no time order — `memory.go`). Rows link to the detail and carry `title`, `state` badge, `latestVersion` of `versionCount`, `approvedBy` (empty when none), `version`. The page may group rows by state client-side; it cannot ask the route for one state. Page size is a bounded choice, never free text. `nextCursor` is passed back verbatim and never rendered.

Reads: `GET …/newsletters?limit=50[&cursor=…]`.

Commands: create (`POST …/newsletters`) — title, body, items (article id + revision, 1..50; the form may be seeded from the Review stage's `GET …/articles?state=APPROVED` with each article's `currentRevision`, a convenience that shapes input; the route enforces only the grammar, because Newsletter has no port to Content), optional `model`. No version control on the create form.

Verbs by state on rows: none in any state. Every other command needs the `expectedVersion` of a freshly read detail, and approve needs the version's items, which the summary does not carry.

Empty state: "No newsletters in this tenant yet. A newsletter is created together with its first version; there is no empty newsletter. Create one below — a newsletter that belongs to another tenant is simply not here."

Conflict state: not applicable on the list; a caller-supplied id that already exists answers `newsletter_already_exists` beside the id field, never as success.

Refusal copy: `unauthenticated` → "No operator is selected, or the selection has expired. Pick an operator to continue." `not_admitted` → "This operator is not admitted to act in this tenant right now, or the membership lacks the grant this action needs. Tenant Management decides that; the console cannot say which." `newsletter_already_exists` → "A newsletter with that identifier already exists in this tenant. Leave the identifier empty and the route mints one." `invalid_request` → "Not a valid newsletter command: a title is one line of at most 200 characters, a body is 1 to 262144 bytes, items are 1 to 50 article ids each with a revision above 0, no article twice." `invalid_request_body` → "The request body did not match the route's contract (413: over 512 KiB)." `model_may_not_approve` → "A service principal may not create a newsletter. Every write here names a person; this operator is not one." `internal_error` → "The route could not complete the request. Nothing was recorded. Try again; if it repeats, the console log has the cause."

### `assemble_detail` — one newsletter

Purpose: the document and its latest version together. Header: title, id, state badge, `version` (the concurrency counter, held in every form as a hidden `expectedVersion`), `latestVersion` of `versionCount`, `approvedVersion` and `approvedBy` when present. Latest version panel: `contentHash`, items (article id and revision, each a link to `/review/{articleId}` — a link, not a join), provenance line — "written by <actor>" or "model-written by <model>, requested by <actor>" from `byModel` — beside the body, never into it (P-23), and the body as escaped text. History: links numbered 1..`versionCount` to the version screen (no route lists versions). The text is never editable in place: "Versions are append-only. There is no method that edits one" (`document.go`); a change is a new version with its own provenance.

Reads: `GET …/newsletters/{id}`, then `GET …/newsletters/{id}/versions/{latestVersion}`.

Commands and their forms:
- new version (`POST …/versions`): body, items, optional model. On `APPROVED` the form says, before the button, that this returns the issue to `DRAFT` and drops the approval.
- roll back (`POST …/rollbacks`): `toVersion` chosen from 1..`latestVersion − 1`; offered only when `versionCount >= 2`. Same warning on `APPROVED`.
- approve (`POST …/approval`): `versionNumber`, `contentHash` and the item list are read-only fields filled from the version read — "approve what I just read". Copy: "The approval binds this exact version, hash and item set to your name. If a newer version exists the route refuses and the page re-reads."
- record as sent (`POST …/sending`): copy says "records that the approved version went to readers; the route performs nothing and answers 200 when the record is committed."
- archive (`POST …/archival`): reason (free text). Copy: "Terminal. An archived newsletter gets no verbs; its versions stay readable."

Verbs by state: `DRAFT` — new_version, roll_back (when `versionCount >= 2`), approve, archive. `APPROVED` — new_version, roll_back (when `versionCount >= 2`), mark_sent, archive. `SENT` — archive. `ARCHIVED` — none.

Empty state (no verbs): "Nothing to do. ARCHIVED is terminal; the table allows no transition from it. The versions stay readable below, because deleting the record of what was sent would destroy the evidence."

Conflict state (`version_conflict`): "This newsletter changed since the page was loaded: the version this page acted from is no longer current. Reload it and decide again against what is there now. Your unsent text is kept in the form; the console never retries with the newer version on your behalf, because a silent retry would attach your name to content you did not read." `approval_stale` gets different copy, as `revision_mismatch` does in Content: "The version, content hash or items you approved are not what this newsletter holds now. Read the latest version again and decide again."

Refusal copy (in addition to the list's): `newsletter_not_found` → "There is no newsletter with that identifier in this tenant." `illegal_transition` → "The newsletter's state no longer allows this action. The page you acted from was stale; it has been reloaded." `version_immutable` → "A sent or archived newsletter takes no new versions. A correction is a new issue: create one." `not_approved` → "This newsletter carries no approval, so it cannot be recorded as sent. The route should not have let it reach this state; the console log has the cause." `invalid_version` → "The version named does not exist, is already the latest, or the newsletter has reached its limit of 200 versions and needs to become a new issue." `model_may_not_approve` → "Deciding what readers receive is a person's decision. This operator is a service principal, and no grant lets a machine decide."

### `assemble_version` — one version

Purpose: one version by number — `number`, `contentHash`, items with exact revisions, provenance (`actor`, `model`, `byModel`), `derivedFrom` ("a rollback of version N" when non-zero), and the body as escaped text in a `<pre>`, never HTML (`DEVELOPMENT_PLAN.md` §8.3). Reads the document as well so that "roll back to this version" is offered only where the aggregate would accept it and carries the document's `expectedVersion`.

Reads: `GET …/newsletters/{id}`, `GET …/newsletters/{id}/versions/{number}`.

Commands: roll back to this version (`POST …/rollbacks` with `toVersion = number`).

Verbs by state: `DRAFT` — roll_back (when `number < latestVersion`). `APPROVED` — roll_back (when `number < latestVersion`; returns to `DRAFT` and drops the approval, said before the button). `SENT` — none. `ARCHIVED` — none.

Empty state: "There is no empty version: a version holds at least one article and its body. A number outside 1..versionCount answers invalid_version." Conflict state: "This newsletter changed since the page was loaded, so the rollback was refused rather than applied to a document you had not seen. Reload the newsletter and decide again."

Refusal copy: `invalid_version` → "This newsletter has no such version. Versions are numbered from 1 to the count shown on the newsletter." `newsletter_not_found` → "There is no newsletter with that identifier in this tenant, or this version's body is missing from the store — the second is an integrity failure; the console log has the cause." `version_immutable` → "A sent or archived newsletter takes no new versions, so it cannot be rolled back. A correction is a new issue." `internal_error` → "If the stored body no longer hashes to what this version records, the route refuses to show it rather than show content the approval never bound." Others as on the detail.

### Information architecture, in one line

Pipeline → Assemble (stage panel) → newsletters (one cross-state page, bounded page size, cursor verbatim) → newsletter (document + latest version + verbs by state) → version N (read; roll back where legal). Tenant switch = pick another operator; drop everything. No inbox across states is drawn, because the route has no state filter and the list is one call per page, not N.

## 8. What is harness-only and why

- `POST /v1/tenants/{tenantId}/newsletters` → `CreateNewsletter`. The target's `POST /v1/newsletters` is `newsletters.build`, a 202 `CommandAccepted` onto Q-07 carrying CMD-NWS-001 (`docs/api/API_CATALOGUE.md`), and CMD-NWS-001 has no Go type (`contracts/commands/commands.go` has none). The slice's synchronous, person-authored `Draft` is what `test/pipeline`'s ASSEMBLE stage calls today (`orchestrated_test.go`) and is the only way the console can seed a document over the in-memory adapters. The adapter exposes it; this document marks it harness-only and never presents it as a target route (ADR-0033 decision 2). Whether a synchronous create survives beside the build is WP-6.1's question.

The console itself is harness-only by construction (ADR-0033 decision 4): no BOM ID, never built by `make build-arm64`, refuses to start under a deployed-runtime marker (`main.go`), not the §8.3 dashboard.

## 9. What this does not decide

Everything here is Proposed (P-03). This document reports; the owners decide.

- **Grants.** Three exist (`service.go`). Whether the drafter may approve its own issue (both grants on one membership) is enforced nowhere and is a WP-0.3 register question with a named owner; G0 evidence row 5 is still `No`. No grant is proposed here.
- **Roles.** "Editor", "approver" and "reader" above are names for grant-holders, not roles the platform models. A chief editor, a newsletter manager, or any narrower grant would be a WP-0.3 proposal.
- **The system row.** A system principal reads and is refused every write. Whether that is the intended scope or should narrow to a command family (a build worker that creates a model-written draft, for instance) is the context owner's call; today the code refuses it.
- **Path family and naming.** `/v1/tenants/{tenantId}/newsletters` versus DIA §6's `/v1/newsletters/{id}`; `/approval` versus `/approvals`; `/sending` and `/rollbacks` as sub-resource names; reads on the context path versus FN-API-01. The disposition owner and WP-0.1 resolve these; this document cites both sides.
- **Operation identifiers.** `newsletters.create` and `newsletters.versions.get` are unallocated. Identifiers are allocated from `main` after rebasing and never renumbered (AGENTS.md); the names here are placeholders in a Proposed document.
- **Contract shape (P-14, DDD-003).** Timestamps absent from `DocumentResult`; the body's media type; whether `expectedVersion: 0` should be refused at the adapter; whether the `GetVersion` integrity refusal deserves its own application code; whether `DocumentSummary` should carry the latest version's `byModel` so the list can badge provenance. Each is the context owner's, to be guarded by golden fixtures for the wire shapes, which the adapter does not carry yet.
- **`newsletters.versions.list` (G-19).** Needs a `Service` method that does not exist. Not drawn.
- **The catalogue's NEW rows** — `build`, `refine`, `items.approval`, `latest`, `manual-posted` as a separate operation — have no use case in this context and were not requested; `refine` is a CMD-AI-001 model task the gateway does not yet call (`TENANT_ACCESS_IMPLEMENTATION_PLAN.md`).
- **Delivery.** Nothing sends anything. `MarkSent` records; Publishing owns approval and irreversible delivery of external posts (disposition §3.2,). No delivery affordance exists here and none is drawn.
- **Reader, comment or community surfaces.** No context owns reader-generated content. None is drawn.
- **Gate outcomes.** G0 is `Not held` (`docs/gates/G0.md`). ADR-0025 and ADR-0033 are Proposed. Nothing in this document, and nothing that runs from it, is evidence that any gate passed.

Evidence in hand: the inbound adapter with `TestTenantIsolation*` through the routes (`internal/newsletter/adapters/inbound/tenant_isolation_test.go`), and Tenant Management's in-process admission wired into the console (`test/localconsole/admission.go`). Evidence still missing before this surface can be more than a derivation: golden fixtures for the wire shapes, the Assemble stage in the console, and a console test proving its pages offer exactly the table's pairs plus the two guarded version verbs.
