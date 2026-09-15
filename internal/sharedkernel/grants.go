package sharedkernel

import "sort"

// Grant is one named permission carried by a tenant membership, for example
// "editorial:review". The grammar is `<context>:<capability>` or
// `<context>:<capability>:<verb>`, as the API operation bill of materials
// defines it.
type Grant string

// GrantSet is an immutable, sorted, de-duplicated set of grants.
//
// It lives on the admission decision rather than on the principal, because a
// grant is an authorization fact that only Tenant Management can state. A
// claim carried in a token is a copy of that fact, never the fact itself.
type GrantSet struct {
	grants []Grant
}

// NewGrantSet builds a grant set. An empty grant name is rejected, because a
// set that silently contains "" would make HasGrant("") true.
func NewGrantSet(grants ...Grant) (GrantSet, error) {
	seen := make(map[Grant]struct{}, len(grants))
	out := make([]Grant, 0, len(grants))
	for _, grant := range grants {
		if grant == "" {
			return GrantSet{}, newError(CodeGrantInvalid, "a grant name is empty")
		}
		if _, duplicate := seen[grant]; duplicate {
			continue
		}
		seen[grant] = struct{}{}
		out = append(out, grant)
	}
	sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
	return GrantSet{grants: out}, nil
}

// Has reports whether the grant is present. The zero GrantSet has nothing, so
// a context built without grants authorizes nothing.
func (g GrantSet) Has(grant Grant) bool {
	if grant == "" {
		return false
	}
	i := sort.Search(len(g.grants), func(i int) bool { return g.grants[i] >= grant })
	return i < len(g.grants) && g.grants[i] == grant
}

// Len returns the number of grants.
func (g GrantSet) Len() int { return len(g.grants) }

// Grants returns a copy, so a caller cannot reach in and add one.
func (g GrantSet) Grants() []Grant {
	out := make([]Grant, len(g.grants))
	copy(out, g.grants)
	return out
}
