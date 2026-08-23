//go:build e2e

package e2e

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"
)

type testClient struct {
	baseURL    string
	httpClient *http.Client
	token      string
}

func newTestClient(baseURL string) *testClient {
	return &testClient{
		baseURL:    baseURL,
		httpClient: &http.Client{Timeout: 30 * time.Second},
	}
}

// authenticate gets a token via Keycloak password grant
func (c *testClient) authenticate(keycloakURL, username, password string) error {
	tokenURL := fmt.Sprintf("%s/realms/chatplatform/protocol/openid-connect/token", keycloakURL)

	params := url.Values{
		"grant_type":    {"password"},
		"client_id":     {"chatplatform-app"},
		"client_secret": {"dev-client-secret"},
		"username":      {username},
		"password":      {password},
		// openid scope is required for the /userinfo endpoint the server calls
		// during bearer validation.
		"scope": {"openid"},
	}

	resp, err := c.httpClient.PostForm(tokenURL, params)
	if err != nil {
		return fmt.Errorf("token request failed: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		return fmt.Errorf("token request failed with %d: %s", resp.StatusCode, string(body))
	}

	var tokenResp struct {
		AccessToken string `json:"access_token"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&tokenResp); err != nil {
		return err
	}

	c.token = tokenResp.AccessToken
	return nil
}

func (c *testClient) doJSON(method, path string, body interface{}, result interface{}) (*http.Response, error) {
	var bodyReader io.Reader
	if body != nil {
		data, _ := json.Marshal(body)
		bodyReader = strings.NewReader(string(data))
	}

	req, err := http.NewRequest(method, c.baseURL+path, bodyReader)
	if err != nil {
		return nil, err
	}

	req.Header.Set("Authorization", "Bearer "+c.token)
	req.Header.Set("Content-Type", "application/json")

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, err
	}

	if result != nil && resp.StatusCode < 400 {
		defer resp.Body.Close()
		if err := json.NewDecoder(resp.Body).Decode(result); err != nil {
			return resp, err
		}
	}

	return resp, nil
}

func envOrDefault(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}
