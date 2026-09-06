# Security Policy

## Reporting

Do not place a suspected vulnerability, credential, token, certificate, or
sensitive production detail in an issue, pull request, commit, or chat transcript.
Use the repository's GitHub **Security → Advisories** private reporting path or
contact the repository owner through an already approved private channel.

If a secret is exposed, revoke or rotate it at the provider first. Removing it
from the latest commit is not sufficient because Git history and logs may retain
the value.

## Repository guardrails

- GitHub Actions has read-only repository permissions and no AWS OIDC or deploy
  authority in this pre-G0 baseline.
- Action references and artifact tools are pinned by immutable commit or digest.
- The integrity check rejects common secret formats, private keys, broken local
  links, unpaired diagrams, unexpected symlinks, obsolete repository names, and
  artifact-manifest drift.
- Private visibility reduces exposure but does not replace sanitization,
  least-privilege access, review, or rotation.
- No APK signing certificate is a valid substitute for authorized EPDK client
  credentials. WAF, TLS, hostname, redirect, and source-policy controls must not
  be bypassed.
- Local-LAN model endpoints are development-only. Production model access must
  use the governed model-gateway port with task/model allowlists, schema and DLP
  checks, time/token/cost limits, audit evidence, and human approval for
  irreversible effects.
- Cross-tenant disclosure, mutation, tenant-owned credential-envelope/model/cache
  reuse, or confused platform authority is a security incident. Intentionally
  shared service credentials never permit shared tenant input, output, budget,
  cache, or evidence. Tenant identity comes only from a
  verified token or trusted internal envelope; a client tenant header/path/body,
  missing tenant, arbitrary S3 prefix, broad scan, or model-proposed scope never
  grants access.
- Platform-admin and break-glass operations require a separate short-lived
  grant, explicit target scope and reason, notification, immutable audit, and
  post-use review. A normal tenant administrator cannot query all tenants.

No production security support window is claimed because no runtime has been
implemented or deployed from this repository.
