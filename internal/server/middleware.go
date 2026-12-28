package server

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path"
	"strings"

	"github.com/jusso-dev/t3-software-factory/internal/config"
	"github.com/jusso-dev/t3-software-factory/internal/db"
	"github.com/jusso-dev/t3-software-factory/internal/mcp"
	"github.com/jusso-dev/t3-software-factory/internal/types"
)

const maxJSONBodyBytes = 4 << 20 // 4 MiB

var errBodyTooLarge = errors.New("request body too large")

func writeDecodeError(w http.ResponseWriter, err error) {
	if errors.Is(err, errBodyTooLarge) {
		writeError(w, http.StatusRequestEntityTooLarge, err.Error())
		return
	}
	writeError(w, http.StatusBadRequest, err.Error())
}

// cleanURLPath normalizes duplicate slashes and dot segments so auth checks cannot be
// bypassed by path tricks such as //api/keys or /api/webhooks/../keys.
func cleanURLPath(p string) string {
	if p == "" {
		return "/"
	}
	if !strings.HasPrefix(p, "/") {
		p = "/" + p
	}
	cleaned := path.Clean(p)
	if strings.HasSuffix(p, "/") && cleaned != "/" {
		cleaned += "/"
	}
	return cleaned
}

func isAPIPath(rawPath, cleanedPath string) bool {
	return strings.HasPrefix(rawPath, "/api/") ||
		rawPath == "/api" ||
		strings.HasPrefix(cleanedPath, "/api/") ||
		cleanedPath == "/api"
}

func isMCPPath(rawPath, cleanedPath string) bool {
	return rawPath == "/mcp" ||
		strings.HasPrefix(rawPath, "/mcp/") ||
		cleanedPath == "/mcp" ||
		strings.HasPrefix(cleanedPath, "/mcp/")
}

// isPublicAuthBypass returns true only for exact, normalized public routes.
func isPublicAuthBypass(rawPath, cleanedPath string) bool {
	// Reject bypass if path contained normalization tricks like /api/webhooks/../keys.
	if rawPath != cleanedPath {
		return false
	}
	if cleanedPath == "/health" || cleanedPath == "/api/health" || cleanedPath == "/api/t3/oauth/callback" {
		return true
	}
	if strings.HasPrefix(cleanedPath, "/api/webhooks/") {
		return true
	}
	return false
}

// isLoopbackRequest verifies that a request arrived directly over local loopback TCP
// without any reverse-proxy forwarding headers and with a loopback Host header.
func isLoopbackRequest(r *http.Request) bool {
	for _, hdr := range []string{"X-Forwarded-For", "X-Forwarded-Host", "X-Real-Ip", "Forwarded"} {
		if len(r.Header.Values(hdr)) > 0 && strings.TrimSpace(r.Header.Get(hdr)) != "" {
			return false
		}
	}

	remoteIP := extractRemoteIP(r.RemoteAddr)
	switch strings.ToLower(remoteIP) {
	case "127.0.0.1", "::1", "::ffff:127.0.0.1":
	default:
		return false
	}

	rawHost := strings.TrimSpace(r.Host)
	if rawHost == "" {
		rawHost = strings.TrimSpace(r.Header.Get("Host"))
	}
	hostOnly := rawHost
	if h, _, err := net.SplitHostPort(rawHost); err == nil {
		hostOnly = h
	}
	switch strings.ToLower(strings.TrimSpace(hostOnly)) {
	case "127.0.0.1", "localhost", "::1", "[::1]":
		return true
	default:
		return false
	}
}

func extractRemoteIP(remoteAddr string) string {
	addr := strings.TrimSpace(remoteAddr)
	if addr == "" {
		return ""
	}
	if host, _, err := net.SplitHostPort(addr); err == nil {
		return strings.Trim(host, "[]")
	}
	return strings.Trim(addr, "[]")
}

func normalizeOriginURL(raw string) (string, string, bool) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return "", "", false
	}
	return strings.ToLower(u.Scheme) + "://" + strings.ToLower(u.Host), u.Hostname(), true
}

func isAllowedCORSOrigin(cfg config.RuntimeConfig, origin string) bool {
	normOrigin, host, ok := normalizeOriginURL(origin)
	if !ok {
		return false
	}
	if config.IsLoopbackHost(host) {
		return true
	}
	if baseNorm, _, baseOK := normalizeOriginURL(cfg.FactoryBaseURL); baseOK && normOrigin == baseNorm {
		return true
	}
	for _, allowed := range cfg.CORSOrigins {
		if allowed == "*" {
			return true
		}
		if allowNorm, _, allowOK := normalizeOriginURL(allowed); allowOK && normOrigin == allowNorm {
			return true
		}
	}
	return false
}

func applyCORS(cfg config.RuntimeConfig, w http.ResponseWriter, r *http.Request) (handled bool) {
	origin := strings.TrimSpace(r.Header.Get("Origin"))
	if origin == "" {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		w.Header().Set("Access-Control-Allow-Headers", "Content-Type, Authorization")
		w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PATCH, PUT, DELETE, OPTIONS")
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return true
		}
		return false
	}

	w.Header().Add("Vary", "Origin")
	if !isAllowedCORSOrigin(cfg, origin) {
		if r.Method == http.MethodOptions {
			writeError(w, http.StatusForbidden, "CORS origin not allowed.")
			return true
		}
		return false
	}

	w.Header().Set("Access-Control-Allow-Origin", origin)
	w.Header().Set("Access-Control-Allow-Headers", "Content-Type, Authorization")
	w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PATCH, PUT, DELETE, OPTIONS")
	if r.Method == http.MethodOptions {
		w.WriteHeader(http.StatusNoContent)
		return true
	}
	return false
}

func withRecoveryAndSecurityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Referrer-Policy", "no-referrer")

		defer func() {
			if rec := recover(); rec != nil {
				_, _ = fmt.Fprintf(os.Stderr, "[t3-factory] panic handling %s %s: %v\n", r.Method, r.URL.Path, rec)
				cleaned := cleanURLPath(r.URL.Path)
				if isAPIPath(r.URL.Path, cleaned) || isMCPPath(r.URL.Path, cleaned) {
					writeError(w, http.StatusInternalServerError, "Internal server error.")
					return
				}
				http.Error(w, "Internal server error", http.StatusInternalServerError)
			}
		}()

		next.ServeHTTP(w, r)
	})
}

func withCORSAndAuth(cfg config.RuntimeConfig, store *db.DB, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rawPath := r.URL.Path
		cleanedPath := cleanURLPath(rawPath)

		inAPI := isAPIPath(rawPath, cleanedPath)
		inMCP := isMCPPath(rawPath, cleanedPath)

		if inAPI {
			if applyCORS(cfg, w, r) {
				return
			}
		}

		if !inAPI && !inMCP {
			next.ServeHTTP(w, r)
			return
		}

		if isPublicAuthBypass(rawPath, cleanedPath) {
			next.ServeHTTP(w, r)
			return
		}

		bearer := extractBearerToken(r.Header.Get("Authorization"))
		if bearer != "" {
			verified, err := store.VerifyAPIKey(bearer)
			if err != nil || verified == nil {
				writeError(w, http.StatusUnauthorized, "Invalid or revoked Factory API key.")
				return
			}

			isAdminOnly := (strings.HasPrefix(cleanedPath, "/api/keys") && r.Method != http.MethodGet) ||
				(cleanedPath == "/api/config" && r.Method != http.MethodGet) ||
				strings.HasPrefix(cleanedPath, "/api/t3/oauth/")
			if isAdminOnly && verified.Role != types.APIKeyRoleAdmin {
				writeError(w, http.StatusForbidden, "Admin role required for this endpoint.")
				return
			}

			if verified.Role == types.APIKeyRoleReader && !inMCP &&
				r.Method != http.MethodGet && r.Method != http.MethodHead && r.Method != http.MethodOptions {
				writeError(w, http.StatusForbidden, "API key has reader role and cannot mutate state.")
				return
			}

			if verified.Role == types.APIKeyRoleReader && inMCP && r.Method == http.MethodPost {
				bodyBytes, err := io.ReadAll(io.LimitReader(r.Body, maxJSONBodyBytes+1))
				if err != nil {
					writeError(w, http.StatusBadRequest, "Failed to read request body.")
					return
				}
				if len(bodyBytes) > maxJSONBodyBytes {
					writeError(w, http.StatusRequestEntityTooLarge, errBodyTooLarge.Error())
					return
				}
				r.Body = io.NopCloser(bytes.NewReader(bodyBytes))
				if readerMCPForbidden(bodyBytes) {
					writeJSON(w, http.StatusForbidden, map[string]any{
						"jsonrpc": "2.0",
						"error": map[string]any{
							"code":    -32003,
							"message": "Reader API key cannot invoke mutating MCP tools.",
						},
						"id": nil,
					})
					return
				}
			}

			next.ServeHTTP(w, r)
			return
		}

		// No Bearer token: allow only genuinely local loopback requests under configured policy.
		loopback := isLoopbackRequest(r)
		if !cfg.RequireAuth && loopback && cfg.AllowLocalhostUIWithoutAuth {
			next.ServeHTTP(w, r)
			return
		}
		if cfg.RequireAuth && cfg.AllowLocalhostUIWithoutAuth && loopback && strings.HasPrefix(cleanedPath, "/api/") {
			hasKeys, err := store.HasActiveAPIKeys()
			if err == nil && !hasKeys {
				next.ServeHTTP(w, r)
				return
			}
		}

		writeError(w, http.StatusUnauthorized, "Authentication required. Pass Authorization: Bearer <t3f_token>.")
	})
}

func extractBearerToken(authHeader string) string {
	if len(authHeader) >= 7 && strings.EqualFold(authHeader[:7], "bearer ") {
		return strings.TrimSpace(authHeader[7:])
	}
	return ""
}

type mcpCallProbe struct {
	Method string `json:"method"`
	Params struct {
		Name string `json:"name"`
	} `json:"params"`
}

func readerMCPForbidden(body []byte) bool {
	trimmed := bytes.TrimSpace(body)
	if len(trimmed) == 0 {
		return false
	}
	if trimmed[0] == '[' {
		var batch []mcpCallProbe
		if err := json.Unmarshal(trimmed, &batch); err != nil {
			return false
		}
		for _, item := range batch {
			if item.Method == "tools/call" && (item.Params.Name == "" || !mcp.IsReadOnlyTool(item.Params.Name)) {
				return true
			}
		}
		return false
	}

	var single mcpCallProbe
	if err := json.Unmarshal(trimmed, &single); err != nil {
		return false
	}
	return single.Method == "tools/call" && (single.Params.Name == "" || !mcp.IsReadOnlyTool(single.Params.Name))
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, types.ErrorResponse{Error: msg})
}

func decodeJSON(r *http.Request, dst any) error {
	defer r.Body.Close()
	data, err := io.ReadAll(io.LimitReader(r.Body, maxJSONBodyBytes+1))
	if err != nil {
		return err
	}
	if len(data) > maxJSONBodyBytes {
		return errBodyTooLarge
	}
	if len(bytes.TrimSpace(data)) == 0 {
		return io.EOF
	}
	return json.Unmarshal(data, dst)
}

func decodeOptionalJSON(r *http.Request, dst any) error {
	err := decodeJSON(r, dst)
	if errors.Is(err, io.EOF) {
		return nil
	}
	return err
}
