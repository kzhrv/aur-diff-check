package hookinstall

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	lua "github.com/yuin/gopher-lua"
)

func TestGeneratedPathsRoundTripThroughLua51(t *testing.T) {
	prefix := "/tmp/space ' quote \" and 中文\n9"
	opts := Options{Module: prefix + "/aur_diff_check.lua", Reviewer: prefix + "/aur-diff-review", KeyFile: prefix + "/key"}
	L := lua.NewState()
	defer L.Close()
	L.SetGlobal("dofile", L.NewFunction(func(state *lua.LState) int {
		if state.CheckString(1) != opts.Module {
			t.Fatal("module path changed")
		}
		module := state.NewTable()
		module.RawSetString("setup", state.NewFunction(func(state *lua.LState) int {
			fields := state.CheckTable(1)
			if fields.RawGetString("review_bin").String() != opts.Reviewer || fields.RawGetString("api_key_file").String() != opts.KeyFile {
				t.Fatal("path injection or mutation")
			}
			return 0
		}))
		state.Push(module)
		return 1
	}))
	if err := L.DoString(string(block(opts))); err != nil {
		t.Fatal(err)
	}
}
func TestInstallBeforeTopLevelReturnAndPreserveCRLF(t *testing.T) {
	opts := Options{Module: "/m", Reviewer: "/r", KeyFile: "/k"}
	for _, original := range []string{
		"yay.opt.debug=true\nreturn {}\n",
		"-- comment\r\nyay.opt.debug=true\r\nreturn {}\r\n",
		"return {}",
		"yay.opt.debug=true",
		"-- no newline",
		"",
	} {
		installed, changed, err := transform([]byte(original), opts, false)
		if err != nil || !changed {
			t.Fatalf("%q: %v", original, err)
		}
		if at := strings.Index(original, "return"); at >= 0 {
			if strings.Index(string(installed), Begin) > strings.LastIndex(string(installed), "return") {
				t.Fatal("hook placed after return")
			}
		}
		removed, changed, err := transform(installed, opts, true)
		if err != nil || !changed || string(removed) != original {
			t.Fatalf("roundtrip altered user configuration: %q -> %q (%v)", original, removed, err)
		}
		again, changed, err := transform(installed, opts, false)
		if err != nil || changed || !bytes.Equal(again, installed) {
			t.Fatal("repeat install changed block", err)
		}
	}
	for _, original := range []string{"yay.opt.debug=true; return {}", "returner(); return {}"} {
		if _, _, err := transform([]byte(original), opts, false); err == nil {
			t.Fatal("inline return should be handled conservatively")
		}
	}
}
func TestMarkerTextInsideLuaStringsIsNotAnOwnedBlock(t *testing.T) {
	opts := Options{Module: "/m", Reviewer: "/r", KeyFile: "/k"}
	original := "local example=[=[\n" + Begin + "\nnot our code\n" + End + "\n]=]\n"
	installed, _, err := transform([]byte(original), opts, false)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.HasPrefix(installed, []byte(original)) {
		t.Fatal("marker-looking user string replaced")
	}
	removed, _, err := transform(installed, opts, true)
	if err != nil || string(removed) != original {
		t.Fatal("marker-looking string was removed", err)
	}
}
func TestReplacementKeepsStatementsAfterManagedBlock(t *testing.T) {
	opts := fixture(t)
	original := append([]byte("yay.opt.debug=true\n\n"), block(opts)...)
	original = append(original, []byte("yay.opt.clean_after=false\n")...)
	changedOpts := opts
	changedOpts.KeyFile = filepath.Join(t.TempDir(), "other.key")
	updated, changed, err := transform(original, changedOpts, false)
	if err != nil || !changed {
		t.Fatal(err)
	}
	if !bytes.HasPrefix(updated, []byte("yay.opt.debug=true\n\n")) || !bytes.HasSuffix(updated, []byte("yay.opt.clean_after=false\n")) {
		t.Fatal("surrounding statements changed")
	}
}
func TestNewFileCreationCannotClobberConcurrentFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "init.lua")
	if err := os.WriteFile(path, []byte("-- concurrently created\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := replaceUnchanged(path, path, nil, nil, []byte("-- ours\n"), 0600); err == nil {
		t.Fatal("new writer overwrote concurrent file")
	}
	if string(contents(t, path)) != "-- concurrently created\n" {
		t.Fatal("lost concurrent file")
	}
}
