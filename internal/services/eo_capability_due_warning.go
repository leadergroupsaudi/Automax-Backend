package services

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log"
	"strings"
	"time"

	"github.com/automax/backend/internal/models"
	"github.com/automax/backend/internal/repository"
	"github.com/google/uuid"
	"gorm.io/datatypes"
)

const EODueWarningKey = "due_warning"

// values keys that remember the last warning sent, and for which due date
const (
	eoDueWarnedKey      = "due_warned_for"
	eoDueWarningSentKey = "due_warning_sent"
)

type eoDueWarningCapability struct {
	eoConstrainsNoWorkflow
}

// Days are the days before the due date when a warning goes out. [3,0] warns three days
// before and again on the due date itself.
type eoDueWarningConfig struct {
	Days []int `json:"days"`
}

type eoDueWarningPayload struct {
	Warning int   `json:"warning"`
	Days    []int `json:"days"`
}

// the decision or directive itself: its unit's manager and the person it was delegated to
var eoDecisionDueSpec = eoAssignmentNoticeSpec{
	labelEn:   "decision",
	labelAr:   "قرار",
	bodyKeys:  []string{"owning_body_id"},
	ownerKeys: []string{"assigned_user_id"},
}

// the decision's Organizational Unit Manager. It starts as the unit's head and can be changed
// to someone else of the unit, so the alerts go to whoever it names.
const eoUnitManagerKey = "org_unit_manager"

// eoDueNoticeSpec says who hears about a record's due date. Assignments and tasks use the
// assignment notice settings.
func eoDueNoticeSpec(typeKey string, values map[string]any) (eoAssignmentNoticeSpec, bool) {
	if typeKey != eoScheduleDirectiveKey {
		spec, ok := eoAssignmentNoticeSpecs[typeKey]
		return spec, ok
	}
	spec := eoDecisionDueSpec
	if eoString(values["record_kind"]) == "directive" {
		spec.labelEn, spec.labelAr = "directive", "توجيه"
	}
	return spec, true
}

func NewEODueWarningCapability() Capability { return &eoDueWarningCapability{} }

func (c *eoDueWarningCapability) Key() string { return EODueWarningKey }

func (c *eoDueWarningCapability) parse(cfg datatypes.JSON) (eoDueWarningConfig, error) {
	var out eoDueWarningConfig
	if len(bytes.TrimSpace(cfg)) == 0 {
		return out, fmt.Errorf("due_warning: config is required (days)")
	}
	dec := json.NewDecoder(bytes.NewReader(cfg))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&out); err != nil {
		return out, fmt.Errorf("due_warning: bad config: %w", err)
	}
	if len(out.Days) == 0 {
		return out, fmt.Errorf("due_warning: days needs at least one value, e.g. [3,0]")
	}
	for i, d := range out.Days {
		if d < 0 || (i > 0 && d >= out.Days[i-1]) {
			return out, fmt.Errorf("due_warning: days must go down to the due date, e.g. [3,0]")
		}
	}
	return out, nil
}

func (c *eoDueWarningCapability) Validate(ctx context.Context, read EOCapabilityReader, rec *models.EORecord, cfg datatypes.JSON) (map[string]string, error) {
	_, err := c.parse(cfg)
	return nil, err
}

func (c *eoDueWarningCapability) Derive(ctx context.Context, read EOCapabilityReader, rec *models.EORecord, cfg datatypes.JSON) (map[string]any, error) {
	return nil, nil
}

func (c *eoDueWarningCapability) OnTransition(ctx context.Context, read EOCapabilityReader, rec *models.EORecord, t *models.WorkflowTransition, cfg datatypes.JSON) error {
	return nil
}

func (c *eoDueWarningCapability) ReservedKeys(cfg datatypes.JSON) ([]string, error) {
	return []string{eoDueWarnedKey, eoDueWarningSentKey}, nil
}

// Timers sets one timer per warning not sent yet. A closed item, one with no due date or one
// whose due date has gone by gets none.
func (c *eoDueWarningCapability) Timers(ctx context.Context, read EOCapabilityReader, rec *models.EORecord, cfg datatypes.JSON) ([]models.EOTimer, error) {
	conf, err := c.parse(cfg)
	if err != nil {
		return nil, err
	}
	if !eoDueWarningOpen(rec) {
		return nil, nil
	}
	sent := eoDueWarningSent(rec)
	var out []models.EOTimer
	for i, d := range conf.Days {
		if i+1 <= sent {
			continue
		}
		payload, err := json.Marshal(eoDueWarningPayload{Warning: i + 1, Days: conf.Days})
		if err != nil {
			return nil, fmt.Errorf("due_warning: encode payload: %w", err)
		}
		out = append(out, models.EOTimer{FireAt: rec.DueDate.AddDate(0, 0, -d), Payload: payload})
	}
	return out, nil
}

// eoDueWarningOpen is true while the record is open and its due date has not gone by.
func eoDueWarningOpen(rec *models.EORecord) bool {
	return rec.ClosedAt == nil && rec.DueDate != nil && eoSLANow().Before(rec.DueDate.AddDate(0, 0, 1))
}

// eoDueWarningSent is the last warning already sent for the record's current due date, 0 for none.
func eoDueWarningSent(rec *models.EORecord) int {
	if rec.DueDate == nil {
		return 0
	}
	v := eoDecodeValues(rec.Values)
	if eoString(v[eoDueWarnedKey]) != eoDueDay(rec.DueDate) {
		return 0
	}
	n, _ := eoTrackerFloat(v[eoDueWarningSentKey])
	return int(n)
}

func eoSameDue(a, b *time.Time) bool {
	if a == nil || b == nil {
		return a == b
	}
	return a.Equal(*b)
}

func eoDueDay(due *time.Time) string {
	return due.In(time.UTC).Format("2006-01-02")
}

// eoRearmTimers sets the record's capability timers again after its due date moved.
func eoRearmTimers(ctx context.Context, read EOCapabilityReader, caps []EOEnabledCapability, rec *models.EORecord, timers repository.EOTimerRepository) error {
	for _, c := range caps {
		if err := timers.CancelForRecordByCapability(ctx, rec.ID, c.Key()); err != nil {
			return err
		}
		if err := eoArmCapabilityTimers(ctx, read, c, rec, timers); err != nil {
			return err
		}
	}
	return nil
}

// eoRearmDueTimers is for due dates changed outside update, like the schedule refresh.
func eoRearmDueTimers(ctx context.Context, r repository.EORecordRepository, rt repository.EORecordTypeRepository, timers repository.EOTimerRepository, rec *models.EORecord) error {
	t, err := rt.GetByID(ctx, rec.RecordTypeID)
	if err != nil || t == nil {
		return err
	}
	caps, err := CapabilitiesFor(t)
	if err != nil {
		return err
	}
	return eoRearmTimers(ctx, eoNewCapabilityReader(r, rt), caps, rec, timers)
}

const eoDepartmentManagerRole = "department_manager"

// eoDepartmentManagers is who manages a department: the manager saved on it, or else its
// members with the Department Manager role. The department page has no manager field, so
// the role is what most departments have.
func eoDepartmentManagers(ctx context.Context, dept *models.Department, users repository.UserRepository, roles repository.RoleRepository) []uuid.UUID {
	if dept == nil {
		return nil
	}
	if dept.ManagerID != nil {
		return []uuid.UUID{*dept.ManagerID}
	}
	role, err := roles.FindByCode(ctx, eoDepartmentManagerRole)
	if err != nil || role == nil {
		return nil
	}
	list, err := users.FindByDepartmentAndRole(ctx, &dept.ID, &role.ID)
	if err != nil {
		log.Printf("eo: department managers of %q: %v", dept.Name, err)
		return nil
	}
	ids := make([]uuid.UUID, 0, len(list))
	for _, u := range list {
		ids = append(ids, u.ID)
	}
	return ids
}

// NewEODueWarningHandler warns the body's manager and the owner of an open item before its due
// date, and again on the due date.
func NewEODueWarningHandler(records repository.EORecordRepository, types repository.EORecordTypeRepository, timers repository.EOTimerRepository, users repository.UserRepository, depts repository.DepartmentRepository, roles repository.RoleRepository, sender EOAssignmentNoticeSender) EOTimerHandler {
	return func(ctx context.Context, timer models.EOTimer) error {
		var p eoDueWarningPayload
		if err := json.Unmarshal(timer.Payload, &p); err != nil {
			return fmt.Errorf("due warning: timer %s payload: %w", timer.ID, err)
		}
		if p.Warning < 1 || p.Warning > len(p.Days) {
			return fmt.Errorf("due warning: timer %s has warning %d", timer.ID, p.Warning)
		}
		rec, err := records.GetAnyByID(ctx, timer.RecordID)
		if err != nil {
			return fmt.Errorf("due warning: load record %s: %w", timer.RecordID, err)
		}
		if rec == nil {
			return ErrEOTimerRecordGone
		}
		if !eoDueWarningOpen(rec) || eoDueWarningSent(rec) >= p.Warning {
			return nil
		}
		now := eoSLANow()
		daysBefore := p.Days[p.Warning-1]
		// the due date moved later after this timer was set
		if fireAt := rec.DueDate.AddDate(0, 0, -daysBefore); fireAt.After(now) {
			return timers.Schedule(ctx, &models.EOTimer{
				RecordID:      rec.ID,
				RecordTypeID:  rec.RecordTypeID,
				FireAt:        fireAt,
				CapabilityKey: EODueWarningKey,
				Payload:       timer.Payload,
			})
		}
		// a later warning is due as well, so only that one goes out
		if p.Warning < len(p.Days) && !rec.DueDate.AddDate(0, 0, -p.Days[p.Warning]).After(now) {
			return nil
		}

		t, err := types.GetByID(ctx, rec.RecordTypeID)
		if err != nil {
			return fmt.Errorf("due warning: record %s: %w", rec.Reference, err)
		}
		if t == nil {
			return fmt.Errorf("due warning: record %s: no record type %s", rec.Reference, rec.RecordTypeID)
		}
		values := eoFlattenStored(rec)
		spec, ok := eoDueNoticeSpec(t.Key, values)
		if !ok {
			return fmt.Errorf("due warning: record type %q has no body and owner to warn", t.Key)
		}

		recipients := eoNoticeRecipients{seen: map[string]bool{}}
		if id := eoNoticeID(values[eoUnitManagerKey]); id != nil {
			recipients.add(ctx, users, *id)
		} else if bodyID := eoNoticeFirstID(values, spec.bodyKeys); bodyID != nil {
			body, err := depts.FindByID(ctx, *bodyID)
			switch {
			case err != nil || body == nil:
				log.Printf("eo: record %s: due warning: body %s not found: %v", rec.Reference, *bodyID, err)
			default:
				managers := eoDepartmentManagers(ctx, body, users, roles)
				if len(managers) == 0 {
					log.Printf("eo: record %s: due warning: body %q has no manager to notify", rec.Reference, body.Name)
				}
				for _, id := range managers {
					recipients.add(ctx, users, id)
				}
			}
		}
		if ownerID := eoNoticeFirstID(values, spec.ownerKeys); ownerID != nil {
			recipients.add(ctx, users, *ownerID)
		}
		if len(recipients.emails) == 0 {
			log.Printf("eo: record %s: due warning: nobody to notify", rec.Reference)
			return nil
		}

		subjectEn, bodyEn, subjectAr, bodyAr := eoDueWarningTexts(spec, rec, daysBefore)
		res, err := sender.SendNotification(ctx, "notification", nil, "en", recipients.emails, nil, nil, subjectEn, bodyEn, nil, nil, nil, nil)
		if err != nil {
			return fmt.Errorf("due warning: record %s: send: %w", rec.Reference, err)
		}
		if res != nil && len(res.InboxLogIDs) > 0 {
			if err := sender.SetArContentOnLogs(ctx, res.InboxLogIDs, subjectAr, bodyAr); err != nil {
				log.Printf("eo: record %s: due warning Arabic text not stored: %v", rec.Reference, err)
			}
		}
		eoLinkNotice(ctx, sender, res, t.Key, rec)

		day := eoDueDay(rec.DueDate)
		if err := records.UpdateValues(ctx, rec.ID, rec.RecordTypeID, map[string]any{
			eoDueWarnedKey:      day,
			eoDueWarningSentKey: p.Warning,
		}); err != nil {
			return fmt.Errorf("due warning: record %s: %w", rec.Reference, err)
		}
		comment := fmt.Sprintf("Due date warning sent, due %s", day)
		if daysBefore == 0 {
			comment = fmt.Sprintf("Due date warning sent on the due date %s", day)
		}
		return records.CreateHistory(ctx, &models.EORecordHistory{
			ID:             uuid.New(),
			RecordID:       rec.ID,
			RecordTypeID:   rec.RecordTypeID,
			IsSystemAction: true,
			Comment:        comment,
		})
	}
}

func eoDueWarningTexts(spec eoAssignmentNoticeSpec, rec *models.EORecord, daysBefore int) (subjectEn, bodyEn, subjectAr, bodyAr string) {
	day := eoDueDay(rec.DueDate)
	label := strings.ToUpper(spec.labelEn[:1]) + spec.labelEn[1:]
	if daysBefore == 0 {
		subjectEn = fmt.Sprintf("%s %s is due today", label, rec.Reference)
		bodyEn = fmt.Sprintf("%s %s - %s is due today and is not closed yet.\nDue date: %s", label, rec.Reference, eoSubjectEn(rec), day)
		subjectAr = fmt.Sprintf("اليوم تاريخ الاستحقاق: %s %s - %s", spec.labelAr, rec.Reference, day)
		bodyAr = fmt.Sprintf("اليوم هو تاريخ الاستحقاق ولم يتم الإغلاق بعد: %s %s - %s\nتاريخ الاستحقاق: %s", spec.labelAr, rec.Reference, eoSubjectAr(rec), day)
		return subjectEn, bodyEn, subjectAr, bodyAr
	}
	subjectEn = fmt.Sprintf("%s %s is due on %s", label, rec.Reference, day)
	bodyEn = fmt.Sprintf("%s %s - %s is due soon and is not closed yet.\nDue date: %s", label, rec.Reference, eoSubjectEn(rec), day)
	subjectAr = fmt.Sprintf("اقترب تاريخ الاستحقاق: %s %s - %s", spec.labelAr, rec.Reference, day)
	bodyAr = fmt.Sprintf("اقترب تاريخ الاستحقاق ولم يتم الإغلاق بعد: %s %s - %s\nتاريخ الاستحقاق: %s", spec.labelAr, rec.Reference, eoSubjectAr(rec), day)
	return subjectEn, bodyEn, subjectAr, bodyAr
}
