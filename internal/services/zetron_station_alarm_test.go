package services

import (
	"context"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/automax/backend/internal/config"
	"github.com/automax/backend/pkg/zetron/simulator"
)

// startZetronSim runs the Zetron simulator on a free port and returns it
// with its console address.
func startZetronSim(t *testing.T, opts simulator.Options) (*simulator.Server, string) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	sim := simulator.New(opts)
	addr, _, err := sim.Listen(ctx, "127.0.0.1:0", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { cancel(); sim.Close() })
	return sim, addr.String()
}

func zetronTestConfig(addr string) config.ZetronConfig {
	return config.ZetronConfig{
		Enabled: true, ACSAddr: addr, Encoding: "utf16le", Requester: "automax-test",
		AlarmMode: ZetronAlarmModeChannel, AlarmLine: "10", AlarmPage: "STATION_ALERT", TimeoutSeconds: 3,
	}
}

func newTestAlarm(t *testing.T, cfg config.ZetronConfig) ZetronStationAlarm {
	t.Helper()
	a, err := NewZetronStationAlarm(cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { a.Close() })
	return a
}

// consoleCommands returns the XML of every command the simulated console
// received, in order.
func consoleCommands(sim *simulator.Server) []string {
	var out []string
	for _, e := range sim.Log(0) {
		if e.Service == "acs" && e.Direction == "in" {
			out = append(out, e.XML)
		}
	}
	return out
}

func testCtx(t *testing.T) context.Context {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	t.Cleanup(cancel)
	return ctx
}

func TestZetronAlarmChannelModeTunesSelectsAndPages(t *testing.T) {
	sim, addr := startZetronSim(t, simulator.Options{})
	a := newTestAlarm(t, zetronTestConfig(addr))

	res := a.AlarmStations(testCtx(t), []StationAlarmTarget{
		{ID: "s1", Name: "Khobar-1", ChannelID: "22"},
		{ID: "s2", Name: "Dammam-3", ChannelID: "7"},
	})
	if len(res) != 2 || res[0].Status != StationAlarmSent || res[1].Status != StationAlarmSent {
		t.Fatalf("results = %+v", res)
	}
	if res[0].SentAt == nil || res[0].StationName != "Khobar-1" || res[0].ChannelID != "22" {
		t.Errorf("result 0 = %+v", res[0])
	}

	cmds := consoleCommands(sim)
	want := []string{
		"<SetRadioChannel", "<line>10</line>", "<channelId>22</channelId>",
		"<SelectLine", "<InstantPage", "<pageName>STATION_ALERT</pageName>",
		"<SetRadioChannel", "<channelId>7</channelId>",
		"<SelectLine", "<InstantPage",
	}
	joined := strings.Join(cmds, "\n")
	pos := 0
	for _, w := range want {
		i := strings.Index(joined[pos:], w)
		if i < 0 {
			t.Fatalf("missing %q (in order) in console commands:\n%s", w, joined)
		}
		pos += i + len(w)
	}
	if len(cmds) != 6 {
		t.Errorf("console got %d commands, want 6:\n%s", len(cmds), joined)
	}
}

func TestZetronAlarmPageModeUsesStationPage(t *testing.T) {
	sim, addr := startZetronSim(t, simulator.Options{})
	cfg := zetronTestConfig(addr)
	cfg.AlarmMode, cfg.AlarmLine, cfg.AlarmPage = ZetronAlarmModePage, "", "FS_{channel}"
	a := newTestAlarm(t, cfg)

	res := a.AlarmStations(testCtx(t), []StationAlarmTarget{{ID: "s1", ChannelID: "KHOBAR1"}})
	if res[0].Status != StationAlarmSent {
		t.Fatalf("result = %+v", res[0])
	}
	cmds := consoleCommands(sim)
	if len(cmds) != 1 || !strings.Contains(cmds[0], "<pageName>FS_KHOBAR1</pageName>") {
		t.Fatalf("console commands = %v", cmds)
	}
}

func TestZetronAlarmOneBadStationDoesNotStopTheOthers(t *testing.T) {
	sim, addr := startZetronSim(t, simulator.Options{})
	a := newTestAlarm(t, zetronTestConfig(addr))

	res := a.AlarmStations(testCtx(t), []StationAlarmTarget{
		{ID: "none", ChannelID: ""},
		{ID: "text", ChannelID: "abc"},
		{ID: "ok", ChannelID: "5"},
	})
	if res[0].Status != StationAlarmFailed || res[0].Error != "Fire station has no radio id configured" {
		t.Errorf("no channel: %+v", res[0])
	}
	if res[1].Status != StationAlarmFailed || !strings.Contains(res[1].Error, "not a valid number") {
		t.Errorf("text channel: %+v", res[1])
	}
	if res[2].Status != StationAlarmSent {
		t.Errorf("good station: %+v", res[2])
	}
	if n := len(consoleCommands(sim)); n != 3 {
		t.Errorf("console got %d commands, want 3 (only the good station)", n)
	}
}

func TestZetronAlarmReportsConsoleFault(t *testing.T) {
	sim, addr := startZetronSim(t, simulator.Options{})
	a := newTestAlarm(t, zetronTestConfig(addr))
	sim.FailNext("InstantPage", "System.InvalidOperationException", "Page not configured.")

	res := a.AlarmStations(testCtx(t), []StationAlarmTarget{{ID: "s1", ChannelID: "22"}, {ID: "s2", ChannelID: "23"}})
	if res[0].Status != StationAlarmFailed || res[0].Error != "Zetron rejected the alarm: Page not configured." {
		t.Errorf("faulted station: %+v", res[0])
	}
	if res[1].Status != StationAlarmSent {
		t.Errorf("next station: %+v", res[1])
	}
}

func TestZetronAlarmLogsOnWhenConsoleUserSet(t *testing.T) {
	sim, addr := startZetronSim(t, simulator.Options{RequireOnline: true, OnlineDelay: 100 * time.Millisecond})
	cfg := zetronTestConfig(addr)
	cfg.ConsoleUser, cfg.ConsolePassword = "dispatcher1", "secret"
	a := newTestAlarm(t, cfg)

	for i := 0; i < 2; i++ {
		res := a.AlarmStations(testCtx(t), []StationAlarmTarget{{ID: "s1", ChannelID: "22"}})
		if res[0].Status != StationAlarmSent {
			t.Fatalf("alarm %d: %+v", i, res[0])
		}
	}
	logOns := 0
	for _, x := range consoleCommands(sim) {
		if strings.Contains(x, "<ConsoleLogOn") {
			logOns++
		}
	}
	if logOns != 1 {
		t.Errorf("ConsoleLogOn sent %d times, want 1", logOns)
	}
}

func TestZetronAlarmConsoleUnreachable(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := l.Addr().String()
	l.Close() // nothing listens here any more

	a := newTestAlarm(t, zetronTestConfig(addr))
	res := a.AlarmStations(testCtx(t), []StationAlarmTarget{{ID: "s1", ChannelID: "22"}, {ID: "s2", ChannelID: "23"}})
	for _, r := range res {
		if r.Status != StationAlarmFailed || r.Error != "Zetron console is not reachable" {
			t.Errorf("result = %+v", r)
		}
	}
}

func TestZetronConfigValidation(t *testing.T) {
	good := zetronTestConfig("127.0.0.1:22025")
	cases := map[string]func(*config.ZetronConfig){
		"no address":        func(c *config.ZetronConfig) { c.ACSAddr = " " },
		"bad mode":          func(c *config.ZetronConfig) { c.AlarmMode = "siren" },
		"channel no line":   func(c *config.ZetronConfig) { c.AlarmLine = "" },
		"no page":           func(c *config.ZetronConfig) { c.AlarmPage = "" },
		"zero timeout":      func(c *config.ZetronConfig) { c.TimeoutSeconds = 0 },
		"user, no password": func(c *config.ZetronConfig) { c.ConsoleUser = "op" },
		"bad encoding":      func(c *config.ZetronConfig) { c.Encoding = "latin1" },
	}
	for name, mutate := range cases {
		cfg := good
		mutate(&cfg)
		if a, err := NewZetronStationAlarm(cfg); err == nil {
			a.Close()
			t.Errorf("%s: expected an error", name)
		}
	}
}

// Status mode must send what Automax 1/2 send in production (their
// MessagerService.SendMessage), once per station, not only the first one.
func TestZetronAlarmStatusModeSendsLegacyStatusMessage(t *testing.T) {
	sim, addr := startZetronSim(t, simulator.Options{})
	cfg := zetronTestConfig(addr)
	cfg.AlarmMode, cfg.AlarmLine, cfg.AlarmPriority, cfg.AlarmStatus, cfg.AlarmPage = ZetronAlarmModeStatus, "657", "normal", "40001", ""
	a := newTestAlarm(t, cfg)

	res := a.AlarmStations(testCtx(t), []StationAlarmTarget{
		{ID: "s1", Name: "Khobar-1", ChannelID: "310000800000022"},
		{ID: "s2", Name: "Dammam-3", ChannelID: "310000800000023"},
	})
	if len(res) != 2 || res[0].Status != StationAlarmSent || res[1].Status != StationAlarmSent {
		t.Fatalf("results = %+v", res)
	}
	cmds := consoleCommands(sim)
	if len(cmds) != 2 {
		t.Fatalf("console got %d commands, want 2:\n%s", len(cmds), strings.Join(cmds, "\n"))
	}
	for i, radio := range []string{"310000800000022", "310000800000023"} {
		c := cmds[i]
		for _, w := range []string{
			"<SendDataMessage", `radioUnitId="` + radio + `"`,
			`<TETRA priority="normal"><line>657</line></TETRA>`,
			`<data type="Status">40001</data>`,
		} {
			if !strings.Contains(c, w) {
				t.Errorf("command %d missing %q:\n%s", i, w, c)
			}
		}
	}
}

func TestZetronAlarmStatusModeReportsFaultPerStation(t *testing.T) {
	sim, addr := startZetronSim(t, simulator.Options{})
	cfg := zetronTestConfig(addr)
	cfg.AlarmMode, cfg.AlarmLine, cfg.AlarmPriority, cfg.AlarmStatus = ZetronAlarmModeStatus, "657", "normal", "40001"
	a := newTestAlarm(t, cfg)
	sim.FailNext("SendDataMessage", "System.InvalidOperationException", "Radio unit not registered.")

	res := a.AlarmStations(testCtx(t), []StationAlarmTarget{
		{ID: "bad", ChannelID: "1"}, {ID: "none", ChannelID: ""}, {ID: "ok", ChannelID: "2"},
	})
	if res[0].Status != StationAlarmFailed || !strings.Contains(res[0].Error, "Radio unit not registered") {
		t.Errorf("fault: %+v", res[0])
	}
	if res[1].Status != StationAlarmFailed || res[1].Error != "Fire station has no radio id configured" {
		t.Errorf("no radio id: %+v", res[1])
	}
	if res[2].Status != StationAlarmSent {
		t.Errorf("good station: %+v", res[2])
	}
}

func TestZetronAlarmStatusModeConfigChecks(t *testing.T) {
	base := config.ZetronConfig{Enabled: true, ACSAddr: "127.0.0.1:1", Encoding: "utf16le", AlarmMode: "status",
		AlarmLine: "657", AlarmPriority: "normal", AlarmStatus: "40001", TimeoutSeconds: 3}
	for name, mut := range map[string]func(*config.ZetronConfig){
		"no line":      func(c *config.ZetronConfig) { c.AlarmLine = "" },
		"no status":    func(c *config.ZetronConfig) { c.AlarmStatus = "" },
		"bad priority": func(c *config.ZetronConfig) { c.AlarmPriority = "urgent" },
	} {
		c := base
		mut(&c)
		if err := validateZetronConfig(&c); err == nil {
			t.Errorf("%s: want a config error", name)
		}
	}
	c := base
	if err := validateZetronConfig(&c); err != nil {
		t.Errorf("valid status config rejected: %v", err)
	}
}
