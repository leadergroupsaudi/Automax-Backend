package services

import (
	"fmt"

	"github.com/automax/backend/internal/models"
)

var eoNotOnCreateFields = map[string][]string{
	"eo_task": {"completion_rate"},
}

func eoNotOnCreateErrors(typeKey string, fields []models.EOFieldDef, submitted map[string]any) map[string]string {
	errs := map[string]string{}
	for _, key := range eoNotOnCreateFields[typeKey] {
		v, has := submitted[key]
		if !has || eoIsEmpty(v) {
			continue
		}
		name := key
		for _, f := range fields {
			if f.Key == key && f.Label != "" {
				name = f.Label
			}
		}
		errs[key] = fmt.Sprintf("%s is updated while the work is in progress, not when it is created", name)
	}
	return errs
}
