package migrations

import (
	"log"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

// smsSeed is one default SMS template. Seeded rows are starting text that
// admins can edit afterwards in Notification Templates.
type smsSeed struct {
	Code       string
	Name       string
	ModuleType string
	ActionType string // only set where sendByActionType looks the template up
	BodyEN     string
	BodyAR     string
	Variables  string
	// OnlyIfNoActionTemplate skips seeding when an active template for the same
	// action_type+channel already exists (action-type sends fan out to ALL active templates).
	OnlyIfNoActionTemplate bool
}

var defaultSMSTemplates = []smsSeed{
	{
		Code: "EO_PLAN_REQUESTED_SMS", Name: "EO plan requested", ModuleType: "eo",
		BodyEN:    "{{reference}}: The Executive Office asked for a plan. Action required: prepare the plan and submit it for approval.",
		BodyAR:    "{{reference}}: طلب المكتب التنفيذي إعداد خطة. الإجراء المطلوب: إعداد الخطة وتقديمها للاعتماد.",
		Variables: `["reference"]`,
	},
	{
		Code: "EO_PLAN_SUBMITTED_SMS", Name: "EO plan submitted for approval", ModuleType: "eo",
		BodyEN:    "{{reference}}: A plan was submitted for approval. Action required: review the plan and approve or reject it.",
		BodyAR:    "{{reference}}: تم تقديم خطة للاعتماد. الإجراء المطلوب: مراجعة الخطة واعتمادها أو رفضها.",
		Variables: `["reference"]`,
	},
	{
		Code: "EO_PLAN_APPROVED_SMS", Name: "EO plan approved", ModuleType: "eo",
		BodyEN:    "{{reference}}: The plan was approved. Action required: start the work and update the progress of your tasks.",
		BodyAR:    "{{reference}}: تم اعتماد الخطة. الإجراء المطلوب: البدء في التنفيذ وتحديث نسب إنجاز المهام.",
		Variables: `["reference"]`,
	},
	{
		Code: "EO_PLAN_REJECTED_SMS", Name: "EO plan rejected", ModuleType: "eo",
		BodyEN:    "{{reference}}: The plan was rejected. Action required: read the reason, fix the plan and submit it again.",
		BodyAR:    "{{reference}}: تم رفض الخطة. الإجراء المطلوب: مراجعة سبب الرفض وتعديل الخطة وإعادة تقديمها.",
		Variables: `["reference"]`,
	},
	{
		Code: "EO_CLOSURE_REQUESTED_SMS", Name: "EO closure requested", ModuleType: "eo",
		BodyEN:    "{{reference}}: Closure was requested. Action required: review the evidence, then close it or reject the closure.",
		BodyAR:    "{{reference}}: تم طلب الإغلاق. الإجراء المطلوب: مراجعة الأدلة ثم الإغلاق أو رفض الإغلاق.",
		Variables: `["reference"]`,
	},
	{
		Code: "EO_CLOSURE_APPROVED_SMS", Name: "EO closure approved", ModuleType: "eo",
		BodyEN:    "{{reference}}: The Executive Office closed this record. Action required: none, the record is archived.",
		BodyAR:    "{{reference}}: أغلق المكتب التنفيذي هذا السجل. الإجراء المطلوب: لا يوجد، تمت أرشفة السجل.",
		Variables: `["reference"]`,
	},
	{
		Code: "EO_CLOSURE_REJECTED_SMS", Name: "EO closure rejected", ModuleType: "eo",
		BodyEN:    "{{reference}}: Closure was rejected. Action required: read the reason, finish the work and request closure again.",
		BodyAR:    "{{reference}}: تم رفض الإغلاق. الإجراء المطلوب: مراجعة السبب واستكمال العمل ثم طلب الإغلاق مرة أخرى.",
		Variables: `["reference"]`,
	},
}

// SeedDefaultSMSTemplates inserts the Executive Office SMS templates.
// Idempotent: existing codes (including admin edits) are never touched.
func SeedDefaultSMSTemplates(db *gorm.DB) error {
	for _, t := range defaultSMSTemplates {
		var count int64
		if err := db.Table("notification_templates").
			Where("code = ? AND channel = 'sms' AND deleted_at IS NULL", t.Code).
			Count(&count).Error; err != nil {
			return err
		}
		if count > 0 {
			continue
		}
		if t.OnlyIfNoActionTemplate {
			if err := db.Table("notification_templates").
				Where("action_type = ? AND channel = 'sms' AND is_active = true AND deleted_at IS NULL", t.ActionType).
				Count(&count).Error; err != nil {
				return err
			}
			if count > 0 {
				log.Printf("[SMS-SEED] skipping %s: an active %s SMS template already exists", t.Code, t.ActionType)
				continue
			}
		}
		row := map[string]any{
			"id": uuid.New(), "name": t.Name, "code": t.Code, "channel": "sms",
			"module_type": t.ModuleType, "action_type": t.ActionType,
			"body_en": t.BodyEN, "body_ar": t.BodyAR, "variables": t.Variables,
			"is_active": true, "created_at": gorm.Expr("NOW()"), "updated_at": gorm.Expr("NOW()"),
		}
		if err := db.Table("notification_templates").Create(row).Error; err != nil {
			log.Printf("[SMS-SEED] failed to seed %s: %v", t.Code, err)
			return err
		}
		log.Printf("[SMS-SEED] seeded default SMS template %s — WARNING: no Amana provider_template_id yet; SMS using this template is refused until one is set in Notification Templates", t.Code)
	}
	return nil
}
