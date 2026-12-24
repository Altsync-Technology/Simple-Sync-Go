package main

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"golang.org/x/crypto/ssh"
)

// Receive in parallel. Only extraction and the hook need exclusive access.
// Close fd 9 in the hook so background processes cannot hold the lock.
const RECEIVE_SCRIPT = `set -e
archive=$(mktemp /tmp/ssync.XXXXXXXXXX)
trap 'rm -f "$archive"' EXIT
trap 'exit 1' HUP INT TERM
cat > "$archive"
if [ "$(tail -c 8 "$archive")" != SSYNC_OK ]; then
    echo "Incomplete upload" >&2
    exit 1
fi
CDPATH='' cd "$1"
exec 9<.
flock -x 9
unzip -oq "$archive"
if [ -n "$2" ]; then
    echo "Running after_sync..."
    "${SHELL:-/bin/sh}" -c "$2" 9<&-
fi`

func shellQuote(value string) string {
	return "'" + strings.ReplaceAll(value, "'", `'\''`) + "'"
}

func remotePath(name string) string {
	if name == "~" || strings.HasPrefix(name, "~/") {
		return `"$HOME"` + shellQuote(name[1:])
	}
	if strings.HasPrefix(name, "-") {
		name = "./" + name
	}
	return shellQuote(name)
}

func (target Target) receiveCommand() string {
	return "sh -c " + shellQuote(RECEIVE_SCRIPT) + " ssync " +
		remotePath(target.To) + " " + shellQuote(target.AfterSync)
}

func (config SyncConfig) syncTargets(filename string, input *bufio.Scanner) (err error) {
	if err := config.Validate(); err != nil {
		return err
	}
	excluded := []string{filename}
	// Select - match credential paths against absolute source paths.
	for _, name := range []string{config.KeyPath, config.KnownHostsPath} {
		if name == "" {
			continue
		}
		path, err := localPath(name)
		if err != nil {
			return err
		}
		excluded = append(excluded, path)
	}
	client, err := connect(config, input)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, client.Close()) }()

	// Preserve target order because a hook may prepare the next deployment.
	for _, target := range config.Targets {
		if err := target.sync(client, input, excluded); err != nil {
			return fmt.Errorf("sync %q to %q: %w", target.From, target.To, err)
		}
	}
	return nil
}

func (target Target) sync(client *ssh.Client, input *bufio.Scanner, excluded []string) error {
	root, err := localPath(target.From)
	if err != nil {
		return err
	}
	info, err := os.Lstat(root)
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return fmt.Errorf("%s is not a directory", root)
	}
	if err := ensureDirectory(client, target.To, input); err != nil {
		return err
	}

	fmt.Printf("Uploading %s to %s...\n", root, target.To)
	source := Source{root: root, excluded: excluded}
	return source.upload(client, target.receiveCommand())
}

func ensureDirectory(client *ssh.Client, name string, input *bufio.Scanner) error {
	path := remotePath(name)
	err := runCommand(client, "test -d "+path)
	if err == nil {
		return nil
	}
	var exitErr *ssh.ExitError
	if !errors.As(err, &exitErr) || exitErr.ExitStatus() != 1 {
		return fmt.Errorf("check remote directory: %w", err)
	}
	if err := confirm(input, fmt.Sprintf("Create remote directory %q?", name)); err != nil {
		return err
	}
	return runCommand(client, "mkdir -p "+path)
}

func runCommand(client *ssh.Client, command string) (err error) {
	session, err := client.NewSession()
	if err != nil {
		return err
	}
	defer closeSession(session, &err)
	session.Stderr = os.Stderr
	return session.Run(command)
}

func closeSession(session *ssh.Session, err *error) {
	// The peer normally closes the channel before Wait returns.
	if closeErr := session.Close(); !errors.Is(closeErr, io.EOF) {
		*err = errors.Join(*err, closeErr)
	}
}

func (source Source) upload(client *ssh.Client, command string) (err error) {
	session, err := client.NewSession()
	if err != nil {
		return err
	}
	defer closeSession(session, &err)
	session.Stdout, session.Stderr = os.Stdout, os.Stderr
	stdin, err := session.StdinPipe()
	if err != nil {
		return err
	}
	if err := session.Start(command); err != nil {
		return fmt.Errorf("start receiver: %w", err)
	}

	progress := &UploadProgress{lastUpdate: time.Now()}
	writeErr := source.writeZIP(io.MultiWriter(stdin, progress))
	closeErr := stdin.Close()
	if writeErr == nil && closeErr == nil {
		fmt.Printf("\rSent %d bytes. Waiting for the remote command...\n", progress.bytes)
	}
	return errors.Join(writeErr, closeErr, session.Wait())
}

// UploadProgress implements io.Writer. Report compressed bytes without a pre-scan.
type UploadProgress struct {
	bytes      int64
	lastUpdate time.Time
}

func (progress *UploadProgress) Write(chunk []byte) (int, error) {
	progress.bytes += int64(len(chunk))
	if time.Since(progress.lastUpdate) >= 250*time.Millisecond {
		fmt.Printf("\rSent %d bytes...", progress.bytes)
		progress.lastUpdate = time.Now()
	}
	return len(chunk), nil
}
