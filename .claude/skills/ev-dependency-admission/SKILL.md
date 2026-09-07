---
name: ev-dependency-admission
description: How a Go module dependency is admitted, recorded and policed in this repository - the dependency inventory (owner, admittedBy, usage prefixes, rationale), the forbidden-module list, and the repocheck/archcheck rules that enforce them. Use this whenever you are about to add, upgrade, remove or import a third-party Go module, run go get, edit go.mod, see a "has no entry in dependency-inventory" or "dependency-usage" finding, or the user asks whether a library is allowed. Trigger even for AWS SDK service modules and test-only modules.
---

# Dependency admission

Authoritative sources: `docs/aws-serverless/DEVELOPMENT_PLAN.md` section 2.2
(dependency admission, NFR-MNT-004) and section 6.2 (toolchain pinning);
`tools/config/dependency-inventory.json` (the inventory and forbidden list);
`tools/repocheck/checks.go` and `tools/archcheck/config.go` (the enforcement).
This is the Go port of the current platform's `dependency-guardrails.json` and
`dependency-inventory.json` practice, which records every runtime and dev
dependency with an owner, its usage sites and a written rationale.

## Why the inventory exists

Every module is binary size and cold-start time on `provided.al2023`, a
vulnerability surface that `govulncheck` and release admission block on, a
licence obligation, and an update cadence someone must own. The inventory
turns "we use X" into a decision with an owner, so a reviewer can ask why the
standard library or a small local package was not enough (P-24, P-26,
NFR-MNT-004). An absent entry admits nothing; the list started empty because
the shared kernel and the repository tools use only the standard library.

## Admitting a module

1. Check the forbidden list first. AWS SDK v1, the X-Ray SDK, MongoDB
   drivers and relational ORMs are refused with reasons in the inventory; do
   not argue them in a pull request, supersede the reason with an ADR.
2. Write the entry before `go get`:

```json
{
  "module": "github.com/aws/aws-sdk-go-v2/service/dynamodb",
  "owner": "platform-substrate",
  "admittedBy": "ADR-0003",
  "usage": ["internal/platform/awsclient/", "internal/*/adapters/outbound/"],
  "rationale": "DynamoDB transactions and streams; licence Apache-2.0; no open HIGH/CRITICAL advisories on <date>; adds ~1.8 MB to the binary; monthly upstream releases tracked by Dependabot."
}
```

   `usage` is a list of importer path prefixes; `*` matches one directory
   name. Keep it as narrow as the layer table allows: an AWS service module
   belongs in outbound adapters and `internal/platform`, never in domain,
   application, inbound adapters or `cmd`. `admittedBy` names the ADR or the
   review that accepted it; "convenience" is not an admission.
3. Prefer the minimal service module of AWS SDK v2 over umbrella modules;
   each service module is its own entry with its own usage prefixes.
4. Run `go mod tidy -diff` (must be empty), then `make verify-fast`.
   `repocheck` fails on a required module without an entry, an entry missing
   a field, or a stale entry whose module `go.mod` no longer requires.
   `archcheck` fails on an import from outside the entry's usage prefixes and
   on a third-party import with no entry at all.
5. Record binary-size and cold-start impact in the pull request when the
   module lands in a deployable; Power Tuning evidence replaces the estimate
   later (P-24).

## Removing or upgrading

- Removing the last import of a module also removes its inventory entry in
  the same pull request; `repocheck` reports stale entries.
- Upgrades keep the entry; a change of owner or usage prefixes is a reviewed
  edit. Dependabot or Renovate groups are configured per the development plan
  and never bypass the inventory.
- A HIGH or CRITICAL advisory blocks release admission unless a reviewed
  exception with an expiry exists (NFR-SEC-010); the exception is recorded
  next to the entry's rationale.

## Test-only modules

Test code may import an admitted module from `_test.go` files and the `test/`
tree without a usage-prefix match, but the module still needs an inventory
entry with `owner` and `rationale`; "tests" is an acceptable usage prefix
value only for modules that never reach a deployable.
