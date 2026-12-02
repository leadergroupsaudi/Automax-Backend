package repository

import (
	"context"
	"reflect"
	"sort"
	"testing"
	"time"

	"github.com/automax/backend/internal/models"
	"github.com/google/uuid"
	"gorm.io/datatypes"
)

func TestListTrackerFilters(t *testing.T) {
	db := eoRecordDB(t)
	repo := NewEORecordRepository(db)
	if err := db.Exec(`CREATE TABLE workflow_states (id uuid PRIMARY KEY, code text, state_type text)`).Error; err != nil {
		t.Fatalf("create workflow_states: %v", err)
	}
	state := func(code, kind string) *uuid.UUID {
		id := uuid.New()
		if err := db.Exec(`INSERT INTO workflow_states VALUES (?, ?, ?)`, id, code, kind).Error; err != nil {
			t.Fatalf("insert state: %v", err)
		}
		return &id
	}
	open, progress := state("open", "initial"), state("in_progress", "normal")
	closed, verified := state("closed", "normal"), state("verified", "terminal")

	typeID := uuid.New()
	bodyA, bodyB, user1, user2 := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	past, future := time.Now().AddDate(0, 0, -5), time.Now().AddDate(0, 0, 5)
	add := func(ref string, st *uuid.UUID, due *time.Time, mutate func(*models.EORecord)) {
		eoListRec(t, repo, typeID, ref, func(r *models.EORecord) {
			r.StateID, r.DueDate = st, due
			if mutate != nil {
				mutate(r)
			}
		})
	}
	add("no-state", nil, &future, nil)
	// the assigned body and owner win over the columns
	add("open", open, &future, func(r *models.EORecord) {
		r.OwningBodyID, r.AssignedUserID = &bodyA, &user1
		r.Values = datatypes.JSON(`{"assigned_body":"` + bodyB.String() + `","assignment_owner":"` + user2.String() + `"}`)
	})
	add("progress", progress, &future, func(r *models.EORecord) {
		r.OwningBodyID = &bodyA
		r.Values = datatypes.JSON(`{"owner":"` + user1.String() + `"}`)
	})
	add("late", progress, &past, func(r *models.EORecord) {
		r.OwningBodyID, r.AssignedUserID = &bodyA, &user1
		r.Values = datatypes.JSON(`{"assigned_body":"","owner":""}`)
	})
	add("closed-late", closed, &past, nil)
	add("verified-late", verified, &past, nil)
	add("closed-at", progress, &past, func(r *models.EORecord) { r.ClosedAt = &past })

	cases := []struct {
		name string
		f    models.EORecordFilter
		want []string
	}{
		{"not started", models.EORecordFilter{TrackerStatus: []string{"not_started"}}, []string{"no-state", "open"}},
		{"in progress", models.EORecordFilter{TrackerStatus: []string{"in_progress"}}, []string{"closed-late", "progress"}},
		{"overdue", models.EORecordFilter{TrackerStatus: []string{"overdue"}}, []string{"late"}},
		{"done", models.EORecordFilter{TrackerStatus: []string{"done"}}, []string{"closed-at", "verified-late"}},
		{"two statuses", models.EORecordFilter{TrackerStatus: []string{"overdue", "done"}}, []string{"closed-at", "late", "verified-late"}},
		{"body A", models.EORecordFilter{TrackerBody: []string{bodyA.String()}}, []string{"late", "progress"}},
		{"body B", models.EORecordFilter{TrackerBody: []string{bodyB.String()}}, []string{"open"}},
		{"user 1", models.EORecordFilter{TrackerResponsible: []string{user1.String()}}, []string{"late", "progress"}},
		{"user 2", models.EORecordFilter{TrackerResponsible: []string{user2.String()}}, []string{"open"}},
		{"status and body", models.EORecordFilter{TrackerStatus: []string{"overdue"}, TrackerBody: []string{bodyA.String()}}, []string{"late"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			tc.f.IsAdmin = true
			rows, total, err := repo.List(context.Background(), &tc.f)
			if err != nil {
				t.Fatalf("list: %v", err)
			}
			got := eoRefs(rows)
			sort.Strings(got)
			if !reflect.DeepEqual(got, tc.want) || total != int64(len(tc.want)) {
				t.Errorf("refs %v total %d, want %v", got, total, tc.want)
			}
		})
	}
}
