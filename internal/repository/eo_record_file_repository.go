package repository

import (
	"context"

	"github.com/automax/backend/internal/models"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// EORecordFileRepository stores upload metadata for EO record files
// (eo_record_files). It never decides which files a record has; the record's
// field values do.
type EORecordFileRepository interface {
	// Create inserts the row. A second upload row for the same
	// (record_id, documenta_file_id) is ignored, not an error.
	Create(ctx context.Context, f *models.EORecordFile) error
	// ListByRecord returns the rows of recordID whose Documenta id is in
	// fileIDs, with the uploader's roles and departments preloaded.
	ListByRecord(ctx context.Context, recordID uuid.UUID, fileIDs []string) ([]models.EORecordFile, error)
	// Get returns the row for one file of a record, or nil when there is none.
	Get(ctx context.Context, recordID uuid.UUID, fileID string) (*models.EORecordFile, error)
}

type eoRecordFileRepository struct {
	db *gorm.DB
}

func NewEORecordFileRepository(db *gorm.DB) EORecordFileRepository {
	return &eoRecordFileRepository{db: db}
}

func (r *eoRecordFileRepository) Create(ctx context.Context, f *models.EORecordFile) error {
	return r.db.WithContext(ctx).
		Clauses(clause.OnConflict{
			Columns:   []clause.Column{{Name: "record_id"}, {Name: "documenta_file_id"}},
			DoNothing: true,
		}).
		Create(f).Error
}

func (r *eoRecordFileRepository) ListByRecord(ctx context.Context, recordID uuid.UUID, fileIDs []string) ([]models.EORecordFile, error) {
	if len(fileIDs) == 0 {
		return nil, nil
	}
	var rows []models.EORecordFile
	err := r.db.WithContext(ctx).
		Preload("UploadedBy").
		Preload("UploadedBy.Roles").
		Preload("UploadedBy.Departments").
		Where("record_id = ? AND documenta_file_id IN ?", recordID, fileIDs).
		Find(&rows).Error
	return rows, err
}

func (r *eoRecordFileRepository) Get(ctx context.Context, recordID uuid.UUID, fileID string) (*models.EORecordFile, error) {
	var rows []models.EORecordFile
	if err := r.db.WithContext(ctx).
		Where("record_id = ? AND documenta_file_id = ?", recordID, fileID).
		Limit(1).Find(&rows).Error; err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, nil
	}
	return &rows[0], nil
}
