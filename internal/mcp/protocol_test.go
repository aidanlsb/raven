package mcp

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
)

func modernMeta() map[string]interface{} {
	return map[string]interface{}{
		metaProtocolVersion: protocolVersionModern,
		metaClientInfo: map[string]interface{}{
			"name":    "raven-test",
			"version": "0.0.0",
		},
		metaClientCapabilities: map[string]interface{}{},
	}
}

func modernParams(extra map[string]interface{}) *json.RawMessage {
	params := map[string]interface{}{
		"_meta": modernMeta(),
	}
	for key, value := range extra {
		params[key] = value
	}
	encoded, err := json.Marshal(params)
	if err != nil {
		panic(err)
	}
	raw := json.RawMessage(encoded)
	return &raw
}

func handleAndDecode(t *testing.T, server *Server, req *Request) map[string]interface{} {
	t.Helper()
	var output bytes.Buffer
	server.SetIO(strings.NewReader(""), &output)
	server.HandleRequest(req)
	var payload map[string]interface{}
	if err := json.Unmarshal(bytes.TrimSpace(output.Bytes()), &payload); err != nil {
		t.Fatalf("decode response: %v\nraw: %s", err, output.String())
	}
	return payload
}

func TestModernDiscoverAndToolsList(t *testing.T) {
	t.Parallel()
	server := newTestServerWithVault(t)

	discover := handleAndDecode(t, server, &Request{
		JSONRPC: "2.0",
		ID:      1,
		Method:  "server/discover",
		Params:  modernParams(nil),
	})
	if discover["error"] != nil {
		t.Fatalf("server/discover error: %#v", discover["error"])
	}
	result, _ := discover["result"].(map[string]interface{})
	if result["resultType"] != resultTypeComplete {
		t.Fatalf("discover resultType = %#v, want %q", result["resultType"], resultTypeComplete)
	}
	versions, _ := result["supportedVersions"].([]interface{})
	if len(versions) != 1 || versions[0] != protocolVersionModern {
		t.Fatalf("supportedVersions = %#v, want [%q]", result["supportedVersions"], protocolVersionModern)
	}
	if result["ttlMs"] != float64(ttlMsStaticCatalog) {
		t.Fatalf("discover ttlMs = %#v, want %d", result["ttlMs"], ttlMsStaticCatalog)
	}
	if result["cacheScope"] != cacheScopePublic {
		t.Fatalf("discover cacheScope = %#v, want %q", result["cacheScope"], cacheScopePublic)
	}
	meta, _ := result["_meta"].(map[string]interface{})
	serverInfo, _ := meta[metaServerInfo].(map[string]interface{})
	if serverInfo["name"] != "raven-mcp" {
		t.Fatalf("discover serverInfo = %#v", serverInfo)
	}

	listed := handleAndDecode(t, server, &Request{
		JSONRPC: "2.0",
		ID:      2,
		Method:  "tools/list",
		Params:  modernParams(nil),
	})
	listResult, _ := listed["result"].(map[string]interface{})
	if listResult["resultType"] != resultTypeComplete {
		t.Fatalf("tools/list resultType = %#v", listResult["resultType"])
	}
	if listResult["ttlMs"] != float64(ttlMsStaticCatalog) || listResult["cacheScope"] != cacheScopePublic {
		t.Fatalf("tools/list cache hints = ttlMs %#v cacheScope %#v", listResult["ttlMs"], listResult["cacheScope"])
	}
	tools, _ := listResult["tools"].([]interface{})
	if len(tools) != 3 {
		t.Fatalf("tools/list returned %d tools, want 3", len(tools))
	}
	wantOrder := []string{compactToolDiscover, compactToolDescribe, compactToolInvoke}
	for i, want := range wantOrder {
		tool, _ := tools[i].(map[string]interface{})
		if tool["name"] != want {
			t.Fatalf("tools[%d] = %#v, want %q", i, tool["name"], want)
		}
	}
}

func TestModernResourcesCarryPrivateCacheHints(t *testing.T) {
	t.Parallel()
	server := newTestServerWithVault(t)

	listed := handleAndDecode(t, server, &Request{
		JSONRPC: "2.0",
		ID:      1,
		Method:  "resources/list",
		Params:  modernParams(nil),
	})
	listResult, _ := listed["result"].(map[string]interface{})
	if listResult["ttlMs"] != float64(ttlMsVaultData) || listResult["cacheScope"] != cacheScopePrivate {
		t.Fatalf("resources/list cache hints = ttlMs %#v cacheScope %#v", listResult["ttlMs"], listResult["cacheScope"])
	}

	read := handleAndDecode(t, server, &Request{
		JSONRPC: "2.0",
		ID:      2,
		Method:  "resources/read",
		Params:  modernParams(map[string]interface{}{"uri": "raven://guide/index"}),
	})
	readResult, _ := read["result"].(map[string]interface{})
	if read["error"] != nil {
		t.Fatalf("resources/read error: %#v", read["error"])
	}
	if readResult["resultType"] != resultTypeComplete {
		t.Fatalf("resources/read resultType = %#v", readResult["resultType"])
	}
	if readResult["ttlMs"] != float64(ttlMsVaultData) || readResult["cacheScope"] != cacheScopePrivate {
		t.Fatalf("resources/read cache hints = ttlMs %#v cacheScope %#v", readResult["ttlMs"], readResult["cacheScope"])
	}
}

func TestModernRequestRejectsMissingMetaAndUnsupportedVersion(t *testing.T) {
	t.Parallel()
	server := newTestServerWithVault(t)

	missingCaps, err := json.Marshal(map[string]interface{}{
		"_meta": map[string]interface{}{
			metaProtocolVersion: protocolVersionModern,
		},
	})
	if err != nil {
		t.Fatalf("marshal params: %v", err)
	}
	rawMissing := json.RawMessage(missingCaps)
	missing := handleAndDecode(t, server, &Request{
		JSONRPC: "2.0",
		ID:      1,
		Method:  "tools/list",
		Params:  &rawMissing,
	})
	missingErr, _ := missing["error"].(map[string]interface{})
	if missingErr["code"] != float64(rpcInvalidParams) {
		t.Fatalf("missing capabilities code = %#v, want %d", missingErr["code"], rpcInvalidParams)
	}

	unsupported, err := json.Marshal(map[string]interface{}{
		"_meta": map[string]interface{}{
			metaProtocolVersion:    "2025-11-25",
			metaClientCapabilities: map[string]interface{}{},
		},
	})
	if err != nil {
		t.Fatalf("marshal params: %v", err)
	}
	rawUnsupported := json.RawMessage(unsupported)
	rejected := handleAndDecode(t, server, &Request{
		JSONRPC: "2.0",
		ID:      2,
		Method:  "tools/list",
		Params:  &rawUnsupported,
	})
	rejectedErr, _ := rejected["error"].(map[string]interface{})
	if rejectedErr["code"] != float64(rpcUnsupportedProtocolVersion) {
		t.Fatalf("unsupported version code = %#v, want %d", rejectedErr["code"], rpcUnsupportedProtocolVersion)
	}
	data, _ := rejectedErr["data"].(map[string]interface{})
	supported, _ := data["supported"].([]interface{})
	if len(supported) != 1 || supported[0] != protocolVersionModern {
		t.Fatalf("supported versions = %#v", data["supported"])
	}
}

func TestModernPingIsRemoved(t *testing.T) {
	t.Parallel()
	server := newTestServerWithVault(t)
	resp := handleAndDecode(t, server, &Request{
		JSONRPC: "2.0",
		ID:      1,
		Method:  "ping",
		Params:  modernParams(nil),
	})
	rpcErr, _ := resp["error"].(map[string]interface{})
	if rpcErr["code"] != float64(rpcMethodNotFound) {
		t.Fatalf("modern ping code = %#v, want %d", rpcErr["code"], rpcMethodNotFound)
	}
}

func TestLegacyInitializeNegotiatesRequestedVersion(t *testing.T) {
	t.Parallel()
	server := newTestServerWithVault(t)

	cases := []struct {
		name      string
		requested string
		want      string
	}{
		{name: "empty params keep historical default", requested: "", want: legacyProtocolVersionAdvertised},
		{name: "echo 2024-11-05", requested: "2024-11-05", want: "2024-11-05"},
		{name: "echo 2025-03-26", requested: "2025-03-26", want: "2025-03-26"},
		{name: "echo 2025-06-18", requested: "2025-06-18", want: "2025-06-18"},
		{name: "echo 2025-11-25", requested: "2025-11-25", want: "2025-11-25"},
		{name: "modern initialize falls back to latest legacy", requested: protocolVersionModern, want: legacyProtocolVersionFallback},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			params := map[string]interface{}{}
			if tc.requested != "" {
				params["protocolVersion"] = tc.requested
			}
			encoded, err := json.Marshal(params)
			if err != nil {
				t.Fatalf("marshal initialize params: %v", err)
			}
			raw := json.RawMessage(encoded)
			resp := handleAndDecode(t, server, &Request{
				JSONRPC: "2.0",
				ID:      1,
				Method:  "initialize",
				Params:  &raw,
			})
			result, _ := resp["result"].(map[string]interface{})
			if result["protocolVersion"] != tc.want {
				t.Fatalf("protocolVersion = %#v, want %q", result["protocolVersion"], tc.want)
			}
			if result["resultType"] != nil {
				t.Fatalf("legacy initialize should omit resultType, got %#v", result["resultType"])
			}
		})
	}
}

func TestLegacyToolsListOmitsModernFields(t *testing.T) {
	t.Parallel()
	server := newTestServerWithVault(t)
	initParams := json.RawMessage(`{"protocolVersion":"2025-11-25","capabilities":{},"clientInfo":{"name":"legacy","version":"1.0.0"}}`)
	_ = handleAndDecode(t, server, &Request{
		JSONRPC: "2.0",
		ID:      1,
		Method:  "initialize",
		Params:  &initParams,
	})

	listed := handleAndDecode(t, server, &Request{
		JSONRPC: "2.0",
		ID:      2,
		Method:  "tools/list",
	})
	result, _ := listed["result"].(map[string]interface{})
	if result["resultType"] != nil || result["ttlMs"] != nil || result["cacheScope"] != nil {
		t.Fatalf("legacy tools/list included modern fields: %#v", result)
	}
	tools, _ := result["tools"].([]interface{})
	if len(tools) != 3 {
		t.Fatalf("legacy tools/list returned %d tools, want 3", len(tools))
	}
}

func TestLegacyPingStillWorks(t *testing.T) {
	t.Parallel()
	server := newTestServerWithVault(t)
	resp := handleAndDecode(t, server, &Request{
		JSONRPC: "2.0",
		ID:      1,
		Method:  "ping",
	})
	if resp["error"] != nil {
		t.Fatalf("legacy ping error: %#v", resp["error"])
	}
}
