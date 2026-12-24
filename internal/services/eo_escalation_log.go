package services

import (
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"time"

	"github.com/automax/backend/internal/models"
	"github.com/google/uuid"
	"github.com/xuri/excelize/v2"
)

// the last lines of the alert written by eoEscalationTexts
var eoEscalationNoticeEnd = regexp.MustCompile(`\nDue date: (\S+)\nDays late: (\d+)\nEscalation level: (\d+) of \d+$`)

// EOEscalationLog makes a record's escalation log, newest first, from its late alerts, oldest first.
func EOEscalationLog(notices []models.NotificationLog, names map[uuid.UUID]string) []models.EORecordEscalationEntry {
	out := make([]models.EORecordEscalationEntry, 0, len(notices))
	for _, n := range notices {
		m := eoEscalationNoticeEnd.FindStringSubmatch(n.Body)
		if m == nil {
			continue
		}
		days, _ := strconv.Atoi(m[2])
		level, _ := strconv.Atoi(m[3])
		e := models.EORecordEscalationEntry{
			ID:          n.ID,
			EscalatedAt: n.CreatedAt,
			DueDate:     m[1],
			DaysLate:    days,
			ToLevel:     level,
			RecipientID: n.ReceivedBy,
			Channel:     n.Channel,
			Status:      n.Status,
		}
		if n.ReceivedBy != nil {
			e.RecipientName = names[*n.ReceivedBy]
		}
		if len(out) > 0 {
			last := out[len(out)-1]
			if last.EscalatedAt.Equal(e.EscalatedAt) {
				// same escalation, next person
				e.FromLevel = last.FromLevel
			} else if last.DueDate == e.DueDate && last.ToLevel < e.ToLevel {
				e.FromLevel = &last.ToLevel
			}
		}
		out = append(out, e)
	}
	slices.Reverse(out)
	return out
}

// EOEscalationLogExcel puts a record's escalation log in an Excel file, with the times in loc.
func EOEscalationLogExcel(reference string, entries []models.EORecordEscalationEntry, loc *time.Location) ([]byte, error) {
	f := excelize.NewFile()
	defer f.Close()

	const sheet = "Escalation Log"
	if err := f.SetSheetName("Sheet1", sheet); err != nil {
		return nil, err
	}

	rows := [][]any{{"Record", "Escalated At", "Due Date", "Days Late", "From Level", "To Level", "Recipient", "Delivery", "Status"}}
	for _, e := range entries {
		var fromLevel any
		if e.FromLevel != nil {
			fromLevel = *e.FromLevel
		}
		delivery := e.Channel
		if delivery == "notification" {
			delivery = "In-app"
		}
		status := "Sent"
		if e.Status == "failed" {
			status = "Failed"
		}
		rows = append(rows, []any{
			reference,
			e.EscalatedAt.In(loc).Format("2006-01-02 15:04:05"),
			e.DueDate,
			e.DaysLate,
			fromLevel,
			e.ToLevel,
			e.RecipientName,
			delivery,
			status,
		})
	}
	for i := range rows {
		if err := f.SetSheetRow(sheet, fmt.Sprintf("A%d", i+1), &rows[i]); err != nil {
			return nil, err
		}
	}

	headerStyle, err := f.NewStyle(&excelize.Style{
		Font:      &excelize.Font{Bold: true, Color: "FFFFFF"},
		Fill:      excelize.Fill{Type: "pattern", Color: []string{"3B82F6"}, Pattern: 1},
		Alignment: &excelize.Alignment{Horizontal: "center", Vertical: "center"},
	})
	if err == nil {
		_ = f.SetCellStyle(sheet, "A1", "I1", headerStyle)
	}
	_ = f.SetRowHeight(sheet, 1, 26)
	_ = f.SetColWidth(sheet, "A", "B", 22)
	_ = f.SetColWidth(sheet, "C", "F", 14)
	_ = f.SetColWidth(sheet, "G", "G", 30)
	_ = f.SetColWidth(sheet, "H", "I", 14)
	_ = f.SetPanes(sheet, &excelize.Panes{Freeze: true, YSplit: 1, TopLeftCell: "A2", ActivePane: "bottomLeft"})
	_ = f.AutoFilter(sheet, "A1:I1", nil)

	buffer, err := f.WriteToBuffer()
	if err != nil {
		return nil, err
	}
	return buffer.Bytes(), nil
}
