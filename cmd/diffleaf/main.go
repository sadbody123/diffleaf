package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"github.com/sadbody123/diffleaf/internal/dataset"
)

var version = "0.1.0-dev"
var commit = "unknown"

func main() {
	if err := run(os.Args[1:]); err != nil && !errors.Is(err, flag.ErrHelp) {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	if len(args) == 0 || args[0] == "help" || args[0] == "--help" || args[0] == "-h" {
		fmt.Print(dataset.Help)
		return nil
	}
	if args[0] == "version" || args[0] == "--version" {
		fmt.Println("Diffleaf", version, "dataset v1 (standalone core); source", commit)
		return nil
	}
	if args[0] != "dataset" {
		return fmt.Errorf("unknown core command %q; run diffleaf --help for usage", args[0])
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	return dataset.Run(ctx, args[1:], os.Stdout)
}
