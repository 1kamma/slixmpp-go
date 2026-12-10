# Changelog

## Unreleased — sync with Slixmpp 1.18

- Security: follow `see-other-host` stream errors only on TLS-protected
  streams, keeping the original domain for the stream header and certificate
  checks, with at most `Config.MaxRedirects` redirects (default 5). Added
  `xmpp.StreamError`, `ParseStreamError`, and the `stream_error` event.
- XEP-0513: updated to v0.1.1 (mentions inside XEP-0394 spans with
  `type`/`target`/`active`), fixed the namespace to `urn:xmpp:mentions:0`, and
  added the `mention` event. **Breaking:** `Mention`, `AddMention`, and
  `Mentions` changed signatures.
- XEP-0394: added `ParseMarkup`, `GetMarkup`, `SetMarkup`, and span mentions.
- XEP-0444: added the `Reactions` plugin with `SendReactions` (message type
  and sender options, store hint) and the `reactions` event.
- XEP-0363: added `RequestSlotFrom` and `UploadFile` with a sender option.
- XEP-0410: added scheduled self-pings with `PingStatus` tracking and the
  `muc_ping_changed` and `muc::<occupant>::ping_changed` events.
- XEP-0106: added the `xep_0106` plugin with `Escape`/`Unescape` and
  `xmpp.EscapeNode`/`UnescapeNode`.
- Added `xep.LoadAll(client, exclude...)` and `xep.LookupName`.

## 0.1.0 — unified port snapshot

- Added RFC 6120/6121 client stream with STARTTLS/direct TLS and SASL.
- Added XEP-0114 component mode.
- Added typed stanzas, mixed-content XML nodes, event bus, matchers, plugin
  manager, scoped APIs, roster, and IQ correlation.
- Added complete Slixmpp 1.17 plugin-name catalog with non-advertising generic
  placeholders.
- Added typed/stateful XEP modules documented in the generated support matrix.
- Added legacy OMEMO XMPP integration, trust/storage contracts, and pluggable
  session backend.
- Added examples, migration/security/architecture documentation, tests, vet,
  and race verification.
