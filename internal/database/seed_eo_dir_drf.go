package database

import (
	"encoding/json"
	"fmt"
	"log"
	"strings"

	"github.com/automax/backend/internal/models"
	"github.com/google/uuid"
	"gorm.io/datatypes"
	"gorm.io/gorm"
)

const (
	eoDirDrfStepKey               = "dir_drf_rework"
	eoDirDrfRetireStepKey         = "dir_drf_retire_drafting"
	eoDirDrfRollupStepKey         = "dir_drf_status_rollup"
	eoDirDrfFixesStepKey          = "dir_drf_cff_fixes"
	eoDirDrfRegisterStep          = "dir_drf_register"
	eoDirDrfClosureStep           = "dir_drf_closure_fields"
	eoDirDrfReasonsStep           = "dir_drf_reasons"
	eoDirDrfNonCoopStep           = "dir_drf_non_cooperation"
	eoDirDrfMeetingStep           = "dir_drf_noncoop_meeting"
	eoDirDrfRaiseHEStep           = "dir_drf_noncoop_raise_he"
	eoDirDrfEvidenceStep          = "dir_drf_closure_evidence"
	eoDirDrfReceiptStep           = "dir_drf_receipt_form"
	eoDirDrfBodiesStep            = "dir_drf_assignment_bodies"
	eoDirDrfKindPlanStep          = "dir_drf_plan_for_decisions"
	eoDirDrfPreviousStep          = "dir_drf_previous_link"
	eoDirDrfAssigneeStep          = "dir_drf_assignment_assignee"
	eoDirDrfAdminViewStep         = "dir_drf_eo_admin_view"
	eoDirDrfTaskVerifyStep        = "dir_drf_task_verification"
	eoDirDrfVerifyCloseStep       = "dir_drf_directive_verify_close"
	eoDirDrfAssignedUserStep      = "dir_drf_assignment_assigned_user"
	eoDirDrfLateEverywhereStep    = "dir_drf_late_reason_every_type"
	eoDirDrfSRSv04Step            = "dir_drf_srs_v04_sync"
	eoDirDrfObstacleStartStep     = "dir_drf_obstacle_started_work"
	eoDirDrfPlanScopeStep         = "dir_drf_plan_scope"
	eoDirDrfPlanDecisionStep      = "dir_drf_plan_decision"
	eoDirDrfTaskProgressStep      = "dir_drf_task_progress"
	eoDirDrfClosureRequestStep    = "dir_drf_closure_request"
	eoDirDrfRegisterFormStep      = "dir_drf_register_form"
	eoDirDrfSupportingOnlyStep    = "dir_drf_assignment_supporting_only"
	eoDirDrfClosureNoticeStep     = "dir_drf_closure_notice_removed"
	eoDirDrfPlanOptionalStep      = "dir_drf_plan_optional"
	eoDirDrfConfidentialStep      = "dir_drf_confidentiality_label"
	eoDirDrfPlanStagesStep        = "dir_drf_plan_stage_rows"
	eoDirDrfNoPlanStep            = "dir_drf_no_plan_closed"
	eoDirDrfTaskSRSStep           = "dir_drf_task_srs_fields"
	eoDirDrfResponsibleStep       = "dir_drf_task_responsible_editable"
	eoDirDrfTaskRefAutoStep       = "dir_drf_task_reference_auto"
	eoDirDrfTaskLockAllStep       = "dir_drf_task_locked_on_submit"
	eoDirDrfPlanResubmitStep      = "dir_drf_plan_resubmit"
	eoDirDrfPlanApprovedStep      = "dir_drf_plan_approved_holds"
	eoDirDrfPlanReopenStep        = "dir_drf_plan_reopen_retired"
	eoDirDrfPlanNewVersionStep    = "dir_drf_plan_new_version"
	eoDirDrfProgressLevelsStep    = "dir_drf_progress_every_level"
	eoDirDrfPlanResubmitPermStep  = "dir_drf_plan_resubmit_permission"
	eoDirDrfRejectedPlanTasksStep = "dir_drf_rejected_plan_tasks"
	eoDirDrfTaskDoneFullStep      = "dir_drf_task_done_at_full"
	eoDirDrfCloseReadsRequestStep = "dir_drf_close_reads_request"
	eoDirDrfObstacleActionStep    = "dir_drf_obstacle_action"
	eoDirDrfObstacleTypeStep      = "dir_drf_obstacle_type"
	eoDirDrfDepartmentStepsStep   = "dir_drf_department_steps"
	eoDirDrfTaskStartFirstStep    = "dir_drf_task_start_first"
	eoDirDrfTaskStartsWorkStep    = "dir_drf_task_starts_work"
	eoDirDrfTaskOwnerOnlyStep     = "dir_drf_task_owner_only"
	eoDirDrfAssignmentOwnerOnly   = "dir_drf_assignment_owner_only"
	eoDirDrfPlanAssignedStep      = "dir_drf_plan_already_assigned"
	eoDirDrfPeopleOnCreateStep    = "dir_drf_people_on_create"
	eoDirDrfChildOwnerStep        = "dir_drf_child_records_owner_only"
	eoDirDrfPlanOwnerStep         = "dir_drf_plan_assignment_owner_edit"
	eoDirDrfClosureReviewStep     = "dir_drf_closure_review"
	eoDirDrfReceiptOwnerStep      = "dir_drf_receipt_owner"
	eoDirDrfAssignmentDoneStep    = "dir_drf_assignment_done_by_department"
	eoDirDrfPlanSamePlanStep      = "dir_drf_plan_resubmit_same_plan"
	eoDirDrfClosureRejectKeepStep = "dir_drf_closure_reject_keeps_assignments"
	eoDirDrfAssignmentNoReopen    = "dir_drf_assignment_reopen_retired"
	eoDirDrfTaskClosesAtFullStep  = "dir_drf_task_closes_at_full"
	eoDirDrfTranslationListStep   = "dir_drf_translation_list"
	eoDirDrfCloseWithOpenAsgStep  = "dir_drf_closure_with_open_assignments"
	eoDirDrfObstacleArabicStep    = "dir_drf_obstacle_arabic_name"
	eoDirDrfSourceSecretaryStep   = "dir_drf_source_he_the_secretary"
	eoDirDrfDecisionPointsStep    = "dir_drf_decision_outputs_targets"
	eoDirDrfObstacleNoActionStep  = "dir_drf_obstacle_no_action_taken"
	eoDirDrfDraftNoReasonStep     = "dir_drf_draft_edits_need_no_reason"
	eoDirDrfTaskStartOnlyStep     = "dir_drf_task_start_only"
	eoDirDrfTaskStartQuietStep    = "dir_drf_task_start_asks_nothing"
	eoDirDrfNoMonitoringStep      = "dir_drf_plan_no_monitoring_indicators"
	eoDirDrfPlanApproveQuietStep  = "dir_drf_plan_approve_asks_nothing"
	eoDirDrfNoChangeReasonStep    = "dir_drf_edits_need_no_reason"
	eoDirDrfObstacleNoNotesStep   = "dir_drf_obstacle_no_notes"
	eoDirDrfTaskPlannedOptStep    = "dir_drf_task_planned_optional"
	eoPreviousLinkKey             = "eo_directive_previous"
)

type eoDirDrfStep struct {
	key  string
	run  func(*gorm.DB) error
	done string
}

var eoDirDrfSteps = []eoDirDrfStep{
	{eoDirDrfStepKey, eoSeedDirDrf, "record types reshaped to the Directives and Decisions CFF"},
	{eoDirDrfRetireStepKey, eoDDRetireDrafting, "Draft Decision Study, Decision Record and Objection retired"},
	{eoDirDrfRollupStepKey, eoDDStatusRollup, "parent status follows obstacles, assignments and the active plan"},
	{eoDirDrfFixesStepKey, eoDDCFFFixes, "managers, receipt, assignment bodies, task plans and approving entity"},
	{eoDirDrfRegisterStep, eoDDRegister, "completion roll-up, primary assignment, obstacle log and task defaults"},
	{eoDirDrfClosureStep, eoDDClosureFields, "closure outcome asked at Closed so a decision completes when its assignments do"},
	{eoDueWarningStepKey, eoEnableDueWarning, "due date warnings turned on for decisions and assignments"},
	{eoDueEscalationStepKey, eoEnableDueEscalation, "late escalation turned on for decisions and assignments"},
	{eoDirDrfReasonsStep, eoDDReasons, "late items need a reason and a corrective action; date, owner and scope changes need a reason; task owners start their tasks"},
	{eoDirDrfNonCoopStep, eoDDNonCooperation, "task owners report an assistant who does not cooperate, inside the task"},
	{eoDirDrfMeetingStep, eoDDNonCoopMeeting, "the Executive Office summons both parties, records the meeting and escalates when it is not resolved"},
	{eoDirDrfRaiseHEStep, eoDDNonCoopRaiseHE, "only the Executive Office raises an unresolved dispute to H.E. and records his direction on his behalf"},
	{eoDirDrfEvidenceStep, eoDDClosureEvidence, "a decision cannot close without its completion evidence"},
	{eoDirDrfReceiptStep, eoDDReceiptForm, "receipt asks for the point of contact and optional notes; the receipt date is set to today"},
	{eoDirDrfBodiesStep, eoDDAssignmentBodies, "supporting user defaults to the department head and can be changed; assignment due dates stay within the parent's; a record leaves Draft only with its owning-body assignment"},
	{eoDirDrfKindPlanStep, eoDDPlanForDecisions, "the Plan field applies to decisions only; a directive never takes the plan route"},
	{eoDirDrfPreviousStep, eoDDPreviousLink, "a selected previous decision or directive is saved as a link between the two records"},
	{eoDirDrfAssigneeStep, eoDDAssignmentAssignee, "an assignment's assigned user is its point of contact, or the supporting user before receipt"},
	{eoDirDrfAdminViewStep, eoDDAdminView, "the EO Administrator can view every EO record, of every department and classification"},
	{eoDirDrfTaskVerifyStep, eoDDTaskVerification, "task owners mark a task completed; the Executive Office verifies and closes it or rejects and reopens it"},
	{eoDirDrfVerifyCloseStep, eoDDDirectiveVerifyClose, "the Executive Office verifies and closes a decision or directive once every requirement is met"},
	{eoDirDrfAssignedUserStep, eoDDAssignmentAssignedUser, "an assignment names its assigned user; the assigned user and the point of contact must belong to the assigned body"},
	{eoDirDrfLateEverywhereStep, eoDDLateReasonEveryType, "every late record needs a delay reason and a corrective action before it is edited or moved"},
	{eoDirDrfSRSv04Step, eoDDSyncSRSv04, "aligned with SRS v0.4: delay reasons live on obstacles only, tasks track progress only, the assignment owner is the body head, Delegated To is set at execution"},
	{eoDirDrfObstacleStartStep, eoDDObstacleNeedsStartedWork, "an obstacle is raised only on an assignment whose work has started"},
	{eoDirDrfPlanScopeStep, eoDDPlanScope, "decision plans carry milestones, are prepared only when the decision asks for one, need a task before submission, lock their tasks once submitted and their header once approved"},
	{eoDirDrfPlanDecisionStep, eoDDPlanDecision, "approving a plan moves the decision on to Active; rejecting one needs a reason of 20 characters or more, keeps it read-only and sends the decision back to Send to Plan Adding"},
	{eoDirDrfTaskProgressStep, eoDDTaskProgress, "a task's Actual % is a whole number from 0 to 100, typed only while the decision is Active, and 100% needs completion evidence"},
	{eoDirDrfClosureRequestStep, eoDDClosureRequest, "the DA requests closure with the outcome, deliverables and evidence once the tasks reach 100%; the Executive Office is notified"},
	{eoDirDrfRegisterFormStep, eoDDRegisterForm, "the organizational unit manager defaults to the unit's head and can be changed to someone of that unit; Decision Date reads Decision/Directive Date"},
	{eoDirDrfSupportingOnlyStep, eoDDAssignmentSupportingOnly, "an assignment added by hand is a supporting one: its role is no longer asked and defaults to Supporting"},
	{eoDirDrfClosureNoticeStep, eoDDRemoveClosureNotice, "the closure request notice is removed; the plan and closure notices tell the Executive Office instead"},
	{eoDirDrfPlanOptionalStep, eoDDPlanOptional, "a decision that needs no plan may still be sent for plan preparation; a plan is added only while the decision is in Send to Plan Adding"},
	{eoDirDrfConfidentialStep, eoDDConfidentialityLabel, "Classification reads Confidentiality Level on the decision plan, the assignment and the task"},
	{eoDirDrfPlanStagesStep, eoDDPlanStageRows, "the plan's milestones read Stages, one row per stage with its target date, duration, owning body and expected output; a task picks its Stage"},
	{eoDirDrfNoPlanStep, eoDDNoPlanClosed, "a decision registered with Plan = No plan is assigned directly and takes no plan"},
	{eoDirDrfTaskSRSStep, eoDDTaskSRSFields, "a plan task carries a reference such as 7.1.1, a time standard and a planned %; Assigned To is required once work starts (SRS 5.3)"},
	{eoDirDrfResponsibleStep, eoDDTaskResponsibleEditable, "a task's Responsible Party defaults to the assignment's body and can be changed"},
	{eoDirDrfTaskRefAutoStep, eoDDTaskReferenceAuto, "a task's Reference is numbered automatically as assignment.task, for example 2.3"},
	{eoDirDrfTaskLockAllStep, eoDDTaskLockedOnSubmit, "once its plan is submitted a task's fields are read-only; Actual %, evidence and an empty Assigned To stay open"},
	{eoDirDrfPlanResubmitStep, eoDDPlanResubmit, "a rejected plan can be edited and resubmitted; the decision stays in Plan Rejected until then and moves back to Send to Approve the Plan"},
	{eoDirDrfPlanApprovedStep, eoDDPlanApprovedHolds, "an approved plan leaves the decision in Plan Approved; it becomes Active once a task of the plan is assigned, the work is delegated or an assignment starts"},
	{eoDirDrfPlanReopenStep, eoDDPlanReopenRetired, "a decision whose plan is rejected stays in Plan Rejected; Back to plan preparation is switched off"},
	{eoDirDrfPlanNewVersionStep, eoDDPlanNewVersion, "a submitted plan is read-only; a rejected plan stays read-only and a new version is prepared while the decision is in Plan Rejected, and submitting it moves the decision back to Send to Approve the Plan"},
	{eoDirDrfProgressLevelsStep, eoDDProgressEveryLevel, "a plan's stages each show a Stage % rolled up from their tasks; the decision, assignment and plan percentages are labelled Overall %, Assignment % and Plan %"},
	{eoDirDrfPlanResubmitPermStep, eoDDPlanResubmitPermission, "only a user holding eo:plans:resubmit can prepare the new version of a rejected plan"},
	{eoDirDrfRejectedPlanTasksStep, eoDDRejectedPlanTasks, "rejecting a plan rejects its tasks; rejected tasks and the tasks of a rejected plan count in no progress and no closure check"},
	{eoDirDrfTaskDoneFullStep, eoDDTaskDoneAtFull, "a task is marked completed or closed only when its Actual % is 100"},
	{eoDirDrfCloseReadsRequestStep, eoDDCloseReadsRequest, "the Executive Office closes with a comment; the outcome, date, deliverables and evidence the DA sent with the closure request are not asked again"},
	{eoDirDrfObstacleActionStep, eoDDObstacleAction, "an obstacle is reported against an assignment with a reason, impact and corrective action; the Executive Office records its action, which closes it, and a closed obstacle is read-only"},
	{eoDirDrfObstacleTypeStep, eoDDObstacleType, "an obstacle carries a required Obstacle Type: Obstacle or Set back; obstacles still open without one are set to Obstacle"},
	{eoDirDrfDepartmentStepsStep, eoDDDepartmentSteps, "only the owning or supporting department confirms receipt and requests closure; the Executive Office does not"},
	{eoDirDrfTaskStartFirstStep, eoDDTaskStartFirst, "a task's Actual % and completion evidence can be changed only while the task is In progress"},
	{eoDirDrfTaskStartsWorkStep, eoDDTaskStartsWork, "starting a task of the approved plan moves the decision from Plan Approved to Active, also when the task was assigned before approval"},
	{eoDirDrfTaskOwnerOnlyStep, eoDDTaskOwnerOnly, "only the owner of a task starts it, edits it or reports non-cooperation on it"},
	{eoDirDrfClosureReviewStep, eoDDClosureReview, "closure needs every assignment Completed with its outcome, deliverables and evidence; the Executive Office marks each Verified or Not Verified and approves closure once all are verified; a rejection needs a reason and returns the record to Active"},
	{eoDirDrfReceiptOwnerStep, eoDDReceiptOwner, "only the owner of an assignment confirms its receipt; an assignment without an owner is confirmed by its department"},
	{eoDirDrfAssignmentDoneStep, eoDDAssignmentDone, "the department closes its assignment by marking it completed once its tasks are at 100%; the Executive Office no longer verifies assignments, it approves or rejects the closure of the decision"},
	{eoDirDrfPlanSamePlanStep, eoDDPlanSamePlan, "a rejected plan and its tasks are edited and resubmitted as the same plan; no new version is created; a submitted plan reads Send to Approve the Plan"},
	{eoDirDrfClosureRejectKeepStep, eoDDClosureRejectKeeps, "rejecting the closure of a decision returns it to Active and leaves its completed assignments Completed"},
	{eoDirDrfAssignmentNoReopen, eoDDAssignmentReopenRetired, "the Executive Office has no Reopen step on a completed assignment; it is not part of MVP1"},
	{eoDirDrfTaskClosesAtFullStep, eoDDTaskClosesAtFull, "saving a task at 100% closes it; an assignment can be marked completed only when every task of it is at 100% and Closed"},
	{eoDirDrfAssignmentOwnerOnly, eoDDAssignmentOwnerOnly, "only the owner of an assignment starts and completes it; only the owner and the Executive Office edit it; an assignment without an owner belongs to its department"},
	{eoDirDrfPlanAssignedStep, eoDDPlanAlreadyAssigned, "a decision whose plan is approved moves to Active at once when a task of the plan is already assigned or the work is already delegated"},
	{eoDirDrfPeopleOnCreateStep, eoDDPeopleOnCreate, "the owner, Delegated To and the point of contact are chosen when a decision or directive is created, and its primary assignment takes the owner and the point of contact"},
	{eoDirDrfChildOwnerStep, eoDDChildOwner, "only the owner of an assignment adds tasks to it; other departments cannot report its obstacles or ask for support on its tasks"},
	{eoDirDrfPlanOwnerStep, eoDDPlanOwner, "only the owner of an assignment edits it, also not the Executive Office; only the owner of a plan edits, submits and resubmits it"},
	{eoDirDrfTranslationListStep, eoDDTranslationList, "field labels follow the Directive - Decision Translation List"},
	{eoDirDrfCloseWithOpenAsgStep, eoDDCloseWithOpenAssignments, "closure of a decision or directive can be requested while an assignment is still open"},
	{eoDirDrfObstacleArabicStep, eoDDObstacleArabicName, "the Obstacle register is named المعوقات / التأخير in Arabic"},
	{eoDirDrfSourceSecretaryStep, eoDDSourceSecretary, "the Secretary General source reads H.E. The Secretary / معالي الأمين"},
	{eoDirDrfDecisionPointsStep, eoDDDecisionPoints, "a decision that needs a plan records its key deliverables and targets"},
	{eoDirDrfObstacleNoActionStep, eoDDObstacleNoActionTaken, "recording an obstacle's corrective action no longer asks for Action Taken or a minimum length of Action Details"},
	{eoDirDrfDraftNoReasonStep, eoDDDraftNoReason, "a decision or directive still in Draft is edited without a reason for the change"},
	{eoDirDrfTaskStartOnlyStep, eoDDTaskStartOnly, "a task offers only Start the task; the non-cooperation steps are switched off"},
	{eoDirDrfTaskStartQuietStep, eoDDTaskStartQuiet, "starting a task asks for no comment and no Assigned to; Assigned to is chosen when the task is created"},
	{eoDirDrfNoMonitoringStep, eoDDPlanNoMonitoring, "a plan no longer has Monitoring Indicators"},
	{eoDirDrfPlanApproveQuietStep, eoDDPlanApproveQuiet, "approving a plan asks for no notes; a plan no longer has Approving Entity"},
	{eoDirDrfNoChangeReasonStep, eoDDNoChangeReason, "editing a decision, plan, assignment or task no longer asks for a reason for the change"},
	{eoDirDrfObstacleNoNotesStep, eoDDObstacleNoNotes, "an obstacle no longer has Additional Notes"},
	{eoDirDrfTaskPlannedOptStep, eoDDTaskPlannedOptional, "Time Standard and Planned % are optional on a task of a decision with a plan"},
}

var eoDDRetiredDraftingTypes = []string{eoDraftStudyTypeKey, eoDecisionTypeKey, eoObjectionTypeKey}

const (
	eoObstacleTypeKey       = "eo_obstacle"
	eoObstacleLinkKey       = "eo_obstacle_parent"
	eoRetiredWorkflowSuffix = "_v1"
)

const (
	eoDDPriorityOptions = `{"options":[` +
		`{"value":"critical","label":"Critical","label_ar":"حرج"},` +
		`{"value":"high","label":"High","label_ar":"عالي"},` +
		`{"value":"medium","label":"Medium","label_ar":"متوسط"},` +
		`{"value":"low","label":"Low","label_ar":"منخفض"}]}`
	eoDDSourceOptions = `{"options":[` +
		`{"value":"secretary_general","label":"Secretary General","label_ar":"الأمين العام"},` +
		`{"value":"meeting","label":"Meeting","label_ar":"اجتماع"}]}`
	eoDDRecordKindOptions = `{"options":[` +
		`{"value":"decision","label":"Decision","label_ar":"قرار"},` +
		`{"value":"directive","label":"Directive","label_ar":"توجيه"}]}`
	eoDDPlanOptions = `{"options":[` +
		`{"value":"plan","label":"Plan","label_ar":"خطة"},` +
		`{"value":"no_need","label":"No need","label_ar":"لا حاجة"}]}`
	eoDDRoleOptions = `{"options":[` +
		`{"value":"primary","label":"Primary","label_ar":"رئيسي"},` +
		`{"value":"supporting","label":"Supporting","label_ar":"مساند"}]}`
)

type eoDDField struct {
	key, label, labelAr string
	kind, provenance    string
	required, rule      string
	config              string
	formula, recompute  string
	help, helpAr        string
	atStates            []string
	keepLabel           bool
}

type eoDDNames struct {
	workflow    string
	states      map[string]string
	transitions map[string]string
}

type eoDDType struct {
	key          string
	name, nameAr string
	workflow     eoWorkflowSpec
	arabic       eoDDNames
	open         []string
	fields       []eoDDField
	drop         []string
	capabilities string
}

var eoDDDirective = eoDDType{
	key: eoDirectiveTypeKey, name: "Decision / Directive", nameAr: "القرارات والتوجيهات",
	workflow: eoWorkflowSpec{
		typeKey: eoDirectiveTypeKey, name: "EO Decision / Directive lifecycle",
		states: []eoStateSpec{
			{code: "draft", name: "Draft", stateType: eoStateInitial,
				why: "Status 01, set at 1.4: the record is registered and routed."},
			{code: "send_to_plan_adding", name: "Send to Plan Adding", stateType: eoStateNormal,
				why: "Status 02, set at 3.1: the Office asks the entity to build a plan."},
			{code: "send_to_approve_plan", name: "Send to Approve the Plan", stateType: eoStateNormal,
				why: "Status 03, set at 3.3: the plan is submitted to the Office."},
			{code: "plan_approved", name: "Plan Approved", stateType: eoStateNormal,
				why: "Status 04, set at 3.4: the Office approved the plan."},
			{code: "plan_rejected", name: "Plan Rejected", stateType: eoStateNormal,
				why: "Status 05, set at Q2: the plan goes back to the entity."},
			{code: "active", name: "Active", stateType: eoStateNormal,
				why: "Status 06, set at 4.1: the work runs."},
			{code: "obstacles", name: "Obstacles or Setback", stateType: eoStateNormal,
				why: "Status 07, set at 5.2: an obstacle is open."},
			{code: "completed", name: "Completed / Request for Closure", stateType: eoStateNormal,
				why: "Status 08, set at 6.1: the outcome and evidence are submitted."},
			{code: "closure_rejected", name: "Closure Rejected", stateType: eoStateNormal,
				why: "Status 09, set at Q4: the evidence did not satisfy the Office."},
			{code: "closed", name: "Closed", stateType: eoStateTerminal,
				why: "Status 10, set at 6.3: closed and archived."},
		},
		transitions: []eoTransitionSpec{
			{code: "send_for_plan", name: "Send for plan preparation", from: "draft", to: "send_to_plan_adding",
				why: "3.1: Plan field is Plan."},
			{code: "activate", name: "Assign directly", from: "draft", to: "active",
				why: "Q1 no: a directive, or a decision whose Plan field is No need."},
			{code: "submit_plan", name: "Submit plan for approval", from: "send_to_plan_adding", to: "send_to_approve_plan",
				why: "3.3: the plan goes back to the Office."},
			{code: "approve_plan", name: "Approve the plan", from: "send_to_approve_plan", to: "plan_approved",
				why: "3.4: needs an approved Decision Plan."},
			{code: "reject_plan", name: "Reject the plan", from: "send_to_approve_plan", to: "plan_rejected",
				why: "Q2: the plan is incomplete.", requireComment: true},
			{code: "resubmit_plan", name: "Resubmit the plan", from: "plan_rejected", to: "send_to_approve_plan",
				why: "3.2 again: the entity finishes the plan."},
			{code: "start_execution", name: "Start execution", from: "plan_approved", to: "active",
				why: "4.1: tasks and delegates are assigned."},
			{code: "report_obstacle", name: "Report an obstacle", from: "active", to: "obstacles",
				why: "5.2: an obstacle is reported."},
			{code: "resume", name: "Resume", from: "obstacles", to: "active",
				why: "5.4: the Office acted on the obstacle.", requireComment: true},
			{code: "request_closure", name: "Request closure", from: "active", to: "completed",
				why: "6.1: outcome, completion date, deliverables and evidence are submitted."},
			{code: "reject_closure", name: "Reject closure", from: "completed", to: "closure_rejected",
				why: "Q4: the evidence does not satisfy the Office.", requireComment: true},
			{code: "rework", name: "Resume work", from: "closure_rejected", to: "active",
				why: "Q4 back to 4.2."},
			{code: "close", name: "Close", from: "completed", to: "closed",
				why: "6.3: the Office closes it after reviewing the evidence.", requireComment: true},
		},
	},
	arabic: eoDDNames{
		workflow: "دورة حياة القرارات والتوجيهات",
		states: map[string]string{
			"draft":                "مسودة",
			"send_to_plan_adding":  "إرسال لإعداد الخطة",
			"send_to_approve_plan": "إرسال لاعتماد الخطة",
			"plan_approved":        "تم اعتماد الخطة",
			"plan_rejected":        "تم رفض الخطة",
			"active":               "جاري",
			"obstacles":            "متعثر",
			"completed":            "مكتمل / طلب اغلاق",
			"closure_rejected":     "تم رفض الإغلاق",
			"closed":               "مغلقة",
		},
		transitions: map[string]string{
			"send_for_plan":   "إرسال لإعداد الخطة",
			"activate":        "إسناد مباشر",
			"submit_plan":     "تقديم الخطة للاعتماد",
			"approve_plan":    "اعتماد الخطة",
			"reject_plan":     "رفض الخطة",
			"resubmit_plan":   "إعادة تقديم الخطة",
			"start_execution": "بدء التنفيذ",
			"report_obstacle": "الإبلاغ عن معوق",
			"resume":          "استئناف",
			"request_closure": "طلب الإغلاق",
			"reject_closure":  "رفض الإغلاق",
			"rework":          "استئناف العمل",
			"close":           "إغلاق",
		},
	},
	open: []string{"submit_plan", "resubmit_plan", "report_obstacle", "request_closure", "rework"},
	fields: []eoDDField{
		{key: "record_kind", label: "Record Type", labelAr: "نوع السجل",
			kind: models.EOKindDropdown, provenance: models.EOProvenanceUser, required: models.EORequiredAlways, config: eoDDRecordKindOptions},
		{key: "previous_record", label: "Link to Previous Decision/Directive", labelAr: "ربط بقرار أو توجيه سابق",
			kind: models.EOKindLink, provenance: models.EOProvenanceUser, required: models.EORequiredNever, config: `{"target_type_key":"` + eoDirectiveTypeKey + `"}`},
		{key: "description", label: "Decision/Directive Description", labelAr: "وصف القرار أو التوجيه",
			kind: models.EOKindLongText, provenance: models.EOProvenanceUser, required: models.EORequiredAlways},
		{key: "directive_origin", label: "Decision/Directive Source", labelAr: "مصدر القرار أو التوجيه",
			kind: models.EOKindDropdown, provenance: models.EOProvenanceUser, required: models.EORequiredAlways, config: eoDDSourceOptions},
		{key: "origin_date", label: "Decision Date", labelAr: "تاريخ القرار",
			kind: models.EOKindDate, provenance: models.EOProvenanceUser, required: models.EORequiredAlways},
		{key: "owning_body_id", label: "Organizational Unit Name", labelAr: "اسم الوحدة التنظيمية",
			kind: models.EOKindOrgUnit, provenance: models.EOProvenanceUser, required: models.EORequiredAlways},
		{key: "org_unit_manager", label: "Organizational Unit Manager Name", labelAr: "اسم مدير الوحدة التنظيمية",
			kind: models.EOKindUser, provenance: models.EOProvenanceAuto, required: models.EORequiredNever},
		{key: "priority", label: "Priority", labelAr: "الأولوية",
			kind: models.EOKindDropdown, provenance: models.EOProvenanceUser, required: models.EORequiredAlways, config: eoDDPriorityOptions},
		{key: "due_date", label: "Due Date", labelAr: "تاريخ الاستحقاق",
			kind: models.EOKindDate, provenance: models.EOProvenanceUser, required: models.EORequiredAlways},
		{key: "sensitivity", label: "Confidentiality Level", labelAr: "مستوى السرية",
			kind: models.EOKindDropdown, provenance: models.EOProvenanceUser, required: models.EORequiredAlways},
		{key: "plan_required", label: "Plan", labelAr: "الخطة",
			kind: models.EOKindDropdown, provenance: models.EOProvenanceUser, required: models.EORequiredConditional,
			rule: `record_kind == "decision"`, config: eoDDPlanOptions},
		{key: "assigned_user_id", label: "Delegated To", labelAr: "مفوض إلى",
			kind: models.EOKindUser, provenance: models.EOProvenanceUser, required: models.EORequiredAlways},
		{key: "completion_rate", label: "Completion %", labelAr: "نسبة الإنجاز",
			kind: models.EOKindPercent, provenance: models.EOProvenanceDerived, required: models.EORequiredNever,
			formula:   "children_" + eoAssignmentTypeKey + "_avg_completion_rate",
			recompute: `[{"scope":"child","type":"` + eoAssignmentTypeKey + `","field":"completion_rate","aggregates":["avg"]}]`},
		{key: "implementation_outcome", label: "Decision Implementation Outcome", labelAr: "نتيجة تنفيذ القرار",
			kind: models.EOKindLongText, provenance: models.EOProvenanceUser, atStates: []string{"completed"}},
		{key: "actual_completion_date", label: "Actual Completion Date", labelAr: "تاريخ الإنجاز الفعلي",
			kind: models.EOKindDate, provenance: models.EOProvenanceUser, atStates: []string{"completed"}},
		{key: "final_deliverables", label: "Final Deliverables", labelAr: "المخرجات النهائية",
			kind: models.EOKindLongText, provenance: models.EOProvenanceUser, atStates: []string{"completed"}},
		{key: "completion_evidence", label: "Completion Evidence", labelAr: "أدلة الإنجاز",
			kind: models.EOKindMultiFile, provenance: models.EOProvenanceUser, required: models.EORequiredNever},
		{key: "closure_notes", label: "Closure Notes", labelAr: "ملاحظات الإغلاق",
			kind: models.EOKindLongText, provenance: models.EOProvenanceUser, required: models.EORequiredNever},
	},
	drop: []string{"origin_record", "decision_reference", "directive_text", "required_outcome",
		"expected_deliverable", "corrective_action", "verification_notes", "responsible_officer"},
	capabilities: `[{"key":"unique_values","config":{"keys":["subject_ar","subject_en"]}},` +
		`{"key":"plan_route","config":{"plan_type_key":"` + eoExecutionPlanTypeKey + `",` +
		`"approved_states":["approved"],"plan_required_key":"plan_required","plan_required_values":["plan"],` +
		`"plan_transitions":["send_for_plan"],"direct_transitions":["activate"],` +
		`"approve_transitions":["approve_plan","start_execution"]}}]`,
}

var eoDDPlan = eoDDType{
	key: eoExecutionPlanTypeKey, name: "Decision Plan", nameAr: "خطة القرار",
	workflow: eoWorkflowSpec{
		typeKey: eoExecutionPlanTypeKey, name: "EO Decision Plan lifecycle",
		states: []eoStateSpec{
			{code: "draft", name: "Draft", stateType: eoStateInitial, why: "3.2: the entity builds the plan."},
			{code: "submitted", name: "Submitted", stateType: eoStateNormal, why: "3.3: the plan is with the Office."},
			{code: "approved", name: "Approved", stateType: eoStateNormal, why: "3.4: approved, with the approver and date recorded."},
			{code: "rejected", name: "Rejected", stateType: eoStateTerminal, why: "Q2: rejected; a new version is built and this one drives nothing."},
			{code: "closed", name: "Closed", stateType: eoStateTerminal, why: "The plan is finished."},
		},
		transitions: []eoTransitionSpec{
			{code: "submit", name: "Submit for approval", from: "draft", to: "submitted", why: "3.3."},
			{code: "approve", name: "Approve the plan", from: "submitted", to: "approved", why: "3.4."},
			{code: "reject", name: "Reject the plan", from: "submitted", to: "rejected", why: "Q2.", requireComment: true},
			{code: "close", name: "Close", from: "approved", to: "closed", why: "The plan's work is done.", requireComment: true},
		},
	},
	arabic: eoDDNames{
		workflow: "دورة حياة خطة القرار",
		states: map[string]string{
			"draft": "مسودة", "submitted": "مقدمة للاعتماد", "approved": "معتمدة", "rejected": "مرفوضة", "closed": "مغلقة",
		},
		transitions: map[string]string{
			"submit": "تقديم للاعتماد", "approve": "اعتماد الخطة", "reject": "رفض الخطة", "close": "إغلاق",
		},
	},
	open: []string{"submit"},
	fields: []eoDDField{
		{key: "plan_name", label: "Plan Name", labelAr: "اسم الخطة",
			kind: models.EOKindText, provenance: models.EOProvenanceUser, required: models.EORequiredAlways},
		{key: "plan_summary", label: "Plan Description", labelAr: "وصف الخطة",
			kind: models.EOKindLongText, provenance: models.EOProvenanceUser, required: models.EORequiredAlways},
		{key: "plan_owner", label: "Plan Preparation Owner", labelAr: "مسؤول إعداد الخطة",
			kind: models.EOKindUser, provenance: models.EOProvenanceUser, required: models.EORequiredAlways},
		{key: "plan_start", label: "Plan Preparation Start Date", labelAr: "تاريخ بدء إعداد الخطة",
			kind: models.EOKindDate, provenance: models.EOProvenanceUser, required: models.EORequiredAlways},
		{key: "plan_submission_date", label: "Expected Plan Submission Date", labelAr: "التاريخ المتوقع لتقديم الخطة",
			kind: models.EOKindDate, provenance: models.EOProvenanceUser, required: models.EORequiredAlways},
		{key: "key_deliverables", label: "Key Deliverables", labelAr: "المخرجات الرئيسية",
			kind: models.EOKindLongText, provenance: models.EOProvenanceUser, required: models.EORequiredAlways},
		{key: "targets", label: "Targets", labelAr: "المستهدفات",
			kind: models.EOKindLongText, provenance: models.EOProvenanceUser, required: models.EORequiredAlways},
		{key: "monitoring_indicators", label: "Monitoring Indicators", labelAr: "مؤشرات المتابعة",
			kind: models.EOKindLongText, provenance: models.EOProvenanceUser, required: models.EORequiredAlways},
		{key: "key_risks", label: "Key Risks", labelAr: "المخاطر الرئيسية",
			kind: models.EOKindLongText, provenance: models.EOProvenanceUser, required: models.EORequiredNever},
		{key: "approved_by", label: "Plan Approved By", labelAr: "معتمد الخطة",
			kind: models.EOKindUser, provenance: models.EOProvenanceUser, atStates: []string{"approved"}},
		{key: "approval_date", label: "Plan Approval Date", labelAr: "تاريخ اعتماد الخطة",
			kind: models.EOKindDate, provenance: models.EOProvenanceUser, atStates: []string{"approved"}},
		{key: "supersedes", label: "Supersedes", labelAr: "تحل محل",
			kind: models.EOKindLink, provenance: models.EOProvenanceUser, required: models.EORequiredNever,
			config: `{"target_type_key":"` + eoExecutionPlanTypeKey + `"}`},
		{key: "due_date", label: "Due Date", labelAr: "تاريخ الاستحقاق",
			kind: models.EOKindDate, provenance: models.EOProvenanceAuto, required: models.EORequiredNever,
			help: "The expected plan submission date.", helpAr: "التاريخ المتوقع لتقديم الخطة."},
	},
	drop:         []string{"plan_end", "total_weeks"},
	capabilities: `[]`,
}

var eoDDAssignment = eoDDType{
	key: eoAssignmentTypeKey, name: "Assignment", nameAr: "التكليف",
	workflow: eoWorkflowSpec{
		typeKey: eoAssignmentTypeKey, name: "EO Assignment lifecycle",
		states: []eoStateSpec{
			{code: "assigned", name: "Assigned", stateType: eoStateInitial, why: "2.2: opened for the body."},
			{code: "active", name: "Active", stateType: eoStateNormal, why: "2.3 and 4.1: receipt confirmed and the work runs."},
			{code: "obstacles", name: "Obstacles", stateType: eoStateNormal, why: "5.2: an obstacle is open on this assignment."},
			{code: "completed", name: "Completed", stateType: eoStateNormal, why: "6.1: the body submits its evidence."},
			{code: "verified", name: "Verified", stateType: eoStateTerminal, why: "6.2: the Office verifies this assignment."},
		},
		transitions: []eoTransitionSpec{
			{code: "activate", name: "Confirm receipt and start", from: "assigned", to: "active",
				why: "2.3 and rule D: no assignment goes Active before the plan is approved."},
			{code: "report_obstacle", name: "Report an obstacle", from: "active", to: "obstacles", why: "5.2."},
			{code: "resume", name: "Resume", from: "obstacles", to: "active", why: "5.4.", requireComment: true},
			{code: "complete", name: "Mark completed", from: "active", to: "completed", why: "6.1."},
			{code: "reject", name: "Reject and reopen", from: "completed", to: "active", why: "Rule E: only the failing assignment reopens.", requireComment: true},
			{code: "verify", name: "Verify", from: "completed", to: "verified", why: "6.2.", requireComment: true},
		},
	},
	arabic: eoDDNames{
		workflow: "دورة حياة التكليف",
		states: map[string]string{
			"assigned": "مسند", "active": "جاري", "obstacles": "متعثر", "completed": "مكتمل", "verified": "تم التحقق",
		},
		transitions: map[string]string{
			"activate": "تأكيد الاستلام والبدء", "report_obstacle": "الإبلاغ عن معوق", "resume": "استئناف",
			"complete": "تحديد كمكتمل", "reject": "رفض وإعادة فتح", "verify": "تحقق",
		},
	},
	open: []string{"activate", "report_obstacle", "complete"},
	fields: []eoDDField{
		{key: "assigned_body", label: "Assigned Body", labelAr: "الجهة المكلفة",
			kind: models.EOKindOrgUnit, provenance: models.EOProvenanceUser, required: models.EORequiredAlways},
		{key: "role", label: "Role", labelAr: "الدور",
			kind: models.EOKindDropdown, provenance: models.EOProvenanceUser, required: models.EORequiredAlways, config: eoDDRoleOptions},
		{key: "supporting_user", label: "Supporting User", labelAr: "المستخدم المساند",
			kind: models.EOKindUser, provenance: models.EOProvenanceAuto, required: models.EORequiredNever},
		{key: "start_date", label: "Planned Start Date", labelAr: "تاريخ البدء المخطط",
			kind: models.EOKindDate, provenance: models.EOProvenanceUser, required: models.EORequiredAlways},
		{key: "due_date", label: "Due Date", labelAr: "تاريخ الاستحقاق",
			kind: models.EOKindDate, provenance: models.EOProvenanceUser, required: models.EORequiredNever,
			help: "Defaults to the decision's due date and cannot be later.", helpAr: "يساوي تاريخ استحقاق القرار افتراضياً ولا يتجاوزه."},
		{key: "scope", label: "Assignment Notes", labelAr: "ملاحظات التكليف",
			kind: models.EOKindLongText, provenance: models.EOProvenanceUser, required: models.EORequiredNever},
		{key: "assignment_owner", label: "Point of Contact", labelAr: "منسق الجهة",
			kind: models.EOKindUser, provenance: models.EOProvenanceUser, atStates: []string{"active"}},
		{key: "receipt_date", label: "Receipt Confirmation Date", labelAr: "تاريخ تأكيد الاستلام",
			kind: models.EOKindDate, provenance: models.EOProvenanceUser, atStates: []string{"active"}},
		{key: "receipt_notes", label: "Receipt Notes", labelAr: "ملاحظات الاستلام",
			kind: models.EOKindLongText, provenance: models.EOProvenanceUser, required: models.EORequiredNever},
		{key: "completion_rate", label: "Completion %", labelAr: "نسبة الإنجاز",
			kind: models.EOKindPercent, provenance: models.EOProvenanceDerived, required: models.EORequiredNever,
			formula:   "children_" + eoTaskTypeKey + "_avg_completion_rate",
			recompute: `[{"scope":"child","type":"` + eoTaskTypeKey + `","field":"completion_rate","aggregates":["avg"]}]`},
		{key: "evidence", label: "Evidence", labelAr: "الأدلة",
			kind: models.EOKindMultiFile, provenance: models.EOProvenanceUser, required: models.EORequiredNever},
		{key: "verified_by", label: "Verified by", labelAr: "تم التحقق بواسطة",
			kind: models.EOKindUser, provenance: models.EOProvenanceUser, atStates: []string{"verified"}},
		{key: "verified_on", label: "Verified on", labelAr: "تاريخ التحقق",
			kind: models.EOKindDate, provenance: models.EOProvenanceUser, atStates: []string{"verified"}},
	},
	drop: []string{"from_stage", "evidence_note"},
	capabilities: `[{"key":"plan_gate","config":{"plan_type_key":"` + eoExecutionPlanTypeKey + `",` +
		`"approved_states":["approved"],"plan_required_key":"plan_required","plan_required_values":["plan"],` +
		`"gate_transitions":["activate"]}}]`,
}

var eoDDObstacle = eoDDType{
	key: eoObstacleTypeKey, name: "Obstacle", nameAr: "المعوق",
	workflow: eoWorkflowSpec{
		typeKey: eoObstacleTypeKey, name: "EO Obstacle lifecycle",
		states: []eoStateSpec{
			{code: "open", name: "Open", stateType: eoStateInitial, why: "5.2: reason, impact, support needed and evidence."},
			{code: "action_proposed", name: "Corrective action proposed", stateType: eoStateNormal, why: "5.3: the body proposes the fix."},
			{code: "actioned", name: "Actioned", stateType: eoStateNormal, why: "5.4: the Office acts on it."},
			{code: "closed", name: "Closed", stateType: eoStateTerminal, why: "The obstacle cannot close without an Office action."},
		},
		transitions: []eoTransitionSpec{
			{code: "propose_action", name: "Propose corrective action", from: "open", to: "action_proposed", why: "5.3."},
			{code: "take_action", name: "Take an action", from: "action_proposed", to: "actioned", why: "5.4."},
			{code: "take_action", name: "Take an action", from: "open", to: "actioned", why: "5.4: the Office may act before a proposal."},
			{code: "close", name: "Close", from: "actioned", to: "closed", why: "The Office's action closes the obstacle.", requireComment: true},
		},
	},
	arabic: eoDDNames{
		workflow: "دورة حياة المعوق",
		states: map[string]string{
			"open": "مفتوح", "action_proposed": "تم اقتراح إجراء تصحيحي", "actioned": "تم اتخاذ إجراء", "closed": "مغلق",
		},
		transitions: map[string]string{
			"propose_action": "اقتراح إجراء تصحيحي", "take_action": "اتخاذ إجراء", "close": "إغلاق",
		},
	},
	open: []string{"propose_action"},
	fields: []eoDDField{
		{key: "obstacles_exist", label: "Obstacles Exists", labelAr: "وجود معوقات",
			kind: models.EOKindText, provenance: models.EOProvenanceUser, required: models.EORequiredNever},
		{key: "delay_reason", label: "Reason for Delay / Setback", labelAr: "سبب التأخير أو التعثر",
			kind: models.EOKindLongText, provenance: models.EOProvenanceUser, required: models.EORequiredAlways},
		{key: "blocker_impact", label: "Blocker Impact", labelAr: "أثر المعوق",
			kind: models.EOKindLongText, provenance: models.EOProvenanceUser, required: models.EORequiredAlways},
		{key: "corrective_action", label: "Corrective Action", labelAr: "الإجراء التصحيحي",
			kind: models.EOKindLongText, provenance: models.EOProvenanceUser, atStates: []string{"action_proposed"}},
		{key: "support_department", label: "Required Support Department", labelAr: "الجهة المطلوب دعمها",
			kind: models.EOKindOrgUnit, provenance: models.EOProvenanceUser, required: models.EORequiredNever},
		{key: "support_user", label: "Required Support User", labelAr: "المستخدم المطلوب دعمه",
			kind: models.EOKindUser, provenance: models.EOProvenanceUser, required: models.EORequiredNever},
		{key: "blocker_evidence", label: "Blocker Attachments / Evidence", labelAr: "مرفقات وأدلة المعوق",
			kind: models.EOKindMultiFile, provenance: models.EOProvenanceUser, required: models.EORequiredNever},
		{key: "obstacle_notes", label: "Additional Notes", labelAr: "ملاحظات إضافية",
			kind: models.EOKindLongText, provenance: models.EOProvenanceUser, required: models.EORequiredNever},
		{key: "office_action", label: "Office action", labelAr: "إجراء المكتب",
			kind: models.EOKindLongText, provenance: models.EOProvenanceUser, atStates: []string{"actioned"}},
		{key: "actioned_by", label: "Actioned by", labelAr: "اتخذ الإجراء",
			kind: models.EOKindUser, provenance: models.EOProvenanceUser, atStates: []string{"actioned"}},
		{key: "actioned_on", label: "Actioned on", labelAr: "تاريخ الإجراء",
			kind: models.EOKindDate, provenance: models.EOProvenanceUser, atStates: []string{"actioned"}},
	},
	capabilities: `[]`,
}

var eoDDTaskFields = []eoDDField{
	{key: "task_text", label: "Process description", labelAr: "وصف الإجراء",
		kind: models.EOKindLongText, provenance: models.EOProvenanceUser, required: models.EORequiredAlways},
	{key: "sequence", label: "Sequence", labelAr: "التسلسل",
		kind: models.EOKindNumber, provenance: models.EOProvenanceUser, required: models.EORequiredNever},
	{key: "parent_plan", label: "Parent plan", labelAr: "الخطة",
		kind: models.EOKindLink, provenance: models.EOProvenanceUser, required: models.EORequiredNever,
		config: `{"target_type_key":"` + eoExecutionPlanTypeKey + `"}`},
	{key: "responsible_party", label: "Responsible Party", labelAr: "الجهة المسؤولة",
		kind: models.EOKindOrgUnit, provenance: models.EOProvenanceDerived, required: models.EORequiredNever,
		formula:   "ancestor_" + eoAssignmentTypeKey + "_assigned_body",
		recompute: `[{"scope":"ancestor","type":"` + eoAssignmentTypeKey + `","field":"assigned_body"}]`},
	{key: "time_standard_days", label: "Time Standard (days)", labelAr: "المعيار الزمني (أيام)",
		kind: models.EOKindNumber, provenance: models.EOProvenanceUser, required: models.EORequiredNever},
	{key: "planned_percent", label: "Planned %", labelAr: "النسبة المخططة",
		kind: models.EOKindPercent, provenance: models.EOProvenanceUser, required: models.EORequiredNever},
	{key: "completion_rate", label: "Actual %", labelAr: "النسبة الفعلية",
		kind: models.EOKindPercent, provenance: models.EOProvenanceUser, required: models.EORequiredNever},
	{key: "owner", label: "Assigned to", labelAr: "مسند إلى",
		kind: models.EOKindUser, provenance: models.EOProvenanceUser, required: models.EORequiredAlways},
}

var eoDDInheritedOptionKeys = map[string]string{
	"priority":         eoDDPriorityOptions,
	"directive_origin": eoDDSourceOptions,
}

func seedEODirDrfWhenEnabled(db *gorm.DB, enabled bool) {
	if !enabled {
		return
	}
	var dir int64
	if err := db.Model(&models.EORecordType{}).Where("key = ?", eoDirectiveTypeKey).Count(&dir).Error; err != nil {
		log.Printf("EO DIR/DRF seed: could not check for %q: %v", eoDirectiveTypeKey, err)
		return
	}
	if dir == 0 {
		return
	}
	for _, step := range eoDirDrfSteps {
		if !eoApplyDirDrfStep(db, step) {
			return
		}
	}
}

func eoApplyDirDrfStep(db *gorm.DB, step eoDirDrfStep) bool {
	var done int64
	if err := db.Model(&models.EOSeedStep{}).Where("key = ?", step.key).Count(&done).Error; err != nil {
		log.Printf("EO DIR/DRF seed %q: could not check whether it is applied: %v", step.key, err)
		return false
	}
	if done > 0 {
		return true
	}
	err := db.Transaction(func(tx *gorm.DB) error {
		if err := step.run(tx); err != nil {
			return err
		}
		return tx.Create(&models.EOSeedStep{Key: step.key}).Error
	})
	if err != nil {
		log.Printf("EO DIR/DRF seed %q FAILED and was rolled back: %v", step.key, err)
		return false
	}
	log.Printf("EO DIR/DRF seed: %s", step.done)
	return true
}

func eoSeedDirDrf(tx *gorm.DB) error {
	roles, err := eoPilotTransitionRoles(tx)
	if err != nil {
		return err
	}
	base, baseFields, err := eoPilotBase(tx)
	if err != nil {
		return err
	}

	var obstacles int64
	if err := tx.Model(&models.EORecordType{}).Where("key = ?", eoObstacleTypeKey).Count(&obstacles).Error; err != nil {
		return fmt.Errorf("check record type %q: %w", eoObstacleTypeKey, err)
	}
	if obstacles == 0 {
		spec := eoPilotTypeSpec{
			key: eoObstacleTypeKey, name: eoDDObstacle.name, icon: "alert-triangle",
			mode: models.EOReferenceModeOwn, prefix: "OBS", pattern: "OBS-YYYY-NNNNN",
		}
		if err := eoSeedPilotTypes(tx, []eoPilotTypeSpec{spec}, base, baseFields); err != nil {
			return err
		}
	}

	for _, spec := range []eoDDType{eoDDDirective, eoDDPlan, eoDDAssignment, eoDDObstacle} {
		if err := eoDDApplyType(tx, spec, baseFields, roles); err != nil {
			return fmt.Errorf("record type %q: %w", spec.key, err)
		}
	}

	task, err := eoDDTypeByKey(tx, eoTaskTypeKey)
	if err != nil {
		return err
	}
	if err := eoDDApplyFields(tx, task.ID, eoDDTaskFields, nil, baseFields); err != nil {
		return fmt.Errorf("record type %q: %w", eoTaskTypeKey, err)
	}
	if err := tx.Model(&models.EORecordType{}).Where("id = ?", task.ID).
		Update("capabilities", datatypes.JSON(`[]`)).Error; err != nil {
		return fmt.Errorf("clear the capabilities of %q: %w", eoTaskTypeKey, err)
	}
	if err := eoMarkCapabilitiesConfigured(tx, eoTaskTypeKey); err != nil {
		return err
	}

	for _, key := range []string{eoExecutionPlanTypeKey, eoAssignmentTypeKey, eoTaskTypeKey} {
		if err := eoDDInheritedOptions(tx, key); err != nil {
			return err
		}
	}

	if err := eoDDRetireTypes(tx, eoStageTypeKey); err != nil {
		return err
	}

	if err := eoDDLinkTypes(tx); err != nil {
		return err
	}
	if err := eoSeedTypePermissions(tx); err != nil {
		return err
	}
	return eoDDGrants(tx)
}

func eoDDRetireDrafting(tx *gorm.DB) error {
	return eoDDRetireTypes(tx, eoDDRetiredDraftingTypes...)
}

func eoDDRetireTypes(tx *gorm.DB, keys ...string) error {
	if err := tx.Model(&models.EORecordType{}).Where("key IN ?", keys).
		Update("is_active", false).Error; err != nil {
		return fmt.Errorf("retire record types %v: %w", keys, err)
	}
	return nil
}

func eoDDTypeByKey(tx *gorm.DB, key string) (models.EORecordType, error) {
	var t models.EORecordType
	if err := tx.Where("key = ?", key).Limit(1).Find(&t).Error; err != nil {
		return t, fmt.Errorf("read record type %q: %w", key, err)
	}
	if t.ID == uuid.Nil {
		return t, fmt.Errorf("record type %q is not seeded", key)
	}
	return t, nil
}

func eoDDApplyType(tx *gorm.DB, spec eoDDType, baseFields []models.EOFieldDef, roles []models.Role) error {
	t, err := eoDDTypeByKey(tx, spec.key)
	if err != nil {
		return err
	}
	if err := tx.Model(&models.EORecordType{}).Where("id = ?", t.ID).Updates(map[string]any{
		"name": spec.name, "name_ar": spec.nameAr, "capabilities": datatypes.JSON(spec.capabilities),
	}).Error; err != nil {
		return fmt.Errorf("rename and configure: %w", err)
	}
	if err := eoMarkCapabilitiesConfigured(tx, spec.key); err != nil {
		return err
	}
	states, err := eoDDReplaceWorkflow(tx, spec, roles)
	if err != nil {
		return err
	}
	if len(spec.drop) > 0 {
		if err := tx.Where("record_type_id = ? AND key IN ?", t.ID, spec.drop).Delete(&models.EOFieldDef{}).Error; err != nil {
			return fmt.Errorf("remove fields %v: %w", spec.drop, err)
		}
	}
	return eoDDApplyFields(tx, t.ID, spec.fields, states, baseFields)
}

func eoDDReplaceWorkflow(tx *gorm.DB, spec eoDDType, roles []models.Role) (map[string]uuid.UUID, error) {
	code := eoWorkflowCode(spec.key)
	var old models.Workflow
	if err := tx.Where("code = ?", code).Limit(1).Find(&old).Error; err != nil {
		return nil, fmt.Errorf("read workflow %q: %w", code, err)
	}
	if old.ID != uuid.Nil {
		if err := tx.Model(&models.Workflow{}).Where("id = ?", old.ID).Updates(map[string]any{
			"code":      code + eoRetiredWorkflowSuffix,
			"name":      eoTruncate(old.Name+" (retired)", 100),
			"is_active": false,
		}).Error; err != nil {
			return nil, fmt.Errorf("retire workflow %q: %w", code, err)
		}
	}
	if err := eoSeedOnePilotWorkflow(tx, spec.workflow, roles, nil); err != nil {
		return nil, fmt.Errorf("workflow %q: %w", code, err)
	}
	var wf models.Workflow
	if err := tx.Where("code = ?", code).Limit(1).Find(&wf).Error; err != nil {
		return nil, fmt.Errorf("read workflow %q: %w", code, err)
	}
	if err := tx.Model(&models.Workflow{}).Where("id = ?", wf.ID).Updates(map[string]any{
		"name_ar":     spec.arabic.workflow,
		"description": "From the client's CFF EO-DIR/DRF, Directives and Decisions (December 2026).",
	}).Error; err != nil {
		return nil, fmt.Errorf("describe workflow %q: %w", code, err)
	}

	var states []models.WorkflowState
	if err := tx.Where("workflow_id = ?", wf.ID).Find(&states).Error; err != nil {
		return nil, fmt.Errorf("read states of %q: %w", code, err)
	}
	ids := make(map[string]uuid.UUID, len(states))
	why := map[string]string{}
	for _, st := range spec.workflow.states {
		why[st.code] = st.why
	}
	for _, st := range states {
		ids[st.Code] = st.ID
		if err := tx.Model(&models.WorkflowState{}).Where("id = ?", st.ID).Updates(map[string]any{
			"name_ar":               spec.arabic.states[st.Code],
			"description":           eoTruncate(why[st.Code], 500),
			"description_ar":        eoTruncate(why[st.Code], 500),
			"eo_client_unconfirmed": false,
		}).Error; err != nil {
			return nil, fmt.Errorf("name state %q: %w", st.Code, err)
		}
	}

	var transitions []models.WorkflowTransition
	if err := tx.Where("workflow_id = ?", wf.ID).Find(&transitions).Error; err != nil {
		return nil, fmt.Errorf("read transitions of %q: %w", code, err)
	}
	for i := range transitions {
		tr := &transitions[i]
		if ar := spec.arabic.transitions[tr.Code]; ar != "" {
			if err := tx.Model(&models.WorkflowTransition{}).Where("id = ?", tr.ID).Update("name_ar", ar).Error; err != nil {
				return nil, fmt.Errorf("name transition %q: %w", tr.Code, err)
			}
		}
		for _, open := range spec.open {
			if tr.Code == open {
				if err := tx.Model(tr).Association("AllowedRoles").Clear(); err != nil {
					return nil, fmt.Errorf("open transition %q to the assignee: %w", tr.Code, err)
				}
			}
		}
	}
	return ids, nil
}

func eoDDApplyFields(tx *gorm.DB, typeID uuid.UUID, fields []eoDDField, states map[string]uuid.UUID, baseFields []models.EOFieldDef) error {
	for i, f := range fields {
		required := f.required
		atStates := datatypes.JSON(`[]`)
		if len(f.atStates) > 0 {
			ids := make([]uuid.UUID, 0, len(f.atStates))
			for _, code := range f.atStates {
				id, ok := states[code]
				if !ok {
					return fmt.Errorf("field %q is required at state %q, which the workflow does not declare", f.key, code)
				}
				ids = append(ids, id)
			}
			raw, err := json.Marshal(ids)
			if err != nil {
				return err
			}
			atStates = datatypes.JSON(raw)
			required = models.EORequiredAtState
		}
		if (required == models.EORequiredConditional) != (strings.TrimSpace(f.rule) != "") {
			return fmt.Errorf("field %q: a conditional needs a rule and a rule needs a conditional", f.key)
		}
		if (f.provenance == models.EOProvenanceDerived) != (strings.TrimSpace(f.formula) != "") {
			return fmt.Errorf("field %q: a derived field needs a formula and a formula needs a derived field", f.key)
		}
		recompute := f.recompute
		if recompute == "" {
			recompute = `[]`
		}
		updates := map[string]any{
			"label":                 f.label,
			"label_ar":              f.labelAr,
			"kind":                  f.kind,
			"provenance":            f.provenance,
			"required_mode":         required,
			"required_rule":         f.rule,
			"required_at_state_ids": atStates,
			"formula":               f.formula,
			"recompute_on":          datatypes.JSON(recompute),
			"sort_order":            100 + i,
			"help_text":             f.help,
			"help_text_ar":          f.helpAr,
			"ar_untranslated":       true,
		}
		if f.config != "" {
			updates["config"] = datatypes.JSON(f.config)
		}

		var existing models.EOFieldDef
		if err := tx.Where("record_type_id = ? AND key = ?", typeID, f.key).Limit(1).Find(&existing).Error; err != nil {
			return fmt.Errorf("read field %q: %w", f.key, err)
		}
		if existing.ID != uuid.Nil {
			if err := tx.Model(&models.EOFieldDef{}).Where("id = ?", existing.ID).Updates(updates).Error; err != nil {
				return fmt.Errorf("update field %q: %w", f.key, err)
			}
			continue
		}
		def := models.EOFieldDef{ID: uuid.New(), RecordTypeID: typeID, Key: f.key, Kind: f.kind, Config: datatypes.JSON(`{}`)}
		if src, ok := eoFindFieldDef(baseFields, f.key); ok {
			def.Config = src.Config
			def.IsIndexed = src.IsIndexed
		}
		if f.config != "" {
			def.Config = datatypes.JSON(f.config)
		}
		def.Label, def.LabelAr = f.label, f.labelAr
		if err := tx.Create(&def).Error; err != nil {
			return fmt.Errorf("create field %q: %w", f.key, err)
		}
		if err := tx.Model(&models.EOFieldDef{}).Where("id = ?", def.ID).Updates(updates).Error; err != nil {
			return fmt.Errorf("configure field %q: %w", f.key, err)
		}
	}
	return nil
}

func eoDDInheritedOptions(tx *gorm.DB, typeKey string) error {
	t, err := eoDDTypeByKey(tx, typeKey)
	if err != nil {
		return err
	}
	for key, cfg := range eoDDInheritedOptionKeys {
		if err := tx.Model(&models.EOFieldDef{}).Where("record_type_id = ? AND key = ?", t.ID, key).
			Update("config", datatypes.JSON(cfg)).Error; err != nil {
			return fmt.Errorf("refresh the options of %s.%s: %w", typeKey, key, err)
		}
	}
	return nil
}

func eoDDLinkTypes(tx *gorm.DB) error {
	dir, err := eoDDTypeByKey(tx, eoDirectiveTypeKey)
	if err != nil {
		return err
	}
	asg, err := eoDDTypeByKey(tx, eoAssignmentTypeKey)
	if err != nil {
		return err
	}
	obs, err := eoDDTypeByKey(tx, eoObstacleTypeKey)
	if err != nil {
		return err
	}
	target, err := json.Marshal([]string{dir.ID.String()})
	if err != nil {
		return err
	}
	if err := tx.Model(&models.EOLinkType{}).Where("key = ?", eoAssignmentLinkKey).Updates(map[string]any{
		"target_type_ids": datatypes.JSON(target),
		"label":           "Parent decision or directive",
		"label_ar":        "القرار أو التوجيه",
	}).Error; err != nil {
		return fmt.Errorf("point %q at the decision: %w", eoAssignmentLinkKey, err)
	}

	var n int64
	if err := tx.Model(&models.EOLinkType{}).Where("key = ?", eoObstacleLinkKey).Count(&n).Error; err != nil {
		return fmt.Errorf("check link type %q: %w", eoObstacleLinkKey, err)
	}
	if n > 0 {
		return nil
	}
	lt, err := eoLinkTypeRow(eoLinkTypeSpec{
		key: eoObstacleLinkKey, label: "Blocked assignment or decision",
		childTypeKey: eoObstacleTypeKey, parentTypeKeys: []string{eoAssignmentTypeKey, eoDirectiveTypeKey},
		cardinality: models.EOCardinalityOne, blocksClosure: true,
	}, map[string]uuid.UUID{eoObstacleTypeKey: obs.ID, eoAssignmentTypeKey: asg.ID, eoDirectiveTypeKey: dir.ID})
	if err != nil {
		return err
	}
	lt.LabelAr = "التكليف أو القرار المتعثر"
	if err := tx.Create(&lt).Error; err != nil {
		return fmt.Errorf("create link type %q: %w", eoObstacleLinkKey, err)
	}
	return nil
}

var eoDDRoleGrants = []struct {
	role  string
	codes []string
}{
	{"department_user", []string{
		"eo:create",
		models.EOTypePermissionCode(eoObstacleTypeKey, models.EOTypePermissionView),
		models.EOTypePermissionCode(eoObstacleTypeKey, models.EOTypePermissionCreate),
		models.EOTypePermissionCode(eoObstacleTypeKey, models.EOTypePermissionUpdate),
		models.EOTypePermissionCode(eoExecutionPlanTypeKey, models.EOTypePermissionView),
		models.EOTypePermissionCode(eoExecutionPlanTypeKey, models.EOTypePermissionCreate),
		models.EOTypePermissionCode(eoExecutionPlanTypeKey, models.EOTypePermissionUpdate),
		models.EOTypePermissionCode(eoTaskTypeKey, models.EOTypePermissionCreate),
		models.EOTypePermissionCode(eoDirectiveTypeKey, models.EOTypePermissionView),
	}},
	{"escalation_manager", []string{
		models.EOTypePermissionCode(eoObstacleTypeKey, models.EOTypePermissionView),
		models.EOTypePermissionCode(eoObstacleTypeKey, models.EOTypePermissionUpdate),
	}},
	{"head_of_office", []string{
		models.EOTypePermissionCode(eoObstacleTypeKey, models.EOTypePermissionView),
	}},
}

func eoDDGrants(tx *gorm.DB) error {
	for _, g := range eoDDRoleGrants {
		var role models.Role
		if err := tx.Where("code = ?", g.role).Limit(1).Find(&role).Error; err != nil {
			return fmt.Errorf("read role %q: %w", g.role, err)
		}
		if role.ID == uuid.Nil {
			log.Printf("EO DIR/DRF seed: role %q not found; its grants were skipped", g.role)
			continue
		}
		var perms []models.Permission
		if err := tx.Where("code IN ?", g.codes).Find(&perms).Error; err != nil {
			return fmt.Errorf("read permissions for %q: %w", g.role, err)
		}
		if len(perms) == 0 {
			continue
		}
		if err := tx.Model(&role).Association("Permissions").Append(perms); err != nil {
			return fmt.Errorf("grant permissions to %q: %w", g.role, err)
		}
	}
	return nil
}

const (
	eoDDDirectiveRollup = `{"key":"status_rollup","config":{` +
		`"obstacle_type_key":"` + eoObstacleTypeKey + `","obstacle_via":["` + eoAssignmentTypeKey + `"],` +
		`"obstacle_transition":"report_obstacle","resume_transition":"resume",` +
		`"work_type_key":"` + eoAssignmentTypeKey + `","start_transitions":["start_execution","activate"],"start_states":["active"],` +
		`"done_transition":"request_closure","done_states":["completed","verified"],` +
		`"reopen_transition":"reject_closure","reopen_states":["completed"],"child_reopen_transition":"reject",` +
		`"plan_type_key":"` + eoExecutionPlanTypeKey + `",` +
		`"plan_transitions":{"submitted":["submit_plan","resubmit_plan"],"approved":["approve_plan"],"rejected":["reject_plan"]}}}`
	eoDDAssignmentRollup = `{"key":"status_rollup","config":{` +
		`"obstacle_type_key":"` + eoObstacleTypeKey + `","obstacle_transition":"report_obstacle","resume_transition":"resume"}}`
	eoDDPlanVersion = `[{"key":"plan_version","config":{"plan_type_key":"` + eoExecutionPlanTypeKey + `","redo_states":["rejected"]}}]`
)

var eoDDPlanVersionFields = []eoDDField{
	{key: "version", label: "Version", labelAr: "الإصدار",
		kind: models.EOKindNumber, provenance: models.EOProvenanceAuto, required: models.EORequiredNever,
		help: "Increments each time a rejected plan is redone.", helpAr: "يزداد في كل مرة تُعاد فيها خطة مرفوضة."},
	{key: "is_active", label: "Is active", labelAr: "نشطة",
		kind: models.EOKindYesNo, provenance: models.EOProvenanceAuto, required: models.EORequiredNever,
		help: "Exactly one active plan per decision; a superseded version drives nothing.", helpAr: "خطة نشطة واحدة لكل قرار؛ النسخة السابقة لا تؤثر."},
}

func eoDDAppendCapability(list, entry string) string {
	list = strings.TrimSpace(list)
	if list == "" || list == "[]" {
		return "[" + entry + "]"
	}
	return strings.TrimSuffix(list, "]") + "," + entry + "]"
}

func eoDDSetCapabilities(tx *gorm.DB, key, caps string) error {
	if err := tx.Model(&models.EORecordType{}).Where("key = ?", key).
		Update("capabilities", datatypes.JSON(caps)).Error; err != nil {
		return fmt.Errorf("configure the capabilities of %q: %w", key, err)
	}
	return eoMarkCapabilitiesConfigured(tx, key)
}

func eoDDStateIDs(tx *gorm.DB, typeKey string, codes ...string) (datatypes.JSON, error) {
	var wf models.Workflow
	if err := tx.Where("code = ?", eoWorkflowCode(typeKey)).Limit(1).Find(&wf).Error; err != nil {
		return nil, fmt.Errorf("read workflow of %q: %w", typeKey, err)
	}
	if wf.ID == uuid.Nil {
		return nil, fmt.Errorf("record type %q has no workflow", typeKey)
	}
	var states []models.WorkflowState
	if err := tx.Where("workflow_id = ? AND code IN ?", wf.ID, codes).Find(&states).Error; err != nil {
		return nil, fmt.Errorf("read states of %q: %w", typeKey, err)
	}
	if len(states) != len(codes) {
		return nil, fmt.Errorf("workflow of %q lacks one of the states %v", typeKey, codes)
	}
	ids := make([]uuid.UUID, len(states))
	for i := range states {
		ids[i] = states[i].ID
	}
	raw, err := json.Marshal(ids)
	if err != nil {
		return nil, err
	}
	return datatypes.JSON(raw), nil
}

func eoDDStatusRollup(tx *gorm.DB) error {
	if err := eoDDSetCapabilities(tx, eoDirectiveTypeKey, eoDDAppendCapability(eoDDDirective.capabilities, eoDDDirectiveRollup)); err != nil {
		return err
	}
	if err := eoDDSetCapabilities(tx, eoAssignmentTypeKey, eoDDAppendCapability(eoDDAssignment.capabilities, eoDDAssignmentRollup)); err != nil {
		return err
	}
	if err := eoDDSetCapabilities(tx, eoExecutionPlanTypeKey, eoDDPlanVersion); err != nil {
		return err
	}

	plan, err := eoDDTypeByKey(tx, eoExecutionPlanTypeKey)
	if err != nil {
		return err
	}
	_, baseFields, err := eoPilotBase(tx)
	if err != nil {
		return err
	}
	if err := eoDDApplyFields(tx, plan.ID, eoDDPlanVersionFields, nil, baseFields); err != nil {
		return fmt.Errorf("record type %q: %w", eoExecutionPlanTypeKey, err)
	}
	for i, key := range []string{"version", "is_active"} {
		if err := tx.Model(&models.EOFieldDef{}).Where("record_type_id = ? AND key = ?", plan.ID, key).
			Update("sort_order", 200+i).Error; err != nil {
			return fmt.Errorf("order field %q: %w", key, err)
		}
	}
	if err := tx.Model(&models.EOFieldDef{}).Where("record_type_id = ? AND key = ?", plan.ID, "supersedes").
		Update("provenance", models.EOProvenanceAuto).Error; err != nil {
		return fmt.Errorf("make %q engine-written: %w", "supersedes", err)
	}

	obs, err := eoDDTypeByKey(tx, eoObstacleTypeKey)
	if err != nil {
		return err
	}
	ids, err := eoDDStateIDs(tx, eoObstacleTypeKey, "action_proposed", "actioned", "closed")
	if err != nil {
		return err
	}
	if err := tx.Model(&models.EOFieldDef{}).Where("record_type_id = ? AND key = ?", obs.ID, "corrective_action").
		Updates(map[string]any{"required_mode": models.EORequiredAtState, "required_at_state_ids": ids}).Error; err != nil {
		return fmt.Errorf("require %q until the obstacle closes: %w", "corrective_action", err)
	}
	if err := eoDDInheritDecisionFields(tx, obs); err != nil {
		return err
	}

	if err := tx.Model(&models.EOLinkType{}).Where("key = ?", eoExecutionPlanLinkKey).
		Update("blocks_parent_closure", false).Error; err != nil {
		return fmt.Errorf("stop %q from blocking closure: %w", eoExecutionPlanLinkKey, err)
	}
	for _, fc := range eoDDTransitionFields {
		if err := eoDDDeclareFieldChanges(tx, fc.typeKey, fc.transition, fc.keys...); err != nil {
			return err
		}
	}
	return nil
}

var eoDDTransitionFields = []struct {
	typeKey, transition string
	keys                []string
}{
	{eoExecutionPlanTypeKey, "approve", []string{"approved_by", "approval_date"}},
	{eoAssignmentTypeKey, "activate", []string{"assignment_owner", "receipt_date"}},
	{eoAssignmentTypeKey, "verify", []string{"verified_by", "verified_on"}},
	{eoDirectiveTypeKey, "request_closure", []string{"implementation_outcome", "actual_completion_date", "final_deliverables"}},
	{eoObstacleTypeKey, "propose_action", []string{"corrective_action"}},
	{eoObstacleTypeKey, "take_action", []string{"corrective_action", "office_action", "actioned_by", "actioned_on"}},
}

func eoDDDeclareFieldChanges(tx *gorm.DB, typeKey, transitionCode string, keys ...string) error {
	ty, err := eoDDTypeByKey(tx, typeKey)
	if err != nil {
		return err
	}
	var wf models.Workflow
	if err := tx.Where("code = ?", eoWorkflowCode(typeKey)).Limit(1).Find(&wf).Error; err != nil {
		return fmt.Errorf("read workflow of %q: %w", typeKey, err)
	}
	if wf.ID == uuid.Nil {
		return fmt.Errorf("record type %q has no workflow", typeKey)
	}
	var transitions []models.WorkflowTransition
	if err := tx.Where("workflow_id = ? AND code = ?", wf.ID, transitionCode).Find(&transitions).Error; err != nil {
		return fmt.Errorf("read transition %q of %q: %w", transitionCode, typeKey, err)
	}
	if len(transitions) == 0 {
		return fmt.Errorf("workflow of %q has no transition %q", typeKey, transitionCode)
	}
	for _, tr := range transitions {
		for i, key := range keys {
			var def models.EOFieldDef
			if err := tx.Where("record_type_id = ? AND key = ?", ty.ID, key).Limit(1).Find(&def).Error; err != nil {
				return fmt.Errorf("read field %s.%s: %w", typeKey, key, err)
			}
			if def.ID == uuid.Nil {
				if err := tx.Joins("JOIN eo_record_types rt ON rt.id = eo_field_defs.record_type_id").
					Where("rt.key = ? AND eo_field_defs.key = ?", eoBaseTypeKey, key).Limit(1).Find(&def).Error; err != nil {
					return fmt.Errorf("read field %s.%s: %w", eoBaseTypeKey, key, err)
				}
			}
			if def.ID == uuid.Nil {
				return fmt.Errorf("%s has no field %q to declare on %q", typeKey, key, transitionCode)
			}
			var n int64
			if err := tx.Model(&models.TransitionFieldChange{}).
				Where("transition_id = ? AND field_name = ?", tr.ID, key).Count(&n).Error; err != nil {
				return fmt.Errorf("check field change %q of %q: %w", key, transitionCode, err)
			}
			if n > 0 {
				continue
			}
			if err := tx.Create(&models.TransitionFieldChange{
				ID: uuid.New(), TransitionID: tr.ID, FieldName: key,
				Label: def.Label, LabelAr: def.LabelAr, SortOrder: i + 1,
			}).Error; err != nil {
				return fmt.Errorf("declare field change %q on %q: %w", key, transitionCode, err)
			}
		}
	}
	return nil
}

const (
	eoDDDirectiveManager = `{"key":"body_manager","config":{"pairs":[{"body_key":"owning_body_id","manager_key":"org_unit_manager"}]}}`
	eoDDAssignmentExtras = `{"key":"body_manager","config":{"pairs":[{"body_key":"assigned_body","manager_key":"supporting_user"}]}},` +
		`{"key":"assignment_bodies","config":{"assignment_type_key":"` + eoAssignmentTypeKey + `","decision_type_key":"` + eoDirectiveTypeKey + `",` +
		`"body_key":"assigned_body","role_key":"role","primary_value":"primary","owner_key":"owning_body_id"}}`
	eoDDTaskPlan = `[{"key":"task_plan","config":{"task_type_key":"` + eoTaskTypeKey + `","assignment_type_key":"` + eoAssignmentTypeKey + `",` +
		`"decision_type_key":"` + eoDirectiveTypeKey + `","plan_type_key":"` + eoExecutionPlanTypeKey + `","plan_key":"parent_plan",` +
		`"plan_required_key":"plan_required","plan_required_values":["plan"],"rejected_states":["rejected"]}}]`
)

func eoDDInheritDecisionFields(tx *gorm.DB, child models.EORecordType) error {
	dir, err := eoDDTypeByKey(tx, eoDirectiveTypeKey)
	if err != nil {
		return err
	}
	for _, key := range []string{"priority", "sensitivity", "owning_body_id"} {
		var own models.EOFieldDef
		if err := tx.Where("record_type_id = ? AND key = ?", child.ID, key).Limit(1).Find(&own).Error; err != nil {
			return fmt.Errorf("read %s.%s: %w", child.Key, key, err)
		}
		if own.ID != uuid.Nil {
			continue
		}
		sources := []uuid.UUID{dir.ID}
		if child.ParentTypeID != nil {
			sources = append(sources, *child.ParentTypeID)
		}
		src, err := eoPlanSourceDef(tx, key, sources...)
		if err != nil {
			return err
		}
		if src.ID == uuid.Nil {
			continue
		}
		def := eoPlanDerivedFrom(child.ID, src, key)
		def.ID = uuid.New()
		def.HelpText = "Taken from the decision."
		def.HelpTextAr = "مأخوذ من القرار."
		if err := tx.Create(&def).Error; err != nil {
			return fmt.Errorf("derive %s.%s from the decision: %w", child.Key, key, err)
		}
	}
	return nil
}

func eoDDCFFFixes(tx *gorm.DB) error {
	dirCaps := eoDDAppendCapability(eoDDAppendCapability(eoDDDirective.capabilities, eoDDDirectiveRollup), eoDDDirectiveManager)
	if err := eoDDSetCapabilities(tx, eoDirectiveTypeKey, dirCaps); err != nil {
		return err
	}
	asgCaps := eoDDAppendCapability(eoDDAppendCapability(eoDDAssignment.capabilities, eoDDAssignmentRollup), eoDDAssignmentExtras)
	if err := eoDDSetCapabilities(tx, eoAssignmentTypeKey, asgCaps); err != nil {
		return err
	}
	if err := eoDDSetCapabilities(tx, eoTaskTypeKey, eoDDTaskPlan); err != nil {
		return err
	}
	task, err := eoDDTypeByKey(tx, eoTaskTypeKey)
	if err != nil {
		return err
	}
	if err := eoDDInheritDecisionFields(tx, task); err != nil {
		return err
	}
	if err := eoDDReceiptStep(tx); err != nil {
		return err
	}

	plan, err := eoDDTypeByKey(tx, eoExecutionPlanTypeKey)
	if err != nil {
		return err
	}
	_, baseFields, err := eoPilotBase(tx)
	if err != nil {
		return err
	}
	approving := []eoDDField{{key: "approving_body", label: "Approving Entity", labelAr: "الجهة المعتمدة",
		kind: models.EOKindOrgUnit, provenance: models.EOProvenanceUser, required: models.EORequiredNever,
		help: "The entity that approved the plan, where it was not a person.", helpAr: "الجهة التي اعتمدت الخطة إن لم يعتمدها شخص."}}
	if err := eoDDApplyFields(tx, plan.ID, approving, nil, baseFields); err != nil {
		return fmt.Errorf("record type %q: %w", eoExecutionPlanTypeKey, err)
	}
	if err := tx.Model(&models.EOFieldDef{}).Where("record_type_id = ? AND key = ?", plan.ID, "approving_body").
		Update("sort_order", 150).Error; err != nil {
		return fmt.Errorf("order field %q: %w", "approving_body", err)
	}
	return eoDDDeclareFieldChanges(tx, eoExecutionPlanTypeKey, "approve", "approving_body")
}

func eoDDReceiptStep(tx *gorm.DB) error {
	var wf models.Workflow
	if err := tx.Where("code = ?", eoWorkflowCode(eoAssignmentTypeKey)).Limit(1).Find(&wf).Error; err != nil {
		return fmt.Errorf("read workflow of %q: %w", eoAssignmentTypeKey, err)
	}
	if wf.ID == uuid.Nil {
		return fmt.Errorf("record type %q has no workflow", eoAssignmentTypeKey)
	}
	received, err := eoSeedPilotState(tx, wf.ID, eoStateSpec{code: "received", name: "Received", stateType: eoStateNormal,
		why: "2.3: the body named its point of contact and accepted responsibility."}, 1, nil)
	if err != nil {
		return err
	}
	if err := tx.Model(&models.WorkflowState{}).Where("id = ?", received).Updates(map[string]any{
		"name_ar":               "تم الاستلام",
		"description":           "2.3: the body named its point of contact and accepted responsibility.",
		"description_ar":        "2.3: سمّت الجهة منسقها وقبلت المسؤولية.",
		"eo_client_unconfirmed": false,
	}).Error; err != nil {
		return fmt.Errorf("name state %q: %w", "received", err)
	}
	var states []models.WorkflowState
	if err := tx.Where("workflow_id = ?", wf.ID).Order("sort_order").Find(&states).Error; err != nil {
		return fmt.Errorf("read states of %q: %w", eoAssignmentTypeKey, err)
	}
	order := []string{"assigned", "received", "active", "obstacles", "completed", "verified"}
	ids := map[string]uuid.UUID{}
	for _, st := range states {
		ids[st.Code] = st.ID
	}
	for i, code := range order {
		if id, ok := ids[code]; ok {
			if err := tx.Model(&models.WorkflowState{}).Where("id = ?", id).Updates(map[string]any{
				"sort_order": i + 1, "position_x": 100 + i*220,
			}).Error; err != nil {
				return fmt.Errorf("order state %q: %w", code, err)
			}
		}
	}
	assigned, ok := ids["assigned"]
	if !ok {
		return fmt.Errorf("workflow of %q has no %q state", eoAssignmentTypeKey, "assigned")
	}

	if err := eoSeedPilotTransition(tx, wf.ID, eoTransitionSpec{code: "confirm_receipt", name: "Confirm receipt",
		from: "assigned", to: "received", why: "2.3: receipt is per body and comes before the plan."},
		assigned, received, 0, nil); err != nil {
		return err
	}
	if err := tx.Model(&models.WorkflowTransition{}).Where("workflow_id = ? AND code = ?", wf.ID, "confirm_receipt").
		Updates(map[string]any{"name_ar": "تأكيد الاستلام", "eo_client_unconfirmed": false,
			"description": "2.3: receipt is per body and comes before the plan.", "description_ar": "2.3: الاستلام لكل جهة ويسبق الخطة."}).Error; err != nil {
		return fmt.Errorf("name transition %q: %w", "confirm_receipt", err)
	}
	if err := tx.Model(&models.WorkflowTransition{}).Where("workflow_id = ? AND code = ? AND from_state_id = ?", wf.ID, "activate", assigned).
		Updates(map[string]any{"from_state_id": received, "name": "Start work", "name_ar": "بدء العمل",
			"description":    "4.1 and rule D: work starts once the plan is approved, or at once when none is needed.",
			"description_ar": "4.1: يبدأ العمل بعد اعتماد الخطة، أو فوراً إن لم تلزم خطة."}).Error; err != nil {
		return fmt.Errorf("move %q after receipt: %w", "activate", err)
	}

	asg, err := eoDDTypeByKey(tx, eoAssignmentTypeKey)
	if err != nil {
		return err
	}
	receivedIDs, err := eoDDStateIDs(tx, eoAssignmentTypeKey, "received")
	if err != nil {
		return err
	}
	keys := []string{"assignment_owner", "receipt_date"}
	if err := tx.Model(&models.EOFieldDef{}).Where("record_type_id = ? AND key IN ?", asg.ID, keys).
		Updates(map[string]any{"required_mode": models.EORequiredAtState, "required_at_state_ids": receivedIDs}).Error; err != nil {
		return fmt.Errorf("require receipt fields at %q: %w", "received", err)
	}
	var activate []uuid.UUID
	if err := tx.Model(&models.WorkflowTransition{}).Where("workflow_id = ? AND code = ?", wf.ID, "activate").
		Pluck("id", &activate).Error; err != nil {
		return fmt.Errorf("read transition %q: %w", "activate", err)
	}
	if len(activate) > 0 {
		if err := tx.Where("transition_id IN ? AND field_name IN ?", activate, keys).
			Delete(&models.TransitionFieldChange{}).Error; err != nil {
			return fmt.Errorf("move receipt fields off %q: %w", "activate", err)
		}
	}
	return eoDDDeclareFieldChanges(tx, eoAssignmentTypeKey, "confirm_receipt", keys...)
}

const (
	eoDDDirectiveCompletion = `{"key":"completion_rollup","config":{"work_type_key":"` + eoAssignmentTypeKey + `","task_type_key":"` + eoTaskTypeKey + `",` +
		`"plan_type_key":"` + eoExecutionPlanTypeKey + `","actual_key":"completion_rate","weight_key":"time_standard_days","plan_key":"parent_plan",` +
		`"rollup_key":"completion_rate","plan_progress_key":"progress_percent","completion_date_key":"actual_completion_date",` +
		`"plan_required_key":"plan_required","plan_required_values":["plan"]}}`
	eoDDDirectivePrimary = `{"key":"primary_assignment","config":{"assignment_type_key":"` + eoAssignmentTypeKey + `","link_type_key":"` + eoAssignmentLinkKey + `",` +
		`"body_key":"owning_body_id","assigned_body_key":"assigned_body","role_key":"role","primary_value":"primary","start_key":"start_date"}}`
	eoDDTaskPlanDefaults = `[{"key":"task_plan","config":{"task_type_key":"` + eoTaskTypeKey + `","assignment_type_key":"` + eoAssignmentTypeKey + `",` +
		`"decision_type_key":"` + eoDirectiveTypeKey + `","plan_type_key":"` + eoExecutionPlanTypeKey + `","plan_key":"parent_plan",` +
		`"plan_required_key":"plan_required","plan_required_values":["plan"],"rejected_states":["rejected"],` +
		`"sequence_key":"sequence","zero_keys":["planned_percent","completion_rate"]}}]`
	eoDDObstacleStamp = `[{"key":"stamp_on_create","config":{"date_keys":["raised_on"]}}]`
)

func eoDDRegister(tx *gorm.DB) error {
	dirCaps := eoDDAppendCapability(eoDDAppendCapability(eoDDDirective.capabilities, eoDDDirectiveRollup), eoDDDirectiveManager)
	dirCaps = eoDDAppendCapability(eoDDAppendCapability(dirCaps, eoDDDirectiveCompletion), eoDDDirectivePrimary)
	if err := eoDDSetCapabilities(tx, eoDirectiveTypeKey, dirCaps); err != nil {
		return err
	}
	if err := eoDDSetCapabilities(tx, eoTaskTypeKey, eoDDTaskPlanDefaults); err != nil {
		return err
	}
	if err := eoDDSetCapabilities(tx, eoObstacleTypeKey, eoDDObstacleStamp); err != nil {
		return err
	}

	for _, key := range []string{eoDirectiveTypeKey, eoAssignmentTypeKey} {
		t, err := eoDDTypeByKey(tx, key)
		if err != nil {
			return err
		}
		if err := tx.Model(&models.EOFieldDef{}).Where("record_type_id = ? AND key = ?", t.ID, "completion_rate").
			Updates(map[string]any{"provenance": models.EOProvenanceAuto, "formula": "", "recompute_on": datatypes.JSON(`[]`),
				"help_text": "Weighted by each task's time standard where set; never typed.", "help_text_ar": "مرجّحة بالمعيار الزمني لكل مهمة إن وُجد؛ لا تُدخل يدوياً."}).Error; err != nil {
			return fmt.Errorf("roll %s.completion_rate up by weight: %w", key, err)
		}
	}

	_, baseFields, err := eoPilotBase(tx)
	if err != nil {
		return err
	}
	plan, err := eoDDTypeByKey(tx, eoExecutionPlanTypeKey)
	if err != nil {
		return err
	}
	if err := eoDDApplyFields(tx, plan.ID, []eoDDField{{key: "progress_percent", label: "Progress Level / Percentage", labelAr: "مستوى التقدم / النسبة",
		kind: models.EOKindPercent, provenance: models.EOProvenanceAuto, required: models.EORequiredNever,
		help: "Rolled up from the plan's tasks; never typed.", helpAr: "محسوبة من مهام الخطة؛ لا تُدخل يدوياً."}}, nil, baseFields); err != nil {
		return fmt.Errorf("record type %q: %w", eoExecutionPlanTypeKey, err)
	}
	if err := tx.Model(&models.EOFieldDef{}).Where("record_type_id = ? AND key = ?", plan.ID, "progress_percent").
		Update("sort_order", 140).Error; err != nil {
		return fmt.Errorf("order field %q: %w", "progress_percent", err)
	}

	obs, err := eoDDTypeByKey(tx, eoObstacleTypeKey)
	if err != nil {
		return err
	}
	closed, err := eoDDStateIDs(tx, eoObstacleTypeKey, "closed")
	if err != nil {
		return err
	}
	if err := eoDDApplyFields(tx, obs.ID, []eoDDField{
		{key: "raised_on", label: "Raised on", labelAr: "تاريخ الرفع",
			kind: models.EOKindDate, provenance: models.EOProvenanceAuto, required: models.EORequiredNever,
			help: "Written when the obstacle is recorded.", helpAr: "يُسجل عند تسجيل المعوق."},
		{key: "resolved_on", label: "Resolved on", labelAr: "تاريخ الحل",
			kind: models.EOKindDate, provenance: models.EOProvenanceUser, required: models.EORequiredNever,
			help: "Written when the obstacle closes.", helpAr: "يُسجل عند إغلاق المعوق."},
	}, nil, baseFields); err != nil {
		return fmt.Errorf("record type %q: %w", eoObstacleTypeKey, err)
	}
	for i, key := range []string{"raised_on", "resolved_on"} {
		updates := map[string]any{"sort_order": 300 + i}
		if key == "resolved_on" {
			updates["required_mode"] = models.EORequiredAtState
			updates["required_at_state_ids"] = closed
		}
		if err := tx.Model(&models.EOFieldDef{}).Where("record_type_id = ? AND key = ?", obs.ID, key).Updates(updates).Error; err != nil {
			return fmt.Errorf("configure field %q: %w", key, err)
		}
	}
	if err := eoDDDeclareFieldChanges(tx, eoObstacleTypeKey, "close", "resolved_on"); err != nil {
		return err
	}
	if err := tx.Model(&models.EORecordType{}).Where("id = ?", obs.ID).Updates(map[string]any{
		"reference_mode": models.EOReferenceModeParent, "reference_prefix": "", "reference_pattern": "EO-DIR-YYYY-NNN-O#",
	}).Error; err != nil {
		return fmt.Errorf("number obstacles from their decision: %w", err)
	}
	return nil
}

var eoDDClosureFieldKeys = []string{"implementation_outcome", "actual_completion_date", "final_deliverables"}

func eoDDClosureFields(tx *gorm.DB) error {
	dir, err := eoDDTypeByKey(tx, eoDirectiveTypeKey)
	if err != nil {
		return err
	}
	closed, err := eoDDStateIDs(tx, eoDirectiveTypeKey, "closed")
	if err != nil {
		return err
	}
	res := tx.Model(&models.EOFieldDef{}).
		Where("record_type_id = ? AND key IN ? AND deleted_at IS NULL", dir.ID, eoDDClosureFieldKeys).
		Updates(map[string]any{"required_mode": models.EORequiredAtState, "required_at_state_ids": closed})
	if res.Error != nil {
		return fmt.Errorf("ask the closure outcome at closed: %w", res.Error)
	}
	if res.RowsAffected != int64(len(eoDDClosureFieldKeys)) {
		return fmt.Errorf("record type %q has %d of the closure fields %v", eoDirectiveTypeKey, res.RowsAffected, eoDDClosureFieldKeys)
	}
	return eoDDDeclareFieldChanges(tx, eoDirectiveTypeKey, "close", eoDDClosureFieldKeys...)
}

const eoDDCompletionEvidenceKey = "completion_evidence"

func eoDDClosureEvidence(tx *gorm.DB) error {
	dir, err := eoDDTypeByKey(tx, eoDirectiveTypeKey)
	if err != nil {
		return err
	}
	closed, err := eoDDStateIDs(tx, eoDirectiveTypeKey, "closed")
	if err != nil {
		return err
	}
	res := tx.Model(&models.EOFieldDef{}).
		Where("record_type_id = ? AND key = ? AND deleted_at IS NULL", dir.ID, eoDDCompletionEvidenceKey).
		Updates(map[string]any{"required_mode": models.EORequiredAtState, "required_at_state_ids": closed})
	if res.Error != nil {
		return fmt.Errorf("require %q at closed: %w", eoDDCompletionEvidenceKey, res.Error)
	}
	if res.RowsAffected != 1 {
		return fmt.Errorf("record type %q has %d %q fields", eoDirectiveTypeKey, res.RowsAffected, eoDDCompletionEvidenceKey)
	}
	return eoDDDeclareFieldChanges(tx, eoDirectiveTypeKey, "close", eoDDCompletionEvidenceKey)
}

const (
	eoDDAssignmentManagerDefault = `{"pairs":[{"body_key":"assigned_body","manager_key":"supporting_user","default_only":true}]}`
	eoDDAssignmentBodiesDue      = `{"assignment_type_key":"` + eoAssignmentTypeKey + `","decision_type_key":"` + eoDirectiveTypeKey + `",` +
		`"body_key":"assigned_body","role_key":"role","primary_value":"primary","owner_key":"owning_body_id","due_key":"due_date"}`
	eoDDDirectivePrimaryGate = `{"assignment_type_key":"` + eoAssignmentTypeKey + `","link_type_key":"` + eoAssignmentLinkKey + `",` +
		`"body_key":"owning_body_id","assigned_body_key":"assigned_body","role_key":"role","primary_value":"primary","start_key":"start_date",` +
		`"required_for":["activate","send_for_plan"]}`
)

func eoDDAssignmentBodies(tx *gorm.DB) error {
	if err := eoDDReplaceCapabilityConfig(tx, eoAssignmentTypeKey, "body_manager", eoDDAssignmentManagerDefault); err != nil {
		return err
	}
	if err := eoDDReplaceCapabilityConfig(tx, eoAssignmentTypeKey, "assignment_bodies", eoDDAssignmentBodiesDue); err != nil {
		return err
	}
	if err := eoDDReplaceCapabilityConfig(tx, eoDirectiveTypeKey, "primary_assignment", eoDDDirectivePrimaryGate); err != nil {
		return err
	}
	asg, err := eoDDTypeByKey(tx, eoAssignmentTypeKey)
	if err != nil {
		return err
	}
	res := tx.Model(&models.EOFieldDef{}).Where("record_type_id = ? AND key = ? AND deleted_at IS NULL", asg.ID, "supporting_user").
		Updates(map[string]any{"provenance": models.EOProvenanceUser,
			"help_text":    "Defaults to the head of the assigned department. The Executive Office can change it.",
			"help_text_ar": "يساوي رئيس الجهة المكلفة افتراضياً، ويمكن للمكتب التنفيذي تغييره."})
	if res.Error != nil {
		return fmt.Errorf("make %q editable: %w", "supporting_user", res.Error)
	}
	if res.RowsAffected != 1 {
		return fmt.Errorf("record type %q has %d %q fields", eoAssignmentTypeKey, res.RowsAffected, "supporting_user")
	}
	return nil
}

const eoDDPlanRouteByKind = `{"plan_type_key":"` + eoExecutionPlanTypeKey + `",` +
	`"approved_states":["approved"],"plan_required_key":"plan_required","plan_required_values":["plan"],` +
	`"plan_transitions":["send_for_plan"],"direct_transitions":["activate"],` +
	`"approve_transitions":["approve_plan","start_execution"],"kind_key":"record_kind","plan_kinds":["decision"]}`

func eoDDPlanForDecisions(tx *gorm.DB) error {
	if err := eoDDReplaceCapabilityConfig(tx, eoDirectiveTypeKey, "plan_route", eoDDPlanRouteByKind); err != nil {
		return err
	}
	dir, err := eoDDTypeByKey(tx, eoDirectiveTypeKey)
	if err != nil {
		return err
	}
	if err := tx.Model(&models.EOFieldDef{}).Where("record_type_id = ? AND key = ? AND deleted_at IS NULL", dir.ID, "plan_required").
		Updates(map[string]any{"help_text": "Decisions only. Decides whether the planning stages apply.",
			"help_text_ar": "للقرارات فقط. يحدد ما إذا كانت مراحل التخطيط تنطبق."}).Error; err != nil {
		return fmt.Errorf("describe %q: %w", "plan_required", err)
	}
	return nil
}

func eoDDPreviousLink(tx *gorm.DB) error {
	dir, err := eoDDTypeByKey(tx, eoDirectiveTypeKey)
	if err != nil {
		return err
	}
	var n int64
	if err := tx.Model(&models.EOLinkType{}).Where("key = ?", eoPreviousLinkKey).Count(&n).Error; err != nil {
		return fmt.Errorf("check link type %q: %w", eoPreviousLinkKey, err)
	}
	if n == 0 {
		lt, err := eoLinkTypeRow(eoLinkTypeSpec{
			key: eoPreviousLinkKey, label: "Previous decision or directive",
			childTypeKey: eoDirectiveTypeKey, parentTypeKeys: []string{eoDirectiveTypeKey},
			cardinality: models.EOCardinalityOne,
		}, map[string]uuid.UUID{eoDirectiveTypeKey: dir.ID})
		if err != nil {
			return err
		}
		lt.LabelAr = "القرار أو التوجيه السابق"
		if err := tx.Create(&lt).Error; err != nil {
			return fmt.Errorf("create link type %q: %w", eoPreviousLinkKey, err)
		}
	}
	config := `{"target_type_key":"` + eoDirectiveTypeKey + `","link_type_key":"` + eoPreviousLinkKey + `"}`
	if err := tx.Model(&models.EOFieldDef{}).Where("record_type_id = ? AND key = ? AND deleted_at IS NULL", dir.ID, "previous_record").
		Updates(map[string]any{"config": datatypes.JSON(config),
			"help_text":    "Optional. The earlier decision or directive this one follows. Fixed once saved.",
			"help_text_ar": "اختياري. القرار أو التوجيه السابق الذي يتبعه هذا السجل. لا يمكن تغييره بعد الحفظ."}).Error; err != nil {
		return fmt.Errorf("link %q: %w", "previous_record", err)
	}
	return nil
}

func eoDDAssignmentAssignee(tx *gorm.DB) error {
	asg, err := eoDDTypeByKey(tx, eoAssignmentTypeKey)
	if err != nil {
		return err
	}
	pattern := "^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$"
	if err := tx.Exec(`UPDATE eo_records SET assigned_user_id = CASE
			WHEN "values"->>'assignment_owner' ~ ? THEN ("values"->>'assignment_owner')::uuid
			ELSE ("values"->>'supporting_user')::uuid END
		WHERE record_type_id = ? AND assigned_user_id IS NULL
			AND ("values"->>'assignment_owner' ~ ? OR "values"->>'supporting_user' ~ ?)`,
		pattern, asg.ID, pattern, pattern).Error; err != nil {
		return fmt.Errorf("fill the assigned user of %q records: %w", eoAssignmentTypeKey, err)
	}
	return nil
}

func eoDDAdminView(tx *gorm.DB) error {
	var role models.Role
	if err := tx.Where("code = ?", eoAdminRoleCode).Limit(1).Find(&role).Error; err != nil {
		return fmt.Errorf("read role %q: %w", eoAdminRoleCode, err)
	}
	if role.ID == uuid.Nil {
		log.Printf("EO DIR/DRF seed: role %q not found; its view grants were skipped", eoAdminRoleCode)
		return nil
	}
	var perms []models.Permission
	if err := tx.Where("code LIKE ? OR code IN ?", "eo:%:view",
		[]string{"eo:records:view_all_bodies", "eo:records:view_all_classifications"}).Find(&perms).Error; err != nil {
		return fmt.Errorf("read view permissions for %q: %w", eoAdminRoleCode, err)
	}
	if len(perms) == 0 {
		return nil
	}
	if err := tx.Model(&role).Association("Permissions").Append(perms); err != nil {
		return fmt.Errorf("grant view permissions to %q: %w", eoAdminRoleCode, err)
	}
	return nil
}

var eoDDTaskVerifySteps = []struct {
	spec      eoTransitionSpec
	from, to  string
	nameAr    string
	eoOnly    bool
	rejection bool
	fields    []string
}{
	{eoTransitionSpec{code: "complete", name: "Mark completed",
		why: "The task owner reports the work done and sends the task to the Executive Office for verification."},
		"in_progress", "completed", "تحديد كمكتمل", false, false, []string{"completion_rate"}},
	{eoTransitionSpec{code: "verify_and_close", name: "Verify and close", requireComment: true,
		why: "The Executive Office verifies the completed task and closes it."},
		"completed", "closed", "التحقق والإغلاق", true, false, []string{"evidence", "verified_by"}},
	{eoTransitionSpec{code: "reject", name: "Reject and reopen", requireComment: true,
		why: "The Executive Office does not accept the completed task and returns it to its owner, saying why."},
		"completed", "in_progress", "رفض وإعادة فتح", true, true, nil},
}

func eoDDTaskVerification(tx *gorm.DB) error {
	var wf models.Workflow
	if err := tx.Where("code = ?", eoWorkflowCode(eoTaskTypeKey)).Limit(1).Find(&wf).Error; err != nil {
		return fmt.Errorf("read workflow of %q: %w", eoTaskTypeKey, err)
	}
	if wf.ID == uuid.Nil {
		return fmt.Errorf("record type %q has no workflow", eoTaskTypeKey)
	}
	completed, err := eoSeedPilotState(tx, wf.ID, eoStateSpec{code: "completed", name: "Completed", stateType: eoStateNormal,
		why: "The owner has marked the task done; it waits for the Executive Office to verify it."}, 3, nil)
	if err != nil {
		return err
	}
	if err := tx.Model(&models.WorkflowState{}).Where("id = ?", completed).Update("name_ar", "مكتمل").Error; err != nil {
		return fmt.Errorf("name state %q of %q: %w", "completed", eoTaskTypeKey, err)
	}
	roles, err := eoPilotTransitionRoles(tx)
	if err != nil {
		return err
	}
	for n, step := range eoDDTaskVerifySteps {
		ids := make([]uuid.UUID, 2)
		for i, code := range []string{step.from, step.to} {
			var st models.WorkflowState
			if err := tx.Where("workflow_id = ? AND code = ?", wf.ID, code).Limit(1).Find(&st).Error; err != nil {
				return fmt.Errorf("read state %q of %q: %w", code, eoTaskTypeKey, err)
			}
			if st.ID == uuid.Nil {
				return fmt.Errorf("workflow of %q has no state %q", eoTaskTypeKey, code)
			}
			ids[i] = st.ID
		}
		var allowed []models.Role
		if step.eoOnly {
			allowed = roles
		}
		if err := eoSeedPilotTransition(tx, wf.ID, step.spec, ids[0], ids[1], 50+n, allowed); err != nil {
			return err
		}
		if err := tx.Model(&models.WorkflowTransition{}).
			Where("workflow_id = ? AND code = ? AND from_state_id = ?", wf.ID, step.spec.code, ids[0]).
			Updates(map[string]any{"name_ar": step.nameAr, "is_rejection": step.rejection}).Error; err != nil {
			return fmt.Errorf("name transition %q: %w", step.spec.code, err)
		}
		if len(step.fields) > 0 {
			if err := eoDDDeclareFieldChanges(tx, eoTaskTypeKey, step.spec.code, step.fields...); err != nil {
				return err
			}
		}
	}
	return nil
}

func eoDDDirectiveVerifyClose(tx *gorm.DB) error {
	var wf models.Workflow
	if err := tx.Where("code = ?", eoWorkflowCode(eoDirectiveTypeKey)).Limit(1).Find(&wf).Error; err != nil {
		return fmt.Errorf("read workflow of %q: %w", eoDirectiveTypeKey, err)
	}
	if wf.ID == uuid.Nil {
		return fmt.Errorf("record type %q has no workflow", eoDirectiveTypeKey)
	}
	why := "AC-14: the Executive Office verifies that every mandatory requirement is met and closes the record. It is refused while an assignment, task or obstacle is still open or a closure field is empty."
	if err := tx.Model(&models.WorkflowTransition{}).Where("workflow_id = ? AND code = ?", wf.ID, "close").
		Updates(map[string]any{"name": "Verify and close", "name_ar": "التحقق والإغلاق", "description": why, "description_ar": why}).Error; err != nil {
		return fmt.Errorf("rename transition %q of %q: %w", "close", eoDirectiveTypeKey, err)
	}
	return nil
}

var eoDDAssignedUserField = eoDDField{key: "assigned_user_id", label: "Assigned User", labelAr: "المستخدم المكلّف",
	kind: models.EOKindUser, provenance: models.EOProvenanceUser, required: models.EORequiredNever,
	help:   "The person in the assigned body who carries out this assignment. Defaults to the head of the body.",
	helpAr: "الشخص في الجهة المكلفة الذي ينفذ هذا التكليف. يساوي رئيس الجهة افتراضياً."}

const eoDDAssignmentMembers = `{"pairs":[{"body_key":"assigned_body","user_keys":["assignment_owner","assigned_user_id"]}]}`

func eoDDAssignmentAssignedUser(tx *gorm.DB) error {
	_, baseFields, err := eoPilotBase(tx)
	if err != nil {
		return err
	}
	asg, err := eoDDTypeByKey(tx, eoAssignmentTypeKey)
	if err != nil {
		return err
	}
	if err := eoDDApplyFields(tx, asg.ID, []eoDDField{eoDDAssignedUserField}, nil, baseFields); err != nil {
		return fmt.Errorf("record type %q: %w", eoAssignmentTypeKey, err)
	}
	var supporting models.EOFieldDef
	if err := tx.Where("record_type_id = ? AND key = ? AND deleted_at IS NULL", asg.ID, "supporting_user").Limit(1).Find(&supporting).Error; err != nil {
		return fmt.Errorf("read %s.%s: %w", eoAssignmentTypeKey, "supporting_user", err)
	}
	if supporting.ID != uuid.Nil {
		if err := tx.Model(&models.EOFieldDef{}).Where("record_type_id = ? AND key = ?", asg.ID, "assigned_user_id").
			Update("sort_order", supporting.SortOrder).Error; err != nil {
			return fmt.Errorf("place %s.%s: %w", eoAssignmentTypeKey, "assigned_user_id", err)
		}
	}
	_, _, err = eoAddCapability(tx, eoAssignmentTypeKey, "body_members", eoDDAssignmentMembers)
	return err
}

const eoDDLateEverywhere = `{"reason_key":"delay_reason","action_key":"corrective_action","all_transitions":true}`

func eoDDLateReasonEveryType(tx *gorm.DB) error {
	_, baseFields, err := eoPilotBase(tx)
	if err != nil {
		return err
	}
	var types []models.EORecordType
	if err := tx.Where("is_abstract = ? AND key NOT IN ?", false, eoDDRetiredDraftingTypes).Order("key").Find(&types).Error; err != nil {
		return fmt.Errorf("read record types: %w", err)
	}
	for _, ty := range types {
		var n int64
		if err := tx.Model(&models.EOFieldDef{}).Where("record_type_id = ? AND key = ? AND deleted_at IS NULL", ty.ID, "corrective_action").
			Count(&n).Error; err != nil {
			return fmt.Errorf("check %s.%s: %w", ty.Key, "corrective_action", err)
		}
		if n == 0 {
			if err := eoDDApplyFields(tx, ty.ID, []eoDDField{eoDDCorrectiveActionField}, nil, baseFields); err != nil {
				return fmt.Errorf("record type %q: %w", ty.Key, err)
			}
			if err := tx.Model(&models.EOFieldDef{}).Where("record_type_id = ? AND key = ?", ty.ID, "corrective_action").
				Update("sort_order", 291).Error; err != nil {
				return fmt.Errorf("place corrective_action on %q: %w", ty.Key, err)
			}
		}
		_, added, err := eoAddCapability(tx, ty.Key, "late_reason", eoDDLateEverywhere)
		if err != nil {
			return err
		}
		if added {
			continue
		}
		for _, l := range eoDDLateReasons {
			if l.typeKey != ty.Key {
				continue
			}
			merged := strings.TrimSuffix(strings.TrimSpace(l.config), "}") + `,"all_transitions":true}`
			if err := eoDDReplaceCapabilityConfig(tx, ty.Key, "late_reason", merged); err != nil {
				return err
			}
		}
	}
	return nil
}

const eoDDAssignmentMembersSRS = `{"pairs":[{"body_key":"assigned_body","user_keys":["supporting_user","assignment_owner"]}]}`

func eoDDRemoveCapability(tx *gorm.DB, ty models.EORecordType, capKey string) error {
	if len(ty.Capabilities) == 0 {
		return nil
	}
	var caps []map[string]json.RawMessage
	if err := json.Unmarshal(ty.Capabilities, &caps); err != nil {
		return fmt.Errorf("%s capabilities do not decode: %w", ty.Key, err)
	}
	kept := make([]map[string]json.RawMessage, 0, len(caps))
	for _, c := range caps {
		var key string
		if err := json.Unmarshal(c["key"], &key); err == nil && key == capKey {
			continue
		}
		kept = append(kept, c)
	}
	if len(kept) == len(caps) {
		return nil
	}
	blob, err := json.Marshal(kept)
	if err != nil {
		return fmt.Errorf("encode %s capabilities: %w", ty.Key, err)
	}
	return tx.Model(&models.EORecordType{}).Where("id = ?", ty.ID).Update("capabilities", datatypes.JSON(blob)).Error
}

func eoDDSyncSRSv04(tx *gorm.DB) error {
	var types []models.EORecordType
	if err := tx.Where("is_abstract = ?", false).Find(&types).Error; err != nil {
		return fmt.Errorf("read record types: %w", err)
	}
	var workflows []uuid.UUID
	for _, ty := range types {
		if err := eoDDRemoveCapability(tx, ty, "late_reason"); err != nil {
			return err
		}
		if ty.Key == eoObstacleTypeKey {
			continue
		}
		if err := tx.Where("record_type_id = ? AND key = ?", ty.ID, "corrective_action").Delete(&models.EOFieldDef{}).Error; err != nil {
			return fmt.Errorf("retire %s.%s: %w", ty.Key, "corrective_action", err)
		}
		if ty.WorkflowID != nil {
			workflows = append(workflows, *ty.WorkflowID)
		}
	}
	if len(workflows) > 0 {
		if err := tx.Where("field_name IN ? AND transition_id IN (SELECT id FROM workflow_transitions WHERE workflow_id IN ?)",
			[]string{"delay_reason", "corrective_action"}, workflows).Delete(&models.TransitionFieldChange{}).Error; err != nil {
			return fmt.Errorf("drop the delay fields from the steps: %w", err)
		}
	}

	var wf models.Workflow
	if err := tx.Where("code = ?", eoWorkflowCode(eoTaskTypeKey)).Limit(1).Find(&wf).Error; err != nil {
		return fmt.Errorf("read workflow of %q: %w", eoTaskTypeKey, err)
	}
	if wf.ID != uuid.Nil {
		var completed, inProgress models.WorkflowState
		if err := tx.Where("workflow_id = ? AND code = ?", wf.ID, "completed").Limit(1).Find(&completed).Error; err != nil {
			return fmt.Errorf("read state %q of %q: %w", "completed", eoTaskTypeKey, err)
		}
		if err := tx.Where("workflow_id = ? AND code = ?", wf.ID, "in_progress").Limit(1).Find(&inProgress).Error; err != nil {
			return fmt.Errorf("read state %q of %q: %w", "in_progress", eoTaskTypeKey, err)
		}
		if completed.ID != uuid.Nil && inProgress.ID != uuid.Nil {
			if err := tx.Model(&models.EORecord{}).Where("state_id = ?", completed.ID).
				Updates(map[string]any{"state_id": inProgress.ID, "closed_at": nil}).Error; err != nil {
				return fmt.Errorf("move completed tasks back to in progress: %w", err)
			}
			if err := tx.Where("workflow_id = ? AND (code IN ? OR from_state_id = ? OR to_state_id = ?)",
				wf.ID, []string{"complete", "reject"}, completed.ID, completed.ID).Delete(&models.WorkflowTransition{}).Error; err != nil {
				return fmt.Errorf("retire the task verification steps: %w", err)
			}
			if err := tx.Delete(&models.WorkflowState{}, "id = ?", completed.ID).Error; err != nil {
				return fmt.Errorf("retire state %q of %q: %w", "completed", eoTaskTypeKey, err)
			}
		}
	}

	asg, err := eoDDTypeByKey(tx, eoAssignmentTypeKey)
	if err != nil {
		return err
	}
	if err := tx.Where("record_type_id = ? AND key = ?", asg.ID, "assigned_user_id").Delete(&models.EOFieldDef{}).Error; err != nil {
		return fmt.Errorf("retire %s.%s: %w", eoAssignmentTypeKey, "assigned_user_id", err)
	}
	if err := tx.Model(&models.EOFieldDef{}).Where("record_type_id = ? AND key = ?", asg.ID, "supporting_user").
		Updates(map[string]any{"label": "Owner", "label_ar": "المالك",
			"help_text":    "The head of the assigned body, filled in automatically. It can be changed to another person of the body.",
			"help_text_ar": "رئيس الجهة المكلفة، يعبأ تلقائياً. يمكن تغييره إلى شخص آخر من الجهة."}).Error; err != nil {
		return fmt.Errorf("relabel %s.%s: %w", eoAssignmentTypeKey, "supporting_user", err)
	}
	if err := eoDDReplaceCapabilityConfig(tx, eoAssignmentTypeKey, "body_members", eoDDAssignmentMembersSRS); err != nil {
		return err
	}

	dir, err := eoDDTypeByKey(tx, eoDirectiveTypeKey)
	if err != nil {
		return err
	}
	return tx.Model(&models.EOFieldDef{}).Where("record_type_id = ? AND key = ?", dir.ID, "assigned_user_id").
		Updates(map[string]any{"required_mode": models.EORequiredNever,
			"help_text":    "The person the work is delegated to. Set at execution; it can be left empty when registering.",
			"help_text_ar": "الشخص المفوض بالعمل. يحدد عند التنفيذ ويمكن تركه فارغاً عند التسجيل."}).Error
}

func eoDDReceiptForm(tx *gorm.DB) error {
	if err := eoDDDeclareFieldChanges(tx, eoAssignmentTypeKey, "confirm_receipt", "receipt_notes"); err != nil {
		return err
	}
	var wf models.Workflow
	if err := tx.Where("code = ?", eoWorkflowCode(eoAssignmentTypeKey)).Limit(1).Find(&wf).Error; err != nil {
		return fmt.Errorf("read workflow of %q: %w", eoAssignmentTypeKey, err)
	}
	if wf.ID == uuid.Nil {
		return fmt.Errorf("record type %q has no workflow", eoAssignmentTypeKey)
	}
	var ids []uuid.UUID
	if err := tx.Model(&models.WorkflowTransition{}).Where("workflow_id = ? AND code = ?", wf.ID, "confirm_receipt").
		Pluck("id", &ids).Error; err != nil {
		return fmt.Errorf("read transition %q: %w", "confirm_receipt", err)
	}
	if len(ids) == 0 {
		return fmt.Errorf("workflow of %q has no transition %q", eoAssignmentTypeKey, "confirm_receipt")
	}
	order := map[string]int{"assignment_owner": 1, "receipt_notes": 2, "receipt_date": 3}
	for key, pos := range order {
		if err := tx.Model(&models.TransitionFieldChange{}).Where("transition_id IN ? AND field_name = ?", ids, key).
			Updates(map[string]any{"is_required": key == "assignment_owner", "sort_order": pos}).Error; err != nil {
			return fmt.Errorf("set field change %q on %q: %w", key, "confirm_receipt", err)
		}
	}
	asg, err := eoDDTypeByKey(tx, eoAssignmentTypeKey)
	if err != nil {
		return err
	}
	if err := tx.Model(&models.EOFieldDef{}).Where("record_type_id = ? AND key = ?", asg.ID, "receipt_date").
		Updates(map[string]any{"help_text": "Set to today when receipt is confirmed.", "help_text_ar": "يُسجل تاريخ اليوم عند تأكيد الاستلام."}).Error; err != nil {
		return fmt.Errorf("describe %q: %w", "receipt_date", err)
	}
	return nil
}

var eoDDCorrectiveActionField = eoDDField{key: "corrective_action", label: "Corrective Action", labelAr: "الإجراء التصحيحي",
	kind: models.EOKindLongText, provenance: models.EOProvenanceUser, required: models.EORequiredNever,
	help:   "Asked once the item is past its due date: what will be done to finish it.",
	helpAr: "يطلب بعد تجاوز تاريخ الاستحقاق: ما الذي سيتم لإنجاز العمل."}

var eoDDReasonedChanges = []struct {
	typeKey, config string
}{
	{eoDirectiveTypeKey, `{"reason_key":"change_reason","date_keys":["due_date"],"owner_keys":["assigned_user_id","owning_body_id"],"scope_keys":["description"]}`},
	{eoAssignmentTypeKey, `{"reason_key":"change_reason","date_keys":["start_date","due_date"],"owner_keys":["assignment_owner","assigned_body"],"scope_keys":["scope"]}`},
	{eoTaskTypeKey, `{"reason_key":"change_reason","date_keys":["due_date"],"owner_keys":["owner","responsible_party"],"scope_keys":["task_text"]}`},
	{eoExecutionPlanTypeKey, `{"reason_key":"change_reason","date_keys":["plan_start","plan_submission_date"],"owner_keys":["plan_owner"],"scope_keys":["plan_summary","key_deliverables","targets"]}`},
}

var eoDDLateReasons = []struct {
	typeKey, config string
	transitions     []string
}{
	{eoDirectiveTypeKey, `{"reason_key":"delay_reason","action_key":"corrective_action","transitions":["request_closure","rework"]}`,
		[]string{"request_closure", "rework"}},
	{eoAssignmentTypeKey, `{"reason_key":"delay_reason","action_key":"corrective_action","transitions":["confirm_receipt","activate","complete"]}`,
		[]string{"confirm_receipt", "activate", "complete"}},
}

func eoDDReasons(tx *gorm.DB) error {
	_, baseFields, err := eoPilotBase(tx)
	if err != nil {
		return err
	}
	for i, l := range eoDDLateReasons {
		t, err := eoDDTypeByKey(tx, l.typeKey)
		if err != nil {
			return err
		}
		if err := eoDDApplyFields(tx, t.ID, []eoDDField{eoDDCorrectiveActionField}, nil, baseFields); err != nil {
			return fmt.Errorf("record type %q: %w", l.typeKey, err)
		}
		if err := tx.Model(&models.EOFieldDef{}).Where("record_type_id = ? AND key = ?", t.ID, "corrective_action").
			Update("sort_order", 290+i).Error; err != nil {
			return fmt.Errorf("place corrective_action on %q: %w", l.typeKey, err)
		}
		if _, _, err := eoAddCapability(tx, l.typeKey, "late_reason", l.config); err != nil {
			return err
		}
		for _, code := range l.transitions {
			if err := eoDDDeclareFieldChanges(tx, l.typeKey, code, "delay_reason", "corrective_action"); err != nil {
				return err
			}
		}
	}
	for _, r := range eoDDReasonedChanges {
		if _, _, err := eoAddCapability(tx, r.typeKey, "reasoned_changes", r.config); err != nil {
			return err
		}
	}
	var wf models.Workflow
	if err := tx.Where("code = ?", eoWorkflowCode(eoTaskTypeKey)).Limit(1).Find(&wf).Error; err != nil {
		return fmt.Errorf("read workflow of %q: %w", eoTaskTypeKey, err)
	}
	if wf.ID == uuid.Nil {
		return fmt.Errorf("record type %q has no workflow", eoTaskTypeKey)
	}
	var starts []models.WorkflowTransition
	if err := tx.Where("workflow_id = ? AND code = ?", wf.ID, "start").Find(&starts).Error; err != nil {
		return fmt.Errorf("read the start transition of %q: %w", eoTaskTypeKey, err)
	}
	if len(starts) == 0 {
		return fmt.Errorf("workflow of %q has no start transition", eoTaskTypeKey)
	}
	for i := range starts {
		if err := tx.Model(&starts[i]).Association("AllowedRoles").Clear(); err != nil {
			return fmt.Errorf("open the start of %q to its owner: %w", eoTaskTypeKey, err)
		}
	}
	return nil
}

const eoNonCoopTransition = "report_non_cooperation"

var eoDDNonCoopFields = []eoDDField{
	{key: "noncoop_request", label: "Unanswered support request", labelAr: "طلب الدعم الذي لم يُستجب له",
		kind: models.EOKindLink, provenance: models.EOProvenanceUser, required: models.EORequiredNever,
		config: `{"target_type_key":"` + eoSupportRequestTypeKey + `"}`,
		help:   "The written support request the assistant did not answer. Chosen when reporting non-cooperation.",
		helpAr: "طلب الدعم المكتوب الذي لم يستجب له المساعد. يُختار عند الإبلاغ عن عدم التعاون."},
	{key: "noncoop_contact", label: "Recorded contact", labelAr: "التواصل المسجل",
		kind: models.EOKindLongText, provenance: models.EOProvenanceAuto, required: models.EORequiredNever,
		help:   "The last contact with the assistant recorded in this task for that request. Filled in by the system.",
		helpAr: "آخر تواصل مع المساعد مسجل في هذه المهمة لذلك الطلب. يملؤه النظام."},
}

const eoNonCoopConfig = `{"transitions":["` + eoNonCoopTransition + `"],"request_key":"noncoop_request","contact_key":"noncoop_contact",` +
	`"request_type_key":"` + eoSupportRequestTypeKey + `","approved_states":["sent","closed"],"owner_key":"owner"}`

func eoDDNonCooperation(tx *gorm.DB) error {
	_, baseFields, err := eoPilotBase(tx)
	if err != nil {
		return err
	}
	task, err := eoDDTypeByKey(tx, eoTaskTypeKey)
	if err != nil {
		return err
	}
	if err := eoDDApplyFields(tx, task.ID, eoDDNonCoopFields, nil, baseFields); err != nil {
		return fmt.Errorf("record type %q: %w", eoTaskTypeKey, err)
	}
	var wf models.Workflow
	if err := tx.Where("code = ?", eoWorkflowCode(eoTaskTypeKey)).Limit(1).Find(&wf).Error; err != nil {
		return fmt.Errorf("read workflow of %q: %w", eoTaskTypeKey, err)
	}
	if wf.ID == uuid.Nil {
		return fmt.Errorf("record type %q has no workflow", eoTaskTypeKey)
	}
	spec := eoTransitionSpec{code: eoNonCoopTransition, name: "Report non-cooperation", requireComment: true,
		why: "AC-19: the task owner reports, inside the task, an assistant who did not give the support asked for in writing, with the documents that show it."}
	for i, code := range []string{"open", "in_progress"} {
		var st models.WorkflowState
		if err := tx.Where("workflow_id = ? AND code = ?", wf.ID, code).Limit(1).Find(&st).Error; err != nil {
			return fmt.Errorf("read state %q of %q: %w", code, eoTaskTypeKey, err)
		}
		if st.ID == uuid.Nil {
			return fmt.Errorf("workflow of %q has no state %q", eoTaskTypeKey, code)
		}
		if err := eoSeedPilotTransition(tx, wf.ID, spec, st.ID, st.ID, 20+i, nil); err != nil {
			return err
		}
	}
	var transitions []models.WorkflowTransition
	if err := tx.Where("workflow_id = ? AND code = ?", wf.ID, eoNonCoopTransition).Find(&transitions).Error; err != nil {
		return fmt.Errorf("read transition %q: %w", eoNonCoopTransition, err)
	}
	mandatory, multiple := true, true
	for _, tr := range transitions {
		if err := tx.Model(&models.WorkflowTransition{}).Where("id = ?", tr.ID).
			Update("name_ar", "الإبلاغ عن عدم التعاون").Error; err != nil {
			return fmt.Errorf("name transition %q: %w", eoNonCoopTransition, err)
		}
		var n int64
		if err := tx.Model(&models.TransitionRequirement{}).
			Where("transition_id = ? AND requirement_type = ?", tr.ID, "attachment").Count(&n).Error; err != nil {
			return fmt.Errorf("check the attachment requirement of %q: %w", eoNonCoopTransition, err)
		}
		if n == 0 {
			if err := tx.Create(&models.TransitionRequirement{
				ID: uuid.New(), TransitionID: tr.ID, RequirementType: "attachment",
				IsMandatory: &mandatory, IsMultiple: &multiple,
				ErrorMessage: "Attach the documents that show the support was asked for and not given.",
			}).Error; err != nil {
				return fmt.Errorf("create the attachment requirement of %q: %w", eoNonCoopTransition, err)
			}
		}
	}
	if err := eoDDDeclareFieldChanges(tx, eoTaskTypeKey, eoNonCoopTransition, "noncoop_request"); err != nil {
		return err
	}
	if err := tx.Model(&models.TransitionFieldChange{}).
		Where("field_name = ? AND transition_id IN (SELECT id FROM workflow_transitions WHERE workflow_id = ? AND code = ?)", "noncoop_request", wf.ID, eoNonCoopTransition).
		Update("is_required", true).Error; err != nil {
		return fmt.Errorf("require %q on %q: %w", "noncoop_request", eoNonCoopTransition, err)
	}
	if _, _, err := eoAddCapability(tx, eoTaskTypeKey, "non_cooperation", eoNonCoopConfig); err != nil {
		return err
	}
	return nil
}

const eoNonCoopOutcomeOptions = `{"options":[` +
	`{"value":"resolved","label":"Resolved","label_ar":"تم الحل"},` +
	`{"value":"not_resolved","label":"Not resolved","label_ar":"لم يتم الحل"}]}`

const eoNonCoopStatusOptions = `{"options":[` +
	`{"value":"reported","label":"Reported","label_ar":"تم الإبلاغ"},` +
	`{"value":"summoned","label":"Parties summoned","label_ar":"تم استدعاء الطرفين"},` +
	`{"value":"resolved","label":"Resolved","label_ar":"تم الحل"},` +
	`{"value":"not_resolved","label":"Not resolved","label_ar":"لم يتم الحل"},` +
	`{"value":"escalated","label":"Escalated","label_ar":"تم التصعيد"}]}`

var eoDDMeetingFields = []eoDDField{
	{key: "noncoop_status", label: "Non-cooperation status", labelAr: "حالة بلاغ عدم التعاون",
		kind: models.EOKindDropdown, provenance: models.EOProvenanceAuto, required: models.EORequiredNever, config: eoNonCoopStatusOptions,
		help: "Where the non-cooperation report stands. Filled in by the system.", helpAr: "مرحلة بلاغ عدم التعاون. يملؤه النظام."},
	{key: "meeting_date", label: "Meeting date", labelAr: "تاريخ الاجتماع",
		kind: models.EOKindDate, provenance: models.EOProvenanceUser, required: models.EORequiredNever,
		help: "The date of the Executive Office's meeting with both parties.", helpAr: "تاريخ اجتماع المكتب التنفيذي مع الطرفين."},
	{key: "meeting_summoned", label: "Summoned", labelAr: "المستدعون",
		kind: models.EOKindMultiUser, provenance: models.EOProvenanceUser, required: models.EORequiredNever,
		help: "The people summoned to the meeting: at least the task owner and the assistant.", helpAr: "الأشخاص المستدعون إلى الاجتماع: مالك المهمة والمساعد على الأقل."},
	{key: "meeting_attended", label: "Attended", labelAr: "الحاضرون",
		kind: models.EOKindMultiUser, provenance: models.EOProvenanceUser, required: models.EORequiredNever,
		help: "The summoned people who attended the meeting.", helpAr: "المستدعون الذين حضروا الاجتماع."},
	{key: "meeting_outcome", label: "Meeting outcome", labelAr: "نتيجة الاجتماع",
		kind: models.EOKindDropdown, provenance: models.EOProvenanceUser, required: models.EORequiredNever, config: eoNonCoopOutcomeOptions,
		help: "Whether the meeting resolved the dispute.", helpAr: "هل حسم الاجتماع الخلاف."},
}

const eoNonCoopMeetingConfig = `{"status_key":"noncoop_status","request_key":"noncoop_request","assistant_key":"assistant","owner_key":"owner",` +
	`"date_key":"meeting_date","summoned_key":"meeting_summoned","attended_key":"meeting_attended","outcome_key":"meeting_outcome",` +
	`"report_transitions":["` + eoNonCoopTransition + `"],"summon_transitions":["summon_parties"],` +
	`"outcome_transitions":["record_meeting_outcome"],"escalate_transitions":["escalate_non_cooperation"]}`

var eoDDMeetingSteps = []struct {
	spec     eoTransitionSpec
	nameAr   string
	required []string
	optional []string
}{
	{eoTransitionSpec{code: "summon_parties", name: "Summon both parties",
		why: "AC-20.1: on a non-cooperation report the Executive Office summons the task owner and the assistant to a meeting held outside the platform."},
		"استدعاء الطرفين", []string{"meeting_date", "meeting_summoned"}, nil},
	{eoTransitionSpec{code: "record_meeting_outcome", name: "Record meeting outcome", requireComment: true,
		why: "AC-20.2, AC-20.4: the Executive Office records who attended and whether the dispute was resolved."},
		"تسجيل نتيجة الاجتماع", []string{"meeting_attended", "meeting_outcome"}, []string{"meeting_date"}},
	{eoTransitionSpec{code: "escalate_non_cooperation", name: "Escalate non-cooperation", requireComment: true,
		why: "AC-20.3: when the meeting did not resolve the dispute, the escalation step opens."},
		"تصعيد عدم التعاون", nil, nil},
}

func eoDDNonCoopMeeting(tx *gorm.DB) error {
	_, baseFields, err := eoPilotBase(tx)
	if err != nil {
		return err
	}
	task, err := eoDDTypeByKey(tx, eoTaskTypeKey)
	if err != nil {
		return err
	}
	if err := eoDDApplyFields(tx, task.ID, eoDDMeetingFields, nil, baseFields); err != nil {
		return fmt.Errorf("record type %q: %w", eoTaskTypeKey, err)
	}
	var wf models.Workflow
	if err := tx.Where("code = ?", eoWorkflowCode(eoTaskTypeKey)).Limit(1).Find(&wf).Error; err != nil {
		return fmt.Errorf("read workflow of %q: %w", eoTaskTypeKey, err)
	}
	if wf.ID == uuid.Nil {
		return fmt.Errorf("record type %q has no workflow", eoTaskTypeKey)
	}
	roles, err := eoPilotTransitionRoles(tx)
	if err != nil {
		return err
	}
	for n, step := range eoDDMeetingSteps {
		for i, code := range []string{"open", "in_progress"} {
			var st models.WorkflowState
			if err := tx.Where("workflow_id = ? AND code = ?", wf.ID, code).Limit(1).Find(&st).Error; err != nil {
				return fmt.Errorf("read state %q of %q: %w", code, eoTaskTypeKey, err)
			}
			if st.ID == uuid.Nil {
				return fmt.Errorf("workflow of %q has no state %q", eoTaskTypeKey, code)
			}
			if err := eoSeedPilotTransition(tx, wf.ID, step.spec, st.ID, st.ID, 30+2*n+i, roles); err != nil {
				return err
			}
		}
		if err := tx.Model(&models.WorkflowTransition{}).Where("workflow_id = ? AND code = ?", wf.ID, step.spec.code).
			Update("name_ar", step.nameAr).Error; err != nil {
			return fmt.Errorf("name transition %q: %w", step.spec.code, err)
		}
		keys := append(append([]string{}, step.required...), step.optional...)
		if len(keys) > 0 {
			if err := eoDDDeclareFieldChanges(tx, eoTaskTypeKey, step.spec.code, keys...); err != nil {
				return err
			}
		}
		if len(step.required) > 0 {
			if err := tx.Model(&models.TransitionFieldChange{}).
				Where("field_name IN ? AND transition_id IN (SELECT id FROM workflow_transitions WHERE workflow_id = ? AND code = ?)", step.required, wf.ID, step.spec.code).
				Update("is_required", true).Error; err != nil {
				return fmt.Errorf("require the fields of %q: %w", step.spec.code, err)
			}
		}
	}
	var summons []models.WorkflowTransition
	if err := tx.Where("workflow_id = ? AND code = ?", wf.ID, "summon_parties").Find(&summons).Error; err != nil {
		return fmt.Errorf("read transition %q: %w", "summon_parties", err)
	}
	cfg, _ := json.Marshal(map[string]any{
		"recipients": []string{"field:meeting_summoned"},
		"title":      "Executive Office meeting on {{reference}}",
		"message":    "The Executive Office summons you to a meeting on {{meeting_date}} about the non-cooperation report on task {{reference}}.",
	})
	for _, tr := range summons {
		var n int64
		if err := tx.Model(&models.TransitionAction{}).Where("transition_id = ? AND action_type = ?", tr.ID, "notification").Count(&n).Error; err != nil {
			return fmt.Errorf("check the summons notice on %q: %w", tr.Code, err)
		}
		if n > 0 {
			continue
		}
		if err := tx.Create(&models.TransitionAction{
			ID: uuid.New(), TransitionID: tr.ID, ActionType: "notification",
			Name: "Summons notice", Description: "Tells everyone summoned the meeting date.",
			Config: string(cfg), IsActive: true, ExecutionOrder: 10,
		}).Error; err != nil {
			return fmt.Errorf("create the summons notice on %q: %w", tr.Code, err)
		}
	}
	if _, _, err := eoAddCapability(tx, eoTaskTypeKey, "noncoop_meeting", eoNonCoopMeetingConfig); err != nil {
		return err
	}
	return nil
}

const eoNonCoopStatusOptionsHE = `{"options":[` +
	`{"value":"reported","label":"Reported","label_ar":"تم الإبلاغ"},` +
	`{"value":"summoned","label":"Parties summoned","label_ar":"تم استدعاء الطرفين"},` +
	`{"value":"resolved","label":"Resolved","label_ar":"تم الحل"},` +
	`{"value":"not_resolved","label":"Not resolved","label_ar":"لم يتم الحل"},` +
	`{"value":"escalated","label":"Raised to H.E.","label_ar":"مرفوع إلى سعادة الأمين العام"},` +
	`{"value":"he_directed","label":"H.E. direction recorded","label_ar":"تم تسجيل توجيه سعادة الأمين العام"}]}`

var eoDDRaiseHEFields = []eoDDField{
	{key: "he_statement", label: "Statement to H.E.", labelAr: "البيان المرفوع إلى سعادة الأمين العام",
		kind: models.EOKindLongText, provenance: models.EOProvenanceUser, required: models.EORequiredNever,
		help: "States that the task owner is not receiving the support needed.", helpAr: "يبين أن مالك المهمة لا يتلقى الدعم اللازم."},
	{key: "eo_opinion", label: "Executive Office opinion", labelAr: "رأي المكتب التنفيذي",
		kind: models.EOKindLongText, provenance: models.EOProvenanceUser, required: models.EORequiredNever,
		help: "The Executive Office's opinion on the dispute.", helpAr: "رأي المكتب التنفيذي في الخلاف."},
	{key: "he_direction", label: "H.E. direction", labelAr: "توجيه سعادة الأمين العام",
		kind: models.EOKindLongText, provenance: models.EOProvenanceUser, required: models.EORequiredNever,
		help: "H.E.'s direction, recorded by the Executive Office on his behalf.", helpAr: "توجيه سعادة الأمين العام، يسجله المكتب التنفيذي نيابة عنه."},
	{key: "he_direction_date", label: "Direction date", labelAr: "تاريخ التوجيه",
		kind: models.EOKindDate, provenance: models.EOProvenanceUser, required: models.EORequiredNever,
		help: "The date H.E. gave the direction.", helpAr: "تاريخ صدور توجيه سعادة الأمين العام."},
	{key: "he_direction_recorded_by", label: "Direction recorded by", labelAr: "سجّل التوجيه",
		kind: models.EOKindUser, provenance: models.EOProvenanceAuto, required: models.EORequiredNever,
		help: "The Executive Office member who recorded the direction. Filled in by the system.", helpAr: "عضو المكتب التنفيذي الذي سجّل التوجيه. يملؤه النظام."},
	{key: "he_direction_recorded_at", label: "Direction recorded at", labelAr: "وقت تسجيل التوجيه",
		kind: models.EOKindDateTime, provenance: models.EOProvenanceAuto, required: models.EORequiredNever,
		help: "When the direction was recorded. Filled in by the system.", helpAr: "وقت تسجيل التوجيه. يملؤه النظام."},
}

const eoNonCoopMeetingConfigHE = `{"status_key":"noncoop_status","request_key":"noncoop_request","assistant_key":"assistant","owner_key":"owner",` +
	`"date_key":"meeting_date","summoned_key":"meeting_summoned","attended_key":"meeting_attended","outcome_key":"meeting_outcome",` +
	`"report_transitions":["` + eoNonCoopTransition + `"],"summon_transitions":["summon_parties"],` +
	`"outcome_transitions":["record_meeting_outcome"],"escalate_transitions":["escalate_non_cooperation"],` +
	`"statement_key":"he_statement","opinion_key":"eo_opinion","direction_key":"he_direction","direction_date_key":"he_direction_date",` +
	`"recorder_key":"he_direction_recorded_by","recorded_at_key":"he_direction_recorded_at","direction_transitions":["record_he_direction"]}`

func eoDDReplaceCapabilityConfig(tx *gorm.DB, typeKey, capKey, config string) error {
	ty, err := eoDDTypeByKey(tx, typeKey)
	if err != nil {
		return err
	}
	var caps []map[string]json.RawMessage
	if len(ty.Capabilities) > 0 {
		if err := json.Unmarshal(ty.Capabilities, &caps); err != nil {
			return fmt.Errorf("%s capabilities do not decode: %w", typeKey, err)
		}
	}
	found := false
	for _, c := range caps {
		var key string
		if err := json.Unmarshal(c["key"], &key); err == nil && key == capKey {
			c["config"] = json.RawMessage(config)
			found = true
		}
	}
	if !found {
		return fmt.Errorf("%s has no %s capability to update", typeKey, capKey)
	}
	blob, err := json.Marshal(caps)
	if err != nil {
		return fmt.Errorf("encode %s capabilities: %w", typeKey, err)
	}
	return tx.Model(&models.EORecordType{}).Where("id = ?", ty.ID).Update("capabilities", datatypes.JSON(blob)).Error
}

func eoDDNonCoopRaiseHE(tx *gorm.DB) error {
	_, baseFields, err := eoPilotBase(tx)
	if err != nil {
		return err
	}
	task, err := eoDDTypeByKey(tx, eoTaskTypeKey)
	if err != nil {
		return err
	}
	if err := eoDDApplyFields(tx, task.ID, eoDDRaiseHEFields, nil, baseFields); err != nil {
		return fmt.Errorf("record type %q: %w", eoTaskTypeKey, err)
	}
	if err := tx.Model(&models.EOFieldDef{}).Where("record_type_id = ? AND key = ?", task.ID, "noncoop_status").
		Update("config", datatypes.JSON(eoNonCoopStatusOptionsHE)).Error; err != nil {
		return fmt.Errorf("update the options of %q: %w", "noncoop_status", err)
	}
	var wf models.Workflow
	if err := tx.Where("code = ?", eoWorkflowCode(eoTaskTypeKey)).Limit(1).Find(&wf).Error; err != nil {
		return fmt.Errorf("read workflow of %q: %w", eoTaskTypeKey, err)
	}
	if wf.ID == uuid.Nil {
		return fmt.Errorf("record type %q has no workflow", eoTaskTypeKey)
	}
	if err := tx.Model(&models.WorkflowTransition{}).Where("workflow_id = ? AND code = ?", wf.ID, "escalate_non_cooperation").
		Updates(map[string]any{"name": "Raise to H.E.", "name_ar": "الرفع إلى سعادة الأمين العام",
			"description":    "AC-21.1: the Executive Office raises an unresolved dispute to H.E. with a statement and its opinion. The task owner cannot.",
			"description_ar": "AC-21.1: the Executive Office raises an unresolved dispute to H.E. with a statement and its opinion. The task owner cannot."}).Error; err != nil {
		return fmt.Errorf("rename %q: %w", "escalate_non_cooperation", err)
	}
	roles, err := eoPilotTransitionRoles(tx)
	if err != nil {
		return err
	}
	spec := eoTransitionSpec{code: "record_he_direction", name: "Record H.E. direction",
		why: "AC-21.2: the Executive Office records H.E.'s direction on his behalf, with its date and who recorded it."}
	for i, code := range []string{"open", "in_progress"} {
		var st models.WorkflowState
		if err := tx.Where("workflow_id = ? AND code = ?", wf.ID, code).Limit(1).Find(&st).Error; err != nil {
			return fmt.Errorf("read state %q of %q: %w", code, eoTaskTypeKey, err)
		}
		if st.ID == uuid.Nil {
			return fmt.Errorf("workflow of %q has no state %q", eoTaskTypeKey, code)
		}
		if err := eoSeedPilotTransition(tx, wf.ID, spec, st.ID, st.ID, 40+i, roles); err != nil {
			return err
		}
	}
	if err := tx.Model(&models.WorkflowTransition{}).Where("workflow_id = ? AND code = ?", wf.ID, spec.code).
		Update("name_ar", "تسجيل توجيه سعادة الأمين العام").Error; err != nil {
		return fmt.Errorf("name transition %q: %w", spec.code, err)
	}
	for _, step := range []struct {
		code string
		keys []string
	}{{"escalate_non_cooperation", []string{"he_statement", "eo_opinion"}}, {spec.code, []string{"he_direction", "he_direction_date"}}} {
		if err := eoDDDeclareFieldChanges(tx, eoTaskTypeKey, step.code, step.keys...); err != nil {
			return err
		}
		if err := tx.Model(&models.TransitionFieldChange{}).
			Where("field_name IN ? AND transition_id IN (SELECT id FROM workflow_transitions WHERE workflow_id = ? AND code = ?)", step.keys, wf.ID, step.code).
			Update("is_required", true).Error; err != nil {
			return fmt.Errorf("require the fields of %q: %w", step.code, err)
		}
	}
	return eoDDReplaceCapabilityConfig(tx, eoTaskTypeKey, "noncoop_meeting", eoNonCoopMeetingConfigHE)
}

const eoDDObstacleParentState = `{"parent_type_key":"` + eoAssignmentTypeKey + `","states":["active","obstacles"]}`

func eoDDObstacleNeedsStartedWork(tx *gorm.DB) error {
	_, _, err := eoAddCapability(tx, eoObstacleTypeKey, "parent_state", eoDDObstacleParentState)
	return err
}

const (
	eoDDPlanParentState = `{"parent_type_key":"` + eoDirectiveTypeKey + `","states":["send_to_plan_adding","plan_rejected"],"message_key":"eo_plan_not_open_for_plans"}`
	eoDDPlanTasks       = `{"task_type_key":"` + eoTaskTypeKey + `","assignment_type_key":"` + eoAssignmentTypeKey + `",` +
		`"plan_key":"parent_plan","submit_transitions":["submit"],"milestones_key":"milestones"}`
	eoDDTaskPlanScope = `{"task_type_key":"` + eoTaskTypeKey + `","assignment_type_key":"` + eoAssignmentTypeKey + `",` +
		`"decision_type_key":"` + eoDirectiveTypeKey + `","plan_type_key":"` + eoExecutionPlanTypeKey + `","plan_key":"parent_plan",` +
		`"plan_required_key":"plan_required","plan_required_values":["plan"],"rejected_states":["rejected"],` +
		`"sequence_key":"sequence","zero_keys":["planned_percent","completion_rate"],"whole_keys":["time_standard_days"],` +
		`"locked_states":["submitted","approved","closed"],` +
		`"locked_keys":["task_text","owner","time_standard_days","planned_percent","sequence","parent_plan","milestone"],` +
		`"milestone_key":"milestone","milestones_key":"milestones"}`
	eoDDTaskReasonsDraft = `{"reason_key":"change_reason","date_keys":["due_date"],"owner_keys":["owner","responsible_party"],"scope_keys":["task_text"],` +
		`"waive_link_key":"parent_plan","waive_states":["draft"]}`
	eoDDPlanReasonsDraft = `{"reason_key":"change_reason","date_keys":["plan_start","plan_submission_date"],"owner_keys":["plan_owner"],` +
		`"scope_keys":["plan_summary","key_deliverables","targets"],"waive_own_states":["draft"]}`
)

var eoDDPlanHeaderKeys = []string{"plan_name", "plan_summary", "plan_owner", "plan_start", "plan_submission_date",
	"key_deliverables", "targets", "monitoring_indicators", "key_risks", "milestones", "approving_body", "approved_by", "approval_date"}

func eoDDPlanScope(tx *gorm.DB) error {
	_, baseFields, err := eoPilotBase(tx)
	if err != nil {
		return err
	}
	plan, err := eoDDTypeByKey(tx, eoExecutionPlanTypeKey)
	if err != nil {
		return err
	}
	var wf models.Workflow
	if err := tx.Where("code = ?", eoWorkflowCode(eoExecutionPlanTypeKey)).Limit(1).Find(&wf).Error; err != nil {
		return fmt.Errorf("read workflow of %q: %w", eoExecutionPlanTypeKey, err)
	}
	var states []models.WorkflowState
	if err := tx.Where("workflow_id = ? AND code IN ?", wf.ID, []string{"submitted", "approved"}).Find(&states).Error; err != nil {
		return fmt.Errorf("read states of %q: %w", eoExecutionPlanTypeKey, err)
	}
	stateIDs := map[string]uuid.UUID{}
	for _, st := range states {
		stateIDs[st.Code] = st.ID
	}
	if stateIDs["submitted"] == uuid.Nil || stateIDs["approved"] == uuid.Nil {
		return fmt.Errorf("workflow of %q lacks submitted or approved", eoExecutionPlanTypeKey)
	}
	milestones := []eoDDField{{key: "milestones", label: "Milestones", labelAr: "المراحل الرئيسية",
		kind: models.EOKindLongText, provenance: models.EOProvenanceUser, atStates: []string{"submitted"},
		help:   "One milestone per line. Optionally add | and a target date, for example: Design approved | 2027-03-31",
		helpAr: "مرحلة واحدة في كل سطر. يمكن إضافة | وتاريخ مستهدف، مثل: اعتماد التصميم | 2027-03-31"}}
	if err := eoDDApplyFields(tx, plan.ID, milestones, stateIDs, baseFields); err != nil {
		return fmt.Errorf("record type %q: %w", eoExecutionPlanTypeKey, err)
	}
	var deliverables models.EOFieldDef
	if err := tx.Where("record_type_id = ? AND key = ?", plan.ID, "key_deliverables").Limit(1).Find(&deliverables).Error; err != nil {
		return fmt.Errorf("read field %q: %w", "key_deliverables", err)
	}
	if err := eoDDInsertAfter(tx, plan.ID, deliverables.SortOrder, "milestones"); err != nil {
		return err
	}
	res := tx.Model(&models.EOFieldDef{}).Where("record_type_id = ? AND key IN ? AND deleted_at IS NULL", plan.ID, eoDDPlanHeaderKeys).
		Update("is_locked_after_state_id", stateIDs["approved"])
	if res.Error != nil {
		return fmt.Errorf("lock the header of %q after approval: %w", eoExecutionPlanTypeKey, res.Error)
	}

	task, err := eoDDTypeByKey(tx, eoTaskTypeKey)
	if err != nil {
		return err
	}
	milestone := []eoDDField{{key: "milestone", label: "Milestone", labelAr: "المرحلة",
		kind: models.EOKindText, provenance: models.EOProvenanceUser, required: models.EORequiredNever,
		help: "The milestone of the selected plan this task belongs to.", helpAr: "مرحلة الخطة المختارة التي تنتمي إليها هذه المهمة."}}
	if err := eoDDApplyFields(tx, task.ID, milestone, nil, baseFields); err != nil {
		return fmt.Errorf("record type %q: %w", eoTaskTypeKey, err)
	}
	var parentPlan models.EOFieldDef
	if err := tx.Where("record_type_id = ? AND key = ?", task.ID, "parent_plan").Limit(1).Find(&parentPlan).Error; err != nil {
		return fmt.Errorf("read field %q: %w", "parent_plan", err)
	}
	if err := eoDDInsertAfter(tx, task.ID, parentPlan.SortOrder, "milestone"); err != nil {
		return err
	}

	if err := eoDDReplaceCapabilityConfig(tx, eoTaskTypeKey, "task_plan", eoDDTaskPlanScope); err != nil {
		return err
	}
	if err := eoDDReplaceCapabilityConfig(tx, eoTaskTypeKey, "reasoned_changes", eoDDTaskReasonsDraft); err != nil {
		return err
	}
	if err := eoDDReplaceCapabilityConfig(tx, eoExecutionPlanTypeKey, "reasoned_changes", eoDDPlanReasonsDraft); err != nil {
		return err
	}
	if _, _, err := eoAddCapability(tx, eoExecutionPlanTypeKey, "parent_state", eoDDPlanParentState); err != nil {
		return err
	}
	_, _, err = eoAddCapability(tx, eoExecutionPlanTypeKey, "plan_tasks", eoDDPlanTasks)
	return err
}

func eoDDInsertAfter(tx *gorm.DB, typeID uuid.UUID, after int, key string) error {
	if err := tx.Model(&models.EOFieldDef{}).Where("record_type_id = ? AND sort_order > ? AND key <> ?", typeID, after, key).
		Update("sort_order", gorm.Expr("sort_order + 1")).Error; err != nil {
		return fmt.Errorf("make room for %q: %w", key, err)
	}
	if err := tx.Model(&models.EOFieldDef{}).Where("record_type_id = ? AND key = ?", typeID, key).
		Update("sort_order", after+1).Error; err != nil {
		return fmt.Errorf("place %q: %w", key, err)
	}
	return nil
}

const (
	eoDDDirectiveRollupPlanDecision = `{"obstacle_type_key":"` + eoObstacleTypeKey + `","obstacle_via":["` + eoAssignmentTypeKey + `"],` +
		`"obstacle_transition":"report_obstacle","resume_transition":"resume",` +
		`"work_type_key":"` + eoAssignmentTypeKey + `","start_transitions":["start_execution","activate"],"start_states":["active"],` +
		`"done_transition":"request_closure","done_states":["completed","verified"],` +
		`"reopen_transition":"reject_closure","reopen_states":["completed"],"child_reopen_transition":"reject",` +
		`"plan_type_key":"` + eoExecutionPlanTypeKey + `",` +
		`"plan_transitions":{"submitted":["submit_plan","resubmit_plan"],"approved":["approve_plan","start_execution"],"rejected":["reject_plan","reopen_plan"]}}`
	eoDDPlanTasksDecision = `{"task_type_key":"` + eoTaskTypeKey + `","assignment_type_key":"` + eoAssignmentTypeKey + `",` +
		`"plan_key":"parent_plan","submit_transitions":["submit"],"milestones_key":"milestones",` +
		`"reject_transitions":["reject"],"reason_key":"rejection_reason","min_reason":20,"frozen_states":["rejected"]}`
)

func eoDDPlanDecision(tx *gorm.DB) error {
	var wf models.Workflow
	if err := tx.Where("code = ?", eoWorkflowCode(eoDirectiveTypeKey)).Limit(1).Find(&wf).Error; err != nil {
		return fmt.Errorf("read workflow of %q: %w", eoDirectiveTypeKey, err)
	}
	if wf.ID == uuid.Nil {
		return fmt.Errorf("record type %q has no workflow", eoDirectiveTypeKey)
	}
	ids := make([]uuid.UUID, 2)
	for i, code := range []string{"plan_rejected", "send_to_plan_adding"} {
		var st models.WorkflowState
		if err := tx.Where("workflow_id = ? AND code = ?", wf.ID, code).Limit(1).Find(&st).Error; err != nil {
			return fmt.Errorf("read state %q of %q: %w", code, eoDirectiveTypeKey, err)
		}
		if st.ID == uuid.Nil {
			return fmt.Errorf("workflow of %q has no state %q", eoDirectiveTypeKey, code)
		}
		ids[i] = st.ID
	}
	roles, err := eoPilotTransitionRoles(tx)
	if err != nil {
		return err
	}
	spec := eoTransitionSpec{code: "reopen_plan", name: "Back to plan preparation", from: "plan_rejected", to: "send_to_plan_adding",
		why: "Q2: after a rejection the entity prepares a new plan version. Run automatically."}
	if err := eoSeedPilotTransition(tx, wf.ID, spec, ids[0], ids[1], 60, roles); err != nil {
		return err
	}
	if err := tx.Model(&models.WorkflowTransition{}).
		Where("workflow_id = ? AND code = ? AND from_state_id = ?", wf.ID, spec.code, ids[0]).
		Update("name_ar", "العودة لإعداد الخطة").Error; err != nil {
		return fmt.Errorf("name transition %q: %w", spec.code, err)
	}
	if err := eoDDReplaceCapabilityConfig(tx, eoDirectiveTypeKey, "status_rollup", eoDDDirectiveRollupPlanDecision); err != nil {
		return err
	}

	_, baseFields, err := eoPilotBase(tx)
	if err != nil {
		return err
	}
	plan, err := eoDDTypeByKey(tx, eoExecutionPlanTypeKey)
	if err != nil {
		return err
	}
	var planWF models.Workflow
	if err := tx.Where("code = ?", eoWorkflowCode(eoExecutionPlanTypeKey)).Limit(1).Find(&planWF).Error; err != nil {
		return fmt.Errorf("read workflow of %q: %w", eoExecutionPlanTypeKey, err)
	}
	var rejected models.WorkflowState
	if err := tx.Where("workflow_id = ? AND code = ?", planWF.ID, "rejected").Limit(1).Find(&rejected).Error; err != nil {
		return fmt.Errorf("read state %q of %q: %w", "rejected", eoExecutionPlanTypeKey, err)
	}
	if rejected.ID == uuid.Nil {
		return fmt.Errorf("workflow of %q has no state %q", eoExecutionPlanTypeKey, "rejected")
	}
	reason := []eoDDField{{key: "rejection_reason", label: "Rejection Reason", labelAr: "سبب الرفض",
		kind: models.EOKindLongText, provenance: models.EOProvenanceUser, atStates: []string{"rejected"},
		help: "Taken from the comment given when the plan is rejected.", helpAr: "يُؤخذ من التعليق المكتوب عند رفض الخطة."}}
	if err := eoDDApplyFields(tx, plan.ID, reason, map[string]uuid.UUID{"rejected": rejected.ID}, baseFields); err != nil {
		return fmt.Errorf("record type %q: %w", eoExecutionPlanTypeKey, err)
	}
	if err := tx.Model(&models.EOFieldDef{}).Where("record_type_id = ? AND key = ?", plan.ID, "rejection_reason").
		Update("sort_order", 160).Error; err != nil {
		return fmt.Errorf("order field %q: %w", "rejection_reason", err)
	}
	if err := eoDDDeclareFieldChanges(tx, eoExecutionPlanTypeKey, "reject", "rejection_reason"); err != nil {
		return err
	}
	return eoDDReplaceCapabilityConfig(tx, eoExecutionPlanTypeKey, "plan_tasks", eoDDPlanTasksDecision)
}

const eoDDTaskProgressConfig = `{"decision_type_key":"` + eoDirectiveTypeKey + `","progress_key":"completion_rate",` +
	`"open_states":["active"],"evidence_key":"evidence","full_value":100}`

func eoDDTaskProgress(tx *gorm.DB) error {
	task, err := eoDDTypeByKey(tx, eoTaskTypeKey)
	if err != nil {
		return err
	}
	if err := tx.Model(&models.EOFieldDef{}).Where("record_type_id = ? AND key = ? AND deleted_at IS NULL", task.ID, "evidence").
		Updates(map[string]any{"label": "Completion Evidence", "label_ar": "أدلة الإنجاز",
			"help_text":    "Needed before Actual % can reach 100.",
			"help_text_ar": "مطلوبة قبل أن تصل النسبة الفعلية إلى 100."}).Error; err != nil {
		return fmt.Errorf("relabel %s.%s: %w", eoTaskTypeKey, "evidence", err)
	}
	if err := tx.Model(&models.EOFieldDef{}).Where("record_type_id = ? AND key = ? AND deleted_at IS NULL", task.ID, "completion_rate").
		Updates(map[string]any{"help_text": "A whole number from 0 to 100, updated while the decision is Active.",
			"help_text_ar": "عدد صحيح من 0 إلى 100، يحدَّث أثناء كون القرار جارياً."}).Error; err != nil {
		return fmt.Errorf("describe %s.%s: %w", eoTaskTypeKey, "completion_rate", err)
	}
	_, _, err = eoAddCapability(tx, eoTaskTypeKey, "task_progress", eoDDTaskProgressConfig)
	return err
}

const (
	eoDDDirectiveRollupManualClosure = `{"obstacle_type_key":"` + eoObstacleTypeKey + `","obstacle_via":["` + eoAssignmentTypeKey + `"],` +
		`"obstacle_transition":"report_obstacle","resume_transition":"resume",` +
		`"work_type_key":"` + eoAssignmentTypeKey + `","start_transitions":["start_execution","activate"],"start_states":["active"],` +
		`"reopen_transition":"reject_closure","reopen_states":["completed"],"child_reopen_transition":"reject",` +
		`"plan_type_key":"` + eoExecutionPlanTypeKey + `",` +
		`"plan_transitions":{"submitted":["submit_plan","resubmit_plan"],"approved":["approve_plan","start_execution"],"rejected":["reject_plan","reopen_plan"]}}`
	eoDDClosureRequestConfig = `{"transitions":["request_closure"],"assignment_type_key":"` + eoAssignmentTypeKey + `",` +
		`"task_type_key":"` + eoTaskTypeKey + `","obstacle_type_key":"` + eoObstacleTypeKey + `","obstacle_closed_states":["closed"],` +
		`"progress_key":"completion_rate","full_value":100,"date_key":"actual_completion_date",` +
		`"plan_required_key":"plan_required","plan_required_values":["plan"],"kind_key":"record_kind","plan_kinds":["decision"]}`
)

var eoDDClosureRequestKeys = []string{"implementation_outcome", "final_deliverables", eoDDCompletionEvidenceKey}

func eoDDClosureRequest(tx *gorm.DB) error {
	dir, err := eoDDTypeByKey(tx, eoDirectiveTypeKey)
	if err != nil {
		return err
	}
	atStates, err := eoDDStateIDs(tx, eoDirectiveTypeKey, "completed", "closed")
	if err != nil {
		return err
	}
	res := tx.Model(&models.EOFieldDef{}).
		Where("record_type_id = ? AND key IN ? AND deleted_at IS NULL", dir.ID, eoDDClosureRequestKeys).
		Updates(map[string]any{"required_mode": models.EORequiredAtState, "required_at_state_ids": atStates})
	if res.Error != nil {
		return fmt.Errorf("ask the closure fields at the closure request: %w", res.Error)
	}
	if res.RowsAffected != int64(len(eoDDClosureRequestKeys)) {
		return fmt.Errorf("record type %q has %d of the closure fields %v", eoDirectiveTypeKey, res.RowsAffected, eoDDClosureRequestKeys)
	}
	if err := tx.Model(&models.EOFieldDef{}).Where("record_type_id = ? AND key = ? AND deleted_at IS NULL", dir.ID, "actual_completion_date").
		Updates(map[string]any{"help_text": "Filled in automatically for a decision with a plan; entered by hand for a directive.",
			"help_text_ar": "يعبأ تلقائياً للقرار ذي الخطة، ويُدخل يدوياً للتوجيه."}).Error; err != nil {
		return fmt.Errorf("describe %q: %w", "actual_completion_date", err)
	}
	if err := eoDDDeclareFieldChanges(tx, eoDirectiveTypeKey, "request_closure",
		"implementation_outcome", "actual_completion_date", "final_deliverables", eoDDCompletionEvidenceKey, "closure_notes"); err != nil {
		return err
	}
	if err := eoDDReplaceCapabilityConfig(tx, eoDirectiveTypeKey, "status_rollup", eoDDDirectiveRollupManualClosure); err != nil {
		return err
	}
	_, _, err = eoAddCapability(tx, eoDirectiveTypeKey, "closure_request", eoDDClosureRequestConfig)
	return err
}

// eoDDRemoveClosureNotice deletes the closure request notice that dir_drf_closure_request used to
// add. The plan and closure notices (AMAX-5165) tell the Executive Office now, so it went out twice.
func eoDDRemoveClosureNotice(tx *gorm.DB) error {
	var wf models.Workflow
	if err := tx.Where("code = ?", eoWorkflowCode(eoDirectiveTypeKey)).Limit(1).Find(&wf).Error; err != nil {
		return fmt.Errorf("read workflow of %q: %w", eoDirectiveTypeKey, err)
	}
	if wf.ID == uuid.Nil {
		return nil
	}
	if err := tx.Where("action_type = ? AND name = ? AND transition_id IN (SELECT id FROM workflow_transitions WHERE workflow_id = ? AND code = ?)",
		"notification", "Closure request notice", wf.ID, "request_closure").
		Delete(&models.TransitionAction{}).Error; err != nil {
		return fmt.Errorf("remove the closure request notice: %w", err)
	}
	return nil
}

const (
	eoDDDirectiveManagerEditable = `{"pairs":[{"body_key":"owning_body_id","manager_key":"org_unit_manager","default_only":true}]}`
	eoDDDirectiveMembers         = `{"pairs":[{"body_key":"owning_body_id","user_keys":["org_unit_manager"]}]}`
)

func eoDDRegisterForm(tx *gorm.DB) error {
	dir, err := eoDDTypeByKey(tx, eoDirectiveTypeKey)
	if err != nil {
		return err
	}
	res := tx.Model(&models.EOFieldDef{}).Where("record_type_id = ? AND key = ? AND deleted_at IS NULL", dir.ID, "org_unit_manager").
		Updates(map[string]any{"provenance": models.EOProvenanceUser, "formula": "", "recompute_on": datatypes.JSON(`[]`),
			"help_text":    "Defaults to the head of the selected organizational unit. It can be changed to another person of that unit.",
			"help_text_ar": "يساوي رئيس الوحدة التنظيمية المختارة افتراضياً، ويمكن تغييره إلى شخص آخر من الوحدة نفسها."})
	if res.Error != nil {
		return fmt.Errorf("make %q editable: %w", "org_unit_manager", res.Error)
	}
	if res.RowsAffected != 1 {
		return fmt.Errorf("record type %q has %d %q fields", eoDirectiveTypeKey, res.RowsAffected, "org_unit_manager")
	}
	res = tx.Model(&models.EOFieldDef{}).Where("record_type_id = ? AND key = ? AND deleted_at IS NULL", dir.ID, "origin_date").
		Updates(map[string]any{"label": "Decision/Directive Date", "label_ar": "تاريخ القرار أو التوجيه"})
	if res.Error != nil {
		return fmt.Errorf("rename %q: %w", "origin_date", res.Error)
	}
	if err := eoDDReplaceCapabilityConfig(tx, eoDirectiveTypeKey, "body_manager", eoDDDirectiveManagerEditable); err != nil {
		return err
	}
	_, _, err = eoAddCapability(tx, eoDirectiveTypeKey, "body_members", eoDDDirectiveMembers)
	return err
}

const eoDDAssignmentBodiesSupporting = `{"assignment_type_key":"` + eoAssignmentTypeKey + `","decision_type_key":"` + eoDirectiveTypeKey + `",` +
	`"body_key":"assigned_body","role_key":"role","primary_value":"primary","owner_key":"owning_body_id","due_key":"due_date",` +
	`"default_value":"supporting"}`

func eoDDAssignmentSupportingOnly(tx *gorm.DB) error {
	at, err := eoDDTypeByKey(tx, eoAssignmentTypeKey)
	if err != nil {
		return err
	}
	res := tx.Model(&models.EOFieldDef{}).Where("record_type_id = ? AND key = ? AND deleted_at IS NULL", at.ID, "role").
		Updates(map[string]any{"required_mode": models.EORequiredNever, "required_at_state_ids": datatypes.JSON(`[]`),
			"help_text":    "Set by the system: the decision's own unit is the Primary assignment, every other assignment is Supporting.",
			"help_text_ar": "يحدده النظام: جهة القرار هي التكليف الرئيسي، وكل تكليف آخر مساند."})
	if res.Error != nil {
		return fmt.Errorf("make %q optional: %w", "role", res.Error)
	}
	if res.RowsAffected != 1 {
		return fmt.Errorf("record type %q has %d %q fields", eoAssignmentTypeKey, res.RowsAffected, "role")
	}
	return eoDDReplaceCapabilityConfig(tx, eoAssignmentTypeKey, "assignment_bodies", eoDDAssignmentBodiesSupporting)
}

const (
	eoDDPlanRouteOptional = `{"plan_type_key":"` + eoExecutionPlanTypeKey + `",` +
		`"approved_states":["approved"],"plan_required_key":"plan_required","plan_required_values":["plan"],` +
		`"plan_transitions":["send_for_plan"],"direct_transitions":["activate"],` +
		`"approve_transitions":["approve_plan","start_execution"],"kind_key":"record_kind","plan_kinds":["decision"],` +
		`"optional_values":["no_need"]}`
	eoDDPlanParentStateAdding = `{"parent_type_key":"` + eoDirectiveTypeKey + `","states":["send_to_plan_adding"],"message_key":"eo_plan_only_in_plan_adding"}`
)

func eoDDPlanOptional(tx *gorm.DB) error {
	if err := eoDDReplaceCapabilityConfig(tx, eoDirectiveTypeKey, "plan_route", eoDDPlanRouteOptional); err != nil {
		return err
	}
	return eoDDReplaceCapabilityConfig(tx, eoExecutionPlanTypeKey, "parent_state", eoDDPlanParentStateAdding)
}

func eoDDConfidentialityLabel(tx *gorm.DB) error {
	for _, key := range []string{eoExecutionPlanTypeKey, eoAssignmentTypeKey, eoTaskTypeKey} {
		rt, err := eoDDTypeByKey(tx, key)
		if err != nil {
			return err
		}
		res := tx.Model(&models.EOFieldDef{}).Where("record_type_id = ? AND key = ? AND deleted_at IS NULL", rt.ID, "sensitivity").
			Updates(map[string]any{"label": "Confidentiality Level", "label_ar": "مستوى السرية"})
		if res.Error != nil {
			return fmt.Errorf("relabel %q on %q: %w", "sensitivity", key, res.Error)
		}
	}
	return nil
}

func eoDDPlanStageRows(tx *gorm.DB) error {
	relabel := []struct {
		typeKey, key, label, labelAr, help, helpAr string
	}{
		{eoExecutionPlanTypeKey, "milestones", "Stages", "المراحل",
			"One stage per line: Name | target date (YYYY-MM-DD) | duration in weeks | owning body id | expected output. Only the name is required.",
			"مرحلة واحدة في كل سطر: الاسم | التاريخ المستهدف (YYYY-MM-DD) | المدة بالأسابيع | معرّف الجهة المالكة | المخرج المتوقع. الاسم وحده مطلوب."},
		{eoTaskTypeKey, "milestone", "Stage", "المرحلة",
			"One of the stages of the chosen plan.", "إحدى مراحل الخطة المختارة."},
	}
	for _, r := range relabel {
		rt, err := eoDDTypeByKey(tx, r.typeKey)
		if err != nil {
			return err
		}
		res := tx.Model(&models.EOFieldDef{}).Where("record_type_id = ? AND key = ? AND deleted_at IS NULL", rt.ID, r.key).
			Updates(map[string]any{"label": r.label, "label_ar": r.labelAr, "help_text": r.help, "help_text_ar": r.helpAr})
		if res.Error != nil {
			return fmt.Errorf("relabel %q on %q: %w", r.key, r.typeKey, res.Error)
		}
		if res.RowsAffected != 1 {
			return fmt.Errorf("record type %q has %d %q fields", r.typeKey, res.RowsAffected, r.key)
		}
	}
	return nil
}

func eoDDNoPlanClosed(tx *gorm.DB) error {
	return eoDDReplaceCapabilityConfig(tx, eoDirectiveTypeKey, "plan_route", eoDDPlanRouteByKind)
}

const eoDDTaskPlanSRS = `{"task_type_key":"` + eoTaskTypeKey + `","assignment_type_key":"` + eoAssignmentTypeKey + `",` +
	`"decision_type_key":"` + eoDirectiveTypeKey + `","plan_type_key":"` + eoExecutionPlanTypeKey + `","plan_key":"parent_plan",` +
	`"plan_required_key":"plan_required","plan_required_values":["plan"],"rejected_states":["rejected"],` +
	`"sequence_key":"sequence","zero_keys":["planned_percent","completion_rate"],"whole_keys":["time_standard_days"],` +
	`"locked_states":["submitted","approved","closed"],` +
	`"locked_keys":["task_reference","task_text","owner","time_standard_days","planned_percent","sequence","parent_plan","milestone"],` +
	`"milestone_key":"milestone","milestones_key":"milestones",` +
	`"planned_required_keys":["task_reference","time_standard_days","planned_percent"],"fillable_keys":["owner"]}`

func eoDDTaskSRSFields(tx *gorm.DB) error {
	_, baseFields, err := eoPilotBase(tx)
	if err != nil {
		return err
	}
	task, err := eoDDTypeByKey(tx, eoTaskTypeKey)
	if err != nil {
		return err
	}
	reference := []eoDDField{{key: "task_reference", label: "Reference", labelAr: "المرجع",
		kind: models.EOKindText, provenance: models.EOProvenanceUser, required: models.EORequiredNever,
		help: "The task's number in the plan, for example 7.1.1.", helpAr: "رقم المهمة في الخطة، مثل 7.1.1."}}
	if err := eoDDApplyFields(tx, task.ID, reference, nil, baseFields); err != nil {
		return fmt.Errorf("record type %q: %w", eoTaskTypeKey, err)
	}
	var taskText models.EOFieldDef
	if err := tx.Where("record_type_id = ? AND key = ? AND deleted_at IS NULL", task.ID, "task_text").Limit(1).Find(&taskText).Error; err != nil {
		return fmt.Errorf("read field %q: %w", "task_text", err)
	}
	if err := eoDDInsertAfter(tx, task.ID, taskText.SortOrder-1, "task_reference"); err != nil {
		return err
	}

	ids, err := eoDDStateIDs(tx, eoTaskTypeKey, "in_progress", "closed")
	if err != nil {
		return err
	}
	res := tx.Model(&models.EOFieldDef{}).Where("record_type_id = ? AND key = ? AND deleted_at IS NULL", task.ID, "owner").
		Updates(map[string]any{"required_mode": models.EORequiredAtState, "required_at_state_ids": ids,
			"help_text":    "The person doing the task. Required when work starts.",
			"help_text_ar": "الشخص المنفذ للمهمة. مطلوب عند بدء العمل."})
	if res.Error != nil {
		return fmt.Errorf("require %q at execution: %w", "owner", res.Error)
	}
	if res.RowsAffected != 1 {
		return fmt.Errorf("record type %q has %d %q fields", eoTaskTypeKey, res.RowsAffected, "owner")
	}
	if err := eoDDDeclareFieldChanges(tx, eoTaskTypeKey, "start", "owner"); err != nil {
		return err
	}
	return eoDDReplaceCapabilityConfig(tx, eoTaskTypeKey, "task_plan", eoDDTaskPlanSRS)
}

const eoDDTaskPlanResponsible = `{"task_type_key":"` + eoTaskTypeKey + `","assignment_type_key":"` + eoAssignmentTypeKey + `",` +
	`"decision_type_key":"` + eoDirectiveTypeKey + `","plan_type_key":"` + eoExecutionPlanTypeKey + `","plan_key":"parent_plan",` +
	`"plan_required_key":"plan_required","plan_required_values":["plan"],"rejected_states":["rejected"],` +
	`"sequence_key":"sequence","zero_keys":["planned_percent","completion_rate"],"whole_keys":["time_standard_days"],` +
	`"locked_states":["submitted","approved","closed"],` +
	`"locked_keys":["task_reference","task_text","owner","time_standard_days","planned_percent","sequence","parent_plan","milestone"],` +
	`"milestone_key":"milestone","milestones_key":"milestones",` +
	`"planned_required_keys":["task_reference","time_standard_days","planned_percent"],"fillable_keys":["owner"],` +
	`"responsible_key":"responsible_party","responsible_from_key":"assigned_body"}`

func eoDDTaskResponsibleEditable(tx *gorm.DB) error {
	task, err := eoDDTypeByKey(tx, eoTaskTypeKey)
	if err != nil {
		return err
	}
	res := tx.Model(&models.EOFieldDef{}).Where("record_type_id = ? AND key = ? AND deleted_at IS NULL", task.ID, "responsible_party").
		Updates(map[string]any{"provenance": models.EOProvenanceUser, "formula": "", "recompute_on": datatypes.JSON(`[]`),
			"help_text":    "Defaults to the assignment's body. It can be changed to another unit.",
			"help_text_ar": "يساوي جهة التكليف افتراضياً، ويمكن تغييره إلى وحدة أخرى."})
	if res.Error != nil {
		return fmt.Errorf("make %q editable: %w", "responsible_party", res.Error)
	}
	if res.RowsAffected != 1 {
		return fmt.Errorf("record type %q has %d %q fields", eoTaskTypeKey, res.RowsAffected, "responsible_party")
	}
	return eoDDReplaceCapabilityConfig(tx, eoTaskTypeKey, "task_plan", eoDDTaskPlanResponsible)
}

const eoDDTaskPlanAutoReference = `{"task_type_key":"` + eoTaskTypeKey + `","assignment_type_key":"` + eoAssignmentTypeKey + `",` +
	`"decision_type_key":"` + eoDirectiveTypeKey + `","plan_type_key":"` + eoExecutionPlanTypeKey + `","plan_key":"parent_plan",` +
	`"plan_required_key":"plan_required","plan_required_values":["plan"],"rejected_states":["rejected"],` +
	`"sequence_key":"sequence","zero_keys":["planned_percent","completion_rate"],"whole_keys":["time_standard_days"],` +
	`"locked_states":["submitted","approved","closed"],` +
	`"locked_keys":["task_text","owner","time_standard_days","planned_percent","sequence","parent_plan","milestone"],` +
	`"milestone_key":"milestone","milestones_key":"milestones",` +
	`"planned_required_keys":["time_standard_days","planned_percent"],"fillable_keys":["owner"],` +
	`"responsible_key":"responsible_party","responsible_from_key":"assigned_body","reference_key":"task_reference"}`

func eoDDTaskReferenceAuto(tx *gorm.DB) error {
	task, err := eoDDTypeByKey(tx, eoTaskTypeKey)
	if err != nil {
		return err
	}
	res := tx.Model(&models.EOFieldDef{}).Where("record_type_id = ? AND key = ? AND deleted_at IS NULL", task.ID, "task_reference").
		Updates(map[string]any{"provenance": models.EOProvenanceAuto, "required_mode": models.EORequiredNever,
			"help_text":    "Numbered automatically: the assignment's number, then the task's number, for example 2.3.",
			"help_text_ar": "يُرقّم تلقائياً: رقم التكليف ثم رقم المهمة، مثل 2.3."})
	if res.Error != nil {
		return fmt.Errorf("number %q automatically: %w", "task_reference", res.Error)
	}
	if res.RowsAffected != 1 {
		return fmt.Errorf("record type %q has %d %q fields", eoTaskTypeKey, res.RowsAffected, "task_reference")
	}
	return eoDDReplaceCapabilityConfig(tx, eoTaskTypeKey, "task_plan", eoDDTaskPlanAutoReference)
}

const eoDDTaskPlanLockAll = `{"task_type_key":"` + eoTaskTypeKey + `","assignment_type_key":"` + eoAssignmentTypeKey + `",` +
	`"decision_type_key":"` + eoDirectiveTypeKey + `","plan_type_key":"` + eoExecutionPlanTypeKey + `","plan_key":"parent_plan",` +
	`"plan_required_key":"plan_required","plan_required_values":["plan"],"rejected_states":["rejected"],` +
	`"sequence_key":"sequence","zero_keys":["planned_percent","completion_rate"],"whole_keys":["time_standard_days"],` +
	`"locked_states":["submitted","approved","closed"],` +
	`"locked_keys":["subject_ar","subject_en","due_date","start_date","task_text","responsible_party","owner",` +
	`"time_standard_days","planned_percent","sequence","parent_plan","milestone"],` +
	`"milestone_key":"milestone","milestones_key":"milestones",` +
	`"planned_required_keys":["time_standard_days","planned_percent"],"fillable_keys":["owner"],` +
	`"responsible_key":"responsible_party","responsible_from_key":"assigned_body","reference_key":"task_reference"}`

func eoDDTaskLockedOnSubmit(tx *gorm.DB) error {
	return eoDDReplaceCapabilityConfig(tx, eoTaskTypeKey, "task_plan", eoDDTaskPlanLockAll)
}

const eoDDPlanTasksResubmit = `{"task_type_key":"` + eoTaskTypeKey + `","assignment_type_key":"` + eoAssignmentTypeKey + `",` +
	`"plan_key":"parent_plan","submit_transitions":["submit","resubmit"],"milestones_key":"milestones",` +
	`"reject_transitions":["reject"],"reason_key":"rejection_reason","min_reason":20}`

func eoDDPlanResubmit(tx *gorm.DB) error {
	var wf models.Workflow
	if err := tx.Where("code = ?", eoWorkflowCode(eoExecutionPlanTypeKey)).Limit(1).Find(&wf).Error; err != nil {
		return fmt.Errorf("read workflow of %q: %w", eoExecutionPlanTypeKey, err)
	}
	if wf.ID == uuid.Nil {
		return fmt.Errorf("record type %q has no workflow", eoExecutionPlanTypeKey)
	}
	ids := map[string]uuid.UUID{}
	for _, code := range []string{"rejected", "submitted"} {
		var st models.WorkflowState
		if err := tx.Where("workflow_id = ? AND code = ?", wf.ID, code).Limit(1).Find(&st).Error; err != nil {
			return fmt.Errorf("read state %q of %q: %w", code, eoExecutionPlanTypeKey, err)
		}
		if st.ID == uuid.Nil {
			return fmt.Errorf("workflow of %q has no state %q", eoExecutionPlanTypeKey, code)
		}
		ids[code] = st.ID
	}
	if err := tx.Model(&models.WorkflowState{}).Where("id = ?", ids["rejected"]).
		Update("state_type", eoStateNormal).Error; err != nil {
		return fmt.Errorf("reopen state %q of %q: %w", "rejected", eoExecutionPlanTypeKey, err)
	}
	var submit models.WorkflowTransition
	if err := tx.Preload("AllowedRoles").Where("workflow_id = ? AND code = ?", wf.ID, "submit").Limit(1).Find(&submit).Error; err != nil {
		return fmt.Errorf("read transition %q of %q: %w", "submit", eoExecutionPlanTypeKey, err)
	}
	if submit.ID == uuid.Nil {
		return fmt.Errorf("workflow of %q has no transition %q", eoExecutionPlanTypeKey, "submit")
	}
	spec := eoTransitionSpec{code: "resubmit", name: "Resubmit for approval", from: "rejected", to: "submitted",
		why: "SRS 3 (status 05 to 03), FR-15: the rejected plan is revised and sent for approval again."}
	if err := eoSeedPilotTransition(tx, wf.ID, spec, ids["rejected"], ids["submitted"], submit.SortOrder+4, submit.AllowedRoles); err != nil {
		return err
	}
	rules := submit.EOActorRules
	if len(rules) == 0 {
		rules = datatypes.JSON(`[]`)
	}
	if err := tx.Model(&models.WorkflowTransition{}).
		Where("workflow_id = ? AND code = ? AND from_state_id = ?", wf.ID, spec.code, ids["rejected"]).
		Updates(map[string]any{"name_ar": "إعادة التقديم للاعتماد", "require_assignee": submit.RequireAssignee,
			"eo_actor_rules": rules}).Error; err != nil {
		return fmt.Errorf("set up transition %q: %w", spec.code, err)
	}

	rollup := strings.Replace(eoDDDirectiveRollupManualClosure, `"rejected":["reject_plan","reopen_plan"]`, `"rejected":["reject_plan"]`, 1)
	if rollup == eoDDDirectiveRollupManualClosure {
		return fmt.Errorf("status_rollup config of %q has no plan rejection rule", eoDirectiveTypeKey)
	}
	if err := eoDDReplaceCapabilityConfig(tx, eoDirectiveTypeKey, "status_rollup", rollup); err != nil {
		return err
	}
	if err := eoDDReplaceCapabilityConfig(tx, eoExecutionPlanTypeKey, "plan_tasks", eoDDPlanTasksResubmit); err != nil {
		return err
	}
	taskPlan := strings.Replace(eoDDTaskPlanLockAll, `"rejected_states":["rejected"],`, "", 1)
	if taskPlan == eoDDTaskPlanLockAll {
		return fmt.Errorf("task_plan config of %q has no rejected_states", eoTaskTypeKey)
	}
	return eoDDReplaceCapabilityConfig(tx, eoTaskTypeKey, "task_plan", taskPlan)
}

const eoDDDirectiveRollupPlanStart = `{"obstacle_type_key":"` + eoObstacleTypeKey + `","obstacle_via":["` + eoAssignmentTypeKey + `"],` +
	`"obstacle_transition":"report_obstacle","resume_transition":"resume",` +
	`"work_type_key":"` + eoAssignmentTypeKey + `","start_transitions":["start_execution","activate"],"start_states":["active"],` +
	`"reopen_transition":"reject_closure","reopen_states":["completed"],"child_reopen_transition":"reject",` +
	`"plan_type_key":"` + eoExecutionPlanTypeKey + `",` +
	`"plan_transitions":{"submitted":["submit_plan","resubmit_plan"],"approved":["approve_plan"],"rejected":["reject_plan"]},` +
	`"plan_start_states":["approved"],"plan_start_transitions":["start_execution"],` +
	`"plan_start_task_type_key":"` + eoTaskTypeKey + `","plan_start_task_plan_key":"parent_plan",` +
	`"plan_start_owner_key":"owner","plan_start_delegate_key":"assigned_user_id"}`

func eoDDPlanApprovedHolds(tx *gorm.DB) error {
	return eoDDReplaceCapabilityConfig(tx, eoDirectiveTypeKey, "status_rollup", eoDDDirectiveRollupPlanStart)
}

func eoDDPlanReopenRetired(tx *gorm.DB) error {
	var wf models.Workflow
	if err := tx.Where("code = ?", eoWorkflowCode(eoDirectiveTypeKey)).Limit(1).Find(&wf).Error; err != nil {
		return fmt.Errorf("read workflow of %q: %w", eoDirectiveTypeKey, err)
	}
	if wf.ID == uuid.Nil {
		return fmt.Errorf("record type %q has no workflow", eoDirectiveTypeKey)
	}
	return tx.Model(&models.WorkflowTransition{}).Where("workflow_id = ? AND code = ?", wf.ID, "reopen_plan").
		Update("is_active", false).Error
}

const eoDDPlanTasksNewVersion = `{"task_type_key":"` + eoTaskTypeKey + `","assignment_type_key":"` + eoAssignmentTypeKey + `",` +
	`"plan_key":"parent_plan","submit_transitions":["submit"],"milestones_key":"milestones",` +
	`"reject_transitions":["reject"],"reason_key":"rejection_reason","min_reason":20,` +
	`"frozen_states":["submitted","rejected"],"frozen_message_keys":{"submitted":"eo_plan_frozen_submitted"}}`

func eoDDPlanNewVersion(tx *gorm.DB) error {
	var wf models.Workflow
	if err := tx.Where("code = ?", eoWorkflowCode(eoExecutionPlanTypeKey)).Limit(1).Find(&wf).Error; err != nil {
		return fmt.Errorf("read workflow of %q: %w", eoExecutionPlanTypeKey, err)
	}
	if wf.ID == uuid.Nil {
		return fmt.Errorf("record type %q has no workflow", eoExecutionPlanTypeKey)
	}
	res := tx.Model(&models.WorkflowState{}).Where("workflow_id = ? AND code = ?", wf.ID, "rejected").
		Update("state_type", eoStateTerminal)
	if res.Error != nil {
		return fmt.Errorf("close state %q of %q: %w", "rejected", eoExecutionPlanTypeKey, res.Error)
	}
	if res.RowsAffected != 1 {
		return fmt.Errorf("workflow of %q has %d %q states", eoExecutionPlanTypeKey, res.RowsAffected, "rejected")
	}
	if err := tx.Model(&models.WorkflowTransition{}).Where("workflow_id = ? AND code = ?", wf.ID, "resubmit").
		Update("is_active", false).Error; err != nil {
		return fmt.Errorf("switch off transition %q of %q: %w", "resubmit", eoExecutionPlanTypeKey, err)
	}
	if err := eoDDReplaceCapabilityConfig(tx, eoExecutionPlanTypeKey, "plan_tasks", eoDDPlanTasksNewVersion); err != nil {
		return err
	}
	if err := eoDDReplaceCapabilityConfig(tx, eoExecutionPlanTypeKey, "parent_state", eoDDPlanParentState); err != nil {
		return err
	}
	taskPlan := strings.Replace(eoDDTaskPlanLockAll, `"locked_states":["submitted","approved","closed"]`,
		`"locked_states":["submitted","approved","rejected","closed"]`, 1)
	if taskPlan == eoDDTaskPlanLockAll {
		return fmt.Errorf("task_plan config of %q has no locked_states", eoTaskTypeKey)
	}
	return eoDDReplaceCapabilityConfig(tx, eoTaskTypeKey, "task_plan", taskPlan)
}

const eoDDDirectiveCompletionStages = `{"work_type_key":"` + eoAssignmentTypeKey + `","task_type_key":"` + eoTaskTypeKey + `",` +
	`"plan_type_key":"` + eoExecutionPlanTypeKey + `","actual_key":"completion_rate","weight_key":"time_standard_days","plan_key":"parent_plan",` +
	`"rollup_key":"completion_rate","plan_progress_key":"progress_percent","completion_date_key":"actual_completion_date",` +
	`"milestone_key":"milestone","milestones_key":"milestones","milestone_progress_key":"milestone_progress",` +
	`"plan_required_key":"plan_required","plan_required_values":["plan"]}`

func eoDDProgressEveryLevel(tx *gorm.DB) error {
	if err := eoDDReplaceCapabilityConfig(tx, eoDirectiveTypeKey, "completion_rollup", eoDDDirectiveCompletionStages); err != nil {
		return err
	}
	labels := []struct{ typeKey, key, label, labelAr string }{
		{eoDirectiveTypeKey, "completion_rate", "Overall %", "النسبة الإجمالية"},
		{eoAssignmentTypeKey, "completion_rate", "Assignment %", "نسبة التكليف"},
		{eoExecutionPlanTypeKey, "progress_percent", "Plan %", "نسبة الخطة"},
	}
	for _, l := range labels {
		rt, err := eoDDTypeByKey(tx, l.typeKey)
		if err != nil {
			return err
		}
		res := tx.Model(&models.EOFieldDef{}).Where("record_type_id = ? AND key = ? AND deleted_at IS NULL", rt.ID, l.key).
			Updates(map[string]any{"label": l.label, "label_ar": l.labelAr})
		if res.Error != nil {
			return fmt.Errorf("relabel %q on %q: %w", l.key, l.typeKey, res.Error)
		}
		if res.RowsAffected != 1 {
			return fmt.Errorf("record type %q has %d %q fields", l.typeKey, res.RowsAffected, l.key)
		}
	}
	return nil
}

const eoDDPlanVersionResubmit = `{"plan_type_key":"` + eoExecutionPlanTypeKey + `","redo_states":["rejected"],"redo_permission":"` + models.EOPermissionPlanResubmit + `"}`

func eoDDPlanResubmitPermission(tx *gorm.DB) error {
	return eoDDReplaceCapabilityConfig(tx, eoExecutionPlanTypeKey, "plan_version", eoDDPlanVersionResubmit)
}

const eoDDTaskRejectWithPlan = "reject_with_plan"

var (
	eoDDTaskPlanRejectable = strings.Replace(strings.Replace(eoDDTaskPlanLockAll,
		`"locked_states":["submitted","approved","closed"]`, `"locked_states":["submitted","approved","rejected","closed"]`, 1),
		`"reference_key":"task_reference"}`,
		`"reference_key":"task_reference","plan_reject_transition":"`+eoDDTaskRejectWithPlan+`","rejected_locked_keys":["completion_rate","evidence"]}`, 1)
	eoDDPlanTasksRejectCascade = strings.Replace(eoDDPlanTasksNewVersion, `"frozen_states":`,
		`"task_reject_transition":"`+eoDDTaskRejectWithPlan+`","frozen_states":`, 1)
	eoDDDirectiveCompletionCounted = strings.Replace(eoDDDirectiveCompletionStages, `"plan_required_key":`,
		`"excluded_plan_states":["rejected"],"excluded_task_states":["rejected"],"plan_required_key":`, 1)
	eoDDClosureRequestCounted = strings.Replace(eoDDClosureRequestConfig, `"plan_kinds":["decision"]}`,
		`"plan_kinds":["decision"],"skip_task_states":["rejected"]}`, 1)
)

func eoDDRejectedPlanTasks(tx *gorm.DB) error {
	for _, c := range []struct{ name, got, base string }{
		{"task_plan", eoDDTaskPlanRejectable, eoDDTaskPlanLockAll},
		{"plan_tasks", eoDDPlanTasksRejectCascade, eoDDPlanTasksNewVersion},
		{"completion_rollup", eoDDDirectiveCompletionCounted, eoDDDirectiveCompletionStages},
		{"closure_request", eoDDClosureRequestCounted, eoDDClosureRequestConfig},
	} {
		if c.got == c.base {
			return fmt.Errorf("%s config could not be extended", c.name)
		}
	}

	var wf models.Workflow
	if err := tx.Where("code = ?", eoWorkflowCode(eoTaskTypeKey)).Limit(1).Find(&wf).Error; err != nil {
		return fmt.Errorf("read workflow of %q: %w", eoTaskTypeKey, err)
	}
	if wf.ID == uuid.Nil {
		return fmt.Errorf("record type %q has no workflow", eoTaskTypeKey)
	}
	rejected, err := eoSeedPilotState(tx, wf.ID, eoStateSpec{code: "rejected", name: "Rejected", stateType: eoStateTerminal,
		why: "The task's plan was rejected; the task is kept read-only with that plan version."}, 5, nil)
	if err != nil {
		return err
	}
	if err := tx.Model(&models.WorkflowState{}).Where("id = ?", rejected).Update("name_ar", "مرفوضة").Error; err != nil {
		return fmt.Errorf("name state %q of %q: %w", "rejected", eoTaskTypeKey, err)
	}
	roles, err := eoPilotTransitionRoles(tx)
	if err != nil {
		return err
	}
	var from []models.WorkflowState
	if err := tx.Where("workflow_id = ? AND code IN ?", wf.ID, []string{"open", "in_progress", "completed"}).Find(&from).Error; err != nil {
		return fmt.Errorf("read states of %q: %w", eoTaskTypeKey, err)
	}
	if len(from) == 0 {
		return fmt.Errorf("workflow of %q has no open, in progress or completed state", eoTaskTypeKey)
	}
	for n, st := range from {
		spec := eoTransitionSpec{code: eoDDTaskRejectWithPlan, name: "Rejected with its plan", from: st.Code, to: "rejected",
			why: "Run automatically when the task's plan is rejected.", requireComment: true}
		if err := eoSeedPilotTransition(tx, wf.ID, spec, st.ID, rejected, 70+n, roles); err != nil {
			return err
		}
		if err := tx.Model(&models.WorkflowTransition{}).
			Where("workflow_id = ? AND code = ? AND from_state_id = ?", wf.ID, spec.code, st.ID).
			Updates(map[string]any{"name_ar": "مرفوضة مع خطتها", "is_rejection": true}).Error; err != nil {
			return fmt.Errorf("name transition %q: %w", spec.code, err)
		}
	}

	for _, c := range []struct{ typeKey, key, cfg string }{
		{eoTaskTypeKey, "task_plan", eoDDTaskPlanRejectable},
		{eoExecutionPlanTypeKey, "plan_tasks", eoDDPlanTasksRejectCascade},
		{eoDirectiveTypeKey, "completion_rollup", eoDDDirectiveCompletionCounted},
		{eoDirectiveTypeKey, "closure_request", eoDDClosureRequestCounted},
	} {
		if err := eoDDReplaceCapabilityConfig(tx, c.typeKey, c.key, c.cfg); err != nil {
			return err
		}
	}

	task, err := eoDDTypeByKey(tx, eoTaskTypeKey)
	if err != nil {
		return err
	}
	plan, err := eoDDTypeByKey(tx, eoExecutionPlanTypeKey)
	if err != nil {
		return err
	}
	var planRejected models.WorkflowState
	if err := tx.Where("workflow_id = ? AND code = ?", plan.WorkflowID, "rejected").Limit(1).Find(&planRejected).Error; err != nil {
		return fmt.Errorf("read state %q of %q: %w", "rejected", eoExecutionPlanTypeKey, err)
	}
	if planRejected.ID == uuid.Nil {
		return fmt.Errorf("workflow of %q has no state %q", eoExecutionPlanTypeKey, "rejected")
	}
	fromIDs := make([]uuid.UUID, len(from))
	for i := range from {
		fromIDs[i] = from[i].ID
	}
	return tx.Exec(`UPDATE eo_records SET state_id = ?, closed_at = COALESCE(closed_at, NOW()), updated_at = NOW()
		WHERE record_type_id = ? AND deleted_at IS NULL AND state_id IN ?
		AND values->>'parent_plan' IN (SELECT id::text FROM eo_records WHERE record_type_id = ? AND state_id = ? AND deleted_at IS NULL)`,
		rejected, task.ID, fromIDs, plan.ID, planRejected.ID).Error
}

const eoDDTaskProgressDoneFull = `{"decision_type_key":"` + eoDirectiveTypeKey + `","progress_key":"completion_rate",` +
	`"open_states":["active"],"evidence_key":"evidence","full_value":100,"done_transitions":["complete","verify_and_close"]}`

func eoDDTaskDoneAtFull(tx *gorm.DB) error {
	return eoDDReplaceCapabilityConfig(tx, eoTaskTypeKey, "task_progress", eoDDTaskProgressDoneFull)
}

func eoDDCloseReadsRequest(tx *gorm.DB) error {
	var wf models.Workflow
	if err := tx.Where("code = ?", eoWorkflowCode(eoDirectiveTypeKey)).Limit(1).Find(&wf).Error; err != nil {
		return fmt.Errorf("read workflow of %q: %w", eoDirectiveTypeKey, err)
	}
	if wf.ID == uuid.Nil {
		return fmt.Errorf("record type %q has no workflow", eoDirectiveTypeKey)
	}
	var closeIDs []uuid.UUID
	if err := tx.Model(&models.WorkflowTransition{}).Where("workflow_id = ? AND code = ?", wf.ID, "close").
		Pluck("id", &closeIDs).Error; err != nil {
		return fmt.Errorf("read transition %q: %w", "close", err)
	}
	if len(closeIDs) == 0 {
		return nil
	}
	keys := append(append([]string{}, eoDDClosureFieldKeys...), eoDDCompletionEvidenceKey, "closure_notes")
	if err := tx.Where("transition_id IN ? AND field_name IN ?", closeIDs, keys).
		Delete(&models.TransitionFieldChange{}).Error; err != nil {
		return fmt.Errorf("stop asking the closure fields at %q: %w", "close", err)
	}
	return nil
}

const (
	eoDDObstacleActionCode    = "record_action"
	eoDDObstacleReasonOptions = `{"options":[` +
		`{"value":"awaiting_approval","label":"Awaiting approval or decision","label_ar":"بانتظار اعتماد أو قرار"},` +
		`{"value":"resources","label":"Lack of staff or resources","label_ar":"نقص الموظفين أو الموارد"},` +
		`{"value":"budget","label":"Budget or funding","label_ar":"الميزانية أو التمويل"},` +
		`{"value":"other_body","label":"Waiting on another department or entity","label_ar":"بانتظار إدارة أو جهة أخرى"},` +
		`{"value":"technical","label":"Technical issue","label_ar":"مشكلة تقنية"},` +
		`{"value":"scope_change","label":"Change in scope or requirements","label_ar":"تغيير في النطاق أو المتطلبات"},` +
		`{"value":"other","label":"Other","label_ar":"أخرى"}]}`
	eoDDObstacleActionOptions = `{"options":[` +
		`{"value":"accept","label":"Accept","label_ar":"قبول"},` +
		`{"value":"support_provided","label":"Support Provided","label_ar":"تم تقديم الدعم"},` +
		`{"value":"re_dated","label":"Re-dated","label_ar":"إعادة جدولة"},` +
		`{"value":"escalated","label":"Escalated","label_ar":"تم التصعيد"}]}`
	eoDDObstacleLog = `{"closed_states":["closed"],"action_transitions":["` + eoDDObstacleActionCode + `"],` +
		`"action_key":"action_taken","details_key":"office_action","min_details":20}`
	eoDDObstacleParentAssignment = `{"parent_type_key":"` + eoAssignmentTypeKey + `","states":["active","obstacles"],` +
		`"message_key":"eo_obstacle_not_active","wrong_type_message_key":"eo_obstacle_needs_assignment"}`
)

func eoDDObstacleAction(tx *gorm.DB) error {
	obs, err := eoDDTypeByKey(tx, eoObstacleTypeKey)
	if err != nil {
		return err
	}
	var wf models.Workflow
	if err := tx.Where("code = ?", eoWorkflowCode(eoObstacleTypeKey)).Limit(1).Find(&wf).Error; err != nil {
		return fmt.Errorf("read workflow of %q: %w", eoObstacleTypeKey, err)
	}
	if wf.ID == uuid.Nil {
		return fmt.Errorf("record type %q has no workflow", eoObstacleTypeKey)
	}
	closedIDs, err := eoDDStateIDs(tx, eoObstacleTypeKey, "closed")
	if err != nil {
		return err
	}

	_, baseFields, err := eoPilotBase(tx)
	if err != nil {
		return err
	}
	if err := eoDDApplyFields(tx, obs.ID, []eoDDField{{key: "action_taken", label: "Action Taken", labelAr: "الإجراء المتخذ",
		kind: models.EOKindDropdown, provenance: models.EOProvenanceUser, required: models.EORequiredNever,
		config: eoDDObstacleActionOptions}}, nil, baseFields); err != nil {
		return fmt.Errorf("record type %q: %w", eoObstacleTypeKey, err)
	}
	fields := []struct {
		key     string
		updates map[string]any
	}{
		{"delay_reason", map[string]any{"kind": models.EOKindDropdown, "config": datatypes.JSON(eoDDObstacleReasonOptions),
			"required_mode": models.EORequiredAlways}},
		{"blocker_impact", map[string]any{"required_mode": models.EORequiredAlways}},
		{"corrective_action", map[string]any{"required_mode": models.EORequiredAlways, "required_at_state_ids": datatypes.JSON(`[]`)}},
		{"blocker_evidence", map[string]any{"label": "Evidence", "label_ar": "الأدلة"}},
		{"action_taken", map[string]any{"required_mode": models.EORequiredAtState, "required_at_state_ids": closedIDs}},
		{"office_action", map[string]any{"label": "Action Details", "label_ar": "تفاصيل الإجراء",
			"required_mode": models.EORequiredAtState, "required_at_state_ids": closedIDs}},
		{"actioned_by", map[string]any{"required_mode": models.EORequiredAtState, "required_at_state_ids": closedIDs}},
		{"actioned_on", map[string]any{"label": "Action Date", "label_ar": "تاريخ الإجراء",
			"required_mode": models.EORequiredAtState, "required_at_state_ids": closedIDs}},
	}
	for _, f := range fields {
		res := tx.Model(&models.EOFieldDef{}).Where("record_type_id = ? AND key = ?", obs.ID, f.key).Updates(f.updates)
		if res.Error != nil {
			return fmt.Errorf("configure field %s.%s: %w", eoObstacleTypeKey, f.key, res.Error)
		}
		if res.RowsAffected != 1 {
			return fmt.Errorf("record type %q has %d %q fields", eoObstacleTypeKey, res.RowsAffected, f.key)
		}
	}
	var details models.EOFieldDef
	if err := tx.Where("record_type_id = ? AND key = ?", obs.ID, "office_action").Limit(1).Find(&details).Error; err != nil {
		return fmt.Errorf("read field %q: %w", "office_action", err)
	}
	if err := eoDDInsertAfter(tx, obs.ID, details.SortOrder-1, "action_taken"); err != nil {
		return err
	}
	if err := tx.Where("record_type_id = ? AND key = ?", obs.ID, "obstacles_exist").Delete(&models.EOFieldDef{}).Error; err != nil {
		return fmt.Errorf("retire %s.%s: %w", eoObstacleTypeKey, "obstacles_exist", err)
	}

	var closing models.WorkflowTransition
	if err := tx.Preload("AllowedRoles").Where("workflow_id = ? AND code = ?", wf.ID, "close").Limit(1).Find(&closing).Error; err != nil {
		return fmt.Errorf("read transition %q of %q: %w", "close", eoObstacleTypeKey, err)
	}
	roles := closing.AllowedRoles
	if len(roles) == 0 {
		if roles, err = eoPilotTransitionRoles(tx); err != nil {
			return err
		}
	}
	states := map[string]uuid.UUID{}
	for _, code := range []string{"open", "action_proposed", "actioned", "closed"} {
		var st models.WorkflowState
		if err := tx.Where("workflow_id = ? AND code = ?", wf.ID, code).Limit(1).Find(&st).Error; err != nil {
			return fmt.Errorf("read state %q of %q: %w", code, eoObstacleTypeKey, err)
		}
		if st.ID == uuid.Nil {
			return fmt.Errorf("workflow of %q has no state %q", eoObstacleTypeKey, code)
		}
		states[code] = st.ID
	}
	if err := tx.Model(&models.WorkflowTransition{}).
		Where("workflow_id = ? AND code IN ?", wf.ID, []string{"propose_action", "take_action", "close"}).
		Update("is_active", false).Error; err != nil {
		return fmt.Errorf("switch off the old steps of %q: %w", eoObstacleTypeKey, err)
	}
	for n, from := range []string{"open", "action_proposed", "actioned"} {
		spec := eoTransitionSpec{code: eoDDObstacleActionCode, name: "Record Corrective Action", from: from, to: "closed",
			why: "FR-21: the Executive Office's action closes the obstacle.", requireComment: true}
		if err := eoSeedPilotTransition(tx, wf.ID, spec, states[from], states["closed"], 20+n, roles); err != nil {
			return err
		}
	}
	if err := tx.Model(&models.WorkflowTransition{}).Where("workflow_id = ? AND code = ?", wf.ID, eoDDObstacleActionCode).
		Update("name_ar", "تسجيل الإجراء التصحيحي").Error; err != nil {
		return fmt.Errorf("name transition %q: %w", eoDDObstacleActionCode, err)
	}
	if err := eoDDDeclareFieldChanges(tx, eoObstacleTypeKey, eoDDObstacleActionCode,
		"action_taken", "office_action", "actioned_by", "actioned_on", "resolved_on"); err != nil {
		return err
	}
	if err := tx.Model(&models.TransitionFieldChange{}).
		Where("field_name = ? AND transition_id IN (SELECT id FROM workflow_transitions WHERE workflow_id = ? AND code = ?)",
			"action_taken", wf.ID, eoDDObstacleActionCode).
		Update("is_required", true).Error; err != nil {
		return fmt.Errorf("require %q: %w", "action_taken", err)
	}

	if err := eoDDReplaceCapabilityConfig(tx, eoObstacleTypeKey, "parent_state", eoDDObstacleParentAssignment); err != nil {
		return err
	}
	_, _, err = eoAddCapability(tx, eoObstacleTypeKey, "obstacle_log", eoDDObstacleLog)
	return err
}

const eoDDObstacleTypeOptions = `{"options":[` +
	`{"value":"obstacle","label":"Obstacle","label_ar":"معوق"},` +
	`{"value":"set_back","label":"Set back","label_ar":"تعثر"}]}`

func eoDDObstacleType(tx *gorm.DB) error {
	obs, err := eoDDTypeByKey(tx, eoObstacleTypeKey)
	if err != nil {
		return err
	}
	_, baseFields, err := eoPilotBase(tx)
	if err != nil {
		return err
	}
	if err := eoDDApplyFields(tx, obs.ID, []eoDDField{{key: "obstacle_type", label: "Obstacle Type", labelAr: "نوع المعوق",
		kind: models.EOKindDropdown, provenance: models.EOProvenanceUser, required: models.EORequiredAlways,
		config: eoDDObstacleTypeOptions}}, nil, baseFields); err != nil {
		return fmt.Errorf("record type %q: %w", eoObstacleTypeKey, err)
	}
	var reason models.EOFieldDef
	if err := tx.Where("record_type_id = ? AND key = ?", obs.ID, "delay_reason").Limit(1).Find(&reason).Error; err != nil {
		return fmt.Errorf("read field %q: %w", "delay_reason", err)
	}
	if err := eoDDInsertAfter(tx, obs.ID, reason.SortOrder-1, "obstacle_type"); err != nil {
		return err
	}
	if err := tx.Exec(`UPDATE eo_records SET values = COALESCE(values, '{}'::jsonb) || '{"obstacle_type":"obstacle"}'::jsonb
		WHERE record_type_id = ? AND deleted_at IS NULL AND closed_at IS NULL AND COALESCE(values->>'obstacle_type', '') = ''`, obs.ID).Error; err != nil {
		return fmt.Errorf("set the type of open obstacles: %w", err)
	}
	return nil
}

const (
	eoDDAssignmentStepActors = `{"steps":[{"transition":"confirm_receipt","body_keys":["assigned_body"]}],"denied_roles":["executive_office"]}`
	eoDDDirectiveStepActors  = `{"steps":[{"transition":"request_closure","body_keys":["owning_body_id"],` +
		`"child_type_key":"` + eoAssignmentTypeKey + `","child_body_key":"assigned_body"}],"denied_roles":["executive_office"]}`
)

func eoDDDepartmentSteps(tx *gorm.DB) error {
	if _, _, err := eoAddCapability(tx, eoAssignmentTypeKey, "step_actors", eoDDAssignmentStepActors); err != nil {
		return err
	}
	_, _, err := eoAddCapability(tx, eoDirectiveTypeKey, "step_actors", eoDDDirectiveStepActors)
	return err
}

const eoDDTaskProgressStartFirst = `{"decision_type_key":"` + eoDirectiveTypeKey + `","progress_key":"completion_rate",` +
	`"open_states":["active"],"entry_states":["in_progress"],"not_started_states":["open"],"evidence_key":"evidence","full_value":100,"done_transitions":["complete","verify_and_close"]}`

func eoDDTaskStartFirst(tx *gorm.DB) error {
	task, err := eoDDTypeByKey(tx, eoTaskTypeKey)
	if err != nil {
		return err
	}
	for key, help := range map[string][2]string{
		"completion_rate": {"A whole number from 0 to 100, updated while the task is In progress and the decision is Active.",
			"عدد صحيح من 0 إلى 100، يحدَّث عندما تكون المهمة قيد التنفيذ والقرار جارياً."},
		"evidence": {"Added while the task is In progress. Needed before Actual % can reach 100.",
			"تضاف عندما تكون المهمة قيد التنفيذ، وهي مطلوبة قبل أن تصل النسبة الفعلية إلى 100."},
	} {
		if err := tx.Model(&models.EOFieldDef{}).Where("record_type_id = ? AND key = ? AND deleted_at IS NULL", task.ID, key).
			Updates(map[string]any{"help_text": help[0], "help_text_ar": help[1]}).Error; err != nil {
			return fmt.Errorf("describe %s.%s: %w", eoTaskTypeKey, key, err)
		}
	}
	return eoDDReplaceCapabilityConfig(tx, eoTaskTypeKey, "task_progress", eoDDTaskProgressStartFirst)
}

func eoDDTaskStartsWork(tx *gorm.DB) error {
	rollup := strings.Replace(eoDDDirectiveRollupPlanStart, `"plan_start_delegate_key":"assigned_user_id"`,
		`"plan_start_delegate_key":"assigned_user_id","plan_start_task_states":["in_progress"]`, 1)
	if rollup == eoDDDirectiveRollupPlanStart {
		return fmt.Errorf("status_rollup config of %q has no plan_start_delegate_key", eoDirectiveTypeKey)
	}
	return eoDDReplaceCapabilityConfig(tx, eoDirectiveTypeKey, "status_rollup", rollup)
}

const eoDDReceiptOwnerStepActors = `{"steps":[{"transition":"confirm_receipt","owner_key":"supporting_user","body_keys":["assigned_body"]}],"denied_roles":["executive_office"]}`

func eoDDReceiptOwner(tx *gorm.DB) error {
	return eoDDReplaceCapabilityConfig(tx, eoAssignmentTypeKey, "step_actors", eoDDReceiptOwnerStepActors)
}

const eoDDTaskOwnerOnlyConfig = `{"owner_key":"owner","transitions":["start","report_non_cooperation"],` +
	`"plan_key":"parent_plan","plan_prepared_states":["draft"],"parent_body_key":"assigned_body","unowned_roles":["executive_office","admin"]}`

func eoDDTaskOwnerOnly(tx *gorm.DB) error {
	_, _, err := eoAddCapability(tx, eoTaskTypeKey, "owner_only", eoDDTaskOwnerOnlyConfig)
	return err
}

const (
	eoDDNotVerifiedCode   = "mark_not_verified"
	eoDDReviewResultKey   = "verification_result"
	eoDDReviewNoteKey     = "verification_note"
	eoDDReviewResultNames = `{"options":[` +
		`{"value":"verified","label":"Verified","label_ar":"تم التحقق"},` +
		`{"value":"not_verified","label":"Not Verified","label_ar":"لم يتم التحقق"}]}`
	eoDDClosureReviewConfig = `{"review_states":["completed"],"verify_transitions":["verify"],"fail_transitions":["` + eoDDNotVerifiedCode + `"],` +
		`"reopen_transitions":["reject"],"done_transitions":["complete"],"result_key":"` + eoDDReviewResultKey + `","note_key":"` + eoDDReviewNoteKey + `",` +
		`"stamp_keys":["verified_by","verified_on"]}`
)

func eoDDClosureReview(tx *gorm.DB) error {
	asg, err := eoDDTypeByKey(tx, eoAssignmentTypeKey)
	if err != nil {
		return err
	}
	_, baseFields, err := eoPilotBase(tx)
	if err != nil {
		return err
	}
	if err := eoDDApplyFields(tx, asg.ID, []eoDDField{
		{key: "implementation_outcome", label: "Outcome Statement", labelAr: "بيان النتائج",
			kind: models.EOKindLongText, provenance: models.EOProvenanceUser, required: models.EORequiredNever,
			help: "Asked when the assignment is marked completed.", helpAr: "يُطلب عند تحديد التكليف كمكتمل."},
		{key: "final_deliverables", label: "Final Deliverables", labelAr: "المخرجات النهائية",
			kind: models.EOKindLongText, provenance: models.EOProvenanceUser, required: models.EORequiredNever,
			help: "Asked when the assignment is marked completed.", helpAr: "تُطلب عند تحديد التكليف كمكتمل."},
		{key: eoDDReviewResultKey, label: "Verification", labelAr: "التحقق",
			kind: models.EOKindDropdown, provenance: models.EOProvenanceAuto, required: models.EORequiredNever, config: eoDDReviewResultNames},
		{key: eoDDReviewNoteKey, label: "Verification Note", labelAr: "ملاحظة التحقق",
			kind: models.EOKindLongText, provenance: models.EOProvenanceAuto, required: models.EORequiredNever},
	}, nil, baseFields); err != nil {
		return fmt.Errorf("record type %q: %w", eoAssignmentTypeKey, err)
	}
	var rate models.EOFieldDef
	if err := tx.Where("record_type_id = ? AND key = ?", asg.ID, "completion_rate").Limit(1).Find(&rate).Error; err != nil {
		return fmt.Errorf("read field %q: %w", "completion_rate", err)
	}
	for i, key := range []string{"implementation_outcome", "final_deliverables"} {
		if err := eoDDInsertAfter(tx, asg.ID, rate.SortOrder+i, key); err != nil {
			return err
		}
	}
	var stamp models.EOFieldDef
	if err := tx.Where("record_type_id = ? AND key = ?", asg.ID, "verified_on").Limit(1).Find(&stamp).Error; err != nil {
		return fmt.Errorf("read field %q: %w", "verified_on", err)
	}
	for i, key := range []string{eoDDReviewResultKey, eoDDReviewNoteKey} {
		if err := eoDDInsertAfter(tx, asg.ID, stamp.SortOrder+i, key); err != nil {
			return err
		}
	}

	doneKeys := []string{"implementation_outcome", "final_deliverables", "evidence"}
	if err := eoDDDeclareFieldChanges(tx, eoAssignmentTypeKey, "complete", doneKeys...); err != nil {
		return err
	}
	var asgWF, dirWF models.Workflow
	if err := tx.Where("code = ?", eoWorkflowCode(eoAssignmentTypeKey)).Limit(1).Find(&asgWF).Error; err != nil {
		return fmt.Errorf("read workflow of %q: %w", eoAssignmentTypeKey, err)
	}
	if err := tx.Where("code = ?", eoWorkflowCode(eoDirectiveTypeKey)).Limit(1).Find(&dirWF).Error; err != nil {
		return fmt.Errorf("read workflow of %q: %w", eoDirectiveTypeKey, err)
	}
	if asgWF.ID == uuid.Nil || dirWF.ID == uuid.Nil {
		return fmt.Errorf("the assignment or decision workflow is missing")
	}
	if err := tx.Model(&models.TransitionFieldChange{}).
		Where("field_name IN ? AND transition_id IN (SELECT id FROM workflow_transitions WHERE workflow_id = ? AND code = ?)", doneKeys, asgWF.ID, "complete").
		Update("is_required", true).Error; err != nil {
		return fmt.Errorf("require the outcome of an assignment at %q: %w", "complete", err)
	}

	states := map[string]uuid.UUID{}
	for _, code := range []string{"completed", "verified"} {
		var st models.WorkflowState
		if err := tx.Where("workflow_id = ? AND code = ?", asgWF.ID, code).Limit(1).Find(&st).Error; err != nil {
			return fmt.Errorf("read state %q of %q: %w", code, eoAssignmentTypeKey, err)
		}
		if st.ID == uuid.Nil {
			return fmt.Errorf("workflow of %q has no state %q", eoAssignmentTypeKey, code)
		}
		states[code] = st.ID
	}
	var verify models.WorkflowTransition
	if err := tx.Preload("AllowedRoles").Where("workflow_id = ? AND code = ?", asgWF.ID, "verify").Limit(1).Find(&verify).Error; err != nil {
		return fmt.Errorf("read transition %q of %q: %w", "verify", eoAssignmentTypeKey, err)
	}
	roles := verify.AllowedRoles
	if len(roles) == 0 {
		if roles, err = eoPilotTransitionRoles(tx); err != nil {
			return err
		}
	}
	for i, from := range []string{"completed", "verified"} {
		spec := eoTransitionSpec{code: eoDDNotVerifiedCode, name: "Not Verified", from: from, to: "completed",
			why: "FR-26: the outcome or evidence of this assignment does not satisfy the Office.", requireComment: true}
		if err := eoSeedPilotTransition(tx, asgWF.ID, spec, states[from], states["completed"], 30+i, roles); err != nil {
			return err
		}
	}
	for _, n := range []struct {
		wf             uuid.UUID
		code, name, ar string
	}{
		{asgWF.ID, "verify", "Verified", "تم التحقق"},
		{asgWF.ID, eoDDNotVerifiedCode, "Not Verified", "لم يتم التحقق"},
		{dirWF.ID, "close", "Approve Closure", "اعتماد الإغلاق"},
	} {
		if err := tx.Model(&models.WorkflowTransition{}).Where("workflow_id = ? AND code = ?", n.wf, n.code).
			Updates(map[string]any{"name": n.name, "name_ar": n.ar}).Error; err != nil {
			return fmt.Errorf("name transition %q: %w", n.code, err)
		}
	}
	if _, _, err := eoAddCapability(tx, eoAssignmentTypeKey, "closure_review", eoDDClosureReviewConfig); err != nil {
		return err
	}

	request := strings.Replace(eoDDClosureRequestCounted, `{"transitions":`,
		`{"assignment_done_states":["completed","verified"],"reject_transitions":["reject_closure"],"min_reason":20,"transitions":`, 1)
	if request == eoDDClosureRequestCounted {
		return fmt.Errorf("closure_request config of %q has no transitions", eoDirectiveTypeKey)
	}
	if err := eoDDReplaceCapabilityConfig(tx, eoDirectiveTypeKey, "closure_request", request); err != nil {
		return err
	}
	rollup := strings.Replace(eoDDDirectiveRollupPlanStart, `"plan_start_delegate_key":"assigned_user_id"`,
		`"plan_start_delegate_key":"assigned_user_id","plan_start_task_states":["in_progress"],"rework_transition":"rework"`, 1)
	if rollup == eoDDDirectiveRollupPlanStart {
		return fmt.Errorf("status_rollup config of %q has no plan_start_delegate_key", eoDirectiveTypeKey)
	}
	return eoDDReplaceCapabilityConfig(tx, eoDirectiveTypeKey, "status_rollup", rollup)
}

func eoDDWorkflowID(tx *gorm.DB, typeKey string) (uuid.UUID, error) {
	var wf models.Workflow
	if err := tx.Where("code = ?", eoWorkflowCode(typeKey)).Limit(1).Find(&wf).Error; err != nil {
		return uuid.Nil, fmt.Errorf("read workflow of %q: %w", typeKey, err)
	}
	if wf.ID == uuid.Nil {
		return uuid.Nil, fmt.Errorf("record type %q has no workflow", typeKey)
	}
	return wf.ID, nil
}

func eoDDWorkflowStateID(tx *gorm.DB, wfID uuid.UUID, code string) (uuid.UUID, error) {
	var st models.WorkflowState
	if err := tx.Where("workflow_id = ? AND code = ?", wfID, code).Limit(1).Find(&st).Error; err != nil {
		return uuid.Nil, fmt.Errorf("read state %q: %w", code, err)
	}
	if st.ID == uuid.Nil {
		return uuid.Nil, fmt.Errorf("workflow %s has no state %q", wfID, code)
	}
	return st.ID, nil
}

func eoDDAssignmentDone(tx *gorm.DB) error {
	asg, err := eoDDTypeByKey(tx, eoAssignmentTypeKey)
	if err != nil {
		return err
	}
	wfID, err := eoDDWorkflowID(tx, eoAssignmentTypeKey)
	if err != nil {
		return err
	}
	completed, err := eoDDWorkflowStateID(tx, wfID, "completed")
	if err != nil {
		return err
	}
	if err := tx.Model(&models.WorkflowState{}).Where("id = ?", completed).Update("state_type", eoStateTerminal).Error; err != nil {
		return fmt.Errorf("close state %q of %q: %w", "completed", eoAssignmentTypeKey, err)
	}
	if err := tx.Model(&models.WorkflowTransition{}).
		Where("workflow_id = ? AND code IN ?", wfID, []string{"verify", eoDDNotVerifiedCode}).
		Update("is_active", false).Error; err != nil {
		return fmt.Errorf("switch off the verification of %q: %w", eoAssignmentTypeKey, err)
	}
	if err := tx.Model(&models.WorkflowTransition{}).Where("workflow_id = ? AND code = ?", wfID, "reject").
		Updates(map[string]any{"name": "Reopen", "name_ar": "إعادة فتح"}).Error; err != nil {
		return fmt.Errorf("name transition %q: %w", "reject", err)
	}
	if err := tx.Model(&models.EOLinkType{}).Where("key = ?", eoTaskLinkKey).
		Update("blocks_parent_closure", false).Error; err != nil {
		return fmt.Errorf("stop %q from blocking closure: %w", eoTaskLinkKey, err)
	}
	review := strings.Replace(eoDDClosureReviewConfig, `"stamp_keys":`,
		`"task_type_key":"`+eoTaskTypeKey+`","task_progress_key":"completion_rate","task_full_value":100,"task_skip_states":["rejected"],"stamp_keys":`, 1)
	if review == eoDDClosureReviewConfig {
		return fmt.Errorf("closure_review config of %q has no stamp_keys", eoAssignmentTypeKey)
	}
	if err := eoDDReplaceCapabilityConfig(tx, eoAssignmentTypeKey, "closure_review", review); err != nil {
		return err
	}
	request := strings.Replace(eoDDClosureRequestCounted, `{"transitions":`,
		`{"assignment_done_states":["completed","verified"],"reject_transitions":["reject_closure"],"min_reason":20,`+
			`"close_transitions":["close"],"task_close_transition":"verify_and_close","transitions":`, 1)
	if request == eoDDClosureRequestCounted {
		return fmt.Errorf("closure_request config of %q has no transitions", eoDirectiveTypeKey)
	}
	if err := eoDDReplaceCapabilityConfig(tx, eoDirectiveTypeKey, "closure_request", request); err != nil {
		return err
	}
	if err := tx.Exec(`UPDATE eo_records SET closed_at = updated_at
		WHERE record_type_id = ? AND state_id = ? AND closed_at IS NULL AND deleted_at IS NULL`, asg.ID, completed).Error; err != nil {
		return fmt.Errorf("close the completed assignments: %w", err)
	}
	return nil
}

func eoDDPlanSamePlan(tx *gorm.DB) error {
	plan, err := eoDDTypeByKey(tx, eoExecutionPlanTypeKey)
	if err != nil {
		return err
	}
	task, err := eoDDTypeByKey(tx, eoTaskTypeKey)
	if err != nil {
		return err
	}
	planWF, err := eoDDWorkflowID(tx, eoExecutionPlanTypeKey)
	if err != nil {
		return err
	}
	taskWF, err := eoDDWorkflowID(tx, eoTaskTypeKey)
	if err != nil {
		return err
	}
	planRejected, err := eoDDWorkflowStateID(tx, planWF, "rejected")
	if err != nil {
		return err
	}
	planSubmitted, err := eoDDWorkflowStateID(tx, planWF, "submitted")
	if err != nil {
		return err
	}
	taskRejected, err := eoDDWorkflowStateID(tx, taskWF, "rejected")
	if err != nil {
		return err
	}
	taskOpen, err := eoDDWorkflowStateID(tx, taskWF, "open")
	if err != nil {
		return err
	}

	if err := tx.Model(&models.WorkflowState{}).Where("id = ?", planRejected).Update("state_type", eoStateNormal).Error; err != nil {
		return fmt.Errorf("reopen state %q of %q: %w", "rejected", eoExecutionPlanTypeKey, err)
	}
	if err := tx.Model(&models.WorkflowState{}).Where("id = ?", planSubmitted).
		Updates(map[string]any{"name": "Send to Approve the Plan", "name_ar": "إرسال لاعتماد الخطة"}).Error; err != nil {
		return fmt.Errorf("name state %q of %q: %w", "submitted", eoExecutionPlanTypeKey, err)
	}
	res := tx.Model(&models.WorkflowTransition{}).Where("workflow_id = ? AND code = ?", planWF, "resubmit").
		Updates(map[string]any{"is_active": true, "name": "Resubmit", "name_ar": "إعادة التقديم"})
	if res.Error != nil {
		return fmt.Errorf("switch on transition %q of %q: %w", "resubmit", eoExecutionPlanTypeKey, res.Error)
	}
	if res.RowsAffected != 1 {
		return fmt.Errorf("workflow of %q has %d %q transitions", eoExecutionPlanTypeKey, res.RowsAffected, "resubmit")
	}

	taskPlan := eoDDTaskPlanRejectable
	for _, r := range [][2]string{
		{`"rejected_states":["rejected"],`, ``},
		{`"locked_states":["submitted","approved","rejected","closed"]`, `"locked_states":["submitted","approved","closed"]`},
	} {
		next := strings.Replace(taskPlan, r[0], r[1], 1)
		if next == taskPlan {
			return fmt.Errorf("task_plan config of %q has no %s", eoTaskTypeKey, r[0])
		}
		taskPlan = next
	}
	planVersion := strings.Replace(eoDDPlanVersionResubmit, `"redo_states":`, `"redo_transitions":["resubmit"],"redo_states":`, 1)
	planTasks := strings.Replace(eoDDPlanTasksResubmit, `"min_reason":20`,
		`"min_reason":20,"frozen_states":["submitted"],"frozen_message_keys":{"submitted":"eo_plan_frozen_submitted"}`, 1)
	planParent := strings.Replace(eoDDPlanParentStateAdding, `"eo_plan_only_in_plan_adding"`, `"eo_plan_one_per_decision"`, 1)
	owner := strings.Replace(eoDDTaskOwnerOnlyConfig, `"plan_prepared_states":["draft"]`, `"plan_prepared_states":["draft","rejected"]`, 1)
	if planVersion == eoDDPlanVersionResubmit || planTasks == eoDDPlanTasksResubmit || planParent == eoDDPlanParentStateAdding || owner == eoDDTaskOwnerOnlyConfig {
		return fmt.Errorf("a plan resubmission config could not be extended")
	}
	for _, c := range []struct{ typeKey, key, cfg string }{
		{eoExecutionPlanTypeKey, "plan_version", planVersion},
		{eoExecutionPlanTypeKey, "plan_tasks", planTasks},
		{eoExecutionPlanTypeKey, "parent_state", planParent},
		{eoTaskTypeKey, "task_plan", taskPlan},
		{eoTaskTypeKey, "owner_only", owner},
	} {
		if err := eoDDReplaceCapabilityConfig(tx, c.typeKey, c.key, c.cfg); err != nil {
			return err
		}
	}

	if err := tx.Exec(`UPDATE eo_records SET closed_at = NULL
		WHERE record_type_id = ? AND state_id = ? AND deleted_at IS NULL AND COALESCE(values->>'is_active', 'true') <> 'false'`,
		plan.ID, planRejected).Error; err != nil {
		return fmt.Errorf("reopen the rejected plans: %w", err)
	}
	if err := tx.Exec(`UPDATE eo_records t SET closed_at = NULL, state_id = COALESCE((
			SELECT h.from_state_id FROM eo_record_history h JOIN workflow_transitions w ON w.id = h.transition_id
			WHERE h.record_id = t.id AND w.code = ? ORDER BY h.created_at DESC LIMIT 1), ?)
		WHERE t.record_type_id = ? AND t.state_id = ? AND t.deleted_at IS NULL
		AND t.values->>'parent_plan' IN (SELECT id::text FROM eo_records
			WHERE record_type_id = ? AND state_id = ? AND deleted_at IS NULL AND COALESCE(values->>'is_active', 'true') <> 'false')`,
		eoDDTaskRejectWithPlan, taskOpen, task.ID, taskRejected, plan.ID, planRejected).Error; err != nil {
		return fmt.Errorf("reopen the tasks of the rejected plans: %w", err)
	}
	return nil
}

func eoDDClosureRejectKeeps(tx *gorm.DB) error {
	rollup := eoDDDirectiveRollupPlanStart
	for _, r := range [][2]string{
		{`"plan_start_delegate_key":"assigned_user_id"`,
			`"plan_start_delegate_key":"assigned_user_id","plan_start_task_states":["in_progress"],"rework_transition":"rework"`},
		{`"reopen_states":["completed"],"child_reopen_transition":"reject",`, ``},
	} {
		next := strings.Replace(rollup, r[0], r[1], 1)
		if next == rollup {
			return fmt.Errorf("status_rollup config of %q has no %s", eoDirectiveTypeKey, r[0])
		}
		rollup = next
	}
	return eoDDReplaceCapabilityConfig(tx, eoDirectiveTypeKey, "status_rollup", rollup)
}

func eoDDAssignmentReopenRetired(tx *gorm.DB) error {
	wfID, err := eoDDWorkflowID(tx, eoAssignmentTypeKey)
	if err != nil {
		return err
	}
	if err := tx.Model(&models.WorkflowTransition{}).Where("workflow_id = ? AND code = ?", wfID, "reject").
		Update("is_active", false).Error; err != nil {
		return fmt.Errorf("switch off transition %q of %q: %w", "reject", eoAssignmentTypeKey, err)
	}
	return nil
}

func eoDDTaskClosesAtFull(tx *gorm.DB) error {
	task, err := eoDDTypeByKey(tx, eoTaskTypeKey)
	if err != nil {
		return err
	}
	progress := strings.Replace(eoDDTaskProgressStartFirst, `"full_value":100,`, `"full_value":100,"close_transition":"verify_and_close",`, 1)
	if progress == eoDDTaskProgressStartFirst {
		return fmt.Errorf("task_progress config of %q has no full_value", eoTaskTypeKey)
	}
	if err := eoDDReplaceCapabilityConfig(tx, eoTaskTypeKey, "task_progress", progress); err != nil {
		return err
	}
	review := strings.Replace(eoDDClosureReviewConfig, `"stamp_keys":`,
		`"task_type_key":"`+eoTaskTypeKey+`","task_progress_key":"completion_rate","task_full_value":100,`+
			`"task_skip_states":["rejected"],"task_done_states":["closed"],"stamp_keys":`, 1)
	if review == eoDDClosureReviewConfig {
		return fmt.Errorf("closure_review config of %q has no stamp_keys", eoAssignmentTypeKey)
	}
	if err := eoDDReplaceCapabilityConfig(tx, eoAssignmentTypeKey, "closure_review", review); err != nil {
		return err
	}
	if err := tx.Model(&models.EOFieldDef{}).Where("record_type_id = ? AND key = ? AND deleted_at IS NULL", task.ID, "completion_rate").
		Updates(map[string]any{
			"help_text":    "A whole number from 0 to 100, updated while the task is In progress and the decision is Active. Saving 100 closes the task.",
			"help_text_ar": "عدد صحيح من 0 إلى 100، يحدَّث عندما تكون المهمة قيد التنفيذ والقرار جارياً. حفظ 100 يغلق المهمة.",
		}).Error; err != nil {
		return fmt.Errorf("describe %s.%s: %w", eoTaskTypeKey, "completion_rate", err)
	}
	if err := tx.Model(&models.EOFieldDef{}).Where("record_type_id = ? AND key = ? AND deleted_at IS NULL", task.ID, "verified_by").
		Updates(map[string]any{"required_mode": models.EORequiredNever, "required_at_state_ids": datatypes.JSON(`[]`)}).Error; err != nil {
		return fmt.Errorf("stop requiring %s.%s: %w", eoTaskTypeKey, "verified_by", err)
	}

	wfID, err := eoDDWorkflowID(tx, eoTaskTypeKey)
	if err != nil {
		return err
	}
	closed, err := eoDDWorkflowStateID(tx, wfID, "closed")
	if err != nil {
		return err
	}
	if err := tx.Exec(`UPDATE eo_records SET state_id = ?, closed_at = COALESCE(closed_at, updated_at)
		WHERE record_type_id = ? AND deleted_at IS NULL AND values->>'completion_rate' ~ '^100([.]0+){0,1}$'
		AND state_id IN (SELECT id FROM workflow_states WHERE workflow_id = ? AND code = 'in_progress')`,
		closed, task.ID, wfID).Error; err != nil {
		return fmt.Errorf("close the tasks at 100%%: %w", err)
	}
	return nil
}

const (
	eoDDAssignmentOwnerStepActors = `{"steps":[{"transition":"confirm_receipt","owner_key":"supporting_user","body_keys":["assigned_body"]},` +
		`{"transition":"activate","owner_key":"supporting_user","body_keys":["assigned_body"]},` +
		`{"transition":"complete","owner_key":"supporting_user","body_keys":["assigned_body"]}],"denied_roles":["executive_office"]}`
	eoDDAssignmentOwnerOnlyConfig = `{"owner_key":"supporting_user","body_key":"assigned_body","editor_roles":["executive_office","admin"]}`
)

func eoDDAssignmentOwnerOnly(tx *gorm.DB) error {
	if err := eoDDReplaceCapabilityConfig(tx, eoAssignmentTypeKey, "step_actors", eoDDAssignmentOwnerStepActors); err != nil {
		return err
	}
	_, _, err := eoAddCapability(tx, eoAssignmentTypeKey, "owner_only", eoDDAssignmentOwnerOnlyConfig)
	return err
}

func eoDDExtendCapabilityConfig(tx *gorm.DB, typeKey, capKey string, change func(map[string]any) error) error {
	ty, err := eoDDTypeByKey(tx, typeKey)
	if err != nil {
		return err
	}
	var caps []struct {
		Key    string         `json:"key"`
		Config map[string]any `json:"config"`
	}
	if err := json.Unmarshal(ty.Capabilities, &caps); err != nil {
		return fmt.Errorf("%s capabilities do not decode: %w", typeKey, err)
	}
	for _, c := range caps {
		if c.Key != capKey {
			continue
		}
		if c.Config == nil {
			c.Config = map[string]any{}
		}
		if err := change(c.Config); err != nil {
			return err
		}
		raw, err := json.Marshal(c.Config)
		if err != nil {
			return fmt.Errorf("encode %s config of %s: %w", capKey, typeKey, err)
		}
		return eoDDReplaceCapabilityConfig(tx, typeKey, capKey, string(raw))
	}
	return fmt.Errorf("%s has no %s capability to update", typeKey, capKey)
}

func eoDDPlanAlreadyAssigned(tx *gorm.DB) error {
	if err := eoDDExtendCapabilityConfig(tx, eoDirectiveTypeKey, "status_rollup", func(conf map[string]any) error {
		conf["plan_start_already_assigned"] = true
		return nil
	}); err != nil {
		return err
	}
	dir, err := eoDDTypeByKey(tx, eoDirectiveTypeKey)
	if err != nil {
		return err
	}
	plan, err := eoDDTypeByKey(tx, eoExecutionPlanTypeKey)
	if err != nil {
		return err
	}
	task, err := eoDDTypeByKey(tx, eoTaskTypeKey)
	if err != nil {
		return err
	}
	wfID, err := eoDDWorkflowID(tx, eoDirectiveTypeKey)
	if err != nil {
		return err
	}
	planWfID, err := eoDDWorkflowID(tx, eoExecutionPlanTypeKey)
	if err != nil {
		return err
	}
	approved, err := eoDDWorkflowStateID(tx, planWfID, "approved")
	if err != nil {
		return err
	}
	var step models.WorkflowTransition
	if err := tx.Where("workflow_id = ? AND code = ? AND is_active = ?", wfID, "start_execution", true).Limit(1).Find(&step).Error; err != nil {
		return fmt.Errorf("read transition %q: %w", "start_execution", err)
	}
	if step.ID == uuid.Nil {
		return fmt.Errorf("workflow of %q has no transition %q", eoDirectiveTypeKey, "start_execution")
	}
	var ids []uuid.UUID
	if err := tx.Raw(`SELECT d.id FROM eo_records d
		WHERE d.record_type_id = ? AND d.state_id = ? AND d.deleted_at IS NULL AND EXISTS (
			SELECT 1 FROM eo_records p WHERE p.record_type_id = ? AND p.parent_record_id = d.id AND p.state_id = ?
			AND p.deleted_at IS NULL AND COALESCE(p.values->>'is_active', 'true') <> 'false'
			AND (d.assigned_user_id IS NOT NULL OR EXISTS (
				SELECT 1 FROM eo_records t WHERE t.record_type_id = ? AND t.deleted_at IS NULL
				AND (t.values->>'parent_plan' = p.id::text OR t.parent_record_id = p.id)
				AND COALESCE(t.values->>'owner', '') <> '')))`,
		dir.ID, step.FromStateID, plan.ID, approved, task.ID).Scan(&ids).Error; err != nil {
		return fmt.Errorf("find the decisions whose plan is already assigned: %w", err)
	}
	for _, id := range ids {
		if err := tx.Model(&models.EORecord{}).Where("id = ? AND record_type_id = ?", id, dir.ID).
			Update("state_id", step.ToStateID).Error; err != nil {
			return fmt.Errorf("move decision %s to Active: %w", id, err)
		}
		if err := tx.Create(&models.EORecordHistory{RecordID: id, RecordTypeID: dir.ID, TransitionID: &step.ID,
			FromStateID: &step.FromStateID, ToStateID: &step.ToStateID, IsSystemAction: true,
			Comment: "Set automatically: the approved plan was already assigned."}).Error; err != nil {
			return fmt.Errorf("record the move of decision %s: %w", id, err)
		}
	}
	return nil
}

func eoDDPeopleOnCreate(tx *gorm.DB) error {
	dir, err := eoDDTypeByKey(tx, eoDirectiveTypeKey)
	if err != nil {
		return err
	}
	if err := eoDDApplyFields(tx, dir.ID, []eoDDField{{key: "point_of_contact", label: "Point of Contact", labelAr: "منسق الجهة",
		kind: models.EOKindUser, provenance: models.EOProvenanceUser, required: models.EORequiredNever,
		help:   "The unit's contact person. Copied to the primary assignment and can be changed when receipt is confirmed.",
		helpAr: "منسق الوحدة. ينسخ إلى التكليف الرئيسي ويمكن تغييره عند تأكيد الاستلام."}}, nil, nil); err != nil {
		return err
	}
	for key, updates := range map[string]map[string]any{
		"point_of_contact": {"sort_order": 111},
		"org_unit_manager": {"label": "Decision/Directive Owner", "label_ar": "مالك القرار/التوجيه"},
		"assigned_user_id": {
			"help_text":    "The person the work is delegated to. Optional; it can also be set later.",
			"help_text_ar": "الشخص المفوض بالعمل. اختياري ويمكن تحديده لاحقاً."},
	} {
		if err := tx.Model(&models.EOFieldDef{}).Where("record_type_id = ? AND key = ?", dir.ID, key).Updates(updates).Error; err != nil {
			return fmt.Errorf("update %s.%s: %w", eoDirectiveTypeKey, key, err)
		}
	}
	if err := eoDDReplaceCapabilityConfig(tx, eoDirectiveTypeKey, "body_members",
		`{"pairs":[{"body_key":"owning_body_id","user_keys":["org_unit_manager","point_of_contact"]}]}`); err != nil {
		return err
	}
	return eoDDExtendCapabilityConfig(tx, eoDirectiveTypeKey, "primary_assignment", func(conf map[string]any) error {
		conf["carry_keys"] = map[string]string{"supporting_user": "org_unit_manager", "assignment_owner": "point_of_contact"}
		return nil
	})
}

func eoDDChildOwner(tx *gorm.DB) error {
	roles := []string{"executive_office", "admin"}
	if err := eoDDExtendCapabilityConfig(tx, eoAssignmentTypeKey, "owner_only", func(conf map[string]any) error {
		conf["children"] = []map[string]any{
			{"type_key": eoTaskTypeKey, "plan_type_key": eoExecutionPlanTypeKey, "plan_key": "parent_plan",
				"plan_states": []string{"draft", "rejected"}, "plan_user_keys": []string{"plan_owner"}, "plan_body_key": "owning_body_id"},
			{"type_key": eoObstacleTypeKey, "department": true, "roles": roles},
		}
		return nil
	}); err != nil {
		return err
	}
	return eoDDExtendCapabilityConfig(tx, eoTaskTypeKey, "owner_only", func(conf map[string]any) error {
		conf["children"] = []map[string]any{{"type_key": eoSupportRequestTypeKey, "department": true, "roles": roles}}
		return nil
	})
}

const eoDDPlanOwnerOnlyConfig = `{"owner_key":"plan_owner","body_key":"owning_body_id","transitions":["submit","resubmit"],"creator_file_states":["draft"]}`

func eoDDPlanOwner(tx *gorm.DB) error {
	if err := eoDDExtendCapabilityConfig(tx, eoAssignmentTypeKey, "owner_only", func(conf map[string]any) error {
		delete(conf, "editor_roles")
		conf["creator_file_states"] = []string{"assigned"}
		return nil
	}); err != nil {
		return err
	}
	_, _, err := eoAddCapability(tx, eoExecutionPlanTypeKey, "owner_only", eoDDPlanOwnerOnlyConfig)
	return err
}

type eoDDLabel struct {
	typeKeys []string
	key      string
	label    string
	labelAr  string
	onlyAr   string
}

func eoDDTranslationList(tx *gorm.DB) error {
	family := []string{eoDirectiveTypeKey, eoAssignmentTypeKey, eoExecutionPlanTypeKey, eoStageTypeKey, eoTaskTypeKey, eoObstacleTypeKey, eoSupportRequestTypeKey}
	for _, l := range []eoDDLabel{
		{typeKeys: []string{"eo_base"}, key: "reference", label: "Reference Number", labelAr: "الرقم المرجعي"},
		{typeKeys: []string{"eo_base"}, key: "state_id", label: "Current Status", labelAr: "الحالة الحالية"},
		{typeKeys: []string{eoDirectiveTypeKey}, key: "previous_record", label: "Link to Previous Decision/Directive", labelAr: "الارتباط بقرار/توجيه سابق"},
		{typeKeys: []string{eoDirectiveTypeKey}, key: "description", label: "Decision/Directive Description", labelAr: "وصف القرار/التوجيه"},
		{typeKeys: family, key: "directive_origin", label: "Decision/Directive Source", labelAr: "مصدر القرار/التوجيه"},
		{typeKeys: []string{eoDirectiveTypeKey}, key: "origin_date", label: "Decision Date", labelAr: "تاريخ القرار"},
		{typeKeys: family, key: "sensitivity", label: "Confidentiality Level", labelAr: "درجة السرية", onlyAr: "مستوى السرية"},
		{typeKeys: []string{eoDirectiveTypeKey}, key: "point_of_contact", label: "Point of Contact", labelAr: "ضابط الاتصال"},
		{typeKeys: []string{eoAssignmentTypeKey}, key: "assignment_owner", label: "Point of Contact", labelAr: "ضابط الاتصال"},
		{typeKeys: []string{eoObstacleTypeKey}, key: "delay_reason", label: "Reason for Delay / Setback", labelAr: "سبب التأخير / التعثر"},
		{typeKeys: []string{eoObstacleTypeKey}, key: "blocker_evidence", label: "Blocker Attachments / Evidence", labelAr: "مرفقات / أدلة المعوق"},
		{typeKeys: []string{eoObstacleTypeKey}, key: "obstacle_notes", label: "Additional Notes", labelAr: "أي ملاحظات"},
		{typeKeys: []string{eoExecutionPlanTypeKey}, key: "milestones", label: "Key Milestones", labelAr: "المراحل الرئيسية"},
	} {
		for _, typeKey := range l.typeKeys {
			rt, err := eoDDTypeByKey(tx, typeKey)
			if err != nil {
				return err
			}
			q := tx.Model(&models.EOFieldDef{}).Where("record_type_id = ? AND key = ? AND deleted_at IS NULL", rt.ID, l.key)
			if l.onlyAr != "" {
				q = q.Where("label_ar = ?", l.onlyAr)
			}
			if err := q.Updates(map[string]any{"label": l.label, "label_ar": l.labelAr, "ar_untranslated": false}).Error; err != nil {
				return fmt.Errorf("relabel %q on %q: %w", l.key, typeKey, err)
			}
		}
	}
	return nil
}

func eoDDCloseWithOpenAssignments(tx *gorm.DB) error {
	return eoDDExtendCapabilityConfig(tx, eoDirectiveTypeKey, "closure_request", func(conf map[string]any) error {
		delete(conf, "assignment_done_states")
		return nil
	})
}

func eoDDObstacleArabicName(tx *gorm.DB) error {
	ty, err := eoDDTypeByKey(tx, eoObstacleTypeKey)
	if err != nil {
		return err
	}
	if err := tx.Model(&models.EORecordType{}).Where("id = ?", ty.ID).Update("name_ar", "المعوقات / التأخير").Error; err != nil {
		return fmt.Errorf("rename %q in Arabic: %w", eoObstacleTypeKey, err)
	}
	return nil
}
func eoDDSourceSecretary(tx *gorm.DB) error {
	for _, typeKey := range []string{eoDirectiveTypeKey, eoAssignmentTypeKey, eoExecutionPlanTypeKey, eoTaskTypeKey} {
		ty, err := eoDDTypeByKey(tx, typeKey)
		if err != nil {
			return err
		}
		var fields []models.EOFieldDef
		if err := tx.Where("record_type_id = ? AND key = ? AND deleted_at IS NULL", ty.ID, "directive_origin").Find(&fields).Error; err != nil {
			return fmt.Errorf("read directive_origin of %q: %w", typeKey, err)
		}
		for _, field := range fields {
			var conf map[string]any
			if err := json.Unmarshal(field.Config, &conf); err != nil {
				return fmt.Errorf("directive_origin config of %q does not decode: %w", typeKey, err)
			}
			options, _ := conf["options"].([]any)
			changed := false
			for _, o := range options {
				opt, ok := o.(map[string]any)
				if !ok || opt["value"] != "secretary_general" {
					continue
				}
				opt["label"] = "H.E. The Secretary"
				opt["label_ar"] = "معالي الأمين"
				changed = true
			}
			if !changed {
				continue
			}
			raw, err := json.Marshal(conf)
			if err != nil {
				return fmt.Errorf("encode directive_origin config of %q: %w", typeKey, err)
			}
			if err := tx.Model(&models.EOFieldDef{}).Where("id = ?", field.ID).Update("config", datatypes.JSON(raw)).Error; err != nil {
				return fmt.Errorf("store directive_origin config of %q: %w", typeKey, err)
			}
		}
	}
	return nil
}

func eoDDDecisionPoints(tx *gorm.DB) error {
	_, baseFields, err := eoPilotBase(tx)
	if err != nil {
		return err
	}
	dir, err := eoDDTypeByKey(tx, eoDirectiveTypeKey)
	if err != nil {
		return err
	}
	var planRequired models.EOFieldDef
	if err := tx.Where("record_type_id = ? AND key = ? AND deleted_at IS NULL", dir.ID, "plan_required").Limit(1).Find(&planRequired).Error; err != nil {
		return fmt.Errorf("read field %q: %w", "plan_required", err)
	}
	if planRequired.ID == uuid.Nil {
		return fmt.Errorf("record type %q has no %q field", eoDirectiveTypeKey, "plan_required")
	}
	points := []eoDDField{
		{key: "key_deliverables", label: "Key Deliverables", labelAr: "المخرجات الرئيسية",
			kind: models.EOKindLongText, provenance: models.EOProvenanceUser, required: models.EORequiredNever},
		{key: "targets", label: "Targets", labelAr: "المستهدفات",
			kind: models.EOKindLongText, provenance: models.EOProvenanceUser, required: models.EORequiredNever},
	}
	if err := eoDDApplyFields(tx, dir.ID, points, nil, baseFields); err != nil {
		return fmt.Errorf("record type %q: %w", eoDirectiveTypeKey, err)
	}
	after := int(planRequired.SortOrder)
	for _, f := range points {
		if err := eoDDInsertAfter(tx, dir.ID, after, f.key); err != nil {
			return err
		}
		after++
	}
	keys := []string{"key_deliverables", "targets"}
	if err := tx.Model(&models.EOFieldDef{}).Where("record_type_id = ? AND key IN ?", dir.ID, keys).
		Update("ar_untranslated", false).Error; err != nil {
		return fmt.Errorf("mark %v translated: %w", keys, err)
	}
	return nil
}

func eoDDObstacleNoActionTaken(tx *gorm.DB) error {
	obs, err := eoDDTypeByKey(tx, eoObstacleTypeKey)
	if err != nil {
		return err
	}
	if obs.WorkflowID != nil {
		if err := tx.Where("field_name = ? AND transition_id IN (SELECT id FROM workflow_transitions WHERE workflow_id = ?)",
			"action_taken", *obs.WorkflowID).Delete(&models.TransitionFieldChange{}).Error; err != nil {
			return fmt.Errorf("drop %q from the steps of %q: %w", "action_taken", eoObstacleTypeKey, err)
		}
	}
	if err := tx.Where("record_type_id = ? AND key = ?", obs.ID, "action_taken").Delete(&models.EOFieldDef{}).Error; err != nil {
		return fmt.Errorf("retire %s.%s: %w", eoObstacleTypeKey, "action_taken", err)
	}
	return eoDDExtendCapabilityConfig(tx, eoObstacleTypeKey, "obstacle_log", func(conf map[string]any) error {
		conf["min_details"] = 0
		return nil
	})
}

func eoDDDraftNoReason(tx *gorm.DB) error {
	return eoDDExtendCapabilityConfig(tx, eoDirectiveTypeKey, "reasoned_changes", func(conf map[string]any) error {
		conf["waive_own_states"] = []string{"draft"}
		return nil
	})
}

var eoDDTaskNonCooperationSteps = []string{
	"report_non_cooperation", "summon_parties", "record_meeting_outcome", "escalate_non_cooperation", "record_he_direction",
}

func eoDDTaskStartOnly(tx *gorm.DB) error {
	var wf models.Workflow
	if err := tx.Where("code = ?", eoWorkflowCode(eoTaskTypeKey)).Limit(1).Find(&wf).Error; err != nil {
		return fmt.Errorf("read workflow of %q: %w", eoTaskTypeKey, err)
	}
	if wf.ID == uuid.Nil {
		return fmt.Errorf("record type %q has no workflow", eoTaskTypeKey)
	}
	if err := tx.Model(&models.WorkflowTransition{}).
		Where("workflow_id = ? AND code IN ?", wf.ID, eoDDTaskNonCooperationSteps).
		Update("is_active", false).Error; err != nil {
		return fmt.Errorf("switch off the non-cooperation steps of %q: %w", eoTaskTypeKey, err)
	}
	return nil
}

func eoDDTaskStartQuiet(tx *gorm.DB) error {
	task, err := eoDDTypeByKey(tx, eoTaskTypeKey)
	if err != nil {
		return err
	}
	var wf models.Workflow
	if err := tx.Where("code = ?", eoWorkflowCode(eoTaskTypeKey)).Limit(1).Find(&wf).Error; err != nil {
		return fmt.Errorf("read workflow of %q: %w", eoTaskTypeKey, err)
	}
	if wf.ID == uuid.Nil {
		return fmt.Errorf("record type %q has no workflow", eoTaskTypeKey)
	}
	if err := tx.Where("field_name = ? AND transition_id IN (?)", "owner",
		tx.Model(&models.WorkflowTransition{}).Select("id").Where("workflow_id = ? AND code = ?", wf.ID, "start")).
		Delete(&models.TransitionFieldChange{}).Error; err != nil {
		return fmt.Errorf("drop Assigned to from the start step of %q: %w", eoTaskTypeKey, err)
	}
	if err := tx.Model(&models.EOFieldDef{}).
		Where("record_type_id = ? AND key = ?", task.ID, "owner").
		Updates(map[string]any{"required_mode": models.EORequiredAlways, "required_at_state_ids": datatypes.JSON("[]")}).Error; err != nil {
		return fmt.Errorf("require Assigned to on %q: %w", eoTaskTypeKey, err)
	}
	return eoDDExtendCapabilityConfig(tx, eoTaskTypeKey, "task_progress", func(conf map[string]any) error {
		conf["silent_transitions"] = []string{"start"}
		return nil
	})
}

func eoDDPlanNoMonitoring(tx *gorm.DB) error {
	plan, err := eoDDTypeByKey(tx, eoExecutionPlanTypeKey)
	if err != nil {
		return err
	}
	if err := tx.Where("record_type_id = ? AND key = ?", plan.ID, "monitoring_indicators").
		Delete(&models.EOFieldDef{}).Error; err != nil {
		return fmt.Errorf("drop Monitoring Indicators from %q: %w", eoExecutionPlanTypeKey, err)
	}
	return nil
}

func eoDDPlanApproveQuiet(tx *gorm.DB) error {
	plan, err := eoDDTypeByKey(tx, eoExecutionPlanTypeKey)
	if err != nil {
		return err
	}
	var wf models.Workflow
	if err := tx.Where("code = ?", eoWorkflowCode(eoExecutionPlanTypeKey)).Limit(1).Find(&wf).Error; err != nil {
		return fmt.Errorf("read workflow of %q: %w", eoExecutionPlanTypeKey, err)
	}
	if wf.ID == uuid.Nil {
		return fmt.Errorf("record type %q has no workflow", eoExecutionPlanTypeKey)
	}
	if err := tx.Where("field_name = ? AND transition_id IN (?)", "approving_body",
		tx.Model(&models.WorkflowTransition{}).Select("id").Where("workflow_id = ?", wf.ID)).
		Delete(&models.TransitionFieldChange{}).Error; err != nil {
		return fmt.Errorf("drop Approving Entity from the steps of %q: %w", eoExecutionPlanTypeKey, err)
	}
	if err := tx.Where("record_type_id = ? AND key = ?", plan.ID, "approving_body").
		Delete(&models.EOFieldDef{}).Error; err != nil {
		return fmt.Errorf("drop Approving Entity from %q: %w", eoExecutionPlanTypeKey, err)
	}
	return eoDDExtendCapabilityConfig(tx, eoExecutionPlanTypeKey, "plan_tasks", func(conf map[string]any) error {
		conf["silent_transitions"] = []string{"approve"}
		return nil
	})
}

func eoDDNoChangeReason(tx *gorm.DB) error {
	if err := tx.Model(&models.EORecordType{}).
		Where("key IN ?", []string{eoDirectiveTypeKey, eoExecutionPlanTypeKey, eoAssignmentTypeKey, eoTaskTypeKey}).
		Update("capabilities", gorm.Expr(
			"(SELECT COALESCE(jsonb_agg(c), '[]'::jsonb) FROM jsonb_array_elements(capabilities) c WHERE c->>'key' <> ?)",
			"reasoned_changes")).Error; err != nil {
		return fmt.Errorf("switch off reasoned changes: %w", err)
	}
	return nil
}

func eoDDObstacleNoNotes(tx *gorm.DB) error {
	obstacle, err := eoDDTypeByKey(tx, eoObstacleTypeKey)
	if err != nil {
		return err
	}
	if err := tx.Where("record_type_id = ? AND key = ?", obstacle.ID, "obstacle_notes").
		Delete(&models.EOFieldDef{}).Error; err != nil {
		return fmt.Errorf("drop Additional Notes from %q: %w", eoObstacleTypeKey, err)
	}
	return nil
}

func eoDDTaskPlannedOptional(tx *gorm.DB) error {
	return eoDDExtendCapabilityConfig(tx, eoTaskTypeKey, "task_plan", func(conf map[string]any) error {
		conf["planned_required_keys"] = []string{}
		return nil
	})
}
