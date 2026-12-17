package services

import (
	"context"
	"fmt"

	"github.com/automax/backend/internal/models"
	"github.com/automax/backend/internal/repository"
	"github.com/google/uuid"
)

type eoChildCreateRule struct {
	TypeKey      string   `json:"type_key"`
	Department   bool     `json:"department"`
	Roles        []string `json:"roles"`
	PlanTypeKey  string   `json:"plan_type_key"`
	PlanKey      string   `json:"plan_key"`
	PlanStates   []string `json:"plan_states"`
	PlanUserKeys []string `json:"plan_user_keys"`
	PlanBodyKey  string   `json:"plan_body_key"`
}

func (r eoChildCreateRule) validate() error {
	if r.TypeKey == "" {
		return fmt.Errorf("%s: each child needs type_key", EOOwnerOnlyKey)
	}
	if r.PlanKey != "" && (r.PlanTypeKey == "" || len(r.PlanStates) == 0) {
		return fmt.Errorf("%s: plan_key of child %q needs plan_type_key and plan_states", EOOwnerOnlyKey, r.TypeKey)
	}
	return nil
}

func eoOwnerBody(ctx context.Context, read EOCapabilityReader, conf eoOwnerOnlyConfig, rec *models.EORecord, values map[string]any) (*uuid.UUID, error) {
	if conf.ParentBodyKey == "" {
		return eoMemberID(values[conf.BodyKey]), nil
	}
	if rec.ParentRecordID == nil {
		return nil, nil
	}
	parent, err := read.Record(ctx, *rec.ParentRecordID)
	if err != nil {
		return nil, fmt.Errorf("%s: read parent: %w", EOOwnerOnlyKey, err)
	}
	if parent == nil {
		return nil, nil
	}
	return eoMemberID(eoFlattenStored(parent)[conf.ParentBodyKey]), nil
}

func eoActorInBody(ctx context.Context, read EOCapabilityReader, actor *models.User, body *uuid.UUID) (bool, error) {
	if body == nil {
		return false, nil
	}
	src, ok := read.(eoBodyMemberSource)
	if !ok {
		return false, fmt.Errorf("%s: the reader cannot answer department membership", EOOwnerOnlyKey)
	}
	in, err := src.UserInBody(ctx, actor.ID, *body)
	if err != nil {
		return false, fmt.Errorf("%s: %w", EOOwnerOnlyKey, err)
	}
	return in, nil
}

func eoChildCreateAllowed(ctx context.Context, read EOCapabilityReader, conf eoOwnerOnlyConfig, rule eoChildCreateRule, parent *models.EORecord, actor *models.User) (bool, error) {
	values := eoFlattenStored(parent)
	owner := eoOwnerOf(conf, parent, values)
	if owner != nil && *owner == actor.ID {
		return true, nil
	}
	for _, role := range actor.Roles {
		if eoHas(rule.Roles, role.Code) {
			return true, nil
		}
	}
	if owner != nil && !rule.Department {
		return false, nil
	}
	body, err := eoOwnerBody(ctx, read, conf, parent, values)
	if err != nil {
		return false, err
	}
	return eoActorInBody(ctx, read, actor, body)
}

func eoPlanPreparer(ctx context.Context, read EOCapabilityReader, rule eoChildCreateRule, plan *models.EORecord, actor *models.User) (bool, error) {
	if plan == nil {
		return false, nil
	}
	code, err := read.StateCode(ctx, plan.StateID)
	if err != nil {
		return false, fmt.Errorf("%s: read plan state: %w", EOOwnerOnlyKey, err)
	}
	if !eoHas(rule.PlanStates, code) {
		return false, nil
	}
	if plan.CreatedByID == actor.ID {
		return true, nil
	}
	values := eoFlattenStored(plan)
	for _, key := range rule.PlanUserKeys {
		if user := eoMemberID(values[key]); user != nil && *user == actor.ID {
			return true, nil
		}
	}
	if rule.PlanBodyKey == "" {
		return false, nil
	}
	return eoActorInBody(ctx, read, actor, eoMemberID(values[rule.PlanBodyKey]))
}

func eoChildCreateRules(t *models.EORecordType) (eoOwnerOnlyConfig, error) {
	if t == nil {
		return eoOwnerOnlyConfig{}, nil
	}
	caps, err := CapabilitiesFor(t)
	if err != nil {
		return eoOwnerOnlyConfig{}, err
	}
	cfg, ok := eoCapabilityConfig(caps, EOOwnerOnlyKey)
	if !ok {
		return eoOwnerOnlyConfig{}, nil
	}
	return eoParseOwnerOnly(cfg)
}

func eoCheckChildCreate(ctx context.Context, records repository.EORecordRepository, types repository.EORecordTypeRepository, parent *models.EORecord, childKey string, values map[string]any, actor *models.User) error {
	if parent == nil || actor == nil || eoOwnerCheckOff(ctx) {
		return nil
	}
	pt, err := types.GetByID(ctx, parent.RecordTypeID)
	if err != nil {
		return err
	}
	conf, err := eoChildCreateRules(pt)
	if err != nil {
		return err
	}
	read := eoNewCapabilityReader(records, types)
	for _, rule := range conf.Children {
		if rule.TypeKey != childKey {
			continue
		}
		allowed, err := eoChildCreateAllowed(ctx, read, conf, rule, parent, actor)
		if err != nil || allowed {
			return err
		}
		if rule.PlanKey != "" {
			if id := eoMemberID(values[rule.PlanKey]); id != nil {
				plan, err := read.Record(ctx, *id)
				if err != nil {
					return fmt.Errorf("%s: read plan: %w", EOOwnerOnlyKey, err)
				}
				planType, err := read.RecordType(ctx, rule.PlanTypeKey)
				if err != nil {
					return err
				}
				if plan != nil && planType != nil && plan.RecordTypeID == planType.ID && eoSameID(plan.ParentRecordID, parent.ParentRecordID) {
					if allowed, err = eoPlanPreparer(ctx, read, rule, plan, actor); err != nil || allowed {
						return err
					}
				}
			}
		}
		return fmt.Errorf("add %s under %s: %w", childKey, parent.Reference, ErrEOOwnerOnly)
	}
	return nil
}

func eoSameID(a, b *uuid.UUID) bool {
	return a != nil && b != nil && *a == *b
}

func EOMarkCreateBlocked(ctx context.Context, records repository.EORecordRepository, types repository.EORecordTypeRepository, actor *models.User, recs ...*models.EORecord) error {
	if actor == nil || eoIsNil(records) || eoIsNil(types) {
		return nil
	}
	read := eoNewCapabilityReader(records, types)
	confs := map[uuid.UUID]eoOwnerOnlyConfig{}
	keys := map[uuid.UUID]string{}
	for _, rec := range recs {
		if rec == nil {
			continue
		}
		if _, ok := confs[rec.RecordTypeID]; !ok {
			t, err := types.GetByID(ctx, rec.RecordTypeID)
			if err != nil {
				return err
			}
			if confs[rec.RecordTypeID], err = eoChildCreateRules(t); err != nil {
				return err
			}
			if t != nil {
				keys[rec.RecordTypeID] = t.Key
			}
		}
		conf := confs[rec.RecordTypeID]
		for _, rule := range conf.Children {
			allowed, err := eoChildCreateAllowed(ctx, read, conf, rule, rec, actor)
			if err != nil {
				return err
			}
			if !allowed {
				rec.CreateBlocked = append(rec.CreateBlocked, rule.TypeKey)
			}
		}
		if keys[rec.RecordTypeID] != eoSchedulePlanKey {
			continue
		}
		work, err := types.GetByKey(ctx, eoScheduleAssignmentKey)
		if err != nil {
			return err
		}
		workConf, err := eoChildCreateRules(work)
		if err != nil {
			return err
		}
		for _, rule := range workConf.Children {
			if rule.PlanTypeKey != eoSchedulePlanKey {
				continue
			}
			allowed, err := eoPlanPreparer(ctx, read, rule, rec, actor)
			if err != nil {
				return err
			}
			if !allowed {
				rec.CreateBlocked = append(rec.CreateBlocked, rule.TypeKey)
			}
		}
	}
	return nil
}
