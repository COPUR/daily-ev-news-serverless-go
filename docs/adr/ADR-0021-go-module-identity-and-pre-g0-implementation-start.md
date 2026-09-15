# ADR-0021: Go module identity and pre-G0 implementation start

Status: Proposed

Date: 2026-09-07

## Context

`AGENTS.md`, the development plan (section 11) and the naming guardrails
reserve application code, the Go module identity, infrastructure and AWS
resources for after Gate G0. On 2026-09-07 the repository owner directed
implementation to start before G0. Two readings were possible: refuse until
G0, or begin under a recorded, bounded exception. The owner reaffirmed the
instruction, so this record captures the exception as a decision with a
closed scope and a machine-enforced boundary rather than as an unrecorded
waiver (P-05). It also fixes the module identity that WP-1.1 was to record
in the scaffold ADR.

## Decision

1. **Owner exception.** `docs/gates/G0.md` carries an `Implementation
   exception: Granted` section naming the grantor, date, scope and
   exclusions. `scripts/verify_artifacts.py` reads it: the *code* boundary
   (Go sources, `go.mod`, Makefile, `internal/`, `tools/`, `test/`, later
   `cmd/`) is lifted while the exception stands; the *cloud* boundary (AWS
   accounts, credentials, OIDC, IaC templates, deployment workflows,
   credential and APK file types) stays locked until the gate record reads
   `Status: Approved`. CODEOWNER approval of the pull request that introduces
   the section is the confirmation of the exception.
2. **Module identity.** The Go module path is
   `github.com/COPUR/daily-ev-news-serverless-go`, the canonical repository
   path. The repository is private and the module is not published to a
   proxy or index. The toolchain is pinned by the `go` and `toolchain`
   directives in `go.mod` and by `.tool-versions`.
3. **Scope of the implementation slices.** The first slice (M1 foundation) is
   `internal/sharedkernel` (`TenantId`, `DataScope`, principal and tenant
   contexts, clock), the paired Tenant A / Tenant B / Platform fixtures, the
   tenant-isolation suite, `tools/archcheck`, `tools/repocheck`,
   `tools/covercheck`, the Makefile and the `pr-verify` workflow.
   **Amended 2026-09-13** to add `contracts/` (versioned transport contracts,
   which the machine check already admitted but this list did not name) and
   the Content and Editorial slice of ADR-0022, including its one deployable
   `cmd/content-editorial-api`. A deployable still arrives with its BOM ID,
   IaC function, execution role and requirement IDs (P-13); FN-API-16 records
   this one. No further deployable is created until its owning work package
   creates it the same way.
   **Amended 2026-09-14** to add `tools/tracecheck`, which resolves every cited
   BOM, NFR and requirement identifier against its register, and the Tenant
   Management context — the aggregates and admission use case that implement
   ADR-0012 and ADR-0013. Tenant Management has no deployable: admission is
   consumed in-process by the contexts that need a scope, so nothing here
   creates one. The same amendment adds the cloud-free part of the CPO
   intelligence read pilot — `internal/cpointelligence` and the governed
   egress client at `internal/platform/httpclient` that it reads through.
   That client makes no outbound call without an explicit policy naming the
   exact host, path prefix and media types; it permits GET and HEAD only, and
   its loopback relaxation is refused outside `go test`. It holds no
   credential, which is what keeps it inside the exception (P-32). The same
   amendment adds the Product catalog context of ADR-0028, which has no
   deployable and reaches no network: an import holds a caller-declared
   source digest and the chunks a reader hands it, and the flow that reads the
   vendor file and computes that digest is not part of this slice.
4. **Status of the code.** Everything built under the exception is Proposed
   code with no authority. It is candidate G1 evidence and is not evidence
   that G0 or G1 passed. The Node.js/MongoDB platform remains the sole
   authority.
5. **Identifier spelling.** Shared-kernel identifiers use the package
   vocabulary (`TenantId`, `CellId`, `DecisionId`) rather than Go's
   `ID` convention, so that documents, analyzers and code share one spelling.
   This is a recorded, bounded exception to the "Go conventions" rule in the
   naming guardrails and applies only to identifiers the architecture
   documents name.
6. **Dependencies.** The dependency inventory
   (`tools/config/dependency-inventory.json`) starts with no admitted module;
   the shared kernel and tools use the standard library only. Every later
   module needs an entry with owner, admitting ADR or review, usage prefixes
   and rationale (NFR-MNT-004); `repocheck` and `archcheck` enforce it.

## Consequences

### Positive

- The boundary is enforced by the same verifier CI already runs, so the
  exception cannot widen silently.
- The shared kernel and the fitness tools exist before any business context,
  which is the order the development plan requires (fitness rules in the
  definition of done of the work package that introduces the pattern).

### Negative and accepted risks

- M0 evidence (workload fixtures, thresholds, ADR-0001..0015, named owners)
  is still missing; code written now may need rework when those decisions
  land. The kernel types are deliberately small to bound that rework.
- The roadmap's "nothing beyond WP-0.0 is authorized before G0" statement is
  overridden for the named scope; the roadmap is rebaselined in the same
  pull request series.

### Alternatives considered

| Alternative | Why rejected or deferred |
| --- | --- |
| Refuse to write code until G0 | The owner reaffirmed the instruction; a refusal would leave the boundary as prose only |
| Record G0 as approved | No G0 evidence exists; a fabricated approval would void every later gate (P-03) |
| Start in a separate throwaway repository | Loses the verifier, CODEOWNER review and the traceability the package requires |

### Affected requirement, NFR and principle IDs

USR-PACK-001, USR-DDD-001, TEN-001..004, NFR-MNT-001, NFR-MNT-002,
NFR-MNT-004, NFR-TEN-001, NFR-TEN-003, P-03, P-05, P-06, P-07, P-08, P-12,
P-13, P-32.

### Enforcement

- `scripts/verify_artifacts.py` two-tier pre-G0 boundary.
- `tools/archcheck` import, layer, dumping-ground, cross-context,
  one-context-per-deployable and sentinel-literal rules with a repository
  self-test.
- `tools/repocheck` branch naming, hygiene, hard-coded tenant id and
  dependency allowlist with a repository self-test.
- `make verify` in `pr-verify.yml` without cloud credentials (P-32).

### Ratified at

Confirmed by CODEOWNER approval of the introducing pull request; reviewed
again at G0, where the gate either ratifies the module identity and the
kernel as G1 input or records the rework required.

## Related backlog items

WP-1.1, WP-1.2, WP-1.3 (partial), G0 evidence row 6, roadmap section 9 step
10, development plan sections 2.1–2.3 and 5.1, naming guardrails "Go module"
row.
