package database

import (
	"fmt"
	"log"

	"github.com/automax/backend/internal/models"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

const eoEscalationLadderStepKey = "escalation_ladder_departments"

var eoLadderNames = map[string][2]string{
	"exec_office":    {"Executive Office", "المكتب التنفيذي"},
	"he_secretaries": {"HE Secretaries", "سكرتارية معاليه"},
	"he":             {"H.E.", "معاليه"},
}

// eoEscalationLadder adds the units late records move up through: H.E. at the top, HE Secretaries
// under it and Executive Office under that. A unit whose code already exists is left as it is.
func eoEscalationLadder(tx *gorm.DB) (bool, error) {
	codes := models.EOLadderDepartmentCodes
	var parent *models.Department
	// top first, so each unit's parent is already there
	for i := len(codes) - 1; i >= 0; i-- {
		code := codes[i]
		names, ok := eoLadderNames[code]
		if !ok {
			return false, fmt.Errorf("missing EO ladder names for code %q", code)
		}

		var d models.Department
		if err := tx.Unscoped().Where("LOWER(code) = ?", code).Limit(1).Find(&d).Error; err != nil {
			return false, fmt.Errorf("find department %q: %w", code, err)
		}
		if d.ID != uuid.Nil {
			if d.DeletedAt.Valid {
				log.Printf("EO pilot: department %q is deleted, the escalation ladder will not use it until it is restored", code)
			}
			parent = &d
			continue
		}

		var sameName int64
		if err := tx.Model(&models.Department{}).Where("LOWER(name) = LOWER(?)", names[0]).Count(&sameName).Error; err != nil {
			return false, fmt.Errorf("check department name %q: %w", names[0], err)
		}
		if sameName > 0 {
			log.Printf("EO pilot: a department named %q already exists with another code; adding the ladder's own %q", names[0], code)
		}

		d = models.Department{ID: uuid.New(), Name: names[0], NameAr: names[1], Code: code, Type: "internal", IsActive: true}
		if parent != nil {
			d.ParentID = &parent.ID
			d.Level = parent.Level + 1
			d.Path = parent.Path + "/" + d.ID.String()
		} else {
			d.Path = d.ID.String()
		}
		if err := tx.Create(&d).Error; err != nil {
			return false, fmt.Errorf("add department %q: %w", code, err)
		}
		log.Printf("EO pilot: added department %q for the escalation ladder", names[0])
		parent = &d
	}
	return true, nil
}
