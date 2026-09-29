package memtable

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"
)

// Budgets from ADR-0003 clause 7 and NFR-CAP-001. They are the platform's
// internal budgets, not the service maxima (400 KB items, 100 actions, 4 MB).
const (
	MaxItemBytes        = 256 * 1024
	MaxTransactActions  = 50
	MaxTransactionBytes = 2 * 1024 * 1024
)

// Attribute names the table itself adds to every item.
const (
	attrPK = "pk"
	attrSK = "sk"
)

// EstimateItemSize sizes an item the way DynamoDB documents attribute sizes,
// over the record's JSON encoding plus the key attributes the table adds:
//
//   - every attribute costs the UTF-8 length of its name;
//   - a string costs its UTF-8 length;
//   - a number costs one byte per two significant digits, plus one, at most 21;
//   - a boolean or null costs one byte;
//   - a list or map costs three bytes, plus one per element, plus its elements.
//
// An index key attribute is sized as a string attribute of the base item,
// because DynamoDB stores it there.
func EstimateItemSize(pk, sk string, indexKeys map[string]IndexKey, record []byte) (int, error) {
	size := len(attrPK) + len(pk) + len(attrSK) + len(sk)
	for name, key := range indexKeys {
		if key.PK != "" {
			size += len(name) + len("pk") + len(key.PK)
		}
		if key.SK != "" {
			size += len(name) + len("sk") + len(key.SK)
		}
	}
	dec := json.NewDecoder(bytes.NewReader(record))
	dec.UseNumber()
	var top map[string]any
	if err := dec.Decode(&top); err != nil {
		return 0, fmt.Errorf("a record must encode as a JSON object: %w", err)
	}
	for name, v := range top {
		size += len(name) + valueSize(v)
	}
	return size, nil
}

func valueSize(v any) int {
	switch t := v.(type) {
	case nil, bool:
		return 1
	case string:
		return len(t)
	case json.Number:
		return numberSize(string(t))
	case []any:
		n := 3 + len(t)
		for _, e := range t {
			n += valueSize(e)
		}
		return n
	case map[string]any:
		n := 3 + len(t)
		for name, e := range t {
			n += len(name) + valueSize(e)
		}
		return n
	}
	return 0
}

// numberSize is DynamoDB's documented number size: roughly one byte per two
// significant digits plus one, capped at 21.
func numberSize(raw string) int {
	digits := strings.TrimLeft(strings.Map(func(r rune) rune {
		if r >= '0' && r <= '9' {
			return r
		}
		return -1
	}, strings.SplitN(strings.ToLower(raw), "e", 2)[0]), "0")
	digits = strings.TrimRight(digits, "0")
	n := (len(digits)+1)/2 + 1
	if n > 21 {
		return 21
	}
	return n
}
