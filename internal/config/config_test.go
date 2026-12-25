package config

import (
	"os"
	"path/filepath"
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
			path, err := Path(tt.name)
			if err != nil {
				t.Fatal(err)
			}
			if path != tt.want {
				t.Errorf("path = %q, want %q", path, tt.want)
			}
		})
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
after_sync = "echo deployed"
`
	if err := os.WriteFile(path, []byte(LEGACY), 0600); err != nil {
		t.Fatal(err)
	}
	file, err := File(path).Open()
	if err != nil {
		t.Fatal(err)
	}
	config := file.Value
	if err := config.Validate(); err != nil {
		t.Fatal(err)
	}
	if len(config.Targets) != 1 || config.Targets[0].Local != "./dist" || config.Targets[0].Remote != "/srv/site" ||
		config.Targets[0].AfterPush != "echo deployed" || config.Targets[0].AfterPull != "" {
		t.Errorf("unexpected targets: %+v", config.Targets)
	}
}
