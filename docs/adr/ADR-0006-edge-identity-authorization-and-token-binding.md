# ADR-0006: Regional edge, identity, authorization and token-binding continuity

Status: Proposed

Date: 2026-09-11

## Context

WP-2.5 builds the public edge, the tenant-bound claim model and Tenant
Management with `tenant-admission-api` (FN-API-11); WP-2.5A's lifecycle and
fence work builds on that claim model. WP-2.5 does not start while the token
class is undecided. `docs/aws-serverless/IMPLEMENTATION_ROADMAP.md` section 6
row 6 fixes this record's subject, its "Needed by" as WP-2.5, and the open
question: identity-provider continuity with the current SPA contract (Keycloak
OAuth 2.1 + PKCE, DPoP-bound tokens held in memory only, the `news:read` scope,
passkey and internal auth) versus Cognito, including whether sender-constrained
tokens require a Lambda authorizer. It ties to risk R-10.

Four register rows bear on this record, quoted as they stand: NFR-SEC-001 is
`Stated / Decision pending (binding model)`; NFR-SEC-002 (business access token
≤60 minutes) is `Proposed`, its source reading "Pool §5 (bounded lifetime
stated, value not)"; NFR-TEN-004 (staleness, 5 minutes) is `Proposed`, its
source recording an approved maximum whose value is not stated; NFR-SEC-009 is
`Stated (model) / Proposed (TTL values)` for the ≤15-minute upload and
≤5-minute read capability. Section 14 of the same register names this record as
the recorder for the first three — "Authorization staleness window, token
lifetimes and token-binding model (DPoP continuity or justified bearer tokens)"
— so clauses 5 and 7 record them rather than deferring them; NFR-SEC-009's TTL
values belong to ADR-0016 and ADR-0017 by that same section.

Much is settled and is recorded, not re-decided:
`docs/aws-serverless/SECURITY_RELIABILITY_OPERATIONS.md` section 3 selects a
Regional API Gateway REST API with AWS WAF because WAF does not associate
directly with an HTTP API (SEC-002, risk R-06) and section 4 fixes
deny-by-default grants, the user-pool web ACL and the callback rules;
`docs/aws-serverless/POOL_MULTI_TENANT_ARCHITECTURE.md` section 5 fixes the two
token classes, the exact claim spellings and the bootstrap-only route set;
`docs/aws-serverless/BILL_OF_MATERIALS.md` allocates EDGE-05, EDGE-05A, EDGE-06,
EDGE-06A, EDGE-08..EDGE-13, FN-API-10, FN-API-11 and FN-EDGE-01; REC-04, REC-05
and REC-09 retire `custom:tenant_id`, `onBehalfOfTenantId` and the presigned-GET
read path for platform-managed assets, while REC-06 keeps the path-claim
equality check but only as a consistency assertion, never as authority.

The gap is the 2026-09-07 second-pass finding F-11 in
`docs/aws-serverless/PACKAGE_REVIEW_LOG.md`: the current platform enforces
DPoP-bound, memory-only tokens today, while the target assumes a Cognito JWT
authorizer, which validates signature, issuer, expiry and scope and cannot
validate a sender constraint. Dropping the binding silently would retire a
Current control at cutover. ADR-0012 owns pool isolation,
ADR-0013 lifecycle and placement, ADR-0005 object classification, ADR-0016 and
ADR-0017 tenant storage credentials and the read path, and ADR-0010 the SEC-33
recovery profile; none is reopened here.

## Decision

1. **Edge.** The production edge is a Regional API Gateway REST API (EDGE-06)
   with a directly associated AWS WAF web ACL (EDGE-05), plus a second,
   identity-specific web ACL on the Cognito user pool (EDGE-05A), as Security
   section 3 and BOM EDGE-05/05A/06 already fix. This record decides only what
   that section leaves open. EDGE-06A (HTTP API) stays a Phase 0 comparison
   only; adopting it needs its own ADR that accepts the missing direct WAF
   association and the other REST-only capabilities, updates the BOM, cost and
   threat model and reruns every edge test (BOM EDGE-06A, Security section 3),
   and that record amends this clause without disturbing clauses 3 to 8. The
   edge limits Security section 15 dates — body ≤256 KiB, integration timeout
   ≤10 s, `202` beyond it — bind every throttle class in clause 2 (NFR-SEC-007,
   NFR-AVL-008).
2. **Throttle classes.** Five named throttle classes carry separate stage and
   method throttles and separate WAF rate rules — `read`, `command`, `bootstrap`,
   `platform-admin`, `object` — and every route in the `/v1` operation inventory
   belongs to exactly one. A throttle class is orthogonal to the two identity
   route classes of Media clause 6: it shapes rate, never admission. The numbers
   come from WP-0.2 workload evidence and are written down before the WP-3.4
   edge measurement (P-04); the ≥30% throttle
   headroom already dated in the security document's design limits is the
   standing floor. Usage plans and API keys are tier shaping only, never
   isolation or admission (NFR-TEN-005).
3. **Two token classes, and only two.** A tenant-bound business access token
   (human and M2M) carries one immutable `tenant_id`, the membership/grant
   reference, `membership_version`, the placement/cell version and the
   server-issued `recovery_auth_epoch`. A bootstrap token carries `ActorContext`,
   its exact bootstrap client and token class and the environment/issuer
   `identity_recovery_generation`, and no tenant, membership, grant, placement or
   tenant-epoch claim. Wire spellings are exact; an alias or casing variant is a
   denial, not a normalization (TEN-002, EDGE-12). One business token selects one
   membership; a multi-membership subject switches by obtaining a new token.
   Bootstrap tokens reach only `session.memberships.list` and
   `session.tenant.select` (FN-API-10, DATA-15); a bootstrap token on a business
   route and a business token on a bootstrap route are both denials.
4. **Cognito is the proposed target issuer; Keycloak is not carried forward as a
   target dependency.** EDGE-08 on the Essentials or Plus feature plan (passkeys
   require it) with `DeletionProtection=ACTIVE` and retain policies, EDGE-09
   clients with no browser secret, EDGE-10 custom domain. The current platform
   keeps Keycloak and stays the sole authority for its cohort until that cohort
   passes a signed cutover; no period exists in which two issuers mint business
   tokens for one cohort. The client half of the SPA contract is carried forward
   unchanged: authorization code with PKCE only; access, refresh, ID tokens and
   any binding key held in memory, never serialized to browser storage; one token
   manager owning proof injection, nonce retry and 401 refresh (development plan
   section 8.3).
5. **Sender-constrained tokens are retained, and they require a Lambda
   authorizer.** The native Cognito JWT authorizer cannot validate a proof of
   possession, so proof-bound routes use a request-scoped Lambda authorizer that
   checks signature, issuer, expiry, `token_use=access`, an allowlisted
   `client_id`, the token class the route expects, and the proof. Authorizer
   response caching is disabled (TTL 0) on those routes, because a cache hit
   would skip proof validation. Replay claims are conditional writes with a
   bounded retention window, not an in-memory set; no DATA-nn row covers that
   store, so WP-2.5 allocates one rather than reusing DATA-11, DATA-15 or an
   outbox family. Three values this record needs are stated by no register row,
   so they enter through WP-0.3 as `Proposed` rows with a security owner, a
   verification and a G2 gate (NFR register section 16, the NFR-CAP-009 and
   NFR-MNT-009 precedent): proof acceptance window ≤60 seconds of clock skew;
   replay claim retained at least twice that window; bootstrap token lifetime
   ≤5 minutes, single selection use (clause 7). Until those rows exist the three
   are stated here in prose and cited to no ID, and G0 confirms or replaces each.
   This answers the NFR-SEC-001 binding question in favour of preserving the
   binding; that row's status changes when G0 accepts this record.
6. **The token is evidence, not authority.** Deriving an immutable,
   request-local `TenantContext` from a verified `TenantAccessDecision` obtained
   from `tenant-admission-api` before any repository, cache, object or provider
   call (P-07); the consistency-assertion status of a tenant value in a path,
   body, query or header, where unequal is a denial and never a correction
   (REC-06); `PlatformScope` separation and the forbidden sentinels (P-06); and
   the platform-administration exception with its explicit target resolved
   through Tenant Management, its reason, MFA and TTL policy and its audit of
   the target (REC-05, NFR-SEC-014) all stand exactly as ADR-0012 clauses 4 and
   6 decide them, and none is reopened here. This record adds one obligation,
   the binding of the decision itself: the decision binds request nonce,
   principal, tenant, context, grant, `issuedAt`/`expiresAt` and every relevant
   version and epoch, and a mismatch, replay, unknown, stale or unavailable
   decision fails closed.
7. **Staleness window and lifetimes, recorded here.** Section 14 of the NFR
   register names this record — "Identity ADR (ADR-6)" — as the recorder for the
   authorization staleness window and the token lifetimes, so this record
   records them, before the WP-3.4 and G2 measurements that consume them (P-04).
   Membership removal, suspension or entitlement reduction blocks new commands
   within 5 minutes; the business access token lives ≤60 minutes. A cached
   admission decision therefore lives no longer than the staleness window, and
   its cache key includes tenant, principal, context, `membership_version` and
   `recovery_auth_epoch`, so a version or epoch bump invalidates by construction
   rather than by expiry; mutable decisions are never cached globally. Bootstrap
   token lifetime is ≤5 minutes, single selection use, on the WP-0.3 row that
   clause 5 raises. NFR-TEN-004 and NFR-SEC-002 read `Proposed` until the pull
   request that accepts this record at G0 moves them to `Stated` against these
   two values, as NFR register section 16 requires and as ADR-0012 clause 7
   already anticipates. Capability TTLs stay where NFR-SEC-009 leaves
   them (upload ≤15 minutes, exact-part and checksum-bound; read ≤5 minutes and
   only where ADR-0017 permits) — section 14 names ADR-16 and ADR-17 as their
   recorder, not this record — and every capability issue and object read
   rechecks current admission.
8. **Passkeys, migration and edge data class.** Passkeys are enrolled fresh in
   the target user pool under an existing authenticated session, with an exact
   relying-party ID, allowlisted origins, required user verification and one-time
   short-lived challenges; no authenticator material is copied or re-created from
   current-platform state (R-10). Account-linking evidence is Restricted class
   (NFR-CMP-001), independently retained per SEC-33 and ART-20. Tokens, proofs,
   callback parameters and linking evidence never appear in a URL, access log,
   WAF log (SEC-20), trace, event or persisted item (P-20, NFR-SEC-006,
   NFR-OBS-001). Every denial returns one opaque shape that is not a
   tenant-existence oracle, and is audited (NFR-SEC-012).

Left open deliberately, with its closer: the Cognito feature-plan tier and the
pre-token-generation trigger version and flow plan, priced in the WP-0.4 cost
worksheet and selected at G0; the SEC-33 identity disaster-recovery profile,
which stays `Decision pending` at NFR-REC-009 and belongs to ADR-0010; the
per-class throttle numbers from WP-0.2; and the per-endpoint move from `baseline`
to named read grants, which is WP-0.8 and follows this token model.

## Consequences

### Positive

- WP-2.5 can start: claim set, token classes, authorizer shape and admission
  call order are fixed, and WP-2.5A's lifecycle and fence work inherits that
  claim model.
- The security posture does not regress at cutover; the binding the current
  platform enforces survives the move.
- One request path produces tenant identity, so every isolation fixture has a
  single place to attack (P-08, NFR-TEN-001).

### Negative and accepted risks

- A Lambda authorizer on proof-bound routes adds an invocation, its latency and
  its cost to every request and cannot be cached away; the NFR-AVL-002/003
  budgets absorb it and G3 measures it.
- The replay-claim store is a new write on the hot authentication path and a new
  availability dependency; it fails closed, turning its outage into denial rather
  than bypass.
- Fresh passkey enrolment means a migrated user re-enrols; staged enrolment and
  the RB-09 runbook bound the lockout risk, which stays R-10.
- Recording the staleness window and the token lifetime here commits the package
  to 5 minutes and ≤60 minutes before any measurement exists to challenge them.
  That is what P-04 demands of a named recorder, and the accepted cost is that a
  WP-3.4 or G2 result which disagrees needs a superseding record rather than a
  quiet edit. The three WP-0.3 values and NFR-SEC-009's TTLs stay open.

### Alternatives considered

| Alternative | Why rejected or deferred |
| --- | --- |
| Keycloak carried forward as the target issuer | Keeps a self-managed identity service, its VPC and its availability inside a serverless target; the edge, WAF, SEC-33 recovery and cost model are all built on EDGE-08 |
| Cognito JWT authorizer alone, bearer tokens accepted | Cheapest, but retires a control the current platform enforces today; NFR-SEC-001 demands the binding be preserved or the bearer choice justified, and no justification survives the XSS-exfiltration case |
| mTLS or certificate-bound tokens instead of a proof | A browser SPA cannot manage client certificates; deferred as an M2M-only option, not decided here |
| One multi-tenant token with a tenant selector claim | Breaks TEN-002's one token, one membership rule and makes every downstream check conditional on a client-supplied selector |
| HTTP API (EDGE-06A) at the edge | No direct WAF association; SEC-002 and risk R-06 already settle this |
| Skip the admission call when the path tenant equals the claim | A token is a snapshot; the 5-minute staleness window cannot be met from claims alone (P-07, risk R-16) |
| Cache admission decisions globally, or cache the authorizer result | Pool section 5 forbids a global cache of mutable decisions, and a cached authorizer result bypasses proof validation |

### Affected requirement, NFR and principle IDs

SEC-001, SEC-002, SEC-003, TEN-002, TEN-004, SEC-OBJ-001, DR-001; NFR-SEC-001,
NFR-SEC-002, NFR-SEC-006, NFR-SEC-007, NFR-SEC-009, NFR-SEC-012, NFR-SEC-014,
NFR-TEN-001, NFR-TEN-003, NFR-TEN-004, NFR-TEN-005, NFR-CAP-009, NFR-AVL-002,
NFR-AVL-003, NFR-AVL-008, NFR-OBS-001, NFR-CMP-001, NFR-REC-009; P-04, P-05,
P-06, P-07, P-08, P-13, P-19, P-20, P-25, P-29, P-32.

### Enforcement

- **Exists today.** `internal/sharedkernel` already makes `NewTenantContext` and
  `NewSystemTenantContext` the only constructors and requires an allowed,
  complete `AdmissionDecision`. `tools/archcheck`'s `sentinel-tenant` rule fails
  a build on a literal that is exactly `global` or `public`, on a
  `TENANT#global`, `TENANT#public` or `TENANT#platform`-shaped string and on a
  hard-coded tenant id; `tools/repocheck`'s hygiene scan fails one on a private
  key, an AWS access key id or secret assignment, a GitHub or Slack token, a
  presigned-URL signature or a hard-coded tenant id in production Go code.
  `make verify` runs both, and `test/tenantisolation`, locally with no cloud
  credential (P-32).
- **Real but not yet sufficient.** `AdmissionDecision` carries no `IssuedAt`,
  `ExpiresAt` or nonce field today, so clause 6's freshness and replay half is
  not enforceable in code: WP-2.5 adds those fields and their validation, and
  `test/tenantisolation` gains a clock-controlled expiry case. The hygiene scan
  has no proof-, bearer- or JWT-literal pattern; WP-2.5 adds one alongside the
  authorizer.
- **To be added by WP-2.5, the package that builds the edge.** The identity
  fixture family, paired Tenant A / Tenant B / Platform: forged, expired and
  wrong-class tokens; stale `membership_version`, `recovery_auth_epoch` and
  `identity_recovery_generation`; alias and casing claim variants; path, body,
  query and header tenant mismatch; a token without its proof; a replayed proof;
  each token class on the other's routes; platform administration without reason
  or MFA. Each must deny. No such fixture exists yet — `test/tenantisolation`
  holds scope tests only — and G2 is where the family becomes evidence.
- **To be added by WP-2.5.** A named prohibition keeping inbound adapters from
  constructing a `TenantContext` anywhere but the admission adapter. The rule
  stands, but `tools/config/architecture-boundaries.json` carries three
  `forbiddenImports` entries today and none of them is this one, so the analyzer
  does not enforce it yet.
- **To be added by WP-0.8, once one operation inventory exists on `main`.** The
  route-catalogue rule: a route naming neither a token class nor a grant fails
  (NFR-CAP-009 uses that pattern). `tools/repocheck` runs five checks today —
  branch name, hygiene, committed compiled binaries, non-text content, dependency inventory — and
  has no route, grant or
  inventory rule; G3 is where WP-0.8's per-endpoint grants become its evidence.
- **To be added with the first template; no infrastructure template, stack or
  deployment workflow exists in this repository today.** Infrastructure
  assertions at G1/G2: EDGE-05 associated with EDGE-06, EDGE-05A with EDGE-08,
  authorizer cache TTL 0 on proof-bound routes, no HTTP API in a production
  stack, body limit and timeout as stated.
- **Gate evidence.** `make verify` proves the claim, class and context rules
  locally, with no cloud credential (P-32), once WP-2.5 writes them; G2 adds real
  temporary-credential negatives (P-19). `python3 scripts/verify_artifacts.py`
  keeps this record's status, date, sections and index row honest (P-30).

### Ratified at

G0, as evidence row 6 of `docs/gates/G0.md`; authoring is not acceptance and the
record stays Proposed until the owner accepts or rejects it. Reviewers per
development plan section 3.3: security owner and platform owner for the identity,
WAF and secrets row; tenant platform owner and security owner for the
`TenantContext` and scope row; domain architecture owner and every consuming
context owner for the contract row, because clause 3 changes the `/v1` operation
inventory; architecture owner for the ADR itself. G2 verifies the fixture family,
G3 measures the authorizer's latency and cost, G9 exercises identity recovery
(RB-22).

## Related backlog items

WP-2.5, WP-2.5A, WP-0.2, WP-0.3 (the three new numeric rows), WP-0.4, WP-0.8,
WP-1.2, WP-2.1 (capability recheck), WP-3.4; G0 evidence row 6; roadmap
section 6 row 6; REC-01, REC-04, REC-05, REC-06, REC-09; risks R-06, R-10,
R-16, R-20; the 2026-09-07 second-pass review-log finding F-11 and its open
item 5; current-platform backlog item ARCH-001, which tracks G0 at P2 behind
the REL-001..003 reliability items.
