package config

import (
	"bytes"
	"errors"
	"fmt"
	"os"

	"github.com/BurntSushi/toml"
	"github.com/creachadair/atomicfile"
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
	return cfg.fillMissing(path)
}

func (cfg SyncConfig) fillMissing(path string) error {
	info, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("%s is not a regular file", path)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	doc, err := tomledit.Parse(bytes.NewReader(data))
	if err != nil {
		return err
	}
	var buf bytes.Buffer
	if err := toml.NewEncoder(&buf).Encode(cfg); err != nil {
		return err
	}
	defaults, err := tomledit.Parse(&buf)
	if err != nil {
		return err
	}
	changed := fillSection(doc.Global, defaults.Global)
	for _, name := range []string{"commands", "tunnels"} {
		if doc.First(name) == nil {
			doc.Sections = append(doc.Sections, &tomledit.Section{
				Heading: &parser.Heading{Name: parser.Key{name}},
			})
			changed = true
		}
	}
	templates := defaults.Find("targets")
	targets := doc.Find("targets")
	if len(targets) == 0 {
		for _, entry := range templates {
			doc.Sections = append(doc.Sections, entry.Section)
		}
		changed = true
	}
	for i, entry := range targets {
		if entry.IsSection() {
			changed = fillSection(entry.Section, templates[i].Section) || changed
			continue
		}
		// Inline tables belong to a single targets = [...] array.
		array, ok := entry.Value.X.(parser.Array)
		if !ok {
			return errors.New("expected an array of targets")
		}
		index := 0
		for j, item := range array {
			value, ok := item.(parser.Value)
			if !ok {
				continue
			}
			inline, ok := value.X.(parser.Inline)
			if !ok {
				return errors.New("expected a target table")
			}
			template := templates[index]
			index++
			existing := make(map[string]parser.Value)
			for _, key := range inline {
				existing[key.Name.String()] = key.Value
			}
			if add := missingKeys(existing, template.Section); len(add) != 0 {
				value.X = append(inline, add...)
				array[j] = value
				changed = true
			}
		}
	}
	if !changed {
		fmt.Println("Config file is already complete", path)
		return nil
	}
	if err := writeDocument(path, info.Mode().Perm(), doc); err != nil {
		return err
	}
	fmt.Println("Added missing settings to", path)
	return nil
}

func writeDocument(path string, mode os.FileMode, doc *tomledit.Document) error {
	var buf bytes.Buffer
	if err := tomledit.Format(&buf, doc); err != nil {
		return err
	}
	var check SyncConfig
	if err := toml.Unmarshal(buf.Bytes(), &check); err != nil {
		return err
	}
	return atomicfile.WriteData(path, buf.Bytes(), mode)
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
