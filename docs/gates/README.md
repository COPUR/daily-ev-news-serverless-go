# Gate Records

Status: Gate evidence records for the delivery sequence; a gate is passed by
accepted evidence recorded here, never by a merge

Last reviewed: 2026-09-07

Each gate in the [Implementation roadmap](../aws-serverless/IMPLEMENTATION_ROADMAP.md)
section 7 gets one record in this directory, `G<n>.md`, holding its status,
the evidence checklist with a location for every item, and the sign-off
lines. Allowed status values are `Not held`, `Held — failed`, and `Approved`.
A record is changed only through a pull request with the gate's named
reviewers as CODEOWNER approvers.

`scripts/verify_artifacts.py` reads [G0.md](G0.md). While its status is not
`Approved`, the pre-G0 boundary check rejects application code, a Go module
identity, infrastructure templates, deployment workflows and AWS credential
configuration anywhere in the repository. Recording G0 approval is therefore
the single, reviewable act that lifts that boundary, which is the "explicitly
approved and recorded" condition in `AGENTS.md`.
