package main

import (
	"bufio"
	"errors"
	"flag"
	"fmt"
	"os"
	"strings"
)

const USAGE = `Usage
  ssync init [-P path] [options]
  ssync sync [-P path]

  -P,  --path        Config file or directory (default ./sync.toml)

Options for init
  -h,  --host        Hostname or IP address
  -p,  --port        SSH port
  -u,  --username    SSH username
  -pd, --password    SSH password
  -k,  --keypath     Private key file
  -ph, --passphrase  Private key passphrase
  -kh, --knownhosts  OpenSSH known_hosts file
  -t,  --targets     LocalDir:RemoteDir[:Command] (repeat for multiple targets)`

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "ssync:", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	if len(args) == 0 || args[0] == "-h" || args[0] == "--help" || args[0] == "help" {
		fmt.Println(USAGE)
		return nil
	}
	command := args[0]
	if command != "init" && command != "sync" {
		return fmt.Errorf("unknown command %q. Run ssync --help for usage", command)
	}
	config := defaultConfig()
	flags := flag.NewFlagSet(command, flag.ContinueOnError)
	flags.Usage = func() { fmt.Println(USAGE) }
	path := flags.String("path", ".", "")
	flags.StringVar(path, "P", ".", "")
	if command == "init" {
		config.Host, config.Username = "127.0.0.1", "root"
		registerInitOptions(flags, &config)
	}
	if err := parseOptions(flags, args[1:]); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	filename, err := configPath(*path)
	if err != nil {
		return err
	}
	if command == "init" {
		return config.initFile(filename)
	}
	file, err := configFile(filename).Open()
	if err != nil {
		return err
	}
	if err := file.Value.syncTargets(file.FullPath(), bufio.NewScanner(os.Stdin)); err != nil {
		return err
	}
	fmt.Println("Done.")
	return nil
}

func registerInitOptions(flags *flag.FlagSet, config *SyncConfig) {
	flags.StringVar(&config.Host, "host", config.Host, "")
	flags.IntVar(&config.Port, "port", config.Port, "")
	flags.StringVar(&config.Username, "username", config.Username, "")
	flags.StringVar(&config.Password, "password", config.Password, "")
	flags.StringVar(&config.KeyPath, "keypath", config.KeyPath, "")
	flags.StringVar(&config.Passphrase, "passphrase", config.Passphrase, "")
	flags.StringVar(&config.KnownHostsPath, "knownhosts", config.KnownHostsPath, "")
	flags.Func("targets", "", config.AddTarget)
	// Select - bind short aliases to the same fields as the long options.
	for short, name := range map[string]string{
		"h": "host", "p": "port", "u": "username", "pd": "password",
		"k": "keypath", "ph": "passphrase", "kh": "knownhosts", "t": "targets",
	} {
		flags.Var(flags.Lookup(name).Value, short, "")
	}
}

func parseOptions(flags *flag.FlagSet, args []string) error {
	// Select - normalize legacy bare option names without changing their values.
	for i := 0; i < len(args); i++ {
		name, _, hasValue := strings.Cut(args[i], "=")
		if len(name) > 1 && flags.Lookup(name) != nil {
			args[i] = "--" + args[i]
		}
		if !hasValue {
			i++
		}
	}
	if err := flags.Parse(args); err != nil {
		return err
	}
	if flags.NArg() != 0 {
		return errors.New("unexpected arguments. Run ssync --help for usage")
	}
	return nil
}

func (config *SyncConfig) AddTarget(spec string) error {
	// Skip the drive letter and leave colons in the command intact.
	start := 0
	if len(spec) >= 3 && spec[1] == ':' && (spec[2] == '\\' || spec[2] == '/') {
		start = 2
	}
	from, rest, hasSeparator := strings.Cut(spec[start:], ":")
	to, command, _ := strings.Cut(rest, ":")
	if !hasSeparator || from == "" || to == "" {
		return errors.New("expected LocalDir:RemoteDir[:Command]")
	}
	config.Targets = append(config.Targets, Target{
		From: spec[:start] + from, To: to, AfterSync: command,
	})
	return nil
}

func (config SyncConfig) initFile(path string) error {
	if len(config.Targets) == 0 {
		config.Targets = []Target{{From: "./", To: "/root/target"}}
	}
	if err := config.Validate(); err != nil {
		return err
	}
	file, err := configFile(path).Create(config)
	if err != nil {
		return err
	}
	fmt.Println("Created config file", file.FullPath())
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
