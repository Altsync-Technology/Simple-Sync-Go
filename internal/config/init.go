package config

import (
	"bytes"
	"errors"
	"fmt"
	"os"

	"github.com/BurntSushi/toml"
	"github.com/creachadair/tomledit"
	"github.com/creachadair/tomledit/parser"

	"github.com/Altsync-Technology/Simple-Sync-Go/internal/local"
)

func (cfg SyncConfig) Init(path string) (err error) {
	lock, err := local.LockFor(path)
	if err != nil {
		return err
	}
	if err := lock.Lock(); err != nil {
		return err
	}
	defer func() { err = errors.Join(err, lock.Close()) }()

	cfg.Commands = map[string]string{}
	cfg.Tunnels = map[string]string{}
	builder := File(path)
	current, err := builder.Open()
	if errors.Is(err, os.ErrNotExist) {
		if _, err := builder.Create(cfg); err != nil {
			return err
		}
		fmt.Println("Created config file", path)
		return nil
	}
	if err != nil {
		return err
	}
	// Never copy an explicit -t hook to a different target.
	for len(cfg.Targets) < len(current.Value.Targets) {
		cfg.Targets = append(cfg.Targets, Target{})
	}
	var hasChanges bool
	err = current.Edit(func(doc *tomledit.Document) (bool, error) {
		hasChanges, err = cfg.fillMissing(doc)
		return hasChanges, err
	})
	if err != nil {
		return err
	}
	if !hasChanges {
		fmt.Println("Config file is already complete", path)
		return nil
	}
	fmt.Println("Added missing settings to", path)
	return nil
}

func (cfg SyncConfig) fillMissing(doc *tomledit.Document) (bool, error) {
	var buf bytes.Buffer
	if err := toml.NewEncoder(&buf).Encode(cfg); err != nil {
		return false, err
	}
	defaults, err := tomledit.Parse(&buf)
	if err != nil {
		return false, err
	}
	hasChanges := fillSection(doc.Global, defaults.Global)
	// Where - add only missing tables.
	for _, name := range []string{"commands", "tunnels"} {
		if doc.First(name) != nil {
			continue
		}

		doc.Sections = append(doc.Sections, &tomledit.Section{
			Heading: &parser.Heading{Name: parser.Key{name}},
		})
		hasChanges = true
	}
	templates := defaults.Find("targets")
	targets := doc.Find("targets")
	if len(targets) == 0 {
		// Select - copy default target sections.
		for _, entry := range templates {
			doc.Sections = append(doc.Sections, entry.Section)
		}
		hasChanges = true
	}
	for i, entry := range targets {
		if i >= len(templates) {
			return false, errors.New("unexpected target count")
		}
		if entry.IsSection() {
			hasChanges = fillSection(entry.Section, templates[i].Section) || hasChanges
			continue
		}
		added, err := fillInline(entry, templates)
		if err != nil {
			return false, err
		}
		hasChanges = hasChanges || added
	}
	return hasChanges, nil
}

func fillInline(entry *tomledit.Entry, templates []*tomledit.Entry) (bool, error) {
	array, ok := entry.Value.X.(parser.Array)
	if !ok {
		return false, errors.New("expected an array of targets")
	}
	index := 0
	hasChanges := false
	// Where - skip comments between inline targets.
	for i, item := range array {
		value, ok := item.(parser.Value)
		if !ok {
			continue
		}
		inline, ok := value.X.(parser.Inline)
		if !ok || index >= len(templates) {
			return false, errors.New("expected a target table")
		}
		existing := make(map[string]parser.Value)
		// Select - retain explicitly configured keys.
		for _, key := range inline {
			existing[key.Name.String()] = key.Value
		}
		add := missingKeys(existing, templates[index].Section)
		index++
		if len(add) == 0 {
			continue
		}
		value.X = append(inline, add...)
		array[i] = value
		hasChanges = true
	}
	return hasChanges, nil
}

func fillSection(section, defaults *tomledit.Section) bool {
	existing := make(map[string]parser.Value)
	section.Scan(func(_ parser.Key, entry *tomledit.Entry) bool {
		if !entry.IsInline() {
			existing[entry.Name.String()] = entry.Value
		}
		return true
	})
	add := missingKeys(existing, defaults)
	for _, key := range add {
		section.Items = append(section.Items, key)
	}
	return len(add) != 0
}

func missingKeys(existing map[string]parser.Value, defaults *tomledit.Section) []*parser.KeyValue {
	var add []*parser.KeyValue
	// Where - only append absent keys, including explicitly empty defaults.
	defaults.Scan(func(_ parser.Key, entry *tomledit.Entry) bool {
		name := entry.Name.String()
		if _, ok := existing[name]; ok {
			return true
		}
		key := *entry.KeyValue
		if old, ok := existing[legacyKeys[name]]; ok && legacyKeys[name] != "" {
			key.Value.X = old.X
		}
		add = append(add, &key)
		return true
	})
	return add
}
