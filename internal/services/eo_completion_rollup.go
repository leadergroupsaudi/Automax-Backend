package services

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/automax/backend/internal/models"
	"github.com/automax/backend/internal/repository"
	"github.com/automax/backend/pkg/i18n"
	"github.com/google/uuid"
	"gorm.io/datatypes"
)

const (
	EOCompletionRollupKey  = "completion_rollup"
	EOPrimaryAssignmentKey = "primary_assignment"
	EOStampOnCreateKey     = "stamp_on_create"
)

type eoCompletionConfig struct {
	WorkTypeKey        string   `json:"work_type_key"`
	TaskTypeKey        string   `json:"task_type_key"`
	PlanTypeKey        string   `json:"plan_type_key"`
	ActualKey          string   `json:"actual_key"`
	WeightKey          string   `json:"weight_key"`
	PlanKey            string   `json:"plan_key"`
	RollupKey          string   `json:"rollup_key"`
	PlanProgressKey    string   `json:"plan_progress_key"`
	MilestoneKey       string   `json:"milestone_key"`
	MilestonesKey      string   `json:"milestones_key"`
	MilestoneProgress  string   `json:"milestone_progress_key"`
	ExcludedPlanStates []string `json:"excluded_plan_states"`
	ExcludedTaskStates []string `json:"excluded_task_states"`
	CompletionDateKey  string   `json:"completion_date_key"`
	PlanRequiredKey    string   `json:"plan_required_key"`
	PlanRequiredValues []string `json:"plan_required_values"`
}

func eoParseCompletion(cfg datatypes.JSON) (eoCompletionConfig, error) {
	var out eoCompletionConfig
	if err := eoDecodeStrict(cfg, EOCompletionRollupKey, &out); err != nil {
		return out, err
	}
	if out.WorkTypeKey == "" || out.TaskTypeKey == "" || out.ActualKey == "" || out.RollupKey == "" {
		return out, fmt.Errorf("%s: config needs work_type_key, task_type_key, actual_key and rollup_key", EOCompletionRollupKey)
	}
	if (out.PlanProgressKey != "" || out.CompletionDateKey != "") && (out.PlanTypeKey == "" || out.PlanKey == "") {
		return out, fmt.Errorf("%s: plan_progress_key and completion_date_key need plan_type_key and plan_key", EOCompletionRollupKey)
	}
	if out.MilestoneProgress != "" && (out.PlanProgressKey == "" || out.MilestoneKey == "" || out.MilestonesKey == "") {
		return out, fmt.Errorf("%s: milestone_progress_key needs plan_progress_key, milestone_key and milestones_key", EOCompletionRollupKey)
	}
	return out, nil
}

type eoPrimaryAssignmentConfig struct {
	AssignmentTypeKey string            `json:"assignment_type_key"`
	LinkTypeKey       string            `json:"link_type_key"`
	BodyKey           string            `json:"body_key"`
	AssignedBodyKey   string            `json:"assigned_body_key"`
	RoleKey           string            `json:"role_key"`
	PrimaryValue      string            `json:"primary_value"`
	StartKey          string            `json:"start_key"`
	RequiredFor       []string          `json:"required_for"`
	CarryKeys         map[string]string `json:"carry_keys"`
}

func eoParsePrimaryAssignment(cfg datatypes.JSON) (eoPrimaryAssignmentConfig, error) {
	var out eoPrimaryAssignmentConfig
	if err := eoDecodeStrict(cfg, EOPrimaryAssignmentKey, &out); err != nil {
		return out, err
	}
	if out.AssignmentTypeKey == "" || out.LinkTypeKey == "" || out.BodyKey == "" || out.AssignedBodyKey == "" ||
		out.RoleKey == "" || out.PrimaryValue == "" {
		return out, fmt.Errorf("%s: config needs assignment_type_key, link_type_key, body_key, assigned_body_key, role_key and primary_value", EOPrimaryAssignmentKey)
	}
	return out, nil
}

type eoStampOnCreateConfig struct {
	DateKeys []string `json:"date_keys"`
}

func eoParseStampOnCreate(cfg datatypes.JSON) (eoStampOnCreateConfig, error) {
	var out eoStampOnCreateConfig
	if err := eoDecodeStrict(cfg, EOStampOnCreateKey, &out); err != nil {
		return out, err
	}
	if len(out.DateKeys) == 0 {
		return out, fmt.Errorf("%s: config names no date_keys", EOStampOnCreateKey)
	}
	return out, nil
}

type eoConfigOnlyCapability struct {
	eoReservesNoKeys
	key   string
	parse func(datatypes.JSON) error
}

func (c *eoConfigOnlyCapability) Key() string { return c.key }

func (c *eoConfigOnlyCapability) ValidateWorkflow(cfg datatypes.JSON, wf *models.Workflow) error {
	return c.parse(cfg)
}

func (c *eoConfigOnlyCapability) Validate(ctx context.Context, read EOCapabilityReader, rec *models.EORecord, cfg datatypes.JSON) (map[string]string, error) {
	return nil, c.parse(cfg)
}

func (c *eoConfigOnlyCapability) Derive(ctx context.Context, read EOCapabilityReader, rec *models.EORecord, cfg datatypes.JSON) (map[string]any, error) {
	return nil, c.parse(cfg)
}

func (c *eoConfigOnlyCapability) OnTransition(ctx context.Context, read EOCapabilityReader, rec *models.EORecord, t *models.WorkflowTransition, cfg datatypes.JSON) error {
	return c.parse(cfg)
}

func (c *eoConfigOnlyCapability) Timers(ctx context.Context, read EOCapabilityReader, rec *models.EORecord, cfg datatypes.JSON) ([]models.EOTimer, error) {
	return nil, nil
}

func NewEOCompletionRollupCapability() Capability {
	return &eoConfigOnlyCapability{key: EOCompletionRollupKey, parse: func(cfg datatypes.JSON) error {
		_, err := eoParseCompletion(cfg)
		return err
	}}
}

func NewEOPrimaryAssignmentCapability() Capability {
	return &eoPrimaryAssignmentCapability{eoConfigOnlyCapability{key: EOPrimaryAssignmentKey, parse: func(cfg datatypes.JSON) error {
		_, err := eoParsePrimaryAssignment(cfg)
		return err
	}}}
}

type eoPrimaryAssignmentCapability struct {
	eoConfigOnlyCapability
}

func (c *eoPrimaryAssignmentCapability) OnTransition(ctx context.Context, read EOCapabilityReader, rec *models.EORecord, t *models.WorkflowTransition, cfg datatypes.JSON) error {
	conf, err := eoParsePrimaryAssignment(cfg)
	if err != nil {
		return err
	}
	if t == nil || !eoHas(conf.RequiredFor, t.Code) {
		return nil
	}
	kids, err := read.Children(ctx, rec.ID, conf.AssignmentTypeKey)
	if err != nil {
		return fmt.Errorf("%s: read assignments: %w", EOPrimaryAssignmentKey, err)
	}
	owner := eoIDString(eoFlattenStored(rec)[conf.BodyKey])
	for i := range kids {
		v := eoFlattenStored(&kids[i])
		if strings.TrimSpace(fmt.Sprint(v[conf.RoleKey])) == conf.PrimaryValue && (owner == "" || eoIDString(v[conf.AssignedBodyKey]) == owner) {
			return nil
		}
	}
	return eoValidationError(map[string]string{eoStatusRollupErrorKey: i18n.Tf(ctx, "eo_primary_assignment_missing", rec.Reference)})
}

type eoStampOnCreateCapability struct {
	eoConfigOnlyCapability
}

func NewEOStampOnCreateCapability() Capability {
	return &eoStampOnCreateCapability{eoConfigOnlyCapability{key: EOStampOnCreateKey, parse: func(cfg datatypes.JSON) error {
		_, err := eoParseStampOnCreate(cfg)
		return err
	}}}
}

func (c *eoStampOnCreateCapability) Derive(ctx context.Context, read EOCapabilityReader, rec *models.EORecord, cfg datatypes.JSON) (map[string]any, error) {
	conf, err := eoParseStampOnCreate(cfg)
	if err != nil {
		return nil, err
	}
	values := eoFlattenStored(rec)
	out := map[string]any{}
	today := time.Now().In(eoDateRuleLocation).Format("2006-01-02")
	for _, key := range conf.DateKeys {
		if eoIsEmpty(values[key]) {
			out[key] = today
		}
	}
	return out, nil
}

func eoCapabilityConfig(caps []EOEnabledCapability, key string) (datatypes.JSON, bool) {
	for _, c := range caps {
		if c.Key() == key {
			return c.Config, true
		}
	}
	return nil, false
}

func eoFloat(v any) (float64, bool) {
	switch n := v.(type) {
	case float64:
		return n, true
	case float32:
		return float64(n), true
	case int:
		return float64(n), true
	case int64:
		return float64(n), true
	case string:
		f, err := strconv.ParseFloat(strings.TrimSpace(n), 64)
		return f, err == nil
	}
	return 0, false
}

func eoWeightedPercent(tasks []models.EORecord, actualKey, weightKey string) any {
	if len(tasks) == 0 {
		return nil
	}
	weighted := false
	if weightKey != "" {
		for i := range tasks {
			if w, ok := eoFloat(eoFlattenStored(&tasks[i])[weightKey]); ok && w > 0 {
				weighted = true
				break
			}
		}
	}
	var sum, total float64
	for i := range tasks {
		values := eoFlattenStored(&tasks[i])
		w := 1.0
		if weighted {
			w, _ = eoFloat(values[weightKey])
			if w < 0 {
				w = 0
			}
		}
		v, _ := eoFloat(values[actualKey])
		sum += v * w
		total += w
	}
	if total == 0 {
		return nil
	}
	return math.Round(sum/total*100) / 100
}

func (s *eoTransitionService) completionOwner(ctx context.Context, rec *models.EORecord) (*models.EORecord, eoCompletionConfig, bool) {
	cur := rec
	for depth := 0; cur != nil && depth < eoRollupMaxAncestor; depth++ {
		t, err := s.types.GetByID(ctx, cur.RecordTypeID)
		if err != nil || t == nil {
			return nil, eoCompletionConfig{}, false
		}
		caps, err := s.caps.resolve(t)
		if err != nil {
			return nil, eoCompletionConfig{}, false
		}
		if cfg, ok := eoCapabilityConfig(caps, EOCompletionRollupKey); ok {
			conf, err := eoParseCompletion(cfg)
			if err != nil {
				log.Printf("eo: record %s: %v", cur.Reference, err)
				return nil, conf, false
			}
			return cur, conf, true
		}
		if cur.ParentRecordID == nil {
			break
		}
		next, err := s.loadRecord(ctx, *cur.ParentRecordID)
		if err != nil {
			return nil, eoCompletionConfig{}, false
		}
		cur = next
	}
	return nil, eoCompletionConfig{}, false
}

func eoCountedTasks(ctx context.Context, read EOCapabilityReader, conf eoCompletionConfig, owner *models.EORecord) (func([]models.EORecord) ([]models.EORecord, error), error) {
	excludedPlans := map[string]bool{}
	if len(conf.ExcludedPlanStates) > 0 && conf.PlanTypeKey != "" && conf.PlanKey != "" {
		plans, err := read.Children(ctx, owner.ID, conf.PlanTypeKey)
		if err != nil {
			return nil, err
		}
		for i := range plans {
			code, err := read.StateCode(ctx, plans[i].StateID)
			if err != nil {
				return nil, err
			}
			if eoHas(conf.ExcludedPlanStates, code) {
				excludedPlans[plans[i].ID.String()] = true
			}
		}
	}
	return func(tasks []models.EORecord) ([]models.EORecord, error) {
		out := tasks[:0:0]
		for i := range tasks {
			if len(excludedPlans) > 0 && excludedPlans[eoIDString(eoFlattenStored(&tasks[i])[conf.PlanKey])] {
				continue
			}
			if len(conf.ExcludedTaskStates) > 0 {
				code, err := read.StateCode(ctx, tasks[i].StateID)
				if err != nil {
					return nil, err
				}
				if eoHas(conf.ExcludedTaskStates, code) {
					continue
				}
			}
			out = append(out, tasks[i])
		}
		return out, nil
	}, nil
}

func eoMilestonePercents(names []string, tasks []models.EORecord, conf eoCompletionConfig) map[string]any {
	out := make(map[string]any, len(names))
	for _, name := range names {
		var group []models.EORecord
		for i := range tasks {
			if strings.EqualFold(strings.TrimSpace(fmt.Sprint(eoFlattenStored(&tasks[i])[conf.MilestoneKey])), name) {
				group = append(group, tasks[i])
			}
		}
		out[name] = eoWeightedPercent(group, conf.ActualKey, conf.WeightKey)
	}
	return out
}

func eoSameJSON(a, b any) bool {
	x, errA := json.Marshal(a)
	y, errB := json.Marshal(b)
	return errA == nil && errB == nil && string(x) == string(y)
}

func (s *eoTransitionService) refreshCompletion(ctx context.Context, rec *models.EORecord) {
	if rec == nil {
		return
	}
	owner, conf, ok := s.completionOwner(ctx, rec)
	if !ok {
		return
	}
	read := eoNewCapabilityReader(s.records, s.types)
	work, err := read.Children(ctx, owner.ID, conf.WorkTypeKey)
	if err != nil {
		log.Printf("eo: record %s: completion roll-up: %v", owner.Reference, err)
		return
	}
	counted, err := eoCountedTasks(ctx, read, conf, owner)
	if err != nil {
		log.Printf("eo: record %s: completion roll-up: %v", owner.Reference, err)
		return
	}
	updates := map[uuid.UUID]map[string]any{}
	types := map[uuid.UUID]uuid.UUID{owner.ID: owner.RecordTypeID}
	var allTasks []models.EORecord
	for i := range work {
		tasks, err := read.Children(ctx, work[i].ID, conf.TaskTypeKey)
		if err != nil {
			log.Printf("eo: record %s: completion roll-up: %v", owner.Reference, err)
			return
		}
		tasks, err = counted(tasks)
		if err != nil {
			log.Printf("eo: record %s: completion roll-up: %v", owner.Reference, err)
			return
		}
		allTasks = append(allTasks, tasks...)
		pct := eoWeightedPercent(tasks, conf.ActualKey, conf.WeightKey)
		if !eoValuesEqual(eoFlattenStored(&work[i])[conf.RollupKey], pct) {
			updates[work[i].ID] = map[string]any{conf.RollupKey: pct}
			types[work[i].ID] = work[i].RecordTypeID
		}
	}
	ownerValues := eoFlattenStored(owner)
	ownerUpdate := map[string]any{}
	var ownerPct any
	if len(work) > 0 {
		ownerPct = 0.0
		if pct := eoWeightedPercent(allTasks, conf.ActualKey, conf.WeightKey); pct != nil {
			ownerPct = pct
		}
	}
	if !eoValuesEqual(ownerValues[conf.RollupKey], ownerPct) {
		ownerUpdate[conf.RollupKey] = ownerPct
	}

	if conf.PlanTypeKey != "" {
		plans, err := read.Children(ctx, owner.ID, conf.PlanTypeKey)
		if err != nil {
			log.Printf("eo: record %s: completion roll-up: %v", owner.Reference, err)
			return
		}
		if conf.PlanProgressKey != "" {
			for i := range plans {
				var onPlan []models.EORecord
				for j := range allTasks {
					if eoIDString(eoFlattenStored(&allTasks[j])[conf.PlanKey]) == plans[i].ID.String() {
						onPlan = append(onPlan, allTasks[j])
					}
				}
				planValues := eoFlattenStored(&plans[i])
				planUpdate := map[string]any{}
				pct := eoWeightedPercent(onPlan, conf.ActualKey, conf.WeightKey)
				if !eoValuesEqual(planValues[conf.PlanProgressKey], pct) {
					planUpdate[conf.PlanProgressKey] = pct
				}
				if conf.MilestoneProgress != "" {
					per := eoMilestonePercents(eoMilestoneNames(planValues[conf.MilestonesKey]), onPlan, conf)
					if !eoSameJSON(planValues[conf.MilestoneProgress], per) {
						planUpdate[conf.MilestoneProgress] = per
					}
				}
				if len(planUpdate) > 0 {
					updates[plans[i].ID] = planUpdate
					types[plans[i].ID] = plans[i].RecordTypeID
				}
			}
		}
		if conf.CompletionDateKey != "" && len(plans) > 0 &&
			(conf.PlanRequiredKey == "" || eoPlanNeeded(conf.PlanRequiredValues, ownerValues[conf.PlanRequiredKey])) {
			var last *time.Time
			for j := range allTasks {
				if c := allTasks[j].ClosedAt; c != nil && (last == nil || c.After(*last)) {
					last = c
				}
			}
			if last != nil {
				day := last.In(eoDateRuleLocation).Format("2006-01-02")
				if !eoValuesEqual(ownerValues[conf.CompletionDateKey], day) {
					ownerUpdate[conf.CompletionDateKey] = day
				}
			}
		}
	}
	if len(ownerUpdate) > 0 {
		updates[owner.ID] = ownerUpdate
	}
	if len(updates) == 0 {
		return
	}
	err = s.records.Transaction(ctx, func(r repository.EORecordRepository, _ repository.EORecordTypeRepository, _ repository.EOTimerRepository) error {
		for id, values := range updates {
			fresh, err := r.LockForUpdate(ctx, id, types[id])
			if err != nil || fresh == nil {
				return err
			}
			if errs := eoApplyValues(fresh, values); len(errs) > 0 {
				return fmt.Errorf("store %v on %s: %v", values, fresh.Reference, errs)
			}
			if err := r.Update(ctx, fresh); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		log.Printf("eo: record %s: completion roll-up not stored: %v", owner.Reference, err)
	}
}

func (s *eoTransitionService) AfterUpdate(ctx context.Context, rec *models.EORecord, actor *models.User) {
	if rec == nil || actor == nil {
		return
	}
	if t, err := s.types.GetByID(ctx, rec.RecordTypeID); err != nil || t == nil {
		log.Printf("eo: record %s: read type after update: %v", rec.Reference, err)
	} else if caps, err := s.caps.resolve(t); err != nil {
		log.Printf("eo: record %s: read capabilities after update: %v", rec.Reference, err)
	} else {
		s.closeFullTask(ctx, caps, rec, actor)
	}
	s.refreshCompletion(ctx, rec)
	ctx = eoWithRollupCause(ctx, rec.Reference, "")
	if fresh, err := s.loadRecord(ctx, rec.ID); err == nil && fresh != nil {
		s.reconcile(ctx, fresh, actor)
	}
	s.reconcileAncestors(ctx, rec, actor)
}

func (s *eoRecordService) createPrimaryAssignment(ctx context.Context, caps []EOEnabledCapability, rec *models.EORecord, actor *models.User) {
	cfg, ok := eoCapabilityConfig(caps, EOPrimaryAssignmentKey)
	if !ok {
		return
	}
	conf, err := eoParsePrimaryAssignment(cfg)
	if err != nil {
		log.Printf("eo: record %s: %v", rec.Reference, err)
		return
	}
	body := eoIDString(eoFlattenStored(rec)[conf.BodyKey])
	if body == "" {
		return
	}
	at, err := s.types.GetByKey(ctx, conf.AssignmentTypeKey)
	if err != nil || at == nil {
		log.Printf("eo: record %s: primary assignment: no record type %q: %v", rec.Reference, conf.AssignmentTypeKey, err)
		return
	}
	values := map[string]any{
		"subject_ar":         rec.SubjectAr,
		conf.AssignedBodyKey: body,
		conf.RoleKey:         conf.PrimaryValue,
	}
	if strings.TrimSpace(rec.SubjectEn) != "" {
		values["subject_en"] = rec.SubjectEn
	}
	stored := eoFlattenStored(rec)
	if conf.StartKey != "" {
		values[conf.StartKey] = eoPrimaryStart(stored, rec.DueDate)
	}
	for key, from := range conf.CarryKeys {
		if user := eoIDString(stored[from]); user != "" {
			values[key] = user
		}
	}
	parentID := rec.ID
	if _, err := s.create(ctx, &models.EORecordCreateRequest{
		RecordTypeID: at.ID, ParentRecordID: &parentID, ParentLinkTypeKey: conf.LinkTypeKey, Values: values,
	}, actor); err != nil {
		log.Printf("eo: record %s: the primary assignment was not created: %v", rec.Reference, err)
	}
}

func eoPrimaryStart(stored map[string]any, due *time.Time) string {
	day := time.Now().In(eoDateRuleLocation).Format("2006-01-02")
	if origin := eoDateKey(stored[eoScheduleStartKey]); origin != "" && day < origin {
		day = origin
	}
	if end := eoDateKey(due); end != "" && day > end {
		day = end
	}
	return day
}
