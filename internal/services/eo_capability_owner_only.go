package services

import (
	"context"
	"errors"
	"fmt"

	"github.com/automax/backend/internal/models"
	"github.com/automax/backend/internal/repository"
	"github.com/google/uuid"
	"gorm.io/datatypes"
)

const EOOwnerOnlyKey = "owner_only"

var ErrEOOwnerOnly = errors.New("only the owner of this record may change it")

type eoOwnerOnlyConfig struct {
	OwnerKey           string   `json:"owner_key"`
	Transitions        []string `json:"transitions"`
	PlanKey            string   `json:"plan_key"`
	PlanPreparedStates []string `json:"plan_prepared_states"`
	BodyKey            string   `json:"body_key"`
	ParentBodyKey      string   `json:"parent_body_key"`
	EditorRoles        []string `json:"editor_roles"`
	UnownedRoles       []string `json:"unowned_roles"`
}

type eoOwnerOnlyCapability struct {
	eoConfigOnlyCapability
}

func NewEOOwnerOnlyCapability() Capability {
	return &eoOwnerOnlyCapability{eoConfigOnlyCapability{key: EOOwnerOnlyKey, parse: func(cfg datatypes.JSON) error {
		_, err := eoParseOwnerOnly(cfg)
		return err
	}}}
}

func eoParseOwnerOnly(cfg datatypes.JSON) (eoOwnerOnlyConfig, error) {
	var conf eoOwnerOnlyConfig
	if err := eoDecodeStrict(cfg, EOOwnerOnlyKey, &conf); err != nil {
		return conf, err
	}
	if conf.OwnerKey == "" || (conf.BodyKey == "") == (conf.ParentBodyKey == "") {
		return conf, fmt.Errorf("%s: config needs owner_key and one of body_key or parent_body_key", EOOwnerOnlyKey)
	}
	if (conf.PlanKey == "") != (len(conf.PlanPreparedStates) == 0) {
		return conf, fmt.Errorf("%s: plan_key and plan_prepared_states go together", EOOwnerOnlyKey)
	}
	return conf, nil
}

type eoOwnerCheckOffCtxKey struct{}

func eoWithoutOwnerCheck(ctx context.Context) context.Context {
	return context.WithValue(ctx, eoOwnerCheckOffCtxKey{}, true)
}

func eoOwnerCheckOff(ctx context.Context) bool {
	off, _ := ctx.Value(eoOwnerCheckOffCtxKey{}).(bool)
	return off || eoIsSystemRun(ctx)
}

func eoOwnerOf(conf eoOwnerOnlyConfig, rec *models.EORecord, values map[string]any) *uuid.UUID {
	if owner := eoMemberID(values[conf.OwnerKey]); owner != nil {
		return owner
	}
	return rec.AssignedUserID
}

func eoOwnerAllows(ctx context.Context, read EOCapabilityReader, conf eoOwnerOnlyConfig, rec *models.EORecord, actor *models.User) (bool, error) {
	values := eoFlattenStored(rec)
	owner := eoOwnerOf(conf, rec, values)
	if owner != nil && *owner == actor.ID {
		return true, nil
	}
	if owner != nil {
		preparing, err := eoOwnerPlanPreparing(ctx, read, conf, values)
		if err != nil || !preparing {
			return false, err
		}
	}
	if rec.CreatedByID == actor.ID {
		return true, nil
	}
	for _, role := range actor.Roles {
		if eoHas(conf.UnownedRoles, role.Code) {
			return true, nil
		}
	}
	body := eoMemberID(values[conf.BodyKey])
	if conf.ParentBodyKey != "" {
		if rec.ParentRecordID == nil {
			return false, nil
		}
		parent, err := read.Record(ctx, *rec.ParentRecordID)
		if err != nil {
			return false, fmt.Errorf("%s: read parent: %w", EOOwnerOnlyKey, err)
		}
		if parent == nil {
			return false, nil
		}
		body = eoMemberID(eoFlattenStored(parent)[conf.ParentBodyKey])
	}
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

func eoOwnerPlanPreparing(ctx context.Context, read EOCapabilityReader, conf eoOwnerOnlyConfig, values map[string]any) (bool, error) {
	if conf.PlanKey == "" {
		return false, nil
	}
	id := eoMemberID(values[conf.PlanKey])
	if id == nil {
		return false, nil
	}
	plan, err := read.Record(ctx, *id)
	if err != nil || plan == nil {
		return false, err
	}
	code, err := read.StateCode(ctx, plan.StateID)
	if err != nil {
		return false, fmt.Errorf("%s: read plan state: %w", EOOwnerOnlyKey, err)
	}
	return eoHas(conf.PlanPreparedStates, code), nil
}

func eoCheckOwnerStep(ctx context.Context, read EOCapabilityReader, caps []EOEnabledCapability, rec *models.EORecord, t *models.WorkflowTransition, actor *models.User) error {
	cfg, ok := eoCapabilityConfig(caps, EOOwnerOnlyKey)
	if !ok || rec == nil || t == nil || actor == nil || eoOwnerCheckOff(ctx) {
		return nil
	}
	conf, err := eoParseOwnerOnly(cfg)
	if err != nil || !eoHas(conf.Transitions, t.Code) {
		return err
	}
	owner := eoOwnerOf(conf, rec, eoFlattenStored(rec))
	allowed := owner != nil && *owner == actor.ID
	if owner == nil {
		if allowed, err = eoOwnerAllows(ctx, read, conf, rec, actor); err != nil {
			return err
		}
	}
	if !allowed {
		return fmt.Errorf("transition %q: %w: only the owner may run it", t.Code, ErrEOTransitionNotPermitted)
	}
	return nil
}

func eoCheckOwnerEdit(ctx context.Context, read EOCapabilityReader, caps []EOEnabledCapability, rec *models.EORecord, actor *models.User) error {
	cfg, ok := eoCapabilityConfig(caps, EOOwnerOnlyKey)
	if !ok || rec == nil || actor == nil || eoOwnerCheckOff(ctx) {
		return nil
	}
	conf, err := eoParseOwnerOnly(cfg)
	if err != nil {
		return err
	}
	for _, role := range actor.Roles {
		if eoHas(conf.EditorRoles, role.Code) {
			return nil
		}
	}
	allowed, err := eoOwnerAllows(ctx, read, conf, rec, actor)
	if err != nil {
		return err
	}
	if !allowed {
		return fmt.Errorf("record %s: %w", rec.Reference, ErrEOOwnerOnly)
	}
	return nil
}

func EOEditBlocked(ctx context.Context, records repository.EORecordRepository, types repository.EORecordTypeRepository, rec *models.EORecord, actor *models.User) (bool, error) {
	if rec == nil || actor == nil || eoIsNil(records) || eoIsNil(types) {
		return false, nil
	}
	t, err := types.GetByID(ctx, rec.RecordTypeID)
	if err != nil || t == nil {
		return false, err
	}
	caps, err := CapabilitiesFor(t)
	if err != nil {
		return false, err
	}
	err = eoCheckOwnerEdit(ctx, eoNewCapabilityReader(records, types), caps, rec, actor)
	if errors.Is(err, ErrEOOwnerOnly) {
		return true, nil
	}
	return false, err
}
