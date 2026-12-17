package handlers

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/automax/backend/internal/models"
	"github.com/automax/backend/internal/services"
	"github.com/automax/backend/pkg/constants"
	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"
)

// fakeAlarm records the stations it was asked to alert; stations whose
// channel is "fail" fail.
type fakeAlarm struct {
	mu    sync.Mutex
	calls [][]services.StationAlarmTarget
}

func (f *fakeAlarm) AlarmStations(_ context.Context, st []services.StationAlarmTarget) []services.StationAlarmResult {
	f.mu.Lock()
	f.calls = append(f.calls, st)
	f.mu.Unlock()
	out := make([]services.StationAlarmResult, len(st))
	for i, s := range st {
		out[i] = services.StationAlarmResult{StationID: s.ID, StationName: s.Name, ChannelID: s.ChannelID, Status: services.StationAlarmSent}
		if s.ChannelID == "fail" {
			out[i].Status, out[i].Error = services.StationAlarmFailed, "Zetron console is not reachable"
		} else {
			now := time.Now()
			out[i].SentAt = &now
		}
	}
	return out
}

func (f *fakeAlarm) Close() error { return nil }

// alarmIncidentRepo serves one incident and records revisions.
type alarmIncidentRepo struct {
	fakeIncidentRepo
	mu   sync.Mutex
	revs []*models.IncidentRevision
}

func (r *alarmIncidentRepo) FindByIDWithRelations(_ context.Context, id uuid.UUID) (*models.Incident, error) {
	return &models.Incident{ID: id, IncidentNumber: "INC-9", Title: "Building fire", ReporterPhone: "0551234567"}, nil
}

func (r *alarmIncidentRepo) FindByID(ctx context.Context, id uuid.UUID) (*models.Incident, error) {
	return r.FindByIDWithRelations(ctx, id)
}

func (r *alarmIncidentRepo) CreateRevision(_ context.Context, rev *models.IncidentRevision) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.revs = append(r.revs, rev)
	return nil
}

// fakeRegistry serves fire stations and the fire-station-alerts endpoint.
func fakeRegistry(t *testing.T, alertStatus int) (*httptest.Server, *[]string) {
	t.Helper()
	var mu sync.Mutex
	var alertBodies []string
	stations := map[string]string{
		"st-1": `{"id":"st-1","name":"Khobar-1","radio_id":"22","is_active":true}`,
		"st-2": `{"id":"st-2","name":"Dammam-3","radio_id":"fail","is_active":true}`,
		"st-3": `{"id":"st-3","name":"Old","radio_id":"9","is_active":false}`,
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/dispatch/fire-station-alerts":
			body, _ := io.ReadAll(r.Body)
			mu.Lock()
			alertBodies = append(alertBodies, string(body))
			mu.Unlock()
			w.WriteHeader(alertStatus)
			if alertStatus == http.StatusOK {
				_, _ = w.Write([]byte(`{"success":true,"message":"fire stations alerted"}`))
			} else {
				_, _ = w.Write([]byte(`{"success":false,"message":"registry error"}`))
			}
		case r.Method == http.MethodGet && r.URL.Path == "/dispatch/service-points":
			if r.URL.Query().Get("page") != "1" {
				t.Errorf("unexpected page %s", r.URL.RawQuery)
			}
			_, _ = w.Write([]byte(`{"data":[` + stations["st-1"] + `,` + stations["st-2"] + `,` + stations["st-3"] + `],"total_pages":1}`))
		case r.Method == http.MethodGet && strings.HasPrefix(r.URL.Path, "/dispatch/service-points/"):
			st, ok := stations[strings.TrimPrefix(r.URL.Path, "/dispatch/service-points/")]
			if !ok {
				w.WriteHeader(http.StatusNotFound)
				_, _ = w.Write([]byte(`{"success":false}`))
				return
			}
			_, _ = w.Write([]byte(`{"success":true,"data":` + st + `}`))
		default:
			t.Errorf("unexpected %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(srv.Close)
	return srv, &alertBodies
}

type alarmResponse struct {
	Success bool              `json:"success"`
	Message string            `json:"message"`
	Zetron  ZetronAlarmReport `json:"zetron"`
}

func postAlarm(t *testing.T, base string, alarm services.ZetronStationAlarm, repo *alarmIncidentRepo, body string) (int, alarmResponse, string) {
	t.Helper()
	return postAlarmAs(t, &models.User{IsSuperAdmin: true}, base, alarm, repo, body)
}

// postAlarmAs posts as user, as RequirePermission leaves it in Locals.
func postAlarmAs(t *testing.T, user *models.User, base string, alarm services.ZetronStationAlarm, repo *alarmIncidentRepo, body string) (int, alarmResponse, string) {
	t.Helper()
	app := fiber.New()
	app.Use(func(c *fiber.Ctx) error {
		if user != nil {
			c.Locals(constants.ContextKeys.User, user)
		}
		return c.Next()
	})
	var a services.ZetronStationAlarm
	if alarm != nil {
		a = alarm
	}
	app.Post("/api/v1/dispatch/fire-station-alerts", NewDispatchProxy(base).ForwardFireStationAlerts(a, repo))
	req := httptest.NewRequest(http.MethodPost, "/api/v1/dispatch/fire-station-alerts", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	resp, err := app.Test(req, -1)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	var out alarmResponse
	_ = json.Unmarshal(raw, &out)
	return resp.StatusCode, out, string(raw)
}

func TestFireStationAlertsAlsoSoundsZetron(t *testing.T) {
	registry, bodies := fakeRegistry(t, http.StatusOK)
	alarm := &fakeAlarm{}
	repo := &alarmIncidentRepo{}
	incidentID := uuid.NewString()

	status, out, raw := postAlarm(t, registry.URL, alarm, repo,
		`{"service_point_ids":["st-1","st-2","missing","st-1"],"all":false,"incident_id":"`+incidentID+`"}`)
	// 2 of 3 stations got no alarm, so the overall outcome is a failure even
	// though Registry answered success.
	if status != http.StatusOK || out.Success || out.Message != "Zetron alarm failed for 2 of 3 fire station(s)" {
		t.Fatalf("status %d body %s", status, raw)
	}
	if len(*bodies) != 1 || !strings.Contains((*bodies)[0], `"service_point_ids"`) {
		t.Errorf("registry got %v", *bodies)
	}
	if len(alarm.calls) != 1 || len(alarm.calls[0]) != 2 {
		t.Fatalf("zetron calls = %+v", alarm.calls)
	}
	if got := alarm.calls[0][0]; got.ID != "st-1" || got.Name != "Khobar-1" || got.ChannelID != "22" {
		t.Errorf("first target = %+v", got)
	}

	z := out.Zetron
	if z.Sent != 1 || z.Failed != 2 || z.AllSent || len(z.Results) != 3 {
		t.Fatalf("report = %+v", z)
	}
	if z.Results[0].StationID != "st-1" || z.Results[0].Status != "sent" ||
		z.Results[1].StationID != "st-2" || z.Results[1].Status != "failed" ||
		z.Results[2].StationID != "missing" || z.Results[2].Error != "Fire station not found" {
		t.Errorf("results in request order = %+v", z.Results)
	}
	// Incident details (e.g. the reporter's phone) are never echoed back.
	if strings.Contains(raw, "0551234567") || strings.Contains(raw, `"payload"`) {
		t.Errorf("response exposes incident details: %s", raw)
	}
	if len(repo.revs) != 1 || !strings.Contains(repo.revs[0].ActionDescription, "Khobar-1: sent") ||
		!strings.Contains(repo.revs[0].ActionDescription, "Dammam-3: failed") {
		t.Errorf("revisions = %+v", repo.revs)
	}
}

func TestFireStationAlertsKeepsRegistrySuccessWhenAllSent(t *testing.T) {
	registry, _ := fakeRegistry(t, http.StatusOK)
	status, out, raw := postAlarm(t, registry.URL, &fakeAlarm{}, &alarmIncidentRepo{}, `{"service_point_ids":["st-1"]}`)
	if status != http.StatusOK || !out.Success || out.Message != "fire stations alerted" || !out.Zetron.AllSent {
		t.Fatalf("status %d body %s", status, raw)
	}
}

func TestFireStationAlertsSoundsZetronWhenRegistryFails(t *testing.T) {
	registry, _ := fakeRegistry(t, http.StatusInternalServerError)
	alarm := &fakeAlarm{}
	status, out, raw := postAlarm(t, registry.URL, alarm, &alarmIncidentRepo{}, `{"service_point_ids":["st-1"]}`)
	if status != http.StatusInternalServerError {
		t.Fatalf("status %d body %s", status, raw)
	}
	if len(alarm.calls) != 1 || out.Zetron.Sent != 1 || !out.Zetron.AllSent {
		t.Fatalf("zetron not sounded on registry failure: %s", raw)
	}
}

func TestFireStationAlertsAllUsesActiveStations(t *testing.T) {
	registry, _ := fakeRegistry(t, http.StatusOK)
	alarm := &fakeAlarm{}
	_, out, raw := postAlarm(t, registry.URL, alarm, &alarmIncidentRepo{}, `{"all":true}`)
	if len(alarm.calls) != 1 || len(alarm.calls[0]) != 2 || len(out.Zetron.Results) != 2 {
		t.Fatalf("all=true should alert the 2 active stations: %s", raw)
	}
}

func TestFireStationAlertsAllIsCappedAtStationLimit(t *testing.T) {
	old := maxAlarmStations
	maxAlarmStations = 1
	t.Cleanup(func() { maxAlarmStations = old })

	registry, _ := fakeRegistry(t, http.StatusOK)
	alarm := &fakeAlarm{}
	_, out, raw := postAlarm(t, registry.URL, alarm, &alarmIncidentRepo{}, `{"all":true}`)
	if len(alarm.calls) != 1 || len(alarm.calls[0]) != 1 {
		t.Fatalf("all=true must send at most maxAlarmStations to Zetron: %s", raw)
	}
	if len(out.Zetron.Results) != 2 || out.Zetron.AllSent || out.Zetron.Failed != 1 ||
		!strings.Contains(out.Zetron.Results[1].Error, "at most 1 fire stations") {
		t.Fatalf("station over the limit should be reported as failed: %s", raw)
	}
}

func TestFireStationAlertsWithoutZetronIsUnchanged(t *testing.T) {
	registry, bodies := fakeRegistry(t, http.StatusOK)
	status, _, raw := postAlarm(t, registry.URL, nil, &alarmIncidentRepo{}, `{"service_point_ids":["st-1"],"all":false}`)
	if status != http.StatusOK || raw != `{"success":true,"message":"fire stations alerted"}` || len(*bodies) != 1 {
		t.Fatalf("status %d body %s", status, raw)
	}
}

func TestFireStationAlertsRejectsBadInput(t *testing.T) {
	registry, bodies := fakeRegistry(t, http.StatusOK)
	for _, body := range []string{
		`not json`,
		`{"service_point_ids":[]}`,
		`{"service_point_ids":["st-1"],"incident_id":"nope"}`,
	} {
		status, _, raw := postAlarm(t, registry.URL, &fakeAlarm{}, &alarmIncidentRepo{}, body)
		if status != http.StatusBadRequest {
			t.Errorf("%s: status %d body %s", body, status, raw)
		}
	}
	if len(*bodies) != 0 {
		t.Errorf("bad requests reached Registry: %v", *bodies)
	}
}

// dispatch:create alone must not reach an incident: with incident_id the
// caller needs incidents:view, and nothing is alarmed or recorded otherwise.
func TestFireStationAlertsWithIncidentNeedsIncidentView(t *testing.T) {
	registry, bodies := fakeRegistry(t, http.StatusOK)
	alarm := &fakeAlarm{}
	repo := &alarmIncidentRepo{}
	body := `{"service_point_ids":["st-1"],"all":false,"incident_id":"` + uuid.NewString() + `"}`

	dispatcherOnly := &models.User{Roles: []models.Role{{Permissions: []models.Permission{{Code: "dispatch:create", IsActive: true}}}}}
	status, _, raw := postAlarmAs(t, dispatcherOnly, registry.URL, alarm, repo, body)
	if status != http.StatusForbidden {
		t.Fatalf("status %d body %s, want 403", status, raw)
	}
	if len(*bodies) != 0 || len(alarm.calls) != 0 || len(repo.revs) != 0 {
		t.Errorf("forbidden request still acted: registry=%v zetron=%v revisions=%v", *bodies, alarm.calls, repo.revs)
	}

	withView := &models.User{Roles: []models.Role{{Permissions: []models.Permission{{Code: "dispatch:create", IsActive: true}, {Code: "incidents:view", IsActive: true}}}}}
	if status, _, raw := postAlarmAs(t, withView, registry.URL, alarm, repo, body); status != http.StatusOK {
		t.Fatalf("with incidents:view: status %d body %s", status, raw)
	}
	if len(repo.revs) != 1 {
		t.Errorf("revisions = %d, want 1", len(repo.revs))
	}

	// Without incident_id, dispatch:create is enough (no incident is touched).
	if status, _, raw := postAlarmAs(t, dispatcherOnly, registry.URL, alarm, repo, `{"service_point_ids":["st-1"],"all":false}`); status != http.StatusOK {
		t.Fatalf("no incident: status %d body %s", status, raw)
	}
}
