package transfer

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"time"

	"golang.org/x/crypto/ssh"

	"github.com/Altsync-Technology/Simple-Sync-Go/internal/config"
	"github.com/Altsync-Technology/Simple-Sync-Go/internal/local"
	"github.com/Altsync-Technology/Simple-Sync-Go/internal/remote"
)

type watchedTarget struct {
	target   config.Target
	dir      LocalDir
	previous map[string]string
}

func (options Options) Watch(ctx context.Context, cfg config.SyncConfig, filename string, pull bool) error {
	if err := cfg.Validate(); err != nil {
		return err
	}
	targets, err := cfg.SelectTargets(options.Target)
	if err != nil {
		return err
	}
	excluded, err := exclusions(filename, cfg)
	if err != nil {
		return err
	}
	var watched []watchedTarget
	// Select - retain each baseline across SSH reconnects.
	for _, target := range targets {
		root, err := local.Path(target.Local)
		if err != nil {
			return err
		}
		watched = append(watched, watchedTarget{target: target, dir: LocalDir{root: root, excluded: excluded}})
	}
	input := bufio.NewScanner(os.Stdin)
	for {
		client, err := remote.Connect(ctx, cfg, input)
		if err == nil {
			err = watchConnected(ctx, client, input, watched, pull)
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if !remote.Disconnected(err) {
			return err
		}
		fmt.Fprintln(os.Stderr, "Watch disconnected. Reconnecting in 2 seconds...")
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(2 * time.Second):
		}
	}
}

func watchConnected(ctx context.Context, client *ssh.Client, input *bufio.Scanner, watched []watchedTarget, pull bool) error {
	defer client.Close()
	stop := context.AfterFunc(ctx, func() { client.Close() })
	defer stop()
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	for {
		for i := range watched {
			if err := watched[i].check(client, input, pull); err != nil {
				return fmt.Errorf("watch %s: %w", watched[i].target.Local, err)
			}
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-tick.C:
		}
	}
}

func (w *watchedTarget) check(client *ssh.Client, input *bufio.Scanner, pull bool) error {
	command, source := "push", w.dir.root
	scan := w.dir.snapshot
	if pull {
		command, source = "pull", w.target.Remote
		scan = func() (map[string]string, error) { return w.remoteSnapshot(client) }
	}
	current, err := scan()
	if err != nil {
		return err
	}
	if w.previous == nil {
		w.previous = current
		fmt.Printf("Watching %s for %s. Press Ctrl+C to stop.\n", source, command)
		return nil
	}
	if maps.Equal(current, w.previous) {
		return nil
	}
	if !pull {
		// Coalesce editor saves before packaging the batch.
		time.Sleep(350 * time.Millisecond)
		current, err = scan()
		if err != nil {
			return err
		}
	}
	dir := w.dir
	dir.changed = make(map[string]bool)
	// Where - propagate additions and changes, never deletions.
	for name, stamp := range current {
		if w.previous[name] != stamp {
			dir.changed[name] = true
		}
	}
	if len(dir.changed) > 0 {
		if err := dir.transfer(client, input, w.target, command, false); err != nil {
			return err
		}
	}
	w.previous = current
	return nil
}

func (dir LocalDir) snapshot() (map[string]string, error) {
	files := make(map[string]string)
	err := filepath.WalkDir(dir.root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil || dir.isExcluded(path) {
			return err
		}
		if entry.IsDir() {
			if path != dir.root {
				files[path] = "d"
			}
			return nil
		}
		if path == dir.root || !entry.Type().IsRegular() {
			return fmt.Errorf("unsupported watch path %s", path)
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		files[path] = fmt.Sprintf("%d:%d:%d", info.ModTime().UnixNano(), info.Size(), info.Mode())
		return nil
	})
	return files, err
}

func (w *watchedTarget) remoteSnapshot(client *ssh.Client) (map[string]string, error) {
	session, err := client.NewSession()
	if err != nil {
		return nil, err
	}
	defer session.Close()
	session.Stderr = os.Stderr
	command := "CDPATH='' cd " + remote.Path(w.target.Remote) +
		` && flock -s . find . -mindepth 1 -type d -printf '%P\0d\0' -o -printf '%P\0%y%T@:%s:%m\0'`
	out, err := session.Output(command)
	if err != nil {
		return nil, err
	}
	files := make(map[string]string)
	for data := string(out); data != ""; {
		name, rest, ok := strings.Cut(data, "\x00")
		stamp, tail, complete := strings.Cut(rest, "\x00")
		if !ok || !complete || !fs.ValidPath(name) || name == "." {
			return nil, errors.New("invalid remote file listing")
		}
		if !w.dir.isExcluded(filepath.Join(w.dir.root, filepath.FromSlash(name))) {
			files[name] = stamp
		}
		data = tail
	}
	return files, nil
}
