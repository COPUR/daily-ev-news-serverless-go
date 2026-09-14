# ADR-0009: Network, VPC, egress and external-source compliance

Status: Proposed

Date: 2026-09-11

## Context

Decision register row 9 in `docs/aws-serverless/IMPLEMENTATION_ROADMAP.md` section 6
makes this record the prerequisite for WP-3.1, the EPDK anti-corruption adapter, and
names the S3-compatible endpoint policy and the Conditional connector VPC as what it must
settle. Most of the rules already exist, spread over four documents:
`docs/aws-serverless/SOLUTION_ARCHITECTURE.md` section 8 (no-VPC default, Conditional
connector VPC, the NET-13 sandbox exception),
`docs/aws-serverless/SECURITY_RELIABILITY_OPERATIONS.md` section 7 (source, EPDK,
publication-provider and untrusted-object controls),
`docs/aws-serverless/BILL_OF_MATERIALS.md` rows NET-01..NET-14, and
`docs/aws-serverless/MEDIA_AND_DOCUMENT_STORAGE_ARCHITECTURE.md` section 5.3, the
S3-compatible SSRF policy catalogued as NET-15. P-22, P-31 and P-26 carry them.

Four things are settled nowhere. No document names an owner of the egress path, so each
adapter could build its own client and re-derive the checks. NFR-AVL-008 already requires
`202` for provider work, but nothing extends that to every non-AWS outbound call from a
synchronous handler: a fire-and-forget notification, a reachability probe or a metadata
fetch is still permitted today, which is how SSRF and timeout amplification usually
arrive. The connector-VPC trigger is described but nobody is named to decide it, and
RAID R-03 and R-07 both sit on that decision. NET-15 is allocated in roadmap REC-18 and
used by the Media document but is not yet a bill-of-materials row, for the reason
`docs/aws-serverless/PACKAGE_REVIEW_LOG.md` finding N-1 records. This record consolidates
what is settled, closes those four gaps, and leaves the numeric values and the production
allowlists explicitly open. G0 is not held; the Node.js/MongoDB platform remains the sole
authority for every binding.

## Decision

1. **Lambda runs outside a VPC by default.** Every deployable is created with no VPC
   configuration (NET-01). A static `bootstrap` on `provided.al2023` for `linux/arm64`
   reaching AWS APIs and allowlisted HTTPS hosts needs no ENI, and attaching one adds
   ENI, NAT, DNS, availability-zone and cost failure modes for nothing (P-24, P-26).
   Exactly two profiles may attach a function to a VPC: the Conditional connector VPC of
   clause 2, and the mandatory hostile-object scan sandbox NET-13 with its NET-14
   Resolver DNS Firewall walled garden, which is not a connector profile and has no route
   to the internet. A third profile requires a superseding ADR.
2. **The connector VPC is Conditional on a written upstream requirement, decided before
   it is built.** NET-02, NET-03 and NET-04 are provisioned only when a named upstream
   states a source-IP allowlist, or requires a private endpoint, as a condition of
   authorized access, in writing (NET-02), and the NET-05, NET-06 and NET-07 controls that
   accompany that profile follow it. The NET-05 S3 gateway endpoint, NET-06 route and
   security-group policy and NET-07 DNS controls belonging to the NET-13 sandbox profile
   are provisioned under NET-13 and NET-14 and need no upstream trigger (Solution
   section 8). The security owner and the platform owner record the upstream, the
   environments, the connector functions entering the subnets and the approved monthly
   ceiling in the WP-0.4 cost worksheet before any template exists (P-04, NFR-CST-002).
   NET-12 stays at zero instances: per-tenant dedicated egress remains a Conditional silo
   or cell profile and is not offered in the first release. A fixed egress IP is a
   routing fact, never a permission: no adapter check is relaxed because traffic leaves a
   NAT Gateway, and the same fixtures assert host, path, method, TLS, redirect,
   private-address, size, timeout and rate control in both shapes.
3. **One governed egress client owns every outbound call.** All non-AWS outbound traffic
   goes through a single application port with one adapter. That adapter alone enforces
   HTTPS only; TLS 1.2 floor with 1.3 preferred (`Proposed`; NFR-SEC-005 states HTTPS
   and chain validation, not the version floor), full chain validation, no custom
   certificate authority without a superseding ADR, no insecure fallback (NFR-SEC-005);
   DNS resolution that rejects loopback, link-local, metadata, private, multicast and
   other disallowed ranges and pins the resolved address for the request against
   rebinding; redirects disabled, so a `3xx` is a classification and never a follow;
   bounded connect, header, body and total timeouts and bounded compressed and
   decompressed response sizes; an
   honest identifiable `User-Agent`; per-host concurrency and rate ceilings
   (NFR-SEC-008). Constructing a bare HTTP client, using the standard library default
   client, or handing a non-AWS endpoint to a provider SDK's default transport is a
   boundary violation, not a style preference (P-12).
4. **Destinations are an owned allowlist, per environment, exact.** Each destination is
   an exact scheme, host, port, path prefix and method set in configuration with a named
   owner, in three platform-owned families: EPDK (NET-08), publication providers
   (NET-09), source connectors (NET-10). No wildcard host. A host reachable in
   development or staging is not reachable in production without a production row.
   S3-compatible storage endpoints (NET-15) are tenant-registered per connection, not
   platform destination rows: their admission, their host-pattern form and the
   development and staging exemption are decided by ADR-0018 and ADR-0016, and this
   record only applies the clause 3 transport controls to them. A URL taken from a
   request body, path, query, stored document, object key or model output is never a
   destination (P-07, P-17, P-23); adapters accept typed domain query objects only.
5. **No egress in a request path.** A synchronous API handler makes no outbound call to
   a non-AWS host. Work that needs a provider returns `202` with a status resource after
   its atomic pending-plus-intent commit, and the call is made by a worker or scheduled
   job with its own timeout, fairness lane and idempotent effect; delivery is at least
   once with idempotent effects (P-21, NFR-AVL-008). An outbound probe written to prove
   an upstream is reachable becomes a scheduled synthetic check on OBS-07 plus the
   connector's own alarms, never a call inside a handler; `/health` and `/ready` stay
   public, status-only and expose no dependency detail, and probe traffic stays excluded
   from the availability and latency indicators (NFR-OBS-009).
6. **Acquisition is compliance-first and compliance lives on the source record.**
   `SourcePolicy` (`TenantScope`) and `PlatformSourceDefinition` (`PlatformScope`, a
   distinct type, never a sentinel tenant) carry the method, rate and access attributes;
   the egress client enforces them. `robots.txt` is fetched, cached under a bounded time
   to live and honoured including crawl-delay; the `User-Agent` names the platform and a
   contact and never imitates another client; paywalls and authentication are never
   bypassed; rate and concurrency ceilings stay below published upstream policy. `401`,
   `403`, `429`, a robots disallow, TLS, DNS, timeout, schema and size failures are
   distinct terminal classifications on the acquisition run; a blocked response is never
   a signal to retry with a different identity, and an unavailable provider API is an
   unconfigured connector (P-31, NFR-CMP-007). A source belonging to a CPO execution
   shard follows the same rules; the legacy CPO `tenantId` and `/pipeline/tenants/run`
   describe an execution shard and are never mapped to a `TenantId`.
7. **EPDK is authorized read-only integration with no credential.** GET-only against the
   exact allowlisted host and path prefix behind an anti-corruption adapter. No APK
   identity material, no copied or dummy certificate, no WAF challenge solving, no
   cookie, authorization header or certificate retention, no redirect following. A `403`
   is a valid recorded outcome classified as blocked, not a defect to engineer around
   (SEC-EPDK-001). Live EPDK connectivity is never a verification prerequisite and is
   exercised only from an approved environment (P-32).
8. **The S3-compatible endpoint policy is not a second policy.** Every model C call is
   made through the clause 3 governed egress client; the storage adapter may not
   construct its own transport, and the NET-15 controls in
   `docs/aws-serverless/MEDIA_AND_DOCUMENT_STORAGE_ARCHITECTURE.md` section 5.3 — public
   unicast resolution at registration and at every probe, address pinned per request, no
   redirect, explicit region string and path-style flag, bounded listing and metadata
   sizes — are configuration of that one client, never a parallel implementation.
   Registration, probe minimums and the production allowlist stay with ADR-0018; this
   record adds no row to that allowlist and grants no exemption from clause 3. Model C
   functions stay outside a VPC; a connector VPC for a storage provider follows clause 2
   like any other upstream.
9. **Upstream fairness sits above tenant entitlement.** Per-host and per-provider global
   ceilings (NET-11) bound the sum of all tenant traffic; an entitlement raises a
   tenant's share of a ceiling and never the ceiling itself (P-09). One tenant cannot
   spend another tenant's upstream budget or provoke an upstream block that lands on the
   pool.
10. **What is left open, and who closes it.** Every numeric value in clauses 3 and 6 —
    connect, header, body and total timeouts, maximum response bytes, per-host request
    and concurrency rates, robots cache time to live, and the NFR-SEC-005 TLS version
    floor — is Proposed and is recorded in the WP-0.4 threshold register before the G3
    hostile-endpoint measurement that uses it; a number chosen after results are visible
    voids the evidence (P-04). The NET-15 bill-of-materials row is allocated by REC-18
    but does not yet exist; WP-0.0 adds it.
    The per-source `User-Agent` contact string and the source enablement defaults are
    WP-0.3 and WP-4.1 work. The production destination allowlist rows for all three
    platform-owned families are owned by the security owner and the platform owner and
    stay empty until they add one.

## Consequences

### Positive

- The default costs nothing: no NAT Gateway, no Elastic IP, no ENI cold-start penalty
  and no availability-zone failure mode until an upstream demands one (R-07).
- Every SSRF, rebinding, redirect, TLS and size control exists once, so a new connector
  inherits the whole policy instead of re-deriving part of it.
- Clause 5 removes the largest class of SSRF reachable from an authenticated caller and
  keeps upstream latency out of the API error budget.
- Blocked and denied upstream results become recorded classifications, which is what makes
  a compliance claim auditable rather than asserted.

### Negative and accepted risks

- One governed client is a single point of change; a defect in it reaches every
  connector. Accepted because the alternative is the same defect once per adapter. It
  carries its own hostile-endpoint fixture family.
- A connector VPC, when a trigger arrives, adds NAT and availability-zone cost and a new
  failure mode mid-programme rather than up front (R-03 for EPDK specifically).
- Forbidding request-path egress makes some upstream failures visible only at the next
  synthetic check; detection latency is bounded by NFR-OBS-006 and the alarm.
- Honouring robots and rate ceilings reduces achievable coverage for some sources. That
  is the intended trade; continuity uses governed channels, never circumvention.

### Alternatives considered

| Alternative | Why rejected or deferred |
| --- | --- |
| All functions in a VPC with NAT for a uniform egress posture | Fixed cost and ENI, NAT and AZ failure modes with no measured trigger; contradicts P-26 and NFR-CST-002 |
| Each adapter owns its own HTTP client and checks | Checks drift silently per adapter; one missed private-address check is a full SSRF |
| Allow request-path egress when the call is "fast" | No bound survives a slow or hostile upstream; NFR-AVL-008 already requires `202` for provider work |
| Egress firewall or proxy appliance as the primary control | Needs the VPC this record avoids by default, and a network allowlist cannot see the typed request the adapter checks |
| Per-tenant dedicated egress IPs (NET-12) in the first release | A contractual profile with no requesting tenant; stays Conditional at zero instances |
| Fetch through a third-party scraping service to sidestep rate limits | Imitates another client and evades upstream policy; rejected by P-31 and P-22 |

### Affected requirement, NFR and principle IDs

SEC-EPDK-001, SEC-OBJ-001, DATA-003, MEDIA-005 (after WP-0.0), QUOTA-003, COST-003;
NFR-SEC-003, NFR-SEC-005, NFR-SEC-008, NFR-AVL-008, NFR-AVL-012, NFR-OBS-006,
NFR-OBS-009, NFR-CMP-005, NFR-CMP-007, NFR-CST-002, NFR-MNT-004, NFR-DEP-005; P-04,
P-05, P-07, P-09, P-12, P-17, P-21, P-22, P-23, P-24, P-25, P-26, P-31, P-32. Bill of
materials: NET-01..NET-14, the allocated NET-15, OBS-07, FN-WRK-21.

### Enforcement

- **Exists today.** `tools/archcheck` fails a build when a domain or application package
  imports `net/http` (its `transport-in-core` rule) and when a domain, application,
  `sharedkernel` or contracts package imports any third-party module at all (its
  `third-party-in-core` rule), with a repository self-test in
  `tools/archcheck/check_test.go` covering both near-misses.
- **To be added by the package that introduces the pattern.** The narrower rule this
  record needs — the standard-library HTTP client, its default client and any third-party
  HTTP transport may be imported only by the egress adapter package, so an outbound
  adapter, a platform package or a composition root that constructs its own client fails
  — is not in `tools/archcheck` yet; outside domain and application those layers may
  import `net/http` freely today. The companion route-catalogue rule that fails any
  synchronous API operation reaching the egress port does not exist either, and has no
  catalogue to read: there is no operation inventory for the target API on `main` —
  `docs/current-platform/API_CATALOGUE.md` is the Node runtime's route-level inventory and
  does not name target operations — and no such rule in `tools/archcheck` or
  `tools/repocheck`. WP-1.3 builds the contract toolchain that produces the catalogue
  and WP-3.1 introduces the egress adapter both rules police; G3 is the gate at which
  they become evidence.
- **Exists today.** Any new module behind the egress client needs a
  `tools/config/dependency-inventory.json` entry: `tools/repocheck`'s `CheckDependencies`
  and `tools/archcheck`'s `dependency-admission` and `dependency-usage` rules already
  fail an unadmitted module or one used outside its declared prefixes (NFR-MNT-004).
- **No such check exists yet.** The destination-allowlist rule — an allowlist present per
  environment with every entry exact, a wildcard host or a scheme-plus-host entry with no
  path prefix failing — is not in `tools/repocheck`, whose only checks today are
  `CheckBranchName`, `CheckHygiene` and `CheckDependencies`, and there is no allowlist
  file for it to read. WP-3.1 lands the egress client and its per-environment destination
  configuration; G3 is the gate at which this becomes evidence, extended at G7A for the
  storage-provider family.
- **No such fixtures exist yet**; `test/` holds only `test/tenantisolation`. The
  hostile-endpoint fixture family is a WP-3.1 deliverable, verified at G3 and reused at
  G7A for storage providers: redirect to a private address, rebinding on the second
  resolution, invalid and expired chains, loopback, link-local, metadata and unique-local
  destinations, oversized and decompression-bomb bodies, stalled headers, and a `403`
  that must classify as blocked rather than retry.
- **No such fixtures exist yet.** The acquisition compliance fixtures are a WP-4.3
  deliverable verified at G4: robots disallow, crawl-delay, missing and malformed robots,
  `429` with a retry hint, paywall `403`, and a disabled `SourcePolicy` that receives no
  fan-out. The contract test that `/health` and `/ready` return status only has no
  toolchain to run in: there is no `contracts/` tree, no `test-contract` target in the
  `Makefile` and no contract job in `.github/workflows/pr-verify.yml`, whose single
  `go-quality` job runs `make verify`. WP-1.3 builds the contract toolchain and G1 is the
  gate at which that test becomes evidence.
- Infrastructure policy check, once templates are authorized after G0: a VPC configuration
  or NAT Gateway may appear only in the clause 2 connector profile or the NET-13 sandbox
  profile, and the sandbox profile must carry its NET-14 association. **No such check
  exists yet:** this repository holds no IaC template, stack or deployment workflow and
  `make build-arm64` reports no deployables. WP-1.5 lands the SAM baseline that gives the
  check something to read.
- **Exists today.** `make verify` runs on a clean clone with no cloud credential (P-32):
  `fmt-check`, `vet`, `test-unit`, `archcheck`, `repocheck`, `tidy-check`, `coverage`,
  `test-fuzz`, `test-tenant-isolation`, `build-arm64` and `docs-verify`. The fixtures
  above join it when they are written, and run against local hostile endpoints, never a
  live upstream (NFR-DEP-005).

### Ratified at

Ratified at G0 as decision register row 9 and part of G0 evidence row 6. Reviewers per
`docs/aws-serverless/DEVELOPMENT_PLAN.md` section 3.3: the security owner and the platform
owner for the network egress and WAF row, with the architecture owner for the record
itself. Verified at G3 (hostile-endpoint fixtures, WP-3.1), G4 (acquisition compliance,
WP-4.3) and G7A (S3-compatible profile). A connector VPC decision under clause 2 is a
separate signed record by the same two owners before the profile is built.

## Related backlog items

WP-3.1 (needed by), WP-0.4 threshold register and cost worksheet, WP-0.0 (NET-15 bill-of-
materials row, REC-18), WP-0.3, WP-4.1, WP-4.2, WP-4.3, WP-7A.1; G0 evidence row 6; RAID
R-03, R-07, R-13, R-19; roadmap risk R-22; ADR-0018 provider allowlist, ADR-0016 and
ADR-0017 for the storage connections that use this policy, ADR-0006 for the edge this
record does not touch.
