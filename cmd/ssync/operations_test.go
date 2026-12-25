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
	const unrelated = "host = 'old.example'\n[commands]\nbuild = 'other'\n"
	if err := os.WriteFile("unrelated.toml", []byte(unrelated), 0600); err != nil {
		t.Fatal(err)
	}
	setFn := func(args ...string) {
		t.Helper()
		if err := run(append([]string{"config", "set"}, args...)); err != nil {
			t.Fatal(err)
		}
	}
	checkFn := func(name, host string, port int) {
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
	setFn("host", "default.example")
	checkFn("sync.toml", "default.example", 22)
	checkFn("pet.toml", "old.example", 22)
	if err := run([]string{"config", "set", "host", "bad", "-P", "p"}); err == nil || !strings.Contains(err.Error(), "ambiguous") {
		t.Fatalf("expected ambiguous prefix: %v", err)
	}
	setFn("port", "2222", "-P", "pe")
	checkFn("pet.toml", "old.example", 2222)
	setFn("host", "new.example", "--from", "old.example", "--dry-run")
	checkFn("pig.toml", "old.example", 22)
	setFn("host", "new.example", "--from", "old.example")
	checkFn("pet.toml", "new.example", 2222)
	checkFn("pig.toml", "new.example", 22)
	checkFn("sync.toml", "default.example", 22)
	for _, key := range []string{"targets", "invalid", "port"} {
		if err := run([]string{"config", "set", key, "70000"}); err == nil {
			t.Errorf("accepted invalid setting %s", key)
		}
	}
	if data, err := os.ReadFile("unrelated.toml"); err != nil || string(data) != unrelated {
		t.Fatal("modified unrelated TOML")
	}
}

func TestBatchPreflight(t *testing.T) {
	t.Chdir(t.TempDir())
	for name, data := range map[string]string{"a.toml": "host='a'\nusername='user'", "z.toml": "host='a'\nport = ["} {
		if err := os.WriteFile(name, []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	args := []string{"config", "set", "host", "b", "--from", "a"}
	if err := run(args); err == nil || !strings.Contains(err.Error(), "z.toml") {
		t.Fatalf("invalid TOML: %v", err)
	}
	file, err := config.File("a.toml").Open()
	if err != nil || file.Value.Host != "a" {
		t.Fatal("partial migration", err)
	}
	if err := os.Remove("z.toml"); err != nil {
		t.Fatal(err)
	}
	if err := run(args); err != nil {
		t.Fatal(err)
	}
	if err := file.Reload(); err != nil || file.Value.Host != "b" {
		t.Fatal("SSH-only config skipped", err)
	}
	for _, key := range []string{"known_hosts_path", "key_path", "username", "host"} {
		if err := run([]string{"config", "set", key, "", "-P", "a.toml"}); err == nil {
			t.Errorf("cleared %s", key)
		}
	}
}

func TestExecConfigArguments(t *testing.T) {
	for _, args := range [][]string{
		{"exec", "logs", "-P", "pet.toml"},
		{"exec", "logs", "--path=pet.toml"},
		{"exec", "-P", "pet.toml", "logs"},
	} {
		got := legacyArgs(args)
		if strings.Join(got, " ") != "exec -P pet.toml logs" && strings.Join(got, " ") != "exec --path pet.toml logs" {
			t.Errorf("unexpected arguments: %q", got)
		}
	}
	if got := legacyArgs([]string{"exec", "logs", "--", "-P", "remote", "--no-keepalive"}); strings.Join(got, " ") != "exec logs -P remote --no-keepalive" {
		t.Fatal(got)
	}
}
