package cli

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestHookCLIExplicitInstallAndUninstall(t *testing.T) {
	home := t.TempDir()
	prefix := filepath.Join(home, "prefix")
	xdg := filepath.Join(home, "xdg")
	for _, path := range []string{filepath.Join(prefix, "bin/aur-diff-review"), filepath.Join(prefix, "share/aur-diff-check/aur_diff_check.lua")} {
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte("-- never executed"), 0700); err != nil {
			t.Fatal(err)
		}
	}
	getenv := func(name string) string {
		switch name {
		case "HOME":
			return home
		case "XDG_CONFIG_HOME":
			return xdg
		default:
			t.Fatal("unexpected environment read: " + name)
			return ""
		}
	}
	var out, stderr bytes.Buffer
	code := Hook([]string{"install", "--prefix", prefix}, &out, &stderr, getenv)
	if code != 0 || !strings.Contains(out.String(), "installed/updated") {
		t.Fatalf("install %d: %s", code, stderr.String())
	}
	path := filepath.Join(xdg, "yay/init.lua")
	original, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(original, []byte(filepath.Join(xdg, "aur-diff-check/openrouter.key"))) {
		t.Fatal("wrong XDG key-file path")
	}
	out.Reset()
	stderr.Reset()
	if code := Hook([]string{"install", "--prefix", prefix}, &out, &stderr, getenv); code != 0 || !strings.Contains(out.String(), "already installed") {
		t.Fatalf("repeat %d: %s", code, stderr.String())
	}
	out.Reset()
	stderr.Reset()
	if code := Hook([]string{"uninstall", "--prefix", prefix}, &out, &stderr, getenv); code != 0 || !strings.Contains(out.String(), "removed") {
		t.Fatalf("remove %d: %s", code, stderr.String())
	}
	data, err := os.ReadFile(path)
	if err != nil || len(data) != 0 {
		t.Fatal("hook still active", err)
	}
}
func TestHookCLIBadArgumentsDontTouchConfiguration(t *testing.T) {
	home := t.TempDir()
	getenv := func(name string) string {
		if name == "HOME" {
			return home
		}
		return ""
	}
	for _, args := range [][]string{nil, {"other"}, {"install", "--prefix", "relative"}, {"uninstall", "extra"}, {"install", "--unknown"}, {"uninstall", "--adopt-manual"}} {
		var out, stderr bytes.Buffer
		if code := Hook(args, &out, &stderr, getenv); code == 0 {
			t.Fatalf("accepted invalid args: %v", args)
		}
	}
	if _, err := os.Stat(filepath.Join(home, ".config/yay/init.lua")); !os.IsNotExist(err) {
		t.Fatal("invalid command created configuration")
	}
	var out bytes.Buffer
	if code := Hook([]string{"--help"}, &out, &out, getenv); code != 0 {
		t.Fatal("help failed")
	}
}
