package collector

import (
	"context"
	"encoding/binary"
	"io"
	"net"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/elevarq/signals/internal/config"
)

// PostgreSQL-path tests for the explicit TLS opt-out and the no-downgrade
// guarantee (CCF-R009, INV-CCF-04; customer-config-facade.md, #1028).
// TC-CCF-11 (c). Real listeners, no live PostgreSQL server needed: the
// assertions ride on the first bytes of the PostgreSQL startup protocol —
// an SSLRequest is length=8 + code 80877103; a plaintext StartupMessage
// carries protocol version 196608 (3.0).

const (
	pgSSLRequestCode     = 80877103
	pgProtocolVersion30  = 196608
	pgListenerDialBudget = 5 * time.Second
)

// pgFirstRequest accepts ONE connection on ln and reports the first request
// code the client sends (SSLRequest vs StartupMessage protocol version). When
// answerSSL is non-zero it is written as the single-byte SSLRequest response
// ('N' = server refuses TLS), after which the handler reports via extraC how
// many further bytes the client sent (a downgrade would send a plaintext
// startup; a correct client sends nothing and disconnects).
func pgFirstRequest(t *testing.T, ln net.Listener, answerSSL byte) (codeC chan uint32, extraC chan int) {
	t.Helper()
	codeC = make(chan uint32, 1)
	extraC = make(chan int, 1)
	go func() {
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		defer func() { _ = conn.Close() }()
		_ = conn.SetDeadline(time.Now().Add(pgListenerDialBudget))
		head := make([]byte, 8)
		if _, err := io.ReadFull(conn, head); err != nil {
			return
		}
		codeC <- binary.BigEndian.Uint32(head[4:8])
		if answerSSL != 0 {
			if _, err := conn.Write([]byte{answerSSL}); err != nil {
				return
			}
			// Count any post-refusal bytes: a silent downgrade would show up
			// here as a plaintext StartupMessage.
			n, _ := conn.Read(make([]byte, 64))
			extraC <- n
		}
	}()
	return codeC, extraC
}

func pgTargetFor(t *testing.T, addr, sslmode string) config.TargetConfig {
	t.Helper()
	host, portStr, err := net.SplitHostPort(addr)
	if err != nil {
		t.Fatalf("split addr: %v", err)
	}
	port, err := strconv.Atoi(portStr)
	if err != nil {
		t.Fatalf("port: %v", err)
	}
	return config.TargetConfig{
		Name: "t", Host: host, Port: port, DBName: "postgres", User: "u",
		SSLMode: sslmode, Enabled: true,
	}
}

// TC-CCF-11 (c): sslmode=disable produces a genuinely plaintext pgx config —
// no TLS config, no sslrootcert — and on the wire the client's FIRST bytes are
// a plaintext StartupMessage, never an SSLRequest (no opportunistic TLS).
func TestBuildConnConfig_TLSDisabledPlaintext(t *testing.T) {
	tgt := config.TargetConfig{
		Name: "legacy", Host: "pg-old.internal", Port: 5432, DBName: "d", User: "u",
		SSLMode: "disable", TLSExplicitlyDisabled: true, Enabled: true,
	}
	cfg, err := BuildConnConfig(tgt)
	if err != nil {
		t.Fatalf("BuildConnConfig: %v", err)
	}
	if cfg.TLSConfig != nil {
		t.Error("sslmode=disable must yield a nil TLSConfig (plaintext, no negotiation)")
	}
	if len(cfg.Fallbacks) != 0 {
		t.Errorf("sslmode=disable must carry no fallback configs (got %d) — nothing to upgrade to", len(cfg.Fallbacks))
	}
	if strings.Contains(cfg.ConnString(), "sslrootcert") {
		t.Error("sslmode=disable must not carry an sslrootcert parameter")
	}
}

func TestPGDisableSendsPlaintextStartup(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	defer ln.Close()
	codeC, _ := pgFirstRequest(t, ln, 0)

	cfg, err := BuildConnConfig(pgTargetFor(t, ln.Addr().String(), "disable"))
	if err != nil {
		t.Fatalf("BuildConnConfig: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), pgListenerDialBudget)
	defer cancel()
	// The fake server never completes authentication, so the connect fails —
	// what matters is what the client SENT first.
	if _, err := pgx.ConnectConfig(ctx, cfg); err == nil {
		t.Fatal("connect against the fake server should fail (it never authenticates)")
	}

	select {
	case code := <-codeC:
		if code == pgSSLRequestCode {
			t.Fatal("sslmode=disable sent an SSLRequest — the connection is not genuinely plaintext")
		}
		if code != pgProtocolVersion30 {
			t.Fatalf("first request code = %d, want plaintext StartupMessage protocol %d", code, pgProtocolVersion30)
		}
	case <-time.After(pgListenerDialBudget):
		t.Fatal("client never sent a startup request")
	}
}

// TC-CCF-11 (c), no-downgrade: a verify-full target against a server that
// refuses TLS ('N' to the SSLRequest) FAILS — pgx sends the SSLRequest, gets
// the refusal, and sends NOTHING further (no plaintext startup, no fallback).
func TestPGVerifyFullRefusesPlaintextServer(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	defer ln.Close()
	codeC, extraC := pgFirstRequest(t, ln, 'N')

	cfg, err := BuildConnConfig(pgTargetFor(t, ln.Addr().String(), "verify-full"))
	if err != nil {
		t.Fatalf("BuildConnConfig: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), pgListenerDialBudget)
	defer cancel()
	if _, err := pgx.ConnectConfig(ctx, cfg); err == nil {
		t.Fatal("verify-full against a TLS-refusing (plaintext-only) server must fail loud")
	}

	select {
	case code := <-codeC:
		if code != pgSSLRequestCode {
			t.Fatalf("first request code = %d, want SSLRequest %d", code, pgSSLRequestCode)
		}
	case <-time.After(pgListenerDialBudget):
		t.Fatal("client never sent the SSLRequest")
	}
	select {
	case n := <-extraC:
		if n != 0 {
			t.Fatalf("client sent %d bytes AFTER the server refused TLS — a silent plaintext downgrade", n)
		}
	case <-time.After(pgListenerDialBudget):
		t.Fatal("listener never reported the post-refusal read")
	}
}
