package check

import (
	"os"
	"strings"
	"testing"
)

func TestReadOneNetDiff(t *testing.T) {
	for _, name := range []string{"benign.diff", "validator-reconstruction.diff"} {
		data, err := os.ReadFile("../../testdata/" + name)
		if err != nil {
			t.Fatal(err)
		}
		got, err := ReadDiff(strings.NewReader(string(data)), DefaultMaxBytes)
		if err != nil || string(got) != string(data) {
			t.Fatalf("%s: %v", name, err)
		}
	}
	for name, data := range map[string]string{
		"mode":       "diff --git a/helper b/helper\nold mode 100644\nnew mode 100755\n",
		"no newline": "--- a/PKGBUILD\n+++ b/PKGBUILD\n@@ -1 +1 @@\n-old\n\\ No newline at end of file\n+new\n\\ No newline at end of file\n",
		"delete":     "diff --git a/helper b/helper\ndeleted file mode 100644\n--- a/helper\n+++ /dev/null\n@@ -1 +0,0 @@\n-old\n",
	} {
		t.Run(name, func(t *testing.T) {
			if err := ValidateDiff([]byte(data)); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestRejectInvalidOrMultipleCommitHistory(t *testing.T) {
	valid := string(fixture(t))
	for name, data := range map[string]string{
		"empty": "", "prose": "please review this",
		"truncated":      strings.TrimSuffix(valid, "+pkgver=1.1\n"),
		"too many lines": valid + "+unaccounted\n",
		"null":           valid + "\x00",
		"invalid utf8":   valid + "\xff",
		"history":        "commit " + strings.Repeat("a", 40) + "\n" + valid,
		"two commits":    valid + "commit " + strings.Repeat("b", 40) + "\n" + valid,
		"mail":           "From " + strings.Repeat("a", 40) + " Mon Sep 17 00:00:00 2001\n" + valid,
		"combined":       "diff --cc PKGBUILD\n@@@ -1 -1 +1 @@@\n",
	} {
		t.Run(name, func(t *testing.T) {
			if ValidateDiff([]byte(data)) == nil {
				t.Fatal("accepted invalid input")
			}
		})
	}
	if _, err := ReadDiff(strings.NewReader(valid), int64(len(valid)-1)); err == nil {
		t.Fatal("silently truncated")
	}
	if _, err := ReadDiff(strings.NewReader(valid), 0); err == nil {
		t.Fatal("invalid bound accepted")
	}
}
