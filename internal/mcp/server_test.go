package mcp

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/aidanlsb/raven/internal/buildinfo"
	"github.com/aidanlsb/raven/internal/commandexec"
	"github.com/aidanlsb/raven/internal/versioninfo"
)

func newTestServerWithVault(t *testing.T) *Server {
	t.Helper()

	tmp := t.TempDir()
	schemaPath := filepath.Join(tmp, "schema.yaml")
	if err := os.WriteFile(schemaPath, []byte("types: {}\ntraits: {}\n"), 0644); err != nil {
		t.Fatalf("write schema: %v", err)
	}

	return NewServer(ServerOptions{PinnedVaultPath: tmp})
}

func callResourcesList(t *testing.T, s *Server) []Resource {
	t.Helper()
	resp := callResourcesListResponse(t, s, nil)
	if resp.Error != nil {
		t.Fatalf("resources/list error: %s", resp.Error.Message)
	}
	if len(resp.Result.Resources) == 0 {
		t.Fatal("resources/list returned no resources")
	}
	return resp.Result.Resources
}

func callResourcesListResponse(t *testing.T, s *Server, params map[string]interface{}) struct {
	Result struct {
		Resources    []Resource                `json:"resources"`
		VaultContext *commandexec.VaultContext `json:"vault_context"`
	} `json:"result"`
	Error *RPCError `json:"error,omitempty"`
} {
	t.Helper()

	buf := &bytes.Buffer{}
	s.out = buf

	req := &Request{JSONRPC: "2.0", ID: 1, Method: "resources/list"}
	if params != nil {
		paramsBytes, err := json.Marshal(params)
		if err != nil {
			t.Fatalf("marshal resources/list params: %v", err)
		}
		raw := json.RawMessage(paramsBytes)
		req.Params = &raw
	}
	s.handleResourcesList(req)

	var resp struct {
		Result struct {
			Resources    []Resource                `json:"resources"`
			VaultContext *commandexec.VaultContext `json:"vault_context"`
		} `json:"result"`
		Error *RPCError `json:"error,omitempty"`
	}
	if err := json.Unmarshal(bytes.TrimSpace(buf.Bytes()), &resp); err != nil {
		t.Fatalf("parse resources/list response: %v", err)
	}
	return resp
}

func callResourcesRead(t *testing.T, s *Server, uri string) ResourceContent {
	t.Helper()

	resp := callResourcesReadResponse(t, s, uri)
	if resp.Error != nil {
		t.Fatalf("resources/read error for %s: %s", uri, resp.Error.Message)
	}
	if len(resp.Result.Contents) != 1 {
		t.Fatalf("expected 1 content for %s, got %d", uri, len(resp.Result.Contents))
	}
	return resp.Result.Contents[0]
}

func callResourcesReadResponse(t *testing.T, s *Server, uri string) struct {
	Result struct {
		Contents []ResourceContent `json:"contents"`
	} `json:"result"`
	Error *RPCError `json:"error,omitempty"`
} {
	t.Helper()
	return callResourcesReadResponseWithParams(t, s, map[string]interface{}{"uri": uri})
}

func callResourcesReadResponseWithParams(t *testing.T, s *Server, params map[string]interface{}) struct {
	Result struct {
		Contents []ResourceContent `json:"contents"`
	} `json:"result"`
	Error *RPCError `json:"error,omitempty"`
} {
	t.Helper()

	buf := &bytes.Buffer{}
	s.out = buf
	paramsBytes, err := json.Marshal(params)
	if err != nil {
		t.Fatalf("marshal resources/read params: %v", err)
	}
	raw := json.RawMessage(paramsBytes)
	s.handleResourcesRead(&Request{JSONRPC: "2.0", ID: 1, Method: "resources/read", Params: &raw})

	var resp struct {
		Result struct {
			Contents []ResourceContent `json:"contents"`
		} `json:"result"`
		Error *RPCError `json:"error,omitempty"`
	}
	if err := json.Unmarshal(bytes.TrimSpace(buf.Bytes()), &resp); err != nil {
		t.Fatalf("parse resources/read response: %v", err)
	}
	return resp
}

func hasResourceURI(resources []Resource, uri string) bool {
	for _, resource := range resources {
		if resource.URI == uri {
			return true
		}
	}
	return false
}

func TestInitializeVersionMatchesCLIInjectedVersion(t *testing.T) {
	previousVersion := buildinfo.Version
	t.Cleanup(func() {
		buildinfo.Version = previousVersion
	})
	buildinfo.Version = "v1.2.3"

	executable, err := os.Executable()
	if err != nil {
		t.Fatalf("resolve test executable: %v", err)
	}

	var output bytes.Buffer
	server := NewServerWithExecutable("", executable)
	server.SetIO(strings.NewReader(""), &output)
	server.HandleRequest(&Request{JSONRPC: "2.0", ID: 1, Method: "initialize"})

	var response struct {
		Result struct {
			ServerInfo ServerInfo `json:"serverInfo"`
		} `json:"result"`
		Error *RPCError `json:"error,omitempty"`
	}
	if err := json.NewDecoder(&output).Decode(&response); err != nil {
		t.Fatalf("decode initialize response: %v", err)
	}
	if response.Error != nil {
		t.Fatalf("initialize returned error: %s", response.Error.Message)
	}

	want := versioninfo.Current().Version
	if response.Result.ServerInfo.Version != want {
		t.Fatalf("initialize serverInfo.version = %q, want CLI version %q", response.Result.ServerInfo.Version, want)
	}
}

func TestResourcesListIncludesGuideIndexAndTopics(t *testing.T) {
	t.Parallel()
	s := newTestServerWithVault(t)
	resources := callResourcesList(t, s)

	uris := make(map[string]bool, len(resources))
	for _, resource := range resources {
		uris[resource.URI] = true
	}

	if uris["raven://guide/agent"] {
		t.Fatal("unexpected raven://guide/agent resource in list")
	}

	expected := []string{"raven://guide/index", "raven://schema/current"}
	for _, topic := range guideTopics {
		expected = append(expected, "raven://guide/"+topic.Slug)
	}

	for _, uri := range expected {
		if !uris[uri] {
			t.Fatalf("missing resource in list: %s", uri)
		}
	}
}

func TestResourcesListOmitsAgentInstructionsWhenMissing(t *testing.T) {
	t.Parallel()
	s := newTestServerWithVault(t)
	resources := callResourcesList(t, s)

	if hasResourceURI(resources, vaultAgentInstructionsResourceURI) {
		t.Fatalf("did not expect %s when AGENTS.md is missing", vaultAgentInstructionsResourceURI)
	}
}

func TestResourcesListIncludesAgentInstructionsWhenPresent(t *testing.T) {
	t.Parallel()
	s := newTestServerWithVault(t)
	agentPath := filepath.Join(s.pinnedVaultPath, "AGENTS.md")
	if err := os.WriteFile(agentPath, []byte("# Agent Rules\n"), 0644); err != nil {
		t.Fatalf("write AGENTS.md: %v", err)
	}

	resources := callResourcesList(t, s)
	if !hasResourceURI(resources, vaultAgentInstructionsResourceURI) {
		t.Fatalf("expected %s when AGENTS.md exists", vaultAgentInstructionsResourceURI)
	}
}

func TestResourcesReadGuideIndexAndTopics(t *testing.T) {
	t.Parallel()
	s := newTestServerWithVault(t)

	indexContent := callResourcesRead(t, s, "raven://guide/index")
	if strings.TrimSpace(indexContent.Text) == "" {
		t.Fatal("guide index content is empty")
	}
	if indexContent.MimeType != "text/markdown" {
		t.Fatalf("expected index mimeType text/markdown, got %q", indexContent.MimeType)
	}

	for _, topic := range guideTopics {
		uri := "raven://guide/" + topic.Slug
		if !strings.Contains(indexContent.Text, uri) {
			t.Fatalf("guide index missing topic uri: %s", uri)
		}

		content := callResourcesRead(t, s, uri)
		if strings.TrimSpace(content.Text) == "" {
			t.Fatalf("guide topic %s content is empty", uri)
		}
		if content.MimeType != "text/markdown" {
			t.Fatalf("expected topic %s mimeType text/markdown, got %q", uri, content.MimeType)
		}
	}
}

func TestResourcesReadAgentInstructions(t *testing.T) {
	t.Parallel()
	s := newTestServerWithVault(t)
	expected := "# Agent Rules\nAlways run checks.\n"
	agentPath := filepath.Join(s.pinnedVaultPath, "AGENTS.md")
	if err := os.WriteFile(agentPath, []byte(expected), 0644); err != nil {
		t.Fatalf("write AGENTS.md: %v", err)
	}

	content := callResourcesRead(t, s, vaultAgentInstructionsResourceURI)
	if content.MimeType != "text/markdown" {
		t.Fatalf("expected mimeType text/markdown, got %q", content.MimeType)
	}
	if content.Text != expected {
		t.Fatalf("unexpected AGENTS.md content: got %q want %q", content.Text, expected)
	}
}

func TestResourcesReadAgentInstructionsMissing(t *testing.T) {
	t.Parallel()
	s := newTestServerWithVault(t)
	resp := callResourcesReadResponse(t, s, vaultAgentInstructionsResourceURI)
	if resp.Error == nil {
		t.Fatal("expected error for missing AGENTS.md resource")
	}
	if resp.Error.Code != -32602 {
		t.Fatalf("expected error code -32602, got %d", resp.Error.Code)
	}
}

func TestResourcesReadSchema(t *testing.T) {
	t.Parallel()
	s := newTestServerWithVault(t)
	content := callResourcesRead(t, s, "raven://schema/current")
	if strings.TrimSpace(content.Text) == "" {
		t.Fatal("schema content is empty")
	}
	if content.MimeType != "text/yaml" {
		t.Fatalf("expected schema mimeType text/yaml, got %q", content.MimeType)
	}
	if !strings.Contains(content.Text, "types:") {
		t.Fatalf("expected schema content to include types, got: %q", content.Text)
	}
}

func TestResourcesReadSchemaUsesVaultPathOverrideAgainstPinnedVault(t *testing.T) {
	t.Parallel()

	pinnedVault := t.TempDir()
	overrideVault := t.TempDir()
	if err := os.WriteFile(filepath.Join(pinnedVault, "schema.yaml"), []byte("types:\n  pinned:\n    default_path: pinned/\ntraits: {}\n"), 0o644); err != nil {
		t.Fatalf("write pinned schema: %v", err)
	}
	if err := os.WriteFile(filepath.Join(overrideVault, "schema.yaml"), []byte("types:\n  override:\n    default_path: override/\ntraits: {}\n"), 0o644); err != nil {
		t.Fatalf("write override schema: %v", err)
	}

	s := NewServer(ServerOptions{PinnedVaultPath: pinnedVault})
	resp := callResourcesReadResponseWithParams(t, s, map[string]interface{}{
		"uri":        "raven://schema/current",
		"vault_path": overrideVault,
	})
	if resp.Error != nil {
		t.Fatalf("resources/read error: %s", resp.Error.Message)
	}
	if len(resp.Result.Contents) != 1 {
		t.Fatalf("expected 1 content, got %d", len(resp.Result.Contents))
	}
	text := resp.Result.Contents[0].Text
	if !strings.Contains(text, "override:") {
		t.Fatalf("expected override schema content, got %q", text)
	}
	if strings.Contains(text, "pinned:") {
		t.Fatalf("expected override schema to replace pinned schema, got %q", text)
	}
}

func TestResourcesReadSavedQueriesUsesNamedVaultOverrideAgainstPinnedVault(t *testing.T) {
	t.Parallel()

	tmp := t.TempDir()
	pinnedVault := filepath.Join(tmp, "pinned")
	namedVault := filepath.Join(tmp, "named")
	for _, vaultPath := range []string{pinnedVault, namedVault} {
		if err := os.MkdirAll(vaultPath, 0o755); err != nil {
			t.Fatalf("mkdir vault %s: %v", vaultPath, err)
		}
	}
	if err := os.WriteFile(filepath.Join(pinnedVault, "raven.yaml"), []byte("queries:\n  pinned_query:\n    query: type:project\n"), 0o644); err != nil {
		t.Fatalf("write pinned raven.yaml: %v", err)
	}
	if err := os.WriteFile(filepath.Join(namedVault, "raven.yaml"), []byte("queries:\n  named_query:\n    query: type:person\n"), 0o644); err != nil {
		t.Fatalf("write named raven.yaml: %v", err)
	}

	configPath := filepath.Join(tmp, "config.toml")
	if err := os.WriteFile(configPath, []byte(fmt.Sprintf("[vaults]\nwork = %q\n", namedVault)), 0o644); err != nil {
		t.Fatalf("write config.toml: %v", err)
	}

	s := NewServer(ServerOptions{
		PinnedVaultPath: pinnedVault,
		ConfigPath:      configPath,
	})
	resp := callResourcesReadResponseWithParams(t, s, map[string]interface{}{
		"uri":   "raven://queries/saved",
		"vault": "work",
	})
	if resp.Error != nil {
		t.Fatalf("resources/read error: %s", resp.Error.Message)
	}
	if len(resp.Result.Contents) != 1 {
		t.Fatalf("expected 1 content, got %d", len(resp.Result.Contents))
	}
	text := resp.Result.Contents[0].Text
	if !strings.Contains(text, `"named_query"`) {
		t.Fatalf("expected named vault queries, got %q", text)
	}
	if strings.Contains(text, `"pinned_query"`) {
		t.Fatalf("expected named vault override to replace pinned vault queries, got %q", text)
	}
}

func TestResourcesReadAgentInstructionsUsesVaultPathOverride(t *testing.T) {
	t.Parallel()

	pinnedVault := t.TempDir()
	overrideVault := t.TempDir()
	expected := "# Override Rules\nAlways verify the target vault.\n"
	if err := os.WriteFile(filepath.Join(pinnedVault, "schema.yaml"), []byte("types: {}\ntraits: {}\n"), 0o644); err != nil {
		t.Fatalf("write pinned schema: %v", err)
	}
	if err := os.WriteFile(filepath.Join(overrideVault, "schema.yaml"), []byte("types: {}\ntraits: {}\n"), 0o644); err != nil {
		t.Fatalf("write override schema: %v", err)
	}
	if err := os.WriteFile(filepath.Join(overrideVault, "AGENTS.md"), []byte(expected), 0o644); err != nil {
		t.Fatalf("write override AGENTS.md: %v", err)
	}

	s := NewServer(ServerOptions{PinnedVaultPath: pinnedVault})
	resp := callResourcesReadResponseWithParams(t, s, map[string]interface{}{
		"uri":        vaultAgentInstructionsResourceURI,
		"vault_path": overrideVault,
	})
	if resp.Error != nil {
		t.Fatalf("resources/read error: %s", resp.Error.Message)
	}
	if len(resp.Result.Contents) != 1 {
		t.Fatalf("expected 1 content, got %d", len(resp.Result.Contents))
	}
	if resp.Result.Contents[0].Text != expected {
		t.Fatalf("unexpected AGENTS.md content: got %q want %q", resp.Result.Contents[0].Text, expected)
	}
}

func TestResourcesReadRejectsVaultAndVaultPathTogether(t *testing.T) {
	t.Parallel()

	s := newTestServerWithVault(t)
	resp := callResourcesReadResponseWithParams(t, s, map[string]interface{}{
		"uri":        "raven://schema/current",
		"vault":      "work",
		"vault_path": s.pinnedVaultPath,
	})
	if resp.Error == nil {
		t.Fatal("expected invalid params error")
	}
	if resp.Error.Code != -32602 {
		t.Fatalf("expected error code -32602, got %d", resp.Error.Code)
	}
	if resp.Error.Message != "Invalid params" {
		t.Fatalf("error message = %q, want %q", resp.Error.Message, "Invalid params")
	}
	if data, ok := resp.Error.Data.(string); !ok || data != "vault and vault_path are mutually exclusive" {
		t.Fatalf("error data = %#v, want mutual exclusion message", resp.Error.Data)
	}
}

func TestResourcesListIncludesVaultContext(t *testing.T) {
	t.Parallel()
	s := newTestServerWithVault(t)
	resp := callResourcesListResponse(t, s, nil)
	if resp.Error != nil {
		t.Fatalf("resources/list error: %s", resp.Error.Message)
	}
	if resp.Result.VaultContext == nil {
		t.Fatal("expected vault_context in resources/list result")
	}
	if resp.Result.VaultContext.Path != s.pinnedVaultPath {
		t.Fatalf("vault_context.path = %q, want %q", resp.Result.VaultContext.Path, s.pinnedVaultPath)
	}
	if resp.Result.VaultContext.Source != "pinned" {
		t.Fatalf("vault_context.source = %q, want %q", resp.Result.VaultContext.Source, "pinned")
	}
}

func TestResourcesListAcceptsVaultPathOverride(t *testing.T) {
	t.Parallel()

	pinnedVault := t.TempDir()
	overrideVault := t.TempDir()
	if err := os.WriteFile(filepath.Join(pinnedVault, "schema.yaml"), []byte("types: {}\ntraits: {}\n"), 0o644); err != nil {
		t.Fatalf("write pinned schema: %v", err)
	}
	if err := os.WriteFile(filepath.Join(overrideVault, "schema.yaml"), []byte("types: {}\ntraits: {}\n"), 0o644); err != nil {
		t.Fatalf("write override schema: %v", err)
	}
	if err := os.WriteFile(filepath.Join(overrideVault, "AGENTS.md"), []byte("# Override Rules\n"), 0o644); err != nil {
		t.Fatalf("write override AGENTS.md: %v", err)
	}

	s := NewServer(ServerOptions{PinnedVaultPath: pinnedVault})
	resp := callResourcesListResponse(t, s, map[string]interface{}{"vault_path": overrideVault})
	if resp.Error != nil {
		t.Fatalf("resources/list error: %s", resp.Error.Message)
	}
	if resp.Result.VaultContext == nil || resp.Result.VaultContext.Path != overrideVault {
		t.Fatalf("expected vault_context path %q, got %#v", overrideVault, resp.Result.VaultContext)
	}
	if !hasResourceURI(resp.Result.Resources, vaultAgentInstructionsResourceURI) {
		t.Fatalf("expected agent instructions listed from override vault")
	}
}

func TestResourcesListRejectsVaultAndVaultPathTogether(t *testing.T) {
	t.Parallel()
	s := newTestServerWithVault(t)
	resp := callResourcesListResponse(t, s, map[string]interface{}{
		"vault":      "work",
		"vault_path": s.pinnedVaultPath,
	})
	if resp.Error == nil {
		t.Fatal("expected invalid params error")
	}
	if resp.Error.Code != -32602 {
		t.Fatalf("expected error code -32602, got %d", resp.Error.Code)
	}
}

func TestResourcesReadSchemaIncludesVaultContext(t *testing.T) {
	t.Parallel()
	s := newTestServerWithVault(t)
	resp := callResourcesReadResponseWithParams(t, s, map[string]interface{}{
		"uri": "raven://schema/current",
	})
	if resp.Error != nil {
		t.Fatalf("resources/read error: %s", resp.Error.Message)
	}
	var full struct {
		Result struct {
			VaultContext *commandexec.VaultContext `json:"vault_context"`
		} `json:"result"`
	}
	// Re-run to capture vault_context, which callResourcesReadResponseWithParams drops.
	buf := &bytes.Buffer{}
	s.out = buf
	raw := json.RawMessage([]byte(`{"uri":"raven://schema/current"}`))
	s.handleResourcesRead(&Request{JSONRPC: "2.0", ID: 1, Method: "resources/read", Params: &raw})
	if err := json.Unmarshal(bytes.TrimSpace(buf.Bytes()), &full); err != nil {
		t.Fatalf("parse response: %v", err)
	}
	if full.Result.VaultContext == nil {
		t.Fatal("expected vault_context in schema resources/read result")
	}
	if full.Result.VaultContext.Path != s.pinnedVaultPath {
		t.Fatalf("vault_context.path = %q, want %q", full.Result.VaultContext.Path, s.pinnedVaultPath)
	}
}

func TestResourcesReadRejectsAmbientFallback(t *testing.T) {
	t.Parallel()
	tmp := t.TempDir()
	vaultPath := filepath.Join(tmp, "work-vault")
	if err := os.MkdirAll(vaultPath, 0o755); err != nil {
		t.Fatalf("mkdir vault: %v", err)
	}
	if err := os.WriteFile(filepath.Join(vaultPath, "schema.yaml"), []byte("types: {}\ntraits: {}\n"), 0o644); err != nil {
		t.Fatalf("write schema: %v", err)
	}
	configPath := filepath.Join(tmp, "config.toml")
	if err := os.WriteFile(configPath, []byte(fmt.Sprintf("default_vault = \"work\"\n[vaults]\nwork = %q\n", vaultPath)), 0o644); err != nil {
		t.Fatalf("write config: %v", err)
	}

	s := NewServer(ServerOptions{ConfigPath: configPath})
	resp := callResourcesReadResponseWithParams(t, s, map[string]interface{}{
		"uri": "raven://schema/current",
	})
	if resp.Error == nil {
		t.Fatal("expected MCP to reject ambient resource read")
	}
	data, ok := resp.Error.Data.(map[string]interface{})
	if !ok {
		t.Fatalf("error data type = %T, want map", resp.Error.Data)
	}
	if data["code"] != "VAULT_AMBIGUOUS" {
		t.Fatalf("error code = %v, want VAULT_AMBIGUOUS", data["code"])
	}
}

func TestResourcesReadAllowsExplicitVaultPath(t *testing.T) {
	t.Parallel()
	tmp := t.TempDir()
	vaultPath := filepath.Join(tmp, "work-vault")
	if err := os.MkdirAll(vaultPath, 0o755); err != nil {
		t.Fatalf("mkdir vault: %v", err)
	}
	if err := os.WriteFile(filepath.Join(vaultPath, "schema.yaml"), []byte("types:\n  work:\n    default_path: work/\ntraits: {}\n"), 0o644); err != nil {
		t.Fatalf("write schema: %v", err)
	}

	s := &Server{}
	content := callResourcesReadResponseWithParams(t, s, map[string]interface{}{
		"uri":        "raven://schema/current",
		"vault_path": vaultPath,
	})
	if content.Error != nil {
		t.Fatalf("resources/read error: %s", content.Error.Message)
	}
	if len(content.Result.Contents) != 1 || !strings.Contains(content.Result.Contents[0].Text, "work:") {
		t.Fatalf("unexpected schema content: %#v", content.Result.Contents)
	}
}

func TestResourcesReadUnknownGuide(t *testing.T) {
	t.Parallel()
	s := newTestServerWithVault(t)
	resp := callResourcesReadResponse(t, s, "raven://guide/does-not-exist")
	if resp.Error == nil {
		t.Fatal("expected error for unknown guide resource")
	}
	if resp.Error.Code != -32602 {
		t.Fatalf("expected error code -32602, got %d", resp.Error.Code)
	}
}

func TestGuideTopicsHaveTopLevelHeading(t *testing.T) {
	t.Parallel()
	for _, topic := range guideTopics {
		content, ok := readAgentGuideFile(topic.Path)
		if !ok {
			t.Fatalf("failed to read guide topic: %s", topic.Path)
		}
		line := firstNonEmptyLine(content)
		if !strings.HasPrefix(line, "# ") {
			t.Fatalf("guide topic %s missing top-level heading, got: %q", topic.Path, line)
		}
	}
}

func TestGuideIndexMatchesTopics(t *testing.T) {
	t.Parallel()
	indexContent, ok := readAgentGuideFile(agentGuideIndexPath)
	if !ok {
		t.Fatalf("failed to read guide index: %s", agentGuideIndexPath)
	}

	indexURIs := extractGuideURIs(indexContent)
	if len(indexURIs) == 0 {
		t.Fatal("guide index contains no guide URIs")
	}

	expected := make(map[string]bool, len(guideTopics))
	for _, topic := range guideTopics {
		expected["raven://guide/"+topic.Slug] = true
	}

	for uri := range indexURIs {
		if !expected[uri] {
			t.Fatalf("guide index references unknown topic: %s", uri)
		}
	}

	for uri := range expected {
		if !indexURIs[uri] {
			t.Fatalf("guide index missing topic: %s", uri)
		}
	}
}

func extractGuideURIs(content string) map[string]bool {
	uris := make(map[string]bool)
	const prefix = "raven://guide/"
	for _, line := range strings.Split(content, "\n") {
		line = strings.TrimSpace(line)
		if !strings.Contains(line, prefix) {
			continue
		}
		start := strings.Index(line, prefix)
		if start == -1 {
			continue
		}
		end := strings.IndexAny(line[start:], " )]`")
		if end == -1 {
			end = len(line) - start
		}
		uri := line[start : start+end]
		uri = strings.Trim(uri, "`")
		if uri != "" {
			uris[uri] = true
		}
	}
	return uris
}

func firstNonEmptyLine(content string) string {
	for _, line := range strings.Split(content, "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed != "" {
			return trimmed
		}
	}
	return ""
}

func TestStartupModeMessage(t *testing.T) {
	t.Parallel()
	t.Run("reports typed path pin", func(t *testing.T) {
		s := NewServer(ServerOptions{PinnedVaultPath: "/tmp/explicit"})
		msg := s.startupVaultModeMessage()
		want := "[raven-mcp] Server starting with pinned vault: /tmp/explicit"
		if msg != want {
			t.Fatalf("startup message mismatch\ngot:  %q\nwant: %q", msg, want)
		}
	})

	t.Run("reports typed named pin", func(t *testing.T) {
		s := NewServer(ServerOptions{PinnedVaultName: "work"})
		msg := s.startupVaultModeMessage()
		want := "[raven-mcp] Server starting with pinned named vault: work"
		if msg != want {
			t.Fatalf("startup message mismatch\ngot:  %q\nwant: %q", msg, want)
		}
	})

	t.Run("prefers path pin when both pins are set", func(t *testing.T) {
		s := NewServer(ServerOptions{
			PinnedVaultPath: "/tmp/path",
			PinnedVaultName: "work",
		})
		msg := s.startupVaultModeMessage()
		want := "[raven-mcp] Server starting with pinned vault: /tmp/path"
		if msg != want {
			t.Fatalf("startup message mismatch\ngot:  %q\nwant: %q", msg, want)
		}
	})

	t.Run("describes explicit-vault requirement when unpinned", func(t *testing.T) {
		s := NewServer(ServerOptions{})
		msg := s.startupVaultModeMessage()
		want := "[raven-mcp] Server starting without a pinned vault; vault-scoped calls require vault or vault_path"
		if msg != want {
			t.Fatalf("startup message mismatch\ngot:  %q\nwant: %q", msg, want)
		}
	})
}

func TestNewServerStoresTypedOptions(t *testing.T) {
	t.Parallel()

	in := strings.NewReader("")
	out := &bytes.Buffer{}
	s := NewServer(ServerOptions{
		ConfigPath:      "/tmp/config.toml",
		PinnedVaultName: "work",
		PinnedVaultPath: "/tmp/vault",
		ExecutablePath:  "/tmp/rvn",
		Input:           in,
		Output:          out,
	})
	if s.configPath != "/tmp/config.toml" {
		t.Fatalf("configPath = %q, want /tmp/config.toml", s.configPath)
	}
	if s.pinnedVaultName != "work" {
		t.Fatalf("pinnedVaultName = %q, want work", s.pinnedVaultName)
	}
	if s.pinnedVaultPath != "/tmp/vault" {
		t.Fatalf("pinnedVaultPath = %q, want /tmp/vault", s.pinnedVaultPath)
	}
	if s.executable != "/tmp/rvn" {
		t.Fatalf("executable = %q, want /tmp/rvn", s.executable)
	}
	if s.in != in {
		t.Fatal("Input option was not stored")
	}
	if s.out != out {
		t.Fatal("Output option was not stored")
	}
}

func TestNewServerDoesNotParseCLIArgumentStrings(t *testing.T) {
	t.Parallel()
	s := NewServer(ServerOptions{
		ConfigPath: "--vault-path /tmp/not-a-pin",
	})
	if s.pinnedVaultPath != "" || s.pinnedVaultName != "" {
		t.Fatalf("CLI-looking config path was treated as a vault pin: path=%q name=%q", s.pinnedVaultPath, s.pinnedVaultName)
	}
	msg := s.startupVaultModeMessage()
	want := "[raven-mcp] Server starting without a pinned vault; vault-scoped calls require vault or vault_path"
	if msg != want {
		t.Fatalf("startup message mismatch\ngot:  %q\nwant: %q", msg, want)
	}
}

func TestResolveVaultPathUsesExplicitVaultPathDirectly(t *testing.T) {
	t.Parallel()
	tmp := t.TempDir()
	s := NewServer(ServerOptions{PinnedVaultPath: tmp})

	got, err := s.resolveVaultPath()
	if err != nil {
		t.Fatalf("resolveVaultPath returned error: %v", err)
	}
	if got != tmp {
		t.Fatalf("resolveVaultPath = %q, want %q", got, tmp)
	}
}

func TestResolveVaultPathUsesNamedVaultDirectly(t *testing.T) {
	t.Parallel()
	tmp := t.TempDir()
	vaultPath := filepath.Join(tmp, "work-vault")
	if err := os.MkdirAll(vaultPath, 0o755); err != nil {
		t.Fatalf("mkdir vault: %v", err)
	}

	configPath := filepath.Join(tmp, "config.toml")
	if err := os.WriteFile(configPath, []byte(fmt.Sprintf(`[vaults]
work = %q
`, vaultPath)), 0o644); err != nil {
		t.Fatalf("write config: %v", err)
	}

	s := NewServer(ServerOptions{
		ConfigPath:      configPath,
		PinnedVaultName: "work",
	})

	got, err := s.resolveVaultPath()
	if err != nil {
		t.Fatalf("resolveVaultPath returned error: %v", err)
	}
	if got != vaultPath {
		t.Fatalf("resolveVaultPath = %q, want %q", got, vaultPath)
	}
}

func TestResolveVaultForInvocationVaultPathSource(t *testing.T) {
	t.Parallel()
	tmp := t.TempDir()
	s := &Server{}

	res, err := s.resolveVaultForInvocation("", tmp)
	if err != nil {
		t.Fatalf("resolveVaultForInvocation error: %v", err)
	}
	if res.path != tmp {
		t.Fatalf("path = %q, want %q", res.path, tmp)
	}
	if res.source != "vault_path" {
		t.Fatalf("source = %q, want %q", res.source, "vault_path")
	}
}

func TestResolveVaultForInvocationNamedVaultSource(t *testing.T) {
	t.Parallel()
	tmp := t.TempDir()
	vaultPath := filepath.Join(tmp, "work-vault")
	if err := os.MkdirAll(vaultPath, 0o755); err != nil {
		t.Fatalf("mkdir vault: %v", err)
	}

	configPath := filepath.Join(tmp, "config.toml")
	if err := os.WriteFile(configPath, []byte(fmt.Sprintf(`[vaults]
work = %q
`, vaultPath)), 0o644); err != nil {
		t.Fatalf("write config: %v", err)
	}

	s := NewServer(ServerOptions{ConfigPath: configPath})

	res, err := s.resolveVaultForInvocation("work", "")
	if err != nil {
		t.Fatalf("resolveVaultForInvocation error: %v", err)
	}
	if res.path != vaultPath {
		t.Fatalf("path = %q, want %q", res.path, vaultPath)
	}
	if res.source != "vault" {
		t.Fatalf("source = %q, want %q", res.source, "vault")
	}
	if res.name != "work" {
		t.Fatalf("name = %q, want %q", res.name, "work")
	}
}

func TestResolveVaultForInvocationSessionFocusOrderAndSource(t *testing.T) {
	t.Parallel()

	launchVault := t.TempDir()
	focusVault := t.TempDir()
	overrideVault := t.TempDir()
	s := NewServer(ServerOptions{PinnedVaultPath: launchVault})
	s.setSessionVaultFocus("focused", focusVault)

	res, err := s.resolveVaultForInvocation("", "")
	if err != nil {
		t.Fatalf("resolve focused vault: %v", err)
	}
	if res.path != focusVault || res.name != "focused" || res.source != "focus" {
		t.Fatalf("focused resolution = %#v", res)
	}

	res, err = s.resolveVaultForInvocation("", overrideVault)
	if err != nil {
		t.Fatalf("resolve per-call override: %v", err)
	}
	if res.path != overrideVault || res.source != "vault_path" {
		t.Fatalf("override resolution = %#v", res)
	}

	s.setSessionVaultFocus("", "")
	res, err = s.resolveVaultForInvocation("", "")
	if err != nil {
		t.Fatalf("resolve launch pin after clear: %v", err)
	}
	if res.path != launchVault || res.source != "pinned" {
		t.Fatalf("launch resolution after clear = %#v", res)
	}
}

func TestResolveVaultForInvocationPinnedSource(t *testing.T) {
	t.Parallel()
	tmp := t.TempDir()
	s := NewServer(ServerOptions{PinnedVaultPath: tmp})

	res, err := s.resolveVaultForInvocation("", "")
	if err != nil {
		t.Fatalf("resolveVaultForInvocation error: %v", err)
	}
	if res.path != tmp {
		t.Fatalf("path = %q, want %q", res.path, tmp)
	}
	if res.source != "pinned" {
		t.Fatalf("source = %q, want %q", res.source, "pinned")
	}
}

func TestResolveVaultForInvocationNamedPinSource(t *testing.T) {
	t.Parallel()
	tmp := t.TempDir()
	vaultPath := filepath.Join(tmp, "work-vault")
	if err := os.MkdirAll(vaultPath, 0o755); err != nil {
		t.Fatalf("mkdir vault: %v", err)
	}
	configPath := filepath.Join(tmp, "config.toml")
	if err := os.WriteFile(configPath, []byte(fmt.Sprintf(`[vaults]
work = %q
`, vaultPath)), 0o644); err != nil {
		t.Fatalf("write config: %v", err)
	}

	s := NewServer(ServerOptions{
		ConfigPath:      configPath,
		PinnedVaultName: "work",
	})

	res, err := s.resolveVaultForInvocation("", "")
	if err != nil {
		t.Fatalf("resolveVaultForInvocation error: %v", err)
	}
	if res.path != vaultPath {
		t.Fatalf("path = %q, want %q", res.path, vaultPath)
	}
	if res.source != "pinned" {
		t.Fatalf("source = %q, want %q", res.source, "pinned")
	}
	if res.name != "work" {
		t.Fatalf("name = %q, want %q", res.name, "work")
	}
}

func TestResolveVaultForInvocationRejectsAmbientFallback(t *testing.T) {
	t.Parallel()
	tmp := t.TempDir()
	vaultPath := filepath.Join(tmp, "work-vault")
	if err := os.MkdirAll(vaultPath, 0o755); err != nil {
		t.Fatalf("mkdir vault: %v", err)
	}
	configPath := filepath.Join(tmp, "config.toml")
	if err := os.WriteFile(configPath, []byte(fmt.Sprintf("default_vault = \"work\"\n[vaults]\nwork = %q\n", vaultPath)), 0o644); err != nil {
		t.Fatalf("write config: %v", err)
	}

	s := NewServer(ServerOptions{ConfigPath: configPath})

	_, err := s.resolveVaultForInvocation("", "")
	if err == nil {
		t.Fatal("expected MCP to reject ambient fallback")
	}
	var vErr *vaultResolutionError
	if !errors.As(err, &vErr) {
		t.Fatalf("expected vaultResolutionError, got %T: %v", err, err)
	}
	if vErr.code != "VAULT_AMBIGUOUS" {
		t.Fatalf("code = %q, want VAULT_AMBIGUOUS", vErr.code)
	}
}

func TestResolveVaultForInvocationAllowsExplicitVaultPath(t *testing.T) {
	t.Parallel()
	tmp := t.TempDir()
	s := &Server{}

	res, err := s.resolveVaultForInvocation("", tmp)
	if err != nil {
		t.Fatalf("resolveVaultForInvocation error: %v", err)
	}
	if res.path != tmp {
		t.Fatalf("path = %q, want %q", res.path, tmp)
	}
	if res.source != "vault_path" {
		t.Fatalf("source = %q, want %q", res.source, "vault_path")
	}
}

func TestResolveVaultForInvocationAllowsPinnedVault(t *testing.T) {
	t.Parallel()
	tmp := t.TempDir()
	s := NewServer(ServerOptions{PinnedVaultPath: tmp})

	res, err := s.resolveVaultForInvocation("", "")
	if err != nil {
		t.Fatalf("resolveVaultForInvocation error: %v", err)
	}
	if res.path != tmp {
		t.Fatalf("path = %q, want %q", res.path, tmp)
	}
	if res.source != "pinned" {
		t.Fatalf("source = %q, want %q", res.source, "pinned")
	}
}

func TestRequestLogSummaryOmitsPayload(t *testing.T) {
	t.Parallel()
	line := `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"raven_invoke","arguments":{"command":"write","args":{"content":"SECRET_TOKEN"}}}}`
	got := requestLogSummary(line)
	if strings.Contains(got, "SECRET_TOKEN") || strings.Contains(got, "write") {
		t.Fatalf("summary leaked payload: %q", got)
	}
	if !strings.Contains(got, "tools/call") || !strings.Contains(got, "raven_invoke") {
		t.Fatalf("summary = %q, want method and tool name", got)
	}
}

func TestRequestLogSummaryUnparsed(t *testing.T) {
	t.Parallel()
	got := requestLogSummary("{not-json")
	if !strings.Contains(got, "unparsed") {
		t.Fatalf("summary = %q, want unparsed", got)
	}
}

func TestRunCancelsInFlightToolCallAndHandlesPing(t *testing.T) {
	t.Parallel()

	started := make(chan struct{})
	cancelSeen := make(chan error, 1)
	var startedOnce sync.Once

	registry := commandexec.NewHandlerRegistry()
	registry.Register("reindex", func(ctx context.Context, _ commandexec.Request) commandexec.Result {
		startedOnce.Do(func() { close(started) })
		<-ctx.Done()
		cancelSeen <- ctx.Err()
		return commandexec.Failure("CANCELLED", ctx.Err().Error(), nil, "")
	})

	inReader, inWriter := io.Pipe()
	outReader, outWriter := io.Pipe()
	server := NewServer(ServerOptions{
		PinnedVaultPath: t.TempDir(),
		Input:           inReader,
		Output:          outWriter,
	})
	server.invoker = commandexec.NewInvoker(registry, nil)

	responses := make(chan rpcTestResponse, 8)
	readDone := make(chan error, 1)
	go func() {
		scanner := bufio.NewScanner(outReader)
		scanner.Buffer(make([]byte, 1024), 1024*1024)
		for scanner.Scan() {
			var resp rpcTestResponse
			if err := json.Unmarshal(scanner.Bytes(), &resp); err != nil {
				readDone <- err
				close(responses)
				return
			}
			responses <- resp
		}
		readDone <- scanner.Err()
		close(responses)
	}()

	runDone := make(chan error, 1)
	go func() {
		runDone <- server.Run()
		_ = outWriter.Close()
	}()

	writeRPCLine(t, inWriter, map[string]interface{}{
		"jsonrpc": "2.0",
		"id":      1,
		"method":  "tools/call",
		"params": map[string]interface{}{
			"name": "raven_invoke",
			"arguments": map[string]interface{}{
				"command": "reindex",
				"args": map[string]interface{}{
					"dry-run": true,
				},
			},
		},
	})

	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for tool call to start")
	}

	writeRPCLine(t, inWriter, map[string]interface{}{
		"jsonrpc": "2.0",
		"id":      2,
		"method":  "ping",
	})

	pingResp := waitForRPCResponse(t, responses)
	if got := rpcResponseIDAsInt(t, pingResp.ID); got != 2 {
		t.Fatalf("first response id = %d, want ping response id 2", got)
	}

	writeRPCLine(t, inWriter, map[string]interface{}{
		"jsonrpc": "2.0",
		"method":  "notifications/cancelled",
		"params": map[string]interface{}{
			"requestId": 1,
			"reason":    "test cancellation",
		},
	})

	select {
	case err := <-cancelSeen:
		if err == nil || err.Error() != "context canceled" {
			t.Fatalf("handler cancel err = %v, want context canceled", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for handler cancellation")
	}

	assertNoRPCResponse(t, responses, 200*time.Millisecond)

	if err := inWriter.Close(); err != nil {
		t.Fatalf("close input: %v", err)
	}
	if err := <-runDone; err != nil {
		t.Fatalf("server run returned error: %v", err)
	}
	if err := <-readDone; err != nil {
		t.Fatalf("response reader returned error: %v", err)
	}
}

func TestRunCancelsModernInFlightToolCallAndHandlesPing(t *testing.T) {
	t.Parallel()

	started := make(chan struct{})
	cancelSeen := make(chan error, 1)
	var startedOnce sync.Once

	registry := commandexec.NewHandlerRegistry()
	registry.Register("reindex", func(ctx context.Context, _ commandexec.Request) commandexec.Result {
		startedOnce.Do(func() { close(started) })
		<-ctx.Done()
		cancelSeen <- ctx.Err()
		return commandexec.Failure("CANCELLED", ctx.Err().Error(), nil, "")
	})

	inReader, inWriter := io.Pipe()
	outReader, outWriter := io.Pipe()
	server := NewServer(ServerOptions{
		PinnedVaultPath: t.TempDir(),
		Input:           inReader,
		Output:          outWriter,
	})
	server.invoker = commandexec.NewInvoker(registry, nil)

	responses := make(chan rpcTestResponse, 8)
	readDone := make(chan error, 1)
	go func() {
		scanner := bufio.NewScanner(outReader)
		scanner.Buffer(make([]byte, 1024), 1024*1024)
		for scanner.Scan() {
			var resp rpcTestResponse
			if err := json.Unmarshal(scanner.Bytes(), &resp); err != nil {
				readDone <- err
				close(responses)
				return
			}
			responses <- resp
		}
		readDone <- scanner.Err()
		close(responses)
	}()

	runDone := make(chan error, 1)
	go func() {
		runDone <- server.Run()
		_ = outWriter.Close()
	}()

	writeRPCLine(t, inWriter, map[string]interface{}{
		"jsonrpc": "2.0",
		"id":      1,
		"method":  "tools/call",
		"params": map[string]interface{}{
			"name": "raven_invoke",
			"arguments": map[string]interface{}{
				"command": "reindex",
				"args": map[string]interface{}{
					"dry-run": true,
				},
			},
			"_meta": modernMeta(),
		},
	})

	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for tool call to start")
	}

	writeRPCLine(t, inWriter, map[string]interface{}{
		"jsonrpc": "2.0",
		"id":      2,
		"method":  "ping",
		"params": map[string]interface{}{
			"_meta": modernMeta(),
		},
	})

	pingResp := waitForRPCResponseAllowError(t, responses)
	if got := rpcResponseIDAsInt(t, pingResp.ID); got != 2 {
		t.Fatalf("first response id = %d, want ping response id 2", got)
	}
	if pingResp.Error == nil || pingResp.Error.Code != rpcMethodNotFound {
		t.Fatalf("modern ping error = %+v, want method not found", pingResp.Error)
	}

	writeRPCLine(t, inWriter, map[string]interface{}{
		"jsonrpc": "2.0",
		"method":  "notifications/cancelled",
		"params": map[string]interface{}{
			"requestId": 1,
			"reason":    "test cancellation",
			"_meta":     modernMeta(),
		},
	})

	select {
	case err := <-cancelSeen:
		if err == nil || err.Error() != "context canceled" {
			t.Fatalf("handler cancel err = %v, want context canceled", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for handler cancellation")
	}

	assertNoRPCResponse(t, responses, 200*time.Millisecond)

	if err := inWriter.Close(); err != nil {
		t.Fatalf("close input: %v", err)
	}
	if err := <-runDone; err != nil {
		t.Fatalf("server run returned error: %v", err)
	}
	if err := <-readDone; err != nil {
		t.Fatalf("response reader returned error: %v", err)
	}
}

type rpcTestResponse struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      interface{}     `json:"id,omitempty"`
	Result  json.RawMessage `json:"result,omitempty"`
	Error   *RPCError       `json:"error,omitempty"`
}

func writeRPCLine(t *testing.T, w *io.PipeWriter, payload map[string]interface{}) {
	t.Helper()
	data, err := json.Marshal(payload)
	if err != nil {
		t.Fatalf("marshal rpc payload: %v", err)
	}
	if _, err := fmt.Fprintf(w, "%s\n", data); err != nil {
		t.Fatalf("write rpc payload: %v", err)
	}
}

func waitForRPCResponse(t *testing.T, responses <-chan rpcTestResponse) rpcTestResponse {
	t.Helper()
	resp := waitForRPCResponseAllowError(t, responses)
	if resp.Error != nil {
		t.Fatalf("unexpected rpc error: %+v", resp.Error)
	}
	return resp
}

func waitForRPCResponseAllowError(t *testing.T, responses <-chan rpcTestResponse) rpcTestResponse {
	t.Helper()
	select {
	case resp, ok := <-responses:
		if !ok {
			t.Fatal("response channel closed before receiving RPC response")
		}
		return resp
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for RPC response")
		return rpcTestResponse{}
	}
}

func assertNoRPCResponse(t *testing.T, responses <-chan rpcTestResponse, wait time.Duration) {
	t.Helper()
	select {
	case resp, ok := <-responses:
		if !ok {
			return
		}
		t.Fatalf("unexpected RPC response after cancellation: id=%v error=%+v result=%s", resp.ID, resp.Error, string(resp.Result))
	case <-time.After(wait):
	}
}

func rpcResponseIDAsInt(t *testing.T, id interface{}) int {
	t.Helper()
	value, ok := id.(float64)
	if !ok {
		t.Fatalf("expected numeric rpc id, got %#v", id)
	}
	return int(value)
}
