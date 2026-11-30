package database

import (
	"fmt"
	"log"

	"github.com/automax/backend/internal/models"
	"gorm.io/gorm"
)

const eoGrantClassificationClearanceStepKey = "grant_classification_clearance"

var eoClassificationClearanceRoles = []string{"executive_office", eoHeadOfOfficeRoleCode, "escalation_manager", "admin"}

func eoGrantClassificationClearance(tx *gorm.DB) (bool, error) {
	var perm models.Permission
	if err := tx.Where("code = ?", models.EOPermissionViewAllClassifications).Limit(1).Find(&perm).Error; err != nil {
		return false, fmt.Errorf("read permission %q: %w", models.EOPermissionViewAllClassifications, err)
	}
	if perm.Code == "" {
		log.Printf("EO pilot: permission %q has no live row; the classification clearance was NOT granted and will be retried on the next boot", models.EOPermissionViewAllClassifications)
		return false, nil
	}
	for _, code := range eoClassificationClearanceRoles {
		var role models.Role
		if err := tx.Where("code = ?", code).Limit(1).Find(&role).Error; err != nil {
			return false, fmt.Errorf("read role %q: %w", code, err)
		}
		if role.Code == "" {
			log.Printf("EO pilot: role %q not found; it does not receive %q", code, models.EOPermissionViewAllClassifications)
			continue
		}
		if err := tx.Model(&role).Association("Permissions").Append(&perm); err != nil {
			return false, fmt.Errorf("grant %q to %q: %w", models.EOPermissionViewAllClassifications, code, err)
		}
		log.Printf("EO pilot: role %q now sees EO records of every classification", code)
	}
	return true, nil
}
