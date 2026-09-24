package outbound

import (
	"bytes"
	"encoding/json"
	"flag"
	"os"
	"path/filepath"
	"testing"
	"time"

	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel/tenanttest"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/workflowops/domain"
)

// Regenerate the golden files with:
//
//	go test ./internal/workflowops/adapters/outbound/ -run TestGolden -update
//
// A golden change without a recordSchema change is a defect: the stored shape
// is a contract with everything that has already been written.
var update = flag.Bool("update", false, "rewrite the golden files")

const (
	goldenRunId = "run_2m9q4x7k3b8vn5htgpr61z"
	// goldenKey carries a '#', which no key segment may: the golden pins that
	// it reaches the partition key base64url-encoded and the item verbatim.
	goldenKey = "nightly#2026-09-12"
)

// buildRun is a deterministic run that has moved: accepted, begun, one stage
// completed, so its attempts map and version are not their zero values.
func buildRun(t *testing.T, scope sk.DataScope) *domain.PipelineRun {
	t.Helper()
	at := time.Date(2026, 9, 12, 8, 0, 0, 0, time.UTC)
	id, err := domain.ParseRunId(goldenRunId)
	if err != nil {
		t.Fatal(err)
	}
	key, err := domain.ParseIdempotencyKey(goldenKey)
	if err != nil {
		t.Fatal(err)
	}
	run, _, err := domain.AcceptRun(scope, id, key, at)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := run.Begin(at.Add(time.Second)); err != nil {
		t.Fatal(err)
	}
	if _, err := run.CompleteStage(at.Add(2 * time.Second)); err != nil {
		t.Fatal(err)
	}
	return run
}

func TestGoldenRunRecord(t *testing.T) {
	p := tenanttest.Paired(t)
	rec, err := toRunRecord(p.A.Scope, buildRun(t, p.A.Scope))
	if err != nil {
		t.Fatalf("toRunRecord: %v", err)
	}
	assertGolden(t, "run_record.golden.json", rec)

	// The record reads back to the run it was written from.
	back, err := fromRunRecord(p.A.Scope, rec)
	if err != nil {
		t.Fatalf("fromRunRecord: %v", err)
	}
	if back.Id().String() != goldenRunId || back.Key().String() != goldenKey || back.Version() != rec.Version {
		t.Errorf("the run read back as %s %s v%d", back.Id(), back.Key(), back.Version())
	}
}

func TestGoldenIdempotencyRecord(t *testing.T) {
	p := tenanttest.Paired(t)
	run := buildRun(t, p.A.Scope)
	fingerprint := domain.StartRunFingerprint(domain.RunId{})
	rec, err := toClaimRecord(p.A.Scope, run, fingerprint)
	if err != nil {
		t.Fatalf("toClaimRecord: %v", err)
	}
	if rec.ExpiresAt != nil {
		t.Error("the TTL attribute is set, but no retention for an idempotency claim is recorded on the table row")
	}
	assertGolden(t, "idempotency_record.golden.json", rec)

	id, back, err := fromClaimRecord(p.A.Scope, run.Key(), rec)
	if err != nil {
		t.Fatalf("fromClaimRecord: %v", err)
	}
	if id != run.Id() || back != fingerprint {
		t.Errorf("the claim read back as %s %s", id, back)
	}
}

func assertGolden(t *testing.T, name string, value any) {
	t.Helper()
	got, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	got = append(got, '\n')
	path := filepath.Join("testdata", name)
	if *update {
		if err := os.MkdirAll("testdata", 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, got, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read golden %s (run with -update to create it): %v", path, err)
	}
	if !bytes.Equal(got, want) {
		t.Errorf("%s differs from its golden file.\ngot:\n%s\nwant:\n%s", name, got, want)
	}
}
