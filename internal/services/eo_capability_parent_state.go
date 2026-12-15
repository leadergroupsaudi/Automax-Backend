package services

import (
	"context"
	"fmt"

	"github.com/automax/backend/internal/models"
	"github.com/automax/backend/pkg/i18n"
	"gorm.io/datatypes"
)

const (
	EOParentStateKey      = "parent_state"
	eoParentStateErrorKey = "parent_record_id"
)

type eoParentStateConfig struct {
	ParentTypeKey string   `json:"parent_type_key"`
	States        []string `json:"states"`
	MessageKey    string   `json:"message_key"`
	WrongTypeKey  string   `json:"wrong_type_message_key"`
}

type eoParentStateCapability struct {
	eoConfigOnlyCapability
}

func NewEOParentStateCapability() Capability {
	return &eoParentStateCapability{eoConfigOnlyCapability{key: EOParentStateKey, parse: func(cfg datatypes.JSON) error {
		_, err := eoParseParentState(cfg)
		return err
	}}}
}

func eoParseParentState(cfg datatypes.JSON) (eoParentStateConfig, error) {
	var conf eoParentStateConfig
	if err := eoDecodeStrict(cfg, EOParentStateKey, &conf); err != nil {
		return conf, err
	}
	if conf.ParentTypeKey == "" || len(conf.States) == 0 {
		return conf, fmt.Errorf("%s: config needs parent_type_key and states", EOParentStateKey)
	}
	return conf, nil
}

func (c *eoParentStateCapability) Validate(ctx context.Context, read EOCapabilityReader, rec *models.EORecord, cfg datatypes.JSON) (map[string]string, error) {
	conf, err := eoParseParentState(cfg)
	if err != nil || rec == nil || eoIsSystemRun(ctx) {
		return nil, err
	}
	stored, err := read.Record(ctx, rec.ID)
	if err != nil {
		return nil, fmt.Errorf("%s: read stored record: %w", EOParentStateKey, err)
	}
	if stored != nil {
		return nil, nil
	}
	wrongType := func() map[string]string {
		if conf.WrongTypeKey == "" {
			return nil
		}
		return map[string]string{eoParentStateErrorKey: i18n.T(ctx, conf.WrongTypeKey)}
	}
	if rec.ParentRecordID == nil {
		return wrongType(), nil
	}
	parent, err := read.Record(ctx, *rec.ParentRecordID)
	if err != nil || parent == nil {
		return nil, err
	}
	pt, err := read.RecordType(ctx, conf.ParentTypeKey)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", EOParentStateKey, err)
	}
	if pt == nil || pt.ID != parent.RecordTypeID {
		return wrongType(), nil
	}
	code, err := read.StateCode(ctx, parent.StateID)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", EOParentStateKey, err)
	}
	if eoHas(conf.States, code) {
		return nil, nil
	}
	msg := conf.MessageKey
	if msg == "" {
		msg = "eo_parent_not_started"
	}
	return map[string]string{eoParentStateErrorKey: i18n.Tf(ctx, msg, parent.Reference)}, nil
}
