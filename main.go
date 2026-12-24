package main

import (
	"bufio"
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/alecthomas/kong"
)

type CLI struct {
	Init InitCommand `cmd:"" help:"Create a new config file."`
	Sync SyncCommand `cmd:"" help:"Upload files to the server."`
}

type ConfigOption struct {
	Path string `short:"P" default:"." help:"Config file or directory (default: ./sync.toml)."`
}

type InitCommand struct {
	ConfigOption
	SyncConfig
}

type SyncCommand struct {
	ConfigOption
}

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "ssync:", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	parser, err := kong.New(&CLI{}, kong.Name("ssync"),
		kong.Description("Upload directories to a server over SSH."),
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
	return ctx.Run()
}

func legacyArgs(args []string) []string {
	if len(args) == 0 || args[0] == "-h" {
		return []string{"--help"}
	}
	if args[0] == "help" {
		return append(args[1:], "--help")
	}

	// Select - accept bare names and multi-letter aliases such as -pd.
	out := []string{args[0]}
	for i := 1; i < len(args); i++ {
		key, value, inline := strings.Cut(args[i], "=")
		name := strings.TrimLeft(key, "-")
		if name == "help" || name == "h" && args[0] == "sync" {
			return append(out, "--help")
		}
		if len(name) == 1 {
			key = "-" + name
		} else {
			key = "--" + name
		}
		out = append(out, key)
		if inline {
			out = append(out, value)
		} else if i+1 < len(args) {
			i++
			out = append(out, args[i])
		}
	}
	return out
}

func (opt *ConfigOption) AfterApply() error {
	path, err := configPath(opt.Path)
	if err != nil {
		return err
	}
	opt.Path = path
	return nil
}

func (cmd InitCommand) Run() error {
	file, err := configFile(cmd.Path).Create(cmd.SyncConfig)
	if err != nil {
		return err
	}
	fmt.Println("Created config file", file.FullPath())
	return nil
}

func (cmd SyncCommand) Run() error {
	file, err := configFile(cmd.Path).Open()
	if err != nil {
		return err
	}
	if err := file.Value.syncTargets(file.FullPath(), bufio.NewScanner(os.Stdin)); err != nil {
		return err
	}
	fmt.Println("Done.")
	return nil
}

func (target *Target) Decode(ctx *kong.DecodeContext) error {
	var spec string
	if err := ctx.Scan.PopValueInto("target", &spec); err != nil {
		return err
	}
	start := 0
	if len(spec) >= 3 && spec[1] == ':' && (spec[2] == '\\' || spec[2] == '/') {
		start = 2
	}
	from, rest, _ := strings.Cut(spec[start:], ":")
	to, command, _ := strings.Cut(rest, ":")
	if from == "" || to == "" {
		return errors.New("expected LocalDir:RemoteDir[:Command]")
	}
	*target = Target{From: spec[:start] + from, To: to, AfterSync: command}
	return nil
}

func confirm(input *bufio.Scanner, question string) error {
	fmt.Fprintf(os.Stderr, "%s (y/n) ", question)
	if !input.Scan() {
		if err := input.Err(); err != nil {
			return fmt.Errorf("read confirmation: %w", err)
		}
		return errors.New("no confirmation received")
	}
	if !strings.EqualFold(strings.TrimSpace(input.Text()), "y") {
		return errors.New("sync cancelled")
	}
	return nil
}
