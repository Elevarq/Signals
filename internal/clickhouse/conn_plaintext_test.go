package clickhouse

import (
	"context"
	"net"
	"strconv"
	"sync"
	"testing"
	"time"
)

// Plaintext / no-downgrade tests for the explicit TLS opt-out (CCF-R009,
// INV-CCF-04; customer-config-facade.md, Elevarq/Signals#1028). TC-CCF-11 (c).
// Complements conn_tls_test.go: TC-CCH-01 already pins disable -> nil
// tls.Config; these prove the WIRE consequences with real listeners —
// disable sends a plaintext native hello (never a TLS ClientHello), and
// verify-full against a plaintext-only server fails loud instead of
// downgrading.

const tlsRecordHandshake = 0x16 // first byte of every TLS ClientHello

func chConnFor(t *testing.T, addr, mode string) ConnConfig {
	t.Helper()
	host, portStr, err := net.SplitHostPort(addr)
	if err != nil {
		t.Fatalf("split: %v", err)
	}
	port, err := strconv.Atoi(portStr)
	if err != nil {
		t.Fatalf("port: %v", err)
	}
	return ConnConfig{
		Host: host, Port: port, User: "u", Password: "pw",
		TLSMode: mode, ConnectTimeout: 3 * time.Second, QueryTimeout: 3 * time.Second,
	}
}

// TC-CCF-11 (c): sslmode=disable dials PLAINTEXT — the first byte the server
// receives is the native-protocol client hello, never a TLS handshake record.
func TestOpen_DisableSendsPlaintextHello(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	defer ln.Close()
	firstC := make(chan byte, 1)
	go func() {
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		defer func() { _ = conn.Close() }()
		_ = conn.SetDeadline(time.Now().Add(5 * time.Second))
		b := make([]byte, 1)
		if _, err := conn.Read(b); err != nil {
			return
		}
		firstC <- b[0]
	}()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	// The fake server never answers the native handshake; Open must fail —
	// the assertion is the first byte the client SENT.
	if _, err := Open(ctx, chConnFor(t, ln.Addr().String(), "disable")); err == nil {
		t.Fatal("Open against the silent fake server should fail")
	}

	select {
	case b := <-firstC:
		if b == tlsRecordHandshake {
			t.Fatal("sslmode=disable sent a TLS handshake record — the connection is not genuinely plaintext")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("client never sent its native hello")
	}
}

// TC-CCF-11 (c), no-downgrade: verify-full against a plaintext-only server
// (one that answers with non-TLS bytes) fails loud. Every connection attempt
// the client makes must OPEN with a TLS handshake record — a downgrade would
// show up as a connection whose first byte is a plaintext native hello.
func TestOpen_VerifyFullRefusesPlaintextServer(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	defer ln.Close()
	var mu sync.Mutex
	var firstBytes []byte
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go func(c net.Conn) {
				defer func() { _ = c.Close() }()
				_ = c.SetDeadline(time.Now().Add(5 * time.Second))
				b := make([]byte, 1)
				if _, err := c.Read(b); err != nil {
					return
				}
				mu.Lock()
				firstBytes = append(firstBytes, b[0])
				mu.Unlock()
				// A plaintext-only server: answer with native-protocol bytes,
				// which collapses the client's TLS handshake.
				_, _ = c.Write([]byte("NOT-A-TLS-SERVER\n"))
			}(conn)
		}
	}()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if _, err := Open(ctx, chConnFor(t, ln.Addr().String(), "verify-full")); err == nil {
		t.Fatal("verify-full against a plaintext-only server must fail loud")
	}

	mu.Lock()
	defer mu.Unlock()
	if len(firstBytes) == 0 {
		t.Fatal("the client never attempted a connection")
	}
	for i, b := range firstBytes {
		if b != tlsRecordHandshake {
			t.Fatalf("connection attempt %d opened with byte %#x — a plaintext hello instead of a TLS handshake (silent downgrade)", i, b)
		}
	}
}
