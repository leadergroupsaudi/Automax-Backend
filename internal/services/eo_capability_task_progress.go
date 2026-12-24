package services

import (
	"context"
	"fmt"
	"log"
	"math"
	"strconv"

	"github.com/automax/backend/internal/models"
	"github.com/automax/backend/internal/repository"
	"github.com/automax/backend/pkg/i18n"
	"github.com/google/uuid"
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
	EntryStates     []string `json:"entry_states"`
	NotStarted      []string `json:"not_started_states"`
	EvidenceKey     string   `json:"evidence_key"`
	FullValue       float64  `json:"full_value"`
	DoneTransitions []string `json:"done_transitions"`
	CloseTransition string   `json:"close_transition"`
	SilentSteps     []string `json:"silent_transitions"`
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
	if (conf.EvidenceKey != "" || len(conf.DoneTransitions) > 0 || conf.CloseTransition != "") && conf.FullValue <= 0 {
		return conf, fmt.Errorf("%s: evidence_key, done_transitions and close_transition need a positive full_value", EOTaskProgressKey)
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

	if len(conf.EntryStates) > 0 {
		code := ""
		if prior != nil {
			if code, err = read.StateCode(ctx, prior.StateID); err != nil {
				return nil, fmt.Errorf("%s: read task state: %w", EOTaskProgressKey, err)
			}
		}
		if !eoHas(conf.EntryStates, code) {
			notStarted := prior == nil || eoHas(conf.NotStarted, code)
			cleared := notStarted && (eoIsEmpty(value) || (isNumber && n == 0))
			if changed && !cleared {
				errs[conf.ProgressKey] = eoTaskEntryMessage(ctx, notStarted, "eo_task_progress_not_started", "eo_task_progress_ended")
			}
			if conf.EvidenceKey != "" && eoComparable(before[conf.EvidenceKey]) != eoComparable(values[conf.EvidenceKey]) &&
				!(notStarted && eoIsEmpty(values[conf.EvidenceKey])) {
				errs[conf.EvidenceKey] = eoTaskEntryMessage(ctx, notStarted, "eo_task_evidence_not_started", "eo_task_evidence_ended")
			}
			return errs, nil
		}
	}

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

func eoTaskEntryMessage(ctx context.Context, notStarted bool, notStartedKey, endedKey string) string {
	if notStarted {
		return i18n.T(ctx, notStartedKey)
	}
	return i18n.T(ctx, endedKey)
}

func EOTaskUploadLockedMessage(ctx context.Context, records repository.EORecordRepository, types repository.EORecordTypeRepository, rec *models.EORecord) (string, error) {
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
	cfg, ok := eoCapabilityConfig(caps, EOTaskProgressKey)
	if !ok {
		return "", nil
	}
	conf, err := eoParseTaskProgress(cfg)
	if err != nil || conf.EvidenceKey == "" || len(conf.EntryStates) == 0 {
		return "", err
	}
	codes, err := records.StateCodes(ctx, []uuid.UUID{*rec.StateID})
	if err != nil {
		return "", err
	}
	code := codes[*rec.StateID]
	if eoHas(conf.EntryStates, code) {
		return "", nil
	}
	return eoTaskEntryMessage(ctx, eoHas(conf.NotStarted, code), "eo_task_evidence_not_started", "eo_task_evidence_ended"), nil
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

type eoUnverifiedCloseCtxKey struct{}

func eoIsUnverifiedClose(ctx context.Context) bool {
	v, _ := ctx.Value(eoUnverifiedCloseCtxKey{}).(bool)
	return v
}

func (s *eoTransitionService) closeFullTask(ctx context.Context, caps []EOEnabledCapability, rec *models.EORecord, actor *models.User) {
	cfg, ok := eoCapabilityConfig(caps, EOTaskProgressKey)
	if !ok {
		return
	}
	conf, err := eoParseTaskProgress(cfg)
	if err != nil || conf.CloseTransition == "" {
		return
	}
	if n, ok := eoFloat(eoFlattenStored(rec)[conf.ProgressKey]); !ok || n < conf.FullValue {
		return
	}
	tr, err := s.transitionFrom(ctx, rec, conf.CloseTransition)
	if err != nil {
		log.Printf("eo: task %s: close at full progress: %v", rec.Reference, err)
		return
	}
	if tr == nil {
		return
	}
	note := fmt.Sprintf("Closed automatically because Actual %% reached %s.", strconv.FormatFloat(conf.FullValue, 'f', -1, 64))
	moved, err := s.runSystem(context.WithValue(ctx, eoUnverifiedCloseCtxKey{}, true), rec, conf.CloseTransition, actor, note)
	if err != nil {
		log.Printf("eo: task %s: close at full progress: %v", rec.Reference, err)
		return
	}
	if moved != nil {
		*rec = *moved
	}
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

func eoSilentTransition(caps []EOEnabledCapability, transitionCode string) bool {
	if cfg, ok := eoCapabilityConfig(caps, EOTaskProgressKey); ok {
		if conf, err := eoParseTaskProgress(cfg); err == nil && eoHas(conf.SilentSteps, transitionCode) {
			return true
		}
	}
	if cfg, ok := eoCapabilityConfig(caps, EOPlanTasksKey); ok {
		if conf, err := eoParsePlanTasks(cfg); err == nil && eoHas(conf.SilentSteps, transitionCode) {
			return true
		}
	}
	return false
}
