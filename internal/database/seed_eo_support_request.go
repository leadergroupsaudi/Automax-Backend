package database

import (
	"encoding/json"
	"fmt"
	"log"

	"github.com/automax/backend/internal/models"
	"github.com/google/uuid"
	"gorm.io/datatypes"
	"gorm.io/gorm"
)

const eoSupportRequestStepKey = "support_request_type"

const (
	eoSupportRequestTypeKey = "eo_support_request"
	eoSupportRequestLinkKey = "eo_support_request_parent"
	eoTaskAssistantsKey     = "assistants"
)

var eoSupportRequestTypeSpec = eoPilotTypeSpec{
	key: eoSupportRequestTypeKey, name: "Support Request", icon: "life-buoy",
	mode: models.EOReferenceModeOwn, prefix: "SUP", pattern: "SUP-YYYY-NNNNN",
	fields: []eoPilotFieldSpec{
		{matrixKey: "assistant", label: "Assistant (head of another department)",
			kind: models.EOKindUser, provenance: models.EOProvenanceUser, required: models.EORequiredAlways},
		{matrixKey: "needed", label: "What is needed",
			kind: models.EOKindLongText, provenance: models.EOProvenanceUser, required: models.EORequiredAlways},
		{matrixKey: "needed_by", label: "Needed by",
			kind: models.EOKindDate, provenance: models.EOProvenanceUser, required: models.EORequiredAlways},
	},
}

var eoSupportRequestLinkSpec = eoLinkTypeSpec{
	key: eoSupportRequestLinkKey, label: "Task",
	childTypeKey: eoSupportRequestTypeKey, parentTypeKeys: []string{eoTaskTypeKey},
	cardinality: models.EOCardinalityOne,
}

var eoSupportRequestWorkflow = eoWorkflowSpec{
	typeKey: eoSupportRequestTypeKey, name: "EO Support Request lifecycle",
	derivation: "AMAX-4707 AC-06.3 to 06.10: a task owner asks the head of another department for support; the Executive Office approves or rejects it with a reason; once approved the assistant is added to the task and the support given and every contact are recorded in the task history.",
	states: []eoStateSpec{
		{code: "awaiting_approval", name: "Awaiting approval", stateType: eoStateInitial,
			why: "AC-06.3: the request waits for the Executive Office's approval."},
		{code: "sent", name: "Sent", stateType: eoStateNormal,
			why: "AC-06.4: an approved request is sent to the assistant."},
		{code: "rejected", name: "Rejected", stateType: eoStateTerminal,
			why: "AC-06.7: rejected with a reason; no assistant is added."},
		{code: "closed", name: "Closed", stateType: eoStateTerminal,
			why: "The support is complete."},
	},
	transitions: []eoTransitionSpec{
		{code: "approve", name: "Approve", from: "awaiting_approval", to: "sent",
			why: "AC-06.4, AC-06.8: the Executive Office approves; the assistant is added to the task and notified."},
		{code: "reject", name: "Reject", from: "awaiting_approval", to: "rejected",
			why: "AC-06.7: the Executive Office rejects with a reason; the owner is told.", requireComment: true},
		{code: "record_support", name: "Record support given", from: "sent", to: "sent",
			why: "AC-06.9: the support given is recorded in the task history.", requireComment: true},
		{code: "record_contact", name: "Record contact", from: "sent", to: "sent",
			why: "AC-06.9: a contact between the owner and the assistant is recorded in the task history.", requireComment: true},
		{code: "close", name: "Close", from: "sent", to: "closed",
			why: "The support is complete.", requireComment: true},
	},
}

var eoSupportRequestOpenTransitions = []string{"record_support", "record_contact", "close"}

var eoSupportRequestActions = map[string]string{
	"approve":        "approved",
	"reject":         "rejected",
	"record_support": "support",
	"record_contact": "contact",
}

const eoSupportRequestCapabilities = `[{"key":"support_request","config":{"task_type_key":"` + eoTaskTypeKey + `","assistant_key":"assistant","needed_by_key":"needed_by","owner_key":"owner"}}]`

func eoSeedSupportRequest(tx *gorm.DB) (bool, error) {
	var n int64
	if err := tx.Model(&models.EORecordType{}).Where("key = ?", eoSupportRequestTypeKey).Count(&n).Error; err != nil {
		return false, fmt.Errorf("check record type %q: %w", eoSupportRequestTypeKey, err)
	}
	if n == 0 {
		base, baseFields, err := eoPilotBase(tx)
		if err != nil {
			return false, err
		}
		if err := eoSeedPilotTypes(tx, []eoPilotTypeSpec{eoSupportRequestTypeSpec}, base, baseFields); err != nil {
			return false, err
		}
	}

	var req, task models.EORecordType
	if err := tx.Where("key = ?", eoSupportRequestTypeKey).Limit(1).Find(&req).Error; err != nil {
		return false, fmt.Errorf("read record type %q: %w", eoSupportRequestTypeKey, err)
	}
	if err := tx.Where("key = ?", eoTaskTypeKey).Limit(1).Find(&task).Error; err != nil {
		return false, fmt.Errorf("read record type %q: %w", eoTaskTypeKey, err)
	}
	if req.ID == uuid.Nil || task.ID == uuid.Nil {
		return false, fmt.Errorf("record types %q and %q must both exist", eoSupportRequestTypeKey, eoTaskTypeKey)
	}

	if err := eoSeedTaskAssistantsField(tx, task.ID); err != nil {
		return false, err
	}

	var links int64
	if err := tx.Model(&models.EOLinkType{}).Where("key = ?", eoSupportRequestLinkKey).Count(&links).Error; err != nil {
		return false, fmt.Errorf("check link type %q: %w", eoSupportRequestLinkKey, err)
	}
	if links == 0 {
		lt, err := eoLinkTypeRow(eoSupportRequestLinkSpec, map[string]uuid.UUID{eoSupportRequestTypeKey: req.ID, eoTaskTypeKey: task.ID})
		if err != nil {
			return false, err
		}
		if err := tx.Create(&lt).Error; err != nil {
			return false, fmt.Errorf("create link type %q: %w", eoSupportRequestLinkKey, err)
		}
	}

	roles, err := eoPilotTransitionRoles(tx)
	if err != nil {
		return false, err
	}
	if err := eoSeedOnePilotWorkflow(tx, eoSupportRequestWorkflow, roles, nil); err != nil {
		return false, fmt.Errorf("workflow %q: %w", eoWorkflowCode(eoSupportRequestTypeKey), err)
	}
	code := eoWorkflowCode(eoSupportRequestTypeKey)
	var transitions []models.WorkflowTransition
	if err := tx.Joins("JOIN workflows w ON w.id = workflow_transitions.workflow_id").
		Where("w.code = ?", code).Find(&transitions).Error; err != nil {
		return false, fmt.Errorf("read transitions of %q: %w", code, err)
	}
	for i := range transitions {
		tr := &transitions[i]
		for _, open := range eoSupportRequestOpenTransitions {
			if tr.Code == open {
				if err := tx.Model(tr).Association("AllowedRoles").Clear(); err != nil {
					return false, fmt.Errorf("open transition %q to the task's people: %w", tr.Code, err)
				}
			}
		}
		event, ok := eoSupportRequestActions[tr.Code]
		if !ok {
			continue
		}
		var existing int64
		if err := tx.Model(&models.TransitionAction{}).
			Where("transition_id = ? AND action_type = ?", tr.ID, "support_request").Count(&existing).Error; err != nil {
			return false, fmt.Errorf("check the action on %q: %w", tr.Code, err)
		}
		if existing > 0 {
			continue
		}
		cfg, _ := json.Marshal(map[string]string{"event": event})
		if err := tx.Create(&models.TransitionAction{
			ID:             uuid.New(),
			TransitionID:   tr.ID,
			ActionType:     "support_request",
			Name:           "Support request: " + event,
			Description:    "Adds the assistant to the task, notifies the people involved and records the event in the task history.",
			Config:         string(cfg),
			IsAsync:        false,
			IsActive:       true,
			ExecutionOrder: 10,
		}).Error; err != nil {
			return false, fmt.Errorf("create the action on %q: %w", tr.Code, err)
		}
	}

	if err := tx.Model(&models.EORecordType{}).Where("id = ?", req.ID).
		Update("capabilities", datatypes.JSON(eoSupportRequestCapabilities)).Error; err != nil {
		return false, fmt.Errorf("enable the support_request capability: %w", err)
	}

	if err := eoSeedTypePermissions(tx); err != nil {
		return false, err
	}
	if err := eoGrantSupportRequestToDepartmentUsers(tx); err != nil {
		return false, err
	}
	log.Printf("EO pilot: seeded %s (raised on a task, approved or rejected by the Executive Office) and the task's %q field", eoSupportRequestTypeKey, eoTaskAssistantsKey)
	return true, nil
}

func eoSeedTaskAssistantsField(tx *gorm.DB, taskID uuid.UUID) error {
	var existing int64
	if err := tx.Model(&models.EOFieldDef{}).Where("record_type_id = ? AND key = ?", taskID, eoTaskAssistantsKey).Count(&existing).Error; err != nil {
		return fmt.Errorf("check %s.%s: %w", eoTaskTypeKey, eoTaskAssistantsKey, err)
	}
	if existing > 0 {
		return nil
	}
	var maxOrder int
	if err := tx.Model(&models.EOFieldDef{}).Where("record_type_id = ?", taskID).
		Select("COALESCE(MAX(sort_order), 0)").Scan(&maxOrder).Error; err != nil {
		return fmt.Errorf("read %s field order: %w", eoTaskTypeKey, err)
	}
	def := models.EOFieldDef{
		RecordTypeID: taskID,
		Key:          eoTaskAssistantsKey,
		Label:        "Assistants",
		LabelAr:      "المساعدون",
		Kind:         models.EOKindMultiUser,
		Provenance:   models.EOProvenanceAuto,
		RequiredMode: models.EORequiredNever,
		SortOrder:    maxOrder + 1,
		HelpText:     "Added when the Executive Office approves a support request.",
		HelpTextAr:   "يُضاف عند اعتماد المكتب التنفيذي لطلب الدعم.",
	}
	if err := tx.Create(&def).Error; err != nil {
		return fmt.Errorf("create %s.%s: %w", eoTaskTypeKey, eoTaskAssistantsKey, err)
	}
	return nil
}

func eoGrantSupportRequestToDepartmentUsers(tx *gorm.DB) error {
	var role models.Role
	if err := tx.Where("code = ?", "department_user").Limit(1).Find(&role).Error; err != nil {
		return fmt.Errorf("read role department_user: %w", err)
	}
	if role.ID == uuid.Nil {
		log.Printf("EO pilot: role department_user not found; support request permissions were not granted to it")
		return nil
	}
	codes := []string{
		"eo:create",
		models.EOTypePermissionCode(eoSupportRequestTypeKey, models.EOTypePermissionView),
		models.EOTypePermissionCode(eoSupportRequestTypeKey, models.EOTypePermissionCreate),
		models.EOTypePermissionCode(eoSupportRequestTypeKey, models.EOTypePermissionUpdate),
	}
	var perms []models.Permission
	if err := tx.Where("code IN ?", codes).Find(&perms).Error; err != nil {
		return fmt.Errorf("read support request permissions: %w", err)
	}
	if len(perms) == 0 {
		return nil
	}
	if err := tx.Model(&role).Association("Permissions").Append(perms); err != nil {
		return fmt.Errorf("grant support request permissions to department_user: %w", err)
	}
	return nil
}

var eoSupportRequestArabic = struct {
	typeName    string
	fields      map[string]string
	states      map[string]string
	transitions map[string]string
}{
	typeName: "طلب دعم",
	fields: map[string]string{
		"assistant": "المساعد (رئيس إدارة أخرى)",
		"needed":    "المطلوب",
		"needed_by": "مطلوب بتاريخ",
	},
	states: map[string]string{
		"awaiting_approval": "بانتظار الاعتماد",
		"sent":              "مُرسل",
		"rejected":          "مرفوض",
		"closed":            "مغلق",
	},
	transitions: map[string]string{
		"approve":        "اعتماد",
		"reject":         "رفض",
		"record_support": "تسجيل الدعم المقدم",
		"record_contact": "تسجيل تواصل",
		"close":          "إغلاق",
	},
}

func eoSupportRequestApplyArabic(tx *gorm.DB) error {
	var req models.EORecordType
	if err := tx.Where("key = ?", eoSupportRequestTypeKey).Limit(1).Find(&req).Error; err != nil {
		return fmt.Errorf("read record type %q: %w", eoSupportRequestTypeKey, err)
	}
	if err := tx.Model(&models.EORecordType{}).Where("id = ?", req.ID).Update("name_ar", eoSupportRequestArabic.typeName).Error; err != nil {
		return fmt.Errorf("set the Arabic name of %q: %w", eoSupportRequestTypeKey, err)
	}
	for key, ar := range eoSupportRequestArabic.fields {
		if err := tx.Model(&models.EOFieldDef{}).Where("record_type_id = ? AND key = ?", req.ID, key).
			Updates(map[string]any{"label_ar": ar, "ar_untranslated": false}).Error; err != nil {
			return fmt.Errorf("set the Arabic label of %s.%s: %w", eoSupportRequestTypeKey, key, err)
		}
	}
	code := eoWorkflowCode(eoSupportRequestTypeKey)
	var wf models.Workflow
	if err := tx.Where("code = ?", code).Limit(1).Find(&wf).Error; err != nil {
		return fmt.Errorf("read workflow %q: %w", code, err)
	}
	for c, ar := range eoSupportRequestArabic.states {
		if err := tx.Model(&models.WorkflowState{}).Where("workflow_id = ? AND code = ?", wf.ID, c).Update("name_ar", ar).Error; err != nil {
			return fmt.Errorf("set the Arabic name of state %q: %w", c, err)
		}
	}
	for c, ar := range eoSupportRequestArabic.transitions {
		if err := tx.Model(&models.WorkflowTransition{}).Where("workflow_id = ? AND code = ?", wf.ID, c).Update("name_ar", ar).Error; err != nil {
			return fmt.Errorf("set the Arabic name of transition %q: %w", c, err)
		}
	}
	if err := tx.Model(&models.EOLinkType{}).Where("key = ?", eoSupportRequestLinkKey).
		Updates(map[string]any{"label_ar": "المهمة"}).Error; err != nil {
		return fmt.Errorf("set the Arabic label of link type %q: %w", eoSupportRequestLinkKey, err)
	}
	return nil
}

func seedEOSupportRequestWhenEnabled(db *gorm.DB, enabled bool) {
	if !enabled {
		return
	}
	var task int64
	if err := db.Model(&models.EORecordType{}).Where("key = ?", eoTaskTypeKey).Count(&task).Error; err != nil {
		log.Printf("EO support request seed: could not check for %q: %v", eoTaskTypeKey, err)
		return
	}
	if task == 0 {
		return
	}
	var done int64
	if err := db.Model(&models.EOSeedStep{}).Where("key = ?", eoSupportRequestStepKey).Count(&done).Error; err != nil {
		log.Printf("EO support request seed: could not check whether it is applied: %v", err)
		return
	}
	if done > 0 {
		return
	}
	err := db.Transaction(func(tx *gorm.DB) error {
		if _, err := eoSeedSupportRequest(tx); err != nil {
			return err
		}
		if err := eoSupportRequestApplyArabic(tx); err != nil {
			return err
		}
		return tx.Create(&models.EOSeedStep{Key: eoSupportRequestStepKey}).Error
	})
	if err != nil {
		log.Printf("EO support request seed FAILED and was rolled back: %v", err)
	}
}
