package xep

import (
	"context"
	"encoding/xml"
	"io"
	"net"
	"testing"
	"time"

	"github.com/1kamma/slixmpp-go/xmpp"
)

// fakeServer is a minimal XEP-0114 server: it accepts one component, then
// lets the test read what the client sends and inject replies.
type fakeServer struct {
	t       *testing.T
	conn    net.Conn
	decoder *xml.Decoder
	nodes   chan xmpp.Node
}

// connectFake starts a fake server and returns a connected component client
// with every catalog plugin factory registered.
func connectFake(t *testing.T) (*xmpp.Client, *fakeServer) {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { listener.Close() })
	server := &fakeServer{t: t, nodes: make(chan xmpp.Node, 32)}
	ready := make(chan error, 1)
	go func() {
		conn, err := listener.Accept()
		if err != nil {
			ready <- err
			return
		}
		server.conn = conn
		server.decoder = xml.NewDecoder(conn)
		for {
			tok, err := server.decoder.Token()
			if err != nil {
				ready <- err
				return
			}
			if _, ok := tok.(xml.StartElement); ok {
				break
			}
		}
		if _, err := io.WriteString(conn, "<stream:stream xmlns='jabber:component:accept' xmlns:stream='http://etherx.jabber.org/streams' id='s1' from='component.example.org'>"); err != nil {
			ready <- err
			return
		}
		if _, err := server.readNode(); err != nil {
			ready <- err
			return
		}
		if _, err := io.WriteString(conn, "<handshake/>"); err != nil {
			ready <- err
			return
		}
		ready <- nil
		for {
			n, err := server.readNode()
			if err != nil {
				close(server.nodes)
				return
			}
			server.nodes <- n
		}
	}()
	config := xmpp.DefaultConfig("component.example.org", "")
	config.ComponentSecret = "secret"
	config.Address = listener.Addr().String()
	config.IQTimeout = 2 * time.Second
	client := xmpp.MustNewClient(config)
	if err := RegisterAll(client); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := client.Connect(ctx); err != nil {
		t.Fatal(err)
	}
	if err := <-ready; err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = client.Close() })
	return client, server
}

func (s *fakeServer) readNode() (xmpp.Node, error) {
	for {
		tok, err := s.decoder.Token()
		if err != nil {
			return xmpp.Node{}, err
		}
		if start, ok := tok.(xml.StartElement); ok {
			var n xmpp.Node
			if err := s.decoder.DecodeElement(&n, &start); err != nil {
				return xmpp.Node{}, err
			}
			return n, nil
		}
	}
}

// next returns the next top-level element sent by the client.
func (s *fakeServer) next() xmpp.Node {
	s.t.Helper()
	select {
	case n, ok := <-s.nodes:
		if !ok {
			s.t.Fatal("client closed the stream")
		}
		return n
	case <-time.After(3 * time.Second):
		s.t.Fatal("timed out waiting for client stanza")
	}
	return xmpp.Node{}
}

func (s *fakeServer) send(raw string) {
	s.t.Helper()
	if _, err := io.WriteString(s.conn, raw); err != nil {
		s.t.Fatal(err)
	}
}

func attr(n xmpp.Node, name string) string { v, _ := n.AttrValue(name); return v }

// waitEvent subscribes to name and returns a channel receiving its data.
func waitEvent(client *xmpp.Client, name string) <-chan any {
	ch := make(chan any, 8)
	client.Events.On(name, func(_ context.Context, e xmpp.Event) error {
		select {
		case ch <- e.Data:
		default:
		}
		return nil
	})
	return ch
}

func recvEvent(t *testing.T, ch <-chan any) any {
	t.Helper()
	select {
	case v := <-ch:
		return v
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for event")
	}
	return nil
}
