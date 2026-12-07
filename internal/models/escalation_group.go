package models

import (
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

// EscalationGroup defines a custom escalation notification group.

type EscalationGroup struct {
	ID   uuid.UUID `gorm:"type:uuid;default:gen_random_uuid();primaryKey" json:"id"`
	Name string    `gorm:"size:200;not null" json:"name"`

	// ClassificationID is kept for backward compatibility (nullable).
	// Prefer Classifications (many2many) for new groups.
	ClassificationID *uuid.UUID      `gorm:"type:uuid;index" json:"classification_id,omitempty"`
	Classification   *Classification `gorm:"foreignKey:ClassificationID" json:"classification,omitempty"`

	// Classifications supports multiple classifications per group.
	Classifications []Classification `gorm:"many2many:escalation_group_classifications;" json:"classifications,omitempty"`

	// RecordTypeIDs are the EO record types whose late records this group is also sent.
	RecordTypeIDs TextArray `gorm:"type:text[]" json:"record_type_ids"`

	// How often to send: hourly, every_6_hours, every_12_hours, daily, weekly, bi_weekly, monthly
	Frequency string `gorm:"size:20;not null;default:'daily'" json:"frequency"`

	// ScheduledTime is the HH:MM time at which the group fires (e.g. "09:00").
	// For sub-daily frequencies (hourly/every_6_hours/every_12_hours) only the minute is used.
	ScheduledTime string `gorm:"size:5;not null;default:'09:00'" json:"scheduled_time"`

	// Which channels to use: "sms", "email", or "both"
	Channel string `gorm:"size:20;not null;default:'both'" json:"channel"`

	// Optional notification template codes. When set, used instead of the default built-in message.
	EmailTemplateCode string `gorm:"size:100" json:"email_template_code"`
	SMSTemplateCode   string `gorm:"size:100" json:"sms_template_code"`

	// Language selects which side of a bilingual NotificationTemplate (EN/AR)
	// is rendered when EmailTemplateCode/SMSTemplateCode is set. It has no
	// effect on the built-in fallback message (templates.BuildSLABreachSMS/
	// BuildSLABreachEmail), which is always English.
	Language string `gorm:"size:5;not null;default:'en'" json:"language"`

	IsActive bool `gorm:"default:true" json:"is_active"`

	// Tracks when the last notification batch was sent (used for schedule enforcement)
	LastNotifiedAt *time.Time `json:"last_notified_at,omitempty"`

	// Targets defines who receives notifications (dept+role → resolved users minus exclusions).
	// If Targets is empty, falls back to legacy Users many2many.
	Targets []EscalationGroupTarget `gorm:"foreignKey:EscalationGroupID;constraint:OnDelete:CASCADE" json:"targets,omitempty"`

	// Users is retained for backward compatibility. Prefer Targets for new groups.
	Users []User `gorm:"many2many:escalation_group_users;" json:"users,omitempty"`

	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

func (e *EscalationGroup) BeforeCreate(_ *gorm.DB) error {
	if e.ID == uuid.Nil {
		e.ID = uuid.New()
	}
	return nil
}

//Request types ---

type CreateEscalationGroupRequest struct {
	Name string `json:"name" validate:"required,min=1,max=200"`
	// ClassificationIDs supports selecting multiple classifications.
	ClassificationIDs []string `json:"classification_ids" validate:"omitempty,dive,uuid"`
	// ClassificationID is kept for backward compatibility (single).
	ClassificationID  string `json:"classification_id" validate:"omitempty,uuid"`
	Frequency         string `json:"frequency" validate:"required,oneof=hourly every_6_hours every_12_hours daily weekly bi_weekly monthly"`
	ScheduledTime     string `json:"scheduled_time" validate:"required,datetime=15:04"`
	Channel           string `json:"channel" validate:"required,oneof=sms email both"`
	EmailTemplateCode string `json:"email_template_code"`
	SMSTemplateCode   string `json:"sms_template_code"`
	// Language selects EN/AR when a template code is set (default "en").
	Language string                         `json:"language" validate:"omitempty,oneof=en ar"`
	IsActive *bool                          `json:"is_active"`
	Targets  []EscalationGroupTargetRequest `json:"targets"`
	// Deprecated: use Targets instead
	UserIDs       []string `json:"user_ids" validate:"omitempty,dive,uuid"`
	RecordTypeIDs []string `json:"record_type_ids" validate:"omitempty,dive,uuid"`
}

type UpdateEscalationGroupRequest struct {
	Name *string `json:"name" validate:"omitempty,min=1,max=200"`
	// ClassificationIDs replaces all classifications when non-nil.
	ClassificationIDs []string `json:"classification_ids" validate:"omitempty,dive,uuid"`
	// ClassificationID is kept for backward compatibility (single).
	ClassificationID  *string `json:"classification_id" validate:"omitempty,uuid"`
	Frequency         *string `json:"frequency" validate:"omitempty,oneof=hourly every_6_hours every_12_hours daily weekly bi_weekly monthly"`
	ScheduledTime     *string `json:"scheduled_time" validate:"omitempty,datetime=15:04"`
	Channel           *string `json:"channel" validate:"omitempty,oneof=sms email both"`
	EmailTemplateCode *string `json:"email_template_code"`
	SMSTemplateCode   *string `json:"sms_template_code"`
	// Language selects EN/AR when a template code is set.
	Language *string                        `json:"language" validate:"omitempty,oneof=en ar"`
	IsActive *bool                          `json:"is_active"`
	Targets  []EscalationGroupTargetRequest `json:"targets"` // nil = no change; non-nil = full replacement
	// Deprecated: use Targets instead
	UserIDs []string `json:"user_ids" validate:"omitempty,dive,uuid"`
	// nil = no change; non-nil = full replacement
	RecordTypeIDs []string `json:"record_type_ids" validate:"omitempty,dive,uuid"`
}

// Response type ---

type EscalationGroupResponse struct {
	ID                uuid.UUID                       `json:"id"`
	Name              string                          `json:"name"`
	ClassificationID  *uuid.UUID                      `json:"classification_id,omitempty"`
	Classification    *ClassificationResponse         `json:"classification,omitempty"`
	Classifications   []ClassificationResponse        `json:"classifications"`
	RecordTypeIDs     []string                        `json:"record_type_ids"`
	Frequency         string                          `json:"frequency"`
	ScheduledTime     string                          `json:"scheduled_time"`
	Channel           string                          `json:"channel"`
	EmailTemplateCode string                          `json:"email_template_code"`
	SMSTemplateCode   string                          `json:"sms_template_code"`
	Language          string                          `json:"language"`
	IsActive          bool                            `json:"is_active"`
	LastNotifiedAt    *time.Time                      `json:"last_notified_at,omitempty"`
	Targets           []EscalationGroupTargetResponse `json:"targets"`
	Users             []UserResponse                  `json:"users"` // legacy
	CreatedAt         time.Time                       `json:"created_at"`
	UpdatedAt         time.Time                       `json:"updated_at"`
}

func ToEscalationGroupResponse(g *EscalationGroup) EscalationGroupResponse {
	resp := EscalationGroupResponse{
		ID:                g.ID,
		Name:              g.Name,
		ClassificationID:  g.ClassificationID,
		Frequency:         g.Frequency,
		ScheduledTime:     g.ScheduledTime,
		Channel:           g.Channel,
		EmailTemplateCode: g.EmailTemplateCode,
		SMSTemplateCode:   g.SMSTemplateCode,
		Language:          g.Language,
		IsActive:          g.IsActive,
		LastNotifiedAt:    g.LastNotifiedAt,
		Classifications:   []ClassificationResponse{},
		RecordTypeIDs:     []string{},
		Targets:           []EscalationGroupTargetResponse{},
		Users:             []UserResponse{},
		CreatedAt:         g.CreatedAt,
		UpdatedAt:         g.UpdatedAt,
	}
	if g.Classification != nil {
		r := ToClassificationResponse(g.Classification)
		resp.Classification = &r
	}
	for _, c := range g.Classifications {
		resp.Classifications = append(resp.Classifications, ToClassificationResponse(&c))
	}
	resp.RecordTypeIDs = append(resp.RecordTypeIDs, g.RecordTypeIDs...)
	for _, t := range g.Targets {
		tr := EscalationGroupTargetResponse{
			ID:              t.ID,
			DepartmentID:    t.DepartmentID,
			RoleID:          t.RoleID,
			ExcludedUserIDs: []string(t.ExcludedUserIDs),
		}
		if tr.ExcludedUserIDs == nil {
			tr.ExcludedUserIDs = []string{}
		}
		if t.Department != nil {
			d := ToDepartmentResponse(t.Department)
			tr.Department = &d
		}
		if t.Role != nil {
			r := ToRoleResponse(t.Role)
			tr.Role = &r
		}
		resp.Targets = append(resp.Targets, tr)
	}
	for _, u := range g.Users {
		resp.Users = append(resp.Users, ToUserResponse(&u))
	}
	return resp
}
