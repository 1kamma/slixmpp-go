package xmpp

import (
	"context"
	"crypto/tls"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net"
	"testing"
	"time"
)

func TestParseSeeOtherHost(t *testing.T) {
	cases := []struct {
		in, want string
		bad      bool
	}{
		{in: "other.example", want: "other.example:5222"},
		{in: "other.example:5269", want: "other.example:5269"},
		{in: "192.0.2.1:5223", want: "192.0.2.1:5223"},
		{in: "[2001:db8::1]", want: "[2001:db8::1]:5222"},
		{in: "[2001:db8::1]:5555", want: "[2001:db8::1]:5555"},
		{in: "2001:db8::1", bad: true},
		{in: "", bad: true},
		{in: "host:0", bad: true},
		{in: "host:notaport", bad: true},
		{in: "[::1", bad: true},
		{in: ":5222", bad: true},
	}
	for _, tc := range cases {
		got, err := parseSeeOtherHost(tc.in)
		if tc.bad {
			if err == nil {
				t.Errorf("parseSeeOtherHost(%q) = %q, want error", tc.in, got)
			}
			continue
		}
		if err != nil || got != tc.want {
			t.Errorf("parseSeeOtherHost(%q) = %q, %v; want %q", tc.in, got, err, tc.want)
		}
	}
}

func TestParseStreamError(t *testing.T) {
	n, err := ParseNode([]byte(`<stream:error xmlns:stream="http://etherx.jabber.org/streams"><see-other-host xmlns="urn:ietf:params:xml:ns:xmpp-streams">[2001:db8::1]:9090</see-other-host><text xmlns="urn:ietf:params:xml:ns:xmpp-streams">moved</text></stream:error>`))
	if err != nil {
		t.Fatal(err)
	}
	if !IsStreamError(n) {
		t.Fatal("IsStreamError = false")
	}
	e := ParseStreamError(n)
	if e.Condition != "see-other-host" || e.SeeOtherHost != "[2001:db8::1]:9090" || e.Text != "moved" {
		t.Fatalf("ParseStreamError = %#v", e)
	}
}

const seeOtherHostTemplate = "<stream:error><see-other-host xmlns='urn:ietf:params:xml:ns:xmpp-streams'>%s</see-other-host></stream:error></stream:stream>"

// runRedirectServer negotiates STARTTLS (when withTLS) and then answers the
// next stream opening with see-other-host pointing at target.
func runRedirectServer(listener net.Listener, certificate tls.Certificate, target string, withTLS bool) error {
	conn, err := listener.Accept()
	if err != nil {
		return err
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(10 * time.Second))
	decoder := xml.NewDecoder(conn)
	if _, err := readTestStreamStart(decoder); err != nil {
		return err
	}
	header := "<stream:stream from='example.org' id='r' version='1.0' xmlns='jabber:client' xmlns:stream='http://etherx.jabber.org/streams'>"
	if !withTLS {
		_, err := io.WriteString(conn, header+fmt.Sprintf(seeOtherHostTemplate, target))
		return err
	}
	if _, err := io.WriteString(conn, header+"<stream:features><starttls xmlns='urn:ietf:params:xml:ns:xmpp-tls'><required/></starttls></stream:features>"); err != nil {
		return err
	}
	if _, err := readTestNode(decoder); err != nil {
		return err
	}
	if _, err := io.WriteString(conn, "<proceed xmlns='urn:ietf:params:xml:ns:xmpp-tls'/>"); err != nil {
		return err
	}
	tlsConn := tls.Server(conn, &tls.Config{Certificates: []tls.Certificate{certificate}, MinVersion: tls.VersionTLS12})
	if err := tlsConn.Handshake(); err != nil {
		return err
	}
	decoder = xml.NewDecoder(tlsConn)
	if _, err := readTestStreamStart(decoder); err != nil {
		return err
	}
	_, err = io.WriteString(tlsConn, header+fmt.Sprintf(seeOtherHostTemplate, target))
	return err
}

func redirectTestConfig(address string) Config {
	config := DefaultConfig("alice@example.org/test", "secret")
	config.Address = address
	config.SASLMechanisms = []string{"PLAIN"}
	config.ConnectTimeout = 5 * time.Second
	config.IQTimeout = 5 * time.Second
	config.TLSConfig = &tls.Config{ // #nosec G402 -- local self-signed test server only.
		InsecureSkipVerify: true,
		MinVersion:         tls.VersionTLS12,
	}
	return config
}

func TestSeeOtherHostFollowedOverTLSKeepsOriginalDomain(t *testing.T) {
	certificate := testCertificate(t)
	real, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer real.Close()
	redirector, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer redirector.Close()

	stop := make(chan struct{})
	defer close(stop)
	observed := make(chan testServerObservation, 1)
	realErr := make(chan error, 1)
	go func() { realErr <- runTestXMPPServerObserved(real, certificate, stop, observed) }()
	redirErr := make(chan error, 1)
	go func() { redirErr <- runRedirectServer(redirector, certificate, real.Addr().String(), true) }()

	client, err := NewClient(redirectTestConfig(redirector.Addr().String()))
	if err != nil {
		t.Fatal(err)
	}
	streamErrors := make(chan *StreamError, 1)
	client.Events.On("stream_error", func(_ context.Context, event Event) error {
		if e, ok := event.Data.(*StreamError); ok {
			select {
			case streamErrors <- e:
			default:
			}
		}
		return nil
	})
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	if err := client.Connect(ctx); err != nil {
		t.Fatalf("Connect: %v", err)
	}
	defer client.Close()
	if err := <-redirErr; err != nil {
		t.Fatalf("redirect server: %v", err)
	}
	select {
	case e := <-streamErrors:
		if e.Condition != "see-other-host" {
			t.Fatalf("stream_error condition = %q", e.Condition)
		}
	default:
		t.Fatal("stream_error event was not emitted")
	}
	obs := <-observed
	if obs.ServerName != "example.org" || obs.StreamTo != "example.org" {
		t.Fatalf("redirected connection used ServerName=%q to=%q, want example.org for both", obs.ServerName, obs.StreamTo)
	}
}

func TestSeeOtherHostIgnoredWithoutTLS(t *testing.T) {
	certificate := testCertificate(t)
	rogue, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer rogue.Close()
	redirector, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer redirector.Close()
	go func() { _ = runRedirectServer(redirector, certificate, rogue.Addr().String(), false) }()
	accepted := make(chan struct{}, 1)
	go func() {
		if c, err := rogue.Accept(); err == nil {
			accepted <- struct{}{}
			_ = c.Close()
		}
	}()

	client, err := NewClient(redirectTestConfig(redirector.Addr().String()))
	if err != nil {
		t.Fatal(err)
	}
	err = client.Connect(context.Background())
	var streamErr *StreamError
	if !errors.As(err, &streamErr) || streamErr.Condition != "see-other-host" {
		t.Fatalf("Connect error = %v, want see-other-host stream error", err)
	}
	select {
	case <-accepted:
		t.Fatal("client followed a see-other-host redirect received without TLS")
	case <-time.After(200 * time.Millisecond):
	}
}

func TestSeeOtherHostRedirectLimit(t *testing.T) {
	certificate := testCertificate(t)
	redirector, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer redirector.Close()
	// The redirector points at itself; with MaxRedirects = 2 the client must
	// connect exactly 3 times (initial + 2 redirects) and then give up.
	connections := make(chan struct{}, 10)
	go func() {
		for {
			if err := runRedirectServer(redirector, certificate, redirector.Addr().String(), true); err != nil {
				return
			}
			connections <- struct{}{}
		}
	}()
	config := redirectTestConfig(redirector.Addr().String())
	config.MaxRedirects = 2
	client, err := NewClient(config)
	if err != nil {
		t.Fatal(err)
	}
	err = client.Connect(context.Background())
	if err == nil {
		t.Fatal("Connect succeeded, want redirect limit error")
	}
	var streamErr *StreamError
	if !errors.As(err, &streamErr) {
		t.Fatalf("Connect error = %v, want wrapped StreamError", err)
	}
	time.Sleep(100 * time.Millisecond)
	if got := len(connections); got != 3 {
		t.Fatalf("connections = %d, want 3", got)
	}
}
