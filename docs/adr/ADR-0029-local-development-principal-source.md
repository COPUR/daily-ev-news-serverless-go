# ADR-0029: Local development principal source for the editorial API

Status: Proposed

Date: 2026-09-19

## Context

[ADR-0022](ADR-0022-content-editorial-vertical-slice.md) records, as an accepted
risk, that "the composition root verifies no token. It wires no authorizer, so
as composed it refuses every request." That risk has been measured. The
deployable starts, listens, shuts down cleanly, and answers `401
unauthenticated` to all eleven routes under
`/v1/tenants/{tenantId}/articles`; no request reaches Tenant Management, and no
use case below the handler is reachable at all. `inbound.WithVerifiedPrincipal`
— the only way to establish a principal, because `principalKey` is unexported —
has no caller outside its own test.

[ADR-0006](ADR-0006-edge-identity-authorization-and-token-binding.md) already
decides the production answer, and decides it against everything a laptop can
run. Clause 3 fixes **two token classes and only two**, and makes a bootstrap
token on a business route a denial — which every route of this deployable is.
Clause 5 retains sender-constrained tokens and requires a request-scoped Lambda
authorizer to validate the proof, answering the NFR-SEC-001 binding question
*in favour of* the binding. Clause 7 bounds a business access token at sixty
minutes and a bootstrap token at five.

None of that can exist here before G0: the cloud tier of `docs/gates/G0.md` is
locked, so this repository may carry no authorizer template, no Cognito client
and no credential. The result is a work package (WP-5.1) whose deployable
cannot be exercised end to end by the developer writing it, and a
`verify`-clean repository whose API surface has never served a request. P-32
requires that a clean clone prove the domain without a cloud account; today it
cannot prove this one.

This record decides how a principal is established **outside a deployed
environment**, and nothing else.

## Decision

1. **A third credential class exists, and it is development-only.** The editorial
   API accepts a locally minted credential that establishes `Principal{Subject,
   SessionId}` and nothing else. It is not ADR-0006 clause 3's business access
   token and not its bootstrap token: it carries no tenant, membership, grant,
   placement or epoch claim, and it is refused outright — not normalized, not
   ignored — if it carries one. It exists only where ADR-0006's edge does not,
   and it is never admitted by a deployed runtime.
2. **It is off unless it is named exactly.** `CONTENT_API_LOCAL_PRINCIPAL` must
   equal the literal `enabled`; `1`, `true`, `yes`, `on` and `ENABLED` are
   startup failures rather than synonyms, so no truthy-parsing habit from
   another system switches it on. Unset, the composition root wires
   `RequestContextPrincipals{}` alone and the deployable behaves exactly as it
   did before this record: every request refused.
3. **Enabling it without a key is a startup failure.** `CONTENT_API_LOCAL_PRINCIPAL_KEY`
   supplies at least thirty-two hex-encoded bytes from the process environment.
   No key is committed, no key is defaulted, and no key is generated at startup —
   a generated key would make every restart silently authoritative. Startup also
   refuses when a Lambda runtime marker is present.
4. **The credential is HMAC-SHA256 over a closed payload, and deliberately not a
   JWT.** Two base64url segments, one fixed algorithm with no negotiable field,
   a domain separator in the signed bytes, the signature verified before the
   payload is parsed, and MACs compared with `hmac.Equal`. The scheme is
   `Local`, not `Bearer`: a development credential that answers to the
   production scheme is one paste away from a production edge. The wire format
   is standard-library only, so no dependency admission is required.
5. **Its lifetime is bounded at issue, not at use.** A credential names an issue
   time and an expiry, and is refused when `expiry - issued` exceeds fifteen
   minutes — below both of ADR-0006 clause 7's bounds, because nothing here can
   revoke one. A credential minted to live a year is refused on its first use
   rather than accepted for its final fifteen minutes.
6. **Placement is observed, never claimed.** `Principal.Placement` comes from
   `CONTENT_API_LOCAL_PLACEMENT`, which the runtime supplies. A placement claim
   in a credential is a refusal, so a caller cannot name the cell it says served
   it and defeat the placement fence in `NewTenantContext`.
7. **Admission is untouched.** Verifying a credential establishes a subject and
   confers no authority. `TENANT_ADMISSION_ENDPOINT` stays required when this
   source is enabled, and every failure — absent, malformed, unsigned, signed
   with another key, expired, or carrying a claim it may not — produces the one
   existing `401 unauthenticated` refusal, so a caller never learns which check
   refused it.

8. **A development cover-asset allowlist, for the same reason.** *Amended
   2026-09-19:* establishing a principal made ten of the eleven routes
   reachable and left one that still could not be exercised. Approving an
   article binds a validated cover asset, Content asks the `MediaGateway` port
   (ADR-0022 decision 4), and Media and Documents is WP-7A.4 — so
   `StaticMediaGateway` starts empty, its `Validate` method has no production
   caller, and `approve` answers `422 cover_asset_required` always. The
   editorial lifecycle dead-ends at `UNDER_REVIEW`.

   `CONTENT_API_LOCAL_COVER_ASSETS` names the correlations a development
   process treats as validated. Each is parsed through the domain's own
   `mca_` grammar, so a malformed one is a startup failure rather than a
   correlation that silently never matches, and an allowlist naming nothing is
   refused rather than started. The same deployed-runtime guard covers it: one
   check now fences every development-only mechanism, not just the principal
   source. Unset, the composition is the empty gateway that validates nothing
   and refuses every approval.

What is explicitly left open: the production principal source. ADR-0006's
Lambda authorizer adapter, its proof validation, its replay store and its
`ActorContext` mapping are WP-2.5 work and are not begun here.

## Consequences

### Positive

- WP-5.1's deployable can be exercised end to end on a clean clone with no cloud
  account, which is what P-32 asks of it, and the editorial lifecycle behind the
  handler is reachable for the first time.
- The credential cannot become a second source of tenant identity. Because the
  payload is closed, the attempt to add a tenant or a grant to it fails as a
  refused credential rather than as a silently ignored field that a later change
  could start reading.
- ADR-0022's accepted risk is discharged in the safe direction: the default
  composition is byte-for-byte the refusing one, and a test asserts it.

### Negative and accepted risks

- **This is an unbound bearer credential, and ADR-0006 clause 5 decided against
  bearer.** Holding the key is the whole of its authority; there is no proof of
  possession, because there is nothing local to bind to. This is a deviation
  from a `Proposed` clause, recorded here rather than discovered later, and it
  is confined to environments where clause 5's edge does not exist. If G0
  accepts ADR-0006 as written, clause 3's "two token classes, and only two"
  needs an amendment naming this third, non-edge class, or this record is
  rejected.
- **The fence is configuration, not compilation.** The verifier is compiled into
  the binary; what keeps it off is an exact environment spelling, a key that no
  deployed configuration carries, and a runtime-marker check. A build tag was
  considered and rejected below. An operator who sets both variables in a
  deployed environment defeats this, and only the marker check would object.
- **A minting primitive ships in the deployable.** `SignLocalDevelopmentToken`
  is exported so a developer can mint a credential without a second
  implementation of the format drifting from this one. Anyone holding the key
  could already mint one; this makes it convenient rather than newly possible.
- **`CONTENT_API_LOCAL_PLACEMENT` unset leaves the placement fence inert**, as it
  is today, because `NewTenantContext` only compares placement when both sides
  name one. Local use should set it to the value the local admission responder
  returns.
- **The development cover gateway answers the same for every tenant**, and
  that is its honest difference from Media. Media validates an asset a tenant
  uploaded, so its answer is per-tenant; this stand-in cannot know that, so it
  says so rather than pretending to a per-tenant fact. It still refuses an
  unusable scope, so the port's contract is unchanged and the real adapter
  drops in without any caller changing —
  `TestTenantIsolationTheDevelopmentMediaGatewayStillRequiresAScope` holds that
  line. A development process that enables it can approve an article with a
  cover no tenant ever uploaded, which is exactly what it is for and exactly
  why it may not run anywhere else.
- The credential is not revocable within its fifteen minutes. Membership changes
  are still caught, because admission is consulted per request and its own
  staleness bound applies.

### Alternatives considered

| Alternative | Why rejected or deferred |
| --- | --- |
| Implement ADR-0006's Lambda authorizer adapter now | Needs the cloud tier of G0 — an authorizer template, a Cognito client and a credential — which is locked until the owner records G0 as Approved |
| Guard with a build tag rather than configuration | The only tag in use is `lambda.norpc`, which `make build-arm64` passes and a plain `go build` does not, so the untagged developer build would be the permissive one. A fail-open fence presented as the strongest one is worse than an honest configuration fence |
| Reuse ADR-0006's bootstrap token shape | Clause 3 makes a bootstrap token on a business route a denial, and every route here is a business route; adopting the shape would claim conformance this does not have |
| Accept a signed assertion from a trusted header | A header is caller-supplied data at some hop; `principals.go` exists precisely to keep that confused deputy out of the handler (P-07) |
| Call `StaticMediaGateway.Validate` from the composition root | Would make a test-only seam a production entry point, and the composition root would be deciding what Media validated — a business fact it does not own |
| Mint a key at startup when none is supplied | Every restart would silently become authoritative, and a process that starts open is the failure mode `loadConfig` was written to prevent |
| Leave the gap and test through the handler only | Leaves the composition root — the one place a port and its implementation meet — permanently unexercised, and leaves ADR-0022's risk open indefinitely |

### Affected requirement, NFR and principle IDs

TEN-002, TEN-004, SEC-003; NFR-SEC-001 (deviation recorded above),
NFR-SEC-006, NFR-TEN-001, NFR-TEN-003, NFR-MNT-001; P-05, P-07, P-11, P-13,
P-32. BOM row FN-API-16 is amended to record the development-only principal
source; no new BOM identifier is allocated, and no SEC-nn control is claimed.

### Enforcement

- `TestTheDefaultCompositionStillRefusesEveryRequest` (`test/editorial/local_token_test.go`)
  drives the unwrapped composition over HTTP and requires `401 unauthenticated`
  even when a credential a wired verifier would accept is presented. This is the
  test that proves decision 2.
- `TestLoadConfigEnablesTheLocalPrincipalSourceOnlyForTheExactSpelling`,
  `TestLoadConfigRefusesToEnableTheLocalPrincipalSourceWithoutAUsableKey` and
  `TestLoadConfigRefusesTheLocalPrincipalSourceInADeployedRuntime`
  (`cmd/content-editorial-api/main_test.go`) prove decisions 2 and 3.
- `TestTenantIsolationALocalCredentialCannotCarryTenantIdentity`,
  `...CannotCarryGrants`, `...CannotChooseItsPlacement`,
  `...LocalCredentialKeysAreNotInterchangeable` and
  `...EstablishesOnlySubjectAndSession`
  (`internal/content/adapters/inbound/tenant_isolation_test.go`), plus
  `TestTenantIsolationALocalCredentialGrantsNoTenantAccess` and
  `...AnExpiredLocalCredentialStopsWorkingMidSession`
  (`test/editorial/local_token_test.go`), prove decisions 1, 5, 6 and 7 and are
  counted by `make test-tenant-isolation`.
- `TestDevelopmentMediaGatewayAnswersOnlyForItsAllowlist`,
  `TestDevelopmentMediaGatewayRefusesAnUnusableWiring` and
  `TestTenantIsolationTheDevelopmentMediaGatewayStillRequiresAScope`
  (`internal/content/adapters/outbound/developmentmedia_test.go`), with
  `TestLoadConfigRefusesACoverAssetAllowlistThatNamesNothing` and
  `TestLoadConfigRefusesTheCoverAssetAllowlistInADeployedRuntime`
  (`cmd/content-editorial-api/main_test.go`), prove decision 8.
- `TestLocalTokenVerifierBoundsTheValidityWindow` proves decision 5's
  issued-lifetime reading specifically, including that a credential minted to
  live a year is refused while still fresh.
- Each of the seven guarantees above was verified by breaking it in the source
  and confirming the suite fails; the result is recorded in
  [the package review log](../aws-serverless/PACKAGE_REVIEW_LOG.md).

### Ratified at

G0, by the architecture owner, with the security owner and platform owner named
in the development plan section 3.3 review table as the identity reviewers. This
record is `Proposed`; it is ratified or rejected alongside ADR-0006, on which it
depends, and it is not evidence that any gate passed.

## Related backlog items

WP-5.1 (Content and editorial slice), WP-2.5 (the edge identity work that
supersedes this source), WP-0.3 (the grant register and the three `Proposed`
NFR rows ADR-0006 clause 5 defers to), ADR-0006, ADR-0021, ADR-0022; roadmap
risk R-26.
