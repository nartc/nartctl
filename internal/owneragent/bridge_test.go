package owneragent

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"net"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/agent"
)

func TestFilteredAgentExposesOnlyPinnedSigner(t *testing.T) {
	selectedPrivate, selected := generatedSigner(t)
	unrelatedPrivate, unrelated := generatedSigner(t)
	keyring := agent.NewKeyring()
	if err := keyring.Add(agent.AddedKey{PrivateKey: selectedPrivate, Comment: "tower-github"}); err != nil {
		t.Fatal(err)
	}
	if err := keyring.Add(agent.AddedKey{PrivateKey: unrelatedPrivate, Comment: "unrelated"}); err != nil {
		t.Fatal(err)
	}
	extended, ok := keyring.(agent.ExtendedAgent)
	if !ok {
		t.Fatal("test keyring does not implement ExtendedAgent")
	}
	filtered, err := newFilteredAgent(extended, ssh.FingerprintSHA256(selected.PublicKey()))
	if err != nil {
		t.Fatal(err)
	}
	keys, err := filtered.List()
	if err != nil {
		t.Fatal(err)
	}
	if len(keys) != 1 || keys[0].Comment != "tower-github" {
		t.Fatalf("unexpected filtered identities: %#v", keys)
	}
	public, err := ssh.ParsePublicKey(keys[0].Blob)
	if err != nil {
		t.Fatal(err)
	}
	data := []byte("bounded authentication payload")
	signature, err := filtered.Sign(public, data)
	if err != nil {
		t.Fatal(err)
	}
	if err := selected.PublicKey().Verify(data, signature); err != nil {
		t.Fatalf("verify selected signature: %v", err)
	}
	if _, err := filtered.Sign(unrelated.PublicKey(), data); err == nil {
		t.Fatal("unrelated identity was allowed to sign")
	}
	if _, err := filtered.Sign(public, make([]byte, maximumAgentSignPayloadBytes+1)); err == nil {
		t.Fatal("oversized signing payload was allowed")
	}
	signers, err := filtered.Signers()
	if err != nil || len(signers) != 1 || ssh.FingerprintSHA256(signers[0].PublicKey()) != ssh.FingerprintSHA256(selected.PublicKey()) {
		t.Fatalf("unexpected filtered signers: count=%d err=%v", len(signers), err)
	}
	if err := filtered.RemoveAll(); err == nil {
		t.Fatal("identity mutation was allowed")
	}
	upstreamKeys, err := keyring.List()
	if err != nil || len(upstreamKeys) != 2 {
		t.Fatalf("upstream identities changed: keys=%d err=%v", len(upstreamKeys), err)
	}
}

func TestBridgeStartsBeforeOwnerAgentAndRecoversWhenItAppears(t *testing.T) {
	directory := shortTempDirectory(t)
	upstreamPath := filepath.Join(directory, "owner.sock")
	filteredPath := filepath.Join(directory, "filtered.sock")
	private, signer := generatedSigner(t)

	ctx, cancel := context.WithCancel(context.Background())
	serveDone := make(chan error, 1)
	go func() {
		serveDone <- (Server{
			UpstreamSocket: upstreamPath, SocketPath: filteredPath,
			PublicKeyFingerprint: ssh.FingerprintSHA256(signer.PublicKey()),
			DialTimeout:          100 * time.Millisecond, ConnectionTimeout: 5 * time.Second,
			MaximumConnections: 2,
		}).Serve(ctx)
	}()
	waitForPathOrServerExit(t, filteredPath, serveDone)
	info, err := os.Lstat(filteredPath)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o660 || info.Mode()&os.ModeSocket == 0 {
		t.Fatalf("unexpected filtered socket mode: %v", info.Mode())
	}

	connection, err := net.Dial("unix", filteredPath)
	if err != nil {
		t.Fatal(err)
	}
	_, err = agent.NewClient(connection).List()
	_ = connection.Close()
	if err == nil {
		t.Fatal("missing owner agent unexpectedly served identities")
	}

	keyring := agent.NewKeyring()
	if err := keyring.Add(agent.AddedKey{PrivateKey: private, Comment: "tower-github"}); err != nil {
		t.Fatal(err)
	}
	stopUpstream := serveAgentSocket(t, upstreamPath, keyring)
	defer stopUpstream()

	connection, err = net.Dial("unix", filteredPath)
	if err != nil {
		t.Fatal(err)
	}
	client := agent.NewClient(connection)
	keys, err := client.List()
	if err != nil {
		t.Fatal(err)
	}
	if len(keys) != 1 || ssh.FingerprintSHA256(keys[0]) != ssh.FingerprintSHA256(signer.PublicKey()) {
		t.Fatalf("unexpected bridged identities: %#v", keys)
	}
	_ = connection.Close()

	cancel()
	select {
	case err := <-serveDone:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("bridge did not stop after cancellation")
	}
	if _, err := os.Lstat(filteredPath); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("filtered socket was retained after shutdown: %v", err)
	}
}

func generatedSigner(t *testing.T) (ed25519.PrivateKey, ssh.Signer) {
	t.Helper()
	_, private, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	signer, err := ssh.NewSignerFromKey(private)
	if err != nil {
		t.Fatal(err)
	}
	return private, signer
}

func shortTempDirectory(t *testing.T) string {
	t.Helper()
	directory, err := os.MkdirTemp("/tmp", "oa-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(directory) })
	return directory
}

func waitForPathOrServerExit(t *testing.T, path string, serveDone <-chan error) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if _, err := os.Lstat(path); err == nil {
			return
		}
		select {
		case err := <-serveDone:
			t.Fatalf("server stopped before creating %s: %v", path, err)
		default:
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("path %s did not appear", path)
}

func serveAgentSocket(t *testing.T, path string, keyring agent.Agent) func() {
	t.Helper()
	listener, err := net.Listen("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	var connections sync.WaitGroup
	go func() {
		for {
			connection, err := listener.Accept()
			if err != nil {
				return
			}
			connections.Add(1)
			go func() {
				defer connections.Done()
				_ = agent.ServeAgent(keyring, connection)
				_ = connection.Close()
			}()
		}
	}()
	return func() {
		_ = listener.Close()
		connections.Wait()
	}
}
