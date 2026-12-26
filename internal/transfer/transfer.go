package transfer

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"time"

	"golang.org/x/crypto/ssh"

	"github.com/Altsync-Technology/Simple-Sync-Go/internal/config"
	"github.com/Altsync-Technology/Simple-Sync-Go/internal/local"
	"github.com/Altsync-Technology/Simple-Sync-Go/internal/remote"
)

type preparedTarget struct {
	target   config.Target
	dir      LocalDir
	previous map[string]string
	digest   string
}

type Options struct {
	Target      string `help:"Select a target by local directory name or configured local path."`
	DryRun      bool   `help:"Preview directories and hooks without connecting or changing files."`
	NoOverwrite bool   `help:"Keep existing files at the destination."`
}

func (cmd Options) prepare(filename string, cfg config.SyncConfig) ([]preparedTarget, error) {
	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	targets, err := cfg.SelectTargets(cmd.Target)
	if err != nil {
		return nil, err
	}
	if slices.ContainsFunc(targets, func(t config.Target) bool { return t.LegacyHook }) {
		fmt.Fprintln(os.Stderr, "Warning: 'after_sync' is deprecated. Use 'after_push' instead.")
	}
	excluded, err := exclusions(filename, cfg)
	if err != nil {
		return nil, err
	}
	var prepared []preparedTarget
	// Select - resolve target paths once, before opening SSH.
	for _, target := range targets {
		root, err := local.Path(target.Local)
		if err != nil {
			return nil, err
		}
		prepared = append(prepared, preparedTarget{target: target, dir: LocalDir{root: root, excluded: excluded}})
	}
	return prepared, nil
}

func (cmd Options) Transfer(ctx context.Context, command, filename string, cfg config.SyncConfig, input *bufio.Scanner) error {
	targets, err := cmd.prepare(filename, cfg)
	if err != nil {
		return err
	}
	if cmd.DryRun {
		for _, item := range targets {
			cmd.preview(item.target, command, cfg.Host)
		}
		return nil
	}
	client, err := remote.Connect(ctx, cfg, input)
	if err != nil {
		return err
	}
	defer remote.Close(client)
	stop := context.AfterFunc(ctx, func() { remote.Close(client) })
	defer stop()
	var revision remote.Revision
	if command == "push" {
		revision = remote.CurrentRevision()
	}
	for _, item := range targets {
		err := item.dir.transfer(ctx, client, input, item.target, command, cmd.NoOverwrite, revision)
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err != nil {
			return fmt.Errorf("%s %q and %q: %w", command, item.dir.root, item.target.Remote, err)
		}
	}
	return nil
}

func exclusions(filename string, cfg config.SyncConfig) ([]string, error) {
	excluded := []string{filename}
	// Select - exclude the same local files in both directions.
	for _, name := range []string{cfg.KeyPath, cfg.KnownHostsPath} {
		if name == "" {
			continue
		}
		path, err := local.Path(name)
		if err != nil {
			return nil, err
		}
		excluded = append(excluded, path)
	}
	return excluded, nil
}

func (cmd Options) preview(target config.Target, command, host string) {
	from, to := target.Local, host+":"+target.Remote
	hook := target.AfterPush
	if command == "pull" {
		from, to = to, from
		hook = target.AfterPull
	}
	fmt.Printf("Would %s %q to %q.\n", command, from, to)
	if cmd.NoOverwrite {
		fmt.Println("Existing files would be kept.")
	}
	if hook != "" {
		fmt.Printf("Would run after_%s: %s\n", command, hook)
	}
}

func (dir LocalDir) transfer(ctx context.Context, client *ssh.Client, input *bufio.Scanner, target config.Target, command string, noOverwrite bool, revision remote.Revision) (err error) {
	if command == "pull" {
		if err := os.MkdirAll(dir.root, 0755); err != nil {
			return err
		}
	}
	info, err := os.Lstat(dir.root)
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return fmt.Errorf("%s is not a directory", dir.root)
	}
	path, err := filepath.EvalSymlinks(dir.root)
	if err != nil {
		return err
	}
	lock, err := local.LockFor(path)
	if err != nil {
		return err
	}
	lockFn := lock.TryRLockContext
	if command == "pull" {
		lockFn = lock.TryLockContext
	}
	_, err = lockFn(ctx, 100*time.Millisecond)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, lock.Close()) }()
	dir.excluded = append(dir.excluded, lock.Path())
	if command == "pull" {
		return dir.pull(ctx, client, target, noOverwrite)
	}
	err = dir.push(ctx, client, input, target, noOverwrite)
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if logErr := revision.RecordPush(client, target.Remote, err); logErr != nil {
		fmt.Fprintln(os.Stderr, "Warning: could not record deployment:", logErr)
	}
	return err
}
