package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Altsync-Technology/Simple-Sync-Go/internal/config"
)

func TestInitFillsMissingKeys(t *testing.T) {
	path := filepath.Join(t.TempDir(), "app.toml")
	const original = `# custom deployment
host = "example.org" # keep this
password = ""
custom = "preserved"

[[targets]]
from = "./dist"
to = "/www"
after_sync = "echo deployed"

[[targets]]
local = "./data"
remote = "/srv/data"
after_push = ""
after_sync = "must not run"
after_pull = "echo downloaded"

[commands]
logs = "cd ~/some && docker compose logs -f"
`
	if err := os.WriteFile(path, []byte(original), 0600); err != nil {
		t.Fatal(err)
	}
	if err := run([]string{"-f", path, "init", "-u", "deploy", "-pd", "ignored"}); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"# custom deployment", "# keep this", `custom = "preserved"`, "key_path", "known_hosts_path", "passphrase"} {
		if !strings.Contains(string(data), want) {
			t.Errorf("missing %q", want)
		}
	}
	for _, name := range []string{"local", "remote", "after_push", "after_pull"} {
		if strings.Count(string(data), name+" =") != 2 {
			t.Errorf("expected one %q per target", name)
		}
	}
	file, err := config.File(path).Open()
	if err != nil {
		t.Fatal(err)
	}
	config := file.Value
	if config.Host != "example.org" || config.Username != "deploy" || config.Password != "" ||
		len(config.Targets) != 2 || config.Targets[0].AfterPush != "echo deployed" ||
		config.Targets[1].AfterPush != "" || config.Targets[1].AfterPull != "echo downloaded" ||
		config.Commands["logs"] != "cd ~/some && docker compose logs -f" {
		t.Fatal("existing settings changed or missing settings were not filled")
	}
	if err := run([]string{"init", "-P", path}); err != nil {
		t.Fatal(err)
	}
	again, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(data, again) {
		t.Fatal("a second init changed a complete config")
	}
	for _, command := range []string{"sync", "push", "pull"} {
		if err := run([]string{command, "--dry-run", "--target", "dist", "-P", path, "--no-overwrite"}); err != nil {
			t.Fatal(err)
		}
	}
	if err := run([]string{"-f", path, "pull", "--target", "missing", "--dry-run"}); err == nil {
		t.Fatal("unknown target was accepted")
	}
}

func TestInitInlineTargets(t *testing.T) {
	path := filepath.Join(t.TempDir(), "test.toml")
	const data = `targets = [{from = "a", to = "b"}, {local = "c", remote = "d"}]`
	if err := os.WriteFile(path, []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
	if err := run([]string{"init", "-f", path, "-t", "a:b:deploy"}); err != nil {
		t.Fatal(err)
	}
	file, err := config.File(path).Open()
	if err != nil {
		t.Fatal(err)
	}
	targets := file.Value.Targets
	if len(targets) != 2 || targets[0].AfterPush != "deploy" || targets[1].AfterPush != "" || targets[1].Local != "c" {
		t.Fatalf("unexpected targets: %+v", targets)
	}
}

func TestInitRejectsInvalidTOML(t *testing.T) {
	path := filepath.Join(t.TempDir(), config.CONFIG_NAME)
	for _, data := range []string{"host = [", "port = false", "host='a'\nhost='b'"} {
		if err := os.WriteFile(path, []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
		if err := run([]string{"init", "-f", path}); err == nil {
			t.Fatal("invalid config was accepted")
		}
		got, err := os.ReadFile(path)
		if err != nil || string(got) != data {
			t.Fatal("invalid config was modified")
		}
	}
}
