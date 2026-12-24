package gcloud

import (
	"context"
	"crypto/hmac"
	"crypto/sha1"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	workstations "cloud.google.com/go/workstations/apiv1"
	"cloud.google.com/go/workstations/apiv1/workstationspb"
	"github.com/gorilla/websocket"
	"golang.org/x/crypto/ssh/knownhosts"

	"github.com/bisonschweizag/gws-cli/internal/log"
	"github.com/bisonschweizag/gws-cli/internal/ssh"
	"github.com/bisonschweizag/gws-cli/internal/types"
)

type tunnel struct {
	headersMu    sync.RWMutex
	headers      http.Header
	wsName       string
	wsHost       string
	client       *workstations.Client
	dialer       *websocket.Dialer
	dialURL      func(context.Context, *websocket.Dialer, string, http.Header) (*websocket.Conn, *http.Response, error)
	maxAttempts  int
	backoff      time.Duration
	refreshToken func(context.Context) error
}

const (
	websocketHandshakeTimeout = 30 * time.Second
	websocketMaxAttempts      = 5
	websocketRetryBackoff     = 500 * time.Millisecond
	websocketMaxRetryBackoff  = 8 * time.Second
)

func TCPTunnelWithPassphrase(ctx context.Context, cfg *types.Config, port int) error {
	sshContext, c, _, ws, err := setup(ctx, cfg)
	if err != nil {
		return err
	}

	t := &tunnel{
		headers: http.Header{},
		wsHost:  ws.GetHost(),
		wsName:  ws.GetName(),
		client:  c,
		dialer:  newWebsocketDialer(),
	}
	go t.refreshAuthToken(ctx)
	_ = t.setAuthToken(ctx)

	p := sshContext.Port
	if port != 0 {
		p = port
	}

	lc := net.ListenConfig{}
	sshAddress := net.JoinHostPort(sshContext.Host, strconv.Itoa(p))
	listener, err := lc.Listen(ctx, "tcp", sshAddress)
	if err != nil {
		log.Logf("🚨 Failed to start TCP listener: %v", err)
		return err
	}
	defer closeIt(listener)

	log.Logf("📡 Opening tunnel to %s and listening on local ssh port %d ...", sshContext.GCloud.Name, p)

	var postConnectOnce sync.Once
	postConnectOnce.Do(func() {
		postConnectCommand(ctx, sshContext)
	})

	// Create an error channel to handle errors from goroutines
	errChan := make(chan error, 1)

	// Start accepting connections in a separate goroutine
	go func() {
		for {
			select {
			case <-ctx.Done():
				errChan <- ctx.Err()
				return
			default:
				clientConn, err := listener.Accept()
				if err != nil {
					if !errors.Is(err, net.ErrClosed) {
						log.Logf("🚨 Failed to accept connection: %v", err)
					}
					continue
				}
				log.Log("🤝 Accepted TCP connection")
				go t.handleConnection(ctx, clientConn)
			}
		}
	}()

	if sshContext.KnownHostsFile != "" {
		go func() {
			// Get host key by connecting to the address
			knownHostLines, err := ssh.GetHostKey(sshAddress, cfg.SSHTimeout())
			if err != nil {
				log.Logf("🚨 Error getting host key: %v", err)
				return
			}

			updateKnownHosts(sshContext, knownHostLines)
		}()
	}

	// Wait for either context cancellation or error
	select {
	case <-ctx.Done():
		return ctx.Err()
	case err := <-errChan:
		if errors.Is(err, context.Canceled) {
			return nil
		}
		return err
	}
}

func postConnectCommand(ctx context.Context, sshContext *types.Context) {
	if len(sshContext.PostConnectCommand) > 0 {
		go func() {
			log.Logf(">_ Starting post-connect command: %s", strings.Join(sshContext.PostConnectCommand, " "))
			err := exec.CommandContext(ctx, sshContext.PostConnectCommand[0], sshContext.PostConnectCommand[1:]...).Start()
			if err != nil {
				log.Logf("🚨 Failed to start post-connect command: %v", err)
			}
		}()
	}
}

func updateKnownHosts(sshContext *types.Context, knownHostLines []string) {
	if sshContext.KnownHostsFile == "" {
		return
	}

	f, err := os.ReadFile(sshContext.KnownHostsFile)
	if err != nil {
		log.Logf("🚨 Error reading known_hosts %s file: %v", sshContext.KnownHostsFile, err)
		return
	}

	var newLines []string
	var newHostAddresses []string
	for _, line := range knownHostLines {
		parts := strings.SplitN(line, " ", 2)
		if len(parts) == 2 {
			newHostAddresses = append(newHostAddresses, parts[0])
		}
	}

	satisfied := make([]bool, len(knownHostLines))
	currentLines := strings.Split(string(f), "\n")
	for _, line := range currentLines {
		line = strings.TrimSpace(line)
		if line == "" {
			// we want to remove empty lines from the file
			continue
		}

		matched := false
		keep := false
		parts := strings.SplitN(line, " ", 2)
		if len(parts) == 2 {
			hostPart := parts[0]
			keyPart := parts[1]
			hosts := strings.SplitSeq(hostPart, ",")

			for h := range hosts {
				for i, addr := range newHostAddresses {
					hostMatch := false
					if h == addr {
						hostMatch = true
					} else if strings.HasPrefix(h, "|1|") {
						subParts := strings.Split(h, "|")
						if len(subParts) == 4 {
							salt, _ := base64.StdEncoding.DecodeString(subParts[2])
							hash, _ := base64.StdEncoding.DecodeString(subParts[3])
							mac := hmac.New(sha1.New, salt)
							_, _ = mac.Write([]byte(addr))
							if hmac.Equal(mac.Sum(nil), hash) {
								hostMatch = true
							}
						}
					}

					if hostMatch {
						matched = true
						newParts := strings.SplitN(knownHostLines[i], " ", 2)
						if len(newParts) == 2 && newParts[1] == keyPart {
							satisfied[i] = true
							keep = true
						}
					}
				}
			}
		}

		if !matched || keep {
			newLines = append(newLines, line)
		}
	}

	for i, line := range knownHostLines {
		if !satisfied[i] {
			parts := strings.SplitN(line, " ", 2)
			if len(parts) == 2 {
				newLines = append(newLines, knownhosts.HashHostname(parts[0])+" "+parts[1])
			}
		}
	}

	slices.Sort(newLines)
	newLines = slices.Compact(newLines)

	var filteredCurrentLines []string
	for _, line := range currentLines {
		line = strings.TrimSpace(line)
		if line != "" {
			filteredCurrentLines = append(filteredCurrentLines, line)
		}
	}

	if !slices.Equal(filteredCurrentLines, newLines) {
		err = os.WriteFile(sshContext.KnownHostsFile, []byte(strings.Join(newLines, "\n")), 0o644)
		if err != nil {
			log.Logf("🚨 Error writing known_hosts file: %v", err)
			return
		}
		log.Logf("📝 KnownHosts file %s updated", sshContext.KnownHostsFile)
	}
}

func (t *tunnel) connectWebsocket(ctx context.Context) (*websocket.Conn, error) {
	wsURL := fmt.Sprintf("wss://%s/_workstation/tcp/%d", t.wsHost, 22)
	maxAttempts := t.maxAttempts
	if maxAttempts <= 0 {
		maxAttempts = websocketMaxAttempts
	}
	backoff := t.backoff
	if backoff <= 0 {
		backoff = websocketRetryBackoff
	}

	var lastErr error
	refreshedToken := false
	for attempt := 1; attempt <= maxAttempts; attempt++ {
		if err := ctx.Err(); err != nil {
			return nil, err
		}

		conn, resp, err := t.dialWebsocket(ctx, wsURL)
		if err == nil {
			if resp != nil && resp.Body != nil {
				_ = resp.Body.Close()
			}
			return conn, nil
		}
		if resp != nil {
			var body []byte
			if resp.Body != nil {
				body, _ = io.ReadAll(resp.Body)
				_ = resp.Body.Close()
			}
			if len(body) > 0 {
				log.Log(string(body))
			}
			lastErr = fmt.Errorf("HTTP %s: %w", resp.Status, err)
		} else {
			lastErr = err
		}

		log.Logf("🚨 WebSocket connection attempt %d/%d to %q failed: %v", attempt, maxAttempts, wsURL, lastErr)

		if resp != nil && (resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden) {
			if refreshedToken {
				return nil, lastErr
			}
			if attempt == maxAttempts {
				return nil, lastErr
			}
			refreshedToken = true
			if refreshErr := t.setAuthToken(ctx); refreshErr != nil {
				return nil, fmt.Errorf("refresh WebSocket authentication token: %w", refreshErr)
			}
			continue
		}

		if !retryableWebsocketFailure(err, resp) || attempt == maxAttempts {
			return nil, lastErr
		}

		delay := retryDelay(backoff, attempt-1)
		log.Logf("🔁 Retrying WebSocket connection in %s", delay)
		if err := waitForRetry(ctx, delay); err != nil {
			return nil, err
		}
	}

	return nil, fmt.Errorf("WebSocket connection failed after %d attempts: %w", maxAttempts, lastErr)
}

// handleConnection forwards data between the TCP client and the WebSocket connection.
func (t *tunnel) handleConnection(ctx context.Context, clientConn net.Conn) {
	defer closeIt(clientConn)

	wsConn, err := t.connectWebsocket(ctx)
	if err != nil {
		return
	}

	// Create a local context to coordinate the shutdown of both goroutines
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()

	defer closeIt(wsConn)

	// Create a goroutine to send data from TCP client to WebSocket
	go func() {
		defer cancel() // Trigger cancel if the TCP client disconnects
		buf := make([]byte, 32*1024)
		for {
			select {
			case <-ctx.Done():
				return
			default:
				n, err := clientConn.Read(buf)
				if err != nil {
					return // EOF or closed connection is handled by the defer cancel()
				}

				// Send TCP data over WebSocket
				if err := wsConn.WriteMessage(websocket.BinaryMessage, buf[:n]); err != nil {
					return
				}
			}
		}
	}()

	// Read data from WebSocket and send to the TCP client
	for {
		select {
		case <-ctx.Done():
			return
		default:
			_, msg, err := wsConn.ReadMessage()
			if err != nil {
				if _, ok := errors.AsType[*websocket.CloseError](err); !ok && !errors.Is(err, net.ErrClosed) {
					log.Logf("🚨 Error reading from WebSocket: %v", err)
				}
				return
			}

			// Send WebSocket data to the TCP client
			_, err = clientConn.Write(msg)
			if err != nil {
				// Prevent logging expected errors when the connection is closed or aborted by the host
				if !errors.Is(err, net.ErrClosed) && !strings.Contains(err.Error(), "wsasend") {
					log.Logf("🚨 Error writing to TCP connection: %v", err)
				}
				return
			}
		}
	}
}

func (t *tunnel) refreshAuthToken(ctx context.Context) {
	ticker := time.NewTicker(30 * time.Minute)
	defer ticker.Stop()

	for {
		select {
		case <-ticker.C:
			_ = t.setAuthToken(ctx)
		case <-ctx.Done():
			return
		}
	}
}

func (t *tunnel) setAuthToken(ctx context.Context) error {
	if t.refreshToken != nil {
		if err := t.refreshToken(ctx); err != nil {
			log.Logf("🚨 Error generating token: %v", err)
			return err
		}
		log.Log("🎫 Got new Tunnel Auth Token")
		return nil
	}
	if t.client == nil {
		return errors.New("workstation client is not initialized")
	}

	tr, err := t.client.GenerateAccessToken(ctx, &workstationspb.GenerateAccessTokenRequest{Workstation: t.wsName})
	if err != nil {
		log.Logf("🚨 Error generating token: %v", err)
		return err
	}
	t.headersMu.Lock()
	if t.headers == nil {
		t.headers = make(http.Header)
	}
	t.headers.Set("Authorization", "Bearer "+tr.GetAccessToken())
	t.headersMu.Unlock()
	log.Log("🎫 Got new Tunnel Auth Token")
	return nil
}

func (t *tunnel) authHeaders() http.Header {
	t.headersMu.RLock()
	defer t.headersMu.RUnlock()
	return t.headers.Clone()
}

func (t *tunnel) dialWebsocket(ctx context.Context, wsURL string) (*websocket.Conn, *http.Response, error) {
	dialer := t.dialer
	if dialer == nil {
		dialer = newWebsocketDialer()
	}
	if t.dialURL != nil {
		return t.dialURL(ctx, dialer, wsURL, t.authHeaders())
	}
	return dialer.DialContext(ctx, wsURL, t.authHeaders())
}

func newWebsocketDialer() *websocket.Dialer {
	dialer := *websocket.DefaultDialer
	dialer.HandshakeTimeout = websocketHandshakeTimeout
	dialer.Proxy = http.ProxyFromEnvironment
	return &dialer
}

func retryableWebsocketFailure(err error, resp *http.Response) bool {
	if resp != nil {
		return resp.StatusCode >= http.StatusInternalServerError && resp.StatusCode <= 599
	}
	if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
		return true
	}
	_, ok := errors.AsType[net.Error](err)
	return ok
}

func retryDelay(initial time.Duration, retry int) time.Duration {
	delay := initial
	for range retry {
		if delay >= websocketMaxRetryBackoff/2 {
			return websocketMaxRetryBackoff
		}
		delay *= 2
	}
	return min(delay, websocketMaxRetryBackoff)
}

func waitForRetry(ctx context.Context, delay time.Duration) error {
	timer := time.NewTimer(delay)
	defer timer.Stop()

	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

func closeIt(cl io.Closer) {
	_ = cl.Close()
}
