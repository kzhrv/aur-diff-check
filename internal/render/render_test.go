package render

import (
	"bytes"
	"strings"
	"testing"

	"aur-diff-check/internal/check"
)

func TestEscapesTerminalAndBidiControls(t *testing.T) {
	raw := "fake\x1b[2J\r\x1b]52;c;clipboard\a\u202ereversed"
	got := Escape(raw)
	for _, unsafe := range []string{"\x1b", "\r", "\a", "\u202e"} {
		if strings.Contains(got, unsafe) {
			t.Fatalf("unescaped control in %q", got)
		}
	}
	if Inline("fake\nrow\tvalue") != "fake\\nrow\\tvalue" {
		t.Fatal("report-row injection")
	}
	if !strings.Contains(got, "\\u{001b}") {
		t.Fatal("control was hidden rather than shown")
	}
	var buf bytes.Buffer
	p := Printer{Out: &buf}
	result := &check.Result{Model: "typesafe/jev-test", DiffSHA256: strings.Repeat("a", 64),
		Probabilities: map[string]float64{check.Suspicious: 0.6, check.Manual: 0.39, check.Nothing: 0.01}}
	p.Assessment("package", []byte("+payload "+raw), result, nil)
	p.Summary([]Row{{Label: "package", Result: result}, {Label: "other", Status: "not checked"}, {Label: "old", Status: "unchanged"}})
	out := buf.String()
	for _, want := range []string{"suspicious: 60.0%", "manual: 39.0%", "nothing: 1.0%", "1 checked", "1 not checked", "not a safety certificate"} {
		if !strings.Contains(out, want) {
			t.Fatalf("missing %q in %s", want, out)
		}
	}
	if strings.Contains(out, "\x1b") {
		t.Fatal("ANSI emitted without color opt-in")
	}
}

func TestColorIsOnlyOurOwnSequences(t *testing.T) {
	var out bytes.Buffer
	Printer{Out: &out, Color: true}.Diff([]byte("+evil\x1b[2J\n"))
	if strings.Contains(out.String(), "\x1b[2J") {
		t.Fatal("injected terminal command")
	}
	if !strings.Contains(out.String(), "\x1b[32m") {
		t.Fatal("missing intended highlighting")
	}
}
