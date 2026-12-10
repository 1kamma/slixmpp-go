# Security

## Transport

- TLS is required by default.
- TLS 1.2 is the minimum unless a stricter `TLSConfig` is supplied.
- SASL PLAIN is selected only on an encrypted stream, except when the explicit
  test-only override is enabled.
- SCRAM verifies the server signature.
- Certificate verification uses the account domain by default, even when SRV
  or `Address` points to another host.
- `see-other-host` stream errors (RFC 6120 §4.9.3.19) are followed only when
  received on a TLS-protected stream, at most `Config.MaxRedirects` times per
  `Connect` (default 5; negative disables). Only the host and port change: the
  stream `to`, TLS server name, and credentials still refer to the account
  domain, so a redirect target must present a certificate for that domain.
  Redirects received before TLS are ignored and surface as a `*xmpp.StreamError`.
  This matches the Slixmpp 1.18 security fix. Redirects after the session has
  started are reported through the `stream_error` event but not followed,
  because the client does not reconnect automatically.

Never use `tls.Config.InsecureSkipVerify` or
`Config.InsecureAllowPlainAuth` in production.

## XML and stanza handling

Outgoing XML is produced by `encoding/xml`; stanza fields and node text are
escaped. `RawSend` bypasses typed validation and should only receive trusted,
fully formed XML.

The decoder preserves unknown extensions rather than executing them. Plugins
must validate lengths, counts, URLs, hashes, and identifiers before using them
outside the XML layer.

## Logging

SASL payloads and the XEP-0114 handshake digest (which would allow an offline
attack on the component secret) never reach the logger: credential-bearing
elements are written through a separate, non-logging path and only a
`[redacted]` placeholder is logged. Message bodies, JIDs, room
subjects, URLs, and extension payloads are not. Treat `DebugXML` as sensitive.

## HTTP upload

`xep.HTTPUpload.Upload` rejects non-HTTPS slot URLs by default. Redirect and
certificate policy are governed by the supplied `http.Client`. Consider a
restricted client that rejects cross-origin redirects for high-assurance use.

## Storage

`omemo.JSONStore` writes atomically with mode `0600`, but it stores metadata,
bundles, and trust decisions—not cryptographic session state. A production
backend must protect identity keys, signed prekeys, one-time prekeys, and
ratchet state with equivalent or stronger controls.

## OMEMO

The `omemo` package's AES-GCM content encryption and legacy envelope handling do
not replace Signal session security. Confidentiality and forward secrecy depend
on `SessionBackend`.

`omemo/testkit`:

- is deterministic enough for integration testing;
- is not X3DH;
- is not Double Ratchet;
- is not wire-compatible with OMEMO clients;
- must never be used for real messages.

Use a reviewed, interoperable backend and add cross-client test vectors before
production deployment.

## Trust policy

Available policies include trust-all, blind-trust-before-verification, and
manual trust. BTFV is convenient but changes security state when first seeing a
fingerprint. Applications should expose fingerprint verification and persist
explicit trust decisions.

## Reporting vulnerabilities

See the repository-level `SECURITY.md`. Do not include live credentials,
private keys, raw OMEMO sessions, or message content in a public issue.
