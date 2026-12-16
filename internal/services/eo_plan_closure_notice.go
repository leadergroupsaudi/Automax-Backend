package services

import (
	"context"
	"fmt"
	"html"
	"log"
	"strings"
	"time"

	"github.com/automax/backend/internal/models"
	"github.com/automax/backend/internal/repository"
	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"
)

// who a plan or closure notice goes to
const (
	eoNoticeToEO          = "eo"
	eoNoticeToDA          = "da"
	eoNoticeToDAAssignees = "da_assignees"
	eoNoticeToDAReopened  = "da_reopened"
)

const eoNoticeVerifiedState = "verified"

// the same notice for the same record goes out only once in this time
const eoNoticeRepeatWindow = 5 * time.Minute

type eoPlanClosureEvent struct {
	key      string
	to       string
	sms      string
	nameEn   string
	nameAr   string
	whatEn   string
	whatAr   string
	actionEn string
	actionAr string
}

var (
	eoPlanRequested = eoPlanClosureEvent{key: "plan_requested", to: eoNoticeToDAAssignees, sms: "EO_PLAN_REQUESTED_SMS",
		nameEn: "Plan requested", nameAr: "طلب إعداد خطة",
		whatEn: "The Executive Office asked for an implementation plan.", whatAr: "طلب المكتب التنفيذي إعداد خطة تنفيذ.",
		actionEn: "Prepare the plan and submit it for approval.", actionAr: "إعداد الخطة وتقديمها للاعتماد."}
	eoPlanSubmitted = eoPlanClosureEvent{key: "plan_submitted", to: eoNoticeToEO, sms: "EO_PLAN_SUBMITTED_SMS",
		nameEn: "Plan submitted for approval", nameAr: "تقديم خطة للاعتماد",
		whatEn: "The plan was submitted for approval.", whatAr: "تم تقديم الخطة للاعتماد.",
		actionEn: "Review the plan and approve or reject it.", actionAr: "مراجعة الخطة واعتمادها أو رفضها."}
	eoPlanApproved = eoPlanClosureEvent{key: "plan_approved", to: eoNoticeToDAAssignees, sms: "EO_PLAN_APPROVED_SMS",
		nameEn: "Plan approved", nameAr: "اعتماد الخطة",
		whatEn: "The Executive Office approved the plan.", whatAr: "اعتمد المكتب التنفيذي الخطة.",
		actionEn: "Start the work and keep the progress of your tasks up to date.", actionAr: "البدء في التنفيذ وتحديث نسب إنجاز المهام."}
	eoPlanRejected = eoPlanClosureEvent{key: "plan_rejected", to: eoNoticeToDA, sms: "EO_PLAN_REJECTED_SMS",
		nameEn: "Plan rejected", nameAr: "رفض الخطة",
		whatEn: "The Executive Office rejected the plan.", whatAr: "رفض المكتب التنفيذي الخطة.",
		actionEn: "Read the rejection reason, fix the plan and submit it again.", actionAr: "مراجعة سبب الرفض وتعديل الخطة وإعادة تقديمها."}
	eoClosureRequested = eoPlanClosureEvent{key: "closure_requested", to: eoNoticeToEO, sms: "EO_CLOSURE_REQUESTED_SMS",
		nameEn: "Closure requested", nameAr: "طلب إغلاق",
		whatEn: "Closure was requested.", whatAr: "تم طلب الإغلاق.",
		actionEn: "Review the outcome and evidence, then close the record or reject the closure.", actionAr: "مراجعة النتائج والأدلة ثم إغلاق السجل أو رفض الإغلاق."}
	eoClosureApproved = eoPlanClosureEvent{key: "closure_approved", to: eoNoticeToDAAssignees, sms: "EO_CLOSURE_APPROVED_SMS",
		nameEn: "Closure approved", nameAr: "اعتماد الإغلاق",
		whatEn: "The Executive Office verified the work and closed the record.", whatAr: "تحقق المكتب التنفيذي من العمل وأغلق السجل.",
		actionEn: "None. The record is closed and archived.", actionAr: "لا يوجد. تم إغلاق السجل وأرشفته."}
	eoClosureRejected = eoPlanClosureEvent{key: "closure_rejected", to: eoNoticeToDAReopened, sms: "EO_CLOSURE_REJECTED_SMS",
		nameEn: "Closure rejected", nameAr: "رفض الإغلاق",
		whatEn: "The Executive Office rejected the closure.", whatAr: "رفض المكتب التنفيذي الإغلاق.",
		actionEn: "Read the reason, finish the work or evidence and request closure again.", actionAr: "مراجعة السبب واستكمال العمل أو الأدلة ثم طلب الإغلاق مرة أخرى."}
)

// the decision steps that send a notice, by transition code
var eoPlanClosureEvents = map[string]eoPlanClosureEvent{
	"send_for_plan":   eoPlanRequested,
	"submit_plan":     eoPlanSubmitted,
	"resubmit_plan":   eoPlanSubmitted,
	"approve_plan":    eoPlanApproved,
	"reject_plan":     eoPlanRejected,
	"request_closure": eoClosureRequested,
	"close":           eoClosureApproved,
	"reject_closure":  eoClosureRejected,
}

// EOTransitionNotifier is told about every EO step once it is saved.
type EOTransitionNotifier interface {
	Notify(ctx context.Context, typeKey string, rec *models.EORecord, t *models.WorkflowTransition, actor *models.User)
}

func EOSetTransitionNotifier(svc EOTransitionService, n EOTransitionNotifier) {
	if s, ok := svc.(*eoTransitionService); ok && n != nil {
		s.notices = n
	}
}

// eoNoticeOnce is the part of the Redis client the repeat check needs
type eoNoticeOnce interface {
	SetNX(ctx context.Context, key string, value interface{}, expiration time.Duration) *redis.BoolCmd
}

type eoPlanClosureNotifier struct {
	read        EOCapabilityReader
	users       repository.UserRepository
	depts       repository.DepartmentRepository
	roles       repository.RoleRepository
	sender      EOAssignmentNoticeSender
	once        eoNoticeOnce
	frontendURL string
}

// NewEOPlanClosureNotifier sends the in-app, email and SMS notices for the plan and closure
// steps of a decision or directive.
func NewEOPlanClosureNotifier(records repository.EORecordRepository, types repository.EORecordTypeRepository, users repository.UserRepository, depts repository.DepartmentRepository, roles repository.RoleRepository, sender EOAssignmentNoticeSender, once eoNoticeOnce, frontendURL string) EOTransitionNotifier {
	return &eoPlanClosureNotifier{
		read:        eoNewCapabilityReader(records, types),
		users:       users,
		depts:       depts,
		roles:       roles,
		sender:      sender,
		once:        once,
		frontendURL: frontendURL,
	}
}

// eoPlanClosureEventFor says which notice a step sends, if any. Only decisions and directives send them.
func eoPlanClosureEventFor(typeKey, code string) (eoPlanClosureEvent, bool) {
	if typeKey != eoScheduleDirectiveKey {
		return eoPlanClosureEvent{}, false
	}
	ev, ok := eoPlanClosureEvents[code]
	return ev, ok
}

func (n *eoPlanClosureNotifier) Notify(ctx context.Context, typeKey string, rec *models.EORecord, t *models.WorkflowTransition, actor *models.User) {
	if rec == nil || t == nil || n.sender == nil {
		return
	}
	ev, ok := eoPlanClosureEventFor(typeKey, t.Code)
	if !ok {
		return
	}
	snapshot := *rec
	go func() {
		defer func() {
			if p := recover(); p != nil {
				log.Printf("eo: record %s: %s notice panicked: %v", snapshot.Reference, ev.key, p)
			}
		}()
		n.send(context.WithoutCancel(ctx), typeKey, ev, &snapshot, actor)
	}()
}

func (n *eoPlanClosureNotifier) send(ctx context.Context, typeKey string, ev eoPlanClosureEvent, rec *models.EORecord, actor *models.User) {
	if n.once != nil {
		first, err := n.once.SetNX(ctx, "eo:notice:"+rec.ID.String()+":"+ev.key, 1, eoNoticeRepeatWindow).Result()
		if err != nil {
			log.Printf("eo: record %s: %s notice: repeat check failed, sending anyway: %v", rec.Reference, ev.key, err)
		} else if !first {
			log.Printf("eo: record %s: %s notice already went out in the last 5 minutes", rec.Reference, ev.key)
			return
		}
	}

	emails, phones := n.contacts(ctx, n.recipients(ctx, ev, rec))
	if len(emails) == 0 && len(phones) == 0 {
		log.Printf("eo: record %s: %s notice: nobody to notify", rec.Reference, ev.key)
		return
	}
	var sentBy *uuid.UUID
	if actor != nil {
		id := actor.ID
		sentBy = &id
	}

	// in-app goes first, so a failed email or SMS can't hold it back
	if len(emails) > 0 {
		subjectEn, bodyEn, subjectAr, bodyAr := eoPlanClosureTexts(ev, rec)
		res, err := n.sender.SendNotification(ctx, "notification", nil, "en", emails, nil, nil, subjectEn, bodyEn, nil, nil, sentBy, nil)
		if err != nil {
			log.Printf("eo: record %s: %s in-app notice not sent: %v", rec.Reference, ev.key, err)
		}
		if res != nil && len(res.InboxLogIDs) > 0 {
			if err := n.sender.SetArContentOnLogs(ctx, res.InboxLogIDs, subjectAr, bodyAr); err != nil {
				log.Printf("eo: record %s: %s notice Arabic text not stored: %v", rec.Reference, ev.key, err)
			}
		}
		eoLinkNotice(ctx, n.sender, res, typeKey, rec)

		subject, body := eoPlanClosureEmail(ev, rec, n.recordLink(typeKey, rec))
		if _, err := n.sender.SendNotification(ctx, "email", nil, "en", emails, nil, nil, subject, body, nil, nil, sentBy, nil); err != nil {
			log.Printf("eo: record %s: %s email not sent: %v", rec.Reference, ev.key, err)
		}
	}
	if len(phones) > 0 {
		code := ev.sms
		vars := map[string]string{"reference": rec.Reference}
		if _, err := n.sender.SendNotification(ctx, "sms", &code, "ar", phones, nil, nil, "", "", vars, nil, sentBy, nil); err != nil {
			log.Printf("eo: record %s: %s SMS not sent: %v", rec.Reference, ev.key, err)
		}
	}
	log.Printf("eo: record %s: %s notice done for %d email(s) and %d phone(s)", rec.Reference, ev.key, len(emails), len(phones))
}

// recipients: the Executive Office, or the DA (the unit manager and the person the record is
// delegated to), plus the assigned user of every assignment, or of every assignment that is not
// verified, when the event says so.
func (n *eoPlanClosureNotifier) recipients(ctx context.Context, ev eoPlanClosureEvent, rec *models.EORecord) []uuid.UUID {
	if ev.to == eoNoticeToEO {
		return n.executiveOffice(ctx)
	}
	values := eoFlattenStored(rec)
	var ids []uuid.UUID
	if id := eoNoticeID(values["org_unit_manager"]); id != nil {
		ids = append(ids, *id)
	} else if body := eoNoticeID(values["owning_body_id"]); body != nil {
		if d, err := n.depts.FindByID(ctx, *body); err == nil && d != nil {
			ids = append(ids, eoDepartmentManagers(ctx, d, n.users, n.roles)...)
		}
	}
	if id := eoNoticeID(values["assigned_user_id"]); id != nil {
		ids = append(ids, *id)
	}
	if ev.to != eoNoticeToDAAssignees && ev.to != eoNoticeToDAReopened {
		return ids
	}

	kids, err := n.read.Children(ctx, rec.ID, eoScheduleAssignmentKey)
	if err != nil {
		log.Printf("eo: record %s: %s notice: read assignments: %v", rec.Reference, ev.key, err)
		return ids
	}
	for i := range kids {
		if ev.to == eoNoticeToDAReopened {
			code, err := n.read.StateCode(ctx, kids[i].StateID)
			if err != nil {
				log.Printf("eo: record %s: %s notice: read the state of %s: %v", rec.Reference, ev.key, kids[i].Reference, err)
				continue
			}
			if code == eoNoticeVerifiedState {
				continue
			}
		}
		if id := eoNoticeFirstID(eoFlattenStored(&kids[i]), []string{"assigned_user_id", "assignment_owner", "supporting_user"}); id != nil {
			ids = append(ids, *id)
		}
	}
	return ids
}

func (n *eoPlanClosureNotifier) executiveOffice(ctx context.Context) []uuid.UUID {
	role, err := n.roles.FindByCode(ctx, eoExecutiveOfficeRole)
	if err != nil || role == nil {
		log.Printf("eo: Executive Office role not found: %v", err)
		return nil
	}
	list, err := n.users.FindByDepartmentAndRole(ctx, nil, &role.ID)
	if err != nil {
		log.Printf("eo: Executive Office users: %v", err)
		return nil
	}
	ids := make([]uuid.UUID, 0, len(list))
	for _, u := range list {
		ids = append(ids, u.ID)
	}
	return ids
}

// contacts turns the people into email addresses and phone numbers, once each,
// skipping anyone who is not active.
func (n *eoPlanClosureNotifier) contacts(ctx context.Context, ids []uuid.UUID) (emails, phones []string) {
	seen := map[uuid.UUID]bool{}
	for _, id := range ids {
		if seen[id] {
			continue
		}
		seen[id] = true
		u, err := n.users.FindByID(ctx, id)
		if err != nil || u == nil || !u.IsActive {
			continue
		}
		if e := strings.TrimSpace(u.Email); e != "" {
			emails = append(emails, e)
		}
		if p := strings.TrimSpace(u.Phone); p != "" {
			phones = append(phones, p)
		}
	}
	return emails, phones
}

func (n *eoPlanClosureNotifier) recordLink(typeKey string, rec *models.EORecord) string {
	return strings.TrimRight(n.frontendURL, "/") + "/eo/" + typeKey + "/" + rec.ID.String()
}

func eoNoticeKind(rec *models.EORecord) (en, ar string) {
	if eoString(eoFlattenStored(rec)["record_kind"]) == "directive" {
		return "Directive", "التوجيه"
	}
	return "Decision", "القرار"
}

func eoPlanClosureTexts(ev eoPlanClosureEvent, rec *models.EORecord) (subjectEn, bodyEn, subjectAr, bodyAr string) {
	kindEn, kindAr := eoNoticeKind(rec)
	subjectEn = fmt.Sprintf("%s: %s %s", ev.nameEn, kindEn, rec.Reference)
	subjectAr = fmt.Sprintf("%s: %s %s", ev.nameAr, kindAr, rec.Reference)
	bodyEn = fmt.Sprintf("%s %s - %s\n%s\nAction required: %s", kindEn, rec.Reference, eoSubjectEn(rec), ev.whatEn, ev.actionEn)
	bodyAr = fmt.Sprintf("%s %s - %s\n%s\nالإجراء المطلوب: %s", kindAr, rec.Reference, eoSubjectAr(rec), ev.whatAr, ev.actionAr)
	return subjectEn, bodyEn, subjectAr, bodyAr
}

func eoPlanClosureEmail(ev eoPlanClosureEvent, rec *models.EORecord, link string) (subject, body string) {
	subjectEn, _, subjectAr, _ := eoPlanClosureTexts(ev, rec)
	kindEn, kindAr := eoNoticeKind(rec)
	ref, href := html.EscapeString(rec.Reference), html.EscapeString(link)

	var b strings.Builder
	b.WriteString(`<html><body style="font-family: Arial, sans-serif; line-height: 1.6; color: #333;">`)
	fmt.Fprintf(&b, `<p><b>%s %s - %s</b></p><p>%s</p><p>Action required: %s</p><p><a href="%s">Open the record</a></p>`,
		kindEn, ref, html.EscapeString(eoSubjectEn(rec)), ev.whatEn, ev.actionEn, href)
	fmt.Fprintf(&b, `<hr><div dir="rtl"><p><b>%s %s - %s</b></p><p>%s</p><p>الإجراء المطلوب: %s</p><p><a href="%s">فتح السجل</a></p></div>`,
		kindAr, ref, html.EscapeString(eoSubjectAr(rec)), ev.whatAr, ev.actionAr, href)
	b.WriteString("</body></html>")
	return subjectEn + " | " + subjectAr, b.String()
}
