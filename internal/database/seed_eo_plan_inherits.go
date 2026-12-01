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

var eoPlanInheritedFromDirective = []string{"priority", "sensitivity", "owning_body_id", "due_date"}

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
		base, err := eoPlanSourceDef(tx, key, *plan.ParentTypeID)
		if err != nil {
			return false, err
		}
		if base.ID == uuid.Nil {
			log.Printf("EO pilot: the parent of %s defines no %q (removed); %s.%s is not derived", eoExecutionPlanTypeKey, key, eoExecutionPlanTypeKey, key)
			continue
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
		    due_date = d.due_date
		FROM eo_records d
		WHERE p.parent_record_id = d.id
		  AND p.record_type_id = ?
		  AND d.record_type_id = ?
		  AND p.deleted_at IS NULL`, plan.ID, dir.ID)
	if res.Error != nil {
		return false, fmt.Errorf("copy directive details onto existing execution plans: %w", res.Error)
	}
	log.Printf("EO pilot: %s now takes priority, classification, owning body and due date from its directive (%d existing plan(s) updated)", eoExecutionPlanTypeKey, res.RowsAffected)
	return true, nil
}

const eoPlanInheritsSubjectSourceStepKey = "plan_inherits_directive_subject_and_source"

var eoPlanEditableSubjects = []string{"subject_ar", "subject_en"}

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
	sources := []source{{key: eoDirectiveSourceFormula, typeID: dir.ID, order: &zero}}

	for _, s := range sources {
		var own models.EOFieldDef
		if err := tx.Where("record_type_id = ? AND key = ?", plan.ID, s.key).Limit(1).Find(&own).Error; err != nil {
			return false, fmt.Errorf("read %s.%s: %w", eoExecutionPlanTypeKey, s.key, err)
		}
		if own.ID != uuid.Nil {
			log.Printf("EO pilot: %s already defines its own %q (provenance %q); left as it is", eoExecutionPlanTypeKey, s.key, own.Provenance)
			continue
		}
		src, err := eoPlanSourceDef(tx, s.key, s.typeID)
		if err != nil {
			return false, err
		}
		if src.ID == uuid.Nil {
			log.Printf("EO pilot: no %q definition to derive %s.%s from; left as it is", s.key, eoExecutionPlanTypeKey, s.key)
			continue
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
		SET "values" = CASE WHEN d."values" -> CAST(? AS text) IS NOT NULL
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
	log.Printf("EO pilot: %s now takes its directive source from its directive (%d existing plan(s) updated)", eoExecutionPlanTypeKey, res.RowsAffected)
	return true, nil
}

func eoPlanSourceDef(tx *gorm.DB, key string, typeIDs ...uuid.UUID) (models.EOFieldDef, error) {
	for _, id := range typeIDs {
		var def models.EOFieldDef
		if err := tx.Where("record_type_id = ? AND key = ?", id, key).Limit(1).Find(&def).Error; err != nil {
			return models.EOFieldDef{}, fmt.Errorf("read the %q definition to copy: %w", key, err)
		}
		if def.ID != uuid.Nil {
			return def, nil
		}
	}
	return models.EOFieldDef{}, nil
}

const eoPlanSubjectsEditableStepKey = "plan_subjects_editable"

func eoPlanSubjectsEditable(tx *gorm.DB) (bool, error) {
	var plan models.EORecordType
	if err := tx.Where("key = ?", eoExecutionPlanTypeKey).Limit(1).Find(&plan).Error; err != nil {
		return false, fmt.Errorf("find record type %q: %w", eoExecutionPlanTypeKey, err)
	}
	if plan.ID == uuid.Nil {
		return false, fmt.Errorf("record type %q is not seeded", eoExecutionPlanTypeKey)
	}
	res := tx.Where("record_type_id = ? AND key IN ? AND provenance = ? AND formula LIKE ?",
		plan.ID, eoPlanEditableSubjects, models.EOProvenanceDerived, "ancestor_%").
		Delete(&models.EOFieldDef{})
	if res.Error != nil {
		return false, fmt.Errorf("make the %s subjects editable: %w", eoExecutionPlanTypeKey, res.Error)
	}
	if res.RowsAffected > 0 {
		log.Printf("EO pilot: %s subjects are editable again (%d derived definition(s) removed)", eoExecutionPlanTypeKey, res.RowsAffected)
	}
	return true, nil
}

const eoAssignmentInheritsDirectiveStepKey = "assignment_inherits_directive_fields"

var eoAssignmentInheritedFromBase = []string{"priority", "sensitivity", "owning_body_id", "due_date"}

func eoAssignmentInheritsDirectiveFields(tx *gorm.DB) (bool, error) {
	var asg, plan, dir models.EORecordType
	for key, dst := range map[string]*models.EORecordType{eoAssignmentTypeKey: &asg, eoExecutionPlanTypeKey: &plan, eoDirectiveTypeKey: &dir} {
		if err := tx.Where("key = ?", key).Limit(1).Find(dst).Error; err != nil {
			return false, fmt.Errorf("find record type %q: %w", key, err)
		}
		if dst.ID == uuid.Nil {
			return false, fmt.Errorf("record type %q is not seeded", key)
		}
	}
	if asg.ParentTypeID == nil {
		return false, fmt.Errorf("record type %q has no parent type, so it inherits no fields to derive", eoAssignmentTypeKey)
	}

	type source struct {
		key    string
		typeID uuid.UUID
		order  *int
	}
	zero := 0
	var sources []source
	for _, k := range eoAssignmentInheritedFromBase {
		sources = append(sources, source{key: k, typeID: *asg.ParentTypeID})
	}
	sources = append(sources, source{key: eoDirectiveSourceFormula, typeID: dir.ID, order: &zero})

	for _, s := range sources {
		var own models.EOFieldDef
		if err := tx.Where("record_type_id = ? AND key = ?", asg.ID, s.key).Limit(1).Find(&own).Error; err != nil {
			return false, fmt.Errorf("read %s.%s: %w", eoAssignmentTypeKey, s.key, err)
		}
		if own.ID != uuid.Nil {
			log.Printf("EO pilot: %s already defines its own %q (provenance %q); left as it is", eoAssignmentTypeKey, s.key, own.Provenance)
			continue
		}
		src, err := eoPlanSourceDef(tx, s.key, s.typeID)
		if err != nil {
			return false, err
		}
		if src.ID == uuid.Nil {
			log.Printf("EO pilot: no %q definition to derive %s.%s from (removed); not derived", s.key, eoAssignmentTypeKey, s.key)
			continue
		}
		def := eoPlanDerivedFrom(asg.ID, src, s.key)
		if s.order != nil {
			def.SortOrder = *s.order
		}
		if err := tx.Create(&def).Error; err != nil {
			return false, fmt.Errorf("create the derived %q on %s: %w", s.key, eoAssignmentTypeKey, err)
		}
	}

	res := tx.Exec(`UPDATE eo_records p
		SET priority = d.priority,
		    sensitivity = d.sensitivity,
		    owning_body_id = d.owning_body_id,
		    due_date = d.due_date,
		    "values" = CASE WHEN d."values" -> CAST(? AS text) IS NOT NULL
		                    THEN jsonb_set(COALESCE(p."values", '{}'::jsonb), ARRAY[CAST(? AS text)], d."values" -> CAST(? AS text))
		                    ELSE p."values" END
		FROM eo_records d
		WHERE p.record_type_id = ?
		  AND d.record_type_id = ?
		  AND p.deleted_at IS NULL
		  AND d.id = COALESCE(
		        (SELECT m.parent_record_id FROM eo_records m WHERE m.id = p.parent_record_id AND m.record_type_id = ?),
		        p.parent_record_id)`,
		eoDirectiveSourceFormula, eoDirectiveSourceFormula, eoDirectiveSourceFormula, asg.ID, dir.ID, plan.ID)
	if res.Error != nil {
		return false, fmt.Errorf("copy directive details onto existing assignments: %w", res.Error)
	}
	log.Printf("EO pilot: %s now takes priority, classification, owning body, due date and directive source from its directive (%d existing assignment(s) updated)", eoAssignmentTypeKey, res.RowsAffected)
	return true, nil
}
