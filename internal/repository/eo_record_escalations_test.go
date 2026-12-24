package repository

import (
	"context"
	"reflect"
	"testing"
	"time"

	"github.com/automax/backend/internal/models"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

func TestEscalationNotices(t *testing.T) {
	db := eoTestDB(t)
	m := db.Session(&gorm.Session{})
	m.Config.DisableForeignKeyConstraintWhenMigrating = true
	if err := m.Migrator().CreateTable(&models.NotificationLog{}); err != nil {
		t.Fatalf("create notification_logs: %v", err)
	}

	created := time.Date(2026, 12, 10, 8, 0, 0, 0, time.UTC)
	rec := &models.EORecord{ID: uuid.New(), Reference: "EO-DIR-2026-004", CreatedAt: created}
	link := &models.NotificationMeta{ID: rec.ID.String(), Type: "eo:eo_directive"}
	other := &models.NotificationMeta{ID: uuid.NewString(), Type: "eo:eo_directive"}

	add := func(subject, direction string, day int, meta *models.NotificationMeta) uuid.UUID {
		t.Helper()
		n := &models.NotificationLog{
			ID: uuid.New(), Channel: "notification", Direction: direction, Category: models.CategoryInbox,
			Recipients: models.RecipientArray{}, Subject: subject, Body: "x", Status: "sent",
			Meta: meta, CreatedAt: created.AddDate(0, 0, day),
		}
		if err := db.Create(n).Error; err != nil {
			t.Fatalf("create alert %q: %v", subject, err)
		}
		return n.ID
	}

	const late = "Escalation level 1: Decision EO-DIR-2026-004 is 3 day(s) late"
	linked := add(late, models.DirectionInbound, 3, link)
	unlinked := add(late, models.DirectionInbound, 2, nil)
	deleted := add(late, models.DirectionInbound, 4, link)
	if err := db.Delete(&models.NotificationLog{}, "id = ?", deleted).Error; err != nil {
		t.Fatalf("delete alert: %v", err)
	}

	add(late, models.DirectionOutbound, 3, nil) // the sender's copy
	add(late, models.DirectionInbound, -1, nil) // sent before this record was created
	add(late, models.DirectionInbound, 3, other)
	add("Escalation level 1: Assignment EO-DIR-2026-004-A1 is 3 day(s) late", models.DirectionInbound, 3, nil)
	add("Decision EO-DIR-2026-004 is due today", models.DirectionInbound, 0, link)

	rows, err := NewEORecordRepository(db).EscalationNotices(context.Background(), rec)
	if err != nil {
		t.Fatalf("EscalationNotices: %v", err)
	}
	var got []uuid.UUID
	for _, n := range rows {
		got = append(got, n.ID)
	}
	if want := []uuid.UUID{unlinked, linked, deleted}; !reflect.DeepEqual(got, want) {
		t.Errorf("alerts = %v, want %v", got, want)
	}
}
