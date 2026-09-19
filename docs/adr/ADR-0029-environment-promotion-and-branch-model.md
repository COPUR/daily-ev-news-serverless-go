# ADR-0029: Environments are promotion targets selected by release ID, not long-lived branches

Status: Proposed

Date: 2026-09-19

## Context

`CI_CD_ARCHITECTURE.md` has described build-once promotion since 2026-09-01:
seven workflows, a release bundle built once from a protected `main` commit, and
dev → staging → production promotion of the identical artifacts (sections 2, 5
and 7). `ARCHITECTURE_PRINCIPLES.md` states the same as P-27, "Build once,
promote hashes, sign everything." `DEVELOPMENT_PLAN.md` section 3.1 states that
`main` is the only long-lived branch and that `master` and `develop` are not
used here.

Those two statements are consistent, and nothing says so. A reader arriving with
the common three-branch habit — a branch for local work, a branch that is the
integration trunk, a branch that production is cut from — finds an environment
model in one document and a branch rule in another, with no record connecting
them. The question "which branch does production deploy from" has an answer in
this repository, and no document gives it.

WP-0.4 lists promotion among the decisions it must record, and the ADR index
notes that a decision whose context already exists in the package documents but
which no record has authored is exactly WP-0.4 work. This is that record. It
decides the relationship; it does not restate the pipeline, which
`CI_CD_ARCHITECTURE.md` already specifies in detail.

The decision is needed now because the repository is pre-G0 with the cloud tier
closed. Two of the seven catalogued workflows exist. Deciding the model before
the other five are written is cheaper than discovering the model from whichever
workflow is written first.

## Decision

**An environment is a promotion target selected by a release identifier. It is
never a branch.**

1. `main` remains the only long-lived branch. `master`, `develop`, and any
   per-environment branch such as `staging` or `production` are not used.
   Section 3.1 of the development plan stands unamended.
2. **Local** is not a deployment target. It is the clean-clone verification of
   P-32: `make verify` proves the domain, application, contract and adapter
   layers on a developer machine with no cloud credential. What the local
   environment differs in is that it has no cloud at all, not that it tracks a
   different branch.
3. **Development, staging and production** consume one release bundle, built
   once from a protected `main` commit by `release.yml` and promoted unchanged
   by `promote.yml` against an approved release ID and a named environment
   (P-27, delivery invariants 1 and 2). No environment rebuilds, and no
   environment has a branch of its own to rebuild from.
4. What differs between environments is **configuration, approval and
   evidence** — the role assumed, the change set reviewed, the data and secrets
   available, the tests run and the soak required — never the source revision
   and never the artifact bytes.
5. A hotfix is a `hotfix/` branch merged to `main` and promoted by the same
   path. There is no path to an environment that does not pass through `main`.
6. **Nothing in this decision may be built before G0 is Approved.**
   `release.yml`, `promote.yml`, `rollback.yml`, `preview.yml` and
   `teardown-preview.yml` are cloud-tier artifacts; `scripts/verify_artifacts.py`
   refuses a workflow matching `aws-actions/`, `configure-aws-credentials`,
   `sam deploy`, `cloudformation deploy`, `cdk deploy` or `terraform apply`, and
   refuses `infra/`, `.tf`, `template.yaml` and `samconfig.toml` outright. This
   ADR records the target; it authorises no file.

Explicitly left open: the environment account topology and Region placement,
which ORG-11 and the landing-zone decisions own; the approval roster for each
protected environment; and whether development is one shared environment or one
per preview stack, which `preview.yml` decides when it is written.

## Consequences

### Positive

- The question has one answer in one place, and it agrees with the branch rule
  `tools/repocheck` already enforces, so a contributor cannot be told one thing
  by the tooling and another by the documents.
- Build-once survives contact with the branch model. A per-environment branch
  invites a per-environment build, which is the first step to an artifact in
  production that was never the artifact that passed staging.
- The pre-G0 boundary and the promotion model point the same way: the reason
  there is no `promote.yml` today is the same reason there is no environment
  branch — neither is authorised until the gate is recorded.
- Rollback stays coherent. An alias shifts to a recorded prior version by
  release ID; there is no branch whose history has to be rewritten to match.

### Negative and accepted risks

- A team used to environment branches loses a familiar visual: "what is on
  staging" is answered by a deployment receipt and a release ID rather than by
  `git log staging`. The receipt in section 7 is the compensating control, and
  it carries more than a branch tip does.
- A long-running change cannot be parked on an environment branch. It lives
  behind a flag or stays unmerged, which is more discipline, not less.
- Accepted: this ADR decides a model whose workflows cannot yet be written, so
  the decision will be tested against reality later than is ideal. The
  alternative is deciding it after the fact, from whichever workflow someone
  writes first.

### Alternatives considered

| Alternative | Why rejected or deferred |
| --- | --- |
| Long-lived `develop`, `staging` and `production` branches, each deploying to its environment | Contradicts development plan section 3.1, which `tools/repocheck` enforces, so it would need a plan amendment in the same change. It also makes the promoted artifact a function of a branch tip rather than of a release ID, which breaks build-once (P-27) the first time a merge lands on `staging` that is not byte-identical to what `main` built |
| `main` plus a `release/*` branch per release, promoted from the release branch | Keeps build-once, and the `release/` prefix is already allowed for a short-lived cut. Deferred rather than rejected: it buys a place to hang a patch for a release that has left `main` behind, which nothing needs while there is one deployable and no production traffic. Revisit when a supported-version window exists |
| Environments distinguished by tag rather than by release ID | A tag is mutable unless protected, and delivery invariant 5 already refuses a mutable tag as a traffic or rollback identity. The release ID binds the bundle, its hashes and its evidence; a tag binds a name to a commit |
| Trunk-based with deploy-on-merge straight to production | No staging soak, no protected approval, and nothing to promote *from* when a rollback is needed. Rejected against invariants 7 and 10 |

### Affected requirement, NFR and principle IDs

P-27 (build once, promote hashes, sign everything), P-32 (local-first
verification). NFR-DEP-001, NFR-DEP-002, NFR-DEP-005, NFR-SEC-010, NFR-OBS-008.
No requirement, BOM or DIA identifier is raised or retired by this record.

### Enforcement

- `tools/repocheck`'s `branch-name` rule fails any branch outside the allowed
  prefixes, and names `master` and `develop` specifically. A per-environment
  long-lived branch cannot be pushed without the rule being changed first, and
  changing it is a visible code change with a negative fixture.
- `scripts/verify_artifacts.py` holds the cloud tier shut until
  `docs/gates/G0.md` reads `Status: Approved` with every evidence row accepted:
  `PRE_G0_FORBIDDEN_WORKFLOW_RE` for the deploy verbs and credential keys,
  `PRE_G0_FORBIDDEN_TOP_DIRS` for `infra/`, and the forbidden suffix and name
  sets for templates, certificates and `.env`. The test for that refusal is in
  `scripts/test_verify_artifacts.py` (N-46).
- When the workflows are written, section 13 of `CI_CD_ARCHITECTURE.md` is the
  acceptance gate: a promotion job that accepts anything other than a release ID
  and an environment name fails it.
- Not yet enforceable: nothing mechanically proves that `promote.yml` rebuilds
  nothing, because `promote.yml` does not exist. That check is part of writing
  it, and is named here so it is not discovered later.

### Ratified at

G0, by the architecture owner and the delivery owner named in the development
plan review table. The record stays Proposed until then; an index row is not
evidence of acceptance.

## Related backlog items

WP-0.4 (architecture decisions, which lists promotion among them), WP-0.7
(current views), and the CI/CD acceptance gates in section 13 of
`../aws-serverless/CI_CD_ARCHITECTURE.md`. The seven-workflow catalogue in
section 2 of that document is the inventory this decision governs; five of the
seven are blocked on G0.
