package cli

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// A key file lets the hook obtain a credential only inside the reviewer process,
// without exporting the credential into yay and its subsequent PKGBUILD children.
func APIKey(path string, getenv func(string) string) (string, error) {
	if path == "" {
		return getenv("OPENROUTER_API_KEY"), nil
	}
	if !filepath.IsAbs(path) {
		return "", errors.New("api-key-file must be an absolute trusted path")
	}
	file, err := os.Open(path)
	if err != nil {
		return "", errors.New("cannot open API key file")
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0 {
		return "", errors.New("API key file must be a regular private file (chmod 600)")
	}
	data, err := io.ReadAll(io.LimitReader(file, 4097))
	if err != nil || len(data) > 4096 {
		return "", errors.New("cannot read API key file or key exceeds 4096 bytes")
	}
	key := strings.TrimSpace(string(data))
	if key == "" || strings.ContainsAny(key, "\r\n") {
		return "", errors.New("API key file must contain one nonempty key")
	}
	return key, nil
}
