package local

import (
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/gofrs/flock"
)

func Path(name string) (string, error) {
	if name != "~" && !strings.HasPrefix(name, "~/") && !strings.HasPrefix(name, "~\\") {
		return filepath.Abs(name)
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("resolve home directory: %w", err)
	}
	return filepath.Join(home, strings.TrimPrefix(name, "~")), nil
}

func LockFor(path string) (*flock.Flock, error) {
	cache, err := os.UserCacheDir()
	if err != nil {
		return nil, err
	}
	dir := filepath.Join(cache, "ssync", "locks")
	if err := os.MkdirAll(dir, 0700); err != nil {
		return nil, err
	}
	if runtime.GOOS == "windows" {
		path = strings.ToLower(path)
	}
	name := fmt.Sprintf("%x.lock", sha256.Sum256([]byte(path)))
	return flock.New(filepath.Join(dir, name)), nil
}
