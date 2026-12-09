package migrations

import (
	"fmt"
	"log"
	"strings"

	"gorm.io/gorm"
)

// MigrateUserPhoneUnique creates the partial unique index on users.phone that
// user_service.Register already assumes exists — it maps a 23505 on
// "idx_users_phone" to a "phone number already in use" message, but the index
// was never actually created. Until now phone uniqueness was enforced only by an
// application-level ExistsByPhone check, which is racy under concurrent creates.
//
// The index is partial on two conditions:
//   - a non-blank phone — phone is optional, so blank values must not collide with
//     each other (same shape as idx_users_national_id).
//   - deleted_at IS NULL — Postgres knows nothing about GORM's soft deletes, and
//     ExistsByPhone only looks at live rows; without this a soft-deleted user
//     would keep its number reserved forever while the app reported it as free.
//
// When the same number is on more than one live user, the oldest account keeps
// it and the later copies are cleared, then the index is created.
// Idempotent: safe to run on every startup.
func MigrateUserPhoneUnique(db *gorm.DB) error {
	if !hasTable(db, "users") {
		return nil
	}

	// Keep the oldest live account for each repeated number and clear the phone
	// on the later copies, so the unique index can be created.
	if err := clearDuplicateUserPhones(db); err != nil {
		log.Printf("Warning: could not clear duplicate user phones: %v", err)
	}

	if err := db.Exec(`
		CREATE UNIQUE INDEX IF NOT EXISTS idx_users_phone
		ON users (phone)
		WHERE phone <> '' AND deleted_at IS NULL
	`).Error; err != nil {
		// Don't block startup. The duplicates that can be cleared already were.
		// Report anything still blocking the index.
		log.Printf("Warning: failed to create unique index on users.phone: %v", err)
		logDuplicateUserPhones(db)
	}

	return nil
}

// clearDuplicateUserPhones keeps the earliest live user for each phone and
// clears the number on the later accounts that share it.
func clearDuplicateUserPhones(db *gorm.DB) error {
	type cleared struct {
		Email string
		Phone string
	}
	var rows []cleared
	err := db.Raw(`
		WITH ranked AS (
			SELECT id, phone,
				ROW_NUMBER() OVER (PARTITION BY phone ORDER BY created_at, id) AS n
			FROM users
			WHERE phone <> '' AND deleted_at IS NULL
		),
		updated AS (
			UPDATE users u
			SET phone = '', updated_at = NOW()
			FROM ranked r
			WHERE u.id = r.id AND r.n > 1
			RETURNING u.email, r.phone
		)
		SELECT email, phone FROM updated
	`).Scan(&rows).Error
	if err != nil {
		return err
	}
	if len(rows) == 0 {
		return nil
	}
	parts := make([]string, 0, len(rows))
	for _, row := range rows {
		parts = append(parts, fmt.Sprintf("%s (%s)", row.Email, row.Phone))
	}
	log.Printf("users.phone: kept the oldest account for each repeated number and cleared it on: %s", strings.Join(parts, ", "))
	return nil
}

// logDuplicateUserPhones lists the phone numbers that are blocking the unique index.
func logDuplicateUserPhones(db *gorm.DB) {
	var duplicates []struct {
		Phone string
		Count int64
	}

	err := db.Table("users").
		Select("phone, COUNT(*) AS count").
		Where("phone <> '' AND deleted_at IS NULL").
		Group("phone").
		Having("COUNT(*) > 1").
		Order("count DESC").
		Scan(&duplicates).Error
	if err != nil {
		log.Printf("Warning: could not list duplicate user phone numbers: %v", err)
		return
	}

	parts := make([]string, 0, len(duplicates))
	for _, d := range duplicates {
		parts = append(parts, fmt.Sprintf("%s (%d users)", d.Phone, d.Count))
	}
	log.Printf("users.phone is not unique yet - resolve these duplicates and restart: %s", strings.Join(parts, ", "))
}
