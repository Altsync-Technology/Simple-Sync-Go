package transfer

import (
	"archive/zip"
	"bufio"
	"compress/flate"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"

	"github.com/Altsync-Technology/Simple-Sync-Go/internal/config"
)

type LocalDir struct {
	root     string
	excluded []string
	changed  map[string]bool
}

func (source LocalDir) writeZIP(output io.Writer) error {
	buffer := bufio.NewWriterSize(output, 128*1024)
	archive := zip.NewWriter(buffer)
	// The receiver must distinguish a completed ZIP from an interrupted SSH stream.
	if err := archive.SetComment("SSYNC_OK"); err != nil {
		return err
	}
	compressor, err := flate.NewWriter(io.Discard, flate.BestSpeed)
	if err != nil {
		return err
	}
	// zip.Writer finishes the previous entry before starting the next one.
	archive.RegisterCompressor(zip.Deflate, func(writer io.Writer) (io.WriteCloser, error) {
		compressor.Reset(writer)
		return compressor, nil
	})
	hasEntries := false
	addFn := func(path string, entry fs.DirEntry, err error) error {
		if err != nil || path == source.root || source.isExcluded(path) {
			return err
		}
		isConfig, err := config.IsSyncFile(path)
		if err != nil || isConfig {
			return err
		}
		hasEntries = true
		return source.addEntry(archive, path, entry)
	}
	err = source.walk(addFn)
	// Never emit the central directory for a failed upload.
	if err != nil {
		return fmt.Errorf("pack %s: %w", source.root, err)
	}
	if !hasEntries {
		// Info-ZIP rejects a ZIP with no entries.
		if _, err := archive.Create("./"); err != nil {
			return err
		}
	}
	if err := archive.Close(); err != nil {
		return fmt.Errorf("finish ZIP: %w", err)
	}
	return buffer.Flush()
}

func (source LocalDir) walk(visitFn fs.WalkDirFunc) error {
	if source.changed == nil {
		return filepath.WalkDir(source.root, visitFn)
	}
	// Select - open only the changed entries, in archive order.
	for _, path := range slices.Sorted(maps.Keys(source.changed)) {
		info, err := os.Lstat(path)
		if errors.Is(err, os.ErrNotExist) {
			return ErrSourceChanged
		}
		if err != nil {
			return err
		}
		err = visitFn(path, fs.FileInfoToDirEntry(info), nil)
		if errors.Is(err, os.ErrNotExist) {
			return ErrSourceChanged
		}
		if err != nil {
			return err
		}
	}
	return nil
}

func (source LocalDir) isExcluded(path string) bool {
	// Where - keep the active config and SSH credentials out of the upload.
	if strings.HasPrefix(filepath.Base(path), ".tomlconfig-") || strings.HasSuffix(path, ".aftmp") {
		return true
	}
	for _, excluded := range source.excluded {
		if path == excluded || (runtime.GOOS == "windows" && strings.EqualFold(path, excluded)) {
			return true
		}
	}
	return false
}

func (source LocalDir) addEntry(archive *zip.Writer, path string, entry fs.DirEntry) (err error) {
	info, err := entry.Info()
	if err != nil {
		return err
	}
	if !info.IsDir() && !info.Mode().IsRegular() {
		return fmt.Errorf("unsupported file type %s: %s", info.Mode().Type(), path)
	}
	relative, err := filepath.Rel(source.root, path)
	if err != nil {
		return err
	}
	header, err := zip.FileInfoHeader(info)
	if err != nil {
		return err
	}
	header.Name = filepath.ToSlash(relative)
	// Windows synthesizes 0666 and 0777 modes. Avoid granting write access to others.
	if runtime.GOOS == "windows" {
		header.SetMode(info.Mode() &^ 0022)
	}
	if info.IsDir() {
		header.Name += "/"
	} else {
		header.Method = compressionMethod(path)
	}
	writer, err := archive.CreateHeader(header)
	if err != nil || info.IsDir() {
		return err
	}
	file, err := os.Open(path)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, file.Close()) }()
	written, err := io.Copy(writer, file)
	if err != nil {
		return err
	}
	if written != info.Size() {
		return fmt.Errorf("%s: %w", path, ErrSourceChanged)
	}
	if source.changed == nil {
		return nil
	}
	after, err := file.Stat()
	if err != nil {
		return err
	}
	if !after.ModTime().Equal(info.ModTime()) {
		return fmt.Errorf("%s: %w", path, ErrSourceChanged)
	}
	return nil
}

func compressionMethod(path string) uint16 {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".zip", ".jar", ".war", ".apk", ".7z", ".rar", ".gz", ".xz", ".br", ".zst",
		".png", ".jpg", ".jpeg", ".webp", ".avif", ".mp3", ".mp4", ".webm", ".woff2":
		return zip.Store
	default:
		return zip.Deflate
	}
}
