package main

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"os/exec"
	"runtime"
	"strings"
	"time"

	"github.com/spf13/cobra"
)

func loginCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "login",
		Short: "Authenticate with the Chat Platform",
		Long:  "Opens a browser for Keycloak OIDC login using authorization code flow with PKCE.",
		RunE:  runLogin,
	}
}

func runLogin(cmd *cobra.Command, args []string) error {
	// Discover OIDC endpoints
	discoveryURL := serverURL + "/api/v1/auth/login"

	// Get the Keycloak auth URL by following the redirect
	client := &http.Client{
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}

	resp, err := client.Get(discoveryURL)
	if err != nil {
		return fmt.Errorf("failed to reach server: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusFound {
		return fmt.Errorf("unexpected response from login endpoint: %d", resp.StatusCode)
	}

	authURL := resp.Header.Get("Location")
	if authURL == "" {
		return fmt.Errorf("no redirect URL from login endpoint")
	}

	// Parse the auth URL to extract Keycloak token endpoint
	parsedAuth, err := url.Parse(authURL)
	if err != nil {
		return fmt.Errorf("invalid auth URL: %w", err)
	}

	// Build token endpoint from auth endpoint
	tokenEndpoint := fmt.Sprintf("%s://%s%s",
		parsedAuth.Scheme, parsedAuth.Host,
		strings.Replace(parsedAuth.Path, "/auth", "/token", 1))

	// Generate PKCE verifier + challenge
	verifier, challenge, err := generatePKCE()
	if err != nil {
		return fmt.Errorf("PKCE generation failed: %w", err)
	}

	// Start local callback server
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return fmt.Errorf("failed to start callback server: %w", err)
	}
	callbackPort := listener.Addr().(*net.TCPAddr).Port
	redirectURI := fmt.Sprintf("http://127.0.0.1:%d/callback", callbackPort)

	// Build the auth URL with PKCE
	params := parsedAuth.Query()
	params.Set("redirect_uri", redirectURI)
	params.Set("code_challenge", challenge)
	params.Set("code_challenge_method", "S256")
	parsedAuth.RawQuery = params.Encode()

	fmt.Printf("Opening browser for authentication...\n")
	fmt.Printf("If the browser doesn't open, visit:\n%s\n\n", parsedAuth.String())

	// Open browser
	openBrowser(parsedAuth.String())

	// Wait for callback
	codeCh := make(chan string, 1)
	errCh := make(chan error, 1)

	mux := http.NewServeMux()
	mux.HandleFunc("/callback", func(w http.ResponseWriter, r *http.Request) {
		code := r.URL.Query().Get("code")
		if code == "" {
			errMsg := r.URL.Query().Get("error_description")
			if errMsg == "" {
				errMsg = r.URL.Query().Get("error")
			}
			fmt.Fprintf(w, "<html><body><h1>Authentication Failed</h1><p>%s</p></body></html>", errMsg)
			errCh <- fmt.Errorf("auth failed: %s", errMsg)
			return
		}

		fmt.Fprintf(w, "<html><body><h1>Authentication Successful</h1><p>You can close this window.</p></body></html>")
		codeCh <- code
	})

	srv := &http.Server{Handler: mux}
	go srv.Serve(listener)

	// Wait for code or timeout
	var code string
	select {
	case code = <-codeCh:
	case err := <-errCh:
		srv.Shutdown(context.Background())
		return err
	case <-time.After(2 * time.Minute):
		srv.Shutdown(context.Background())
		return fmt.Errorf("authentication timed out")
	}

	srv.Shutdown(context.Background())

	// Exchange code for tokens
	clientID := params.Get("client_id")
	tokenParams := url.Values{
		"grant_type":    {"authorization_code"},
		"code":          {code},
		"redirect_uri":  {redirectURI},
		"client_id":     {clientID},
		"code_verifier": {verifier},
	}

	tokenResp, err := http.PostForm(tokenEndpoint, tokenParams)
	if err != nil {
		return fmt.Errorf("token exchange failed: %w", err)
	}
	defer tokenResp.Body.Close()

	var tokenBody struct {
		AccessToken  string `json:"access_token"`
		RefreshToken string `json:"refresh_token"`
		ExpiresIn    int    `json:"expires_in"`
	}
	if err := json.NewDecoder(tokenResp.Body).Decode(&tokenBody); err != nil {
		return fmt.Errorf("failed to parse token response: %w", err)
	}

	if tokenBody.AccessToken == "" {
		return fmt.Errorf("no access token received")
	}

	// Save tokens
	tokens := &StoredTokens{
		AccessToken:  tokenBody.AccessToken,
		RefreshToken: tokenBody.RefreshToken,
		ExpiresAt:    time.Now().Add(time.Duration(tokenBody.ExpiresIn) * time.Second),
		ServerURL:    serverURL,
	}
	if err := SaveTokens(tokens); err != nil {
		return fmt.Errorf("failed to save tokens: %w", err)
	}

	fmt.Println("Logged in successfully!")
	return nil
}

func generatePKCE() (verifier, challenge string, err error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", "", err
	}
	verifier = base64.RawURLEncoding.EncodeToString(b)
	h := sha256.Sum256([]byte(verifier))
	challenge = base64.RawURLEncoding.EncodeToString(h[:])
	return verifier, challenge, nil
}

func openBrowser(url string) {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		cmd = exec.Command("open", url)
	case "linux":
		cmd = exec.Command("xdg-open", url)
	default:
		cmd = exec.Command("open", url)
	}
	cmd.Start()
}
