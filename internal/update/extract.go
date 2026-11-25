package update

import (
	"archive/tar"
	"archive/zip"
	"compress/gzip"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"strings"
)

// maxBinary bounds the extracted executable.
const maxBinary = 300 << 20

// safeName cleans an archive entry name and rejects absolute paths, traversal
// and NUL/backslash tricks.
func safeName(name string) (string, error) {
	if name == "" || strings.ContainsAny(name, "\x00\\") || strings.HasPrefix(name, "/") {
		return "", fmt.Errorf("unsafe archive entry %q", name)
	}
	for _, seg := range strings.Split(name, "/") {
		if seg == ".." {
			return "", fmt.Errorf("unsafe archive entry %q (path traversal)", name)
		}
	}
	return strings.TrimPrefix(path.Clean(name), "./"), nil
}

// extractBinary copies the single top-level entry binName out of the archive
// (.tar.gz or .zip) into dst. Other regular files (the README) are skipped;
// path traversal, symlinks, hard links, devices and a non-regular binary entry
// fail the whole extraction.
func extractBinary(archive string, dst io.Writer, binName string) error {
	if strings.HasSuffix(archive, ".zip") {
		return extractZip(archive, dst, binName)
	}
	return extractTar(archive, dst, binName)
}

func extractTar(archive string, dst io.Writer, binName string) error {
	f, err := os.Open(archive)
	if err != nil {
		return err
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		return fmt.Errorf("read %s: %w", archive, err)
	}
	defer gz.Close()
	tr := tar.NewReader(gz)
	found := false
	for {
		hdr, err := tr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return fmt.Errorf("read %s: %w", archive, err)
		}
		name, err := safeName(hdr.Name)
		if err != nil {
			return err
		}
		switch hdr.Typeflag {
		case tar.TypeDir:
			continue
		case tar.TypeReg:
		default:
			return fmt.Errorf("unsupported archive entry %q (type %q): only regular files are allowed", hdr.Name, hdr.Typeflag)
		}
		if name != binName {
			continue
		}
		if found {
			return fmt.Errorf("archive contains %s twice", binName)
		}
		found = true
		if hdr.Size > maxBinary {
			return fmt.Errorf("%s is larger than %d MB", binName, maxBinary>>20)
		}
		if _, err := io.Copy(dst, io.LimitReader(tr, maxBinary)); err != nil {
			return err
		}
	}
	if !found {
		return fmt.Errorf("%s not found in %s", binName, archive)
	}
	return nil
}

func extractZip(archive string, dst io.Writer, binName string) error {
	zr, err := zip.OpenReader(archive)
	if err != nil {
		return fmt.Errorf("read %s: %w", archive, err)
	}
	defer zr.Close()
	found := false
	for _, zf := range zr.File {
		name, err := safeName(zf.Name)
		if err != nil {
			return err
		}
		mode := zf.Mode()
		if mode.IsDir() || strings.HasSuffix(zf.Name, "/") {
			continue
		}
		if !mode.IsRegular() {
			return fmt.Errorf("unsupported archive entry %q (mode %v): only regular files are allowed", zf.Name, mode)
		}
		if name != binName {
			continue
		}
		if found {
			return fmt.Errorf("archive contains %s twice", binName)
		}
		found = true
		if zf.UncompressedSize64 > maxBinary {
			return fmt.Errorf("%s is larger than %d MB", binName, maxBinary>>20)
		}
		rc, err := zf.Open()
		if err != nil {
			return err
		}
		_, err = io.Copy(dst, io.LimitReader(rc, maxBinary))
		_ = rc.Close()
		if err != nil {
			return err
		}
	}
	if !found {
		return fmt.Errorf("%s not found in %s", binName, archive)
	}
	return nil
}
