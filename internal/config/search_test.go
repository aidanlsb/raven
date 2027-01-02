package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRemovedSearchConfig(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		yaml string
	}{
		{name: "search embeddings", yaml: "search:\n  embeddings:\n    endpoint: http://localhost:8080/v1\n"},
		{name: "empty search block", yaml: "search: {}\n"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			if err := os.WriteFile(filepath.Join(dir, "raven.yaml"), []byte(tt.yaml), 0o644); err != nil {
				t.Fatal(err)
			}
			_, err := LoadVaultConfig(dir)
			if err == nil || !strings.Contains(err.Error(), "semantic search was removed") {
				t.Fatalf("error = %v, want semantic search was removed", err)
			}
		})
	}
}
