package services

import (
	"strings"
	"testing"
	"time"

	"github.com/automax/backend/internal/models"
	"github.com/google/uuid"
)

func alarmTestIncident() *models.Incident {
	lat, lng := 26.4207, 50.0888
	return &models.Incident{
		ID:             uuid.New(),
		IncidentNumber: "INC-2026-001234",
		Title:          "Fire in residential building",
		Description:    "Smoke from 3rd floor",
		Classification: &models.Classification{Name: "Building fire"},
		Location:       &models.Location{Name: "Al-Aqrabiyah"},
		Department:     &models.Department{Name: "Civil Defense"},
		Latitude:       &lat,
		Longitude:      &lng,
		Address:        "King Fahd Rd",
		City:           "Al-Khobar",
		ReporterName:   "Ahmed",
		ReporterPhone:  "0551234567",
		CreatedAt:      time.Date(2026, 12, 1, 13, 1, 37, 0, time.UTC),
		LookupValues: []models.LookupValue{
			{Name: "Residential", Category: &models.LookupCategory{Code: "building_type", Name: "Building type"}},
			{Name: "High", Category: &models.LookupCategory{Code: "PRIORITY", Name: "Priority"}},
		},
	}
}

func TestBuildStationAlarmPayload(t *testing.T) {
	p := BuildStationAlarmPayload(alarmTestIncident(), []string{"Khobar-1"}, "dispatcher1")
	if p.Priority != "High" || p.Classification != "Building fire" || p.Location.Name != "Al-Aqrabiyah" ||
		p.Location.Address != "King Fahd Rd, Al-Khobar" || p.Department != "Civil Defense" || p.AlarmedBy != "dispatcher1" {
		t.Errorf("payload = %+v", p)
	}
	if p.Caller == nil || p.Caller.Phone != "0551234567" {
		t.Errorf("caller = %+v", p.Caller)
	}
	want := "INC-2026-001234 | HIGH | Building fire | King Fahd Rd, Al-Khobar | 26.42070,50.08880 | 0551234567"
	if p.ShortText != want {
		t.Errorf("short text\n got %q\nwant %q", p.ShortText, want)
	}
}

func TestStationAlarmShortTextDropsFieldsToFit(t *testing.T) {
	inc := alarmTestIncident()
	inc.Address = strings.Repeat("Very long street name ", 10)
	p := BuildStationAlarmPayload(inc, nil, "")
	if n := len([]rune(p.ShortText)); n > StationAlarmShortTextMax {
		t.Fatalf("short text has %d characters", n)
	}
	if !strings.HasPrefix(p.ShortText, "INC-2026-001234 | HIGH | Building fire") {
		t.Errorf("short text lost the important fields: %q", p.ShortText)
	}
	if p.Stations == nil {
		t.Error("stations must be an empty list, not null")
	}
}

func TestStationAlarmPayloadWithoutOptionalData(t *testing.T) {
	p := BuildStationAlarmPayload(&models.Incident{IncidentNumber: "INC-1", Title: "Fire", CallerNumber: "0500000000"}, nil, "")
	if p.Priority != "" || p.Classification != "" || p.Caller == nil || p.Caller.Phone != "0500000000" {
		t.Errorf("payload = %+v", p)
	}
	if p.ShortText != "INC-1 | 0500000000" {
		t.Errorf("short text = %q", p.ShortText)
	}
}
