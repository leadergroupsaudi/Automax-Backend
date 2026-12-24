package services

import (
	"bytes"
	"fmt"
	"reflect"
	"testing"
	"time"

	"github.com/automax/backend/internal/models"
	"github.com/google/uuid"
	"github.com/xuri/excelize/v2"
)

// It reads the text eoEscalationTexts writes, so this fails if that text changes.
func TestEOEscalationLog(t *testing.T) {
	sara, omar, nora := uuid.New(), uuid.New(), uuid.New()
	names := map[uuid.UUID]string{sara: "Sara", omar: "Omar", nora: "Nora"}
	first := time.Date(2026, 12, 10, 0, 0, 0, 0, time.UTC)
	moved := first.AddDate(0, 0, 20)

	notice := func(who uuid.UUID, due time.Time, level, days int) models.NotificationLog {
		rec := &models.EORecord{Reference: "EO-DIR-2026-004", SubjectEn: "Days late: 99", DueDate: &due}
		_, body, _, _ := eoEscalationTexts(eoDecisionDueSpec, rec, level, days)
		return models.NotificationLog{ID: uuid.New(), Body: body, Channel: "notification", Status: "sent", ReceivedBy: &who, CreatedAt: due.AddDate(0, 0, days)}
	}

	var got []string
	for _, e := range EOEscalationLog([]models.NotificationLog{
		notice(sara, first, 1, 3),
		// level 2 was skipped, and level 3 went to two people
		notice(omar, first, 3, 14),
		notice(nora, first, 3, 14),
		// a new due date starts again from level 1
		notice(sara, moved, 1, 3),
		notice(omar, moved, 2, 7),
	}, names) {
		from := "-"
		if e.FromLevel != nil {
			from = fmt.Sprint(*e.FromLevel)
		}
		got = append(got, fmt.Sprintf("%s %s>%d %d days after %s, %s %s", e.RecipientName, from, e.ToLevel, e.DaysLate, e.DueDate, e.Channel, e.Status))
	}
	want := []string{
		"Omar 1>2 7 days after 2026-12-30, notification sent",
		"Sara ->1 3 days after 2026-12-30, notification sent",
		"Nora 1>3 14 days after 2026-12-10, notification sent",
		"Omar 1>3 14 days after 2026-12-10, notification sent",
		"Sara ->1 3 days after 2026-12-10, notification sent",
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("log = %q\nwant %q", got, want)
	}

	if empty := EOEscalationLog(nil, nil); empty == nil || len(empty) != 0 {
		t.Errorf("log of a record never escalated = %v, want an empty list", empty)
	}
}

func TestEOEscalationLogExcel(t *testing.T) {
	levelOne := 1
	at := time.Date(2026, 12, 23, 6, 25, 59, 0, time.UTC)
	data, err := EOEscalationLogExcel("EO-DIR-2026-004", []models.EORecordEscalationEntry{
		{EscalatedAt: at, DueDate: "2026-12-14", DaysLate: 9, FromLevel: &levelOne, ToLevel: 2, RecipientName: "Sara", Channel: "notification", Status: "sent"},
		{EscalatedAt: at.AddDate(0, 0, -6), DueDate: "2026-12-14", DaysLate: 3, ToLevel: 1, RecipientName: "Omar", Channel: "notification", Status: "failed"},
	}, time.FixedZone("Riyadh", 3*60*60))
	if err != nil {
		t.Fatalf("make the file: %v", err)
	}
	f, err := excelize.OpenReader(bytes.NewReader(data))
	if err != nil {
		t.Fatalf("open the file: %v", err)
	}
	defer f.Close()
	got, err := f.GetRows("Escalation Log")
	if err != nil {
		t.Fatalf("read the sheet: %v", err)
	}
	want := [][]string{
		{"Record", "Escalated At", "Due Date", "Days Late", "From Level", "To Level", "Recipient", "Delivery", "Status"},
		{"EO-DIR-2026-004", "2026-12-23 09:25:59", "2026-12-14", "9", "1", "2", "Sara", "In-app", "Sent"},
		{"EO-DIR-2026-004", "2026-12-17 09:25:59", "2026-12-14", "3", "", "1", "Omar", "In-app", "Failed"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("rows = %q\nwant %q", got, want)
	}
}
