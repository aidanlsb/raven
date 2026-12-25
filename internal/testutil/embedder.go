package testutil

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

// embedderConcepts gives the fake embedder synonyms: words in one group share a
// vector dimension, so texts can match by meaning without sharing words.
var embedderConcepts = [][]string{
	{"price", "pricing", "cost", "fee"},
	{"hire", "hiring", "recruit", "interview"},
	{"beer", "ipa", "lager", "brewery"},
	{"travel", "flight", "trip"},
}

// FakeEmbedder is a generic embedding server with deterministic vectors.
type FakeEmbedder struct {
	server *httptest.Server

	mu     sync.Mutex
	texts  []string
	status int
	reject string
	dims   int
	model  string
}

// NewFakeEmbedder starts a server that stops when the test ends.
func NewFakeEmbedder(t *testing.T) *FakeEmbedder {
	t.Helper()
	f := &FakeEmbedder{dims: len(embedderConcepts) + 1, model: "fake-1"}
	f.server = httptest.NewServer(http.HandlerFunc(f.serve))
	t.Cleanup(f.server.Close)
	return f
}

// VaultConfig returns raven.yaml content that points a vault at this server.
func (f *FakeEmbedder) VaultConfig() string {
	return fmt.Sprintf("search:\n  embeddings:\n    endpoint: %s\n", f.server.URL)
}

// SetStatus makes every request fail with an HTTP status, or succeed when 0.
func (f *FakeEmbedder) SetStatus(status int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.status = status
}

// RejectText makes requests that contain substr fail with HTTP 400.
func (f *FakeEmbedder) RejectText(substr string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.reject = substr
}

// SetModel changes the opaque identity string the server reports.
func (f *FakeEmbedder) SetModel(model string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.model = model
}

// GrowVectors changes the vector length, as a provider does when it replaces a
// model under the same identity.
func (f *FakeEmbedder) GrowVectors() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.dims++
}

// TakeTexts returns the texts embedded since the last call.
func (f *FakeEmbedder) TakeTexts() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	texts := f.texts
	f.texts = nil
	return texts
}

func (f *FakeEmbedder) serve(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()

	var request struct {
		Input     []string `json:"input"`
		InputType string   `json:"input_type"`
	}
	if err := json.NewDecoder(r.Body).Decode(&request); err != nil || r.URL.Path != "/embeddings" {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	if request.InputType != "query" && request.InputType != "document" {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	if f.status != 0 {
		http.Error(w, "provider failure", f.status)
		return
	}
	data := make([]map[string]any, len(request.Input))
	for i, text := range request.Input {
		if f.reject != "" && strings.Contains(text, f.reject) {
			http.Error(w, "input rejected", http.StatusBadRequest)
			return
		}
		data[i] = map[string]any{"index": i, "embedding": f.vector(text)}
	}
	f.texts = append(f.texts, request.Input...)
	_ = json.NewEncoder(w).Encode(map[string]any{"model": f.model, "data": data})
}

func (f *FakeEmbedder) vector(text string) []float32 {
	vector := make([]float32, f.dims)
	vector[f.dims-1] = 0.1 // keeps texts with no known concept non-zero
	words := strings.FieldsFunc(strings.ToLower(text), func(r rune) bool {
		return (r < 'a' || r > 'z') && (r < '0' || r > '9')
	})
	for _, word := range words {
		for dim, group := range embedderConcepts {
			for _, synonym := range group {
				if word == synonym {
					vector[dim]++
				}
			}
		}
	}
	return vector
}
