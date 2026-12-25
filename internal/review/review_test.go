package review

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"strings"
	"testing"

	"aur-diff-check/internal/check"
	"aur-diff-check/internal/render"
)

func manifest(t *testing.T, names ...string) Manifest {
	t.Helper()
	result := Manifest{SchemaVersion: 1}
	for _, name := range names {
		data, err := os.ReadFile("../../testdata/" + name + ".diff")
		if err != nil {
			t.Fatal(err)
		}
		result.Bases = append(result.Bases, Base{Base: name, Diff: data})
	}
	return result
}

type fakeAssessor struct {
	calls  int
	fail   bool
	choice string
	diffs  [][]byte
}

func (f *fakeAssessor) Assess(ctx context.Context, diff []byte) (*check.Result, error) {
	f.calls++
	f.diffs = append(f.diffs, append([]byte(nil), diff...))
	if f.fail {
		return nil, errors.New("API unavailable")
	}
	choice := f.choice
	if choice == "" {
		choice = check.Nothing
	}
	probabilities := map[string]float64{check.Nothing: 0, check.Manual: 0, check.Suspicious: 0}
	probabilities[choice] = 1
	return &check.Result{DiffSHA256: check.Hash(diff), Decision: choice, Model: "typesafe/jev-test", Probabilities: probabilities}, nil
}
func runReview(t *testing.T, input Manifest, assessor Assessor, answer string) (string, error) {
	t.Helper()
	var out bytes.Buffer
	err := Run(context.Background(), input, assessor, Options{MaxDiffBytes: check.DefaultMaxBytes, Printer: render.Printer{Out: &out}, Input: strings.NewReader(answer), Prompt: &out})
	return out.String(), err
}

func TestReadManifestPreservesExactDiffBytes(t *testing.T) {
	input := manifest(t, "benign", "validator-reconstruction")
	input.Bases[1].Diff = append(input.Bases[1].Diff, 0xff, '\n', '\n')
	data, err := json.Marshal(input)
	if err != nil {
		t.Fatal(err)
	}
	got, err := ReadManifest(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got.Bases[1].Diff, input.Bases[1].Diff) {
		t.Fatal("diff bytes changed")
	}
	for _, mutate := range []func(*Manifest){
		func(m *Manifest) { m.SchemaVersion = 2 },
		func(m *Manifest) { m.Bases = nil },
		func(m *Manifest) { m.Bases[1].Base = m.Bases[0].Base },
		func(m *Manifest) { m.Bases[0].Diff = nil },
		func(m *Manifest) { m.Bases[0].Base = "" },
	} {
		bad := manifest(t, "benign", "validator-reconstruction")
		mutate(&bad)
		data, _ := json.Marshal(bad)
		if _, err := ReadManifest(bytes.NewReader(data)); err == nil {
			t.Fatal("invalid payload accepted")
		}
	}
	for _, text := range []string{"", "not JSON", string(data) + "{}",
		`{"schema_version":1,"bases":[{"base":"demo","diff_base64":"not base64!"}]}`,
		`{"schema_version":1,"bases":[{"base":"demo","diff":"old prototype"}]}`} {
		if _, err := ReadManifest(strings.NewReader(text)); err == nil {
			t.Fatal("malformed JSON accepted")
		}
	}
	if _, err := ReadManifest(strings.NewReader(strings.Repeat("x", int(MaxInputBytes+1)))); err == nil {
		t.Fatal("oversized manifest accepted")
	}
}

func TestSingleDiffCallsSortedBatchAndOneUserDecision(t *testing.T) {
	// The reviewer does not need Git, repositories, or executable lookup.
	t.Setenv("PATH", t.TempDir())
	input := manifest(t, "validator-reconstruction", "benign")
	scorer := &fakeAssessor{choice: check.Suspicious}
	out, err := runReview(t, input, scorer, "y\n")
	if err != nil {
		t.Fatal(err)
	}
	if scorer.calls != 2 || !bytes.Equal(scorer.diffs[0], input.Bases[1].Diff) || !bytes.Equal(scorer.diffs[1], input.Bases[0].Diff) {
		t.Fatal("diffs mixed, regenerated or not scored individually")
	}
	if strings.Count(out, "Proceed with these package sources?") != 1 || !strings.Contains(out, "2 checked") {
		t.Fatal("not one batch approval")
	}
	if input.Bases[0].Base != "validator-reconstruction" {
		t.Fatal("input mutated")
	}
}
func TestNonUTF8DiffIsNotNormalizedOrScored(t *testing.T) {
	input := manifest(t, "benign")
	input.Bases[0].Diff = append(input.Bases[0].Diff, 0xff)
	scorer := &fakeAssessor{}
	out, err := runReview(t, input, scorer, "y\n")
	if !errors.Is(err, ErrAbort) || scorer.calls != 0 || !strings.Contains(out, "NOT CHECKED") {
		t.Fatal("unsupported bytes were silently normalized or approved")
	}
}

func TestUnchangedDoesNotInventAScoreOrNeedModel(t *testing.T) {
	input, err := ReadManifest(strings.NewReader(`{"schema_version":1,"bases":[{"base":"same","diff_base64":""}]}`))
	if err != nil {
		t.Fatal(err)
	}
	scorer := &fakeAssessor{fail: true}
	out, err := runReview(t, input, scorer, "y\n")
	if err != nil || scorer.calls != 0 || !strings.Contains(out, "1 unchanged") {
		t.Fatalf("unchanged payload failed: %v", err)
	}
}
func TestAbortEOFAndUnknownAreNeverImplicitApproval(t *testing.T) {
	for _, answer := range []string{"n\n", "N\n", "y", "", " "} {
		_, err := runReview(t, manifest(t, "benign"), &fakeAssessor{}, answer)
		if !errors.Is(err, ErrAbort) {
			t.Fatalf("approved %q", answer)
		}
	}
	for _, answer := range []string{"\n", "y\n", "proceed unchecked\n"} {
		out, err := runReview(t, manifest(t, "benign"), &fakeAssessor{fail: true}, answer)
		if answer != "proceed unchecked\n" && !errors.Is(err, ErrAbort) {
			t.Fatal("unknown implicitly approved")
		}
		if answer == "proceed unchecked\n" && err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(out, "NOT CHECKED") || !strings.Contains(out, "1 not checked") {
			t.Fatal("unknown appeared checked")
		}
	}
}

type assessorFunc func(context.Context, []byte) (*check.Result, error)

func (f assessorFunc) Assess(ctx context.Context, diff []byte) (*check.Result, error) {
	return f(ctx, diff)
}

func TestPromptDefaultUsesEveryChangedBasesNothingProbability(t *testing.T) {
	for _, tc := range []struct {
		name      string
		scores    []float64
		unchanged bool
		unknown   bool
		answer    string
		prompt    string
		approve   bool
	}{
		{name: "example", scores: []float64{0.98}, answer: "\n", prompt: "[Y/n]", approve: true},
		{name: "strictly above half", scores: []float64{0.500001}, answer: "\n", prompt: "[Y/n]", approve: true},
		{name: "exactly half", scores: []float64{0.5}, answer: "\n", prompt: "[y/N]"},
		{name: "below half", scores: []float64{0.49}, answer: "\n", prompt: "[y/N]"},
		{name: "missing probability", scores: []float64{0}, answer: "\n", prompt: "[y/N]"},
		{name: "all above half", scores: []float64{0.51, 0.98}, answer: "\n", prompt: "[Y/n]", approve: true},
		{name: "do not average", scores: []float64{0.98, 0.49}, answer: "\n", prompt: "[y/N]"},
		{name: "do not use last score", scores: []float64{0.49, 0.98}, answer: "\n", prompt: "[y/N]"},
		{name: "one at boundary", scores: []float64{0.98, 0.5}, answer: "\n", prompt: "[y/N]"},
		{name: "unchanged does not vote", scores: []float64{0.98}, unchanged: true, answer: "\n", prompt: "[Y/n]", approve: true},
		{name: "no assessment", unchanged: true, answer: "\n", prompt: "[y/N]"},
		{name: "explicit decline", scores: []float64{0.98}, answer: "n\n", prompt: "[Y/n]"},
		{name: "explicit approval", scores: []float64{0.49}, answer: "y\n", prompt: "[y/N]", approve: true},
		{name: "unknown overrides high score", scores: []float64{0.98}, unknown: true, answer: "\n", prompt: "proceed unchecked"},
		{name: "unknown rejects y", scores: []float64{0.98}, unknown: true, answer: "y\n", prompt: "proceed unchecked"},
		{name: "unknown explicit override", scores: []float64{0.98}, unknown: true, answer: "proceed unchecked\n", prompt: "proceed unchecked", approve: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			input := Manifest{SchemaVersion: 1}
			for _, name := range []string{"benign", "validator-reconstruction"}[:len(tc.scores)] {
				input.Bases = append(input.Bases, manifest(t, name).Bases...)
			}
			if tc.unchanged {
				input.Bases = append(input.Bases, Base{Base: "unchanged", Diff: []byte{}})
			}
			if tc.unknown {
				input.Bases = append(input.Bases, Base{Base: "zz-unchecked", Diff: input.Bases[0].Diff})
			}
			calls := 0
			assessor := assessorFunc(func(_ context.Context, diff []byte) (*check.Result, error) {
				calls++
				if calls > len(tc.scores) {
					return nil, errors.New("API unavailable")
				}
				p := tc.scores[calls-1]
				probabilities := map[string]float64{check.Manual: 1 - p}
				if p != 0 {
					probabilities[check.Nothing] = p
				}
				return &check.Result{DiffSHA256: check.Hash(diff), Probabilities: probabilities}, nil
			})
			out, err := runReview(t, input, assessor, tc.answer)
			if tc.approve && err != nil {
				t.Fatal(err)
			}
			if !tc.approve && !errors.Is(err, ErrAbort) {
				t.Fatalf("expected abort, got %v", err)
			}
			if !strings.Contains(out, tc.prompt) || strings.Count(out, tc.prompt) != 1 {
				t.Fatalf("wrong confirmation prompt: %s", out)
			}
			expectedCalls := len(tc.scores)
			if tc.unknown {
				expectedCalls++
			}
			if calls != expectedCalls {
				t.Fatalf("expected %d assessments, got %d", expectedCalls, calls)
			}
		})
	}
}

type readerFunc func([]byte) (int, error)

func (f readerFunc) Read(p []byte) (int, error) { return f(p) }

func TestDefaultYesStillAbortsOnCancellationDuringConfirmation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var out bytes.Buffer
	err := Run(ctx, manifest(t, "benign"), &fakeAssessor{}, Options{
		MaxDiffBytes: check.DefaultMaxBytes,
		Printer:      render.Printer{Out: &out}, Prompt: &out,
		Input: readerFunc(func(p []byte) (int, error) {
			cancel()
			return copy(p, "\n"), nil
		}),
	})
	if !errors.Is(err, context.Canceled) || !strings.Contains(out.String(), "[Y/n]") {
		t.Fatalf("cancellation bypassed at default-Yes prompt: %v", err)
	}
}

func TestOversizeAndCancellation(t *testing.T) {
	input := manifest(t, "benign")
	scorer := &fakeAssessor{}
	var out bytes.Buffer
	err := Run(context.Background(), input, scorer, Options{MaxDiffBytes: 1, Printer: render.Printer{Out: &out}, Input: strings.NewReader("\n"), Prompt: &out})
	if !errors.Is(err, ErrAbort) || scorer.calls != 0 || !strings.Contains(out.String(), "not checked") {
		t.Fatal("oversized diff was scored or not labeled as unchecked")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	err = Run(ctx, input, scorer, Options{MaxDiffBytes: 32000, Printer: render.Printer{Out: &out}, Input: strings.NewReader("y\n"), Prompt: &out})
	if !errors.Is(err, context.Canceled) {
		t.Fatal("cancellation ignored")
	}
}

type failedWriter struct{}

func (failedWriter) Write([]byte) (int, error) { return 0, io.ErrClosedPipe }
func TestFailedDisplayCannotBeApproved(t *testing.T) {
	for _, promptFails := range []bool{false, true} {
		out, prompt := io.Writer(io.Discard), io.Writer(io.Discard)
		if promptFails {
			prompt = failedWriter{}
		} else {
			out = failedWriter{}
		}
		err := Run(context.Background(), manifest(t, "benign"), &fakeAssessor{}, Options{
			MaxDiffBytes: check.DefaultMaxBytes, Printer: render.Printer{Out: out}, Prompt: prompt, Input: strings.NewReader("y\n"),
		})
		if !errors.Is(err, io.ErrClosedPipe) {
			t.Fatalf("approved unreadable report: %v", err)
		}
	}
}
