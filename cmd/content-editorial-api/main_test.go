package main

import (
	"encoding/hex"
	"testing"
)

// The composition root's fence. The local development principal source is off
// unless it is named exactly, and enabling it without a key is a startup
// failure rather than a process that starts open.

const validKeyHex = "0f1e2d3c4b5a69788796a5b4c3d2e1f00f1e2d3c4b5a69788796a5b4c3d2e1f0"

func withAdmission(t *testing.T) {
	t.Helper()
	t.Setenv("TENANT_ADMISSION_ENDPOINT", "https://tenant-admission.invalid/admission")
	t.Setenv("CONTENT_API_CELL_ID", "cell-01")
}

func TestLoadConfigRequiresTheCellThatCommitsAFact(t *testing.T) {
	t.Setenv("TENANT_ADMISSION_ENDPOINT", "https://tenant-admission.invalid/admission")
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
