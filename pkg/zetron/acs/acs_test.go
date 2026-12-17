package acs_test

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/automax/backend/pkg/zetron/acs"
	"github.com/automax/backend/pkg/zetron/messages"
	"github.com/automax/backend/pkg/zetron/simulator"
	"github.com/automax/backend/pkg/zetron/transport"
)

func setup(t *testing.T, so simulator.Options, ao acs.Options) (*simulator.Server, *acs.Client) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	sim := simulator.New(so)
	addr, _, err := sim.Listen(ctx, "127.0.0.1:0", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ao.Transport.ReconnectMin, ao.Transport.ReconnectMax = 20*time.Millisecond, 100*time.Millisecond
	dctx, dcancel := context.WithTimeout(ctx, 3*time.Second)
	defer dcancel()
	c, err := acs.Dial(dctx, addr.String(), ao)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close(); cancel(); sim.Close() })
	return sim, c
}

func ctx(t *testing.T) context.Context {
	c, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	t.Cleanup(cancel)
	return c
}

func TestCommandsAndStatus(t *testing.T) {
	_, c := setup(t, simulator.Options{}, acs.Options{Requester: "automax-test"})
	if err := c.LogOn(ctx(t), "johnsmith", "secret", "Dispatcher", "supervisor"); err != nil {
		t.Fatal(err)
	}
	for _, line := range []string{"10", "4", "5"} {
		if err := c.Do(ctx(t), &messages.SelectLine{Line: line}); err != nil {
			t.Fatal(err)
		}
	}
	cmds := []messages.Request{
		&messages.CallRadio{RadioUnitID: "310000800000022", Network: messages.Network{Kind: messages.NetTETRA, Line: "657", Priority: "normal", Mode: "halfDuplex"}},
		&messages.SendDataMessage{RadioUnitID: "202", Network: messages.Network{Kind: messages.NetDMR, Line: "674"}, Data: messages.DataPayload{Type: messages.DataTextMessage, Value: "Proceed to site"}},
		&messages.DialPhone{Line: "10", DialString: "0500000000"},
		&messages.SelectTalkgroup{TalkgroupID: "674007.2773.100"},
		&messages.AddTalkgroupToPatch{TalkgroupID: "674007.2773.100", PatchID: 2},
		&messages.InstantPage{PageName: "DTMF8080"},
		&messages.Ptt{State: "On"},
	}
	for _, cmd := range cmds {
		if err := c.Do(ctx(t), cmd); err != nil {
			t.Errorf("%T: %v", cmd, err)
		}
	}
	st, err := c.Status(ctx(t))
	if err != nil || !st.Online() {
		t.Fatalf("status %#v %v", st, err)
	}
	if ids, _ := st.Selected("radio"); !reflect.DeepEqual(ids, []int{4, 5, 10}) {
		t.Errorf("selected = %v", ids)
	}
}

func TestFaultsAndValidation(t *testing.T) {
	sim, c := setup(t, simulator.Options{}, acs.Options{})

	var ve *messages.ValidationError
	if err := c.Do(ctx(t), &messages.CallRadio{RadioUnitID: "1", Network: messages.Network{Kind: messages.NetDMR}}); !errors.As(err, &ve) {
		t.Errorf("missing line: want ValidationError, got %v", err)
	}

	sim.FailNext("CallRadio", "Acom.RadioException", "Radio not reachable")
	err := c.Do(ctx(t), &messages.CallRadio{RadioUnitID: "202", Network: messages.Network{Kind: messages.NetDMR, Line: "647"}})
	var f *messages.Fault
	if !errors.As(err, &f) || f.Type != "Acom.RadioException" || f.Message != "Radio not reachable" || f.Unsolicited {
		t.Errorf("want fault, got %v", err)
	}

	// The console must be in the conference first (ICD note).
	if err := c.Do(ctx(t), &messages.AddLineToConference{Line: "10", ConferenceID: 3}); !errors.As(err, &f) {
		t.Errorf("add before join: want fault, got %v", err)
	}
	if err := c.Do(ctx(t), &messages.JoinConference{ConferenceID: 3}); err != nil {
		t.Fatal(err)
	}
	if err := c.Do(ctx(t), &messages.AddLineToConference{Line: "10", ConferenceID: 3}); err != nil {
		t.Errorf("add after join: %v", err)
	}
}

func TestWaitOnline(t *testing.T) {
	_, c := setup(t, simulator.Options{OnlineDelay: 150 * time.Millisecond, RequireOnline: true}, acs.Options{})
	var f *messages.Fault
	if err := c.Do(ctx(t), &messages.SelectLine{Line: "1"}); !errors.As(err, &f) {
		t.Fatalf("offline console: want fault, got %v", err)
	}
	if err := c.LogOn(ctx(t), "op", "pw", "", ""); err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	st, err := c.WaitOnline(ctx(t), 20*time.Millisecond)
	if err != nil || !st.Online() || time.Since(start) < 100*time.Millisecond {
		t.Fatalf("WaitOnline %v after %v", err, time.Since(start))
	}
	if err := c.Do(ctx(t), &messages.SelectLine{Line: "1"}); err != nil {
		t.Errorf("online console: %v", err)
	}
}

func TestUnsolicitedFault(t *testing.T) {
	got := make(chan *messages.Fault, 1)
	sim, c := setup(t, simulator.Options{}, acs.Options{OnFault: func(f *messages.Fault) { got <- f }})
	if err := c.Do(ctx(t), &messages.Ptt{State: "On"}); err != nil {
		t.Fatal(err)
	}
	sim.SendUnsolicitedFault("Acom.PttOverride", "PTT overridden by another console")
	select {
	case f := <-got:
		if !f.Unsolicited || f.Type != "Acom.PttOverride" {
			t.Errorf("fault %#v", f)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("no unsolicited fault delivered")
	}
}

func TestReconnectKeepsWorking(t *testing.T) {
	sim, c := setup(t, simulator.Options{}, acs.Options{})
	if err := c.Do(ctx(t), &messages.SelectLine{Line: "1"}); err != nil {
		t.Fatal(err)
	}
	sim.DropConnections()
	// Commands during the outage fail fast; after reconnecting they work.
	deadline := time.Now().Add(3 * time.Second)
	for {
		err := c.Do(ctx(t), &messages.SelectLine{Line: "2"})
		if err == nil {
			break
		}
		if !errors.Is(err, transport.ErrNotConnected) && !errors.Is(err, transport.ErrConnectionLost) {
			t.Fatalf("unexpected error during reconnect: %v", err)
		}
		if time.Now().After(deadline) {
			t.Fatal("never reconnected")
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func TestPasswordNotInSimulatorLog(t *testing.T) {
	sim, c := setup(t, simulator.Options{}, acs.Options{})
	if err := c.LogOn(ctx(t), "op", "TopSecret1", "", ""); err != nil {
		t.Fatal(err)
	}
	for _, e := range sim.Log(0) {
		if e.Root == "ConsoleLogOn" && (contains(e.XML, "TopSecret1") || !contains(e.XML, "***")) {
			t.Errorf("password not redacted: %s", e.XML)
		}
	}
}

func contains(s, sub string) bool {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}
