package main

import (
	"context"
	"errors"
	"fmt"
	"os"

	"github.com/alecthomas/kong"
)

func main() {
	if err := run(os.Args[1:]); err != nil {
		if errors.Is(err, context.Canceled) {
			os.Exit(130)
		}
		fmt.Fprintln(os.Stderr, "ssync:", err)
		var exit interface{ ExitStatus() int }
		if errors.As(err, &exit) && exit.ExitStatus() > 0 && exit.ExitStatus() < 256 {
			os.Exit(exit.ExitStatus())
		}
		os.Exit(1)
	}
}

func run(args []string) error {
	var cli CLI
	parser, err := kong.New(&cli, kong.Name("ssync"),
		kong.Description("Transfer directories over SSH."),
		kong.WithHyphenPrefixedParameters(true))
	if err != nil {
		return err
	}
	// The original init command reserves -h for the host.
	parser.Model.HelpFlag.Short = 0
	ctx, err := parser.Parse(legacyArgs(args))
	if err != nil {
		return err
	}
	return ctx.Run(&cli.ConfigOption)
}
