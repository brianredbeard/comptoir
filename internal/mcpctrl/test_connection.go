package mcpctrl

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// TestConnectionResult is returned by the test connection endpoint
type TestConnectionResult struct {
	Connected  bool                `json:"connected"`
	ServerName string              `json:"server_name"`
	ToolCount  int                 `json:"tool_count"`
	Tools      []DiscoveredMCPTool `json:"tools"`
}

// DiscoveredMCPTool is a tool found during connection test
type DiscoveredMCPTool struct {
	Name        string `json:"name"`
	Description string `json:"description"`
}

// jsonRPCRequest is a minimal JSON-RPC 2.0 request
type jsonRPCRequest struct {
	JSONRPC string      `json:"jsonrpc"`
	ID      *int        `json:"id,omitempty"` // nil = notification (no id field in JSON)
	Method  string      `json:"method"`
	Params  interface{} `json:"params,omitempty"`
}

func intPtr(i int) *int { return &i }

// jsonRPCResponse is a minimal JSON-RPC 2.0 response
type jsonRPCResponse struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      int             `json:"id"`
	Result  json.RawMessage `json:"result,omitempty"`
	Error   *struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
	} `json:"error,omitempty"`
}

// TestMCPConnection tests connectivity to an MCP server
func TestMCPConnection(ctx context.Context, endpointURL, transport string, allowedHosts []string) (*TestConnectionResult, error) {
	// SSRF check
	parsed, err := url.Parse(endpointURL)
	if err != nil {
		return nil, fmt.Errorf("invalid endpoint URL: %w", err)
	}
	if err := validateEndpoint(parsed, allowedHosts); err != nil {
		return nil, fmt.Errorf("SSRF blocked: %w", err)
	}

	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()

	// All outbound calls use a client whose dialer re-validates and pins the
	// resolved IP, so a rebinding host cannot flip to an internal address after
	// the pre-flight check above.
	client := NewSafeHTTPClient(15*time.Second, allowedHosts)

	switch transport {
	case "sse":
		return testSSEConnection(ctx, endpointURL, client)
	case "streamable_http":
		return testStreamableHTTPConnection(ctx, endpointURL, client)
	default:
		return testStreamableHTTPConnection(ctx, endpointURL, client)
	}
}

// testSSEConnection tests an SSE-transport MCP server
// SSE transport: responses come via the SSE stream, not in POST response bodies.
// Flow: GET /sse → read endpoint event → POST JSON-RPC → read response from SSE stream
func testSSEConnection(ctx context.Context, endpointURL string, client *http.Client) (*TestConnectionResult, error) {
	// Step 1: Connect to SSE endpoint
	sseURL := endpointURL
	if !strings.HasSuffix(sseURL, "/sse") {
		sseURL = strings.TrimRight(sseURL, "/") + "/sse"
	}

	req, err := http.NewRequestWithContext(ctx, "GET", sseURL, nil)
	if err != nil {
		return nil, fmt.Errorf("create SSE request: %w", err)
	}
	req.Header.Set("Accept", "text/event-stream")

	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("SSE connect failed: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("SSE endpoint returned %d", resp.StatusCode)
	}

	scanner := bufio.NewScanner(resp.Body)

	// Read the endpoint event to get session URL
	sessionURL, err := readSSEEndpointEvent(scanner, endpointURL)
	if err != nil {
		return nil, fmt.Errorf("parse SSE endpoint event: %w", err)
	}

	// Step 2: POST initialize request (response comes via SSE stream)
	fireJSONRPC(ctx, sessionURL, jsonRPCRequest{
		JSONRPC: "2.0",
		ID:      intPtr(1),
		Method:  "initialize",
		Params: map[string]interface{}{
			"protocolVersion": "2024-11-05",
			"capabilities":    map[string]interface{}{},
			"clientInfo": map[string]string{
				"name":    "chatplatform",
				"version": "1.0.0",
			},
		},
	}, client)

	// Read initialize response from SSE stream
	initResp, err := readSSEMessage(scanner)
	if err != nil {
		return nil, fmt.Errorf("initialize response: %w", err)
	}

	serverName := extractServerName(initResp)

	// Step 3: Send initialized notification
	fireJSONRPC(ctx, sessionURL, jsonRPCRequest{
		JSONRPC: "2.0",
		Method:  "notifications/initialized",
	}, client)

	// Step 4: POST tools/list
	fireJSONRPC(ctx, sessionURL, jsonRPCRequest{
		JSONRPC: "2.0",
		ID:      intPtr(2),
		Method:  "tools/list",
	}, client)

	// Read tools/list response from SSE stream
	toolsResp, err := readSSEMessage(scanner)
	if err != nil {
		return &TestConnectionResult{
			Connected:  true,
			ServerName: serverName,
			ToolCount:  0,
		}, nil
	}

	tools := extractTools(toolsResp)

	return &TestConnectionResult{
		Connected:  true,
		ServerName: serverName,
		ToolCount:  len(tools),
		Tools:      tools,
	}, nil
}

// testStreamableHTTPConnection tests a Streamable HTTP transport MCP server
func testStreamableHTTPConnection(ctx context.Context, endpointURL string, client *http.Client) (*TestConnectionResult, error) {
	// Streamable HTTP uses POST directly to the endpoint URL
	initResp, err := sendJSONRPC(ctx, endpointURL, jsonRPCRequest{
		JSONRPC: "2.0",
		ID:      intPtr(1),
		Method:  "initialize",
		Params: map[string]interface{}{
			"protocolVersion": "2024-11-05",
			"capabilities":    map[string]interface{}{},
			"clientInfo": map[string]string{
				"name":    "chatplatform",
				"version": "1.0.0",
			},
		},
	}, client)
	if err != nil {
		return nil, fmt.Errorf("initialize failed: %w", err)
	}

	serverName := extractServerName(initResp)

	// Send initialized notification
	sendJSONRPCNotification(ctx, endpointURL, "notifications/initialized", client)

	// List tools
	toolsResp, err := sendJSONRPC(ctx, endpointURL, jsonRPCRequest{
		JSONRPC: "2.0",
		ID:      intPtr(2),
		Method:  "tools/list",
	}, client)
	if err != nil {
		return &TestConnectionResult{
			Connected:  true,
			ServerName: serverName,
			ToolCount:  0,
		}, nil
	}

	tools := extractTools(toolsResp)

	return &TestConnectionResult{
		Connected:  true,
		ServerName: serverName,
		ToolCount:  len(tools),
		Tools:      tools,
	}, nil
}

// readSSEEndpointEvent reads the SSE stream until it finds the endpoint event
func readSSEEndpointEvent(scanner *bufio.Scanner, baseURL string) (string, error) {
	var eventType string

	for scanner.Scan() {
		line := scanner.Text()

		if strings.HasPrefix(line, "event: ") {
			eventType = strings.TrimPrefix(line, "event: ")
		} else if strings.HasPrefix(line, "data: ") && eventType == "endpoint" {
			data := strings.TrimPrefix(line, "data: ")
			parsed, err := url.Parse(baseURL)
			if err != nil {
				return "", err
			}
			sessionURL := fmt.Sprintf("%s://%s%s", parsed.Scheme, parsed.Host, data)
			return sessionURL, nil
		}
	}

	return "", fmt.Errorf("no endpoint event received from SSE stream")
}

// readSSEMessage reads the next message event from the SSE stream and parses as JSON-RPC
func readSSEMessage(scanner *bufio.Scanner) (*jsonRPCResponse, error) {
	var eventType string

	for scanner.Scan() {
		line := scanner.Text()

		if strings.HasPrefix(line, "event: ") {
			eventType = strings.TrimPrefix(line, "event: ")
		} else if strings.HasPrefix(line, "data: ") && eventType == "message" {
			data := strings.TrimPrefix(line, "data: ")
			var resp jsonRPCResponse
			if err := json.Unmarshal([]byte(data), &resp); err != nil {
				return nil, fmt.Errorf("parse SSE message: %w", err)
			}
			if resp.Error != nil {
				return nil, fmt.Errorf("JSON-RPC error %d: %s", resp.Error.Code, resp.Error.Message)
			}
			return &resp, nil
		}
	}

	return nil, fmt.Errorf("no message event received from SSE stream")
}

// fireJSONRPC sends a JSON-RPC request without reading the response (for SSE transport)
func fireJSONRPC(ctx context.Context, targetURL string, rpcReq jsonRPCRequest, client *http.Client) {
	body, err := json.Marshal(rpcReq)
	if err != nil {
		return
	}

	req, err := http.NewRequestWithContext(ctx, "POST", targetURL, bytes.NewReader(body))
	if err != nil {
		return
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := client.Do(req)
	if err != nil {
		return
	}
	io.Copy(io.Discard, resp.Body)
	resp.Body.Close()
}

// sendJSONRPC sends a JSON-RPC request and returns the response
func sendJSONRPC(ctx context.Context, url string, rpcReq jsonRPCRequest, client *http.Client) (*jsonRPCResponse, error) {
	body, err := json.Marshal(rpcReq)
	if err != nil {
		return nil, err
	}

	req, err := http.NewRequestWithContext(ctx, "POST", url, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")

	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	respBody, err := io.ReadAll(io.LimitReader(resp.Body, 1*1024*1024))
	if err != nil {
		return nil, err
	}

	var rpcResp jsonRPCResponse
	if err := json.Unmarshal(respBody, &rpcResp); err != nil {
		return nil, fmt.Errorf("invalid JSON-RPC response: %w", err)
	}

	if rpcResp.Error != nil {
		return nil, fmt.Errorf("JSON-RPC error %d: %s", rpcResp.Error.Code, rpcResp.Error.Message)
	}

	return &rpcResp, nil
}

// sendJSONRPCNotification sends a JSON-RPC notification (no response expected)
func sendJSONRPCNotification(ctx context.Context, targetURL, method string, client *http.Client) {
	body, _ := json.Marshal(map[string]interface{}{
		"jsonrpc": "2.0",
		"method":  method,
	})

	req, err := http.NewRequestWithContext(ctx, "POST", targetURL, bytes.NewReader(body))
	if err != nil {
		return
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := client.Do(req)
	if err != nil {
		return
	}
	resp.Body.Close()
}

// extractServerName pulls the server name from an initialize response
func extractServerName(resp *jsonRPCResponse) string {
	if resp == nil || resp.Result == nil {
		return ""
	}
	var result struct {
		ServerInfo struct {
			Name string `json:"name"`
		} `json:"serverInfo"`
	}
	if err := json.Unmarshal(resp.Result, &result); err != nil {
		return ""
	}
	return result.ServerInfo.Name
}

// extractTools pulls tool list from a tools/list response
func extractTools(resp *jsonRPCResponse) []DiscoveredMCPTool {
	if resp == nil || resp.Result == nil {
		return nil
	}
	var result struct {
		Tools []struct {
			Name        string `json:"name"`
			Description string `json:"description"`
		} `json:"tools"`
	}
	if err := json.Unmarshal(resp.Result, &result); err != nil {
		return nil
	}

	var tools []DiscoveredMCPTool
	for _, t := range result.Tools {
		tools = append(tools, DiscoveredMCPTool{
			Name:        t.Name,
			Description: t.Description,
		})
	}
	return tools
}
