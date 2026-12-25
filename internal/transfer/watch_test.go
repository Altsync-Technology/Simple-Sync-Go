package transfer

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/fsnotify/fsnotify"

	"github.com/Altsync-Technology/Simple-Sync-Go/internal/config"
	"github.com/Altsync-Technology/Simple-Sync-Go/internal/local"
	"github.com/Altsync-Technology/Simple-Sync-Go/internal/remote"
)

func TestDirectoryRecovery(t *testing.T) {
	root := filepath.Join(t.TempDir(), "dist")
	watcher, err := fsnotify.NewWatcher()
	if err != nil {
		t.Fatal(err)
	}
	defer watcher.Close()
	w := preparedTarget{dir: LocalDir{root: root}}
	checkFn := func() error { return w.check(t.Context(), nil, nil, watcher, &remote.Revision{}) }
	if err := checkFn(); !errors.Is(err, ErrSourceChanged) {
		t.Fatal(err)
	}
	if err := os.Mkdir(root, 0700); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(root, "existing")
	if err := os.WriteFile(file, []byte("old"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := checkFn(); err != nil || w.previous[file] == "" {
		t.Fatalf("baseline: %v", err)
	}
	if err := os.Remove(file); err != nil {
		t.Fatal(err)
	}
	if err := checkFn(); err != nil || len(w.previous) != 0 {
		t.Fatalf("deletion: %v", err)
	}
}

func TestCancelLockedTransfer(t *testing.T) {
	path, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	lock, err := local.LockFor(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := lock.Lock(); err != nil {
		t.Fatal(err)
	}
	defer lock.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
	defer cancel()
	dir := LocalDir{root: path}
	err = dir.transfer(ctx, nil, nil, config.Target{}, "push", false, remote.Revision{})
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("lock did not respect cancellation: %v", err)
	}
}
