package handlers

import (
	"context"
	"encoding/json"
	"log"
	"sort"
	"strings"

	"github.com/automax/backend/internal/config"
	"github.com/automax/backend/internal/models"
	"github.com/automax/backend/internal/repository"
	"github.com/automax/backend/internal/services"
	"github.com/automax/backend/pkg/constants"
	"github.com/automax/backend/pkg/i18n"
	"github.com/automax/backend/pkg/utils"
	"github.com/automax/backend/pkg/validation"
	"github.com/go-playground/validator/v10"
	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"
)

type RoleHandler struct {
	roleRepo       repository.RoleRepository
	permissionRepo repository.PermissionRepository
	userRepo       repository.UserRepository
	wsHub          *services.WSHub
	validator      *validator.Validate
	cfg            *config.Config
}

func NewRoleHandler(roleRepo repository.RoleRepository, permissionRepo repository.PermissionRepository, userRepo repository.UserRepository, wsHub *services.WSHub, cfg *config.Config) *RoleHandler {
	return &RoleHandler{
		roleRepo:       roleRepo,
		permissionRepo: permissionRepo,
		userRepo:       userRepo,
		wsHub:          wsHub,
		validator:      validator.New(),
		cfg:            cfg,
	}
}

// notifyUsersPermissionsChanged pushes a real-time "permissions_changed" event to each
// given user so their client re-fetches its permission set and refreshes the UI.
func (h *RoleHandler) notifyUsersPermissionsChanged(users []models.User, reason string) {
	if h.wsHub == nil {
		return
	}
	for _, u := range users {
		h.wsHub.BroadcastToUser(u.ID, "permissions_changed", fiber.Map{"reason": reason})
	}
}

// notifyRolePermissionsChanged notifies every active user holding the given role.
func (h *RoleHandler) notifyRolePermissionsChanged(ctx context.Context, roleID uuid.UUID, reason string) {
	if h.wsHub == nil || h.userRepo == nil {
		return
	}
	users, err := h.userRepo.FindByRoleAndContext(ctx, []uuid.UUID{roleID}, nil, nil, nil)
	if err != nil {
		return
	}
	h.notifyUsersPermissionsChanged(users, reason)
}

// Role endpoints

func (h *RoleHandler) CreateRole(c *fiber.Ctx) error {
	var req models.RoleCreateRequest
	if err := c.BodyParser(&req); err != nil {
		return utils.ErrorResponse(c, fiber.StatusBadRequest, i18n.T(c.UserContext(), "invalid_request_body"))
	}
	req.Name = strings.TrimSpace(req.Name)
	req.NameAr = strings.TrimSpace(req.NameAr)
	req.Code = strings.TrimSpace(req.Code)
	req.DescriptionAr = strings.TrimSpace(req.DescriptionAr)

	// EPM940 auto-generates the Role Code (role-######) and ignores any supplied
	// value; other clients must supply the code in the payload.
	isEPM940 := strings.EqualFold(strings.TrimSpace(h.cfg.ClientCode), constants.CLIENT_CODE.EPM940)

	validationErrors := validation.ValidateStruct(c.UserContext(), &req)
	if !isEPM940 && req.Code == "" {
		if validationErrors == nil {
			validationErrors = map[string]string{}
		}
		validationErrors["code"] = i18n.T(c.UserContext(), "role_code_required")
	}
	if len(validationErrors) != 0 {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
			"success": false,
			"errors":  validationErrors,
		})
	}

	if existing, _ := h.roleRepo.FindByName(c.UserContext(), req.Name); existing != nil {
		return utils.ErrorResponse(c, fiber.StatusConflict, i18n.T(c.UserContext(), "role_already_exists"))
	}
	if req.Code != "" {
		if existing, _ := h.roleRepo.FindByCode(c.UserContext(), req.Code); existing != nil {
			return utils.ErrorResponse(c, fiber.StatusConflict, i18n.T(c.UserContext(), "role_already_exists"))
		}
	}

	role := &models.Role{
		Name:            req.Name,
		NameAr:          req.NameAr,
		Description:     req.Description,
		DescriptionAr:   req.DescriptionAr,
		IsActive:        true,
		IsSystem:        false,
		BypassLoginTotp: req.BypassLoginTotp,
	}

	// Non-EPM940: use the payload code verbatim. EPM940: leave empty so the
	// repository generates the next role-###### code.
	if !isEPM940 {
		role.Code = req.Code
	}

	if err := h.roleRepo.Create(c.UserContext(), role); err != nil {
		if strings.Contains(err.Error(), "duplicate key") || strings.Contains(err.Error(), "unique constraint") {
			if strings.Contains(err.Error(), "code") {
				return utils.ErrorResponse(c, fiber.StatusConflict, i18n.T(c.UserContext(), "role_code_exists"))
			}
			return utils.ErrorResponse(c, fiber.StatusConflict, i18n.T(c.UserContext(), "role_already_exists"))
		}
		return utils.InternalErrorResponse(c, err, i18n.T(c.UserContext(), "internal_server_error"))
	}

	// Assign permissions if provided
	if len(req.PermissionIDs) > 0 {
		h.roleRepo.AssignPermissions(c.UserContext(), role.ID, req.PermissionIDs)
	}

	// Reload with permissions
	role, _ = h.roleRepo.FindByID(c.UserContext(), role.ID)

	return utils.SuccessResponse(c, fiber.StatusCreated, i18n.T(c.UserContext(), "role_created"), models.ToRoleResponse(role))
}

func (h *RoleHandler) GetRole(c *fiber.Ctx) error {
	idStr := c.Params("id")
	id, err := uuid.Parse(idStr)
	if err != nil {
		return utils.ErrorResponse(c, fiber.StatusBadRequest, i18n.T(c.UserContext(), "invalid_id"))
	}

	role, err := h.roleRepo.FindByID(c.UserContext(), id)
	if err != nil {
		return utils.ErrorResponse(c, fiber.StatusNotFound, i18n.T(c.UserContext(), "role_not_found"))
	}

	return utils.SuccessResponse(c, fiber.StatusOK, i18n.T(c.UserContext(), "role_retrieved"), models.ToRoleResponse(role))
}

func (h *RoleHandler) UpdateRole(c *fiber.Ctx) error {
	idStr := c.Params("id")
	id, err := uuid.Parse(idStr)
	if err != nil {
		return utils.ErrorResponse(c, fiber.StatusBadRequest, i18n.T(c.UserContext(), "invalid_id"))
	}

	var req models.RoleUpdateRequest
	if err := c.BodyParser(&req); err != nil {
		return utils.ErrorResponse(c, fiber.StatusBadRequest, i18n.T(c.UserContext(), "invalid_request_body"))
	}
	req.Name = strings.TrimSpace(req.Name)
	req.NameAr = strings.TrimSpace(req.NameAr)
	if validationErrors := validation.ValidateStruct(c.UserContext(), &req); len(validationErrors) != 0 {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
			"success": false,
			"errors":  validationErrors,
		})
	}

	role, err := h.roleRepo.FindByID(c.UserContext(), id)
	if err != nil {
		return utils.ErrorResponse(c, fiber.StatusNotFound, i18n.T(c.UserContext(), "role_not_found"))
	}

	if req.Name != "" && !strings.EqualFold(req.Name, role.Name) {
		if existing, _ := h.roleRepo.FindByName(c.UserContext(), req.Name); existing != nil && existing.ID != id {
			return utils.ErrorResponse(c, fiber.StatusConflict, i18n.T(c.UserContext(), "role_already_exists"))
		}
		role.Name = req.Name
	}
	if req.NameAr != "" {
		role.NameAr = req.NameAr
	}
	if req.Description != "" {
		role.Description = req.Description
	}
	if req.DescriptionAr != "" {
		role.DescriptionAr = req.DescriptionAr
	}
	if req.IsActive != nil {
		role.IsActive = *req.IsActive
	}
	if req.BypassLoginTotp != nil {
		role.BypassLoginTotp = *req.BypassLoginTotp
	}

	if err := h.roleRepo.Update(c.UserContext(), role); err != nil {
		if strings.Contains(err.Error(), "duplicate key") || strings.Contains(err.Error(), "unique constraint") {
			return utils.ErrorResponse(c, fiber.StatusConflict, i18n.T(c.UserContext(), "role_already_exists"))
		}
		return utils.InternalErrorResponse(c, err, i18n.T(c.UserContext(), "internal_server_error"))
	}

	// Update permissions if provided
	if req.PermissionIDs != nil {
		h.roleRepo.AssignPermissions(c.UserContext(), role.ID, req.PermissionIDs)
		// Notify live users of this role so their clients refresh permissions.
		h.notifyRolePermissionsChanged(c.UserContext(), role.ID, "role_permissions_updated")
	}

	// Reload with permissions
	role, _ = h.roleRepo.FindByID(c.UserContext(), role.ID)

	return utils.SuccessResponse(c, fiber.StatusOK, i18n.T(c.UserContext(), "role_updated"), models.ToRoleResponse(role))
}

func (h *RoleHandler) DeleteRole(c *fiber.Ctx) error {
	idStr := c.Params("id")
	id, err := uuid.Parse(idStr)
	if err != nil {
		return utils.ErrorResponse(c, fiber.StatusBadRequest, i18n.T(c.UserContext(), "invalid_id"))
	}

	role, err := h.roleRepo.FindByID(c.UserContext(), id)
	if err != nil {
		return utils.ErrorResponse(c, fiber.StatusNotFound, i18n.T(c.UserContext(), "role_not_found"))
	}

	if role.IsSystem {
		return utils.ErrorResponse(c, fiber.StatusForbidden, i18n.T(c.UserContext(), "cannot_delete_system_role"))
	}

	if err := h.roleRepo.Delete(c.UserContext(), id); err != nil {
		return utils.InternalErrorResponse(c, err, i18n.T(c.UserContext(), "internal_server_error"))
	}

	return utils.SuccessResponse(c, fiber.StatusOK, i18n.T(c.UserContext(), "role_deleted"), nil)
}

func (h *RoleHandler) ListRoles(c *fiber.Ctx) error {
	// If department_id query param is provided, scope to that department's roles
	deptIDStr := c.Query("department_id")
	if deptIDStr != "" {
		deptID, err := uuid.Parse(deptIDStr)
		if err != nil {
			return utils.ErrorResponse(c, fiber.StatusBadRequest, i18n.T(c.UserContext(), "invalid_department_id"))
		}
		roles, err := h.roleRepo.ListByDepartment(c.UserContext(), deptID)
		if err != nil {
			return utils.InternalErrorResponse(c, err, i18n.T(c.UserContext(), "internal_server_error"))
		}
		responses := make([]models.RoleResponse, len(roles))
		for i, role := range roles {
			responses[i] = models.ToRoleResponse(&role)
		}
		return utils.SuccessResponse(c, fiber.StatusOK, i18n.T(c.UserContext(), "roles_retrieved"), responses)
	}

	// Department-scoped users only see roles within their department
	user, _ := c.Locals(constants.ContextKeys.User).(*models.User)
	if user != nil && !user.IsSuperAdmin && user.HasPermission("users:view_department_only") {
		scopeDeptID := user.ScopeDepartmentID()
		if scopeDeptID != nil {
			roles, err := h.roleRepo.ListByDepartment(c.UserContext(), *scopeDeptID)
			if err != nil {
				return utils.InternalErrorResponse(c, err, i18n.T(c.UserContext(), "internal_server_error"))
			}
			responses := make([]models.RoleResponse, len(roles))
			for i, role := range roles {
				responses[i] = models.ToRoleResponse(&role)
			}
			return utils.SuccessResponse(c, fiber.StatusOK, i18n.T(c.UserContext(), "roles_retrieved"), responses)
		}
	}

	roles, err := h.roleRepo.List(c.UserContext())
	if err != nil {
		return utils.InternalErrorResponse(c, err, i18n.T(c.UserContext(), "internal_server_error"))
	}

	responses := make([]models.RoleResponse, len(roles))
	for i, role := range roles {
		responses[i] = models.ToRoleResponse(&role)
	}

	return utils.SuccessResponse(c, fiber.StatusOK, i18n.T(c.UserContext(), "roles_retrieved"), responses)
}

func (h *RoleHandler) AssignPermissions(c *fiber.Ctx) error {
	idStr := c.Params("id")
	id, err := uuid.Parse(idStr)
	if err != nil {
		return utils.ErrorResponse(c, fiber.StatusBadRequest, i18n.T(c.UserContext(), "invalid_id"))
	}

	var req struct {
		PermissionIDs []uuid.UUID `json:"permission_ids"`
	}
	if err := c.BodyParser(&req); err != nil {
		return utils.ErrorResponse(c, fiber.StatusBadRequest, i18n.T(c.UserContext(), "invalid_request_body"))
	}

	if err := h.roleRepo.AssignPermissions(c.UserContext(), id, req.PermissionIDs); err != nil {
		return utils.InternalErrorResponse(c, err, i18n.T(c.UserContext(), "internal_server_error"))
	}

	// Notify live users of this role so their clients refresh permissions.
	h.notifyRolePermissionsChanged(c.UserContext(), id, "role_permissions_updated")

	role, _ := h.roleRepo.FindByID(c.UserContext(), id)
	return utils.SuccessResponse(c, fiber.StatusOK, i18n.T(c.UserContext(), "permissions_assigned"), models.ToRoleResponse(role))
}

// Permission endpoints

func (h *RoleHandler) CreatePermission(c *fiber.Ctx) error {
	var req models.PermissionCreateRequest
	if err := c.BodyParser(&req); err != nil {
		return utils.ErrorResponse(c, fiber.StatusBadRequest, i18n.T(c.UserContext(), "invalid_request_body"))
	}

	if validationErrors := validation.ValidateStruct(c.UserContext(), &req); len(validationErrors) != 0 {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
			"success": false,
			"errors":  validationErrors,
		})
	}
	permission := &models.Permission{
		Name:        req.Name,
		Code:        req.Code,
		Description: req.Description,
		Module:      req.Module,
		Action:      req.Action,
		IsActive:    true,
	}

	if err := h.permissionRepo.Create(c.UserContext(), permission); err != nil {
		if strings.Contains(err.Error(), "duplicate key") || strings.Contains(err.Error(), "unique constraint") {
			return utils.ErrorResponse(c, fiber.StatusConflict, i18n.T(c.UserContext(), "permission_already_exists"))
		}
		return utils.InternalErrorResponse(c, err, i18n.T(c.UserContext(), "internal_server_error"))
	}

	return utils.SuccessResponse(c, fiber.StatusCreated, i18n.T(c.UserContext(), "permission_created"), models.ToPermissionResponse(permission))
}

func (h *RoleHandler) GetPermission(c *fiber.Ctx) error {
	idStr := c.Params("id")
	id, err := uuid.Parse(idStr)
	if err != nil {
		return utils.ErrorResponse(c, fiber.StatusBadRequest, i18n.T(c.UserContext(), "invalid_id"))
	}

	permission, err := h.permissionRepo.FindByID(c.UserContext(), id)
	if err != nil {
		return utils.ErrorResponse(c, fiber.StatusNotFound, i18n.T(c.UserContext(), "permission_not_found"))
	}

	return utils.SuccessResponse(c, fiber.StatusOK, i18n.T(c.UserContext(), "permission_retrieved"), models.ToPermissionResponse(permission))
}

func (h *RoleHandler) UpdatePermission(c *fiber.Ctx) error {
	idStr := c.Params("id")
	id, err := uuid.Parse(idStr)
	if err != nil {
		return utils.ErrorResponse(c, fiber.StatusBadRequest, i18n.T(c.UserContext(), "invalid_id"))
	}

	var req models.PermissionUpdateRequest
	if err := c.BodyParser(&req); err != nil {
		return utils.ErrorResponse(c, fiber.StatusBadRequest, i18n.T(c.UserContext(), "invalid_request_body"))
	}

	if validationErrors := validation.ValidateStruct(c.UserContext(), &req); len(validationErrors) != 0 {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
			"success": false,
			"errors":  validationErrors,
		})
	}

	permission, err := h.permissionRepo.FindByID(c.UserContext(), id)
	if err != nil {
		return utils.ErrorResponse(c, fiber.StatusNotFound, i18n.T(c.UserContext(), "permission_not_found"))
	}

	if req.Name != "" {
		permission.Name = req.Name
	}
	if req.Description != "" {
		permission.Description = req.Description
	}

	// Toggling IsActive grants/revokes the permission for everyone holding it, so their
	// live clients must refresh. FindByPermissionCode only returns holders while the
	// permission is active, so capture them BEFORE deactivating (and after activating).
	wasActive := permission.IsActive
	activeChanged := req.IsActive != nil && *req.IsActive != wasActive
	var affectedUsers []models.User
	if activeChanged && wasActive && h.userRepo != nil {
		affectedUsers, _ = h.userRepo.FindByPermissionCode(c.UserContext(), permission.Code)
	}

	if req.IsActive != nil {
		permission.IsActive = *req.IsActive
	}

	if err := h.permissionRepo.Update(c.UserContext(), permission); err != nil {
		return utils.InternalErrorResponse(c, err, i18n.T(c.UserContext(), "internal_server_error"))
	}

	if activeChanged && h.userRepo != nil {
		if !wasActive { // activating: holders are resolvable now that it's active
			affectedUsers, _ = h.userRepo.FindByPermissionCode(c.UserContext(), permission.Code)
		}
		h.notifyUsersPermissionsChanged(affectedUsers, "permission_updated")
	}

	return utils.SuccessResponse(c, fiber.StatusOK, i18n.T(c.UserContext(), "permission_updated"), models.ToPermissionResponse(permission))
}

func (h *RoleHandler) DeletePermission(c *fiber.Ctx) error {
	idStr := c.Params("id")
	id, err := uuid.Parse(idStr)
	if err != nil {
		return utils.ErrorResponse(c, fiber.StatusBadRequest, i18n.T(c.UserContext(), "invalid_id"))
	}

	if err := h.permissionRepo.Delete(c.UserContext(), id); err != nil {
		return utils.InternalErrorResponse(c, err, i18n.T(c.UserContext(), "internal_server_error"))
	}

	return utils.SuccessResponse(c, fiber.StatusOK, i18n.T(c.UserContext(), "permission_deleted"), nil)
}

func (h *RoleHandler) ListPermissions(c *fiber.Ctx) error {
	module := c.Query("module")

	var permissions []models.Permission
	var err error

	if module != "" {
		permissions, err = h.permissionRepo.ListByModule(c.UserContext(), module)
	} else {
		permissions, err = h.permissionRepo.List(c.UserContext())
	}

	if err != nil {
		return utils.InternalErrorResponse(c, err, i18n.T(c.UserContext(), "internal_server_error"))
	}

	responses := make([]models.PermissionResponse, len(permissions))
	for i := range permissions {
		responses[i] = models.ToPermissionResponse(&permissions[i])
	}

	return utils.SuccessResponse(c, fiber.StatusOK, i18n.T(c.UserContext(), "permissions_retrieved"), responses)
}

func (h *RoleHandler) GetModules(c *fiber.Ctx) error {

	lang, _ := c.UserContext().Value(constants.ContextKeys.ACCEPT_LANGUAGE).(string)
	arabic := lang == "ar"
	modules, err := h.permissionRepo.GetModules(c.UserContext(), arabic)
	if err != nil {
		return utils.InternalErrorResponse(c, err, i18n.T(c.UserContext(), "internal_server_error"))
	}

	return utils.SuccessResponse(c, fiber.StatusOK, i18n.T(c.UserContext(), "modules_retrieved"), modules)
}

// Export roles to JSON
func (h *RoleHandler) Export(c *fiber.Ctx) error {
	roles, err := h.roleRepo.List(c.UserContext())
	if err != nil {
		return utils.InternalErrorResponse(c, err, i18n.T(c.UserContext(), "internal_server_error"))
	}

	type ExportRole struct {
		ID            uuid.UUID   `json:"id"`
		Name          string      `json:"name"`
		NameAr        string      `json:"name_ar"`
		Code          string      `json:"code"`
		Description   string      `json:"description"`
		DescriptionAr string      `json:"description_ar"`
		IsSystem      bool        `json:"is_system"`
		IsActive      bool        `json:"is_active"`
		PermissionIDs []uuid.UUID `json:"permission_ids"`
		// Users holding the role (display name, or username when no name
		// is set) — informational; ignored by Import.
		Users []string `json:"users"`
	}

	// One query for all users (with their roles), grouped by role — the
	// same listing the user export uses.
	allUsers, _, err := h.userRepo.List(c.UserContext(), 1, 10000, "", "", "", "", nil, nil, nil, nil, false, false, nil)
	if err != nil {
		return utils.InternalErrorResponse(c, err, i18n.T(c.UserContext(), "internal_server_error"))
	}
	usersByRole := map[uuid.UUID][]string{}
	for _, u := range allUsers {
		label := strings.Join(strings.Fields(u.FirstName+" "+u.LastName), " ")
		if label == "" {
			label = u.Username
		}
		for _, r := range u.Roles {
			usersByRole[r.ID] = append(usersByRole[r.ID], label)
		}
	}

	exportData := make([]ExportRole, len(roles))
	for i, role := range roles {
		permissionIDs := make([]uuid.UUID, len(role.Permissions))
		for j, perm := range role.Permissions {
			permissionIDs[j] = perm.ID
		}

		exportData[i] = ExportRole{
			ID:            role.ID,
			Name:          role.Name,
			NameAr:        role.NameAr,
			Code:          role.Code,
			Description:   role.Description,
			DescriptionAr: role.DescriptionAr,
			IsSystem:      role.IsSystem,
			IsActive:      role.IsActive,
			PermissionIDs: permissionIDs,
			Users:         sortedOrEmpty(usersByRole[role.ID]),
		}
	}

	jsonData, err := json.MarshalIndent(exportData, "", "  ")
	if err != nil {
		return utils.ErrorResponse(c, fiber.StatusInternalServerError, i18n.T(c.UserContext(), "failed_to_create_export"))
	}

	c.Set("Content-Type", "application/json")
	c.Set("Content-Disposition", "attachment; filename=roles_export.json")
	return c.Send(jsonData)
}

func sortedOrEmpty(v []string) []string {
	if v == nil {
		return []string{}
	}
	sort.Strings(v)
	return v
}

// Import roles from JSON
func (h *RoleHandler) Import(c *fiber.Ctx) error {
	file, err := c.FormFile("file")
	if err != nil {
		return utils.ErrorResponse(c, fiber.StatusBadRequest, i18n.T(c.UserContext(), "no_file_provided"))
	}

	fileContent, err := file.Open()
	if err != nil {
		return utils.ErrorResponse(c, fiber.StatusInternalServerError, i18n.T(c.UserContext(), "failed_to_open_file"))
	}
	defer fileContent.Close()

	type ImportRole struct {
		ID            uuid.UUID   `json:"id"`
		Name          string      `json:"name"`
		NameAr        string      `json:"name_ar"`
		Code          string      `json:"code"`
		Description   string      `json:"description"`
		DescriptionAr string      `json:"description_ar"`
		IsSystem      bool        `json:"is_system"`
		IsActive      bool        `json:"is_active"`
		PermissionIDs []uuid.UUID `json:"permission_ids"`
	}

	var importData []ImportRole
	if err := json.NewDecoder(fileContent).Decode(&importData); err != nil {
		return utils.ErrorResponse(c, fiber.StatusBadRequest, i18n.T(c.UserContext(), "invalid_json_format"))
	}

	isEPM940 := strings.EqualFold(strings.TrimSpace(h.cfg.ClientCode), constants.CLIENT_CODE.EPM940)

	imported := 0
	skipped := 0
	var errors []string
	seenNames := make(map[string]bool, len(importData))
	for _, data := range importData {
		name := strings.TrimSpace(data.Name)

		// Unique-name validation: skip roles already present in the system, and
		// duplicate names within the same import file (checked case-insensitively,
		// matching CreateRole's FindByName/EqualFold behavior).
		if existing, _ := h.roleRepo.FindByName(c.UserContext(), name); existing != nil {
			skipped++
			errors = append(errors, i18n.Tf(c.UserContext(), "role_import_duplicate_name", name))
			continue
		}
		lowerName := strings.ToLower(name)
		if seenNames[lowerName] {
			skipped++
			errors = append(errors, i18n.Tf(c.UserContext(), "role_import_duplicate_name", name))
			continue
		}
		seenNames[lowerName] = true

		// Create new role
		role := &models.Role{
			Name:          name,
			NameAr:        strings.TrimSpace(data.NameAr),
			Description:   data.Description,
			DescriptionAr: strings.TrimSpace(data.DescriptionAr),
			IsActive:      data.IsActive,
			IsSystem:      false, // Always set imported roles as non-system
		}
		if !isEPM940 {
			role.Code = strings.TrimSpace(data.Code)
		}

		if err := h.roleRepo.Create(c.UserContext(), role); err != nil {
			log.Printf("[RoleHandler] import: failed to create role %q: %v", data.Name, err)
			errors = append(errors, i18n.Tf(c.UserContext(), "role_import_failed_to_create", data.Name))
			continue
		}

		// Assign permissions if provided
		if len(data.PermissionIDs) > 0 {
			if err := h.roleRepo.AssignPermissions(c.UserContext(), role.ID, data.PermissionIDs); err != nil {
				log.Printf("[RoleHandler] import: failed to assign permissions for role %q: %v", data.Name, err)
				errors = append(errors, i18n.Tf(c.UserContext(), "role_import_created_permissions_failed", data.Name))
			}
		}

		imported++
	}

	utils.ReportImportErrors(c, errors)
	return utils.SuccessResponse(c, fiber.StatusOK, i18n.T(c.UserContext(), "import_completed"), map[string]interface{}{
		"imported": imported,
		"skipped":  skipped,
		"errors":   errors,
	})
}
