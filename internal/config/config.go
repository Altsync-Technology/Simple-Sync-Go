package config

import (
	"errors"
	"fmt"
	"strings"

	tomlconfig "github.com/Altsync-Technology/Toml-Config-Manager-GO"
)

const CONFIG_NAME = "sync.toml"

type SyncConfig struct {
	Host     string `toml:"host" short:"h" default:"127.0.0.1" help:"Hostname or IP address."`
	Port     int    `toml:"port" short:"p" default:"${sshPort}" help:"SSH port."`
	Username string `toml:"username" short:"u" default:"root" help:"SSH username."`
	// Prefer SSH keys. The config file stores passwords in plain text.
	Password       string            `toml:"password" aliases:"pd" help:"SSH password (-pd). Avoid plaintext passwords. Prefer SSH keys."`
	KeyPath        string            `toml:"key_path" name:"keypath" short:"k" default:"${keyPath}" help:"Private key file."`
	Passphrase     string            `toml:"passphrase" aliases:"ph" help:"Private key passphrase (-ph)."`
	KnownHostsPath string            `toml:"known_hosts_path" name:"knownhosts" aliases:"kh" default:"${knownHosts}" help:"OpenSSH known_hosts file (-kh)."`
	Commands       map[string]string `toml:"commands" kong:"-"`
	Tunnels        map[string]string `toml:"tunnels" kong:"-"`
	Targets        []Target          `toml:"targets" short:"t" sep:"none" default:"./:/root/target" placeholder:"TARGET" help:"LocalDir:RemoteDir[:AfterPush]. Repeat for multiple targets."`
}

func Default() SyncConfig {
	return SyncConfig{
		Port:           22,
		KeyPath:        "~/.ssh/id_ed25519",
		KnownHostsPath: "~/.ssh/known_hosts",
	}
}

func File(path string) *tomlconfig.Builder[SyncConfig] {
	// Windows USERNAME must not override the remote SSH user.
	return tomlconfig.New[SyncConfig]().SetFileName(path).
		SetDefaults(Default).WithoutEnvironment()
}

func (config SyncConfig) ValidateSSH() error {
	if strings.TrimSpace(config.Host) == "" || strings.TrimSpace(config.Username) == "" {
		return errors.New("host and username are required")
	}
	if config.Port < 1 || config.Port > 65535 {
		return errors.New("port must be between 1 and 65535")
	}
	if strings.TrimSpace(config.KnownHostsPath) == "" || (config.Password == "" && config.KeyPath == "") {
		return errors.New("set known_hosts_path and provide a password or private key")
	}
	return nil
}

func (config SyncConfig) Validate() error {
	if err := config.ValidateSSH(); err != nil {
		return err
	}
	if len(config.Targets) == 0 {
		return errors.New("at least one [[targets]] entry is required")
	}
	// Check all targets before modifying any directory.
	for i, target := range config.Targets {
		if strings.TrimSpace(target.Local) == "" || strings.TrimSpace(target.Remote) == "" {
			return fmt.Errorf("target %d requires both local and remote", i+1)
		}
		if strings.ContainsAny(target.Remote, "\x00\r\n") || strings.ContainsRune(target.Local, 0) ||
			strings.ContainsRune(target.AfterPush, 0) || strings.ContainsRune(target.AfterPull, 0) {
			return fmt.Errorf("invalid character in target %d", i+1)
		}
	}
	return nil
}
