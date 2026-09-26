package cursor_test

import (
	"encoding/hex"
	"errors"
	"strings"
	"testing"

	"github.com/COPUR/daily-ev-news-serverless-go/internal/platform/cursor"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel/tenanttest"
)

const (
	currentVar  = "TEST_CURSOR_KEY"
	previousVar = "TEST_CURSOR_PREVIOUS_KEYS"
)

func env(values map[string]string) func(string) string {
	return func(name string) string { return values[name] }
}

func spec(id, label string) string { return id + ":" + hex.EncodeToString(material(label)) }

func TestLoadDevelopmentKeyRingReadsTheSigningAndPreviousKeys(t *testing.T) {
	r, err := cursor.LoadDevelopmentKeyRing(env(map[string]string{
		currentVar:  spec("k2", "two"),
		previousVar: " " + spec("k1", "one") + " , " + spec("k0", "zero"),
	}), currentVar, previousVar)
	if err != nil {
		t.Fatalf("LoadDevelopmentKeyRing: %v", err)
	}
	if ids := r.KeyIds(); strings.Join(ids, ",") != "k2,k1,k0" {
		t.Fatalf("ids = %v", ids)
	}

	// A cursor signed by the previous key, as the ring built from the old
	// configuration signed it, still opens.
	p := tenanttest.Paired(t)
	old := sealer(t, ring(t, fixedKey(t, "k1", "one")))
	sealed := mustSeal(t, old, p.A.Scope, drafts, inner)
	if _, err := sealer(t, r).Open(p.A.Scope, drafts, sealed); err != nil {
		t.Fatalf("the previous key did not verify: %v", err)
	}

	// No previous variable is fine.
	if _, err := cursor.LoadDevelopmentKeyRing(env(map[string]string{currentVar: spec("k1", "one")}), currentVar, ""); err != nil {
		t.Fatalf("without a previous variable: %v", err)
	}
}

// The development key source fails closed: no key is no ring, never a default.
func TestLoadDevelopmentKeyRingRefusesAMissingEmptyOrShortKey(t *testing.T) {
	short := "k1:" + hex.EncodeToString(material("one")[:cursor.MinKeyBytes-1])
	for name, tc := range map[string]struct {
		values map[string]string
		want   error
	}{
		"unset":                 {map[string]string{}, cursor.ErrKeyMissing},
		"empty":                 {map[string]string{currentVar: ""}, cursor.ErrKeyMissing},
		"blank":                 {map[string]string{currentVar: "   "}, cursor.ErrKeyMissing},
		"one byte short":        {map[string]string{currentVar: short}, cursor.ErrKeyInvalid},
		"no key id":             {map[string]string{currentVar: hex.EncodeToString(material("one"))}, cursor.ErrKeyInvalid},
		"not hex":               {map[string]string{currentVar: "k1:" + strings.Repeat("q", 64)}, cursor.ErrKeyInvalid},
		"a short previous key":  {map[string]string{currentVar: spec("k2", "two"), previousVar: short}, cursor.ErrKeyInvalid},
		"an empty previous key": {map[string]string{currentVar: spec("k2", "two"), previousVar: spec("k1", "one") + ",,"}, cursor.ErrKeyInvalid},
		"a repeated key id":     {map[string]string{currentVar: spec("k1", "two"), previousVar: spec("k1", "one")}, cursor.ErrKeyRingInvalid},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := cursor.LoadDevelopmentKeyRing(env(tc.values), currentVar, previousVar)
			if !errors.Is(err, tc.want) {
				t.Fatalf("got %v, want %v", err, tc.want)
			}
			for _, value := range tc.values {
				if strings.TrimSpace(value) != "" && strings.Contains(err.Error(), strings.TrimSpace(value)) {
					t.Fatalf("the error repeats the configured value")
				}
			}
		})
	}
	if _, err := cursor.LoadDevelopmentKeyRing(nil, currentVar, previousVar); !errors.Is(err, cursor.ErrKeyRingInvalid) {
		t.Errorf("no environment: %v", err)
	}
	if _, err := cursor.LoadDevelopmentKeyRing(env(nil), "", previousVar); !errors.Is(err, cursor.ErrKeyRingInvalid) {
		t.Errorf("no variable name: %v", err)
	}
}

// In a deployed runtime the development source refuses to run even with a
// well-formed key: a deployed function reads its keys from a secret store.
func TestLoadDevelopmentKeyRingRefusesToRunInADeployedRuntime(t *testing.T) {
	for _, marker := range []string{"AWS_LAMBDA_FUNCTION_NAME", "AWS_EXECUTION_ENV", "AWS_LAMBDA_RUNTIME_API"} {
		t.Run(marker, func(t *testing.T) {
			_, err := cursor.LoadDevelopmentKeyRing(env(map[string]string{
				currentVar: spec("k1", "one"),
				marker:     "content-editorial-api",
			}), currentVar, previousVar)
			if !errors.Is(err, cursor.ErrDeployedRuntime) {
				t.Fatalf("got %v, want the deployed-runtime refusal", err)
			}
		})
	}
}
