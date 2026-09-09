# Media and Documents (the study's "Media Management Directorate")

**Role:** **Core** in the target; the study called it *Generic*. That is a
two-step reclassification, and the best illustration in this platform that a
subdomain role is an investment decision rather than a property of the
capability. Storing files is generic — right up until tenants may connect
their own storage account, at which point the context holds tenant-facing
external credentials, performs irreversible effects on infrastructure the
platform does not own, and becomes a product surface tenant users touch
directly. Those are the reasons the Media architecture (section 4.1) gives
for Core, and none of them can be bought off the shelf.

**Owns:** whether bytes are safe to serve, and which asset version is
current. It does **not** own article truth, newsletter versions, publication
approval, tenant identity, or the validation verdict itself.

Authoritative detail: `docs/aws-serverless/MEDIA_AND_DOCUMENT_STORAGE_ARCHITECTURE.md`
(revision 2) and ADR-0016..0019.

## Ubiquitous language

- **Asset** — a tenant-owned media or document identity with versions. Not
  a file: a file is what a version references.
- **Asset version** — an immutable `(objectRef, checksum, size, mediaType)`
  reference plus provenance. A correction is a new version.
- **Upload session** — a bounded reservation with a declared purpose, media
  type, size and checksum, taken *before* any capability is issued.
- **Capability** — one exact, short-lived, single-part upload URL with
  signed checksum and length headers. Never a general put, never a list,
  never a bucket path.
- **Storage connection** — a tenant's own storage account, with a lifecycle
  (`validate → active → suspended → revoked`) and secrets that are written
  once and never read back.
- **Correlation** — the link between an asset version and the thing it
  illustrates (an article revision), confirmed or rejected explicitly.
- **Quarantine** — where untrusted bytes live until scanned. Nothing is
  served from it.

## Aggregates and invariants

| Aggregate | Invariant that must hold |
| --- | --- |
| `MediaAsset` | Tenant scope; versions immutable; deletion is a lifecycle transition with evidence, not a row removal |
| `UploadSession` | Reservation and byte budget checked before a capability is issued; a repeated completion returns the original outcome |
| `StorageConnection` | Secret values written once to the secret store; never returned by any read; rotation and revocation are audited transitions |
| `Correlation` | Binds an exact asset version to an exact target revision; a confirmation is a separate decision from the proposal |

## The rule that shapes every design here

**Scan before serve.** Bytes arriving from outside are untrusted until a
scan says otherwise, and the platform never streams unscanned content to a
reader. This is why uploads land in quarantine, why the read path is a
server-mediated range read rather than a redirect to storage, and why an
S3 URL never crosses the API boundary in either direction.

The study's `s3://bucket/{tenant_id}/{asset_id}` convention has the right
instinct — isolate by tenant in the key — but the wrong mechanism: it makes
the caller a participant in key construction. Here the adapter generates the
key from scope plus domain identity, and a caller that supplies a key or a
prefix is refused. A caller who can name a key can eventually name someone
else's.

## What crosses the boundary

Media supplies **asset facts** (a version exists, is scanned, has this
hash) and consumes **correlation intent** from the contexts that own the
things being illustrated. It never reads Content's tables to find out which
article wants a picture; the correlation is proposed to it.

The object-owning-context pattern matters: upload and read functions are
instantiated *per owning context* (`object-upload-api-media`,
`object-upload-api-content`, `object-upload-api-catalog`) so that a
permission granted for one context's bytes cannot reach another's.

## Business competencies this context needs

- Rights and provenance: EXIF and embedded metadata carry copyright and
  location information that must be preserved for attribution and stripped
  for privacy, depending on the field and the purpose. Both, deliberately.
- Delivery economics: storage tiering, lifecycle rules and bandwidth are
  the platform's largest variable media cost, and the cheapest optimisation
  is usually not transcoding harder but serving less.
- Format strategy: which renditions actually get requested, and the honest
  answer that most derived formats are never fetched.

## Where a tenant brings their own storage

Three ownership models exist (platform-managed, tenant-owned imported,
tenant-owned reference-only), and they differ in who can prove the bytes
were scanned. ADR-0017 fixes the read path; until it is accepted, do not
design a feature that assumes the platform may serve bytes it never held.
