# XEP-0114 external components

A component uses the same stanza, event, plugin, and generic XML APIs as a
normal client, but authenticates with the XEP-0114 stream handshake.

```go
cfg := xmpp.DefaultConfig("weather.example.org", "")
cfg.ComponentSecret = os.Getenv("XMPP_COMPONENT_SECRET")
cfg.Address = "example.org:5347"
cfg.Logger = log.Default()

component, err := xmpp.NewClient(cfg)
if err != nil {
    return err
}
if err := xep.RegisterAll(component); err != nil {
    return err
}
if err := component.Connect(ctx); err != nil {
    return err
}
```

`Config.JID` must be a domain JID. `Address` is mandatory because the component
domain is frequently different from the accepting server host.

For a stanza originating from the component, set `From` to a JID within the
component's delegated domain:

```go
reply := incoming.Reply("forecast: sunny")
reply.ID = component.NextID()
reply.From = incoming.To
err := component.Send(reply)
```

XEP-0114's SHA-1 handshake is retained solely because the protocol requires it:
servers verify exactly `hex(SHA-1(stream id + secret))`, so no stronger
algorithm can interoperate. Anyone who observes the handshake can attempt an
offline guessing attack on the secret, so:

- use direct TLS (`cfg.DirectTLS = true`) where the server supports it, or a
  loopback/private network path to the server;
- use a long, random, unique secret (for example 32 random bytes,
  base64-encoded), never a human-chosen password;
- keep the handshake out of logs (the library never logs it, even with
  `DebugXML`).

Static analysers flag this SHA-1 use; it is an accepted, documented exception.

Run the example:

```bash
go run ./examples/component \
  -jid weather.example.org \
  -address example.org:5347 \
  -secret "$XMPP_COMPONENT_SECRET"
```
