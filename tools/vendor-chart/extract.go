package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
)

// extract unpacks a gzipped tar archive into dir. It accepts only regular files
// and directories whose paths stay inside dir.
func extract(archive []byte, dir string) error {
	compressed, err := gzip.NewReader(bytes.NewReader(archive))
	if err != nil {
		return err
	}
	// The limit stops a small archive from expanding without end.
	reader := tar.NewReader(io.LimitReader(compressed, maxDownload))
	for {
		header, err := reader.Next()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("read the archive: %w", err)
		}
		if !filepath.IsLocal(header.Name) {
			return fmt.Errorf("the archive contains the path %q", header.Name)
		}
		path := filepath.Join(dir, header.Name) //nolint:gosec // The check above keeps the path inside dir.
		switch header.Typeflag {
		case tar.TypeDir:
			err = os.MkdirAll(path, 0o750)
		case tar.TypeReg:
			err = extractFile(reader, path)
		default:
			err = fmt.Errorf("the archive contains %q, which is not a file", header.Name)
		}
		if err != nil {
			return err
		}
	}
}

func extractFile(content io.Reader, path string) error {
	data, err := io.ReadAll(content)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		return err
	}
	return os.WriteFile(path, data, 0o600)
}
