package models

import (
	"time"

	"github.com/google/uuid"
)

// ZetronDeviceSettings is the single saved Zetron console configuration.
// ZETRON_ENABLED stays in the environment. These fields are what the admin
// Device settings page edits while that flag is true.
type ZetronDeviceSettings struct {
	ID              uuid.UUID `gorm:"type:uuid;primaryKey" json:"id"`
	Host            string    `gorm:"size:255;not null;default:''" json:"host"`
	Port            int       `gorm:"not null;default:22025" json:"port"`
	Encoding        string    `gorm:"size:20;not null;default:'utf16le'" json:"encoding"`
	Requester       string    `gorm:"size:80;not null;default:'automax'" json:"requester"`
	ConsoleUser     string    `gorm:"size:120;not null;default:''" json:"console_user"`
	ConsolePassword string    `gorm:"size:255;not null;default:''" json:"-"`
	ConsoleProfile  string    `gorm:"size:120;not null;default:''" json:"console_profile"`
	AlarmMode       string    `gorm:"size:20;not null;default:'status'" json:"alarm_mode"`
	AlarmLine       string    `gorm:"size:40;not null;default:''" json:"alarm_line"`
	AlarmPriority   string    `gorm:"size:20;not null;default:'normal'" json:"alarm_priority"`
	AlarmStatus     string    `gorm:"size:40;not null;default:'40001'" json:"alarm_status"`
	AlarmPage       string    `gorm:"size:120;not null;default:'STATION_ALERT'" json:"alarm_page"`
	TimeoutSeconds  int       `gorm:"not null;default:15" json:"timeout_seconds"`
	UpdatedAt       time.Time `json:"updated_at"`
}

func (ZetronDeviceSettings) TableName() string { return "zetron_device_settings" }

// ZetronAlarmLog is one siren attempt: which stations were sent, and why any were not.
type ZetronAlarmLog struct {
	ID          uuid.UUID  `gorm:"type:uuid;primaryKey" json:"id"`
	IncidentID  *uuid.UUID `gorm:"type:uuid;index" json:"incident_id"`
	Outcome     string     `gorm:"size:20;not null;index" json:"outcome"` // sent | partial | not_sent
	Message     string     `gorm:"size:1000;not null" json:"message"`
	Stations    string     `gorm:"type:text;not null;default:'[]'" json:"-"`
	PerformedBy *uuid.UUID `gorm:"type:uuid" json:"performed_by"`
	CreatedAt   time.Time  `gorm:"index" json:"created_at"`
}

func (ZetronAlarmLog) TableName() string { return "zetron_alarm_logs" }

// ZetronAlarmLogStation is one station on an audit row.
type ZetronAlarmLogStation struct {
	StationID   string `json:"station_id"`
	StationName string `json:"station_name"`
	RadioID     string `json:"radio_id"`
	Status      string `json:"status"`
	Reason      string `json:"reason,omitempty"`
}

// ZetronDeviceSettingsResponse is what the admin configuration page reads.
// The console password is never returned.
type ZetronDeviceSettingsResponse struct {
	Enabled            bool   `json:"enabled"`
	Host               string `json:"host"`
	Port               int    `json:"port"`
	Encoding           string `json:"encoding"`
	Requester          string `json:"requester"`
	ConsoleUser        string `json:"console_user"`
	ConsolePasswordSet bool   `json:"console_password_set"`
	ConsoleProfile     string `json:"console_profile"`
	AlarmMode          string `json:"alarm_mode"`
	AlarmLine          string `json:"alarm_line"`
	AlarmPriority      string `json:"alarm_priority"`
	AlarmStatus        string `json:"alarm_status"`
	AlarmPage          string `json:"alarm_page"`
	TimeoutSeconds     int    `json:"timeout_seconds"`
}

// ZetronDeviceSettingsUpdate is the admin save body.
// An empty console_password keeps the password already stored.
type ZetronDeviceSettingsUpdate struct {
	Host            string `json:"host"`
	Port            int    `json:"port"`
	Encoding        string `json:"encoding"`
	Requester       string `json:"requester"`
	ConsoleUser     string `json:"console_user"`
	ConsolePassword string `json:"console_password"`
	ConsoleProfile  string `json:"console_profile"`
	AlarmMode       string `json:"alarm_mode"`
	AlarmLine       string `json:"alarm_line"`
	AlarmPriority   string `json:"alarm_priority"`
	AlarmStatus     string `json:"alarm_status"`
	AlarmPage       string `json:"alarm_page"`
	TimeoutSeconds  int    `json:"timeout_seconds"`
}

// ZetronAlarmLogResponse is one audit row for the admin audit page.
type ZetronAlarmLogResponse struct {
	ID         uuid.UUID               `json:"id"`
	IncidentID *uuid.UUID              `json:"incident_id"`
	Outcome    string                  `json:"outcome"`
	Message    string                  `json:"message"`
	Stations   []ZetronAlarmLogStation `json:"stations"`
	CreatedAt  time.Time               `json:"created_at"`
}
