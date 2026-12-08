// Package nms is a client for NMS / Surveyor (ICD 025-9626): it subscribes
// with a MessageRequest and delivers CadMessage events. Surveyor does not
// restore a dropped session, so the feed reconnects and subscribes again by
// itself.
//
//	feed := nms.New("10.0.5.10:30203", nms.Options{Subscriptions: []messages.Subscription{
//		{Name: messages.EventCallData, Category: messages.CategoryAll},
//	}})
//	feed.Start(ctx)
//	for ev := range feed.Events() { ... }
package nms

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"time"

	"github.com/automax/backend/pkg/zetron/messages"
	"github.com/automax/backend/pkg/zetron/transport"
)

// DefaultPort is Surveyor's default CAD port (tcp://host:30203/Acom.Cad).
// Each CAD system should have its own port.
const DefaultPort = 30203

// Options configure a feed.
type Options struct {
	Transport     transport.Options
	Subscriptions []messages.Subscription
	Requester     string
	// SubscribeTimeout bounds the MessageRequest reply (default 15s).
	SubscribeTimeout time.Duration
	// Buffer is the events channel size (default 256). When it is full the
	// reader waits, which pauses the socket rather than dropping events.
	Buffer int
	// TimeZone of the Acom's EventTime, which carries no zone (default UTC).
	TimeZone *time.Location
	// OnError receives messages that could not be parsed.
	OnError func(err error, raw string)
}

// Event is one CadMessage received from Surveyor.
type Event struct {
	*messages.CadMessage
	Raw       string
	Received  time.Time
	EventTime time.Time // zero if the header time could not be parsed
}

// Name returns the message name (Cli, LineAction, CallData, ...).
func (e Event) Name() string { return e.Message.Name }

// Feed is a self-healing Surveyor subscription.
type Feed struct {
	t      *transport.Client
	opts   Options
	events chan Event
	ctx    context.Context
	cancel context.CancelFunc

	mu         sync.Mutex
	subs       []messages.Subscription
	subscribed atomic.Bool
	closeOnce  sync.Once
}

// ErrNoSubscriptions is returned when no subscription is configured.
var ErrNoSubscriptions = errors.New("zetron nms: no subscriptions")

// New creates a feed; call Start to connect and subscribe.
func New(addr string, opts Options) *Feed {
	if opts.SubscribeTimeout <= 0 {
		opts.SubscribeTimeout = 15 * time.Second
	}
	if opts.Buffer <= 0 {
		opts.Buffer = 256
	}
	if opts.TimeZone == nil {
		opts.TimeZone = time.UTC
	}
	f := &Feed{opts: opts, events: make(chan Event, opts.Buffer), subs: opts.Subscriptions}
	topts := opts.Transport
	userState := topts.OnState
	topts.OnState = func(s transport.State, err error) {
		if s != transport.StateConnected && s != transport.StateInactive {
			f.subscribed.Store(false)
		}
		if userState != nil {
			userState(s, err)
		}
	}
	topts.OnConnect = func(ctx context.Context, c *transport.Client) error {
		return f.subscribe(ctx)
	}
	topts.OnMessage = f.onMessage
	f.t = transport.New(addr, topts)
	return f
}

// Start connects and keeps the subscription alive until ctx is done or Close.
func (f *Feed) Start(ctx context.Context) {
	f.ctx, f.cancel = context.WithCancel(ctx)
	f.t.Start(f.ctx)
}

// Close stops the feed and closes the Events channel.
func (f *Feed) Close() error {
	if f.cancel != nil {
		f.cancel() // unblocks a reader waiting to deliver an event
	}
	err := f.t.Close()
	f.closeOnce.Do(func() { close(f.events) })
	return err
}

// Events delivers CadMessages in arrival order. It is closed by Close.
func (f *Feed) Events() <-chan Event { return f.events }

func (f *Feed) State() transport.State  { return f.t.State() }
func (f *Feed) IsConnected() bool       { return f.t.IsConnected() }
func (f *Feed) LastReceived() time.Time { return f.t.LastReceived() }

// Subscribed reports whether the current connection has an accepted
// MessageRequest.
func (f *Feed) Subscribed() bool { return f.subscribed.Load() }

// WaitSubscribed blocks until the feed is subscribed or ctx is done.
func (f *Feed) WaitSubscribed(ctx context.Context) error {
	t := time.NewTicker(20 * time.Millisecond)
	defer t.Stop()
	for !f.Subscribed() {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-t.C:
		}
	}
	return nil
}

// Resubscribe replaces the subscription now and on every later reconnect.
func (f *Feed) Resubscribe(ctx context.Context, subs []messages.Subscription) error {
	req := &messages.MessageRequest{Messages: subs}
	if err := req.Validate(); err != nil {
		return err
	}
	f.mu.Lock()
	f.subs = subs
	f.mu.Unlock()
	return f.subscribe(ctx)
}

func (f *Feed) subscribe(ctx context.Context) error {
	f.mu.Lock()
	subs := f.subs
	f.mu.Unlock()
	if len(subs) == 0 {
		return ErrNoSubscriptions
	}
	req := &messages.MessageRequest{Messages: subs}
	id := f.t.NextID()
	messages.SetMeta(req, id, f.opts.Requester)
	x, err := messages.Marshal(req)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, f.opts.SubscribeTimeout)
	defer cancel()
	reply, err := f.t.Request(ctx, id, x)
	if err != nil {
		return fmt.Errorf("zetron nms: subscribe: %w", err)
	}
	if _, err := messages.ParseReply(reply); err != nil {
		return fmt.Errorf("zetron nms: subscribe refused: %w", err)
	}
	f.subscribed.Store(true)
	return nil
}

func (f *Feed) onMessage(x string) {
	name, _, err := messages.Root(x)
	if err != nil || name != "CadMessage" {
		if f.opts.OnError != nil {
			f.opts.OnError(fmt.Errorf("zetron nms: unexpected message %q", name), x)
		}
		return
	}
	m, err := messages.ParseCadMessage(x)
	if err != nil {
		if f.opts.OnError != nil {
			f.opts.OnError(err, x)
		}
		return
	}
	ev := Event{CadMessage: m, Raw: x, Received: time.Now()}
	if t, err := m.Header.Time(f.opts.TimeZone); err == nil {
		ev.EventTime = t
	}
	ctx := f.ctx
	if ctx == nil {
		ctx = context.Background()
	}
	select {
	case f.events <- ev:
	case <-ctx.Done():
	}
}
