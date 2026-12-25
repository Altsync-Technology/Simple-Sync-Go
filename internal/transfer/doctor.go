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
	check := func(name string, directory bool) {
		path, err := local.Path(name)
		if err == nil {
			var info os.FileInfo
			info, err = os.Lstat(path)
			if err == nil && ((directory && !info.IsDir()) || (!directory && !info.Mode().IsRegular())) {
				err = fmt.Errorf("unexpected file type at %s", path)
			}
		}
		if err == nil {
			var f *os.File
			f, err = os.Open(path)
			if err == nil {
				err = f.Close()
			}
		}
		if err != nil {
			failures = append(failures, fmt.Errorf("[FAIL] Local %s: %w", name, err))
			return
		}
		fmt.Println("[OK] Local read:", path)
	}
	if cfg.Password == "" {
		check(cfg.KeyPath, false)
	}
	if len(cfg.Targets) > 0 {
		if err := cfg.Validate(); err != nil {
			failures = append(failures, err)
		}
	}
	for _, target := range cfg.Targets {
		check(target.Local, true)
	}
	return errors.Join(failures...)
}
