package transfer

import (
	"archive/tar"
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"

	"golang.org/x/crypto/ssh"

	"github.com/Altsync-Technology/Simple-Sync-Go/internal/config"
	"github.com/Altsync-Technology/Simple-Sync-Go/internal/remote"
)

func sendCommand(target config.Target) string {
	return "CDPATH='' cd " + remote.Path(target.Remote) + " && flock -s . tar -cf - ."
}

func (dir LocalDir) pull(ctx context.Context, client *ssh.Client, target config.Target, noOverwrite bool) error {
	fmt.Printf("Downloading %s to %s...\n", target.Remote, dir.root)
	session, err := client.NewSession()
	if err != nil {
		return err
	}
	defer remote.Close(session)
	session.Stderr = os.Stderr
	output, err := session.StdoutPipe()
	if err != nil {
		return err
	}
	command := sendCommand(target)
	if dir.changed != nil {
		var names strings.Builder
		// Select - pass literal names to tar, including names with spaces.
		for name := range dir.changed {
			names.WriteString("./" + name + "\x00")
		}
		session.Stdin = strings.NewReader(names.String())
		command = "CDPATH='' cd " + remote.Path(target.Remote) + " && flock -s . tar -cf - --no-recursion --null -T -"
	}
	if err := session.Start(command); err != nil {
		return err
	}
	if err := dir.receive(output, session.Wait, noOverwrite); err != nil {
		return err
	}
	if target.AfterPull == "" {
		return nil
	}
	fmt.Println("Running after_pull...")
	var hook *exec.Cmd
	if runtime.GOOS == "windows" {
		hook = exec.CommandContext(ctx, "cmd.exe", "/D", "/C", target.AfterPull)
	} else {
		hook = exec.CommandContext(ctx, "/bin/sh", "-c", target.AfterPull)
	}
	hook.Dir, hook.Stdout, hook.Stderr = dir.root, os.Stdout, os.Stderr
	return hook.Run()
}

func (dir LocalDir) receive(input io.Reader, wait func() error, noOverwrite bool) (err error) {
	root, err := os.OpenRoot(dir.root)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, root.Close()) }()

	// Commit files only after tar has exited successfully.
	tmp := ".ssync-" + rand.Text()
	if err := root.Mkdir(tmp, 0700); err != nil {
		return err
	}
	defer func() { err = errors.Join(err, root.RemoveAll(tmp)) }()
	stage, err := root.OpenRoot(tmp)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, stage.Close()) }()
	if err := dir.extractTAR(stage, input); err != nil {
		return err
	}
	// Drain the remaining tar block padding before waiting for SSH.
	if _, err := io.Copy(io.Discard, input); err != nil {
		return err
	}
	if err := wait(); err != nil {
		return fmt.Errorf("remote tar: %w", err)
	}
	return fs.WalkDir(stage.FS(), ".", func(name string, entry fs.DirEntry, err error) error {
		if err != nil || name == "." {
			return err
		}
		path := filepath.FromSlash(name)
		info, err := root.Lstat(path)
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		if entry.IsDir() {
			if info == nil {
				return root.Mkdir(path, 0755)
			}
			if !info.IsDir() {
				return fmt.Errorf("%q is not a directory", path)
			}
			return nil
		}
		if info != nil && !info.Mode().IsRegular() {
			return fmt.Errorf("%q is not a regular file", path)
		}
		from := filepath.Join(tmp, path)
		if noOverwrite && info != nil {
			return nil
		}
		isConfig, err := config.IsSyncFile(filepath.Join(dir.root, path))
		if err != nil || isConfig {
			return err
		}
		isConfig, err = config.IsSyncFile(filepath.Join(dir.root, from))
		if err != nil || isConfig {
			return err
		}
		if !noOverwrite {
			return root.Rename(from, path)
		}
		err = root.Link(from, path)
		if errors.Is(err, os.ErrExist) {
			return nil
		}
		return err
	})
}

func (dir LocalDir) extractTAR(stage *os.Root, input io.Reader) error {
	archive := tar.NewReader(input)
	for {
		header, err := archive.Next()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return err
		}
		if header.Typeflag == tar.TypeDir && (header.Name == "./" || header.Name == ".") {
			continue
		}
		name := strings.TrimSuffix(strings.TrimPrefix(header.Name, "./"), "/")
		path, err := filepath.Localize(name)
		if err != nil || path == "." || strings.Contains(name, "\\") {
			return fmt.Errorf("invalid archive path %q", header.Name)
		}
		if dir.isExcluded(filepath.Join(dir.root, path)) {
			continue
		}
		if header.Typeflag == tar.TypeDir {
			if err := stage.MkdirAll(path, 0700); err != nil {
				return err
			}
			continue
		}
		if header.Typeflag != tar.TypeReg {
			return fmt.Errorf("unsupported archive entry %q", header.Name)
		}
		if err := stage.MkdirAll(filepath.Dir(path), 0700); err != nil {
			return err
		}
		mode := 0600 | (header.FileInfo().Mode() & 0100)
		file, err := stage.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, mode)
		if err != nil {
			return err
		}
		_, err = io.Copy(file, archive)
		if err := errors.Join(err, file.Close()); err != nil {
			return err
		}
	}
}
