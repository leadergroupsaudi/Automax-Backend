package models

import (
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

const (
	EOCommentKindComment      = "comment"
	EOCommentKindChangeReason = "change_reason"
	EOCommentKindTransition   = "transition"
)

type EORecordComment struct {
	ID           uuid.UUID      `gorm:"type:uuid;primary_key" json:"id"`
	RecordID     uuid.UUID      `gorm:"type:uuid;not null" json:"record_id"`
	RecordTypeID uuid.UUID      `gorm:"type:uuid;not null" json:"record_type_id"`
	HistoryID    *uuid.UUID     `gorm:"type:uuid" json:"revision_id"`
	Kind         string         `gorm:"size:30;not null" json:"kind"`
	Body         string         `gorm:"type:text;not null" json:"body"`
	AuthorID     *uuid.UUID     `gorm:"type:uuid" json:"author_id"`
	CreatedAt    time.Time      `json:"created_at"`
	UpdatedAt    time.Time      `json:"updated_at"`
	DeletedAt    gorm.DeletedAt `gorm:"index" json:"-"`
}

func (EORecordComment) TableName() string { return "eo_record_comments" }

func (x *EORecordComment) BeforeCreate(tx *gorm.DB) error {
	if x.ID == uuid.Nil {
		x.ID = uuid.New()
	}
	return nil
}

type EORecordCommentEntry struct {
	ID              uuid.UUID  `json:"id"`
	RecordID        uuid.UUID  `json:"record_id"`
	RecordTypeID    uuid.UUID  `json:"record_type_id"`
	RecordReference string     `json:"record_reference,omitempty"`
	RevisionID      *uuid.UUID `json:"revision_id"`
	Kind            string     `json:"kind"`
	Body            string     `json:"body"`
	AuthorID        *uuid.UUID `json:"author_id"`
	AuthorName      string     `json:"author_name"`
	CreatedAt       time.Time  `json:"created_at"`
}

type EORecordCommentRequest struct {
	Body       string     `json:"body"`
	RevisionID *uuid.UUID `json:"revision_id"`
}

type EORevisionChange struct {
	Field   string `json:"field"`
	Label   string `json:"label"`
	LabelAr string `json:"label_ar"`
	Kind    string `json:"kind"`
	Old     any    `json:"old"`
	New     any    `json:"new"`
}

type EORecordRevision struct {
	ID              uuid.UUID              `json:"id"`
	RevisionNumber  int                    `json:"revision_number"`
	Action          string                 `json:"action"`
	TransitionID    *uuid.UUID             `json:"transition_id"`
	FromStateID     *uuid.UUID             `json:"from_state_id"`
	FromStateName   string                 `json:"from_state_name"`
	FromStateNameAr string                 `json:"from_state_name_ar"`
	ToStateID       *uuid.UUID             `json:"to_state_id"`
	ToStateName     string                 `json:"to_state_name"`
	ToStateNameAr   string                 `json:"to_state_name_ar"`
	PerformedByID   *uuid.UUID             `json:"performed_by_id"`
	PerformedByName string                 `json:"performed_by_name"`
	IsSystemAction  bool                   `json:"is_system_action"`
	Comment         string                 `json:"comment"`
	CreatedAt       time.Time              `json:"created_at"`
	Changes         []EORevisionChange     `json:"changes"`
	Comments        []EORecordCommentEntry `json:"comments"`
}
