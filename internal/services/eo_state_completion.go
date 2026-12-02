package services

import (
	"github.com/automax/backend/internal/models"
)

var eoStateCompletion = map[string]map[string]float64{
	"eo_task": {"open": 0, "in_progress": 50, "closed": 100},
}

func eoStampStateCompletion(typeKey, stateCode string, fields []models.EOFieldDef, rec *models.EORecord) {
	rates, ok := eoStateCompletion[typeKey]
	if !ok || rec == nil {
		return
	}
	rate, ok := rates[stateCode]
	if !ok {
		return
	}
	for _, f := range fields {
		if f.Key == "completion_rate" {
			eoApplyValues(rec, map[string]any{"completion_rate": rate})
			return
		}
	}
}
