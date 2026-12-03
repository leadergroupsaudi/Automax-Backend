package database

import (
	"fmt"
	"log"

	"github.com/automax/backend/internal/models"
	"github.com/google/uuid"
	"gorm.io/datatypes"
	"gorm.io/gorm"
)

const eoAssignmentCompletionFromTasksStepKey = "assignment_completion_from_tasks"

const eoCompletionRateKey = "completion_rate"

func eoAssignmentCompletionFromTasks(tx *gorm.DB) (bool, error) {
	var asg, task models.EORecordType
	for key, dst := range map[string]*models.EORecordType{eoAssignmentTypeKey: &asg, eoTaskTypeKey: &task} {
		if err := tx.Where("key = ?", key).Limit(1).Find(dst).Error; err != nil {
			return false, fmt.Errorf("find record type %q: %w", key, err)
		}
		if dst.ID == uuid.Nil {
			return false, fmt.Errorf("record type %q is not seeded", key)
		}
	}
	var own models.EOFieldDef
	if err := tx.Where("record_type_id = ? AND key = ?", asg.ID, eoCompletionRateKey).Limit(1).Find(&own).Error; err != nil {
		return false, fmt.Errorf("read %s.%s: %w", eoAssignmentTypeKey, eoCompletionRateKey, err)
	}
	if own.ID == uuid.Nil {
		var model models.EOFieldDef
		if err := tx.Where("record_type_id = ? AND key = ?", task.ID, eoCompletionRateKey).Limit(1).Find(&model).Error; err != nil {
			return false, fmt.Errorf("read %s.%s: %w", eoTaskTypeKey, eoCompletionRateKey, err)
		}
		own = models.EOFieldDef{
			RecordTypeID: asg.ID,
			Key:          eoCompletionRateKey,
			Label:        "Completion rate",
			LabelAr:      "نسبة الإنجاز",
			Kind:         models.EOKindPercent,
			Provenance:   models.EOProvenanceDerived,
			RequiredMode: models.EORequiredNever,
		}
		if model.ID != uuid.Nil {
			own.Label, own.LabelAr, own.Kind, own.Config, own.SortOrder, own.ArUntranslated =
				model.Label, model.LabelAr, model.Kind, model.Config, model.SortOrder, model.ArUntranslated
		}
		if err := tx.Create(&own).Error; err != nil {
			return false, fmt.Errorf("create %s.%s: %w", eoAssignmentTypeKey, eoCompletionRateKey, err)
		}
		log.Printf("EO pilot: %s had no %q field; created it as the average of its tasks", eoAssignmentTypeKey, eoCompletionRateKey)
	}
	if err := tx.Model(&models.EOFieldDef{}).Where("id = ?", own.ID).Updates(map[string]any{
		"provenance":    models.EOProvenanceDerived,
		"required_mode": models.EORequiredNever,
		"formula":       "children_" + eoTaskTypeKey + "_avg_" + eoCompletionRateKey,
		"recompute_on":  datatypes.JSON(`[{"scope":"child","type":"` + eoTaskTypeKey + `","field":"` + eoCompletionRateKey + `","aggregates":["avg"]}]`),
		"help_text":     "Calculated from the completion of its tasks.",
		"help_text_ar":  "محسوبة من نسبة إنجاز مهامه.",
	}).Error; err != nil {
		return false, fmt.Errorf("derive %s.%s from its tasks: %w", eoAssignmentTypeKey, eoCompletionRateKey, err)
	}

	res := tx.Exec(`UPDATE eo_records a
		SET "values" = jsonb_set(COALESCE(a."values", '{}'::jsonb), ARRAY[CAST(? AS text)], to_jsonb(t.rate))
		FROM (
			SELECT parent_record_id, AVG((("values" ->> CAST(? AS text)))::numeric) AS rate
			FROM eo_records
			WHERE record_type_id = ? AND deleted_at IS NULL
			  AND jsonb_typeof("values" -> CAST(? AS text)) = 'number'
			GROUP BY parent_record_id
		) t
		WHERE a.id = t.parent_record_id AND a.record_type_id = ? AND a.deleted_at IS NULL`,
		eoCompletionRateKey, eoCompletionRateKey, task.ID, eoCompletionRateKey, asg.ID)
	if res.Error != nil {
		return false, fmt.Errorf("recalculate the completion of existing assignments: %w", res.Error)
	}
	log.Printf("EO pilot: %s.%s is now the average of its tasks' completion (%d existing assignment(s) recalculated)", eoAssignmentTypeKey, eoCompletionRateKey, res.RowsAffected)
	return true, nil
}

const eoTaskCompletionFromStateStepKey = "task_completion_from_state"

var eoTaskCompletionByState = map[string]float64{"open": 0, "in_progress": 50, "closed": 100}

func eoTaskCompletionFromState(tx *gorm.DB) (bool, error) {
	var task models.EORecordType
	if err := tx.Where("key = ?", eoTaskTypeKey).Limit(1).Find(&task).Error; err != nil {
		return false, fmt.Errorf("find record type %q: %w", eoTaskTypeKey, err)
	}
	if task.ID == uuid.Nil {
		return false, fmt.Errorf("record type %q is not seeded", eoTaskTypeKey)
	}
	var own models.EOFieldDef
	if err := tx.Where("record_type_id = ? AND key = ?", task.ID, eoCompletionRateKey).Limit(1).Find(&own).Error; err != nil {
		return false, fmt.Errorf("read %s.%s: %w", eoTaskTypeKey, eoCompletionRateKey, err)
	}
	if own.ID == uuid.Nil {
		return false, fmt.Errorf("%s has no %q field to set from its state", eoTaskTypeKey, eoCompletionRateKey)
	}
	if err := tx.Model(&models.EOFieldDef{}).Where("id = ?", own.ID).Updates(map[string]any{
		"provenance":    models.EOProvenanceAuto,
		"required_mode": models.EORequiredNever,
		"help_text":     "Set from the task's progress: Open 0%, In progress 50%, Closed 100%.",
		"help_text_ar":  "تحدد من تقدم المهمة: مفتوحة 0%، قيد التنفيذ 50%، مغلقة 100%.",
	}).Error; err != nil {
		return false, fmt.Errorf("set %s.%s from the state: %w", eoTaskTypeKey, eoCompletionRateKey, err)
	}

	var total int64
	for code, rate := range eoTaskCompletionByState {
		res := tx.Exec(`UPDATE eo_records r
			SET "values" = jsonb_set(COALESCE(r."values", '{}'::jsonb), ARRAY[CAST(? AS text)], to_jsonb(CAST(? AS numeric)))
			FROM workflow_states s
			WHERE s.id = r.state_id AND s.code = ? AND r.record_type_id = ? AND r.deleted_at IS NULL`,
			eoCompletionRateKey, rate, code, task.ID)
		if res.Error != nil {
			return false, fmt.Errorf("set the completion of existing %s tasks: %w", code, res.Error)
		}
		total += res.RowsAffected
	}
	log.Printf("EO pilot: %s.%s now follows the task's state (%d existing task(s) updated)", eoTaskTypeKey, eoCompletionRateKey, total)
	return true, nil
}
