# Go Serverless CI/CD Architecture

Status: Proposed delivery design for the new repository

Last reviewed: 2026-09-01

This design is separate from the current Node image-packaging workflows. It
defines continuous verification, immutable release packaging, protected
environment promotion, and rollback for Go Lambda/SAM artifacts. A workflow is
not called deployment or production-ready until it exercises the environment
path and produces the evidence below.

![Serverless CI/CD promotion and rollback](diagrams/rendered/AwsServerlessCicd.svg)

## 1. Delivery invariants

1. Build every handler once from one protected commit and pinned toolchain.
2. Promote the exact ZIP, SBOM, provenance, contract, and IaC hashes through all
   environments; never rebuild for staging or production.
3. GitHub Actions authenticates to AWS through OIDC and short-lived roles. No AWS
   access key is stored in GitHub.
4. Pull-request jobs have no production trust and cannot publish a release.
5. Production uses immutable Lambda versions and a `live` alias. `$LATEST` and a
   mutable tag are never traffic or rollback identities.
6. AWS Signer/code-signing enforcement is mandatory for production ZIPs unless a
   signed ADR replaces it with an equivalent control.
7. Infrastructure uses reviewed CloudFormation change sets and protected
   environment approval.
8. Code rollback and data/event compatibility are designed together. Destructive
   schema changes cannot make the previous version unreadable during rollback.
9. Every gate emits machine-readable evidence tied to requirement IDs, commit,
   artifact hashes, environment, and approver.
10. Deployment failure rolls traffic back automatically when alarms or hooks
    fail; data restoration remains an explicit runbook, never an automatic blind
    overwrite.

## 2. Repository workflow catalogue

| Workflow | Trigger | AWS authority | Outcome |
| --- | --- | --- | --- |
| `.github/workflows/pr-verify.yml` | pull request | None by default | Deterministic code/contract/security/IaC verification and Arm artifacts for inspection |
| `.github/workflows/preview.yml` | label/manual on trusted branch | Development preview role | Ephemeral stack, cloud integration tests, automatic TTL teardown |
| `.github/workflows/release.yml` | protected `main` merge or approved dispatch | Release artifact role | Build once, attest, sign, store immutable release bundle |
| `.github/workflows/promote.yml` | approved release ID/environment | Environment deploy role | Promote identical bundle to dev/stage/prod through change set and alias canary |
| `.github/workflows/rollback.yml` | alarm automation/manual incident | Environment rollback role | Shift alias to recorded prior version and verify; no rebuild |
| `.github/workflows/teardown-preview.yml` | schedule/PR close/manual | Development cleanup role | Delete expired preview stacks and confirm retained evidence |
| `.github/workflows/scheduled-assurance.yml` | schedule/manual | Read-only/security plus isolated test roles | Dependency/runtime lifecycle, restore, replay, IAM, cost, and synthetic checks |

Reusable workflows may implement common jobs, but callers pin the same repository
commit and cannot weaken required inputs, permissions, or gates.

## 3. Pull-request job DAG

```text
metadata/hygiene
  ├─ go-quality ─ unit/fuzz/race
  ├─ architecture-fitness
  ├─ contract-compatibility
  ├─ security-scan
  ├─ docs-and-diagrams
  └─ iac-policy
         ↓
cross-compile-all-arm64
         ↓
package-inspect-and-local-smoke
         ↓
pr-evidence-summary
```

### 3.1 Metadata and hygiene

- Verify protected branch policy, commit metadata, no generated/untracked drift,
  license headers where required, and repository hygiene.
- `go mod tidy` must produce no diff. `go.sum` is committed.
- Check requirement, API, event, BOM, ADR, and diagram references for missing or
  orphaned IDs.
- Reject secret-like values, production identifiers, credentials, and unsafe
  example endpoints.

### 3.2 Code quality and tests

- Exact Go toolchain from `go.mod`/tool manifest.
- `gofmt`, `gofumpt`, `go vet`, `staticcheck`, selected `golangci-lint` rules.
- `go test ./...` and per-package coverage gates for domain/application packages.
- `go test -race ./...` on the runner architecture; the race detector is not a
  cross-compiled Arm execution test.
- Seeded fuzz/property corpora for URLs, money, Unicode/X length, state machines,
  serializers, event decoding, pagination, and external payloads.
- Deterministic clocks, IDs, provider fixtures, and no live production calls.

### 3.3 Architecture fitness

The repository's Go analyzer checks:

- Domain/application import rules and package cycles.
- No AWS/Lambda/HTTP/persistence/provider types in the domain.
- No direct internal imports across bounded contexts.
- No direct EventBridge/SQS/model/X/EPDK calls outside approved adapters.
- No one API/role crossing unrelated command authorities.
- Every `cmd/*` deployable maps to one BOM component and IaC function.
- Every table/queue/event/API has an owner and requirement.

### 3.4 Contracts and persistence compatibility

- OpenAPI lint and breaking-change comparison against the last production
  contract.
- JSON Schema validation and backward compatibility for commands/events.
- Golden serializers for UI and external providers.
- Persistence migrator fixtures: previous active item versions must be readable
  by the new binary, and the rollback binary must remain compatible throughout
  the release window.
- Legacy Node event-envelope translation tests separate `schemaVersion` and
  `aggregateVersion` correctly per producer/topic.

### 3.5 Security and supply chain

- `govulncheck`, CodeQL Go, gitleaks, dependency/license policy, IaC scanning,
  and reviewed vulnerability exceptions with expiry.
- Generate CycloneDX or SPDX SBOM for source/modules and each deployable bundle.
- Enforce exact GitHub Action commit SHAs and tool checksums.
- Reject wildcard IAM except a documented AWS-required pattern with conditions
  and an exception ADR.
- Run policy simulation and negative tests for cross-context table/queue/secret
  access in the AWS sandbox.

### 3.6 Arm build and package verification

For each `cmd/<handler>`:

```bash
GOOS=linux GOARCH=arm64 CGO_ENABLED=0 \
  go build -trimpath -tags lambda.norpc -ldflags="-s -w" \
  -o build/<handler>/bootstrap ./cmd/<handler>
```

The gate verifies:

- ELF is Linux AArch64 and statically linked as approved.
- File is executable, named `bootstrap`, and at the ZIP root.
- ZIP and uncompressed sizes are under internal budgets well below Lambda limits.
- No source, test fixture, `.git`, secret, cache, or unrelated handler enters the
  ZIP.
- Repeated builds in the controlled builder produce the expected reproducibility
  result or record an explained build-metadata difference.
- SAM template references exact artifact hashes, runtime, Arm architecture,
  version/alias, timeout, memory, concurrency, log group, and code-signing config.

## 4. Ephemeral AWS verification

Local emulators are useful but cannot prove IAM, API Gateway, Cognito, DynamoDB
transactions/streams, EventBridge/SQS redrive, Step Functions, KMS, code signing,
or CodeDeploy behavior. Trusted pull requests or post-merge workflows deploy a
unique, tagged development stack with synthetic data and an expiry timestamp.

Required cloud tests:

- Regional REST API/JWT allow/deny, request-size, CORS, throttling, and
  pagination behavior.
- DynamoDB transaction cancellation, optimistic conflicts, item/transaction
  bounds, stream filter, outbox dispatch, and inbox duplicate handling.
- Crash after EventBridge acceptance but before outbox status update.
- SQS partial batch responses, visibility, concurrency, poison record, DLQ, and
  authorized replay.
- Step Functions timeout/retry/catch/terminal state and duplicate start.
- KMS/secret denied access, encryption context, and rotation behavior.
- Cross-context IAM negative tests.
- WebSocket connect/disconnect/reconnect/status fallback when enabled.
- CloudWatch alarm and deployment-hook wiring.
- Stack deletion and retained-resource policy.

Preview teardown is part of the gate. A leaked stack opens an incident/cost issue.

## 5. Build-once release bundle

### Exact release-SHA admission

`release.yml` checks out the protected merge/release commit by full SHA and calls
the reusable verification workflow with that SHA. It reruns—or cryptographically
verifies reusable job artifacts whose attestation subject is exactly that SHA—
every required quality, test, architecture, contract, security, docs/diagram,
IaC, Arm build, and package gate. A green pull-request run for a parent commit is
supplementary evidence and cannot authorize release of a different merge commit.
Release admission itself has no environment-deployment role.

After exact-SHA admission, `release.yml` creates one bundle:

```text
release/<releaseId>/
  manifest.json
  templates/root.packaged.yaml
  templates/*.yaml
  functions/<handler>/<sha256>.zip
  contracts/openapi.json
  contracts/events/*.schema.json
  contracts/commands/*.schema.json
  sbom/*.cdx.json
  provenance/*.intoto.jsonl
  signatures/*
  evidence/pr-verification.json
  docs/requirements-trace.json
```

The restricted artifact bucket uses versioning, KMS, content-addressed keys,
write-once policy/retention, access logging, and cross-account read grants for
promotion roles. The release role can write a new hash but cannot overwrite or
delete an existing release.

### Manifest minimum schema

```json
{
  "releaseId": "opaque-id",
  "commitSha": "full-git-sha",
  "sourceTreeHash": "sha256",
  "goToolchain": "exact-version",
  "samCli": "exact-version",
  "plantUml": "exact-version-and-sha256",
  "functions": [{"name": "query-api", "zipSha256": "sha256", "sbomSha256": "sha256"}],
  "templates": [{"path": "root.packaged.yaml", "sha256": "sha256"}],
  "contracts": [{"id": "EVT-CNT-001", "sha256": "sha256"}],
  "provenanceSha256": "sha256",
  "requirementEvidenceSha256": "sha256"
}
```

AWS Signer signs production-eligible ZIPs. The release job verifies its own
uploaded objects and signature before marking the release `candidate`.

## 6. OIDC and role model

| Role | Trusted subject | Allowed actions | Explicitly denied |
| --- | --- | --- | --- |
| PR validation | none or GitHub read token only | No AWS production action | All environment deployment |
| Preview deploy | exact repository and preview workflow/ref | Assume dev CloudFormation role; tagged preview stack only | Stage/prod, IAM/SCP/security baseline mutation |
| Release writer | protected `main` workflow | Put new content-addressed release objects, Signer request | Overwrite/delete, environment deploy |
| Development deploy | protected promotion workflow/environment | Dev change sets and alias routing | Stage/prod |
| Staging deploy | protected staging environment | Staging change sets and alias routing | Production |
| Production deploy | protected production environment | Approved production change set and CodeDeploy | Unreviewed template/artifact, arbitrary IAM |
| Rollback | protected incident workflow/environment | Route alias to recorded previous version; invoke tests | Build/upload/delete/data overwrite |

OIDC trust checks organization, repository, workflow/ref or reusable-workflow
identity, audience, and GitHub environment. Session duration and name are bounded;
CloudTrail records release/environment context. CloudFormation assumes a separate
execution role with a permissions boundary so the GitHub role does not receive
raw resource permissions.

## 7. Environment promotion

### Development

1. Verify release manifest, signatures, SBOM/provenance, and source admission.
2. Create/review the CloudFormation change set.
3. Deploy the identical artifacts.
4. Run cloud contract/integration, migration dry-run, observability, and teardown
   safety tests.
5. Record a deployment receipt; failed evidence blocks staging.

### Staging

1. Protected approval consumes the same release ID and hashes.
2. Apply production-like configuration without production secrets/data.
3. Run load, Arm memory tuning, duplicate/crash/replay, backup/restore,
   dependency-denial, cost ceiling, and rollback rehearsals.
4. Soak for the approved period. Failed SLO/security/cost evidence blocks
   production.

### Production

1. Human approval verifies release, change set, migration compatibility, risk,
   maintenance/rollback plan, and staging evidence.
2. SAM publishes immutable Lambda versions and updates `live` aliases through
   CodeDeploy canary, initially 10% for 5 minutes where traffic volume makes that
   statistically useful. Low-volume functions use synthetic pre/post hooks and a
   longer observation window rather than pretending 10% is meaningful.
3. Pre-traffic hooks check configuration, contracts, secrets/KMS access, and
   read-only dependency health.
4. Alarms evaluate errors, latency, throttles, concurrency, queue age, outbox age,
   Step Functions failures, publication uncertainty, and business canaries.
5. Post-traffic hooks run non-destructive contract and reconciliation checks.
6. CodeDeploy completes or automatically routes back. The receipt records exact
   versions, weights, alarms, observations, and outcome.

## 8. Data and contract deployment policy

- DynamoDB changes are additive first: new attributes/indexes/readers, backfill,
  writer switch, compatibility observation, then retired readers/attributes.
- GSI creation/backfill is separately observed and cannot be coupled blindly to
  traffic shifting.
- Event/API breaking changes create a new major contract and overlap consumers.
- Persisted item migrators remain available until every live/rollback version and
  retained replay item is compatible.
- Destructive cleanup is a later approved release with reconciliation and backup
  evidence.
- A function rollback never attempts to reverse data automatically. If data
  repair is needed, a domain-owned, audited repair command/runbook is used.

## 9. Automatic rollback

CodeDeploy rollback is triggered by alarm or failed hook and routes the alias to
the recorded prior immutable version. Rollback succeeds only when:

- Previous artifact and configuration remain available.
- Database and event changes are backward compatible.
- Queue consumers tolerate messages produced during the failed version.
- External side effects use idempotency/uncertainty ledgers.
- Rollback tests verify health, version, queue/outbox age, and business
  invariants.

An X `uncertain` result, data corruption, leaked secret, or cross-context policy
breach stops traffic/deployments and starts the incident runbook; alias rollback
alone is not declared recovery.

## 10. Infrastructure change failure policy

Lambda alias rollback and CloudFormation rollback solve different failures.

- Every promotion creates and reviews a change set before execution. Stateful
  authorities use explicit `DeletionPolicy` and `UpdateReplacePolicy`; a normal
  application release cannot replace/delete a table, evidence bucket, KMS key,
  or retained log/audit resource silently.
- If a change set fails, CloudFormation's stack rollback is allowed to restore
  the previous infrastructure state. The pipeline waits for the terminal stack
  event and verifies drift, edge routing, IAM, alarms, event mappings, and data
  resources before any traffic decision.
- `UPDATE_ROLLBACK_FAILED` invokes a protected incident workflow. `continue-update-
  rollback` may skip only resources named in an approved runbook after their
  actual state is inspected; it is never an automatic blanket retry.
- Partially applied IAM, API/WAF, queue/event mapping, or networking changes are
  tested in staging with injected failure. The evidence proves either full
  rollback or an explicit safe continue-forward change set.
- DynamoDB/S3 content is not overwritten to mimic infrastructure rollback. Data
  migration/repair uses domain-owned commands, backups, and reconciliation.
- A failed stack remains deployment-blocking until stack status, drift, aliases,
  data compatibility, alarms, and the deployment receipt agree.

## 11. Evidence and retention

| Evidence | Retention baseline | Authority |
| --- | --- | --- |
| PR test/coverage/architecture/contract reports | At least active support window | Artifact store/GitHub plus release references |
| SBOM/provenance/signatures/manifest | Life of artifact plus audit retention | Versioned release bucket |
| Cloud integration/fault/restore results | Release plus recovery-policy period | Evidence bucket |
| Change set and deployment receipt | Production audit retention | Evidence bucket and CloudTrail references |
| Approval and rollback result | Production audit retention | Deployment receipt/domain audit as applicable |
| Vulnerability exception | Until fixed expiry; cannot be indefinite | Reviewed policy repository |

No GitHub log is the only copy of release evidence. Logs are sanitized; secrets,
OAuth callbacks, article bodies, prompts, and tokens are never uploaded.

## 12. Scheduled assurance

- Daily/weekly dependency, action-SHA, base runtime, and `provided.al2023`
  lifecycle checks.
- CodeQL, secret, license, and vulnerability rescans of active releases.
- Synthetic API/auth/source checks with no publication side effect.
- Monthly IAM Access Analyzer/stale-permission and cost/right-sizing review.
- Contract replay and projection rebuild tests.
- Quarterly production-shaped restore and regional recovery rehearsal.
- Periodic Lambda Power Tuning after material workload/dependency changes.
- Automatic deletion of expired previews and alarm on residual resources.

## 13. CI/CD acceptance gates

- All actions/tools/modules are pinned and inventoried in the BOM/SBOM.
- Every handler cross-compiles to a verified Arm static `bootstrap` under the
  internal size budget.
- Architecture, contract, migration, security, and documentation checks pass.
- OIDC negative tests prove untrusted refs/repos cannot assume environment roles.
- The release bundle is immutable, signed, attested, and verified after upload.
- Development and staging deploy the same production candidate hashes.
- Canary alarms and pre/post hooks can force a tested alias rollback.
- The previous binary reads active data/events throughout rollback.
- A deployment receipt can reconstruct commit, artifacts, templates, approver,
  target, versions, alarms, tests, and result without relying on a mutable tag.
