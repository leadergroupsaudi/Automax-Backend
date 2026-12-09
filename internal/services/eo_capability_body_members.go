package services

import (
	"context"
	"fmt"

	"github.com/automax/backend/internal/models"
	"github.com/automax/backend/pkg/i18n"
	"github.com/google/uuid"
	"gorm.io/datatypes"
)

const EOBodyMembersKey = "body_members"

type eoBodyMemberSource interface {
	UserInBody(ctx context.Context, userID, bodyID uuid.UUID) (bool, error)
}

func (d *eoCapabilityReader) UserInBody(ctx context.Context, userID, bodyID uuid.UUID) (bool, error) {
	return d.records.UserInBody(ctx, userID, bodyID)
}

type eoBodyMembersPair struct {
	BodyKey  string   `json:"body_key"`
	UserKeys []string `json:"user_keys"`
}

type eoBodyMembersConfig struct {
	Pairs []eoBodyMembersPair `json:"pairs"`
}

type eoBodyMembersCapability struct {
	eoConfigOnlyCapability
}

func NewEOBodyMembersCapability() Capability {
	return &eoBodyMembersCapability{eoConfigOnlyCapability{key: EOBodyMembersKey, parse: func(cfg datatypes.JSON) error {
		_, err := eoParseBodyMembers(cfg)
		return err
	}}}
}

func eoParseBodyMembers(cfg datatypes.JSON) (eoBodyMembersConfig, error) {
	var conf eoBodyMembersConfig
	if err := eoDecodeStrict(cfg, EOBodyMembersKey, &conf); err != nil {
		return conf, err
	}
	if len(conf.Pairs) == 0 {
		return conf, fmt.Errorf("%s: pairs are required", EOBodyMembersKey)
	}
	for _, p := range conf.Pairs {
		if p.BodyKey == "" || len(p.UserKeys) == 0 {
			return conf, fmt.Errorf("%s: every pair needs body_key and user_keys", EOBodyMembersKey)
		}
	}
	return conf, nil
}

func eoMemberID(v any) *uuid.UUID {
	id, err := uuid.Parse(eoIDString(v))
	if err != nil || id == uuid.Nil {
		return nil
	}
	return &id
}

func (c *eoBodyMembersCapability) Validate(ctx context.Context, read EOCapabilityReader, rec *models.EORecord, cfg datatypes.JSON) (map[string]string, error) {
	conf, err := eoParseBodyMembers(cfg)
	if err != nil || rec == nil || eoIsSystemRun(ctx) {
		return nil, err
	}
	src, ok := read.(eoBodyMemberSource)
	if !ok {
		return nil, nil
	}
	var stored map[string]any
	if rec.ID != uuid.Nil {
		was, err := read.Record(ctx, rec.ID)
		if err != nil {
			return nil, fmt.Errorf("%s: read stored record: %w", EOBodyMembersKey, err)
		}
		if was != nil {
			stored = eoFlattenStored(was)
		}
	}
	values := eoFlattenStored(rec)
	errs := map[string]string{}
	for _, p := range conf.Pairs {
		body := eoMemberID(values[p.BodyKey])
		if body == nil {
			continue
		}
		bodySame := stored != nil && eoIDString(stored[p.BodyKey]) == body.String()
		for _, key := range p.UserKeys {
			user := eoMemberID(values[key])
			if user == nil {
				continue
			}
			if bodySame && eoIDString(stored[key]) == user.String() {
				continue
			}
			in, err := src.UserInBody(ctx, *user, *body)
			if err != nil {
				return nil, fmt.Errorf("%s: %w", EOBodyMembersKey, err)
			}
			if !in {
				errs[key] = i18n.T(ctx, "eo_user_not_in_body")
			}
		}
	}
	return errs, nil
}
