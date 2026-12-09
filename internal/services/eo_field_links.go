package services

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/google/uuid"

	"github.com/automax/backend/internal/models"
	"github.com/automax/backend/internal/repository"
	"github.com/automax/backend/pkg/i18n"
)

type eoFieldLinkConfig struct {
	LinkTypeKey string `json:"link_type_key"`
}

func eoFieldLinkTypeKey(f models.EOFieldDef) string {
	if f.Kind != models.EOKindLink || len(f.Config) == 0 {
		return ""
	}
	var c eoFieldLinkConfig
	if err := json.Unmarshal(f.Config, &c); err != nil {
		return ""
	}
	return strings.TrimSpace(c.LinkTypeKey)
}

func eoFieldLinks(ctx context.Context, r repository.EORecordRepository, rt repository.EORecordTypeRepository, fields []models.EOFieldDef, rec *models.EORecord, isNew bool, actor *models.User) ([]*models.EORecordLink, error) {
	values := eoFlattenStored(rec)
	var existing []models.EORecordLink
	if !isNew {
		var err error
		if existing, err = r.LinksFrom(ctx, rec.ID); err != nil {
			return nil, err
		}
	}
	errs := map[string]string{}
	var out []*models.EORecordLink
	for _, f := range fields {
		key := eoFieldLinkTypeKey(f)
		if key == "" {
			continue
		}
		raw := strings.TrimSpace(fmt.Sprint(values[f.Key]))
		if eoIsEmpty(values[f.Key]) {
			raw = ""
		}
		var current *models.EORecordLink
		for i := range existing {
			if existing[i].LinkTypeKey == key && existing[i].FromRecordID == rec.ID {
				current = &existing[i]
				break
			}
		}
		if current != nil {
			if raw != current.ToRecordID.String() {
				errs[f.Key] = i18n.T(ctx, "eo_field_link_fixed")
			}
			continue
		}
		if raw == "" {
			continue
		}
		targetID, err := uuid.Parse(raw)
		if err != nil {
			errs[f.Key] = i18n.T(ctx, "eo_field_link_target_missing")
			continue
		}
		target, err := r.GetAnyByID(ctx, targetID)
		if err != nil {
			return nil, err
		}
		if target == nil {
			errs[f.Key] = i18n.T(ctx, "eo_field_link_target_missing")
			continue
		}
		lt, err := rt.GetLinkTypeByKey(ctx, key)
		if err != nil {
			return nil, err
		}
		if lt == nil {
			return nil, fmt.Errorf("field %q names link type %q, which does not exist", f.Key, key)
		}
		if err := ValidateLink(lt, rec, target, existing); err != nil {
			errs[f.Key] = i18n.T(ctx, "eo_field_link_target_invalid")
			continue
		}
		out = append(out, &models.EORecordLink{
			ID:               uuid.New(),
			FromRecordID:     rec.ID,
			FromRecordTypeID: rec.RecordTypeID,
			ToRecordID:       target.ID,
			ToRecordTypeID:   target.RecordTypeID,
			LinkTypeKey:      lt.Key,
			CreatedByID:      &actor.ID,
		})
	}
	if err := eoValidationError(errs); err != nil {
		return nil, err
	}
	return out, nil
}
