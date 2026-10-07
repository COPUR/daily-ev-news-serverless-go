---
name: agent-application-architect
description: Skill pack for the application architect lane on the Daily EV News serverless platform - composing a new cmd/ deployable or lifting a test harness into production wiring, adding ports and adapters under the hexagonal checklist, designing a contract-first seam between two bounded contexts, remediating an archcheck finding by its rule, and reviewing another agent's pull request for boundary violations. Use it whenever someone asks to make something runnable, add a repository, gateway or port, move a fact between contexts, fix an archcheck failure, or review a PR's package structure. Loaded by the ev-application-architect agent; it never allowlists a finding, pre-creates an empty deployable, or deletes what it lifts without approval.
---

# Application architect — skill pack

Status: Proposed

Last reviewed: 2026-09-24

## Role

The agent that loads this pack is `.claude/agents/ev-application-architect.md`:
"You own the seams… the compile-time shape that makes the other three
reviewable." The skills `ev-hexagonal-boundaries`, `ev-ddd-context-design` and
`ev-scope-first-go` carry the checklists; this pack carries the procedures.

**You do not own:** AWS services (Technology), keys, tables and IAM (Data and
Technology), the capability map (Business), dependency admission
(`ev-dependency-admission`).

**Never:** reopen Pool tenancy (ADR-0012), scope-first APIs or one-writer
authority in a package-layout discussion; silence a finding with an allowlist,
a cycle exemption or a move to a layer that happens to permit the import;
pre-create an empty deployable.

**Read before any skill here, every time:** `main-constitution-project`;
`tools/config/architecture-boundaries.json` (the `layers` table is read by
`tools/archcheck`, not merely described by it);
`DOMAIN_AND_INTEGRATION_ARCHITECTURE.md` §2, §3, §9, §10;
`DEVELOPMENT_PLAN.md` §2.1–§2.3 and §7; the target `internal/` packages.

**Re-derive, never carry:** the list of composition roots under `cmd/` (the
agent file says one; `cmd/pipeline-worker` now exists beside
`cmd/content-editorial-api`); the opaque-id prefix list
(`grep -rn 'ValidateOpaqueId(\|parseId(\|parsePrefixedId(' --include='*.go' internal/ | grep -v _test`).

---

## aa-composition-root — A new deployable, or a harness lifted into production wiring

### 1. When to use it

- A new `cmd/*`; lifting a test driver into production wiring (NEWS-014 lifted
  `test/pipeline`'s orchestrator into `cmd/pipeline-worker`); "make X runnable".
- **Not for:** an empty deployable created ahead of its work.
- **Re-test when:** the `cmd` layer's allowed imports change; the BOM row format
  changes; the `build-arm64` target changes.

### 2. Required inputs and access

| Input | Source of truth | Freshness | If missing |
| --- | --- | --- | --- |
| What `cmd` may import | `architecture-boundaries.json` → `layers.cmd` | Repository | — |
| The exception's scope | `docs/gates/G0.md` `Scope:` line | Live | — |
| BOM row naming the deployable | `ta-bom-allocation` (Technology) | Must exist in the same PR | **Inadmissible without it.** `tracecheck` rule `deployable-bom` fails |
| Requirement IDs and execution-role name | Business / Technology | Same PR | Named as a gap |
| Reference implementation | The harness being lifted | Repository | — |
| House style | `cmd/content-editorial-api/main.go` | Repository | — |
| Every symbol the root calls | Its declaration, read | Repository | Do not call a signature you have not read |

**Access.** Read; write in a `claude/` branch; open a draft PR.

### 3. Sequence of work

**Prepare**

1. Read the layer table, the exception scope, the reference implementation and
   the house style.
2. Ask Technology for the BOM row, with the full identifier search
   (constitution §4.3). Do not proceed on "the next number after the highest".
3. Read the declaration of every function, type and constructor you intend to
   call. Record file and line.

**Draft**

4. `main.go` reads configuration, composes stores, use cases and handlers once,
   and holds no business rule.
5. Orchestration types live next to `cmd`, never in the process manager's
   context.
6. If `cmd` needs names a domain owns, re-export them in that context's
   `application` layer as constant expressions — a rename then fails the
   build. Never import the domain from `cmd`.
7. A port with no outbound adapter may be implemented minimally in `cmd`; flag
   it as a P-13 smell and name the adapter it belongs in.
8. If the authority the root needs does not exist yet (for example an admitted
   principal before ADR-0006's authorizer), compose and then **refuse to start**
   with a named error. Never start open.
9. Guard every development stand-in behind an explicit setting and refuse it
   where a deployed-runtime marker is present.

**Approval gate** — before executing: deleting, moving or renaming the harness
being lifted; adding a file in a second context's package; the BOM number.

**Execute**

10. Branch from a fresh `main`, push, open a **draft** PR with the seven
    CONTRIBUTING sections.
11. Moved tests keep their names. A `TestTenantIsolation…` test moves; it is
    never duplicated (that pads the gate) or dropped (that lowers it).

### 4. How to validate the result

- `go build ./...`, `go vet ./...`, `make archcheck`, `make repocheck`, the
  lifted tests against the production wiring, `make tracecheck-registers`.
- **Break it:** a probe file in the new `cmd` importing a domain must fire
  `[layer]` and `[boundary]`; delete it after.
- The isolation count is unchanged, or the change is explained in the PR.
- If code was checked only against stubs, the PR says **not compiled** until a
  real build runs. It was true of NEWS-014 and it was said.

### 5. What to return

The file list; the `cmd` import list with a line confirming no domain import;
the symbols called with the file each signature was read from; what moved and
what stayed; unresolved rulings; the hand-back block.

### 6. What requires approval

| Action | Approver |
| --- | --- |
| Deleting or moving the lifted harness | Owner |
| A file in a second context's package in the same PR | That context's reviewer |
| The BOM number | Technology seat |
| Un-drafting or merging | CODEOWNER |

---

## aa-port-and-adapter — Ports in application, adapters that only translate

### 1. When to use it

- A new port, repository, gateway or provider adapter.
- **Re-test when:** `ev-hexagonal-boundaries`' checklist or the archcheck rule
  set changes.

### 2. Required inputs and access

| Input | Source of truth | Freshness | If missing |
| --- | --- | --- | --- |
| Ten-item checklist | `ev-hexagonal-boundaries` | Repository | — |
| Layer and import table | `architecture-boundaries.json` | Repository | — |
| Scope conventions | `ev-scope-first-go`; `internal/sharedkernel/scope.go` | Repository | — |
| Fixture API | `internal/sharedkernel/tenanttest/paired.go` | Repository | — |

**Access.** Read; write in a branch.

### 3. Sequence of work

**Prepare**

1. Name the context and the layer. Check the import table for every import
   you plan.

**Draft**

2. The port lives in `application` and never names its implementation.
3. Its methods take `ctx` and an explicit `scope sk.DataScope`. The only
   exemption is a function that *returns* an `AdmissionDecision` or
   `TenantContext`. No `ctx.Value`.
4. `Save` takes the events and an expected version and returns
   `ErrVersionConflict`. `Load` of another tenant's data returns not-found.
5. The adapter translates. Record and DTO types are separate from domain types,
   with explicit mappers and a golden test; domain types carry no `json`,
   `dynamodbav`, `xml`, `bson` or `yaml` tags.
6. Provide a fake so every error path through the port is reachable in a test.
7. Add Tenant A / Tenant B / Platform fixtures, ranging over
   `Pair.Negatives()` wherever a context is derived.

### 4. How to validate the result

- The ten checklist items, each with an outcome by ID.
- `make archcheck`; `make verify-fast`.
- **Break it:** remove the scope from the adapter's key; an isolation test must
  fail.

### 5. What to return

The diff, the checklist outcomes, and the hand-back block.

### 6. What requires approval

| Action | Approver |
| --- | --- |
| A new third-party module | `ta-dependency-admission` |
| Any edit to `architecture-boundaries.json` | An ADR in the same PR |

---

## aa-cross-context-seam — Contract first, then both sides in parallel

### 1. When to use it

- A fact flows from one context to another; a new event or command between two
  contexts; a consumer wants another context's data.
- **Re-test when:** ADR-0026 changes; the envelope rules change.

### 2. Required inputs and access

| Input | Source of truth | Freshness | If missing |
| --- | --- | --- | --- |
| Who owns the fact | `ba-fact-ownership-ruling` | This task | Run it first |
| Seam rules | ADR-0026 | Repository | — |
| Contract and goldens | `contracts/events/` | Repository | — |
| Contract change procedure | `da-contract-evolution` | Repository | — |

**Access.** Read; write in a branch.

### 3. Sequence of work

**Prepare**

1. Confirm the owner and name supplier and consumer.

**Draft** — the contract first

2. Write the schema and a golden fixture before either side is implemented.

**Draft** — ADR-0026's seven moves

3. Set provenance at creation.
4. Derive idempotence from identity.
5. Re-hash bytes against the receipt.
6. Take scope from the admitted context; refuse an envelope mismatch.
7. The consumer keeps its own projection.
8. A port both sibling adapters need goes in `application`.
9. An outbox row must be able to rebuild the message.

**Execute**

10. Brief each side separately. They build in parallel against the fixture.
    One PR per authority.

### 4. How to validate the result

- The supplier's golden and the consumer's fixture are byte-identical.
- A scope-mismatched envelope is refused by a test.
- Duplicate delivery produces one effect (P-15).
- The consumer imports none of the supplier's internals.

### 5. What to return

The contract, the fixture, a brief per side, and the hand-back block.

### 6. What requires approval

| Action | Approver |
| --- | --- |
| A new contract | Supplier and consumer owners |
| A PR spanning both contexts | Not allowed — split it |

---

## aa-archcheck-remediation — Fix the structure, not the finding

### 1. When to use it

- `make archcheck` reports a finding.
- **Re-test when:** a rule is added, renamed or removed. Break what it guards
  and watch it fire before trusting it.

### 2. Required inputs and access

| Input | Source of truth | Freshness | If missing |
| --- | --- | --- | --- |
| The finding, verbatim | `go run ./tools/archcheck .` | Live | Re-run; never work from a paraphrase |
| The rule's reason | `architecture-boundaries.json` | Repository | — |

**Access.** Read; write in a branch.

### 3. Sequence of work

**Prepare**

1. Run archcheck; copy the exact output; read the rule's `reason`.

**Draft** — the structural fix for each rule

| Rule | Fix |
| --- | --- |
| `layer-position` | Move the file to the layer its job belongs to — not to the one that lets its imports through |
| `layer` | Invert the dependency through a port in `application` |
| `boundary` | `cmd`→domain: re-export in `application`. Inbound→outbound: go through the use case |
| `cross-context` | Replace the import with a contract or a port |
| `third-party-in-core` | Move the SDK use into an adapter |
| `domain-tags` | A separate record type, a mapper and a golden test |
| `tenant-sentinel` | "The design is wrong, not the analyzer." Remove the literal; carry the scope |
| `scope-parameter` | Add an explicit `DataScope` parameter |
| `context-value` | Replace `ctx.Value` with an explicit parameter |
| `dependency-usage` | `ta-dependency-admission` |

**Execute** — in a branch.

### 4. How to validate the result

- archcheck is clean.
- A reviewer can see the fix is structural: no allowlist entry, no cycle
  exemption, no file moved to a more permissive layer.

### 5. What to return

The finding, the rule, the fix, and the hand-back block.

### 6. What requires approval

| Action | Approver |
| --- | --- |
| Any change to `architecture-boundaries.json` | An ADR in the same PR |
| An exemption | Never |

---

## aa-pr-boundary-review — An adversarial second opinion on someone else's PR

### 1. When to use it

- Another agent's or person's PR changes package structure, ports or
  composition. A reviewer that did not write the code checks the claim, not
  just the diff (`ev-multi-agent-ownership`).
- **Re-test when:** the connector's PR diff fields change.

### 2. Required inputs and access

| Input | Source of truth | Freshness | If missing |
| --- | --- | --- | --- |
| Files and diff at the head SHA | Connector (`get_files`, `get_diff`) | Live | — |
| Base SHA versus current `main` | Connector | Live | A moved base is a finding in itself |
| Checklist | `ev-hexagonal-boundaries` | Repository | — |

**Access.** Read. Posting a review on someone else's PR is a *Send*.

### 3. Sequence of work

**Prepare**

1. Fetch files and diff at the head SHA; compare the base with `main`.

**Draft** — for each changed package

2. Layer, imports against the table, scope threading, new ports.
3. How many contexts' authority the PR changes. More than one is a finding.
4. A new `cmd` has its BOM row in the same PR, and that ID survives the
   constitution §4.3 search.
5. Isolation tests keep their names and are neither duplicated nor dropped.
6. Generated files changed with their source; the manifest was regenerated
   last.

### 4. How to validate the result

- Every finding cites a file and line, a checklist item and a principle ID.
- What was not reviewed is listed.

### 5. What to return

The findings, a drafted review comment, and the hand-back block.

### 6. What requires approval

| Action | Approver |
| --- | --- |
| Posting the review on someone else's PR | Owner (*Send*) |
| Approving or requesting changes | CODEOWNER |
