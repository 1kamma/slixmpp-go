package xmpp

import (
	"context"
	"crypto/sha1" // #nosec G505 -- XEP-0114 mandates SHA-1.
	"encoding/base64"
	"encoding/hex"
	"encoding/xml"
	"fmt"
	"io"
	"net"
	"strings"
	"sync"
	"testing"
	"time"
)

type captureLogger struct {
	mu    sync.Mutex
	lines []string
}

func (l *captureLogger) Printf(format string, args ...any) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.lines = append(l.lines, fmt.Sprintf(format, args...))
}

func (l *captureLogger) text() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return strings.Join(l.lines, "\n")
}

func TestDebugXMLRedactsSASLPlain(t *testing.T) {
	certificate := testCertificate(t)
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	stop := make(chan struct{})
	defer close(stop)
	go func() { _ = runTestXMPPServer(listener, certificate, stop) }()

	logger := &captureLogger{}
	config := redirectTestConfig(listener.Addr().String())
	config.Debug, config.DebugXML, config.Logger = true, true, logger
	client, err := NewClient(config)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	if err := client.Connect(ctx); err != nil {
		t.Fatalf("Connect: %v", err)
	}
	defer client.Close()

	logs := logger.text()
	payload := base64.StdEncoding.EncodeToString([]byte("\x00alice\x00secret"))
	for _, secret := range []string{payload, "secret"} {
		if strings.Contains(logs, secret) {
			t.Fatalf("debug log contains credential material %q:\n%s", secret, logs)
		}
	}
	if !strings.Contains(logs, "TX <auth>[redacted]</auth>") {
		t.Fatalf("expected redacted auth placeholder in log:\n%s", logs)
	}
	if !strings.Contains(logs, "<presence") {
		t.Fatalf("non-sensitive traffic should still be logged:\n%s", logs)
	}
}

func TestDebugXMLRedactsComponentHandshake(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	const streamID, secret = "stream-1", "component-secret"
	sum := sha1.Sum([]byte(streamID + secret))
	digest := hex.EncodeToString(sum[:])
	serverErr := make(chan error, 1)
	go func() {
		conn, err := listener.Accept()
		if err != nil {
			serverErr <- err
			return
		}
		defer conn.Close()
		decoder := xml.NewDecoder(conn)
		if _, err := readTestStreamStart(decoder); err != nil {
			serverErr <- err
			return
		}
		if _, err := io.WriteString(conn, "<stream:stream xmlns='jabber:component:accept' xmlns:stream='http://etherx.jabber.org/streams' id='"+streamID+"'>"); err != nil {
			serverErr <- err
			return
		}
		handshake, err := readTestNode(decoder)
		if err != nil {
			serverErr <- err
			return
		}
		if handshake.Text() != digest {
			serverErr <- fmt.Errorf("handshake = %q", handshake.Text())
			return
		}
		_, err = io.WriteString(conn, "<handshake/>")
		serverErr <- err
		_, _ = io.Copy(io.Discard, conn)
	}()

	logger := &captureLogger{}
	config := DefaultConfig("component.example.org", "")
	config.ComponentSecret = secret
	config.Address = listener.Addr().String()
	config.DebugXML, config.Logger = true, logger
	client, err := NewClient(config)
	if err != nil {
		t.Fatal(err)
	}
	if err := client.Connect(context.Background()); err != nil {
		t.Fatalf("Connect: %v", err)
	}
	defer client.Close()
	if err := <-serverErr; err != nil {
		t.Fatal(err)
	}
	logs := logger.text()
	if strings.Contains(logs, digest) || strings.Contains(logs, secret) {
		t.Fatalf("debug log contains the component handshake digest:\n%s", logs)
	}
	if !strings.Contains(logs, "TX <handshake>[redacted]</handshake>") {
		t.Fatalf("expected redacted handshake placeholder:\n%s", logs)
	}
}

func TestDebugXMLRawSendFallbackRedaction(t *testing.T) {
	for _, text := range []string{
		"<auth xmlns='urn:ietf:params:xml:ns:xmpp-sasl'>AGFsaWNl</auth>",
		"<sasl:response xmlns:sasl='urn:ietf:params:xml:ns:xmpp-sasl'>x</sasl:response>",
		"<handshake>abc</handshake>",
	} {
		if !containsSensitiveElement(text) {
			t.Errorf("not redacted: %s", text)
		}
	}
	if containsSensitiveElement("<message><body>authority</body></message>") {
		t.Error("ordinary stanza wrongly treated as sensitive")
	}
}
