package cli

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"time"

	"aur-diff-check/internal/check"
	"aur-diff-check/internal/render"
)

type ClientFactory func(key, model string, timeout time.Duration) *check.Client

// Check returns 0 for every valid assessment, 2 for operational errors. It never prompts.
func Check(ctx context.Context, args []string, in io.Reader, out, stderr io.Writer, getenv func(string) string,
	color bool, factory ClientFactory) int {
	flags := flag.NewFlagSet("aur-diff-check", flag.ContinueOnError)
	flags.SetOutput(stderr)
	format := flags.String("format", "pretty", "output format: pretty or json")
	label := flags.String("label", "diff", "display label only; never included in the API state")
	model := flags.String("model", check.DefaultModel, "Jev decision model ID (not jev-router)")
	keyFile := flags.String("api-key-file", "", "private API key file; otherwise use OPENROUTER_API_KEY")
	timeout := flags.Duration("timeout", 30*time.Second, "request timeout")
	max := flags.Int64("max-diff-bytes", check.DefaultMaxBytes, "maximum diff bytes; larger inputs fail, never truncate")
	flags.Usage = func() {
		fmt.Fprintln(stderr, "Usage: aur-diff-check [options] < package.diff\nOne net diff, potentially containing multiple files. No repository access or installation decision.")
		flags.PrintDefaults()
	}
	if err := flags.Parse(args); err != nil {
		if err == flag.ErrHelp {
			return 0
		}
		return 2
	}
	if flags.NArg() != 0 || (*format != "pretty" && *format != "json") || *timeout <= 0 {
		fmt.Fprintln(stderr, "invalid arguments; use --help")
		return 2
	}
	failure := func(diff []byte, err error) int {
		if *format == "json" {
			json.NewEncoder(out).Encode(map[string]any{"schema_version": 1, "status": "not_checked", "error": err.Error()})
		} else {
			render.Printer{Out: out, Color: color}.Assessment(*label, diff, nil, err)
		}
		return 2
	}
	diff, err := check.ReadDiff(in, *max)
	if err != nil {
		return failure(nil, err)
	}
	key, err := APIKey(*keyFile, getenv)
	if err != nil {
		return failure(diff, err)
	}
	client := factory(key, *model, *timeout)
	result, err := client.Assess(ctx, diff)
	if err != nil {
		return failure(diff, err)
	}
	result.Label = *label
	if *format == "json" {
		if json.NewEncoder(out).Encode(result) != nil {
			return 2
		}
	} else {
		output := &render.CheckedWriter{Writer: out}
		render.Printer{Out: output, Color: color}.Assessment(*label, diff, result, nil)
		if output.Err != nil {
			return 2
		}
	}
	return 0
}

func ColorEnabled(file *os.File, isTerminal func(int) bool) bool {
	_, noColor := os.LookupEnv("NO_COLOR")
	return !noColor && os.Getenv("TERM") != "dumb" && isTerminal(int(file.Fd()))
}
