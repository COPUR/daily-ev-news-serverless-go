package memtable_test

import (
	"strings"
	"testing"

	"github.com/COPUR/daily-ev-news-serverless-go/internal/platform/memtable"
)

func TestEstimateItemSize(t *testing.T) {
	keys := len("pk") + len("P") + len("sk") + len("S")
	for name, tc := range map[string]struct {
		record string
		want   int
	}{
		"empty record":                       {`{}`, keys},
		"string":                             {`{"ab":"xyz"}`, keys + 2 + 3},
		"multibyte":                          {`{"t":"çay"}`, keys + 1 + 4},
		"bool and null":                      {`{"a":true,"b":null}`, keys + 1 + 1 + 1 + 1},
		"small number":                       {`{"n":7}`, keys + 1 + 2},
		"zero":                               {`{"n":0}`, keys + 1 + 1},
		"trailing zeros are not significant": {`{"n":1000000}`, keys + 1 + 2},
		"negative decimal":                   {`{"n":-12.345}`, keys + 1 + 4},
		"exponent":                           {`{"n":1.5e10}`, keys + 1 + 2},
		"number capped at 21":                {`{"n":` + strings.Repeat("9", 60) + `}`, keys + 1 + 21},
		"list":                               {`{"l":["a","bc"]}`, keys + 1 + 3 + 2 + 1 + 2},
		"map":                                {`{"m":{"k":"v"}}`, keys + 1 + 3 + 1 + 1 + 1},
	} {
		t.Run(name, func(t *testing.T) {
			got, err := memtable.EstimateItemSize("P", "S", nil, []byte(tc.record))
			if err != nil || got != tc.want {
				t.Fatalf("EstimateItemSize(%s) = %d, %v; want %d", tc.record, got, err, tc.want)
			}
		})
	}

	t.Run("index keys count as attributes of the base item", func(t *testing.T) {
		base, _ := memtable.EstimateItemSize("P", "S", nil, []byte(`{}`))
		got, err := memtable.EstimateItemSize("P", "S", map[string]memtable.IndexKey{"gsi1": {PK: "IP", SK: "IS"}}, []byte(`{}`))
		if err != nil || got != base+len("gsi1pk")+2+len("gsi1sk")+2 {
			t.Fatalf("got %d, %v", got, err)
		}
	})

	t.Run("a record that is not an object is refused", func(t *testing.T) {
		if _, err := memtable.EstimateItemSize("P", "S", nil, []byte(`[1]`)); err == nil {
			t.Fatal("a JSON array was sized as an item")
		}
	})
}
