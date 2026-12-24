package handlers

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/automax/backend/internal/models"
	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"
	"github.com/xuri/excelize/v2"
)

type eoEscalationRepo struct {
	eoFakeRecordRepo
	notices []models.NotificationLog
	names   map[uuid.UUID]string
}

func (f *eoEscalationRepo) EscalationNotices(context.Context, *models.EORecord) ([]models.NotificationLog, error) {
	return f.notices, nil
}

func (f *eoEscalationRepo) UserNames(context.Context, []uuid.UUID) (map[uuid.UUID]string, error) {
	return f.names, nil
}

func TestExportEOEscalations(t *testing.T) {
	eoInitValidator(t)
	rec := &models.EORecord{ID: uuid.New(), RecordTypeID: uuid.New(), Reference: "EO-DIR-2026-004"}
	hidden := &models.EORecord{ID: uuid.New(), RecordTypeID: rec.RecordTypeID, Reference: "EO-DIR-2026-005"}
	sara := uuid.New()
	repo := &eoEscalationRepo{
		eoFakeRecordRepo: eoFakeRecordRepo{
			byID:       map[uuid.UUID]*models.EORecord{rec.ID: rec, hidden.ID: hidden},
			visibleIDs: map[uuid.UUID]bool{rec.ID: true},
		},
		notices: []models.NotificationLog{{
			Body:       "Directive EO-DIR-2026-004 is late.\nDue date: 2026-12-14\nDays late: 9\nEscalation level: 2 of 3",
			ReceivedBy: &sara,
			CreatedAt:  time.Date(2026, 12, 23, 6, 25, 59, 0, time.UTC),
		}},
		names: map[uuid.UUID]string{sara: "Sara"},
	}
	gate := &eoGateRecorder{}
	get := func(id uuid.UUID, granted ...string) *http.Response {
		t.Helper()
		app := fiber.New()
		// not eoTestUser: a super admin can open every record
		app.Use(eoTestActor(&models.User{ID: uuid.New()}))
		NewEORecordHandler(&eoFakeRecordService{}, nil, repo, &eoFakeTypeRepo{}).
			RegisterRoutes(app.Group("/eo-records"), eoPermFor(granted...), gate.typePerm)
		resp, err := app.Test(httptest.NewRequest("GET", "/eo-records/"+id.String()+"/escalations/export?timezone=Asia/Riyadh", nil))
		if err != nil {
			t.Fatalf("app.Test: %v", err)
		}
		return resp
	}

	if got := get(rec.ID, "eo:view").StatusCode; got != fiber.StatusForbidden {
		t.Errorf("without the export permission: %d, want 403", got)
	}
	if got := get(rec.ID, "escalation-logs:export").StatusCode; got != fiber.StatusForbidden {
		t.Errorf("without eo:view: %d, want 403", got)
	}
	if got := get(hidden.ID, "eo:view", "escalation-logs:export").StatusCode; got != fiber.StatusNotFound {
		t.Errorf("a record the caller cannot open: %d, want 404", got)
	}

	resp := get(rec.ID, "eo:view", "escalation-logs:export")
	if resp.StatusCode != fiber.StatusOK {
		t.Fatalf("export: %d, want 200", resp.StatusCode)
	}
	if gate.action != models.EOTypePermissionView {
		t.Errorf("per-type action = %q, want %q", gate.action, models.EOTypePermissionView)
	}
	if got, want := resp.Header.Get("Content-Disposition"), `attachment; filename="escalation-log-EO-DIR-2026-004.xlsx"`; got != want {
		t.Errorf("Content-Disposition = %s, want %s", got, want)
	}
	f, err := excelize.OpenReader(resp.Body)
	if err != nil {
		t.Fatalf("open the file: %v", err)
	}
	defer f.Close()
	for cell, want := range map[string]string{"A2": rec.Reference, "B2": "2026-12-23 09:25:59", "F2": "2", "G2": "Sara"} {
		if got, _ := f.GetCellValue("Escalation Log", cell); got != want {
			t.Errorf("%s = %q, want %q", cell, got, want)
		}
	}
}
