package main

import (
	"bytes"
	"encoding/hex"
	"errors"
	"testing"

	"github.com/COPUR/daily-ev-news-serverless-go/internal/platform/cursor"
)

// The composition root's fence. The local development principal source is off
// unless it is named exactly, and enabling it without a key is a startup
// failure rather than a process that starts open.

const validKeyHex = "0f1e2d3c4b5a69788796a5b4c3d2e1f00f1e2d3c4b5a69788796a5b4c3d2e1f0"

// cursorKeySpec is a fixed test cursor key, built at run time so no key
// material is written in this file.
func cursorKeySpec(id string, fill byte, n int) string {
	return id + ":" + hex.EncodeToString(bytes.Repeat([]byte{fill}, n))
}

func withAdmission(t *testing.T) {
	t.Helper()
	t.Setenv("TENANT_ADMISSION_ENDPOINT", "https://tenant-admission.invalid/admission")
	t.Setenv("CONTENT_API_CELL_ID", "cell-01")
	t.Setenv(cursorKeyVariable, cursorKeySpec("k1", 0x5a, 32))
}

func TestLoadConfigRequiresTheCellThatCommitsAFact(t *testing.T) {
	t.Setenv("TENANT_ADMISSION_ENDPOINT", "https://tenant-admission.invalid/admission")
	t.Setenv(cursorKeyVariable, cursorKeySpec("k1", 0x5a, 32))
	for _, bad := range []string{"", "cell#01", "cell 01"} {
		t.Setenv("CONTENT_API_CELL_ID", bad)
		if _, err := loadConfig(); err == nil {
			t.Errorf("CONTENT_API_CELL_ID %q was accepted", bad)
		}
	}
	t.Setenv("CONTENT_API_CELL_ID", "cell-01")
	cfg, err := loadConfig()
	if err != nil {
		t.Fatalf("loadConfig: %v", err)
	}
	if cfg.cell.String() != "cell-01" {
		t.Fatalf("the configured cell is %q", cfg.cell)
	}
}

func TestLoadConfigLeavesTheLocalPrincipalSourceOffByDefault(t *testing.T) {
	withAdmission(t)

	cfg, err := loadConfig()
	if err != nil {
		t.Fatalf("loadConfig: %v", err)
	}
	if cfg.localPrincipal {
		t.Fatal("the local development principal source was on without being asked for")
	}
	if cfg.localPrincipalKey != nil {
		t.Fatal("a signing key was held without the source being enabled")
	}
}

func TestLoadConfigEnablesTheLocalPrincipalSourceOnlyForTheExactSpelling(t *testing.T) {
	tests := []struct {
		name    string
		value   string
		enabled bool
		fails   bool
	}{
		{"the exact spelling", "enabled", true, false},
		{"unset", "", false, false},
		{"one", "1", false, true},
		{"true", "true", false, true},
		{"yes", "yes", false, true},
		{"on", "on", false, true},
		{"the wrong case", "ENABLED", false, true},
		{"trailing space", "enabled ", false, true},
		{"disabled", "disabled", false, true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			withAdmission(t)
			if tc.value != "" {
				t.Setenv("CONTENT_API_LOCAL_PRINCIPAL", tc.value)
			}
			t.Setenv("CONTENT_API_LOCAL_PRINCIPAL_KEY", validKeyHex)

			cfg, err := loadConfig()
			if tc.fails {
				if err == nil {
					t.Fatalf("%q was accepted; anything but the exact spelling must be refused", tc.value)
				}
				return
			}
			if err != nil {
				t.Fatalf("loadConfig: %v", err)
			}
			if cfg.localPrincipal != tc.enabled {
				t.Fatalf("localPrincipal = %v, want %v", cfg.localPrincipal, tc.enabled)
			}
		})
	}
}

func TestLoadConfigRefusesToEnableTheLocalPrincipalSourceWithoutAUsableKey(t *testing.T) {
	tests := []struct {
		name string
		key  string
	}{
		{"no key at all", ""},
		{"not hex", "not-a-hex-key-not-a-hex-key-not-a-hex-key"},
		{"one byte short", hex.EncodeToString(make([]byte, 31))},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			withAdmission(t)
			t.Setenv("CONTENT_API_LOCAL_PRINCIPAL", "enabled")
			if tc.key != "" {
				t.Setenv("CONTENT_API_LOCAL_PRINCIPAL_KEY", tc.key)
			}
			if _, err := loadConfig(); err == nil {
				t.Fatal("the source was enabled without a usable signing key")
			}
		})
	}
}

// A deployed runtime is not where this source may run. The marker check is a
// tripwire rather than the fence, but a tripwire that never fires is not one.
func TestLoadConfigRefusesTheLocalPrincipalSourceInADeployedRuntime(t *testing.T) {
	for _, marker := range deployedRuntimeMarkers {
		t.Run(marker, func(t *testing.T) {
			withAdmission(t)
			t.Setenv("CONTENT_API_LOCAL_PRINCIPAL", "enabled")
			t.Setenv("CONTENT_API_LOCAL_PRINCIPAL_KEY", validKeyHex)
			t.Setenv(marker, "content-editorial-api")

			if _, err := loadConfig(); err == nil {
				t.Fatalf("the local principal source started with %s set", marker)
			}
		})
	}
}

// The admission endpoint stays required whether or not the local source is on:
// establishing a subject locally is not a licence to skip Tenant Management.
func TestLoadConfigStillRequiresAdmissionWhenTheLocalPrincipalSourceIsOn(t *testing.T) {
	t.Setenv("CONTENT_API_LOCAL_PRINCIPAL", "enabled")
	t.Setenv("CONTENT_API_LOCAL_PRINCIPAL_KEY", validKeyHex)

	if _, err := loadConfig(); err == nil {
		t.Fatal("the deployable started with a local principal source and no admission endpoint")
	}
}

// The development cover-asset allowlist. Media and Documents does not exist, so
// without this nothing validates a cover and approval is unreachable; with it,
// only what the operator names is validated.

func TestLoadConfigLeavesTheCoverAssetAllowlistEmptyByDefault(t *testing.T) {
	withAdmission(t)

	cfg, err := loadConfig()
	if err != nil {
		t.Fatalf("loadConfig: %v", err)
	}
	if len(cfg.localCoverAssets) != 0 {
		t.Fatalf("cover assets = %q, want none", cfg.localCoverAssets)
	}
}

func TestLoadConfigReadsTheCoverAssetAllowlist(t *testing.T) {
	withAdmission(t)
	t.Setenv("CONTENT_API_LOCAL_COVER_ASSETS", " mca_7k3b8vn5htgpr61z2m9q4x , mca_9m9q4x7k3b8vn5htgpr61z ")

	cfg, err := loadConfig()
	if err != nil {
		t.Fatalf("loadConfig: %v", err)
	}
	if len(cfg.localCoverAssets) != 2 {
		t.Fatalf("cover assets = %q, want two", cfg.localCoverAssets)
	}
}

func TestLoadConfigRefusesACoverAssetAllowlistThatNamesNothing(t *testing.T) {
	withAdmission(t)
	t.Setenv("CONTENT_API_LOCAL_COVER_ASSETS", " , , ")

	if _, err := loadConfig(); err == nil {
		t.Fatal("an allowlist naming no cover asset was accepted")
	}
}

// The deployed-runtime guard covers every development-only mechanism, not just
// the principal source.
func TestLoadConfigRefusesTheCoverAssetAllowlistInADeployedRuntime(t *testing.T) {
	for _, marker := range deployedRuntimeMarkers {
		t.Run(marker, func(t *testing.T) {
			withAdmission(t)
			t.Setenv("CONTENT_API_LOCAL_COVER_ASSETS", "mca_7k3b8vn5htgpr61z2m9q4x")
			t.Setenv(marker, "content-editorial-api")

			if _, err := loadConfig(); err == nil {
				t.Fatalf("the cover-asset allowlist was accepted with %s set", marker)
			}
		})
	}
}

// The page-cursor keys (NFR-CAP-009, DKP-17). There is no default key: a
// process without one does not start, and one with a short or malformed key
// does not either.

func TestLoadConfigReadsTheCursorKeysAndTheirRotation(t *testing.T) {
	withAdmission(t)
	t.Setenv(cursorKeyVariable, cursorKeySpec("k2", 0x5b, 32))
	t.Setenv(cursorPreviousKeyVariable, cursorKeySpec("k1", 0x5a, 32))

	cfg, err := loadConfig()
	if err != nil {
		t.Fatalf("loadConfig: %v", err)
	}
	if ids := cfg.cursorKeys.KeyIds(); len(ids) != 2 || ids[0] != "k2" || ids[1] != "k1" {
		t.Fatalf("cursor key ids = %v, want the signing key k2 then the previous key k1", ids)
	}
}

func TestLoadConfigFailsClosedWithoutAUsableCursorKey(t *testing.T) {
	tests := []struct {
		name  string
		value string
		want  error
	}{
		{"unset", "", cursor.ErrKeyMissing},
		{"blank", "   ", cursor.ErrKeyMissing},
		{"one byte short", cursorKeySpec("k1", 0x5a, 31), cursor.ErrKeyInvalid},
		{"no key id", hex.EncodeToString(bytes.Repeat([]byte{0x5a}, 32)), cursor.ErrKeyInvalid},
		{"not hex", "k1:" + string(bytes.Repeat([]byte{'q'}, 64)), cursor.ErrKeyInvalid},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			withAdmission(t)
			t.Setenv(cursorKeyVariable, tc.value)
			if _, err := loadConfig(); !errors.Is(err, tc.want) {
				t.Fatalf("loadConfig = %v, want %v", err, tc.want)
			}
		})
	}
}

// In a deployed runtime the environment is not a key source. The only key
// source this repository has is the development one, so the deployable
// refuses to start there until a secret-store key ring exists, even with a
// well-formed key and no other development mechanism enabled.
func TestLoadConfigRefusesTheEnvironmentCursorKeyInADeployedRuntime(t *testing.T) {
	for _, marker := range deployedRuntimeMarkers {
		t.Run(marker, func(t *testing.T) {
			withAdmission(t)
			t.Setenv(marker, "content-editorial-api")
			if _, err := loadConfig(); !errors.Is(err, cursor.ErrDeployedRuntime) {
				t.Fatalf("loadConfig with %s set = %v, want the deployed-runtime refusal", marker, err)
			}
		})
	}
}
