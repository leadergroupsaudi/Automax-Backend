package database

import (
	"fmt"
	"log"

	"gorm.io/gorm"
)

const eoPurgeRecordsStepKey = "purge_records_for_dir_drf_rework"

var eoPurgeRecordTables = []string{
	"eo_record_comments",
	"eo_record_history",
	"eo_record_links",
	"eo_escalation_events",
	"eo_timers",
	"eo_records",
	"eo_reference_sequences",
}

func eoPurgeRecords(tx *gorm.DB) (bool, error) {
	for _, table := range eoPurgeRecordTables {
		res := tx.Exec(fmt.Sprintf("DELETE FROM %s", table))
		if res.Error != nil {
			return false, fmt.Errorf("purge %s: %w", table, res.Error)
		}
		log.Printf("EO pilot seed: purged %d row(s) from %s", res.RowsAffected, table)
	}
	return true, nil
}
