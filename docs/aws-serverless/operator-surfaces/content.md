# Content and editorial operator surface

Status: Proposed

Last reviewed: 2026-10-07

This document is derived from the Content and editorial context's code under
[ADR-0033](../../adr/ADR-0033-operator-surfaces-and-the-local-console.md)
(Proposed), decision 3. The code was written under the ADR-0021
implementation exception and ADR-0022; `docs/gates/G0.md` reads
`Status: Not held`. Nothing here is live, deployed or gate evidence, and the
Node.js/MongoDB platform remains the sole authority for every binding (P-02,
P-03). A verb, state, role or code absent from the code is absent from this
surface.

Pipeline position: REVIEW. BOM deployable: FN-API-16 `content-editorial-api`
(`docs/aws-serverless/BILL_OF_MATERIALS.md`, FN-API row: "Content and
editorial commands and queries under `/v1/tenants/{tenantId}/articles`"),
whose composition root is `cmd/content-editorial-api/main.go`, the one
deployable the repository holds. The inbound HTTP adapter is
`internal/content/adapters/inbound`; it is the precedent every other
context's adapter was built to (ADR-0033 decision 2). The local console at
`test/localconsole` mounts this context's `Routes()` through its Review
stage (`stage_review.go`) and admits through Tenant Management's real use
case over its in-memory store.

## 1. Purpose

Content holds a tenant's articles: an `Article` is an append-only history of
revisions with one editorial state, an approval that binds one exact revision,
content hash and cover asset, and a publication that consumes that approval.
A person decides; a model proposes. The operator's job on this surface is to
move an article through review — submit, reject, approve, withdraw, publish,
archive — and to revise a draft. Every decision names the person who made it,
and no decision can outlive the revision it was made against.

## 2. Authoritative sources

| Kind | Path |
| --- | --- |
| The transition table (the specification) | `internal/content/domain/state.go` |
| The aggregate: guard order, revisions, approval, publication, enrichment | `internal/content/domain/article.go` |
| Value rules (article id, headline, body, locale, actor, content hash, media correlation, revision number) | `internal/content/domain/value.go` |
| Domain error register | `internal/content/domain/errors.go` |
| Domain events and their integration projection | `internal/content/domain/events.go`, `internal/content/adapters/outbound/integration.go` |
| Use cases, grants, `scopeFor`, `mutate`, the two queries | `internal/content/application/service.go` |
| Command and result shapes; ports | `internal/content/application/commands.go`, `ports.go` |
| Application error register | `internal/content/application/errors.go` |
| Routes, request bodies and the bounded decoder | `internal/content/adapters/inbound/handler.go` |
| The closed refusal set and its mapping order | `internal/content/adapters/inbound/problem.go` |
| Wire types | `internal/content/adapters/inbound/response.go` |
| The ports every adapter shares, kept here as aliases | `internal/content/adapters/inbound/principals.go`, `internal/platform/httpauth/{principal.go,tenant.go}` |
| The bounded strict decoder, response headers, logged-cause rendering and page-limit parser every adapter shares (`causeFor` in `problem.go` supplies this context's typed errors) | `internal/platform/httpjson` |
| The local development principal source (ADR-0029) | `internal/content/adapters/inbound/localtoken.go` |
| The raw-item seam from Acquisition (an event handler, not a route) | `internal/content/adapters/inbound/rawitem.go` |
| Memory repository, keys and records | `internal/content/adapters/outbound/{memory.go,keys.go,record.go}`, golden fixtures under `testdata` |
| The admission client for FN-API-11 | `internal/content/adapters/outbound/admission.go` |
| The cover-asset gateways: the empty one and the development allowlist | `internal/content/adapters/outbound/developmentmedia.go` |
| Isolation fixtures | `internal/content/application/tenant_isolation_test.go`, `internal/content/adapters/outbound/tenant_isolation_test.go`, `internal/content/adapters/inbound/tenant_isolation_test.go` |
| The composition root and its configuration | `cmd/content-editorial-api/main.go` |
| Sealed page cursors: the key ring port, the development key source, seal and open (DKP-17) | `internal/platform/cursor/{keyring.go,token.go}`; fixtures in `test/editorial/cursor_test.go` |
| The console's review stage: verbs from the table at request time | `test/localconsole/stage_review.go`; `TestTheReviewStageOffersExactlyTheTransitionTablesVerbs` in `test/localconsole/main_test.go` |
| Decisions | `docs/adr/ADR-0022-content-editorial-vertical-slice.md` (decisions 1, 3, 4, 6), `docs/adr/ADR-0026-pipeline-seams.md`, `docs/adr/ADR-0029-local-development-principal-source.md`, ADR-0033 |
| Target operations and dispositions | `docs/aws-serverless/DOMAIN_AND_INTEGRATION_ARCHITECTURE.md` §6; `docs/api/API_CATALOGUE.md` §4.7 (`articles.*`); `docs/aws-serverless/TENANT_ACCESS_IMPLEMENTATION_PLAN.md` §3.2 |
| Rule for deriving a surface | `.claude/agents/ev-ux-researcher.md`, `.claude/agents/ev-ui-designer.md`; ADR-0033 |

## 3. Actors

The application declares two grants and no more (`service.go`):
`GrantRead = "news:read"` for the two queries and
`GrantEditorial = "editorial:review"` for every mutation, drafting and a
model's enrichment included. The register gives Content one write grant, so
whether approval and publication deserve a narrower grant than drafting is a
WP-0.3 question; the code says inventing one "would add to the register
without its owner". `scopeFor` refuses a missing grant exactly like a failed
admission, so a caller cannot learn its own membership by comparing errors.

| Actor | What the platform can prove | What they reach |
| --- | --- | --- |
| Editor (`editorial:review`) | Membership carrying the grant, stated by Tenant Management on the admission decision, checked in `scopeFor` | Draft, revise, submit, reject, approve, withdraw approval, publish, archive, and the enrichment route. The reads only if the same membership also carries `news:read`: a write grant never implies a read grant |
| Reader (`news:read`) | Membership carrying the grant | The listing by state and the single article, body included. No verbs |
| The person a decision names | The admitted subject. No command a route reaches carries an actor: `Draft` and `Revise` record `tctx.Subject()` as the author, and every transition takes its actor from `person(tctx)`, which parses the subject (200 bytes at most, `ParseActorId`). A body naming `actorId` is refused as `invalid_request_body` | Nothing beyond the admitted membership. One member cannot record a draft or a decision as another (P-07, P-21; the rule ADR-0025 decision 7 and ADR-0027 decision 8 set for the later contexts) |
| Model | Not a principal. A draft or revision carrying `model{provider, model, mode}` records model provenance in place of the actor (`provenanceFor`); an enrichment must carry it | Authorship of a revision, and a proposal against a `DRAFT` or `UNDER_REVIEW` article. Never a decision: `ProposeEnrichment` changes no state, and an approved or published article takes no proposal at all (`model_may_not_decide`). P-23, AI-005 |
| System service | `IsSystem`: no membership, so no grants. `scopeFor` skips the grant check and confines the context to the scope it names; the comment says narrowing it to one command family "is not yet implemented here" | Both reads, `Draft`, `Revise`, `NormalizeRawItem` and the enrichment route in the scope it names. A draft or revision it writes carries service provenance naming the service, read from the context (`provenanceFor`), never a person's. Never a transition: `person(tctx)` refuses a service principal as `not_admitted` before the aggregate, the Media gateway or the store is asked (`TestTenantIsolationNoServiceOrPlatformPrincipalMakesAnEditorialDecision`). Still wider than P-07's one command family; reported, not drawn as narrowed |
| Platform operator | `PlatformScope` | Nothing: "editorial work is tenant-owned; a platform context cannot act here" (`scopeFor`) |
| Tenant admin | `tenant:memberships:admin` (Tenant Management) | No editorial aggregate; refused flat `403` |
| Local console operator (harness) | ADR-0029 local development credential: subject and session, no authority (`test/localconsole/operator.go`; `localtoken.go`). Admission is Tenant Management's real use case over the store the console seeds at start (`test/localconsole/admission.go`): every configured subject is a member of every configured tenant, carrying `tenanttest.FullGrants` or, for a subject whose name contains "reader", only the `:read` grants | Both grants for an ordinary subject; `news:read` alone for a reader, who sees the pages and receives `not_admitted` on every verb |
| Public reader | Not modelled in the target | Nothing; no screens |

## 4. The state machine is the interface

Reproduced from `internal/content/domain/state.go`. The file's own comment:
"A pair absent from this table is illegal, including every self-transition: a
repeated command is refused rather than absorbed, so an operator or a retry
never believes it did something it did not do."

```go
var transitions = map[EditorialState]map[EditorialState]EditorialAction{
	StateDraft: {
		StateUnderReview: ActionSubmitForReview,
		StateArchived:    ActionArchive,
	},
	StateUnderReview: {
		StateDraft:    ActionReject,
		StateApproved: ActionApprove,
	},
	StateApproved: {
		// Withdrawal is the only way back, and it invalidates the approval:
		// an approval binds an exact revision and cannot outlive it.
		StateDraft:     ActionWithdrawApproval,
		StatePublished: ActionPublish,
	},
	StatePublished: {
		StateArchived: ActionArchive,
	},
	// ARCHIVED is terminal. A published article that needs changing gets a new
	// revision with its own provenance; it is never edited in place.
	StateArchived: {},
}
```

| From | To | Action | Aggregate method | Route on this surface |
| --- | --- | --- | --- | --- |
| (none) | `DRAFT` | — | `DraftArticle`; `DraftArticleFrom` with an origin (the raw-item seam) | `POST .../articles` |
| `DRAFT` | `UNDER_REVIEW` | `submit_for_review` | `SubmitForReview(actor)` | `POST .../submit-for-review` |
| `DRAFT` | `ARCHIVED` | `archive` | `Archive(actor)` | `POST .../archival` |
| `UNDER_REVIEW` | `DRAFT` | `reject` | `Reject(actor, reason)` | `POST .../rejection` |
| `UNDER_REVIEW` | `APPROVED` | `approve` | `Approve(actor, revision, hash, cover)` | `POST .../approval` |
| `APPROVED` | `DRAFT` | `withdraw_approval` | `WithdrawApproval(actor)` | `DELETE .../approval` |
| `APPROVED` | `PUBLISHED` | `publish` | `Publish(actor, publishAt)` | `POST .../publication` |
| `PUBLISHED` | `ARCHIVED` | `archive` | `Archive(actor)` | `POST .../archival` |
| `ARCHIVED` | anything | none: terminal | — | no verbs |

Seven legal pairs of twenty-five; every self-transition absent.
`domain.Transition(from, to)` and `domain.AllEditorialStates` are what the
console reads at request time (`verbsFor` in `stage_review.go`), and
`TestTheReviewStageOffersExactlyTheTransitionTablesVerbs` proves the verbs a
detail page offers equal the table's pairs and that each has a route.

What the table alone does not say, all in `article.go`:

- **Guard order.** Every command runs `guard` first: the expected version is
  compared before the transition is checked, so a second click from a stale
  page is `version_conflict`, and `illegal_transition` appears only once the
  client has re-read and sent the current version with a verb the state
  forbids. Both are screen states; neither is auto-retried.
- **Two verbs are not transitions.** `Revise` keeps the state and appends a
  revision; it is legal only in `DRAFT` and is refused elsewhere as
  `not_editable`, not `illegal_transition`. `ProposeEnrichment` keeps the
  state, bumps the version, and is legal only in `DRAFT` and `UNDER_REVIEW`;
  elsewhere it is `model_may_not_decide`, because "model output is advisory
  and cannot revisit a human decision". The console offers revise on a draft
  through a separate flag (`Revisable`), never as a table verb, and offers
  enrichment on no page.
- **An approval binds exact bytes.** `Approve` refuses a revision number or
  content hash that is not the current revision's (`revision_mismatch`),
  requires a cover asset, and the use case asks the `MediaGateway` first
  whether that cover is validated in the same scope (`cover_asset_required`
  when it is not; `media_unavailable` when the gateway cannot answer). A
  revision after approval is impossible by the table (`APPROVED` is not
  `DRAFT`), so an approval never outlives its revision; withdrawal is the
  only way back and discards it.
- **Publication consumes the approval.** `Publish` needs a live approval and
  an explicit `publishAt` at or after the approval's decision time
  (`publish_time_required`); the published revision, hash and cover are the
  approved ones, whatever the article holds later. The route answers `202`:
  a receipt of committed intent, never a claim about the outside world
  (P-21, UX-001).
- **Every mutation of an existing article carries `expectedVersion`**, and
  `mutate` compares it for equality: `0` is a deterministic conflict, never a
  wildcard. A create names no prior version.
- **Bounds the forms hold:** headline at most 200 runes; body at most
  200000 bytes; locale one of `en` or `tr`; article ids are `art_` plus the
  opaque body, server-minted when the body omits one. No form names an
  actor: the route records the admitted subject.

Two state axes exist and both are real (ADR-0022 decision 1): the
acquisition pipeline's run states are not this table, and a "Status" column
mixing them would recreate the ambiguity ADR-0022 ended. Only
`EditorialState` appears on these screens.

## 5. Routes

Tenant-owned routes are under `/v1/tenants/{tenantId}/articles` (ADR-0022
decision 3; ADR-0033 decision 2). `{tenantId}` "is an assertion checked
against the admitted context, never the thing that selects the tenant"
(`Routes` in `handler.go`; P-07; TEN-002): `httpauth.TenantContextFor`
derives the context, and every use case re-asserts the path value against
it. Every command body is decoded strictly and bounded (`decode`): an unknown
field or a second document is `invalid_request_body`; over
`DefaultMaxBodyBytes` (512 KiB, configurable) is `413` with the same code.
Every answer carries `Content-Type: application/json; charset=utf-8`,
`Cache-Control: no-store` and `X-Content-Type-Options: nosniff`.

| Operation | Method and path | Use case | Grant | Success | Request | Response | Refusals | BOM row |
| --- | --- | --- | --- | --- | --- | --- | --- | --- |
| draft (no catalogue operation) | `POST .../articles` | `Draft` | `editorial:review` | 201 | `articleId`?, `headline`, `body`, `locale`, `model`?{`provider`,`model`,`mode`} | article | `unauthenticated`, `not_admitted`, `invalid_request_body`, `invalid_request`, `article_already_exists`, `internal_error` | FN-API-16 |
| `articles.list` | `GET .../articles?state=&limit=&cursor=` | `ListByState` | `news:read` | 200 | `state` (required; one of the five), `limit` (default 25, at most 100), `cursor` (opaque, sealed; bound to the tenant and the `state`) | `items[]{articleId, headline, locale, state, version, currentRevision, contentHash}`, `nextCursor`? | `unauthenticated`, `not_admitted`, `invalid_request`, `internal_error` | FN-API-16 (the catalogue's target read is FN-API-01 `query-api`; see below) |
| `articles.get` | `GET .../articles/{articleId}` | `GetArticle` | `news:read` | 200 | — | article view | `unauthenticated`, `not_admitted`, `invalid_request`, `article_not_found`, `internal_error` | FN-API-16 (the catalogue's target read is FN-API-01) |
| revise (no catalogue operation) | `POST .../articles/{articleId}/revisions` | `Revise` | `editorial:review` | 200 | `expectedVersion`, `headline`, `body`, `locale`, `model`? | article | `unauthenticated`, `not_admitted`, `invalid_request_body`, `invalid_request`, `article_not_found`, `version_conflict`, `not_editable`, `internal_error` | FN-API-16 |
| `articles.review` (submit) | `POST .../articles/{articleId}/submit-for-review` | `SubmitForReview` | `editorial:review` | 200 | `expectedVersion`, `reason`? (ignored) | article | `unauthenticated`, `not_admitted`, `invalid_request_body`, `invalid_request`, `article_not_found`, `version_conflict`, `illegal_transition`, `internal_error` | FN-API-16 |
| `articles.review` (reject) | `POST .../articles/{articleId}/rejection` | `Reject` | `editorial:review` | 200 | `expectedVersion`, `reason` | article | as submit | FN-API-16 |
| `articles.review` (approve) | `POST .../articles/{articleId}/approval` | `Approve` | `editorial:review` | 200 | `expectedVersion`, `revision`, `contentHash`, `coverAsset` | article | as submit plus `revision_mismatch`, `cover_asset_required`, `media_unavailable` | FN-API-16 |
| `articles.review` (withdraw) | `DELETE .../articles/{articleId}/approval` | `WithdrawApproval` | `editorial:review` | 200 | `expectedVersion` (a bodied `DELETE`) | article | as submit | FN-API-16 |
| `articles.review` (publish) | `POST .../articles/{articleId}/publication` | `Publish` | `editorial:review` | 202 | `expectedVersion`, `publishAt` (RFC 3339) | article, state `PUBLISHED` | as submit plus `publish_time_required` | FN-API-16 |
| `articles.review` (archive) | `POST .../articles/{articleId}/archival` | `Archive` | `editorial:review` | 200 | `expectedVersion` | article, state `ARCHIVED` | as submit | FN-API-16 |
| `articles.enrichments.request` | `POST .../articles/{articleId}/enrichments` | `ProposeEnrichment` | `editorial:review` | 200 | `expectedVersion`, `proposal`, `model`{`provider`,`model`,`mode`} (required) | article, state unchanged, version advanced | `unauthenticated`, `not_admitted`, `invalid_request_body`, `invalid_request`, `article_not_found`, `version_conflict`, `model_may_not_decide`, `internal_error` | FN-API-16 |

"article" is `articleResponse` (`response.go`): `articleId`, `state`,
`version`, `currentRevision`, `contentHash`. "article view" adds `headline`,
`body`, `locale`, `revisionCount`, `createdAt`, `updatedAt`, `approved`,
`approvedAt`?, `published`, `publishedAt`?, `coverAsset`?. Wire types are
their own structs, separate from application results and domain aggregates
(DDD-003).

Notes that bind the routes:

- **`state` is required on the listing.** `ListByState` parses it with
  `ParseEditorialState`, so an absent or unknown state is `invalid_request`,
  not "every state". The console asks for `DRAFT` when no tab is chosen.
- **The cursor** is opaque and signed (NFR-CAP-009; data key design slice
  DKP-17). The repository's own cursor, a state index sort key, never leaves
  the inbound adapter: `list` seals it with `internal/platform/cursor` into
  unpadded base64url of a version byte, the signing key's id, the inner
  cursor and an HMAC-SHA256 over the version, the key id, the admitted scope,
  the listing name `content.articles.list`, the requested `state` and the
  inner cursor. An incoming cursor is opened under the admitted scope and the
  requested `state` before the use case runs. A forged, truncated,
  non-canonical or garbage cursor, one issued to another tenant, one issued
  for another `state`, and one signed by a key the ring has retired are all
  `invalid_request`; the cause is logged, never returned. `limit` is not
  bound, so a client may change the page size between pages. Pass the cursor
  back verbatim, never render or parse it, and drop it on tenant switch.
  Keys come from `CONTENT_API_CURSOR_KEY` (the signing key) and
  `CONTENT_API_CURSOR_PREVIOUS_KEYS` (keys that still verify during a
  rotation), each `<keyId>:<hex material>` with at least 32 bytes; neither
  is ever committed. The deployable does not start without a signing key,
  and in a deployed runtime it does not start at all until a secret-store key
  ring exists: the environment is the development key source only.
- **`articles.review` is six sub-resources here.** The catalogue's one
  `POST /v1/articles/{articleId}/reviews` with a body naming the transition
  is served as one route per transition, so the verb is in the route pattern
  the refusal log records; `TENANT_ACCESS_IMPLEMENTATION_PLAN.md` §3.2 records
  the implemented shape.
- **The enrichment route is synchronous.** The catalogue's
  `articles.enrichments.request` answers `202 CommandAccepted` onto Q-03
  carrying CMD-CNT-001 and is the model gateway's entry; this route records a
  proposal a caller already holds and answers `200`. No gateway exists in
  this repository, so the console offers no page for it.
- **Deployable divergence.** The catalogue and DIA §6 place `articles.review`
  and the enrichment request on FN-API-03 `content-api` and the reads on
  FN-API-01 `query-api`; the BOM's FN-API-16 row serves all of them under
  `/v1/tenants/{tenantId}/articles`, and the reads come from the context's own
  repository, not a projection. Reported; the BOM owner reconciles.
- **Path family.** The catalogue's `/v1/articles/...` has no tenant segment;
  ADR-0022 decision 3 put the segment in, as Media did, and the catalogue's
  finding F-1 records the question for WP-7A.0.
- **Not a route:** `NormalizeRawItem`, the seam from Acquisition, is an event
  handler (`rawitem.go`, `RawItemNormalizer`) consuming the raw-item-accepted
  fact and fetching the bytes through a `RawItemBodies` port; it is wired only
  in `test/pipeline` and `cmd/pipeline-worker`. The article it creates carries
  service provenance naming the configured normalizer (`NormalizedBy`), by
  construction of the use case, whoever's context the run was admitted under
  (`TestTenantIsolationNormalizationIsRecordedAsTheServiceNeverAPerson`).
  After the hash check it reads either the `{headline, body, locale}` JSON
  shape or one RSS item or Atom entry (`feedentry.go`, ADR-0035), and takes
  the locale from the item, else from the source's declaration on the fact,
  else refuses; it is wired in the console's harness Relay too. Nothing in the catalogue's `articles.*` rows beyond
  those above has a use case: no variants, no backfill, no stats.

## 6. Refusal set

Closed, in `internal/content/adapters/inbound/problem.go`: the body is
`{"code","message"}`; the message is fixed and carries no input, key, prompt,
token or article body; the cause goes to the log with the route as an
attribute. Presentation is keyed on the code. `statusFor` tests admission
first, then the application and domain sentinels in the order below, then
any other `*domain.Error` as `invalid_request`, and anything else as
`internal_error`.

| Code | Status | Message | From |
| --- | --- | --- | --- |
| `unauthenticated` | 401 | the request carries no verified principal | `httpauth.TenantContextFor`: no principal attached by the verifier. The only refusal that means re-authenticate |
| `not_admitted` | 403 | the principal is not admitted to act on this resource | `httpauth` admission or `NewTenantContext` failure (that path's own fixed text is "the principal is not admitted to this tenant", same code); `application.ErrNotAdmitted` from `scopeFor` (unusable scope, platform scope, asserted tenant mismatch, missing grant on a non-system membership); `application.ErrNotAdmitted` from `person` (a service principal on a transition, or a context naming no usable subject); `sk.ErrScopeMismatch`. Flat by design |
| `article_not_found` | 404 | no such article | `application.ErrNotFound` from the repository, and from the defence in `mutate` and `GetArticle` when a loaded article is not in the admitted scope. Another tenant's article is the same answer |
| `article_already_exists` | 409 | an article with that identifier already exists | `application.ErrAlreadyExists` from `Create` when the body supplied an `articleId` that collides |
| `version_conflict` | 409 | the article has changed since the version this request names | `application.ErrVersionConflict` from `mutate` (compared before the aggregate runs) and from `Save`; `domain.ErrVersionConflict` from the aggregate's `guard` and from rehydration |
| `illegal_transition` | 409 | the article's editorial state does not allow this operation | `domain.ErrIllegalTransition` from `CheckTransition`: a pair absent from the table, every self-transition included |
| `not_editable` | 409 | only a draft can be revised | `domain.ErrNotEditable` from `Revise` outside `DRAFT` |
| `model_may_not_decide` | 409 | an approved article takes no further model proposals | `domain.ErrModelMayNotDecide` from `ProposeEnrichment` outside `DRAFT` and `UNDER_REVIEW` |
| `revision_mismatch` | 409 | the revision or content hash named does not match the article | `domain.ErrRevisionMismatch` from `Approve`; also from rehydration of a stored article whose history is not contiguous |
| `cover_asset_required` | 422 | a validated cover asset is required before approval | `application.ErrCoverNotValid` when the `MediaGateway` says the correlation is not a validated asset in this scope; `domain.ErrCoverAssetRequired` for a zero cover, which `ParseMediaCorrelationId` pre-empts as `invalid_request` |
| `publish_time_required` | 422 | publication requires an explicit timestamp at or after the approval | `domain.ErrPublishTimeRequired` from `Publish`: a zero `publishAt`, or one before the approval's decision time |
| `media_unavailable` | 503 | the media gateway could not be reached | `application.ErrMediaUnavailable` wrapping the gateway's error. Not the operator's to fix; the one refusal that earns a retry affordance |
| `invalid_request` | 400 | the request is not a valid editorial command | `application.ErrInvalidCommand`: an article id outside the grammar, a headline, body or locale outside the value rules, incomplete model attribution, an enrichment without a model, an approval whose revision number, content hash or cover asset does not parse, an unknown `state` on the listing, a listing `cursor` that does not open under the admitted scope and requested `state` (forged, truncated, another tenant's, another state's, or signed by a retired key; DKP-17); and any unmatched `*domain.Error`, such as the aggregate's own actor and approval checks that the use case pre-empts |
| `invalid_request_body` | 400 / 413 | the request body could not be read as this operation's contract | the bounded strict decoder: malformed JSON, an unknown field, a wrong-typed field; a second document carries its own fixed message under the same code; over the bound is 413 |
| `internal_error` | 500 | the request could not be completed | `application.ErrMisconfigured`; a repository or key failure; anything unmatched |

The status rule, stated so it can be checked: `400` means the request does
not parse as this operation's contract; `422` means it parses but names
something the aggregate will not accept as a fact (an unvalidated cover, a
missing or early publication time); `409` means state or version; `404`
means not in this scope, which is indistinguishable from not anywhere;
`503` means a port this context depends on could not answer.

Admission collapse is deliberate and not softened (`scopeFor`'s comment): a
revoked membership, a suspended tenant, a scope mismatch and a missing grant
are one `403`. The console cannot build "you lack `editorial:review`" from
it; the Session stage shows the grants a selection returned, and the 403
stays flat.

## 7. Screens

The Review stage exists (`test/localconsole/stage_review.go`). Its pages are
stdlib `html/template` with no client-side script, and each acts only by
issuing a request to the mounted `/v1` routes through `Console.call`, so what
an operator sees is keyed on the real status and `{code, message}`. Verbs
are read from the table at request time (`verbsFor`), never from a hand-kept
list; `verbLabels` gives each action the operator's words and an action with
no label shows its name, so a new transition is never hidden; `verbRoutes`
maps each action to its route and is not the verb set. Refusal copy comes
from the console's shared `refusalCopy` keyed on the code (`unauthenticated`,
`not_admitted`, `version_conflict`, `illegal_transition`, `invalid_request`,
`invalid_request_body`); the stage adds none of its own, so this context's
other codes show the generic line "The route refused this action." with the
route's fixed message beneath it. That is a gap for the stage, recorded in
section 9, not a reason to hide the code.

The operator picks a subject and a tenant on the console's operator page;
the tenant cookie is "a navigation choice only: every route re-derives the
tenant from admission" (`operator.go`). The banner shows both in code font as
identifiers. Picking an operator redirects to the Session stage, which shows
Tenant Management's answer before any review page is opened.

### 7.1 `/review`: articles by state

- Reads `GET .../articles?state=<tab>&limit=50`. One tab per state from
  `domain.AllEditorialStates`, `DRAFT` when none is chosen; the route's
  `state` is required, so the page never asks for "all".
- Columns: article id (a link to the detail), headline, locale, state,
  version, current revision.
- Commands: Draft (the form of 7.3).
- Verbs by state on rows: none in any state; every verb needs the
  `expectedVersion` of a freshly read detail.
- Empty: "No articles in <state> for this tenant. An article reaches this
  state only through the transitions the table allows; nothing is placed here
  directly." Another tenant's articles look exactly the same from here.
- Conflict: not applicable; the list names no version. The page reads one
  bounded page and does not follow `nextCursor` today.

### 7.2 `/review/{articleId}`: one article

- Reads `GET .../articles/{articleId}`: headline, body as escaped text,
  locale, state, version, current revision, content hash, revision count,
  timestamps, and when present the approval time, the publication time and
  the cover asset.
- Verbs by state, from the table: `DRAFT` → Submit for review, Archive;
  `UNDER_REVIEW` → Reject, Approve; `APPROVED` → Withdraw approval, Publish;
  `PUBLISHED` → Archive; `ARCHIVED` → none. Revise is offered on `DRAFT`
  through `Revisable`, which the page states is not a transition and names
  the state that made the text read-only.
- Every form carries the version the page read as `expectedVersion` and no
  actor; the route records the operator's admitted subject. Reject takes a
  reason. Approve carries the
  current `revision` and `contentHash` read from the article and a typed
  `coverAsset`, which must be one the development gateway validates. Publish
  takes a `publishAt` in RFC 3339; an unparsable value falls back to the
  console's clock, a harness convenience recorded in section 8.
- Notices after a verb, keyed on the action: "Approved. The approval binds
  this exact revision and content hash."; "Publication accepted. This is a
  receipt of committed intent; delivery is a separate fact." (on a 202, never
  "posted"); "Archived. This is terminal."; and the rest of `notices`.
- Conflict (`version_conflict`): the shared copy says to reload and decide
  again against the current version; the page never resubmits with a newer
  version. After reload the verb may be gone — that is the table.
- Refusals beside the verb: `illegal_transition` (stale page),
  `not_editable` (revise outside draft), `revision_mismatch` (the article
  moved since the approval form was read), `cover_asset_required`,
  `media_unavailable`, `publish_time_required`. Only the first has console
  copy today.

### 7.3 `/review/draft`: a new article

- Reads nothing. No version control: a create names no prior version.
- Verb: Draft → `POST .../articles` → 201 → the detail, with the notice
  "Draft created."
- Fields: optional article id, headline, body, locale; the author is the
  operator's admitted subject, which the route records. No model field: a person types here, and a
  model-written draft has no page.
- Refusals: `invalid_request` for a headline over 200 runes, a body over
  200000 bytes, a locale other than `en` or `tr`, or an id outside the
  grammar; `article_already_exists` when a supplied id collides.

### 7.4 `/review/{articleId}/reader`: the audio reader

Derived from `internal/content/domain/reading.go` (ADR-0034) and served by
the routes under `…/articles/{articleId}/readings`. A reading reads one
exact approved revision; its table is `SCRIPT → PROPOSED → ACCEPTED |
REJECTED` with `REJECTED → SCRIPT`, and `ACCEPTED` is final.

| State | Verbs the page offers | Route |
| --- | --- | --- |
| `SCRIPT` | Edit the script and settings (not a transition); read aloud | `POST …/readings/{readingId}/script`; `POST …/synthesis` |
| `PROPOSED` | Accept (binds the audio hash heard); reject with a reason | `POST …/acceptance`; `POST …/rejection` |
| `REJECTED` | Edit the script, which returns it to `SCRIPT` and drops the rendering | `POST …/script` |
| `ACCEPTED` | Nothing; a later change is a new reading | — |

- A new reading is offered only while the article is `APPROVED` or
  `PUBLISHED`; its script defaults to the headline, a blank line and the body,
  and editing it never changes the article.
- Until a person accepts it, a rendering is labelled "Model-generated reading —
  not reviewed". The player is a native `<audio controls>` over the console's
  relay of `GET …/readings/{readingId}/audio`; the console's CSP admits
  `media-src 'self'` for it and nothing else. Sample rate and duration are the
  model's claims and are shown as such.
- A reading of a revision the article has moved past is marked stale and is
  not regenerated.
- Refusals with their own copy: `reading_requires_approval`,
  `rendering_not_current`, `reading_illegal_transition`,
  `reading_limit_reached`, `unsupported_voice`, `speech_unavailable` (the
  model could not be reached or answered outside the contract; nothing was
  recorded), `audio_unavailable`, `invalid_script`,
  `invalid_synthesis_settings`, `invalid_reading_decision`,
  `reading_not_found`, `reading_has_no_rendering`. A service principal is
  refused on every reading command as on every editorial decision.

### 7.5 Tenancy on every screen

- Switching tenant is obtaining a new admission: the operator page, then the
  Session stage's selection. On switch every list, cursor and open detail is
  dropped (TEN-002, P-07).
- A raw tenant id is rendered only as an identifier in code font, never as a
  name.
- `401 unauthenticated` means pick an operator again; `403 not_admitted` is
  flat and says only that Tenant Management did not admit this action.

## 8. What is harness-only and why

Every route in section 5 is served by the FN-API-16 row. One reading route
is harness-only: `GET …/readings/{readingId}/audio` serves bytes, which
FN-API-16 does not; the target reads a rendering through FN-API-14's
object-read family (ADR-0017). The rest of the harness-only material is what
stands in for the contexts and edge this deployable depends on:

| Item | Why it is not the target |
| --- | --- |
| The development cover-asset allowlist (`DevelopmentMediaGateway`; `CONSOLE_COVER_ASSETS` in the console, `CONTENT_API_LOCAL_COVER_ASSETS` in the deployable) | Media and Documents is WP-7A.4 (ADR-0022 decision 4). The default gateway validates nothing, so approval is unreachable; the allowlist validates named correlation ids so a story can pass REVIEW on a laptop. Both composition roots log that this is not the Media context and refuse it in a deployed runtime |
| The local development principal source (`LocalTokenVerifier`, ADR-0029; `CONTENT_API_LOCAL_PRINCIPAL` must read exactly `enabled`) | ADR-0006's authorizer is the production principal source. The local credential names a subject and a session, carries no tenant, membership, grant or placement claim, and is refused in a deployed runtime; the console mints one per operator |
| The console's draft form | In the target an article arrives normalized from a raw item (`NormalizeRawItem`, ADR-0026); the `Draft` use case and route exist, but no catalogue operation names a person typing an article. The form is how a story is seeded without Acquisition |
| The publish form's fallback to the console's clock | `Publish` requires an explicit `publishAt`; the page substitutes now for an unparsable value so a developer is not stopped by a date field. A target client would refuse the form instead |
| The loopback speech adapter (`LocalSpeechSynthesizer`; `CONSOLE_TTS_ENDPOINT`) and the file-backed audio store (`FileAudioObjectStore`, under `CONSOLE_DATA_DIR/audio`) | ADR-0034 decision 5: the model task gateway (AI-01) and its registry are WP-5.4's, and the adapter is development-only (AI-05, NFR-SEC-015); the audio store stands in for a Media object without Media's scan verdict |
| The in-memory repository and in-process admission | The cloud data tier is locked until G0 reads `Approved`; the deployable's own root uses the memory repository and an HTTP admission client, the console uses the same repository and Tenant Management in process |

The console itself is harness-only by construction (ADR-0033 decision 4):
no BOM ID, never built by `make build-arm64`, refuses to start under a
deployed-runtime marker (`TestTheConsoleRefusesToStartInADeployedRuntime`),
not the §8.3 dashboard.

## 9. What this does not decide

- **The path family and the shape of `articles.review`.**
  `/v1/tenants/{tenantId}/articles` with one sub-resource per transition
  versus the catalogue's `/v1/articles/{articleId}/reviews`. Reported in
  section 5; the catalogue owner and WP-0.1 decide.
- **Which deployable serves what.** FN-API-16 serves every route today; the
  catalogue splits the reads onto FN-API-01 and the commands onto FN-API-03.
  The BOM owner reconciles.
- **The enrichment route's shape.** Synchronous 200 here; `202` onto Q-03
  with CMD-CNT-001 in the target, and a model gateway that does not exist in
  this repository (ADR-0007).
- **A narrower grant for approval and publication.** WP-0.3, with a named
  owner; G0 evidence row 5 is `No`.
- **The system principal's breadth.** P-07 intends one command family;
  `scopeFor` implements none. Reported as wider than intent.
- **Copy for this context's own codes in the console.** The review stage
  adds no `RefusalCopy()`, so nine codes show the generic line. Adding the
  operator's words is a stage change under the repeated-failure rule, not a
  change to the refusal set.
- **Following `nextCursor` on the review list**, and a listing across
  states; the route requires one state and the page reads one page.
- **Whether `LocalTokenVerifier` moves to `internal/platform/httpauth`**
  (ADR-0033 decision 5): it is context-agnostic, the console already imports
  it from Content, and moving it is a second shared change.
- **The Media adapter.** The port is Content's question; the real answer
  arrives with ADR-0017's read path in M7A.
- **The §8.3 SPA.** This document is input to it, not a substitute
  (ADR-0033 decision 3).

No gate outcome is claimed. G0 is `Not held`; the adapter, the deployable's
composition root and the console are Proposed, and none of it is evidence
that any gate passed.
