package repository

import (
	"context"
	"errors"

	"github.com/automax/backend/internal/models"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

type ZetronDeviceRepository interface {
	GetSettings(ctx context.Context) (*models.ZetronDeviceSettings, error)
	SaveSettings(ctx context.Context, row *models.ZetronDeviceSettings) error
	CreateLog(ctx context.Context, row *models.ZetronAlarmLog) error
	ListLogs(ctx context.Context, page, limit int) ([]models.ZetronAlarmLog, int64, error)
}

type zetronDeviceRepository struct {
	db *gorm.DB
}

func NewZetronDeviceRepository(db *gorm.DB) ZetronDeviceRepository {
	return &zetronDeviceRepository{db: db}
}

func (r *zetronDeviceRepository) GetSettings(ctx context.Context) (*models.ZetronDeviceSettings, error) {
	var row models.ZetronDeviceSettings
	err := r.db.WithContext(ctx).Order("updated_at desc").First(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &row, nil
}

func (r *zetronDeviceRepository) SaveSettings(ctx context.Context, row *models.ZetronDeviceSettings) error {
	if row.ID == uuid.Nil {
		row.ID = uuid.New()
	}
	return r.db.WithContext(ctx).Save(row).Error
}

func (r *zetronDeviceRepository) CreateLog(ctx context.Context, row *models.ZetronAlarmLog) error {
	if row.ID == uuid.Nil {
		row.ID = uuid.New()
	}
	return r.db.WithContext(ctx).Create(row).Error
}

func (r *zetronDeviceRepository) ListLogs(ctx context.Context, page, limit int) ([]models.ZetronAlarmLog, int64, error) {
	if page < 1 {
		page = 1
	}
	if limit < 1 || limit > 100 {
		limit = 20
	}
	var total int64
	q := r.db.WithContext(ctx).Model(&models.ZetronAlarmLog{})
	if err := q.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	var rows []models.ZetronAlarmLog
	err := q.Order("created_at desc").Offset((page - 1) * limit).Limit(limit).Find(&rows).Error
	return rows, total, err
}
