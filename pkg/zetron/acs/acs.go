// Package acs is a client for Acom Console Software (ICD 025-9595): it sends
// commands to one dispatcher console and returns Success, Fault or Status.
//
//	c := acs.New("10.0.5.21:22025", acs.Options{})
//	c.Start(ctx)
//	defer c.Close()
//	err := c.Do(ctx, &messages.SelectLine{Line: "10"})
package acs

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/automax/backend/pkg/zetron/messages"
	"github.com/automax/backend/pkg/zetron/transport"
)

// DefaultPort is the console's CAD port (tcp://host:22025/AcomConsole.Cad).
const DefaultPort = 22025

// Options configure a console client.
type Options struct {
	Transport transport.Options
	// Requester is written on every request for tracing (ICD 025-9594).
	Requester string
	// Timeout bounds each request when ctx has no deadline (default 15s).
	Timeout time.Duration
	// OnFault receives FaultResponses that answer no request, e.g. a PTT
	// override. Fault.Unsolicited is true.
	OnFault func(*messages.Fault)
}

// Client sends commands to one console.
type Client struct {
	t    *transport.Client
	opts Options
}

// New creates a client; call Start to connect.
func New(addr string, opts Options) *Client {
	if opts.Timeout <= 0 {
		opts.Timeout = 15 * time.Second
	}
	c := &Client{opts: opts}
	topts := opts.Transport
	userOnMessage := topts.OnMessage
	topts.OnMessage = func(x string) {
		name, _, _ := messages.Root(x)
		if name == "FaultResponse" && c.opts.OnFault != nil {
			var fr messages.FaultResponse
			if messages.Unmarshal(x, &fr) == nil {
				f := fr.AsFault()
				f.Unsolicited = true
				c.opts.OnFault(f)
				return
			}
		}
		if userOnMessage != nil {
			userOnMessage(x)
		}
	}
	c.t = transport.New(addr, topts)
	return c
}

// Dial creates a client, starts it and waits until it is connected.
func Dial(ctx context.Context, addr string, opts Options) (*Client, error) {
	c := New(addr, opts)
	c.Start(context.WithoutCancel(ctx))
	if err := c.t.WaitConnected(ctx); err != nil {
		c.Close()
		return nil, fmt.Errorf("zetron acs: connect %s: %w", addr, err)
	}
	return c, nil
}

func (c *Client) Start(ctx context.Context)               { c.t.Start(ctx) }
func (c *Client) Close() error                            { return c.t.Close() }
func (c *Client) State() transport.State                  { return c.t.State() }
func (c *Client) IsConnected() bool                       { return c.t.IsConnected() }
func (c *Client) WaitConnected(ctx context.Context) error { return c.t.WaitConnected(ctx) }
func (c *Client) Addr() string                            { return c.t.Addr() }
func (c *Client) LastReceived() time.Time                 { return c.t.LastReceived() }
func (c *Client) withTimeout(ctx context.Context) (context.Context, context.CancelFunc) {
	if _, ok := ctx.Deadline(); ok {
		return context.WithCancel(ctx)
	}
	return context.WithTimeout(ctx, c.opts.Timeout)
}

// ErrUnexpectedStatus is returned when a command is answered with a
// StatusResponse instead of Success or Fault.
var ErrUnexpectedStatus = errors.New("zetron acs: unexpected StatusResponse")

// Do sends a command and waits for its reply. It returns nil on
// SuccessResponse, a *messages.Fault on FaultResponse, a
// *messages.ValidationError if the command is invalid, or a transport error.
func (c *Client) Do(ctx context.Context, req messages.Request) error {
	st, err := c.request(ctx, req)
	if err != nil {
		return err
	}
	if st != nil {
		return ErrUnexpectedStatus
	}
	return nil
}

// Status asks for the console status (online/offline, selected and
// monitored lines).
func (c *Client) Status(ctx context.Context) (*messages.StatusResponse, error) {
	st, err := c.request(ctx, &messages.ConsoleStatus{})
	if err != nil {
		return nil, err
	}
	if st == nil {
		return nil, errors.New("zetron acs: ConsoleStatus answered without a StatusResponse")
	}
	return st, nil
}

// WaitOnline polls ConsoleStatus every interval until the console reports
// "online" or ctx is done. After ConsoleLogOn a console may take minutes.
func (c *Client) WaitOnline(ctx context.Context, interval time.Duration) (*messages.StatusResponse, error) {
	if interval <= 0 {
		interval = 5 * time.Second
	}
	for {
		st, err := c.Status(ctx)
		if err == nil && st.Online() {
			return st, nil
		}
		var f *messages.Fault
		if err != nil && !errors.As(err, &f) && !errors.Is(err, transport.ErrNotConnected) && !errors.Is(err, transport.ErrConnectionLost) {
			return nil, err
		}
		t := time.NewTimer(interval)
		select {
		case <-ctx.Done():
			t.Stop()
			return nil, ctx.Err()
		case <-t.C:
		}
	}
}

// LogOn logs the operator on. The password is sent in plain text, as the
// ICD requires; the connection must be on a protected network.
func (c *Client) LogOn(ctx context.Context, name, password, profile, screen string) error {
	return c.Do(ctx, &messages.ConsoleLogOn{LogOnName: name, Password: password, Profile: profile, Screen: screen})
}

func (c *Client) request(ctx context.Context, req messages.Request) (*messages.StatusResponse, error) {
	id := c.t.NextID()
	messages.SetMeta(req, id, c.opts.Requester)
	x, err := messages.Marshal(req)
	if err != nil {
		return nil, err
	}
	ctx, cancel := c.withTimeout(ctx)
	defer cancel()
	reply, err := c.t.Request(ctx, id, x)
	if err != nil {
		return nil, err
	}
	return messages.ParseReply(reply)
}
