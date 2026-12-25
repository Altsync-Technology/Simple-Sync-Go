package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"slices"
	"strings"

	"github.com/alecthomas/kong"

	"github.com/Altsync-Technology/Simple-Sync-Go/internal/config"
	"github.com/Altsync-Technology/Simple-Sync-Go/internal/remote"
	"github.com/Altsync-Technology/Simple-Sync-Go/internal/transfer"
)

type CLI struct {
	ConfigOption
	Version kong.VersionFlag `help:"Show version information."`
	Init    InitCommand      `cmd:"" help:"Create a config file or fill in missing settings."`
	Push    TransferCommand  `cmd:"" help:"Upload local directories to the server."`
	Pull    TransferCommand  `cmd:"" help:"Download remote directories to this computer."`
	Exec    ExecCommand      `cmd:"" help:"Run a remote command or a [commands] alias and stream its output."`
	SSH     SSHCommand       `cmd:"" name:"ssh" help:"Open an interactive SSH shell."`
	Tunnel  TunnelCommand    `cmd:"" help:"Forward a local loopback port over SSH."`
	History HistoryCommand   `cmd:"" help:"Show deployment history on the server."`
	Doctor  DoctorCommand    `cmd:"" help:"Check local and remote transfer requirements."`
	Watch   WatchCommand     `cmd:"" help:"Watch for changes. Specify exactly one of --push and --pull."`
	Config  ConfigCommand    `cmd:"" help:"Update SSync configuration files."`
	Sync    TransferCommand  `cmd:"" help:"Deprecated alias for push. Use 'ssync push' instead."`
}

type ConfigOption struct {
	explicit bool
	Path     string `short:"P" xor:"config" help:"Config path or unique TOML prefix (default: ./sync.toml). Also accepts 'path <file>' after init or sync."`
	File     string `short:"f" xor:"config" help:"Config path or unique TOML filename prefix."`
}

type InitCommand struct {
	config.SyncConfig
}

type TransferCommand struct {
	transfer.Options
}

type ExecCommand struct {
	NoKeepalive bool     `name:"no-keepalive" help:"Disable SSH keepalives and automatic reconnection."`
	Args        []string `arg:"" passthrough:"" name:"command" help:"Alias or remote shell command, followed by optional arguments."`
}

func legacyArgs(args []string, flags ...*kong.Flag) []string {
	if len(args) == 0 || args[0] == "-h" {
		return []string{"--help"}
	}
	if args[0] == "help" {
		return append(args[1:], "--help")
	}

	// Select - accept bare names and multi-letter aliases such as -pd.
	var out []string
	command := ""
	for i := 0; i < len(args); i++ {
		if args[i] == "/?" || args[i] == "/h" {
			return append(out, "--help")
		}
		if command == "" && !strings.HasPrefix(args[i], "-") {
			command = args[i]
			switch command {
			case "ssh", "tunnel", "history", "doctor", "watch", "config":
				return append(out, args[i:]...)
			}
			out = append(out, command)
			continue
		}
		if command == "exec" && !strings.HasPrefix(args[i], "-") {
			rest := args[i:]
			if j := slices.Index(rest, "--no-keepalive"); j >= 0 {
				out = append(out, "--no-keepalive")
				out = append(out, rest[:j]...)
				rest = rest[j+1:]
			}
			return append(out, rest...)
		}
		key, value, inline := splitOption(args[i], command, flags)
		name := strings.TrimLeft(key, "-")
		if name == "help" || name == "h" && command != "init" {
			return append(out, "--help")
		}
		if command != "init" && (name == "dry-run" || name == "no-overwrite" || name == "no-keepalive") {
			out = append(out, "--"+strings.TrimLeft(args[i], "-"))
			continue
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

func splitOption(arg, command string, flags []*kong.Flag) (string, string, bool) {
	end := strings.IndexAny(arg, "=:")
	if end < 0 {
		end = len(arg)
	}
	key := arg[:end]
	// Keep registered aliases such as -pd intact when splitting -Pfile or -p2222.
	if len(key) > 2 && key[0] == '-' && key[1] != '-' && (command == "init" || key[1] == 'P') {
		known := slices.ContainsFunc(flags, func(flag *kong.Flag) bool {
			return flag.Name == key[1:] || slices.Contains(flag.Aliases, key[1:])
		})
		if !known {
			return arg[:2], arg[2:], true
		}
	}
	if end < len(arg) {
		return key, arg[end+1:], true
	}
	return key, "", false
}

func (opt *ConfigOption) AfterApply() error {
	opt.explicit = opt.File != "" || opt.Path != ""
	if opt.File != "" {
		opt.Path = opt.File
	}
	var err error
	opt.Path, err = config.ResolveFile(opt.Path)
	return err
}

func (cmd TransferCommand) Run(ctx *kong.Context, opt *ConfigOption) error {
	command := ctx.Command()
	if command == "sync" {
		fmt.Fprintln(os.Stderr, "Warning: 'ssync sync' is deprecated. Use 'ssync push' instead.")
		command = "push"
	}
	file, err := config.File(opt.Path).Open()
	if err != nil {
		return err
	}
	if err := cmd.Transfer(command, file.FullPath(), file.Value, bufio.NewScanner(os.Stdin)); err != nil {
		return err
	}
	fmt.Println("Done.")
	return nil
}

func (cmd InitCommand) Run(opt *ConfigOption) error {
	return cmd.Init(opt.Path)
}

func (cmd ExecCommand) resolve(cfg config.SyncConfig) (string, error) {
	command := cmd.Args[0]
	if alias, ok := cfg.Commands[command]; ok {
		command = alias
	}
	if strings.TrimSpace(command) == "" || strings.ContainsRune(command, 0) {
		return "", errors.New("invalid remote command")
	}
	// Select - pass additional arguments literally to the remote shell.
	for _, arg := range cmd.Args[1:] {
		command += " " + remote.Quote(arg)
	}
	return command, nil
}

func (cmd ExecCommand) Run(opt *ConfigOption) error {
	file, err := config.File(opt.Path).Open()
	if err != nil {
		return err
	}
	config := file.Value
	if err := config.ValidateSSH(); err != nil {
		return err
	}
	command, err := cmd.resolve(config)
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	return remote.Execute(ctx, config, command, cmd.NoKeepalive)
}
