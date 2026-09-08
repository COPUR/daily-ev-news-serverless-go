package events

import (
	"encoding/json"
	"errors"
	"flag"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Regenerate goldens with: go test ./contracts/events/ -run TestGolden -update
var update = flag.Bool("update", false, "rewrite golden files")

func sample() Envelope {
	return Envelope{
		EventId: "evt_0000000000000001", EventType: RawItemAccepted, SchemaVersion: SchemaVersion,
		Scope:     Scope{Kind: "tenant", TenantId: "tnt_01J8ZQ5X6M2N4P8R9S0T1V2W3X", TenantEpoch: 1},
		Authority: Authority{Context: "acquisition", Epoch: 1}, Routing: Routing{ProducerCellId: "cell-01"},
		AggregateType: "RawItemReceipt", AggregateId: "raw_0000000000000001", AggregateVersion: 1,
		OccurredAt: time.Date(2026, 9, 7, 12, 0, 0, 0, time.UTC), Producer: "acquisition",
		CorrelationId: "cor_0000000000000001", Causation: Causation{Kind: "command", Id: "cmd_0000000000000001"},
		IdempotencyKey: "raw_0000000000000001", DataClassification: "internal",
	}
}

func TestGoldenRawItemAccepted(t *testing.T) {
	payload := RawItemAcceptedV1{RawItemId: "raw_0000000000000001", RunId: "run_0000000000000001", SourcePolicyId: "src_0000000000000001",
		SourceItemId: "item-1", ContentHash: "sha256:" + strings.Repeat("0", 63) + "1", ObjectClass: "raw", FetchedAt: time.Date(2026, 9, 7, 11, 59, 0, 0, time.UTC)}
	data, err := Encode(sample(), payload)
	if err != nil {
		t.Fatal(err)
	}
	var pretty json.RawMessage = data
	indented, _ := json.MarshalIndent(pretty, "", "  ")
	golden := filepath.Join("testdata", "raw.item.accepted.v1.golden.json")
	if *update {
		if err := os.WriteFile(golden, append(indented, '\n'), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(golden)
	if err != nil {
		t.Fatal(err)
	}
	if strings.TrimSpace(string(want)) != string(indented) {
		t.Fatalf("golden mismatch; a contract change needs a new major version\n%s", indented)
	}
	env, err := Decode(data)
	if err != nil {
		t.Fatal(err)
	}
	decoded, err := DecodePayload[RawItemAcceptedV1](env)
	if err != nil || decoded != payload {
		t.Fatalf("round trip: %v %+v", err, decoded)
	}
}

func TestDecodeIsStrict(t *testing.T) {
	data, _ := Encode(sample(), AcquisitionRunCompletedV1{RunId: "run_1", SourcePolicyId: "src_1", PolicyVersion: 1, Outcome: "completed"})
	withUnknown := strings.Replace(string(data), `"eventId"`, `"extra":1,"eventId"`, 1)
	if _, err := Decode([]byte(withUnknown)); !errors.Is(err, ErrInvalidEnvelope) {
		t.Fatal("unknown envelope field must be rejected")
	}
	env, _ := Decode(data)
	env.Payload = json.RawMessage(`{"runId":"x","unknown":true}`)
	if _, err := DecodePayload[AcquisitionRunCompletedV1](env); !errors.Is(err, ErrInvalidEnvelope) {
		t.Fatal("unknown payload field must be rejected")
	}
	if _, err := Decode(make([]byte, MaxEnvelopeBytes+1)); !errors.Is(err, ErrInvalidEnvelope) {
		t.Fatal("oversized envelope must be rejected before decoding")
	}
	bad := sample()
	bad.Scope = Scope{Kind: "platform", TenantId: "tnt_01J8ZQ5X6M2N4P8R9S0T1V2W3X"}
	if _, err := Encode(bad, struct{}{}); !errors.Is(err, ErrInvalidEnvelope) {
		t.Fatal("platform scope with tenant id must be rejected")
	}
	bad.Scope = Scope{Kind: "global"}
	if _, err := Encode(bad, struct{}{}); !errors.Is(err, ErrInvalidEnvelope) {
		t.Fatal("sentinel scope must be rejected")
	}
}
