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

const EODueEscalationKey = "due_escalation"

// values keys that remember the highest level sent, and for which due date
const (
	eoEscalatedForKey   = "escalated_for"
	eoEscalatedLevelKey = "escalated_level"
)

// who each level goes to, in order (LLD 3.3 and 6.6)
var eoEscalationLevelNames = []string{"the direct manager", "the grade above", "the Executive Office"}

const eoExecutiveOfficeRole = "executive_office"

// EOEscalationPolicies gives the people one step of a department's escalation policy names,
// and who they are for the History line. No policy or no such step gives nobody.
type EOEscalationPolicies interface {
	DepartmentStepUsers(ctx context.Context, departmentID uuid.UUID, step int) ([]models.User, string, error)
}

type eoDueEscalationCapability struct {
	eoConstrainsNoWorkflow
}

// Days are the days after the due date when levels 1, 2 and 3 go out.
type eoDueEscalationConfig struct {
	Days []int `json:"days"`
}

type eoDueEscalationPayload struct {
	Level int   `json:"level"`
	Days  []int `json:"days"`
}

func NewEODueEscalationCapability() Capability { return &eoDueEscalationCapability{} }

func (c *eoDueEscalationCapability) Key() string { return EODueEscalationKey }

func (c *eoDueEscalationCapability) parse(cfg datatypes.JSON) (eoDueEscalationConfig, error) {
	var out eoDueEscalationConfig
	if len(bytes.TrimSpace(cfg)) == 0 {
		return out, fmt.Errorf("due_escalation: config is required (days)")
	}
	dec := json.NewDecoder(bytes.NewReader(cfg))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&out); err != nil {
		return out, fmt.Errorf("due_escalation: bad config: %w", err)
	}
	if len(out.Days) != len(eoEscalationLevelNames) {
		return out, fmt.Errorf("due_escalation: days needs one value per level, e.g. [3,7,14]")
	}
	for i, d := range out.Days {
		if d < 0 || (i > 0 && d <= out.Days[i-1]) {
			return out, fmt.Errorf("due_escalation: days must go up, e.g. [3,7,14]")
		}
	}
	return out, nil
}

func (c *eoDueEscalationCapability) Validate(ctx context.Context, read EOCapabilityReader, rec *models.EORecord, cfg datatypes.JSON) (map[string]string, error) {
	_, err := c.parse(cfg)
	return nil, err
}

func (c *eoDueEscalationCapability) Derive(ctx context.Context, read EOCapabilityReader, rec *models.EORecord, cfg datatypes.JSON) (map[string]any, error) {
	return nil, nil
}

func (c *eoDueEscalationCapability) OnTransition(ctx context.Context, read EOCapabilityReader, rec *models.EORecord, t *models.WorkflowTransition, cfg datatypes.JSON) error {
	return nil
}

func (c *eoDueEscalationCapability) ReservedKeys(cfg datatypes.JSON) ([]string, error) {
	return []string{eoEscalatedForKey, eoEscalatedLevelKey}, nil
}

// Timers sets one timer per level not sent yet. A closed item or one with no due date gets none.
func (c *eoDueEscalationCapability) Timers(ctx context.Context, read EOCapabilityReader, rec *models.EORecord, cfg datatypes.JSON) ([]models.EOTimer, error) {
	conf, err := c.parse(cfg)
	if err != nil {
		return nil, err
	}
	if rec.ClosedAt != nil || rec.DueDate == nil {
		return nil, nil
	}
	sent := eoEscalationSentLevel(rec)
	var out []models.EOTimer
	for i, d := range conf.Days {
		if i+1 <= sent {
			continue
		}
		payload, err := json.Marshal(eoDueEscalationPayload{Level: i + 1, Days: conf.Days})
		if err != nil {
			return nil, fmt.Errorf("due_escalation: encode payload: %w", err)
		}
		out = append(out, models.EOTimer{FireAt: rec.DueDate.AddDate(0, 0, d), Payload: payload})
	}
	return out, nil
}

// eoEscalationSentLevel is the highest level already sent for the record's current due date.
func eoEscalationSentLevel(rec *models.EORecord) int {
	if rec.DueDate == nil {
		return 0
	}
	v := eoDecodeValues(rec.Values)
	if eoString(v[eoEscalatedForKey]) != eoEscalationDay(rec.DueDate) {
		return 0
	}
	n, _ := eoTrackerFloat(v[eoEscalatedLevelKey])
	return int(n)
}

func eoEscalationDay(due *time.Time) string {
	return due.In(time.UTC).Format("2006-01-02")
}

// NewEODueEscalationHandler tells the next person up that an open item is late.
func NewEODueEscalationHandler(records repository.EORecordRepository, types repository.EORecordTypeRepository, timers repository.EOTimerRepository, users repository.UserRepository, depts repository.DepartmentRepository, roles repository.RoleRepository, policies EOEscalationPolicies, sender EOAssignmentNoticeSender) EOTimerHandler {
	return func(ctx context.Context, timer models.EOTimer) error {
		var p eoDueEscalationPayload
		if err := json.Unmarshal(timer.Payload, &p); err != nil {
			return fmt.Errorf("due escalation: timer %s payload: %w", timer.ID, err)
		}
		if p.Level < 1 || p.Level > len(p.Days) {
			return fmt.Errorf("due escalation: timer %s has level %d", timer.ID, p.Level)
		}
		rec, err := records.GetAnyByID(ctx, timer.RecordID)
		if err != nil {
			return fmt.Errorf("due escalation: load record %s: %w", timer.RecordID, err)
		}
		if rec == nil {
			return ErrEOTimerRecordGone
		}
		if rec.ClosedAt != nil || rec.DueDate == nil || eoEscalationSentLevel(rec) >= p.Level {
			return nil
		}
		now := eoSLANow()
		// the due date moved later after this timer was set
		if fireAt := rec.DueDate.AddDate(0, 0, p.Days[p.Level-1]); fireAt.After(now) {
			return timers.Schedule(ctx, &models.EOTimer{
				RecordID:      rec.ID,
				RecordTypeID:  rec.RecordTypeID,
				FireAt:        fireAt,
				CapabilityKey: EODueEscalationKey,
				Payload:       timer.Payload,
			})
		}
		// a higher level is due as well, so only that one goes out
		if p.Level < len(p.Days) && !rec.DueDate.AddDate(0, 0, p.Days[p.Level]).After(now) {
			return nil
		}

		t, err := types.GetByID(ctx, rec.RecordTypeID)
		if err != nil {
			return fmt.Errorf("due escalation: record %s: %w", rec.Reference, err)
		}
		if t == nil {
			return fmt.Errorf("due escalation: record %s: no record type %s", rec.Reference, rec.RecordTypeID)
		}
		values := eoFlattenStored(rec)
		spec, ok := eoDueNoticeSpec(t.Key, values)
		if !ok {
			return fmt.Errorf("due escalation: record type %q has no department and owner to escalate from", t.Key)
		}

		to, who := eoEscalationTargets(ctx, p.Level, values, spec, users, depts, roles, policies)
		recipients := eoNoticeRecipients{seen: map[string]bool{}}
		for _, id := range to {
			recipients.add(ctx, users, id)
		}
		if len(recipients.emails) == 0 {
			log.Printf("eo: record %s: escalation level %d: nobody to notify", rec.Reference, p.Level)
			return nil
		}

		days := int(now.Sub(*rec.DueDate).Hours() / 24)
		subjectEn, bodyEn, subjectAr, bodyAr := eoEscalationTexts(spec, rec, p.Level, days)
		res, err := sender.SendNotification(ctx, "notification", nil, "en", recipients.emails, nil, nil, subjectEn, bodyEn, nil, nil, nil, nil)
		if err != nil {
			return fmt.Errorf("due escalation: record %s: send: %w", rec.Reference, err)
		}
		if res != nil && len(res.InboxLogIDs) > 0 {
			if err := sender.SetArContentOnLogs(ctx, res.InboxLogIDs, subjectAr, bodyAr); err != nil {
				log.Printf("eo: record %s: escalation Arabic text not stored: %v", rec.Reference, err)
			}
		}
		eoLinkNotice(ctx, sender, res, t.Key, rec)

		if err := records.UpdateValues(ctx, rec.ID, rec.RecordTypeID, map[string]any{
			eoEscalatedForKey:   eoEscalationDay(rec.DueDate),
			eoEscalatedLevelKey: p.Level,
		}); err != nil {
			return fmt.Errorf("due escalation: record %s: %w", rec.Reference, err)
		}
		return records.CreateHistory(ctx, &models.EORecordHistory{
			ID:             uuid.New(),
			RecordID:       rec.ID,
			RecordTypeID:   rec.RecordTypeID,
			IsSystemAction: true,
			Comment:        fmt.Sprintf("Escalation level %d sent to %s, %d day(s) late", p.Level, who, days),
		})
	}
}

// eoEscalationTargets finds who a level goes to. If the record's department has an escalation
// policy, its step with the same number decides. Otherwise: 1 the unit manager named on the
// record or else the department's managers, 2 the department's supervisor unless the record
// names them as its unit manager, or else the managers of the department above, 3 the Executive
// Office. A level that finds nobody goes to the Executive Office.
func eoEscalationTargets(ctx context.Context, level int, values map[string]any, spec eoAssignmentNoticeSpec, users repository.UserRepository, depts repository.DepartmentRepository, roles repository.RoleRepository, policies EOEscalationPolicies) ([]uuid.UUID, string) {
	dept := eoEscalationDepartment(ctx, values, spec, users, depts)
	if dept != nil && policies != nil {
		list, who, err := policies.DepartmentStepUsers(ctx, dept.ID, level)
		if err != nil {
			log.Printf("eo: escalation policy of %q: %v", dept.Name, err)
		}
		if len(list) > 0 {
			ids := make([]uuid.UUID, 0, len(list))
			for _, u := range list {
				ids = append(ids, u.ID)
			}
			return ids, who
		}
	}
	unitManager := eoNoticeID(values[eoUnitManagerKey])
	if level == 1 && unitManager != nil {
		return []uuid.UUID{*unitManager}, eoEscalationLevelNames[0]
	}
	if level < len(eoEscalationLevelNames) {
		if dept != nil {
			if level == 1 {
				if ids := eoDepartmentManagers(ctx, dept, users, roles); len(ids) > 0 {
					return ids, eoEscalationLevelNames[0]
				}
			}
			if level == 2 && dept.SupervisorID != nil && !eoNoticeSameID(dept.SupervisorID, unitManager) {
				return []uuid.UUID{*dept.SupervisorID}, eoEscalationLevelNames[1]
			}
			if level == 2 && dept.ParentID != nil {
				if parent, err := depts.FindByID(ctx, *dept.ParentID); err == nil && parent != nil {
					if ids := eoDepartmentManagers(ctx, parent, users, roles); len(ids) > 0 {
						return ids, eoEscalationLevelNames[1]
					}
				}
			}
		}
	}

	var ids []uuid.UUID
	if role, err := roles.FindByCode(ctx, eoExecutiveOfficeRole); err == nil && role != nil {
		list, err := users.FindByDepartmentAndRole(ctx, nil, &role.ID)
		if err != nil {
			log.Printf("eo: escalation: Executive Office users: %v", err)
		}
		for _, u := range list {
			ids = append(ids, u.ID)
		}
	}
	who := eoEscalationLevelNames[2]
	if level < len(eoEscalationLevelNames) {
		who += " (nobody found for " + eoEscalationLevelNames[level-1] + ")"
	}
	return ids, who
}

// eoEscalationDepartment is the record's department, or else its owner's department.
func eoEscalationDepartment(ctx context.Context, values map[string]any, spec eoAssignmentNoticeSpec, users repository.UserRepository, depts repository.DepartmentRepository) *models.Department {
	id := eoNoticeFirstID(values, spec.bodyKeys)
	if id == nil {
		if owner := eoNoticeFirstID(values, spec.ownerKeys); owner != nil {
			if u, err := users.FindByID(ctx, *owner); err == nil && u != nil {
				id = u.DepartmentID
			}
		}
	}
	if id == nil {
		return nil
	}
	d, err := depts.FindByID(ctx, *id)
	if err != nil {
		return nil
	}
	return d
}

func eoEscalationTexts(spec eoAssignmentNoticeSpec, rec *models.EORecord, level, days int) (subjectEn, bodyEn, subjectAr, bodyAr string) {
	day := eoEscalationDay(rec.DueDate)
	levels := len(eoEscalationLevelNames)
	label := strings.ToUpper(spec.labelEn[:1]) + spec.labelEn[1:]
	subjectEn = fmt.Sprintf("Escalation level %d: %s %s is %d day(s) late", level, label, rec.Reference, days)
	bodyEn = fmt.Sprintf("%s %s - %s is past its due date and is not closed yet.\nDue date: %s\nDays late: %d\nEscalation level: %d of %d",
		label, rec.Reference, eoSubjectEn(rec), day, days, level, levels)
	subjectAr = fmt.Sprintf("تصعيد المستوى %d: %s %s - متأخر %d يوم", level, spec.labelAr, rec.Reference, days)
	bodyAr = fmt.Sprintf("تجاوز %s %s - %s تاريخ الاستحقاق ولم يُغلق بعد.\nتاريخ الاستحقاق: %s\nأيام التأخير: %d\nمستوى التصعيد: %d من %d",
		spec.labelAr, rec.Reference, eoSubjectAr(rec), day, days, level, levels)
	return subjectEn, bodyEn, subjectAr, bodyAr
}
