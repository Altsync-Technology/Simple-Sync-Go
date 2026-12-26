package remote

import (
	"errors"
	"os"
	"strings"

	"golang.org/x/crypto/ssh"

	"github.com/Altsync-Technology/Simple-Sync-Go/internal/config"
)

const checks = `failed=0
check() {
    label="$1"
    shift
    if "$@" >/dev/null 2>&1; then
        printf '[OK] %s\n' "$label"
    else
        printf '[FAIL] %s\n' "$label"
        failed=1
    fi
}
for tool in sh tar unzip flock mktemp cat tail rm mkdir find wc sha256sum; do
    check "Remote tool: $tool" command -v "$tool"
done
cache="$HOME/.ssync/uploads"
if [ ! -e "$cache" ]; then cache="$HOME/.ssync"; fi
if [ ! -e "$cache" ]; then cache="$HOME"; fi
check "Upload cache directory: $cache" test -d "$cache"
check "Writable upload cache: $cache" test -w "$cache"
if docker compose version >/dev/null 2>&1; then
    echo '[OK] Docker Compose'
else
    echo '[INFO] Docker Compose is unavailable (optional)'
fi
for dir do
    check "Remote directory: $dir" test -d "$dir"
    check "Remote read: $dir" test -r "$dir"
    check "Remote write: $dir" test -w "$dir"
    check "Remote traversal: $dir" test -x "$dir"
    if test -d "$dir"; then df -h "$dir"; fi
done
exit "$failed"`

func CheckServer(client *ssh.Client, cfg config.SyncConfig) error {
	session, err := client.NewSession()
	if err != nil {
		return err
	}
	defer Close(session)
	session.Stdout, session.Stderr = os.Stdout, os.Stderr
	args := []string{"sh -c", Quote(checks), "ssync"}
	// Select - pass remote paths as shell arguments.
	for _, target := range cfg.Targets {
		args = append(args, Path(target.Remote))
	}
	if err := session.Run(strings.Join(args, " ")); err != nil {
		return errors.Join(errors.New("remote checks failed"), err)
	}
	return nil
}
