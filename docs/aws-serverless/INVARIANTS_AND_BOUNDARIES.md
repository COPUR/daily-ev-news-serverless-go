# Invariants and Boundaries

Status: Proposed; describes the Content and Editorial slice and the shared
kernel as they are implemented under the ADR-0021 exception. The code it
describes is Proposed and carries no authority.

Last reviewed: 2026-09-13

Two different things, kept in two different places on purpose.

An **invariant** is a rule about the business that must hold no matter which
entry point is used. It lives inside an aggregate or the shared kernel, it is
enforced by code that runs on every path, and it has a test that fails when the
rule is removed.

A **boundary** is a rule about the shape of the system — what may depend on what,
and where one context stops. Some boundaries are enforced at runtime by the type
system and by explicit checks; the rest are enforced at build time by an analyzer
that reads the source, because a boundary nobody checks is a diagram.

Every row cites the file and the symbol that enforces the rule, and the test
that fails when the rule is removed. Symbols are cited rather than line numbers
on purpose: a line number is stale the next time anyone edits above it, and a
citation nobody rechecks is exactly the diagram this document argues against.

---

## 1. Business invariants — `internal/content/domain`

Everything in this section runs inside the aggregate. No use case, adapter or
entry point can skip it.

| # | Invariant | Enforced at | Proven by |
| --- | --- | --- | --- |
| B-01 | The editorial lifecycle is exactly `DRAFT → UNDER_REVIEW → APPROVED → PUBLISHED → ARCHIVED`, with rejection and withdrawal returning to `DRAFT` and `ARCHIVED` terminal | `state.go` — the `transitions` table, which is the whole specification | `TestEditorialStateTransitionTableIsExhaustive` enumerates all 25 ordered pairs; `TestArchivedIsTerminal` |
| B-02 | An illegal transition is a typed error, never a silent no-op — and a repeated command is refused rather than absorbed | `state.go` `CheckTransition`; every self-transition is absent from the table | `TestIllegalTransitionIsATypedErrorNotASilentNoOp`, `TestSelfTransitionIsAlwaysIllegal`, `TestRepeatedCommandIsRefusedRatherThanIgnored` |
| B-03 | Every state change names the version it expects, and a refused command mutates nothing | `article.go` `guard`, called first by every command | `TestEveryCommandEnforcesTheExpectedVersion`, `TestIllegalTransitionsAreRefusedAndLeaveTheAggregateUntouched` |
| B-04 | An approval binds an exact revision **and** its content hash; if the article has moved on, the approval is refused, never rebound | `article.go` `Approve` — it checks the named revision and then the hash | `TestApprovalMustNameTheCurrentRevisionAndHash` |
| B-05 | An article cannot be approved for publication without a cover asset, and the asset must be validated *in the same scope* | `article.go` requires one; `application/service.go` asks Media whether it is validated | `TestApprovalRequiresACoverAsset`, `TestApproveAsksMediaInTheSameScopeAndRefusesAnUnvalidatedCover` |
| B-06 | Publication requires a live approval and an explicit timestamp at or after it | `article.go` `Publish` — a live approval, an explicit timestamp, and that timestamp at or after the approval | `TestPublishRequiresAnExplicitTimestampNotBeforeApproval`, `TestPublishWithoutALiveApprovalIsRefused` |
| B-07 | An approval never authorises a second action: withdrawal discards it, and so does a new revision | `article.go` — `WithdrawApproval` and `Revise` both set `a.approval = nil` | `TestWithdrawApprovalDiscardsTheApproval`, `TestRevisingAfterWithdrawalInvalidatesTheOldDecision` |
| B-08 | A published thing is immutable: only a `DRAFT` is editable, and a correction is a new revision with its own provenance | `article.go` | `TestReviseIsRefusedOutsideDraft` |
| B-09 | Revisions are append-only, numbered from one without gaps, and the history handed to a caller is a copy | `article.go` on rehydration; `article.go` `Revisions()` copies | `TestRehydrateArticleRefusesADiscontinuousHistory`, `TestRevisionHistoryIsNotAliasedToTheCaller` |
| B-10 | Model output is advisory: a model may populate a draft, every transition names a human `ActorId`, and an approved article takes no further proposals | `value.go` — `Provenance` is human or model; `article.go` refuses enrichment outside `DRAFT`/`UNDER_REVIEW` | `TestModelProvenanceMayDraftButNeverDecide`, `TestEnrichmentIsRefusedOnceApproved`, `TestAModelMayDraftButTransitionsNameAHuman` |
| B-11 | A variant is bound to one exact revision and locale and is never re-pointed — there is deliberately no method to move its source | `variant.go` | `TestVariantIsBoundToItsSourceRevision`, `TestNewVariantRefusesAMismatchedSourceOrForeignScope` |
| B-12 | Stored content must still match the hash an approval was bound to | `article.go` — `RehydrateRevision` recomputes and compares | `TestFromArticleRecordRefusesContentThatDoesNotMatchItsHash` |
| B-13 | Every event that announces a state change says which change it was, and the change is legal by the table | `article.go` captures the state before each commit; `events.go` `StateChange` carries it | `TestEveryStateChangeEventCarriesItsTransition`, whose two archival cases prove the one transition that cannot be derived from the event name |

The value objects are where "a headline is not a string" is enforced:
`value.go` — `ArticleId`, `Headline`, `Body`, `Locale`, `ContentHash`,
`RevisionNumber`, `ActorId`, `MediaCorrelationId`, `Provenance`. Each has a
parser, a named grammar or bound, and an error that never echoes the rejected
input (`TestArticleIdErrorDoesNotEchoInput`).

---

## 2. Tenancy invariants — `internal/sharedkernel`

These are the rules a cross-tenant defect breaks. Start with `doc.go`.

| # | Invariant | Enforced at | Proven by |
| --- | --- | --- | --- |
| T-01 | A scope is a tenant or the platform, and there is no usable third state: the zero value fails closed | `scope.go` `Validate` | `TestZeroDataScopeIsInvalid`, `TestTenantScopeOfZeroTenantIdIsInvalid` |
| T-02 | There is no sentinel, default or fabricated platform tenant | `tenantid.go` `ParseTenantId` rejects them as values; `tools/archcheck` rejects them as literals | `TestParseTenantIdRejectsSentinelsAndMalformedInput`, `TestTenantSentinelsAndHardCodedIdsAreRefused` |
| T-03 | Tenant identity comes only from a verified principal plus Tenant Management's admission decision | `tenantcontext.go` — nine checks, each failing closed | `TestNewTenantContextFailsClosed` (13 cases: missing, forged, replayed, suspended, offboarding, stale, wrong-placement, …) |
| T-04 | A tenant value in a path, header, body or key is an assertion that can only reject, never a selector | `tenantcontext.go` `AssertTenant`, called from `application/service.go` | `TestTenantIsolationAssertedTenantCannotOverrideAdmission`, `TestTenantIsolationPathTenantCannotSelectAnotherTenant`, `TestTenantIsolationTenantHeadersAreIgnored` |
| T-05 | An application batch never mixes scopes | `tenantcontext.go` `AssertScope` | `TestAssertScopeRejectsMixedScope` |
| T-06 | A revoked membership or a moved epoch fences a context derived before it | `tenantcontext.go` `EnsureMembershipCurrent` and `EnsureEpochsCurrent` | `TestEnsureMembershipCurrentRejectsARevokedMembership`, `TestEnsureEpochsCurrentFencesOnEveryEpoch` |
| T-07 | Editorial work is tenant-owned; a platform context is not a master key | `domain/article.go` `requireTenantScope`, `application/service.go`, `adapters/outbound/keys.go` | `TestDraftArticleRefusesPlatformScope`, `TestTenantIsolationPlatformContextCannotActOnEditorialWork`, `TestTenantIsolationKeyBuildersRefuseAnUnusableScope` |
| T-08 | Keys are tenant-leading and built by the adapter from scope plus identity; a caller never supplies one | `adapters/outbound/keys.go` (the layout) and the builders below it | `TestTenantIsolationKeysAreTenantLeadingAndNeverCollide`, `TestTenantIsolationEveryStoredRowKeyIsTenantLeading` |
| T-09 | An aggregate or event is never written into a scope it does not belong to, and a row is never read under a scope it does not belong to | `adapters/outbound/record.go` `ToArticleRecord`, `ToOutboxRecord` and `FromArticleRecord`, each cross-checking the scope it was handed | `TestTenantIsolationWritingAForeignAggregateIsRefused`, `TestFromArticleRecordRefusesCorruptStorage` |
| T-10 | Even if an adapter returned a foreign aggregate, the use case refuses it | `application/service.go` `scopeFor` and the reload in `mutate` — defence in depth | `TestTenantIsolationAForeignAggregateFromAnAdapterIsRefused` |
| T-11 | Every admission failure produces the same refusal: the caller learns that it was refused, not which check refused it | `adapters/inbound/problem.go` `statusFor`; `handler.go` `contextFor` | `TestTenantIsolationEveryAdmissionNegativeIsRefusedIdentically` |
| T-12 | A capability the membership does not carry is refused, and refused identically to a foreign tenant, so a caller cannot learn which tenants it belongs to by comparing errors. A system principal holds no membership and so no grant; its authority is the service allowlist | `application/service.go` `scopeFor`, from the `grants` array in `contracts/tenant-admission.v1.json` | `TestTenantIsolationAGrantTheMembershipLacksIsRefused` (read does not imply write, write does not imply read, no grants can do nothing, and the two refusals are indistinguishable); `TestTenantIsolationASystemContextNeedsNoMembershipGrant` |
| T-13 | A fact is never published under a scope it does not belong to, and only the catalogued facts leave the context | `adapters/outbound/integration.go` `ToIntegrationEvent`, which checks the event's own scope against the one it is being published under rather than trusting it | `TestTenantIsolationAFactIsNeverPublishedUnderAForeignScope`, `TestOnlyCataloguedFactsAreExported` |

The paired fixtures are `internal/sharedkernel/tenanttest`. Tenant A and tenant B
share the same article id, idempotency key and content hash, so a passing test
passed because scope separated them —
`TestTenantIsolationFixturesDifferOnlyByScope` is the check on the fixtures
themselves.

---

## 3. Boundaries

### 3.1 Declared

`tools/config/architecture-boundaries.json` — every rule carries the reason a
reviewer reads when it fires:

- `layers` — every legal position and what each may import. This table is what the analyzer reads, not a description of something it hard-codes: editing it changes what is allowed, and a position with no entry is refused rather than left unrestricted.
- `forbiddenImports` — four named prohibitions (domain ✗ platform, application ✗
  adapters, inbound ✗ outbound, cmd ✗ domain).
- `forbiddenPackageNames` — `utils`, `helpers`, `common`, `models`, `services`,
  `misc`, `shared`, `base`, `lib`.
- `forbiddenDependencies` — AWS SDK v1, the X-Ray SDK, ORMs.
- `tenantSentinels` — the literals and the `tnt_` prefix, with tests and the
  fixtures package exempt.
- `domainPurity` — the serialization tags a domain type may not carry.

### 3.2 Enforced at build time

`tools/archcheck/main.go`, nine rules:

| Rule | Line | What it refuses |
| --- | --- | --- |
| `layer-position` | 160 | A package outside the four legal positions |
| `package-name` | 189 | An ownerless package name |
| `forbidden-dependency` | 209 | A named dependency |
| `third-party-in-core` | 218 | Any third-party import in `domain` or `application` |
| `boundary` | 229 | A named `forbiddenImports` pair |
| `layer` | 247 | An import the table does not allow |
| `cross-context` | 255 | One context reaching into another |
| `domain-tags` | 316 | A serialization tag on a domain type |
| `tenant-sentinel` | 350 | A sentinel or hard-coded tenant id in shipped code |

The import table itself is `checkLayerImport` in the same file.

Each rule has a test that builds a fixture module containing the violation and
asserts the rule fires — `tools/archcheck/main_test.go`. A guardrail that has
never been shown to fire is a comment.

`tools/repocheck` covers repository hygiene, committed compiled binaries,
non-text content, the branch standard and the dependency inventory (secret
shapes, developer paths, contactable addresses, any file whose leading bytes say
it is an executable, and any file that is not text a reviewer can read) on the
same principle, with the same kind of tests.

### 3.3 Enforced at runtime

These are boundaries the code holds, not the analyzer:

- **The context's outward boundary** is `application/ports.go`. Everything this
  context needs from the outside is one of those interfaces, and every
  tenant-owned method on them takes an explicit `DataScope`.
- **The trust boundary** is `adapters/inbound/handler.go` `contextFor`. Above
  that line a request is untrusted bytes; below it there is a verified,
  admitted `TenantContext` and nothing else confers tenancy.
- **The storage boundary** is `adapters/outbound/keys.go` and `record.go`.
  Records are separate types from aggregates, keys are built here, and bytes
  coming back are revalidated through the domain's own constructors.
- **The cross-context boundary** is `contracts/tenant-admission.v1.json`, a
  closed, versioned contract. Its client in `adapters/outbound/admission.go` is
  an anti-corruption layer: Tenant Management's vocabulary stops there, unknown
  fields are an error, redirects are refused, and anything but a clear yes is a
  no.
- **The composition boundary** is `cmd/content-editorial-api/main.go` — the only
  place a port and its implementation meet, and the only package that knows both.

---

## 4. Checking that any of this is true

```
make verify                  # everything below, offline, no cloud credential
make archcheck               # the boundaries
make repocheck               # hygiene, the branch standard, the dependency inventory
make cover                   # the per-layer coverage floors
make test-tenant-isolation   # every TestTenantIsolation..., across the module
make test-scripts            # the artifact check's own tests, standard library only
```

`make test-tenant-isolation` runs across the whole module and fails if fewer
than twenty isolation tests run. The suite lives in several packages, and a
gate pointed at one directory passes while testing nothing.

The gates were checked by breaking them, not by trusting them. Measured on
2026-09-13 against the merged tree:

| Break | Isolation tests that fail |
| --- | --- |
| `scopeToken` stops leading the key with the tenant | 8 — six in the storage adapter and two over HTTP |
| `scopeFor` trusts the caller's asserted tenant instead of asserting it | 2 |
| `scopeFor` stops checking the required grant | 1 |
| Either break reverted | 0 |

Re-measure after changing any of them. A number here that nobody has
reproduced is the claim this document exists to avoid.
