package xmpp

import (
	"fmt"
	"net"
	"strconv"
	"strings"
)

const streamErrorNS = "urn:ietf:params:xml:ns:xmpp-streams"

// DefaultMaxRedirects is the number of see-other-host redirects followed
// during a single Connect call when Config.MaxRedirects is zero.
const DefaultMaxRedirects = 5

// StreamError is an RFC 6120 §4.9 <stream:error/>.
type StreamError struct {
	Condition string
	Text      string
	// SeeOtherHost holds the character data of a see-other-host condition.
	SeeOtherHost string
	Raw          Node
}

func (e *StreamError) Error() string {
	if e == nil {
		return "xmpp: stream error"
	}
	message := "xmpp: stream error"
	if e.Condition != "" {
		message += ": " + e.Condition
	}
	if e.SeeOtherHost != "" {
		message += " (" + e.SeeOtherHost + ")"
	}
	if e.Text != "" {
		message += ": " + e.Text
	}
	return message
}

// IsStreamError reports whether n is a <stream:error/> element.
func IsStreamError(n Node) bool { return n.Name.Space == streamNS && n.Name.Local == "error" }

// ParseStreamError converts a <stream:error/> element into a StreamError.
func ParseStreamError(n Node) *StreamError {
	e := &StreamError{Raw: n.Clone()}
	for _, child := range n.Children() {
		if child.Name.Space != streamErrorNS {
			continue
		}
		if child.Name.Local == "text" {
			e.Text = child.Text()
			continue
		}
		if e.Condition == "" {
			e.Condition = child.Name.Local
			if child.Name.Local == "see-other-host" {
				e.SeeOtherHost = strings.TrimSpace(child.Text())
			}
		}
	}
	return e
}

// parseSeeOtherHost parses the see-other-host value ("host", "host:port",
// "[v6]" or "[v6]:port") into a dialable address. The default port is 5222.
func parseSeeOtherHost(value string) (string, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		return "", fmt.Errorf("xmpp: empty see-other-host value")
	}
	host, port := value, "5222"
	if strings.HasPrefix(value, "[") {
		end := strings.Index(value, "]")
		if end < 0 {
			return "", fmt.Errorf("xmpp: invalid see-other-host %q", value)
		}
		host = value[1:end]
		rest := value[end+1:]
		if rest != "" {
			if !strings.HasPrefix(rest, ":") {
				return "", fmt.Errorf("xmpp: invalid see-other-host %q", value)
			}
			port = rest[1:]
		}
	} else if i := strings.LastIndex(value, ":"); i >= 0 {
		if strings.Count(value, ":") > 1 {
			return "", fmt.Errorf("xmpp: invalid see-other-host %q: IPv6 literals must be bracketed", value)
		}
		host, port = value[:i], value[i+1:]
	}
	if host == "" {
		return "", fmt.Errorf("xmpp: invalid see-other-host %q", value)
	}
	if n, err := strconv.Atoi(port); err != nil || n <= 0 || n > 65535 {
		return "", fmt.Errorf("xmpp: invalid see-other-host port in %q", value)
	}
	return net.JoinHostPort(host, port), nil
}
