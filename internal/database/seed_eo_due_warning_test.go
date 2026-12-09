package database

import (
	"strings"
	"testing"

	"github.com/automax/backend/internal/models"
)

// The DIR/DRF rework rewrites the capabilities of decisions and assignments, so the due date
// warning and the escalation are turned on after it, and must still be on at the end.
func TestDueAlertsStayOnAfterTheDirDrfRework(t *testing.T) {
	db := eoPilotDB(t)
	seedEOPilot(db)
	seedEODirDrfWhenEnabled(db, true)

	caps := func(typeKey string) string {
		t.Helper()
		var ty models.EORecordType
		if err := db.Where("key = ?", typeKey).First(&ty).Error; err != nil {
			t.Fatalf("read %s: %v", typeKey, err)
		}
		return string(ty.Capabilities)
	}

	for _, typeKey := range eoDueAlertTypeKeys {
		got := caps(typeKey)
		for _, key := range []string{eoDueWarningCapabilityKey, eoDueEscalationCapabilityKey} {
			if !strings.Contains(got, `"`+key+`"`) {
				t.Errorf("%s capabilities %s are missing %s", typeKey, got, key)
			}
		}
	}
	if got := caps(eoAssignmentTypeKey); !strings.Contains(got, `"plan_gate"`) {
		t.Errorf("assignment capabilities %s lost the rework's plan_gate", got)
	}
	for _, key := range []string{eoDueWarningCapabilityKey, eoDueEscalationCapabilityKey} {
		if got := caps(eoTaskTypeKey); strings.Contains(got, `"`+key+`"`) {
			t.Errorf("task capabilities %s have %s, but a task has no due date", got, key)
		}
	}

	// adding it again changes nothing
	before := caps(eoAssignmentTypeKey)
	if _, added, err := eoAddCapability(db, eoAssignmentTypeKey, eoDueWarningCapabilityKey, eoDueWarningConfig); err != nil || added {
		t.Errorf("added %v, err %v, want it left alone", added, err)
	}
	if after := caps(eoAssignmentTypeKey); after != before {
		t.Errorf("capabilities changed from %s to %s", before, after)
	}
}
