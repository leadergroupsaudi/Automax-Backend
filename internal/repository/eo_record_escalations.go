package repository

import (
	"context"
	"fmt"

	"github.com/automax/backend/internal/models"
)

// EscalationNotices are the late alerts people got for a record, oldest first. One that a
// person deleted from their own bell is still returned.
func (r *eoRecordRepository) EscalationNotices(ctx context.Context, rec *models.EORecord) ([]models.NotificationLog, error) {
	var rows []models.NotificationLog
	if err := r.db.WithContext(ctx).Unscoped().
		Where("direction = ? AND subject LIKE ?", models.DirectionInbound, "Escalation level %").
		// older alerts have no link to the record, only its reference in the subject
		Where("meta->>'id' = ? OR (meta IS NULL AND created_at >= ? AND strpos(subject, ?) > 0)",
			rec.ID.String(), rec.CreatedAt, " "+rec.Reference+" is ").
		Order("created_at ASC, id ASC").
		Find(&rows).Error; err != nil {
		return nil, fmt.Errorf("read escalations of eo record %s: %w", rec.ID, err)
	}
	return rows, nil
}
