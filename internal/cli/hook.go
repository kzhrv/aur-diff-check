package cli

import (
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"aur-diff-check/internal/hookinstall"
	"aur-diff-check/internal/render"
)

// Hook is separate from the single-diff scoring CLI and never reads credentials.
func Hook(args []string, out, stderr io.Writer, getenv func(string) string) int {
	if len(args) == 0 || (args[0] != "install" && args[0] != "uninstall") {
		fmt.Fprintln(stderr, "Usage: aur-diff-hook install|uninstall [--prefix PATH] [--config-dir PATH] [--api-key-file PATH] [--adopt-manual]")
		if len(args) == 1 && (args[0] == "--help" || args[0] == "-h") {
			return 0
		}
		return 2
	}
	operation := args[0]
	defaults, err := hookinstall.DefaultOptions(getenv("HOME"), "", getenv("XDG_CONFIG_HOME"))
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 2
	}
	flags := flag.NewFlagSet("aur-diff-hook "+operation, flag.ContinueOnError)
	flags.SetOutput(stderr)
	prefix := flags.String("prefix", filepath.Join(getenv("HOME"), ".local"), "installation prefix containing bin/ and share/")
	config := flags.String("config-dir", defaults.ConfigDir, "yay configuration directory")
	key := flags.String("api-key-file", defaults.KeyFile, "key-file path only; the installer never opens it")
	adopt := flags.Bool("adopt-manual", false, "adopt only the standalone documented manual snippet (backup first)")
	if err := flags.Parse(args[1:]); err != nil {
		if err == flag.ErrHelp {
			return 0
		}
		return 2
	}
	if flags.NArg() != 0 || !filepath.IsAbs(*prefix) {
		fmt.Fprintln(stderr, "invalid arguments or nonabsolute --prefix")
		return 2
	}
	opts, err := hookinstall.DefaultOptions(getenv("HOME"), *prefix, getenv("XDG_CONFIG_HOME"))
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 2
	}
	opts.ConfigDir = *config
	opts.KeyFile = *key
	opts.AdoptManual = *adopt
	result, err := hookinstall.Apply(opts, operation == "uninstall")
	if err != nil {
		fmt.Fprintln(stderr, render.Inline(err.Error()))
		if result.Backup != "" {
			fmt.Fprintln(stderr, "Backup:", render.Inline(result.Backup))
		}
		return 1
	}
	status := "already installed"
	if operation == "uninstall" {
		status = "no managed hook present"
	}
	if result.Changed {
		status = "installed/updated"
		if operation == "uninstall" {
			status = "removed"
		}
	}
	fmt.Fprintf(out, "Yay hook %s: %s\n", status, render.Inline(result.Path))
	if result.Backup != "" {
		fmt.Fprintln(out, "Backup:", render.Inline(result.Backup))
	}
	if result.Warning != "" {
		fmt.Fprintln(stderr, "Warning:", result.Warning)
	}
	if operation == "install" {
		fmt.Fprintln(out, "Requires yay's AURReview hook. Enabling it permits OpenRouter API requests during AUR review.")
	}
	return 0
}

func HookMain() int { return Hook(os.Args[1:], os.Stdout, os.Stderr, os.Getenv) }
