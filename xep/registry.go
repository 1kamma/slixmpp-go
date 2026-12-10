package xep

import (
	"context"
	"fmt"
	"github.com/1kamma/slixmpp-go/xmpp"
)

// GenericPlugin preserves a Slixmpp plugin identity without claiming wire support.
type GenericPlugin struct{ Descriptor Descriptor }

func (p *GenericPlugin) Name() string                   { return p.Descriptor.Name() }
func (p *GenericPlugin) Description() string            { return p.Descriptor.XEP() + ": " + p.Descriptor.Title }
func (p *GenericPlugin) Dependencies() []string         { return nil }
func (p *GenericPlugin) Features() []string             { return nil }
func (p *GenericPlugin) Init(*xmpp.Client) error        { return nil }
func (p *GenericPlugin) Shutdown(context.Context) error { return nil }

var specializedFactories = map[int]xmpp.PluginFactory{}

func registerSpecialized(number int, f xmpp.PluginFactory) {
	if _, ok := specializedFactories[number]; ok {
		panic(fmt.Sprintf("xep: duplicate factory for XEP-%04d", number))
	}
	specializedFactories[number] = f
}

// RegisterAll registers every Slixmpp 1.18 xep_NNNN plugin name.
func RegisterAll(client *xmpp.Client) error {
	if client == nil {
		return fmt.Errorf("xep: nil client")
	}
	for _, descriptor := range Catalog {
		d := descriptor
		f := specializedFactories[d.Number]
		if f == nil {
			f = func() xmpp.Plugin { return &GenericPlugin{Descriptor: d} }
		}
		if err := client.Plugins.RegisterFactory(d.Name(), f); err != nil {
			return err
		}
	}
	return nil
}

// Load loads one XEP plugin by number.
func Load(client *xmpp.Client, number int) (xmpp.Plugin, error) {
	d, ok := Lookup(number)
	if !ok {
		return nil, fmt.Errorf("xep: XEP-%04d is not in the Slixmpp catalog", number)
	}
	return client.Plugins.Load(d.Name())
}

// LoadDefaults loads a practical baseline.
func LoadDefaults(client *xmpp.Client) error {
	for _, n := range []int{4, 30, 92, 184, 199, 202, 203, 334, 359, 380} {
		if _, err := Load(client, n); err != nil {
			return err
		}
	}
	return nil
}

// LoadAll loads every catalog plugin except the xep_NNNN names in exclude,
// mirroring Slixmpp's register_plugins(exclude=...). Call RegisterAll first.
// Catalog-only plugins load as non-advertising placeholders.
func LoadAll(client *xmpp.Client, exclude ...string) error {
	if client == nil {
		return fmt.Errorf("xep: nil client")
	}
	skip := make(map[string]bool, len(exclude))
	for _, name := range exclude {
		if _, ok := LookupName(name); !ok {
			return fmt.Errorf("xep: cannot exclude %q: not in the Slixmpp catalog", name)
		}
		skip[name] = true
	}
	for _, d := range Catalog {
		if skip[d.Name()] {
			continue
		}
		if _, err := client.Plugins.Load(d.Name()); err != nil {
			return err
		}
	}
	return nil
}

// JIDEscaping implements XEP-0106 as a plugin exposing Escape and Unescape,
// like Slixmpp's xep_0106. The same helpers are xmpp.EscapeNode and
// xmpp.UnescapeNode.
type JIDEscaping struct{ xmpp.BasicPlugin }

// NewJIDEscaping creates the XEP-0106 plugin.
func NewJIDEscaping() *JIDEscaping {
	return &JIDEscaping{BasicPlugin: xmpp.BasicPlugin{PluginName: "xep_0106", PluginDescription: "XEP-0106: JID Escaping", PluginDependencies: []string{"xep_0030"}, PluginFeatures: []string{JIDEscapingNS}}}
}

// JIDEscapingNS is the XEP-0106 disco feature.
const JIDEscapingNS = "jid\\20escaping"

// Escape applies XEP-0106 escaping to a JID node (localpart).
func (*JIDEscaping) Escape(node string) string { return xmpp.EscapeNode(node) }

// Unescape reverses XEP-0106 escaping of a JID node (localpart).
func (*JIDEscaping) Unescape(node string) string { return xmpp.UnescapeNode(node) }

func init() {
	registerSpecialized(106, func() xmpp.Plugin { return NewJIDEscaping() })
}
