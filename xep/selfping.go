package xep

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/1kamma/slixmpp-go/xmpp"
)

// Default XEP-0410 scheduler settings, matching Slixmpp.
const (
	DefaultSelfPingInterval = 900 * time.Second
	DefaultSelfPingTimeout  = 30 * time.Second
)

// PingStatus is the outcome of a XEP-0410 self-ping.
type PingStatus int

const (
	// PingUntried means no ping has completed yet.
	PingUntried PingStatus = iota
	// PingJoined means we are still an occupant.
	PingJoined
	// PingJoinedNickChanged means we are joined but another client of ours
	// changed the nickname (item-not-found).
	PingJoinedNickChanged
	// PingDisconnected means we are no longer joined.
	PingDisconnected
	// PingTimeout means the room's server could not be reached.
	PingTimeout
)

func (s PingStatus) String() string {
	switch s {
	case PingUntried:
		return "untried"
	case PingJoined:
		return "joined"
	case PingJoinedNickChanged:
		return "joined-nick-changed"
	case PingDisconnected:
		return "disconnected"
	case PingTimeout:
		return "timeout"
	}
	return fmt.Sprintf("PingStatus(%d)", int(s))
}

// SelfPingKey identifies a self-ping target: the MUC occupant JID
// (room@service/nick) and the JID the ping is sent from.
type SelfPingKey struct{ Resource, From string }

// SelfPingChange is the data of the "muc_ping_changed" and
// "muc::<resource>::ping_changed" events.
type SelfPingChange struct {
	Key              SelfPingKey
	Previous, Result PingStatus
}

type selfPingTask struct {
	interval, timeout time.Duration
	reset             chan struct{}
	cancel            context.CancelFunc
}

// MUCSelfPing implements XEP-0410 using the loaded MUC and ping plugins.
//
// Pings can be sent manually with SendSelfPing, or scheduled with
// EnableSelfPing: the occupant is then pinged after Interval of room
// inactivity, and "muc_ping_changed" plus the targeted
// "muc::<room@service/nick>::ping_changed" events fire when the status
// changes. Call UpdateNick when the nickname in a scheduled room changes.
type MUCSelfPing struct {
	// Interval and Timeout are the defaults used by EnableSelfPing.
	Interval, Timeout time.Duration

	client   *xmpp.Client
	muc      *MUC
	ping     *Ping
	handlers []*xmpp.Handler
	mu       sync.Mutex
	tasks    map[SelfPingKey]*selfPingTask
	results  map[SelfPingKey]PingStatus
}

// NewMUCSelfPing creates a MUC self-ping plugin.
func NewMUCSelfPing() *MUCSelfPing {
	return &MUCSelfPing{Interval: DefaultSelfPingInterval, Timeout: DefaultSelfPingTimeout}
}

func (m *MUCSelfPing) Name() string        { return "xep_0410" }
func (m *MUCSelfPing) Description() string { return "XEP-0410: MUC Self-Ping (Schrödinger's Chat)" }
func (m *MUCSelfPing) Dependencies() []string {
	return []string{"xep_0045", "xep_0199"}
}
func (m *MUCSelfPing) Features() []string { return nil }
func (m *MUCSelfPing) Init(client *xmpp.Client) error {
	mucPlugin, _ := client.Plugins.Get("xep_0045")
	pingPlugin, _ := client.Plugins.Get("xep_0199")
	var ok bool
	m.muc, ok = mucPlugin.(*MUC)
	if !ok {
		return fmt.Errorf("xep: unexpected MUC plugin type")
	}
	m.ping, ok = pingPlugin.(*Ping)
	if !ok {
		return fmt.Errorf("xep: unexpected ping plugin type")
	}
	m.client = client
	if m.Interval <= 0 {
		m.Interval = DefaultSelfPingInterval
	}
	if m.Timeout <= 0 {
		m.Timeout = DefaultSelfPingTimeout
	}
	m.mu.Lock()
	m.tasks = make(map[SelfPingKey]*selfPingTask)
	m.results = make(map[SelfPingKey]PingStatus)
	m.mu.Unlock()
	groupchat := xmpp.MatcherFunc(func(s xmpp.Stanza) bool {
		msg, ok := s.(xmpp.Message)
		return ok && msg.Type == xmpp.MessageGroupChat
	})
	mucPresence := xmpp.MatchAnd(xmpp.MatchKind("presence"), xmpp.MatchPayload(MUCUserNS, "x"))
	m.handlers = append(m.handlers,
		client.AddHandler("muc-self-ping-activity-message", groupchat, m.onActivity),
		client.AddHandler("muc-self-ping-activity-presence", mucPresence, m.onActivity),
	)
	return nil
}

func (m *MUCSelfPing) Shutdown(context.Context) error {
	if m.client != nil {
		for _, h := range m.handlers {
			m.client.RemoveHandler(h)
		}
	}
	m.handlers = nil
	m.mu.Lock()
	for key, task := range m.tasks {
		task.cancel()
		delete(m.tasks, key)
	}
	m.results = make(map[SelfPingKey]PingStatus)
	m.mu.Unlock()
	return nil
}

// Ping checks whether the current room occupant is still present.
func (m *MUCSelfPing) Ping(ctx context.Context, room string) (time.Duration, error) {
	state, ok := m.muc.Room(room)
	if !ok || !state.Joined {
		return 0, fmt.Errorf("xep: not joined to %s", room)
	}
	return m.ping.Ping(ctx, xmpp.BareJIDString(room)+"/"+state.Nick)
}

func (m *MUCSelfPing) key(resource, from string) SelfPingKey {
	if from == "" && m.client != nil {
		from = m.client.JID().String()
	}
	return SelfPingKey{Resource: resource, From: from}
}

// SendSelfPing sends one self-ping to resource (room@service/nick) and
// classifies the answer per XEP-0410. from may be empty to use the bound
// JID; timeout <= 0 uses the plugin Timeout. A non-nil error means the
// ping could not be sent at all (for example, the stream is closed).
func (m *MUCSelfPing) SendSelfPing(ctx context.Context, resource, from string, timeout time.Duration) (PingStatus, error) {
	if m.client == nil {
		return PingUntried, fmt.Errorf("xep: self-ping plugin is not initialized")
	}
	if timeout <= 0 {
		timeout = m.Timeout
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	_, err := m.client.RequestIQ(ctx, xmpp.IQ{From: from, To: resource, Type: xmpp.IQGet, Payloads: []xmpp.Node{xmpp.NewNode(PingNS, "ping")}})
	if err == nil {
		return PingJoined, nil
	}
	var iqErr *xmpp.IQResponseError
	switch {
	case errors.As(err, &iqErr):
		condition := ""
		if iqErr.IQ.Error != nil {
			condition = iqErr.IQ.Error.Condition
		}
		return selfPingCondition(condition), nil
	case errors.Is(err, xmpp.ErrIQTimeout), errors.Is(err, context.DeadlineExceeded):
		return PingTimeout, nil
	}
	return PingUntried, err
}

// selfPingCondition interprets an error condition as defined in XEP-0410.
func selfPingCondition(condition string) PingStatus {
	switch condition {
	case "service-unavailable", "feature-not-implemented":
		return PingJoined
	case "item-not-found":
		return PingJoinedNickChanged
	case "remote-server-not-found", "remote-server-timeout":
		return PingTimeout
	}
	return PingDisconnected
}

// EnableSelfPing schedules self-pings to resource (room@service/nick) after
// interval of room inactivity. Empty from uses the bound JID; zero interval
// and timeout use the plugin defaults. Enabling an existing target is a no-op.
func (m *MUCSelfPing) EnableSelfPing(resource, from string, interval, timeout time.Duration) {
	if interval <= 0 {
		interval = m.Interval
	}
	if timeout <= 0 {
		timeout = m.Timeout
	}
	key := m.key(resource, from)
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.tasks == nil {
		return
	}
	if _, ok := m.tasks[key]; ok {
		return
	}
	m.startLocked(key, interval, timeout)
}

func (m *MUCSelfPing) startLocked(key SelfPingKey, interval, timeout time.Duration) {
	ctx, cancel := context.WithCancel(context.Background())
	task := &selfPingTask{interval: interval, timeout: timeout, reset: make(chan struct{}, 1), cancel: cancel}
	m.tasks[key] = task
	go m.run(ctx, key, task)
}

func (m *MUCSelfPing) run(ctx context.Context, key SelfPingKey, task *selfPingTask) {
	timer := time.NewTimer(task.interval)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-m.client.Done():
			return
		case <-task.reset:
			if !timer.Stop() {
				select {
				case <-timer.C:
				default:
				}
			}
			timer.Reset(task.interval)
		case <-timer.C:
			result, err := m.SendSelfPing(ctx, key.Resource, key.From, task.timeout)
			if ctx.Err() != nil {
				return
			}
			if err != nil {
				if errors.Is(err, xmpp.ErrNotConnected) || errors.Is(err, xmpp.ErrClosed) {
					return
				}
			} else {
				m.updateResult(key, result)
			}
			timer.Reset(task.interval)
		}
	}
}

func (m *MUCSelfPing) updateResult(key SelfPingKey, result PingStatus) {
	m.mu.Lock()
	if m.results == nil {
		m.mu.Unlock()
		return
	}
	previous := m.results[key]
	m.results[key] = result
	m.mu.Unlock()
	if result == previous {
		return
	}
	change := SelfPingChange{Key: key, Previous: previous, Result: result}
	_ = m.client.Events.Emit(context.Background(), "muc_ping_changed", change)
	_ = m.client.Events.Emit(context.Background(), "muc::"+key.Resource+"::ping_changed", change)
}

// DisableSelfPing cancels scheduled pings for resource and forgets its status.
func (m *MUCSelfPing) DisableSelfPing(resource, from string) {
	key := m.key(resource, from)
	m.mu.Lock()
	defer m.mu.Unlock()
	if task, ok := m.tasks[key]; ok {
		task.cancel()
		delete(m.tasks, key)
	}
	delete(m.results, key)
}

// UpdateNick moves scheduled pings from the previous occupant JID to the new one.
func (m *MUCSelfPing) UpdateNick(previous, current string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for key, task := range m.tasks {
		if key.Resource != previous {
			continue
		}
		task.cancel()
		delete(m.tasks, key)
		m.startLocked(SelfPingKey{Resource: current, From: key.From}, task.interval, task.timeout)
	}
}

// GetPingStatus returns the last scheduled ping result for resource.
func (m *MUCSelfPing) GetPingStatus(resource, from string) PingStatus {
	key := m.key(resource, from)
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.results[key]
}

// onActivity postpones scheduled pings for rooms that just showed activity.
func (m *MUCSelfPing) onActivity(_ context.Context, _ *xmpp.Client, s xmpp.Stanza) error {
	if msg, ok := s.(xmpp.Message); ok && msg.Type == xmpp.MessageError {
		return nil
	}
	if p, ok := s.(xmpp.Presence); ok && p.Type == "error" {
		return nil
	}
	room := xmpp.BareJIDString(s.StanzaFrom())
	to := s.StanzaTo()
	m.mu.Lock()
	defer m.mu.Unlock()
	for key, task := range m.tasks {
		if !strings.EqualFold(xmpp.BareJIDString(key.Resource), room) {
			continue
		}
		if to != "" && !strings.EqualFold(to, key.From) && !strings.EqualFold(xmpp.BareJIDString(to), key.From) {
			continue
		}
		select {
		case task.reset <- struct{}{}:
		default:
		}
	}
	return nil
}

func init() {
	registerSpecialized(410, func() xmpp.Plugin { return NewMUCSelfPing() })
}
