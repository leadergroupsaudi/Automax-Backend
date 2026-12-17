package services

import (
	"fmt"
	"strings"
	"time"

	"github.com/automax/backend/internal/models"
)

// StationAlarmPayload is the incident information sent with a fire-station
// alarm. It leaves out personal data other than the caller's name and phone
// (no national id, nationality or e-mail).
type StationAlarmPayload struct {
	IncidentID     string               `json:"incident_id"`
	IncidentNumber string               `json:"incident_number"`
	Title          string               `json:"title"`
	Description    string               `json:"description,omitempty"`
	Classification string               `json:"classification,omitempty"`
	Priority       string               `json:"priority,omitempty"`
	Location       StationAlarmLocation `json:"location"`
	Caller         *StationAlarmCaller  `json:"caller,omitempty"`
	CreatedAt      time.Time            `json:"created_at"`
	Department     string               `json:"department,omitempty"`
	Stations       []string             `json:"stations"`
	AlarmedBy      string               `json:"alarmed_by,omitempty"`
	// ShortText is the payload squeezed into one radio text message.
	ShortText string `json:"short_text"`
}

type StationAlarmLocation struct {
	Name      string   `json:"name,omitempty"`
	Address   string   `json:"address,omitempty"`
	Latitude  *float64 `json:"latitude,omitempty"`
	Longitude *float64 `json:"longitude,omitempty"`
}

type StationAlarmCaller struct {
	Name  string `json:"name,omitempty"`
	Phone string `json:"phone,omitempty"`
}

// StationAlarmShortTextMax is the usual limit of one radio text message.
const StationAlarmShortTextMax = 160

// BuildStationAlarmPayload builds the alarm payload from an incident loaded
// with its relations (Classification, Location, Department, LookupValues.Category).
func BuildStationAlarmPayload(inc *models.Incident, stationNames []string, alarmedBy string) StationAlarmPayload {
	p := StationAlarmPayload{
		IncidentID:     inc.ID.String(),
		IncidentNumber: inc.IncidentNumber,
		Title:          strings.TrimSpace(inc.Title),
		Description:    strings.TrimSpace(inc.Description),
		Priority:       incidentPriority(inc),
		CreatedAt:      inc.CreatedAt,
		Stations:       stationNames,
		AlarmedBy:      alarmedBy,
		Location: StationAlarmLocation{
			Address:   joinNonEmpty(", ", inc.Address, inc.City),
			Latitude:  inc.Latitude,
			Longitude: inc.Longitude,
		},
	}
	if p.Stations == nil {
		p.Stations = []string{}
	}
	if inc.Classification != nil {
		p.Classification = strings.TrimSpace(inc.Classification.Name)
	}
	if inc.Location != nil {
		p.Location.Name = strings.TrimSpace(inc.Location.Name)
	}
	if inc.Department != nil {
		p.Department = strings.TrimSpace(inc.Department.Name)
	}
	phone := strings.TrimSpace(inc.ReporterPhone)
	if phone == "" {
		phone = strings.TrimSpace(inc.CallerNumber)
	}
	if name := strings.TrimSpace(inc.ReporterName); name != "" || phone != "" {
		p.Caller = &StationAlarmCaller{Name: name, Phone: phone}
	}
	p.ShortText = stationAlarmShortText(p)
	return p
}

// incidentPriority returns the incident's priority or severity lookup value.
// Priority is a configurable lookup in Automax, not a fixed field.
func incidentPriority(inc *models.Incident) string {
	for _, want := range []string{"priority", "severity"} {
		for _, lv := range inc.LookupValues {
			if lv.Category == nil {
				continue
			}
			if strings.Contains(strings.ToLower(lv.Category.Code), want) || strings.Contains(strings.ToLower(lv.Category.Name), want) {
				return strings.TrimSpace(lv.Name)
			}
		}
	}
	return ""
}

// stationAlarmShortText joins the most important fields with " | " and cuts
// the result to StationAlarmShortTextMax characters. Fields are dropped from
// the end (least important first) before the text is truncated.
func stationAlarmShortText(p StationAlarmPayload) string {
	parts := []string{p.IncidentNumber, strings.ToUpper(p.Priority), p.Classification}
	parts = append(parts, firstNonEmpty(p.Location.Address, p.Location.Name))
	if p.Location.Latitude != nil && p.Location.Longitude != nil {
		parts = append(parts, fmt.Sprintf("%.5f,%.5f", *p.Location.Latitude, *p.Location.Longitude))
	}
	if p.Caller != nil {
		parts = append(parts, p.Caller.Phone)
	}
	var kept []string
	for _, s := range parts {
		if s = strings.TrimSpace(s); s != "" {
			kept = append(kept, s)
		}
	}
	text := strings.Join(kept, " | ")
	for len([]rune(text)) > StationAlarmShortTextMax && len(kept) > 1 {
		kept = kept[:len(kept)-1]
		text = strings.Join(kept, " | ")
	}
	if r := []rune(text); len(r) > StationAlarmShortTextMax {
		text = string(r[:StationAlarmShortTextMax])
	}
	return text
}

func joinNonEmpty(sep string, values ...string) string {
	var out []string
	for _, v := range values {
		if v = strings.TrimSpace(v); v != "" {
			out = append(out, v)
		}
	}
	return strings.Join(out, sep)
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if v = strings.TrimSpace(v); v != "" {
			return v
		}
	}
	return ""
}
