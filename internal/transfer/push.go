package transfer

import (
	"bufio"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"os"

	"golang.org/x/crypto/ssh"

	"github.com/Altsync-Technology/Simple-Sync-Go/internal/config"
	"github.com/Altsync-Technology/Simple-Sync-Go/internal/remote"
)

// Concurrent uploads use separate locked slots. Only completed ZIPs are removed.
const RECEIVE_SCRIPT = `set -e
cache="$HOME/.ssync/uploads"
oldmask=$(umask)
umask 077
mkdir -p "$cache"
exec 7<"$cache"
flock -x 7
archive=
for part in "$cache/$4".*.part; do
    [ -f "$part" ] || continue
    exec 8>>"$part"
    if flock -n 8 && [ -f "$part" ]; then
        archive=$part
        break
    fi
done
if [ -z "$archive" ]; then
    archive=$(mktemp "$cache/$4.XXXXXXXXXX.part")
    exec 8>>"$archive"
    flock -x 8
fi
exec 7<&-
umask "$oldmask"
size=$(wc -c < "$archive")
hash=-
if [ "$size" -gt 0 ]; then
    hash=$(sha256sum < "$archive")
    hash=${hash%% *}
fi
printf '%s %s\n' "$size" "$hash"
IFS= read -r mode || exit 1
case "$mode" in
    start) : > "$archive" ;;
    append) ;;
    *) exit 1 ;;
esac
cat >&8
if [ "$(tail -c 8 "$archive")" != SSYNC_OK ]; then
    echo "Incomplete upload" >&2
    exit 1
fi
trap 'rm -f "$archive"' EXIT
trap 'exit 1' HUP INT TERM
CDPATH='' cd "$1"
exec 9<.
flock -x 9
unzip "$3" "$archive"
if [ -n "$2" ]; then
    echo "Running after_push..."
    "${SHELL:-/bin/sh}" -c "$2" 8>&- 9<&-
fi`

func (source LocalDir) receiveCommand(target config.Target, noOverwrite bool) string {
	options := "-oq"
	if noOverwrite {
		options = "-nq"
	}
	key := sha256.Sum256([]byte(source.root + "\x00" + target.Remote))
	return "sh -c " + remote.Quote(RECEIVE_SCRIPT) + " ssync " +
		remote.Path(target.Remote) + " " + remote.Quote(target.AfterPush) + " " + options + " " + fmt.Sprintf("%x", key)
}

func (local LocalDir) push(ctx context.Context, client *ssh.Client, input *bufio.Scanner, target config.Target, noOverwrite bool) error {
	if err := ensureDirectory(ctx, client, target.Remote, input); err != nil {
		return err
	}
	fmt.Printf("Uploading %s to %s...\n", local.root, target.Remote)
	err := local.upload(ctx, client, local.receiveCommand(target, noOverwrite))
	if ctx.Err() != nil {
		fmt.Fprintln(os.Stderr, "Upload cancelled.")
		return ctx.Err()
	}
	return err
}

func ensureDirectory(ctx context.Context, client *ssh.Client, name string, input *bufio.Scanner) error {
	path := remote.Path(name)
	err := runCommand(client, "test -d "+path)
	if err == nil {
		return nil
	}
	var exitErr *ssh.ExitError
	if !errors.As(err, &exitErr) || exitErr.ExitStatus() != 1 {
		return fmt.Errorf("check remote directory: %w", err)
	}
	if err := remote.Confirm(ctx, input, fmt.Sprintf("Create remote directory %q?", name)); err != nil {
		return err
	}
	return runCommand(client, "mkdir -p "+path)
}

func runCommand(client *ssh.Client, command string) error {
	session, err := client.NewSession()
	if err != nil {
		return err
	}
	defer remote.Close(session)
	session.Stderr = os.Stderr
	return session.Run(command)
}

func (source LocalDir) upload(ctx context.Context, client *ssh.Client, command string) error {
	session, err := client.NewSession()
	if err != nil {
		return err
	}
	defer remote.Close(session)
	session.Stderr = os.Stderr
	stdout, err := session.StdoutPipe()
	if err != nil {
		return err
	}
	stdin, err := session.StdinPipe()
	if err != nil {
		return err
	}
	if err := session.Start(command); err != nil {
		return fmt.Errorf("start receiver: %w", err)
	}

	reader := bufio.NewReader(stdout)
	var offset int64
	var checksum string
	_, err = fmt.Fscanln(reader, &offset, &checksum)
	if errors.Is(err, io.EOF) {
		return fmt.Errorf("start receiver: %w", errors.Join(err, session.Wait()))
	}
	if err != nil {
		return fmt.Errorf("read upload checkpoint: %w", err)
	}
	stream := &uploadStream{dst: stdin, remaining: offset, checksum: checksum}
	progress := &UploadProgress{ctx: ctx, stream: stream, display: os.Stdout}
	writeErr := source.sendZIP(progress)
	closeErr := stdin.Close()
	if writeErr == nil && closeErr == nil && ctx.Err() == nil {
		progress.show(true)
		fmt.Println("\nWaiting for the remote command...")
	} else {
		fmt.Println()
	}
	_, outputErr := io.Copy(os.Stdout, reader)
	return errors.Join(writeErr, closeErr, outputErr, session.Wait())
}
