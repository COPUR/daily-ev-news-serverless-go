package events

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Golden files under testdata/ are regenerated explicitly with:
//
//	go test ./contracts/events/ -run TestGolden -update
//
// Running the test without -update never writes golden files.
func dedupSampleEnvelope() Envelope {
	return Envelope{
		EventId:            "evt_0000000000000001",
		EventType:          DedupRunCompleted,
		SchemaVersion:      SchemaVersion,
		Scope:              Scope{Kind: "tenant", TenantId: "tnt_01JBQZ3F7K29QD8M4XZ6B1VN5H", TenantEpoch: 1},
		Authority:          Authority{Context: "dedup", Epoch: 1},
		Routing:            Routing{ProducerCellId: "cell-01"},
		AggregateType:      "DedupRun",
		AggregateId:        "drn_4k7m2q9x3b8vn5htgpr61z",
		AggregateVersion:   3,
		OccurredAt:         time.Date(2026, 9, 7, 12, 2, 0, 0, time.UTC),
		Producer:           "dedup",
		IdempotencyKey:     "drn_4k7m2q9x3b8vn5htgpr61z",
		DataClassification: "internal",
	}
}

func TestGoldenDedupRunCompleted(t *testing.T) {
	cases := []struct {
		name           string
		file           string
		payload        DedupRunCompletedV1
		mustContain    []string
		mustNotContain []string
	}{
		{
			name: "completed",
			file: "dedup.run.completed.v1.completed.golden.json",
			payload: DedupRunCompletedV1{
				RunId:          "drn_4k7m2q9x3b8vn5htgpr61z",
				ThresholdBits:  3,
				CandidateCount: 2,
				ClusterCount:   1,
				DuplicateCount: 1,
				Outcome:        "COMPLETED",
			},
			mustContain:    []string{`"outcome": "COMPLETED"`, `"clusterCount": 1`, `"duplicateCount": 1`},
			mustNotContain: []string{`"terminalReason"`},
		},
		{
			name: "failed",
			file: "dedup.run.completed.v1.failed.golden.json",
			payload: DedupRunCompletedV1{
				RunId:          "drn_4k7m2q9x3b8vn5htgpr61z",
				ThresholdBits:  5,
				CandidateCount: 3,
				ClusterCount:   0,
				DuplicateCount: 0,
				Outcome:        "FAILED",
				TerminalReason: "COMPARE_FAILED",
			},
			mustContain: []string{`"outcome": "FAILED"`, `"clusterCount": 0`, `"duplicateCount": 0`, `"terminalReason": "COMPARE_FAILED"`},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			data, err := Encode(dedupSampleEnvelope(), tc.payload)
			if err != nil {
				t.Fatal(err)
			}
			var pretty json.RawMessage = data
			indented, err := json.MarshalIndent(pretty, "", "  ")
			if err != nil {
				t.Fatal(err)
			}
			got := append(indented, '\n')
			golden := filepath.Join("testdata", tc.file)
			if *update {
				if err := os.WriteFile(golden, got, 0o644); err != nil {
					t.Fatal(err)
				}
			}
			want, err := os.ReadFile(golden)
			if err != nil {
				t.Fatal(err)
			}
			if string(want) != string(got) {
				t.Fatalf("golden mismatch; a contract change needs a new major version\n--- want ---\n%s--- got ---\n%s", want, got)
			}
			text := string(got)
			for _, sub := range tc.mustContain {
				if !strings.Contains(text, sub) {
					t.Errorf("serialized golden missing %s\n%s", sub, text)
				}
			}
			for _, sub := range tc.mustNotContain {
				if strings.Contains(text, sub) {
					t.Errorf("serialized golden unexpectedly contains %s\n%s", sub, text)
				}
			}
			env, err := Decode(data)
			if err != nil {
				t.Fatal(err)
			}
			decoded, err := DecodePayload[DedupRunCompletedV1](env)
			if err != nil || decoded != tc.payload {
				t.Fatalf("round trip: %v %+v", err, decoded)
			}
		})
	}
}
