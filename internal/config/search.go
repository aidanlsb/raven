package config

import (
	"fmt"
	"net/url"
	"strings"

	"gopkg.in/yaml.v3"
)

// Embedding providers accepted by search.embeddings.provider.
const (
	EmbeddingProviderOllama = "ollama"
	EmbeddingProviderOpenAI = "openai"
)

const (
	defaultOllamaEndpoint  = "http://localhost:11434"
	defaultOpenAIEndpoint  = "https://api.openai.com/v1"
	defaultOpenAIAPIKeyEnv = "OPENAI_API_KEY"
)

// SearchConfig configures `rvn search`.
type SearchConfig struct {
	// Embeddings enables semantic and hybrid search. Search is keyword-only
	// when it is unset.
	Embeddings *EmbeddingsConfig `yaml:"embeddings,omitempty"`
}

// EmbeddingsConfig selects the endpoint that turns note text into vectors.
type EmbeddingsConfig struct {
	// Provider is the endpoint protocol: "ollama" or "openai" (any
	// OpenAI-compatible endpoint).
	Provider string `yaml:"provider"`

	// Model is the embedding model name passed to the provider.
	Model string `yaml:"model"`

	// Endpoint is the provider base URL. Each provider has a default.
	Endpoint string `yaml:"endpoint,omitempty"`

	// APIKeyEnv names the environment variable that holds the API key. It
	// defaults to OPENAI_API_KEY only for the default OpenAI endpoint, so a
	// custom endpoint never receives that key unless the config asks for it.
	APIKeyEnv string `yaml:"api_key_env,omitempty"`

	// QueryPrefix and DocumentPrefix are prepended to the text sent to the
	// provider. Some models require them, such as nomic-embed-text.
	QueryPrefix    string `yaml:"query_prefix,omitempty"`
	DocumentPrefix string `yaml:"document_prefix,omitempty"`
}

// UnmarshalYAML rejects settings that could never work, so a typo surfaces as a
// config error instead of silently disabling semantic search.
func (ec *EmbeddingsConfig) UnmarshalYAML(value *yaml.Node) error {
	type plain EmbeddingsConfig
	var p plain
	if err := value.Decode(&p); err != nil {
		return err
	}
	*ec = EmbeddingsConfig(p)

	switch ec.Provider {
	case EmbeddingProviderOllama, EmbeddingProviderOpenAI:
	default:
		return fmt.Errorf("search.embeddings.provider must be %q or %q, got %q",
			EmbeddingProviderOllama, EmbeddingProviderOpenAI, ec.Provider)
	}
	if strings.TrimSpace(ec.Model) == "" {
		return fmt.Errorf("search.embeddings.model is required")
	}
	if ec.Endpoint != "" {
		parsed, err := url.Parse(ec.Endpoint)
		if err != nil || parsed.Host == "" || (parsed.Scheme != "http" && parsed.Scheme != "https") {
			return fmt.Errorf("search.embeddings.endpoint must be an http or https URL")
		}
	}
	return nil
}

// GetEmbeddingsConfig returns the embeddings config with defaults applied, or
// nil when embeddings are not configured.
func (vc *VaultConfig) GetEmbeddingsConfig() *EmbeddingsConfig {
	if vc == nil || vc.Search == nil || vc.Search.Embeddings == nil {
		return nil
	}
	cfg := *vc.Search.Embeddings
	cfg.Endpoint = strings.TrimRight(cfg.Endpoint, "/")
	if cfg.Endpoint == "" {
		cfg.Endpoint = defaultOllamaEndpoint
		if cfg.Provider == EmbeddingProviderOpenAI {
			cfg.Endpoint = defaultOpenAIEndpoint
		}
	}
	if cfg.APIKeyEnv == "" && cfg.Provider == EmbeddingProviderOpenAI && cfg.Endpoint == defaultOpenAIEndpoint {
		cfg.APIKeyEnv = defaultOpenAIAPIKeyEnv
	}
	return &cfg
}
