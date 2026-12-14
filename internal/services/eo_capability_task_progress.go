package services

import (
	"context"
	"fmt"
	"math"
	"strconv"

	"github.com/automax/backend/internal/models"
	"github.com/automax/backend/pkg/i18n"
	"gorm.io/datatypes"
)

const (
	EOTaskProgressKey      = "task_progress"
	eoTaskProgressMaxDepth = 4
)

type eoTaskProgressConfig struct {
	DecisionTypeKey string   `json:"decision_type_key"`
	ProgressKey     string   `json:"progress_key"`
	OpenStates      []string `json:"open_states"`
	EvidenceKey     string   `json:"evidence_key"`
	FullValue       float64  `json:"full_value"`
	DoneTransitions []string `json:"done_transitions"`
}

type eoTaskProgressCapability struct {
	eoConfigOnlyCapability
}

func NewEOTaskProgressCapability() Capability {
	return &eoTaskProgressCapability{eoConfigOnlyCapability{key: EOTaskProgressKey, parse: func(cfg datatypes.JSON) error {
		_, err := eoParseTaskProgress(cfg)
		return err
	}}}
}

func eoParseTaskProgress(cfg datatypes.JSON) (eoTaskProgressConfig, error) {
	var conf eoTaskProgressConfig
	if err := eoDecodeStrict(cfg, EOTaskProgressKey, &conf); err != nil {
		return conf, err
	}
	if conf.DecisionTypeKey == "" || conf.ProgressKey == "" {
		return conf, fmt.Errorf("%s: config needs decision_type_key and progress_key", EOTaskProgressKey)
	}
	if (conf.EvidenceKey != "" || len(conf.DoneTransitions) > 0) && conf.FullValue <= 0 {
		return conf, fmt.Errorf("%s: evidence_key needs a positive full_value", EOTaskProgressKey)
	}
	return conf, nil
}

func (c *eoTaskProgressCapability) Validate(ctx context.Context, read EOCapabilityReader, rec *models.EORecord, cfg datatypes.JSON) (map[string]string, error) {
	conf, err := eoParseTaskProgress(cfg)
	if err != nil || rec == nil || eoIsSystemRun(ctx) {
		return nil, err
	}
	prior, err := read.Record(ctx, rec.ID)
	if err != nil {
		return nil, fmt.Errorf("%s: read stored task: %w", EOTaskProgressKey, err)
	}
	values := eoFlattenStored(rec)
	var before map[string]any
	if prior != nil {
		before = eoFlattenStored(prior)
	}
	value := values[conf.ProgressKey]
	changed := eoComparable(before[conf.ProgressKey]) != eoComparable(value)
	errs := map[string]string{}
	n, isNumber := eoFloat(value)

	if changed && !eoIsEmpty(value) {
		if !isNumber || n < 0 || n > 100 || n != math.Trunc(n) {
			errs[conf.ProgressKey] = i18n.T(ctx, "eo_task_progress_whole")
			return errs, nil
		}
		if len(conf.OpenStates) > 0 && !(prior == nil && n == 0) {
			decision, code, err := c.decisionState(ctx, read, conf, rec)
			if err != nil {
				return nil, err
			}
			if decision != nil && !eoHas(conf.OpenStates, code) {
				errs[conf.ProgressKey] = i18n.Tf(ctx, "eo_task_progress_locked", decision.Reference)
				return errs, nil
			}
		}
	}

	if conf.EvidenceKey != "" && isNumber && n >= conf.FullValue && eoIsEmpty(values[conf.EvidenceKey]) &&
		(changed || eoComparable(before[conf.EvidenceKey]) != eoComparable(values[conf.EvidenceKey])) {
		errs[conf.EvidenceKey] = i18n.T(ctx, "eo_task_evidence_required")
	}
	return errs, nil
}

func (c *eoTaskProgressCapability) OnTransition(ctx context.Context, read EOCapabilityReader, rec *models.EORecord, t *models.WorkflowTransition, cfg datatypes.JSON) error {
	conf, err := eoParseTaskProgress(cfg)
	if err != nil || rec == nil || t == nil || eoIsSystemRun(ctx) || !eoHas(conf.DoneTransitions, t.Code) {
		return err
	}
	n, ok := eoFloat(eoFlattenStored(rec)[conf.ProgressKey])
	if !ok || n < conf.FullValue {
		shown := "0"
		if ok {
			shown = strconv.FormatFloat(n, 'f', -1, 64)
		}
		return eoValidationError(map[string]string{conf.ProgressKey: i18n.Tf(ctx, "eo_task_done_not_full", shown)})
	}
	return nil
}

func (c *eoTaskProgressCapability) decisionState(ctx context.Context, read EOCapabilityReader, conf eoTaskProgressConfig, rec *models.EORecord) (*models.EORecord, string, error) {
	dt, err := read.RecordType(ctx, conf.DecisionTypeKey)
	if err != nil {
		return nil, "", fmt.Errorf("%s: %w", EOTaskProgressKey, err)
	}
	if dt == nil {
		return nil, "", fmt.Errorf("%s: no record type %q", EOTaskProgressKey, conf.DecisionTypeKey)
	}
	next := rec.ParentRecordID
	for depth := 0; next != nil && depth < eoTaskProgressMaxDepth; depth++ {
		anc, err := read.Record(ctx, *next)
		if err != nil {
			return nil, "", fmt.Errorf("%s: read ancestor: %w", EOTaskProgressKey, err)
		}
		if anc == nil {
			return nil, "", nil
		}
		if anc.RecordTypeID == dt.ID {
			code, err := read.StateCode(ctx, anc.StateID)
			if err != nil {
				return nil, "", fmt.Errorf("%s: read decision state: %w", EOTaskProgressKey, err)
			}
			return anc, code, nil
		}
		next = anc.ParentRecordID
	}
	return nil, "", nil
}
