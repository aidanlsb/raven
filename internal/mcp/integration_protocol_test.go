//go:build integration

package mcp_test

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/aidanlsb/raven/internal/mcp"
	"github.com/aidanlsb/raven/internal/testutil"
	"github.com/aidanlsb/raven/internal/versioninfo"
)

// TestMCPIntegration_ToolsList tests that the MCP server returns tool schemas.
func TestMCPIntegration_ToolsList(t *testing.T) {
	t.Parallel()
	v := testutil.NewTestVault(t).
		WithSchema(testutil.MinimalSchema()).
		Build()

	binary := testutil.BuildCLI(t)
	server := mcp.NewServerWithExecutable(v.Path, binary)

	request := mcp.Request{
		JSONRPC: "2.0",
		ID:      1,
		Method:  "tools/list",
	}

	var output bytes.Buffer
	server.SetIO(strings.NewReader(""), &output)
	server.HandleRequest(&request)

	var response struct {
		Result struct {
			Tools []mcp.Tool `json:"tools"`
		} `json:"result"`
		Error *mcp.RPCError `json:"error,omitempty"`
	}
	if err := json.NewDecoder(&output).Decode(&response); err != nil {
		t.Fatalf("failed to parse tools/list response: %v", err)
	}
	if response.Error != nil {
		t.Fatalf("tools/list returned error: %s", response.Error.Message)
	}

	tools := response.Result.Tools
	if len(tools) != 3 {
		t.Fatalf("expected 3 compact tools, got %d", len(tools))
	}

	// Verify compact tools exist
	expectedTools := []string{"raven_discover", "raven_describe", "raven_invoke"}
	foundTools := make(map[string]bool)
	for _, tool := range tools {
		foundTools[tool.Name] = true
	}

	for _, expected := range expectedTools {
		if !foundTools[expected] {
			t.Errorf("expected tool %s not found in tool list", expected)
		}
	}
}

func modernMCPMeta() map[string]interface{} {
	return map[string]interface{}{
		"io.modelcontextprotocol/protocolVersion":    "2026-07-28",
		"io.modelcontextprotocol/clientInfo":         map[string]interface{}{"name": "raven-integration", "version": "0.0.0"},
		"io.modelcontextprotocol/clientCapabilities": map[string]interface{}{},
	}
}

func TestMCPIntegration_ModernDiscoverAndCacheableLists(t *testing.T) {
	t.Parallel()
	v := testutil.NewTestVault(t).
		WithSchema(testutil.MinimalSchema()).
		Build()

	binary := testutil.BuildCLI(t)
	metaJSON, err := json.Marshal(modernMCPMeta())
	if err != nil {
		t.Fatalf("marshal modern meta: %v", err)
	}

	requests := strings.Join([]string{
		fmt.Sprintf(`{"jsonrpc":"2.0","id":1,"method":"server/discover","params":{"_meta":%s}}`, metaJSON),
		fmt.Sprintf(`{"jsonrpc":"2.0","id":2,"method":"tools/list","params":{"_meta":%s}}`, metaJSON),
		fmt.Sprintf(`{"jsonrpc":"2.0","id":3,"method":"resources/list","params":{"_meta":%s}}`, metaJSON),
		fmt.Sprintf(`{"jsonrpc":"2.0","id":4,"method":"resources/read","params":{"uri":"raven://guide/index","_meta":%s}}`, metaJSON),
		fmt.Sprintf(`{"jsonrpc":"2.0","id":5,"method":"tools/call","params":{"name":"raven_discover","arguments":{},"_meta":%s}}`, metaJSON),
	}, "\n") + "\n"

	cmd := testutil.CLICommand(t, binary, "--vault-path", v.Path, "mcp", "serve")
	cmd.Stdin = strings.NewReader(requests)
	var stdout bytes.Buffer
	var stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		t.Fatalf("mcp serve command failed: %v\nstderr: %s\nstdout: %s", err, stderr.String(), stdout.String())
	}

	lines := strings.Split(strings.TrimSpace(stdout.String()), "\n")
	if len(lines) != 5 {
		t.Fatalf("expected 5 JSON-RPC responses, got %d\nstdout: %s", len(lines), stdout.String())
	}

	assertModernResult := func(t *testing.T, raw string, wantTTL float64, wantScope string) map[string]interface{} {
		t.Helper()
		var resp struct {
			Result map[string]interface{} `json:"result"`
			Error  *mcp.RPCError          `json:"error,omitempty"`
		}
		if err := json.Unmarshal([]byte(raw), &resp); err != nil {
			t.Fatalf("parse response: %v\nraw: %s", err, raw)
		}
		if resp.Error != nil {
			t.Fatalf("rpc error: %+v\nraw: %s", resp.Error, raw)
		}
		if resp.Result["resultType"] != "complete" {
			t.Fatalf("resultType = %#v, want complete\nraw: %s", resp.Result["resultType"], raw)
		}
		if wantScope != "" {
			if resp.Result["ttlMs"] != wantTTL || resp.Result["cacheScope"] != wantScope {
				t.Fatalf("cache hints ttlMs=%#v cacheScope=%#v, want %v %q\nraw: %s", resp.Result["ttlMs"], resp.Result["cacheScope"], wantTTL, wantScope, raw)
			}
		}
		meta, _ := resp.Result["_meta"].(map[string]interface{})
		serverInfo, _ := meta["io.modelcontextprotocol/serverInfo"].(map[string]interface{})
		if serverInfo["name"] != "raven-mcp" {
			t.Fatalf("missing serverInfo in result _meta: %#v", resp.Result["_meta"])
		}
		return resp.Result
	}

	discover := assertModernResult(t, lines[0], 3600000, "public")
	versions, _ := discover["supportedVersions"].([]interface{})
	if len(versions) != 1 || versions[0] != "2026-07-28" {
		t.Fatalf("supportedVersions = %#v", discover["supportedVersions"])
	}

	toolsResult := assertModernResult(t, lines[1], 3600000, "public")
	tools, _ := toolsResult["tools"].([]interface{})
	if len(tools) != 3 {
		t.Fatalf("expected 3 tools, got %d", len(tools))
	}
	wantOrder := []string{"raven_discover", "raven_describe", "raven_invoke"}
	for i, want := range wantOrder {
		tool, _ := tools[i].(map[string]interface{})
		if tool["name"] != want {
			t.Fatalf("tools[%d] = %#v, want %q", i, tool["name"], want)
		}
	}

	assertModernResult(t, lines[2], 0, "private")
	assertModernResult(t, lines[3], 0, "private")

	callResult := assertModernResult(t, lines[4], 0, "")
	content, _ := callResult["content"].([]interface{})
	if len(content) == 0 {
		t.Fatalf("tools/call missing content: %#v", callResult)
	}
}

func TestMCPIntegration_LegacyInitializeThenCall(t *testing.T) {
	t.Parallel()
	v := testutil.NewTestVault(t).
		WithSchema(testutil.MinimalSchema()).
		Build()
	binary := testutil.BuildCLI(t)

	requests := strings.Join([]string{
		`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-11-25","capabilities":{},"clientInfo":{"name":"legacy-client","version":"1.0.0"}}}`,
		`{"jsonrpc":"2.0","method":"notifications/initialized"}`,
		`{"jsonrpc":"2.0","id":2,"method":"tools/list"}`,
		`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"raven_discover","arguments":{}}}`,
	}, "\n") + "\n"

	cmd := testutil.CLICommand(t, binary, "--vault-path", v.Path, "mcp", "serve")
	cmd.Stdin = strings.NewReader(requests)
	var stdout bytes.Buffer
	var stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		t.Fatalf("mcp serve command failed: %v\nstderr: %s\nstdout: %s", err, stderr.String(), stdout.String())
	}

	lines := strings.Split(strings.TrimSpace(stdout.String()), "\n")
	if len(lines) != 3 {
		t.Fatalf("expected 3 JSON-RPC responses, got %d\nstdout: %s", len(lines), stdout.String())
	}

	var initResp struct {
		Result map[string]interface{} `json:"result"`
		Error  *mcp.RPCError          `json:"error,omitempty"`
	}
	if err := json.Unmarshal([]byte(lines[0]), &initResp); err != nil {
		t.Fatalf("parse initialize: %v", err)
	}
	if initResp.Error != nil {
		t.Fatalf("initialize error: %+v", initResp.Error)
	}
	if initResp.Result["protocolVersion"] != "2025-11-25" {
		t.Fatalf("initialize protocolVersion = %#v, want 2025-11-25", initResp.Result["protocolVersion"])
	}

	var listResp struct {
		Result map[string]interface{} `json:"result"`
		Error  *mcp.RPCError          `json:"error,omitempty"`
	}
	if err := json.Unmarshal([]byte(lines[1]), &listResp); err != nil {
		t.Fatalf("parse tools/list: %v", err)
	}
	if listResp.Error != nil {
		t.Fatalf("tools/list error: %+v", listResp.Error)
	}
	if listResp.Result["resultType"] != nil {
		t.Fatalf("legacy tools/list should omit resultType, got %#v", listResp.Result["resultType"])
	}

	var callResp struct {
		Result mcp.ToolResult `json:"result"`
		Error  *mcp.RPCError  `json:"error,omitempty"`
	}
	if err := json.Unmarshal([]byte(lines[2]), &callResp); err != nil {
		t.Fatalf("parse tools/call: %v", err)
	}
	if callResp.Error != nil {
		t.Fatalf("tools/call error: %+v", callResp.Error)
	}
	if callResp.Result.IsError {
		t.Fatalf("legacy raven_discover failed: %+v", callResp.Result)
	}
}

func TestMCPIntegration_UnsupportedModernVersion(t *testing.T) {
	t.Parallel()
	v := testutil.NewTestVault(t).
		WithSchema(testutil.MinimalSchema()).
		Build()
	binary := testutil.BuildCLI(t)

	request := `{"jsonrpc":"2.0","id":1,"method":"tools/list","params":{"_meta":{"io.modelcontextprotocol/protocolVersion":"2025-11-25","io.modelcontextprotocol/clientCapabilities":{}}}}` + "\n"
	cmd := testutil.CLICommand(t, binary, "--vault-path", v.Path, "mcp", "serve")
	cmd.Stdin = strings.NewReader(request)
	var stdout bytes.Buffer
	var stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		t.Fatalf("mcp serve command failed: %v\nstderr: %s\nstdout: %s", err, stderr.String(), stdout.String())
	}

	var resp struct {
		Error *mcp.RPCError `json:"error"`
	}
	if err := json.Unmarshal(bytes.TrimSpace(stdout.Bytes()), &resp); err != nil {
		t.Fatalf("parse error response: %v\nstdout: %s", err, stdout.String())
	}
	if resp.Error == nil || resp.Error.Code != -32022 {
		t.Fatalf("expected UnsupportedProtocolVersionError -32022, got %+v\nstdout: %s", resp.Error, stdout.String())
	}
}

// TestMCPIntegration_ServeRejectsLegacyToolNames ensures the live `rvn mcp serve`
// JSON-RPC path only accepts compact tools and rejects legacy names.
func TestMCPIntegration_ServeRejectsLegacyToolNames(t *testing.T) {
	t.Parallel()
	v := testutil.NewTestVault(t).
		WithSchema(testutil.MinimalSchema()).
		Build()

	binary := testutil.BuildCLI(t)

	requests := strings.Join([]string{
		`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{}}`,
		`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"raven_new","arguments":{"type":"page","title":"Legacy Path"}}}`,
	}, "\n") + "\n"

	cmd := testutil.CLICommand(t, binary, "--vault-path", v.Path, "mcp", "serve")
	cmd.Stdin = strings.NewReader(requests)
	var stdout bytes.Buffer
	var stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	if err := cmd.Run(); err != nil {
		t.Fatalf("mcp serve command failed: %v\nstderr: %s\nstdout: %s", err, stderr.String(), stdout.String())
	}

	lines := strings.Split(strings.TrimSpace(stdout.String()), "\n")
	if len(lines) < 2 {
		t.Fatalf("expected at least 2 JSON-RPC responses, got %d\nstdout: %s", len(lines), stdout.String())
	}

	var initResp struct {
		Result map[string]interface{} `json:"result"`
		Error  *mcp.RPCError          `json:"error,omitempty"`
	}
	if err := json.Unmarshal([]byte(lines[0]), &initResp); err != nil {
		t.Fatalf("failed to parse initialize response: %v\nraw: %s", err, lines[0])
	}
	if initResp.Error != nil {
		t.Fatalf("initialize returned rpc error: %+v", initResp.Error)
	}
	serverInfo, ok := initResp.Result["serverInfo"].(map[string]interface{})
	if !ok {
		t.Fatalf("initialize missing serverInfo: %#v", initResp.Result)
	}
	version, _ := serverInfo["version"].(string)
	wantVersion := versioninfo.CurrentVersionInfoFromExecutable(binary).Version
	if version != wantVersion {
		t.Fatalf("initialize serverInfo.version=%q, want %q", version, wantVersion)
	}

	var toolCallResp struct {
		Result mcp.ToolResult `json:"result"`
		Error  *mcp.RPCError  `json:"error,omitempty"`
	}
	if err := json.Unmarshal([]byte(lines[1]), &toolCallResp); err != nil {
		t.Fatalf("failed to parse tools/call response: %v\nraw: %s", err, lines[1])
	}
	if toolCallResp.Error != nil {
		t.Fatalf("tools/call returned rpc error: %+v", toolCallResp.Error)
	}
	if !toolCallResp.Result.IsError {
		t.Fatalf("expected tools/call isError=true for legacy tool name\nresponse: %s", lines[1])
	}
	if len(toolCallResp.Result.Content) == 0 {
		t.Fatalf("expected tool response content, got none: %s", lines[1])
	}

	env := parseMCPEnvelope(t, toolCallResp.Result.Content[0].Text)
	if env.Error == nil || env.Error.Code != "UNKNOWN_TOOL" {
		t.Fatalf("expected UNKNOWN_TOOL envelope error, got: %s", toolCallResp.Result.Content[0].Text)
	}
	if env.Error.Suggestion != "Call raven_discover to list available tools" {
		t.Fatalf("unexpected UNKNOWN_TOOL suggestion: %q", env.Error.Suggestion)
	}
}

func TestMCPIntegration_ServeTypedLaunchPins(t *testing.T) {
	t.Parallel()
	binary := testutil.BuildCLI(t)
	wantVersion := versioninfo.CurrentVersionInfoFromExecutable(binary).Version

	t.Run("path pin", func(t *testing.T) {
		t.Parallel()
		v := testutil.NewTestVault(t).
			WithSchema(testutil.MinimalSchema()).
			Build()

		stdout, stderr := runServeInitialize(t, binary, "--vault-path", v.Path)
		wantStartup := "[raven-mcp] Server starting with pinned vault: " + v.Path
		if !strings.Contains(stderr, wantStartup) {
			t.Fatalf("stderr missing path pin message %q\nstderr: %s", wantStartup, stderr)
		}
		assertInitializeVersion(t, stdout, wantVersion)
	})

	t.Run("named pin", func(t *testing.T) {
		t.Parallel()
		v := testutil.NewTestVault(t).
			WithSchema(testutil.MinimalSchema()).
			Build()
		configPath := filepath.Join(t.TempDir(), "config.toml")
		if err := os.WriteFile(configPath, []byte(fmt.Sprintf("[vaults]\nwork = %q\n", v.Path)), 0o644); err != nil {
			t.Fatalf("write config: %v", err)
		}

		stdout, stderr := runServeInitialize(t, binary, "--config", configPath, "--vault", "work")
		wantStartup := "[raven-mcp] Server starting with pinned named vault: work"
		if !strings.Contains(stderr, wantStartup) {
			t.Fatalf("stderr missing named pin message %q\nstderr: %s", wantStartup, stderr)
		}
		assertInitializeVersion(t, stdout, wantVersion)
	})

	t.Run("no pin", func(t *testing.T) {
		t.Parallel()
		stdout, stderr := runServeInitialize(t, binary)
		wantStartup := "[raven-mcp] Server starting without a pinned vault; vault-scoped calls require vault or vault_path"
		if !strings.Contains(stderr, wantStartup) {
			t.Fatalf("stderr missing unpinned message %q\nstderr: %s", wantStartup, stderr)
		}
		assertInitializeVersion(t, stdout, wantVersion)
	})

	t.Run("custom executable metadata", func(t *testing.T) {
		t.Parallel()
		v := testutil.NewTestVault(t).
			WithSchema(testutil.MinimalSchema()).
			Build()

		var output bytes.Buffer
		server := mcp.NewServer(mcp.ServerOptions{
			PinnedVaultPath: v.Path,
			ExecutablePath:  binary,
		})
		server.SetIO(strings.NewReader(""), &output)
		server.HandleRequest(&mcp.Request{JSONRPC: "2.0", ID: 1, Method: "initialize"})
		assertInitializeVersion(t, output.String(), wantVersion)
	})
}

func runServeInitialize(t *testing.T, binary string, extraArgs ...string) (stdout, stderr string) {
	t.Helper()
	args := append(append([]string{}, extraArgs...), "mcp", "serve")
	cmd := testutil.CLICommand(t, binary, args...)
	cmd.Stdin = strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{}}` + "\n")
	var stdoutBuf, stderrBuf bytes.Buffer
	cmd.Stdout = &stdoutBuf
	cmd.Stderr = &stderrBuf
	if err := cmd.Run(); err != nil {
		t.Fatalf("mcp serve command failed: %v\nstderr: %s\nstdout: %s", err, stderrBuf.String(), stdoutBuf.String())
	}
	return stdoutBuf.String(), stderrBuf.String()
}

func assertInitializeVersion(t *testing.T, stdout, wantVersion string) {
	t.Helper()
	line := strings.Split(strings.TrimSpace(stdout), "\n")[0]
	var initResp struct {
		Result map[string]interface{} `json:"result"`
		Error  *mcp.RPCError          `json:"error,omitempty"`
	}
	if err := json.Unmarshal([]byte(line), &initResp); err != nil {
		t.Fatalf("failed to parse initialize response: %v\nraw: %s", err, line)
	}
	if initResp.Error != nil {
		t.Fatalf("initialize returned rpc error: %+v", initResp.Error)
	}
	serverInfo, ok := initResp.Result["serverInfo"].(map[string]interface{})
	if !ok {
		t.Fatalf("initialize missing serverInfo: %#v", initResp.Result)
	}
	version, _ := serverInfo["version"].(string)
	if version != wantVersion {
		t.Fatalf("initialize serverInfo.version=%q, want %q", version, wantVersion)
	}
}

func TestMCPIntegration_ServeCancelsInFlightToolCall(t *testing.T) {
	t.Parallel()
	binary := testutil.BuildCLI(t)

	t.Run("handshake", func(t *testing.T) {
		t.Parallel()
		assertLiveCancelDropsToolResponse(t, binary, false)
	})
	t.Run("modern", func(t *testing.T) {
		t.Parallel()
		assertLiveCancelDropsToolResponse(t, binary, true)
	})
}

func assertLiveCancelDropsToolResponse(t *testing.T, binary string, modern bool) {
	t.Helper()
	v := testutil.NewTestVault(t).
		WithSchema(testutil.MinimalSchema()).
		Build()
	seedSlowReindexVault(t, v.Path, 1200)

	cmd := testutil.CLICommand(t, binary, "--vault-path", v.Path, "mcp", "serve")
	stdin, err := cmd.StdinPipe()
	if err != nil {
		t.Fatalf("stdin pipe: %v", err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatalf("stdout pipe: %v", err)
	}
	stderr, err := cmd.StderrPipe()
	if err != nil {
		t.Fatalf("stderr pipe: %v", err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatalf("start mcp serve: %v", err)
	}
	defer func() {
		_ = stdin.Close()
		_ = cmd.Wait()
	}()

	stderrDone := make(chan string, 1)
	go func() {
		var buf bytes.Buffer
		_, _ = io.Copy(&buf, stderr)
		stderrDone <- buf.String()
	}()

	responses := make(chan map[string]interface{}, 8)
	readDone := make(chan error, 1)
	go func() {
		scanner := bufio.NewScanner(stdout)
		scanner.Buffer(make([]byte, 1024), 1024*1024)
		for scanner.Scan() {
			var resp map[string]interface{}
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

	write := func(payload map[string]interface{}) {
		t.Helper()
		encoded, err := json.Marshal(payload)
		if err != nil {
			t.Fatalf("marshal request: %v", err)
		}
		if _, err := stdin.Write(append(encoded, '\n')); err != nil {
			t.Fatalf("write request: %v", err)
		}
	}

	if !modern {
		write(map[string]interface{}{
			"jsonrpc": "2.0",
			"id":      0,
			"method":  "initialize",
			"params": map[string]interface{}{
				"protocolVersion": "2025-11-25",
				"capabilities":    map[string]interface{}{},
				"clientInfo":      map[string]interface{}{"name": "cancel-test", "version": "0"},
			},
		})
		initResp := waitLiveRPC(t, responses)
		if got := liveRPCID(t, initResp); got != 0 {
			t.Fatalf("initialize response id = %d, want 0", got)
		}
	}

	callParams := map[string]interface{}{
		"name": "raven_invoke",
		"arguments": map[string]interface{}{
			"command": "reindex",
			"args":    map[string]interface{}{},
		},
	}
	pingParams := map[string]interface{}{}
	cancelParams := map[string]interface{}{
		"requestId": 1,
		"reason":    "integration cancellation",
	}
	if modern {
		callParams["_meta"] = modernMCPMeta()
		pingParams["_meta"] = modernMCPMeta()
		cancelParams["_meta"] = modernMCPMeta()
	}

	write(map[string]interface{}{
		"jsonrpc": "2.0",
		"id":      1,
		"method":  "tools/call",
		"params":  callParams,
	})
	write(map[string]interface{}{
		"jsonrpc": "2.0",
		"id":      2,
		"method":  "ping",
		"params":  pingParams,
	})

	var pingResp map[string]interface{}
	for pingResp == nil {
		resp := waitLiveRPC(t, responses)
		switch liveRPCID(t, resp) {
		case 2:
			pingResp = resp
		case 1:
			t.Fatalf("reindex completed before cancellation; seed a slower vault: %#v", resp)
		default:
			t.Fatalf("unexpected response while waiting for ping: %#v", resp)
		}
	}
	if modern {
		errObj, _ := pingResp["error"].(map[string]interface{})
		if errObj == nil {
			t.Fatalf("modern ping should return method not found, got %#v", pingResp)
		}
	} else if pingResp["error"] != nil {
		t.Fatalf("handshake ping returned error: %#v", pingResp["error"])
	}

	write(map[string]interface{}{
		"jsonrpc": "2.0",
		"method":  "notifications/cancelled",
		"params":  cancelParams,
	})

	deadline := time.After(400 * time.Millisecond)
	for {
		select {
		case resp, ok := <-responses:
			if !ok {
				t.Fatal("stdout closed before cancel observation window ended")
			}
			if liveRPCID(t, resp) == 1 {
				t.Fatalf("cancelled tools/call still produced a response: %#v", resp)
			}
			t.Fatalf("unexpected extra response after cancel: %#v", resp)
		case <-deadline:
			if err := stdin.Close(); err != nil {
				t.Fatalf("close stdin: %v", err)
			}
			select {
			case resp, ok := <-responses:
				if ok && liveRPCID(t, resp) == 1 {
					t.Fatalf("cancelled tools/call produced a response during shutdown: %#v", resp)
				}
			case <-time.After(2 * time.Second):
			}
			if err := <-readDone; err != nil {
				t.Fatalf("read stdout: %v", err)
			}
			select {
			case <-stderrDone:
			case <-time.After(2 * time.Second):
			}
			return
		}
	}
}

func seedSlowReindexVault(t *testing.T, vaultPath string, files int) {
	t.Helper()
	dir := filepath.Join(vaultPath, "notes")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("mkdir notes: %v", err)
	}
	body := strings.Repeat("cancel fixture paragraph\n", 40)
	for i := 0; i < files; i++ {
		path := filepath.Join(dir, fmt.Sprintf("note-%04d.md", i))
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			t.Fatalf("write %s: %v", path, err)
		}
	}
}

func waitLiveRPC(t *testing.T, responses <-chan map[string]interface{}) map[string]interface{} {
	t.Helper()
	select {
	case resp, ok := <-responses:
		if !ok {
			t.Fatal("stdout closed before RPC response")
		}
		return resp
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for live RPC response")
		return nil
	}
}

func liveRPCID(t *testing.T, resp map[string]interface{}) int {
	t.Helper()
	switch id := resp["id"].(type) {
	case float64:
		return int(id)
	default:
		t.Fatalf("expected numeric rpc id, got %#v", resp["id"])
		return 0
	}
}
