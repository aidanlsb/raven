// Package contenthash computes the deterministic file identity used by
// rvn read --json and optional --if-match optimistic concurrency checks.
package contenthash

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"strings"

	"github.com/aidanlsb/raven/internal/atomicfile"
	"github.com/aidanlsb/raven/internal/codes"
	"github.com/aidanlsb/raven/internal/svcerr"
)

// Sum returns the hex SHA-256 of content bytes.
func Sum(content []byte) string {
	sum := sha256.Sum256(content)
	return hex.EncodeToString(sum[:])
}

// File returns the hex SHA-256 of the file at path.
func File(path string) (string, error) {
	content, err := atomicfile.ReadFile(path)
	if err != nil {
		return "", err
	}
	return Sum(content), nil
}

// Normalize trims space and lowercases a caller-supplied hash.
func Normalize(hash string) string {
	return strings.ToLower(strings.TrimSpace(hash))
}

// Check compares expected against the current file hash. An empty expected
// value is a no-op so --if-match stays optional. The check must run while the
// caller holds the vault write lock.
func Check(path, expected string) error {
	expected = Normalize(expected)
	if expected == "" {
		return nil
	}
	current, err := File(path)
	if err != nil {
		if os.IsNotExist(err) {
			return svcerr.Wrap(codes.ErrFileNotFound, fmt.Sprintf("file does not exist: %s", path), err).
				WithSuggestion("Re-read the file and retry with the current content_hash")
		}
		return svcerr.Wrap(codes.ErrFileRead, "failed to read file for --if-match", err)
	}
	if current == expected {
		return nil
	}
	return svcerr.New(codes.ErrConflict, "file content changed since the supplied --if-match hash").
		WithSuggestion("Re-read the file, then retry with the current content_hash").
		WithDetails(map[string]any{
			"current_hash":  current,
			"expected_hash": expected,
			"path":          path,
		})
}
