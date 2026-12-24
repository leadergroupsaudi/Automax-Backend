package services

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"github.com/automax/backend/pkg/i18n"
	"sort"
	"strings"

	"github.com/automax/backend/internal/models"
	"github.com/automax/backend/internal/repository"
	"github.com/google/uuid"
	"gorm.io/datatypes"
)

const (
	EOBodyManagerKey      = "body_manager"
	EOAssignmentBodiesKey = "assignment_bodies"
	EOTaskPlanKey         = "task_plan"
)

type eoBodyManagerSource interface {
	BodyManager(ctx context.Context, bodyID uuid.UUID) (*uuid.UUID, error)
}

func (d *eoCapabilityReader) BodyManager(ctx context.Context, bodyID uuid.UUID) (*uuid.UUID, error) {
	managers, err := d.records.BodyManagers(ctx, []uuid.UUID{bodyID})
	if err != nil {
		return nil, err
	}
	if m, ok := managers[bodyID]; ok {
		return &m, nil
	}
	return nil, nil
}

func eoIDString(v any) string {
	switch x := v.(type) {
	case nil:
		return ""
	case *uuid.UUID:
		if x == nil {
			return ""
		}
		return x.String()
	case uuid.UUID:
		if x == uuid.Nil {
			return ""
		}
		return x.String()
	case string:
		return strings.TrimSpace(x)
	case map[string]any:
		return eoIDString(x["id"])
	}
	return ""
}

func eoDecodeStrict(cfg datatypes.JSON, key string, out any) error {
	if len(bytes.TrimSpace(cfg)) == 0 {
		return fmt.Errorf("%s: config is required", key)
	}
	dec := json.NewDecoder(bytes.NewReader(cfg))
	dec.DisallowUnknownFields()
	if err := dec.Decode(out); err != nil {
		return fmt.Errorf("%s: bad config: %w", key, err)
	}
	return nil
}

func eoIsNewChild(ctx context.Context, read EOCapabilityReader, rec *models.EORecord, typeKey string) ([]models.EORecord, bool, error) {
	if rec.ParentRecordID == nil {
		return nil, false, nil
	}
	kids, err := read.Children(ctx, *rec.ParentRecordID, typeKey)
	if err != nil {
		return nil, false, err
	}
	for i := range kids {
		if kids[i].ID == rec.ID {
			return kids, false, nil
		}
	}
	return kids, true, nil
}

type eoBodyManagerConfig struct {
	Pairs []struct {
		BodyKey     string `json:"body_key"`
		ManagerKey  string `json:"manager_key"`
		DefaultOnly bool   `json:"default_only"`
	} `json:"pairs"`
}

func eoParseBodyManager(cfg datatypes.JSON) (eoBodyManagerConfig, error) {
	var out eoBodyManagerConfig
	if err := eoDecodeStrict(cfg, EOBodyManagerKey, &out); err != nil {
		return out, err
	}
	if len(out.Pairs) == 0 {
		return out, fmt.Errorf("%s: config names no pairs", EOBodyManagerKey)
	}
	for _, p := range out.Pairs {
		if strings.TrimSpace(p.BodyKey) == "" || strings.TrimSpace(p.ManagerKey) == "" {
			return out, fmt.Errorf("%s: every pair needs body_key and manager_key", EOBodyManagerKey)
		}
	}
	return out, nil
}

type eoBodyManagerCapability struct {
	eoReservesNoKeys
}

func NewEOBodyManagerCapability() Capability { return &eoBodyManagerCapability{} }

func (c *eoBodyManagerCapability) Key() string { return EOBodyManagerKey }

func (c *eoBodyManagerCapability) ValidateWorkflow(cfg datatypes.JSON, wf *models.Workflow) error {
	_, err := eoParseBodyManager(cfg)
	return err
}

func (c *eoBodyManagerCapability) Validate(ctx context.Context, read EOCapabilityReader, rec *models.EORecord, cfg datatypes.JSON) (map[string]string, error) {
	_, err := eoParseBodyManager(cfg)
	return nil, err
}

func (c *eoBodyManagerCapability) OnTransition(ctx context.Context, read EOCapabilityReader, rec *models.EORecord, t *models.WorkflowTransition, cfg datatypes.JSON) error {
	_, err := eoParseBodyManager(cfg)
	return err
}

func (c *eoBodyManagerCapability) Timers(ctx context.Context, read EOCapabilityReader, rec *models.EORecord, cfg datatypes.JSON) ([]models.EOTimer, error) {
	return nil, nil
}

func (c *eoBodyManagerCapability) Derive(ctx context.Context, read EOCapabilityReader, rec *models.EORecord, cfg datatypes.JSON) (map[string]any, error) {
	conf, err := eoParseBodyManager(cfg)
	if err != nil {
		return nil, err
	}
	src, ok := read.(eoBodyManagerSource)
	if !ok {
		return nil, nil
	}
	values := eoFlattenStored(rec)
	var before map[string]any
	out := map[string]any{}
	for _, p := range conf.Pairs {
		if p.DefaultOnly && eoIDString(values[p.ManagerKey]) != "" {
			if before == nil {
				prior, err := read.Record(ctx, rec.ID)
				if err != nil {
					return nil, fmt.Errorf("%s: read stored record: %w", EOBodyManagerKey, err)
				}
				before = map[string]any{}
				if prior != nil {
					before = eoFlattenStored(prior)
				}
			}
			bodyMoved := len(before) > 0 && eoIDString(before[p.BodyKey]) != eoIDString(values[p.BodyKey])
			if !bodyMoved || eoIDString(before[p.ManagerKey]) != eoIDString(values[p.ManagerKey]) {
				continue
			}
		}
		id, err := uuid.Parse(eoIDString(values[p.BodyKey]))
		if err != nil {
			out[p.ManagerKey] = nil
			continue
		}
		manager, err := src.BodyManager(ctx, id)
		if err != nil {
			return nil, fmt.Errorf("%s: read the manager of %s: %w", EOBodyManagerKey, id, err)
		}
		if manager == nil {
			out[p.ManagerKey] = nil
			continue
		}
		out[p.ManagerKey] = manager.String()
	}
	return out, nil
}

type eoAssignmentBodiesConfig struct {
	AssignmentTypeKey string `json:"assignment_type_key"`
	DecisionTypeKey   string `json:"decision_type_key"`
	BodyKey           string `json:"body_key"`
	RoleKey           string `json:"role_key"`
	PrimaryValue      string `json:"primary_value"`
	OwnerKey          string `json:"owner_key"`
	DueKey            string `json:"due_key"`
	DefaultValue      string `json:"default_value"`
}

func eoParseAssignmentBodies(cfg datatypes.JSON) (eoAssignmentBodiesConfig, error) {
	var out eoAssignmentBodiesConfig
	if err := eoDecodeStrict(cfg, EOAssignmentBodiesKey, &out); err != nil {
		return out, err
	}
	if out.AssignmentTypeKey == "" || out.DecisionTypeKey == "" || out.BodyKey == "" ||
		out.RoleKey == "" || out.PrimaryValue == "" || out.OwnerKey == "" {
		return out, fmt.Errorf("%s: config needs assignment_type_key, decision_type_key, body_key, role_key, primary_value and owner_key", EOAssignmentBodiesKey)
	}
	return out, nil
}

type eoAssignmentBodiesCapability struct {
	eoReservesNoKeys
}

func NewEOAssignmentBodiesCapability() Capability { return &eoAssignmentBodiesCapability{} }

func (c *eoAssignmentBodiesCapability) Key() string { return EOAssignmentBodiesKey }

func (c *eoAssignmentBodiesCapability) ValidateWorkflow(cfg datatypes.JSON, wf *models.Workflow) error {
	_, err := eoParseAssignmentBodies(cfg)
	return err
}

func (c *eoAssignmentBodiesCapability) OnTransition(ctx context.Context, read EOCapabilityReader, rec *models.EORecord, t *models.WorkflowTransition, cfg datatypes.JSON) error {
	_, err := eoParseAssignmentBodies(cfg)
	return err
}

func (c *eoAssignmentBodiesCapability) Derive(ctx context.Context, read EOCapabilityReader, rec *models.EORecord, cfg datatypes.JSON) (map[string]any, error) {
	conf, err := eoParseAssignmentBodies(cfg)
	if err != nil || conf.DefaultValue == "" {
		return nil, err
	}
	if v, ok := eoFlattenStored(rec)[conf.RoleKey]; ok && v != nil && strings.TrimSpace(fmt.Sprint(v)) != "" {
		return nil, nil
	}
	return map[string]any{conf.RoleKey: conf.DefaultValue}, nil
}

func (c *eoAssignmentBodiesCapability) Timers(ctx context.Context, read EOCapabilityReader, rec *models.EORecord, cfg datatypes.JSON) ([]models.EOTimer, error) {
	return nil, nil
}

func (c *eoAssignmentBodiesCapability) Validate(ctx context.Context, read EOCapabilityReader, rec *models.EORecord, cfg datatypes.JSON) (map[string]string, error) {
	conf, err := eoParseAssignmentBodies(cfg)
	if err != nil || rec.ParentRecordID == nil {
		return nil, err
	}
	parent, err := read.Record(ctx, *rec.ParentRecordID)
	if err != nil || parent == nil {
		return nil, err
	}
	decisionType, err := read.RecordType(ctx, conf.DecisionTypeKey)
	if err != nil || decisionType == nil || parent.RecordTypeID != decisionType.ID {
		return nil, err
	}
	siblings, isNew, err := eoIsNewChild(ctx, read, rec, conf.AssignmentTypeKey)
	if err != nil {
		return nil, fmt.Errorf("%s: read assignments: %w", EOAssignmentBodiesKey, err)
	}

	values := eoFlattenStored(rec)
	body := eoIDString(values[conf.BodyKey])
	role := strings.TrimSpace(fmt.Sprint(values[conf.RoleKey]))
	owner := eoIDString(eoFlattenStored(parent)[conf.OwnerKey])
	errs := map[string]string{}

	if isNew && body != "" && owner != "" {
		if role == conf.PrimaryValue && body != owner {
			errs[conf.RoleKey] = i18n.Tf(ctx, "eo_assignment_primary_other_body", parent.Reference)
		}
		if role != conf.PrimaryValue && body == owner {
			errs[conf.RoleKey] = i18n.Tf(ctx, "eo_assignment_owner_primary", parent.Reference)
		}
	}
	if conf.DueKey != "" {
		due := eoParseDay(values[conf.DueKey])
		parentDue := eoParseDay(eoFlattenStored(parent)[conf.DueKey])
		if due != nil && parentDue != nil && due.After(*parentDue) {
			errs[conf.DueKey] = i18n.Tf(ctx, "eo_assignment_due_after_parent", parent.Reference, eoDay(parentDue))
		}
	}
	if body != "" {
		for i := range siblings {
			if siblings[i].ID == rec.ID {
				continue
			}
			if eoIDString(eoFlattenStored(&siblings[i])[conf.BodyKey]) == body {
				errs[conf.BodyKey] = i18n.Tf(ctx, "eo_assignment_body_taken", parent.Reference, siblings[i].Reference)
				break
			}
		}
	}
	return errs, nil
}

type eoTaskPlanConfig struct {
	TaskTypeKey        string   `json:"task_type_key"`
	AssignmentTypeKey  string   `json:"assignment_type_key"`
	DecisionTypeKey    string   `json:"decision_type_key"`
	PlanTypeKey        string   `json:"plan_type_key"`
	PlanKey            string   `json:"plan_key"`
	PlanRequiredKey    string   `json:"plan_required_key"`
	PlanRequiredValues []string `json:"plan_required_values"`
	RejectedStates     []string `json:"rejected_states"`
	SequenceKey        string   `json:"sequence_key"`
	ZeroKeys           []string `json:"zero_keys"`
	WholeKeys          []string `json:"whole_keys"`
	LockedStates       []string `json:"locked_states"`
	LockedKeys         []string `json:"locked_keys"`
	MilestoneKey       string   `json:"milestone_key"`
	MilestonesKey      string   `json:"milestones_key"`
	PlannedKeys        []string `json:"planned_required_keys"`
	FillableKeys       []string `json:"fillable_keys"`
	ResponsibleKey     string   `json:"responsible_key"`
	ResponsibleFromKey string   `json:"responsible_from_key"`
	ReferenceKey       string   `json:"reference_key"`
	PlanRejectCode     string   `json:"plan_reject_transition"`
	RejectedLockedKeys []string `json:"rejected_locked_keys"`
}

func eoParseTaskPlan(cfg datatypes.JSON) (eoTaskPlanConfig, error) {
	var out eoTaskPlanConfig
	if err := eoDecodeStrict(cfg, EOTaskPlanKey, &out); err != nil {
		return out, err
	}
	if out.TaskTypeKey == "" || out.AssignmentTypeKey == "" || out.DecisionTypeKey == "" ||
		out.PlanTypeKey == "" || out.PlanKey == "" {
		return out, fmt.Errorf("%s: config needs task_type_key, assignment_type_key, decision_type_key, plan_type_key and plan_key", EOTaskPlanKey)
	}
	return out, nil
}

type eoTaskPlanCapability struct {
	eoReservesNoKeys
}

func (c *eoTaskPlanCapability) Offers(rec *models.EORecord, t *models.WorkflowTransition, cfg datatypes.JSON) (bool, error) {
	conf, err := eoParseTaskPlan(cfg)
	if err != nil || t == nil {
		return err == nil, err
	}
	return conf.PlanRejectCode == "" || t.Code != conf.PlanRejectCode, nil
}

func NewEOTaskPlanCapability() Capability { return &eoTaskPlanCapability{} }

func (c *eoTaskPlanCapability) Key() string { return EOTaskPlanKey }

func (c *eoTaskPlanCapability) ValidateWorkflow(cfg datatypes.JSON, wf *models.Workflow) error {
	_, err := eoParseTaskPlan(cfg)
	return err
}

func (c *eoTaskPlanCapability) OnTransition(ctx context.Context, read EOCapabilityReader, rec *models.EORecord, t *models.WorkflowTransition, cfg datatypes.JSON) error {
	_, err := eoParseTaskPlan(cfg)
	return err
}

func (c *eoTaskPlanCapability) Derive(ctx context.Context, read EOCapabilityReader, rec *models.EORecord, cfg datatypes.JSON) (map[string]any, error) {
	conf, err := eoParseTaskPlan(cfg)
	if err != nil || rec.ParentRecordID == nil || (conf.SequenceKey == "" && len(conf.ZeroKeys) == 0) {
		return nil, err
	}
	parent, err := read.Record(ctx, *rec.ParentRecordID)
	if err != nil || parent == nil {
		return nil, err
	}
	asg, err := read.RecordType(ctx, conf.AssignmentTypeKey)
	if err != nil || asg == nil || parent.RecordTypeID != asg.ID {
		return nil, err
	}
	siblings, isNew, err := eoIsNewChild(ctx, read, rec, conf.TaskTypeKey)
	if err != nil || !isNew {
		return nil, err
	}
	values := eoFlattenStored(rec)
	out := map[string]any{}
	if conf.ResponsibleKey != "" && conf.ResponsibleFromKey != "" && eoIsEmpty(values[conf.ResponsibleKey]) {
		if body := eoIDString(eoFlattenStored(parent)[conf.ResponsibleFromKey]); body != "" {
			out[conf.ResponsibleKey] = body
		}
	}
	for _, key := range conf.ZeroKeys {
		if eoIsEmpty(values[key]) {
			out[key] = 0
		}
	}
	if conf.SequenceKey != "" && eoIsEmpty(values[conf.SequenceKey]) {
		plan := eoIDString(values[conf.PlanKey])
		next := 1
		for i := range siblings {
			sv := eoFlattenStored(&siblings[i])
			if eoIDString(sv[conf.PlanKey]) != plan {
				continue
			}
			if n, ok := eoFloat(sv[conf.SequenceKey]); ok && int(n) >= next {
				next = int(n) + 1
			}
		}
		out[conf.SequenceKey] = next
	}
	if conf.ReferenceKey != "" && eoIsEmpty(values[conf.ReferenceKey]) && parent.ParentRecordID != nil {
		seq, ok := eoFloat(out[conf.SequenceKey])
		if !ok {
			seq, ok = eoFloat(values[conf.SequenceKey])
		}
		if !ok {
			seq = float64(len(siblings) + 1)
		}
		assignments, err := read.Children(ctx, *parent.ParentRecordID, conf.AssignmentTypeKey)
		if err != nil {
			return nil, fmt.Errorf("%s: read assignments: %w", EOTaskPlanKey, err)
		}
		sort.SliceStable(assignments, func(i, j int) bool { return assignments[i].CreatedAt.Before(assignments[j].CreatedAt) })
		position := len(assignments)
		for i := range assignments {
			if assignments[i].ID == parent.ID {
				position = i + 1
				break
			}
		}
		out[conf.ReferenceKey] = fmt.Sprintf("%d.%d", position, int(seq))
	}
	return out, nil
}

func (c *eoTaskPlanCapability) Timers(ctx context.Context, read EOCapabilityReader, rec *models.EORecord, cfg datatypes.JSON) ([]models.EOTimer, error) {
	return nil, nil
}

func (c *eoTaskPlanCapability) Validate(ctx context.Context, read EOCapabilityReader, rec *models.EORecord, cfg datatypes.JSON) (map[string]string, error) {
	conf, err := eoParseTaskPlan(cfg)
	if err != nil || rec.ParentRecordID == nil {
		return nil, err
	}
	parent, err := read.Record(ctx, *rec.ParentRecordID)
	if err != nil || parent == nil {
		return nil, err
	}
	types := map[string]*models.EORecordType{}
	for _, key := range []string{conf.AssignmentTypeKey, conf.DecisionTypeKey, conf.PlanTypeKey} {
		t, err := read.RecordType(ctx, key)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", EOTaskPlanKey, err)
		}
		if t == nil {
			return nil, fmt.Errorf("%s: no record type %q", EOTaskPlanKey, key)
		}
		types[key] = t
	}
	_, isNew, err := eoIsNewChild(ctx, read, rec, conf.TaskTypeKey)
	if err != nil {
		return nil, fmt.Errorf("%s: read tasks: %w", EOTaskPlanKey, err)
	}
	values := eoFlattenStored(rec)
	var before map[string]any
	if !isNew {
		prior, err := read.Record(ctx, rec.ID)
		if err != nil {
			return nil, fmt.Errorf("%s: read stored task: %w", EOTaskPlanKey, err)
		}
		if prior != nil {
			before = eoFlattenStored(prior)
		}
	}
	errs := eoTaskWholeErrors(ctx, conf.WholeKeys, values, before)

	if parent.RecordTypeID == types[conf.DecisionTypeKey].ID {
		if isNew {
			errs["parent_record_id"] = i18n.Tf(ctx, "eo_task_under_decision", parent.Reference)
		}
		return errs, nil
	}
	if parent.RecordTypeID == types[conf.PlanTypeKey].ID {
		if isNew {
			errs["parent_record_id"] = i18n.Tf(ctx, "eo_task_under_plan", parent.Reference)
			return errs, nil
		}
		if len(conf.LockedStates) > 0 && !eoIsSystemRun(ctx) && eoIDString(values[conf.PlanKey]) == "" {
			code, err := read.StateCode(ctx, parent.StateID)
			if err != nil {
				return nil, fmt.Errorf("%s: read plan state: %w", EOTaskPlanKey, err)
			}
			if eoHas(conf.LockedStates, code) {
				errs = eoMergeFieldErrors(errs, c.lockErrors(ctx, conf, parent, code, values, before))
			}
		}
		return errs, nil
	}
	if parent.RecordTypeID != types[conf.AssignmentTypeKey].ID || parent.ParentRecordID == nil {
		return errs, nil
	}
	decision, err := read.Record(ctx, *parent.ParentRecordID)
	if err != nil || decision == nil || decision.RecordTypeID != types[conf.DecisionTypeKey].ID {
		return errs, err
	}
	planErrs, err := c.planErrors(ctx, read, conf, types[conf.PlanTypeKey], decision, values, before, isNew)
	if err != nil {
		return nil, err
	}
	errs = eoMergeFieldErrors(errs, planErrs)
	if len(conf.PlannedKeys) > 0 && !eoIsSystemRun(ctx) && conf.PlanRequiredKey != "" &&
		eoPlanNeeded(conf.PlanRequiredValues, eoFlattenStored(decision)[conf.PlanRequiredKey]) {
		for _, key := range conf.PlannedKeys {
			if _, taken := errs[key]; taken || !eoIsEmpty(values[key]) {
				continue
			}
			if isNew || !eoIsEmpty(before[key]) {
				errs[key] = i18n.Tf(ctx, "eo_task_plan_field_required", decision.Reference)
			}
		}
	}
	return errs, nil
}

func eoTaskWholeErrors(ctx context.Context, keys []string, values, before map[string]any) map[string]string {
	errs := map[string]string{}
	for _, key := range keys {
		v := values[key]
		if eoIsEmpty(v) || (before != nil && eoComparable(before[key]) == eoComparable(v)) {
			continue
		}
		n, ok := eoFloat(v)
		if !ok || n < 1 || n != float64(int64(n)) {
			errs[key] = i18n.T(ctx, "eo_task_whole_days")
		}
	}
	return errs
}

func (c *eoTaskPlanCapability) stateOf(ctx context.Context, read EOCapabilityReader, planType *models.EORecordType, ref string) (*models.EORecord, string, error) {
	id, err := uuid.Parse(ref)
	if err != nil {
		return nil, "", nil
	}
	plan, err := read.Record(ctx, id)
	if err != nil {
		return nil, "", fmt.Errorf("%s: read plan: %w", EOTaskPlanKey, err)
	}
	if plan == nil || plan.RecordTypeID != planType.ID {
		return nil, "", nil
	}
	code, err := read.StateCode(ctx, plan.StateID)
	if err != nil {
		return nil, "", fmt.Errorf("%s: read plan state: %w", EOTaskPlanKey, err)
	}
	return plan, code, nil
}

func (c *eoTaskPlanCapability) lockErrors(ctx context.Context, conf eoTaskPlanConfig, plan *models.EORecord, code string, values, before map[string]any) map[string]string {
	errs := map[string]string{}
	fillable := !eoHas(conf.RejectedStates, code)
	keys := conf.LockedKeys
	if !fillable {
		keys = append(append([]string(nil), keys...), conf.RejectedLockedKeys...)
	}
	for _, key := range keys {
		if fillable && eoHas(conf.FillableKeys, key) && eoIsEmpty(before[key]) {
			continue
		}
		if eoComparable(before[key]) != eoComparable(values[key]) {
			errs[key] = i18n.Tf(ctx, "eo_task_plan_locked", plan.Reference)
		}
	}
	return errs
}

func (c *eoTaskPlanCapability) planErrors(ctx context.Context, read EOCapabilityReader, conf eoTaskPlanConfig, planType *models.EORecordType, decision *models.EORecord, values, before map[string]any, isNew bool) (map[string]string, error) {
	checkLocks := len(conf.LockedStates) > 0 && !eoIsSystemRun(ctx)
	planRef := eoIDString(values[conf.PlanKey])
	priorRef := eoIDString(before[conf.PlanKey])
	if checkLocks && !isNew && priorRef != "" && priorRef != planRef {
		prior, code, err := c.stateOf(ctx, read, planType, priorRef)
		if err != nil {
			return nil, err
		}
		if prior != nil && eoHas(conf.LockedStates, code) {
			return c.lockErrors(ctx, conf, prior, code, values, before), nil
		}
	}
	if planRef == "" {
		if checkLocks && !isNew {
			active, code, err := eoActivePlanState(ctx, read, conf.PlanTypeKey, decision.ID)
			if err != nil {
				return nil, fmt.Errorf("%s: %w", EOTaskPlanKey, err)
			}
			if active != nil && eoHas(conf.LockedStates, code) {
				if errs := c.lockErrors(ctx, conf, active, code, values, before); len(errs) > 0 {
					return errs, nil
				}
			}
		}
		if isNew && conf.PlanRequiredKey != "" &&
			eoPlanNeeded(conf.PlanRequiredValues, eoFlattenStored(decision)[conf.PlanRequiredKey]) {
			return map[string]string{conf.PlanKey: i18n.Tf(ctx, "eo_task_choose_plan", decision.Reference)}, nil
		}
		return nil, nil
	}
	if _, err := uuid.Parse(planRef); err != nil {
		return map[string]string{conf.PlanKey: i18n.T(ctx, "eo_task_plan_invalid")}, nil
	}
	plan, code, err := c.stateOf(ctx, read, planType, planRef)
	if err != nil {
		return nil, err
	}
	if plan == nil || plan.ParentRecordID == nil || *plan.ParentRecordID != decision.ID {
		return map[string]string{conf.PlanKey: i18n.Tf(ctx, "eo_task_plan_other_directive", decision.Reference)}, nil
	}
	if checkLocks && !isNew && eoPlanReplaced(plan) {
		return c.lockErrors(ctx, conf, plan, code, values, before), nil
	}
	if checkLocks && eoHas(conf.LockedStates, code) {
		if isNew {
			return map[string]string{conf.PlanKey: i18n.Tf(ctx, "eo_task_plan_closed_for_new", plan.Reference)}, nil
		}
		if errs := c.lockErrors(ctx, conf, plan, code, values, before); len(errs) > 0 {
			return errs, nil
		}
	}
	if isNew {
		plans, err := read.Children(ctx, decision.ID, conf.PlanTypeKey)
		if err != nil {
			return nil, fmt.Errorf("%s: read plans: %w", EOTaskPlanKey, err)
		}
		active := eoActivePlan(plans)
		if active != nil && active.ID != plan.ID {
			return map[string]string{conf.PlanKey: i18n.Tf(ctx, "eo_task_plan_replaced", plan.Reference, active.Reference)}, nil
		}
		if eoHas(conf.RejectedStates, code) {
			return map[string]string{conf.PlanKey: i18n.Tf(ctx, "eo_task_plan_rejected", plan.Reference)}, nil
		}
	}
	return c.milestoneErrors(ctx, conf, plan, values, before, isNew), nil
}

func (c *eoTaskPlanCapability) milestoneErrors(ctx context.Context, conf eoTaskPlanConfig, plan *models.EORecord, values, before map[string]any, isNew bool) map[string]string {
	if conf.MilestoneKey == "" || conf.MilestonesKey == "" || eoIsSystemRun(ctx) {
		return nil
	}
	chosen := strings.TrimSpace(eoComparable(values[conf.MilestoneKey]))
	changed := isNew || eoComparable(before[conf.MilestoneKey]) != eoComparable(values[conf.MilestoneKey]) ||
		eoIDString(before[conf.PlanKey]) != eoIDString(values[conf.PlanKey])
	if !changed {
		return nil
	}
	names := eoMilestoneNames(eoFlattenStored(plan)[conf.MilestonesKey])
	if chosen == "" {
		if len(names) > 0 {
			return map[string]string{conf.MilestoneKey: i18n.Tf(ctx, "eo_task_milestone_missing", plan.Reference)}
		}
		return nil
	}
	for _, n := range names {
		if n == chosen {
			return nil
		}
	}
	return map[string]string{conf.MilestoneKey: i18n.Tf(ctx, "eo_task_milestone_unknown", chosen, plan.Reference)}
}

func EORecordLateEscalated(rec *models.EORecord) bool {
	if rec == nil {
		return false
	}
	level, _ := eoTrackerFloat(eoDecodeValues(rec.Values)[eoEscalatedLevelKey])
	return level > 0
}

func EOMarkPlanNeeded(ctx context.Context, records repository.EORecordRepository, types repository.EORecordTypeRepository, rec *models.EORecord) error {
	if rec == nil || rec.ParentRecordID == nil || eoIsNil(records) || eoIsNil(types) {
		return nil
	}
	task, err := types.GetByKey(ctx, eoScheduleTaskKey)
	if err != nil || task == nil {
		return err
	}
	caps, err := CapabilitiesFor(task)
	if err != nil {
		return err
	}
	cfg, ok := eoCapabilityConfig(caps, EOTaskPlanKey)
	if !ok {
		return nil
	}
	conf, err := eoParseTaskPlan(cfg)
	if err != nil || conf.PlanRequiredKey == "" {
		return err
	}
	read := eoNewCapabilityReader(records, types)
	asg, err := read.RecordType(ctx, conf.AssignmentTypeKey)
	if err != nil || asg == nil || rec.RecordTypeID != asg.ID {
		return err
	}
	decisionType, err := read.RecordType(ctx, conf.DecisionTypeKey)
	if err != nil || decisionType == nil {
		return err
	}
	decision, err := read.Record(ctx, *rec.ParentRecordID)
	if err != nil || decision == nil || decision.RecordTypeID != decisionType.ID {
		return err
	}
	rec.PlanNeeded = eoPlanNeeded(conf.PlanRequiredValues, eoFlattenStored(decision)[conf.PlanRequiredKey])
	return nil
}
