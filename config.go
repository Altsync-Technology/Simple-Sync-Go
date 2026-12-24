package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	tomlconfig "github.com/Altsync-Technology/Toml-Config-Manager-GO"
)

const CONFIG_NAME = "sync.toml"

type SyncConfig struct {
	Host           string   `toml:"host" short:"h" default:"127.0.0.1" help:"Hostname or IP address."`
	Port           int      `toml:"port" short:"p" default:"22" help:"SSH port."`
	Username       string   `toml:"username" short:"u" default:"root" help:"SSH username."`
	Password       string   `toml:"password" aliases:"pd" help:"SSH password (-pd)."`
	KeyPath        string   `toml:"key_path" name:"keypath" short:"k" default:"~/.ssh/id_ed25519" help:"Private key file."`
	Passphrase     string   `toml:"passphrase" aliases:"ph" help:"Private key passphrase (-ph)."`
	KnownHostsPath string   `toml:"known_hosts_path" name:"knownhosts" aliases:"kh" default:"~/.ssh/known_hosts" help:"OpenSSH known_hosts file (-kh)."`
	Targets        []Target `toml:"targets" short:"t" sep:"none" default:"./:/root/target" placeholder:"TARGET" help:"LocalDir:RemoteDir[:Command]. Repeat for multiple targets."`
}

type Target struct {
	From      string `toml:"from"`
	To        string `toml:"to"`
	AfterSync string `toml:"after_sync"`
}

func defaultConfig() SyncConfig {
	return SyncConfig{
		Port:           22,
		KeyPath:        "~/.ssh/id_ed25519",
		KnownHostsPath: "~/.ssh/known_hosts",
	}
}

func localPath(name string) (string, error) {
	if name != "~" && !strings.HasPrefix(name, "~/") && !strings.HasPrefix(name, "~\\") {
		return filepath.Abs(name)
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("resolve home directory: %w", err)
	}
	return filepath.Join(home, strings.TrimPrefix(name, "~")), nil
}

func configPath(name string) (string, error) {
	path, err := localPath(name)
	if err != nil {
		return "", err
	}
	info, err := os.Stat(path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return "", err
	}
	if err == nil && info.IsDir() {
		path = filepath.Join(path, CONFIG_NAME)
	}
	return path, nil
}

func configFile(path string) *tomlconfig.Builder[SyncConfig] {
	// Windows USERNAME must not override the remote SSH user.
	return tomlconfig.New[SyncConfig]().SetFileName(path).
		SetDefaults(defaultConfig).WithoutEnvironment()
}

func (config SyncConfig) Validate() error {
	if strings.TrimSpace(config.Host) == "" || strings.TrimSpace(config.Username) == "" {
		return errors.New("host and username are required")
	}
	if config.Port < 1 || config.Port > 65535 {
		return errors.New("port must be between 1 and 65535")
	}
	if config.KnownHostsPath == "" || (config.Password == "" && config.KeyPath == "") {
		return errors.New("set known_hosts_path and provide a password or private key")
	}
	if len(config.Targets) == 0 {
		return errors.New("at least one [[targets]] entry is required")
	}
	// Check all targets before modifying the first remote directory.
	for i, target := range config.Targets {
		if strings.TrimSpace(target.From) == "" || strings.TrimSpace(target.To) == "" {
			return fmt.Errorf("target %d requires both from and to", i+1)
		}
		if strings.ContainsAny(target.To, "\x00\r\n") || strings.ContainsRune(target.AfterSync, 0) {
			return fmt.Errorf("invalid character in target %d", i+1)
		}
	}
	return nil
}
