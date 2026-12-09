package services

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"strings"

	"github.com/automax/backend/internal/models"
	"github.com/google/uuid"
)

const eoActionTypeSupportRequest = "support_request"

const (
	eoSupportEventApproved = "approved"
	eoSupportEventRejected = "rejected"
	eoSupportEventSupport  = "support"
	eoSupportEventContact  = "contact"
)

type eoSupportActionConfig struct {
	Event         string `json:"event"`
	AssistantKey  string `json:"assistant_key"`
	NeededKey     string `json:"needed_key"`
	NeededByKey   string `json:"needed_by_key"`
	AssistantsKey string `json:"assistants_key"`
}

type eoArabicNotifier interface {
	SetArContentOnLogs(ctx context.Context, ids []uuid.UUID, subjectAr, bodyAr string) error
}

type eoNoticeLinker interface {
	SetMetaOnLogs(ctx context.Context, ids []uuid.UUID, meta *models.NotificationMeta) error
}

func eoLinkNotice(ctx context.Context, sender any, res *SendNotificationResult, typeKey string, rec *models.EORecord) {
	if rec == nil || typeKey == "" || res == nil || len(res.InboxLogIDs) == 0 {
		return
	}
	l, ok := sender.(eoNoticeLinker)
	if !ok {
		return
	}
	if err := l.SetMetaOnLogs(ctx, res.InboxLogIDs, &models.NotificationMeta{ID: rec.ID.String(), Type: "eo:" + typeKey}); err != nil {
		log.Printf("eo: record %s: notice link not stored: %v", rec.Reference, err)
	}
}

func (e *eoActionExecutor) typeKeyOf(ctx context.Context, rec *models.EORecord) string {
	if rec == nil || e.types == nil {
		return ""
	}
	t, err := e.types.GetByID(ctx, rec.RecordTypeID)
	if err != nil || t == nil {
		return ""
	}
	return t.Key
}

func (e *eoActionExecutor) executeSupportRequest(ctx context.Context, action *models.TransitionAction, rec *models.EORecord, by *models.User) error {
	var cfg eoSupportActionConfig
	if err := json.Unmarshal([]byte(action.Config), &cfg); err != nil {
		return fmt.Errorf("invalid support_request config: %w", err)
	}
	if cfg.AssistantKey == "" {
		cfg.AssistantKey = "assistant"
	}
	if cfg.NeededKey == "" {
		cfg.NeededKey = "needed"
	}
	if cfg.NeededByKey == "" {
		cfg.NeededByKey = "needed_by"
	}
	if cfg.AssistantsKey == "" {
		cfg.AssistantsKey = "assistants"
	}
	if rec.ParentRecordID == nil {
		return fmt.Errorf("support request %s has no task", rec.Reference)
	}
	task, err := e.records.GetAnyByID(ctx, *rec.ParentRecordID)
	if err != nil {
		return fmt.Errorf("load task: %w", err)
	}
	if task == nil {
		return fmt.Errorf("support request %s: task %s not found", rec.Reference, *rec.ParentRecordID)
	}

	values := eoFlattenStored(rec)
	needed := strings.TrimSpace(eoString(values[cfg.NeededKey]))
	neededBy := eoDay(eoParseDay(values[cfg.NeededByKey]))
	comment := e.latestComment(ctx, rec)
	assistantID := eoSupportUserID(values[cfg.AssistantKey])
	assistantName := e.userName(ctx, assistantID)

	var note string
	switch cfg.Event {
	case eoSupportEventApproved:
		if assistantID == nil {
			return fmt.Errorf("support request %s names no assistant", rec.Reference)
		}
		if err := e.addAssistant(ctx, task, cfg.AssistantsKey, *assistantID); err != nil {
			return err
		}
		if err := e.addAssistant(ctx, rec, cfg.AssistantsKey, *assistantID); err != nil {
			return err
		}
		note = fmt.Sprintf("Support request %s approved. %s added as Assistant. Needed: %s. Needed by: %s.", rec.Reference, assistantName, needed, neededBy)
		e.notifyUser(ctx, assistantID, by, task,
			fmt.Sprintf("You have been added as Assistant on %s", task.Reference),
			fmt.Sprintf("You have been asked to support task %s - %s.\nWhat is needed: %s\nNeeded by: %s", task.Reference, eoSubjectEn(task), needed, neededBy),
			fmt.Sprintf("تمت إضافتك كمساعد في %s", task.Reference),
			fmt.Sprintf("طُلب منك دعم المهمة %s - %s.\nالمطلوب: %s\nمطلوب بتاريخ: %s", task.Reference, eoSubjectAr(task), needed, neededBy))
	case eoSupportEventRejected:
		note = fmt.Sprintf("Support request %s rejected. Reason: %s", rec.Reference, comment)
		requester := rec.CreatedByID
		e.notifyUser(ctx, &requester, by, rec,
			fmt.Sprintf("Your support request %s was rejected", rec.Reference),
			fmt.Sprintf("Your request for support from %s on task %s was rejected.\nReason: %s", assistantName, task.Reference, comment),
			fmt.Sprintf("تم رفض طلب الدعم %s", rec.Reference),
			fmt.Sprintf("تم رفض طلب الدعم من %s على المهمة %s.\nالسبب: %s", assistantName, task.Reference, comment))
	case eoSupportEventSupport:
		note = fmt.Sprintf("Support given (%s, %s): %s", rec.Reference, assistantName, comment)
	case eoSupportEventContact:
		note = fmt.Sprintf("%s%s): %s", eoSupportContactPrefix(rec.Reference), assistantName, comment)
	default:
		return fmt.Errorf("unknown support_request event %q", cfg.Event)
	}

	entry := &models.EORecordHistory{
		RecordID:     task.ID,
		RecordTypeID: task.RecordTypeID,
		Comment:      note,
	}
	if by != nil {
		id := by.ID
		entry.PerformedByID = &id
	}
	if err := e.records.CreateHistory(ctx, entry); err != nil {
		return fmt.Errorf("record on task %s: %w", task.Reference, err)
	}
	return nil
}

func (e *eoActionExecutor) addAssistant(ctx context.Context, task *models.EORecord, key string, assistant uuid.UUID) error {
	current := eoFlattenStored(task)[key]
	var list []string
	switch x := current.(type) {
	case []any:
		for _, v := range x {
			if s := strings.TrimSpace(eoString(v)); s != "" {
				list = append(list, s)
			}
		}
	case []string:
		list = append(list, x...)
	}
	for _, s := range list {
		if s == assistant.String() {
			return nil
		}
	}
	list = append(list, assistant.String())
	if err := e.records.UpdateValues(ctx, task.ID, task.RecordTypeID, map[string]any{key: list}); err != nil {
		return fmt.Errorf("add assistant to task %s: %w", task.Reference, err)
	}
	return nil
}

func (e *eoActionExecutor) latestComment(ctx context.Context, rec *models.EORecord) string {
	entries, _, err := e.records.History(ctx, rec.ID, rec.RecordTypeID, 1, 1)
	if err != nil || len(entries) == 0 {
		return ""
	}
	return strings.TrimSpace(entries[0].Comment)
}

func (e *eoActionExecutor) userName(ctx context.Context, id *uuid.UUID) string {
	if id == nil {
		return "-"
	}
	u, err := e.users.FindByID(ctx, *id)
	if err != nil || u == nil {
		return "-"
	}
	name := strings.TrimSpace(strings.Join(strings.Fields(u.FirstName+" "+u.LastName), " "))
	if name == "" {
		name = u.Email
	}
	return name
}

func (e *eoActionExecutor) notifyUser(ctx context.Context, userID *uuid.UUID, by *models.User, about *models.EORecord, subjectEn, bodyEn, subjectAr, bodyAr string) {
	if userID == nil || e.notifier == nil {
		return
	}
	u, err := e.users.FindByID(ctx, *userID)
	if err != nil || u == nil || strings.TrimSpace(u.Email) == "" {
		log.Printf("eo: support request notice: user %s not found or has no email", *userID)
		return
	}
	res, err := e.notifier.SendNotification(ctx, "notification", nil, "en", []string{strings.TrimSpace(u.Email)}, nil, nil, subjectEn, bodyEn, nil, nil, eoSentBy(by), nil)
	if err != nil {
		log.Printf("eo: support request notice to %s failed: %v", u.Email, err)
		return
	}
	if ar, ok := e.notifier.(eoArabicNotifier); ok && res != nil && len(res.InboxLogIDs) > 0 {
		if err := ar.SetArContentOnLogs(ctx, res.InboxLogIDs, subjectAr, bodyAr); err != nil {
			log.Printf("eo: support request notice Arabic text not stored: %v", err)
		}
	}
	eoLinkNotice(ctx, e.notifier, res, e.typeKeyOf(ctx, about), about)
}

func eoSubjectEn(r *models.EORecord) string {
	if s := strings.TrimSpace(r.SubjectEn); s != "" {
		return s
	}
	return strings.TrimSpace(r.SubjectAr)
}

func eoSubjectAr(r *models.EORecord) string {
	if s := strings.TrimSpace(r.SubjectAr); s != "" {
		return s
	}
	return strings.TrimSpace(r.SubjectEn)
}
