package services

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/automax/backend/internal/models"
	"github.com/automax/backend/pkg/i18n"
	"github.com/google/uuid"
	"gorm.io/datatypes"
)

const (
	EOPlanTasksKey        = "plan_tasks"
	eoPlanTasksErrorKey   = "tasks"
	eoPlanTasksFrozenKey  = "record"
	eoPlanReasonErrorKey  = "comment"
	eoMilestoneSeparator  = "|"
	eoMilestoneDateLayout = "2006-01-02"
)

type eoPlanTasksConfig struct {
	TaskTypeKey       string            `json:"task_type_key"`
	AssignmentTypeKey string            `json:"assignment_type_key"`
	PlanKey           string            `json:"plan_key"`
	SubmitTransitions []string          `json:"submit_transitions"`
	MilestonesKey     string            `json:"milestones_key"`
	RejectTransitions []string          `json:"reject_transitions"`
	ReasonKey         string            `json:"reason_key"`
	MinReason         int               `json:"min_reason"`
	FrozenStates      []string          `json:"frozen_states"`
	FrozenMessageKeys map[string]string `json:"frozen_message_keys"`
	TaskRejectCode    string            `json:"task_reject_transition"`
	SilentSteps       []string          `json:"silent_transitions"`
}

type eoPlanTasksCapability struct {
	eoConfigOnlyCapability
}

func NewEOPlanTasksCapability() Capability {
	return &eoPlanTasksCapability{eoConfigOnlyCapability{key: EOPlanTasksKey, parse: func(cfg datatypes.JSON) error {
		_, err := eoParsePlanTasks(cfg)
		return err
	}}}
}

func eoParsePlanTasks(cfg datatypes.JSON) (eoPlanTasksConfig, error) {
	var conf eoPlanTasksConfig
	if err := eoDecodeStrict(cfg, EOPlanTasksKey, &conf); err != nil {
		return conf, err
	}
	if conf.TaskTypeKey == "" || conf.AssignmentTypeKey == "" || conf.PlanKey == "" {
		return conf, fmt.Errorf("%s: config needs task_type_key, assignment_type_key and plan_key", EOPlanTasksKey)
	}
	return conf, nil
}

type eoMilestone struct {
	Name   string
	Target *time.Time
}

func eoParseMilestones(v any) ([]eoMilestone, []string) {
	text, _ := v.(string)
	var out []eoMilestone
	var bad []string
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		parts := strings.Split(line, eoMilestoneSeparator)
		for i := range parts {
			parts[i] = strings.TrimSpace(parts[i])
		}
		for len(parts) < 5 {
			parts = append(parts, "")
		}
		m := eoMilestone{Name: parts[0]}
		if m.Name == "" || len(parts) > 5 {
			bad = append(bad, line)
			continue
		}
		if parts[1] != "" {
			d, err := time.Parse(eoMilestoneDateLayout, parts[1])
			if err != nil {
				bad = append(bad, line)
				continue
			}
			m.Target = &d
		}
		if parts[2] != "" {
			if n, err := strconv.Atoi(parts[2]); err != nil || n < 1 {
				bad = append(bad, line)
				continue
			}
		}
		if parts[3] != "" {
			if _, err := uuid.Parse(parts[3]); err != nil {
				bad = append(bad, line)
				continue
			}
		}
		out = append(out, m)
	}
	return out, bad
}

func eoMilestoneNames(v any) []string {
	list, _ := eoParseMilestones(v)
	names := make([]string, len(list))
	for i, m := range list {
		names[i] = m.Name
	}
	return names
}

func (c *eoPlanTasksCapability) Validate(ctx context.Context, read EOCapabilityReader, rec *models.EORecord, cfg datatypes.JSON) (map[string]string, error) {
	conf, err := eoParsePlanTasks(cfg)
	if err != nil || rec == nil || eoIsSystemRun(ctx) {
		return nil, err
	}
	values := eoFlattenStored(rec)
	prior, err := read.Record(ctx, rec.ID)
	if err != nil {
		return nil, fmt.Errorf("%s: read stored plan: %w", EOPlanTasksKey, err)
	}
	if prior != nil && len(conf.FrozenStates) > 0 && !eoInTransition(ctx, rec.ID) {
		code, err := read.StateCode(ctx, prior.StateID)
		if err != nil {
			return nil, fmt.Errorf("%s: read plan state: %w", EOPlanTasksKey, err)
		}
		if eoHas(conf.FrozenStates, code) {
			msg := conf.FrozenMessageKeys[code]
			if msg == "" {
				msg = "eo_plan_frozen"
			}
			return map[string]string{eoPlanTasksFrozenKey: i18n.Tf(ctx, msg, prior.Reference)}, nil
		}
	}
	if conf.MilestonesKey == "" {
		return nil, nil
	}
	if prior != nil && eoComparable(eoFlattenStored(prior)[conf.MilestonesKey]) == eoComparable(values[conf.MilestonesKey]) {
		return nil, nil
	}
	list, bad := eoParseMilestones(values[conf.MilestonesKey])
	if len(bad) > 0 {
		return map[string]string{conf.MilestonesKey: i18n.Tf(ctx, "eo_plan_milestone_bad", bad[0])}, nil
	}
	seen := map[string]bool{}
	for _, m := range list {
		k := strings.ToLower(m.Name)
		if seen[k] {
			return map[string]string{conf.MilestonesKey: i18n.Tf(ctx, "eo_plan_milestone_twice", m.Name)}, nil
		}
		seen[k] = true
	}
	return nil, nil
}

func (c *eoPlanTasksCapability) OnTransition(ctx context.Context, read EOCapabilityReader, rec *models.EORecord, t *models.WorkflowTransition, cfg datatypes.JSON) error {
	conf, err := eoParsePlanTasks(cfg)
	if err != nil || t == nil || rec == nil || eoIsSystemRun(ctx) {
		return err
	}
	if eoHas(conf.RejectTransitions, t.Code) && conf.ReasonKey != "" && conf.MinReason > 0 {
		reason := strings.TrimSpace(fmt.Sprint(eoFlattenStored(rec)[conf.ReasonKey]))
		if eoIsEmpty(eoFlattenStored(rec)[conf.ReasonKey]) || len([]rune(reason)) < conf.MinReason {
			return eoValidationError(map[string]string{eoPlanReasonErrorKey: i18n.Tf(ctx, "eo_plan_reason_short", conf.MinReason)})
		}
	}
	if !eoHas(conf.SubmitTransitions, t.Code) {
		return nil
	}
	n, err := eoPlanTaskCount(ctx, read, conf, rec)
	if err != nil {
		return err
	}
	if n > 0 {
		return nil
	}
	return eoValidationError(map[string]string{eoPlanTasksErrorKey: i18n.Tf(ctx, "eo_plan_no_tasks", rec.Reference)})
}

func eoPlanTaskCount(ctx context.Context, read EOCapabilityReader, conf eoPlanTasksConfig, plan *models.EORecord) (int, error) {
	if plan.ParentRecordID == nil {
		return 0, nil
	}
	assignments, err := read.Children(ctx, *plan.ParentRecordID, conf.AssignmentTypeKey)
	if err != nil {
		return 0, fmt.Errorf("%s: read assignments: %w", EOPlanTasksKey, err)
	}
	id := plan.ID.String()
	n := 0
	for i := range assignments {
		tasks, err := read.Children(ctx, assignments[i].ID, conf.TaskTypeKey)
		if err != nil {
			return 0, fmt.Errorf("%s: read tasks: %w", EOPlanTasksKey, err)
		}
		for j := range tasks {
			if eoIDString(eoFlattenStored(&tasks[j])[conf.PlanKey]) == id {
				n++
			}
		}
	}
	return n, nil
}

func eoCommentRule(caps []EOEnabledCapability, transitionCode string) (int, string) {
	if n, key := eoObstacleCommentRule(caps, transitionCode); key != "" {
		return n, key
	}
	if conf, ok := eoClosureRequestOf(caps); ok && conf.MinReason > 0 && eoHas(conf.RejectTransitions, transitionCode) {
		return conf.MinReason, eoClosureReasonKey
	}
	cfg, ok := eoCapabilityConfig(caps, EOPlanTasksKey)
	if !ok {
		return 0, ""
	}
	conf, err := eoParsePlanTasks(cfg)
	if err != nil || !eoHas(conf.RejectTransitions, transitionCode) {
		return 0, ""
	}
	return conf.MinReason, conf.ReasonKey
}
