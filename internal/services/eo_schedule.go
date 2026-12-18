package services

import (
	"context"
	"fmt"
	"github.com/automax/backend/pkg/i18n"
	"log"
	"strconv"
	"strings"
	"time"

	"github.com/automax/backend/internal/models"
	"github.com/automax/backend/internal/repository"
	"github.com/google/uuid"
)

const (
	eoScheduleDirectiveKey  = "eo_directive"
	eoSchedulePlanKey       = "eo_execution_plan"
	eoScheduleAssignmentKey = "eo_assignment"
	eoScheduleTaskKey       = "eo_task"
	eoScheduleMilestonesKey = "milestones"
	eoSchedulePlanDueKey    = "plan_submission_date"
	eoScheduleStartKey      = "origin_date"
	eoScheduleSearchDepth   = 4
)

var eoScheduledTypes = map[string]bool{
	eoScheduleDirectiveKey:  true,
	eoScheduleAssignmentKey: true,
}

var eoScheduleChildDueKeys = map[string][]string{
	eoScheduleTaskKey:    {"due_date"},
	"eo_obstacle":        {"due_date"},
	"eo_support_request": {"due_date", "needed_by"},
}

var eoScheduleWindowKeys = map[string][]string{
	eoScheduleAssignmentKey:   {"start_date", "due_date"},
	eoSchedulePlanKey:         {"plan_start", eoSchedulePlanDueKey},
	"eo_execution_plan_stage": {"due_date"},
	eoScheduleTaskKey:         {"start_date", "due_date"},
	"eo_obstacle":             {"due_date"},
	"eo_support_request":      {"due_date", "needed_by"},
}

var eoScheduleParentKeys = []string{eoScheduleTaskKey, eoScheduleAssignmentKey, eoScheduleDirectiveKey}

func eoSchedulePlanDue(typeKey string, rec *models.EORecord) {
	if typeKey != eoSchedulePlanKey || rec == nil {
		return
	}
	rec.DueDate = eoParseDay(eoDecodeValues(rec.Values)[eoSchedulePlanDueKey])
}

func eoScheduleCheck(ctx context.Context, deps DependencyLoader, typeKey string, rec *models.EORecord, before map[string]any) (map[string]string, error) {
	if rec == nil || deps == nil {
		return nil, nil
	}
	errs, err := eoScheduleDueCheck(ctx, deps, typeKey, rec, before)
	if err != nil {
		return nil, err
	}
	window, err := eoScheduleWindowCheck(ctx, deps, typeKey, rec, before)
	if err != nil {
		return nil, err
	}
	for key, msg := range window {
		if _, taken := errs[key]; taken {
			continue
		}
		if errs == nil {
			errs = map[string]string{}
		}
		errs[key] = msg
	}
	if len(errs) == 0 {
		return nil, nil
	}
	return errs, nil
}

func eoScheduleWindowCheck(ctx context.Context, deps DependencyLoader, typeKey string, rec *models.EORecord, before map[string]any) (map[string]string, error) {
	keys, ok := eoScheduleWindowKeys[typeKey]
	if !ok || rec.ParentRecordID == nil {
		return nil, nil
	}
	values := eoFlattenStored(rec)
	days := map[string]*time.Time{}
	for _, key := range keys {
		day := eoParseDay(values[key])
		if day == nil || (before != nil && eoSameDay(eoParseDay(before[key]), day)) {
			continue
		}
		days[key] = day
	}
	var stages []eoMilestone
	if typeKey == eoSchedulePlanKey && (before == nil || eoComparable(before[eoScheduleMilestonesKey]) != eoComparable(values[eoScheduleMilestonesKey])) {
		stages, _ = eoParseMilestones(values[eoScheduleMilestonesKey])
	}
	if len(days) == 0 && len(stages) == 0 {
		return nil, nil
	}
	dir, err := deps.Ancestor(ctx, rec, eoScheduleDirectiveKey)
	if err != nil {
		return nil, fmt.Errorf("date window check: %w", err)
	}
	if dir == nil {
		return nil, nil
	}
	start := eoParseDay(eoFlattenStored(dir)[eoScheduleStartKey])
	var end *time.Time
	if dir.DueDate != nil {
		end = eoParseDay(dir.DueDate.Format("2006-01-02"))
	}
	errs := map[string]string{}
	for key, day := range days {
		switch {
		case start != nil && day.Before(*start):
			errs[key] = i18n.Tf(ctx, "eo_date_before_directive_start", eoDay(start))
		case end != nil && day.After(*end):
			errs[key] = i18n.Tf(ctx, "eo_date_after_directive_due", eoDay(end))
		}
	}
	for _, stage := range stages {
		if stage.Target == nil {
			continue
		}
		if start != nil && stage.Target.Before(*start) {
			errs[eoScheduleMilestonesKey] = i18n.Tf(ctx, "eo_stage_before_directive_start", stage.Name, eoDay(start))
			break
		}
		if end != nil && stage.Target.After(*end) {
			errs[eoScheduleMilestonesKey] = i18n.Tf(ctx, "eo_stage_after_directive_due", stage.Name, eoDay(end))
			break
		}
	}
	if len(errs) == 0 {
		return nil, nil
	}
	return errs, nil
}

func eoScheduleDueCheck(ctx context.Context, deps DependencyLoader, typeKey string, rec *models.EORecord, before map[string]any) (map[string]string, error) {
	if keys, ok := eoScheduleChildDueKeys[typeKey]; ok {
		return eoScheduleChildCheck(ctx, deps, keys, rec, before)
	}
	var key string
	var own *time.Time
	switch typeKey {
	case eoSchedulePlanKey:
		key = eoSchedulePlanDueKey
		own = eoParseDay(eoDecodeValues(rec.Values)[eoSchedulePlanDueKey])
	case eoScheduleAssignmentKey:
		key = "due_date"
		if rec.DueDate != nil {
			own = eoParseDay(rec.DueDate.Format("2006-01-02"))
		}
	default:
		return nil, nil
	}
	dir, err := deps.Ancestor(ctx, rec, eoScheduleDirectiveKey)
	if err != nil {
		return nil, fmt.Errorf("due date check: %w", err)
	}
	if dir == nil || dir.DueDate == nil {
		return nil, nil
	}
	due := eoParseDay(dir.DueDate.Format("2006-01-02"))
	if typeKey == eoScheduleAssignmentKey && own == nil {
		rec.DueDate = due
		return nil, nil
	}
	errs := map[string]string{}
	if own != nil && due != nil && own.After(*due) {
		errs[key] = i18n.Tf(ctx, "eo_date_after_directive_due", eoDay(due))
	}
	if typeKey == eoSchedulePlanKey && due != nil {
		values := eoDecodeValues(rec.Values)
		if before == nil || eoComparable(before[eoScheduleMilestonesKey]) != eoComparable(values[eoScheduleMilestonesKey]) {
			stages, _ := eoParseMilestones(values[eoScheduleMilestonesKey])
			for _, stage := range stages {
				if stage.Target != nil && stage.Target.After(*due) {
					errs[eoScheduleMilestonesKey] = i18n.Tf(ctx, "eo_stage_after_directive_due", stage.Name, eoDay(due))
					break
				}
			}
		}
	}
	if len(errs) == 0 {
		return nil, nil
	}
	return errs, nil
}

func eoScheduleChildCheck(ctx context.Context, deps DependencyLoader, keys []string, rec *models.EORecord, before map[string]any) (map[string]string, error) {
	values := eoFlattenStored(rec)
	days := map[string]*time.Time{}
	for _, key := range keys {
		day := eoParseDay(values[key])
		if day == nil || (before != nil && eoSameDay(eoParseDay(before[key]), day)) {
			continue
		}
		days[key] = day
	}
	if len(days) == 0 {
		return nil, nil
	}
	var limit *time.Time
	var holder string
	for _, parentKey := range eoScheduleParentKeys {
		parent, err := deps.Ancestor(ctx, rec, parentKey)
		if err != nil {
			return nil, fmt.Errorf("due date check: %w", err)
		}
		if parent == nil || parent.DueDate == nil {
			continue
		}
		due := eoParseDay(parent.DueDate.Format("2006-01-02"))
		if due != nil && (limit == nil || due.Before(*limit)) {
			limit, holder = due, parent.Reference
		}
	}
	if limit == nil {
		return nil, nil
	}
	errs := map[string]string{}
	for key, day := range days {
		if day.After(*limit) {
			errs[key] = i18n.Tf(ctx, "eo_date_after_parent_due", holder, eoDay(limit))
		}
	}
	return errs, nil
}

func eoRefreshSchedule(ctx context.Context, records repository.EORecordRepository, rec *models.EORecord) {
	if rec == nil || records == nil {
		return
	}
	err := records.Transaction(ctx, func(r repository.EORecordRepository, rt repository.EORecordTypeRepository, timers repository.EOTimerRepository) error {
		ids := map[string]uuid.UUID{}
		for _, key := range []string{eoScheduleDirectiveKey, eoScheduleAssignmentKey, eoScheduleTaskKey} {
			t, err := rt.GetByKey(ctx, key)
			if err != nil {
				return err
			}
			if t == nil {
				return nil
			}
			ids[key] = t.ID
		}
		dir, err := eoScheduleDirectiveOf(ctx, r, rec, ids[eoScheduleDirectiveKey])
		if err != nil || dir == nil || dir.DueDate == nil {
			return err
		}
		byType, err := eoScheduleDescendants(ctx, r, dir.ID, ids)
		if err != nil {
			return err
		}
		due := eoParseDay(dir.DueDate.Format("2006-01-02"))
		limits := map[uuid.UUID]*time.Time{}
		for _, asg := range byType[ids[eoScheduleAssignmentKey]] {
			if asg.DueDate != nil && !asg.DueDate.After(*due) {
				limits[asg.ID] = eoParseDay(asg.DueDate.Format("2006-01-02"))
				continue
			}
			if err := eoScheduleSetDue(ctx, r, rt, timers, rec, asg, due); err != nil {
				return err
			}
		}
		for _, task := range byType[ids[eoScheduleTaskKey]] {
			limit := due
			if task.ParentRecordID != nil && limits[*task.ParentRecordID] != nil {
				limit = limits[*task.ParentRecordID]
			}
			if task.ClosedAt != nil || task.DueDate == nil || !task.DueDate.After(*limit) {
				continue
			}
			if err := eoScheduleSetDue(ctx, r, rt, timers, rec, task, limit); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		log.Printf("eo: record %s: schedule refresh failed: %v", rec.Reference, err)
	}
}

func eoScheduleDirectiveOf(ctx context.Context, r repository.EORecordRepository, rec *models.EORecord, dirTypeID uuid.UUID) (*models.EORecord, error) {
	cur := rec
	for depth := 0; depth <= eoScheduleSearchDepth && cur != nil; depth++ {
		if cur.RecordTypeID == dirTypeID {
			return r.GetAnyByID(ctx, cur.ID)
		}
		if cur.ParentRecordID == nil {
			return nil, nil
		}
		next, err := r.GetAnyByID(ctx, *cur.ParentRecordID)
		if err != nil {
			return nil, err
		}
		cur = next
	}
	return nil, nil
}

func eoScheduleDescendants(ctx context.Context, r repository.EORecordRepository, rootID uuid.UUID, ids map[string]uuid.UUID) (map[uuid.UUID][]models.EORecord, error) {
	wanted := map[uuid.UUID]bool{ids[eoScheduleAssignmentKey]: true, ids[eoScheduleTaskKey]: true}
	out := map[uuid.UUID][]models.EORecord{}
	frontier := []uuid.UUID{rootID}
	for depth := 0; depth < eoScheduleSearchDepth && len(frontier) > 0; depth++ {
		var next []uuid.UUID
		for _, id := range frontier {
			kids, err := r.Children(ctx, id, nil)
			if err != nil {
				return nil, err
			}
			for _, k := range kids {
				if wanted[k.RecordTypeID] {
					out[k.RecordTypeID] = append(out[k.RecordTypeID], k)
				}
				next = append(next, k.ID)
			}
		}
		frontier = next
	}
	return out, nil
}

func eoScheduleSetDue(ctx context.Context, r repository.EORecordRepository, rt repository.EORecordTypeRepository, timers repository.EOTimerRepository, target *models.EORecord, rec models.EORecord, due *time.Time) error {
	if target != nil && target.ID == rec.ID {
		target.DueDate = due
	}
	if eoSameDay(rec.DueDate, due) {
		return nil
	}
	fresh, err := r.LockForUpdate(ctx, rec.ID, rec.RecordTypeID)
	if err != nil || fresh == nil {
		return err
	}
	fresh.DueDate = due
	if err := r.Update(ctx, fresh); err != nil {
		return fmt.Errorf("store the due date of %s: %w", fresh.Reference, err)
	}
	return eoRearmDueTimers(ctx, r, rt, timers, fresh)
}

func eoSameDay(a, b *time.Time) bool {
	if a == nil || b == nil {
		return a == b
	}
	return a.UTC().Format("2006-01-02") == b.UTC().Format("2006-01-02")
}

func eoTrackerFloat(v any) (float64, bool) {
	switch n := v.(type) {
	case float64:
		return n, true
	case int:
		return float64(n), true
	case int64:
		return float64(n), true
	case string:
		f, err := strconv.ParseFloat(strings.TrimSpace(n), 64)
		return f, err == nil
	}
	return 0, false
}

func ptrUUID(id uuid.UUID) *uuid.UUID { return &id }

func EOEffectiveFieldsOf(ctx context.Context, types repository.EORecordTypeRepository, t *models.EORecordType) ([]models.EOFieldDef, error) {
	return eoEffectiveFields(ctx, types, t)
}
