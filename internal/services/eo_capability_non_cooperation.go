package services

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/automax/backend/internal/models"
	"github.com/automax/backend/pkg/i18n"
	"github.com/google/uuid"
	"gorm.io/datatypes"
)

const EONonCooperationKey = "non_cooperation"

type eoNonCooperationConfig struct {
	Transitions    []string `json:"transitions"`
	RequestKey     string   `json:"request_key"`
	ContactKey     string   `json:"contact_key"`
	RequestTypeKey string   `json:"request_type_key"`
	ApprovedStates []string `json:"approved_states"`
	OwnerKey       string   `json:"owner_key"`
}

type eoNonCooperationCapability struct {
	eoConfigOnlyCapability
}

func NewEONonCooperationCapability() Capability {
	return &eoNonCooperationCapability{eoConfigOnlyCapability{key: EONonCooperationKey, parse: func(cfg datatypes.JSON) error {
		_, err := eoParseNonCooperation(cfg)
		return err
	}}}
}

func eoParseNonCooperation(cfg datatypes.JSON) (eoNonCooperationConfig, error) {
	var conf eoNonCooperationConfig
	if err := eoDecodeConfig(cfg, &conf); err != nil {
		return conf, fmt.Errorf("%s: %w", EONonCooperationKey, err)
	}
	if len(conf.Transitions) == 0 || conf.RequestKey == "" || conf.ContactKey == "" || conf.RequestTypeKey == "" || len(conf.ApprovedStates) == 0 {
		return conf, fmt.Errorf("%s: transitions, request_key, contact_key, request_type_key and approved_states are required", EONonCooperationKey)
	}
	if conf.OwnerKey == "" {
		conf.OwnerKey = "owner"
	}
	return conf, nil
}

func eoSupportContactPrefix(reference string) string {
	return fmt.Sprintf("Contact recorded (%s, ", reference)
}

func eoTaskOwner(task *models.EORecord, ownerKey string) uuid.UUID {
	if id := eoSupportUserID(eoFlattenStored(task)[ownerKey]); id != nil {
		return *id
	}
	if task.AssignedUserID != nil {
		return *task.AssignedUserID
	}
	return task.CreatedByID
}

func (c *eoNonCooperationCapability) OnTransition(ctx context.Context, read EOCapabilityReader, rec *models.EORecord, t *models.WorkflowTransition, cfg datatypes.JSON) error {
	conf, err := eoParseNonCooperation(cfg)
	if err != nil || t == nil || eoIsSystemRun(ctx) || !eoHas(conf.Transitions, t.Code) {
		return err
	}
	actor, _ := ctx.Value(eoActorCtxKey{}).(*models.User)
	if actor == nil || actor.ID != eoTaskOwner(rec, conf.OwnerKey) {
		return eoValidationError(map[string]string{"transition": i18n.T(ctx, "eo_noncoop_owner_only")})
	}
	bag := eoDecodeValues(rec.Values)
	reqID := eoSupportUserID(bag[conf.RequestKey])
	if reqID == nil {
		return eoValidationError(map[string]string{conf.RequestKey: i18n.T(ctx, "eo_noncoop_request_missing")})
	}
	req, err := read.Record(ctx, *reqID)
	if err != nil {
		return fmt.Errorf("%s: load support request: %w", EONonCooperationKey, err)
	}
	reqType, err := read.RecordType(ctx, conf.RequestTypeKey)
	if err != nil {
		return fmt.Errorf("%s: %w", EONonCooperationKey, err)
	}
	if reqType == nil {
		return fmt.Errorf("%s: request_type_key %q names no record type", EONonCooperationKey, conf.RequestTypeKey)
	}
	if req == nil || req.RecordTypeID != reqType.ID || req.ParentRecordID == nil || *req.ParentRecordID != rec.ID {
		return eoValidationError(map[string]string{conf.RequestKey: i18n.T(ctx, "eo_noncoop_request_not_this_task")})
	}
	state, err := read.StateCode(ctx, req.StateID)
	if err != nil {
		return fmt.Errorf("%s: read support request state: %w", EONonCooperationKey, err)
	}
	if !eoHas(conf.ApprovedStates, state) {
		return eoValidationError(map[string]string{conf.RequestKey: i18n.Tf(ctx, "eo_noncoop_request_not_approved", req.Reference)})
	}
	entries, err := read.History(ctx, rec.ID, rec.RecordTypeID)
	if err != nil {
		return fmt.Errorf("%s: read task history: %w", EONonCooperationKey, err)
	}
	prefix := eoSupportContactPrefix(req.Reference)
	var contact *models.EORecordHistoryEntry
	for i := range entries {
		if strings.HasPrefix(entries[i].Comment, prefix) {
			contact = &entries[i]
			break
		}
	}
	if contact == nil {
		return eoValidationError(map[string]string{conf.RequestKey: i18n.Tf(ctx, "eo_noncoop_no_contact", req.Reference)})
	}
	bag[conf.ContactKey] = fmt.Sprintf("%s: %s", contact.CreatedAt.UTC().Format("2006-01-02 15:04 UTC"), contact.Comment)
	raw, err := json.Marshal(bag)
	if err != nil {
		return fmt.Errorf("%s: encode values: %w", EONonCooperationKey, err)
	}
	rec.Values = raw
	return nil
}

func (c *eoNonCooperationCapability) CheckUpdate(ctx context.Context, read EOCapabilityReader, rec *models.EORecord, before, after, submitted map[string]any, cfg datatypes.JSON) (map[string]string, error) {
	conf, err := eoParseNonCooperation(cfg)
	if err != nil {
		return nil, err
	}
	errs := map[string]string{}
	for _, k := range []string{conf.RequestKey, conf.ContactKey} {
		if _, sent := submitted[k]; sent && eoComparable(before[k]) != eoComparable(after[k]) {
			errs[k] = i18n.T(ctx, "eo_noncoop_set_by_report")
		}
	}
	return errs, nil
}
