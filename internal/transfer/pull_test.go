package transfer

import (
	"archive/tar"
	"bytes"
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"
)

func testTAR(t *testing.T, names ...string) []byte {
	t.Helper()
	var data bytes.Buffer
	w := tar.NewWriter(&data)
	for _, name := range names {
		h := tar.Header{Name: name, Typeflag: tar.TypeReg, Size: 3, Mode: 0644}
		switch name {
		case "./", "./empty/":
			h.Typeflag, h.Size = tar.TypeDir, 0
		case "symlink":
			h.Typeflag, h.Size, h.Linkname = tar.TypeSymlink, 0, "../outside"
		}
		if err := w.WriteHeader(&h); err != nil {
			t.Fatal(err)
		}
		if h.Size != 0 {
			if _, err := io.WriteString(w, "new"); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return data.Bytes()
}

func TestPullMerge(t *testing.T) {
	dir := LocalDir{root: t.TempDir()}
	dir.excluded = []string{filepath.Join(dir.root, "sync.toml")}
	for _, name := range []string{"sync.toml", "existing", "unrelated"} {
		if err := os.WriteFile(filepath.Join(dir.root, name), []byte("old"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	data := testTAR(t, "./", "./empty/", "./sync.toml", "./existing", "./sub/file")
	for _, keep := range []bool{true, false} {
		if err := dir.receive(bytes.NewReader(data), func() error { return nil }, keep); err != nil {
			t.Fatal(err)
		}
		want := map[string]string{"sync.toml": "old", "unrelated": "old", "existing": "new", "sub/file": "new"}
		if keep {
			want["existing"] = "old"
		}
		for name, contents := range want {
			got, err := os.ReadFile(filepath.Join(dir.root, name))
			if err != nil || string(got) != contents {
				t.Fatalf("%s: got %q, want %q, error %v", name, got, contents, err)
			}
		}
		if info, err := os.Stat(filepath.Join(dir.root, "empty")); err != nil || !info.IsDir() {
			t.Fatal("missing empty directory")
		}
	}
}

func TestPullFailure(t *testing.T) {
	dir := LocalDir{root: t.TempDir()}
	path := filepath.Join(dir.root, "existing")
	if err := os.WriteFile(path, []byte("old"), 0600); err != nil {
		t.Fatal(err)
	}
	data := testTAR(t, "existing")
	if err := dir.receive(bytes.NewReader(data), func() error { return errors.New("tar failed") }, false); err == nil {
		t.Fatal("ignored remote failure")
	}
	for _, invalid := range [][]byte{
		data[:513], testTAR(t, "existing", "../outside"), testTAR(t, "existing", "/outside"),
		testTAR(t, "existing", `..\outside`), testTAR(t, "existing", "symlink"),
	} {
		if err := dir.receive(bytes.NewReader(invalid), func() error { return nil }, false); err == nil {
			t.Fatal("invalid archive accepted")
		}
	}
	got, err := os.ReadFile(path)
	if err != nil || string(got) != "old" {
		t.Fatal("failed download replaced existing data")
	}
	entries, err := os.ReadDir(dir.root)
	if err != nil || len(entries) != 1 {
		t.Fatal("staging directory left behind")
	}
}

func TestPullPreservesOtherProfile(t *testing.T) {
	dir := LocalDir{root: t.TempDir()}
	profile := filepath.Join(dir.root, "production.toml")
	const before = "host = 'example.org'\nusername = 'deploy'\n"
	if err := os.WriteFile(profile, []byte(before), 0600); err != nil {
		t.Fatal(err)
	}
	data := testTAR(t, "production.toml")
	if err := dir.receive(bytes.NewReader(data), func() error { return nil }, false); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(profile)
	if err != nil || string(got) != before {
		t.Fatalf("profile overwritten: %v", err)
	}
}
