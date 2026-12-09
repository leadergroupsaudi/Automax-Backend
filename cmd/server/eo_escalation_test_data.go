package main

import (
	"context"
	"fmt"
	"log"
	"time"

	"github.com/automax/backend/internal/models"
	"github.com/automax/backend/internal/services"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

const (
	eoEscTestDataKey   = "eo_escalation_test_data"
	eoEscTestActor     = "eo.officer@test.local"
	eoEscTestOwner     = "a.manager@test.local"
	eoEscTestDirective = "eo_directive"
)

type eoEscTestRecord struct {
	title    string
	daysLate int
	note     string
}

var eoEscTestRecords = []eoEscTestRecord{
	{"ESC-1 Level 1 now", 4, "Level 1 (direct manager) now; level 2 at 7 days late; level 3 at 14 days late."},
	{"ESC-2 Level 2 now", 8, "Level 2 (grade above) now; level 3 at 14 days late."},
	{"ESC-3 Level 3 now", 19, "Level 3 (Executive Office) now."},
	{"ESC-4 Close to stop", 2, "Level 1 is due tomorrow. Close it before then; no escalation should follow."},
	{"ESC-5 Not late yet", -2, "Due in 2 days: a due-date warning first, then level 1 at 3 days late."},
}

func eoSeedEscalationTestData(ctx context.Context, db *gorm.DB, records services.EORecordService) {
	if err := eoSeedEscalationTestDataErr(ctx, db, records); err != nil {
		log.Printf("EO escalation test data: %v", err)
	}
}

func eoSeedEscalationTestDataErr(ctx context.Context, db *gorm.DB, records services.EORecordService) error {
	var done int64
	if err := db.WithContext(ctx).Model(&models.EOSeedStep{}).Where("key = ?", eoEscTestDataKey).Count(&done).Error; err != nil {
		return fmt.Errorf("read seed steps: %w", err)
	}
	if done > 0 {
		log.Printf("EO escalation test data: already created; delete eo_seed_steps row %q to create it again", eoEscTestDataKey)
		return nil
	}

	var actor, owner models.User
	if err := db.WithContext(ctx).Where("email = ? AND is_active", eoEscTestActor).Limit(1).Find(&actor).Error; err != nil {
		return fmt.Errorf("find %s: %w", eoEscTestActor, err)
	}
	if err := db.WithContext(ctx).Where("email = ? AND is_active", eoEscTestOwner).Limit(1).Find(&owner).Error; err != nil {
		return fmt.Errorf("find %s: %w", eoEscTestOwner, err)
	}
	var body models.Department
	if owner.ID != uuid.Nil {
		if err := db.WithContext(ctx).Where("manager_id = ? AND is_active", owner.ID).Order("name").Limit(1).Find(&body).Error; err != nil {
			return fmt.Errorf("find the department %s manages: %w", eoEscTestOwner, err)
		}
		if body.ID == uuid.Nil && owner.DepartmentID != nil {
			if err := db.WithContext(ctx).Where("id = ? AND is_active", *owner.DepartmentID).Limit(1).Find(&body).Error; err != nil {
				return fmt.Errorf("find the department of %s: %w", eoEscTestOwner, err)
			}
		}
		if body.ID == uuid.Nil {
			if err := db.WithContext(ctx).Where("is_active AND id IN (?)",
				db.Table("user_departments").Select("department_id").Where("user_id = ?", owner.ID)).
				Order("name").Limit(1).Find(&body).Error; err != nil {
				return fmt.Errorf("find the departments of %s: %w", eoEscTestOwner, err)
			}
		}
	}
	if actor.ID == uuid.Nil || owner.ID == uuid.Nil || body.ID == uuid.Nil {
		log.Printf("EO escalation test data: skipped, needs active user %s (found: %t), active user %s (found: %t) and an active department that %s manages or belongs to (found: %t)",
			eoEscTestActor, actor.ID != uuid.Nil, eoEscTestOwner, owner.ID != uuid.Nil, eoEscTestOwner, body.ID != uuid.Nil)
		return nil
	}
	var rt models.EORecordType
	if err := db.WithContext(ctx).Where("key = ?", eoEscTestDirective).Limit(1).Find(&rt).Error; err != nil {
		return fmt.Errorf("find record type %s: %w", eoEscTestDirective, err)
	}
	if rt.ID == uuid.Nil {
		log.Printf("EO escalation test data: skipped, no record type %s", eoEscTestDirective)
		return nil
	}

	now := time.Now().UTC()
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
	for _, r := range eoEscTestRecords {
		due := today.AddDate(0, 0, -r.daysLate)
		rec, err := records.Create(ctx, &models.EORecordCreateRequest{
			RecordTypeID: rt.ID,
			Values: map[string]any{
				"subject_en":       "[ESC TEST] " + r.title,
				"subject_ar":       "[اختبار التصعيد] " + r.title,
				"record_kind":      "directive",
				"description":      r.note,
				"directive_origin": "meeting",
				"origin_date":      today.AddDate(0, 0, -40).Format(time.RFC3339),
				"owning_body_id":   body.ID.String(),
				"priority":         "high",
				"due_date":         due.Format(time.RFC3339),
				"sensitivity":      "internal",
				"assigned_user_id": owner.ID.String(),
			},
		}, &actor)
		if err != nil {
			return fmt.Errorf("create %q: %w", r.title, err)
		}
		log.Printf("EO escalation test data: %s %s, due %s, owned by %s", rec.Reference, r.title, due.Format("2006-01-02"), body.Name)
	}
	if err := db.WithContext(ctx).Create(&models.EOSeedStep{Key: eoEscTestDataKey}).Error; err != nil {
		return fmt.Errorf("record seed step: %w", err)
	}
	return nil
}
