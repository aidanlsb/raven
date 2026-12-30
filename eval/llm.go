package eval

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// ToolSpec is an OpenAI-style function tool.
type ToolSpec struct {
	Name        string
	Description string
	Parameters  map[string]any
}

// ChatMessage is one turn in the agent loop.
type ChatMessage struct {
	Role       string     `json:"role"`
	Content    string     `json:"content,omitempty"`
	ToolCalls  []ToolCall `json:"tool_calls,omitempty"`
	ToolCallID string     `json:"tool_call_id,omitempty"`
}

// ToolCall is a model-requested tool invocation.
type ToolCall struct {
	ID       string `json:"id"`
	Type     string `json:"type"`
	Function struct {
		Name      string `json:"name"`
		Arguments string `json:"arguments"`
	} `json:"function"`
}

// Usage counts tokens from the chat API.
type Usage struct {
	InputTokens  int `json:"input_tokens"`
	OutputTokens int `json:"output_tokens"`
}

// LLM talks to an OpenAI-compatible chat completions endpoint.
type LLM struct {
	BaseURL    string
	APIKey     string
	Model      string
	HTTPClient *http.Client
}

type chatRequest struct {
	Model    string        `json:"model"`
	Messages []ChatMessage `json:"messages"`
	Tools    []chatTool    `json:"tools,omitempty"`
}

type chatTool struct {
	Type     string `json:"type"`
	Function struct {
		Name        string         `json:"name"`
		Description string         `json:"description"`
		Parameters  map[string]any `json:"parameters"`
	} `json:"function"`
}

type chatResponse struct {
	Choices []struct {
		Message ChatMessage `json:"message"`
	} `json:"choices"`
	Usage struct {
		PromptTokens     int `json:"prompt_tokens"`
		CompletionTokens int `json:"completion_tokens"`
	} `json:"usage"`
	Error *struct {
		Message string `json:"message"`
	} `json:"error"`
}

// Complete sends one chat completion request.
func (l *LLM) Complete(messages []ChatMessage, tools []ToolSpec) (ChatMessage, Usage, error) {
	reqBody := chatRequest{Model: l.Model, Messages: messages}
	for _, spec := range tools {
		var tool chatTool
		tool.Type = "function"
		tool.Function.Name = spec.Name
		tool.Function.Description = spec.Description
		tool.Function.Parameters = spec.Parameters
		reqBody.Tools = append(reqBody.Tools, tool)
	}
	payload, err := json.Marshal(reqBody)
	if err != nil {
		return ChatMessage{}, Usage{}, err
	}
	url := strings.TrimRight(l.BaseURL, "/") + "/chat/completions"
	req, err := http.NewRequest(http.MethodPost, url, bytes.NewReader(payload))
	if err != nil {
		return ChatMessage{}, Usage{}, err
	}
	req.Header.Set("Content-Type", "application/json")
	if l.APIKey != "" {
		req.Header.Set("Authorization", "Bearer "+l.APIKey)
	}
	client := l.HTTPClient
	if client == nil {
		client = &http.Client{Timeout: 120 * time.Second}
	}
	resp, err := client.Do(req)
	if err != nil {
		return ChatMessage{}, Usage{}, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return ChatMessage{}, Usage{}, err
	}
	var parsed chatResponse
	if err := json.Unmarshal(body, &parsed); err != nil {
		return ChatMessage{}, Usage{}, fmt.Errorf("decode chat response: %w (%s)", err, truncate(string(body), 400))
	}
	if parsed.Error != nil {
		return ChatMessage{}, Usage{}, fmt.Errorf("chat API: %s", parsed.Error.Message)
	}
	if resp.StatusCode >= 300 {
		return ChatMessage{}, Usage{}, fmt.Errorf("chat API HTTP %d: %s", resp.StatusCode, truncate(string(body), 400))
	}
	if len(parsed.Choices) == 0 {
		return ChatMessage{}, Usage{}, fmt.Errorf("chat API returned no choices")
	}
	usage := Usage{InputTokens: parsed.Usage.PromptTokens, OutputTokens: parsed.Usage.CompletionTokens}
	return parsed.Choices[0].Message, usage, nil
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n]
}
