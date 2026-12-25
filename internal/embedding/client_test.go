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

func TestEmbedContract(t *testing.T) {
	t.Setenv("RAVEN_TEST_EMBED_KEY", "secret")

	tests := []struct {
		name      string
		cfg       config.EmbeddingsConfig
		query     bool
		wantType  string
		wantAuth  string
		response  string
		wantModel string
		wantInput string
	}{
		{
			name:      "documents restore order by index",
			wantType:  "document",
			response:  `{"model":"vec-a","data":[{"index":1,"embedding":[0,2]},{"index":0,"embedding":[3,4]}]}`,
			wantModel: "vec-a",
			wantInput: "a|b",
		},
		{
			name:      "query uses input_type query and optional key",
			cfg:       config.EmbeddingsConfig{APIKeyEnv: "RAVEN_TEST_EMBED_KEY"},
			query:     true,
			wantType:  "query",
			wantAuth:  "Bearer secret",
			response:  `{"model":"vec-a","data":[{"index":0,"embedding":[3,4]}]}`,
			wantModel: "vec-a",
			wantInput: "a",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var gotPath, gotType, gotInput string
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				gotPath = r.URL.Path
				if r.Header.Get("Authorization") != tt.wantAuth {
					t.Errorf("auth = %q, want %q", r.Header.Get("Authorization"), tt.wantAuth)
				}
				var raw map[string]any
				if err := json.NewDecoder(r.Body).Decode(&raw); err != nil {
					t.Errorf("decode request: %v", err)
				}
				if _, hasModel := raw["model"]; hasModel {
					t.Errorf("request included a model field: %#v", raw)
				}
				var body struct {
					Input     []string `json:"input"`
					InputType string   `json:"input_type"`
				}
				encoded, _ := json.Marshal(raw)
				_ = json.Unmarshal(encoded, &body)
				gotType = body.InputType
				gotInput = strings.Join(body.Input, "|")
				_, _ = w.Write([]byte(tt.response))
			}))
			defer server.Close()
			tt.cfg.Endpoint = server.URL

			client := New(tt.cfg)
			if tt.query {
				vector, model, err := client.EmbedQuery(context.Background(), "a")
				if err != nil {
					t.Fatalf("EmbedQuery() error: %v", err)
				}
				if model != tt.wantModel {
					t.Fatalf("model = %q, want %q", model, tt.wantModel)
				}
				if math.Abs(float64(vector[0])-0.6) > 1e-6 {
					t.Fatalf("vector = %v, want unit vector", vector)
				}
			} else {
				vectors, model, err := client.EmbedDocuments(context.Background(), []string{"a", "b"})
				if err != nil {
					t.Fatalf("EmbedDocuments() error: %v", err)
				}
				if model != tt.wantModel {
					t.Fatalf("model = %q, want %q", model, tt.wantModel)
				}
				if math.Abs(float64(vectors[0][0])-0.6) > 1e-6 || vectors[1][1] != 1 {
					t.Fatalf("vectors = %v, want unit vectors in request order", vectors)
				}
			}
			if gotPath != "/embeddings" || gotType != tt.wantType || gotInput != tt.wantInput {
				t.Fatalf("path %q input_type %q input %q, want /embeddings %q %q", gotPath, gotType, gotInput, tt.wantType, tt.wantInput)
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
		{name: "provider missing", status: 404, body: "not found", wantErr: "HTTP 404"},
		{name: "wrong count", status: 200, body: `{"model":"m","data":[]}`, wantErr: "0 vectors for 1 texts"},
		{name: "missing model", status: 200, body: `{"data":[{"index":0,"embedding":[1,0]}]}`, wantErr: "no model identity"},
		{name: "zero vector", status: 200, body: `{"model":"m","data":[{"index":0,"embedding":[0,0]}]}`, wantErr: "empty or invalid vector"},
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

			client := New(config.EmbeddingsConfig{Endpoint: server.URL, APIKeyEnv: tt.keyEnv})
			_, _, err := client.EmbedQuery(context.Background(), "q")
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

	_, _, err := New(config.EmbeddingsConfig{Endpoint: server.URL}).
		EmbedQuery(context.Background(), "private note")
	if err == nil || reached {
		t.Fatalf("err = %v, redirect target reached = %v; want an error and no request", err, reached)
	}
}
