package cli

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"time"

	"aur-diff-check/internal/check"
	"aur-diff-check/internal/render"
	"aur-diff-check/internal/review"
)

// Review consumes yay's review manifest. There are no repository/marker options.
// Confirmation comes from /dev/tty, never from pipeline stdin.
func Review(ctx context.Context, args []string, in io.Reader, out, stderr io.Writer, getenv func(string) string,
	color bool, openTTY func() (io.ReadWriteCloser, error), factory ClientFactory) int {
	flags := flag.NewFlagSet("aur-diff-review", flag.ContinueOnError)
	flags.SetOutput(stderr)
	input := flags.String("input", "", "yay review JSON file (otherwise read stdin)")
	model := flags.String("model", check.DefaultModel, "Jev decision model ID")
	keyFile := flags.String("api-key-file", "", "private API key file; otherwise use OPENROUTER_API_KEY")
	timeout := flags.Duration("timeout", 30*time.Second, "timeout per decision request")
	max := flags.Int64("max-diff-bytes", check.DefaultMaxBytes, "maximum bytes per diff; never truncate")
	flags.Usage = func() {
		fmt.Fprintln(stderr, "Usage: aur-diff-review [--input yay-review.json] [options]\nScore yay-supplied diffs and ask once; no Git access or review-state updates.")
		flags.PrintDefaults()
	}
	if err := flags.Parse(args); err != nil {
		if err == flag.ErrHelp {
			return 0
		}
		return 2
	}
	if flags.NArg() != 0 || *timeout <= 0 || *max <= 0 || *max > 16<<20 {
		fmt.Fprintln(stderr, "invalid arguments; use --help")
		return 2
	}
	if *input != "" {
		file, err := os.Open(*input)
		if err != nil {
			fmt.Fprintln(stderr, "cannot open yay review input")
			return 2
		}
		defer file.Close()
		in = file
	}
	manifest, err := review.ReadManifest(in)
	if err != nil {
		fmt.Fprintln(stderr, render.Inline(err.Error()))
		return 2
	}
	tty, err := openTTY()
	if err != nil {
		fmt.Fprintln(stderr, "no controlling terminal; review cannot be approved")
		return 1
	}
	defer tty.Close()
	done := make(chan struct{})
	defer close(done)
	go func() {
		select {
		case <-ctx.Done():
			_ = tty.Close()
		case <-done:
		}
	}()
	key, keyErr := APIKey(*keyFile, getenv)
	var assessor review.Assessor
	if keyErr != nil {
		assessor = unavailable{keyErr}
	} else {
		assessor = factory(key, *model, *timeout)
	}
	err = review.Run(ctx, manifest, assessor, review.Options{
		MaxDiffBytes: *max, Printer: render.Printer{Out: out, Color: color}, Input: tty, Prompt: tty,
	})
	if err != nil {
		fmt.Fprintln(stderr, render.Inline(err.Error()))
		return 1
	}
	return 0
}

type unavailable struct{ err error }

func (u unavailable) Assess(context.Context, []byte) (*check.Result, error) { return nil, u.err }
func OpenTTY() (io.ReadWriteCloser, error)                                  { return os.OpenFile("/dev/tty", os.O_RDWR, 0) }
