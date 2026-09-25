package outbound

import (
	"context"
	"sort"
	"strings"

	"github.com/COPUR/daily-ev-news-serverless-go/internal/platform/keygrammar"
	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
)

// Rendered bodies are objects, not table items.
//
// A body may be application.MaxBodyBytes long, which is the whole of the
// 256 KiB item budget (NFR-CAP-001, ADR-0003 clause 7) before a single key or
// attribute is added. A maximum-size body stored as an item would render at
// about 350 KB and be refused by the table, so bodies are content-addressed
// objects in the S3-shaped store ADR-0005 governs (P-17; data key design
// backlog DKB-04), as COPUR/daily-ev-news-serverless-go#56 proposed.
//
// The key is adapter-generated and tenant-leading, as ADR-0005 clause 2(a)
// requires of Tenant-confidential objects:
//
//	tenant/<tenantId>/newsletter/body/sha256/<64 lower-case hex>
//
// No caller-supplied string is part of it: the tenant comes from the admitted
// scope and the rest from the hash of the bytes themselves. Storing is
// therefore idempotent, two versions with identical content (in one document
// or in two of the same tenant's documents) are one object, and an object can
// never be replaced under a hash that no longer describes it. Another
// tenant's identical body is a different object.
//
// The objects are not in the table, so the clause 9 inventory does not list
// them. The tenant-leading prefix is what an erasure, export or restore lane
// enumerates instead (BodyObjectPrefix, ADR-0005 clause 6, ADR-0013 clauses 6
// and 7). Registering the prefix as a TenantDataHolding before the first
// durable write (ADR-0005 clause 2(b)) belongs to WP-2.1's object adapter.

const (
	objectTenantRoot = "tenant/"
	bodyObjectFamily = "/newsletter/body/sha256/"
	hashAlgorithm    = "sha256:"
)

// BodyObjectPrefix is the prefix every body object of one tenant lives under:
// what an erasure or export lane lists for this context's bodies.
func BodyObjectPrefix(scope sk.DataScope) (string, error) {
	tenant, err := objectTenant(scope)
	if err != nil {
		return "", err
	}
	return objectTenantRoot + tenant + bodyObjectFamily, nil
}

// BodyObjectKey is the key of one tenant's body with this hash.
func BodyObjectKey(scope sk.DataScope, hash sk.ContentHash) (string, error) {
	prefix, err := BodyObjectPrefix(scope)
	if err != nil {
		return "", err
	}
	digest, ok := strings.CutPrefix(hash.String(), hashAlgorithm)
	if !ok {
		return "", &KeyError{detail: "a body is addressed by a sha256 content hash"}
	}
	return prefix + digest, nil
}

// objectTenant is the tenant an object key leads with. It refuses an unset
// and a platform scope with the key grammar's own errors, so an object key
// and a table key fail the same way.
func objectTenant(scope sk.DataScope) (string, error) {
	if scope.Validate() != nil {
		return "", keygrammar.ErrScopeMissing
	}
	tenant, ok := scope.TenantId()
	if !ok {
		return "", keygrammar.ErrScopeWrong
	}
	return tenant.String(), nil
}

// bodyObject is one stored body and the tenant its key names, kept so a read
// re-checks the owner rather than trusting the key alone.
type bodyObject struct {
	tenantId string
	body     []byte
}

// Put stores one body under the hash of its own bytes.
//
// It re-hashes rather than trusting the hash it was handed. A store that
// accepted a mismatched pair would let an approval bind bytes nobody ever saw.
func (b Bodies) Put(ctx context.Context, scope sk.DataScope, hash sk.ContentHash, body []byte) error {
	key, err := BodyObjectKey(scope, hash)
	if err != nil {
		return err
	}
	if !sk.ContentHashOf(body).Equal(hash) {
		return &KeyError{detail: "a body does not hash to the address it was offered under"}
	}
	tenant, _ := objectTenant(scope)
	b.store.mu.Lock()
	defer b.store.mu.Unlock()
	// Writing is idempotent: the address is the content, so a second write of
	// the same bytes is the same object.
	b.store.objects[key] = bodyObject{tenantId: tenant, body: append([]byte{}, body...)}
	return nil
}

func (b Bodies) Get(ctx context.Context, scope sk.DataScope, hash sk.ContentHash) ([]byte, error) {
	key, err := BodyObjectKey(scope, hash)
	if err != nil {
		return nil, err
	}
	b.store.mu.Lock()
	defer b.store.mu.Unlock()
	found, ok := b.store.objects[key]
	if !ok {
		return nil, notFound("newsletter body")
	}
	if err := checkOwner(scope, found.tenantId); err != nil {
		return nil, err
	}
	return append([]byte{}, found.body...), nil
}

// ObjectsUnder lists the object keys under a prefix, in order: what an
// erasure or export lane reads to find a tenant's bodies. It is not a port.
func (s *Store) ObjectsUnder(prefix string) []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	var keys []string
	for key := range s.objects {
		if strings.HasPrefix(key, prefix) {
			keys = append(keys, key)
		}
	}
	sort.Strings(keys)
	return keys
}
