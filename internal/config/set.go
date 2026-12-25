package config

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"

	"github.com/BurntSushi/toml"
	"github.com/creachadair/tomledit"
	"github.com/creachadair/tomledit/parser"
	"github.com/creachadair/tomledit/scanner"

	"github.com/Altsync-Technology/Simple-Sync-Go/internal/local"
)

func FieldsHelp() string {
	var out strings.Builder
	out.WriteString("SyncConfig fields (set accepts strings and integers):\n")
	for _, field := range reflect.VisibleFields(reflect.TypeFor[SyncConfig]()) {
		fmt.Fprintf(&out, "  %-18s %s\n", field.Tag.Get("toml"), field.Type)
	}
	out.WriteString("\nUse ssync config set host example.org -P pet.toml to update one file.\nUse --from OLD_HOST without a path to migrate matching configs in this directory.\nPrefer SSH keys. Passwords and passphrases are stored in plain text.")
	return out.String()
}

func setting(key, value string) (parser.Value, error) {
	for _, field := range reflect.VisibleFields(reflect.TypeFor[SyncConfig]()) {
		if field.Tag.Get("toml") != key {
			continue
		}
		switch field.Type.Kind() {
		case reflect.String:
			if (key == "host" || key == "username") && strings.TrimSpace(value) == "" {
				return parser.Value{}, fmt.Errorf("%s cannot be empty", key)
			}
			return parser.ParseValue(`"` + string(scanner.Escape(value)) + `"`)
		case reflect.Int:
			port, err := strconv.ParseUint(value, 10, 16)
			if err != nil || port == 0 {
				return parser.Value{}, errors.New("port must be between 1 and 65535")
			}
			return parser.ParseValue(strconv.FormatUint(port, 10))
		}
	}
	return parser.Value{}, fmt.Errorf("unknown or non-scalar field %q. See ssync config set --help", key)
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
		files, err = filepath.Glob("*.toml")
		if err != nil {
			return err
		}
	}
	matched := false
	for _, filename := range files {
		full, err := filepath.Abs(filename)
		if err != nil {
			return err
		}
		if path == "" {
			var cfg SyncConfig
			if _, err := toml.DecodeFile(full, &cfg); err != nil || cfg.Host != from ||
				(cfg.Targets == nil && cfg.Commands == nil && cfg.Tunnels == nil) {
				continue
			}
		}
		if err := setField(full, key, replacement, from, dryRun); err != nil {
			return fmt.Errorf("%s: %w", full, err)
		}
		matched = true
	}
	if !matched {
		return errors.New("no matching SSync configuration files")
	}
	return nil
}

func setField(path, key string, replacement parser.Value, from string, dryRun bool) (err error) {
	lock, err := local.LockFor(path)
	if err != nil {
		return err
	}
	if err := lock.Lock(); err != nil {
		return err
	}
	defer func() { err = errors.Join(err, lock.Close()) }()
	info, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return errors.New("expected a regular configuration file")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	var cfg SyncConfig
	if err := toml.Unmarshal(data, &cfg); err != nil {
		return err
	}
	if from != "" && cfg.Host != from {
		return errors.New("host does not match --from")
	}
	doc, err := tomledit.Parse(bytes.NewReader(data))
	if err != nil {
		return err
	}
	if entry := doc.First(key); entry != nil {
		if !entry.IsMapping() {
			return fmt.Errorf("%s is not a scalar field", key)
		}
		entry.Value.X = replacement.X
	} else {
		doc.Global.Items = append(doc.Global.Items, &parser.KeyValue{Name: parser.Key{key}, Value: replacement})
	}
	if dryRun {
		fmt.Printf("Would update %s in %s\n", key, path)
		return nil
	}
	if err := writeDocument(path, info.Mode().Perm(), doc); err != nil {
		return err
	}
	fmt.Printf("Updated %s in %s\n", key, path)
	return nil
}
