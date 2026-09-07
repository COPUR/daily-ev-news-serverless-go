# ADR-0020: Renderer container pinned by immutable image digest

Status: Proposed

Date: 2026-09-07

## Context

The ten frozen diagrams were rendered with PlantUML 1.2026.7, Graphviz 15.1.1
and Java 26.0.2.1 on macOS arm64 ([Source provenance](../SOURCE_PROVENANCE.md)).
That environment is recorded but not portable, and the resolved font package
was not captured. `scripts/verify_svg_change_policy.py` therefore freezes every
rendered SVG path, and `AGENTS.md` requires new detail to land as source-only
text or Mermaid views. WP-0.4 makes the architecture owner accept a complete
JRE, Graphviz and font renderer container pinned by immutable digest before
WP-0.7 can generate current post-Pool views, and before PR #2's source-only
proposals (DIA-011..038) or the Media view (DIA-039) can be promoted to
renders. G0 ratifies the resulting baseline rather than first authorizing it.

This record is owned by the architecture owner. It is a stub that fixes the
acceptance criteria; the digest and image definition are filled in by that
owner.

## Decision

1. Rendered SVG output is regenerated only by a container image identified by
   an immutable digest recorded in `tools.lock.json` together with the
   PlantUML JAR SHA-256, the Graphviz version, the JRE version and the exact
   font package and its hash.
2. The image is built from a reviewed definition kept in this repository, from
   HTTPS-only, checksum-verified inputs, with no network access at render time.
3. `scripts/verify_rendered_diagrams.sh` is amended in the same pull request to
   run inside that image and to fail if the running image digest differs from
   the lock file.
4. Until this record is `Accepted`, the rendered-output freeze stands and every
   new diagram is a clearly labelled source-only proposal.

## Consequences

### Positive

- Byte-for-byte render verification becomes portable and reviewable in CI.

### Negative and accepted risks

- The ten frozen renders will change when regenerated under the pinned image
  (font metrics); the first coordinated re-render is a reviewed, one-time
  provenance change recorded in `docs/SOURCE_PROVENANCE.md`.

### Alternatives considered

| Alternative | Why rejected or deferred |
| --- | --- |
| Install PlantUML and Graphviz from distribution packages in CI | Unpinned inputs; forbidden by the diagram catalogue change rule |
| Accept hand-attested SVG output | Unverifiable documentation (P-30) |

### Affected requirement, NFR and principle IDs

USR-DOC-001, NFR-MNT-006, NFR-MNT-008, P-30.

### Enforcement

- `scripts/verify_artifacts.py` provenance and SVG-safety checks.
- `scripts/verify_svg_change_policy.py` freeze until acceptance.
- `scripts/verify_rendered_diagrams.sh` digest check after acceptance.

### Ratified at

Accepted by the architecture owner inside WP-0.4; the reviewed current views
become G0 input.

## Related backlog items

WP-0.4, WP-0.7; PR #2 disposition; roadmap REC-20; DIA-039.
