package transport_test

import (
	"context"
	"errors"
	"net"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/automax/backend/pkg/zetron/messages"
	"github.com/automax/backend/pkg/zetron/simulator"
	"github.com/automax/backend/pkg/zetron/transport"
)

func startSim(t *testing.T, opts simulator.Options) (*simulator.Server, string) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	sim := simulator.New(opts)
	acs, _, err := sim.Listen(ctx, "127.0.0.1:0", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { cancel(); sim.Close() })
	return sim, acs.String()
}

func fastOpts() transport.Options {
	return transport.Options{ReconnectMin: 20 * time.Millisecond, ReconnectMax: 100 * time.Millisecond, DialTimeout: time.Second}
}

func connect(t *testing.T, addr string, o transport.Options) *transport.Client {
	t.Helper()
	c := transport.New(addr, o)
	c.Start(context.Background())
	t.Cleanup(func() { c.Close() })
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if err := c.WaitConnected(ctx); err != nil {
		t.Fatal(err)
	}
	return c
}

func selectLine(c *transport.Client, line string) (string, string) {
	id := c.NextID()
	req := &messages.SelectLine{Line: line}
	messages.SetMeta(req, id, "test")
	x, _ := messages.Marshal(req)
	return id, x
}

func TestRequestMatchesByID(t *testing.T) {
	_, addr := startSim(t, simulator.Options{ReplyDelay: 5 * time.Millisecond})
	c := connect(t, addr, fastOpts())

	var wg sync.WaitGroup
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			id, x := selectLine(c, "10")
			ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			defer cancel()
			reply, err := c.Request(ctx, id, x)
			if err != nil {
				t.Error(err)
				return
			}
			if _, rid, _ := messages.Root(reply); rid != id {
				t.Errorf("reply id %q for request %q", rid, id)
			}
		}()
	}
	wg.Wait()
}

func TestReplyWithoutIDMatchesOldest(t *testing.T) {
	no := false
	_, addr := startSim(t, simulator.Options{EchoIDs: &no})
	c := connect(t, addr, fastOpts())
	id, x := selectLine(c, "10")
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	reply, err := c.Request(ctx, id, x)
	if err != nil || !strings.HasPrefix(reply, "<SuccessResponse") {
		t.Fatalf("reply %q, %v", reply, err)
	}
}

func TestReconnectsAfterDrop(t *testing.T) {
	sim, addr := startSim(t, simulator.Options{})
	var mu sync.Mutex
	var states []transport.State
	o := fastOpts()
	o.OnState = func(s transport.State, _ error) { mu.Lock(); states = append(states, s); mu.Unlock() }
	c := connect(t, addr, o)
	// One round trip guarantees the simulator has registered the connection.
	id0, x0 := selectLine(c, "10")
	if _, err := c.Request(context.Background(), id0, x0); err != nil {
		t.Fatal(err)
	}

	sim.DropConnections()
	deadline := time.Now().Add(3 * time.Second)
	for {
		mu.Lock()
		n := len(states)
		mu.Unlock()
		if n >= 4 && c.IsConnected() { // connecting, connected, disconnected, connecting, connected...
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("did not reconnect; states %v", states)
		}
		time.Sleep(10 * time.Millisecond)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if err := c.WaitConnected(ctx); err != nil {
		t.Fatal(err)
	}
	id, x := selectLine(c, "11")
	if _, err := c.Request(ctx, id, x); err != nil {
		t.Fatalf("request after reconnect: %v", err)
	}
}

func TestPendingFailsWhenConnectionDrops(t *testing.T) {
	sim, addr := startSim(t, simulator.Options{ReplyDelay: 500 * time.Millisecond})
	c := connect(t, addr, fastOpts())
	id, x := selectLine(c, "10")
	go func() { time.Sleep(50 * time.Millisecond); sim.DropConnections() }()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if _, err := c.Request(ctx, id, x); !errors.Is(err, transport.ErrConnectionLost) {
		t.Fatalf("want ErrConnectionLost, got %v", err)
	}
}

func TestNotConnected(t *testing.T) {
	l, _ := net.Listen("tcp", "127.0.0.1:0")
	addr := l.Addr().String()
	l.Close() // nothing listens here now
	c := transport.New(addr, fastOpts())
	c.Start(context.Background())
	defer c.Close()
	if _, err := c.Request(context.Background(), "1", "<ConsoleStatus/>"); !errors.Is(err, transport.ErrNotConnected) {
		t.Fatalf("want ErrNotConnected, got %v", err)
	}
	if err := c.Send("<x/>"); !errors.Is(err, transport.ErrNotConnected) {
		t.Fatalf("Send: want ErrNotConnected, got %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	if err := c.WaitConnected(ctx); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("WaitConnected: %v", err)
	}
}

func TestInactivity(t *testing.T) {
	_, addr := startSim(t, simulator.Options{})
	o := fastOpts()
	o.InactiveAfter = 80 * time.Millisecond
	c := connect(t, addr, o)
	deadline := time.Now().Add(2 * time.Second)
	for c.State() != transport.StateInactive {
		if time.Now().After(deadline) {
			t.Fatalf("state %v, want inactive", c.State())
		}
		time.Sleep(10 * time.Millisecond)
	}
	if !c.IsConnected() {
		t.Error("inactive must still count as connected")
	}
	id, x := selectLine(c, "10")
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if _, err := c.Request(ctx, id, x); err != nil {
		t.Fatal(err)
	}
	if s := c.State(); s != transport.StateConnected {
		t.Errorf("after a reply state = %v, want connected", s)
	}
}

func TestDuplicateIDRefused(t *testing.T) {
	_, addr := startSim(t, simulator.Options{ReplyDelay: 200 * time.Millisecond})
	c := connect(t, addr, fastOpts())
	_, x := selectLine(c, "10")
	go c.Request(context.Background(), "same", x)
	time.Sleep(30 * time.Millisecond)
	if _, err := c.Request(context.Background(), "same", x); !errors.Is(err, transport.ErrDuplicateID) {
		t.Fatalf("want ErrDuplicateID, got %v", err)
	}
}
