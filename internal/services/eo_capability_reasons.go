package services

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/automax/backend/internal/models"
	"github.com/automax/backend/pkg/i18n"
	"github.com/google/uuid"
	"gorm.io/datatypes"
)

const (
	EOLateReasonKey      = "late_reason"
	EOReasonedChangesKey = "reasoned_changes"
)

type eoUpdateGuard interface {
	CheckUpdate(ctx context.Context, read EOCapabilityReader, rec *models.EORecord, before, after, submitted map[string]any, cfg datatypes.JSON) (map[string]string, error)
}

func eoCapabilitiesCheckUpdate(ctx context.Context, read EOCapabilityReader, caps []EOEnabledCapability, rec *models.EORecord, before, after, submitted map[string]any) (map[string]string, error) {
	out := map[string]string{}
	if eoIsSystemRun(ctx) {
		return out, nil
	}
	for _, c := range caps {
		guard, ok := c.Capability.(eoUpdateGuard)
		if !ok {
			continue
		}
		errs, err := guard.CheckUpdate(ctx, read, rec, before, after, submitted, c.Config)
		if err != nil {
			return nil, fmt.Errorf("capability %q: %w", c.Key(), err)
		}
		out = eoMergeFieldErrors(out, errs)
	}
	return out, nil
}

func eoDecodeConfig(cfg datatypes.JSON, into any) error {
	if len(bytes.TrimSpace(cfg)) == 0 {
		return fmt.Errorf("config is required")
	}
	dec := json.NewDecoder(bytes.NewReader(cfg))
	dec.DisallowUnknownFields()
	return dec.Decode(into)
}

func eoFilled(v any) bool {
	if v == nil {
		return false
	}
	if s, ok := v.(string); ok {
		return strings.TrimSpace(s) != ""
	}
	return true
}

func EORecordLate(rec *models.EORecord) bool {
	if rec == nil || rec.DueDate == nil || rec.ClosedAt != nil {
		return false
	}
	return eoSLANow().UTC().Format("2006-01-02") > eoDueDay(rec.DueDate)
}

type eoLateReasonConfig struct {
	ReasonKey      string   `json:"reason_key"`
	ActionKey      string   `json:"action_key"`
	Transitions    []string `json:"transitions"`
	AllTransitions bool     `json:"all_transitions"`
}

type eoLateReasonCapability struct {
	eoConfigOnlyCapability
}

func NewEOLateReasonCapability() Capability {
	return &eoLateReasonCapability{eoConfigOnlyCapability{key: EOLateReasonKey, parse: func(cfg datatypes.JSON) error {
		_, err := eoParseLateReason(cfg)
		return err
	}}}
}

func eoParseLateReason(cfg datatypes.JSON) (eoLateReasonConfig, error) {
	var conf eoLateReasonConfig
	if err := eoDecodeConfig(cfg, &conf); err != nil {
		return conf, fmt.Errorf("%s: %w", EOLateReasonKey, err)
	}
	if conf.ReasonKey == "" || conf.ActionKey == "" {
		return conf, fmt.Errorf("%s: reason_key and action_key are required", EOLateReasonKey)
	}
	return conf, nil
}

func eoLateReasonErrors(ctx context.Context, conf eoLateReasonConfig, rec *models.EORecord, values map[string]any) map[string]string {
	if !EORecordLate(rec) {
		return nil
	}
	day := eoDueDay(rec.DueDate)
	errs := map[string]string{}
	if !eoFilled(values[conf.ReasonKey]) {
		errs[conf.ReasonKey] = i18n.Tf(ctx, "eo_late_reason_missing", day)
	}
	if !eoFilled(values[conf.ActionKey]) {
		errs[conf.ActionKey] = i18n.Tf(ctx, "eo_late_action_missing", day)
	}
	return errs
}

func (c *eoLateReasonCapability) CheckUpdate(ctx context.Context, read EOCapabilityReader, rec *models.EORecord, before, after, submitted map[string]any, cfg datatypes.JSON) (map[string]string, error) {
	conf, err := eoParseLateReason(cfg)
	if err != nil {
		return nil, err
	}
	return eoLateReasonErrors(ctx, conf, rec, after), nil
}

func (c *eoLateReasonCapability) OnTransition(ctx context.Context, read EOCapabilityReader, rec *models.EORecord, t *models.WorkflowTransition, cfg datatypes.JSON) error {
	conf, err := eoParseLateReason(cfg)
	if err != nil || t == nil || eoIsSystemRun(ctx) || (!conf.AllTransitions && !eoHas(conf.Transitions, t.Code)) {
		return err
	}
	return eoValidationError(eoLateReasonErrors(ctx, conf, rec, eoFlattenStored(rec)))
}

type eoReasonedChangesConfig struct {
	ReasonKey    string   `json:"reason_key"`
	DateKeys     []string `json:"date_keys"`
	OwnerKeys    []string `json:"owner_keys"`
	ScopeKeys    []string `json:"scope_keys"`
	WaiveLinkKey string   `json:"waive_link_key"`
	WaiveStates  []string `json:"waive_states"`
	WaiveOwn     []string `json:"waive_own_states"`
}

type eoReasonedChangesCapability struct {
	eoConfigOnlyCapability
}

func NewEOReasonedChangesCapability() Capability {
	return &eoReasonedChangesCapability{eoConfigOnlyCapability{key: EOReasonedChangesKey, parse: func(cfg datatypes.JSON) error {
		_, err := eoParseReasonedChanges(cfg)
		return err
	}}}
}

func eoParseReasonedChanges(cfg datatypes.JSON) (eoReasonedChangesConfig, error) {
	var conf eoReasonedChangesConfig
	if err := eoDecodeConfig(cfg, &conf); err != nil {
		return conf, fmt.Errorf("%s: %w", EOReasonedChangesKey, err)
	}
	if conf.ReasonKey == "" || len(conf.DateKeys)+len(conf.OwnerKeys)+len(conf.ScopeKeys) == 0 {
		return conf, fmt.Errorf("%s: reason_key and at least one watched key are required", EOReasonedChangesKey)
	}
	return conf, nil
}

func eoComparable(v any) string {
	switch x := v.(type) {
	case nil:
		return ""
	case string:
		s := strings.TrimSpace(x)
		if t, err := time.Parse(time.RFC3339, s); err == nil {
			return t.UTC().Format("2006-01-02")
		}
		if len(s) >= 10 {
			if t, err := time.Parse("2006-01-02", s[:10]); err == nil && (len(s) == 10 || s[10] == 'T' || s[10] == ' ') {
				return t.Format("2006-01-02")
			}
		}
		return s
	case time.Time:
		return x.UTC().Format("2006-01-02")
	case *time.Time:
		if x == nil {
			return ""
		}
		return x.UTC().Format("2006-01-02")
	}
	b, _ := json.Marshal(v)
	return string(b)
}

func (c *eoReasonedChangesCapability) CheckUpdate(ctx context.Context, read EOCapabilityReader, rec *models.EORecord, before, after, submitted map[string]any, cfg datatypes.JSON) (map[string]string, error) {
	conf, err := eoParseReasonedChanges(cfg)
	if err != nil {
		return nil, err
	}
	var changed []string
	for _, group := range []struct {
		keys []string
		key  string
	}{{conf.DateKeys, "eo_change_kind_date"}, {conf.OwnerKeys, "eo_change_kind_owner"}, {conf.ScopeKeys, "eo_change_kind_scope"}} {
		for _, k := range group.keys {
			old := eoComparable(before[k])
			if old != "" && old != eoComparable(after[k]) {
				changed = append(changed, i18n.T(ctx, group.key))
				break
			}
		}
	}
	if len(changed) == 0 {
		return nil, nil
	}
	waived, err := eoReasonWaived(ctx, read, conf, rec, before)
	if err != nil || waived {
		return nil, err
	}
	given := submitted[conf.ReasonKey]
	if eoFilled(given) && eoComparable(given) != eoComparable(before[conf.ReasonKey]) {
		return nil, nil
	}
	return map[string]string{conf.ReasonKey: i18n.Tf(ctx, "eo_change_reason_missing", strings.Join(changed, i18n.T(ctx, "eo_change_kind_join")))}, nil
}

func eoReasonWaived(ctx context.Context, read EOCapabilityReader, conf eoReasonedChangesConfig, rec *models.EORecord, before map[string]any) (bool, error) {
	if read == nil {
		return false, nil
	}
	if len(conf.WaiveOwn) > 0 && rec != nil {
		code, err := read.StateCode(ctx, rec.StateID)
		if err != nil {
			return false, fmt.Errorf("%s: read state of %s: %w", EOReasonedChangesKey, rec.Reference, err)
		}
		if eoHas(conf.WaiveOwn, code) {
			return true, nil
		}
	}
	if conf.WaiveLinkKey == "" || len(conf.WaiveStates) == 0 {
		return false, nil
	}
	id, err := uuid.Parse(eoIDString(before[conf.WaiveLinkKey]))
	if err != nil {
		return false, nil
	}
	linked, err := read.Record(ctx, id)
	if err != nil || linked == nil {
		return false, err
	}
	code, err := read.StateCode(ctx, linked.StateID)
	if err != nil {
		return false, fmt.Errorf("%s: read state of %s: %w", EOReasonedChangesKey, linked.Reference, err)
	}
	return eoHas(conf.WaiveStates, code), nil
}

func eoLateOnlyFieldKeys(caps []EOEnabledCapability, rec *models.EORecord, transitionCode string) map[string]bool {
	if EORecordLate(rec) {
		return nil
	}
	var keys map[string]bool
	for _, c := range caps {
		if c.Key() != EOLateReasonKey {
			continue
		}
		var conf eoLateReasonConfig
		if err := eoDecodeConfig(c.Config, &conf); err != nil {
			continue
		}
		for _, code := range conf.Transitions {
			if code != transitionCode {
				continue
			}
			if keys == nil {
				keys = map[string]bool{}
			}
			for _, k := range []string{conf.ReasonKey, conf.ActionKey} {
				if k != "" {
					keys[k] = true
				}
			}
		}
	}
	return keys
}

func eoWithoutFieldChanges(changes []models.TransitionFieldChange, keys map[string]bool) []models.TransitionFieldChange {
	if len(keys) == 0 {
		return changes
	}
	out := make([]models.TransitionFieldChange, 0, len(changes))
	for _, fc := range changes {
		if !keys[fc.FieldName] {
			out = append(out, fc)
		}
	}
	return out
}
