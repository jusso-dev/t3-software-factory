package t3

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/jusso-dev/t3-software-factory/internal/db"
	"github.com/jusso-dev/t3-software-factory/internal/types"
)

const (
	pendingOAuthTTL       = 15 * time.Minute
	oauthStateDBKey       = "default"
	mcpProtocolVersion    = "2025-03-26"
	mcpClientName         = "t3-software-factory"
	mcpClientVersion      = "0.1.0"
	oauthDCRClientName    = "T3 Software Factory"
	defaultMCPCallTimeout = 60 * time.Second
	maxHTTPResponseBytes  = 16 * 1024 * 1024
)

// OAuthProtectedResourceMeta matches RFC 9728 protected resource metadata.
type OAuthProtectedResourceMeta struct {
	Resource             string   `json:"resource,omitempty"`
	AuthorizationServers []string `json:"authorization_servers,omitempty"`
	ScopesSupported      []string `json:"scopes_supported,omitempty"`
	ResourceName         string   `json:"resource_name,omitempty"`
}

// OAuthAuthServerMeta matches RFC 8414 authorization server metadata.
type OAuthAuthServerMeta struct {
	Issuer                string   `json:"issuer"`
	AuthorizationEndpoint string   `json:"authorization_endpoint"`
	TokenEndpoint         string   `json:"token_endpoint"`
	RegistrationEndpoint  string   `json:"registration_endpoint,omitempty"`
	RevocationEndpoint    string   `json:"revocation_endpoint,omitempty"`
	ScopesSupported       []string `json:"scopes_supported,omitempty"`
}

// OAuthDiscoveryResult holds discovered T3 Code OAuth endpoints and metadata.
type OAuthDiscoveryResult struct {
	Origin         string
	MCPURL         string
	ResourceMeta   OAuthProtectedResourceMeta
	AuthServerMeta OAuthAuthServerMeta
}

// MCPStatus reports the current T3 Code MCP connection and tool discovery state.
type MCPStatus struct {
	Connected  bool
	T3BaseURL  *string
	MCPURL     *string
	ServerName *string
	ExpiresAt  *string
	ToolCount  int
	Tools      []string
	LastError  *string
}

type pendingOAuthFlow struct {
	State              string
	CodeVerifier       string
	T3BaseURL          string
	MCPURL             string
	RedirectURI        string
	ClientID           string
	TokenEndpoint      string
	RevocationEndpoint *string
	CreatedAt          time.Time
}

type jsonRPCResponse struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Result  json.RawMessage `json:"result,omitempty"`
	Error   *jsonRPCError   `json:"error,omitempty"`
}

type jsonRPCError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
	Data    any    `json:"data,omitempty"`
}

type httpStatusError struct {
	StatusCode int
	Message    string
}

func (e *httpStatusError) Error() string {
	return e.Message
}

// MCPClient manages T3 Code OAuth 2.1 + PKCE S256 authentication and Streamable HTTP MCP JSON-RPC calls.
type MCPClient struct {
	oauthStatePath string
	store          *db.DB
	httpClient     *http.Client

	mu           sync.RWMutex
	initMu       sync.Mutex
	refreshMu    sync.Mutex
	stored       *types.StoredT3OAuth
	pendingFlows map[string]pendingOAuthFlow
	mcpSessionID string
	serverName   *string
	toolNames    []string
	rpcCounter   int64
	lastError    *string
}

// NewMCPClient initializes an MCPClient, loading any persisted OAuth credentials from disk or DB.
func NewMCPClient(oauthStatePath string, store *db.DB) *MCPClient {
	c := &MCPClient{
		oauthStatePath: strings.TrimSpace(oauthStatePath),
		store:          store,
		httpClient:     &http.Client{},
		pendingFlows:   make(map[string]pendingOAuthFlow),
		toolNames:      []string{},
		rpcCounter:     1,
	}
	c.loadStored()
	return c
}

// SetHTTPClient overrides the underlying HTTP client (useful for tests or custom transports).
func (c *MCPClient) SetHTTPClient(client *http.Client) {
	if client == nil {
		return
	}
	c.mu.Lock()
	c.httpClient = client
	c.mu.Unlock()
}

func (c *MCPClient) client() *http.Client {
	c.mu.RLock()
	cl := c.httpClient
	c.mu.RUnlock()
	if cl == nil {
		return http.DefaultClient
	}
	return cl
}

func normalizeOrigin(rawURL string) string {
	s := strings.TrimRight(strings.TrimSpace(rawURL), "/")
	s = strings.TrimSuffix(s, "/mcp")
	return strings.TrimRight(s, "/")
}

func randomBase64URL(numBytes int) (string, error) {
	buf := make([]byte, numBytes)
	if _, err := rand.Read(buf); err != nil {
		return "", fmt.Errorf("generate random bytes: %w", err)
	}
	return base64.RawURLEncoding.EncodeToString(buf), nil
}

func pkceS256Challenge(verifier string) string {
	sum := sha256.Sum256([]byte(verifier))
	return base64.RawURLEncoding.EncodeToString(sum[:])
}

func (c *MCPClient) loadStored() {
	if c.oauthStatePath != "" {
		if raw, err := os.ReadFile(c.oauthStatePath); err == nil {
			var parsed types.StoredT3OAuth
			if err := json.Unmarshal(raw, &parsed); err == nil && parsed.AccessToken != "" && parsed.T3BaseURL != "" {
				c.stored = &parsed
				if c.store != nil {
					_ = c.store.SaveOAuthState(oauthStateDBKey, &parsed)
				}
				return
			}
		}
	}

	if c.store != nil {
		if saved, err := c.store.GetOAuthState(oauthStateDBKey); err == nil && saved != nil && saved.AccessToken != "" && saved.T3BaseURL != "" {
			c.stored = saved
		}
	}
}

func (c *MCPClient) saveStored(data types.StoredT3OAuth) error {
	if c.oauthStatePath != "" {
		dir := filepath.Dir(c.oauthStatePath)
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return fmt.Errorf("create oauth state dir %q: %w", dir, err)
		}
		raw, err := json.MarshalIndent(data, "", "  ")
		if err != nil {
			return fmt.Errorf("marshal oauth state: %w", err)
		}
		tmpFile, err := os.CreateTemp(dir, ".t3-oauth-*.tmp")
		if err != nil {
			return fmt.Errorf("create temp oauth file: %w", err)
		}
		tmpPath := tmpFile.Name()
		if _, err := tmpFile.Write(raw); err != nil {
			_ = tmpFile.Close()
			_ = os.Remove(tmpPath)
			return fmt.Errorf("write oauth state: %w", err)
		}
		if err := tmpFile.Chmod(0o600); err != nil {
			_ = tmpFile.Close()
			_ = os.Remove(tmpPath)
			return fmt.Errorf("chmod oauth state: %w", err)
		}
		if err := tmpFile.Close(); err != nil {
			_ = os.Remove(tmpPath)
			return fmt.Errorf("close oauth state: %w", err)
		}
		if err := os.Rename(tmpPath, c.oauthStatePath); err != nil {
			_ = os.Remove(tmpPath)
			return fmt.Errorf("persist oauth state: %w", err)
		}
		_ = os.Chmod(c.oauthStatePath, 0o600)
	}

	if c.store != nil {
		_ = c.store.SaveOAuthState(oauthStateDBKey, &data)
	}

	cp := data
	c.mu.Lock()
	c.stored = &cp
	c.mu.Unlock()
	return nil
}

// IsConnected reports whether a non-expired OAuth access token is currently held.
func (c *MCPClient) IsConnected() bool {
	c.mu.RLock()
	stored := c.stored
	c.mu.RUnlock()
	return isStoredConnected(stored)
}

func isStoredConnected(stored *types.StoredT3OAuth) bool {
	if stored == nil || stored.AccessToken == "" {
		return false
	}
	if stored.ExpiresAt != nil && strings.TrimSpace(*stored.ExpiresAt) != "" {
		if exp, err := types.ParseISO(*stored.ExpiresAt); err == nil {
			if !exp.After(time.Now()) {
				return false
			}
		}
	}
	return true
}

// GetStatus returns a snapshot of the MCP client's connection state and discovered tools.
func (c *MCPClient) GetStatus() MCPStatus {
	c.mu.RLock()
	defer c.mu.RUnlock()

	toolsCopy := make([]string, len(c.toolNames))
	copy(toolsCopy, c.toolNames)

	var t3BaseURL, mcpURL, expiresAt *string
	if c.stored != nil {
		if c.stored.T3BaseURL != "" {
			u := c.stored.T3BaseURL
			t3BaseURL = &u
		}
		if c.stored.MCPURL != "" {
			u := c.stored.MCPURL
			mcpURL = &u
		}
		expiresAt = c.stored.ExpiresAt
	}

	return MCPStatus{
		Connected:  isStoredConnected(c.stored),
		T3BaseURL:  t3BaseURL,
		MCPURL:     mcpURL,
		ServerName: c.serverName,
		ExpiresAt:  expiresAt,
		ToolCount:  len(toolsCopy),
		Tools:      toolsCopy,
		LastError:  c.lastError,
	}
}

// HasTool reports whether the named MCP tool was advertised during tools/list.
func (c *MCPClient) HasTool(name string) bool {
	c.mu.RLock()
	defer c.mu.RUnlock()
	for _, t := range c.toolNames {
		if t == name {
			return true
		}
	}
	return false
}

// DiscoverOAuth fetches OAuth 2.1 protected resource and authorization server metadata from T3 Code.
func (c *MCPClient) DiscoverOAuth(ctx context.Context, t3BaseURL string) (*OAuthDiscoveryResult, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	origin := normalizeOrigin(t3BaseURL)
	if origin == "" {
		return nil, errors.New("T3 Code base URL is empty")
	}

	prCtx, prCancel := context.WithTimeout(ctx, 8*time.Second)
	defer prCancel()
	prReq, err := http.NewRequestWithContext(prCtx, http.MethodGet, origin+"/.well-known/oauth-protected-resource/mcp", nil)
	if err != nil {
		return nil, fmt.Errorf("build protected resource discovery request: %w", err)
	}
	prResp, err := c.client().Do(prReq)
	if err != nil {
		return nil, fmt.Errorf("T3 Code MCP OAuth metadata not reachable at %s: %w", origin, err)
	}
	prBody, _ := io.ReadAll(io.LimitReader(prResp.Body, maxHTTPResponseBytes))
	_ = prResp.Body.Close()
	if prResp.StatusCode < 200 || prResp.StatusCode >= 300 {
		return nil, fmt.Errorf("T3 Code MCP OAuth metadata not reachable at %s (HTTP %d)", origin, prResp.StatusCode)
	}

	var resourceMeta OAuthProtectedResourceMeta
	if err := json.Unmarshal(prBody, &resourceMeta); err != nil {
		return nil, fmt.Errorf("parse OAuth protected resource metadata: %w", err)
	}

	mcpURL := strings.TrimSpace(resourceMeta.Resource)
	if mcpURL == "" {
		mcpURL = origin + "/mcp"
	}
	authOrigin := origin
	if len(resourceMeta.AuthorizationServers) > 0 && strings.TrimSpace(resourceMeta.AuthorizationServers[0]) != "" {
		authOrigin = normalizeOrigin(resourceMeta.AuthorizationServers[0])
	}

	asCtx, asCancel := context.WithTimeout(ctx, 8*time.Second)
	defer asCancel()
	asReq, err := http.NewRequestWithContext(asCtx, http.MethodGet, authOrigin+"/.well-known/oauth-authorization-server", nil)
	if err != nil {
		return nil, fmt.Errorf("build auth server discovery request: %w", err)
	}
	asResp, err := c.client().Do(asReq)
	if err != nil {
		return nil, fmt.Errorf("T3 Code OAuth authorization server metadata unavailable at %s: %w", authOrigin, err)
	}
	asBody, _ := io.ReadAll(io.LimitReader(asResp.Body, maxHTTPResponseBytes))
	_ = asResp.Body.Close()
	if asResp.StatusCode < 200 || asResp.StatusCode >= 300 {
		return nil, fmt.Errorf("T3 Code OAuth authorization server metadata unavailable at %s (HTTP %d)", authOrigin, asResp.StatusCode)
	}

	var authServerMeta OAuthAuthServerMeta
	if err := json.Unmarshal(asBody, &authServerMeta); err != nil {
		return nil, fmt.Errorf("parse OAuth authorization server metadata: %w", err)
	}

	return &OAuthDiscoveryResult{
		Origin:         origin,
		MCPURL:         mcpURL,
		ResourceMeta:   resourceMeta,
		AuthServerMeta: authServerMeta,
	}, nil
}

// StartOAuthFlow performs OAuth discovery, dynamic client registration, PKCE S256 generation,
// and returns the authorization URL + state.
func (c *MCPClient) StartOAuthFlow(ctx context.Context, t3BaseURL, redirectURI string) (types.OAuthStartResponse, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	disc, err := c.DiscoverOAuth(ctx, t3BaseURL)
	if err != nil {
		return types.OAuthStartResponse{}, err
	}
	if strings.TrimSpace(disc.AuthServerMeta.RegistrationEndpoint) == "" {
		return types.OAuthStartResponse{}, errors.New("T3 Code OAuth server does not advertise dynamic client registration.")
	}

	regPayload, err := json.Marshal(map[string]any{
		"client_name":                oauthDCRClientName,
		"redirect_uris":              []string{redirectURI},
		"grant_types":                []string{"authorization_code"},
		"response_types":             []string{"code"},
		"token_endpoint_auth_method": "none",
	})
	if err != nil {
		return types.OAuthStartResponse{}, err
	}

	regCtx, regCancel := context.WithTimeout(ctx, 10*time.Second)
	defer regCancel()
	regReq, err := http.NewRequestWithContext(regCtx, http.MethodPost, disc.AuthServerMeta.RegistrationEndpoint, bytes.NewReader(regPayload))
	if err != nil {
		return types.OAuthStartResponse{}, fmt.Errorf("build dynamic client registration request: %w", err)
	}
	regReq.Header.Set("Content-Type", "application/json")

	regResp, err := c.client().Do(regReq)
	if err != nil {
		return types.OAuthStartResponse{}, fmt.Errorf("dynamic client registration request failed: %w", err)
	}
	regBody, _ := io.ReadAll(io.LimitReader(regResp.Body, maxHTTPResponseBytes))
	_ = regResp.Body.Close()
	if regResp.StatusCode < 200 || regResp.StatusCode >= 300 {
		return types.OAuthStartResponse{}, fmt.Errorf("Dynamic client registration failed (%d): %s", regResp.StatusCode, truncateStr(string(regBody), 200))
	}

	var regData struct {
		ClientID string `json:"client_id"`
	}
	if err := json.Unmarshal(regBody, &regData); err != nil {
		return types.OAuthStartResponse{}, fmt.Errorf("parse OAuth registration response: %w", err)
	}
	if strings.TrimSpace(regData.ClientID) == "" {
		return types.OAuthStartResponse{}, errors.New("OAuth registration response missing client_id.")
	}

	codeVerifier, err := randomBase64URL(32)
	if err != nil {
		return types.OAuthStartResponse{}, err
	}
	codeChallenge := pkceS256Challenge(codeVerifier)
	state, err := randomBase64URL(24)
	if err != nil {
		return types.OAuthStartResponse{}, err
	}

	scopesList := disc.ResourceMeta.ScopesSupported
	if len(scopesList) == 0 {
		scopesList = []string{"orchestration:read", "orchestration:operate"}
	}
	scopes := strings.Join(scopesList, " ")

	authURL, err := url.Parse(disc.AuthServerMeta.AuthorizationEndpoint)
	if err != nil {
		return types.OAuthStartResponse{}, fmt.Errorf("invalid authorization endpoint %q: %w", disc.AuthServerMeta.AuthorizationEndpoint, err)
	}
	q := authURL.Query()
	q.Set("response_type", "code")
	q.Set("client_id", regData.ClientID)
	q.Set("redirect_uri", redirectURI)
	q.Set("scope", scopes)
	q.Set("state", state)
	q.Set("code_challenge", codeChallenge)
	q.Set("code_challenge_method", "S256")
	q.Set("resource", disc.MCPURL)
	authURL.RawQuery = q.Encode()

	now := time.Now().UTC()
	var revocPtr *string
	if strings.TrimSpace(disc.AuthServerMeta.RevocationEndpoint) != "" {
		r := strings.TrimSpace(disc.AuthServerMeta.RevocationEndpoint)
		revocPtr = &r
	}

	flow := pendingOAuthFlow{
		State:              state,
		CodeVerifier:       codeVerifier,
		T3BaseURL:          disc.Origin,
		MCPURL:             disc.MCPURL,
		RedirectURI:        redirectURI,
		ClientID:           regData.ClientID,
		TokenEndpoint:      disc.AuthServerMeta.TokenEndpoint,
		RevocationEndpoint: revocPtr,
		CreatedAt:          now,
	}

	c.mu.Lock()
	for k, existing := range c.pendingFlows {
		if now.Sub(existing.CreatedAt) > pendingOAuthTTL {
			delete(c.pendingFlows, k)
		}
	}
	c.pendingFlows[state] = flow
	c.mu.Unlock()

	if c.store != nil {
		_ = c.store.SavePendingOAuthFlow(&db.PendingOAuthFlow{
			State:              flow.State,
			CodeVerifier:       flow.CodeVerifier,
			T3BaseURL:          flow.T3BaseURL,
			MCPURL:             flow.MCPURL,
			RedirectURI:        flow.RedirectURI,
			ClientID:           flow.ClientID,
			TokenEndpoint:      flow.TokenEndpoint,
			RevocationEndpoint: flow.RevocationEndpoint,
			CreatedAt:          types.FormatISO(now),
			ExpiresAt:          types.FormatISO(now.Add(pendingOAuthTTL)),
		})
	}

	return types.OAuthStartResponse{
		AuthorizeURL: authURL.String(),
		State:        state,
		MCPURL:       disc.MCPURL,
	}, nil
}

func (c *MCPClient) consumePendingFlow(state string) (*pendingOAuthFlow, bool) {
	now := time.Now().UTC()

	var found *pendingOAuthFlow
	c.mu.Lock()
	for k, existing := range c.pendingFlows {
		if now.Sub(existing.CreatedAt) > pendingOAuthTTL {
			delete(c.pendingFlows, k)
		}
	}
	if f, ok := c.pendingFlows[state]; ok {
		delete(c.pendingFlows, state)
		cp := f
		found = &cp
	}
	c.mu.Unlock()

	if c.store != nil {
		dbFlow, err := c.store.ConsumePendingOAuthFlow(state)
		if found == nil && err == nil && dbFlow != nil {
			createdAt, _ := types.ParseISO(dbFlow.CreatedAt)
			if createdAt.IsZero() || now.Sub(createdAt) <= pendingOAuthTTL {
				found = &pendingOAuthFlow{
					State:              dbFlow.State,
					CodeVerifier:       dbFlow.CodeVerifier,
					T3BaseURL:          dbFlow.T3BaseURL,
					MCPURL:             dbFlow.MCPURL,
					RedirectURI:        dbFlow.RedirectURI,
					ClientID:           dbFlow.ClientID,
					TokenEndpoint:      dbFlow.TokenEndpoint,
					RevocationEndpoint: dbFlow.RevocationEndpoint,
					CreatedAt:          createdAt,
				}
			}
		}
	}

	return found, found != nil
}

// CompleteOAuthFlow exchanges the authorization code for an access token, persists credentials,
// and initializes the MCP session.
func (c *MCPClient) CompleteOAuthFlow(ctx context.Context, code, state string) (types.StoredT3OAuth, int, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	flow, ok := c.consumePendingFlow(state)
	if !ok {
		return types.StoredT3OAuth{}, 0, errors.New("Invalid or expired OAuth state parameter. Restart Connect T3 Code.")
	}

	form := url.Values{}
	form.Set("grant_type", "authorization_code")
	form.Set("code", code)
	form.Set("redirect_uri", flow.RedirectURI)
	form.Set("client_id", flow.ClientID)
	form.Set("code_verifier", flow.CodeVerifier)
	form.Set("resource", flow.MCPURL)

	tokCtx, tokCancel := context.WithTimeout(ctx, 10*time.Second)
	defer tokCancel()
	tokReq, err := http.NewRequestWithContext(tokCtx, http.MethodPost, flow.TokenEndpoint, strings.NewReader(form.Encode()))
	if err != nil {
		return types.StoredT3OAuth{}, 0, fmt.Errorf("build token exchange request: %w", err)
	}
	tokReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")

	tokResp, err := c.client().Do(tokReq)
	if err != nil {
		return types.StoredT3OAuth{}, 0, fmt.Errorf("OAuth token exchange request failed: %w", err)
	}
	tokBody, _ := io.ReadAll(io.LimitReader(tokResp.Body, maxHTTPResponseBytes))
	_ = tokResp.Body.Close()
	if tokResp.StatusCode < 200 || tokResp.StatusCode >= 300 {
		return types.StoredT3OAuth{}, 0, fmt.Errorf("OAuth token exchange failed (%d): %s", tokResp.StatusCode, truncateStr(string(tokBody), 200))
	}

	var tok struct {
		AccessToken  string   `json:"access_token"`
		RefreshToken *string  `json:"refresh_token"`
		TokenType    string   `json:"token_type"`
		ExpiresIn    *float64 `json:"expires_in"`
		Scope        *string  `json:"scope"`
	}
	if err := json.Unmarshal(tokBody, &tok); err != nil {
		return types.StoredT3OAuth{}, 0, fmt.Errorf("parse OAuth token response: %w", err)
	}
	if strings.TrimSpace(tok.AccessToken) == "" {
		return types.StoredT3OAuth{}, 0, errors.New("OAuth token response did not include access_token.")
	}

	var expiresAt *string
	if tok.ExpiresIn != nil {
		exp := types.FormatISO(time.Now().UTC().Add(time.Duration(*tok.ExpiresIn * float64(time.Second))))
		expiresAt = &exp
	}
	tokenType := strings.TrimSpace(tok.TokenType)
	if tokenType == "" {
		tokenType = "Bearer"
	}

	stored := types.StoredT3OAuth{
		T3BaseURL:          flow.T3BaseURL,
		MCPURL:             flow.MCPURL,
		AccessToken:        tok.AccessToken,
		RefreshToken:       tok.RefreshToken,
		TokenType:          tokenType,
		Scope:              tok.Scope,
		ExpiresAt:          expiresAt,
		ClientID:           flow.ClientID,
		TokenEndpoint:      flow.TokenEndpoint,
		RevocationEndpoint: flow.RevocationEndpoint,
		ConnectedAt:        types.NowISO(),
	}

	c.mu.Lock()
	c.mcpSessionID = ""
	c.mu.Unlock()

	if err := c.saveStored(stored); err != nil {
		return types.StoredT3OAuth{}, 0, err
	}

	if err := c.InitializeSession(ctx); err != nil {
		return stored, 0, err
	}

	return stored, c.GetStatus().ToolCount, nil
}

// Disconnect performs best-effort token revocation and removes persisted OAuth state.
func (c *MCPClient) Disconnect(ctx context.Context) error {
	if ctx == nil {
		ctx = context.Background()
	}
	c.mu.RLock()
	var revocURL, accessToken, clientID string
	if c.stored != nil {
		if c.stored.RevocationEndpoint != nil {
			revocURL = strings.TrimSpace(*c.stored.RevocationEndpoint)
		}
		accessToken = c.stored.AccessToken
		clientID = c.stored.ClientID
	}
	c.mu.RUnlock()

	if revocURL != "" && accessToken != "" {
		revCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
		form := url.Values{}
		form.Set("token", accessToken)
		form.Set("client_id", clientID)
		if req, err := http.NewRequestWithContext(revCtx, http.MethodPost, revocURL, strings.NewReader(form.Encode())); err == nil {
			req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			if resp, err := c.client().Do(req); err == nil {
				_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
				_ = resp.Body.Close()
			}
		}
		cancel()
	}

	c.mu.Lock()
	c.stored = nil
	c.mcpSessionID = ""
	c.serverName = nil
	c.toolNames = []string{}
	c.lastError = nil
	c.mu.Unlock()

	if c.oauthStatePath != "" {
		if err := os.Remove(c.oauthStatePath); err != nil && !errors.Is(err, os.ErrNotExist) {
			// Best-effort cleanup
		}
	}
	if c.store != nil {
		_ = c.store.DeleteOAuthState(oauthStateDBKey)
	}
	return nil
}

func (c *MCPClient) nextRPCID() int64 {
	c.mu.Lock()
	id := c.rpcCounter
	c.rpcCounter++
	c.mu.Unlock()
	return id
}

func (c *MCPClient) postJSONRPC(
	ctx context.Context,
	payload map[string]any,
	timeout time.Duration,
	includeSession bool,
) (string, *jsonRPCResponse, int, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if timeout <= 0 {
		timeout = defaultMCPCallTimeout
	}

	c.mu.RLock()
	stored := c.stored
	sessionID := c.mcpSessionID
	c.mu.RUnlock()

	if stored == nil || stored.AccessToken == "" {
		return "", nil, 0, errors.New("T3 Code MCP is not authenticated.")
	}

	bodyBytes, err := json.Marshal(payload)
	if err != nil {
		return sessionID, nil, 0, fmt.Errorf("marshal JSON-RPC payload: %w", err)
	}

	reqCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	req, err := http.NewRequestWithContext(reqCtx, http.MethodPost, stored.MCPURL, bytes.NewReader(bodyBytes))
	if err != nil {
		return sessionID, nil, 0, fmt.Errorf("build MCP HTTP request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	req.Header.Set("Authorization", "Bearer "+stored.AccessToken)
	if includeSession && sessionID != "" {
		req.Header.Set("Mcp-Session-Id", sessionID)
	}

	resp, err := c.client().Do(req)
	if err != nil {
		return sessionID, nil, 0, err
	}
	respBody, readErr := io.ReadAll(io.LimitReader(resp.Body, maxHTTPResponseBytes))
	_ = resp.Body.Close()
	if readErr != nil {
		return sessionID, nil, resp.StatusCode, readErr
	}

	newSessionID := strings.TrimSpace(resp.Header.Get("Mcp-Session-Id"))
	if newSessionID == "" && includeSession {
		newSessionID = sessionID
	}

	if resp.StatusCode == http.StatusAccepted || resp.StatusCode == http.StatusNoContent {
		return newSessionID, nil, resp.StatusCode, nil
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return newSessionID, nil, resp.StatusCode, &httpStatusError{
			StatusCode: resp.StatusCode,
			Message:    fmt.Sprintf("T3 MCP HTTP %d: %s", resp.StatusCode, truncateStr(string(respBody), 300)),
		}
	}

	raw := strings.TrimSpace(string(respBody))
	if raw == "" {
		return newSessionID, nil, resp.StatusCode, nil
	}

	contentType := strings.ToLower(resp.Header.Get("Content-Type"))
	if strings.Contains(contentType, "text/event-stream") {
		var reqID *int64
		if idVal, ok := payload["id"].(int64); ok {
			reqID = &idVal
		}
		matched := parseSSEJSONRPC(raw, reqID)
		return newSessionID, matched, resp.StatusCode, nil
	}

	var parsed jsonRPCResponse
	if err := json.Unmarshal([]byte(raw), &parsed); err != nil {
		return newSessionID, nil, resp.StatusCode, fmt.Errorf("parse MCP JSON-RPC response: %w", err)
	}
	return newSessionID, &parsed, resp.StatusCode, nil
}

func parseSSEJSONRPC(raw string, reqID *int64) *jsonRPCResponse {
	var messages []jsonRPCResponse
	var eventLines []string

	flush := func() {
		if len(eventLines) == 0 {
			return
		}
		joined := strings.TrimSpace(strings.Join(eventLines, "\n"))
		eventLines = eventLines[:0]
		if joined == "" || joined == "[DONE]" {
			return
		}
		var msg jsonRPCResponse
		if err := json.Unmarshal([]byte(joined), &msg); err == nil {
			messages = append(messages, msg)
			return
		}
		// Fallback for servers that emit multiple JSON data: lines without blank-line separators
		for _, part := range strings.Split(joined, "\n") {
			p := strings.TrimSpace(part)
			if p == "" || p == "[DONE]" {
				continue
			}
			var lineMsg jsonRPCResponse
			if err := json.Unmarshal([]byte(p), &lineMsg); err == nil {
				messages = append(messages, lineMsg)
			}
		}
	}

	for _, line := range strings.Split(raw, "\n") {
		line = strings.TrimRight(line, "\r")
		if line == "" {
			flush()
			continue
		}
		if strings.HasPrefix(line, "data:") {
			data := strings.TrimSpace(line[5:])
			if data != "" && data != "[DONE]" {
				eventLines = append(eventLines, data)
			}
		}
	}
	flush()

	if len(messages) == 0 {
		return nil
	}
	if reqID != nil {
		for i := range messages {
			if jsonRPCIDMatches(messages[i].ID, *reqID) {
				m := messages[i]
				return &m
			}
		}
	}
	last := messages[len(messages)-1]
	return &last
}

func jsonRPCIDMatches(rawID json.RawMessage, expected int64) bool {
	trimmed := bytes.TrimSpace(rawID)
	if len(trimmed) == 0 {
		return false
	}
	if i, err := strconv.ParseInt(string(trimmed), 10, 64); err == nil {
		return i == expected
	}
	var s string
	if err := json.Unmarshal(trimmed, &s); err == nil {
		return s == strconv.FormatInt(expected, 10)
	}
	return false
}

const tokenRefreshLeeway = 60 * time.Second

func (c *MCPClient) canRefresh() bool {
	c.mu.RLock()
	stored := c.stored
	c.mu.RUnlock()
	return stored != nil &&
		stored.RefreshToken != nil &&
		strings.TrimSpace(*stored.RefreshToken) != "" &&
		strings.TrimSpace(stored.TokenEndpoint) != "" &&
		strings.TrimSpace(stored.ClientID) != ""
}

func (c *MCPClient) needsProactiveRefresh() bool {
	c.mu.RLock()
	stored := c.stored
	c.mu.RUnlock()
	if stored == nil || stored.RefreshToken == nil || strings.TrimSpace(*stored.RefreshToken) == "" {
		return false
	}
	if stored.ExpiresAt == nil || strings.TrimSpace(*stored.ExpiresAt) == "" {
		return false
	}
	exp, err := types.ParseISO(*stored.ExpiresAt)
	if err != nil {
		return false
	}
	return !exp.After(time.Now().Add(tokenRefreshLeeway))
}

// RefreshAccessToken exchanges a persisted OAuth 2.1 refresh_token for a fresh access_token,
// persists the updated credentials atomically, and resets the MCP session ID.
func (c *MCPClient) RefreshAccessToken(ctx context.Context) error {
	if ctx == nil {
		ctx = context.Background()
	}
	c.refreshMu.Lock()
	defer c.refreshMu.Unlock()

	c.mu.RLock()
	stored := c.stored
	c.mu.RUnlock()
	if stored == nil || stored.RefreshToken == nil || strings.TrimSpace(*stored.RefreshToken) == "" {
		return errors.New("T3 Code MCP OAuth refresh_token is not available.")
	}
	if strings.TrimSpace(stored.TokenEndpoint) == "" || strings.TrimSpace(stored.ClientID) == "" {
		return errors.New("T3 Code MCP OAuth token endpoint or client ID missing.")
	}

	form := url.Values{}
	form.Set("grant_type", "refresh_token")
	form.Set("refresh_token", strings.TrimSpace(*stored.RefreshToken))
	form.Set("client_id", stored.ClientID)
	if stored.MCPURL != "" {
		form.Set("resource", stored.MCPURL)
	}

	reqCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodPost, stored.TokenEndpoint, strings.NewReader(form.Encode()))
	if err != nil {
		return fmt.Errorf("build OAuth refresh request: %w", err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

	resp, err := c.client().Do(req)
	if err != nil {
		return fmt.Errorf("OAuth token refresh request failed: %w", err)
	}
	body, _ := io.ReadAll(io.LimitReader(resp.Body, maxHTTPResponseBytes))
	_ = resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("OAuth token refresh failed (%d): %s", resp.StatusCode, truncateStr(string(body), 200))
	}

	var tok struct {
		AccessToken  string   `json:"access_token"`
		RefreshToken *string  `json:"refresh_token"`
		TokenType    string   `json:"token_type"`
		ExpiresIn    *float64 `json:"expires_in"`
		Scope        *string  `json:"scope"`
	}
	if err := json.Unmarshal(body, &tok); err != nil {
		return fmt.Errorf("parse OAuth refresh response: %w", err)
	}
	if strings.TrimSpace(tok.AccessToken) == "" {
		return errors.New("OAuth refresh response did not include access_token.")
	}

	updated := *stored
	updated.AccessToken = tok.AccessToken
	if tok.RefreshToken != nil && strings.TrimSpace(*tok.RefreshToken) != "" {
		updated.RefreshToken = tok.RefreshToken
	}
	if strings.TrimSpace(tok.TokenType) != "" {
		updated.TokenType = strings.TrimSpace(tok.TokenType)
	}
	if tok.Scope != nil && strings.TrimSpace(*tok.Scope) != "" {
		updated.Scope = tok.Scope
	}
	if tok.ExpiresIn != nil {
		exp := types.FormatISO(time.Now().UTC().Add(time.Duration(*tok.ExpiresIn * float64(time.Second))))
		updated.ExpiresAt = &exp
	}

	if err := c.saveStored(updated); err != nil {
		return err
	}
	c.mu.Lock()
	c.mcpSessionID = ""
	c.lastError = nil
	c.mu.Unlock()
	return nil
}

func (c *MCPClient) ensureFreshToken(ctx context.Context) error {
	if c.needsProactiveRefresh() {
		if err := c.RefreshAccessToken(ctx); err != nil {
			// If current access token is still unexpired, allow the call to proceed.
			if !c.IsConnected() {
				return err
			}
		}
	}
	return nil
}

// InitializeSession performs MCP initialize -> notifications/initialized -> tools/list.
func (c *MCPClient) InitializeSession(ctx context.Context) error {
	c.initMu.Lock()
	defer c.initMu.Unlock()
	return c.initializeSessionLocked(ctx)
}

func (c *MCPClient) initializeSessionLocked(ctx context.Context) error {
	if err := c.ensureFreshToken(ctx); err != nil {
		return err
	}
	if !c.IsConnected() {
		return errors.New("T3 Code MCP OAuth token missing or expired.")
	}

	fail := func(err error) error {
		msg := err.Error()
		c.mu.Lock()
		c.lastError = &msg
		c.mu.Unlock()
		return err
	}

	sessionID, initResp, _, err := c.postJSONRPC(
		ctx,
		map[string]any{
			"jsonrpc": "2.0",
			"id":      c.nextRPCID(),
			"method":  "initialize",
			"params": map[string]any{
				"protocolVersion": mcpProtocolVersion,
				"capabilities":    map[string]any{},
				"clientInfo": map[string]any{
					"name":    mcpClientName,
					"version": mcpClientVersion,
				},
			},
		},
		15*time.Second,
		false,
	)
	if err != nil {
		return fail(err)
	}
	if initResp != nil && initResp.Error != nil {
		return fail(fmt.Errorf("MCP initialize error (%d): %s", initResp.Error.Code, initResp.Error.Message))
	}

	serverName := "T3 Code MCP"
	if initResp != nil && len(initResp.Result) > 0 {
		var res struct {
			ServerInfo *struct {
				Name    string `json:"name"`
				Version string `json:"version"`
			} `json:"serverInfo"`
		}
		if err := json.Unmarshal(initResp.Result, &res); err == nil && res.ServerInfo != nil && res.ServerInfo.Name != "" {
			if res.ServerInfo.Version != "" {
				serverName = res.ServerInfo.Name + " " + res.ServerInfo.Version
			} else {
				serverName = res.ServerInfo.Name
			}
		}
	}

	c.mu.Lock()
	c.mcpSessionID = sessionID
	c.serverName = &serverName
	c.mu.Unlock()

	// Send initialized notification (best effort)
	_, _, _, _ = c.postJSONRPC(
		ctx,
		map[string]any{
			"jsonrpc": "2.0",
			"method":  "notifications/initialized",
			"params":  map[string]any{},
		},
		5*time.Second,
		true,
	)

	_, listResp, _, err := c.postJSONRPC(
		ctx,
		map[string]any{
			"jsonrpc": "2.0",
			"id":      c.nextRPCID(),
			"method":  "tools/list",
			"params":  map[string]any{},
		},
		15*time.Second,
		true,
	)
	if err != nil {
		return fail(err)
	}
	if listResp != nil && listResp.Error != nil {
		return fail(fmt.Errorf("MCP tools/list error (%d): %s", listResp.Error.Code, listResp.Error.Message))
	}

	tools := []string{}
	if listResp != nil && len(listResp.Result) > 0 {
		var listResult struct {
			Tools []struct {
				Name string `json:"name"`
			} `json:"tools"`
		}
		if err := json.Unmarshal(listResp.Result, &listResult); err == nil {
			for _, t := range listResult.Tools {
				if t.Name != "" {
					tools = append(tools, t.Name)
				}
			}
		}
	}

	c.mu.Lock()
	c.toolNames = tools
	c.lastError = nil
	c.mu.Unlock()
	return nil
}

// CallToolJSON invokes a T3 Code MCP tool and returns the raw JSON payload
// (preferring structuredContent, else parsing joined text content as JSON, else `{"text": ...}`).
// Automatically retries ONCE on HTTP 400/404 by clearing the session ID and re-initializing.
func (c *MCPClient) CallToolJSON(
	ctx context.Context,
	name string,
	args map[string]any,
	timeout time.Duration,
) (json.RawMessage, error) {
	if err := c.ensureFreshToken(ctx); err != nil {
		return nil, err
	}
	if !c.IsConnected() {
		return nil, errors.New("T3 Code MCP is not connected. Complete OAuth in Connect & API.")
	}
	if args == nil {
		args = map[string]any{}
	}
	if timeout <= 0 {
		timeout = defaultMCPCallTimeout
	}

	c.mu.RLock()
	needsInit := c.mcpSessionID == "" && len(c.toolNames) == 0
	c.mu.RUnlock()
	if needsInit {
		c.initMu.Lock()
		c.mu.RLock()
		stillNeedsInit := c.mcpSessionID == "" && len(c.toolNames) == 0
		c.mu.RUnlock()
		if stillNeedsInit {
			err := c.initializeSessionLocked(ctx)
			c.initMu.Unlock()
			if err != nil {
				return nil, err
			}
		} else {
			c.initMu.Unlock()
		}
	}

	execute := func() (json.RawMessage, string, error) {
		c.mu.RLock()
		usedSessionID := c.mcpSessionID
		c.mu.RUnlock()

		_, resp, _, err := c.postJSONRPC(
			ctx,
			map[string]any{
				"jsonrpc": "2.0",
				"id":      c.nextRPCID(),
				"method":  "tools/call",
				"params": map[string]any{
					"name":      name,
					"arguments": args,
				},
			},
			timeout,
			true,
		)
		if err != nil {
			return nil, usedSessionID, err
		}
		if resp == nil {
			return nil, usedSessionID, fmt.Errorf("Empty MCP response from tool %q", name)
		}
		if resp.Error != nil {
			return nil, usedSessionID, fmt.Errorf("MCP error (%d): %s", resp.Error.Code, resp.Error.Message)
		}

		var toolRes struct {
			Content []struct {
				Type string `json:"type"`
				Text string `json:"text"`
			} `json:"content"`
			StructuredContent json.RawMessage `json:"structuredContent"`
			IsError           bool            `json:"isError"`
		}
		if len(resp.Result) > 0 {
			if err := json.Unmarshal(resp.Result, &toolRes); err != nil {
				return nil, usedSessionID, fmt.Errorf("parse MCP tool %q result: %w", name, err)
			}
		}

		textParts := make([]string, 0, len(toolRes.Content))
		for _, item := range toolRes.Content {
			if item.Type == "text" {
				textParts = append(textParts, item.Text)
			}
		}
		combinedText := strings.TrimSpace(strings.Join(textParts, "\n"))

		if toolRes.IsError {
			if combinedText != "" {
				return nil, usedSessionID, errors.New(combinedText)
			}
			return nil, usedSessionID, fmt.Errorf("Tool %q reported an error.", name)
		}

		trimmedStructured := bytes.TrimSpace(toolRes.StructuredContent)
		if len(trimmedStructured) > 0 && !bytes.Equal(trimmedStructured, []byte("null")) {
			return trimmedStructured, usedSessionID, nil
		}

		if combinedText == "" {
			return json.RawMessage(`{}`), usedSessionID, nil
		}
		if json.Valid([]byte(combinedText)) {
			return json.RawMessage(combinedText), usedSessionID, nil
		}
		wrapped, _ := json.Marshal(map[string]any{"text": combinedText})
		return json.RawMessage(wrapped), usedSessionID, nil
	}

	raw, usedSessionID, err := execute()
	if err == nil {
		c.mu.Lock()
		c.lastError = nil
		c.mu.Unlock()
		return raw, nil
	}

	var statusErr *httpStatusError
	if errors.As(err, &statusErr) && statusErr.StatusCode == http.StatusUnauthorized && c.canRefresh() {
		if refreshErr := c.RefreshAccessToken(ctx); refreshErr == nil {
			c.initMu.Lock()
			reinitErr := c.initializeSessionLocked(ctx)
			c.initMu.Unlock()
			if reinitErr == nil {
				retryRaw, _, retryErr := execute()
				if retryErr == nil {
					c.mu.Lock()
					c.lastError = nil
					c.mu.Unlock()
					return retryRaw, nil
				}
				err = retryErr
			}
		}
	}

	if errors.As(err, &statusErr) && (statusErr.StatusCode == http.StatusBadRequest || statusErr.StatusCode == http.StatusNotFound) {
		c.initMu.Lock()
		c.mu.RLock()
		currentSession := c.mcpSessionID
		c.mu.RUnlock()
		if currentSession == usedSessionID {
			c.mu.Lock()
			c.mcpSessionID = ""
			c.mu.Unlock()
			reinitErr := c.initializeSessionLocked(ctx)
			c.initMu.Unlock()
			if reinitErr != nil {
				return nil, reinitErr
			}
		} else {
			c.initMu.Unlock()
		}

		retryRaw, _, retryErr := execute()
		if retryErr == nil {
			c.mu.Lock()
			c.lastError = nil
			c.mu.Unlock()
			return retryRaw, nil
		}
		msg := retryErr.Error()
		c.mu.Lock()
		c.lastError = &msg
		c.mu.Unlock()
		return nil, retryErr
	}

	msg := err.Error()
	c.mu.Lock()
	c.lastError = &msg
	c.mu.Unlock()
	return nil, err
}

// CallTool invokes a T3 Code MCP tool and decodes the response into a map[string]any.
func (c *MCPClient) CallTool(ctx context.Context, name string, args map[string]any, timeout time.Duration) (map[string]any, error) {
	raw, err := c.CallToolJSON(ctx, name, args, timeout)
	if err != nil {
		return nil, err
	}
	var out map[string]any
	if err := json.Unmarshal(raw, &out); err == nil {
		if out == nil {
			out = map[string]any{}
		}
		return out, nil
	}
	var generic any
	if err := json.Unmarshal(raw, &generic); err != nil {
		return map[string]any{"text": string(raw)}, nil
	}
	return map[string]any{"result": generic}, nil
}

// CallToolInto invokes a T3 Code MCP tool and unmarshals the JSON result into dst.
func (c *MCPClient) CallToolInto(ctx context.Context, name string, args map[string]any, timeout time.Duration, dst any) error {
	raw, err := c.CallToolJSON(ctx, name, args, timeout)
	if err != nil {
		return err
	}
	if dst == nil {
		return nil
	}
	return json.Unmarshal(raw, dst)
}
