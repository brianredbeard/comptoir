package main

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// APIClient wraps HTTP calls to the Go API
type APIClient struct {
	baseURL    string
	httpClient *http.Client
	token      string
}

// NewAPIClient creates an API client with stored auth
func NewAPIClient() (*APIClient, error) {
	tokens, err := LoadTokens()
	if err != nil {
		return nil, fmt.Errorf("not logged in — run 'chatui login' first")
	}

	if time.Now().After(tokens.ExpiresAt) {
		return nil, fmt.Errorf("token expired — run 'chatui login' to re-authenticate")
	}

	return &APIClient{
		baseURL:    tokens.ServerURL,
		httpClient: &http.Client{Timeout: 30 * time.Second},
		token:      tokens.AccessToken,
	}, nil
}

func (c *APIClient) do(method, path string, body interface{}) (*http.Response, error) {
	var bodyReader io.Reader
	if body != nil {
		data, err := json.Marshal(body)
		if err != nil {
			return nil, err
		}
		bodyReader = strings.NewReader(string(data))
	}

	req, err := http.NewRequest(method, c.baseURL+"/api/v1"+path, bodyReader)
	if err != nil {
		return nil, err
	}

	req.Header.Set("Authorization", "Bearer "+c.token)
	req.Header.Set("Content-Type", "application/json")

	return c.httpClient.Do(req)
}

func (c *APIClient) doJSON(method, path string, body interface{}, result interface{}) error {
	resp, err := c.do(method, path, body)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode >= 400 {
		data, _ := io.ReadAll(resp.Body)
		return fmt.Errorf("API error %d: %s", resp.StatusCode, string(data))
	}

	if result != nil {
		return json.NewDecoder(resp.Body).Decode(result)
	}
	return nil
}
