package database

import (
	"testing"

	"github.com/automax/backend/internal/models"
	"github.com/google/uuid"
)

// The plan and closure notices tell the Executive Office when closure is requested, so the
// workflow's own closure request notice is gone, also where an older run already made it.
func TestClosureRequestNoticeIsRemoved(t *testing.T) {
	db := eoPilotDB(t)
	seedEOPilot(db)
	seedEODirDrfWhenEnabled(db, true)

	count := func(name string) int64 {
		t.Helper()
		var n int64
		if err := db.Model(&models.TransitionAction{}).Where("name = ?", name).Count(&n).Error; err != nil {
			t.Fatalf("count %q: %v", name, err)
		}
		return n
	}
	if n := count("Closure request notice"); n != 0 {
		t.Errorf("%d closure request notice(s) after the seed, want none", n)
	}

	// a database where dir_drf_closure_request already made the notice
	var tr models.WorkflowTransition
	if err := db.Where("code = ? AND workflow_id = (SELECT id FROM workflows WHERE code = ?)", "request_closure", eoWorkflowCode(eoDirectiveTypeKey)).
		First(&tr).Error; err != nil {
		t.Fatalf("read request_closure: %v", err)
	}
	for _, name := range []string{"Closure request notice", "Notice added by an admin"} {
		if err := db.Create(&models.TransitionAction{ID: uuid.New(), TransitionID: tr.ID, ActionType: "notification",
			Name: name, Config: `{}`, IsActive: true, ExecutionOrder: 10}).Error; err != nil {
			t.Fatalf("create %q: %v", name, err)
		}
	}
	if err := eoDDRemoveClosureNotice(db); err != nil {
		t.Fatal(err)
	}
	if n := count("Closure request notice"); n != 0 {
		t.Errorf("%d closure request notice(s) left, want none", n)
	}
	if n := count("Notice added by an admin"); n != 1 {
		t.Errorf("%d admin notice(s) left, want it kept", n)
	}
}
