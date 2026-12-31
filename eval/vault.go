package eval

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

const (
	MinNotes = 80
	MaxNotes = 120
)

// CountNotes returns Markdown notes in the fixture vault, excluding config files.
func CountNotes(vaultPath string) (int, error) {
	n := 0
	err := filepath.Walk(vaultPath, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if info.IsDir() {
			name := info.Name()
			if name == ".raven" || name == ".trash" || name == ".git" {
				return filepath.SkipDir
			}
			return nil
		}
		if strings.HasSuffix(info.Name(), ".md") {
			n++
		}
		return nil
	})
	return n, err
}

// CopyVault copies the fixture vault into dest, skipping derived index files.
func CopyVault(src, dest string) error {
	return filepath.Walk(src, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}
		if rel == "." {
			return os.MkdirAll(dest, 0o755)
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("symlink in vault copy: %s", rel)
		}
		base := info.Name()
		if info.IsDir() && (base == ".raven" || base == ".trash" || base == ".git") {
			return filepath.SkipDir
		}
		target := filepath.Join(dest, rel)
		if info.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		return copyFile(path, target)
	})
}

func copyFile(src, dest string) error {
	if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
		return err
	}
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dest, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	defer out.Close()
	_, err = io.Copy(out, in)
	return err
}

// WriteEmbeddingsConfig appends search.embeddings to the copied vault config.
func WriteEmbeddingsConfig(vaultPath, endpoint, apiKeyEnv string) error {
	path := filepath.Join(vaultPath, "raven.yaml")
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	var b strings.Builder
	b.Write(data)
	if !strings.HasSuffix(string(data), "\n") {
		b.WriteByte('\n')
	}
	b.WriteString("\nsearch:\n  embeddings:\n    endpoint: ")
	b.WriteString(endpoint)
	b.WriteByte('\n')
	if apiKeyEnv != "" {
		b.WriteString("    api_key_env: ")
		b.WriteString(apiKeyEnv)
		b.WriteByte('\n')
	}
	return os.WriteFile(path, []byte(b.String()), 0o644)
}

// LoadReferenceDate reads the pinned YYYY-MM-DD date.
func LoadReferenceDate(path string) (string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	date := strings.TrimSpace(string(data))
	if len(date) != len("2026-03-18") {
		return "", fmt.Errorf("reference date must be YYYY-MM-DD, got %q", date)
	}
	return date, nil
}
