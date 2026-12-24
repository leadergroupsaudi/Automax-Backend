package models

import (
	"time"

	"github.com/google/uuid"
)

// EORecordEscalationEntry is one person who got one escalation of a record.
type EORecordEscalationEntry struct {
	ID            uuid.UUID  `json:"id"`
	EscalatedAt   time.Time  `json:"escalated_at"`
	DueDate       string     `json:"due_date"`
	DaysLate      int        `json:"days_late"`
	FromLevel     *int       `json:"from_level"`
	ToLevel       int        `json:"to_level"`
	RecipientID   *uuid.UUID `json:"recipient_id"`
	RecipientName string     `json:"recipient_name"`
	Channel       string     `json:"channel"`
	Status        string     `json:"status"`
}
