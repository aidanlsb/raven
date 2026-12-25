// Package embedding turns text into vectors through a configured HTTP endpoint.
package embedding

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/aidanlsb/raven/internal/config"
)

const (
	// BatchSize is the number of texts callers should send per request.
	BatchSize = 32

	// requestTimeout allows for a local model that must load before it answers.
	requestTimeout   = 2 * time.Minute
	maxResponseBytes = 64 << 20
	maxErrorBytes    = 300
)

// StatusError is a non-2xx response from the provider.
type StatusError struct {
	StatusCode int
	Body       string
}

func (e *StatusError) Error() string {
	if e.Body == "" {
		return fmt.Sprintf("embedding provider returned HTTP %d", e.StatusCode)
	}
	return fmt.Sprintf("embedding provider returned HTTP %d: %s", e.StatusCode, e.Body)
}

// IsInputRejected reports whether the provider refused the text itself, as
// opposed to being unreachable, misconfigured, or unauthorized.
func IsInputRejected(err error) bool {
	var statusErr *StatusError
	if !errors.As(err, &statusErr) {
		return false
	}
	switch statusErr.StatusCode {
	case http.StatusBadRequest, http.StatusRequestEntityTooLarge, http.StatusUnprocessableEntity:
		return true
	}
	return false
}

// Client requests embeddings from one configured provider and model.
type Client struct {
	cfg        config.EmbeddingsConfig
	httpClient *http.Client
}

// New returns a client for cfg, which must have defaults applied
// (see config.VaultConfig.GetEmbeddingsConfig).
func New(cfg config.EmbeddingsConfig) *Client {
	return &Client{
		cfg: cfg,
		httpClient: &http.Client{
			Timeout: requestTimeout,
			// A redirect would resend note text to a host the user did not
			// configure.
			CheckRedirect: func(*http.Request, []*http.Request) error {
				return http.ErrUseLastResponse
			},
		},
	}
}

// ModelKey identifies which stored vectors are comparable with this client's.
// It covers everything in the config that changes a document's vector.
func ModelKey(cfg config.EmbeddingsConfig) string {
	key := cfg.Provider + ":" + cfg.Model
	if cfg.DocumentPrefix != "" {
		key += "|" + cfg.DocumentPrefix
	}
	return key
}

// EmbedDocuments returns one unit-length vector per text, in order.
func (c *Client) EmbedDocuments(ctx context.Context, texts []string) ([][]float32, error) {
	return c.embed(ctx, c.cfg.DocumentPrefix, texts)
}

// EmbedQuery returns the unit-length vector for a search query.
func (c *Client) EmbedQuery(ctx context.Context, query string) ([]float32, error) {
	vectors, err := c.embed(ctx, c.cfg.QueryPrefix, []string{query})
	if err != nil {
		return nil, err
	}
	return vectors[0], nil
}

func (c *Client) embed(ctx context.Context, prefix string, texts []string) ([][]float32, error) {
	if len(texts) == 0 {
		return nil, nil
	}
	input := make([]string, len(texts))
	for i, text := range texts {
		input[i] = prefix + text
	}

	var vectors [][]float32
	var err error
	switch c.cfg.Provider {
	case config.EmbeddingProviderOllama:
		vectors, err = c.embedOllama(ctx, input)
	case config.EmbeddingProviderOpenAI:
		vectors, err = c.embedOpenAI(ctx, input)
	default:
		return nil, fmt.Errorf("unknown embedding provider %q", c.cfg.Provider)
	}
	if err != nil {
		return nil, err
	}

	if len(vectors) != len(texts) {
		return nil, fmt.Errorf("embedding provider returned %d vectors for %d texts", len(vectors), len(texts))
	}
	for i := range vectors {
		if len(vectors[i]) != len(vectors[0]) {
			return nil, errors.New("embedding provider returned vectors of different lengths")
		}
		if err := normalize(vectors[i]); err != nil {
			return nil, err
		}
	}
	return vectors, nil
}

func (c *Client) embedOllama(ctx context.Context, input []string) ([][]float32, error) {
	var response struct {
		Embeddings [][]float32 `json:"embeddings"`
	}
	request := map[string]any{"model": c.cfg.Model, "input": input}
	if err := c.post(ctx, "/api/embed", request, &response); err != nil {
		return nil, err
	}
	return response.Embeddings, nil
}

func (c *Client) embedOpenAI(ctx context.Context, input []string) ([][]float32, error) {
	var response struct {
		Data []struct {
			Index     int       `json:"index"`
			Embedding []float32 `json:"embedding"`
		} `json:"data"`
	}
	request := map[string]any{"model": c.cfg.Model, "input": input, "encoding_format": "float"}
	if err := c.post(ctx, "/embeddings", request, &response); err != nil {
		return nil, err
	}
	if len(response.Data) != len(input) {
		return nil, fmt.Errorf("embedding provider returned %d vectors for %d texts", len(response.Data), len(input))
	}
	vectors := make([][]float32, len(input))
	for _, item := range response.Data {
		if item.Index < 0 || item.Index >= len(vectors) || vectors[item.Index] != nil {
			return nil, fmt.Errorf("embedding provider returned an invalid vector index %d", item.Index)
		}
		vectors[item.Index] = item.Embedding
	}
	return vectors, nil
}

func (c *Client) post(ctx context.Context, path string, body, out any) error {
	payload, err := json.Marshal(body)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.cfg.Endpoint+path, bytes.NewReader(payload))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	if c.cfg.APIKeyEnv != "" {
		key := strings.TrimSpace(os.Getenv(c.cfg.APIKeyEnv))
		if key == "" {
			return fmt.Errorf("environment variable %s is not set", c.cfg.APIKeyEnv)
		}
		req.Header.Set("Authorization", "Bearer "+key)
	}

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return fmt.Errorf("embedding request failed: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		message, _ := io.ReadAll(io.LimitReader(resp.Body, maxErrorBytes))
		return &StatusError{StatusCode: resp.StatusCode, Body: strings.TrimSpace(strings.ToValidUTF8(string(message), ""))}
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, maxResponseBytes)).Decode(out); err != nil {
		return fmt.Errorf("failed to read embedding response: %w", err)
	}
	return nil
}

// normalize scales vector to unit length, so cosine similarity is a dot product.
func normalize(vector []float32) error {
	var sum float64
	for _, v := range vector {
		sum += float64(v) * float64(v)
	}
	if sum == 0 || math.IsNaN(sum) || math.IsInf(sum, 0) {
		return errors.New("embedding provider returned an empty or invalid vector")
	}
	norm := math.Sqrt(sum)
	for i := range vector {
		vector[i] = float32(float64(vector[i]) / norm)
	}
	return nil
}
