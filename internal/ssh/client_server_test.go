package ssh

import (
	"bufio"
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	cryptossh "golang.org/x/crypto/ssh"
)

const testKeyPassphrase = "test passphrase"

type testSSHServer struct {
	listener        net.Listener
	done            chan struct{}
	closeOnce       sync.Once
	clientKey       cryptossh.PublicKey
	mu              sync.Mutex
	uploaded        []byte
	uploadPerms     string
	commands        []string
	downloadContent []byte
}

func startTestSSHServer(t *testing.T, clientKey cryptossh.PublicKey) *testSSHServer {
	t.Helper()
	_, hostKey, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	hostSigner, err := cryptossh.NewSignerFromKey(hostKey)
	if err != nil {
		t.Fatal(err)
	}
	listener, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	server := &testSSHServer{
		listener:        listener,
		done:            make(chan struct{}),
		clientKey:       clientKey,
		downloadContent: []byte("downloaded over scp\n"),
	}
	config := &cryptossh.ServerConfig{
		PublicKeyCallback: func(_ cryptossh.ConnMetadata, key cryptossh.PublicKey) (*cryptossh.Permissions, error) {
			if bytes.Equal(key.Marshal(), clientKey.Marshal()) {
				return &cryptossh.Permissions{}, nil
			}
			return nil, errors.New("unexpected public key")
		},
	}
	config.AddHostKey(hostSigner)
	go server.accept(config)
	t.Cleanup(server.close)
	return server
}

func (s *testSSHServer) addr() string {
	return s.listener.Addr().String()
}

func (s *testSSHServer) close() {
	s.closeOnce.Do(func() {
		_ = s.listener.Close()
		<-s.done
	})
}

func (s *testSSHServer) accept(config *cryptossh.ServerConfig) {
	defer close(s.done)
	for {
		conn, err := s.listener.Accept()
		if err != nil {
			return
		}
		go s.serveConnection(conn, config)
	}
}

func (s *testSSHServer) serveConnection(conn net.Conn, config *cryptossh.ServerConfig) {
	_ = conn.SetDeadline(time.Now().Add(15 * time.Second))
	serverConn, channels, requests, err := cryptossh.NewServerConn(conn, config)
	if err != nil {
		_ = conn.Close()
		return
	}
	_ = conn.SetDeadline(time.Now().Add(15 * time.Second))
	go cryptossh.DiscardRequests(requests)
	defer serverConn.Close()
	for newChannel := range channels {
		if newChannel.ChannelType() != "session" {
			_ = newChannel.Reject(cryptossh.UnknownChannelType, "unsupported channel type")
			continue
		}
		channel, channelRequests, err := newChannel.Accept()
		if err != nil {
			return
		}
		go s.serveSession(channel, channelRequests)
	}
}

func (s *testSSHServer) serveSession(channel cryptossh.Channel, requests <-chan *cryptossh.Request) {
	defer channel.Close()
	for request := range requests {
		if request.Type != "exec" {
			_ = request.Reply(false, nil)
			continue
		}
		var payload struct{ Command string }
		if err := cryptossh.Unmarshal(request.Payload, &payload); err != nil {
			_ = request.Reply(false, nil)
			return
		}
		if err := request.Reply(true, nil); err != nil {
			return
		}
		status := uint32(0)
		switch {
		case strings.HasPrefix(payload.Command, "scp -qt "):
			if err := s.receiveSCPFile(channel); err != nil {
				_, _ = fmt.Fprintf(channel, "\x01%s\n", err)
				status = 1
			}
		case strings.HasPrefix(payload.Command, "scp -f "):
			if err := s.sendSCPFile(channel); err != nil {
				_, _ = fmt.Fprintf(channel, "\x01%s\n", err)
				status = 1
			}
		case strings.HasPrefix(payload.Command, "echo "):
			_, _ = fmt.Fprintln(channel, strings.TrimPrefix(payload.Command, "echo "))
		case strings.HasPrefix(payload.Command, "chmod "):
			s.mu.Lock()
			s.commands = append(s.commands, payload.Command)
			s.mu.Unlock()
		default:
			_, _ = fmt.Fprintf(channel, "unsupported command: %s\n", payload.Command)
			status = 1
		}
		_, _ = channel.SendRequest("exit-status", false, cryptossh.Marshal(&struct{ Status uint32 }{status}))
		return
	}
}

func (s *testSSHServer) receiveSCPFile(channel cryptossh.Channel) error {
	reader := bufio.NewReader(channel)
	header, err := reader.ReadString('\n')
	if err != nil {
		return fmt.Errorf("reading scp header: %w", err)
	}
	fields := strings.Fields(strings.TrimSpace(header))
	if len(fields) != 3 || !strings.HasPrefix(fields[0], "C") {
		return fmt.Errorf("invalid scp header %q", header)
	}
	size, err := strconv.ParseInt(fields[1], 10, 64)
	if err != nil || size < 0 {
		return fmt.Errorf("invalid scp file size %q", fields[1])
	}
	if _, err := channel.Write([]byte{0}); err != nil {
		return err
	}
	data := make([]byte, size)
	if _, err := io.ReadFull(reader, data); err != nil {
		return fmt.Errorf("reading scp file data: %w", err)
	}
	if status, err := reader.ReadByte(); err != nil || status != 0 {
		return fmt.Errorf("reading scp file terminator: status %d, error %w", status, err)
	}
	if _, err := channel.Write([]byte{0}); err != nil {
		return err
	}
	s.mu.Lock()
	s.uploaded = data
	s.uploadPerms = strings.TrimPrefix(fields[0], "C")
	s.mu.Unlock()
	return nil
}

func (s *testSSHServer) sendSCPFile(channel cryptossh.Channel) error {
	reader := bufio.NewReader(channel)
	if status, err := reader.ReadByte(); err != nil || status != 0 {
		return fmt.Errorf("reading initial scp acknowledgement: status %d, error %w", status, err)
	}
	s.mu.Lock()
	data := append([]byte(nil), s.downloadContent...)
	s.mu.Unlock()
	if _, err := fmt.Fprintf(channel, "C0644 %d download.txt\n", len(data)); err != nil {
		return err
	}
	if status, err := reader.ReadByte(); err != nil || status != 0 {
		return fmt.Errorf("reading scp header acknowledgement: status %d, error %w", status, err)
	}
	if _, err := channel.Write(data); err != nil {
		return err
	}
	if status, err := reader.ReadByte(); err != nil || status != 0 {
		return fmt.Errorf("reading scp data acknowledgement: status %d, error %w", status, err)
	}
	return nil
}

func userKeyPair(t *testing.T) (ed25519.PrivateKey, cryptossh.PublicKey) {
	t.Helper()
	publicKey, privateKey, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	sshPublicKey, err := cryptossh.NewPublicKey(publicKey)
	if err != nil {
		t.Fatal(err)
	}
	return privateKey, sshPublicKey
}

func writePrivateKey(t *testing.T, key ed25519.PrivateKey) string {
	t.Helper()
	block, err := cryptossh.MarshalPrivateKey(key, "test key")
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "id_ed25519")
	if err := os.WriteFile(path, pem.EncodeToMemory(block), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestClientExecuteAndSCP(t *testing.T) {
	t.Setenv("SSH_AUTH_SOCK", "")
	privateKey, publicKey := userKeyPair(t)
	server := startTestSSHServer(t, publicKey)
	server.downloadContent = []byte("downloaded over scp\n")
	keyPath := writePrivateKey(t, privateKey)

	client, err := NewClient(server.addr(), "tester", keyPath, 5*time.Second)
	if err != nil {
		t.Fatalf("NewClient() error = %v", err)
	}
	if entry := client.KnownHostsEntry(); entry == "" {
		t.Fatal("KnownHostsEntry() returned empty string")
	}
	output, err := client.Execute("echo hello from ssh")
	if err != nil {
		t.Fatalf("Execute() error = %v", err)
	}
	if output != "hello from ssh\n" {
		t.Errorf("Execute() output = %q, want %q", output, "hello from ssh\n")
	}

	localUpload := filepath.Join(t.TempDir(), "upload.txt")
	if err := os.WriteFile(localUpload, []byte("uploaded over scp\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := client.UploadFile(localUpload, "/remote/upload.txt", "0640"); err != nil {
		t.Fatalf("UploadFile() error = %v", err)
	}
	server.mu.Lock()
	gotUpload := string(server.uploaded)
	gotPermissions := server.uploadPerms
	commands := append([]string(nil), server.commands...)
	server.mu.Unlock()
	if gotUpload != "uploaded over scp\n" || gotPermissions != "0640" {
		t.Errorf("uploaded content/permissions = (%q, %q)", gotUpload, gotPermissions)
	}
	if len(commands) != 1 || commands[0] != "chmod 0640 /remote/upload.txt" {
		t.Errorf("commands after upload = %v, want chmod", commands)
	}

	localDownload := filepath.Join(t.TempDir(), "download.txt")
	if err := client.DownloadFile("/remote/download.txt", localDownload, "0600"); err != nil {
		t.Fatalf("DownloadFile() error = %v", err)
	}
	data, err := os.ReadFile(localDownload)
	if err != nil {
		t.Fatalf("reading downloaded file: %v", err)
	}
	if string(data) != "downloaded over scp\n" {
		t.Errorf("downloaded content = %q", data)
	}

	client.Close()
	if _, err := client.Execute("echo after close"); err == nil {
		t.Error("Execute() after Close() succeeded, want error")
	}
	if err := client.UploadFile(filepath.Join(t.TempDir(), "missing"), "/remote/missing", "0600"); err == nil {
		t.Error("UploadFile(missing) succeeded, want error")
	}
	if err := client.DownloadFile("/remote/file", filepath.Join(t.TempDir(), "missing", "file"), "0600"); err == nil {
		t.Error("DownloadFile(invalid local path) succeeded, want error")
	}
}

func TestNewClientErrorsAndGetHostKey(t *testing.T) {
	t.Setenv("SSH_AUTH_SOCK", "")
	privateKey, publicKey := userKeyPair(t)
	server := startTestSSHServer(t, publicKey)
	keyPath := writePrivateKey(t, privateKey)
	if _, err := NewClient(server.addr(), "tester", filepath.Join(t.TempDir(), "missing-key"), time.Second); err == nil {
		t.Fatal("NewClient(missing key) succeeded, want error")
	}
	keys, err := GetHostKey(server.addr(), 5*time.Second)
	if err != nil {
		t.Fatalf("GetHostKey() error = %v", err)
	}
	if len(keys) != 2 || !strings.Contains(keys[0], "ssh-ed25519") || !strings.Contains(keys[1], "ssh-ed25519") {
		t.Errorf("GetHostKey() = %v, want two host key entries", keys)
	}
	if _, err := GetHostKey("127.0.0.1:1", 100*time.Millisecond); err == nil {
		t.Error("GetHostKey(unreachable) succeeded, want error")
	}

	otherPrivateKey, _ := userKeyPair(t)
	otherKeyPath := writePrivateKey(t, otherPrivateKey)
	if _, err := NewClient(server.addr(), "tester", otherKeyPath, time.Second); err == nil {
		t.Error("NewClient(rejected key) succeeded, want authentication error")
	}
	if _, err := NewClient("127.0.0.1:1", "tester", keyPath, 100*time.Millisecond); err == nil {
		t.Error("NewClient(unreachable) succeeded, want error")
	}
}

func TestPassphraseHelpers(t *testing.T) {
	t.Setenv("SSH_AUTH_SOCK", "")
	privateKey, _ := userKeyPair(t)
	plainPath := writePrivateKey(t, privateKey)
	encryptedBytes := func() []byte {
		block, err := cryptossh.MarshalPrivateKeyWithPassphrase(privateKey, "encrypted test key", []byte(testKeyPassphrase))
		if err != nil {
			t.Fatal(err)
		}
		return pem.EncodeToMemory(block)
	}()
	encryptedPath := filepath.Join(t.TempDir(), "encrypted_key")
	if err := os.WriteFile(encryptedPath, encryptedBytes, 0o600); err != nil {
		t.Fatal(err)
	}

	if needs, err := NeedsPassphrase(plainPath); err != nil || needs {
		t.Errorf("NeedsPassphrase(plain) = (%v, %v), want (false, nil)", needs, err)
	}
	if needs, err := NeedsPassphrase(encryptedPath); err != nil || !needs {
		t.Errorf("NeedsPassphrase(encrypted) = (%v, %v), want (true, nil)", needs, err)
	}
	if _, err := NeedsPassphrase(filepath.Join(t.TempDir(), "missing")); err == nil {
		t.Error("NeedsPassphrase(missing) succeeded, want error")
	}

	auth, err := evaluateAuthMethodWithPassphrase(encryptedBytes, encryptedPath, []byte(testKeyPassphrase))
	if err != nil || len(auth) != 1 {
		t.Errorf("evaluateAuthMethod(correct passphrase) = (%d auth methods, %v)", len(auth), err)
	}
	auth, err = evaluateAuthMethodWithPassphrase(encryptedBytes, encryptedPath, []byte("wrong"))
	if err == nil || auth != nil {
		t.Errorf("evaluateAuthMethod(wrong passphrase) = (%v, %v), want error", auth, err)
	}
	plainBytes, err := os.ReadFile(plainPath)
	if err != nil {
		t.Fatal(err)
	}
	if auth, err := evaluateAuthMethodWithPassphrase(plainBytes, plainPath, nil); err != nil || len(auth) != 1 {
		t.Errorf("evaluateAuthMethod(plain key) = (%d auth methods, %v)", len(auth), err)
	}
	if auth, err := evaluateAuthMethodWithPassphrase([]byte("not a private key"), "bad-key", nil); err == nil || auth != nil {
		t.Errorf("evaluateAuthMethod(invalid key) = (%v, %v), want error", auth, err)
	}

	t.Setenv("SSH_AUTH_SOCK", filepath.Join(t.TempDir(), "missing-agent.sock"))
	if _, err := evaluateAuthMethodWithPassphrase(plainBytes, plainPath, nil); err == nil {
		t.Error("evaluateAuthMethod(unavailable agent) succeeded, want error")
	}
}
