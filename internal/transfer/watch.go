package transfer

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/fsnotify/fsnotify"
	"golang.org/x/crypto/ssh"

	"github.com/Altsync-Technology/Simple-Sync-Go/internal/config"
	"github.com/Altsync-Technology/Simple-Sync-Go/internal/remote"
)

var ErrSourceChanged = errors.New("source changed during transfer")

func (options Options) Watch(ctx context.Context, cfg config.SyncConfig, filename string, pull bool) error {
	watched, err := options.prepare(filename, cfg)
	if err != nil {
		return err
	}
	return remote.Run(ctx, cfg, false, func(ctx context.Context, client *ssh.Client) error {
		return watchConnected(ctx, client, watched, pull)
	})
}

func watchConnected(ctx context.Context, client *ssh.Client, watched []preparedTarget, pull bool) (err error) {
	var watcher *fsnotify.Watcher
	var events <-chan fsnotify.Event
	var failures <-chan error
	interval := time.Second
	if !pull {
		watcher, err = fsnotify.NewBufferedWatcher(1024)
		if err != nil {
			return err
		}
		defer func() { err = errors.Join(err, watcher.Close()) }()
		events, failures = watcher.Events, watcher.Errors
		interval = 30 * time.Second
	}
	input := bufio.NewScanner(os.Stdin)
	timer := time.NewTimer(0)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case _, ok := <-events:
			if !ok {
				return errors.New("file watcher stopped")
			}
			timer.Reset(350 * time.Millisecond)
			continue
		case err, ok := <-failures:
			if !ok {
				return errors.New("file watcher stopped")
			}
			if !errors.Is(err, fsnotify.ErrEventOverflow) {
				return err
			}
		case <-timer.C:
		}
		delay := interval
		var revision remote.Revision
		for i := range watched {
			w := &watched[i]
			err := w.check(ctx, client, input, watcher, &revision)
			if errors.Is(err, ErrSourceChanged) {
				delay = time.Second
				continue
			}
			if err != nil {
				return fmt.Errorf("watch %s: %w", w.target.Local, err)
			}
		}
		timer.Reset(delay)
	}
}

func (w *preparedTarget) check(ctx context.Context, client *ssh.Client, input *bufio.Scanner, watcher *fsnotify.Watcher, revision *remote.Revision) error {
	command, source := "push", w.dir.root
	var current map[string]string
	var digest string
	var err error
	if watcher == nil {
		command, source = "pull", w.target.Remote
		current, digest, err = w.remoteSnapshot(client)
	} else {
		current, err = w.dir.snapshot(watcher)
	}
	if err != nil || current == nil {
		return err
	}
	if w.previous == nil {
		fmt.Printf("Watching %s for %s. Press Ctrl+C to stop.\n", source, command)
		w.previous, w.digest = current, digest
		return nil
	}
	if maps.Equal(current, w.previous) {
		w.digest = digest
		return nil
	}
	dir := w.dir
	dir.changed = make(map[string]bool)
	// Where - propagate additions and changes, never deletions.
	for name, stamp := range current {
		if w.previous[name] != stamp {
			dir.changed[name] = true
		}
	}
	if len(dir.changed) == 0 {
		w.previous, w.digest = current, digest
		return nil
	}
	if command == "push" && revision.Commit == "" {
		*revision = remote.CurrentRevision()
	}
	err = dir.transfer(ctx, client, input, w.target, command, false, *revision)
	var exit *ssh.ExitError
	if command == "pull" && errors.As(err, &exit) {
		// Retry a failed tar only when the source changed during the transfer.
		_, latest, scanErr := w.remoteSnapshot(client)
		if errors.Is(scanErr, ErrSourceChanged) || scanErr == nil && latest != digest {
			return ErrSourceChanged
		}
	}
	if err != nil {
		return err
	}
	w.previous, w.digest = current, digest
	return nil
}

func (dir LocalDir) snapshot(watcher *fsnotify.Watcher) (map[string]string, error) {
	files := make(map[string]string)
	err := filepath.WalkDir(dir.root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil || dir.isExcluded(path) {
			return err
		}
		if entry.IsDir() {
			if err := watcher.Add(path); err != nil {
				return err
			}
			if path != dir.root {
				files[path] = "d"
			}
			return nil
		}
		if path == dir.root || !entry.Type().IsRegular() {
			return fmt.Errorf("unsupported watch path %s", path)
		}
		isConfig, err := config.IsSyncFile(path)
		if err != nil || isConfig {
			return err
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		files[path] = fmt.Sprintf("%d:%d:%d", info.ModTime().UnixNano(), info.Size(), info.Mode())
		return nil
	})
	if errors.Is(err, os.ErrNotExist) {
		return nil, ErrSourceChanged
	}
	return files, err
}

// Return a digest on idle polls. Send the listing only when it changes.
const remoteScan = `set -e
list() {
  find . -ignore_readdir_race -mindepth 1 -type d -printf '%P\0d\0' -o -printf '%P\0%y%T@:%s:%m\0'
}
hash=$(list | sha256sum)
printf '%s\n' "$hash"
if [ "$hash" != "$1" ]; then list; fi`

func (w *preparedTarget) remoteSnapshot(client *ssh.Client) (files map[string]string, digest string, err error) {
	session, err := client.NewSession()
	if err != nil {
		return nil, "", err
	}
	defer remote.Close(session)
	session.Stderr = os.Stderr
	path := remote.Path(w.target.Remote)
	command := "if [ ! -e " + path + " ]; then exit 72; fi; CDPATH='' cd " + path +
		" && flock -s . sh -c " + remote.Quote(remoteScan) + " ssync " + remote.Quote(w.digest)
	out, err := session.Output(command)
	var exit *ssh.ExitError
	if errors.As(err, &exit) && exit.ExitStatus() == 72 {
		return nil, "", ErrSourceChanged
	}
	if err != nil {
		return nil, "", err
	}
	hash, listing, ok := bytes.Cut(out, []byte("\n"))
	if !ok || len(hash) < 64 {
		return nil, "", errors.New("invalid remote digest")
	}
	digest = string(hash)
	if digest == w.digest {
		return nil, digest, nil
	}
	// A file may change between the checksum and listing commands.
	if fmt.Sprintf("%x  -", sha256.Sum256(listing)) != digest {
		digest = ""
	}
	files = make(map[string]string)
	for data := string(listing); data != ""; {
		name, rest, ok := strings.Cut(data, "\x00")
		stamp, tail, complete := strings.Cut(rest, "\x00")
		if !ok || !complete || !fs.ValidPath(name) || name == "." {
			return nil, "", errors.New("invalid remote file listing")
		}
		if !w.dir.isExcluded(filepath.Join(w.dir.root, filepath.FromSlash(name))) {
			files[name] = stamp
		}
		data = tail
	}
	return files, digest, nil
}
