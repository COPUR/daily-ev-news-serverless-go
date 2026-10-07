package outbound

import (
	"sort"
	"strings"
)

// ItemKeys is one base-table item as a test sees it: what it is, and every
// key it is filed under. It exists only in tests, so the store exposes no
// unscoped read to the code that ships.
type ItemKeys struct {
	Kind        string `json:"kind"`
	PK          string `json:"pk"`
	SK          string `json:"sk"`
	InventoryPK string `json:"invPk,omitempty"`
	InventorySK string `json:"invSk,omitempty"`
	IndexPK     string `json:"gsi1pk,omitempty"`
	IndexSK     string `json:"gsi1sk,omitempty"`
	OpsPK       string `json:"opspk,omitempty"`
	OpsSK       string `json:"opssk,omitempty"`
}

func kindOf(it item) string {
	switch {
	case it.run != nil:
		return "run"
	case it.cluster != nil:
		return "cluster"
	case it.reservation != nil:
		return "reservation"
	case it.proposal != nil:
		return "proposal"
	case it.pointer != nil:
		return "pointer"
	case it.candidate != nil:
		return "candidate"
	case it.outbox != nil:
		return "outbox"
	case it.claim != nil:
		return "claim"
	default:
		return "unknown"
	}
}

// ItemsUnder returns every base-table item whose partition key starts with
// prefix, in key order, reading the table directly rather than through any
// index. It is the independent answer an inventory read is checked against.
func (s *Store) ItemsUnder(prefix string) []ItemKeys {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]ItemKeys, 0)
	for _, it := range s.items {
		if !strings.HasPrefix(it.pk, prefix) {
			continue
		}
		out = append(out, ItemKeys{
			Kind: kindOf(it), PK: it.pk, SK: it.sk,
			InventoryPK: it.invPK, InventorySK: it.invSK, IndexPK: it.idxPK, IndexSK: it.idxSK,
			OpsPK: it.opsPK, OpsSK: it.opsSK,
		})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].PK != out[j].PK {
			return out[i].PK < out[j].PK
		}
		return out[i].SK < out[j].SK
	})
	return out
}

// ClaimsUnder returns every inbox claim record whose partition key starts
// with prefix, in key order, read from the table directly.
func (s *Store) ClaimsUnder(prefix string) []InboxClaimRecord {
	s.mu.Lock()
	defer s.mu.Unlock()
	keys := make([]string, 0)
	for key, it := range s.items {
		if it.claim != nil && strings.HasPrefix(it.pk, prefix) {
			keys = append(keys, key)
		}
	}
	sort.Strings(keys)
	out := make([]InboxClaimRecord, 0, len(keys))
	for _, key := range keys {
		out = append(out, *s.items[key].claim)
	}
	return out
}
