package services

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"strconv"
	"strings"

	"github.com/automax/backend/internal/config"
	"github.com/automax/backend/internal/models"
	"github.com/automax/backend/internal/repository"
	"github.com/google/uuid"
)

// ZetronDeviceService stores the console settings the admin page edits and
// the audit rows written after each siren attempt.
type ZetronDeviceService struct {
	repo    repository.ZetronDeviceRepository
	enabled bool
	seed    config.ZetronConfig
	reload  func(config.ZetronConfig) error
}

func NewZetronDeviceService(repo repository.ZetronDeviceRepository, enabled bool, seed config.ZetronConfig) *ZetronDeviceService {
	return &ZetronDeviceService{repo: repo, enabled: enabled, seed: seed}
}

// UseReload reconnects the console after the admin saves new settings.
func (s *ZetronDeviceService) UseReload(reload func(config.ZetronConfig) error) {
	if s == nil {
		return
	}
	s.reload = reload
}

// EnsureSeed writes the environment values once, when no row exists yet.
func (s *ZetronDeviceService) EnsureSeed(ctx context.Context) (*models.ZetronDeviceSettings, error) {
	row, err := s.repo.GetSettings(ctx)
	if err != nil {
		return nil, err
	}
	if row != nil {
		return row, nil
	}
	row = settingsFromConfig(s.seed)
	if err := s.repo.SaveSettings(ctx, row); err != nil {
		return nil, err
	}
	return row, nil
}

// CurrentConfig is the saved settings, falling back to the environment seed.
func (s *ZetronDeviceService) CurrentConfig(ctx context.Context) (config.ZetronConfig, error) {
	row, err := s.EnsureSeed(ctx)
	if err != nil {
		return s.seed, err
	}
	cfg := configFromSettings(row, s.seed)
	cfg.Enabled = s.enabled
	return cfg, nil
}

func (s *ZetronDeviceService) Get(ctx context.Context) (*models.ZetronDeviceSettingsResponse, error) {
	row, err := s.EnsureSeed(ctx)
	if err != nil {
		return nil, err
	}
	return settingsResponse(row, s.enabled), nil
}

func (s *ZetronDeviceService) Update(ctx context.Context, req models.ZetronDeviceSettingsUpdate) (*models.ZetronDeviceSettingsResponse, error) {
	if !s.enabled {
		return nil, errZetronDisabled
	}
	row, err := s.EnsureSeed(ctx)
	if err != nil {
		return nil, err
	}
	next := *row
	next.Host = strings.TrimSpace(req.Host)
	next.Port = req.Port
	next.Encoding = strings.ToLower(strings.TrimSpace(req.Encoding))
	next.Requester = strings.TrimSpace(req.Requester)
	next.ConsoleUser = strings.TrimSpace(req.ConsoleUser)
	next.ConsoleProfile = strings.TrimSpace(req.ConsoleProfile)
	next.AlarmMode = strings.ToLower(strings.TrimSpace(req.AlarmMode))
	next.AlarmLine = strings.TrimSpace(req.AlarmLine)
	next.AlarmPriority = strings.TrimSpace(req.AlarmPriority)
	next.AlarmStatus = strings.TrimSpace(req.AlarmStatus)
	next.AlarmPage = strings.TrimSpace(req.AlarmPage)
	next.TimeoutSeconds = req.TimeoutSeconds
	if strings.TrimSpace(req.ConsolePassword) != "" {
		next.ConsolePassword = req.ConsolePassword
	}
	if err := validateDeviceSettings(next); err != nil {
		return nil, err
	}
	if err := s.repo.SaveSettings(ctx, &next); err != nil {
		return nil, err
	}
	if s.reload != nil {
		cfg := configFromSettings(&next, s.seed)
		cfg.Enabled = true
		if err := s.reload(cfg); err != nil {
			return nil, err
		}
	}
	return settingsResponse(&next, true), nil
}

func (s *ZetronDeviceService) ListLogs(ctx context.Context, page, limit int) ([]models.ZetronAlarmLogResponse, int64, error) {
	rows, total, err := s.repo.ListLogs(ctx, page, limit)
	if err != nil {
		return nil, 0, err
	}
	out := make([]models.ZetronAlarmLogResponse, 0, len(rows))
	for _, row := range rows {
		item := models.ZetronAlarmLogResponse{
			ID:         row.ID,
			IncidentID: row.IncidentID,
			Outcome:    row.Outcome,
			Message:    row.Message,
			CreatedAt:  row.CreatedAt,
			Stations:   []models.ZetronAlarmLogStation{},
		}
		_ = json.Unmarshal([]byte(row.Stations), &item.Stations)
		if item.Stations == nil {
			item.Stations = []models.ZetronAlarmLogStation{}
		}
		out = append(out, item)
	}
	return out, total, nil
}

// RecordAlarm writes one audit row for a finished siren attempt.
func (s *ZetronDeviceService) RecordAlarm(ctx context.Context, incidentID, performedBy uuid.UUID, results []StationAlarmResult) {
	if s == nil || s.repo == nil {
		return
	}
	stations := make([]models.ZetronAlarmLogStation, 0, len(results))
	for _, r := range results {
		stations = append(stations, models.ZetronAlarmLogStation{
			StationID:   r.StationID,
			StationName: r.StationName,
			RadioID:     r.ChannelID,
			Status:      r.Status,
			Reason:      r.Error,
		})
	}
	raw, err := json.Marshal(stations)
	if err != nil {
		raw = []byte("[]")
	}
	outcome, message := AlarmAuditMessage(results)
	row := &models.ZetronAlarmLog{
		Outcome:  outcome,
		Message:  message,
		Stations: string(raw),
	}
	if incidentID != uuid.Nil {
		id := incidentID
		row.IncidentID = &id
	}
	if performedBy != uuid.Nil {
		id := performedBy
		row.PerformedBy = &id
	}
	_ = s.repo.CreateLog(ctx, row)
}

// AlarmAuditMessage builds the sentence shown on the audit page.
func AlarmAuditMessage(results []StationAlarmResult) (string, string) {
	var sent, failed []string
	for _, r := range results {
		name := strings.TrimSpace(r.StationName)
		if name == "" {
			name = r.StationID
		}
		if name == "" {
			name = "fire station"
		}
		if r.Status == StationAlarmSent {
			sent = append(sent, name)
			continue
		}
		reason := strings.TrimSpace(r.Error)
		if reason == "" {
			reason = "Zetron alarm failed"
		}
		failed = append(failed, name+": "+reason)
	}
	switch {
	case len(sent) == 0 && len(failed) == 0:
		return "not_sent", "Siren not sent: no fire station was included"
	case len(failed) == 0 && len(sent) == 1:
		return "sent", "Siren sent to 1 fire station: " + sent[0]
	case len(failed) == 0:
		return "sent", fmt.Sprintf("Siren sent to %d fire stations: %s", len(sent), strings.Join(sent, ", "))
	case len(sent) == 0 && len(failed) == 1:
		return "not_sent", "Siren not sent: " + failed[0]
	case len(sent) == 0:
		return "not_sent", "Siren not sent: " + strings.Join(failed, "; ")
	default:
		return "partial", "Siren sent to " + strings.Join(sent, ", ") + ". Not sent to " + strings.Join(failed, "; ")
	}
}

var errZetronDisabled = fmt.Errorf("Zetron is disabled in the environment")

// ZetronDisabled reports the admin save rejection used when the env flag is false.
func ZetronDisabled(err error) bool {
	return err == errZetronDisabled
}

func settingsFromConfig(cfg config.ZetronConfig) *models.ZetronDeviceSettings {
	host, port := splitACSAddr(cfg.ACSAddr)
	timeout := cfg.TimeoutSeconds
	if timeout < 1 {
		timeout = 15
	}
	encoding := cfg.Encoding
	if encoding == "" {
		encoding = "utf16le"
	}
	requester := cfg.Requester
	if requester == "" {
		requester = "automax"
	}
	mode := cfg.AlarmMode
	if mode == "" {
		mode = ZetronAlarmModeStatus
	}
	priority := cfg.AlarmPriority
	if priority == "" {
		priority = "normal"
	}
	status := cfg.AlarmStatus
	if status == "" {
		status = "40001"
	}
	page := cfg.AlarmPage
	if page == "" {
		page = "STATION_ALERT"
	}
	return &models.ZetronDeviceSettings{
		ID:              uuid.New(),
		Host:            host,
		Port:            port,
		Encoding:        encoding,
		Requester:       requester,
		ConsoleUser:     cfg.ConsoleUser,
		ConsolePassword: cfg.ConsolePassword,
		ConsoleProfile:  cfg.ConsoleProfile,
		AlarmMode:       mode,
		AlarmLine:       cfg.AlarmLine,
		AlarmPriority:   priority,
		AlarmStatus:     status,
		AlarmPage:       page,
		TimeoutSeconds:  timeout,
	}
}

func configFromSettings(row *models.ZetronDeviceSettings, seed config.ZetronConfig) config.ZetronConfig {
	cfg := seed
	if row == nil {
		return cfg
	}
	cfg.ACSAddr = ""
	if row.Host != "" && row.Port > 0 {
		cfg.ACSAddr = net.JoinHostPort(row.Host, strconv.Itoa(row.Port))
	}
	cfg.Encoding = row.Encoding
	cfg.Requester = row.Requester
	cfg.ConsoleUser = row.ConsoleUser
	cfg.ConsolePassword = row.ConsolePassword
	cfg.ConsoleProfile = row.ConsoleProfile
	cfg.AlarmMode = row.AlarmMode
	cfg.AlarmLine = row.AlarmLine
	cfg.AlarmPriority = row.AlarmPriority
	cfg.AlarmStatus = row.AlarmStatus
	cfg.AlarmPage = row.AlarmPage
	cfg.TimeoutSeconds = row.TimeoutSeconds
	return cfg
}

func settingsResponse(row *models.ZetronDeviceSettings, enabled bool) *models.ZetronDeviceSettingsResponse {
	return &models.ZetronDeviceSettingsResponse{
		Enabled:            enabled,
		Host:               row.Host,
		Port:               row.Port,
		Encoding:           row.Encoding,
		Requester:          row.Requester,
		ConsoleUser:        row.ConsoleUser,
		ConsolePasswordSet: row.ConsolePassword != "",
		ConsoleProfile:     row.ConsoleProfile,
		AlarmMode:          row.AlarmMode,
		AlarmLine:          row.AlarmLine,
		AlarmPriority:      row.AlarmPriority,
		AlarmStatus:        row.AlarmStatus,
		AlarmPage:          row.AlarmPage,
		TimeoutSeconds:     row.TimeoutSeconds,
	}
}

func splitACSAddr(addr string) (string, int) {
	addr = strings.TrimSpace(addr)
	if addr == "" {
		return "", 22025
	}
	host, portText, err := net.SplitHostPort(addr)
	if err != nil {
		return addr, 22025
	}
	port, err := strconv.Atoi(portText)
	if err != nil || port < 1 {
		return host, 22025
	}
	return host, port
}

func validateDeviceSettings(row models.ZetronDeviceSettings) error {
	if row.Host == "" {
		return fmt.Errorf("host is required")
	}
	if strings.ContainsAny(row.Host, " /\\") {
		return fmt.Errorf("host must be an IP address or host name")
	}
	if row.Port < 1 || row.Port > 65535 {
		return fmt.Errorf("port must be between 1 and 65535")
	}
	switch row.Encoding {
	case "utf16le", "utf16be", "utf8":
	default:
		return fmt.Errorf("encoding must be utf16le, utf16be, or utf8")
	}
	if row.Requester == "" {
		return fmt.Errorf("requester is required")
	}
	switch row.AlarmMode {
	case ZetronAlarmModeStatus, ZetronAlarmModeChannel, ZetronAlarmModePage:
	default:
		return fmt.Errorf("alarm mode must be status, channel, or page")
	}
	if row.AlarmMode == ZetronAlarmModeStatus || row.AlarmMode == ZetronAlarmModeChannel {
		if row.AlarmLine == "" {
			return fmt.Errorf("alarm line is required")
		}
	}
	if row.AlarmMode == ZetronAlarmModeStatus {
		if row.AlarmStatus == "" {
			return fmt.Errorf("alarm status is required")
		}
		switch row.AlarmPriority {
		case "normal", "preEmptive", "emergency":
		default:
			return fmt.Errorf("alarm priority must be normal, preEmptive, or emergency")
		}
	}
	if row.AlarmMode != ZetronAlarmModeStatus && row.AlarmPage == "" {
		return fmt.Errorf("alarm page is required")
	}
	if row.TimeoutSeconds < 1 || row.TimeoutSeconds > 120 {
		return fmt.Errorf("timeout must be between 1 and 120 seconds")
	}
	if row.ConsoleUser != "" && row.ConsolePassword == "" {
		return fmt.Errorf("console password is required when a console user is set")
	}
	return nil
}
