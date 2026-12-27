package cli

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// StdioMCPOptions configures the stdio JSON-RPC 2.0 MCP bridge.
type StdioMCPOptions struct {
	FactoryURL string
	Token      string
	Timeout    time.Duration
	HTTPClient *http.Client
}

type jsonRPCErrorBody struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

type jsonRPCErrorEnvelope struct {
	JSONRPC string           `json:"jsonrpc"`
	ID      json.RawMessage  `json:"id"`
	Error   jsonRPCErrorBody `json:"error"`
}

// RunStdioMCPBridge reads line-delimited JSON-RPC 2.0 requests from stdin,
// forwards them via HTTP POST to `${FactoryURL}/mcp`, and writes JSON-RPC
// responses (unwrapping SSE data: frames when returned) to stdout.
func RunStdioMCPBridge(ctx context.Context, opts StdioMCPOptions, stdin io.Reader, stdout io.Writer) error {
	if ctx == nil {
		ctx = context.Background()
	}
	if stdin == nil {
		stdin = strings.NewReader("")
	}
	if stdout == nil {
		stdout = io.Discard
	}

	factoryURL := strings.TrimRight(opts.FactoryURL, "/")
	if factoryURL == "" {
		factoryURL = defaultFactoryURL
	}
	endpoint := factoryURL + "/mcp"

	timeout := opts.Timeout
	if timeout <= 0 {
		timeout = defaultMCPTimeout
	}

	httpClient := opts.HTTPClient
	if httpClient == nil {
		httpClient = &http.Client{Timeout: timeout}
	}

	writeError := func(id json.RawMessage, code int, message string) {
		if len(id) == 0 {
			id = json.RawMessage("null")
		}
		payload, err := marshalNoEscape(jsonRPCErrorEnvelope{
			JSONRPC: "2.0",
			ID:      id,
			Error: jsonRPCErrorBody{
				Code:    code,
				Message: message,
			},
		})
		if err != nil {
			return
		}
		_, _ = stdout.Write(append(payload, '\n'))
	}

	reader := bufio.NewReader(stdin)
	for {
		if err := ctx.Err(); err != nil {
			return nil
		}

		line, readErr := reader.ReadString('\n')
		if readErr != nil && !errors.Is(readErr, io.EOF) {
			return readErr
		}

		trimmed := strings.TrimSpace(line)
		if trimmed != "" {
			if err := handleStdioMCPLine(ctx, httpClient, endpoint, opts.Token, timeout, trimmed, stdout, writeError); err != nil {
				if errors.Is(err, context.Canceled) && ctx.Err() != nil {
					return nil
				}
			}
		}

		if errors.Is(readErr, io.EOF) {
			return nil
		}
	}
}

func handleStdioMCPLine(
	ctx context.Context,
	httpClient *http.Client,
	endpoint string,
	token string,
	timeout time.Duration,
	trimmed string,
	stdout io.Writer,
	writeError func(id json.RawMessage, code int, message string),
) error {
	rawBytes := []byte(trimmed)
	if !json.Valid(rawBytes) {
		writeError(json.RawMessage("null"), -32700, "Parse error")
		return nil
	}

	var obj map[string]json.RawMessage
	isNotification := true
	var reqID json.RawMessage
	if err := json.Unmarshal(rawBytes, &obj); err == nil && obj != nil {
		if idRaw, hasID := obj["id"]; hasID {
			isNotification = false
			reqID = idRaw
		}
	}

	reqCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	req, err := http.NewRequestWithContext(reqCtx, http.MethodPost, endpoint, bytes.NewReader(rawBytes))
	if err != nil {
		if !isNotification {
			writeError(reqID, -32002, fmt.Sprintf("Failed to reach Factory at %s: %s", endpoint, err.Error()))
		}
		return nil
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}

	resp, err := httpClient.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if !isNotification {
			writeError(reqID, -32002, fmt.Sprintf("Failed to reach Factory at %s: %s", endpoint, err.Error()))
		}
		return nil
	}
	defer resp.Body.Close()

	if isNotification {
		_, _ = io.Copy(io.Discard, resp.Body)
		return nil
	}

	bodyBytes, err := io.ReadAll(resp.Body)
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		writeError(reqID, -32002, fmt.Sprintf("Failed to reach Factory at %s: %s", endpoint, err.Error()))
		return nil
	}
	bodyText := string(bodyBytes)

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		writeError(
			reqID,
			-32001,
			fmt.Sprintf("Factory HTTP %d: %s", resp.StatusCode, truncateRunes(bodyText, maxErrorBodyLength)),
		)
		return nil
	}

	trimmedBody := strings.TrimSpace(bodyText)
	if trimmedBody == "" {
		return nil
	}

	contentType := strings.ToLower(resp.Header.Get("Content-Type"))
	if strings.Contains(contentType, "text/event-stream") {
		for _, sseLine := range strings.Split(bodyText, "\n") {
			sseLine = strings.TrimSuffix(sseLine, "\r")
			if strings.HasPrefix(sseLine, "data:") {
				payload := strings.TrimSpace(sseLine[len("data:"):])
				if payload != "" && payload != "[DONE]" {
					_, _ = io.WriteString(stdout, payload+"\n")
				}
			}
		}
		return nil
	}

	_, _ = io.WriteString(stdout, trimmedBody+"\n")
	return nil
}
