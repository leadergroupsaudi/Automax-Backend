package services

import (
	"github.com/automax/backend/internal/models"
)

var eoAssigneeSourceKeys = map[string]string{
	"eo_assignment": "assignment_owner",
	"eo_task":       "owner",
}

func eoSyncAssignee(typeKey string, before map[string]any, rec *models.EORecord) {
	key, ok := eoAssigneeSourceKeys[typeKey]
	if !ok || rec == nil {
		return
	}
	owner := eoNoticeID(eoDecodeValues(rec.Values)[key])
	if owner == nil {
		return
	}
	changed := before == nil || !eoNoticeSameID(eoNoticeID(before[key]), owner)
	if changed || rec.AssignedUserID == nil {
		id := *owner
		rec.AssignedUserID = &id
	}
}
