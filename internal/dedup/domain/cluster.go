package domain

import (
	"crypto/sha256"
	"strconv"
	"time"

	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
)

// MinimumClusterSize is two. One article is not a duplicate of anything, and
// recording it as a cluster of one would turn every article into a decision
// someone has to read.
const MinimumClusterSize = 2

// DuplicateCluster is the decision that several articles are one story, and
// which of them is the one to use.
type DuplicateCluster struct {
	scope   sk.DataScope
	id      ClusterId
	primary ArticleRef
	members []ArticleRef
	decided time.Time
}

// ClusterId identifies a cluster.
type ClusterId struct{ value string }

// ParseClusterId validates a cluster identifier.
func ParseClusterId(raw string) (ClusterId, error) {
	if err := sk.ValidateOpaqueId("dcl", raw); err != nil {
		return ClusterId{}, newError(CodeInvalidId, "a cluster id is a dcl_ identifier in the opaque grammar")
	}
	return ClusterId{value: raw}, nil
}

func (c ClusterId) String() string { return c.value }
func (c ClusterId) IsZero() bool   { return c.value == "" }

// clusterIdAlphabet is the opaque-id alphabet the shared kernel validates:
// Crockford base32 in lower case without i, l, o and u. It has 32 symbols, so a
// byte modulo its length is uniform.
const clusterIdAlphabet = "0123456789abcdefghjkmnpqrstvwxyz"

// ClusterIdFor derives the id of the ordinal-th cluster (from one) that a pass
// forms.
//
// Deriving rather than minting makes a pass a function of its identity and its
// inputs: the same run over the same candidates names the same clusters. A
// completion committed twice, because the answer to the first attempt was lost,
// can then only name the decisions the first attempt named, and the member
// reservation recognises them as its own instead of recording a second primary
// decision for the same article. Nothing about the tenant enters the hash: the
// id is stored under a tenant-leading key, so two tenants that happen to use one
// run id derive identical cluster ids and are separated by scope alone, as
// every other identifier here is.
func ClusterIdFor(run RunId, ordinal int) (ClusterId, error) {
	if run.IsZero() {
		return ClusterId{}, newError(CodeInvalidId, "a cluster id is derived from the run that formed it")
	}
	if ordinal < 1 {
		return ClusterId{}, newError(CodeInvalidId, "a pass numbers its clusters from one")
	}
	digest := sha256.Sum256([]byte("dedup-cluster:" + run.String() + "#" + strconv.Itoa(ordinal)))
	body := make([]byte, sk.OpaqueIdBodyLength)
	for i := range body {
		body[i] = clusterIdAlphabet[int(digest[i])%len(clusterIdAlphabet)]
	}
	return ParseClusterId("dcl_" + string(body))
}

// ClusterIdsFor supplies [Cluster] with the ids [ClusterIdFor] derives for one
// run, in call order. Each call to ClusterIdsFor starts again from the first,
// so clustering the same inputs twice for one run names the same clusters.
func ClusterIdsFor(run RunId) func() (ClusterId, error) {
	ordinal := 0
	return func() (ClusterId, error) {
		ordinal++
		return ClusterIdFor(run, ordinal)
	}
}

// NewCluster records a decision over at least two members.
//
// The primary is the oldest member, and the lowest article id breaks a tie.
// The rule is stated rather than chosen per cluster, because "which one is the
// real one" is a question an editor will ask and the answer has to be the same
// every time.
func NewCluster(scope sk.DataScope, id ClusterId, members []Candidate, decidedAt time.Time) (DuplicateCluster, error) {
	if err := requireTenantScope(scope); err != nil {
		return DuplicateCluster{}, err
	}
	if id.IsZero() {
		return DuplicateCluster{}, newError(CodeInvalidId, "a cluster needs an id")
	}
	if len(members) < MinimumClusterSize {
		return DuplicateCluster{}, newError(CodeClusterTooSmall,
			"a cluster holds at least %d articles; one article is not a duplicate of anything", MinimumClusterSize)
	}
	ordered := sortCandidates(members)
	seen := make(map[string]struct{}, len(ordered))
	refs := make([]ArticleRef, 0, len(ordered))
	for _, c := range ordered {
		if _, duplicate := seen[c.ref.id]; duplicate {
			return DuplicateCluster{}, newError(CodeDuplicateMember, "an article appears twice in one cluster")
		}
		seen[c.ref.id] = struct{}{}
		refs = append(refs, c.ref)
	}
	return DuplicateCluster{scope: scope, id: id, primary: refs[0], members: refs, decided: decidedAt.UTC()}, nil
}

// RehydrateCluster rebuilds a stored cluster, re-checking what the constructor
// guarantees.
func RehydrateCluster(scope sk.DataScope, id ClusterId, primary ArticleRef, members []ArticleRef, decidedAt time.Time) (DuplicateCluster, error) {
	if err := requireTenantScope(scope); err != nil {
		return DuplicateCluster{}, err
	}
	if len(members) < MinimumClusterSize {
		return DuplicateCluster{}, newError(CodeClusterTooSmall, "a stored cluster holds fewer than %d articles", MinimumClusterSize)
	}
	found := false
	seen := make(map[string]struct{}, len(members))
	for _, m := range members {
		if _, duplicate := seen[m.id]; duplicate {
			return DuplicateCluster{}, newError(CodeDuplicateMember, "a stored cluster holds an article twice")
		}
		seen[m.id] = struct{}{}
		if m.Equal(primary) {
			found = true
		}
	}
	if !found {
		return DuplicateCluster{}, newError(CodeNoPrimary, "a stored cluster's primary is not one of its members")
	}
	return DuplicateCluster{scope: scope, id: id, primary: primary, members: append([]ArticleRef{}, members...), decided: decidedAt.UTC()}, nil
}

func (c DuplicateCluster) Scope() sk.DataScope  { return c.scope }
func (c DuplicateCluster) Id() ClusterId        { return c.id }
func (c DuplicateCluster) Primary() ArticleRef  { return c.primary }
func (c DuplicateCluster) DecidedAt() time.Time { return c.decided }

// Members returns a copy, so a caller cannot add to a recorded decision.
func (c DuplicateCluster) Members() []ArticleRef {
	return append([]ArticleRef{}, c.members...)
}

// Size is how many articles the cluster holds.
func (c DuplicateCluster) Size() int { return len(c.members) }

// Contains reports membership by article, ignoring the revision, because an
// article is in at most one cluster whichever revision was compared.
func (c DuplicateCluster) Contains(articleId string) bool {
	for _, m := range c.members {
		if m.id == articleId {
			return true
		}
	}
	return false
}

// requireTenantScope refuses the platform scope. Whether two of a tenant's
// articles are the same story is that tenant's business.
func requireTenantScope(scope sk.DataScope) error {
	if err := scope.Validate(); err != nil {
		return newError(CodeInvalidScope, "no usable data scope was supplied")
	}
	if !scope.IsTenant() {
		return newError(CodeInvalidScope, "duplicate decisions are tenant-owned; the platform scope has none")
	}
	return nil
}
