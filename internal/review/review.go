// Package review scores yay-supplied diffs, renders them, and asks for approval.
// It does not access repositories, generate diffs, or read/write review markers.
package review

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"sort"
	"strings"

	"aur-diff-check/internal/check"
	"aur-diff-check/internal/render"
)

const MaxInputBytes int64 = 16 << 20

type Base struct {
	Base string `json:"base"`
	Diff []byte `json:"diff_base64"`
}
type Manifest struct {
	SchemaVersion int    `json:"schema_version"`
	Bases         []Base `json:"bases"`
}

func ReadManifest(in io.Reader) (Manifest, error) {
	var manifest Manifest
	data, err := io.ReadAll(io.LimitReader(in, MaxInputBytes+1))
	if err != nil {
		return manifest, fmt.Errorf("read yay review input: %w", err)
	}
	if int64(len(data)) > MaxInputBytes {
		return manifest, errors.New("yay review input exceeds 16 MiB; never truncated")
	}
	if err := json.Unmarshal(data, &manifest); err != nil {
		return manifest, errors.New("invalid yay review JSON")
	}
	if err := validate(manifest); err != nil {
		return manifest, err
	}
	return manifest, nil
}
func validate(manifest Manifest) error {
	if manifest.SchemaVersion != 1 {
		return errors.New("unsupported yay review schema_version (expected 1)")
	}
	if len(manifest.Bases) == 0 {
		return errors.New("yay supplied no package bases")
	}
	seen := map[string]bool{}
	for _, base := range manifest.Bases {
		if base.Base == "" || seen[base.Base] {
			return errors.New("empty or duplicate package base in yay review input")
		}
		seen[base.Base] = true
		if base.Diff == nil {
			return fmt.Errorf("%s: missing diff_base64 in yay review input", render.Inline(base.Base))
		}
	}
	return nil
}

type Assessor interface {
	Assess(context.Context, []byte) (*check.Result, error)
}

var ErrAbort = errors.New("installation aborted by user")

type Options struct {
	MaxDiffBytes int64
	Printer      render.Printer
	Input        io.Reader
	Prompt       io.Writer
}

func Run(ctx context.Context, manifest Manifest, assessor Assessor, opts Options) error {
	if err := validate(manifest); err != nil {
		return err
	}
	bases := append([]Base(nil), manifest.Bases...)
	sort.Slice(bases, func(i, j int) bool { return bases[i].Base < bases[j].Base })
	output := &render.CheckedWriter{Writer: opts.Printer.Out}
	opts.Printer.Out = output
	prompt := &render.CheckedWriter{Writer: opts.Prompt}
	opts.Prompt = prompt
	rows := make([]render.Row, 0, len(bases))
	unknown, checked := 0, 0
	defaultYes := true
	for _, base := range bases {
		if err := ctx.Err(); err != nil {
			return err
		}
		var result *check.Result
		var err error
		diff := base.Diff
		status := "checked"
		if len(diff) == 0 {
			status = "unchanged"
			fmt.Fprintf(output, "%s: no changes relative to yay's AUR_SEEN marker (not a new safety assessment).\n", render.Inline(base.Base))
		} else {
			if _, err = check.ReadDiff(bytes.NewReader(diff), opts.MaxDiffBytes); err == nil {
				result, err = assessor.Assess(ctx, diff)
				if err == nil && (result == nil || result.DiffSHA256 != check.Hash(diff)) {
					err = errors.New("assessment does not match yay's diff")
				}
			}
			if ctx.Err() != nil {
				return ctx.Err()
			}
			if err != nil {
				result = nil
				status = "not checked"
				unknown++
			} else {
				checked++
				defaultYes = defaultYes && result.Probabilities[check.Nothing] > 0.5
			}
			if int64(len(diff)) > opts.MaxDiffBytes {
				diff = nil
			}
			opts.Printer.Assessment(base.Base, diff, result, err)
		}
		if output.Err != nil {
			return fmt.Errorf("cannot display review: %w", output.Err)
		}
		rows = append(rows, render.Row{Label: base.Base, Status: status, Result: result})
	}
	opts.Printer.Summary(rows)
	if output.Err != nil {
		return fmt.Errorf("cannot display summary: %w", output.Err)
	}
	// This is only a prompt default, never automatic approval. Every changed
	// base must be checked and individually above 50%; do not average scores or
	// infer an assessment from unchanged bases.
	defaultYes = defaultYes && checked > 0 && unknown == 0
	expected := "y"
	if unknown > 0 {
		expected = "proceed unchecked"
		fmt.Fprintf(prompt, "\n%d package base(s) were NOT CHECKED. Type 'proceed unchecked' to accept yay's supplied changes anyway, or Enter to abort: ", unknown)
	} else if defaultYes {
		fmt.Fprint(prompt, "\nProceed with these package sources? [Y/n] ")
	} else {
		fmt.Fprint(prompt, "\nProceed with these package sources? [y/N] ")
	}
	if prompt.Err != nil {
		return fmt.Errorf("cannot display confirmation: %w", prompt.Err)
	}
	answer, err := bufio.NewReader(opts.Input).ReadString('\n')
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return ErrAbort
	}
	answer = strings.ToLower(strings.TrimSpace(answer))
	if answer == "" && defaultYes {
		answer = "y"
	}
	if answer != expected {
		return ErrAbort
	}
	// Yay, not this process, verifies the files and advances AUR_SEEN.
	return ctx.Err()
}
