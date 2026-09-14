# ADR-0028: Product catalog context — governed bulk change, and an actor a caller cannot name

Status: Proposed

Date: 2026-09-14

## Context

Product catalog is the Supporting subdomain that
[ADR-0002](ADR-0002-bounded-context-extraction-order-and-data-ownership.md)
places alongside CPO intelligence in the extraction order, before Newsletter.
Newsletter, CPO intelligence and four other contexts already exist in this
repository; this one did not, so the order was being followed everywhere except
here.

The context is small and its shape is already settled by documents on this
branch. `docs/api/API_CATALOGUE.md` section 4.14 names five operations,
`docs/current-platform/ROUTE_TO_OPERATION_DISPOSITION.md` section 5.7 dispositions
the five surfaces the current platform serves, and
`docs/aws-serverless/TENANT_ACCESS_IMPLEMENTATION_PLAN.md` section 3.7 names the
aggregate: "`Product` aggregate with embedded inventory; vendors, categories,
warehouses as reference values; import and migration runs under Workflow
evidence". This record states what the code decided where those documents left
a choice open, and nothing more.

One finding drove the design more than the rest. The disposition records, of
every row in this context:

> Every row in this context currently accepts `X-Catalog-Actor-Id` as an
> alternative to the operator session. A caller-supplied header naming the
> actor is the confused-deputy pattern the domain map's supersession table
> names, and it is finding A-1.

A context whose every route lets the caller nominate who is acting cannot
produce evidence, because the actor on the evidence is whoever the caller said.
Since this context's whole job at G7 is governed bulk change — reclassify a
category, roll it back — evidence is most of what it is for.

## Decision

1. **The actor is never a parameter a caller controls.** `ImportCatalogCommand`,
   `ReclassifyCommand` and `RollbackCommand` have no actor field. Each use case
   takes the subject from the verified `TenantContext` that admission issued, and
   the domain refuses any command carrying a blank actor. Finding A-1 is closed
   by the type, not by a validation rule that a later route could forget.

2. **Inventory lives inside the `Product` aggregate; vendors, categories and
   warehouses stay references.** A stock level is meaningless apart from the
   product it counts and the two have to change together, so inventory is inside
   the consistency boundary. The other three are held as opaque references and
   never created here, so importing a catalogue cannot quietly make this context
   the authority for a fact another context states (P-01).

3. **An import is bound to the bytes it was accepted for.** The payload arrives
   through the bounded upload flow; this context holds the object reference and
   the content hash the validation chain settled on, never a storage key and
   never the rows. The worker that later applies the import presents the hash of
   what it actually read, and a mismatch is refused. A file swapped between
   acceptance and application is caught rather than imported.

4. **Bulk reclassification is version-checked against a count the caller
   states.** `ReclassifyCommand` carries `ExpectedTotal`. A run that would move a
   different number of products is refused. A bulk command written against a
   catalogue that has since changed is exactly where "it did what I asked" and
   "it did what I meant" come apart, and the count is the cheapest way for the
   caller to say what it meant.

5. **A run records every product it moved, and a rollback restores only those.**
   The run holds the product list rather than the filter that produced it,
   because a filter re-run later matches a different set. Each product carries
   its own reclassification evidence stamped with the run id, and
   `Product.RestoreCategory` refuses unless the run id and the original value
   both match what the product itself recorded. A run therefore cannot undo a
   change it did not make, even when a later change moved the same product
   somewhere else.

6. **Rolling back a rollback is refused.** `MigrationRolledBack` is terminal. A
   second reversal would make the evidence trail ambiguous about which
   classification is in force.

7. **No state has a self-transition, in any of the three tables.** A redelivered
   command is refused rather than absorbed, so a caller never believes something
   moved when it did not, and a "reclassification" to the category a product is
   already in cannot record rollback evidence that would restore nothing.

8. **Applying an import is the system branch; everything else is a person's.**
   CMD-CAT-001 names services as the issuers of the apply step, so `ApplyImport`
   refuses an actor however many grants it holds, and the other use cases refuse
   a system actor. `catalog:read` and `catalog:admin` are separate grants,
   because the people who look up a product are not the people who rewrite a
   category.

## Consequences

### Positive

- Finding A-1 is closed structurally. There is no field for a caller-supplied
  actor, so no future route can accidentally honour one.
- The rollback is exact rather than approximate, and provably so: the tests
  include a product moved again after the run, which the rollback then refuses
  rather than silently restoring to the wrong value.
- A swapped import file is a refusal rather than a silent data change.

### Negative and accepted risks

- `ExpectedTotal` makes a bulk reclassification fail on a busy catalogue that
  changed between the caller reading it and issuing the command. That is the
  intended trade: a refused command is cheaper than an unintended bulk move, and
  the caller re-reads and re-issues.
- Holding the product list on the run bounds a run at `MaxProductsPerRun`
  (10,000) and at `MaxReclassificationScan` (1,000) in the use case. A larger
  reclassification needs a different design — probably a Workflow-driven run in
  batches — and this record does not provide one.
- Discontinued is terminal, so reinstating a withdrawn line means a new product
  with a new identity. That is deliberate, and it will be wrong for the case
  where a line genuinely returns unchanged.

### Alternatives considered

- **Inventory as its own aggregate.** Rejected: every stock change would then
  need a cross-aggregate transaction to stay consistent with the product it
  counts, which is the coupling an aggregate boundary exists to avoid.
- **Rollback by re-running the filter inverted.** Rejected: a filter re-run later
  matches a different set, so the rollback would touch products the run never
  did.
- **Taking the actor from the command and validating it against the context.**
  Rejected: a field that is sometimes authoritative is a field someone will one
  day trust. Removing it is cheaper than guarding it.

### Affected requirement, NFR and principle IDs

`P-01` (one authority per fact), `P-06` (explicit `DataScope`), `P-07` (tenant
identity only from verified admission), `P-11` (context integration through
contracts and commands), `NFR-MNT-002` (coverage), `NFR-TEN-001` (tenant
isolation), CMD-CAT-001 and EVT-CAT-001.

### Enforcement

- `tools/archcheck` rules `layer`, `layer-position`, `boundary`, `cross-context`,
  `package-name`, `domain-tags`, `scope-parameter` and `context-value` all apply
  to `internal/catalog` and pass.
- `make cover` holds the domain at 85% and the application at 75%; this context
  measures 96.6% and 84.9%.
- `make test-tenant-isolation` selects this context's isolation tests by their
  `TestTenantIsolation` prefix along with every other context's.
- What is **not** enforced by tooling: nothing yet checks that a route handler
  ignores an `X-Catalog-Actor-Id` header, because no inbound adapter for this
  context exists. When WP-7.2 adds one, that check belongs with it. Until then
  clause 1 is enforced by the absence of a field, which an inbound adapter
  cannot reintroduce without changing the command type this record names.

### Ratified at

G7 ratifies this record with WP-7.2. Until then everything under
`internal/catalog` is Proposed code with no authority under
[ADR-0021](ADR-0021-go-module-identity-and-pre-g0-implementation-start.md), and
no gate outcome depends on it.

## Related backlog items

WP-7.2 (the catalogue work package), WP-8.x (porting the seven `catalog_*`
collections), and the DATA-11 key design that
[ADR-0003](ADR-0003-dynamodb-keys-indexes-consistency-and-retention.md) proposes,
which the outbound adapter for this context will need and which the owner has
not accepted.
