package services

import (
	"context"
	"fmt"
	"log"
	"strings"
	"time"

	"github.com/automax/backend/internal/models"
	"github.com/automax/backend/internal/repository"
	"github.com/google/uuid"
)

type EOAssignmentNoticeSender interface {
	SendNotification(ctx context.Context, channel string, templateCode *string, language string, to []string, cc []string, bcc []string, subject string, body string, variables map[string]string, attachments []models.AttachmentData, sentBy *uuid.UUID, sessionID *uuid.UUID) (*SendNotificationResult, error)
	SetArContentOnLogs(ctx context.Context, ids []uuid.UUID, subjectAr, bodyAr string) error
}

type EOAssignmentNotifier interface {
	Notify(ctx context.Context, typeKey string, before map[string]any, rec *models.EORecord, actor *models.User)
}

type eoAssignmentNoticeSpec struct {
	labelEn   string
	labelAr   string
	bodyKeys  []string
	ownerKeys []string
	detailKey string
}

var eoAssignmentNoticeSpecs = map[string]eoAssignmentNoticeSpec{
	"eo_assignment": {
		labelEn:   "assignment",
		labelAr:   "تكليف",
		bodyKeys:  []string{"assigned_body", "owning_body_id"},
		ownerKeys: []string{"assignment_owner", "assigned_user_id"},
		detailKey: "scope",
	},
	"eo_task": {
		labelEn:   "task",
		labelAr:   "مهمة",
		bodyKeys:  []string{"owning_body_id"},
		ownerKeys: []string{"owner", "assigned_user_id"},
		detailKey: "task_text",
	},
}

type eoAssignmentNotifier struct {
	users  repository.UserRepository
	depts  repository.DepartmentRepository
	sender EOAssignmentNoticeSender
}

func NewEOAssignmentNotifier(users repository.UserRepository, depts repository.DepartmentRepository, sender EOAssignmentNoticeSender) EOAssignmentNotifier {
	return &eoAssignmentNotifier{users: users, depts: depts, sender: sender}
}

func EOSetAssignmentNotifier(svc EORecordService, n EOAssignmentNotifier) {
	if s, ok := svc.(*eoRecordService); ok && n != nil {
		s.notices = n
	}
}

func (n *eoAssignmentNotifier) Notify(ctx context.Context, typeKey string, before map[string]any, rec *models.EORecord, actor *models.User) {
	spec, ok := eoAssignmentNoticeSpecs[typeKey]
	if !ok || rec == nil || n.sender == nil {
		return
	}
	snapshot := *rec
	after := eoFlattenStored(&snapshot)
	go func() {
		defer func() {
			if p := recover(); p != nil {
				log.Printf("eo: record %s: assignment notice panicked: %v", snapshot.Reference, p)
			}
		}()
		if err := n.send(context.WithoutCancel(ctx), typeKey, spec, before, after, &snapshot, actor); err != nil {
			log.Printf("eo: record %s: assignment notice failed: %v", snapshot.Reference, err)
		}
	}()
}

func (n *eoAssignmentNotifier) send(ctx context.Context, typeKey string, spec eoAssignmentNoticeSpec, before, after map[string]any, rec *models.EORecord, actor *models.User) error {
	bodyID := eoNoticeFirstID(after, spec.bodyKeys)
	newBody := bodyID != nil && (before == nil || !eoNoticeSameID(eoNoticeFirstID(before, spec.bodyKeys), bodyID))

	var ownerIDs []uuid.UUID
	for _, k := range spec.ownerKeys {
		id := eoNoticeID(after[k])
		if id == nil {
			continue
		}
		if before != nil && eoNoticeSameID(eoNoticeID(before[k]), id) {
			continue
		}
		ownerIDs = append(ownerIDs, *id)
	}
	if !newBody && len(ownerIDs) == 0 {
		return nil
	}

	var body *models.Department
	if bodyID != nil {
		d, err := n.depts.FindByID(ctx, *bodyID)
		if err != nil || d == nil {
			log.Printf("eo: record %s: assigned body %s not found: %v", rec.Reference, *bodyID, err)
		} else {
			body = d
		}
	}

	recipients := eoNoticeRecipients{seen: map[string]bool{}}
	if newBody && body != nil {
		if body.ManagerID == nil {
			log.Printf("eo: record %s: assigned body %q has no manager to notify", rec.Reference, body.Name)
		} else {
			recipients.add(ctx, n.users, *body.ManagerID)
		}
	}
	for _, id := range ownerIDs {
		recipients.add(ctx, n.users, id)
	}
	if len(recipients.emails) == 0 {
		return nil
	}

	var owner *models.User
	if id := eoNoticeFirstID(after, spec.ownerKeys); id != nil {
		if u, err := n.users.FindByID(ctx, *id); err == nil {
			owner = u
		}
	}

	subjectEn, bodyEn, subjectAr, bodyAr := eoAssignmentNoticeTexts(spec, rec, eoString(after[spec.detailKey]), body, owner)
	var sentBy *uuid.UUID
	if actor != nil {
		id := actor.ID
		sentBy = &id
	}
	res, err := n.sender.SendNotification(ctx, "notification", nil, "en", recipients.emails, nil, nil, subjectEn, bodyEn, nil, nil, sentBy, nil)
	if err != nil {
		return fmt.Errorf("send: %w", err)
	}
	if res != nil && len(res.InboxLogIDs) > 0 {
		if err := n.sender.SetArContentOnLogs(ctx, res.InboxLogIDs, subjectAr, bodyAr); err != nil {
			log.Printf("eo: record %s: assignment notice Arabic text not stored: %v", rec.Reference, err)
		}
	}
	eoLinkNotice(ctx, n.sender, res, typeKey, rec)
	log.Printf("eo: record %s: assignment notice sent to %d recipient(s)", rec.Reference, len(recipients.emails))
	return nil
}

func eoAssignmentNoticeTexts(spec eoAssignmentNoticeSpec, rec *models.EORecord, detail string, body *models.Department, owner *models.User) (subjectEn, bodyEn, subjectAr, bodyAr string) {
	titleEn := strings.TrimSpace(rec.SubjectEn)
	if titleEn == "" {
		titleEn = strings.TrimSpace(rec.SubjectAr)
	}
	titleAr := strings.TrimSpace(rec.SubjectAr)
	if titleAr == "" {
		titleAr = titleEn
	}
	dueEn, dueAr := "No due date set", "لم يحدد تاريخ الاستحقاق"
	if rec.DueDate != nil {
		dueEn = rec.DueDate.In(time.UTC).Format("2006-01-02")
		dueAr = dueEn
	}

	var en, ar strings.Builder
	fmt.Fprintf(&en, "You have a new %s: %s - %s\n", spec.labelEn, rec.Reference, titleEn)
	fmt.Fprintf(&ar, "لديك %s جديد: %s - %s\n", spec.labelAr, rec.Reference, titleAr)
	if detail = strings.TrimSpace(detail); detail != "" {
		fmt.Fprintf(&en, "What is required: %s\n", detail)
		fmt.Fprintf(&ar, "المطلوب: %s\n", detail)
	}
	if body != nil {
		nameAr := body.NameAr
		if strings.TrimSpace(nameAr) == "" {
			nameAr = body.Name
		}
		fmt.Fprintf(&en, "Assigned body: %s\n", body.Name)
		fmt.Fprintf(&ar, "الجهة المكلفة: %s\n", nameAr)
	}
	if owner != nil {
		name := strings.Join(strings.Fields(owner.FirstName+" "+owner.LastName), " ")
		if name == "" {
			name = owner.Email
		}
		fmt.Fprintf(&en, "Owner: %s\n", name)
		fmt.Fprintf(&ar, "المسؤول: %s\n", name)
	}
	fmt.Fprintf(&en, "Due date: %s", dueEn)
	fmt.Fprintf(&ar, "تاريخ الاستحقاق: %s", dueAr)

	subjectEn = fmt.Sprintf("New %s %s - due %s", spec.labelEn, rec.Reference, dueEn)
	subjectAr = fmt.Sprintf("%s جديد %s - الاستحقاق %s", spec.labelAr, rec.Reference, dueAr)
	return subjectEn, en.String(), subjectAr, ar.String()
}

type eoNoticeRecipients struct {
	seen   map[string]bool
	emails []string
}

func (r *eoNoticeRecipients) add(ctx context.Context, users repository.UserRepository, id uuid.UUID) {
	u, err := users.FindByID(ctx, id)
	if err != nil || u == nil {
		log.Printf("eo: assignment notice: user %s not found: %v", id, err)
		return
	}
	if !u.IsActive {
		return
	}
	email := strings.TrimSpace(u.Email)
	k := strings.ToLower(email)
	if email == "" || r.seen[k] {
		return
	}
	r.seen[k] = true
	r.emails = append(r.emails, email)
}

func eoNoticeFirstID(values map[string]any, keys []string) *uuid.UUID {
	for _, k := range keys {
		if id := eoNoticeID(values[k]); id != nil {
			return id
		}
	}
	return nil
}

func eoNoticeID(v any) *uuid.UUID {
	s := strings.TrimSpace(eoString(v))
	if s == "" {
		return nil
	}
	id, err := uuid.Parse(s)
	if err != nil || id == uuid.Nil {
		return nil
	}
	return &id
}

func eoNoticeSameID(a, b *uuid.UUID) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
}
