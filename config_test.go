package main

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestConfigPaths(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	home, err := os.UserHomeDir()
	if err != nil {
		t.Fatal(err)
	}
	tests := []struct{ name, want string }{
		{".", filepath.Join(dir, CONFIG_NAME)},
		{dir, filepath.Join(dir, CONFIG_NAME)},
		{"custom.toml", filepath.Join(dir, "custom.toml")},
		{"~/example.toml", filepath.Join(home, "example.toml")},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			path, err := configPath(tt.name)
			if err != nil {
				t.Fatal(err)
			}
			if path != tt.want {
				t.Errorf("path = %q, want %q", path, tt.want)
			}
		})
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
	if err := run([]string{"init", "-P", dir}); !errors.Is(err, os.ErrExist) {
		t.Errorf("expected exclusive creation, got %v", err)
	}
	t.Setenv("Username", "local-user")
	file, err := configFile(filepath.Join(dir, CONFIG_NAME)).Open()
	if err != nil {
		t.Fatal(err)
	}
	want := SyncConfig{
		Host: "example.org", Port: 2222, Username: "deploy", KeyPath: "./key",
		KnownHostsPath: "known_hosts", Passphrase: "sample",
		Targets: []Target{
			{From: `C:\build\dist`, To: "/srv/site", AfterSync: "echo 'a:b'"},
			{From: "./assets", To: "/srv/assets"},
		},
	}
	if !reflect.DeepEqual(file.Value, want) {
		t.Errorf("loaded config = %+v, want %+v", file.Value, want)
	}
}

func TestLoadLegacyConfig(t *testing.T) {
	path := filepath.Join(t.TempDir(), CONFIG_NAME)
	const LEGACY = `host = "localhost"
port = 22
username = "deploy"
key_path = "~/.ssh/id_ed25519"
known_hosts_path = "~/.ssh/known_hosts"

[[targets]]
from = "./dist"
to = "/srv/site"
`
	if err := os.WriteFile(path, []byte(LEGACY), 0600); err != nil {
		t.Fatal(err)
	}
	file, err := configFile(path).Open()
	if err != nil {
		t.Fatal(err)
	}
	config := file.Value
	if err := config.Validate(); err != nil {
		t.Fatal(err)
	}
	if len(config.Targets) != 1 || config.Targets[0] != (Target{From: "./dist", To: "/srv/site"}) {
		t.Errorf("unexpected targets: %+v", config.Targets)
	}
}

func TestSyncRequiresExistingConfig(t *testing.T) {
	path := filepath.Join(t.TempDir(), CONFIG_NAME)
	if err := run([]string{"sync", "-P", path}); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected missing config, got %v", err)
	}
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("sync created a config file: %v", err)
	}
}
