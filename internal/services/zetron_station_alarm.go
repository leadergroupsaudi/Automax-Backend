package services

import (
	"context"
	"errors"
	"fmt"
	"log"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/automax/backend/internal/config"
	"github.com/automax/backend/pkg/zetron/acs"
	"github.com/automax/backend/pkg/zetron/frame"
	"github.com/automax/backend/pkg/zetron/messages"
	"github.com/automax/backend/pkg/zetron/transport"
)

// Zetron fire-station alarm modes (ZETRON_ALARM_MODE).
const (
	// ZetronAlarmModeStatus is what Automax 1/2 use in production: one TETRA
	// status message to the station's radio, on the console call line:
	//   <SendDataMessage radioUnitId="{radio_id}">
	//     <TETRA priority="{priority}"><line>{line}</line></TETRA>
	//     <data type="Status">40001</data>
	//   </SendDataMessage>
	ZetronAlarmModeStatus = "status"
	// ZetronAlarmModeChannel tunes the alarm line to the station's radio
	// channel, selects it and sends the alert page.
	ZetronAlarmModeChannel = "channel"
	// ZetronAlarmModePage only sends an instant page that Zetron configured
	// for the station.
	ZetronAlarmModePage = "page"
)

// Station alarm result statuses.
const (
	StationAlarmSent   = "sent"
	StationAlarmFailed = "failed"
)

// StationAlarmTarget is one fire station to alert. ChannelID is the
// station's radio channel id (Registry radio_id).
type StationAlarmTarget struct {
	ID        string
	Name      string
	ChannelID string
}

// StationAlarmResult is the outcome for one station. Error is safe to show
// to the dispatcher.
type StationAlarmResult struct {
	StationID   string     `json:"station_id"`
	StationName string     `json:"station_name,omitempty"`
	ChannelID   string     `json:"channel_id,omitempty"`
	Status      string     `json:"status"`
	Error       string     `json:"error,omitempty"`
	SentAt      *time.Time `json:"sent_at,omitempty"`
}

// ZetronStationAlarm alerts fire stations through a Zetron Acom console.
type ZetronStationAlarm interface {
	// AlarmStations alerts each station in order and returns one result per
	// station. It never stops early: a failed station does not block the rest.
	AlarmStations(ctx context.Context, stations []StationAlarmTarget) []StationAlarmResult
	Close() error
}

// consoleClient is the part of *acs.Client the alarm uses (fake in tests).
type consoleClient interface {
	Do(ctx context.Context, req messages.Request) error
	WaitConnected(ctx context.Context) error
	WaitOnline(ctx context.Context, interval time.Duration) (*messages.StatusResponse, error)
	Close() error
}

type zetronStationAlarm struct {
	cfg     config.ZetronConfig
	client  consoleClient
	timeout time.Duration

	// mu serialises alarms: channel mode retunes one shared line, so two
	// alarms must never interleave their commands.
	mu       sync.Mutex
	loggedOn bool
	connMu   sync.Mutex
}

// NewZetronStationAlarm validates cfg, connects to the console in the
// background (with automatic reconnect) and returns the alarm. Invalid
// configuration is an error so startup fails loudly.
func NewZetronStationAlarm(cfg config.ZetronConfig) (ZetronStationAlarm, error) {
	if err := validateZetronConfig(&cfg); err != nil {
		return nil, err
	}
	enc, err := frame.ParseEncoding(cfg.Encoding)
	if err != nil {
		return nil, fmt.Errorf("ZETRON_ENCODING: %w", err)
	}
	a := &zetronStationAlarm{cfg: cfg, timeout: time.Duration(cfg.TimeoutSeconds) * time.Second}
	client := acs.New(cfg.ACSAddr, acs.Options{
		Requester: cfg.Requester,
		Timeout:   a.timeout,
		Transport: transport.Options{
			Encoding: enc,
			OnState: func(s transport.State, err error) {
				switch s {
				case transport.StateConnected:
					log.Printf("[ZETRON] console %s connected", cfg.ACSAddr)
					return
				case transport.StateInactive, transport.StateConnecting:
					return
				}
				// The connection is gone: a new one may need a new log-on.
				a.connMu.Lock()
				a.loggedOn = false
				a.connMu.Unlock()
				if err != nil {
					log.Printf("[ZETRON] console %s %s: %v", cfg.ACSAddr, s, err)
				}
			},
		},
		OnFault: func(f *messages.Fault) {
			log.Printf("[ZETRON] unsolicited fault from console: %v", f)
		},
	})
	client.Start(context.Background())
	a.client = client
	if cfg.AlarmMode == ZetronAlarmModeStatus {
		log.Printf("[ZETRON] station alarm enabled: console=%s mode=status line=%q priority=%q status=%q encoding=%s",
			cfg.ACSAddr, cfg.AlarmLine, cfg.AlarmPriority, cfg.AlarmStatus, enc)
	} else {
		log.Printf("[ZETRON] station alarm enabled: console=%s mode=%s line=%q page=%q encoding=%s",
			cfg.ACSAddr, cfg.AlarmMode, cfg.AlarmLine, cfg.AlarmPage, enc)
	}
	return a, nil
}

func validateZetronConfig(cfg *config.ZetronConfig) error {
	cfg.ACSAddr = strings.TrimSpace(cfg.ACSAddr)
	cfg.AlarmMode = strings.ToLower(strings.TrimSpace(cfg.AlarmMode))
	cfg.AlarmLine = strings.TrimSpace(cfg.AlarmLine)
	cfg.AlarmPage = strings.TrimSpace(cfg.AlarmPage)
	if cfg.ACSAddr == "" {
		return errors.New("ZETRON_ENABLED=true but ZETRON_ACS_ADDR is not set")
	}
	cfg.AlarmPriority = strings.TrimSpace(cfg.AlarmPriority)
	cfg.AlarmStatus = strings.TrimSpace(cfg.AlarmStatus)
	switch cfg.AlarmMode {
	case ZetronAlarmModeStatus:
		if cfg.AlarmLine == "" {
			return errors.New("ZETRON_ALARM_MODE=status needs ZETRON_ALARM_LINE (the Acom console call line)")
		}
		if cfg.AlarmStatus == "" {
			return errors.New("ZETRON_ALARM_MODE=status needs ZETRON_ALARM_STATUS (e.g. 40001)")
		}
		// Check line, priority and status once at startup, not on every alarm.
		probe := statusMessage(*cfg, "0")
		if err := probe.Validate(); err != nil {
			return fmt.Errorf("ZETRON_ALARM_LINE / ZETRON_ALARM_PRIORITY / ZETRON_ALARM_STATUS: %w", err)
		}
	case ZetronAlarmModeChannel:
		if cfg.AlarmLine == "" {
			return errors.New("ZETRON_ALARM_MODE=channel needs ZETRON_ALARM_LINE")
		}
	case ZetronAlarmModePage:
	default:
		return fmt.Errorf("ZETRON_ALARM_MODE must be %q, %q or %q, got %q", ZetronAlarmModeStatus, ZetronAlarmModeChannel, ZetronAlarmModePage, cfg.AlarmMode)
	}
	if cfg.AlarmMode != ZetronAlarmModeStatus && cfg.AlarmPage == "" {
		return errors.New("ZETRON_ALARM_PAGE is not set")
	}
	if cfg.AlarmMode == ZetronAlarmModePage && !strings.Contains(cfg.AlarmPage, "{channel}") {
		log.Printf("[ZETRON] warning: ZETRON_ALARM_MODE=page but ZETRON_ALARM_PAGE %q has no {channel}: every station gets the same page", cfg.AlarmPage)
	}
	if cfg.TimeoutSeconds < 1 {
		return errors.New("ZETRON_TIMEOUT_SECONDS must be >= 1")
	}
	if cfg.ConsoleUser != "" && cfg.ConsolePassword == "" {
		return errors.New("ZETRON_CONSOLE_USER is set but ZETRON_CONSOLE_PASSWORD is not")
	}
	return nil
}

func (a *zetronStationAlarm) Close() error { return a.client.Close() }

func (a *zetronStationAlarm) AlarmStations(ctx context.Context, stations []StationAlarmTarget) []StationAlarmResult {
	a.mu.Lock()
	defer a.mu.Unlock()

	results := make([]StationAlarmResult, 0, len(stations))
	ready := a.ready(ctx)
	for _, st := range stations {
		res := StationAlarmResult{StationID: st.ID, StationName: st.Name, ChannelID: st.ChannelID}
		err := ready
		if err == nil {
			err = a.alarmOne(ctx, st)
		}
		if err != nil {
			res.Status = StationAlarmFailed
			res.Error = zetronUserError(err)
			log.Printf("[ZETRON] alarm station=%s channel=%q failed: %v", st.ID, st.ChannelID, err)
		} else {
			now := time.Now()
			res.Status = StationAlarmSent
			res.SentAt = &now
			log.Printf("[ZETRON] alarm station=%s channel=%q sent", st.ID, st.ChannelID)
		}
		results = append(results, res)
	}
	return results
}

// ready waits briefly for the connection and logs the console on when a
// console user is configured and this connection has not logged on yet.
func (a *zetronStationAlarm) ready(ctx context.Context) error {
	cctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	if err := a.client.WaitConnected(cctx); err != nil {
		return fmt.Errorf("%w: %v", transport.ErrNotConnected, err)
	}
	if a.cfg.ConsoleUser == "" {
		return nil
	}
	a.connMu.Lock()
	done := a.loggedOn
	a.connMu.Unlock()
	if done {
		return nil
	}
	if err := a.client.Do(ctx, &messages.ConsoleLogOn{
		LogOnName: a.cfg.ConsoleUser, Password: a.cfg.ConsolePassword, Profile: a.cfg.ConsoleProfile,
	}); err != nil {
		return fmt.Errorf("console log-on: %w", err)
	}
	// Real consoles can take minutes to come online; give up after the
	// command timeout and let the next alarm try again.
	octx, ocancel := context.WithTimeout(ctx, a.timeout)
	defer ocancel()
	if _, err := a.client.WaitOnline(octx, time.Second); err != nil {
		return fmt.Errorf("console not online after log-on: %w", err)
	}
	a.connMu.Lock()
	a.loggedOn = true
	a.connMu.Unlock()
	return nil
}

func (a *zetronStationAlarm) alarmOne(ctx context.Context, st StationAlarmTarget) error {
	channel := strings.TrimSpace(st.ChannelID)
	if channel == "" {
		return errStationNoChannel
	}
	if a.cfg.AlarmMode == ZetronAlarmModeStatus {
		if err := a.client.Do(ctx, statusMessage(a.cfg, channel)); err != nil {
			return fmt.Errorf("SendDataMessage: %w", err)
		}
		return nil
	}
	page := strings.ReplaceAll(a.cfg.AlarmPage, "{channel}", channel)
	if a.cfg.AlarmMode == ZetronAlarmModeChannel {
		id, err := strconv.Atoi(channel)
		if err != nil || id < 0 {
			return fmt.Errorf("%w: %q", errStationBadChannel, channel)
		}
		if err := a.client.Do(ctx, &messages.SetRadioChannel{Line: a.cfg.AlarmLine, ChannelID: id}); err != nil {
			return fmt.Errorf("SetRadioChannel: %w", err)
		}
		if err := a.client.Do(ctx, &messages.SelectLine{Line: a.cfg.AlarmLine}); err != nil {
			return fmt.Errorf("SelectLine: %w", err)
		}
	}
	if err := a.client.Do(ctx, &messages.InstantPage{PageName: page}); err != nil {
		return fmt.Errorf("InstantPage: %w", err)
	}
	return nil
}

// statusMessage is the Automax 1/2 alarm: the configured status code sent to
// the station's radio unit over TETRA on the console call line.
func statusMessage(cfg config.ZetronConfig, radioUnitID string) *messages.SendDataMessage {
	return &messages.SendDataMessage{
		RadioUnitID: radioUnitID,
		Network:     messages.Network{Kind: messages.NetTETRA, Line: cfg.AlarmLine, Priority: cfg.AlarmPriority},
		Data:        messages.DataPayload{Type: messages.DataStatus, Value: cfg.AlarmStatus},
	}
}

var (
	errStationNoChannel  = errors.New("fire station has no radio channel id")
	errStationBadChannel = errors.New("fire station radio channel id is not a number")
)

// zetronUserError turns an alarm error into a message for the dispatcher;
// the full error goes to the server log.
func zetronUserError(err error) string {
	var fault *messages.Fault
	var invalid *messages.ValidationError
	switch {
	case errors.Is(err, errStationNoChannel):
		return "Fire station has no radio id configured"
	case errors.Is(err, errStationBadChannel):
		return "Fire station radio channel id is not a valid number"
	case errors.As(err, &fault):
		if msg := strings.TrimSpace(fault.Message); msg != "" {
			return "Zetron rejected the alarm: " + msg
		}
		return "Zetron rejected the alarm"
	case errors.As(err, &invalid):
		return "Alarm request is invalid: " + invalid.Error()
	case errors.Is(err, transport.ErrNotConnected), errors.Is(err, transport.ErrConnectionLost):
		return "Zetron console is not reachable"
	case errors.Is(err, context.DeadlineExceeded):
		return "Zetron console did not answer in time"
	default:
		return "Zetron alarm failed"
	}
}
