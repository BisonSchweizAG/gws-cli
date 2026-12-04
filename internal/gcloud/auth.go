package gcloud

import (
	"bufio"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/phayes/freeport"
	"golang.org/x/oauth2"
	"golang.org/x/oauth2/google"

	"github.com/bisonschweizag/gws-cli/icon"
	"github.com/bisonschweizag/gws-cli/internal/log"
	"github.com/bisonschweizag/gws-cli/internal/types"

	_ "embed"
)

const (
	userAgent = "google-cloud-sdk"
)

var (
	ClientID     = ""
	ClientSecret = ""

	CloudScopes = []string{
		"https://www.googleapis.com/auth/userinfo.email",
		"https://www.googleapis.com/auth/cloud-platform",
	}

	//go:embed templates/callback.html
	callbackPage string

	oauthConfig = &oauth2.Config{
		ClientID:     ClientID,
		ClientSecret: ClientSecret,
		Scopes:       CloudScopes,
		Endpoint:     google.Endpoint,
	}
)

// Generate PKCE Code Verifier and SHA-256 Code Challenge.
func generatePKCE() (codeVerifier, codeChallenge string, err error) {
	verifierBytes := make([]byte, 32)
	_, err = rand.Read(verifierBytes)
	if err != nil {
		return "", "", fmt.Errorf("failed to generate PKCE verifier: %w", err)
	}
	codeVerifier = base64.RawURLEncoding.EncodeToString(verifierBytes)

	// Create the SHA-256 hash of the verifier
	hash := sha256.Sum256([]byte(codeVerifier))

	// Base64 URL encode the hash to create the code challenge
	codeChallenge = base64.RawURLEncoding.EncodeToString(hash[:])
	return codeVerifier, codeChallenge, nil
}

func generateState() (string, error) {
	stateBytes := make([]byte, 16)
	if _, err := rand.Read(stateBytes); err != nil {
		return "", fmt.Errorf("failed to generate OAuth state: %w", err)
	}
	return base64.RawURLEncoding.EncodeToString(stateBytes), nil
}

// authResult carries a token or an error from the OAuth callback handler.
type authResult struct {
	token *oauth2.Token
	err   error
}

// CodeLogin performs OAuth login without a local HTTP server. It prints the auth URL and prompts
// the user to paste the authorization code from the browser redirect URL, suitable for Termux and
// other environments where the browser cannot reach a localhost server.
func CodeLogin(ctx context.Context, cfg *types.Config) (oauth2.TokenSource, error) {
	if cfg == nil {
		return nil, errors.New("cfg must be provided")
	}

	httpClient := &http.Client{
		Transport: &userAgentTransport{
			base: http.DefaultTransport,
			ua:   userAgent,
		},
	}
	ctx = context.WithValue(ctx, oauth2.HTTPClient, httpClient)

	var existingToken oauth2.Token
	if cfg.Token != nil {
		existingToken = cfg.Token.Token
	}

	// Try refreshing the token first
	if existingToken.RefreshToken != "" {
		tokenSource := oauthConfig.TokenSource(ctx, &existingToken)
		token, err := tokenSource.Token()
		if err == nil {
			_ = cfg.SetToken(*token)
			return newTokenSourceWithRefreshCheck(ctx, token, cfg, oauthConfig), nil
		}
		if oauthConfig.ClientID != ClientID {
			gcloudOAuth := *oauthConfig
			gcloudOAuth.ClientID = ClientID
			gcloudOAuth.ClientSecret = ClientSecret
			tokenSource = gcloudOAuth.TokenSource(ctx, &existingToken)
			token, err = tokenSource.Token()
			if err == nil {
				_ = cfg.SetToken(*token)
				return newTokenSourceWithRefreshCheck(ctx, token, cfg, &gcloudOAuth), nil
			}
		}
	}

	codeVerifier, codeChallenge, err := generatePKCE()
	if err != nil {
		return nil, err
	}

	state, err := generateState()
	if err != nil {
		return nil, err
	}

	localOAuth := *oauthConfig
	localOAuth.ClientID = ClientID
	localOAuth.ClientSecret = ClientSecret
	localOAuth.Scopes = CloudScopes
	// Use OOB redirect URI for Desktop app clients so Google displays the code on a page
	localOAuth.RedirectURL = "urn:ietf:wg:oauth:2.0:oob"

	options := []oauth2.AuthCodeOption{
		oauth2.AccessTypeOffline,
		oauth2.SetAuthURLParam("code_challenge", codeChallenge),
		oauth2.SetAuthURLParam("code_challenge_method", "S256"),
	}
	if sshContext := cfg.CurrentContext(); sshContext != nil && sshContext.GCloud != nil && sshContext.GCloud.Account != "" {
		options = append(options, oauth2.SetAuthURLParam("login_hint", sshContext.GCloud.Account))
	} else {
		options = append(options, oauth2.SetAuthURLParam("prompt", "select_account"))
	}

	authURL := localOAuth.AuthCodeURL(state, options...)

	fmt.Println("Open the following URL in your browser:")
	fmt.Println(authURL)
	fmt.Println()
	fmt.Println("After authentication, copy the authorization code from the URL and paste it below.")
	fmt.Print("Enter authorization code: ")

	reader := bufio.NewReader(os.Stdin)
	codeChan := make(chan string, 1)
	go func() {
		line, err := reader.ReadString('\n')
		if err != nil {
			codeChan <- ""
			return
		}
		codeChan <- strings.TrimSpace(line)
	}()

	var code string
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case code = <-codeChan:
		if code == "" {
			return nil, errors.New("failed to read authorization code")
		}
	}

	token, err := localOAuth.Exchange(ctx, code,
		oauth2.SetAuthURLParam("code_verifier", codeVerifier),
		oauth2.SetAuthURLParam("client_secret", localOAuth.ClientSecret),
	)
	if err != nil {
		return nil, fmt.Errorf("failed to exchange authorization code: %w", err)
	}

	if err := cfg.SetToken(*token); err != nil {
		log.Logf("Failed to persist token: %v", err)
	}

	log.Log("Authenticated...")

	if token.RefreshToken == "" {
		log.Log("Warning: no refresh token returned. You may need to re-auth with prompt=consent to get a refresh token.")
	}

	return newTokenSourceWithRefreshCheck(ctx, token, cfg, &localOAuth), nil
}

func Login(ctx context.Context, cfg *types.Config) (oauth2.TokenSource, error) {
	if cfg == nil {
		return nil, errors.New("cfg must be provided")
	}

	httpClient := &http.Client{
		Transport: &userAgentTransport{
			base: http.DefaultTransport,
			ua:   userAgent,
		},
	}
	ctx = context.WithValue(ctx, oauth2.HTTPClient, httpClient)

	var existingToken oauth2.Token
	if cfg.Token != nil {
		existingToken = cfg.Token.Token
	}

	// Try refreshing the token
	if existingToken.RefreshToken != "" {
		tokenSource := oauthConfig.TokenSource(ctx, &existingToken)
		token, err := tokenSource.Token()
		if err == nil {
			_ = cfg.SetToken(*token)
			return newTokenSourceWithRefreshCheck(ctx, token, cfg, oauthConfig), nil
		}
		// Also try GCloud credentials for token refresh if oauthConfig failed
		if oauthConfig.ClientID != ClientID {
			gcloudOAuth := *oauthConfig
			gcloudOAuth.ClientID = ClientID
			gcloudOAuth.ClientSecret = ClientSecret
			tokenSource = gcloudOAuth.TokenSource(ctx, &existingToken)
			token, err = tokenSource.Token()
			if err == nil {
				_ = cfg.SetToken(*token)
				return newTokenSourceWithRefreshCheck(ctx, token, cfg, &gcloudOAuth), nil
			}
		}
	}

	codeVerifier, codeChallenge, err := generatePKCE()
	if err != nil {
		return nil, err
	}

	state, err := generateState()
	if err != nil {
		return nil, err
	}

	// Use a per-request copy so we don't race other callers that may rely on oauthConfig
	localOAuth := *oauthConfig
	localOAuth.ClientID = ClientID
	localOAuth.ClientSecret = ClientSecret
	localOAuth.Scopes = CloudScopes

	port, err := freeport.GetFreePort()
	if err != nil {
		return nil, err
	}

	//nolint:revive // http is ok for a local callback
	localOAuth.RedirectURL = fmt.Sprintf("http://%s/", net.JoinHostPort("localhost", strconv.Itoa(port)))

	options := []oauth2.AuthCodeOption{
		oauth2.AccessTypeOffline,
		oauth2.SetAuthURLParam("code_challenge", codeChallenge),
		oauth2.SetAuthURLParam("code_challenge_method", "S256"),
	}
	if sshContext := cfg.CurrentContext(); sshContext != nil && sshContext.GCloud != nil && sshContext.GCloud.Account != "" {
		options = append(options, oauth2.SetAuthURLParam("login_hint", sshContext.GCloud.Account))
	} else {
		options = append(options, oauth2.SetAuthURLParam("prompt", "select_account"))
	}

	authURL := localOAuth.AuthCodeURL(state, options...)

	cfg.SendAuthURL(authURL)

	// Open URL in browser
	log.Log("Opening browser for authentication...")
	openBrowser(ctx, cfg, authURL)

	shutdownChan := make(chan authResult, 1)

	// Use a dedicated ServeMux to avoid interfering with global handlers.
	mux := http.NewServeMux()
	server := &http.Server{
		Addr:              fmt.Sprintf(":%d", port),
		ReadHeaderTimeout: 1 * time.Second,
		Handler:           mux,
	}

	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		query := r.URL.Query()
		if query.Get("state") != state {
			http.Error(w, "Invalid state", http.StatusBadRequest)
			shutdownChan <- authResult{nil, errors.New("invalid state")}
			return
		}
		code := query.Get("code")
		if code == "" {
			http.Error(w, "Missing code", http.StatusBadRequest)
			shutdownChan <- authResult{nil, errors.New("missing code")}
			return
		}

		token, err := localOAuth.Exchange(ctx, code,
			oauth2.SetAuthURLParam("code_verifier", codeVerifier),
			oauth2.SetAuthURLParam("client_secret", localOAuth.ClientSecret),
		)
		if err != nil {
			http.Error(w, "Failed to get token", http.StatusInternalServerError)
			log.Logf("🚨 OAuth exchange error: %v", err)
			shutdownChan <- authResult{nil, err}
			return
		}

		// Save token (may not contain a refresh token if consent not granted)
		if err := cfg.SetToken(*token); err != nil {
			// log save error but continue - we still return the token for in-memory usage
			log.Logf("Failed to persist token: %v", err)
		}

		w.Header().Set("Content-Type", "text/html")
		fmt.Fprint(w, callbackHTML())
		shutdownChan <- authResult{token, nil}
	})

	go func() {
		if err := server.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			// Report start-up failure back
			shutdownChan <- authResult{nil, fmt.Errorf("failed to start server: %w", err)}
		}
	}()

	log.Log("Waiting for authentication...")
	var res authResult
	select {
	case res = <-shutdownChan:
	case <-ctx.Done():
		_ = server.Shutdown(ctx)
		return nil, ctx.Err()
	}

	_ = server.Shutdown(ctx)
	if res.err != nil {
		return nil, res.err
	}
	log.Log("Authenticated...")

	// Warn if the refresh token was not provided.
	if res.token.RefreshToken == "" {
		log.Log("Warning: no refresh token returned. You may need to re-auth with prompt=consent to get a refresh token.")
	}

	return newTokenSourceWithRefreshCheck(ctx, res.token, cfg, &localOAuth), nil
}

// openBrowser opens the given URL in the default browser.
// It is a variable to allow replacing it in tests.
var openBrowser = OpenBrowser

func callbackHTML() string {
	return fmt.Sprintf(callbackPage, icon.IconSVG)
}

type userAgentTransport struct {
	base http.RoundTripper
	ua   string
}

func (t *userAgentTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	req.Header.Set("User-Agent", t.ua)
	return t.base.RoundTrip(req)
}

type TokenSourceWithRefreshCheck struct {
	oauthCfg    *oauth2.Config
	source      oauth2.TokenSource
	checkPeriod time.Duration
	lastToken   *oauth2.Token
	done        chan struct{}
	cancel      context.CancelFunc
	cfg         *types.Config
}

func newTokenSourceWithRefreshCheck(
	ctx context.Context,
	token *oauth2.Token,
	cfg *types.Config,
	oauthCfg *oauth2.Config,
) oauth2.TokenSource {
	newCtx, cancel := context.WithCancel(ctx)
	if oauthCfg == nil {
		oauthCfg = oauthConfig
	}
	ts := &TokenSourceWithRefreshCheck{
		checkPeriod: 10 * time.Minute,
		oauthCfg:    oauthCfg,
		source:      oauthCfg.TokenSource(newCtx, token),
		cfg:         cfg,
		done:        make(chan struct{}),
		cancel:      cancel,
	}

	if cfg.TokenCheck {
		// Start periodic check using the cancelable context so Stop() cancels it.
		go ts.periodicCheck(newCtx)
	}
	return ts
}

func (ts *TokenSourceWithRefreshCheck) periodicCheck(ctx context.Context) {
	ticker := time.NewTicker(ts.checkPeriod)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ts.done:
			return
		case <-ticker.C:
			token, err := ts.source.Token()
			if err != nil {
				continue
			}

			if ts.lastToken == nil || ts.lastToken.AccessToken != token.AccessToken {
				_ = ts.cfg.SetToken(*token)
				ts.lastToken = token
				log.Log("🔑 Refreshed OAuth2 token")
			}
		}
	}
}

func (ts *TokenSourceWithRefreshCheck) Token() (*oauth2.Token, error) {
	token, err := ts.source.Token()
	if err != nil {
		return nil, err
	}

	// Also check for refresh during direct Token() calls
	if ts.lastToken == nil || ts.lastToken.AccessToken != token.AccessToken {
		_ = ts.cfg.SetToken(*token)
		ts.lastToken = token
		log.Log("🔑 Refreshed OAuth2 token")
	}

	return token, nil
}

// Stop stops the periodic check.
func (ts *TokenSourceWithRefreshCheck) Stop() {
	if ts.cancel != nil {
		ts.cancel()
	}
	// Close done non-blocking, protect against double close
	select {
	case <-ts.done:
		// already closed / drained
	default:
		close(ts.done)
	}
}
