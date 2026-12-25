package config

import (
	"fmt"
	"net/url"
	"strings"

	"gopkg.in/yaml.v3"
)

// SearchConfig configures `rvn search`.
type SearchConfig struct {
	// Embeddings enables semantic and hybrid search. Search is keyword-only
	// when it is unset.
	Embeddings *EmbeddingsConfig `yaml:"embeddings,omitempty"`
}

// EmbeddingsConfig selects the HTTP endpoint that turns note text into vectors.
type EmbeddingsConfig struct {
	// Endpoint is the embedding service base URL. Raven posts to
	// <endpoint>/embeddings.
	Endpoint string `yaml:"endpoint"`

	// APIKeyEnv names the environment variable that holds the API key. Unset
	// means Raven sends no Authorization header.
	APIKeyEnv string `yaml:"api_key_env,omitempty"`
}

// UnmarshalYAML rejects settings that could never work, so a typo surfaces as a
// config error instead of silently disabling semantic search.
func (ec *EmbeddingsConfig) UnmarshalYAML(value *yaml.Node) error {
	if value.Kind != yaml.MappingNode {
		return fmt.Errorf("search.embeddings must be a mapping")
	}
	for i := 0; i < len(value.Content)-1; i += 2 {
		switch value.Content[i].Value {
		case "endpoint", "api_key_env":
		default:
			return fmt.Errorf("search.embeddings.%s is not supported", value.Content[i].Value)
		}
	}

	type plain EmbeddingsConfig
	var p plain
	if err := value.Decode(&p); err != nil {
		return err
	}
	*ec = EmbeddingsConfig(p)

	if strings.TrimSpace(ec.Endpoint) == "" {
		return fmt.Errorf("search.embeddings.endpoint is required")
	}
	parsed, err := url.Parse(ec.Endpoint)
	if err != nil || parsed.Host == "" || (parsed.Scheme != "http" && parsed.Scheme != "https") {
		return fmt.Errorf("search.embeddings.endpoint must be an http or https URL")
	}
	return nil
}

// GetEmbeddingsConfig returns the embeddings config with the endpoint
// normalized, or nil when embeddings are not configured.
func (vc *VaultConfig) GetEmbeddingsConfig() *EmbeddingsConfig {
	if vc == nil || vc.Search == nil || vc.Search.Embeddings == nil {
		return nil
	}
	cfg := *vc.Search.Embeddings
	cfg.Endpoint = strings.TrimRight(strings.TrimSpace(cfg.Endpoint), "/")
	cfg.APIKeyEnv = strings.TrimSpace(cfg.APIKeyEnv)
	return &cfg
}
