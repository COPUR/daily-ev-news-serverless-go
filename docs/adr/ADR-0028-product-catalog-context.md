# ADR-0028: Product catalog, and why a version you can go back to must be frozen

Status: Proposed

Date: 2026-09-14

## Context

Product catalog is a supporting context: an anti-corruption layer around vendor
import contracts, and a supplier of product projections.
[Domain and integration architecture](../aws-serverless/DOMAIN_AND_INTEGRATION_ARCHITECTURE.md)
§3 states its invariants as "import is idempotent; chunk validation completes
before an atomic active-version pointer switch; rollback target remains
immutable" for `CatalogImport`, and "product identity, version and provenance is
stable within one import revision" for `CatalogProduct`.

Those three clauses are unusually specific, and each of them fails in a
different way if taken loosely. This record states how each is made checkable
rather than promised.

The context is Proposed code under the ADR-0021 exception, alongside the five
contexts already recorded.

## Decision

1. **An import's identity for retry purposes is the hash of the file, not an
   identifier a caller supplies.** A hash of the bytes cannot disagree with the
   bytes. The source-hash row is written in the same commit as the import, so a
   second offer of the same file collides on a row that already exists. Keys are
   per tenant, so two tenants may load the same vendor file.

2. **An import declares its chunk count up front.** Without it, completeness is
   unanswerable: a file that stopped early looks finished. A missing chunk and a
   failed chunk both fail the same check, which is why a partial file cannot be
   activated.

3. **A chunk is accounted for once.** Re-reading one would let a second attempt
   change what an earlier check approved, which is the immutability defect one
   step earlier than the version that suffers from it.

4. **The active-version pointer lives on the `Catalog` aggregate, not on the
   import.** Switching it is then a single write. An import that could mark
   itself active would make activation two writes, and between them a catalogue
   with no active version, or two, is reachable. The repository commits the
   catalogue and the import it activated together, checking both expected
   versions before either row moves.

5. **An activated import is terminal.** It takes no more chunks and cannot be
   rejected. That is exactly what makes it a rollback target: a target that
   could change is not one. Superseding it is another import becoming active,
   which does not touch it.

6. **A rollback target must be a version this catalogue actually served.**
   Rolling back to something merely validated would point the catalogue at a
   version nobody ever saw and which is not frozen.

7. **A product's identity is derived from the vendor's key, and what it says
   belongs to the import that said it.** Deriving makes "the same product"
   answerable across imports; scoping the statement to the import is what leaves
   an earlier version readable exactly as it was. Product rows are keyed
   import-first, so a newer version writes different rows rather than
   overwriting older ones. The immutability rule is a key layout, not a promise.

8. **A reclassification supersedes rather than edits.** It derives a new import
   from the live one, restating every product and moving the ones in scope, and
   leaves it **validated but not activated**. A migration is therefore two
   decisions, and the version it came from is untouched.

9. **Governed commands preview before they act.** A rollback or a
   reclassification with no confirmation returns what it would do, how many
   products it affects, and the phrase required to confirm it. The phrase is
   derived from a digest of the material involved, so it cannot be learned once
   and reused, and a confirmation cannot be replayed once the catalogue has
   moved on.

10. **Changing what the catalogue says is a person's decision.** A service
    principal is refused every path that alters what readers see. A worker doing
    that unattended is how a bad vendor file becomes everybody's problem at
    three in the morning.

11. **Reading and administering are separate grants**, `catalog:read` and
    `catalog:admin`. Holding one never implies the other.

12. **One fact crosses the context boundary:** EVT-CAT-001
    `catalog.import.activated.v1`, carrying counts and the version replaced,
    never the products. It distinguishes a rollback from a promotion, because
    the two mean opposite things to anyone watching and a consumer that could
    not tell them apart would treat a recovery as a release.

## A contradiction between two package documents, resolved

[Tenant access implementation plan](../aws-serverless/TENANT_ACCESS_IMPLEMENTATION_PLAN.md)
§3.7 lists the current platform's `catalog.product.changed` topic as porting to
a `catalog.product.changed.v1` tenant fact. The integration event catalogue in
§7 of the domain document lists only EVT-CAT-001 for this context, and its
preamble says the catalogue is deliberately small and internal step details stay
local.

The domain document wins, and the plan's row is amended in this change rather
than left contradicting it. A fact per product for a whole import is an
unbounded fan-out of internal steps, and an activation already tells a read
model that everything it holds for this tenant is superseded. If a per-product
fact is later shown to be needed, it is a catalogue addition with its own
record, not an assumption.

## Consequences

### Positive

- "What did the catalogue say last Tuesday, and who changed it" is answerable
  from the record, because no version is ever edited.
- A migration that would change nothing is refused rather than run, so an
  operator learns that from the preview rather than from a no-op activation.

### Negative and accepted risks

- Every version stores its own product rows, so a catalogue with many versions
  stores each product many times. That is the price of immutability, bounded by
  200 activations per catalogue; beyond that the catalogue is refused rather
  than trimmed, because trimming is the deletion this decision exists to avoid.
- A reclassification restates the whole live version into one chunk, which caps
  a reclassifiable catalogue at the per-chunk product bound. A larger catalogue
  needs chunked derivation, which is not built.
- The confirmation phrase is not a secret and is not rate-limited here. It
  prevents mistakes and replay, not a determined operator.
- Products are read through the active version only. There is no way to read a
  superseded version's products through the use cases, though the rows remain.

### Alternatives considered

| Alternative | Why rejected or deferred |
| --- | --- |
| A caller-supplied idempotency key for imports | A hash of the file cannot disagree with the file; a key can |
| The active pointer on the import | Activation becomes two writes, with a no-active or two-active state between them |
| Editing products in place | Every earlier version becomes a description of the present rather than a record of the past |
| Activating the reclassified version automatically | A migration should be two decisions, not one |
| A generic "yes" confirmation | A phrase that matches anything is a checkbox |
| Emitting a fact per changed product | Unbounded fan-out of internal steps; the activation already says everything changed |

### Affected requirement, NFR and principle IDs

P-06 (explicit scope), P-07 (verified identity), P-11, P-12 (dependencies
inward), P-14, P-16 (access patterns before tables), P-21 (governed operator
commands: preview, reason, confirmation phrase). Event EVT-CAT-001. Command
CMD-CAT-001. Grants `catalog:read`, `catalog:admin`.

### Enforcement

`make verify`. Specifically
`TestNothingIsVisibleUntilEveryChunkHasBeenChecked`,
`TestAnActivatedVersionIsFrozenAndIsTheOnlyRollbackTarget`,
`TestTheActiveVersionSwitchesInOneWrite`,
`TestAChunkIsReadOnceAndAProductAppearsOnce`,
`TestTheSameFileOfferedTwiceIsOneImport`,
`TestAnEarlierVersionIsUnchangedAndRollingBackRestoresIt`,
`TestAReclassificationSupersedesAndLeavesTheOldVersionIntact`,
`TestAConfirmationPhraseIsBoundToWhatItConfirms`,
`TestChangingTheCatalogueIsAnOperatorsDecision` and
`TestTenantIsolationACatalogueIsReadableOnlyInsideItsOwnTenant`.

Dropping the tenant from the catalogue partition, removing the completeness
check, and skipping the confirmation comparison each fail a named test.

### Ratified at

G0.

## Related backlog items

WP-7.2, WP-7.4, WP-8.x (the seven `catalog_*` collections), ADR-0006 (identity
provider), ADR-0003/0004 (AWS SDK admission), ADR-0027 (the governed-command
shape this follows).
