package update

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"strings"
)

// checksumFor returns the SHA-256 listed for name in a `shasum -a 256` file.
func checksumFor(checksums, name string) (string, bool) {
	for _, line := range strings.Split(checksums, "\n") {
		f := strings.Fields(line)
		if len(f) == 2 && strings.TrimPrefix(f[1], "*") == name {
			return strings.ToLower(f[0]), true
		}
	}
	return "", false
}

func sha256File(p string) (string, error) {
	f, err := os.Open(p)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// verifyChecksum checks the file against checksums.txt; the archive must be listed.
func verifyChecksum(file, checksumsFile string) error {
	raw, err := os.ReadFile(checksumsFile)
	if err != nil {
		return err
	}
	name := fileBase(file)
	want, ok := checksumFor(string(raw), name)
	if !ok {
		return fmt.Errorf("%s is not listed in %s; refusing to install it", name, ChecksumsName)
	}
	got, err := sha256File(file)
	if err != nil {
		return err
	}
	if got != want {
		return fmt.Errorf("checksum mismatch for %s (expected %s, got %s); refusing to install it", name, want, got)
	}
	return nil
}

func fileBase(p string) string {
	if i := strings.LastIndexAny(p, `/\`); i >= 0 {
		return p[i+1:]
	}
	return p
}
