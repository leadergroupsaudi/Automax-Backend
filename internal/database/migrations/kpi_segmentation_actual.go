package migrations

import (
	"log"

	"gorm.io/gorm"
)

// MigrateKpiSegmentationActual moves kpi_segmentations to the KPI
// Segmentation CR, where a segment divides a metric's quarter Actual and has
// no Target or Achievement. Runs after AutoMigrate has added metric_id,
// actual, version, created_by_id and updated_by_id.
//
//   - Legacy rows (no metric) keep their data: Achievement, the value they
//     recorded, is copied into Actual. Target/Achievement columns are kept,
//     unread. Legacy rows cannot be checked against a metric Actual; their
//     count is logged for admin review (they can be deleted and re-entered
//     under a metric on the Segmentation screen).
//   - One segment name + zone per KPI, metric, year, quarter and dimension,
//     among non-deleted rows linked to a metric.
//   - A "Department" segmentation dimension exists, the dialog's default.
//
// Idempotent: safe to run on every startup.
func MigrateKpiSegmentationActual(db *gorm.DB) error {
	if !hasTable(db, "kpi_segmentations") {
		return nil
	}

	res := db.Exec(`
		UPDATE kpi_segmentations
		SET actual = achievement
		WHERE metric_id IS NULL AND actual = 0 AND achievement <> 0
	`)
	if res.Error != nil {
		log.Printf("kpi segmentation: failed to copy achievement into actual: %v", res.Error)
	} else if res.RowsAffected > 0 {
		log.Printf("kpi segmentation: copied achievement into actual on %d legacy segment rows", res.RowsAffected)
	}

	if err := db.Exec(`
		CREATE INDEX IF NOT EXISTS idx_kpi_segmentation_split
		ON kpi_segmentations (kpi_type, kpi_code, metric_id, year, quarter)
		WHERE deleted_at IS NULL
	`).Error; err != nil {
		log.Printf("Warning: failed to create kpi_segmentations split index: %v", err)
	}

	// SEG-MONTH: the unique rule now includes month, so "IT" can exist in
	// the Q1 split and in the Jan split. The old index (without month) is
	// dropped. To revert: drop idx_kpi_segmentation_unique_month, delete
	// month splits (month <> 0), and restore the original block:
	//   CREATE UNIQUE INDEX IF NOT EXISTS idx_kpi_segmentation_unique
	//   ON kpi_segmentations (kpi_type, kpi_code, metric_id, year, quarter,
	//     lower(dimension_name), lower(segment_name), lower(COALESCE(zone, '')))
	//   WHERE deleted_at IS NULL AND metric_id IS NOT NULL
	if err := db.Exec(`DROP INDEX IF EXISTS idx_kpi_segmentation_unique`).Error; err != nil {
		log.Printf("Warning: failed to drop the old kpi_segmentations unique index: %v", err)
	}
	if err := db.Exec(`
		CREATE UNIQUE INDEX IF NOT EXISTS idx_kpi_segmentation_unique_month
		ON kpi_segmentations (
			kpi_type, kpi_code, metric_id, year, quarter, month,
			lower(dimension_name), lower(segment_name), lower(COALESCE(zone, ''))
		)
		WHERE deleted_at IS NULL AND metric_id IS NOT NULL
	`).Error; err != nil {
		log.Printf("Warning: failed to create kpi_segmentations unique index (duplicate segments need manual cleanup): %v", err)
	}

	// SEG-PERIOD: every split has a period code ("feb", "q1", "h1",
	// "annual"). Existing rows get theirs from quarter + month; the unique
	// rule and the split index move to period_code. To revert: drop
	// idx_kpi_segmentation_unique_period, delete rows with a half-year or
	// annual period (quarter = 0), and recreate idx_kpi_segmentation_unique_month.
	if res := db.Exec(`
		UPDATE kpi_segmentations
		SET period_code = CASE
			WHEN month BETWEEN 1 AND 12 THEN (ARRAY['jan','feb','mar','apr','may','jun','jul','aug','sep','oct','nov','dec'])[month]
			ELSE 'q' || quarter
		END
		WHERE (period_code IS NULL OR period_code = '') AND quarter BETWEEN 1 AND 4
	`); res.Error != nil {
		log.Printf("Warning: failed to fill kpi_segmentations.period_code: %v", res.Error)
	} else if res.RowsAffected > 0 {
		log.Printf("kpi segmentation: filled period_code on %d rows", res.RowsAffected)
	}
	if err := db.Exec(`DROP INDEX IF EXISTS idx_kpi_segmentation_unique_month`).Error; err != nil {
		log.Printf("Warning: failed to drop the kpi_segmentations month unique index: %v", err)
	}
	if err := db.Exec(`
		CREATE UNIQUE INDEX IF NOT EXISTS idx_kpi_segmentation_unique_period
		ON kpi_segmentations (
			kpi_type, kpi_code, metric_id, year, period_code,
			lower(dimension_name), lower(segment_name), lower(COALESCE(zone, ''))
		)
		WHERE deleted_at IS NULL AND metric_id IS NOT NULL
	`).Error; err != nil {
		log.Printf("Warning: failed to create kpi_segmentations period unique index: %v", err)
	}
	if err := db.Exec(`
		CREATE INDEX IF NOT EXISTS idx_kpi_segmentation_split_period
		ON kpi_segmentations (kpi_type, kpi_code, metric_id, year, period_code)
		WHERE deleted_at IS NULL
	`).Error; err != nil {
		log.Printf("Warning: failed to create kpi_segmentations period split index: %v", err)
	}

	var legacy int64
	db.Raw(`SELECT COUNT(*) FROM kpi_segmentations WHERE deleted_at IS NULL AND metric_id IS NULL`).Scan(&legacy)
	if legacy > 0 {
		log.Printf("kpi segmentation: %d legacy segment rows are not linked to a metric and are not checked against an Actual; review them on the Segmentation screen", legacy)
	}

	if hasTable(db, "kpi_segmentation_dimensions") {
		if err := db.Exec(`
			INSERT INTO kpi_segmentation_dimensions (id, name_en, name_ar, is_active, created_at, updated_at)
			SELECT gen_random_uuid(), 'Department', 'الإدارة', true, NOW(), NOW()
			WHERE NOT EXISTS (
				SELECT 1 FROM kpi_segmentation_dimensions WHERE lower(name_en) = 'department'
			)
		`).Error; err != nil {
			log.Printf("Warning: failed to seed the Department segmentation dimension: %v", err)
		}
	}

	return nil
}
