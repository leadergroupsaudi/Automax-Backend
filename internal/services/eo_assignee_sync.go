package services

import (
	"github.com/automax/backend/internal/models"
	"github.com/google/uuid"
)

var eoAssigneeSourceKeys = map[string][]string{
	"eo_assignment": {"assignment_owner", "supporting_user"},
	"eo_task":       {"owner"},
}

func eoSyncAssignee(typeKey string, before map[string]any, rec *models.EORecord) {
	keys, ok := eoAssigneeSourceKeys[typeKey]
	if !ok || rec == nil {
		return
	}
	values := eoDecodeValues(rec.Values)
	var owner, was *uuid.UUID
	for _, key := range keys {
		if owner = eoNoticeID(values[key]); owner != nil {
			break
		}
	}
	if owner == nil {
		return
	}
	for _, key := range keys {
		if was = eoNoticeID(before[key]); was != nil {
			break
		}
	}
	changed := before == nil || !eoNoticeSameID(was, owner)
	if changed || rec.AssignedUserID == nil {
		id := *owner
		rec.AssignedUserID = &id
	}
}
