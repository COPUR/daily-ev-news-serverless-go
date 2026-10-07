package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"testing"

	"github.com/COPUR/daily-ev-news-serverless-go/internal/platform/cursor"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel/tenanttest"
)

// testCursorKeys is a fixed page-cursor key ring for the stage tests. The
// material is derived at run time, so no key material is written here.
func testCursorKeys(t testing.TB) cursor.KeyRing {
	t.Helper()
	sum := sha256.Sum256([]byte("localconsole cursor fixture"))
	key, err := cursor.NewKey("test", sum[:])
	if err != nil {
		t.Fatal(err)
	}
	ring, err := cursor.NewStaticKeyRing(key)
	if err != nil {
		t.Fatal(err)
	}
	return ring
}

// Unset, the console generates a per-process cursor key it never writes down;
// set, the variable is read strictly and a short key is refused, never
// replaced by a generated one.
func TestLoadConfigGeneratesACursorKeyOrReadsTheNamedOneStrictly(t *testing.T) {
	cfg, err := loadConfig(env(map[string]string{"CONSOLE_TENANTS": tenanttest.TenantARaw}))
	if err != nil {
		t.Fatal(err)
	}
	if ids := cfg.cursorKeys.KeyIds(); len(ids) != 1 || ids[0] != consoleGeneratedCursorKeyId {
		t.Fatalf("generated cursor key ids = %v", ids)
	}

	named := "k1:" + hex.EncodeToString(bytes.Repeat([]byte{0x4c}, 32))
	cfg, err = loadConfig(env(map[string]string{"CONSOLE_TENANTS": tenanttest.TenantARaw, consoleCursorKeyVariable: named}))
	if err != nil {
		t.Fatal(err)
	}
	if ids := cfg.cursorKeys.KeyIds(); len(ids) != 1 || ids[0] != "k1" {
		t.Fatalf("named cursor key ids = %v", ids)
	}

	short := "k1:" + hex.EncodeToString(bytes.Repeat([]byte{0x4c}, 31))
	if _, err := loadConfig(env(map[string]string{"CONSOLE_TENANTS": tenanttest.TenantARaw, consoleCursorKeyVariable: short})); !errors.Is(err, cursor.ErrKeyInvalid) {
		t.Fatalf("a short cursor key: %v", err)
	}
	// Previous keys without a signing key are a half-configured rotation.
	if _, err := loadConfig(env(map[string]string{"CONSOLE_TENANTS": tenanttest.TenantARaw, consoleCursorPreviousKeyVariable: named})); !errors.Is(err, cursor.ErrKeyMissing) {
		t.Fatalf("previous keys without a signing key: %v", err)
	}
}
