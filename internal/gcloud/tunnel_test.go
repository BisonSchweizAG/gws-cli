package gcloud

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"cloud.google.com/go/workstations/apiv1/workstationspb"
	"github.com/gorilla/websocket"
	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/knownhosts"

	"github.com/bisonschweizag/gws-cli/internal/types"
)

func Test_updateKnownHostsWithGetHostKey(t *testing.T) {
	tempDir := t.TempDir()
	knownHostsFile := filepath.Join(tempDir, "known_hosts")

	type args struct {
		sshContext *types.Context
		port       int
		timeout    time.Duration
		hostKey    []string
	}
	tests := []struct {
		name           string
		args           args
		initialContent string
		wantContent    string
	}{
		{
			name: "New host added to empty file",
			args: args{
				sshContext: &types.Context{Host: "host1", KnownHostsFile: knownHostsFile},
				port:       2222,
				timeout:    time.Second,
				hostKey: []string{
					"[host1]:2222 ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIEDommg1NSIETRXFu6W0WongUTpVIBX2EbfifqcD7rvs",
				},
			},
			initialContent: "",
			wantContent:    "[host1]:2222 ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIEDommg1NSIETRXFu6W0WongUTpVIBX2EbfifqcD7rvs",
		},
		{
			name: "empty line removed",
			args: args{
				sshContext: &types.Context{Host: "host1", KnownHostsFile: knownHostsFile},
				port:       2222,
				timeout:    time.Second,
				hostKey: []string{
					"[host1]:2222 ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIEDommg1NSIETRXFu6W0WongUTpVIBX2EbfifqcD7rvs",
				},
			},
			initialContent: "  \n",
			wantContent:    "[host1]:2222 ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIEDommg1NSIETRXFu6W0WongUTpVIBX2EbfifqcD7rvs",
		},
		{
			name: "New host added to existing file",
			args: args{
				sshContext: &types.Context{Host: "host2", KnownHostsFile: knownHostsFile},
				port:       2223,
				timeout:    time.Second,
				hostKey: []string{
					"[host2]:2223 ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIIaO5q9p5W/0dBPRimDW/KX0Qp7MDDBFmFW5j04o4yJP",
				},
			},
			initialContent: "[host1]:2222 ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIEDommg1NSIETRXFu6W0WongUTpVIBX2EbfifqcD7rvs",
			wantContent:    "[host1]:2222 ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIEDommg1NSIETRXFu6W0WongUTpVIBX2EbfifqcD7rvs\n[host2]:2223 ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIIaO5q9p5W/0dBPRimDW/KX0Qp7MDDBFmFW5j04o4yJP",
		},
		{
			name: "Existing host key updated",
			args: args{
				sshContext: &types.Context{Host: "host1", KnownHostsFile: knownHostsFile},
				port:       2222,
				timeout:    time.Second,
				hostKey: []string{
					"[host1]:2222 ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIAXCseVAx4bM5AGl1Zzym5ju/i3FZbtevUXJeerqS1dQ",
				},
			},
			initialContent: "[host1]:2222 ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIEDommg1NSIETRXFu6W0WongUTpVIBX2EbfifqcD7rvs\n[host2]:2223 ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIIaO5q9p5W/0dBPRimDW/KX0Qp7MDDBFmFW5j04o4yJP",
			wantContent:    "[host1]:2222 ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIAXCseVAx4bM5AGl1Zzym5ju/i3FZbtevUXJeerqS1dQ\n[host2]:2223 ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIIaO5q9p5W/0dBPRimDW/KX0Qp7MDDBFmFW5j04o4yJP",
		},
		{
			name: "Existing host key same, no change",
			args: args{
				sshContext: &types.Context{Host: "host1", KnownHostsFile: knownHostsFile},
				port:       2222,
				timeout:    time.Second,
				hostKey: []string{
					"[host1]:2222 ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIEDommg1NSIETRXFu6W0WongUTpVIBX2EbfifqcD7rvs",
				},
			},
			initialContent: "[host1]:2222 ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIEDommg1NSIETRXFu6W0WongUTpVIBX2EbfifqcD7rvs\n[host2]:2223 ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIIaO5q9p5W/0dBPRimDW/KX0Qp7MDDBFmFW5j04o4yJP",
			wantContent:    "[host1]:2222 ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIEDommg1NSIETRXFu6W0WongUTpVIBX2EbfifqcD7rvs\n[host2]:2223 ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIIaO5q9p5W/0dBPRimDW/KX0Qp7MDDBFmFW5j04o4yJP",
		},
		{
			name: "Multiple host keys (localhost case)",
			args: args{
				sshContext: &types.Context{Host: "localhost", KnownHostsFile: knownHostsFile},
				port:       2222,
				timeout:    time.Second,
				hostKey: []string{
					"[127.0.0.1]:2222 ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIEDommg1NSIETRXFu6W0WongUTpVIBX2EbfifqcD7rvs",
					"[localhost]:2222 ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIEDommg1NSIETRXFu6W0WongUTpVIBX2EbfifqcD7rvs",
				},
			},
			initialContent: "",
			wantContent:    "[127.0.0.1]:2222 ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIEDommg1NSIETRXFu6W0WongUTpVIBX2EbfifqcD7rvs\n[localhost]:2222 ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIEDommg1NSIETRXFu6W0WongUTpVIBX2EbfifqcD7rvs",
		},
		{
			name: "Update one of multiple host keys",
			args: args{
				sshContext: &types.Context{Host: "localhost", KnownHostsFile: knownHostsFile},
				port:       2222,
				timeout:    time.Second,
				hostKey: []string{
					"[127.0.0.1]:2222 ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIKrsBAflylxBfWGcJxqlYDkI5mv5R8UrKx2FNjnJtncq",
					"[localhost]:2222 ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIKrsBAflylxBfWGcJxqlYDkI5mv5R8UrKx2FNjnJtncq",
				},
			},
			initialContent: "[127.0.0.1]:2222 ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIEDommg1NSIETRXFu6W0WongUTpVIBX2EbfifqcD7rvs\n[localhost]:2222 ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIEDommg1NSIETRXFu6W0WongUTpVIBX2EbfifqcD7rvs",
			wantContent:    "[127.0.0.1]:2222 ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIKrsBAflylxBfWGcJxqlYDkI5mv5R8UrKx2FNjnJtncq\n[localhost]:2222 ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIKrsBAflylxBfWGcJxqlYDkI5mv5R8UrKx2FNjnJtncq",
		},
		{
			name: "Existing hashed host key updated",
			args: args{
				sshContext: &types.Context{Host: "host1", KnownHostsFile: knownHostsFile},
				port:       2222,
				timeout:    time.Second,
				hostKey: []string{
					"[host1]:2222 ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIGfIKnaLsbnn6B3ty0PaOYwhGs+WHmL9R6KRBge3ktB7",
				},
			},
			initialContent: knownhosts.HashHostname(
				"[host1]:2222",
			) + " ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIEDommg1NSIETRXFu6W0WongUTpVIBX2EbfifqcD7rvs",
			wantContent: "[host1]:2222 ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIGfIKnaLsbnn6B3ty0PaOYwhGs+WHmL9R6KRBge3ktB7",
		},
		{
			name: "Existing hashed host key same, salt preserved",
			args: args{
				sshContext: &types.Context{Host: "host1", KnownHostsFile: knownHostsFile},
				port:       2222,
				timeout:    time.Second,
				hostKey: []string{
					"[host1]:2222 ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIEDommg1NSIETRXFu6W0WongUTpVIBX2EbfifqcD7rvs",
				},
			},
			initialContent: "|1|4xwzUkKFmnx9DMq/llELNhEsIkM=|sXfOGajfTzuClVT3s4ftdt2hkv8= ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIEDommg1NSIETRXFu6W0WongUTpVIBX2EbfifqcD7rvs",
			wantContent:    "|1|4xwzUkKFmnx9DMq/llELNhEsIkM=|sXfOGajfTzuClVT3s4ftdt2hkv8= ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIEDommg1NSIETRXFu6W0WongUTpVIBX2EbfifqcD7rvs",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_ = os.WriteFile(knownHostsFile, []byte(tt.initialContent), 0o644)
			updateKnownHosts(
				tt.args.sshContext,
				tt.args.hostKey,
			)

			content, _ := os.ReadFile(knownHostsFile)
			gotLines := strings.Split(strings.TrimSpace(string(content)), "\n")
			wantLines := strings.Split(strings.TrimSpace(tt.wantContent), "\n")

			if tt.name == "Existing hashed host key same, salt preserved" {
				if strings.TrimSpace(string(content)) != strings.TrimSpace(tt.wantContent) {
					t.Errorf("salt not preserved: got %q, want %q", string(content), tt.wantContent)
				}
				return
			}

			if len(gotLines) != len(wantLines) {
				if tt.wantContent == "" && len(gotLines) == 1 && gotLines[0] == "" {
					return
				}
				t.Errorf(
					"updateKnownHostsWithGetHostKey() got %d lines, want %d\ngot:\n%v\n\nwant:\n%v",
					len(gotLines),
					len(wantLines),
					strings.Join(gotLines, "\n"),
					tt.wantContent,
				)
				return
			}

			cb, err := knownhosts.New(knownHostsFile)
			if err != nil {
				t.Fatal(err)
			}

			for _, wantLine := range wantLines {
				wantParts := strings.SplitN(wantLine, " ", 2)
				addr := wantParts[0]

				pubKey, _, _, _, err := ssh.ParseAuthorizedKey([]byte(wantLine))
				if err != nil {
					t.Fatal(err)
				}

				// Check if the address exists in the file with the correct key
				err = cb(addr, &net.TCPAddr{IP: net.ParseIP("127.0.0.1"), Port: 22}, pubKey)
				if err != nil {
					t.Errorf("address %s with correct key not found in known_hosts: %v", addr, err)
				}
			}
		})
	}
}

func TestConnectWebsocketRetriesUnexpectedEOF(t *testing.T) {
	const failedAttempts = 2
	var requests atomic.Int32
	upgrader := websocket.Upgrader{}
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if requests.Add(1) <= failedAttempts {
			closeWebsocketHandshake(t, w)
			return
		}
		conn, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			t.Errorf("upgrade websocket: %v", err)
			return
		}
		_ = conn.Close()
	}))
	t.Cleanup(server.Close)

	tunnel := newTLSTunnelForTest(t, server)
	conn, err := tunnel.connectWebsocket(t.Context())
	if err != nil {
		t.Fatalf("connect websocket after temporary handshake failures: %v", err)
	}
	_ = conn.Close()

	if got := requests.Load(); got != failedAttempts+1 {
		t.Errorf("server received %d attempts, want %d", got, failedAttempts+1)
	}
}

func TestConnectWebsocketDoesNotRetryBadRequest(t *testing.T) {
	var requests atomic.Int32
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		requests.Add(1)
		http.Error(w, "bad request", http.StatusBadRequest)
	}))
	t.Cleanup(server.Close)

	tunnel := newTLSTunnelForTest(t, server)
	conn, err := tunnel.connectWebsocket(t.Context())
	if err == nil {
		_ = conn.Close()
		t.Fatal("connect websocket succeeded, want HTTP 400 error")
	}
	if got := requests.Load(); got != 1 {
		t.Errorf("server received %d attempts, want 1", got)
	}
}

func TestConnectWebsocketRefreshesAuthOnce(t *testing.T) {
	var requests atomic.Int32
	var refreshes atomic.Int32
	upgrader := websocket.Upgrader{}
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		if r.Header.Get("Authorization") != "Bearer refreshed" {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		conn, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			t.Errorf("upgrade websocket: %v", err)
			return
		}
		_ = conn.Close()
	}))
	t.Cleanup(server.Close)

	tunnel := newTLSTunnelForTest(t, server)
	tunnel.refreshToken = func(context.Context) error {
		refreshes.Add(1)
		tunnel.headersMu.Lock()
		tunnel.headers.Set("Authorization", "Bearer refreshed")
		tunnel.headersMu.Unlock()
		return nil
	}

	conn, err := tunnel.connectWebsocket(t.Context())
	if err != nil {
		t.Fatalf("connect websocket after refreshing token: %v", err)
	}
	_ = conn.Close()
	if got := requests.Load(); got != 2 {
		t.Errorf("server received %d attempts, want 2", got)
	}
	if got := refreshes.Load(); got != 1 {
		t.Errorf("token refreshed %d times, want 1", got)
	}
}

func TestConnectWebsocketCancellationDuringBackoff(t *testing.T) {
	var requests atomic.Int32
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		requests.Add(1)
		closeWebsocketHandshake(t, w)
	}))
	t.Cleanup(server.Close)

	tunnel := newTLSTunnelForTest(t, server)
	tunnel.backoff = time.Hour
	dialed := make(chan error, 1)
	tunnel.dialURL = func(ctx context.Context, dialer *websocket.Dialer, url string, header http.Header) (*websocket.Conn, *http.Response, error) {
		conn, resp, err := dialer.DialContext(ctx, url, header)
		dialed <- err
		return conn, resp, err
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	result := make(chan error, 1)
	go func() {
		_, err := tunnel.connectWebsocket(ctx)
		result <- err
	}()

	if err := <-dialed; err == nil {
		t.Fatal("first websocket dial succeeded, want a closed handshake")
	}
	cancel()
	if err := <-result; !errors.Is(err, context.Canceled) {
		t.Fatalf("connectWebsocket() error = %v, want context cancellation", err)
	}
	if got := requests.Load(); got != 1 {
		t.Errorf("server received %d attempts, want 1", got)
	}
}

func TestHandleConnectionClosesClientOnDialFailure(t *testing.T) {
	clientConn, tunnelConn := net.Pipe()
	defer closeIt(clientConn)

	tunnel := &tunnel{
		wsHost:      "workstation.example",
		maxAttempts: 1,
		dialURL: func(context.Context, *websocket.Dialer, string, http.Header) (*websocket.Conn, *http.Response, error) {
			return nil, nil, errors.New("dial failed")
		},
	}
	tunnel.handleConnection(t.Context(), tunnelConn)

	if _, err := clientConn.Read(make([]byte, 1)); !errors.Is(err, io.EOF) {
		t.Errorf("client connection read error = %v, want EOF", err)
	}
}

func TestHandleConnectionForwardsWebsocketData(t *testing.T) {
	upgrader := websocket.Upgrader{}
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			t.Errorf("upgrade websocket: %v", err)
			return
		}
		defer closeIt(conn)

		messageType, message, err := conn.ReadMessage()
		if err != nil {
			t.Errorf("read websocket message: %v", err)
			return
		}
		if err := conn.WriteMessage(messageType, message); err != nil {
			t.Errorf("echo websocket message: %v", err)
		}
	}))
	t.Cleanup(server.Close)

	clientConn, tunnelConn := net.Pipe()
	t.Cleanup(func() { closeIt(clientConn) })
	tunnel := newTLSTunnelForTest(t, server)
	finished := make(chan struct{})
	go func() {
		tunnel.handleConnection(t.Context(), tunnelConn)
		close(finished)
	}()

	want := []byte("tunnel payload")
	writeResult := make(chan error, 1)
	go func() {
		_, err := clientConn.Write(want)
		writeResult <- err
	}()

	got := make([]byte, len(want))
	if _, err := io.ReadFull(clientConn, got); err != nil {
		t.Fatalf("read echoed TCP payload: %v", err)
	}
	if err := <-writeResult; err != nil {
		t.Fatalf("write TCP payload: %v", err)
	}
	if !bytes.Equal(got, want) {
		t.Errorf("echoed payload = %q, want %q", got, want)
	}

	select {
	case <-finished:
	case <-time.After(2 * time.Second):
		t.Fatal("handleConnection did not stop after the WebSocket server closed")
	}
}

func TestSetAuthTokenReturnsRefreshError(t *testing.T) {
	wantErr := errors.New("token refresh failed")
	tunnel := &tunnel{refreshToken: func(context.Context) error { return wantErr }}

	if err := tunnel.setAuthToken(t.Context()); !errors.Is(err, wantErr) {
		t.Errorf("setAuthToken() error = %v, want %v", err, wantErr)
	}
}

func TestSetAuthTokenRequiresClient(t *testing.T) {
	tunnel := &tunnel{}

	if err := tunnel.setAuthToken(t.Context()); err == nil {
		t.Fatal("setAuthToken() succeeded without a workstation client")
	}
}

func TestSetAuthTokenStoresGeneratedToken(t *testing.T) {
	requests := make(chan *workstationspb.GenerateAccessTokenRequest, 1)
	server := &accessTokenTestServer{requests: requests}
	client, cleanup := setupTestClient(t, server)
	t.Cleanup(cleanup)

	tunnel := &tunnel{client: client, wsName: "test-workstation"}
	if err := tunnel.setAuthToken(t.Context()); err != nil {
		t.Fatalf("setAuthToken() error = %v", err)
	}

	if got := (<-requests).GetWorkstation(); got != "test-workstation" {
		t.Errorf("GenerateAccessToken() workstation = %q, want %q", got, "test-workstation")
	}
	if got := tunnel.authHeaders().Get("Authorization"); got != "Bearer test-access-token" {
		t.Errorf("Authorization header = %q, want %q", got, "Bearer test-access-token")
	}
}

func TestConnectWebsocketAuthRefreshOnlyOnce(t *testing.T) {
	var requests atomic.Int32
	var refreshes atomic.Int32
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		requests.Add(1)
		http.Error(w, "unauthorized", http.StatusUnauthorized)
	}))
	t.Cleanup(server.Close)

	tunnel := newTLSTunnelForTest(t, server)
	tunnel.refreshToken = func(context.Context) error {
		refreshes.Add(1)
		return nil
	}
	if _, err := tunnel.connectWebsocket(t.Context()); err == nil {
		t.Fatal("connectWebsocket() succeeded after repeated unauthorized responses")
	}
	if got := requests.Load(); got != 2 {
		t.Errorf("server received %d attempts, want 2", got)
	}
	if got := refreshes.Load(); got != 1 {
		t.Errorf("token refreshed %d times, want 1", got)
	}
}

func TestConnectWebsocketReturnsAuthRefreshError(t *testing.T) {
	wantErr := errors.New("token refresh failed")
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
	}))
	t.Cleanup(server.Close)

	tunnel := newTLSTunnelForTest(t, server)
	tunnel.refreshToken = func(context.Context) error { return wantErr }
	if _, err := tunnel.connectWebsocket(t.Context()); !errors.Is(err, wantErr) {
		t.Errorf("connectWebsocket() error = %v, want %v", err, wantErr)
	}
}

func TestConnectWebsocketRetriesServiceUnavailableToLimit(t *testing.T) {
	const maxAttempts = 3
	var requests atomic.Int32
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		requests.Add(1)
		http.Error(w, "temporarily unavailable", http.StatusServiceUnavailable)
	}))
	t.Cleanup(server.Close)

	tunnel := newTLSTunnelForTest(t, server)
	tunnel.maxAttempts = maxAttempts
	if _, err := tunnel.connectWebsocket(t.Context()); err == nil {
		t.Fatal("connectWebsocket() succeeded despite repeated HTTP 503 responses")
	}
	if got := requests.Load(); got != maxAttempts {
		t.Errorf("server received %d attempts, want %d", got, maxAttempts)
	}
}

func TestRetryableWebsocketFailure(t *testing.T) {
	tests := []struct {
		name string
		err  error
		resp *http.Response
		want bool
	}{
		{name: "service unavailable", resp: &http.Response{StatusCode: http.StatusServiceUnavailable}, want: true},
		{name: "server error upper bound", resp: &http.Response{StatusCode: 599}, want: true},
		{name: "bad request", resp: &http.Response{StatusCode: http.StatusBadRequest}, want: false},
		{name: "EOF", err: io.EOF, want: true},
		{name: "unexpected EOF", err: io.ErrUnexpectedEOF, want: true},
		{name: "network error", err: &net.OpError{Op: "dial", Net: "tcp", Err: errors.New("connection refused")}, want: true},
		{name: "other error", err: errors.New("invalid URL"), want: false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := retryableWebsocketFailure(tt.err, tt.resp); got != tt.want {
				t.Errorf("retryableWebsocketFailure() = %t, want %t", got, tt.want)
			}
		})
	}
}

func TestRetryDelayCapsAtMaximum(t *testing.T) {
	tests := []struct {
		initial time.Duration
		retry   int
		want    time.Duration
	}{
		{initial: 500 * time.Millisecond, retry: 0, want: 500 * time.Millisecond},
		{initial: 500 * time.Millisecond, retry: 1, want: time.Second},
		{initial: 500 * time.Millisecond, retry: 5, want: websocketMaxRetryBackoff},
		{initial: 5 * time.Second, retry: 2, want: websocketMaxRetryBackoff},
	}
	for _, tt := range tests {
		if got := retryDelay(tt.initial, tt.retry); got != tt.want {
			t.Errorf("retryDelay(%s, %d) = %s, want %s", tt.initial, tt.retry, got, tt.want)
		}
	}
}

func TestDialWebsocketUsesDefaultDialerWhenUnset(t *testing.T) {
	tunnel := &tunnel{
		dialURL: func(_ context.Context, dialer *websocket.Dialer, _ string, _ http.Header) (*websocket.Conn, *http.Response, error) {
			if dialer == nil {
				t.Error("dialWebsocket() passed a nil dialer")
			} else if dialer.HandshakeTimeout != websocketHandshakeTimeout {
				t.Errorf("dialer handshake timeout = %s, want %s", dialer.HandshakeTimeout, websocketHandshakeTimeout)
			}
			return nil, nil, errors.New("intercepted dial")
		},
	}

	_, resp, err := tunnel.dialWebsocket(t.Context(), "wss://workstation.example/_workstation/tcp/22")
	if resp != nil && resp.Body != nil {
		_ = resp.Body.Close()
	}
	if err == nil || err.Error() != "intercepted dial" {
		t.Errorf("dialWebsocket() error = %v, want intercepted dial", err)
	}
}

type accessTokenTestServer struct {
	workstationspb.UnimplementedWorkstationsServer
	requests chan<- *workstationspb.GenerateAccessTokenRequest
}

func (s *accessTokenTestServer) GenerateAccessToken(
	_ context.Context,
	request *workstationspb.GenerateAccessTokenRequest,
) (*workstationspb.GenerateAccessTokenResponse, error) {
	s.requests <- request
	return &workstationspb.GenerateAccessTokenResponse{AccessToken: "test-access-token"}, nil
}

func closeWebsocketHandshake(t *testing.T, w http.ResponseWriter) {
	t.Helper()
	hijacker, ok := w.(http.Hijacker)
	if !ok {
		t.Error("response writer does not support hijacking")
		return
	}
	conn, _, err := hijacker.Hijack()
	if err != nil {
		t.Errorf("hijack response connection: %v", err)
		return
	}
	_ = conn.Close()
}

func newTLSTunnelForTest(t *testing.T, server *httptest.Server) *tunnel {
	t.Helper()
	transport, ok := server.Client().Transport.(*http.Transport)
	if !ok || transport.TLSClientConfig == nil {
		t.Fatal("TLS test server has no configured HTTP transport")
	}
	dialer := newWebsocketDialer()
	dialer.Proxy = nil
	dialer.TLSClientConfig = transport.TLSClientConfig.Clone()
	return &tunnel{
		wsHost:      strings.TrimPrefix(server.URL, "https://"),
		headers:     make(http.Header),
		dialer:      dialer,
		maxAttempts: websocketMaxAttempts,
		backoff:     time.Millisecond,
	}
}
