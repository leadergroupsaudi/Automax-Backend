package migrations

import (
	"gorm.io/gorm"
)

// MigrateEscalationPolicyDepartments copies the one department_id of a policy into
// department_ids, now that a policy can be for several departments. It only fills empty
// lists, so running it again changes nothing.
func MigrateEscalationPolicyDepartments(db *gorm.DB) error {
	if !db.Migrator().HasColumn("escalation_policies", "department_id") {
		return nil
	}
	return db.Exec(`UPDATE escalation_policies SET department_ids = ARRAY[department_id::text]
		WHERE department_id IS NOT NULL AND (department_ids IS NULL OR cardinality(department_ids) = 0)`).Error
}
