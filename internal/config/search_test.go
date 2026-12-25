package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestEmbeddingsConfig(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name         string
		yaml         string
		wantErr      string
		wantNil      bool
		wantEndpoint string
		wantKeyEnv   string
	}{
		{name: "unset", yaml: "auto_reindex: true\n", wantNil: true},
		{name: "empty search block", yaml: "search: {}\n", wantNil: true},
		{name: "endpoint only", yaml: "search: {embeddings: {endpoint: 'http://localhost:8080/v1/'}}\n", wantEndpoint: "http://localhost:8080/v1"},
		{name: "explicit key", yaml: "search: {embeddings: {endpoint: 'https://x.test', api_key_env: X_KEY}}\n", wantEndpoint: "https://x.test", wantKeyEnv: "X_KEY"},
		{name: "missing endpoint", yaml: "search: {embeddings: {api_key_env: X_KEY}}\n", wantErr: "search.embeddings.endpoint"},
		{name: "bad endpoint", yaml: "search: {embeddings: {endpoint: 'localhost:11434'}}\n", wantErr: "search.embeddings.endpoint"},
		{name: "legacy provider", yaml: "search: {embeddings: {provider: example, endpoint: 'http://localhost:11434'}}\n", wantErr: "search.embeddings.provider"},
		{name: "legacy model", yaml: "search: {embeddings: {model: m, endpoint: 'http://localhost:11434'}}\n", wantErr: "search.embeddings.model"},
		{name: "legacy query prefix", yaml: "search: {embeddings: {endpoint: 'http://localhost:11434', query_prefix: 'q: '}}\n", wantErr: "search.embeddings.query_prefix"},
		{name: "legacy document prefix", yaml: "search: {embeddings: {endpoint: 'http://localhost:11434', document_prefix: 'd: '}}\n", wantErr: "search.embeddings.document_prefix"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			if err := os.WriteFile(filepath.Join(dir, "raven.yaml"), []byte(tt.yaml), 0o644); err != nil {
				t.Fatal(err)
			}
			cfg, err := LoadVaultConfig(dir)
			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("error = %v, want %q", err, tt.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			got := cfg.GetEmbeddingsConfig()
			if tt.wantNil {
				if got != nil {
					t.Fatalf("config = %+v, want nil", got)
				}
				return
			}
			if got.Endpoint != tt.wantEndpoint || got.APIKeyEnv != tt.wantKeyEnv {
				t.Fatalf("endpoint %q key %q, want %q %q", got.Endpoint, got.APIKeyEnv, tt.wantEndpoint, tt.wantKeyEnv)
			}

			// Other commands rewrite raven.yaml and must keep this block.
			if err := SaveVaultConfig(dir, cfg); err != nil {
				t.Fatal(err)
			}
			reloaded, err := LoadVaultConfig(dir)
			if err != nil || *reloaded.GetEmbeddingsConfig() != *got {
				t.Fatalf("after save = %+v, %v; want %+v", reloaded.GetEmbeddingsConfig(), err, got)
			}
		})
	}
}
