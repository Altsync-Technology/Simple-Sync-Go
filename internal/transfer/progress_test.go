package transfer

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestUploadProgress(t *testing.T) {
	var output bytes.Buffer
	p := UploadProgress{ctx: t.Context(), display: &output, stream: &uploadStream{sent: 6029312}, total: 2500000000, processed: 1250000000}
	p.show(false)
	for _, part := range []string{"50.00%", "1,250.00 / 2,500.00 MB", "Sent 6.03 MB"} {
		if !strings.Contains(output.String(), part) {
			t.Errorf("missing %q in %q", part, output.String())
		}
	}
	p.processed = p.total
	p.show(false)
	if strings.Contains(output.String(), "100.00%") {
		t.Fatal("completion shown before the ZIP was flushed")
	}
	p.show(true)
	if !strings.Contains(output.String(), "100.00%") {
		t.Fatal("no completion")
	}
}

func TestResumeZIP(t *testing.T) {
	source := LocalDir{root: t.TempDir()}
	data := bytes.Repeat([]byte("sample"), 100000)
	if err := os.WriteFile(filepath.Join(source.root, "data.zip"), data, 0600); err != nil {
		t.Fatal(err)
	}
	var full bytes.Buffer
	if err := source.writeZIP(&full, nil); err != nil {
		t.Fatal(err)
	}
	const cut = 270001
	prefix := full.Bytes()[:cut]
	for _, tc := range []struct {
		name   string
		offset int
		sum    string
		resume bool
	}{
		{"matched", cut, fmt.Sprintf("%x", sha256.Sum256(prefix)), true},
		{"mismatch", cut, strings.Repeat("0", 64), false},
		{"too long", full.Len() + 1, strings.Repeat("0", 64), false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var sent bytes.Buffer
			stream := &uploadStream{dst: &sent, remaining: int64(tc.offset), checksum: tc.sum}
			p := &UploadProgress{ctx: t.Context(), display: io.Discard, stream: stream}
			if err := source.sendZIP(p); err != nil {
				t.Fatal(err)
			}
			want, mode := full.Bytes(), "start"
			if tc.resume {
				want, mode = want[cut:], "append"
			}
			header, body, ok := bytes.Cut(sent.Bytes(), []byte("\n"))
			if !ok || string(header) != mode || !bytes.Equal(body, want) || stream.sent != int64(len(want)) {
				t.Fatalf("unexpected %q transfer, sent %d", header, stream.sent)
			}
			if p.total != int64(len(data)) || p.processed != p.total {
				t.Fatalf("progress %d/%d", p.processed, p.total)
			}
		})
	}
}

func TestCancelUpload(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	var sent bytes.Buffer
	p := &UploadProgress{ctx: ctx, display: io.Discard, stream: &uploadStream{dst: &sent}}
	if err := (LocalDir{root: t.TempDir()}).sendZIP(p); !errors.Is(err, context.Canceled) || sent.Len() != 0 {
		t.Fatalf("cancelled upload sent %d bytes: %v", sent.Len(), err)
	}
}
