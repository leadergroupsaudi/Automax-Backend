package services

import (
	"fmt"
	"strings"
	"time"

	"github.com/automax/backend/internal/models"
)

var eoStampedFieldKinds = map[string][]string{
	"approved_by":      {models.EOKindUser},
	"approval_date":    {models.EOKindDate},
	"verified_by":      {models.EOKindUser, models.EOKindUserDate},
	"verified_on":      {models.EOKindDate},
	"actioned_by":      {models.EOKindUser},
	"actioned_on":      {models.EOKindDate},
	"office_action":    {models.EOKindLongText},
	"resolved_on":      {models.EOKindDate},
	"receipt_date":     {models.EOKindDate},
	"rejection_reason": {models.EOKindLongText},
}

func eoIsStampedField(f models.EOFieldDef) bool {
	if f.RequiredMode != models.EORequiredAtState {
		return false
	}
	kindOK := false
	for _, k := range eoStampedFieldKinds[f.Key] {
		if f.Kind == k {
			kindOK = true
		}
	}
	if !kindOK {
		return false
	}
	return f.Provenance == "" || f.Provenance == models.EOProvenanceUser
}

func eoStampedFieldErrors(fields []models.EOFieldDef, stored, submitted map[string]any) map[string]string {
	errs := map[string]string{}
	for _, f := range fields {
		if !eoIsStampedField(f) {
			continue
		}
		v, has := submitted[f.Key]
		if !has || eoValuesEqual(v, stored[f.Key]) || (eoIsEmpty(v) && eoIsEmpty(stored[f.Key])) {
			continue
		}
		name := f.Label
		if name == "" {
			name = f.Key
		}
		errs[f.Key] = fmt.Sprintf("%s is filled in automatically", name)
	}
	return errs
}

func eoStampTransitionValues(fields []models.EOFieldDef, transition *models.WorkflowTransition, values map[string]any, actor *models.User, comment string) map[string]any {
	declared := make(map[string]bool, len(transition.FieldChanges))
	for _, fc := range transition.FieldChanges {
		declared[fc.FieldName] = true
	}
	out := make(map[string]any, len(values))
	for k, v := range values {
		out[k] = v
	}
	today := time.Now().In(eoDateRuleLocation).Format("2006-01-02")
	for _, f := range fields {
		if !declared[f.Key] || !eoIsStampedField(f) {
			continue
		}
		switch f.Kind {
		case models.EOKindUser, models.EOKindUserDate:
			if actor != nil {
				out[f.Key] = actor.ID.String()
			}
		case models.EOKindDate:
			out[f.Key] = today
		case models.EOKindLongText:
			out[f.Key] = strings.TrimSpace(comment)
		}
	}
	return out
}
