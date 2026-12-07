package services

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log"
	"sort"
	"strings"

	"github.com/automax/backend/internal/models"
	"github.com/automax/backend/internal/repository"
	"github.com/google/uuid"
	"gorm.io/datatypes"
)

const (
	EOStatusRollupKey = "status_rollup"
	EOPlanVersionKey  = "plan_version"

	eoStatusRollupErrorKey = "status"
	eoPlanVersionErrorKey  = "version"
	eoPlanVersionField     = "version"
	eoPlanActiveField      = "is_active"
	eoPlanSupersedesField  = "supersedes"

	eoRollupMaxDepth    = 8
	eoRollupMaxAncestor = 6
	eoRollupMaxSteps    = 4
)

type eoSystemRunCtxKey struct{}
type eoRollupDepthCtxKey struct{}
type eoRollupCauseCtxKey struct{}

type eoRollupCause struct {
	ref, comment string
}

func eoWithRollupCause(ctx context.Context, ref, comment string) context.Context {
	if _, ok := ctx.Value(eoRollupCauseCtxKey{}).(eoRollupCause); ok {
		return ctx
	}
	return context.WithValue(ctx, eoRollupCauseCtxKey{}, eoRollupCause{ref: ref, comment: strings.TrimSpace(comment)})
}

func eoRollupNote(ctx context.Context, reason string) string {
	cause, _ := ctx.Value(eoRollupCauseCtxKey{}).(eoRollupCause)
	note := "Set automatically: " + reason + "."
	if cause.ref != "" {
		note = fmt.Sprintf("Set automatically by %s: %s.", cause.ref, reason)
	}
	if cause.comment != "" {
		note += " " + cause.comment
	}
	return note
}

func eoWithSystemRun(ctx context.Context) context.Context {
	ctx = context.WithValue(ctx, eoRollupDepthCtxKey{}, eoRollupDepth(ctx)+1)
	return context.WithValue(ctx, eoSystemRunCtxKey{}, true)
}

func eoIsSystemRun(ctx context.Context) bool {
	v, _ := ctx.Value(eoSystemRunCtxKey{}).(bool)
	return v
}

func eoRollupDepth(ctx context.Context) int {
	d, _ := ctx.Value(eoRollupDepthCtxKey{}).(int)
	return d
}

type EOStatusRollup interface {
	AfterCreate(ctx context.Context, rec *models.EORecord, actor *models.User)
}

func EOSetStatusRollup(svc EORecordService, r EOTransitionService) {
	s, ok := svc.(*eoRecordService)
	if !ok {
		return
	}
	if ro, ok := r.(EOStatusRollup); ok {
		s.rollup = ro
	}
}

type eoStatusRollupConfig struct {
	ObstacleTypeKey       string              `json:"obstacle_type_key"`
	ObstacleVia           []string            `json:"obstacle_via"`
	ObstacleTransition    string              `json:"obstacle_transition"`
	ResumeTransition      string              `json:"resume_transition"`
	WorkTypeKey           string              `json:"work_type_key"`
	StartTransitions      []string            `json:"start_transitions"`
	StartStates           []string            `json:"start_states"`
	DoneTransition        string              `json:"done_transition"`
	DoneStates            []string            `json:"done_states"`
	ReopenTransition      string              `json:"reopen_transition"`
	ReopenStates          []string            `json:"reopen_states"`
	ChildReopenTransition string              `json:"child_reopen_transition"`
	PlanTypeKey           string              `json:"plan_type_key"`
	PlanTransitions       map[string][]string `json:"plan_transitions"`
}

func eoParseStatusRollup(cfg datatypes.JSON) (eoStatusRollupConfig, error) {
	var out eoStatusRollupConfig
	if len(bytes.TrimSpace(cfg)) == 0 {
		return out, fmt.Errorf("status_rollup: config is required")
	}
	dec := json.NewDecoder(bytes.NewReader(cfg))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&out); err != nil {
		return out, fmt.Errorf("status_rollup: bad config: %w", err)
	}
	if (out.ObstacleTransition != "" || out.ResumeTransition != "" || len(out.ObstacleVia) > 0) && out.ObstacleTypeKey == "" {
		return out, fmt.Errorf("status_rollup: obstacle transitions need obstacle_type_key")
	}
	if (len(out.StartTransitions) > 0 || out.DoneTransition != "" || out.ChildReopenTransition != "") && out.WorkTypeKey == "" {
		return out, fmt.Errorf("status_rollup: start, done and reopen rules need work_type_key")
	}
	if len(out.StartTransitions) > 0 && len(out.StartStates) == 0 {
		return out, fmt.Errorf("status_rollup: start_transitions need start_states")
	}
	if out.DoneTransition != "" && len(out.DoneStates) == 0 {
		return out, fmt.Errorf("status_rollup: done_transition needs done_states")
	}
	if out.ChildReopenTransition != "" && (out.ReopenTransition == "" || len(out.ReopenStates) == 0) {
		return out, fmt.Errorf("status_rollup: child_reopen_transition needs reopen_transition and reopen_states")
	}
	if len(out.PlanTransitions) > 0 && out.PlanTypeKey == "" {
		return out, fmt.Errorf("status_rollup: plan_transitions need plan_type_key")
	}
	return out, nil
}

func eoStatusRollupOf(caps []EOEnabledCapability) (eoStatusRollupConfig, bool) {
	for _, c := range caps {
		if c.Key() != EOStatusRollupKey {
			continue
		}
		conf, err := eoParseStatusRollup(c.Config)
		if err != nil {
			log.Printf("eo: %v", err)
			return conf, false
		}
		return conf, true
	}
	return eoStatusRollupConfig{}, false
}

func eoHas(list []string, v string) bool {
	for _, s := range list {
		if s == v {
			return true
		}
	}
	return false
}

func eoRefs(recs []models.EORecord) string {
	refs := make([]string, len(recs))
	for i := range recs {
		refs[i] = recs[i].Reference
	}
	return strings.Join(refs, ", ")
}

func eoActivePlan(plans []models.EORecord) *models.EORecord {
	if len(plans) == 0 {
		return nil
	}
	sorted := append([]models.EORecord(nil), plans...)
	sort.SliceStable(sorted, func(i, j int) bool { return sorted[i].CreatedAt.Before(sorted[j].CreatedAt) })
	return &sorted[len(sorted)-1]
}

func eoOpenObstacles(ctx context.Context, read EOCapabilityReader, conf eoStatusRollupConfig, rec *models.EORecord) ([]models.EORecord, error) {
	if conf.ObstacleTypeKey == "" {
		return nil, nil
	}
	holders := []models.EORecord{*rec}
	for _, key := range conf.ObstacleVia {
		kids, err := read.Children(ctx, rec.ID, key)
		if err != nil {
			return nil, fmt.Errorf("status_rollup: read %s children: %w", key, err)
		}
		holders = append(holders, kids...)
	}
	var open []models.EORecord
	for i := range holders {
		obs, err := read.Children(ctx, holders[i].ID, conf.ObstacleTypeKey)
		if err != nil {
			return nil, fmt.Errorf("status_rollup: read obstacles: %w", err)
		}
		for j := range obs {
			if obs[j].ClosedAt == nil {
				open = append(open, obs[j])
			}
		}
	}
	return open, nil
}

type eoChildState struct {
	rec  models.EORecord
	code string
}

func eoChildStates(ctx context.Context, read EOCapabilityReader, parentID uuid.UUID, typeKey string) ([]eoChildState, error) {
	if typeKey == "" {
		return nil, nil
	}
	kids, err := read.Children(ctx, parentID, typeKey)
	if err != nil {
		return nil, fmt.Errorf("status_rollup: read %s children: %w", typeKey, err)
	}
	out := make([]eoChildState, 0, len(kids))
	for i := range kids {
		code, err := read.StateCode(ctx, kids[i].StateID)
		if err != nil {
			return nil, fmt.Errorf("status_rollup: read state of %s: %w", kids[i].Reference, err)
		}
		out = append(out, eoChildState{rec: kids[i], code: code})
	}
	return out, nil
}

func eoActivePlanState(ctx context.Context, read EOCapabilityReader, planTypeKey string, parentID uuid.UUID) (*models.EORecord, string, error) {
	plans, err := read.Children(ctx, parentID, planTypeKey)
	if err != nil {
		return nil, "", fmt.Errorf("read plans: %w", err)
	}
	plan := eoActivePlan(plans)
	if plan == nil {
		return nil, "", nil
	}
	code, err := read.StateCode(ctx, plan.StateID)
	if err != nil {
		return nil, "", fmt.Errorf("read plan state: %w", err)
	}
	return plan, code, nil
}

type eoStatusRollupCapability struct {
	eoReservesNoKeys
}

func NewEOStatusRollupCapability() Capability { return &eoStatusRollupCapability{} }

func (c *eoStatusRollupCapability) Key() string { return EOStatusRollupKey }

func (c *eoStatusRollupCapability) ValidateWorkflow(cfg datatypes.JSON, wf *models.Workflow) error {
	_, err := eoParseStatusRollup(cfg)
	return err
}

func (c *eoStatusRollupCapability) Validate(ctx context.Context, read EOCapabilityReader, rec *models.EORecord, cfg datatypes.JSON) (map[string]string, error) {
	_, err := eoParseStatusRollup(cfg)
	return nil, err
}

func (c *eoStatusRollupCapability) Derive(ctx context.Context, read EOCapabilityReader, rec *models.EORecord, cfg datatypes.JSON) (map[string]any, error) {
	_, err := eoParseStatusRollup(cfg)
	return nil, err
}

func (c *eoStatusRollupCapability) Timers(ctx context.Context, read EOCapabilityReader, rec *models.EORecord, cfg datatypes.JSON) ([]models.EOTimer, error) {
	return nil, nil
}

func (c *eoStatusRollupCapability) OnTransition(ctx context.Context, read EOCapabilityReader, rec *models.EORecord, t *models.WorkflowTransition, cfg datatypes.JSON) error {
	conf, err := eoParseStatusRollup(cfg)
	if err != nil {
		return err
	}
	if t == nil {
		return nil
	}
	fail := func(format string, args ...any) error {
		return eoValidationError(map[string]string{eoStatusRollupErrorKey: fmt.Sprintf(format, args...)})
	}

	if conf.ObstacleTypeKey != "" && (t.Code == conf.ObstacleTransition || t.Code == conf.ResumeTransition) {
		open, err := eoOpenObstacles(ctx, read, conf, rec)
		if err != nil {
			return err
		}
		if t.Code == conf.ObstacleTransition && len(open) == 0 {
			return fail("%s has no open obstacle; record the obstacle and the status follows it", rec.Reference)
		}
		if t.Code == conf.ResumeTransition && len(open) > 0 {
			return fail("%s still has open obstacles (%s); each needs a corrective action and must be closed first", rec.Reference, eoRefs(open))
		}
	}

	if eoHas(conf.StartTransitions, t.Code) || t.Code == conf.DoneTransition {
		work, err := eoChildStates(ctx, read, rec.ID, conf.WorkTypeKey)
		if err != nil {
			return err
		}
		if eoHas(conf.StartTransitions, t.Code) {
			started := false
			for _, w := range work {
				if eoHas(conf.StartStates, w.code) {
					started = true
					break
				}
			}
			if !started {
				return fail("no assignment of %s is active yet; the record becomes active when the first one starts", rec.Reference)
			}
		}
		if t.Code == conf.DoneTransition {
			if len(work) == 0 {
				return fail("%s has no assignments to complete", rec.Reference)
			}
			var pending []models.EORecord
			for _, w := range work {
				if !eoHas(conf.DoneStates, w.code) {
					pending = append(pending, w.rec)
				}
			}
			if len(pending) > 0 {
				return fail("every assignment of %s must be completed first; still open: %s", rec.Reference, eoRefs(pending))
			}
		}
	}

	for state, codes := range conf.PlanTransitions {
		if !eoHas(codes, t.Code) {
			continue
		}
		plan, code, err := eoActivePlanState(ctx, read, conf.PlanTypeKey, rec.ID)
		if err != nil {
			return fmt.Errorf("status_rollup: %w", err)
		}
		if plan == nil {
			return fail("%s has no plan yet; this status follows the plan", rec.Reference)
		}
		if code != state {
			return fail("the active plan %s is %q, not %q; this status follows the plan", plan.Reference, code, state)
		}
	}
	return nil
}

type eoPlanVersionConfig struct {
	PlanTypeKey string   `json:"plan_type_key"`
	RedoStates  []string `json:"redo_states"`
}

func eoParsePlanVersion(cfg datatypes.JSON) (eoPlanVersionConfig, error) {
	var out eoPlanVersionConfig
	if len(bytes.TrimSpace(cfg)) == 0 {
		return out, fmt.Errorf("plan_version: config is required (plan_type_key, redo_states)")
	}
	dec := json.NewDecoder(bytes.NewReader(cfg))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&out); err != nil {
		return out, fmt.Errorf("plan_version: bad config: %w", err)
	}
	if strings.TrimSpace(out.PlanTypeKey) == "" || len(out.RedoStates) == 0 {
		return out, fmt.Errorf("plan_version: config needs plan_type_key and redo_states")
	}
	return out, nil
}

type eoPlanVersionCapability struct {
	eoReservesNoKeys
}

func NewEOPlanVersionCapability() Capability { return &eoPlanVersionCapability{} }

func (c *eoPlanVersionCapability) Key() string { return EOPlanVersionKey }

func (c *eoPlanVersionCapability) ValidateWorkflow(cfg datatypes.JSON, wf *models.Workflow) error {
	_, err := eoParsePlanVersion(cfg)
	return err
}

func (c *eoPlanVersionCapability) OnTransition(ctx context.Context, read EOCapabilityReader, rec *models.EORecord, t *models.WorkflowTransition, cfg datatypes.JSON) error {
	_, err := eoParsePlanVersion(cfg)
	return err
}

func (c *eoPlanVersionCapability) Timers(ctx context.Context, read EOCapabilityReader, rec *models.EORecord, cfg datatypes.JSON) ([]models.EOTimer, error) {
	return nil, nil
}

func (c *eoPlanVersionCapability) siblings(ctx context.Context, read EOCapabilityReader, conf eoPlanVersionConfig, rec *models.EORecord) ([]models.EORecord, bool, error) {
	if rec.ParentRecordID == nil {
		return nil, false, nil
	}
	plans, err := read.Children(ctx, *rec.ParentRecordID, conf.PlanTypeKey)
	if err != nil {
		return nil, false, fmt.Errorf("plan_version: read plans: %w", err)
	}
	for i := range plans {
		if plans[i].ID == rec.ID {
			return plans, false, nil
		}
	}
	return plans, true, nil
}

func (c *eoPlanVersionCapability) Validate(ctx context.Context, read EOCapabilityReader, rec *models.EORecord, cfg datatypes.JSON) (map[string]string, error) {
	conf, err := eoParsePlanVersion(cfg)
	if err != nil {
		return nil, err
	}
	plans, isNew, err := c.siblings(ctx, read, conf, rec)
	if err != nil || !isNew {
		return nil, err
	}
	latest := eoActivePlan(plans)
	if latest == nil {
		return nil, nil
	}
	code, err := read.StateCode(ctx, latest.StateID)
	if err != nil {
		return nil, fmt.Errorf("plan_version: read plan state: %w", err)
	}
	if eoHas(conf.RedoStates, code) {
		return nil, nil
	}
	return map[string]string{eoPlanVersionErrorKey: fmt.Sprintf(
		"plan %s is the active plan (%s); a new version can be created only after it is rejected", latest.Reference, code)}, nil
}

func eoNumber(v any) int {
	switch n := v.(type) {
	case int:
		return n
	case int64:
		return int(n)
	case float64:
		return int(n)
	case json.Number:
		i, _ := n.Int64()
		return int(i)
	}
	return 0
}

func (c *eoPlanVersionCapability) Derive(ctx context.Context, read EOCapabilityReader, rec *models.EORecord, cfg datatypes.JSON) (map[string]any, error) {
	conf, err := eoParsePlanVersion(cfg)
	if err != nil {
		return nil, err
	}
	plans, isNew, err := c.siblings(ctx, read, conf, rec)
	if err != nil || rec.ParentRecordID == nil {
		return nil, err
	}
	latest := eoActivePlan(plans)
	if !isNew {
		return map[string]any{eoPlanActiveField: latest != nil && latest.ID == rec.ID}, nil
	}
	version := 0
	for i := range plans {
		if v := eoNumber(eoFlattenStored(&plans[i])[eoPlanVersionField]); v > version {
			version = v
		}
	}
	if version < len(plans) {
		version = len(plans)
	}
	out := map[string]any{eoPlanVersionField: version + 1, eoPlanActiveField: true}
	if latest != nil {
		out[eoPlanSupersedesField] = latest.ID.String()
	}
	return out, nil
}

func (s *eoTransitionService) AfterCreate(ctx context.Context, rec *models.EORecord, actor *models.User) {
	if rec == nil || actor == nil {
		return
	}
	t, err := s.types.GetByID(ctx, rec.RecordTypeID)
	if err != nil || t == nil {
		log.Printf("eo: record %s: status roll-up after create: read type: %v", rec.Reference, err)
		return
	}
	caps, err := s.caps.resolve(t)
	if err != nil {
		log.Printf("eo: record %s: status roll-up after create: %v", rec.Reference, err)
		return
	}
	for _, c := range caps {
		if c.Key() == EOPlanVersionKey {
			s.retireOlderPlans(ctx, c.Config, rec)
		}
	}
	s.reconcileAncestors(eoWithRollupCause(ctx, rec.Reference, ""), rec, actor)
}

func (s *eoTransitionService) retireOlderPlans(ctx context.Context, cfg datatypes.JSON, rec *models.EORecord) {
	conf, err := eoParsePlanVersion(cfg)
	if err != nil || rec.ParentRecordID == nil {
		return
	}
	read := eoNewCapabilityReader(s.records, s.types)
	plans, err := read.Children(ctx, *rec.ParentRecordID, conf.PlanTypeKey)
	if err != nil {
		log.Printf("eo: record %s: plan versions: %v", rec.Reference, err)
		return
	}
	for i := range plans {
		if plans[i].ID == rec.ID || eoFlattenStored(&plans[i])[eoPlanActiveField] == false {
			continue
		}
		fresh, err := s.records.GetByID(ctx, plans[i].ID, plans[i].RecordTypeID)
		if err != nil || fresh == nil {
			log.Printf("eo: record %s: plan versions: read %s: %v", rec.Reference, plans[i].Reference, err)
			continue
		}
		if errs := eoApplyValues(fresh, map[string]any{eoPlanActiveField: false}); len(errs) > 0 {
			log.Printf("eo: record %s: plan versions: %v", rec.Reference, errs)
			continue
		}
		if err := s.records.Update(ctx, fresh); err != nil {
			log.Printf("eo: record %s: plan versions: retire %s: %v", rec.Reference, fresh.Reference, err)
		}
	}
}

func (s *eoTransitionService) rollupAfterTransition(ctx context.Context, recType *models.EORecordType, caps []EOEnabledCapability, rec *models.EORecord, t *models.WorkflowTransition, actor *models.User, comment string) {
	if rec == nil || t == nil || actor == nil {
		return
	}
	if eoRollupDepth(ctx) >= eoRollupMaxDepth {
		log.Printf("eo: record %s: status roll-up stopped at depth %d", rec.Reference, eoRollupDepth(ctx))
		return
	}
	if !eoIsSystemRun(ctx) {
		ctx = eoWithRollupCause(ctx, rec.Reference, comment)
	}
	if conf, ok := eoStatusRollupOf(caps); ok && !eoIsSystemRun(ctx) &&
		conf.ChildReopenTransition != "" && t.Code == conf.ReopenTransition {
		s.reopenFailedWork(ctx, conf, rec, actor, comment)
	}
	s.reconcileAncestors(ctx, rec, actor)
}

func (s *eoTransitionService) reopenFailedWork(ctx context.Context, conf eoStatusRollupConfig, rec *models.EORecord, actor *models.User, comment string) {
	read := eoNewCapabilityReader(s.records, s.types)
	work, err := eoChildStates(ctx, read, rec.ID, conf.WorkTypeKey)
	if err != nil {
		log.Printf("eo: record %s: reopen assignments: %v", rec.Reference, err)
		return
	}
	note := fmt.Sprintf("Reopened because closure of %s was rejected.", rec.Reference)
	if c := strings.TrimSpace(comment); c != "" {
		note += " " + c
	}
	for i := range work {
		if !eoHas(conf.ReopenStates, work[i].code) {
			continue
		}
		child := work[i].rec
		if _, err := s.runSystem(ctx, &child, conf.ChildReopenTransition, actor, note); err != nil {
			log.Printf("eo: record %s: reopen %s: %v", rec.Reference, child.Reference, err)
		}
	}
}

func (s *eoTransitionService) reconcileAncestors(ctx context.Context, rec *models.EORecord, actor *models.User) {
	child := rec
	for depth := 0; depth < eoRollupMaxAncestor && child.ParentRecordID != nil; depth++ {
		parent, err := s.loadRecord(ctx, *child.ParentRecordID)
		if err != nil || parent == nil {
			if err != nil {
				log.Printf("eo: record %s: status roll-up: read parent: %v", child.Reference, err)
			}
			return
		}
		if s.reconcile(ctx, parent, actor) {
			return
		}
		child = parent
	}
}

func (s *eoTransitionService) loadRecord(ctx context.Context, id uuid.UUID) (*models.EORecord, error) {
	var out *models.EORecord
	err := s.records.Transaction(ctx, func(r repository.EORecordRepository, _ repository.EORecordTypeRepository, _ repository.EOTimerRepository) error {
		rec, err := r.GetAnyByID(ctx, id)
		out = rec
		return err
	})
	return out, err
}

type eoRollupMove struct {
	code   string
	reason string
}

func (s *eoTransitionService) rollupMoves(ctx context.Context, read EOCapabilityReader, conf eoStatusRollupConfig, rec *models.EORecord) ([]eoRollupMove, error) {
	var moves []eoRollupMove
	if conf.ObstacleTypeKey != "" {
		open, err := eoOpenObstacles(ctx, read, conf, rec)
		if err != nil {
			return nil, err
		}
		if len(open) > 0 && conf.ObstacleTransition != "" {
			moves = append(moves, eoRollupMove{conf.ObstacleTransition, "an obstacle is open (" + eoRefs(open) + ")"})
		}
		if len(open) == 0 && conf.ResumeTransition != "" {
			moves = append(moves, eoRollupMove{conf.ResumeTransition, "every obstacle is closed"})
		}
	}
	if conf.PlanTypeKey != "" && len(conf.PlanTransitions) > 0 {
		plan, code, err := eoActivePlanState(ctx, read, conf.PlanTypeKey, rec.ID)
		if err != nil {
			return nil, fmt.Errorf("status_rollup: %w", err)
		}
		if plan != nil {
			for _, tc := range conf.PlanTransitions[code] {
				moves = append(moves, eoRollupMove{tc, fmt.Sprintf("the active plan %s is %s", plan.Reference, code)})
			}
		}
	}
	if conf.WorkTypeKey != "" {
		work, err := eoChildStates(ctx, read, rec.ID, conf.WorkTypeKey)
		if err != nil {
			return nil, err
		}
		started, reopened := false, false
		for _, w := range work {
			if eoHas(conf.StartStates, w.code) {
				started = true
			}
			if len(conf.DoneStates) > 0 && !eoHas(conf.DoneStates, w.code) {
				reopened = true
			}
		}
		if started {
			for _, tc := range conf.StartTransitions {
				moves = append(moves, eoRollupMove{tc, "an assignment is active"})
			}
		}
		if reopened && conf.ReopenTransition != "" {
			moves = append(moves, eoRollupMove{conf.ReopenTransition, "an assignment was reopened"})
		}
		if !reopened && len(work) > 0 && conf.DoneTransition != "" {
			moves = append(moves, eoRollupMove{conf.DoneTransition, "every assignment is completed"})
		}
	}
	return moves, nil
}

func (s *eoTransitionService) reconcile(ctx context.Context, rec *models.EORecord, actor *models.User) bool {
	t, err := s.types.GetByID(ctx, rec.RecordTypeID)
	if err != nil || t == nil {
		return false
	}
	caps, err := s.caps.resolve(t)
	if err != nil {
		log.Printf("eo: record %s: status roll-up: %v", rec.Reference, err)
		return false
	}
	conf, ok := eoStatusRollupOf(caps)
	if !ok {
		return false
	}
	read := eoNewCapabilityReader(s.records, s.types)
	moved := false
	for step := 0; step < eoRollupMaxSteps; step++ {
		moves, err := s.rollupMoves(ctx, read, conf, rec)
		if err != nil {
			log.Printf("eo: record %s: status roll-up: %v", rec.Reference, err)
			return moved
		}
		ran := false
		for _, m := range moves {
			tr, err := s.transitionFrom(ctx, rec, m.code)
			if err != nil || tr == nil {
				continue
			}
			updated, err := s.Execute(eoWithSystemRun(ctx), rec, tr.ID, actor, models.EOTransitionInput{Comment: eoRollupNote(ctx, m.reason)})
			if err != nil {
				log.Printf("eo: record %s: status roll-up %q not applied: %v", rec.Reference, m.code, err)
				continue
			}
			rec, ran, moved = updated, true, true
			break
		}
		if !ran {
			break
		}
	}
	return moved
}

func (s *eoTransitionService) transitionFrom(ctx context.Context, rec *models.EORecord, code string) (*models.WorkflowTransition, error) {
	if rec.StateID == nil {
		return nil, nil
	}
	wf, err := ResolveWorkflowForType(ctx, rec.RecordTypeID, s.workflows)
	if err != nil {
		return nil, err
	}
	for i := range wf.Transitions {
		tr := wf.Transitions[i]
		if tr.IsActive && tr.Code == code && tr.FromStateID == *rec.StateID {
			return &tr, nil
		}
	}
	return nil, nil
}

func (s *eoTransitionService) runSystem(ctx context.Context, rec *models.EORecord, code string, actor *models.User, comment string) (*models.EORecord, error) {
	tr, err := s.transitionFrom(ctx, rec, code)
	if err != nil {
		return nil, err
	}
	if tr == nil {
		return nil, fmt.Errorf("no %q transition out of the current state", code)
	}
	return s.Execute(eoWithSystemRun(ctx), rec, tr.ID, actor, models.EOTransitionInput{Comment: comment})
}
