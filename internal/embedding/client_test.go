package embedding

import (
	"context"
	"encoding/json"
	"math"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/aidanlsb/raven/internal/config"
)

func TestEmbedProtocols(t *testing.T) {
	t.Setenv("RAVEN_TEST_EMBED_KEY", "secret")

	tests := []struct {
		name     string
		cfg      config.EmbeddingsConfig
		wantPath string
		wantAuth string
		response string
	}{
		{
			name:     "ollama",
			cfg:      config.EmbeddingsConfig{Provider: "ollama", Model: "m", DocumentPrefix: "doc: "},
			wantPath: "/api/embed",
			response: `{"embeddings":[[3,4],[0,2]]}`,
		},
		{
			name:     "openai restores order by index",
			cfg:      config.EmbeddingsConfig{Provider: "openai", Model: "m", DocumentPrefix: "doc: ", APIKeyEnv: "RAVEN_TEST_EMBED_KEY"},
			wantPath: "/embeddings",
			wantAuth: "Bearer secret",
			response: `{"data":[{"index":1,"embedding":[0,2]},{"index":0,"embedding":[3,4]}]}`,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var input []string
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != tt.wantPath || r.Header.Get("Authorization") != tt.wantAuth {
					t.Errorf("request = %s auth %q, want %s auth %q", r.URL.Path, r.Header.Get("Authorization"), tt.wantPath, tt.wantAuth)
				}
				var body struct {
					Input []string `json:"input"`
				}
				_ = json.NewDecoder(r.Body).Decode(&body)
				input = body.Input
				_, _ = w.Write([]byte(tt.response))
			}))
			defer server.Close()
			tt.cfg.Endpoint = server.URL

			vectors, err := New(tt.cfg).EmbedDocuments(context.Background(), []string{"a", "b"})
			if err != nil {
				t.Fatalf("EmbedDocuments() error: %v", err)
			}
			if strings.Join(input, "|") != "doc: a|doc: b" {
				t.Fatalf("input = %q, want prefixed texts", input)
			}
			if math.Abs(float64(vectors[0][0])-0.6) > 1e-6 || vectors[1][1] != 1 {
				t.Fatalf("vectors = %v, want unit vectors in request order", vectors)
			}
		})
	}
}

func TestEmbedFailures(t *testing.T) {
	tests := []struct {
		name         string
		status       int
		body         string
		keyEnv       string
		wantErr      string
		wantRejected bool
	}{
		{name: "input rejected", status: 400, body: "too long", wantErr: "HTTP 400: too long", wantRejected: true},
		{name: "unknown model", status: 404, body: "no model", wantErr: "HTTP 404"},
		{name: "wrong count", status: 200, body: `{"embeddings":[]}`, wantErr: "0 vectors for 1 texts"},
		{name: "zero vector", status: 200, body: `{"embeddings":[[0,0]]}`, wantErr: "empty or invalid vector"},
		{name: "not json", status: 200, body: `<html>`, wantErr: "failed to read embedding response"},
		{name: "missing key", keyEnv: "RAVEN_TEST_UNSET_KEY", wantErr: "RAVEN_TEST_UNSET_KEY is not set"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(tt.status)
				_, _ = w.Write([]byte(tt.body))
			}))
			defer server.Close()

			client := New(config.EmbeddingsConfig{Provider: "ollama", Model: "m", Endpoint: server.URL, APIKeyEnv: tt.keyEnv})
			_, err := client.EmbedQuery(context.Background(), "q")
			if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Fatalf("error = %v, want %q", err, tt.wantErr)
			}
			if IsInputRejected(err) != tt.wantRejected {
				t.Fatalf("IsInputRejected = %v, want %v", !tt.wantRejected, tt.wantRejected)
			}
		})
	}
}

func TestEmbedDoesNotFollowRedirects(t *testing.T) {
	reached := false
	target := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { reached = true }))
	defer target.Close()
	server := httptest.NewServer(http.RedirectHandler(target.URL, http.StatusTemporaryRedirect))
	defer server.Close()

	_, err := New(config.EmbeddingsConfig{Provider: "ollama", Model: "m", Endpoint: server.URL}).
		EmbedQuery(context.Background(), "private note")
	if err == nil || reached {
		t.Fatalf("err = %v, redirect target reached = %v; want an error and no request", err, reached)
	}
}
