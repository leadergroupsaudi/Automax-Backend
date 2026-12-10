package handlers

import (
	"context"
	"errors"
	"github.com/automax/backend/internal/models"
	"github.com/google/uuid"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/automax/backend/internal/repository"
	"github.com/automax/backend/pkg/constants"
	"github.com/gofiber/fiber/v2"
)

func TestDispatchProxyForwardsMethodPathQueryAndBody(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/dispatch/resource-types/abc" {
			t.Errorf("path %s", r.URL.Path)
		}
		if r.URL.Query().Get("page") != "2" || r.URL.Query().Get("search") != "truck" {
			t.Errorf("query %s", r.URL.RawQuery)
		}
		if r.Method != http.MethodPut {
			t.Errorf("method %s", r.Method)
		}
		if r.Header.Get("Authorization") != "" {
			t.Error("authorization was forwarded")
		}
		body, _ := io.ReadAll(r.Body)
		if string(body) != `{"name":"Truck"}` {
			t.Errorf("body %s", body)
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"success":true,"data":{"name":"Truck"}}`))
	}))
	t.Cleanup(upstream.Close)

	app := fiber.New()
	proxy := NewDispatchProxy(upstream.URL)
	app.Put("/api/v1/dispatch/*", proxy.Forward)
	req := httptest.NewRequest(http.MethodPut, "/api/v1/dispatch/resource-types/abc?page=2&search=truck", strings.NewReader(`{"name":"Truck"}`))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer secret")
	resp, err := app.Test(req, -1)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status %d", resp.StatusCode)
	}
	raw, _ := io.ReadAll(resp.Body)
	if !strings.Contains(string(raw), `"name":"Truck"`) {
		t.Fatalf("body %s", raw)
	}
}

func TestDispatchProxyForwardsFireStationAlert(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		if r.Method != http.MethodPost || r.URL.Path != "/dispatch/fire-station-alerts" {
			t.Errorf("unexpected %s %s", r.Method, r.URL.Path)
		}
		if !strings.Contains(string(body), `"service_point_ids"`) {
			t.Errorf("body %s", body)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"success":true,"message":"fire stations alerted"}`))
	}))
	t.Cleanup(upstream.Close)

	app := fiber.New()
	app.Post("/api/v1/dispatch/*", NewDispatchProxy(upstream.URL).Forward)
	req := httptest.NewRequest(http.MethodPost, "/api/v1/dispatch/fire-station-alerts", strings.NewReader(`{"service_point_ids":["6fe332a8-dee8-40c6-ba6b-c1436c7963e4"],"all":false}`))
	req.Header.Set("Content-Type", "application/json")
	resp, err := app.Test(req, -1)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(raw), "fire stations alerted") {
		t.Fatalf("status %d body %s", resp.StatusCode, raw)
	}
}

func TestDispatchProxyStampsDispatcherOnFireStationAlert(t *testing.T) {
	var got string
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		got = string(raw)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"success":true,"message":"fire stations alerted"}`))
	}))
	t.Cleanup(upstream.Close)
	proxy := NewDispatchProxy(upstream.URL)
	proxy.SetUsers(fakeDispatchUsers{})
	userID := uuid.New()
	app := fiber.New()
	app.Post("/api/v1/dispatch/*", func(c *fiber.Ctx) error {
		c.Locals(constants.ContextKeys.UserID, userID)
		return proxy.Forward(c)
	})
	req := httptest.NewRequest(http.MethodPost, "/api/v1/dispatch/fire-station-alerts", strings.NewReader(`{"service_point_ids":["6fe332a8-dee8-40c6-ba6b-c1436c7963e4"],"all":false,"user_name":"Someone Else"}`))
	req.Header.Set("Content-Type", "application/json")
	resp, err := app.Test(req, -1)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK || !strings.Contains(got, `"user_name":"Super Admin"`) || strings.Contains(got, "Someone Else") {
		t.Fatalf("status %d body %s", resp.StatusCode, got)
	}
}

func TestDispatchProxyReportsMissingRegistry(t *testing.T) {
	app := fiber.New()
	app.Get("/api/v1/dispatch/*", NewDispatchProxy("").Forward)
	resp, err := app.Test(httptest.NewRequest(http.MethodGet, "/api/v1/dispatch/resources", nil), -1)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusServiceUnavailable {
		t.Fatalf("status %d", resp.StatusCode)
	}
}

func TestFetchUnitIncidentIDs(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		if r.Method != http.MethodPost || r.URL.Path != "/dispatch/resources/incidents" || string(body) != `{"resource_id":"u1"}` {
			t.Errorf("unexpected request %s %s %s", r.Method, r.URL.Path, body)
		}
		if strings.Contains(string(body), "bad") {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		_, _ = w.Write([]byte(`{"success":true,"data":{"incident_ids":["a","b"]}}`))
	}))
	t.Cleanup(upstream.Close)

	ids, err := NewDispatchProxy(upstream.URL).FetchUnitIncidentIDs(context.Background(), "u1")
	if err != nil || len(ids) != 2 || ids[0] != "a" {
		t.Fatalf("ids=%v err=%v", ids, err)
	}
	if _, err := NewDispatchProxy("").FetchUnitIncidentIDs(context.Background(), "u1"); err == nil {
		t.Fatal("expected error for unconfigured base")
	}
}

func TestFetchAcceptedDrivers(t *testing.T) {
	incidentID := uuid.New()
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		if r.Method != http.MethodPost || r.URL.Path != "/dispatch/incidents/accepted-drivers" || !strings.Contains(string(body), incidentID.String()) {
			t.Errorf("unexpected request %s %s %s", r.Method, r.URL.Path, body)
		}
		_, _ = w.Write([]byte(`{"success":true,"data":[{"incident_id":"` + incidentID.String() + `","driver_user_id":"","driver_name":"Khalid Noor"}]}`))
	}))
	t.Cleanup(upstream.Close)

	found, err := NewDispatchProxy(upstream.URL).FetchAcceptedDrivers(context.Background(), []string{incidentID.String()})
	if err != nil || found[incidentID.String()].DriverName != "Khalid Noor" {
		t.Fatalf("found=%v err=%v", found, err)
	}
	if _, err := NewDispatchProxy("").FetchAcceptedDrivers(context.Background(), []string{incidentID.String()}); err == nil {
		t.Fatal("expected error for unconfigured base")
	}
}

func TestStampAcceptedDriversKeepsTheAgentAndAddsTheDriver(t *testing.T) {
	incidentID := uuid.New()
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"success":true,"data":[{"incident_id":"` + incidentID.String() + `","driver_name":"Khalid Noor"}]}`))
	}))
	t.Cleanup(upstream.Close)

	handler := &IncidentHandler{dispatch: NewDispatchProxy(upstream.URL)}
	incidents := []models.IncidentResponse{{
		ID:       incidentID,
		Assignee: &models.UserResponse{FirstName: "Agent"},
	}}
	handler.stampAcceptedDrivers(context.Background(), incidents)
	if incidents[0].Assignee == nil || incidents[0].Assignee.FirstName != "Agent" {
		t.Fatalf("assignee %#v", incidents[0].Assignee)
	}
	if incidents[0].DriverName == nil || *incidents[0].DriverName != "Khalid Noor" {
		t.Fatalf("driver %#v", incidents[0].DriverName)
	}
	handler.stampAcceptedDrivers(context.Background(), nil)
}

type fakePusher struct {
	mu   sync.Mutex
	reqs []*models.PushRequest
}

func (f *fakePusher) Push(_ context.Context, r *models.PushRequest) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.reqs = append(f.reqs, r)
	return nil
}

func (f *fakePusher) count() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.reqs)
}

type fakeIncidentRepo struct{ repository.IncidentRepository }

func (fakeIncidentRepo) FindByID(_ context.Context, id uuid.UUID) (*models.Incident, error) {
	return &models.Incident{IncidentNumber: "INC-1", Title: "Fire", RecordType: "incident"}, nil
}

func (fakeIncidentRepo) GetNextRevisionNumber(context.Context, uuid.UUID) (int, error) {
	return 1, nil
}

func (fakeIncidentRepo) CreateRevision(context.Context, *models.IncidentRevision) error {
	return nil
}

func runDrivers(t *testing.T, status int, upstreamBody string) (*fakePusher, string) {
	pusher, _, got := runDriversAs(t, &models.User{IsSuperAdmin: true}, status, upstreamBody)
	return pusher, got
}

// runDriversAs posts as user, as RequirePermission leaves it in Locals, and
// also returns the HTTP status and whether Registry was called.
func runDriversAs(t *testing.T, user *models.User, status int, upstreamBody string) (*fakePusher, int, string) {
	t.Helper()
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/dispatch/resources/drivers" {
			t.Errorf("path %s", r.URL.Path)
		}
		w.WriteHeader(status)
		_, _ = w.Write([]byte(upstreamBody))
	}))
	t.Cleanup(upstream.Close)
	pusher := &fakePusher{}
	app := fiber.New()
	app.Use(func(c *fiber.Ctx) error {
		if user != nil {
			c.Locals(constants.ContextKeys.User, user)
		}
		return c.Next()
	})
	app.Post("/api/v1/dispatch/resources/drivers", NewDispatchProxy(upstream.URL).ForwardDrivers(pusher, fakeIncidentRepo{}))
	body := `{"service_id":"` + uuid.NewString() + `","incident_id":"` + uuid.NewString() + `"}`
	resp, err := app.Test(httptest.NewRequest(http.MethodPost, "/api/v1/dispatch/resources/drivers", strings.NewReader(body)))
	if err != nil {
		t.Fatal(err)
	}
	got, _ := io.ReadAll(resp.Body)
	return pusher, resp.StatusCode, string(got)
}

// Drivers are told the incident's number and title, so dispatch:create alone
// must not be enough: nothing is forwarded or pushed without incidents:view.
func TestForwardDriversNeedsIncidentView(t *testing.T) {
	ids := `{"success":true,"data":{"driver_user_ids":["` + uuid.NewString() + `"]}}`
	dispatcherOnly := &models.User{Roles: []models.Role{{Permissions: []models.Permission{{Code: "dispatch:create", IsActive: true}}}}}
	pusher, status, body := runDriversAs(t, dispatcherOnly, 200, ids)
	if status != http.StatusForbidden {
		t.Fatalf("status %d body %s, want 403", status, body)
	}
	time.Sleep(100 * time.Millisecond)
	if pusher.count() != 0 {
		t.Fatalf("pushes = %d, want 0", pusher.count())
	}
}

func TestForwardDriversPushesToEachDriver(t *testing.T) {
	ids := `{"success":true,"data":{"driver_user_ids":["` + uuid.NewString() + `","` + uuid.NewString() + `","bad"]}}`
	pusher, got := runDrivers(t, 200, ids)
	if got != ids {
		t.Errorf("response altered: %s", got)
	}
	deadline := time.Now().Add(2 * time.Second)
	for pusher.count() < 2 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if pusher.count() != 2 {
		t.Fatalf("pushes = %d, want 2", pusher.count())
	}
}

func TestForwardDriversNoPushOnUpstreamError(t *testing.T) {
	pusher, _ := runDrivers(t, 400, `{"success":false}`)
	time.Sleep(100 * time.Millisecond)
	if pusher.count() != 0 {
		t.Fatalf("pushes = %d, want 0", pusher.count())
	}
}

func TestSetResourceIncident(t *testing.T) {
	var gotBody string
	status := http.StatusOK
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		gotBody = string(b)
		if r.Method != http.MethodPatch || r.URL.Path != "/dispatch/resources/u1/incident" {
			t.Errorf("unexpected %s %s", r.Method, r.URL.Path)
		}
		w.WriteHeader(status)
	}))
	t.Cleanup(upstream.Close)
	p := NewDispatchProxy(upstream.URL)

	id := uuid.New()
	if err := p.SetResourceIncident(context.Background(), "u1", &id); err != nil || gotBody != `{"incident_id":"`+id.String()+`"}` {
		t.Fatalf("uuid body=%s err=%v", gotBody, err)
	}
	if err := p.SetResourceIncident(context.Background(), "u1", nil); err != nil || gotBody != `{"incident_id":null}` {
		t.Fatalf("null body=%s err=%v", gotBody, err)
	}
	status = http.StatusNotFound
	if err := p.SetResourceIncident(context.Background(), "u1", &id); err == nil {
		t.Fatal("expected error on 404")
	}
}

func TestFetchUnit(t *testing.T) {
	status := http.StatusOK
	body := `{"data":{"id":"u-1","unique_id":"UNQ-9","plate_number":"ABC 1234","driver_user_id":"11111111-1111-1111-1111-111111111111"}}`
	var gotMethod, gotPath string
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotMethod, gotPath = r.Method, r.URL.Path
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}))
	defer upstream.Close()
	proxy := NewDispatchProxy(upstream.URL)

	unit, err := proxy.FetchUnit(context.Background(), "unit-7")
	if err != nil || unit.DriverUserID != "11111111-1111-1111-1111-111111111111" ||
		unit.ID != "u-1" || unit.UniqueID != "UNQ-9" || unit.PlateNumber != "ABC 1234" {
		t.Fatalf("got %+v, %v", unit, err)
	}
	if gotMethod != http.MethodGet || gotPath != "/dispatch/resources/unique/unit-7" {
		t.Fatalf("unexpected request %s %s", gotMethod, gotPath)
	}
	body = `{"data":{}}`
	if _, err := proxy.FetchUnit(context.Background(), "unit-7"); !errors.Is(err, ErrUnitDriverNotFound) {
		t.Fatalf("expected ErrUnitDriverNotFound, got %v", err)
	}
	status = http.StatusNotFound
	if _, err := proxy.FetchUnit(context.Background(), "unit-7"); !errors.Is(err, ErrUnitDriverNotFound) {
		t.Fatalf("expected ErrUnitDriverNotFound on 404, got %v", err)
	}
	status = http.StatusInternalServerError
	if _, err := proxy.FetchUnit(context.Background(), "unit-7"); err == nil || errors.Is(err, ErrUnitDriverNotFound) {
		t.Fatalf("expected generic error on 500, got %v", err)
	}
}

type fakeDispatchUsers struct{}

func (fakeDispatchUsers) FindByID(context.Context, uuid.UUID) (*models.User, error) {
	return &models.User{FirstName: "Super", LastName: "Admin"}, nil
}

func TestDispatchProxyStampsAcceptorOnAssignmentWrite(t *testing.T) {
	var got string
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		got = string(raw)
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"success":true}`))
	}))
	defer upstream.Close()
	proxy := NewDispatchProxy(upstream.URL)
	proxy.SetUsers(fakeDispatchUsers{})
	userID := uuid.New()
	app := fiber.New()
	app.Put("/api/v1/dispatch/*", func(c *fiber.Ctx) error {
		c.Locals(constants.ContextKeys.UserID, userID)
		return proxy.Forward(c)
	})
	req := httptest.NewRequest(http.MethodPut, "/api/v1/dispatch/assignments/"+uuid.NewString(), strings.NewReader(`{"status":"accepted"}`))
	req.Header.Set("Content-Type", "application/json")
	resp, err := app.Test(req, -1)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status %d", resp.StatusCode)
	}
	if !strings.Contains(got, userID.String()) || !strings.Contains(got, "Super Admin") {
		t.Fatalf("body %s", got)
	}
}

// A client cannot record an assignment under someone else's identity.
func TestDispatchProxyOverwritesForgedAcceptor(t *testing.T) {
	var got string
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		got = string(raw)
		w.WriteHeader(http.StatusOK)
	}))
	defer upstream.Close()
	proxy := NewDispatchProxy(upstream.URL)
	proxy.SetUsers(fakeDispatchUsers{})
	userID := uuid.New()
	app := fiber.New()
	app.Post("/api/v1/dispatch/*", func(c *fiber.Ctx) error {
		c.Locals(constants.ContextKeys.UserID, userID)
		return proxy.Forward(c)
	})
	forged := `{"status":"accepted","accepted_by_id":"` + uuid.NewString() + `","accepted_by_name":"Someone Else"}`
	req := httptest.NewRequest(http.MethodPost, "/api/v1/dispatch/assignments", strings.NewReader(forged))
	req.Header.Set("Content-Type", "application/json")
	if _, err := app.Test(req, -1); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(got, `"accepted_by_id":"`+userID.String()+`"`) || !strings.Contains(got, `"accepted_by_name":"Super Admin"`) ||
		strings.Contains(got, "Someone Else") {
		t.Fatalf("acceptor not taken from the login: %s", got)
	}
}
