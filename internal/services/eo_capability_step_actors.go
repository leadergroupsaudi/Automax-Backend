package services

import (
	"context"
	"fmt"

	"github.com/automax/backend/internal/models"
	"github.com/google/uuid"
	"gorm.io/datatypes"
)

const EOStepActorsKey = "step_actors"

type eoStepActorsRule struct {
	Transition   string   `json:"transition"`
	BodyKeys     []string `json:"body_keys"`
	ChildTypeKey string   `json:"child_type_key"`
	ChildBodyKey string   `json:"child_body_key"`
	OwnerKey     string   `json:"owner_key"`
}

type eoStepActorsConfig struct {
	Steps       []eoStepActorsRule `json:"steps"`
	DeniedRoles []string           `json:"denied_roles"`
}

type eoStepActorsCapability struct {
	eoConfigOnlyCapability
}

func NewEOStepActorsCapability() Capability {
	return &eoStepActorsCapability{eoConfigOnlyCapability{key: EOStepActorsKey, parse: func(cfg datatypes.JSON) error {
		_, err := eoParseStepActors(cfg)
		return err
	}}}
}

func eoParseStepActors(cfg datatypes.JSON) (eoStepActorsConfig, error) {
	var conf eoStepActorsConfig
	if err := eoDecodeStrict(cfg, EOStepActorsKey, &conf); err != nil {
		return conf, err
	}
	if len(conf.Steps) == 0 {
		return conf, fmt.Errorf("%s: steps are required", EOStepActorsKey)
	}
	for _, s := range conf.Steps {
		if s.Transition == "" || (len(s.BodyKeys) == 0 && s.ChildTypeKey == "") {
			return conf, fmt.Errorf("%s: every step needs transition and body_keys or child_type_key", EOStepActorsKey)
		}
		if (s.ChildTypeKey == "") != (s.ChildBodyKey == "") {
			return conf, fmt.Errorf("%s: child_type_key and child_body_key go together", EOStepActorsKey)
		}
	}
	return conf, nil
}

func eoCheckStepActor(ctx context.Context, read EOCapabilityReader, caps []EOEnabledCapability, rec *models.EORecord, t *models.WorkflowTransition, actor *models.User) error {
	cfg, ok := eoCapabilityConfig(caps, EOStepActorsKey)
	if !ok || rec == nil || t == nil || actor == nil {
		return nil
	}
	conf, err := eoParseStepActors(cfg)
	if err != nil {
		return err
	}
	for _, step := range conf.Steps {
		if step.Transition != t.Code {
			continue
		}
		for _, role := range actor.Roles {
			if eoHas(conf.DeniedRoles, role.Code) {
				return fmt.Errorf("transition %q: %w: it belongs to the department, not to role %q", t.Code, ErrEOTransitionNotPermitted, role.Code)
			}
		}
		if step.OwnerKey != "" {
			owner := eoMemberID(eoFlattenStored(rec)[step.OwnerKey])
			if owner == nil {
				owner = rec.AssignedUserID
			}
			if owner != nil {
				if *owner != actor.ID {
					return fmt.Errorf("transition %q: %w: only the owner may run it", t.Code, ErrEOTransitionNotPermitted)
				}
				continue
			}
		}
		in, err := eoActorInStepBodies(ctx, read, step, rec, actor.ID)
		if err != nil {
			return err
		}
		if !in {
			return fmt.Errorf("transition %q: %w: the actor is not in the department it belongs to", t.Code, ErrEOTransitionNotPermitted)
		}
	}
	return nil
}

func eoActorInStepBodies(ctx context.Context, read EOCapabilityReader, step eoStepActorsRule, rec *models.EORecord, actorID uuid.UUID) (bool, error) {
	src, ok := read.(eoBodyMemberSource)
	if !ok {
		return false, fmt.Errorf("%s: the reader cannot answer department membership", EOStepActorsKey)
	}
	values := eoFlattenStored(rec)
	var bodies []*uuid.UUID
	for _, key := range step.BodyKeys {
		bodies = append(bodies, eoMemberID(values[key]))
	}
	if step.ChildTypeKey != "" {
		children, err := read.Children(ctx, rec.ID, step.ChildTypeKey)
		if err != nil {
			return false, fmt.Errorf("%s: read %s: %w", EOStepActorsKey, step.ChildTypeKey, err)
		}
		for i := range children {
			bodies = append(bodies, eoMemberID(eoFlattenStored(&children[i])[step.ChildBodyKey]))
		}
	}
	seen := map[uuid.UUID]bool{}
	for _, body := range bodies {
		if body == nil || seen[*body] {
			continue
		}
		seen[*body] = true
		in, err := src.UserInBody(ctx, actorID, *body)
		if err != nil {
			return false, fmt.Errorf("%s: %w", EOStepActorsKey, err)
		}
		if in {
			return true, nil
		}
	}
	return false, nil
}
