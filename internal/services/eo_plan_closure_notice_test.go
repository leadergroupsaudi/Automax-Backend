package services

import (
	"context"
	"errors"
	"reflect"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/automax/backend/internal/models"
	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"
	"gorm.io/datatypes"
)

type eoNoticeReader struct {
	EOCapabilityReader
	kids  []models.EORecord
	codes map[uuid.UUID]string
}

func (f *eoNoticeReader) Children(_ context.Context, _ uuid.UUID, _ string) ([]models.EORecord, error) {
	return f.kids, nil
}

func (f *eoNoticeReader) StateCode(_ context.Context, id *uuid.UUID) (string, error) {
	if id == nil {
		return "", nil
	}
	return f.codes[*id], nil
}

type eoNoticeSent struct {
	channel string
	code    string
	lang    string
	to      []string
	subject string
	body    string
	vars    map[string]string
}

type eoNoticeSender struct {
	sent   []eoNoticeSent
	failOn map[string]bool
	arabic []string
	meta   []*models.NotificationMeta
}

func (f *eoNoticeSender) SendNotification(_ context.Context, channel string, code *string, lang string, to []string, _, _ []string, subject, body string, vars map[string]string, _ []models.AttachmentData, _ *uuid.UUID, _ *uuid.UUID) (*SendNotificationResult, error) {
	s := eoNoticeSent{channel: channel, lang: lang, to: to, subject: subject, body: body, vars: vars}
	if code != nil {
		s.code = *code
	}
	f.sent = append(f.sent, s)
	if f.failOn[channel] {
		return nil, errors.New(channel + " is down")
	}
	return &SendNotificationResult{InboxLogIDs: []uuid.UUID{uuid.New()}}, nil
}

func (f *eoNoticeSender) SetArContentOnLogs(_ context.Context, _ []uuid.UUID, subjectAr, _ string) error {
	f.arabic = append(f.arabic, subjectAr)
	return nil
}

func (f *eoNoticeSender) SetMetaOnLogs(_ context.Context, _ []uuid.UUID, meta *models.NotificationMeta) error {
	f.meta = append(f.meta, meta)
	return nil
}

func (f *eoNoticeSender) channel(name string) *eoNoticeSent {
	for i := range f.sent {
		if f.sent[i].channel == name {
			return &f.sent[i]
		}
	}
	return nil
}

type eoNoticeKeys struct {
	seen map[string]bool
	ttl  time.Duration
}

func (f *eoNoticeKeys) SetNX(_ context.Context, key string, _ interface{}, ttl time.Duration) *redis.BoolCmd {
	f.ttl = ttl
	if f.seen[key] {
		return redis.NewBoolResult(false, nil)
	}
	f.seen[key] = true
	return redis.NewBoolResult(true, nil)
}

// a decision with a unit manager, a delegated user and one assignment, plus one Executive Office user
type eoNoticeTest struct {
	n      *eoPlanClosureNotifier
	sender *eoNoticeSender
	keys   *eoNoticeKeys
	users  *eoEscUsers
	rec    *models.EORecord
	body   uuid.UUID
}

func newEONoticeTest() *eoNoticeTest {
	body := uuid.New()
	users := &eoEscUsers{byID: map[uuid.UUID]*models.User{}, holders: map[[2]uuid.UUID][]models.User{}}
	person := func(name, phone string) uuid.UUID {
		u := &models.User{ID: uuid.New(), Email: name + "@eo.test", Phone: phone, IsActive: true}
		users.byID[u.ID] = u
		return u.ID
	}
	manager := person("manager", "0500000001")
	delegate := person("delegate", "0500000002")
	office := person("office", "0500000003")
	asg := person("asg", "0500000004")
	done := person("done", "0500000005")
	reopened, verified := uuid.New(), uuid.New()
	users.holders[[2]uuid.UUID{uuid.Nil, eoEscRoleID(eoExecutiveOfficeRole)}] = []models.User{*users.byID[office]}

	rec := &models.EORecord{
		ID: uuid.New(), Reference: "EO-DIR-2026-013", SubjectEn: "Street lighting", SubjectAr: "إنارة الشوارع",
		OwningBodyID: &body, AssignedUserID: &delegate,
		Values: datatypes.JSON(`{"record_kind":"decision","org_unit_manager":"` + manager.String() + `"}`),
	}
	kid := models.EORecord{ID: uuid.New(), Reference: "EO-DIR-2026-013-A1", AssignedUserID: &asg, StateID: &reopened}
	verifiedKid := models.EORecord{ID: uuid.New(), Reference: "EO-DIR-2026-013-A2", AssignedUserID: &done, StateID: &verified}

	sender := &eoNoticeSender{failOn: map[string]bool{}}
	keys := &eoNoticeKeys{seen: map[string]bool{}}
	return &eoNoticeTest{
		n: &eoPlanClosureNotifier{
			read:        &eoNoticeReader{kids: []models.EORecord{kid, verifiedKid}, codes: map[uuid.UUID]string{reopened: "active", verified: "verified"}},
			users:       users,
			depts:       &eoEscDepts{byID: map[uuid.UUID]*models.Department{body: {ID: body, Name: "Protocol"}}},
			roles:       &eoEscRoles{},
			sender:      sender,
			once:        keys,
			frontendURL: "https://eo.test/",
		},
		sender: sender, keys: keys, users: users, rec: rec, body: body,
	}
}

func (tt *eoNoticeTest) send(code string) {
	ev, _ := eoPlanClosureEventFor(eoScheduleDirectiveKey, code)
	tt.n.send(context.Background(), eoScheduleDirectiveKey, ev, tt.rec, &models.User{ID: uuid.New()})
}

type eoNoticeSpy struct {
	calls   int
	typeKey string
	code    string
	state   *uuid.UUID
}

func (s *eoNoticeSpy) Notify(_ context.Context, typeKey string, rec *models.EORecord, t *models.WorkflowTransition, _ *models.User) {
	s.calls++
	s.typeKey, s.code, s.state = typeKey, t.Code, rec.StateID
}

func TestTransitionTellsTheNotifier(t *testing.T) {
	t.Run("after the step is saved", func(t *testing.T) {
		f := eoNewTxFixture(t)
		spy := &eoNoticeSpy{}
		EOSetTransitionNotifier(f.svc, spy)
		if _, err := f.run("raise", f.actor, models.EOTransitionInput{}); err != nil {
			t.Fatalf("raise: %v", err)
		}
		if spy.calls != 1 || spy.typeKey != f.recordType.Key || spy.code != "raise" {
			t.Fatalf("notifier got %d call(s) for %s %s, want one for %s raise", spy.calls, spy.typeKey, spy.code, f.recordType.Key)
		}
		if spy.state == nil || *spy.state != f.escalated.ID {
			t.Errorf("notifier saw state %v, want the new state %s", spy.state, f.escalated.ID)
		}
	})

	t.Run("not when the step is refused", func(t *testing.T) {
		f := eoNewTxFixture(t)
		spy := &eoNoticeSpy{}
		EOSetTransitionNotifier(f.svc, spy)
		f.transition("raise").Requirements = []models.TransitionRequirement{
			{RequirementType: "comment", IsMandatory: eoTxMandatory(true)},
		}
		if _, err := f.run("raise", f.actor, models.EOTransitionInput{}); err == nil {
			t.Fatal("the step was expected to fail")
		}
		if spy.calls != 0 {
			t.Errorf("notifier got %d call(s), want none", spy.calls)
		}
	})
}

func TestPlanClosureNoticeSteps(t *testing.T) {
	cases := []struct {
		typeKey, code string
		want          string
	}{
		{eoScheduleDirectiveKey, "send_for_plan", "plan_requested"},
		{eoScheduleDirectiveKey, "submit_plan", "plan_submitted"},
		{eoScheduleDirectiveKey, "resubmit_plan", "plan_submitted"},
		{eoScheduleDirectiveKey, "approve_plan", "plan_approved"},
		{eoScheduleDirectiveKey, "reject_plan", "plan_rejected"},
		{eoScheduleDirectiveKey, "request_closure", "closure_requested"},
		{eoScheduleDirectiveKey, "close", "closure_approved"},
		{eoScheduleDirectiveKey, "reject_closure", "closure_rejected"},
		// steps the system runs right after, and other steps, send nothing
		{eoScheduleDirectiveKey, "start_execution", ""},
		{eoScheduleDirectiveKey, "reopen_plan", ""},
		{eoScheduleDirectiveKey, "activate", ""},
		{eoScheduleDirectiveKey, "report_obstacle", ""},
		// the same codes on other record types send nothing
		{eoScheduleAssignmentKey, "close", ""},
		{"eo_execution_plan", "reject", ""},
	}
	for _, tc := range cases {
		ev, ok := eoPlanClosureEventFor(tc.typeKey, tc.code)
		if ok != (tc.want != "") || ev.key != tc.want {
			t.Errorf("%s %s: got %q (%v), want %q", tc.typeKey, tc.code, ev.key, ok, tc.want)
		}
	}
}

func TestPlanClosureNoticeRecipients(t *testing.T) {
	da := []string{"delegate@eo.test", "manager@eo.test"}
	daAndAssignees := []string{"asg@eo.test", "delegate@eo.test", "done@eo.test", "manager@eo.test"}
	daAndReopened := []string{"asg@eo.test", "delegate@eo.test", "manager@eo.test"}
	office := []string{"office@eo.test"}
	cases := []struct {
		code string
		want []string
	}{
		{"send_for_plan", daAndAssignees},
		{"submit_plan", office},
		{"resubmit_plan", office},
		{"approve_plan", daAndAssignees},
		{"reject_plan", da},
		{"request_closure", office},
		{"close", daAndAssignees},
		{"reject_closure", daAndReopened},
	}
	for _, tc := range cases {
		t.Run(tc.code, func(t *testing.T) {
			tt := newEONoticeTest()
			tt.send(tc.code)
			for _, ch := range []string{"notification", "email"} {
				sent := tt.sender.channel(ch)
				if sent == nil {
					t.Fatalf("no %s sent", ch)
				}
				got := append([]string{}, sent.to...)
				sort.Strings(got)
				if !reflect.DeepEqual(got, tc.want) {
					t.Errorf("%s went to %v, want %v", ch, got, tc.want)
				}
			}
			if sms := tt.sender.channel("sms"); sms == nil || len(sms.to) != len(tc.want) {
				t.Errorf("sms: got %+v, want one per person", sms)
			}
		})
	}
}

func TestPlanClosureNoticeUsesDepartmentManagerWithoutUnitManager(t *testing.T) {
	tt := newEONoticeTest()
	tt.rec.Values = datatypes.JSON(`{"record_kind":"decision"}`)
	head := &models.User{ID: uuid.New(), Email: "head@eo.test", IsActive: true}
	tt.users.byID[head.ID] = head
	tt.users.holders[[2]uuid.UUID{tt.body, eoEscRoleID(eoDepartmentManagerRole)}] = []models.User{*head}

	tt.send("reject_closure")
	got := tt.sender.channel("notification").to
	sort.Strings(got)
	if want := []string{"asg@eo.test", "delegate@eo.test", "head@eo.test"}; !reflect.DeepEqual(got, want) {
		t.Errorf("went to %v, want %v", got, want)
	}
}

func TestPlanClosureNoticeContent(t *testing.T) {
	tt := newEONoticeTest()
	tt.send("reject_plan")

	var order []string
	for _, s := range tt.sender.sent {
		order = append(order, s.channel)
	}
	if want := []string{"notification", "email", "sms"}; !reflect.DeepEqual(order, want) {
		t.Fatalf("sent %v, want %v", order, want)
	}

	inApp := tt.sender.channel("notification")
	if inApp.subject != "Plan rejected: Decision EO-DIR-2026-013" {
		t.Errorf("in-app subject %q", inApp.subject)
	}
	for _, part := range []string{"EO-DIR-2026-013 - Street lighting", "The Executive Office rejected the plan.", "Action required: Read the rejection reason"} {
		if !strings.Contains(inApp.body, part) {
			t.Errorf("in-app body %q is missing %q", inApp.body, part)
		}
	}
	if len(tt.sender.arabic) != 1 || tt.sender.arabic[0] != "رفض الخطة: القرار EO-DIR-2026-013" {
		t.Errorf("Arabic subject %v", tt.sender.arabic)
	}
	if len(tt.sender.meta) != 1 || tt.sender.meta[0].Type != "eo:eo_directive" || tt.sender.meta[0].ID != tt.rec.ID.String() {
		t.Errorf("in-app notice not linked to the record: %+v", tt.sender.meta)
	}

	email := tt.sender.channel("email")
	link := "https://eo.test/eo/eo_directive/" + tt.rec.ID.String()
	for _, part := range []string{link, "Street lighting", "إنارة الشوارع", "Action required:", "الإجراء المطلوب:"} {
		if !strings.Contains(email.body, part) {
			t.Errorf("email body is missing %q", part)
		}
	}
	if !strings.Contains(email.subject, "Plan rejected") || !strings.Contains(email.subject, "رفض الخطة") {
		t.Errorf("email subject %q", email.subject)
	}

	sms := tt.sender.channel("sms")
	if sms.code != "EO_PLAN_REJECTED_SMS" || sms.lang != "ar" || sms.vars["reference"] != "EO-DIR-2026-013" {
		t.Errorf("sms %+v", sms)
	}
}

func TestPlanClosureNoticeSaysDirective(t *testing.T) {
	tt := newEONoticeTest()
	tt.rec.Values = datatypes.JSON(`{"record_kind":"directive"}`)
	tt.send("close")
	if got := tt.sender.channel("notification").subject; got != "Closure approved: Directive EO-DIR-2026-013" {
		t.Errorf("subject %q", got)
	}
}

func TestPlanClosureNoticeSentOnceInFiveMinutes(t *testing.T) {
	tt := newEONoticeTest()
	tt.send("submit_plan")
	tt.send("submit_plan")
	tt.send("resubmit_plan") // the same event, plan submitted
	if len(tt.sender.sent) != 3 {
		t.Fatalf("sent %d messages, want one in-app, one email and one sms", len(tt.sender.sent))
	}
	if tt.keys.ttl != 5*time.Minute {
		t.Errorf("repeat window %s, want 5m", tt.keys.ttl)
	}

	tt.send("reject_plan") // another event still goes
	if len(tt.sender.sent) != 6 {
		t.Errorf("sent %d messages after a new event, want 6", len(tt.sender.sent))
	}
}

func TestPlanClosureNoticeInAppGoesOutWhenEmailAndSMSFail(t *testing.T) {
	tt := newEONoticeTest()
	tt.sender.failOn["email"] = true
	tt.sender.failOn["sms"] = true
	tt.send("request_closure")

	if tt.sender.channel("email") == nil || tt.sender.channel("sms") == nil {
		t.Fatalf("email and sms should both be tried: %+v", tt.sender.sent)
	}
	if tt.sender.channel("notification") == nil || len(tt.sender.meta) != 1 || len(tt.sender.arabic) != 1 {
		t.Errorf("in-app notice should still be sent, linked and in Arabic")
	}
}

func TestPlanClosureNoticeSkipsInactivePeople(t *testing.T) {
	tt := newEONoticeTest()
	for _, u := range tt.users.byID {
		if u.Email == "manager@eo.test" {
			u.IsActive = false
		}
	}
	tt.send("send_for_plan")
	if got := tt.sender.channel("notification").to; !reflect.DeepEqual(got, []string{"delegate@eo.test", "asg@eo.test", "done@eo.test"}) {
		t.Errorf("went to %v, want everyone but the manager", got)
	}
}
