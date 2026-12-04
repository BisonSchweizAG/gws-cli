package gcloud

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"golang.org/x/oauth2"

	"github.com/bisonschweizag/gws-cli/icon"
	"github.com/bisonschweizag/gws-cli/internal/types"
)

func TestGenerateState(t *testing.T) {
	seen := make(map[string]struct{})
	for range 100 {
		state, err := generateState()
		if err != nil {
			t.Fatalf("generateState() error = %v", err)
		}
		if state == "" {
			t.Fatal("generateState() returned an empty state")
		}
		if state == "state" {
			t.Fatal("generateState() returned the constant state")
		}
		if _, ok := seen[state]; ok {
			t.Fatalf("generateState() returned duplicate state %q", state)
		}
		seen[state] = struct{}{}
	}
}

func TestCallbackHTML(t *testing.T) {
	html := callbackHTML()

	if !strings.Contains(html, icon.IconSVG) {
		t.Error("expected callbackHTML to contain icon.IconSVG")
	}
	if !strings.Contains(html, "<svg") {
		t.Error("expected callbackHTML to contain '<svg'")
	}
	if !strings.Contains(html, "gws Google Authentication Successful!") {
		t.Error("expected callbackHTML to contain success message")
	}
	if !strings.Contains(html, "prefers-color-scheme: dark") {
		t.Error("expected callbackHTML to support dark theme via prefers-color-scheme")
	}
	if !strings.Contains(html, `content="light dark"`) {
		t.Error("expected callbackHTML to declare light dark color-scheme meta")
	}
}

func TestLogin_Browser_AuthURL(t *testing.T) {
	// Make sure no real browser is opened during the test.
	origOpenBrowser := openBrowser
	openBrowser = func(_ context.Context, _ *types.Config, _ string) {}
	defer func() { openBrowser = origOpenBrowser }()

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	authURLChan := make(chan string, 1)
	cfg := &types.Config{
		AuthURLChan: authURLChan,
	}

	errChan := make(chan error, 1)
	go func() {
		_, err := Login(ctx, cfg)
		errChan <- err
	}()

	var generatedURL string
	select {
	case generatedURL = <-authURLChan:
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for auth URL")
	}

	cancel()
	if err := <-errChan; err != nil && !errors.Is(err, context.Canceled) {
		t.Fatalf("Login returned unexpected error: %v", err)
	}

	parsedURL, err := url.Parse(generatedURL)
	if err != nil {
		t.Fatalf("failed to parse generated auth URL: %v", err)
	}

	if parsedURL.Scheme != "https" || parsedURL.Host != "accounts.google.com" || parsedURL.Path != "/o/oauth2/auth" {
		t.Errorf("unexpected endpoint: %s://%s%s", parsedURL.Scheme, parsedURL.Host, parsedURL.Path)
	}

	q := parsedURL.Query()
	if got := q.Get("client_id"); got != ClientID {
		t.Errorf("client_id = %q, want %q", got, ClientID)
	}
	if got := q.Get("response_type"); got != "code" {
		t.Errorf("response_type = %q, want %q", got, "code")
	}
	if got := q.Get("access_type"); got != "offline" {
		t.Errorf("access_type = %q, want %q", got, "offline")
	}
	if got := q.Get("code_challenge_method"); got != "S256" {
		t.Errorf("code_challenge_method = %q, want %q", got, "S256")
	}
	if q.Get("code_challenge") == "" {
		t.Error("code_challenge should not be empty")
	}
	redirectURI := q.Get("redirect_uri")
	if !strings.HasPrefix(redirectURI, "http://localhost:") {
		t.Errorf("redirect_uri should start with 'http://localhost:', got %q", redirectURI)
	}
	if got := q.Get("prompt"); got != "select_account" {
		t.Errorf("prompt = %q, want %q", got, "select_account")
	}

	expectedScopes := strings.Join(CloudScopes, " ")
	if got := q.Get("scope"); got != expectedScopes {
		t.Errorf("scope = %q, want %q", got, expectedScopes)
	}
}

func TestLogin_Callback(t *testing.T) {
	tests := []struct {
		name           string
		tokenStatus    int
		callbackState  func(string) string
		code           string
		wantStatus     int
		wantBody       string
		wantLoginError string
	}{
		{
			name:           "invalid state",
			callbackState:  func(string) string { return "invalid-state" },
			wantStatus:     http.StatusBadRequest,
			wantBody:       "Invalid state",
			wantLoginError: "invalid state",
		},
		{
			name:           "missing code",
			callbackState:  func(state string) string { return state },
			wantStatus:     http.StatusBadRequest,
			wantBody:       "Missing code",
			wantLoginError: "missing code",
		},
		{
			name:           "token exchange error",
			tokenStatus:    http.StatusBadRequest,
			callbackState:  func(state string) string { return state },
			code:           "authorization-code",
			wantStatus:     http.StatusInternalServerError,
			wantBody:       "Failed to get token",
			wantLoginError: "invalid_grant",
		},
		{
			name:          "success",
			tokenStatus:   http.StatusOK,
			callbackState: func(state string) string { return state },
			code:          "authorization-code",
			wantStatus:    http.StatusOK,
			wantBody:      "gws Google Authentication Successful!",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			attempt := startLoginCallbackTest(t, tt.tokenStatus)
			state := attempt.authQuery.Get("state")
			if state == "" {
				t.Fatal("authorization URL state is empty")
			}

			query := make(url.Values)
			query.Set("state", tt.callbackState(state))
			if tt.code != "" {
				query.Set("code", tt.code)
			}
			status, body := requestLoginCallback(t, attempt.callbackURL, query)
			if status != tt.wantStatus {
				t.Errorf("callback status = %d, want %d", status, tt.wantStatus)
			}
			if !strings.Contains(body, tt.wantBody) {
				t.Errorf("callback body = %q, want it to contain %q", body, tt.wantBody)
			}

			var result loginResult
			select {
			case result = <-attempt.result:
			case <-time.After(2 * time.Second):
				t.Fatal("timed out waiting for Login")
			}

			if tt.wantLoginError != "" {
				if result.err == nil || !strings.Contains(result.err.Error(), tt.wantLoginError) {
					t.Fatalf("Login error = %v, want it to contain %q", result.err, tt.wantLoginError)
				}
				if result.source != nil {
					t.Fatal("Login returned a token source after an error")
				}
			} else {
				if result.err != nil {
					t.Fatalf("Login returned an unexpected error: %v", result.err)
				}
				if result.source == nil {
					t.Fatal("Login returned a nil token source")
				}

				token, err := result.source.Token()
				if err != nil {
					t.Fatalf("Token() error = %v", err)
				}
				if token.AccessToken != "access-token" {
					t.Errorf("access token = %q, want %q", token.AccessToken, "access-token")
				}

				tokenSource, ok := result.source.(*TokenSourceWithRefreshCheck)
				if !ok {
					t.Fatalf("token source type = %T, want *TokenSourceWithRefreshCheck", result.source)
				}
				tokenSource.Stop()
				tokenSource.Stop()
			}

			if tt.code != "" {
				var tokenRequest url.Values
				select {
				case tokenRequest = <-attempt.tokenRequests:
				case <-time.After(2 * time.Second):
					t.Fatal("timed out waiting for token exchange request")
				}
				verifier := tokenRequest.Get("code_verifier")
				if verifier == "" {
					t.Fatal("token exchange did not include code_verifier")
				}
				challengeHash := sha256.Sum256([]byte(verifier))
				challenge := base64.RawURLEncoding.EncodeToString(challengeHash[:])
				if got := attempt.authQuery.Get("code_challenge"); got != challenge {
					t.Errorf("code_challenge = %q, want verifier challenge %q", got, challenge)
				}
				if got := tokenRequest.Get("code"); got != tt.code {
					t.Errorf("exchanged code = %q, want %q", got, tt.code)
				}
			}
		})
	}
}

func TestLoginNilConfig(t *testing.T) {
	source, err := Login(t.Context(), nil)
	if source != nil {
		t.Fatalf("Login returned token source %v for nil config", source)
	}
	if err == nil || err.Error() != "cfg must be provided" {
		t.Fatalf("Login error = %v, want %q", err, "cfg must be provided")
	}
}

func TestCodeLoginNilConfig(t *testing.T) {
	source, err := CodeLogin(t.Context(), nil)
	if source != nil {
		t.Fatalf("CodeLogin returned token source %v for nil config", source)
	}
	if err == nil || err.Error() != "cfg must be provided" {
		t.Fatalf("CodeLogin error = %v, want %q", err, "cfg must be provided")
	}
}

func TestUserAgentTransport(t *testing.T) {
	userAgentChan := make(chan string, 1)
	server := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		userAgentChan <- r.UserAgent()
	}))
	defer server.Close()

	request, err := http.NewRequestWithContext(t.Context(), http.MethodGet, server.URL, http.NoBody)
	if err != nil {
		t.Fatalf("creating request: %v", err)
	}
	request.Header.Set("User-Agent", "original-agent")
	client := &http.Client{Transport: &userAgentTransport{base: http.DefaultTransport, ua: userAgent}}
	response, err := client.Do(request)
	if err != nil {
		t.Fatalf("request error: %v", err)
	}
	if err := response.Body.Close(); err != nil {
		t.Fatalf("closing response body: %v", err)
	}

	select {
	case got := <-userAgentChan:
		if got != userAgent {
			t.Errorf("User-Agent = %q, want %q", got, userAgent)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for request")
	}
}

type loginResult struct {
	source oauth2.TokenSource
	err    error
}

type loginCallbackAttempt struct {
	callbackURL   string
	authQuery     url.Values
	result        <-chan loginResult
	tokenRequests <-chan url.Values
}

func startLoginCallbackTest(t *testing.T, tokenStatus int) loginCallbackAttempt {
	t.Helper()

	tokenRequests := make(chan url.Values, 4)
	tokenServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseForm(); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		tokenRequests <- r.PostForm.Clone()
		w.Header().Set("Content-Type", "application/json")
		if tokenStatus != http.StatusOK {
			w.WriteHeader(tokenStatus)
			_, _ = io.WriteString(w, `{"error":"invalid_grant","error_description":"bad authorization code"}`)
			return
		}
		_, _ = io.WriteString(w, `{"access_token":"access-token","token_type":"Bearer","expires_in":3600}`)
	}))
	t.Cleanup(tokenServer.Close)

	originalEndpoint := oauthConfig.Endpoint
	oauthConfig.Endpoint = oauth2.Endpoint{
		AuthURL:  tokenServer.URL + "/auth",
		TokenURL: tokenServer.URL + "/token",
	}
	t.Cleanup(func() { oauthConfig.Endpoint = originalEndpoint })

	originalOpenBrowser := openBrowser
	openBrowser = func(context.Context, *types.Config, string) {}
	t.Cleanup(func() { openBrowser = originalOpenBrowser })

	ctx, cancel := context.WithCancel(t.Context())
	t.Cleanup(cancel)
	cfg := &types.Config{
		AuthURLChan: make(chan string, 1),
		Token:       &types.TokenStorage{Token: oauth2.Token{AccessToken: "access-token"}},
	}
	result := make(chan loginResult, 1)
	go func() {
		source, err := Login(ctx, cfg)
		result <- loginResult{source: source, err: err}
	}()

	var authURL string
	select {
	case authURL = <-cfg.AuthURLChan:
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for auth URL")
	}
	parsedAuthURL, err := url.Parse(authURL)
	if err != nil {
		t.Fatalf("parsing auth URL: %v", err)
	}
	authQuery := parsedAuthURL.Query()
	return loginCallbackAttempt{
		callbackURL:   authQuery.Get("redirect_uri"),
		authQuery:     authQuery,
		result:        result,
		tokenRequests: tokenRequests,
	}
}

func requestLoginCallback(t *testing.T, callbackURL string, query url.Values) (int, string) {
	t.Helper()

	parsedCallbackURL, err := url.Parse(callbackURL)
	if err != nil {
		t.Fatalf("parsing callback URL: %v", err)
	}
	parsedCallbackURL.RawQuery = query.Encode()
	client := &http.Client{Timeout: time.Second}
	deadline := time.Now().Add(2 * time.Second)
	var lastErr error
	for time.Now().Before(deadline) {
		request, requestErr := http.NewRequestWithContext(t.Context(), http.MethodGet, parsedCallbackURL.String(), http.NoBody)
		if requestErr != nil {
			t.Fatalf("creating callback request: %v", requestErr)
		}
		response, requestErr := client.Do(request)
		if requestErr == nil {
			body, readErr := io.ReadAll(response.Body)
			closeErr := response.Body.Close()
			if readErr != nil {
				t.Fatalf("reading callback response: %v", readErr)
			}
			if closeErr != nil {
				t.Fatalf("closing callback response: %v", closeErr)
			}
			return response.StatusCode, string(body)
		}
		lastErr = requestErr
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("callback listener did not start: %v", lastErr)
	return 0, ""
}
