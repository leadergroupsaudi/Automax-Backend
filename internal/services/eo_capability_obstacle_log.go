package services

import (
	"context"
	"fmt"
	"strings"

	"github.com/automax/backend/internal/models"
	"github.com/automax/backend/internal/repository"
	"github.com/automax/backend/pkg/i18n"
	"github.com/google/uuid"
	"gorm.io/datatypes"
)

const (
	EOObstacleLogKey        = "obstacle_log"
	eoObstacleLogClosedKey  = "record"
	eoObstacleLogCommentKey = "comment"
)

type eoObstacleLogConfig struct {
	ClosedStates      []string `json:"closed_states"`
	ActionTransitions []string `json:"action_transitions"`
	ActionKey         string   `json:"action_key"`
	DetailsKey        string   `json:"details_key"`
	MinDetails        int      `json:"min_details"`
}

type eoObstacleLogCapability struct {
	eoConfigOnlyCapability
}

func NewEOObstacleLogCapability() Capability {
	return &eoObstacleLogCapability{eoConfigOnlyCapability{key: EOObstacleLogKey, parse: func(cfg datatypes.JSON) error {
		_, err := eoParseObstacleLog(cfg)
		return err
	}}}
}

func eoParseObstacleLog(cfg datatypes.JSON) (eoObstacleLogConfig, error) {
	var conf eoObstacleLogConfig
	if err := eoDecodeStrict(cfg, EOObstacleLogKey, &conf); err != nil {
		return conf, err
	}
	if len(conf.ClosedStates) == 0 || len(conf.ActionTransitions) == 0 || conf.ActionKey == "" || conf.DetailsKey == "" {
		return conf, fmt.Errorf("%s: config needs closed_states, action_transitions, action_key and details_key", EOObstacleLogKey)
	}
	return conf, nil
}

func (c *eoObstacleLogCapability) Validate(ctx context.Context, read EOCapabilityReader, rec *models.EORecord, cfg datatypes.JSON) (map[string]string, error) {
	conf, err := eoParseObstacleLog(cfg)
	if err != nil || rec == nil || eoIsSystemRun(ctx) || eoInTransition(ctx, rec.ID) {
		return nil, err
	}
	prior, err := read.Record(ctx, rec.ID)
	if err != nil {
		return nil, fmt.Errorf("%s: read stored obstacle: %w", EOObstacleLogKey, err)
	}
	var stored any
	if prior != nil {
		code, err := read.StateCode(ctx, prior.StateID)
		if err != nil {
			return nil, fmt.Errorf("%s: read obstacle state: %w", EOObstacleLogKey, err)
		}
		if eoHas(conf.ClosedStates, code) {
			return map[string]string{eoObstacleLogClosedKey: i18n.Tf(ctx, "eo_obstacle_closed", prior.Reference)}, nil
		}
		stored = eoFlattenStored(prior)[conf.ActionKey]
	}
	action := eoFlattenStored(rec)[conf.ActionKey]
	if eoValuesEqual(action, stored) || (eoIsEmpty(action) && eoIsEmpty(stored)) {
		return nil, nil
	}
	return map[string]string{conf.ActionKey: i18n.T(ctx, "eo_obstacle_action_by_step")}, nil
}

func (c *eoObstacleLogCapability) OnTransition(ctx context.Context, read EOCapabilityReader, rec *models.EORecord, t *models.WorkflowTransition, cfg datatypes.JSON) error {
	conf, err := eoParseObstacleLog(cfg)
	if err != nil || rec == nil || t == nil || !eoHas(conf.ActionTransitions, t.Code) {
		return err
	}
	details, _ := eoFlattenStored(rec)[conf.DetailsKey].(string)
	if len([]rune(strings.TrimSpace(details))) < conf.MinDetails {
		return eoValidationError(map[string]string{eoObstacleLogCommentKey: i18n.Tf(ctx, "eo_obstacle_details_short", conf.MinDetails)})
	}
	return nil
}

func eoObstacleCommentRule(caps []EOEnabledCapability, transitionCode string) (int, string) {
	cfg, ok := eoCapabilityConfig(caps, EOObstacleLogKey)
	if !ok {
		return 0, ""
	}
	conf, err := eoParseObstacleLog(cfg)
	if err != nil || !eoHas(conf.ActionTransitions, transitionCode) {
		return 0, ""
	}
	return conf.MinDetails, conf.DetailsKey
}

func EOClosedObstacleMessage(ctx context.Context, records repository.EORecordRepository, types repository.EORecordTypeRepository, rec *models.EORecord) (string, error) {
	if types == nil || rec == nil || rec.StateID == nil {
		return "", nil
	}
	t, err := types.GetByID(ctx, rec.RecordTypeID)
	if err != nil || t == nil {
		return "", err
	}
	caps, err := CapabilitiesFor(t)
	if err != nil {
		return "", err
	}
	cfg, ok := eoCapabilityConfig(caps, EOObstacleLogKey)
	if !ok {
		return "", nil
	}
	conf, err := eoParseObstacleLog(cfg)
	if err != nil {
		return "", err
	}
	codes, err := records.StateCodes(ctx, []uuid.UUID{*rec.StateID})
	if err != nil {
		return "", err
	}
	if !eoHas(conf.ClosedStates, codes[*rec.StateID]) {
		return "", nil
	}
	return i18n.Tf(ctx, "eo_obstacle_closed", rec.Reference), nil
}
