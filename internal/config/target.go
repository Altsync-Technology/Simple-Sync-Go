package config

import (
	"errors"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/alecthomas/kong"
)

type Target struct {
	Local     string `toml:"local"`
	Remote    string `toml:"remote"`
	AfterPush string `toml:"after_push"`
	AfterPull string `toml:"after_pull"`

	LegacyHook bool `toml:"-" kong:"-"`
}

var legacyKeys = map[string]string{
	"local": "from", "remote": "to", "after_push": "after_sync",
}

func (target *Target) UnmarshalTOML(value any) error {
	fields, ok := value.(map[string]any)
	if !ok {
		return errors.New("expected a target table")
	}
	// Select - an explicitly empty after_push also overrides after_sync.
	for name, field := range map[string]*string{
		"local": &target.Local, "remote": &target.Remote,
		"after_push": &target.AfterPush, "after_pull": &target.AfterPull,
	} {
		raw, hasField := fields[name]
		if old := legacyKeys[name]; !hasField && old != "" {
			raw, hasField = fields[old]
			target.LegacyHook = target.LegacyHook || hasField && old == "after_sync"
		}
		if !hasField {
			continue
		}
		text, ok := raw.(string)
		if !ok {
			return fmt.Errorf("target %s must be a string", name)
		}
		*field = text
	}
	return nil
}

func (target *Target) Decode(ctx *kong.DecodeContext) error {
	var spec string
	if err := ctx.Scan.PopValueInto("target", &spec); err != nil {
		return err
	}
	start := 0
	if len(spec) >= 3 && spec[1] == ':' && (spec[2] == '\\' || spec[2] == '/') {
		start = 2
	}
	from, rest, _ := strings.Cut(spec[start:], ":")
	to, command, _ := strings.Cut(rest, ":")
	if from == "" || to == "" {
		return errors.New("expected LocalDir:RemoteDir[:AfterPush]")
	}
	*target = Target{Local: spec[:start] + from, Remote: to, AfterPush: command}
	return nil
}

func (config SyncConfig) SelectTargets(name string) ([]Target, error) {
	if name == "" {
		return config.Targets, nil
	}
	var matches []Target
	// Where - match a local directory name or its configured path.
	for _, target := range config.Targets {
		if target.Local == name || filepath.Base(target.Local) == name {
			matches = append(matches, target)
		}
	}
	if len(matches) == 0 {
		return nil, fmt.Errorf("no target matches %q", name)
	}
	if len(matches) > 1 {
		return nil, fmt.Errorf("multiple targets match %q. Specify a unique local path", name)
	}
	return matches, nil
}
