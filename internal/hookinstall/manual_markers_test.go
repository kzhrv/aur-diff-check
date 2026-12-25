package hookinstall

import (
	"os"
	"testing"
)

func TestManuallyWrappedBlockPreservesUserLineBoundaries(t *testing.T) {
	opts := Options{Module: "/m", Reviewer: "/r", KeyFile: "/k"}
	prefix := "yay.opt.debug=true\n"
	suffix := "yay.opt.clean_after=false\n"
	original := []byte(prefix + Begin + "\n-- manual integration\n" + End + "\n" + suffix)
	removed, changed, err := transform(original, opts, true)
	if err != nil || !changed || string(removed) != prefix+suffix {
		t.Fatalf("removed user newline: %q (%v)", removed, err)
	}
	installed, _, err := transform(original, opts, false)
	if err != nil {
		t.Fatal(err)
	}
	removed, _, err = transform(installed, opts, true)
	if err != nil || string(removed) != prefix+suffix {
		t.Fatalf("updated block removed user newline: %q (%v)", removed, err)
	}
}

func TestAtomicWriterRefusesConcurrentPermissionChanges(t *testing.T) {
	opts := fixture(t)
	path := config(t, opts, "-- original\n", 0644)
	original, info, err := readCurrent(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, 0600); err != nil {
		t.Fatal(err)
	}
	if err := replaceUnchanged(path, path, original, info, []byte("-- ours\n"), 0644); err == nil {
		t.Fatal("concurrent permission change overwritten")
	}
	current, err := os.Stat(path)
	if err != nil || current.Mode().Perm() != 0600 {
		t.Fatal("user permissions lost")
	}
}
