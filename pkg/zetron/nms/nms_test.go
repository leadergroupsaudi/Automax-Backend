package nms_test

import (
	"context"
	"testing"
	"time"

	"github.com/automax/backend/pkg/zetron/acs"
	"github.com/automax/backend/pkg/zetron/messages"
	"github.com/automax/backend/pkg/zetron/nms"
	"github.com/automax/backend/pkg/zetron/simulator"
)

type env struct {
	sim     *simulator.Server
	acsAddr string
	nmsAddr string
}

func startSim(t *testing.T) env {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	sim := simulator.New(simulator.Options{ConsoleNumber: 7})
	a, n, err := sim.Listen(ctx, "127.0.0.1:0", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { cancel(); sim.Close() })
	return env{sim, a.String(), n.String()}
}

func feed(t *testing.T, addr string, subs ...messages.Subscription) *nms.Feed {
	t.Helper()
	o := nms.Options{Subscriptions: subs}
	o.Transport.ReconnectMin, o.Transport.ReconnectMax = 20*time.Millisecond, 100*time.Millisecond
	f := nms.New(addr, o)
	f.Start(context.Background())
	t.Cleanup(func() { f.Close() })
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if err := f.WaitSubscribed(ctx); err != nil {
		t.Fatal(err)
	}
	return f
}

func next(t *testing.T, f *nms.Feed) nms.Event {
	t.Helper()
	select {
	case ev := <-f.Events():
		return ev
	case <-time.After(2 * time.Second):
		t.Fatal("no event")
	}
	return nms.Event{}
}

func noEvent(t *testing.T, f *nms.Feed) {
	t.Helper()
	select {
	case ev := <-f.Events():
		t.Fatalf("unexpected event %s %s", ev.Name(), ev.Raw)
	case <-time.After(150 * time.Millisecond):
	}
}

func TestCallLifecycle(t *testing.T) {
	e := startSim(t)
	f := feed(t, e.nmsAddr, messages.Subscription{Name: messages.EventCallData, Category: messages.CategoryAll})

	ref, err := e.sim.StartCall(simulator.CallSpec{CLI: "0551234567", CND: "940", Emergency: true, Latitude: 26.4207, Longitude: 50.0888})
	if err != nil {
		t.Fatal(err)
	}
	ev := next(t, f)
	cd := ev.Message.CallData
	if ev.Name() != messages.EventCallData || cd.Reference != ref || ev.EventTime.IsZero() {
		t.Fatalf("event %#v", ev)
	}
	if v, _ := cd.Field(messages.FieldCLI); v != "0551234567" {
		t.Errorf("CLI %q", v)
	}
	if st, _, _ := cd.EnumField(messages.FieldState); st.Code != messages.StateRinging {
		t.Errorf("state %v", st)
	}
	if ct, _, _ := cd.EnumField(messages.FieldCallType); ct.Code != messages.CallTypeEmergencyAlarm {
		t.Errorf("call type %v", ct)
	}
	if loc, ok, err := cd.LocationField(); !ok || err != nil || loc.Latitude != 26.4207 {
		t.Errorf("location %v %v %v", loc, ok, err)
	}
	if n, _, _ := cd.IntField(messages.FieldConsoleNumber); n != 7 {
		t.Errorf("console %d", n)
	}

	if err := e.sim.AnswerCall(ref); err != nil {
		t.Fatal(err)
	}
	cd = next(t, f).Message.CallData
	if v, _, _ := cd.IntField(messages.FieldVersion); v != 1 {
		t.Errorf("version after answer = %d", v)
	}
	if _, ok, err := cd.TimeField(messages.FieldAnsweredTime); !ok || err != nil {
		t.Errorf("AnsweredTime %v %v", ok, err)
	}
	if err := e.sim.EndCall(ref); err != nil {
		t.Fatal(err)
	}
	if st, _, _ := next(t, f).Message.CallData.EnumField(messages.FieldState); st.Code != messages.StateEnded {
		t.Errorf("final state %v", st)
	}
}

func TestSubscriptionFilters(t *testing.T) {
	e := startSim(t)
	f := feed(t, e.nmsAddr, messages.Subscription{Name: messages.EventCli, Category: "Radio", Resources: "10-20"})
	if n := e.sim.EmitCli("5", "Radio", "111", "SELCAL"); n != 0 {
		t.Errorf("resource 5 delivered to %d", n)
	}
	if n := e.sim.EmitCli("15", "Phone", "111", "PHONE"); n != 0 {
		t.Errorf("category Phone delivered to %d", n)
	}
	noEvent(t, f)
	e.sim.EmitCli("15", "Radio", "234517", "SELCAL")
	ev := next(t, f)
	if ev.Message.Cli.Number != "234517" || ev.Header.Resource.ID != "15" {
		t.Errorf("cli %#v", ev.Message.Cli)
	}
	// CallData was not subscribed.
	e.sim.StartCall(simulator.CallSpec{CLI: "1"})
	noEvent(t, f)

	// Resubscribe replaces the subscription.
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if err := f.Resubscribe(ctx, []messages.Subscription{{Name: messages.EventPTT, Category: "P25CSSI"}}); err != nil {
		t.Fatal(err)
	}
	e.sim.EmitCli("15", "Radio", "234517", "SELCAL")
	noEvent(t, f)
	e.sim.EmitPTT(messages.PTT{Type: "Group", SourceID: "4357.232.82", DestinationID: "4357.232.9", Direction: "Incoming", PttType: "Start"})
	if ev := next(t, f); ev.Message.PTT == nil || ev.Message.PTT.PttType != "Start" {
		t.Errorf("ptt %#v", ev)
	}
}

func TestResubscribesAfterReconnect(t *testing.T) {
	e := startSim(t)
	f := feed(t, e.nmsAddr, messages.Subscription{Name: messages.EventCallData, Category: messages.CategoryAll})
	e.sim.DropConnections()
	deadline := time.Now().Add(3 * time.Second)
	for {
		// After the drop, Subscribed goes false, then true again once the
		// feed reconnects and sends MessageRequest again.
		if f.Subscribed() && e.sim.Subscribers() == 1 {
			if _, err := e.sim.StartCall(simulator.CallSpec{CLI: "999"}); err != nil {
				t.Fatal(err)
			}
			select {
			case ev := <-f.Events():
				if v, _ := ev.Message.CallData.Field(messages.FieldCLI); v == "999" {
					return
				}
			case <-time.After(200 * time.Millisecond):
			}
		}
		if time.Now().After(deadline) {
			t.Fatal("no events after reconnect")
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func TestConsoleCommandRaisesLineAction(t *testing.T) {
	e := startSim(t)
	f := feed(t, e.nmsAddr, messages.Subscription{Name: messages.EventLineAction, Category: "Radio"})
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	c, err := acs.Dial(ctx, e.acsAddr, acs.Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if err := c.Do(ctx, &messages.SelectLine{Line: "356"}); err != nil {
		t.Fatal(err)
	}
	ev := next(t, f)
	if la := ev.Message.LineAction; la == nil || la.Action != "Select" || la.Console != "7" || ev.Header.Resource.ID != "356" {
		t.Errorf("line action %#v", ev)
	}
}

func TestInvalidSubscriptionNeverConnects(t *testing.T) {
	e := startSim(t)
	o := nms.Options{Subscriptions: []messages.Subscription{{Name: "CallData", Category: "All", Resources: "1-3"}}}
	o.Transport.ReconnectMin, o.Transport.ReconnectMax = 20*time.Millisecond, 50*time.Millisecond
	f := nms.New(e.nmsAddr, o)
	f.Start(context.Background())
	defer f.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()
	if err := f.WaitSubscribed(ctx); err == nil {
		t.Fatal("an invalid subscription must not succeed")
	}
}
