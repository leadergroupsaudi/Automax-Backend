package database

import (
	"encoding/json"
	"fmt"
	"log"
	"math"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/automax/backend/internal/models"
	"github.com/google/uuid"
	"gorm.io/datatypes"
	"gorm.io/gorm"
)

const eoTaskDueDateEnteredStepKey = "task_due_date_entered"

func eoTaskDueDateEntered(tx *gorm.DB) (bool, error) {
	var task models.EORecordType
	if err := tx.Where("key = ?", eoTaskTypeKey).Limit(1).Find(&task).Error; err != nil {
		return false, fmt.Errorf("find record type %q: %w", eoTaskTypeKey, err)
	}
	if task.ID == uuid.Nil {
		return false, fmt.Errorf("record type %q is not seeded", eoTaskTypeKey)
	}
	res := tx.Model(&models.EOFieldDef{}).
		Where("record_type_id = ? AND key = ? AND provenance = ?", task.ID, "due_date", models.EOProvenanceDerived).
		Updates(map[string]any{
			"provenance":    models.EOProvenanceUser,
			"required_mode": models.EORequiredAlways,
			"formula":       "",
			"recompute_on":  datatypes.JSON(`[]`),
			"help_text":     "",
			"help_text_ar":  "",
		})
	if res.Error != nil {
		return false, fmt.Errorf("make %s.due_date entered again: %w", eoTaskTypeKey, res.Error)
	}
	for _, spec := range eoPilotSpawnActions {
		if spec.sourceTypeKey != eoDirectiveTypeKey || spec.targetTypeKey != eoTaskTypeKey {
			continue
		}
		if err := eoEnsureSpawnMapKey(tx, spec, "due_date", "{{due_date}}"); err != nil {
			return false, fmt.Errorf("the spawn_record action on %s.%s: %w", spec.sourceTypeKey, spec.transitionCode, err)
		}
	}
	log.Printf("EO pilot: %s.due_date is entered by the user again (%d definition(s) changed)", eoTaskTypeKey, res.RowsAffected)
	return true, nil
}

func eoEnsureSpawnMapKey(tx *gorm.DB, spec eoSpawnSpec, key, value string) error {
	var actions []models.TransitionAction
	if err := tx.Joins("JOIN workflow_transitions tr ON tr.id = transition_actions.transition_id").
		Joins("JOIN workflows w ON w.id = tr.workflow_id").
		Where("w.code = ? AND tr.code = ? AND transition_actions.action_type = ? AND transition_actions.name = ?",
			eoWorkflowCode(spec.sourceTypeKey), spec.transitionCode, eoSpawnRecordActionType, spec.name).
		Find(&actions).Error; err != nil {
		return fmt.Errorf("read the action: %w", err)
	}
	for _, a := range actions {
		var cfg eoSpawnConfig
		if err := json.Unmarshal([]byte(a.Config), &cfg); err != nil {
			return fmt.Errorf("decode action %s config: %w", a.ID, err)
		}
		if _, ok := cfg.FieldMap[key]; ok {
			continue
		}
		if cfg.FieldMap == nil {
			cfg.FieldMap = map[string]any{}
		}
		cfg.FieldMap[key] = value
		check := spec
		check.fieldMap = make(map[string]string, len(cfg.FieldMap))
		for k, v := range cfg.FieldMap {
			s, ok := v.(string)
			if !ok {
				return fmt.Errorf("action %s maps %q to a non-string %v", a.ID, k, v)
			}
			check.fieldMap[k] = s
		}
		if err := eoCheckSpawnFieldMap(tx, check); err != nil {
			log.Printf("EO pilot: WARNING: the %q action was left as it is, because adding %q fails its check on this database: %v", spec.name, key, err)
			continue
		}
		blob, err := json.Marshal(cfg)
		if err != nil {
			return fmt.Errorf("encode action %s config: %w", a.ID, err)
		}
		if err := tx.Model(&models.TransitionAction{}).Where("id = ?", a.ID).Update("config", string(blob)).Error; err != nil {
			return fmt.Errorf("store action %s config: %w", a.ID, err)
		}
		log.Printf("EO pilot: the %q action writes %q again", spec.name, key)
	}
	return nil
}

const eoScheduleDueDatesStepKey = "schedule_due_dates"

var eoScheduleDueHelp = map[string][2]string{
	eoExecutionPlanTypeKey: {"The plan end date.", "تاريخ نهاية الخطة."},
	eoStageTypeKey:         {"Plan start plus the weeks of this and every earlier stage.", "بداية الخطة مضافاً إليها أسابيع هذه المرحلة وكل المراحل السابقة."},
	eoAssignmentTypeKey:    {"The end date of its plan stage, or the directive's due date when it has no stage.", "تاريخ نهاية مرحلة الخطة، أو تاريخ استحقاق التوجيه عند عدم وجود مرحلة."},
}

func eoScheduleDueDates(tx *gorm.DB) (bool, error) {
	types := map[string]*models.EORecordType{}
	for _, key := range []string{eoDirectiveTypeKey, eoExecutionPlanTypeKey, eoStageTypeKey, eoAssignmentTypeKey} {
		var t models.EORecordType
		if err := tx.Where("key = ?", key).Limit(1).Find(&t).Error; err != nil {
			return false, fmt.Errorf("find record type %q: %w", key, err)
		}
		if t.ID == uuid.Nil {
			return false, fmt.Errorf("record type %q is not seeded", key)
		}
		types[key] = &t
	}

	for _, key := range []string{eoExecutionPlanTypeKey, eoStageTypeKey, eoAssignmentTypeKey} {
		t := types[key]
		help := eoScheduleDueHelp[key]
		var own models.EOFieldDef
		if err := tx.Where("record_type_id = ? AND key = ?", t.ID, "due_date").Limit(1).Find(&own).Error; err != nil {
			return false, fmt.Errorf("read %s.due_date: %w", key, err)
		}
		if own.ID != uuid.Nil {
			if err := tx.Model(&models.EOFieldDef{}).Where("id = ?", own.ID).Updates(map[string]any{
				"provenance":    models.EOProvenanceAuto,
				"required_mode": models.EORequiredNever,
				"formula":       "",
				"recompute_on":  datatypes.JSON(`[]`),
				"help_text":     help[0],
				"help_text_ar":  help[1],
			}).Error; err != nil {
				return false, fmt.Errorf("schedule %s.due_date: %w", key, err)
			}
			continue
		}
		var base models.EOFieldDef
		if t.ParentTypeID != nil {
			b, err := eoPlanSourceDef(tx, "due_date", *t.ParentTypeID)
			if err != nil {
				return false, err
			}
			base = b
		}
		if base.ID == uuid.Nil {
			base = models.EOFieldDef{Label: "Due date", LabelAr: "تاريخ الاستحقاق", Kind: models.EOKindDate}
			log.Printf("EO pilot: neither %s nor its parent type defines due_date; creating it", key)
		}
		def := models.EOFieldDef{
			RecordTypeID:   t.ID,
			Key:            "due_date",
			Label:          base.Label,
			LabelAr:        base.LabelAr,
			Kind:           base.Kind,
			Config:         base.Config,
			Provenance:     models.EOProvenanceAuto,
			RequiredMode:   models.EORequiredNever,
			SortOrder:      base.SortOrder,
			HelpText:       help[0],
			HelpTextAr:     help[1],
			ArUntranslated: base.ArUntranslated,
		}
		if err := tx.Create(&def).Error; err != nil {
			return false, fmt.Errorf("create the scheduled due_date on %s: %w", key, err)
		}
	}

	n, err := eoBackfillSchedule(tx, types)
	if err != nil {
		return false, err
	}
	log.Printf("EO pilot: plan, stage and assignment due dates now flow down from the plan (%d existing record(s) updated)", n)
	return true, nil
}

type eoScheduleRow struct {
	ID             uuid.UUID
	RecordTypeID   uuid.UUID
	ParentRecordID *uuid.UUID
	DueDate        *time.Time
	Values         datatypes.JSON
	CreatedAt      time.Time
}

func eoBackfillSchedule(tx *gorm.DB, types map[string]*models.EORecordType) (int64, error) {
	var rows []eoScheduleRow
	if err := tx.Table("eo_records").
		Select("id, record_type_id, parent_record_id, due_date, values, created_at").
		Where("deleted_at IS NULL AND record_type_id IN ?", []uuid.UUID{
			types[eoDirectiveTypeKey].ID, types[eoExecutionPlanTypeKey].ID, types[eoStageTypeKey].ID, types[eoAssignmentTypeKey].ID,
		}).
		Order("created_at ASC, id ASC").
		Scan(&rows).Error; err != nil {
		return 0, fmt.Errorf("read the records to schedule: %w", err)
	}
	byID := map[uuid.UUID]*eoScheduleRow{}
	children := map[uuid.UUID][]*eoScheduleRow{}
	for i := range rows {
		byID[rows[i].ID] = &rows[i]
		if rows[i].ParentRecordID != nil {
			children[*rows[i].ParentRecordID] = append(children[*rows[i].ParentRecordID], &rows[i])
		}
	}
	directiveOf := func(r *eoScheduleRow) *eoScheduleRow {
		cur := r
		for depth := 0; depth < 5 && cur != nil; depth++ {
			if cur.RecordTypeID == types[eoDirectiveTypeKey].ID {
				return cur
			}
			if cur.ParentRecordID == nil {
				return nil
			}
			cur = byID[*cur.ParentRecordID]
		}
		return nil
	}

	due := map[uuid.UUID]*time.Time{}
	stageEnd := map[uuid.UUID]*time.Time{}
	for i := range rows {
		r := &rows[i]
		if r.RecordTypeID != types[eoExecutionPlanTypeKey].ID {
			continue
		}
		v := eoScheduleValues(r.Values)
		due[r.ID] = eoScheduleDay(v["plan_end"])
		stages := []*eoScheduleRow{}
		for _, c := range children[r.ID] {
			if c.RecordTypeID == types[eoStageTypeKey].ID {
				stages = append(stages, c)
			}
		}
		sort.SliceStable(stages, func(a, b int) bool { return stages[a].CreatedAt.Before(stages[b].CreatedAt) })
		cursor := eoScheduleDay(v["plan_start"])
		for _, st := range stages {
			var end *time.Time
			if cursor != nil {
				e := cursor.AddDate(0, 0, int(math.Round(eoScheduleNumber(eoScheduleValues(st.Values)["weeks"])*7)))
				end, cursor = &e, &e
			}
			due[st.ID] = end
			stageEnd[st.ID] = end
		}
	}
	for i := range rows {
		r := &rows[i]
		if r.RecordTypeID != types[eoAssignmentTypeKey].ID {
			continue
		}
		var d *time.Time
		if dir := directiveOf(r); dir != nil {
			d = dir.DueDate
		}
		if sid, ok := eoScheduleValues(r.Values)["from_stage"].(string); ok {
			if id, err := uuid.Parse(strings.TrimSpace(sid)); err == nil {
				if end, ok := stageEnd[id]; ok && end != nil {
					d = end
				}
			}
		}
		due[r.ID] = d
	}

	var n int64
	for id, d := range due {
		cur := byID[id]
		if eoScheduleSameDay(cur.DueDate, d) {
			continue
		}
		if err := tx.Table("eo_records").Where("id = ?", id).Update("due_date", d).Error; err != nil {
			return n, fmt.Errorf("store the due date of %s: %w", id, err)
		}
		n++
	}
	return n, nil
}

func eoScheduleValues(raw datatypes.JSON) map[string]any {
	out := map[string]any{}
	if len(raw) > 0 {
		_ = json.Unmarshal(raw, &out)
	}
	return out
}

func eoScheduleDay(v any) *time.Time {
	s, ok := v.(string)
	if !ok || strings.TrimSpace(s) == "" {
		return nil
	}
	s = strings.TrimSpace(s)
	if len(s) >= 10 {
		s = s[:10]
	}
	t, err := time.Parse("2006-01-02", s)
	if err != nil {
		return nil
	}
	return &t
}

func eoScheduleNumber(v any) float64 {
	switch n := v.(type) {
	case float64:
		return n
	case string:
		f, _ := strconv.ParseFloat(strings.TrimSpace(n), 64)
		return f
	}
	return 0
}

func eoScheduleSameDay(a, b *time.Time) bool {
	if a == nil || b == nil {
		return a == b
	}
	return a.UTC().Format("2006-01-02") == b.UTC().Format("2006-01-02")
}
