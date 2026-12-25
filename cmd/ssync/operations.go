package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"os"
	"os/signal"

	"golang.org/x/crypto/ssh"

	"github.com/Altsync-Technology/Simple-Sync-Go/internal/config"
	"github.com/Altsync-Technology/Simple-Sync-Go/internal/remote"
	"github.com/Altsync-Technology/Simple-Sync-Go/internal/transfer"
)

type SSHCommand struct {
	Target string `help:"Start in this target's remote directory."`
}

type TunnelCommand struct {
	Forward string `arg:"" help:"Port, local:remote, local:host:remote or a [tunnels] alias."`
}

type HistoryCommand struct {
	Limit int `short:"n" default:"20" help:"Number of recent deployments."`
}

type DoctorCommand struct{}

type WatchCommand struct {
	Push   bool   `xor:"direction" help:"Watch local files and push changes."`
	Pull   bool   `xor:"direction" help:"Watch remote files and pull changes."`
	Target string `help:"Watch a single configured target."`
}

type ConfigCommand struct {
	Set SetCommand `cmd:"" help:"Change a scalar SyncConfig field. Use --from to migrate a host."`
}

type SetCommand struct {
	Key    string `arg:"" help:"TOML field name."`
	Value  string `arg:"" help:"Replacement value."`
	From   string `help:"Only replace this exact host. Without -f or -P, scan the current directory."`
	DryRun bool   `help:"List matching files without writing them."`
}

func (ConfigCommand) Help() string { return config.FieldsHelp() }
func (SetCommand) Help() string    { return config.FieldsHelp() }

func (cmd SetCommand) Run(opt *ConfigOption) error {
	path := opt.Path
	if cmd.From != "" && !opt.hasPath {
		path = ""
	}
	return config.Set(path, cmd.Key, cmd.Value, cmd.From, cmd.DryRun)
}

func (opt ConfigOption) load() (config.SyncConfig, error) {
	file, err := config.File(opt.Path).Open()
	if err != nil {
		return config.SyncConfig{}, err
	}
	return file.Value, file.Value.ValidateSSH()
}

func (opt ConfigOption) connect(cfg config.SyncConfig, runFn func(*ssh.Client) error) error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	client, err := remote.Connect(ctx, cfg, bufio.NewScanner(os.Stdin))
	if err != nil {
		return err
	}
	defer remote.Close(client)
	cancel := context.AfterFunc(ctx, func() { remote.Close(client) })
	defer cancel()
	err = runFn(client)
	if ctx.Err() != nil {
		return ctx.Err()
	}
	return err
}

func (cmd SSHCommand) Run(opt *ConfigOption) error {
	cfg, err := opt.load()
	if err != nil {
		return err
	}
	targets, err := cfg.SelectTargets(cmd.Target)
	if err != nil {
		return err
	}
	dir := ""
	if len(targets) > 0 {
		dir = targets[0].Remote
	}
	return opt.connect(cfg, func(client *ssh.Client) error {
		return remote.Shell(client, dir, cmd.Target != "")
	})
}

func (cmd TunnelCommand) Run(opt *ConfigOption) error {
	cfg, err := opt.load()
	if err != nil {
		return err
	}
	spec := cmd.Forward
	if value, ok := cfg.Tunnels[spec]; ok {
		spec = value
	}
	tunnel, err := remote.ParseTunnel(spec)
	if err != nil {
		return err
	}
	return opt.connect(cfg, tunnel.Run)
}

func (cmd HistoryCommand) Run(opt *ConfigOption) error {
	if cmd.Limit < 1 {
		return errors.New("-n must be positive")
	}
	cfg, err := opt.load()
	if err != nil {
		return err
	}
	return opt.connect(cfg, func(client *ssh.Client) error {
		return remote.History(client, cmd.Limit)
	})
}

func (cmd DoctorCommand) Run(opt *ConfigOption) error {
	cfg, err := opt.load()
	if err != nil {
		return fmt.Errorf("[FAIL] Configuration: %w", err)
	}
	fmt.Println("[OK] Config loaded:", opt.Path)
	localErr := transfer.CheckLocal(cfg)
	remoteErr := opt.connect(cfg, func(client *ssh.Client) error {
		fmt.Println("[OK] Host key and SSH authentication")
		return remote.CheckServer(client, cfg)
	})
	return errors.Join(localErr, remoteErr)
}

func (cmd WatchCommand) Validate() error {
	if cmd.Push == cmd.Pull {
		return errors.New("specify exactly one of --push or --pull")
	}
	return nil
}

func (cmd WatchCommand) Run(opt *ConfigOption) error {
	cfg, err := opt.load()
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	options := transfer.Options{Target: cmd.Target}
	return options.Watch(ctx, cfg, opt.Path, cmd.Pull)
}
