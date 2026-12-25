package transfer

import (
	"errors"
	"fmt"
	"os"

	"github.com/Altsync-Technology/Simple-Sync-Go/internal/config"
	"github.com/Altsync-Technology/Simple-Sync-Go/internal/local"
)

func CheckLocal(cfg config.SyncConfig) error {
	var failures []error
	checkFn := func(name string, isDirectory bool) {
		if err := checkLocalPath(name, isDirectory); err != nil {
			failures = append(failures, fmt.Errorf("[FAIL] Local %s: %w", name, err))
			return
		}
		fmt.Println("[OK] Local read:", name)
	}
	if cfg.Password == "" {
		checkFn(cfg.KeyPath, false)
	}
	if err := cfg.Validate(); len(cfg.Targets) > 0 && err != nil {
		failures = append(failures, err)
	}
	for _, target := range cfg.Targets {
		checkFn(target.Local, true)
	}
	return errors.Join(failures...)
}

func checkLocalPath(name string, isDirectory bool) error {
	path, err := local.Path(name)
	if err != nil {
		return err
	}
	info, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if isDirectory && !info.IsDir() {
		return fmt.Errorf("%s is not a directory", path)
	}
	if !isDirectory && !info.Mode().IsRegular() {
		return fmt.Errorf("%s is not a regular file", path)
	}
	file, err := os.Open(path)
	if err != nil {
		return err
	}
	return file.Close()
}
