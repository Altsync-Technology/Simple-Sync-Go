package main

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/Altsync-Technology/Simple-Sync-Go/internal/config"
)

func TestConfigPrefixes(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	for _, name := range []string{"pet.toml", "pets.txt"} {
		if err := os.WriteFile(name, []byte("host='example.org'"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if err := run([]string{"init", "-f", "p"}); err != nil {
		t.Fatal(err)
	}
	if err := run([]string{"push", "-f", "p", "--dry-run"}); err != nil {
		t.Fatal(err)
	}
	if err := run([]string{"init", "-f", "pig.toml"}); err != nil {
		t.Fatal(err)
	}
	err := run([]string{"push", "-f", "p", "--dry-run"})
	if err == nil || !strings.Contains(err.Error(), "pet.toml") || !strings.Contains(err.Error(), "pig.toml") {
		t.Fatalf("ambiguous prefix should list both filenames: %v", err)
	}
	for prefix, want := range map[string]string{"pe": "pet.toml", "pi": "pig.toml", "pet.toml": "pet.toml"} {
		got, err := config.ResolveFile(filepath.Join(dir, prefix))
		if err != nil || got != filepath.Join(dir, want) {
			t.Fatalf("prefix %q resolved to %q: %v", prefix, got, err)
		}
	}
	if err := run([]string{"-f", "pe", "pull", "--dry-run"}); err != nil {
		t.Fatal(err)
	}
	if err := run([]string{"init", "-f", "missing"}); err == nil {
		t.Fatal("a missing prefix must not create an extensionless file")
	}
	if got, err := config.Path("pe"); err != nil || got != filepath.Join(dir, "pe") {
		t.Fatalf("legacy path was treated as a prefix: %q, %v", got, err)
	}
}

func TestExecCommands(t *testing.T) {
	cfg := config.SyncConfig{Commands: map[string]string{"logs": "cd ~/some && docker compose logs -f"}}
	cmd := ExecCommand{Args: []string{"logs", "--tail", "10", "site's worker"}}
	got, err := cmd.resolve(cfg)
	if err != nil || got != `cd ~/some && docker compose logs -f '--tail' '10' 'site'\''s worker'` {
		t.Fatalf("unexpected command %q: %v", got, err)
	}
	args := legacyArgs([]string{"-f", "pe", "exec", "docker", "compose", "logs", "-f", "--no-keepalive"})
	want := []string{"-f", "pe", "exec", "--no-keepalive", "docker", "compose", "logs", "-f"}
	if !reflect.DeepEqual(args, want) {
		t.Fatalf("remote arguments changed: %q", args)
	}
}

func TestInitAndLoad(t *testing.T) {
	dir := t.TempDir()
	err := run([]string{
		"init", "-P", dir, "host", "example.org", "-p", "2222", "-u", "deploy",
		"-k", "./key", "-kh", "known_hosts", "--passphrase", "sample",
		"-t", `C:\build\dist:/srv/site:echo 'a:b'`, "targets", "./assets:/srv/assets",
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := run([]string{"init", "-P", dir}); err != nil {
		t.Fatal(err)
	}
	t.Setenv("Username", "local-user")
	file, err := config.File(filepath.Join(dir, config.CONFIG_NAME)).Open()
	if err != nil {
		t.Fatal(err)
	}
	want := config.SyncConfig{
		Host: "example.org", Port: 2222, Username: "deploy", KeyPath: "./key",
		Commands:       map[string]string{},
		KnownHostsPath: "known_hosts", Passphrase: "sample",
		Targets: []config.Target{
			{Local: `C:\build\dist`, Remote: "/srv/site", AfterPush: "echo 'a:b'"},
			{Local: "./assets", Remote: "/srv/assets"},
		},
	}
	if !reflect.DeepEqual(file.Value, want) {
		t.Errorf("loaded config = %+v, want %+v", file.Value, want)
	}
}

func TestSyncRequiresExistingConfig(t *testing.T) {
	path := filepath.Join(t.TempDir(), config.CONFIG_NAME)
	if err := run([]string{"sync", "-P", path}); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected missing config, got %v", err)
	}
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("sync created a config file: %v", err)
	}
}

func TestInitAliases(t *testing.T) {
	path := filepath.Join(t.TempDir(), "custom.toml")
	err := run([]string{
		"init", "path", path, "-h", "example.org", "-p=2222", "-pd", "-secret",
		"-ph", "a=b", "-kh", "known hosts", "--username=host",
		"-t", `C:\build\dist:/srv/site:echo 'a,b:c'`,
	})
	if err != nil {
		t.Fatal(err)
	}
	file, err := config.File(path).Open()
	if err != nil {
		t.Fatal(err)
	}
	cfg := file.Value
	if cfg.Host != "example.org" || cfg.Port != 2222 || cfg.Username != "host" ||
		cfg.Password != "-secret" || cfg.Passphrase != "a=b" || cfg.KnownHostsPath != "known hosts" {
		t.Fatal("option aliases or literal option values did not round-trip")
	}
	want := config.Target{Local: `C:\build\dist`, Remote: "/srv/site", AfterPush: "echo 'a,b:c'"}
	if len(cfg.Targets) != 1 || cfg.Targets[0] != want {
		t.Fatalf("targets = %+v", cfg.Targets)
	}
}

func TestInitDefaultsAndValidation(t *testing.T) {
	dir := t.TempDir()
	for _, options := range [][]string{
		{"-p", "65536"}, {"-p", "invalid"}, {"-h", " "}, {"-t", "from:"}, {"-t", "from:to\ninvalid"},
	} {
		if err := run(append([]string{"init", "-P", dir}, options...)); err == nil {
			t.Fatalf("accepted invalid arguments %q", options)
		}
	}
	if err := run([]string{"init", "--path=" + dir}); err != nil {
		t.Fatal(err)
	}
	file, err := config.File(filepath.Join(dir, config.CONFIG_NAME)).Open()
	if err != nil {
		t.Fatal(err)
	}
	want := config.SyncConfig{Port: 22, KeyPath: "~/.ssh/id_ed25519", KnownHostsPath: "~/.ssh/known_hosts"}
	want.Commands = map[string]string{}
	want.Host, want.Username = "127.0.0.1", "root"
	want.Targets = []config.Target{{Local: "./", Remote: "/root/target"}}
	if !reflect.DeepEqual(file.Value, want) {
		t.Fatalf("unexpected defaults: %+v", file.Value)
	}
}
