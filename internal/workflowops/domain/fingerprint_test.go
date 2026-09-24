package domain_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/COPUR/daily-ev-news-serverless-go/internal/workflowops/domain"
)

// The fingerprint is a pure function of the intent: the same request always
// renders the same value, and each field the caller chooses changes it.
func TestAStartFingerprintIsAFunctionOfTheIntent(t *testing.T) {
	named := runId(t)
	other, err := domain.ParseRunId("run_9c4d6f8g2h3j5k7m1n2p4q")
	if err != nil {
		t.Fatal(err)
	}
	none := domain.StartRunFingerprint(domain.RunId{})
	if none != domain.StartRunFingerprint(domain.RunId{}) {
		t.Error("the same request rendered two fingerprints")
	}
	if !strings.HasPrefix(none.String(), "sha256:") || len(none.String()) != len("sha256:")+64 {
		t.Errorf("a fingerprint renders as %q", none)
	}
	distinct := map[domain.RequestFingerprint]string{}
	for name, fp := range map[string]domain.RequestFingerprint{
		"no run id":    none,
		"named run":    domain.StartRunFingerprint(named),
		"another name": domain.StartRunFingerprint(other),
	} {
		if prior, seen := distinct[fp]; seen {
			t.Errorf("%s and %s share a fingerprint", prior, name)
		}
		distinct[fp] = name
	}
	// Pinned: a change to the canonical rendering changes every stored
	// fingerprint, so it must be a new scheme name, not an edit.
	if got, want := none.String(), "sha256:"+pinnedNoRunId; got != want {
		t.Errorf("the no-run-id fingerprint is %s, want %s", got, want)
	}
}

// pinnedNoRunId is SHA-256 of "intent=24:workflowops.start-run.v1\nrunId=0:\n".
const pinnedNoRunId = "a13b2301431c80f28dc43e84c966fbd74087795ad94761974612bdf392737f5c"

// Replaying the same intent passes; a different one, or one that cannot be
// checked, is refused with the stable mismatch code.
func TestReplaysAcceptsTheSameIntentOnly(t *testing.T) {
	first := domain.StartRunFingerprint(domain.RunId{})
	if err := domain.StartRunFingerprint(domain.RunId{}).Replays(first); err != nil {
		t.Errorf("the same intent was refused: %v", err)
	}
	for name, pair := range map[string][2]domain.RequestFingerprint{
		"a different intent":     {domain.StartRunFingerprint(runId(t)), first},
		"nothing stored":         {first, {}},
		"nothing presented":      {{}, first},
		"nothing on either side": {{}, {}},
	} {
		if err := pair[0].Replays(pair[1]); !errors.Is(err, domain.ErrIdempotencyMismatch) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestARequestFingerprintParsesOnlyItsOwnRendering(t *testing.T) {
	fp := domain.StartRunFingerprint(runId(t))
	back, err := domain.ParseRequestFingerprint(fp.String())
	if err != nil || back != fp {
		t.Fatalf("a rendered fingerprint did not parse back: %v", err)
	}
	for _, bad := range []string{
		"",
		strings.TrimPrefix(fp.String(), "sha256:"),
		"md5:" + strings.TrimPrefix(fp.String(), "sha256:"),
		fp.String()[:len(fp.String())-1],
		strings.ToUpper(fp.String()),
		"sha256:" + strings.Repeat("g", 64),
	} {
		if _, err := domain.ParseRequestFingerprint(bad); !errors.Is(err, domain.ErrInvalidId) {
			t.Errorf("%q parsed: %v", bad, err)
		}
	}
}
