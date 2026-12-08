// Package transport keeps a Zetron Messaging connection open over raw TCP:
// framing, automatic reconnection with back-off, request/reply correlation by
// the root "id" attribute, and inactivity detection (the equivalent of the
// ZMA's IsConnected, IsChannelActive and ChannelInActive).
package transport

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"sync"
	"sync/atomic"
	"time"

	"github.com/automax/backend/pkg/zetron/frame"
	"github.com/automax/backend/pkg/zetron/messages"
)

// State of the connection.
type State int

const (
	StateDisconnected State = iota
	StateConnecting
	StateConnected
	StateInactive // connected, but nothing received for Options.InactiveAfter
	StateClosed
)

func (s State) String() string {
	return [...]string{"disconnected", "connecting", "connected", "inactive", "closed"}[s]
}

var (
	ErrNotConnected   = errors.New("zetron: not connected")
	ErrConnectionLost = errors.New("zetron: connection lost before the reply")
	ErrClosed         = errors.New("zetron: client closed")
	ErrDuplicateID    = errors.New("zetron: request id already pending")
)

// Options configure a Client. Zero values get the defaults shown.
type Options struct {
	Encoding      frame.Encoding // UTF16LE
	MaxPayload    int            // frame.DefaultMaxPayload
	DialTimeout   time.Duration  // 5s
	WriteTimeout  time.Duration  // 5s
	ReconnectMin  time.Duration  // 1s
	ReconnectMax  time.Duration  // 30s
	InactiveAfter time.Duration  // 0 = off; e.g. 60s

	// OnConnect runs after every (re)connect, with the reader already running,
	// so it may call Request (Surveyor subscription). An error drops the
	// connection and it is retried.
	OnConnect func(ctx context.Context, c *Client) error
	// OnMessage receives messages that are not a reply to a pending request:
	// CadMessage events, or an unsolicited FaultResponse (PTT override).
	OnMessage func(xml string)
	// OnState is called on every state change; err is the cause of a drop.
	OnState func(s State, err error)

	Logger *slog.Logger
	// Dial replaces net.Dialer (tests, TLS tunnels).
	Dial func(ctx context.Context, addr string) (net.Conn, error)
}

func (o *Options) defaults() {
	if o.DialTimeout <= 0 {
		o.DialTimeout = 5 * time.Second
	}
	if o.WriteTimeout <= 0 {
		o.WriteTimeout = 5 * time.Second
	}
	if o.ReconnectMin <= 0 {
		o.ReconnectMin = time.Second
	}
	if o.ReconnectMax < o.ReconnectMin {
		o.ReconnectMax = 30 * time.Second
	}
	if o.Logger == nil {
		o.Logger = slog.New(slog.DiscardHandler)
	}
	if o.Dial == nil {
		d := &net.Dialer{Timeout: o.DialTimeout, KeepAlive: 30 * time.Second}
		o.Dial = func(ctx context.Context, addr string) (net.Conn, error) { return d.DialContext(ctx, "tcp", addr) }
	}
}

type pending struct {
	id    string
	reply chan result
}

type result struct {
	xml string
	err error
}

// Client is a self-healing connection to one Zetron service endpoint.
type Client struct {
	addr string
	opts Options

	mu      sync.Mutex
	conn    net.Conn
	writer  *frame.Writer
	state   State
	waiting []*pending // in send order, for replies without an id
	byID    map[string]*pending
	ready   chan struct{} // closed while connected; replaced on drop

	writeMu  sync.Mutex
	lastRecv atomic.Int64 // unix nanos
	seq      atomic.Uint64

	cancel context.CancelFunc
	done   chan struct{}
}

// New creates a client for addr ("host:port"). Call Start to connect.
func New(addr string, opts Options) *Client {
	opts.defaults()
	return &Client{addr: addr, opts: opts, byID: map[string]*pending{}, ready: make(chan struct{}), done: make(chan struct{})}
}

// Addr returns the remote address.
func (c *Client) Addr() string { return c.addr }

// Start connects in the background and keeps reconnecting until ctx is done
// or Close is called.
func (c *Client) Start(ctx context.Context) {
	ctx, c.cancel = context.WithCancel(ctx)
	go c.run(ctx)
}

// Close stops the client, fails pending requests and waits for the loop.
func (c *Client) Close() error {
	if c.cancel == nil {
		return nil
	}
	c.cancel()
	c.mu.Lock()
	if c.conn != nil {
		_ = c.conn.Close()
	}
	c.mu.Unlock()
	<-c.done
	return nil
}

// State returns the current connection state.
func (c *Client) State() State {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.state
}

// IsConnected reports whether the socket is open (also when inactive).
func (c *Client) IsConnected() bool {
	s := c.State()
	return s == StateConnected || s == StateInactive
}

// LastReceived is when the last frame arrived (zero if never).
func (c *Client) LastReceived() time.Time {
	n := c.lastRecv.Load()
	if n == 0 {
		return time.Time{}
	}
	return time.Unix(0, n)
}

// WaitConnected blocks until connected or ctx is done.
func (c *Client) WaitConnected(ctx context.Context) error {
	for {
		c.mu.Lock()
		ready, st := c.ready, c.state
		c.mu.Unlock()
		if st == StateClosed {
			return ErrClosed
		}
		select {
		case <-ready:
			return nil
		case <-ctx.Done():
			return ctx.Err()
		case <-c.done:
			return ErrClosed
		}
	}
}

// NextID returns a new correlation id, unique for this process.
func (c *Client) NextID() string {
	return fmt.Sprintf("automax-%d-%d", time.Now().UnixNano(), c.seq.Add(1))
}

// Send writes a message without waiting for a reply.
func (c *Client) Send(xml string) error {
	c.mu.Lock()
	w, conn := c.writer, c.conn
	c.mu.Unlock()
	if w == nil {
		return ErrNotConnected
	}
	return c.write(conn, w, xml)
}

func (c *Client) write(conn net.Conn, w *frame.Writer, xml string) error {
	c.writeMu.Lock()
	defer c.writeMu.Unlock()
	_ = conn.SetWriteDeadline(time.Now().Add(c.opts.WriteTimeout))
	if err := w.WriteMessage(xml); err != nil {
		_ = conn.Close() // the read loop notices and reconnects
		// The message may not have been sent; callers treat it like a drop.
		return fmt.Errorf("%w: write: %v", ErrConnectionLost, err)
	}
	return nil
}

// Request sends xml (whose root carries id) and waits for the reply with the
// same id. A reply without an id is matched to the oldest pending request,
// in case the service does not echo ids.
func (c *Client) Request(ctx context.Context, id, xml string) (string, error) {
	p := &pending{id: id, reply: make(chan result, 1)}
	c.mu.Lock()
	if c.writer == nil {
		c.mu.Unlock()
		return "", ErrNotConnected
	}
	if id != "" {
		if _, dup := c.byID[id]; dup {
			c.mu.Unlock()
			return "", ErrDuplicateID
		}
		c.byID[id] = p
	}
	c.waiting = append(c.waiting, p)
	w, conn := c.writer, c.conn
	c.mu.Unlock()

	if err := c.write(conn, w, xml); err != nil {
		c.forget(p)
		return "", err
	}
	select {
	case r := <-p.reply:
		return r.xml, r.err
	case <-ctx.Done():
		c.forget(p)
		return "", ctx.Err()
	}
}

func (c *Client) forget(p *pending) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.removeLocked(p)
}

func (c *Client) removeLocked(p *pending) {
	if p.id != "" && c.byID[p.id] == p {
		delete(c.byID, p.id)
	}
	for i, q := range c.waiting {
		if q == p {
			c.waiting = append(c.waiting[:i], c.waiting[i+1:]...)
			break
		}
	}
}

// dispatch routes an incoming message to its request, or to OnMessage.
func (c *Client) dispatch(xml string) {
	name, id, err := messages.Root(xml)
	isReply := err == nil && (name == "SuccessResponse" || name == "FaultResponse" || name == "StatusResponse")
	c.mu.Lock()
	var p *pending
	if isReply {
		if id != "" {
			p = c.byID[id]
		} else if len(c.waiting) > 0 {
			p = c.waiting[0]
		}
		if p != nil {
			c.removeLocked(p)
		}
	}
	c.mu.Unlock()
	if p != nil {
		p.reply <- result{xml: xml}
		return
	}
	if c.opts.OnMessage != nil {
		c.opts.OnMessage(xml)
	} else {
		c.opts.Logger.Debug("zetron: unhandled message", "root", name, "addr", c.addr)
	}
}

func (c *Client) setState(s State, err error) {
	c.mu.Lock()
	changed := c.state != s
	c.state = s
	c.mu.Unlock()
	if changed && c.opts.OnState != nil {
		c.opts.OnState(s, err)
	}
}

func (c *Client) run(ctx context.Context) {
	defer close(c.done)
	defer c.setState(StateClosed, nil)
	backoff := c.opts.ReconnectMin
	for ctx.Err() == nil {
		c.setState(StateConnecting, nil)
		dctx, cancel := context.WithTimeout(ctx, c.opts.DialTimeout)
		conn, err := c.opts.Dial(dctx, c.addr)
		cancel()
		if err != nil {
			c.setState(StateDisconnected, err)
			c.opts.Logger.Warn("zetron: connect failed", "addr", c.addr, "err", err, "retry_in", backoff)
			if !sleep(ctx, backoff) {
				return
			}
			backoff = min(2*backoff, c.opts.ReconnectMax)
			continue
		}
		start := time.Now()
		err = c.serve(ctx, conn)
		if ctx.Err() != nil {
			return
		}
		c.opts.Logger.Warn("zetron: connection dropped", "addr", c.addr, "err", err)
		if time.Since(start) > c.opts.ReconnectMax {
			backoff = c.opts.ReconnectMin // it was healthy for a while
		}
		if !sleep(ctx, backoff) {
			return
		}
		backoff = min(2*backoff, c.opts.ReconnectMax)
	}
}

// serve runs one connection until it fails.
func (c *Client) serve(ctx context.Context, conn net.Conn) error {
	c.mu.Lock()
	c.conn, c.writer = conn, frame.NewWriter(conn, c.opts.Encoding)
	c.mu.Unlock()
	c.lastRecv.Store(time.Now().UnixNano())

	readErr := make(chan error, 1)
	go func() {
		r := frame.NewReader(conn, c.opts.Encoding, c.opts.MaxPayload)
		for {
			msg, err := r.ReadMessage()
			if err != nil {
				readErr <- err
				return
			}
			c.lastRecv.Store(time.Now().UnixNano())
			if c.State() == StateInactive {
				c.setState(StateConnected, nil)
			}
			if msg != "" { // ZM0| frames carry nothing
				c.dispatch(msg)
			}
		}
	}()

	c.setState(StateConnected, nil)
	if c.opts.OnConnect != nil {
		c.mu.Lock()
		close(c.ready) // OnConnect may need Request
		c.mu.Unlock()
		if err := c.opts.OnConnect(ctx, c); err != nil {
			c.drop(conn, fmt.Errorf("on connect: %w", err))
			<-readErr
			return err
		}
	} else {
		c.mu.Lock()
		close(c.ready)
		c.mu.Unlock()
	}

	var tick <-chan time.Time
	if c.opts.InactiveAfter > 0 {
		t := time.NewTicker(c.opts.InactiveAfter / 4)
		defer t.Stop()
		tick = t.C
	}
	for {
		select {
		case err := <-readErr:
			c.drop(conn, err)
			return err
		case <-ctx.Done():
			c.drop(conn, ctx.Err())
			<-readErr
			return ctx.Err()
		case <-tick:
			if time.Since(c.LastReceived()) >= c.opts.InactiveAfter && c.State() == StateConnected {
				c.setState(StateInactive, nil)
			}
		}
	}
}

// drop closes conn, fails every pending request and resets readiness.
func (c *Client) drop(conn net.Conn, cause error) {
	_ = conn.Close()
	c.mu.Lock()
	waiting := c.waiting
	c.waiting, c.byID = nil, map[string]*pending{}
	c.conn, c.writer = nil, nil
	select {
	case <-c.ready:
		c.ready = make(chan struct{})
	default:
	}
	c.mu.Unlock()
	for _, p := range waiting {
		p.reply <- result{err: fmt.Errorf("%w: %v", ErrConnectionLost, cause)}
	}
	c.setState(StateDisconnected, cause)
}

func sleep(ctx context.Context, d time.Duration) bool {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-t.C:
		return true
	case <-ctx.Done():
		return false
	}
}
