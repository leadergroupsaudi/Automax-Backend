package services

import (
	"context"
	"encoding/json"
	"fmt"
	"log"

	"github.com/automax/backend/internal/models"
	"github.com/automax/backend/internal/repository"
)

const eoRollupRefreshMaxDepth = 6

func eoRefreshAncestorRollups(ctx context.Context, records repository.EORecordRepository, rec *models.EORecord) {
	if rec == nil || records == nil || rec.ParentRecordID == nil {
		return
	}
	err := records.Transaction(ctx, func(r repository.EORecordRepository, rt repository.EORecordTypeRepository, _ repository.EOTimerRepository) error {
		child := rec
		for depth := 0; depth < eoRollupRefreshMaxDepth && child.ParentRecordID != nil; depth++ {
			parent, err := r.GetAnyByID(ctx, *child.ParentRecordID)
			if err != nil || parent == nil {
				return err
			}
			if err := eoRefreshRollupsOf(ctx, r, rt, parent); err != nil {
				return err
			}
			child = parent
		}
		return nil
	})
	if err != nil {
		log.Printf("eo: record %s: roll-up refresh failed: %v", rec.Reference, err)
	}
}

func eoRefreshRollupsOf(ctx context.Context, r repository.EORecordRepository, rt repository.EORecordTypeRepository, parent *models.EORecord) error {
	t, err := rt.GetByID(ctx, parent.RecordTypeID)
	if err != nil || t == nil {
		return err
	}
	fields, err := eoEffectiveFields(ctx, rt, t)
	if err != nil {
		return err
	}
	keys := eoChildRollupKeys(fields)
	if len(keys) == 0 {
		return nil
	}
	fresh, err := r.LockForUpdate(ctx, parent.ID, parent.RecordTypeID)
	if err != nil || fresh == nil {
		return err
	}
	before := eoFlattenStored(fresh)
	eoApplyDerived(ctx, fields, fresh, &eoRecordDeps{records: r, types: rt})
	after := eoFlattenStored(fresh)
	for _, k := range keys {
		if !eoValuesEqual(before[k], after[k]) {
			if err := r.Update(ctx, fresh); err != nil {
				return fmt.Errorf("store the roll-ups of %s: %w", fresh.Reference, err)
			}
			return nil
		}
	}
	return nil
}

func eoChildRollupKeys(fields []models.EOFieldDef) []string {
	var keys []string
	for _, f := range fields {
		if f.Provenance != models.EOProvenanceDerived || len(f.RecomputeOn) == 0 {
			continue
		}
		var deps []eoDependency
		if err := json.Unmarshal(f.RecomputeOn, &deps); err != nil {
			continue
		}
		for _, d := range deps {
			if d.Scope == eoScopeChild {
				keys = append(keys, f.Key)
				break
			}
		}
	}
	return keys
}
