package handlers

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/automax/backend/internal/config"
	"github.com/automax/backend/internal/services"
	"github.com/automax/backend/pkg/zetron/simulator"
	"github.com/google/uuid"
)

// End to end: the dispatcher's "Alert fire station" request goes through the
// real Zetron client in status mode (as Automax 1/2) to the Zetron simulator,
// which must receive one TETRA status message per station radio_id.
func TestFireStationAlertsStatusModeThroughSimulator(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	sim := simulator.New(simulator.Options{})
	addr, _, err := sim.Listen(ctx, "127.0.0.1:0", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { cancel(); sim.Close() })

	alarm, err := services.NewZetronStationAlarm(config.ZetronConfig{
		Enabled: true, ACSAddr: addr.String(), Encoding: "utf16le", Requester: "automax",
		AlarmMode: "status", AlarmLine: "657", AlarmPriority: "normal", AlarmStatus: "40001", TimeoutSeconds: 3,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { alarm.Close() })

	registry, _ := fakeRegistry(t, http.StatusOK)
	status, out, raw := postAlarm(t, registry.URL, alarm, &alarmIncidentRepo{},
		`{"service_point_ids":["st-1"],"all":false,"incident_id":"`+uuid.NewString()+`"}`)
	if status != http.StatusOK || out.Zetron.Sent != 1 || !out.Zetron.AllSent {
		t.Fatalf("status %d body %s", status, raw)
	}

	var got []string
	for _, e := range sim.Log(0) {
		if e.Service == "acs" && e.Direction == "in" {
			got = append(got, e.XML)
		}
	}
	if len(got) != 1 {
		t.Fatalf("console got %d commands: %v", len(got), got)
	}
	for _, w := range []string{`<SendDataMessage`, `radioUnitId="22"`,
		`<TETRA priority="normal"><line>657</line></TETRA>`, `<data type="Status">40001</data>`} {
		if !strings.Contains(got[0], w) {
			t.Errorf("console command missing %q:\n%s", w, got[0])
		}
	}
	t.Logf("console received: %s", got[0])
}
