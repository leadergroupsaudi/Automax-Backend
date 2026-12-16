package services

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/automax/backend/internal/models"
	"github.com/automax/backend/pkg/i18n"
	"github.com/google/uuid"
	"gorm.io/datatypes"
)

const (
	EOClosureRequestKey      = "closure_request"
	eoClosureRequestErrorKey = "status"
	eoClosureReasonKey       = "rejection_reason"
)

type eoClosureRequestConfig struct {
	Transitions          []string `json:"transitions"`
	AssignmentTypeKey    string   `json:"assignment_type_key"`
	TaskTypeKey          string   `json:"task_type_key"`
	ObstacleTypeKey      string   `json:"obstacle_type_key"`
	ObstacleClosedStates []string `json:"obstacle_closed_states"`
	ProgressKey          string   `json:"progress_key"`
	FullValue            float64  `json:"full_value"`
	DateKey              string   `json:"date_key"`
	PlanRequiredKey      string   `json:"plan_required_key"`
	PlanRequiredValues   []string `json:"plan_required_values"`
	KindKey              string   `json:"kind_key"`
	PlanKinds            []string `json:"plan_kinds"`
	SkipTaskStates       []string `json:"skip_task_states"`
	AssignmentDoneStates []string `json:"assignment_done_states"`
	RejectTransitions    []string `json:"reject_transitions"`
	MinReason            int      `json:"min_reason"`
	CloseTransitions     []string `json:"close_transitions"`
	TaskCloseTransition  string   `json:"task_close_transition"`
}

type eoClosureRequestCapability struct {
	eoConfigOnlyCapability
}

func NewEOClosureRequestCapability() Capability {
	return &eoClosureRequestCapability{eoConfigOnlyCapability{key: EOClosureRequestKey, parse: func(cfg datatypes.JSON) error {
		_, err := eoParseClosureRequest(cfg)
		return err
	}}}
}

func eoParseClosureRequest(cfg datatypes.JSON) (eoClosureRequestConfig, error) {
	var conf eoClosureRequestConfig
	if err := eoDecodeStrict(cfg, EOClosureRequestKey, &conf); err != nil {
		return conf, err
	}
	if len(conf.Transitions) == 0 || conf.AssignmentTypeKey == "" || conf.TaskTypeKey == "" || conf.ProgressKey == "" || conf.FullValue <= 0 {
		return conf, fmt.Errorf("%s: config needs transitions, assignment_type_key, task_type_key, progress_key and a positive full_value", EOClosureRequestKey)
	}
	return conf, nil
}

func (c *eoClosureRequestCapability) OnTransition(ctx context.Context, read EOCapabilityReader, rec *models.EORecord, t *models.WorkflowTransition, cfg datatypes.JSON) error {
	conf, err := eoParseClosureRequest(cfg)
	if err != nil || t == nil || rec == nil || eoIsSystemRun(ctx) {
		return err
	}
	if eoHas(conf.RejectTransitions, t.Code) && len([]rune(strings.TrimSpace(eoTransitionComment(ctx)))) < conf.MinReason {
		return eoValidationError(map[string]string{"comment": i18n.Tf(ctx, "eo_closure_reason_short", conf.MinReason)})
	}
	if !eoHas(conf.Transitions, t.Code) {
		return nil
	}
	assignments, err := read.Children(ctx, rec.ID, conf.AssignmentTypeKey)
	if err != nil {
		return fmt.Errorf("%s: read assignments: %w", EOClosureRequestKey, err)
	}
	var pending []models.EORecord
	var lastClosed *time.Time
	total := 0
	for i := range assignments {
		tasks, err := read.Children(ctx, assignments[i].ID, conf.TaskTypeKey)
		if err != nil {
			return fmt.Errorf("%s: read tasks: %w", EOClosureRequestKey, err)
		}
		if len(conf.SkipTaskStates) > 0 {
			kept := tasks[:0:0]
			for j := range tasks {
				code, err := read.StateCode(ctx, tasks[j].StateID)
				if err != nil {
					return fmt.Errorf("%s: read task state: %w", EOClosureRequestKey, err)
				}
				if !eoHas(conf.SkipTaskStates, code) {
					kept = append(kept, tasks[j])
				}
			}
			tasks = kept
		}
		total += len(tasks)
		short := false
		for j := range tasks {
			if n, ok := eoFloat(eoFlattenStored(&tasks[j])[conf.ProgressKey]); !ok || n < conf.FullValue {
				short = true
			}
			if cl := tasks[j].ClosedAt; cl != nil && (lastClosed == nil || cl.After(*lastClosed)) {
				lastClosed = cl
			}
		}
		if !short {
			continue
		}
		blocked, err := c.hasOpenObstacle(ctx, read, conf, assignments[i].ID)
		if err != nil {
			return err
		}
		if !blocked {
			pending = append(pending, assignments[i])
		}
	}
	if total == 0 {
		return eoValidationError(map[string]string{eoClosureRequestErrorKey: i18n.Tf(ctx, "eo_closure_no_tasks", rec.Reference)})
	}
	if len(pending) > 0 {
		return eoValidationError(map[string]string{eoClosureRequestErrorKey: i18n.Tf(ctx, "eo_closure_tasks_short", eoRefs(pending))})
	}
	if len(conf.AssignmentDoneStates) > 0 {
		var open []models.EORecord
		for i := range assignments {
			code, err := read.StateCode(ctx, assignments[i].StateID)
			if err != nil {
				return fmt.Errorf("%s: read assignment state: %w", EOClosureRequestKey, err)
			}
			if !eoHas(conf.AssignmentDoneStates, code) {
				open = append(open, assignments[i])
			}
		}
		if len(open) > 0 {
			return eoValidationError(map[string]string{eoClosureRequestErrorKey: i18n.Tf(ctx, "eo_closure_assignments_open", eoRefs(open))})
		}
	}
	if conf.DateKey == "" {
		return nil
	}
	values := eoFlattenStored(rec)
	if eoClosurePlanned(conf, values) {
		day := time.Now().In(eoDateRuleLocation)
		if lastClosed != nil {
			day = lastClosed.In(eoDateRuleLocation)
		}
		return eoValidationError(eoApplyValues(rec, map[string]any{conf.DateKey: day.Format("2006-01-02")}))
	}
	if eoIsEmpty(values[conf.DateKey]) {
		return eoValidationError(map[string]string{conf.DateKey: i18n.T(ctx, "eo_closure_date_missing")})
	}
	return nil
}

func eoClosureRequestOf(caps []EOEnabledCapability) (eoClosureRequestConfig, bool) {
	cfg, ok := eoCapabilityConfig(caps, EOClosureRequestKey)
	if !ok {
		return eoClosureRequestConfig{}, false
	}
	conf, err := eoParseClosureRequest(cfg)
	return conf, err == nil
}

func eoClosureAutoKeys(caps []EOEnabledCapability, rec *models.EORecord, code string) []string {
	conf, ok := eoClosureRequestOf(caps)
	if !ok || rec == nil || conf.DateKey == "" || !eoHas(conf.Transitions, code) || !eoClosurePlanned(conf, eoFlattenStored(rec)) {
		return nil
	}
	return []string{conf.DateKey}
}

func eoClosureAutoValues(ctx context.Context, read EOCapabilityReader, caps []EOEnabledCapability, rec *models.EORecord, code string) (map[string]any, error) {
	if len(eoClosureAutoKeys(caps, rec, code)) == 0 {
		return nil, nil
	}
	conf, _ := eoClosureRequestOf(caps)
	assignments, err := read.Children(ctx, rec.ID, conf.AssignmentTypeKey)
	if err != nil {
		return nil, fmt.Errorf("%s: read assignments: %w", EOClosureRequestKey, err)
	}
	var last *time.Time
	for i := range assignments {
		tasks, err := read.Children(ctx, assignments[i].ID, conf.TaskTypeKey)
		if err != nil {
			return nil, fmt.Errorf("%s: read tasks: %w", EOClosureRequestKey, err)
		}
		for j := range tasks {
			if len(conf.SkipTaskStates) > 0 {
				code, err := read.StateCode(ctx, tasks[j].StateID)
				if err != nil {
					return nil, fmt.Errorf("%s: read task state: %w", EOClosureRequestKey, err)
				}
				if eoHas(conf.SkipTaskStates, code) {
					continue
				}
			}
			if cl := tasks[j].ClosedAt; cl != nil && (last == nil || cl.After(*last)) {
				last = cl
			}
		}
	}
	day := time.Now().In(eoDateRuleLocation)
	if last != nil {
		day = last.In(eoDateRuleLocation)
	}
	return map[string]any{conf.DateKey: day.Format("2006-01-02")}, nil
}

func eoClosureOffered(ctx context.Context, read EOCapabilityReader, caps []EOEnabledCapability, rec *models.EORecord, code string) (bool, error) {
	conf, ok := eoClosureRequestOf(caps)
	if !ok || rec == nil || !eoHas(conf.Transitions, code) {
		return true, nil
	}
	assignments, err := read.Children(ctx, rec.ID, conf.AssignmentTypeKey)
	if err != nil {
		return false, fmt.Errorf("%s: read assignments: %w", EOClosureRequestKey, err)
	}
	for i := range assignments {
		tasks, err := read.Children(ctx, assignments[i].ID, conf.TaskTypeKey)
		if err != nil {
			return false, fmt.Errorf("%s: read tasks: %w", EOClosureRequestKey, err)
		}
		counted, full := 0, true
		for j := range tasks {
			if len(conf.SkipTaskStates) > 0 {
				state, err := read.StateCode(ctx, tasks[j].StateID)
				if err != nil {
					return false, fmt.Errorf("%s: read task state: %w", EOClosureRequestKey, err)
				}
				if eoHas(conf.SkipTaskStates, state) {
					continue
				}
			}
			counted++
			if n, ok := eoFloat(eoFlattenStored(&tasks[j])[conf.ProgressKey]); !ok || n < conf.FullValue {
				full = false
				break
			}
		}
		if counted > 0 && full {
			return true, nil
		}
	}
	return false, nil
}

func eoClosurePlanned(conf eoClosureRequestConfig, values map[string]any) bool {
	if conf.KindKey != "" && len(conf.PlanKinds) > 0 {
		kind := strings.TrimSpace(fmt.Sprint(values[conf.KindKey]))
		if !eoHas(conf.PlanKinds, kind) {
			return false
		}
	}
	return conf.PlanRequiredKey != "" && eoPlanNeeded(conf.PlanRequiredValues, values[conf.PlanRequiredKey])
}

func (c *eoClosureRequestCapability) hasOpenObstacle(ctx context.Context, read EOCapabilityReader, conf eoClosureRequestConfig, assignmentID uuid.UUID) (bool, error) {
	if conf.ObstacleTypeKey == "" {
		return false, nil
	}
	obstacles, err := read.Children(ctx, assignmentID, conf.ObstacleTypeKey)
	if err != nil {
		return false, fmt.Errorf("%s: read obstacles: %w", EOClosureRequestKey, err)
	}
	for i := range obstacles {
		code, err := read.StateCode(ctx, obstacles[i].StateID)
		if err != nil {
			return false, fmt.Errorf("%s: read obstacle state: %w", EOClosureRequestKey, err)
		}
		if !eoHas(conf.ObstacleClosedStates, code) {
			return true, nil
		}
	}
	return false, nil
}
