package config

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/Altsync-Technology/Simple-Sync-Go/internal/local"
)

func Path(name string) (string, error) {
	path, err := local.Path(name)
	if err != nil {
		return "", err
	}
	info, err := os.Stat(path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return "", err
	}
	if err == nil && info.IsDir() {
		path = filepath.Join(path, CONFIG_NAME)
	}
	return path, nil
}

func ResolveFile(name string) (string, error) {
	path, err := local.Path(name)
	if err != nil {
		return "", err
	}
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) || strings.EqualFold(filepath.Ext(path), ".toml") {
		return Path(path)
	}

	dir, prefix := filepath.Split(path)
	entries, err := os.ReadDir(dir)
	if err != nil {
		return "", err
	}
	var matches []string
	// Where - only search the requested directory, without expanding wildcards.
	for _, entry := range entries {
		filename := entry.Name()
		if entry.IsDir() || !strings.EqualFold(filepath.Ext(filename), ".toml") {
			continue
		}
		if strings.HasPrefix(filename, prefix) || runtime.GOOS == "windows" &&
			strings.HasPrefix(strings.ToLower(filename), strings.ToLower(prefix)) {
			matches = append(matches, filename)
		}
	}
	switch len(matches) {
	case 0:
		return "", fmt.Errorf("no TOML file matches %q in %s. Use a full filename to create one", prefix, dir)
	case 1:
		return filepath.Join(dir, matches[0]), nil
	default:
		return "", fmt.Errorf("ambiguous config prefix %q: %s. Type more characters or specify the full filename",
			prefix, strings.Join(matches, ", "))
	}
}
