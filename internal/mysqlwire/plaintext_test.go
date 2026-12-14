package mysqlwire

import (
	"context"
	"encoding/binary"
	"io"
	"net"
	"strconv"
	"strings"
	"testing"
	"time"
)

// Plaintext / no-downgrade tests for the explicit TLS opt-out (CCF-R009,
// INV-CCF-04; customer-config-facade.md, Elevarq/Signals#1028). TC-CCF-11 (c).
// A minimal fake MySQL server speaks just enough of the wire protocol — the
// HandshakeV10 greeting — to observe the client's TLS decision:
//
//   - driver TLS key "false" (sslmode=disable): the client answers a
//     TLS-capable server with a PLAINTEXT HandshakeResponse whose CLIENT_SSL
//     capability bit is unset — TLS is never negotiated, even when offered.
//   - a required-TLS key against a server WITHOUT the CLIENT_SSL capability:
//     the driver fails loud (ErrNoTLS) and sends nothing — no plaintext
//     fallback, no 'prefer'-style downgrade.

const (
	mysqlCapProtocol41 = 0x0200
	mysqlCapSSL        = 0x0800
	mysqlCapSecureConn = 0x8000
	mysqlCapPluginAuth = 0x0008 // upper 16 bits of CLIENT_PLUGIN_AUTH (1<<19)
)

// mysqlGreeting builds a HandshakeV10 packet (3-byte LE length + seq 0 +
// payload), advertising CLIENT_SSL only when offerSSL is set.
func mysqlGreeting(offerSSL bool) []byte {
	payload := []byte{10}                                  // protocol version
	payload = append(payload, []byte("8.0.0-fake\x00")...) // server version
	payload = append(payload, 1, 0, 0, 0)                  // connection id
	payload = append(payload, []byte("abcdefgh")...)       // auth-plugin-data part 1
	payload = append(payload, 0)                           // filler
	capLow := uint16(mysqlCapProtocol41 | mysqlCapSecureConn)
	if offerSSL {
		capLow |= mysqlCapSSL
	}
	payload = append(payload, byte(capLow), byte(capLow>>8))
	payload = append(payload, 0x21)       // charset
	payload = append(payload, 0x02, 0x00) // status flags
	capHigh := uint16(mysqlCapPluginAuth)
	payload = append(payload, byte(capHigh), byte(capHigh>>8))
	payload = append(payload, 21)                            // auth-plugin-data length
	payload = append(payload, make([]byte, 10)...)           // reserved
	payload = append(payload, []byte("ijklmnopqrst\x00")...) // auth-plugin-data part 2
	payload = append(payload, []byte("mysql_native_password\x00")...)

	pkt := []byte{byte(len(payload)), byte(len(payload) >> 8), byte(len(payload) >> 16), 0}
	return append(pkt, payload...)
}

// startFakeMySQL serves ONE connection: it writes the greeting, then reads the
// client's next packet (if any) and reports its payload on respC — a plaintext
// HandshakeResponse starts with the 4-byte client capability flags; a TLS
// upgrade would instead arrive as a short SSL-request packet with CLIENT_SSL
// set (followed by a TLS ClientHello). A read of zero bytes (EOF) reports nil.
func startFakeMySQL(t *testing.T, offerSSL bool) (addr string, respC chan []byte) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	respC = make(chan []byte, 1)
	go func() {
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		defer func() { _ = conn.Close() }()
		_ = conn.SetDeadline(time.Now().Add(5 * time.Second))
		if _, err := conn.Write(mysqlGreeting(offerSSL)); err != nil {
			return
		}
		head := make([]byte, 4)
		if _, err := io.ReadFull(conn, head); err != nil {
			respC <- nil // client sent nothing (fail-loud path)
			return
		}
		n := int(head[0]) | int(head[1])<<8 | int(head[2])<<16
		payload := make([]byte, n)
		if _, err := io.ReadFull(conn, payload); err != nil {
			respC <- nil
			return
		}
		respC <- payload
	}()
	return ln.Addr().String(), respC
}

func connFor(t *testing.T, addr, tlsKey string) ConnConfig {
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
		TLS: tlsKey, ConnectTimeout: 3 * time.Second, QueryTimeout: 3 * time.Second,
	}
}

// TC-CCF-11 (c): the "false" driver key (sslmode=disable) never negotiates TLS
// — even against a server that OFFERS it, the client's HandshakeResponse is a
// plaintext packet with the CLIENT_SSL capability bit unset.
func TestOpen_TLSFalseNeverNegotiatesTLS(t *testing.T) {
	addr, respC := startFakeMySQL(t, true /* server offers TLS */)

	c := connFor(t, addr, "false")
	// resolveTLS must pass "false" straight through — no registered TLS config.
	key, err := c.resolveTLS()
	if err != nil {
		t.Fatalf("resolveTLS: %v", err)
	}
	if key != "false" {
		t.Fatalf("resolved driver key = %q, want \"false\" passthrough", key)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	// The fake server never completes authentication; Open must fail — the
	// assertion is what the client SENT.
	if _, err := Open(ctx, c); err == nil {
		t.Fatal("Open against the fake server should fail (it never authenticates)")
	}

	select {
	case payload := <-respC:
		if payload == nil {
			t.Fatal("client sent no handshake response")
		}
		if len(payload) < 4 {
			t.Fatalf("handshake response too short: %d bytes", len(payload))
		}
		flags := binary.LittleEndian.Uint32(payload[:4])
		if flags&mysqlCapSSL != 0 {
			t.Fatal("client set CLIENT_SSL in its handshake response — TLS was negotiated despite tls=false")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("fake server never reported the client response")
	}
}

// TC-CCF-11 (c), no-downgrade: a required-TLS connection against a server
// WITHOUT the CLIENT_SSL capability (a plaintext-only server) fails loud and
// sends NOTHING — never a plaintext handshake fallback.
func TestOpen_TLSRequiredRefusesPlaintextServer(t *testing.T) {
	addr, respC := startFakeMySQL(t, false /* server cannot speak TLS */)

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_, err := Open(ctx, connFor(t, addr, "true"))
	if err == nil {
		t.Fatal("required TLS against a plaintext-only server must fail loud")
	}
	if !strings.Contains(err.Error(), "TLS requested but server does not support TLS") {
		t.Errorf("error should be the driver's loud no-TLS refusal, got: %v", err)
	}

	select {
	case payload := <-respC:
		if payload != nil {
			t.Fatalf("client sent %d bytes to a TLS-incapable server — a plaintext downgrade", len(payload))
		}
	case <-time.After(5 * time.Second):
		t.Fatal("fake server never reported the post-greeting read")
	}
}
