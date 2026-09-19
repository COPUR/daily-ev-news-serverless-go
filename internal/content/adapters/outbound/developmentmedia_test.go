package outbound_test

import (
	"context"
	"errors"
	"testing"

	"github.com/COPUR/daily-ev-news-serverless-go/internal/content/adapters/outbound"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/content/domain"
	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel/tenanttest"
)

const (
	devCoverA = coverRaw
	devCoverB = "mca_9m9q4x7k3b8vn5htgpr61z"
)

func devCover(t *testing.T, raw string) domain.MediaCorrelationId {
	t.Helper()
	cover, err := domain.ParseMediaCorrelationId(raw)
	if err != nil {
		t.Fatalf("cover %q: %v", raw, err)
	}
	return cover
}

func TestDevelopmentMediaGatewayAnswersOnlyForItsAllowlist(t *testing.T) {
	pair := tenanttest.Paired(t)
	gw, err := outbound.NewDevelopmentMediaGateway(devCoverA)
	if err != nil {
		t.Fatalf("NewDevelopmentMediaGateway: %v", err)
	}

	validated, err := gw.IsCoverAssetValidated(context.Background(), pair.A.Scope, devCover(t, devCoverA))
	if err != nil || !validated {
		t.Fatalf("allowlisted cover: validated=%v err=%v", validated, err)
	}

	validated, err = gw.IsCoverAssetValidated(context.Background(), pair.A.Scope, devCover(t, devCoverB))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if validated {
		t.Fatal("a cover outside the allowlist was reported as validated")
	}

	if validated, _ := gw.IsCoverAssetValidated(context.Background(), pair.A.Scope, domain.MediaCorrelationId{}); validated {
		t.Fatal("the zero correlation was reported as validated")
	}
}

func TestDevelopmentMediaGatewayRefusesAnUnusableWiring(t *testing.T) {
	tests := []struct {
		name   string
		covers []string
	}{
		{"no covers at all", nil},
		{"only empty strings", []string{"", "   "}},
		{"a malformed correlation", []string{"not-a-correlation"}},
		{"a correlation with the wrong prefix", []string{"art_7k3b8vn5htgpr61z2m9q4x"}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := outbound.NewDevelopmentMediaGateway(tc.covers...); err == nil {
				t.Fatal("an unusable gateway was accepted")
			}
		})
	}
}

func TestParseDevelopmentCoverAssetsSplitsAndTrims(t *testing.T) {
	got := outbound.ParseDevelopmentCoverAssets("  " + devCoverA + " , ," + devCoverB + ",")
	if len(got) != 2 || got[0] != devCoverA || got[1] != devCoverB {
		t.Fatalf("got %q, want the two covers", got)
	}
	if len(outbound.ParseDevelopmentCoverAssets("  , ,")) != 0 {
		t.Fatal("a value naming nothing produced a cover")
	}
}

// TestTenantIsolationTheDevelopmentMediaGatewayStillRequiresAScope proves the
// stand-in does not relax the port's contract. It deliberately answers the same
// for every admitted tenant — it cannot know what a tenant uploaded — but a
// caller that names no usable scope is still refused, so the scope argument
// stays load-bearing and the real adapter can be dropped in without any caller
// changing.
func TestTenantIsolationTheDevelopmentMediaGatewayStillRequiresAScope(t *testing.T) {
	pair := tenanttest.Paired(t)
	gw, err := outbound.NewDevelopmentMediaGateway(devCoverA)
	if err != nil {
		t.Fatalf("NewDevelopmentMediaGateway: %v", err)
	}
	cover := devCover(t, devCoverA)

	if _, err := gw.IsCoverAssetValidated(context.Background(), sk.DataScope{}, cover); !errors.Is(err, outbound.ErrUnscoped) {
		t.Fatalf("the zero scope was accepted: err=%v", err)
	}

	// Both admitted tenants get the same answer, which is the recorded
	// development-only difference from Media rather than an accident.
	for _, who := range []sk.DataScope{pair.A.Scope, pair.B.Scope} {
		validated, err := gw.IsCoverAssetValidated(context.Background(), who, cover)
		if err != nil || !validated {
			t.Fatalf("scope %s: validated=%v err=%v", who, validated, err)
		}
	}
}
