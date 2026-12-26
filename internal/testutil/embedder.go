package testutil

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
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

	mu            sync.Mutex
	texts         []string
	batches       [][]string
	status        int
	reject        string
	dims          int
	model         string
	delay         time.Duration
	failAfter     int
	requests      int
	inFlight      int
	maxConcurrent int
	cancelled     int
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
	f.batches = nil
	return texts
}

// TakeBatches returns each successful request's input since the last call.
func (f *FakeEmbedder) TakeBatches() [][]string {
	f.mu.Lock()
	defer f.mu.Unlock()
	batches := f.batches
	f.batches = nil
	f.texts = nil
	return batches
}

// SetDelay slows every request so concurrent callers can overlap.
func (f *FakeEmbedder) SetDelay(delay time.Duration) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.delay = delay
}

// FailAfter makes later requests fail with HTTP 500 after n successful ones.
// Zero disables the limit.
func (f *FakeEmbedder) FailAfter(n int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.failAfter = n
}

// MaxConcurrent is the peak number of overlapping requests seen so far.
func (f *FakeEmbedder) MaxConcurrent() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.maxConcurrent
}

// Cancelled is the number of requests that stopped because the client hung up.
func (f *FakeEmbedder) Cancelled() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.cancelled
}

func (f *FakeEmbedder) serve(w http.ResponseWriter, r *http.Request) {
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

	f.mu.Lock()
	f.inFlight++
	if f.inFlight > f.maxConcurrent {
		f.maxConcurrent = f.inFlight
	}
	delay := f.delay
	status := f.status
	reject := f.reject
	failAfter := f.failAfter
	dims := f.dims
	f.mu.Unlock()
	defer func() {
		f.mu.Lock()
		f.inFlight--
		f.mu.Unlock()
	}()

	f.mu.Lock()
	f.requests++
	reqNum := f.requests
	if status == 0 && failAfter > 0 && reqNum > failAfter {
		status = http.StatusInternalServerError
	}
	f.mu.Unlock()

	if status != 0 {
		http.Error(w, "provider failure", status)
		return
	}

	if delay > 0 {
		timer := time.NewTimer(delay)
		select {
		case <-r.Context().Done():
			timer.Stop()
			f.mu.Lock()
			f.cancelled++
			f.mu.Unlock()
			return
		case <-timer.C:
		}
	}

	data := make([]map[string]any, len(request.Input))
	for i, text := range request.Input {
		if reject != "" && strings.Contains(text, reject) {
			http.Error(w, "input rejected", http.StatusBadRequest)
			return
		}
		data[i] = map[string]any{"index": i, "embedding": embedderVector(text, dims)}
	}

	f.mu.Lock()
	f.texts = append(f.texts, request.Input...)
	f.batches = append(f.batches, append([]string(nil), request.Input...))
	model := f.model
	f.mu.Unlock()
	_ = json.NewEncoder(w).Encode(map[string]any{"model": model, "data": data})
}

func embedderVector(text string, dims int) []float32 {
	vector := make([]float32, dims)
	vector[dims-1] = 0.1 // keeps texts with no known concept non-zero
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
