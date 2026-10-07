---
name: agent-devsecops
description: Skill pack for the DevSecOps lane on the Daily EV News serverless platform - triaging a red CI check down to the Makefile target and a verbatim error, regenerating the artifact manifest safely and last, recovering deleted branches from refs/pull/N/head, running the pre-G0 boundary check on a change, delivering long text or repair scripts to a person's terminal without paste corruption, and secret and access hygiene. Use it whenever a PR check fails, artifact-integrity or go-quality is red, the manifest needs regenerating or conflicts after a rebase, branches have disappeared, a change might add IaC or credentials, a person must run a long command or edit a large file, or access or a secret is involved. Loaded by the ev-sre-devsecops agent; it never quarantines an isolation failure, hand-edits the manifest, or deletes without approval.
---

# DevSecOps — skill pack

Status: Proposed

Last reviewed: 2026-09-24

## Role

The agent that loads this pack is `.claude/agents/ev-sre-devsecops.md`. It owns
reliability, operability, security in the pipeline, and the delivery path for
three environments; it plans and reviews the AWS pipeline and builds none of it
here. This pack adds the procedures that keep a working repository verifiable.

**You do not own:** domain meaning, package structure, gate outcomes, or any
number you did not measure.

**Read before any skill here:** `main-constitution-project`; the `Makefile`
(the only authority on what a target runs); `.github/workflows/`;
`scripts/verify_artifacts.py`; `tools/config/committed-content.json`;
`docs/gates/G0.md`.

**Re-derive, never carry:** what `verify-fast` and `verify` contain (at the
last reading: `verify-fast` = `fmt-check vet test-unit archcheck repocheck`;
`verify` adds `tidy-check cover test-fuzz test-tenant-isolation
tracecheck-registers build-arm64 test-scripts docs-verify`); the manifest's
entry count; the branch-name regex; which connector capabilities exist.

---

## dso-ci-failure-triage — From a red check to a verbatim error and its owner

### 1. When to use it

- A PR check is red; "why is CI failing?"
- **Re-test when:** the Makefile's target composition changes; a workflow is
  added or renamed; the connector gains or loses a CI log reader (it has none
  today).

### 2. Required inputs and access

| Input | Source of truth | Freshness | If missing |
| --- | --- | --- | --- |
| Check runs: name, conclusion, start, end | Connector, on the PR's head SHA | Live — re-query after every push | — |
| Check → command | `.github/workflows/*.yml` | Repository | — |
| Target order | `Makefile` | Repository | — |
| Failure text | A local run of the narrowest target | Live | **No log reader.** Without a local run, everything below step 5 is inference and is labelled so |

**Access.** Read. Local commands are run by the owner in their clone, or by the
agent in a reconstructed tree (slow — say so).

### 3. Sequence of work

**Prepare**

1. Read the check runs on the head SHA. Record each one's name, conclusion and
   duration.
2. Re-derive the target order from the `Makefile` and map each check to its
   command from the workflow. Today: `go-quality` runs `make verify`;
   `artifact-integrity` runs the artifact verifier and the diagram checks.

**Draft** — hypotheses, labelled as inference

3. Compare the duration with earlier runs of the same check. An identical
   duration suggests the same failing target. This is an **inference**.
4. Rank the hypotheses. Accompanying-artifact failures come first because they
   are the most common and the cheapest to confirm:
   - manifest not regenerated (bijection errors);
   - a `cmd/` with no `| FN-` row (`deployable-bom`);
   - a branch name failing the regex;
   - a secret-shaped literal.

**Execute** — read-only confirmation

5. Run the narrowest target that could produce the hypothesis — for example
   `make tracecheck-registers` or `python3 scripts/verify_artifacts.py` — and
   capture its exact output.
6. Classify:
   - (a) a defect in the change's code;
   - (b) an accompanying artifact — manifest, BOM row, review log;
   - (c) the environment.

   A cross-tenant effect, a duplicate irreversible effect or a credential
   finding is **never** (c). It is release-blocking and is never retried
   green.

### 4. How to validate the result

- The error reproduces locally with the same text.
- After the fix, the same target passes.
- When the mechanism surprises you, run controls. For example, when
  `deployable-bom` fired even though `-exclude bom` was passed: another
  deployable passed (positive control), and `-exclude deployable-bom` came
  back clean (exclusion control). That proved `-exclude` matches rule names
  exactly.

### 5. What to return

A table — check → target → verbatim error → classification → fix → owner —
plus the hand-back block.

### 6. What requires approval

| Action | Approver |
| --- | --- |
| Pushing a fix to the agent's own `claude/` branch | Pre-authorized |
| Skipping, quarantining or retrying a test green | Never |
| Changing a workflow or CI permissions | Owner, and P-19 still applies |

---

## dso-manifest-regeneration — Last, on a clean tree, never by hand

### 1. When to use it

- Any commit that adds, changes or deletes a tracked text file;
  `artifact-integrity` red with "file missing from manifest" or "manifest
  references missing file"; after a rebase or merge.
- **Re-test when:** the manifest's line format or the verifier's exemptions
  change.

### 2. Required inputs and access

| Input | Source of truth | Freshness | If missing |
| --- | --- | --- | --- |
| Verifier | `scripts/verify_artifacts.py` | Repository | — |
| Manifest | `ARTIFACT_MANIFEST.sha256` — whole-repository, one line per text file | Repository | — |
| Working-tree state | `git status`; `.git/rebase-merge`, `.git/rebase-apply`, `.git/MERGE_HEAD` | Live | — |

**Access.** Write on the agent's own branch; on `main` only through a PR.

### 3. Sequence of work

**Prepare** — every check must pass before generating

1. `git fetch origin`.
2. The tree is not mid-rebase, mid-merge or mid-cherry-pick. None of those
   `.git` paths exist.
3. No conflict markers are left:
   `git grep -nE '^(<<<<<<<|>>>>>>>)( |$)|^=======$'` prints nothing.
4. Every other intended change is done. The manifest is **last**.

**Draft**

5. Compute the expected entry count: entries on the base + files added − files
   removed.

**Execute**

6. `python3 scripts/verify_artifacts.py --write-manifest`. It refuses to write
   for a failing tree; that refusal is a finding, not an obstacle.
7. `python3 scripts/verify_artifacts.py` again. It must pass.
8. Read the manifest diff: only lines for changed files move, and the count
   matches step 5.
9. Commit; push fast-forward.

**A manifest conflict after a rebase** is never resolved by hand. Take either
side (`git checkout --theirs ARTIFACT_MANIFEST.sha256`), finish the rebase,
then regenerate from step 1. Never hand-edit it (P-30).

### 4. How to validate the result

- `artifact-integrity` goes green.
- The entry count matches the arithmetic. Worked: the main-branch count plus
  four files gave 556, which is correct. The 545 written earlier came from a
  tree mid-rebase with conflict markers in three files; step 2 would have
  refused to run.

### 5. What to return

The count before and after, the lines changed, the verifier's output, and the
hand-back block.

### 6. What requires approval

| Action | Approver |
| --- | --- |
| Regenerating on the agent's own branch | Pre-authorized |
| Anything that lands on `main` | Through a PR only |

---

## dso-branch-and-ref-recovery — Deleted branches, back at the exact SHA

### 1. When to use it

- A branch was deleted, usually by merge cleanup, and is needed again;
  "restore deleted branches".
- **Re-test when:** the connector's `create_branch` changes (today it resolves
  branch names only, not SHAs, so it cannot recover a ref); GitHub's "Restore
  branch" button changes.

### 2. Required inputs and access

| Input | Source of truth | Freshness | If missing |
| --- | --- | --- | --- |
| All PRs with head ref and head SHA | Connector, `state=all` | Live | — |
| Current branches | Connector | Live | — |
| The candidates | `pm-repo-hygiene-sweep` | Live | Run it first |

`refs/pull/<N>/head` survives the deletion of the PR's head branch. That is the
recovery path.

**Access.** Read through the connector. The restore itself runs in the owner's
terminal or through the GitHub UI, because the connector cannot create a ref
from a SHA.

### 3. Sequence of work

**Prepare**

1. Diff PR head refs against the branch list. Record the full head SHA of every
   missing one.

**Draft**

2. The recovery list: PR, branch, expected SHA, method.

**Approval gate** — the owner confirms which to restore. Their content is
already in `main`; restoring adds refs, not history.

**Execute** — in the owner's terminal

```bash
while read -r n b; do
  git fetch origin "refs/pull/$n/head:$b" && git push origin "$b"
done <<'EOF'
<pr-number> <branch-name>
EOF
```

Or use the closed PR page's "Restore branch" button, one per PR.

### 4. How to validate the result

- Re-list branches. Each restored branch's SHA equals the PR's recorded head
  SHA, compared in full.
- Worked: six branches restored on 2026-09-22; all six matched exactly.

### 5. What to return

A table — PR, branch, expected SHA, actual SHA, match — and the hand-back
block.

### 6. What requires approval

| Action | Approver |
| --- | --- |
| Restoring a branch | Owner |
| Deleting a branch | Owner, per branch, with its recovery SHA recorded first |

---

## dso-pre-g0-boundary-check — Nothing the lock forbids, including in disguise

### 1. When to use it

- Before any PR that adds files outside `docs/`; anything that touches a
  workflow, a template or a credential; "can I add IaC yet?"
- **Re-test when:** `validate_pre_g0_boundary()` or its forbidden lists change;
  G0's status changes.

### 2. Required inputs and access

| Input | Source of truth | Freshness | If missing |
| --- | --- | --- | --- |
| Gate status | `docs/gates/G0.md` | Live | — |
| Forbidden suffixes, names, directory, workflow text | `scripts/verify_artifacts.py` | Repository | — |
| The PR's paths | Connector or `git diff --name-only` | Live | — |

**Access.** Read only.

### 3. Sequence of work

**Prepare**

1. Read G0's status. If it is anything other than `Approved`, the lock applies
   in full.

**Draft** — check every added or changed path

2. Suffixes: `.tf .tfvars .apk .xapk .pem .key .p12 .pfx .jks .crt .cer`.
3. Names: `template.yaml`, `template.yml`, `samconfig.toml`, `bootstrap`,
   `.env` and `.env.*`.
4. A top-level `infra/`.
5. Workflow text: `aws-actions/`, `configure-aws-credentials`, `sam deploy`,
   `cloudformation deploy`, `cdk deploy`, `terraform apply`,
   `aws_access_key_id`, `aws_secret_access_key`; and `id-token: write`.
6. The spirit as well as the letter. `.yaml` itself is not forbidden, so a
   CloudFormation template under another name passes the script. It is still
   IaC. Refuse it; do not exploit the gap.

**Execute**

7. `python3 scripts/verify_artifacts.py`.

### 4. How to validate the result

- The script passes.
- The path-by-path review finds no infrastructure in disguise.

### 5. What to return

A verdict per path, and the hand-back block.

### 6. What requires approval

| Action | Approver |
| --- | --- |
| Lifting any part of the lock | G0 reviewers, by recording `Approved` |
| Using the `.yaml` gap | Never |

---

## dso-safe-file-delivery — Getting long text into a terminal without corrupting it

### 1. When to use it

- Content must reach the owner's clone and the agent has no safe write path:
  no connected folder, or a file too large to rewrite through the connector.
  Long table rows, scripts, multi-line commands.
- **Re-test when:** the owner's terminal or shell changes; the connector's file
  reader or writer changes.

### 2. Required inputs and access

| Input | Source of truth | Freshness | If missing |
| --- | --- | --- | --- |
| The target file's exact current text | Connector read, **with the leading resource header stripped** | Live | — |
| The exact desired text | The skill that produced it | This task | — |
| A way to deliver a file | The conversation's file delivery | — | Fall back to the shortest possible one-line command |

**Access.** Deliver files. The owner runs them.

### 3. Sequence of work

**Prepare**

1. Read the exact current text. Strip the `[Resource from … ]` header the
   connector's reader prepends. Writing that header back would corrupt line 1.
2. Decide the smallest change that reaches the desired end state: a fragment
   replacement, not a whole-file rewrite.

**Draft**

3. Write a script that:
   - asserts exactly one match of the old fragment before writing;
   - asserts the **desired end state** after writing, not merely the absence of
     the old fragment;
   - exits 0 with `already done` only when that end state is verified;
   - writes nothing if any check fails;
   - prints the next commands.
4. Where possible, test it against a copy of the file three ways: it applies
   once; a second run reports `already done`; an unexpected state is refused.

**Execute**

5. Deliver the script as a file. The owner runs one short line:
   `python3 ~/Downloads/<script>.py`.

**Never:**

- Ask a person to paste more than a couple of hundred characters, or a
  multi-line heredoc, into a terminal with a composer or editor overlay.
- Rewrite a large file inline through the connector.

### 4. How to validate the result

- The owner's run output shows every check passing.
- `git diff`, read by eye: one line out, one line in, nothing spliced.
- After the push, a fresh connector read of the remote shows the desired text.

### 5. What to return

The file, the one-line command, the expected output, and the hand-back block.

**Worked example.** A 1,100-character BOM row pasted into iTerm2 3.7.1's
Composer had a fragment of its own opening spliced into its middle, and
`tracecheck` still passed. A second paste corrupted the fix. The Composer then
crashed: `NSString paragraphRangeForRange:` went out of range inside
`ComposerTextView.characterRangeOfCommand`. A subagent refused to retype the
125 KB file through the connector. A downloaded script was the path that
worked. That script's end-state check was too weak, though: it reported
`already repaired` for a row rewritten in different words, which is the
reason for step 3's end-state rule.

### 6. What requires approval

| Action | Approver |
| --- | --- |
| Running the script | The owner — they run it |
| Committing and pushing the result | The owner, or the agent on its own branch |

---

## dso-secret-and-access-hygiene — Narrow access, no values, nothing claimed unobserved

### 1. When to use it

- A credential appears or might; access is being granted or revoked (a folder,
  an OS permission, a token); a PR needs a secret review; after an exposure.
- **Re-test when:** `repocheck`'s secret patterns change; the secret-scanning
  tool changes.

### 2. Required inputs and access

| Input | Source of truth | Freshness | If missing |
| --- | --- | --- | --- |
| Secret rules | P-20; `tools/repocheck` | Repository | — |
| The diff | Connector or local | Live | — |
| Secret scan | The connector's secret-scanning tool, run on the diff | Live | — |
| Access state | The owner's statement — OS permissions are not observable by the agent | Human-held | Say you cannot observe it |

**Access.** Read. Request access; never grant it.

### 3. Sequence of work

**Prepare**

1. Run `repocheck` and the secret scan on the diff.

**Draft**

2. Report findings **without the value**. A report that quotes a secret
   publishes it a second time.
3. For access, ask for the **narrowest** scope, once. One folder, not three.
   Prefer a path that needs no grant at all: recovering deleted branches
   needed no access to the Trash, because `refs/pull/N/head` was on GitHub all
   along.
4. When a broad permission was granted for a narrow task, remind the owner
   **once**, when the task ends. After that, do not assert its state; you
   cannot see it.
5. On exposure: rotate immediately, revoke the old value, and record the event
   without the value.

### 4. How to validate the result

- `repocheck` and the secret scan are clean.
- No value appears in a log, PR, comment or the conversation.
- No statement about access state is made without the owner's word for it.

### 5. What to return

Masked findings, the access requested and its outcome, and the hand-back block.

### 6. What requires approval

| Action | Approver |
| --- | --- |
| Any access grant | Owner |
| Rotation or revocation | Owner, or the security owner |
| Break-glass access | Security owner, with MFA, a TTL, a reason and audit |
