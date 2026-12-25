package transfer

import (
	"archive/zip"
	"bytes"
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"
)

func TestConcurrentArchives(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("TMP", dir)
	t.Setenv("TMPDIR", dir)
	sentinel := filepath.Join(dir, "dist.zip")
	if err := os.WriteFile(sentinel, []byte("keep"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"first", "second"} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			root := filepath.Join(dir, name, "dist")
			if err := os.MkdirAll(filepath.Join(root, "empty"), 0755); err != nil {
				t.Fatal(err)
			}
			for _, filename := range []string{"script.js", "app.jar", "sync.toml"} {
				if err := os.WriteFile(filepath.Join(root, filename), []byte(name), 0600); err != nil {
					t.Fatal(err)
				}
			}
			source := LocalDir{root: root, excluded: []string{filepath.Join(root, "sync.toml")}}
			checkZIP(t, source, name)
			content, err := os.ReadFile(sentinel)
			if err != nil || string(content) != "keep" {
				t.Errorf("shared ZIP was modified: %q, %v", content, err)
			}
		})
	}
}

func checkZIP(t *testing.T, source LocalDir, want string) {
	t.Helper()
	var output bytes.Buffer
	if err := source.writeZIP(&output); err != nil {
		t.Fatal(err)
	}
	archive, err := zip.NewReader(bytes.NewReader(output.Bytes()), int64(output.Len()))
	if err != nil {
		t.Fatal(err)
	}
	methods := map[string]uint16{"script.js": zip.Deflate, "app.jar": zip.Store, "empty/": zip.Store}
	if len(archive.File) != len(methods) || archive.Comment != "SSYNC_OK" {
		t.Fatalf("unexpected archive: %v", archive)
	}
	for _, entry := range archive.File {
		if method, exists := methods[entry.Name]; !exists || entry.Method != method {
			t.Errorf("unexpected entry %q, method %d", entry.Name, entry.Method)
		}
		if entry.FileInfo().IsDir() {
			continue
		}
		reader, err := entry.Open()
		if err != nil {
			t.Fatal(err)
		}
		content, err := io.ReadAll(reader)
		if err := errors.Join(err, reader.Close()); err != nil {
			t.Fatal(err)
		}
		if string(content) != want {
			t.Errorf("content = %q, want %q", content, want)
		}
	}
}

func TestUploadFailure(t *testing.T) {
	source := LocalDir{root: t.TempDir()}
	reader, writer := io.Pipe()
	if err := reader.Close(); err != nil {
		t.Fatal(err)
	}
	if err := source.writeZIP(writer); !errors.Is(err, io.ErrClosedPipe) {
		t.Error("expected write error")
	}
}
