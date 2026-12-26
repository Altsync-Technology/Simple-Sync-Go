package transfer

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"hash"
	"io"
	"time"

	"golang.org/x/text/language"
	"golang.org/x/text/message"
)

var ErrCheckpoint = errors.New("saved ZIP prefix differs from the current upload")
var numbers = message.NewPrinter(language.English)

type uploadStream struct {
	dst       io.Writer
	remaining int64
	checksum  string
	prefix    hash.Hash
	sent      int64
}

// Verify the compressed prefix before allowing any bytes to be appended.
func (s *uploadStream) Write(data []byte) (int, error) {
	skipped := 0
	if s.remaining > 0 {
		skipped = int(min(s.remaining, int64(len(data))))
		if _, err := s.prefix.Write(data[:skipped]); err != nil {
			return 0, err
		}
		s.remaining -= int64(skipped)
		if s.remaining > 0 {
			return skipped, nil
		}
		if fmt.Sprintf("%x", s.prefix.Sum(nil)) != s.checksum {
			return 0, ErrCheckpoint
		}
		if _, err := io.WriteString(s.dst, "append\n"); err != nil {
			return 0, err
		}
	}
	if skipped == len(data) {
		return skipped, nil
	}
	n, err := s.dst.Write(data[skipped:])
	s.sent += int64(n)
	return skipped + n, err
}

func (source LocalDir) sendZIP(p *UploadProgress) error {
	s := p.stream
	if s.remaining < 0 {
		return errors.New("negative upload offset")
	}
	if s.remaining > 0 {
		numbers.Fprintf(p.display, "Checking %s MB saved on the server...\n", formatMB(s.remaining))
		s.prefix = sha256.New()
		err := source.writeZIP(s, p)
		if err == nil && s.remaining == 0 {
			return nil
		}
		if err != nil && !errors.Is(err, ErrCheckpoint) {
			return err
		}
		fmt.Fprintln(p.display, "\nSaved data does not match. Restarting upload.")
		s.remaining = 0
	}
	if err := p.ctx.Err(); err != nil {
		return err
	}
	if _, err := io.WriteString(s.dst, "start\n"); err != nil {
		return err
	}
	return source.writeZIP(s, p)
}

// Count source bytes separately because the final compressed size is unknown.
type UploadProgress struct {
	ctx              context.Context
	display          io.Writer
	stream           *uploadStream
	total, processed int64
	lastUpdate       time.Time
}

func (p *UploadProgress) Write(data []byte) (int, error) {
	if err := p.ctx.Err(); err != nil {
		return 0, err
	}
	p.processed += int64(len(data))
	if time.Since(p.lastUpdate) >= 200*time.Millisecond {
		p.show(false)
	}
	return len(data), nil
}

func (p *UploadProgress) show(done bool) {
	if p.display == nil {
		return
	}
	percent := 100.0
	label := "Uploaded"
	if !done {
		percent = min(99.99, 100*float64(p.processed)/float64(max(p.total, 1)))
		if p.stream.remaining > 0 {
			label = "Checking"
		}
	}
	numbers.Fprintf(p.display, "\r%s %6.2f%% | Source %s / %s MB | Sent %s MB  ", label, percent, formatMB(p.processed), formatMB(p.total), formatMB(p.stream.sent))
	p.lastUpdate = time.Now()
}

func formatMB(size int64) string {
	if size > 0 && size < 10000 {
		return "<0.01"
	}
	return numbers.Sprintf("%.2f", float64(size)/1e6)
}
