package services

import (
	"context"

	"github.com/automax/backend/internal/models"
	"github.com/automax/backend/internal/repository"
	"github.com/automax/backend/pkg/i18n"
	"github.com/google/uuid"
)

const eoArchiveRootTypeKey = "eo_directive"

func EOArchivedBy(ctx context.Context, records repository.EORecordRepository, types repository.EORecordTypeRepository, rec *models.EORecord) (*models.EORecord, error) {
	if rec == nil || eoIsNil(records) || eoIsNil(types) {
		return nil, nil
	}
	root, err := types.GetByKey(ctx, eoArchiveRootTypeKey)
	if err != nil || root == nil {
		return nil, err
	}
	if rec.RecordTypeID == root.ID {
		if rec.ClosedAt != nil {
			return rec, nil
		}
		return nil, nil
	}
	if rec.ParentRecordID == nil {
		return nil, nil
	}
	ancestors, err := WalkAncestors(ctx, rec, func(id uuid.UUID) (*models.EORecord, error) {
		return records.GetAnyByID(ctx, id)
	}, 0)
	if err != nil {
		return nil, err
	}
	for i := range ancestors {
		if ancestors[i].RecordTypeID == root.ID {
			if ancestors[i].ClosedAt != nil {
				return &ancestors[i], nil
			}
			return nil, nil
		}
	}
	return nil, nil
}

func EOArchivedMessage(ctx context.Context, root *models.EORecord) string {
	return i18n.Tf(ctx, "eo_record_archived", root.Reference)
}

func eoRefuseArchived(ctx context.Context, records repository.EORecordRepository, types repository.EORecordTypeRepository, rec *models.EORecord) error {
	if eoIsSystemRun(ctx) {
		return nil
	}
	root, err := EOArchivedBy(ctx, records, types, rec)
	if err != nil {
		return err
	}
	if root == nil {
		return nil
	}
	return eoValidationError(map[string]string{"status": EOArchivedMessage(ctx, root)})
}
