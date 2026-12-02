package database

import (
	"fmt"
	"log"

	"github.com/automax/backend/internal/models"
	"github.com/google/uuid"
	"gorm.io/datatypes"
	"gorm.io/gorm"
)

const eoTaskInheritsDirectiveStepKey = "task_inherits_directive_fields"

var eoTaskInheritedFromBase = []string{"priority", "sensitivity", "due_date"}

var eoTaskSpawnKeysDroppedByInheritance = []string{"priority", "sensitivity", "due_date", eoDirectiveSourceFormula}

func eoTaskInheritsDirectiveFields(tx *gorm.DB) (bool, error) {
	var task, dir models.EORecordType
	for key, dst := range map[string]*models.EORecordType{eoTaskTypeKey: &task, eoDirectiveTypeKey: &dir} {
		if err := tx.Where("key = ?", key).Limit(1).Find(dst).Error; err != nil {
			return false, fmt.Errorf("find record type %q: %w", key, err)
		}
		if dst.ID == uuid.Nil {
			return false, fmt.Errorf("record type %q is not seeded", key)
		}
	}
	if task.ParentTypeID == nil {
		return false, fmt.Errorf("record type %q has no parent type, so it inherits no fields to derive", eoTaskTypeKey)
	}

	type source struct {
		key    string
		typeID uuid.UUID
		order  *int
	}
	zero := 0
	var sources []source
	for _, k := range eoTaskInheritedFromBase {
		sources = append(sources, source{key: k, typeID: *task.ParentTypeID})
	}
	sources = append(sources, source{key: eoDirectiveSourceFormula, typeID: dir.ID, order: &zero})

	for _, s := range sources {
		var own models.EOFieldDef
		if err := tx.Where("record_type_id = ? AND key = ?", task.ID, s.key).Limit(1).Find(&own).Error; err != nil {
			return false, fmt.Errorf("read %s.%s: %w", eoTaskTypeKey, s.key, err)
		}
		if own.ID != uuid.Nil {
			if own.Provenance == models.EOProvenanceDerived {
				log.Printf("EO pilot: %s.%s is already derived; left as it is", eoTaskTypeKey, s.key)
				continue
			}
			if err := tx.Model(&models.EOFieldDef{}).Where("id = ?", own.ID).Updates(map[string]any{
				"provenance":    models.EOProvenanceDerived,
				"required_mode": models.EORequiredNever,
				"formula":       "ancestor_" + eoDirectiveTypeKey + "_" + s.key,
				"recompute_on":  datatypes.JSON(`[{"scope":"ancestor","type":"` + eoDirectiveTypeKey + `","field":"` + s.key + `"}]`),
				"help_text":     "Taken from the parent directive.",
				"help_text_ar":  "مأخوذ من التوجيه الأصل.",
			}).Error; err != nil {
				return false, fmt.Errorf("derive %s.%s from the directive: %w", eoTaskTypeKey, s.key, err)
			}
			continue
		}
		src, err := eoPlanSourceDef(tx, s.key, s.typeID)
		if err != nil {
			return false, err
		}
		if src.ID == uuid.Nil {
			log.Printf("EO pilot: no %q definition to derive %s.%s from (removed); not derived", s.key, eoTaskTypeKey, s.key)
			continue
		}
		def := eoPlanDerivedFrom(task.ID, src, s.key)
		if s.order != nil {
			def.SortOrder = *s.order
		}
		if err := tx.Create(&def).Error; err != nil {
			return false, fmt.Errorf("create the derived %q on %s: %w", s.key, eoTaskTypeKey, err)
		}
	}

	for _, spec := range eoPilotSpawnActions {
		if spec.sourceTypeKey != eoDirectiveTypeKey || spec.targetTypeKey != eoTaskTypeKey {
			continue
		}
		if err := eoDropSpawnMapKeys(tx, spec, eoTaskSpawnKeysDroppedByInheritance); err != nil {
			return false, fmt.Errorf("the spawn_record action on %s.%s: %w", spec.sourceTypeKey, spec.transitionCode, err)
		}
	}

	res := tx.Exec(`WITH RECURSIVE up AS (
			SELECT t.id AS task_id, t.parent_record_id AS anc_id, 1 AS depth
			FROM eo_records t
			WHERE t.record_type_id = ? AND t.deleted_at IS NULL AND t.parent_record_id IS NOT NULL
			UNION ALL
			SELECT up.task_id, r.parent_record_id, up.depth + 1
			FROM up JOIN eo_records r ON r.id = up.anc_id
			WHERE r.record_type_id <> ? AND r.parent_record_id IS NOT NULL AND up.depth < 10
		)
		UPDATE eo_records p
		SET priority = d.priority,
		    sensitivity = d.sensitivity,
		    due_date = d.due_date,
		    "values" = CASE WHEN d."values" -> CAST(? AS text) IS NOT NULL
		                    THEN jsonb_set(COALESCE(p."values", '{}'::jsonb), ARRAY[CAST(? AS text)], d."values" -> CAST(? AS text))
		                    ELSE p."values" END
		FROM up JOIN eo_records d ON d.id = up.anc_id AND d.record_type_id = ?
		WHERE p.id = up.task_id`,
		task.ID, dir.ID, eoDirectiveSourceFormula, eoDirectiveSourceFormula, eoDirectiveSourceFormula, dir.ID)
	if res.Error != nil {
		return false, fmt.Errorf("copy directive details onto existing tasks: %w", res.Error)
	}
	log.Printf("EO pilot: %s now takes priority, classification, due date and directive source from its directive (%d existing task(s) updated)", eoTaskTypeKey, res.RowsAffected)
	return true, nil
}
