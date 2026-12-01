package database

import (
	"fmt"
	"log"

	"github.com/automax/backend/internal/models"
	"github.com/google/uuid"
	"gorm.io/datatypes"
	"gorm.io/gorm"
)

const eoPlanInheritsDirectiveStepKey = "plan_inherits_directive_fields"

var eoPlanInheritedFromDirective = []string{"priority", "sensitivity", "owning_body_id", "assigned_user_id", "due_date"}

func eoPlanInheritsDirectiveFields(tx *gorm.DB) (bool, error) {
	var plan, dir models.EORecordType
	if err := tx.Where("key = ?", eoExecutionPlanTypeKey).Limit(1).Find(&plan).Error; err != nil {
		return false, fmt.Errorf("find record type %q: %w", eoExecutionPlanTypeKey, err)
	}
	if plan.ID == uuid.Nil {
		return false, fmt.Errorf("record type %q is not seeded", eoExecutionPlanTypeKey)
	}
	if plan.ParentTypeID == nil {
		return false, fmt.Errorf("record type %q has no parent type, so it inherits no fields to derive", eoExecutionPlanTypeKey)
	}
	if err := tx.Where("key = ?", eoDirectiveTypeKey).Limit(1).Find(&dir).Error; err != nil {
		return false, fmt.Errorf("find record type %q: %w", eoDirectiveTypeKey, err)
	}
	if dir.ID == uuid.Nil {
		return false, fmt.Errorf("record type %q is not seeded", eoDirectiveTypeKey)
	}

	for _, key := range eoPlanInheritedFromDirective {
		var own models.EOFieldDef
		if err := tx.Where("record_type_id = ? AND key = ?", plan.ID, key).Limit(1).Find(&own).Error; err != nil {
			return false, fmt.Errorf("read %s.%s: %w", eoExecutionPlanTypeKey, key, err)
		}
		if own.ID != uuid.Nil {
			log.Printf("EO pilot: %s already defines its own %q (provenance %q); left as it is", eoExecutionPlanTypeKey, key, own.Provenance)
			continue
		}
		var base models.EOFieldDef
		if err := tx.Where("record_type_id = ? AND key = ?", *plan.ParentTypeID, key).Limit(1).Find(&base).Error; err != nil {
			return false, fmt.Errorf("read the inherited %q definition: %w", key, err)
		}
		if base.ID == uuid.Nil {
			return false, fmt.Errorf("the parent of %s defines no %q field to derive", eoExecutionPlanTypeKey, key)
		}
		def := models.EOFieldDef{
			RecordTypeID:   plan.ID,
			Key:            key,
			Label:          base.Label,
			LabelAr:        base.LabelAr,
			Kind:           base.Kind,
			Config:         base.Config,
			Provenance:     models.EOProvenanceDerived,
			RequiredMode:   models.EORequiredNever,
			Formula:        "ancestor_" + eoDirectiveTypeKey + "_" + key,
			RecomputeOn:    datatypes.JSON(`[{"scope":"ancestor","type":"` + eoDirectiveTypeKey + `","field":"` + key + `"}]`),
			SortOrder:      base.SortOrder,
			HelpText:       "Taken from the parent directive.",
			HelpTextAr:     "مأخوذ من التوجيه الأصل.",
			ArUntranslated: base.ArUntranslated,
		}
		if err := tx.Create(&def).Error; err != nil {
			return false, fmt.Errorf("create the derived %q on %s: %w", key, eoExecutionPlanTypeKey, err)
		}
	}

	res := tx.Exec(`UPDATE eo_records p
		SET priority = d.priority,
		    sensitivity = d.sensitivity,
		    owning_body_id = d.owning_body_id,
		    assigned_user_id = d.assigned_user_id,
		    due_date = d.due_date
		FROM eo_records d
		WHERE p.parent_record_id = d.id
		  AND p.record_type_id = ?
		  AND d.record_type_id = ?
		  AND p.deleted_at IS NULL`, plan.ID, dir.ID)
	if res.Error != nil {
		return false, fmt.Errorf("copy directive details onto existing execution plans: %w", res.Error)
	}
	log.Printf("EO pilot: %s now takes priority, classification, owning body, assigned user and due date from its directive (%d existing plan(s) updated)", eoExecutionPlanTypeKey, res.RowsAffected)
	return true, nil
}

const eoPlanInheritsSubjectSourceStepKey = "plan_inherits_directive_subject_and_source"

var eoPlanInheritedSubjects = []string{"subject_ar", "subject_en"}

func eoPlanDerivedFrom(planID uuid.UUID, src models.EOFieldDef, key string) models.EOFieldDef {
	return models.EOFieldDef{
		RecordTypeID:   planID,
		Key:            key,
		Label:          src.Label,
		LabelAr:        src.LabelAr,
		Kind:           src.Kind,
		Config:         src.Config,
		Provenance:     models.EOProvenanceDerived,
		RequiredMode:   models.EORequiredNever,
		Formula:        "ancestor_" + eoDirectiveTypeKey + "_" + key,
		RecomputeOn:    datatypes.JSON(`[{"scope":"ancestor","type":"` + eoDirectiveTypeKey + `","field":"` + key + `"}]`),
		SortOrder:      src.SortOrder,
		HelpText:       "Taken from the parent directive.",
		HelpTextAr:     "مأخوذ من التوجيه الأصل.",
		ArUntranslated: src.ArUntranslated,
	}
}

func eoPlanInheritsDirectiveSubjectAndSource(tx *gorm.DB) (bool, error) {
	var plan, dir models.EORecordType
	if err := tx.Where("key = ?", eoExecutionPlanTypeKey).Limit(1).Find(&plan).Error; err != nil {
		return false, fmt.Errorf("find record type %q: %w", eoExecutionPlanTypeKey, err)
	}
	if plan.ID == uuid.Nil || plan.ParentTypeID == nil {
		return false, fmt.Errorf("record type %q is not seeded with a parent type", eoExecutionPlanTypeKey)
	}
	if err := tx.Where("key = ?", eoDirectiveTypeKey).Limit(1).Find(&dir).Error; err != nil {
		return false, fmt.Errorf("find record type %q: %w", eoDirectiveTypeKey, err)
	}
	if dir.ID == uuid.Nil {
		return false, fmt.Errorf("record type %q is not seeded", eoDirectiveTypeKey)
	}

	type source struct {
		key    string
		typeID uuid.UUID
		order  *int
	}
	zero := 0
	sources := []source{}
	for _, k := range eoPlanInheritedSubjects {
		sources = append(sources, source{key: k, typeID: *plan.ParentTypeID})
	}
	sources = append(sources, source{key: eoDirectiveSourceFormula, typeID: dir.ID, order: &zero})

	for _, s := range sources {
		var own models.EOFieldDef
		if err := tx.Where("record_type_id = ? AND key = ?", plan.ID, s.key).Limit(1).Find(&own).Error; err != nil {
			return false, fmt.Errorf("read %s.%s: %w", eoExecutionPlanTypeKey, s.key, err)
		}
		if own.ID != uuid.Nil {
			log.Printf("EO pilot: %s already defines its own %q (provenance %q); left as it is", eoExecutionPlanTypeKey, s.key, own.Provenance)
			continue
		}
		var src models.EOFieldDef
		if err := tx.Where("record_type_id = ? AND key = ?", s.typeID, s.key).Limit(1).Find(&src).Error; err != nil {
			return false, fmt.Errorf("read the %q definition to copy: %w", s.key, err)
		}
		if src.ID == uuid.Nil {
			return false, fmt.Errorf("no %q definition to derive %s.%s from", s.key, eoExecutionPlanTypeKey, s.key)
		}
		def := eoPlanDerivedFrom(plan.ID, src, s.key)
		if s.order != nil {
			def.SortOrder = *s.order
		}
		if err := tx.Create(&def).Error; err != nil {
			return false, fmt.Errorf("create the derived %q on %s: %w", s.key, eoExecutionPlanTypeKey, err)
		}
	}

	res := tx.Exec(`UPDATE eo_records p
		SET subject_ar = d.subject_ar,
		    subject_en = d.subject_en,
		    "values" = CASE WHEN d."values" -> CAST(? AS text) IS NOT NULL
		                    THEN jsonb_set(COALESCE(p."values", '{}'::jsonb), ARRAY[CAST(? AS text)], d."values" -> CAST(? AS text))
		                    ELSE p."values" END
		FROM eo_records d
		WHERE p.parent_record_id = d.id
		  AND p.record_type_id = ?
		  AND d.record_type_id = ?
		  AND p.deleted_at IS NULL`,
		eoDirectiveSourceFormula, eoDirectiveSourceFormula, eoDirectiveSourceFormula, plan.ID, dir.ID)
	if res.Error != nil {
		return false, fmt.Errorf("copy directive subjects and source onto existing execution plans: %w", res.Error)
	}
	log.Printf("EO pilot: %s now takes its subjects and directive source from its directive (%d existing plan(s) updated)", eoExecutionPlanTypeKey, res.RowsAffected)
	return true, nil
}
