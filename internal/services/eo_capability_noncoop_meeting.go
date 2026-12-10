package services

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/automax/backend/internal/models"
	"github.com/automax/backend/pkg/i18n"
	"gorm.io/datatypes"
)

const EONonCoopMeetingKey = "noncoop_meeting"

const (
	eoNonCoopReported    = "reported"
	eoNonCoopSummoned    = "summoned"
	eoNonCoopResolved    = "resolved"
	eoNonCoopNotResolved = "not_resolved"
	eoNonCoopEscalated   = "escalated"
	eoNonCoopHEDirected  = "he_directed"
)

type eoNonCoopMeetingConfig struct {
	StatusKey    string   `json:"status_key"`
	RequestKey   string   `json:"request_key"`
	AssistantKey string   `json:"assistant_key"`
	OwnerKey     string   `json:"owner_key"`
	DateKey      string   `json:"date_key"`
	SummonedKey  string   `json:"summoned_key"`
	AttendedKey  string   `json:"attended_key"`
	OutcomeKey   string   `json:"outcome_key"`
	Report       []string `json:"report_transitions"`
	Summon       []string `json:"summon_transitions"`
	Outcome      []string `json:"outcome_transitions"`
	Escalate     []string `json:"escalate_transitions"`
	StatementKey string   `json:"statement_key"`
	OpinionKey   string   `json:"opinion_key"`
	DirectionKey string   `json:"direction_key"`
	DirDateKey   string   `json:"direction_date_key"`
	RecorderKey  string   `json:"recorder_key"`
	RecordedKey  string   `json:"recorded_at_key"`
	Direction    []string `json:"direction_transitions"`
}

func (c eoNonCoopMeetingConfig) raisesToHE() bool { return len(c.Direction) > 0 }

func (c eoNonCoopMeetingConfig) caseKeys() []string {
	keys := []string{c.DateKey, c.SummonedKey, c.AttendedKey, c.OutcomeKey}
	if c.raisesToHE() {
		keys = append(keys, c.StatementKey, c.OpinionKey, c.DirectionKey, c.DirDateKey, c.RecorderKey, c.RecordedKey)
	}
	return keys
}

type eoTransitionGate interface {
	Offers(rec *models.EORecord, t *models.WorkflowTransition, cfg datatypes.JSON) (bool, error)
}

func eoCapabilitiesOffer(caps []EOEnabledCapability, rec *models.EORecord, t *models.WorkflowTransition) (bool, error) {
	for _, c := range caps {
		gate, ok := c.Capability.(eoTransitionGate)
		if !ok {
			continue
		}
		offered, err := gate.Offers(rec, t, c.Config)
		if err != nil {
			return false, fmt.Errorf("capability %q: %w", c.Key(), err)
		}
		if !offered {
			return false, nil
		}
	}
	return true, nil
}

type eoNonCoopMeetingCapability struct {
	eoConfigOnlyCapability
}

func NewEONonCoopMeetingCapability() Capability {
	return &eoNonCoopMeetingCapability{eoConfigOnlyCapability{key: EONonCoopMeetingKey, parse: func(cfg datatypes.JSON) error {
		_, err := eoParseNonCoopMeeting(cfg)
		return err
	}}}
}

func eoParseNonCoopMeeting(cfg datatypes.JSON) (eoNonCoopMeetingConfig, error) {
	var conf eoNonCoopMeetingConfig
	if err := eoDecodeConfig(cfg, &conf); err != nil {
		return conf, fmt.Errorf("%s: %w", EONonCoopMeetingKey, err)
	}
	for _, k := range []string{conf.StatusKey, conf.RequestKey, conf.AssistantKey, conf.DateKey, conf.SummonedKey, conf.AttendedKey, conf.OutcomeKey} {
		if k == "" {
			return conf, fmt.Errorf("%s: status_key, request_key, assistant_key, date_key, summoned_key, attended_key and outcome_key are required", EONonCoopMeetingKey)
		}
	}
	if len(conf.Report) == 0 || len(conf.Summon) == 0 || len(conf.Outcome) == 0 || len(conf.Escalate) == 0 {
		return conf, fmt.Errorf("%s: report, summon, outcome and escalate transitions are required", EONonCoopMeetingKey)
	}
	if conf.raisesToHE() {
		for _, k := range []string{conf.StatementKey, conf.OpinionKey, conf.DirectionKey, conf.DirDateKey, conf.RecorderKey, conf.RecordedKey} {
			if k == "" {
				return conf, fmt.Errorf("%s: statement_key, opinion_key, direction_key, direction_date_key, recorder_key and recorded_at_key are required with direction_transitions", EONonCoopMeetingKey)
			}
		}
	}
	if conf.OwnerKey == "" {
		conf.OwnerKey = "owner"
	}
	return conf, nil
}

func eoNonCoopStatus(conf eoNonCoopMeetingConfig, values map[string]any) string {
	return strings.TrimSpace(eoString(values[conf.StatusKey]))
}

func eoNonCoopOffered(conf eoNonCoopMeetingConfig, status, code string) bool {
	switch {
	case eoHas(conf.Report, code):
		if conf.raisesToHE() {
			return status == "" || status == eoNonCoopResolved || status == eoNonCoopHEDirected
		}
		return status == "" || status == eoNonCoopResolved || status == eoNonCoopEscalated
	case eoHas(conf.Direction, code):
		return status == eoNonCoopEscalated
	case eoHas(conf.Summon, code):
		return status == eoNonCoopReported
	case eoHas(conf.Outcome, code):
		return status == eoNonCoopSummoned
	case eoHas(conf.Escalate, code):
		return status == eoNonCoopNotResolved
	}
	return true
}

func (c *eoNonCoopMeetingCapability) Offers(rec *models.EORecord, t *models.WorkflowTransition, cfg datatypes.JSON) (bool, error) {
	conf, err := eoParseNonCoopMeeting(cfg)
	if err != nil || t == nil {
		return err == nil, err
	}
	return eoNonCoopOffered(conf, eoNonCoopStatus(conf, eoFlattenStored(rec)), t.Code), nil
}

func eoUserIDSet(v any) map[string]bool {
	out := map[string]bool{}
	add := func(x any) {
		if id := eoSupportUserID(x); id != nil {
			out[id.String()] = true
		}
	}
	switch x := v.(type) {
	case []any:
		for _, e := range x {
			add(e)
		}
	case []string:
		for _, e := range x {
			add(e)
		}
	default:
		add(v)
	}
	return out
}

func (c *eoNonCoopMeetingCapability) OnTransition(ctx context.Context, read EOCapabilityReader, rec *models.EORecord, t *models.WorkflowTransition, cfg datatypes.JSON) error {
	conf, err := eoParseNonCoopMeeting(cfg)
	if err != nil || t == nil {
		return err
	}
	code := t.Code
	if !eoHas(conf.Report, code) && !eoHas(conf.Summon, code) && !eoHas(conf.Outcome, code) && !eoHas(conf.Escalate, code) && !eoHas(conf.Direction, code) {
		return nil
	}
	bag := eoDecodeValues(rec.Values)
	stored, err := read.Record(ctx, rec.ID)
	if err != nil {
		return fmt.Errorf("%s: load stored record: %w", EONonCoopMeetingKey, err)
	}
	status := ""
	if stored != nil {
		status = eoNonCoopStatus(conf, eoFlattenStored(stored))
	}
	if !eoNonCoopOffered(conf, status, code) {
		return eoValidationError(map[string]string{"transition": i18n.T(ctx, "eo_noncoop_step_not_open")})
	}
	switch {
	case eoHas(conf.Report, code):
		for _, k := range conf.caseKeys() {
			delete(bag, k)
		}
		bag[conf.StatusKey] = eoNonCoopReported
	case eoHas(conf.Summon, code):
		summoned := eoUserIDSet(bag[conf.SummonedKey])
		var missing []string
		if !summoned[eoTaskOwner(rec, conf.OwnerKey).String()] {
			missing = append(missing, i18n.T(ctx, "eo_noncoop_party_owner"))
		}
		if reqID := eoSupportUserID(bag[conf.RequestKey]); reqID != nil {
			req, err := read.Record(ctx, *reqID)
			if err != nil {
				return fmt.Errorf("%s: load support request: %w", EONonCoopMeetingKey, err)
			}
			if req != nil {
				if a := eoSupportUserID(eoFlattenStored(req)[conf.AssistantKey]); a != nil && !summoned[a.String()] {
					missing = append(missing, i18n.T(ctx, "eo_noncoop_party_assistant"))
				}
			}
		}
		if len(missing) > 0 {
			return eoValidationError(map[string]string{conf.SummonedKey: i18n.Tf(ctx, "eo_noncoop_summon_both", strings.Join(missing, i18n.T(ctx, "eo_change_kind_join")))})
		}
		delete(bag, conf.AttendedKey)
		delete(bag, conf.OutcomeKey)
		bag[conf.StatusKey] = eoNonCoopSummoned
	case eoHas(conf.Outcome, code):
		summoned := eoUserIDSet(bag[conf.SummonedKey])
		for id := range eoUserIDSet(bag[conf.AttendedKey]) {
			if !summoned[id] {
				return eoValidationError(map[string]string{conf.AttendedKey: i18n.T(ctx, "eo_noncoop_attended_not_summoned")})
			}
		}
		outcome := strings.TrimSpace(eoString(bag[conf.OutcomeKey]))
		if outcome != eoNonCoopResolved && outcome != eoNonCoopNotResolved {
			return eoValidationError(map[string]string{conf.OutcomeKey: i18n.T(ctx, "eo_noncoop_outcome_missing")})
		}
		bag[conf.StatusKey] = outcome
	case eoHas(conf.Escalate, code):
		if conf.raisesToHE() {
			actor, _ := ctx.Value(eoActorCtxKey{}).(*models.User)
			if actor == nil || actor.ID == eoTaskOwner(rec, conf.OwnerKey) {
				return eoValidationError(map[string]string{"transition": i18n.T(ctx, "eo_noncoop_owner_cannot_raise")})
			}
			errs := map[string]string{}
			if !eoFilled(bag[conf.StatementKey]) {
				errs[conf.StatementKey] = i18n.T(ctx, "eo_noncoop_statement_missing")
			}
			if !eoFilled(bag[conf.OpinionKey]) {
				errs[conf.OpinionKey] = i18n.T(ctx, "eo_noncoop_opinion_missing")
			}
			if err := eoValidationError(errs); err != nil {
				return err
			}
		}
		bag[conf.StatusKey] = eoNonCoopEscalated
	case eoHas(conf.Direction, code):
		actor, _ := ctx.Value(eoActorCtxKey{}).(*models.User)
		if actor == nil {
			return fmt.Errorf("%s: no acting user to record H.E.'s direction", EONonCoopMeetingKey)
		}
		if !eoFilled(bag[conf.DirectionKey]) {
			return eoValidationError(map[string]string{conf.DirectionKey: i18n.T(ctx, "eo_noncoop_direction_missing")})
		}
		bag[conf.RecorderKey] = actor.ID.String()
		bag[conf.RecordedKey] = eoSLANow().UTC().Format(time.RFC3339)
		bag[conf.StatusKey] = eoNonCoopHEDirected
	}
	raw, err := json.Marshal(bag)
	if err != nil {
		return fmt.Errorf("%s: encode values: %w", EONonCoopMeetingKey, err)
	}
	rec.Values = raw
	return nil
}

func (c *eoNonCoopMeetingCapability) CheckUpdate(ctx context.Context, read EOCapabilityReader, rec *models.EORecord, before, after, submitted map[string]any, cfg datatypes.JSON) (map[string]string, error) {
	conf, err := eoParseNonCoopMeeting(cfg)
	if err != nil {
		return nil, err
	}
	errs := map[string]string{}
	for _, k := range conf.caseKeys() {
		if _, sent := submitted[k]; sent && eoComparable(before[k]) != eoComparable(after[k]) {
			errs[k] = i18n.T(ctx, "eo_noncoop_meeting_by_step")
		}
	}
	return errs, nil
}
