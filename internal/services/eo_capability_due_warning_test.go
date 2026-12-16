package services

import (
	"context"
	"encoding/json"
	"errors"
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

var eoDueWarningTestCfg = datatypes.JSON(`{"days":[3,0]}`)

type eoDueRecords struct {
	repository.EORecordRepository
	rec     *models.EORecord
	values  map[string]any
	history []models.EORecordHistory
}

func (f *eoDueRecords) GetAnyByID(_ context.Context, _ uuid.UUID) (*models.EORecord, error) {
	return f.rec, nil
}

func (f *eoDueRecords) UpdateValues(_ context.Context, _, _ uuid.UUID, v map[string]any) error {
	f.values = v
	return nil
}

func (f *eoDueRecords) CreateHistory(_ context.Context, h *models.EORecordHistory) error {
	f.history = append(f.history, *h)
	return nil
}

type eoDueTypes struct {
	repository.EORecordTypeRepository
	key  string
	caps datatypes.JSON
}

func (f *eoDueTypes) GetByID(_ context.Context, id uuid.UUID) (*models.EORecordType, error) {
	return &models.EORecordType{ID: id, Key: f.key, Capabilities: f.caps}, nil
}

type eoDueScheduleRecords struct {
	repository.EORecordRepository
	rec     *models.EORecord
	updated *models.EORecord
}

func (f *eoDueScheduleRecords) LockForUpdate(_ context.Context, _, _ uuid.UUID) (*models.EORecord, error) {
	cp := *f.rec
	return &cp, nil
}

func (f *eoDueScheduleRecords) Update(_ context.Context, rec *models.EORecord) error {
	f.updated = rec
	return nil
}

type eoDueUsers struct {
	repository.UserRepository
	byID     map[uuid.UUID]*models.User
	managers []models.User // the body's people with the Department Manager role
}

func (f *eoDueUsers) FindByID(_ context.Context, id uuid.UUID) (*models.User, error) {
	return f.byID[id], nil
}

func (f *eoDueUsers) FindByDepartmentAndRole(_ context.Context, dept, role *uuid.UUID) ([]models.User, error) {
	if dept == nil || role == nil || *role != eoEscRoleID(eoDepartmentManagerRole) {
		return nil, nil
	}
	return f.managers, nil
}

type eoDueDepts struct {
	repository.DepartmentRepository
	dept *models.Department
}

func (f *eoDueDepts) FindByID(_ context.Context, _ uuid.UUID) (*models.Department, error) {
	return f.dept, nil
}

type eoDueSender struct {
	to       []string
	subjects []string
	meta     []*models.NotificationMeta
	err      error
}

func (f *eoDueSender) SendNotification(_ context.Context, _ string, _ *string, _ string, to []string, _, _ []string, subject, _ string, _ map[string]string, _ []models.AttachmentData, _ *uuid.UUID, _ *uuid.UUID) (*SendNotificationResult, error) {
	f.to = append(f.to, to...)
	f.subjects = append(f.subjects, subject)
	return &SendNotificationResult{InboxLogIDs: []uuid.UUID{uuid.New()}}, f.err
}

func (f *eoDueSender) SetMetaOnLogs(_ context.Context, _ []uuid.UUID, meta *models.NotificationMeta) error {
	f.meta = append(f.meta, meta)
	return nil
}

func (f *eoDueSender) SetArContentOnLogs(_ context.Context, _ []uuid.UUID, _, _ string) error {
	return nil
}

func eoDueIn(d time.Duration) *time.Time {
	t := eoSLAEpoch.Add(d)
	return &t
}

func TestDueWarningTimers(t *testing.T) {
	eoSLAFreezeClock(t)
	day := 24 * time.Hour
	cases := []struct {
		name string
		rec  models.EORecord
		// the warnings that get a timer: 1 is three days before, 2 is on the due date
		want []int
	}{
		{"open", models.EORecord{DueDate: eoDueIn(10 * day)}, []int{1, 2}},
		{"inside the lead time", models.EORecord{DueDate: eoDueIn(day)}, []int{1, 2}},
		{"due today", models.EORecord{DueDate: eoDueIn(-time.Hour)}, []int{1, 2}},
		{"first warning already sent", models.EORecord{DueDate: eoDueIn(day), Values: datatypes.JSON(`{"due_warned_for":"2026-03-02","due_warning_sent":1}`)}, []int{2}},
		{"both warnings already sent", models.EORecord{DueDate: eoDueIn(day), Values: datatypes.JSON(`{"due_warned_for":"2026-03-02","due_warning_sent":2}`)}, nil},
		{"warned for an earlier due date", models.EORecord{DueDate: eoDueIn(10 * day), Values: datatypes.JSON(`{"due_warned_for":"2026-03-02","due_warning_sent":2}`)}, []int{1, 2}},
		{"no due date", models.EORecord{}, nil},
		{"due date gone by", models.EORecord{DueDate: eoDueIn(-day - time.Hour)}, nil},
		{"closed", models.EORecord{DueDate: eoDueIn(10 * day), ClosedAt: eoDueIn(0)}, nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := NewEODueWarningCapability().Timers(context.Background(), nil, &tc.rec, eoDueWarningTestCfg)
			if err != nil {
				t.Fatalf("timers: %v", err)
			}
			if len(got) != len(tc.want) {
				t.Fatalf("got %d timers, want %d", len(got), len(tc.want))
			}
			for i, w := range tc.want {
				var p eoDueWarningPayload
				if err := json.Unmarshal(got[i].Payload, &p); err != nil || p.Warning != w {
					t.Errorf("timer %d payload %s, want warning %d", i, got[i].Payload, w)
				}
				if want := tc.rec.DueDate.AddDate(0, 0, -[]int{3, 0}[w-1]); !got[i].FireAt.Equal(want) {
					t.Errorf("timer %d fires at %v, want %v", i, got[i].FireAt, want)
				}
			}
		})
	}
	for _, bad := range []string{``, `{}`, `{"days":[]}`, `{"days":3}`, `{"days":[-1]}`, `{"days":[0,3]}`, `{"days":[3,3]}`, `{"hours":[3]}`} {
		if _, err := NewEODueWarningCapability().Validate(context.Background(), nil, &models.EORecord{}, datatypes.JSON(bad)); err == nil {
			t.Errorf("config %q was accepted", bad)
		}
	}
}

func TestDueWarningHandler(t *testing.T) {
	eoSLAFreezeClock(t)
	day := 24 * time.Hour
	manager := &models.User{ID: uuid.New(), Email: "manager@example.test", IsActive: true}
	owner := &models.User{ID: uuid.New(), Email: "owner@example.test", IsActive: true}
	roleManager := &models.User{ID: uuid.New(), Email: "rolemanager@example.test", IsActive: true}
	unitManager := &models.User{ID: uuid.New(), Email: "unit.manager@example.test", IsActive: true}
	bodyID := uuid.New()
	both := []string{"manager@example.test", "owner@example.test"}

	type setup struct {
		typeKey   string
		values    string
		due       time.Duration
		warning   int
		closed    bool
		sendErr   error
		noManager bool
		columns   func(r *models.EORecord)
	}
	run := func(t *testing.T, s setup) (*eoDueRecords, *eoSLATimers, *eoDueSender, error) {
		if s.typeKey == "" {
			s.typeKey = "eo_assignment"
		}
		if s.values == "" {
			s.values = `{"assigned_body":"` + bodyID.String() + `","assignment_owner":"` + owner.ID.String() + `"}`
		}
		rec := &models.EORecord{
			ID: uuid.New(), RecordTypeID: uuid.New(), Reference: "EO-DIR-2026-001-A1",
			DueDate: eoDueIn(s.due), Values: datatypes.JSON(s.values),
		}
		if s.closed {
			rec.ClosedAt = eoDueIn(0)
		}
		if s.columns != nil {
			s.columns(rec)
		}
		body := &models.Department{ID: bodyID, ManagerID: &manager.ID}
		if s.noManager {
			body.ManagerID = nil
		}
		records, timers, sender := &eoDueRecords{rec: rec}, &eoSLATimers{}, &eoDueSender{err: s.sendErr}
		h := NewEODueWarningHandler(records, &eoDueTypes{key: s.typeKey}, timers,
			&eoDueUsers{byID: map[uuid.UUID]*models.User{manager.ID: manager, owner.ID: owner, roleManager.ID: roleManager, unitManager.ID: unitManager}, managers: []models.User{*roleManager}},
			&eoDueDepts{dept: body}, &eoEscRoles{}, sender)
		payload := datatypes.JSON(fmt.Sprintf(`{"warning":%d,"days":[3,0]}`, s.warning))
		err := h(context.Background(), models.EOTimer{ID: uuid.New(), RecordID: rec.ID, CapabilityKey: EODueWarningKey, Payload: payload})
		sort.Strings(sender.to)
		return records, timers, sender, err
	}

	cases := []struct {
		name    string
		s       setup
		subject string
		history string
		to      []string
	}{
		{"three days before, the body and the owner are warned", setup{due: 2 * day, warning: 1},
			"Assignment EO-DIR-2026-001-A1 is due on 2026-03-03", "Due date warning sent, due 2026-03-03", nil},
		{"on the due date they are warned again", setup{warning: 2,
			values: `{"assigned_body":"` + bodyID.String() + `","assignment_owner":"` + owner.ID.String() + `","due_warned_for":"2026-03-01","due_warning_sent":1}`},
			"Assignment EO-DIR-2026-001-A1 is due today", "Due date warning sent on the due date 2026-03-01", nil},
		{"a directive warns its unit's manager and the person it was delegated to", setup{typeKey: "eo_directive", due: 2 * day, warning: 1,
			values:  `{"record_kind":"directive"}`,
			columns: func(r *models.EORecord) { r.OwningBodyID, r.AssignedUserID = &bodyID, &owner.ID }},
			"Directive EO-DIR-2026-001-A1 is due on 2026-03-03", "Due date warning sent, due 2026-03-03", nil},
		{"with no manager saved, the body's Department Manager is warned with the owner", setup{due: 2 * day, warning: 1, noManager: true},
			"Assignment EO-DIR-2026-001-A1 is due on 2026-03-03", "Due date warning sent, due 2026-03-03", []string{"owner@example.test", "rolemanager@example.test"}},
		{"a decision warns the unit manager named on it instead of the department's manager", setup{typeKey: "eo_directive", due: 2 * day, warning: 1,
			values:  `{"record_kind":"decision","org_unit_manager":"` + unitManager.ID.String() + `"}`,
			columns: func(r *models.EORecord) { r.OwningBodyID, r.AssignedUserID = &bodyID, &owner.ID }},
			"Decision EO-DIR-2026-001-A1 is due on 2026-03-03", "Due date warning sent, due 2026-03-03", []string{"owner@example.test", "unit.manager@example.test"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			records, _, sender, err := run(t, tc.s)
			if err != nil {
				t.Fatal(err)
			}
			want := both
			if tc.to != nil {
				want = tc.to
			}
			if !reflect.DeepEqual(sender.to, want) || !reflect.DeepEqual(sender.subjects, []string{tc.subject}) {
				t.Errorf("sent %v to %v, want %q to %v", sender.subjects, sender.to, tc.subject, want)
			}
			if records.values[eoDueWarningSentKey] != tc.s.warning || len(records.history) != 1 || !records.history[0].IsSystemAction || records.history[0].Comment != tc.history {
				t.Errorf("values %v history %v", records.values, records.history)
			}
			key := tc.s.typeKey
			if key == "" {
				key = "eo_assignment"
			}
			if len(sender.meta) != 1 || sender.meta[0].Type != "eo:"+key || sender.meta[0].ID != records.rec.ID.String() {
				t.Errorf("warning not linked to its record: %+v", sender.meta)
			}
		})
	}

	quiet := []struct {
		name string
		s    setup
	}{
		{"closed first, no warning", setup{due: 2 * day, warning: 1, closed: true}},
		{"not warned twice", setup{due: 2 * day, warning: 1, values: `{"due_warned_for":"2026-03-03","due_warning_sent":1}`}},
		{"the due date is here, so only the second warning goes out", setup{warning: 1}},
		{"due date gone by", setup{due: -2 * day, warning: 2}},
	}
	for _, tc := range quiet {
		t.Run(tc.name, func(t *testing.T) {
			records, _, sender, err := run(t, tc.s)
			if err != nil || len(sender.to) != 0 || records.values != nil || len(records.history) != 0 {
				t.Errorf("sent to %v, values %v, history %v, err %v", sender.to, records.values, records.history, err)
			}
		})
	}

	t.Run("due date moved later", func(t *testing.T) {
		_, timers, sender, err := run(t, setup{due: 10 * day, warning: 1})
		if err != nil || len(sender.to) != 0 || len(timers.scheduled) != 1 || !timers.scheduled[0].FireAt.Equal(*eoDueIn(7 * day)) {
			t.Errorf("sent to %v, scheduled %v, err %v", sender.to, timers.scheduled, err)
		}
	})
	t.Run("send failed, not marked as warned", func(t *testing.T) {
		records, _, _, err := run(t, setup{due: 2 * day, warning: 1, sendErr: errors.New("down")})
		if err == nil || records.values != nil || len(records.history) != 0 {
			t.Errorf("err %v values %v history %v", err, records.values, records.history)
		}
	})
}

func TestDueNoticeSpec(t *testing.T) {
	cases := []struct {
		typeKey, kind, label string
		ok                   bool
	}{
		{"eo_directive", "decision", "decision", true},
		{"eo_directive", "directive", "directive", true},
		{"eo_assignment", "", "assignment", true},
		{"eo_obstacle", "", "", false},
	}
	for _, tc := range cases {
		spec, ok := eoDueNoticeSpec(tc.typeKey, map[string]any{"record_kind": tc.kind})
		if ok != tc.ok || spec.labelEn != tc.label {
			t.Errorf("%s %q: got %q %v, want %q %v", tc.typeKey, tc.kind, spec.labelEn, ok, tc.label, tc.ok)
		}
	}
	if spec, _ := eoDueNoticeSpec("eo_directive", nil); !strings.Contains(strings.Join(spec.bodyKeys, ","), "owning_body_id") {
		t.Errorf("a decision is warned through %v, want its owning unit", spec.bodyKeys)
	}
}

func TestDueWarningFollowsTheSchedule(t *testing.T) {
	eoSLAFreezeClock(t)
	eoPilotRegisterCapabilities(t)
	day := 24 * time.Hour
	rec := models.EORecord{ID: uuid.New(), RecordTypeID: uuid.New(), Reference: "EO-DIR-2026-001-A1", DueDate: eoDueIn(20 * day)}
	records := &eoDueScheduleRecords{rec: &rec}
	types := &eoDueTypes{key: "eo_assignment", caps: datatypes.JSON(`[{"key":"due_warning","config":{"days":[3,0]}}]`)}

	// the decision's due date moved earlier, and the schedule moves the assignment with it
	timers := &eoSLATimers{}
	if err := eoScheduleSetDue(context.Background(), records, types, timers, nil, rec, eoDueIn(10*day)); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(timers.cancelled, []string{EODueWarningKey}) {
		t.Errorf("cancelled %v, want the old due warnings", timers.cancelled)
	}
	if len(timers.scheduled) != 2 || !timers.scheduled[0].FireAt.Equal(*eoDueIn(7 * day)) || !timers.scheduled[1].FireAt.Equal(*eoDueIn(10 * day)) {
		t.Errorf("scheduled %v, want warnings 3 days before and on the new due date", timers.scheduled)
	}

	// same day again, nothing to change
	timers = &eoSLATimers{}
	if err := eoScheduleSetDue(context.Background(), records, types, timers, nil, *records.updated, eoDueIn(10*day)); err != nil {
		t.Fatal(err)
	}
	if len(timers.cancelled) != 0 || len(timers.scheduled) != 0 {
		t.Errorf("cancelled %v scheduled %v, want no change", timers.cancelled, timers.scheduled)
	}
}
