package transfer

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"golang.org/x/crypto/ssh"

	"github.com/Altsync-Technology/Simple-Sync-Go/internal/config"
	"github.com/Altsync-Technology/Simple-Sync-Go/internal/remote"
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
unzip "$3" "$archive"
if [ -n "$2" ]; then
    echo "Running after_push..."
    "${SHELL:-/bin/sh}" -c "$2" 9<&-
fi`

func remotePath(name string) string {
	if name == "~" || strings.HasPrefix(name, "~/") {
		return `"$HOME"` + remote.Quote(name[1:])
	}
	if strings.HasPrefix(name, "-") {
		name = "./" + name
	}
	return remote.Quote(name)
}

func receiveCommand(target config.Target, noOverwrite bool) string {
	options := "-oq"
	if noOverwrite {
		options = "-nq"
	}
	return "sh -c " + remote.Quote(RECEIVE_SCRIPT) + " ssync " +
		remotePath(target.Remote) + " " + remote.Quote(target.AfterPush) + " " + options
}

func (local LocalDir) push(client *ssh.Client, input *bufio.Scanner, target config.Target, noOverwrite bool) error {
	if err := ensureDirectory(client, target.Remote, input); err != nil {
		return err
	}
	fmt.Printf("Uploading %s to %s...\n", local.root, target.Remote)
	return local.upload(client, receiveCommand(target, noOverwrite))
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
	if err := remote.Confirm(input, fmt.Sprintf("Create remote directory %q?", name)); err != nil {
		return err
	}
	return runCommand(client, "mkdir -p "+path)
}

func runCommand(client *ssh.Client, command string) (err error) {
	session, err := client.NewSession()
	if err != nil {
		return err
	}
	defer remote.CloseSession(session, &err)
	session.Stderr = os.Stderr
	return session.Run(command)
}

func (source LocalDir) upload(client *ssh.Client, command string) (err error) {
	session, err := client.NewSession()
	if err != nil {
		return err
	}
	defer remote.CloseSession(session, &err)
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
