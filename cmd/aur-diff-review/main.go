package main

import (
	"context"
	"os"
	"os/signal"
	"syscall"

	"aur-diff-check/internal/check"
	"aur-diff-check/internal/cli"
	"golang.org/x/term"
)

func main() {
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	os.Exit(cli.Review(ctx, os.Args[1:], os.Stdin, os.Stdout, os.Stderr, os.Getenv,
		cli.ColorEnabled(os.Stdout, term.IsTerminal), cli.OpenTTY, check.NewClient))
}
