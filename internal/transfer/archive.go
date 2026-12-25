package transfer

import (
	"archive/zip"
	"bufio"
	"compress/flate"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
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
	err = filepath.WalkDir(source.root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil || path == source.root || source.isExcluded(path) {
			return err
		}
		if source.changed != nil && !source.changed[path] {
			return nil
		}
		hasEntries = true
		return source.addEntry(archive, path, entry)
	})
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

func (source LocalDir) isExcluded(path string) bool {
	// Where - keep the active config and SSH credentials out of the upload.
	for _, excluded := range source.excluded {
		if path == excluded || (runtime.GOOS == "windows" && strings.EqualFold(path, excluded)) {
			return true
		}
	}
	return false
}

func (source LocalDir) addEntry(archive *zip.Writer, path string, entry fs.DirEntry) error {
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
	written, err := io.Copy(writer, file)
	if err == nil && written != info.Size() {
		err = fmt.Errorf("file size changed during upload: %s", path)
	}
	return errors.Join(err, file.Close())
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
