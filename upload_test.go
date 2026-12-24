package main

import (
	"bytes"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"
)

func TestReceiver(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("the receiver runs on Linux")
	}
	for _, name := range []string{"sh", "flock", "unzip", "mktemp", "tail"} {
		if _, err := exec.LookPath(name); err != nil {
			t.Skipf("missing receiver dependency: %s", name)
		}
	}
	t.Setenv("SHELL", "/bin/sh")
	source := Source{root: t.TempDir()}
	if err := os.WriteFile(filepath.Join(source.root, "index"), []byte("ok"), 0600); err != nil {
		t.Fatal(err)
	}
	var archive bytes.Buffer
	if err := source.writeZIP(&archive); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(t.TempDir(), "site's $content")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	target := Target{
		To: dir,
		// A second lock must fail for the full duration of the hook.
		AfterSync: "if flock -n . true; then exit 13; fi; cat index > 'hook output'",
	}
	checkReceiver(t, target, archive.Bytes())
}

func checkReceiver(t *testing.T, target Target, archive []byte) {
	t.Helper()
	command := target.receiveCommand()
	incomplete := exec.Command("sh", "-c", command)
	incomplete.Stdin = bytes.NewReader(archive[:len(archive)-1])
	if output, err := incomplete.CombinedOutput(); err == nil ||
		!bytes.Contains(output, []byte("Incomplete upload")) {
		t.Fatalf("truncated upload: %s, %v", output, err)
	}
	if _, err := os.Stat(filepath.Join(target.To, "index")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("truncated ZIP was extracted: %v", err)
	}
	complete := exec.Command("sh", "-c", command)
	complete.Stdin = bytes.NewReader(archive)
	if output, err := complete.CombinedOutput(); err != nil {
		t.Fatalf("receiver: %s, %v", output, err)
	}
	content, err := os.ReadFile(filepath.Join(target.To, "hook output"))
	if err != nil || string(content) != "ok" {
		t.Errorf("unexpected hook output %q, %v", content, err)
	}
}
