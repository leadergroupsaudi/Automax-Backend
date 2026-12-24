package services

import (
	"testing"

	"github.com/automax/backend/internal/config"
)

func TestAlarmAuditMessage(t *testing.T) {
	outcome, message := AlarmAuditMessage([]StationAlarmResult{
		{StationName: "Station 9", Status: StationAlarmSent},
	})
	if outcome != "sent" || message != "Siren sent to 1 fire station: Station 9" {
		t.Fatalf("one station: %s %s", outcome, message)
	}

	outcome, message = AlarmAuditMessage([]StationAlarmResult{
		{StationName: "Station 9", Status: StationAlarmSent},
		{StationName: "Station 12", Status: StationAlarmSent},
	})
	if outcome != "sent" || message != "Siren sent to 2 fire stations: Station 9, Station 12" {
		t.Fatalf("several stations: %s %s", outcome, message)
	}

	outcome, message = AlarmAuditMessage([]StationAlarmResult{
		{StationName: "Station 9", Status: StationAlarmFailed, Error: "Fire station has no radio id configured"},
	})
	if outcome != "not_sent" || message != "Siren not sent: Station 9: Fire station has no radio id configured" {
		t.Fatalf("not sent: %s %s", outcome, message)
	}

	outcome, message = AlarmAuditMessage([]StationAlarmResult{
		{StationName: "Station 9", Status: StationAlarmSent},
		{StationName: "Station 12", Status: StationAlarmFailed, Error: "no Tetra id"},
	})
	if outcome != "partial" || message != "Siren sent to Station 9. Not sent to Station 12: no Tetra id" {
		t.Fatalf("partial: %s %s", outcome, message)
	}
}

func TestValidateDeviceSettings(t *testing.T) {
	row := settingsFromConfig(config.ZetronConfig{
		ACSAddr:        "127.0.0.1:22025",
		Encoding:       "utf16le",
		Requester:      "automax",
		AlarmMode:      "status",
		AlarmLine:      "10",
		AlarmPriority:  "normal",
		AlarmStatus:    "40001",
		AlarmPage:      "STATION_ALERT",
		TimeoutSeconds: 15,
	})
	if err := validateDeviceSettings(*row); err != nil {
		t.Fatalf("seeded settings should be valid: %v", err)
	}
	row.Host = ""
	if err := validateDeviceSettings(*row); err == nil {
		t.Fatal("empty host should be rejected")
	}
}
