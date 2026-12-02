package handlers

import (
	"context"
	"net/http/httptest"
	"reflect"
	"testing"
	"time"

	"github.com/automax/backend/internal/models"
	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"
)

type eoTrackerFakeRepo struct{ eoFakeRecordRepo }

func (f *eoTrackerFakeRepo) StateCodes(_ context.Context, _ []uuid.UUID) (map[uuid.UUID]string, error) {
	return nil, nil
}

func (f *eoTrackerFakeRepo) StateNames(_ context.Context, _ []uuid.UUID) (map[uuid.UUID][2]string, error) {
	return nil, nil
}

func (f *eoTrackerFakeRepo) StateTypes(_ context.Context, _ []uuid.UUID) (map[uuid.UUID]string, error) {
	return nil, nil
}

func (f *eoTrackerFakeRepo) UserNames(_ context.Context, _ []uuid.UUID) (map[uuid.UUID]string, error) {
	return nil, nil
}

func (f *eoTrackerFakeRepo) BodyNames(_ context.Context, _ []uuid.UUID) (map[uuid.UUID][2]string, error) {
	return nil, nil
}

func TestTrackerListFilters(t *testing.T) {
	eoInitValidator(t)
	assignment := models.EORecordType{ID: uuid.New(), Key: eoTrackerAssignmentType}
	task := models.EORecordType{ID: uuid.New(), Key: eoTrackerTaskType}
	repo := &eoTrackerFakeRepo{}
	h := NewEORecordHandler(&eoFakeRecordService{}, nil, repo, &eoFakeTypeRepo{all: []models.EORecordType{assignment, task}})
	app := fiber.New()
	app.Use(eoTestActor(eoTestUser()))
	app.Get("/eo-records/tracker", h.TrackerList)

	get := func(query string) int {
		repo.listFilter = nil
		resp, err := app.Test(httptest.NewRequest("GET", "/eo-records/tracker"+query, nil))
		if err != nil {
			t.Fatalf("app.Test: %v", err)
		}
		return resp.StatusCode
	}

	for _, bad := range []string{"?status=late", "?record_type_key=eo_directive", "?body_id=abc", "?responsible_id=abc", "?due_from=10-12-2026", "?due_to=2026-13-01"} {
		if code := get(bad); code != fiber.StatusBadRequest || repo.listFilter != nil {
			t.Errorf("%s: status %d, want 400", bad, code)
		}
	}

	if code := get(""); code != fiber.StatusOK {
		t.Fatalf("no filters: status %d", code)
	}
	if got := repo.listFilter; len(got.RecordTypeID) != 2 || got.Page != 1 || got.Limit != 50 || got.DueFrom != nil || got.DueTo != nil || got.TrackerStatus != nil {
		t.Errorf("no filters: %+v", got)
	}

	body, user := uuid.NewString(), uuid.NewString()
	if code := get("?page=2&limit=10&search=x&status=overdue&status=done&record_type_key=eo_task&body_id=" + body + "&responsible_id=" + user + "&due_from=2026-12-01&due_to=2026-12-31"); code != fiber.StatusOK {
		t.Fatalf("all filters: status %d", code)
	}
	got := repo.listFilter
	if got.Page != 2 || got.Limit != 10 || got.Search != "x" ||
		!reflect.DeepEqual(got.RecordTypeID, []string{task.ID.String()}) ||
		!reflect.DeepEqual(got.TrackerStatus, []string{"overdue", "done"}) ||
		!reflect.DeepEqual(got.TrackerBody, []string{body}) ||
		!reflect.DeepEqual(got.TrackerResponsible, []string{user}) {
		t.Errorf("all filters: %+v", got)
	}
	if !got.DueFrom.Equal(time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)) || !got.DueTo.Before(time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)) || got.DueTo.Day() != 31 {
		t.Errorf("due range %v to %v", got.DueFrom, got.DueTo)
	}
}
