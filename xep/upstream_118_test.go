package xep

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/1kamma/slixmpp-go/xmpp"
)

// Mirrors the XEP-0513 v0.1.1 example in Slixmpp's xep_0513/stanza.py.
func TestMentionMarkupMatchesSlixmpp(t *testing.T) {
	m := xmpp.Message{Body: "Hello, Alice!"}
	if err := AddMention(&m, 7, 12, Mention{Type: MentionOccupant, Target: "alice@occupant-id"}); err != nil {
		t.Fatal(err)
	}
	markup := m.Extension(MessageMarkupNS, "markup")
	if markup == nil {
		t.Fatal("no markup element")
	}
	span := markup.Child(MessageMarkupNS, "span")
	if span == nil || attr(*span, "start") != "7" || attr(*span, "end") != "12" {
		t.Fatalf("span = %v", markup.MustXML())
	}
	mention := span.Child("urn:xmpp:mentions:0", "mention")
	if mention == nil {
		t.Fatalf("no urn:xmpp:mentions:0 mention in %s", markup.MustXML())
	}
	if got := attr(*mention, "type"); got != "urn:xmpp:mentions:0#occupant" {
		t.Fatalf("type = %q", got)
	}
	if got := attr(*mention, "target"); got != "alice@occupant-id" {
		t.Fatalf("target = %q", got)
	}
	if _, ok := mention.AttrValue("active"); ok {
		t.Fatal("inactive mention must omit the active attribute")
	}

	// A second mention on the same range shares the span.
	if err := AddMention(&m, 7, 12, Mention{Type: MentionModerators, Active: true}); err != nil {
		t.Fatal(err)
	}
	mentions, err := Mentions(m)
	if err != nil {
		t.Fatal(err)
	}
	if len(mentions) != 2 || mentions[0].Start != 7 || mentions[0].End != 12 {
		t.Fatalf("mentions = %#v", mentions)
	}
	if mentions[1].Type.Short() != MentionModerators || !mentions[1].Active {
		t.Fatalf("second mention = %#v", mentions[1])
	}
	if mk, _, _ := GetMarkup(m); len(mk.Spans) != 1 {
		t.Fatalf("spans = %d, want 1", len(mk.Spans))
	}
}

func TestParseUpstreamMentionXML(t *testing.T) {
	raw := `<message xmlns="jabber:client"><body>Hello, Alice!</body><markup xmlns="urn:xmpp:markup:0"><span start="7" end="12"><emphasis/><mention xmlns="urn:xmpp:mentions:0" type="urn:xmpp:mentions:0#occupant" target="alice@occupant-id" active="1"/></span><code start="0" end="5"/></markup></message>`
	stanza, err := xmpp.ParseStanza([]byte(raw))
	if err != nil {
		t.Fatal(err)
	}
	msg := stanza.(xmpp.Message)
	markup, ok, err := GetMarkup(msg)
	if err != nil || !ok {
		t.Fatal(ok, err)
	}
	if len(markup.Spans) != 1 || len(markup.Spans[0].Styles) != 1 || markup.Spans[0].Styles[0] != "emphasis" || len(markup.Codes) != 1 {
		t.Fatalf("markup = %#v", markup)
	}
	got := markup.Spans[0].Mentions
	if len(got) != 1 || got[0].Type != "urn:xmpp:mentions:0#occupant" || got[0].Target != "alice@occupant-id" || !got[0].Active {
		t.Fatalf("mentions = %#v", got)
	}
	if MentionTypeURI("urn:example#custom") != "urn:example#custom" {
		t.Fatal("full type URIs must be preserved")
	}
}

func TestMentionEvent(t *testing.T) {
	client, server := connectFake(t)
	if _, err := Load(client, 513); err != nil {
		t.Fatal(err)
	}
	events := waitEvent(client, "mention")
	server.send(`<message from="room@muc.example.org/bob" to="component.example.org" type="groupchat"><body>hi</body><markup xmlns="urn:xmpp:markup:0"><span start="0" end="2"><emphasis/></span></markup></message>`)
	server.send(`<message from="room@muc.example.org/bob" to="component.example.org" id="m2" type="groupchat"><body>Hello, Alice!</body><markup xmlns="urn:xmpp:markup:0"><span start="7" end="12"><mention xmlns="urn:xmpp:mentions:0" type="urn:xmpp:mentions:0#occupant" target="x"/></span></markup></message>`)
	msg, ok := recvEvent(t, events).(xmpp.Message)
	if !ok || msg.ID != "m2" {
		t.Fatalf("mention event = %#v (a message without mentions must not fire)", msg)
	}
	plugin, _ := client.Plugins.Get("xep_0513")
	if f := plugin.Features(); len(f) != 1 || f[0] != "urn:xmpp:mentions:0" {
		t.Fatalf("features = %v", f)
	}
}

func TestSendReactionsTypeAndFrom(t *testing.T) {
	client, server := connectFake(t)
	p, err := Load(client, 444)
	if err != nil {
		t.Fatal(err)
	}
	reactions := p.(*Reactions)
	if err := reactions.SendReactions("room@muc.example.org", "m1", []string{"👍"}, ReactionOptions{Type: xmpp.MessageGroupChat, From: "bot@component.example.org"}); err != nil {
		t.Fatal(err)
	}
	n := server.next()
	if attr(n, "type") != "groupchat" || attr(n, "from") != "bot@component.example.org" || attr(n, "to") != "room@muc.example.org" {
		t.Fatalf("sent %s", n.MustXML())
	}
	if n.Child(HintsNS, "store") == nil {
		t.Fatalf("store hint missing: %s", n.MustXML())
	}
	r := n.Child(ReactionsNS, "reactions")
	if r == nil || attr(*r, "id") != "m1" || r.ChildText(ReactionsNS, "reaction") != "👍" {
		t.Fatalf("reactions payload: %s", n.MustXML())
	}

	if err := reactions.SendReactions("bob@example.org", "m2", nil, ReactionOptions{NoStore: true}); err != nil {
		t.Fatal(err)
	}
	n = server.next()
	if _, ok := n.AttrValue("type"); ok {
		t.Fatalf("type should be omitted by default: %s", n.MustXML())
	}
	if n.Child(HintsNS, "store") != nil {
		t.Fatalf("NoStore still sent a store hint: %s", n.MustXML())
	}

	events := waitEvent(client, "reactions")
	server.send(`<message from="bob@example.org/a" to="component.example.org" id="r1"><reactions xmlns="urn:xmpp:reactions:0" id="m1"><reaction>🎉</reaction></reactions></message>`)
	if msg, ok := recvEvent(t, events).(xmpp.Message); !ok || msg.ID != "r1" {
		t.Fatalf("reactions event = %#v", msg)
	}
}

func TestRequestSlotFrom(t *testing.T) {
	client, server := connectFake(t)
	p, err := Load(client, 363)
	if err != nil {
		t.Fatal(err)
	}
	upload := p.(*HTTPUpload)
	type result struct {
		slot UploadSlot
		err  error
	}
	done := make(chan result, 1)
	go func() {
		slot, err := upload.RequestSlotFrom(context.Background(), "user@component.example.org", "upload.example.org", "a.png", "image/png", 10)
		done <- result{slot, err}
	}()
	n := server.next()
	if attr(n, "from") != "user@component.example.org" || attr(n, "to") != "upload.example.org" {
		t.Fatalf("slot request %s", n.MustXML())
	}
	server.send(`<iq type="result" id="` + attr(n, "id") + `" from="upload.example.org" to="user@component.example.org"><slot xmlns="urn:xmpp:http:upload:0"><put url="https://u.example/put"/><get url="https://u.example/get"/></slot></iq>`)
	r := <-done
	if r.err != nil || r.slot.GetURL != "https://u.example/get" {
		t.Fatal(r.slot, r.err)
	}
}

func TestSelfPingConditions(t *testing.T) {
	for condition, want := range map[string]PingStatus{
		"service-unavailable":     PingJoined,
		"feature-not-implemented": PingJoined,
		"item-not-found":          PingJoinedNickChanged,
		"remote-server-not-found": PingTimeout,
		"remote-server-timeout":   PingTimeout,
		"not-acceptable":          PingDisconnected,
		"":                        PingDisconnected,
	} {
		if got := selfPingCondition(condition); got != want {
			t.Errorf("%q -> %v, want %v", condition, got, want)
		}
	}
}

func TestSendSelfPing(t *testing.T) {
	client, server := connectFake(t)
	p, err := Load(client, 410)
	if err != nil {
		t.Fatal(err)
	}
	selfPing := p.(*MUCSelfPing)
	done := make(chan PingStatus, 1)
	go func() {
		status, err := selfPing.SendSelfPing(context.Background(), "room@muc.example.org/me", "me@component.example.org", time.Second)
		if err != nil {
			t.Error(err)
		}
		done <- status
	}()
	n := server.next()
	if attr(n, "to") != "room@muc.example.org/me" || attr(n, "from") != "me@component.example.org" || n.Child(PingNS, "ping") == nil {
		t.Fatalf("ping %s", n.MustXML())
	}
	server.send(`<iq type="error" id="` + attr(n, "id") + `" from="room@muc.example.org/me"><error type="cancel"><not-acceptable xmlns="urn:ietf:params:xml:ns:xmpp-stanzas"/></error></iq>`)
	if got := <-done; got != PingDisconnected {
		t.Fatalf("status = %v, want disconnected", got)
	}

	// No answer: timeout.
	status, err := selfPing.SendSelfPing(context.Background(), "room@muc.example.org/me", "", 100*time.Millisecond)
	server.next()
	if err != nil || status != PingTimeout {
		t.Fatalf("status = %v, %v; want timeout", status, err)
	}
}

func TestScheduledSelfPingEvents(t *testing.T) {
	client, server := connectFake(t)
	p, err := Load(client, 410)
	if err != nil {
		t.Fatal(err)
	}
	selfPing := p.(*MUCSelfPing)
	const occupant = "room@muc.example.org/me"
	const from = "me@component.example.org"
	generic := waitEvent(client, "muc_ping_changed")
	targeted := waitEvent(client, "muc::"+occupant+"::ping_changed")

	selfPing.EnableSelfPing(occupant, from, 150*time.Millisecond, time.Second)
	selfPing.EnableSelfPing(occupant, from, time.Hour, time.Hour) // no-op: already scheduled

	// Room activity postpones the ping.
	start := time.Now()
	for i := 0; i < 3; i++ {
		time.Sleep(80 * time.Millisecond)
		server.send(`<message from="room@muc.example.org/other" to="` + from + `" type="groupchat"><body>x</body></message>`)
	}
	n := server.next()
	if elapsed := time.Since(start); elapsed < 300*time.Millisecond {
		t.Fatalf("ping sent after %v despite room activity", elapsed)
	}
	server.send(`<iq type="result" id="` + attr(n, "id") + `" from="` + occupant + `" to="` + from + `"/>`)

	change := recvEvent(t, generic).(SelfPingChange)
	if change.Key != (SelfPingKey{Resource: occupant, From: from}) || change.Previous != PingUntried || change.Result != PingJoined {
		t.Fatalf("change = %#v", change)
	}
	if got := recvEvent(t, targeted).(SelfPingChange); got != change {
		t.Fatalf("targeted change = %#v", got)
	}
	if got := selfPing.GetPingStatus(occupant, from); got != PingJoined {
		t.Fatalf("status = %v", got)
	}

	// Same result again: no new event.
	n = server.next()
	server.send(`<iq type="result" id="` + attr(n, "id") + `" from="` + occupant + `" to="` + from + `"/>`)
	select {
	case v := <-generic:
		t.Fatalf("unexpected event for unchanged status: %#v", v)
	case <-time.After(100 * time.Millisecond):
	}

	// Nick change moves the schedule.
	selfPing.UpdateNick(occupant, "room@muc.example.org/me2")
	n = server.next()
	if attr(n, "to") != "room@muc.example.org/me2" {
		t.Fatalf("ping after nick change went to %q", attr(n, "to"))
	}
	server.send(`<iq type="result" id="` + attr(n, "id") + `"/>`)

	selfPing.DisableSelfPing("room@muc.example.org/me2", from)
	select {
	case n, ok := <-server.nodes:
		if ok {
			t.Fatalf("ping sent after DisableSelfPing: %s", n.MustXML())
		}
	case <-time.After(400 * time.Millisecond):
	}
}

func TestLoadAllExclude(t *testing.T) {
	client := xmpp.MustNewClient(xmpp.DefaultConfig("all@example.org/test", "unused"))
	if err := RegisterAll(client); err != nil {
		t.Fatal(err)
	}
	if err := LoadAll(client, "xep_9999"); err == nil {
		t.Fatal("excluding an unknown plugin should fail")
	}
	if err := LoadAll(client, "xep_0313", "xep_0410"); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"xep_0313", "xep_0410"} {
		if _, ok := client.Plugins.Get(name); ok {
			t.Fatalf("%s was loaded despite being excluded", name)
		}
	}
	if got, want := len(client.Plugins.Names()), len(Catalog)-2; got != want {
		t.Fatalf("loaded %d plugins, want %d", got, want)
	}
}

func TestLookupName(t *testing.T) {
	if d, ok := LookupName("xep_0444"); !ok || d.Number != 444 {
		t.Fatal(d, ok)
	}
	for _, bad := range []string{"xep_444", "xep_04440", "foo", "xep_9999"} {
		if _, ok := LookupName(bad); ok {
			t.Errorf("LookupName(%q) succeeded", bad)
		}
	}
}

func TestJIDEscapingPlugin(t *testing.T) {
	client := xmpp.MustNewClient(xmpp.DefaultConfig("esc@example.org/test", "unused"))
	if err := RegisterAll(client); err != nil {
		t.Fatal(err)
	}
	p, err := Load(client, 106)
	if err != nil {
		t.Fatal(err)
	}
	e := p.(*JIDEscaping)
	if got := e.Escape(`d'artagnan@a b\c`); got != `d\27artagnan\40a\20b\5cc` {
		t.Fatalf("Escape = %q", got)
	}
	if got := e.Unescape(`d\27artagnan\40a\20b\5cc`); got != `d'artagnan@a b\c` {
		t.Fatalf("Unescape = %q", got)
	}
	if f := e.Features(); len(f) != 1 || f[0] != `jid\20escaping` {
		t.Fatalf("features = %v", f)
	}
}

// Upstream fixed a crash when a form had more than one reported field.
func TestFormMultipleReportedFields(t *testing.T) {
	form := Form{Type: FormTypeResult, Reported: &Reported{Fields: []Field{{Var: "a"}, {Var: "b"}, {Var: "c"}}}}
	parsed, err := ParseForm(form.ToNode())
	if err != nil {
		t.Fatal(err)
	}
	if parsed.Reported == nil || len(parsed.Reported.Fields) != 3 {
		t.Fatalf("reported = %#v", parsed.Reported)
	}
	if strings.Count(form.ToNode().MustXML(), "<reported") != 1 {
		t.Fatal("expected exactly one <reported/> element")
	}
}
