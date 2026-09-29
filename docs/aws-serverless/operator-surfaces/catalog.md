# Product catalog: operator surface

Status: Proposed

Last reviewed: 2026-09-24

Context: `catalog` (Product catalog, Supporting). Pipeline position: product
reference data beside the pipeline (M7). Deployable owed: FN-API-07
`catalog-api` (`docs/aws-serverless/BILL_OF_MATERIALS.md`), which exists
only as that row: there is no `cmd/catalog-api`. The context's inbound HTTP
adapter exists at `internal/catalog/adapters/inbound` (`handler.go`,
`problem.go`, `response.go`, with `TestTenantIsolation*` fixtures through the
routes). The code is Proposed under the ADR-0021 exception (`docs/gates/G0.md`,
Status: Not held) and ADR-0028 is Proposed. Nothing here is live, deployed or
gate evidence (P-03). Derived per ADR-0033 decision 3.

## 1. Purpose

This document derives the catalogue's operator surface from its code, as
ADR-0033 decision 3 requires: the transition table is reproduced from the
domain file, every route names its use case, grant, status and BOM row, every
refusal code names the domain or application error it maps from, and every
screen offers only the verbs the table allows from the state it shows. A verb,
state, role or code absent from the code is absent from here. The §8.3 SPA is
built from this document; the local console (`test/localconsole`, ADR-0033
decision 4) is the developer harness that exercises it, admitting through
Tenant Management's real use case over its in-memory store, and it mounts this
context's `Routes()` when its stage is added.

## 2. Authoritative sources

| Source | What it is authoritative for |
| --- | --- |
| `internal/catalog/domain/state.go` | The import state table; `IsTerminal`, `IsVisible`, `CheckTransition` |
| `internal/catalog/domain/import.go` | `CatalogImport` guards: `RequestImport`, `ReadChunk`, `FailChunk`, `MarkValidated`, `Reject`, `markActivated`, `requireComplete`, `requireDeclaredSource` |
| `internal/catalog/domain/catalog.go` | `Catalog`: `Activate`, `RollBackTo`, `HasActivated`, `MaxActivations = 200` |
| `internal/catalog/domain/product.go`, `value.go` | `CatalogProduct` as an immutable value; `ProductIdFor`; bounds and the confirmation phrase (`value.go`) |
| `internal/catalog/domain/errors.go` | The domain register, 18 codes |
| `internal/catalog/application/errors.go` | The application register, 8 codes |
| `internal/catalog/application/service.go` | Grants, `scopeFor`, `operator`, the twelve use cases, `translate` |
| `internal/catalog/application/commands.go`, `ports.go` | Command and result shapes; `PageRequest`, `ImportSummary`, `ProductSummary`, `CatalogState`, `Preview` |
| `internal/catalog/adapters/outbound/repository.go` | List ordering and cursor shape |
| `internal/catalog/adapters/inbound/handler.go` | `Routes()`, the request bodies, the bounded decoder, the statuses each route answers |
| `internal/catalog/adapters/inbound/problem.go` | The closed refusal set, `statusFor`, and the 404 each route family answers with |
| `internal/catalog/adapters/inbound/response.go` | The wire types, including the preview, migration and rollback shapes |
| `internal/catalog/adapters/inbound/tenant_isolation_test.go` | The paired fixtures through the routes |
| `internal/content/adapters/inbound/{handler.go,problem.go,response.go}` | Route-shape and refusal-set precedent |
| `internal/platform/httpauth/tenant.go` | The 401/403 every adapter inherits |
| `internal/platform/httpjson` | The bounded strict decoder, the response headers, the logged-cause rendering (`causeFor` supplies this context's typed errors) and the page-limit parser every adapter shares |
| `docs/adr/ADR-0028-product-catalog-context.md` | Decisions 1-12; operator rule; grants |
| `docs/adr/ADR-0033-operator-surfaces-and-the-local-console.md` | The rule this document follows |
| `docs/current-platform/ROUTE_TO_OPERATION_DISPOSITION.md` §5.7, §6.1 | The five current routes and their disposition; `catalog:manage` -> `catalog:admin` |
| `docs/aws-serverless/DOMAIN_AND_INTEGRATION_ARCHITECTURE.md` §3, §5, §6, §7, §10, §12 | Aggregates, CMD-CAT-001, `catalog.import`, EVT-CAT-001, the deployable row, the dashboard disposition |
| `test/localconsole/{console.go,stages.go,admission.go,stage_session.go,stage_review.go}` | The console this feeds |

### 2.1 Divergences from the earlier design

This document was first derived at an earlier commit, before the adapter
existed. Re-derived against this branch, the following changed:

- `internal/catalog/adapters/inbound` now exists. The twelve routes, their
  statuses (202 for the import request and a confirmed migration; 200 for a
  preview, a rollback and everything else) and the nineteen codes below were
  checked against `Routes()` and `problem.go` and match the earlier design.
  Which 404 a route answers is the route family's: import routes say
  `import_not_found`, product routes say `product_not_found`, and the
  catalogue-state read never answers 404.
- The console no longer refuses everything through a placeholder admission
  source. `test/localconsole/admission.go` seeds Tenant Management's
  in-memory store and answers admission through its real use case, one
  source per bounded context, and `catalog` is among the contexts it seeds
  authority for. The Catalog stage itself is not mounted yet, so the screens
  below remain a specification.

## 3. Actors

| Actor | What the platform can prove | What they reach | Citation |
| --- | --- | --- | --- |
| Catalogue reader | Membership carrying `catalog:read` | `GET /catalog`, `GET /catalog/imports`, `GET /catalog/products`, `GET /catalog/products/{productId}`; no verbs | `service.go`, `scopeFor`; ADR-0028 decision 11 |
| Catalogue administrator | Membership carrying `catalog:admin`; for request, activate, roll back and reclassify also a person (`!IsSystem`, non-empty `Subject`) | Every command. Holding admin never implies read: an admin-only membership is refused on every list and read, so the console needs both grants on one membership | `service.go`, `operator`; ADR-0028 decisions 10-11 |
| Tenant admin | `tenant:memberships:admin` (Tenant Management) | Memberships; no catalogue aggregate | DIA §6 |
| Platform operator | `PlatformScope` | Refused: "a product catalogue is tenant-owned; a platform context cannot act here" | `service.go`; `import.go` |
| System service (the file reader; FN-WRK-10 in the target) | `IsSystem`, no membership, no grant; the grant check is skipped and "its authority is the service allowlist" | `ReadChunk`, `FailChunk`, `ValidateImport`, `RejectImport` and the four reads; refused on the four person-only commands | `service.go`, 85-94 |
| Reader / public consumer | Not modelled; the only exported fact is EVT-CAT-001 | Nothing; no screen | `adapters/outbound/integration.go`; DIA §7 |

No grant is invented here. `catalog:read` and `catalog:admin` are the two the
application declares; a narrower grant for activation would be a WP-0.3
proposal with a named owner (G0 evidence row 5 is still `No`).

## 4. The state machine is the interface

Reproduced from `internal/catalog/domain/state.go`. The table is the
whole specification: a pair absent from it, including every self-transition,
is `catalog_illegal_transition`, "so a retried command is refused rather than
absorbed" (state.go). `TestTheImportStateTableIsTheSpecification`
(`catalog_test.go`) enumerates it.

| From \ To | RECEIVED | VALIDATING | VALIDATED | ACTIVATED | REJECTED |
| --- | --- | --- | --- | --- | --- |
| RECEIVED | — | ReadChunk / FailChunk (first chunk) | — | — | Reject(reason) |
| VALIDATING | — | — | MarkValidated (requireComplete) | — | Reject(reason) |
| VALIDATED | — | — | — | Catalog.Activate -> markActivated (only path) | Reject(reason) |
| ACTIVATED | — | — | — | — | — |
| REJECTED | — | — | — | — | — |

Six legal pairs; ACTIVATED and REJECTED are terminal (`IsTerminal`,
state.go). RECEIVED -> VALIDATED is absent: an import with no chunk read
cannot be validated. A VALIDATED import can still be rejected — "validation
says the file is well formed, not that anyone wants it live" (state.go).
ACTIVATED is terminal "and that is the point": a rollback target that could
change is not one (state.go; ADR-0028 decision 5).

The `Catalog` aggregate (one per tenant) has no state enum. Its two derived
conditions are `Active.IsZero` (never activated) and not
(`catalog.go`); its verbs are the guards of `Activate` (catalog.go:
candidate not already live, history < 200, then the import's VALIDATED ->
ACTIVATED) and `RollBackTo` (catalog.go: actor and reason, activated
at least once, target != active, target in history, history < 200). Both are
person-only (`operator`), and rollback is governed: preview, reason, typed
phrase bound to the digest of `active>target` (ADR-0028 decision 9; P-21).

Two state axes exist and both are real: the import's state (this table) and
the catalogue's active pointer (`live` on `ImportSummary`). A single "status"
column mixing them would say an ACTIVATED import is live when it may be a
superseded rollback target. Every screen shows both.

## 5. Routes

Tenant-owned, under `/v1/tenants/{tenantId}/catalog` (ADR-0022 decision 3;
ADR-0033 decision 2). `{tenantId}` is an assertion checked against the
admitted context by `scopeFor` -> `AssertTenant`, never the thing that selects
the tenant (P-07, TEN-002). **Divergence reported:** DIA §6 writes
`POST /v1/catalog/imports`; this surface follows the slice's tenant-addressed
family and does not pick for the DIA owner. Operation ids marked (p) are
proposed names for allocation, not allocated identifiers.

| Operation | Method and path | Use case | Grant | Success | BOM row |
| --- | --- | --- | --- | --- | --- |
| `catalog.state.get` (p) | `GET /catalog` | `GetCatalogState` | `catalog:read` | 200 `{activeImportId, activations, version}` | FN-API-07 |
| `catalog.imports.list` (p) | `GET /catalog/imports?limit&cursor` | `ListImports` | `catalog:read` | 200 `{items[], nextCursor}` | FN-API-07 |
| `catalog.import` | `POST /catalog/imports` `{vendor, sourceHash, chunkCount, importId?}` | `RequestImport` | `catalog:admin` + person | 202 `ImportSummary` | FN-API-07 |
| `catalog.imports.read-chunk` (p) | `POST /catalog/imports/{importId}/chunks` `{expectedVersion, chunk, chunkHash, products[]}` | `ReadChunk` | `catalog:admin` | 200 `ImportSummary` | harness-only |
| `catalog.imports.fail-chunk` (p) | `POST /catalog/imports/{importId}/chunk-failures` `{expectedVersion, chunk, problem}` | `FailChunk` | `catalog:admin` | 200 `ImportSummary` | harness-only |
| `catalog.imports.validate` (p) | `POST /catalog/imports/{importId}/validation` `{expectedVersion}` | `ValidateImport` | `catalog:admin` | 200 `ImportSummary` | FN-API-07 |
| `catalog.imports.reject` (p) | `POST /catalog/imports/{importId}/rejection` `{expectedVersion, reason}` | `RejectImport` | `catalog:admin` | 200 `ImportSummary` | FN-API-07 |
| `catalog.imports.activate` (p) | `POST /catalog/imports/{importId}/activation` `{expectedVersion}` | `ActivateImport` | `catalog:admin` + person | 200 `CatalogState` | FN-API-07 |
| `catalog.migrations.create` (G-34) | `POST /catalog/migrations` `{reason, from, to, confirmation?, importId?}` | `Reclassify` | `catalog:admin` + person | 200 preview (no confirmation, no write); 202 `{preview, import}` when confirmed | FN-API-07 |
| `catalog.migrations.rollback` (G-35) | `POST /catalog/rollbacks` `{reason, to, confirmation?}` | `RollBack` | `catalog:admin` + person | 200 preview; 200 `{preview, catalog}` when confirmed | FN-API-07 |
| `catalog.products.list` (p) | `GET /catalog/products?limit&cursor` | `ListProducts` | `catalog:read` | 200 `{items[], nextCursor}` | FN-API-07 |
| `catalog.products.get` (G-33) | `GET /catalog/products/{productId}` | `GetProduct` | `catalog:read` | 200 `ProductSummary` | FN-API-07 |

Notes that bind a screen:

- `POST /catalog/imports` carries no `expectedVersion`: a create names no
  prior version. Offering a `sourceHash` already offered answers 202 with the
  existing import (service.go); the wire cannot tell created
  from existing — a result-shape question under P-14 for the context owner.
- Every mutation of an existing import carries `expectedVersion`; `0` skips
  the check (service.go) — the console always sends the version it read.
- The governed commands carry no `expectedVersion`; the preview digest is the
  concurrency device. A stale confirmation is `confirmation_required`; a Save
  race is `version_conflict`.
- **Status divergence reported:** disposition §5.7 marks G-35 rollback ->202
  and G-34 ->202. `Reclassify` confirmed is 202 (a VALIDATED import awaiting a
  second decision, ADR-0028 decision 8). `RollBack` and `ActivateImport` commit
  the pointer switch synchronously and answer the authoritative `CatalogState`
  (service.go), so 200 is what the code supports; 202 would
  under-claim an authoritative write. Keeping 202 in the target is the G-35
  gap owner's decision. EVT-CAT-001 fan-out to read models is eventual either
  way: copy says what the catalogue now says, never what projections show.
- `ListImports` has no state filter and its page is sort-key order
  `IMPORT#<importId>` (repository.go), i.e. opaque-id order, not newest
  first. `limit` clamps to 25 / 100 (service.go). `nextCursor` is the
  last sort key, plain text: pass it back verbatim, never render it, drop it
  on tenant switch.
- `ListProducts` and `GetProduct` read the active version only (ports.go)
  and are refused when there is no live version (service.go). Screens
  read `GET /catalog` first and do not call them when `activeImportId` is empty.
- There is no `GetImport` use case. A `GET /catalog/imports/{importId}` route
  would have no use case behind it and is not drawn; the detail screen renders
  the `ImportSummary` from the list row or the last command response.
- `X-Catalog-Actor-Id` is accepted nowhere (disposition finding A-1, RF-5); the
  actor is `tctx.Subject` from admission.

## 6. Refusal set

Closed, in `internal/catalog/adapters/inbound/problem.go`, in the style of
Content's: body `{code, message}`,
`Cache-Control: no-store`, the cause to the log with the tenant as an
attribute and never in the body. Order matters: the adapter tests the domain
sentinels `ErrIllegalTransition`, `ErrDuplicateChunk` and
`ErrImmutableVersion` before `application.ErrVersionConflict`, because
`translate` wraps all three as `catalog_version_conflict` (service.go)
while `Unwrap` keeps the cause.

| Code | Status | Message (fixed) | From (register: code) |
| --- | --- | --- | --- |
| `unauthenticated` | 401 | the request carries no verified principal | httpauth `TenantContextFor` (tenant.go) |
| `not_admitted` | 403 | the principal is not admitted to act on this resource | httpauth Admit/NewTenantContext failure; application `catalog_not_admitted` (scope, grant, assertion, `operator`, stored scope mismatch); domain `catalog_invalid_scope` via translate; `sk.ErrScopeMismatch` |
| `import_not_found` | 404 | no such import | application `catalog_not_found` on import routes (loadImport; Reclassify live Load; post-collision LoadBySource) |
| `product_not_found` | 404 | no such product in the live catalogue, or the catalogue has no live version | application `catalog_not_found` on product routes (activeVersion; ProductReader.Product) |
| `invalid_request` | 400 | the request is not a valid catalogue command | application `catalog_invalid_command` (all Parse* and NewProduct causes; empty reason on governed commands; from == to); any unnamed `*domain.Error` |
| `invalid_request_body` | 400 / 413 | the request body could not be read as this operation's contract | adapter decode (malformed, unknown field, second document; over `DefaultMaxBodyBytes` at 413) |
| `confirmation_required` | 422 | the confirmation does not match this change; re-read the preview and confirm the phrase it names | application `catalog_confirmation_required` (confirm) |
| `illegal_transition` | 409 | the import's or catalogue's state does not allow this operation | domain `catalog_illegal_transition` (import.go; catalog.go) |
| `duplicate_chunk` | 409 | that chunk has already been accounted for in this import | domain `catalog_duplicate_chunk` (import.go) |
| `immutable_version` | 409 | this catalogue holds as many activations as one catalogue may accumulate | domain `catalog_immutable_version` (catalog.go) |
| `version_conflict` | 409 | the import or catalogue has changed since the version this request names | application `catalog_version_conflict` (stale `expectedVersion` in `loadImport`; Save/SaveWithImport conflict); domain `catalog_version_conflict` |
| `not_activated` | 409 | the catalogue has never been activated, or that version was never the live catalogue and is not a rollback target | domain `catalog_not_activated` (catalog.go) |
| `validation_incomplete` | 422 | not every declared chunk has been read and checked; a partial file is not a catalogue | domain `catalog_validation_incomplete` (import.go) |
| `source_mismatch` | 422 | the digest declared for this import does not match the chunks actually read | domain `catalog_source_mismatch` (import.go); both digests stay in the log |
| `duplicate_product` | 422 | the same product is stated more than once in this import | domain `catalog_duplicate_product` (import.go) |
| `chunk_out_of_range` | 400 | the chunk number or chunk count is outside what this import declared | domain `catalog_chunk_out_of_range` (import.go) |
| `invalid_chunk` | 400 | the chunk carries no usable digest or more products than one chunk may hold | domain `catalog_invalid_chunk` (import.go) |
| `invalid_reason` | 400 | this decision records why; the request names no reason | domain `catalog_invalid_reason` (import.go) |
| `refused` | 409 | the catalogue's current state does not allow this command | application `catalog_refused` with no domain cause: no live version to reclassify; migration would change nothing; **and** untyped port failures (`translate`'s default) |
| `internal_error` | 500 | the request could not be completed | application `catalog_service_misconfigured`; anything unmatched |

Reported collapse: `refused` mixes two operator refusals with storage
failures because the application returns one code for all three. The adapter
does not read `Detail` to split them; splitting is a P-14 change for the
context owner. The console pre-empts both operator causes (no migration verb
without a live version; no Confirm when `preview.affectedCount == 0`).

Domain codes no route can trigger, and so with no row: `catalog_invalid_actor`
(`operator` pre-empts), `catalog_invalid_id`, `catalog_invalid_source`,
`catalog_invalid_product` (only as a cause under `invalid_request`),
`catalog_unknown_state`, `catalog_confirmation_missing`.

## 7. Screens

Local operator console pages (ADR-0033 decision 4) act only by issuing
requests to the routes above; the copy is keyed on the code, never on the
message. Tenant switching is obtaining a new admission
(`GET /v1/session/memberships` then `POST /v1/session/tenant-selections` in
the target, DIA §6; in the harness the operator page and the Session stage,
which posts the selection route; TEN-002): on switch every cached list,
cursor, preview and open detail is dropped. No raw tenant id is rendered as a name. No log or progress view
shows a product body, a digest pair or a stack (UX-002). Accessibility has no
NFR row; verbs are keyboard-reachable, labelled, and state is never encoded
by colour alone.

### Stage panel: `catalog-stage`

Reads `GET /catalog` and the first page of `GET /catalog/imports`. Shows the
live version (as `statedBy`-style provenance, an opaque `imp_` id), the
activation count and the catalogue version.

| Catalogue condition | Verbs |
| --- | --- |
| never activated (`activeImportId` empty) | request_import |
| activated, no other ACTIVATED import | request_import, reclassify_preview |
| activated, at least one ACTIVATED && !live import | request_import, reclassify_preview, roll_back_preview |

Empty state: "No version has been activated yet. Nothing is visible to readers
until a validated import is activated — offer a vendor file, or activate a
VALIDATED import from the imports list."

### Imports list: `imports-list`

Reads `GET /catalog/imports` (25 or 100 per page) and `GET /catalog` to badge
the live row. Columns: import (opaque id, link), vendor, state, chunks read /
declared, products, live, version, reason (REJECTED only). Order is opaque-id
order; say so on the page rather than implying recency.

| State | Verbs |
| --- | --- |
| list (any) | request_import; next_page when `nextCursor` is non-empty |

Empty state: "No import has been offered to this catalogue yet." Request form:
vendor, declared digest, chunk count — no version control, no import id.
After request: "Import recorded. If this file was offered before, this is that
import."

### Import detail: `import-detail`

Rendered from the row's `ImportSummary` (no `GetImport` exists). Shows both
axes: state, and live or not.

| State | Verbs (from state.go + guards) |
| --- | --- |
| RECEIVED | read_chunk (harness), fail_chunk (harness), reject |
| VALIDATING, chunksRead < chunkCount | read_chunk (next unread numbers only), fail_chunk, reject |
| VALIDATING, chunksRead == chunkCount | validate, reject |
| VALIDATED | activate, reject |
| ACTIVATED, live | none |
| ACTIVATED, not live | roll_back_to_this_version (the catalogue's verb; opens the rollback preview with `to` = this import) |
| REJECTED | none; the reason is shown |

Conflict state: "This import moved on since the page was loaded (you named
version N). Re-read it and decide again." The unsent reason or chunk form is
preserved; nothing is resubmitted with the newer version. A second click from
an unrefreshed page is `version_conflict`; the same click after a re-read is
`illegal_transition`; both render, neither is absorbed.

Refusal copy of note: `validation_incomplete` — "Not every declared chunk has
been read and checked, or a chunk failed its read. A failed chunk cannot be
re-read; the way forward is to reject this import." (`ImportSummary` omits
per-chunk outcome, so the screen learns of a failed chunk only from this
refusal — a projection gap for the context owner.) `source_mismatch` — "The
digest declared for this file does not match the chunks actually read. Reject
this import and offer the file again under its real digest."

### Catalogue detail: `catalog-detail`

One per tenant; there is no catalogue list. Reads `GET /catalog` and the
imports list to derive rollback targets (ACTIVATED && !live), because
`CatalogState` carries a count, not the history entries (ports.go).

| Condition | Verbs |
| --- | --- |
| never activated | none: "activate a VALIDATED import first" |
| activated, no other served version | reclassify_preview |
| activated, another served version exists | reclassify_preview, roll_back_preview |
| after reclassify_preview, affectedCount > 0 | reclassify_confirm (type `preview.confirmation`) |
| after reclassify_preview, affectedCount == 0 | none: "this migration would change nothing" |
| after roll_back_preview | roll_back_confirm (type `preview.confirmation`) |

The preview renders `summary`, `affectedCount` and the phrase to type; the
phrase is `<action>-<last 12 digest chars>` (value.go) and is bound to
the exact versions, so it is never pre-filled. A confirmed reclassification
answers 202 with a VALIDATED import: copy says "Migration created as a new
version, not yet live. Activate it from its import page." — two decisions
(ADR-0028 decision 8). Conflict state: `confirmation_required` re-shows the
preview ("either mistyped, or the catalogue moved on"); `version_conflict`
says "the catalogue changed while you were deciding; re-read and preview
again". The typed phrase is never re-sent automatically.

### Products list: `products-list`

Reads `GET /catalog` first; when `activeImportId` is empty the page shows
"This catalogue has no live version. Nothing is visible until a validated
import is activated." and does not call `GET /catalog/products`. Otherwise
pages the live version; every row shows `statedBy`. No verbs: `CatalogProduct`
is an immutable value (product.go); the only affordance is a link to
`catalog-detail` with `from` prefilled from a row's category. No freshness
field exists on this path (NFR-AVL-011 is for `query-api` projections); a
`statedBy` that differs from the `activeImportId` the page was read under
means the catalogue switched mid-page — reload from the first page.

### Product detail: `product-detail`

Reads `GET /catalog/products/{productId}`. No verbs. Shows sku, name, vendor,
category, warehouse, unitCount and `statedBy`. Product ids are `prd_` +
22 lower-case Crockford characters derived from the SKU (product.go),
opaque, reached from the list and never typed. `product_not_found` covers
both "absent" and "no live version".

## 8. What is harness-only and why

| Route | Why no BOM row serves it |
| --- | --- |
| `POST /catalog/imports/{importId}/chunks` (`ReadChunk`) | The target reader is FN-WRK-10 `catalog-worker` (BOM) from Q-09 `catalog-import` after the `uploads.*.catalog` flow (DIA §6). DIA §6 says mutating APIs accept small metadata only and full object bodies never cross the synchronous envelope; `commands.go` says only the holder of the bytes can state `chunkHash`. The console mounts it so a developer can play the reader over the in-memory `Store` |
| `POST /catalog/imports/{importId}/chunk-failures` (`FailChunk`) | Same reason: a failed read is the reader's report |
| The console's own pages | ADR-0033 decision 4: no BOM ID, never built by `make build-arm64`, not the §8.3 dashboard; they act only through the mounted routes |

`ValidateImport` and `RejectImport` are kept as FN-API-07 routes because an
operator may declare completeness or stop an import; in the target FN-WRK-10
is the expected caller of validation after the last chunk (CMD-CAT-001
outcome column, DIA §5).

## 9. What this does not decide

- Whether tenant-owned routes stay under `/v1/tenants/{tenantId}/...` or the
  DIA's `/v1/catalog/...` family (DIA §6 vs ADR-0022 decision 3).
  Reported, not picked.
- Whether rollback and activation answer 200 or the disposition's 202 (G-35).
  The code supports 200; the gap owner decides.
- Operation ids marked (p) and gap ids G-33..G-35: allocation and closure are
  the DIA and WP-0.1 owners' (`docs/current-platform/ROUTE_TO_OPERATION_DISPOSITION.md` §7).
- Whether product reads move from FN-API-07 to FN-API-01 `query-api` as the
  rebuildable projection (§12; G-33 note).
- Whether `catalog_refused` is split so a storage failure stops sharing a code
  with an operator refusal; whether `ImportSummary` gains a failed-chunk count
  and the create response says created-versus-existing (P-14, context owner).
- A `GetImport` use case, and any narrower grant than `catalog:admin` for
  activation (WP-0.3, G0 evidence row 5 is `No`).
- Reading a superseded version's products (ADR-0028 accepted risk) and
  chunked derivation for catalogues over 1000 products.
- Anything for a public reader, comment or community surface: no context owns
  it and none is drawn.
- G0 is Not held; nothing here is gate evidence, and the Node.js/MongoDB
  platform remains the sole authority for every binding (P-02).

Requirement and principle ids cited: TEN-002, UX-001, UX-002, AI-005 (no model
touches this context: P-23 lists catalog authority among what a model never
holds), DDD-003 (wire types separate from application results and domain
types, as `response.go` does for Content); P-02, P-03, P-07, P-13, P-14,
P-21, P-23; ADR-0021, ADR-0022, ADR-0028, ADR-0033.
