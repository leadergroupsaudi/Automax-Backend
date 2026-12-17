package models

import (
	"time"

	"github.com/google/uuid"
	"gorm.io/datatypes"
	"gorm.io/gorm"
)

// IncidentDraft is a Create Incident form saved for later. It is not an incident and never
// shows in incident lists. Only the owner can see it; rows are hard-deleted.
type IncidentDraft struct {
	ID          uuid.UUID `gorm:"type:uuid;primary_key" json:"id"`
	DraftNumber string    `gorm:"size:20;uniqueIndex;not null" json:"draft_number"`
	RecordType  string    `gorm:"size:20;not null;default:'incident';index" json:"record_type"`

	// Data is the Create Incident body; only format and length rules apply on save.
	Data datatypes.JSON `gorm:"type:jsonb;not null;default:'{}'" json:"data"`

	// Copied from Data on save for listing and search.
	ClassificationID *uuid.UUID      `gorm:"type:uuid;index" json:"classification_id"`
	Classification   *Classification `gorm:"foreignKey:ClassificationID" json:"classification,omitempty"`
	LocationID       *uuid.UUID      `gorm:"type:uuid" json:"location_id"`
	Location         *Location       `gorm:"foreignKey:LocationID" json:"location,omitempty"`
	CallerName       string          `gorm:"size:200" json:"caller_name"`
	CallerPhone      string          `gorm:"size:20" json:"caller_phone"`

	// Completion is computed by the form; publish still runs the full checks.
	FilledFields   int            `gorm:"not null;default:0" json:"filled_fields"`
	RequiredFields int            `gorm:"not null;default:0" json:"required_fields"`
	MissingFields  datatypes.JSON `gorm:"type:jsonb" json:"missing_fields"` // JSON array of field labels

	CreatedBy uuid.UUID `gorm:"type:uuid;not null;index:idx_incident_drafts_owner_updated,priority:1" json:"created_by"`
	// Version is the optimistic-lock counter; a stale save gets 409.
	Version int `gorm:"not null;default:1" json:"version"`

	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `gorm:"index;index:idx_incident_drafts_owner_updated,priority:2,sort:desc" json:"updated_at"`
}

func (d *IncidentDraft) BeforeCreate(tx *gorm.DB) error {
	if d.ID == uuid.Nil {
		d.ID = uuid.New()
	}
	return nil
}

// IncidentDraftCompletion is the "x of y required fields" the form reports on save.
type IncidentDraftCompletion struct {
	Filled   int      `json:"filled" validate:"min=0,max=500"`
	Required int      `json:"required" validate:"min=0,max=500,gtefield=Filled"`
	Missing  []string `json:"missing" validate:"omitempty,max=100,dive,max=200"`
}

// IncidentDraftSaveRequest is the body of create and update (a full replace).
type IncidentDraftSaveRequest struct {
	// Data is the Create Incident body. Required rules are skipped; formats still apply.
	Data       IncidentCreateRequest    `json:"data"`
	Completion *IncidentDraftCompletion `json:"completion"`
	// Version is required on update and must match the stored version.
	Version int `json:"version" validate:"omitempty,min=0"`
	// ClientRequestID makes the first save idempotent against double submits.
	ClientRequestID string `json:"client_request_id" validate:"omitempty,max=100"`
}

// IncidentDraftFilter filters the owner's draft list.
type IncidentDraftFilter struct {
	Search           string `query:"search" json:"search" validate:"omitempty,max=100"`
	ClassificationID string `query:"classification_id" json:"classification_id" validate:"omitempty,uuid"`
	// Sort: "updated_desc" (default, newest first) or "updated_asc".
	Sort  string `query:"sort" json:"sort" validate:"omitempty,oneof=updated_desc updated_asc"`
	Page  int    `query:"page" json:"page" validate:"omitempty,min=1"`
	Limit int    `query:"limit" json:"limit" validate:"omitempty,min=1,max=100"`
}

// IncidentDraftCompletionResponse is the completion shown on the list and the form.
type IncidentDraftCompletionResponse struct {
	Filled   int      `json:"filled"`
	Required int      `json:"required"`
	Missing  []string `json:"missing"`
}

// IncidentDraftResponse is one draft, with the form data to refill the Create form.
type IncidentDraftResponse struct {
	ID           uuid.UUID                         `json:"id"`
	DraftNumber  string                            `json:"draft_number"`
	RecordType   string                            `json:"record_type"`
	Version      int                               `json:"version"`
	Data         IncidentCreateRequest             `json:"data"`
	Completion   IncidentDraftCompletionResponse   `json:"completion"`
	Attachments  []IncidentDraftAttachmentResponse `json:"attachments"`
	CreatedAt    time.Time                         `json:"created_at"`
	UpdatedAt    time.Time                         `json:"updated_at"`
	ExpiresAt    *time.Time                        `json:"expires_at"`
	DaysToExpiry *int                              `json:"days_to_expiry"` // set only inside the warning window
}

// IncidentDraftListItem is one row of My Drafts.
type IncidentDraftListItem struct {
	ID                   uuid.UUID                       `json:"id"`
	DraftNumber          string                          `json:"draft_number"`
	RecordType           string                          `json:"record_type"`
	ClassificationID     *uuid.UUID                      `json:"classification_id"`
	ClassificationName   string                          `json:"classification_name"`
	ClassificationNameAr string                          `json:"classification_name_ar"`
	LocationID           *uuid.UUID                      `json:"location_id"`
	LocationName         string                          `json:"location_name"`
	LocationNameAr       string                          `json:"location_name_ar"`
	CallerName           string                          `json:"caller_name"`
	CallerPhone          string                          `json:"caller_phone"` // masked
	Completion           IncidentDraftCompletionResponse `json:"completion"`
	Version              int                             `json:"version"`
	CreatedAt            time.Time                       `json:"created_at"`
	UpdatedAt            time.Time                       `json:"updated_at"`
	ExpiresAt            *time.Time                      `json:"expires_at"`
	DaysToExpiry         *int                            `json:"days_to_expiry"`
}

// IncidentDraftSettings are the admin-editable draft settings, with env defaults.
type IncidentDraftSettings struct {
	// TTLDays: a draft not saved for this many days is deleted. 0 disables expiry.
	TTLDays int `json:"ttl_days"`
	// ExpiryWarnDays: "Expires in X days" shows within this many days of expiry.
	ExpiryWarnDays  int `json:"expiry_warn_days"`
	AutoSaveSeconds int `json:"autosave_seconds"`
}

// IncidentDraftAttachment is a file uploaded to a draft. It is separate from
// IncidentAttachment, which needs an incident. On publish each row becomes an incident
// attachment pointing at the same stored object; on delete or expiry the row and the
// object go. Rows are hard-deleted.
type IncidentDraftAttachment struct {
	ID      uuid.UUID `gorm:"type:uuid;primary_key" json:"id"`
	DraftID uuid.UUID `gorm:"type:uuid;index;not null" json:"draft_id"` // no FK: cleaned up by the draft repository

	FileName string `gorm:"size:255;not null" json:"file_name"`
	FileSize int64  `json:"file_size"`
	MimeType string `gorm:"size:100" json:"mime_type"`
	FilePath string `gorm:"size:500;not null" json:"-"` // storage object key

	UploadedByID uuid.UUID `gorm:"type:uuid;not null" json:"uploaded_by_id"`
	CreatedAt    time.Time `json:"created_at"`
}

func (a *IncidentDraftAttachment) BeforeCreate(tx *gorm.DB) error {
	if a.ID == uuid.Nil {
		a.ID = uuid.New()
	}
	return nil
}

// IncidentDraftAttachmentResponse is the API shape; URL is the owner-only download route.
type IncidentDraftAttachmentResponse struct {
	ID        uuid.UUID `json:"id"`
	DraftID   uuid.UUID `json:"draft_id"`
	FileName  string    `json:"file_name"`
	FileSize  int64     `json:"file_size"`
	MimeType  string    `json:"mime_type"`
	URL       string    `json:"url"`
	CreatedAt time.Time `json:"created_at"`
}
