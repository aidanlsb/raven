package mcp

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/aidanlsb/raven/internal/versioninfo"
)

const (
	protocolVersionModern = "2026-07-28"

	metaProtocolVersion    = "io.modelcontextprotocol/protocolVersion"
	metaClientInfo         = "io.modelcontextprotocol/clientInfo"
	metaClientCapabilities = "io.modelcontextprotocol/clientCapabilities"
	metaServerInfo         = "io.modelcontextprotocol/serverInfo"

	resultTypeComplete = "complete"

	cacheScopePublic  = "public"
	cacheScopePrivate = "private"

	// Static catalogs can be cached. Vault-backed resource results change with
	// files and session focus, so they are marked immediately stale.
	ttlMsStaticCatalog int64 = 3600000
	ttlMsVaultData     int64 = 0

	rpcInvalidParams                = -32602
	rpcMethodNotFound               = -32601
	rpcUnsupportedProtocolVersion   = -32022
	legacyProtocolVersionFallback   = "2025-11-25"
	legacyProtocolVersionAdvertised = "2024-11-05"
)

// supportedLegacyProtocolVersions are the initialize-handshake revisions this
// dual-era server will negotiate. Older clients keep working because initialize
// echoes any supported legacy version they request.
var supportedLegacyProtocolVersions = []string{
	"2025-11-25",
	"2025-06-18",
	"2025-03-26",
	"2024-11-05",
}

type requestProtocol struct {
	modern bool
}

type cacheHint struct {
	ttlMs      int64
	cacheScope string
}

func (s *Server) classifyRequest(req *Request) (requestProtocol, *RPCError) {
	if req.Method == "initialize" {
		return requestProtocol{}, nil
	}

	meta, hasModernKeys := requestMeta(req)
	if !hasModernKeys {
		if req.Method == "server/discover" {
			return requestProtocol{modern: true}, &RPCError{
				Code:    rpcInvalidParams,
				Message: "Invalid params",
				Data:    "server/discover requires io.modelcontextprotocol/protocolVersion and io.modelcontextprotocol/clientCapabilities in params._meta",
			}
		}
		return requestProtocol{}, nil
	}

	version, versionOK := meta[metaProtocolVersion].(string)
	if !versionOK || strings.TrimSpace(version) == "" {
		return requestProtocol{modern: true}, missingMetaFieldError(metaProtocolVersion)
	}

	caps, capsOK := meta[metaClientCapabilities]
	if !capsOK || caps == nil {
		return requestProtocol{modern: true}, missingMetaFieldError(metaClientCapabilities)
	}
	if _, isObject := caps.(map[string]interface{}); !isObject {
		return requestProtocol{modern: true}, &RPCError{
			Code:    rpcInvalidParams,
			Message: "Invalid params",
			Data:    "io.modelcontextprotocol/clientCapabilities must be an object",
		}
	}

	if version != protocolVersionModern {
		return requestProtocol{modern: true}, unsupportedProtocolVersionError(version)
	}

	return requestProtocol{modern: true}, nil
}

func requestMeta(req *Request) (map[string]interface{}, bool) {
	if req == nil || req.Params == nil {
		return nil, false
	}
	var params map[string]interface{}
	if err := json.Unmarshal(*req.Params, &params); err != nil {
		return nil, false
	}
	rawMeta, ok := params["_meta"]
	if !ok || rawMeta == nil {
		return nil, false
	}
	meta, ok := rawMeta.(map[string]interface{})
	if !ok {
		return nil, false
	}
	_, hasVersion := meta[metaProtocolVersion]
	_, hasCaps := meta[metaClientCapabilities]
	_, hasInfo := meta[metaClientInfo]
	return meta, hasVersion || hasCaps || hasInfo
}

func negotiateLegacyProtocolVersion(requested string) string {
	requested = strings.TrimSpace(requested)
	for _, version := range supportedLegacyProtocolVersions {
		if requested == version {
			return version
		}
	}
	if requested == "" {
		return legacyProtocolVersionAdvertised
	}
	return legacyProtocolVersionFallback
}

func requestedInitializeVersion(req *Request) string {
	if req == nil || req.Params == nil {
		return ""
	}
	var params struct {
		ProtocolVersion string `json:"protocolVersion"`
	}
	if err := json.Unmarshal(*req.Params, &params); err != nil {
		return ""
	}
	return params.ProtocolVersion
}

func (s *Server) serverImplementation() ServerInfo {
	return ServerInfo{
		Name:    "raven-mcp",
		Version: versioninfo.CurrentVersionInfoFromExecutable(s.executable).Version,
	}
}

func (s *Server) serverCapabilities() ServerCapabilities {
	return ServerCapabilities{
		Tools:     &ToolsCapability{},
		Resources: &ResourcesCapability{},
	}
}

func cacheHintForMethod(method string) (cacheHint, bool) {
	switch method {
	case "server/discover", "tools/list":
		return cacheHint{ttlMs: ttlMsStaticCatalog, cacheScope: cacheScopePublic}, true
	case "resources/list", "resources/read":
		return cacheHint{ttlMs: ttlMsVaultData, cacheScope: cacheScopePrivate}, true
	default:
		return cacheHint{}, false
	}
}

func (s *Server) modernizeResult(req *Request, result interface{}) (map[string]interface{}, error) {
	encoded, err := json.Marshal(result)
	if err != nil {
		return nil, err
	}
	var payload map[string]interface{}
	if err := json.Unmarshal(encoded, &payload); err != nil {
		return nil, err
	}
	if payload == nil {
		payload = map[string]interface{}{}
	}
	payload["resultType"] = resultTypeComplete

	meta, _ := payload["_meta"].(map[string]interface{})
	if meta == nil {
		meta = map[string]interface{}{}
	}
	meta[metaServerInfo] = s.serverImplementation()
	payload["_meta"] = meta

	if hint, ok := cacheHintForMethod(req.Method); ok {
		payload["ttlMs"] = hint.ttlMs
		payload["cacheScope"] = hint.cacheScope
	}
	return payload, nil
}

func modernDiscoverInstructions() string {
	return "Raven exposes three tools: raven_discover, raven_describe, and raven_invoke. Vault-scoped calls need vault, vault_path, session focus, or a server launch pin."
}

func unsupportedProtocolVersionError(requested string) *RPCError {
	return &RPCError{
		Code:    rpcUnsupportedProtocolVersion,
		Message: "Unsupported protocol version",
		Data: map[string]interface{}{
			"supported": []string{protocolVersionModern},
			"requested": requested,
		},
	}
}

func missingMetaFieldError(field string) *RPCError {
	return &RPCError{
		Code:    rpcInvalidParams,
		Message: "Invalid params",
		Data:    fmt.Sprintf("missing required params._meta field %s", field),
	}
}
