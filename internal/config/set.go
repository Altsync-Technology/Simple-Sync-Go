package config

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"

	tomlconfig "github.com/Altsync-Technology/Toml-Config-Manager-GO"
	"github.com/BurntSushi/toml"
	"github.com/creachadair/tomledit"

	"github.com/Altsync-Technology/Simple-Sync-Go/internal/local"
)

func FieldsHelp() string {
	var out strings.Builder
	out.WriteString("SyncConfig fields (set accepts strings and integers):\n")
	// Select - show the same names accepted by set.
	for name, typ := range tomlconfig.New[SyncConfig]().Fields() {
		fmt.Fprintf(&out, "  %-18s %s\n", name, typ)
	}
	out.WriteString("\nUse ssync config set host example.org -P pet.toml to update one file.\nUse --from OLD_HOST without a path to migrate matching configs in this directory.\nPrefer SSH keys. Passwords and passphrases are stored in plain text.")
	return out.String()
}

func setting(key, value string) (any, error) {
	// Where - only top-level strings and the SSH port can be set.
	for name, typ := range tomlconfig.New[SyncConfig]().Fields() {
		if name != key {
			continue
		}
		if name == "port" {
			return parsePort(value)
		}
		if typ.Kind() != reflect.String {
			break
		}
		if (key == "host" || key == "username" || key == "known_hosts_path") && strings.TrimSpace(value) == "" {
			return nil, fmt.Errorf("%s cannot be empty", key)
		}
		return value, nil
	}
	return nil, fmt.Errorf("unknown or non-scalar field %q. See ssync config set --help", key)
}

func parsePort(value string) (int, error) {
	port, err := strconv.ParseUint(value, 10, 16)
	if err != nil || port == 0 {
		return 0, errors.New("port must be between 1 and 65535")
	}
	return int(port), nil
}

// IsSyncFile recognizes SSH-only profiles as well as legacy transfer targets.
func IsSyncFile(path string) (bool, error) {
	if !strings.EqualFold(filepath.Ext(path), ".toml") {
		return false, nil
	}
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if !info.Mode().IsRegular() {
		return false, nil
	}
	var fields map[string]toml.Primitive
	meta, err := toml.DecodeFile(path, &fields)
	if err != nil {
		return false, err
	}
	if !meta.IsDefined("host") {
		return false, nil
	}
	if meta.IsDefined("username") || meta.IsDefined("known_hosts_path") {
		return true, nil
	}
	// Where - nested keys of array tables are listed individually.
	for _, key := range meta.Keys() {
		if len(key) == 2 && key[0] == "targets" && (key[1] == "remote" || key[1] == "to") {
			return true, nil
		}
	}
	return false, nil
}

func matchingFiles(from string) ([]string, error) {
	entries, err := os.ReadDir(".")
	if err != nil {
		return nil, err
	}
	var matches []string
	var failures []error
	// Where - do not treat an unrelated commands table as an SSH profile.
	for _, entry := range entries {
		name := entry.Name()
		isConfig, err := IsSyncFile(name)
		if err != nil {
			failures = append(failures, fmt.Errorf("%s: %w", name, err))
			continue
		}
		if !isConfig {
			continue
		}
		file, err := File(name).Open()
		if err != nil {
			failures = append(failures, err)
			continue
		}
		if file.Value.Host == from {
			matches = append(matches, file.FullPath())
		}
	}
	if len(failures) > 0 {
		return nil, errors.Join(failures...)
	}
	if len(matches) == 0 {
		return nil, errors.New("no matching SSync configuration files")
	}
	return matches, nil
}

func Set(path, key, value, from string, dryRun bool) error {
	if from != "" && key != "host" {
		return errors.New("--from is only valid for host")
	}
	replacement, err := setting(key, value)
	if err != nil {
		return err
	}
	files := []string{path}
	if path == "" {
		if from == "" {
			return errors.New("a batch update requires --from")
		}
		files, err = matchingFiles(from)
		if err != nil {
			return err
		}
	}
	for _, filename := range files {
		if err := setField(filename, key, replacement, from, dryRun); err != nil {
			return fmt.Errorf("%s: %w", filename, err)
		}
	}
	return nil
}

func setField(path, key string, replacement any, from string, dryRun bool) (err error) {
	lock, err := local.LockFor(path)
	if err != nil {
		return err
	}
	if err := lock.Lock(); err != nil {
		return err
	}
	defer func() { err = errors.Join(err, lock.Close()) }()
	file, err := File(path).Open()
	if err != nil {
		return err
	}
	cfg := file.Value
	if from != "" && cfg.Host != from {
		return errors.New("host does not match --from")
	}
	if replacement == "" && (key == "key_path" && cfg.Password == "" || key == "password" && cfg.KeyPath == "") {
		return errors.New("provide a password or private key")
	}
	if dryRun {
		fmt.Printf("Would update %s in %s\n", key, path)
		return nil
	}
	err = file.Edit(func(doc *tomledit.Document) (bool, error) { return true, tomlconfig.SetField(doc, key, replacement) })
	if err != nil {
		return err
	}
	fmt.Printf("Updated %s in %s\n", key, path)
	return nil
}
