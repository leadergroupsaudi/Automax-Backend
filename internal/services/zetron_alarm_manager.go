package services

import (
	"context"
	"log"
	"sync"

	"github.com/automax/backend/internal/config"
)

// ZetronAlarmManager keeps the live console connection and replaces it when
// the admin saves new device settings.
type ZetronAlarmManager struct {
	mu      sync.Mutex
	current ZetronStationAlarm
}

func NewZetronAlarmManager() *ZetronAlarmManager {
	return &ZetronAlarmManager{}
}

// Reload closes the previous connection and opens one for cfg.
// A missing address leaves the manager with no connection; alarms then fail
// with a clear reason until the admin saves a host and port.
func (m *ZetronAlarmManager) Reload(cfg config.ZetronConfig) error {
	if m == nil {
		return nil
	}
	var next ZetronStationAlarm
	if cfg.ACSAddr != "" {
		alarm, err := NewZetronStationAlarm(cfg)
		if err != nil {
			return err
		}
		next = alarm
	} else {
		log.Printf("[ZETRON] station alarm enabled, console address is empty until Device settings are saved")
	}
	m.mu.Lock()
	prev := m.current
	m.current = next
	m.mu.Unlock()
	if prev != nil {
		_ = prev.Close()
	}
	return nil
}

func (m *ZetronAlarmManager) AlarmStations(ctx context.Context, stations []StationAlarmTarget) []StationAlarmResult {
	if m == nil {
		return failedAlarmResults(stations, "Zetron console address is not configured")
	}
	m.mu.Lock()
	current := m.current
	m.mu.Unlock()
	if current == nil {
		return failedAlarmResults(stations, "Zetron console address is not configured")
	}
	return current.AlarmStations(ctx, stations)
}

func (m *ZetronAlarmManager) Close() error {
	if m == nil {
		return nil
	}
	m.mu.Lock()
	current := m.current
	m.current = nil
	m.mu.Unlock()
	if current == nil {
		return nil
	}
	return current.Close()
}

func failedAlarmResults(stations []StationAlarmTarget, reason string) []StationAlarmResult {
	out := make([]StationAlarmResult, 0, len(stations))
	for _, st := range stations {
		out = append(out, StationAlarmResult{
			StationID:   st.ID,
			StationName: st.Name,
			ChannelID:   st.ChannelID,
			Status:      StationAlarmFailed,
			Error:       reason,
		})
	}
	return out
}
