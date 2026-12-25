package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"reflect"
	"runtime/debug"
	"slices"
	"strconv"
	"strings"

	"github.com/alecthomas/kong"

	"github.com/Altsync-Technology/Simple-Sync-Go/internal/config"
)

func main() {
	err := run(os.Args[1:])
	if err == nil {
		return
	}
	if errors.Is(err, context.Canceled) {
		os.Exit(130)
	}

	fmt.Fprintln(os.Stderr, "ssync:", err)
	var exit interface{ ExitStatus() int }
	if !errors.As(err, &exit) {
		os.Exit(1)
	}
	code := exit.ExitStatus()
	if code < 1 || code > 255 {
		os.Exit(1)
	}
	os.Exit(code)
}

func run(args []string) error {
	var cli CLI
	version := "(devel)"
	if build, ok := debug.ReadBuildInfo(); ok && build.Main.Version != "" {
		version = build.Main.Version
	}
	defaults := config.Default()
	parser, err := kong.New(&cli, kong.Name("ssync"),
		kong.Description("Transfer directories over SSH."),
		kong.Vars{"version": version, "sshPort": strconv.Itoa(defaults.Port), "keyPath": defaults.KeyPath, "knownHosts": defaults.KnownHostsPath},
		kong.ValueMapper(&cli.Init.Port, kong.MapperFunc(decodePort)),
		kong.WithHyphenPrefixedParameters(true))
	if err != nil {
		return err
	}
	// The original init command reserves -h for the host.
	parser.Model.HelpFlag.Short = '?'
	flags := slices.Clone(parser.Model.Flags)
	// Select - include command flags when resolving legacy aliases.
	for _, command := range parser.Model.Children {
		flags = append(flags, command.Flags...)
	}
	ctx, err := parser.Parse(legacyArgs(args, flags...))
	if err != nil {
		return err
	}
	return ctx.Run(&cli.ConfigOption)
}

// System.CommandLine reads ports with leading zeros as decimal.
func decodePort(ctx *kong.DecodeContext, dst reflect.Value) error {
	var raw string
	if err := ctx.Scan.PopValueInto("port", &raw); err != nil {
		return err
	}
	port, err := strconv.ParseInt(strings.TrimSpace(raw), 10, 32)
	if err != nil {
		return errors.New("expected a decimal SSH port")
	}
	dst.SetInt(port)
	return nil
}
