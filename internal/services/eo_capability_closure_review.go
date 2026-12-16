package services

import (
	"context"
	"fmt"
	"strings"

	"github.com/automax/backend/internal/models"
	"github.com/automax/backend/pkg/i18n"
	"gorm.io/datatypes"
)

const (
	EOClosureReviewKey    = "closure_review"
	eoClosureReviewPassed = "verified"
	eoClosureReviewFailed = "not_verified"
)

type eoClosureReviewConfig struct {
	ReviewStates      []string `json:"review_states"`
	VerifyTransitions []string `json:"verify_transitions"`
	FailTransitions   []string `json:"fail_transitions"`
	ReopenTransitions []string `json:"reopen_transitions"`
	DoneTransitions   []string `json:"done_transitions"`
	ResultKey         string   `json:"result_key"`
	NoteKey           string   `json:"note_key"`
	StampKeys         []string `json:"stamp_keys"`
	TaskTypeKey       string   `json:"task_type_key"`
	TaskProgressKey   string   `json:"task_progress_key"`
	TaskFullValue     float64  `json:"task_full_value"`
	TaskSkipStates    []string `json:"task_skip_states"`
	TaskDoneStates    []string `json:"task_done_states"`
}

type eoClosureReviewCapability struct {
	eoConfigOnlyCapability
}

func NewEOClosureReviewCapability() Capability {
	return &eoClosureReviewCapability{eoConfigOnlyCapability{key: EOClosureReviewKey, parse: func(cfg datatypes.JSON) error {
		_, err := eoParseClosureReview(cfg)
		return err
	}}}
}

func eoParseClosureReview(cfg datatypes.JSON) (eoClosureReviewConfig, error) {
	var conf eoClosureReviewConfig
	if err := eoDecodeStrict(cfg, EOClosureReviewKey, &conf); err != nil {
		return conf, err
	}
	if len(conf.ReviewStates) == 0 || len(conf.VerifyTransitions) == 0 || len(conf.FailTransitions) == 0 || conf.ResultKey == "" || conf.NoteKey == "" {
		return conf, fmt.Errorf("%s: config needs review_states, verify_transitions, fail_transitions, result_key and note_key", EOClosureReviewKey)
	}
	if conf.TaskTypeKey != "" && (conf.TaskProgressKey == "" || conf.TaskFullValue <= 0) {
		return conf, fmt.Errorf("%s: task_type_key needs task_progress_key and a positive task_full_value", EOClosureReviewKey)
	}
	return conf, nil
}

func eoClosureUnderReview(ctx context.Context, read EOCapabilityReader, conf eoClosureReviewConfig, rec *models.EORecord) (*models.EORecord, bool, error) {
	if rec.ParentRecordID == nil {
		return nil, false, nil
	}
	parent, err := read.Record(ctx, *rec.ParentRecordID)
	if err != nil || parent == nil {
		return nil, false, err
	}
	code, err := read.StateCode(ctx, parent.StateID)
	if err != nil {
		return nil, false, fmt.Errorf("%s: read parent state: %w", EOClosureReviewKey, err)
	}
	return parent, eoHas(conf.ReviewStates, code), nil
}

func eoClosureReviewOffered(ctx context.Context, read EOCapabilityReader, caps []EOEnabledCapability, rec *models.EORecord, code string) (bool, error) {
	cfg, ok := eoCapabilityConfig(caps, EOClosureReviewKey)
	if !ok || rec == nil {
		return true, nil
	}
	conf, err := eoParseClosureReview(cfg)
	if err != nil {
		return false, err
	}
	review := eoHas(conf.VerifyTransitions, code) || eoHas(conf.FailTransitions, code)
	reopen := eoHas(conf.ReopenTransitions, code)
	if !review && !reopen {
		return true, nil
	}
	_, under, err := eoClosureUnderReview(ctx, read, conf, rec)
	if err != nil {
		return false, err
	}
	return under == review, nil
}

func (c *eoClosureReviewCapability) OnTransition(ctx context.Context, read EOCapabilityReader, rec *models.EORecord, t *models.WorkflowTransition, cfg datatypes.JSON) error {
	conf, err := eoParseClosureReview(cfg)
	if err != nil || rec == nil || t == nil {
		return err
	}
	verify, fail := eoHas(conf.VerifyTransitions, t.Code), eoHas(conf.FailTransitions, t.Code)
	reopen := eoHas(conf.ReopenTransitions, t.Code)
	if (verify || fail || reopen) && !eoIsSystemRun(ctx) {
		parent, under, err := eoClosureUnderReview(ctx, read, conf, rec)
		if err != nil {
			return err
		}
		ref := rec.Reference
		if parent != nil {
			ref = parent.Reference
		}
		if (verify || fail) && !under {
			return eoValidationError(map[string]string{"status": i18n.Tf(ctx, "eo_review_not_requested", ref)})
		}
		if reopen && under {
			return eoValidationError(map[string]string{"status": i18n.Tf(ctx, "eo_review_reject_parent", ref)})
		}
	}
	if eoHas(conf.DoneTransitions, t.Code) && conf.TaskTypeKey != "" && !eoIsSystemRun(ctx) {
		open, err := eoUnfinishedTasks(ctx, read, conf, rec)
		if err != nil {
			return err
		}
		if len(open) > 0 {
			return eoValidationError(map[string]string{"status": i18n.Tf(ctx, "eo_assignment_tasks_open", rec.Reference, eoRefs(open))})
		}
	}
	set := map[string]any{}
	switch {
	case verify:
		set[conf.ResultKey], set[conf.NoteKey] = eoClosureReviewPassed, strings.TrimSpace(eoTransitionComment(ctx))
	case fail:
		set[conf.ResultKey], set[conf.NoteKey] = eoClosureReviewFailed, strings.TrimSpace(eoTransitionComment(ctx))
		for _, key := range conf.StampKeys {
			set[key] = nil
		}
	case eoHas(conf.DoneTransitions, t.Code):
		set[conf.ResultKey], set[conf.NoteKey] = nil, nil
		for _, key := range conf.StampKeys {
			set[key] = nil
		}
	default:
		return nil
	}
	return eoValidationError(eoApplyValues(rec, set))
}

func eoUnfinishedTasks(ctx context.Context, read EOCapabilityReader, conf eoClosureReviewConfig, rec *models.EORecord) ([]models.EORecord, error) {
	tasks, err := read.Children(ctx, rec.ID, conf.TaskTypeKey)
	if err != nil {
		return nil, fmt.Errorf("%s: read tasks: %w", EOClosureReviewKey, err)
	}
	var open []models.EORecord
	for i := range tasks {
		code, err := read.StateCode(ctx, tasks[i].StateID)
		if err != nil {
			return nil, fmt.Errorf("%s: read task state: %w", EOClosureReviewKey, err)
		}
		if eoHas(conf.TaskSkipStates, code) {
			continue
		}
		if len(conf.TaskDoneStates) > 0 && !eoHas(conf.TaskDoneStates, code) {
			open = append(open, tasks[i])
			continue
		}
		if n, ok := eoFloat(eoFlattenStored(&tasks[i])[conf.TaskProgressKey]); !ok || n < conf.TaskFullValue {
			open = append(open, tasks[i])
		}
	}
	return open, nil
}

type eoCommentCtxKey struct{}

func eoWithTransitionComment(ctx context.Context, comment string) context.Context {
	return context.WithValue(ctx, eoCommentCtxKey{}, comment)
}

func eoTransitionComment(ctx context.Context) string {
	s, _ := ctx.Value(eoCommentCtxKey{}).(string)
	return s
}
