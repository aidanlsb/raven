package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestUnknownSearchConfigKeysAreIgnored(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		yaml string
	}{
		{name: "search embeddings", yaml: "search:\n  embeddings:\n    endpoint: http://localhost:8080/v1\n"},
		{name: "empty search block", yaml: "search: {}\n"},
		{name: "other unknown key", yaml: "not_a_raven_key: true\n"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			if err := os.WriteFile(filepath.Join(dir, "raven.yaml"), []byte(tt.yaml), 0o644); err != nil {
				t.Fatal(err)
			}
			if _, err := LoadVaultConfig(dir); err != nil {
				t.Fatalf("LoadVaultConfig() error = %v, want unknown keys ignored", err)
			}
		})
	}
}
