package services

import (
	"context"
	"fmt"
	"reflect"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"gorm.io/datatypes"

	"github.com/automax/backend/internal/models"
	"github.com/automax/backend/internal/repository"
)

var eoEscTestCfg = datatypes.JSON(`{"days":[3,7,14]}`)

type eoEscRecords struct {
	repository.EORecordRepository
	rec     *models.EORecord
	values  map[string]any
	history []models.EORecordHistory
}

func (f *eoEscRecords) GetAnyByID(_ context.Context, _ uuid.UUID) (*models.EORecord, error) {
	return f.rec, nil
}

func (f *eoEscRecords) UpdateValues(_ context.Context, _, _ uuid.UUID, v map[string]any) error {
	f.values = v
	return nil
}

func (f *eoEscRecords) CreateHistory(_ context.Context, h *models.EORecordHistory) error {
	f.history = append(f.history, *h)
	return nil
}

type eoEscTypes struct {
	repository.EORecordTypeRepository
	key string
}

func (f *eoEscTypes) GetByID(_ context.Context, id uuid.UUID) (*models.EORecordType, error) {
	return &models.EORecordType{ID: id, Key: f.key}, nil
}

// eoEscRoleID gives a role code the same id in every fake
func eoEscRoleID(code string) uuid.UUID {
	return uuid.NewSHA1(uuid.NameSpaceOID, []byte(code))
}

type eoEscUsers struct {
	repository.UserRepository
	byID    map[uuid.UUID]*models.User
	holders map[[2]uuid.UUID][]models.User // by department (uuid.Nil for any) and role
}

func (f *eoEscUsers) FindByID(_ context.Context, id uuid.UUID) (*models.User, error) {
	return f.byID[id], nil
}

func (f *eoEscUsers) FindByDepartmentAndRole(_ context.Context, dept, role *uuid.UUID) ([]models.User, error) {
	var k [2]uuid.UUID
	if dept != nil {
		k[0] = *dept
	}
	if role != nil {
		k[1] = *role
	}
	return f.holders[k], nil
}

type eoEscDepts struct {
	repository.DepartmentRepository
	byID map[uuid.UUID]*models.Department
}

func (f *eoEscDepts) FindByID(_ context.Context, id uuid.UUID) (*models.Department, error) {
	return f.byID[id], nil
}

type eoEscRoles struct {
	repository.RoleRepository
}

func (f *eoEscRoles) FindByCode(_ context.Context, code string) (*models.Role, error) {
	return &models.Role{ID: eoEscRoleID(code), Code: code}, nil
}

type eoEscSender struct {
	to   []string
	meta []*models.NotificationMeta
}

func (f *eoEscSender) SendNotification(_ context.Context, _ string, _ *string, _ string, to []string, _, _ []string, _, _ string, _ map[string]string, _ []models.AttachmentData, _ *uuid.UUID, _ *uuid.UUID) (*SendNotificationResult, error) {
	f.to = append(f.to, to...)
	return &SendNotificationResult{InboxLogIDs: []uuid.UUID{uuid.New()}}, nil
}

func (f *eoEscSender) SetMetaOnLogs(_ context.Context, _ []uuid.UUID, meta *models.NotificationMeta) error {
	f.meta = append(f.meta, meta)
	return nil
}

func (f *eoEscSender) SetArContentOnLogs(_ context.Context, _ []uuid.UUID, _, _ string) error {
	return nil
}

// eoEscPolicies is one department's escalation policy: the users of each step.
type eoEscPolicies struct {
	dept  uuid.UUID
	steps map[int][]models.User
}

func (f *eoEscPolicies) DepartmentStepUsers(_ context.Context, dept uuid.UUID, step int) ([]models.User, string, error) {
	list, ok := f.steps[step]
	if dept != f.dept || !ok {
		return nil, "", nil
	}
	return list, `Legal Affairs · Department Manager (escalation policy "Legal late alerts")`, nil
}

func eoEscDaysAgo(days int) *time.Time {
	t := eoSLAEpoch.Add(-time.Duration(days) * 24 * time.Hour)
	return &t
}

func TestDueEscalationTimers(t *testing.T) {
	eoSLAFreezeClock(t)
	due := eoEscDaysAgo(-10)
	day := eoEscalationDay(due)
	cases := []struct {
		name string
		rec  models.EORecord
		want []int
	}{
		{"open, nothing sent yet", models.EORecord{DueDate: due}, []int{3, 7, 14}},
		{"level 1 already sent", models.EORecord{DueDate: due, Values: datatypes.JSON(`{"escalated_for":"` + day + `","escalated_level":1}`)}, []int{7, 14}},
		{"sent for an older due date", models.EORecord{DueDate: due, Values: datatypes.JSON(`{"escalated_for":"2020-01-01","escalated_level":3}`)}, []int{3, 7, 14}},
		{"closed", models.EORecord{DueDate: due, ClosedAt: eoEscDaysAgo(0)}, nil},
		{"no due date", models.EORecord{}, nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := NewEODueEscalationCapability().Timers(context.Background(), nil, &tc.rec, eoEscTestCfg)
			if err != nil {
				t.Fatal(err)
			}
			var days []int
			for _, tm := range got {
				days = append(days, int(tm.FireAt.Sub(*due).Hours()/24))
			}
			if !reflect.DeepEqual(days, tc.want) {
				t.Errorf("timers at %v days after due, want %v", days, tc.want)
			}
		})
	}
	for _, bad := range []string{``, `{}`, `{"days":[3,7]}`, `{"days":[7,3,14]}`, `{"days":[3,3,14]}`, `{"days":[-1,3,7]}`, `{"hours":[3,7,14]}`} {
		if _, err := NewEODueEscalationCapability().Validate(context.Background(), nil, &models.EORecord{}, datatypes.JSON(bad)); err == nil {
			t.Errorf("config %q was accepted", bad)
		}
	}
	if _, err := NewEODueEscalationCapability().Validate(context.Background(), nil, &models.EORecord{}, datatypes.JSON(`{"days":[0,7,14]}`)); err != nil {
		t.Errorf("level 1 on the due date itself was refused: %v", err)
	}
}

func TestDueEscalationHandler(t *testing.T) {
	eoSLAFreezeClock(t)
	user := func(email string) *models.User { return &models.User{ID: uuid.New(), Email: email, IsActive: true} }
	manager, supervisor, aboveManager, owner := user("manager@example.test"), user("supervisor@example.test"), user("above@example.test"), user("owner@example.test")
	// people with the Department Manager role, in Legal Affairs and in the department above
	roleManager, roleManagerAbove := user("rolemanager@example.test"), user("rolemanager.above@example.test")
	office := []models.User{*user("office1@example.test"), *user("office2@example.test")}
	above := &models.Department{ID: uuid.New(), Name: "Executive Office", ManagerID: &aboveManager.ID}
	legal := &models.Department{ID: uuid.New(), Name: "Legal Affairs", ManagerID: &manager.ID, SupervisorID: &supervisor.ID, ParentID: &above.ID}
	owner.DepartmentID = &legal.ID

	usersByID := map[uuid.UUID]*models.User{manager.ID: manager, supervisor.ID: supervisor, aboveManager.ID: aboveManager, owner.ID: owner,
		roleManager.ID: roleManager, roleManagerAbove.ID: roleManagerAbove}
	for i := range office {
		usersByID[office[i].ID] = &office[i]
	}

	type setup struct {
		typeKey       string
		values        string
		daysLate      int
		closed        bool
		level         int
		dept          func(d *models.Department)
		above         func(d *models.Department)
		noRoleManager bool
		columns       func(r *models.EORecord)
		policy        map[int][]models.User // steps of Legal Affairs' escalation policy
	}
	run := func(t *testing.T, s setup) (*eoEscRecords, *eoSLATimers, *eoEscSender) {
		if s.typeKey == "" {
			s.typeKey = "eo_assignment"
		}
		if s.values == "" {
			s.values = `{"assigned_body":"` + legal.ID.String() + `","assignment_owner":"` + owner.ID.String() + `"}`
		}
		d, a := *legal, *above
		if s.dept != nil {
			s.dept(&d)
		}
		if s.above != nil {
			s.above(&a)
		}
		managerRole := eoEscRoleID(eoDepartmentManagerRole)
		holders := map[[2]uuid.UUID][]models.User{
			{uuid.Nil, eoEscRoleID(eoExecutiveOfficeRole)}: office,
			{above.ID, managerRole}:                        {*roleManagerAbove},
		}
		if !s.noRoleManager {
			holders[[2]uuid.UUID{legal.ID, managerRole}] = []models.User{*roleManager}
		}
		rec := &models.EORecord{ID: uuid.New(), RecordTypeID: uuid.New(), Reference: "EO-DIR-2026-001-A1", DueDate: eoEscDaysAgo(s.daysLate), Values: datatypes.JSON(s.values)}
		if s.closed {
			rec.ClosedAt = eoEscDaysAgo(0)
		}
		if s.columns != nil {
			s.columns(rec)
		}
		records, timers, sender := &eoEscRecords{rec: rec}, &eoSLATimers{}, &eoEscSender{}
		h := NewEODueEscalationHandler(records, &eoEscTypes{key: s.typeKey}, timers,
			&eoEscUsers{byID: usersByID, holders: holders},
			&eoEscDepts{byID: map[uuid.UUID]*models.Department{legal.ID: &d, above.ID: &a}},
			&eoEscRoles{}, &eoEscPolicies{dept: legal.ID, steps: s.policy}, sender)
		payload := datatypes.JSON(fmt.Sprintf(`{"level":%d,"days":[3,7,14]}`, s.level))
		if err := h(context.Background(), models.EOTimer{ID: uuid.New(), RecordID: rec.ID, CapabilityKey: EODueEscalationKey, Payload: payload}); err != nil {
			t.Fatal(err)
		}
		sort.Strings(sender.to)
		return records, timers, sender
	}
	officeEmails := []string{"office1@example.test", "office2@example.test"}
	policyUser, policyOffice := user("policy.manager@example.test"), user("policy.office@example.test")
	usersByID[policyUser.ID], usersByID[policyOffice.ID] = policyUser, policyOffice
	policyFrom := `sent to Legal Affairs · Department Manager (escalation policy "Legal late alerts")`
	// the Organizational Unit Manager picked on a decision, someone other than the department's manager
	unitManager := user("unit.manager@example.test")
	usersByID[unitManager.ID] = unitManager
	decision := func(manager *models.User) string {
		return `{"record_kind":"decision","org_unit_manager":"` + manager.ID.String() + `"}`
	}
	legalDecision := func(r *models.EORecord) { r.OwningBodyID, r.AssignedUserID = &legal.ID, &owner.ID }

	cases := []struct {
		name    string
		s       setup
		want    []string
		history string
	}{
		{"level 1 goes to the department's manager", setup{daysLate: 4, level: 1}, []string{"manager@example.test"}, "Escalation level 1 sent to the direct manager, 4 day(s) late"},
		{"level 1 with no manager saved goes to the Department Manager role", setup{daysLate: 4, level: 1, dept: func(d *models.Department) { d.ManagerID = nil }},
			[]string{"rolemanager@example.test"}, "Escalation level 1 sent to the direct manager, 4 day(s) late"},
		{"level 1 with no manager at all goes to the Executive Office", setup{daysLate: 4, level: 1, dept: func(d *models.Department) { d.ManagerID = nil }, noRoleManager: true},
			officeEmails, "sent to the Executive Office (nobody found for the direct manager)"},
		{"level 2 goes to the department's supervisor", setup{daysLate: 8, level: 2}, []string{"supervisor@example.test"}, "Escalation level 2 sent to the grade above, 8 day(s) late"},
		{"level 2 with no supervisor goes to the manager above", setup{daysLate: 8, level: 2, dept: func(d *models.Department) { d.SupervisorID = nil }}, []string{"above@example.test"}, "sent to the grade above"},
		{"level 2 with no supervisor and no manager saved above goes to the Department Manager role above", setup{daysLate: 8, level: 2,
			dept: func(d *models.Department) { d.SupervisorID = nil }, above: func(d *models.Department) { d.ManagerID = nil }},
			[]string{"rolemanager.above@example.test"}, "sent to the grade above"},
		{"level 2 with nobody above goes to the Executive Office", setup{daysLate: 8, level: 2, dept: func(d *models.Department) { d.SupervisorID, d.ParentID = nil, nil }}, officeEmails, "sent to the Executive Office (nobody found for the grade above)"},
		{"level 3 goes to the Executive Office", setup{daysLate: 15, level: 3}, officeEmails, "Escalation level 3 sent to the Executive Office, 15 day(s) late"},
		{"a task with no department uses its owner's department", setup{typeKey: "eo_task", values: `{"owner":"` + owner.ID.String() + `"}`, daysLate: 4, level: 1}, []string{"manager@example.test"}, "sent to the direct manager"},
		{"a decision goes to its unit's manager", setup{typeKey: "eo_directive", values: `{"record_kind":"decision"}`, daysLate: 4, level: 1,
			columns: func(r *models.EORecord) { r.OwningBodyID, r.AssignedUserID = &legal.ID, &owner.ID }}, []string{"manager@example.test"}, "sent to the direct manager"},
		{"level 1 follows the department's escalation policy", setup{daysLate: 4, level: 1, policy: map[int][]models.User{1: {*policyUser}}},
			[]string{"policy.manager@example.test"}, "Escalation level 1 " + policyFrom + ", 4 day(s) late"},
		{"a directive follows the policy of its unit", setup{typeKey: "eo_directive", values: `{"record_kind":"directive"}`, daysLate: 4, level: 1, policy: map[int][]models.User{1: {*policyUser}},
			columns: func(r *models.EORecord) { r.OwningBodyID, r.AssignedUserID = &legal.ID, &owner.ID }}, []string{"policy.manager@example.test"}, policyFrom},
		{"level 3 follows the policy, not the whole Executive Office", setup{daysLate: 15, level: 3, policy: map[int][]models.User{1: {*policyUser}, 3: {*policyOffice}}},
			[]string{"policy.office@example.test"}, "Escalation level 3 " + policyFrom},
		{"a policy without that step uses the usual rule", setup{daysLate: 8, level: 2, policy: map[int][]models.User{1: {*policyUser}}},
			[]string{"supervisor@example.test"}, "Escalation level 2 sent to the grade above"},
		{"a policy step that finds nobody uses the usual rule", setup{daysLate: 4, level: 1, policy: map[int][]models.User{1: {}}},
			[]string{"manager@example.test"}, "Escalation level 1 sent to the direct manager"},
		{"level 1 goes to the unit manager named on the decision", setup{typeKey: "eo_directive", values: decision(unitManager), daysLate: 4, level: 1, columns: legalDecision},
			[]string{"unit.manager@example.test"}, "Escalation level 1 sent to the direct manager, 4 day(s) late"},
		{"the department's policy still comes before the unit manager named on the decision", setup{typeKey: "eo_directive", values: decision(unitManager), daysLate: 4, level: 1,
			columns: legalDecision, policy: map[int][]models.User{1: {*policyUser}}}, []string{"policy.manager@example.test"}, policyFrom},
		{"level 2 skips a supervisor who is the decision's unit manager", setup{typeKey: "eo_directive", values: decision(supervisor), daysLate: 8, level: 2, columns: legalDecision},
			[]string{"above@example.test"}, "Escalation level 2 sent to the grade above, 8 day(s) late"},
		{"level 2 goes to the supervisor when the decision names someone else", setup{typeKey: "eo_directive", values: decision(unitManager), daysLate: 8, level: 2, columns: legalDecision},
			[]string{"supervisor@example.test"}, "Escalation level 2 sent to the grade above"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			records, _, sender := run(t, tc.s)
			if !reflect.DeepEqual(sender.to, tc.want) {
				t.Errorf("sent to %v, want %v", sender.to, tc.want)
			}
			if records.values[eoEscalatedLevelKey] != tc.s.level || len(records.history) != 1 || !strings.Contains(records.history[0].Comment, tc.history) {
				t.Errorf("values %v history %v", records.values, records.history)
			}
			key := tc.s.typeKey
			if key == "" {
				key = "eo_assignment"
			}
			if len(sender.meta) != 1 || sender.meta[0].Type != "eo:"+key || sender.meta[0].ID != records.rec.ID.String() {
				t.Errorf("escalation not linked to its record: %+v", sender.meta)
			}
		})
	}

	quiet := []struct {
		name string
		s    setup
	}{
		{"closed first, no escalation", setup{daysLate: 4, level: 1, closed: true}},
		{"level 1 already sent for this due date", setup{daysLate: 4, level: 1, values: `{"assigned_body":"` + legal.ID.String() + `","escalated_for":"` + eoEscalationDay(eoEscDaysAgo(4)) + `","escalated_level":1}`}},
		{"a higher level is due too, so level 1 stays quiet", setup{daysLate: 8, level: 1}},
	}
	for _, tc := range quiet {
		t.Run(tc.name, func(t *testing.T) {
			records, _, sender := run(t, tc.s)
			if len(sender.to) != 0 || records.values != nil || len(records.history) != 0 {
				t.Errorf("sent to %v, values %v, history %v", sender.to, records.values, records.history)
			}
		})
	}

	t.Run("due date moved later, the level waits", func(t *testing.T) {
		records, timers, sender := run(t, setup{daysLate: -1, level: 1})
		if len(sender.to) != 0 || records.values != nil || len(timers.scheduled) != 1 || !timers.scheduled[0].FireAt.Equal(eoEscDaysAgo(-1).AddDate(0, 0, 3)) {
			t.Errorf("sent to %v, scheduled %v", sender.to, timers.scheduled)
		}
	})
}
