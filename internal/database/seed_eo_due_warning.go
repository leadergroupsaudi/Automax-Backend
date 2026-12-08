package database

import (
	"encoding/json"
	"fmt"
	"log"

	"github.com/automax/backend/internal/models"
	"github.com/google/uuid"
	"gorm.io/datatypes"
	"gorm.io/gorm"
)

const (
	eoDueWarningStepKey       = "dir_drf_due_warning"
	eoDueWarningCapabilityKey = "due_warning"
	// days before the due date: three days before, and again on the due date (CFF 5.1)
	eoDueWarningConfig = `{"days":[3,0]}`
)

// the records of the Directives and Decisions flow that carry a due date
var eoDueAlertTypeKeys = []string{eoDirectiveTypeKey, eoAssignmentTypeKey}

// eoEnableDueWarning turns due_warning on for decisions and assignments, and sets the warning
// timers for the open records already there. It runs after the DIR/DRF rework, because that
// rewrites their capabilities.
func eoEnableDueWarning(tx *gorm.DB) error {
	var conf struct {
		Days []int `json:"days"`
	}
	if err := json.Unmarshal([]byte(eoDueWarningConfig), &conf); err != nil {
		return fmt.Errorf("read %s config: %w", eoDueWarningCapabilityKey, err)
	}
	for _, typeKey := range eoDueAlertTypeKeys {
		typeID, added, err := eoAddCapability(tx, typeKey, eoDueWarningCapabilityKey, eoDueWarningConfig)
		if err != nil {
			return err
		}
		if !added {
			continue
		}
		var timers int64
		for i, days := range conf.Days {
			payload, err := json.Marshal(map[string]any{"warning": i + 1, "days": conf.Days})
			if err != nil {
				return fmt.Errorf("encode %s payload: %w", eoDueWarningCapabilityKey, err)
			}
			res := tx.Exec(`INSERT INTO eo_timers (id, record_id, record_type_id, fire_at, capability_key, payload, status, created_at)
				SELECT gen_random_uuid(), r.id, r.record_type_id, r.due_date - make_interval(days => ?), ?, CAST(? AS jsonb), ?, NOW()
				FROM eo_records r
				WHERE r.record_type_id = ? AND r.deleted_at IS NULL AND r.closed_at IS NULL AND r.due_date + interval '1 day' > NOW()`,
				days, eoDueWarningCapabilityKey, string(payload), models.EOTimerPending, typeID)
			if res.Error != nil {
				return fmt.Errorf("set due warning %d on existing %s records: %w", i+1, typeKey, res.Error)
			}
			timers += res.RowsAffected
		}
		log.Printf("EO DIR/DRF seed: %s now enables %s (%d warning timer(s) set)", typeKey, eoDueWarningCapabilityKey, timers)
	}
	return nil
}

// eoAddCapability adds a capability to a record type, unless the type already has it.
func eoAddCapability(tx *gorm.DB, typeKey, capKey, config string) (uuid.UUID, bool, error) {
	var ty models.EORecordType
	if err := tx.Where("key = ?", typeKey).Limit(1).Find(&ty).Error; err != nil {
		return uuid.Nil, false, fmt.Errorf("find record type %q: %w", typeKey, err)
	}
	if ty.ID == uuid.Nil {
		return uuid.Nil, false, fmt.Errorf("record type %q is not seeded", typeKey)
	}
	var caps []map[string]json.RawMessage
	if len(ty.Capabilities) > 0 {
		if err := json.Unmarshal(ty.Capabilities, &caps); err != nil {
			return uuid.Nil, false, fmt.Errorf("%s capabilities %s do not decode: %w", typeKey, ty.Capabilities, err)
		}
	}
	for _, c := range caps {
		var key string
		if err := json.Unmarshal(c["key"], &key); err == nil && key == capKey {
			return ty.ID, false, nil
		}
	}
	keyJSON, _ := json.Marshal(capKey)
	caps = append(caps, map[string]json.RawMessage{"key": keyJSON, "config": json.RawMessage(config)})
	blob, err := json.Marshal(caps)
	if err != nil {
		return uuid.Nil, false, fmt.Errorf("encode %s capabilities: %w", typeKey, err)
	}
	if err := tx.Model(&models.EORecordType{}).Where("id = ?", ty.ID).
		Update("capabilities", datatypes.JSON(blob)).Error; err != nil {
		return uuid.Nil, false, fmt.Errorf("enable %s on %s: %w", capKey, typeKey, err)
	}
	return ty.ID, true, nil
}
