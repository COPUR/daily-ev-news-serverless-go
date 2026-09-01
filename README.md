# Daily EV News — Go/AWS Serverless Architecture

> **Status:** Pre-G0 architecture baseline. No application implementation,
> AWS provisioning, production deployment, data migration, or authority cutover
> is authorized by this repository.

Canonical repository: `COPUR/daily-ev-news-serverless-go`

This private repository contains the decision package and generated diagrams for
a proposed Go-native AWS serverless platform. It separates reviewed architecture
artifacts from the current Node.js/MongoDB runtime while keeping that runtime the
sole authority until each bounded context passes an explicit cutover gate.

## Start here

- [Architecture package](docs/aws-serverless/README.md)
- [Go repository decision plan](docs/GO_AWS_SERVERLESS_REPOSITORY_PLAN.md)
- [Implementation project plan](docs/aws-serverless/IMPLEMENTATION_PROJECT_PLAN.md)
- [Requirements traceability](docs/aws-serverless/REQUIREMENTS_TRACEABILITY.md)
- [Naming and guardrails](docs/NAMING_AND_GUARDRAILS.md)
- [Source provenance](docs/SOURCE_PROVENANCE.md)
- [Current API catalogue snapshot](docs/current-platform/API_CATALOGUE.md)
- [Current data-ownership snapshot](docs/current-platform/CURRENT_DOMAIN_DATA_OWNERSHIP.md)

PlantUML source under `docs/aws-serverless/diagrams/` is authoritative. The SVG
files under `rendered/` are generated outputs and must not be edited directly.

## Status vocabulary

- **Current:** implemented in and authoritative through the Node.js/MongoDB
  platform.
- **Proposed:** designed here but not provisioned.
- **Conditional:** permitted only after its documented evidence and approval
  trigger passes.
- **Deferred:** deliberately outside the first serverless release.

## Local verification

```sh
python3 scripts/verify_artifacts.py
scripts/verify_rendered_diagrams.sh
```

After any intentional artifact change, regenerate the integrity manifest and
then verify again:

```sh
python3 scripts/verify_artifacts.py --write-manifest
python3 scripts/verify_artifacts.py
```

The CI workflow uses read-only GitHub permissions, an exact commit pin for every
action, and no AWS credentials or deployment permissions. Its portable diagram
gate decodes each SVG's embedded PlantUML source and requires an exact match with
the authoritative `.puml` file, XML-parses it, and rejects active or external SVG
content. Pull requests cannot change rendered SVGs before Gate G0 pins the full
renderer container. The byte-for-byte re-render command is an additional
controlled-environment check and requires the renderer prerequisites described
in the diagram catalogue.

## Repository boundary

This repository intentionally contains no copied application source, secrets,
APK material, Postman credentials, runtime data, cloud credentials, or deployment
workflow. Implementation starts only after Gate G0. No license has been selected;
that remains an owner decision at G0.
