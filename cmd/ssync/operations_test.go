package main

import (
	"os"
	"strings"
	"testing"

	"github.com/Altsync-Technology/Simple-Sync-Go/internal/config"
)

func TestWatchRequiresOneDirection(t *testing.T) {
	t.Chdir(t.TempDir())
	for _, args := range [][]string{{"watch"}, {"watch", "--push", "--pull"}} {
		err := run(args)
		if err == nil || !strings.Contains(err.Error(), "--push") || !strings.Contains(err.Error(), "--pull") {
			t.Fatalf("%v: expected a direction error before config loading, got %v", args, err)
		}
	}
}

func TestConfigSet(t *testing.T) {
	t.Chdir(t.TempDir())
	const original = `# deployment
host = "old.example" # keep
port = 22
username = "deploy"
[commands]
logs = "echo old.example"
`
	for _, name := range []string{"sync.toml", "pet.toml", "pig.toml"} {
		if err := os.WriteFile(name, []byte(original), 0600); err != nil {
			t.Fatal(err)
		}
	}
	const unrelated = "host = 'old.example'\n[other]\n"
	if err := os.WriteFile("unrelated.toml", []byte(unrelated), 0600); err != nil {
		t.Fatal(err)
	}
	set := func(args ...string) {
		t.Helper()
		if err := run(append([]string{"config", "set"}, args...)); err != nil {
			t.Fatal(err)
		}
	}
	check := func(name, host string, port int) {
		t.Helper()
		file, err := config.File(name).Open()
		if err != nil {
			t.Fatal(err)
		}
		if file.Value.Host != host || file.Value.Port != port || file.Value.Commands["logs"] != "echo old.example" {
			t.Fatalf("wrong update to %s", name)
		}
		data, err := os.ReadFile(name)
		if err != nil || !strings.Contains(string(data), "# keep") {
			t.Fatal("comment lost")
		}
	}
	set("host", "default.example")
	check("sync.toml", "default.example", 22)
	check("pet.toml", "old.example", 22)
	if err := run([]string{"config", "set", "host", "bad", "-P", "p"}); err == nil || !strings.Contains(err.Error(), "ambiguous") {
		t.Fatalf("expected ambiguous prefix: %v", err)
	}
	set("port", "2222", "-P", "pe")
	check("pet.toml", "old.example", 2222)
	set("host", "new.example", "--from", "old.example", "--dry-run")
	check("pig.toml", "old.example", 22)
	set("host", "new.example", "--from", "old.example")
	check("pet.toml", "new.example", 2222)
	check("pig.toml", "new.example", 22)
	check("sync.toml", "default.example", 22)
	for _, key := range []string{"targets", "invalid", "port"} {
		if err := run([]string{"config", "set", key, "70000"}); err == nil {
			t.Errorf("accepted invalid setting %s", key)
		}
	}
	if data, err := os.ReadFile("unrelated.toml"); err != nil || string(data) != unrelated {
		t.Fatal("modified unrelated TOML")
	}
}
