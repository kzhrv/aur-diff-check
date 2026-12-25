package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPrivateKeyFileAndNoEnvironmentExport(t *testing.T) {
	path := filepath.Join(t.TempDir(), "key")
	if err := os.WriteFile(path, []byte("private-key\n"), 0600); err != nil {
		t.Fatal(err)
	}
	key, err := APIKey(path, func(string) string { t.Fatal("environment fallback with explicit key file"); return "" })
	if err != nil || key != "private-key" {
		t.Fatalf("bad private file: %v", err)
	}
	if err := os.Chmod(path, 0644); err != nil {
		t.Fatal(err)
	}
	if _, err := APIKey(path, os.Getenv); err == nil || strings.Contains(err.Error(), "private-key") {
		t.Fatal("public key file accepted or secret exposed")
	}
	if _, err := APIKey("relative.key", os.Getenv); err == nil {
		t.Fatal("relative key path accepted")
	}
	if err := os.Chmod(path, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("first\nsecond"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := APIKey(path, os.Getenv); err == nil {
		t.Fatal("multiple keys accepted")
	}
}
