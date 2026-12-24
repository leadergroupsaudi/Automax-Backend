package handlers

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/automax/backend/internal/models"
	"github.com/automax/backend/internal/repository"
	"github.com/automax/backend/internal/services"
	"github.com/automax/backend/pkg/constants"
	"github.com/automax/backend/pkg/utils"
	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"
)

// maxAlarmStations bounds the Zetron part of one alarm request (each station
// is a few console commands, sent one after another, within
// stationAlarmTimeout). It applies to "all" too: stations past the limit are
// reported as failed so the dispatcher can alert them in another request.
// A var so tests can lower it.
var maxAlarmStations = 50

// stationAlarmTimeout bounds the whole Zetron part of one request. It is not
// tied to the HTTP request: an alarm in progress finishes even if the
// browser goes away.
const stationAlarmTimeout = 2 * time.Minute

// ErrServicePointNotFound means Registry has no fire station with that id.
var ErrServicePointNotFound = errors.New("fire station not found")

// ServicePointInfo is the part of Registry's service point (fire station)
// that the alarm uses. RadioID is the station's radio channel id.
type ServicePointInfo struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	AltName  string `json:"alt_name"`
	RadioID  string `json:"radio_id"`
	IsActive *bool  `json:"is_active"`
}

// FetchServicePoint asks Registry for one fire station.
func (h *DispatchProxy) FetchServicePoint(ctx context.Context, id string) (*ServicePointInfo, error) {
	var out struct {
		Data ServicePointInfo `json:"data"`
	}
	status, err := h.getJSON(ctx, "/dispatch/service-points/"+url.PathEscape(id), &out)
	if status == http.StatusNotFound {
		return nil, ErrServicePointNotFound
	}
	if err != nil {
		return nil, err
	}
	return &out.Data, nil
}

// ListServicePoints asks Registry for every fire station, page by page.
func (h *DispatchProxy) ListServicePoints(ctx context.Context) ([]ServicePointInfo, error) {
	var all []ServicePointInfo
	for page := 1; page <= 100; page++ {
		var out struct {
			Data       []ServicePointInfo `json:"data"`
			TotalPages int                `json:"total_pages"`
		}
		if _, err := h.getJSON(ctx, fmt.Sprintf("/dispatch/service-points?page=%d&limit=100", page), &out); err != nil {
			return nil, err
		}
		all = append(all, out.Data...)
		if len(out.Data) == 0 || page >= out.TotalPages {
			break
		}
	}
	return all, nil
}

func (h *DispatchProxy) getJSON(ctx context.Context, path string, out any) (int, error) {
	if h == nil || h.base == "" {
		return 0, fmt.Errorf("dispatch service is not configured")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, h.base+path, nil)
	if err != nil {
		return 0, err
	}
	req.Header.Set(fiber.HeaderAccept, fiber.MIMEApplicationJSON)
	resp, err := h.client.Do(req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return resp.StatusCode, err
	}
	if resp.StatusCode != http.StatusOK {
		return resp.StatusCode, fmt.Errorf("dispatch returned status %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}
	return resp.StatusCode, json.Unmarshal(body, out)
}

// stationAlarmRequest is the body of POST /dispatch/fire-station-alerts.
// incident_id is optional: with it the alarm is recorded on the incident's
// history (the caller needs incidents:view).
type stationAlarmRequest struct {
	ServicePointIDs []string `json:"service_point_ids"`
	All             bool     `json:"all"`
	IncidentID      string   `json:"incident_id"`
}

// ZetronAlarmReport is added to the response under "zetron".
type ZetronAlarmReport struct {
	AllSent bool                          `json:"all_sent"`
	Sent    int                           `json:"sent"`
	Failed  int                           `json:"failed"`
	Results []services.StationAlarmResult `json:"results"`
}

// canViewIncidents reports whether the caller (set by RequirePermission) may
// view incidents. dispatch:create alone must not open incident data.
func canViewIncidents(c *fiber.Ctx) bool {
	user, ok := c.Locals(constants.ContextKeys.User).(*models.User)
	return ok && user != nil && (user.IsSuperAdmin || user.HasPermission("incidents:view"))
}

// zetronAuditRecorder stores one audit row after a siren attempt.
type zetronAuditRecorder interface {
	RecordAlarm(ctx context.Context, incidentID, performedBy uuid.UUID, results []services.StationAlarmResult)
}

// UseZetronAudit records each siren attempt for the admin audit page.
func (h *DispatchProxy) UseZetronAudit(audit zetronAuditRecorder) {
	if h == nil {
		return
	}
	h.zetronAudit = audit
}

// ForwardFireStationAlerts handles POST /dispatch/fire-station-alerts. It
// forwards the call to Registry exactly as before and, when the Zetron alarm
// is enabled, also alerts the stations through Zetron, whatever Registry
// answered: a Registry outage must not stop the siren. The Zetron results
// are added to Registry's JSON response under "zetron".
func (h *DispatchProxy) ForwardFireStationAlerts(alarm services.ZetronStationAlarm, incidents repository.IncidentRepository) fiber.Handler {
	return h.forwardStationAlarm(alarm, incidents, false)
}

// ForwardIncidentFireStationAlerts handles POST /dispatch/incidents/:incident_id/fire-station-alerts.
// Assigning an incident to a fire station uses this path, and the siren runs
// for the stations in that assignment when Zetron is enabled.
func (h *DispatchProxy) ForwardIncidentFireStationAlerts(alarm services.ZetronStationAlarm, incidents repository.IncidentRepository) fiber.Handler {
	return h.forwardStationAlarm(alarm, incidents, true)
}

func (h *DispatchProxy) forwardStationAlarm(alarm services.ZetronStationAlarm, incidents repository.IncidentRepository, incidentFromPath bool) fiber.Handler {
	return func(c *fiber.Ctx) error {
		tail := "fire-station-alerts"
		pathIncident := ""
		if incidentFromPath {
			pathIncident = strings.TrimSpace(c.Params("incident_id"))
			tail = "incidents/" + pathIncident + "/fire-station-alerts"
		}
		if alarm == nil {
			return h.forwardTo(c, tail)
		}
		var req stationAlarmRequest
		if err := json.Unmarshal(c.Body(), &req); err != nil {
			return utils.ErrorResponse(c, fiber.StatusBadRequest, "invalid request body")
		}
		ids := uniqueNonEmpty(req.ServicePointIDs)
		if !req.All && len(ids) == 0 {
			return utils.ErrorResponse(c, fiber.StatusBadRequest, "service_point_ids is required")
		}
		if len(ids) > maxAlarmStations {
			return utils.ErrorResponse(c, fiber.StatusBadRequest, fmt.Sprintf("at most %d fire stations per alarm", maxAlarmStations))
		}
		var incidentID uuid.UUID
		incidentText := strings.TrimSpace(req.IncidentID)
		if incidentText == "" {
			incidentText = pathIncident
		}
		if incidentText != "" {
			id, err := uuid.Parse(incidentText)
			if err != nil {
				return utils.ErrorResponse(c, fiber.StatusBadRequest, "invalid incident_id")
			}
			incidentID = id
			if !canViewIncidents(c) {
				return utils.ErrorResponse(c, fiber.StatusForbidden, "incidents:view permission is required to alert fire stations for an incident")
			}
		}
		performedBy, _ := c.Locals(constants.ContextKeys.UserID).(uuid.UUID)

		forwardErr := h.forwardTo(c, tail)
		// A rejected assignment (already assigned, bad request) must not sound
		// the siren again. A Registry outage still does, so the station is alerted.
		if status := c.Response().StatusCode(); status == fiber.StatusBadRequest || status == fiber.StatusConflict || status == fiber.StatusNotFound {
			return forwardErr
		}

		ctx, cancel := context.WithTimeout(context.WithoutCancel(c.UserContext()), stationAlarmTimeout)
		defer cancel()
		report := h.alarmStations(ctx, alarm, incidents, req.All, ids, incidentID, performedBy)
		if h.zetronAudit != nil {
			h.zetronAudit.RecordAlarm(ctx, incidentID, performedBy, report.Results)
		}
		if forwardErr != nil {
			log.Printf("[ZETRON] Registry forward failed (%v); Zetron sent=%d failed=%d", forwardErr, report.Sent, report.Failed)
			return forwardErr
		}

		body := c.Response().Body()
		var envelope map[string]any
		if err := json.Unmarshal(body, &envelope); err != nil || envelope == nil {
			log.Printf("[ZETRON] Registry response is not a JSON object; Zetron results only logged")
			return nil
		}
		envelope["zetron"] = report
		// Registry accepting the alert is not enough: if any station got no
		// radio alarm, the overall outcome is a failure so callers that only
		// read "success" do not report the stations as alerted. The HTTP
		// status stays Registry's (its alert did happen; a retry would
		// alert twice) and the per-station detail is in "zetron".
		if report.Failed > 0 {
			envelope["success"] = false
			envelope["message"] = fmt.Sprintf("Zetron alarm failed for %d of %d fire station(s)", report.Failed, len(report.Results))
		}
		merged, err := json.Marshal(envelope)
		if err != nil {
			return nil
		}
		c.Set(fiber.HeaderContentType, fiber.MIMEApplicationJSON)
		c.Response().SetBody(merged)
		return nil
	}
}

func (h *DispatchProxy) alarmStations(ctx context.Context, alarm services.ZetronStationAlarm, incidents repository.IncidentRepository,
	all bool, ids []string, incidentID, performedBy uuid.UUID) ZetronAlarmReport {
	// Resolve the stations in Registry. Stations that cannot be resolved get a
	// failed result without touching Zetron; order follows the request.
	results := make([]services.StationAlarmResult, 0, len(ids))
	var targets []services.StationAlarmTarget
	var targetPos []int
	addTarget := func(sp ServicePointInfo) {
		results = append(results, services.StationAlarmResult{StationID: sp.ID, StationName: sp.Name, ChannelID: sp.RadioID})
		targets = append(targets, services.StationAlarmTarget{ID: sp.ID, Name: sp.Name, ChannelID: sp.RadioID})
		targetPos = append(targetPos, len(results)-1)
	}
	fail := func(id, name, msg string) {
		results = append(results, services.StationAlarmResult{StationID: id, StationName: name, Status: services.StationAlarmFailed, Error: msg})
	}

	if all {
		list, err := h.ListServicePoints(ctx)
		if err != nil {
			log.Printf("[ZETRON] list fire stations failed: %v", err)
			fail("", "", "Could not load the fire stations from the dispatch service")
		}
		for _, sp := range list {
			if sp.IsActive != nil && !*sp.IsActive {
				continue
			}
			if len(targets) >= maxAlarmStations {
				fail(sp.ID, sp.Name, fmt.Sprintf("Not alerted: one alarm covers at most %d fire stations; alert this station separately", maxAlarmStations))
				continue
			}
			addTarget(sp)
		}
	} else {
		for _, id := range ids {
			sp, err := h.FetchServicePoint(ctx, id)
			switch {
			case errors.Is(err, ErrServicePointNotFound):
				fail(id, "", "Fire station not found")
			case err != nil:
				log.Printf("[ZETRON] fetch fire station %s failed: %v", id, err)
				fail(id, "", "Could not load the fire station from the dispatch service")
			default:
				if sp.ID == "" {
					sp.ID = id
				}
				addTarget(*sp)
			}
		}
	}

	if len(targets) > 0 {
		for i, r := range alarm.AlarmStations(ctx, targets) {
			results[targetPos[i]] = r
		}
	}

	report := ZetronAlarmReport{Results: results}
	for _, r := range results {
		if r.Status == services.StationAlarmSent {
			report.Sent++
		} else {
			report.Failed++
		}
	}
	report.AllSent = report.Failed == 0 && report.Sent > 0

	// The incident's details are never returned here: the response only says
	// which stations were alarmed, and the incident gets a history entry.
	if incidentID != uuid.Nil && incidents != nil {
		if inc, err := incidents.FindByID(ctx, incidentID); err != nil || inc == nil {
			log.Printf("[ZETRON] incident %s lookup failed: %v", incidentID, err)
		} else {
			recordStationAlarmRevision(ctx, incidents, incidentID, performedBy, results)
		}
	}
	return report
}

// recordStationAlarmRevision adds an incident history entry listing each
// alerted station and its outcome.
func recordStationAlarmRevision(ctx context.Context, incidents repository.IncidentRepository, incidentID, performedBy uuid.UUID, results []services.StationAlarmResult) {
	lines := make([]string, 0, len(results))
	for _, r := range results {
		name := r.StationName
		if name == "" {
			name = r.StationID
		}
		if r.Status == services.StationAlarmSent {
			lines = append(lines, name+": sent")
		} else {
			lines = append(lines, name+": failed ("+r.Error+")")
		}
	}
	summary := strings.Join(lines, "; ")
	changes, err := json.Marshal([]models.IncidentFieldChange{{
		FieldName:  "zetron_station_alarm",
		FieldLabel: "Fire Station Alarm",
		NewValue:   &summary,
	}})
	if err != nil {
		log.Printf("REVISION-ZETRON: marshal failed: %v", err)
		return
	}
	next, err := incidents.GetNextRevisionNumber(ctx, incidentID)
	if err != nil {
		log.Printf("REVISION-ZETRON: next revision number failed for incident %s: %v", incidentID, err)
		return
	}
	rev := &models.IncidentRevision{
		IncidentID:        incidentID,
		RevisionNumber:    next,
		ActionType:        models.RevisionActionFieldChange,
		ActionDescription: "Fire station alarm sent through Zetron: " + summary,
		Changes:           string(changes),
		PerformedByID:     performedBy,
	}
	if err := incidents.CreateRevision(ctx, rev); err != nil {
		log.Printf("REVISION-ZETRON: create revision failed for incident %s: %v", incidentID, err)
	}
}

func uniqueNonEmpty(values []string) []string {
	seen := make(map[string]bool, len(values))
	out := make([]string, 0, len(values))
	for _, v := range values {
		v = strings.TrimSpace(v)
		if v == "" || seen[v] {
			continue
		}
		seen[v] = true
		out = append(out, v)
	}
	return out
}
