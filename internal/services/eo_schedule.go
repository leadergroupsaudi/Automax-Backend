package services

import (
	"context"
	"fmt"
	"log"
	"math"
	"sort"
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
	eoScheduleStageKey      = "eo_execution_plan_stage"
	eoScheduleAssignmentKey = "eo_assignment"
	eoScheduleSearchDepth   = 4
)

var eoScheduledTypes = map[string]bool{
	eoScheduleDirectiveKey:  true,
	eoSchedulePlanKey:       true,
	eoScheduleStageKey:      true,
	eoScheduleAssignmentKey: true,
}

func eoSchedulePlanDue(typeKey string, rec *models.EORecord) {
	if typeKey != eoSchedulePlanKey || rec == nil {
		return
	}
	rec.DueDate = eoParseDay(eoDecodeValues(rec.Values)["plan_end"])
}

func eoPlanEndErrors(ctx context.Context, deps DependencyLoader, typeKey string, rec *models.EORecord) (map[string]string, error) {
	if typeKey != eoSchedulePlanKey || rec == nil || deps == nil {
		return nil, nil
	}
	end := eoParseDay(eoDecodeValues(rec.Values)["plan_end"])
	if end == nil {
		return nil, nil
	}
	dir, err := deps.Ancestor(ctx, rec, eoScheduleDirectiveKey)
	if err != nil {
		return nil, fmt.Errorf("plan end check: %w", err)
	}
	if dir == nil || dir.DueDate == nil {
		return nil, nil
	}
	due := eoParseDay(dir.DueDate.Format("2006-01-02"))
	if due != nil && end.After(*due) {
		return map[string]string{"plan_end": fmt.Sprintf("Plan end cannot be after the directive's due date (%s)", eoDay(due))}, nil
	}
	return nil, nil
}

func eoRefreshSchedule(ctx context.Context, records repository.EORecordRepository, rec *models.EORecord) {
	if rec == nil || records == nil {
		return
	}
	err := records.Transaction(ctx, func(r repository.EORecordRepository, rt repository.EORecordTypeRepository, _ repository.EOTimerRepository) error {
		ids := map[string]uuid.UUID{}
		for key := range eoScheduledTypes {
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
		if err != nil || dir == nil {
			return err
		}
		byType, err := eoScheduleDescendants(ctx, r, dir.ID, ids)
		if err != nil {
			return err
		}

		stageEnd := map[uuid.UUID]*time.Time{}
		for _, plan := range byType[ids[eoSchedulePlanKey]] {
			pv := eoDecodeValues(plan.Values)
			if err := eoScheduleSetDue(ctx, r, rec, plan, eoParseDay(pv["plan_end"])); err != nil {
				return err
			}
			stages, err := r.Children(ctx, plan.ID, ptrUUID(ids[eoScheduleStageKey]))
			if err != nil {
				return err
			}
			sort.SliceStable(stages, func(a, b int) bool { return stages[a].CreatedAt.Before(stages[b].CreatedAt) })
			cursor := eoParseDay(pv["plan_start"])
			for i := range stages {
				var end *time.Time
				if cursor != nil {
					weeks, _ := eoTrackerFloat(eoDecodeValues(stages[i].Values)["weeks"])
					e := cursor.AddDate(0, 0, int(math.Round(weeks*7)))
					end = &e
					cursor = &e
				}
				stageEnd[stages[i].ID] = end
				if err := eoScheduleSetDue(ctx, r, rec, stages[i], end); err != nil {
					return err
				}
			}
		}

		for _, asg := range byType[ids[eoScheduleAssignmentKey]] {
			due := dir.DueDate
			if sid := eoNoticeID(eoDecodeValues(asg.Values)["from_stage"]); sid != nil {
				if end, ok := stageEnd[*sid]; ok && end != nil {
					due = end
				}
			}
			if err := eoScheduleSetDue(ctx, r, rec, asg, due); err != nil {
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
	wanted := map[uuid.UUID]bool{ids[eoSchedulePlanKey]: true, ids[eoScheduleAssignmentKey]: true}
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

func eoScheduleSetDue(ctx context.Context, r repository.EORecordRepository, target *models.EORecord, rec models.EORecord, due *time.Time) error {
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
	return nil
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
