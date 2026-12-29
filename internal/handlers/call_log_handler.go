package handlers

import (
	"fmt"
	"log"
	"strconv"
	"strings"
	"time"

	"github.com/automax/backend/internal/models"
	"github.com/automax/backend/internal/services"
	"github.com/automax/backend/internal/storage"
	"github.com/automax/backend/pkg/constants"
	"github.com/automax/backend/pkg/i18n"
	"github.com/automax/backend/pkg/utils"
	"github.com/automax/backend/pkg/validation"
	"github.com/go-playground/validator/v10"
	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"
)

type CallLogHandler struct {
	service   services.CallLogService
	validator *validator.Validate
	userSvc   services.UserService
	storage   *storage.MinIOStorage
}

func NewCallLogHandler(service services.CallLogService, validator *validator.Validate, userSvc services.UserService, storage *storage.MinIOStorage) *CallLogHandler {
	return &CallLogHandler{
		service:   service,
		validator: validator,
		userSvc:   userSvc,
		storage:   storage,
	}
}

// CreateCallLog handles POST /admin/call-logs
func (h *CallLogHandler) CreateCallLog(c *fiber.Ctx) error {
	var req models.CallLogCreateRequest
	if err := c.BodyParser(&req); err != nil {
		return utils.ErrorResponse(c, fiber.StatusBadRequest, i18n.T(c.UserContext(), "invalid_request_body"))
	}

	if validationErrors := validation.ValidateStruct(c.UserContext(), &req); len(validationErrors) != 0 {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
			"success": false,
			"errors":  validationErrors,
		})
	}

	// Build participant data from extension or phone_number — stored as-is, resolved at read time.
	resolved := make([]models.ParticipantData, 0, len(req.Participants))
	for _, pi := range req.Participants {
		phone := pi.Extension
		if phone == "" {
			phone = pi.PhoneNumber
		}
		if phone == "" {
			return utils.ErrorResponse(c, fiber.StatusBadRequest, i18n.T(c.UserContext(), "each_participant_ext_or_phone"))
		}
		resolved = append(resolved, models.ParticipantData{Phone: phone})
	}

	callLog, err := h.service.CreateCallLog(c.UserContext(), &req, resolved)
	if err != nil {
		return utils.InternalErrorResponse(c, err, i18n.T(c.UserContext(), "internal_server_error"))
	}

	return c.Status(fiber.StatusCreated).JSON(fiber.Map{
		"success": true,
		"data":    callLog,
	})
}

// GetCallLog handles GET /admin/call-logs/:id
func (h *CallLogHandler) GetCallLog(c *fiber.Ctx) error {
	idStr := c.Params("id")
	id, err := uuid.Parse(idStr)
	if err != nil {
		return utils.ErrorResponse(c, fiber.StatusBadRequest, i18n.T(c.UserContext(), "invalid_call_log_id"))
	}

	callLog, err := h.service.GetCallLog(c.UserContext(), id)
	if err != nil {
		return utils.ErrorResponse(c, fiber.StatusNotFound, i18n.T(c.UserContext(), "call_log_not_found"))
	}

	return c.JSON(fiber.Map{
		"success": true,
		"data":    callLog,
	})
}

// UpdateCallLog handles PUT /admin/call-logs/:id
func (h *CallLogHandler) UpdateCallLog(c *fiber.Ctx) error {
	idStr := c.Params("id")
	id, err := uuid.Parse(idStr)
	if err != nil {
		return utils.ErrorResponse(c, fiber.StatusBadRequest, i18n.T(c.UserContext(), "invalid_call_log_id"))
	}

	var req models.CallLogUpdateRequest
	if err := c.BodyParser(&req); err != nil {
		return utils.ErrorResponse(c, fiber.StatusBadRequest, i18n.T(c.UserContext(), "invalid_request_body"))
	}

	if validationErrors := validation.ValidateStruct(c.UserContext(), &req); len(validationErrors) != 0 {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
			"success": false,
			"errors":  validationErrors,
		})
	}

	callLog, err := h.service.UpdateCallLog(c.UserContext(), id, &req)
	if err != nil {
		return utils.InternalErrorResponse(c, err, i18n.T(c.UserContext(), "internal_server_error"))
	}

	return c.JSON(fiber.Map{
		"success": true,
		"data":    callLog,
	})
}

// DeleteCallLog handles DELETE /admin/call-logs/:id
func (h *CallLogHandler) DeleteCallLog(c *fiber.Ctx) error {
	idStr := c.Params("id")
	id, err := uuid.Parse(idStr)
	if err != nil {
		return utils.ErrorResponse(c, fiber.StatusBadRequest, i18n.T(c.UserContext(), "invalid_call_log_id"))
	}

	if err := h.service.DeleteCallLog(c.UserContext(), id); err != nil {
		return utils.InternalErrorResponse(c, err, i18n.T(c.UserContext(), "internal_server_error"))
	}

	return c.JSON(fiber.Map{
		"success": true,
		"message": "Call log deleted successfully",
	})
}

// ListCallLogs handles GET /admin/call-logs
func (h *CallLogHandler) ListCallLogs(c *fiber.Ctx) error {
	var filter models.CallLogFilter

	if err := c.QueryParser(&filter); err != nil {
		return utils.ErrorResponse(c, fiber.StatusBadRequest, i18n.T(c.UserContext(), "invalid_query_parameters"))
	}

	if validationErrors := validation.ValidateStruct(c.UserContext(), &filter); len(validationErrors) != 0 {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
			"success": false,
			"errors":  validationErrors,
		})
	}

	// QueryParser cannot parse plain YYYY-MM-DD into *time.Time; do it manually.
	// Use time.Local so date-only strings cover the entire local day, not UTC midnight.
	if startStr := c.Query("start_date"); startStr != "" {
		if t, err := time.Parse("2006-01-02", startStr); err == nil {
			localStart := time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.Local)
			filter.StartDate = &localStart
		} else if t, err := time.Parse(time.RFC3339, startStr); err == nil {
			filter.StartDate = &t
		}
	}
	if endStr := c.Query("end_date"); endStr != "" {
		if t, err := time.Parse("2006-01-02", endStr); err == nil {
			localEnd := time.Date(t.Year(), t.Month(), t.Day(), 23, 59, 59, 999999999, time.Local)
			filter.EndDate = &localEnd
		} else if t, err := time.Parse(time.RFC3339, endStr); err == nil {
			filter.EndDate = &t
		}
	}

	if key := parseCallSearchParams(c.Query("agent_id"), &filter); key != "" {
		return utils.ErrorResponse(c, fiber.StatusBadRequest, i18n.T(c.UserContext(), key))
	}

	user, ok := c.Locals(constants.ContextKeys.User).(*models.User)
	if !ok || user == nil || user.ID == uuid.Nil {
		return utils.ErrorResponse(c, fiber.StatusUnauthorized, i18n.T(c.UserContext(), "user_not_authenticated"))
	}

	// Super admins, and users granted call-logs:view_all, may widen the scope with
	// ?agent_id= (one or more) or ?all=true. Refused for everyone else, who stays
	// scoped to their own calls.
	scope := "self"
	perspectiveID := user.ID        // whose phone/ext drives direction + duration
	filter.ParticipantID = &user.ID // whose calls are returned

	// HasPermission short-circuits to true for super admins, so this covers both.
	if len(filter.AgentIDs) > 0 || filter.All {
		if user.HasPermission("call-logs:view_all") {
			scope = widenCallLogScope(&filter, &perspectiveID)
		} else {
			return utils.ErrorResponse(c, fiber.StatusForbidden, i18n.T(c.UserContext(), "insufficient_permissions"))
		}
	}

	items, total, err := h.service.ListCallLogsSummary(c.UserContext(), &filter, perspectiveID)
	if err != nil {
		return utils.InternalErrorResponse(c, err, i18n.T(c.UserContext(), "internal_server_error"))
	}

	// ListCallLogsSummary clamps Page/Limit on the filter it was handed, so these
	// are populated by now; guard the division anyway.
	totalPages := 0
	if filter.Limit > 0 {
		totalPages = (int(total) + filter.Limit - 1) / filter.Limit
	}

	return c.JSON(fiber.Map{
		"success":     true,
		"data":        items,
		"scope":       scope,
		"total_items": total,
		"total_pages": totalPages,
		"page":        filter.Page,
		"limit":       filter.Limit,
	})
}

// GetStats handles GET /admin/call-logs/stats
func (h *CallLogHandler) GetStats(c *fiber.Ctx) error {
	stats, err := h.service.GetStats(c.UserContext())
	if err != nil {
		return utils.InternalErrorResponse(c, err, i18n.T(c.UserContext(), "internal_server_error"))
	}

	return c.JSON(fiber.Map{
		"success": true,
		"data":    stats,
	})
}

// resolvePhone wraps a raw phone/extension string into ParticipantData.
// Resolution against the users table happens at read time, not write time.
func resolvePhone(phone string) models.ParticipantData {
	return models.ParticipantData{Phone: phone}
}

// StartCall handles POST /api/v1/calls/start
//
// Payload for a direct call:
//
//	{ "call_uuid":"...", "call_type":"direct",
//	  "initiator":{"phone":"101"}, "recipient":{"phone":"+919876543210"} }
//
// Payload for a group call:
//
//	{ "call_uuid":"...", "call_type":"group",
//	  "initiator":{"phone":"101"}, "participants":[{"phone":"102"},{"phone":"..."}] }
func (h *CallLogHandler) StartCall(c *fiber.Ctx) error {
	var req models.StartCallRequest
	if err := c.BodyParser(&req); err != nil {
		return utils.ErrorResponse(c, fiber.StatusBadRequest, "Invalid request body")
	}

	if validationErrors := validation.ValidateStruct(c.UserContext(), &req); len(validationErrors) != 0 {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
			"success": false,
			"errors":  validationErrors,
		})
	}

	if req.Initiator.Phone == "" {
		return utils.ErrorResponse(c, fiber.StatusBadRequest, i18n.T(c.UserContext(), "initiator_phone_required"))
	}
	if req.CallType == "direct" && req.Recipient == nil {
		return utils.ErrorResponse(c, fiber.StatusBadRequest, i18n.T(c.UserContext(), "direct_call_needs_recipient"))
	}
	if req.CallType == "group" && len(req.Participants) == 0 {
		return utils.ErrorResponse(c, fiber.StatusBadRequest, i18n.T(c.UserContext(), "group_call_needs_participant"))
	}

	initiator := resolvePhone(req.Initiator.Phone)

	var parties []models.StartCallParty
	if req.CallType == "direct" {
		parties = []models.StartCallParty{*req.Recipient}
	} else {
		parties = req.Participants
	}

	recipients := make([]models.ParticipantData, 0, len(parties))
	for _, p := range parties {
		if p.Phone == "" {
			return utils.ErrorResponse(c, fiber.StatusBadRequest, i18n.T(c.UserContext(), "each_participant_phone"))
		}
		recipients = append(recipients, resolvePhone(p.Phone))
	}

	callLog, err := h.service.StartCall(c.UserContext(), req.CallUUID, req.CallType, initiator, recipients)
	if err != nil {
		return utils.InternalErrorResponse(c, err, i18n.T(c.UserContext(), "internal_server_error"))
	}

	return c.Status(fiber.StatusCreated).JSON(fiber.Map{
		"success": true,
		"data":    callLog,
	})
}

// EndCall handles POST /api/v1/calls/:call_uuid/end
func (h *CallLogHandler) EndCall(c *fiber.Ctx) error {
	callUUID := c.Params("call_uuid")
	if callUUID == "" {
		return utils.ErrorResponse(c, fiber.StatusBadRequest, i18n.T(c.UserContext(), "call_uuid_required"))
	}

	var req struct {
		EndAt  *time.Time `json:"end_at,omitempty"`
		Status string     `json:"status" validate:"required"`
	}

	if err := c.BodyParser(&req); err != nil {
		return utils.ErrorResponse(c, fiber.StatusBadRequest, i18n.T(c.UserContext(), "invalid_request_body"))
	}

	if validationErrors := validation.ValidateStruct(c.UserContext(), &req); len(validationErrors) != 0 {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
			"success": false,
			"errors":  validationErrors,
		})
	}

	callLog, err := h.service.EndCall(c.UserContext(), callUUID, req.EndAt, req.Status)
	if err != nil {
		return utils.InternalErrorResponse(c, err, i18n.T(c.UserContext(), "internal_server_error"))
	}

	return c.JSON(fiber.Map{
		"success": true,
		"data":    callLog,
	})
}

// JoinCall handles POST /api/v1/calls/:call_uuid/join
func (h *CallLogHandler) JoinCall(c *fiber.Ctx) error {
	callUUID := c.Params("call_uuid")
	if callUUID == "" {
		return utils.ErrorResponse(c, fiber.StatusBadRequest, i18n.T(c.UserContext(), "call_uuid_required"))
	}

	var req struct {
		Phone string `json:"phone"`
	}

	if err := c.BodyParser(&req); err != nil {
		return utils.ErrorResponse(c, fiber.StatusBadRequest, i18n.T(c.UserContext(), "invalid_request_body"))
	}

	if req.Phone == "" {
		return utils.ErrorResponse(c, fiber.StatusBadRequest, i18n.T(c.UserContext(), "phone_required"))
	}

	if err := h.service.JoinCall(c.UserContext(), callUUID, req.Phone); err != nil {
		return utils.InternalErrorResponse(c, err, i18n.T(c.UserContext(), "internal_server_error"))
	}

	return c.JSON(fiber.Map{
		"success": true,
		"message": "Successfully joined the call",
	})
}

// GetCallLogsByExtension handles GET /api/v1/call-logs/extension/:extension
func (h *CallLogHandler) GetCallLogsByExtension(c *fiber.Ctx) error {
	extension := c.Params("extension")
	if extension == "" {
		return utils.ErrorResponse(c, fiber.StatusBadRequest, i18n.T(c.UserContext(), "extension_required"))
	}

	page, _ := strconv.Atoi(c.Query("page", "1"))
	limit, _ := strconv.Atoi(c.Query("limit", "10"))

	// Verify the extension exists, then find calls by the stored phone/extension value.
	if _, err := h.userSvc.FindByExtension(c.UserContext(), extension); err != nil {
		return utils.ErrorResponse(c, fiber.StatusNotFound, i18n.T(c.UserContext(), "user_with_ext_not_found"))
	}

	callLogs, total, err := h.service.GetCallLogsByPhone(c.UserContext(), extension, page, limit)
	if err != nil {
		return utils.InternalErrorResponse(c, err, i18n.T(c.UserContext(), "internal_server_error"))
	}

	totalPages := (int(total) + limit - 1) / limit

	return c.JSON(fiber.Map{
		"success":      true,
		"extension_id": extension,
		"data":         callLogs,
		"total_items":  total,
		"total_pages":  totalPages,
		"page":         page,
		"limit":        limit,
	})
}

// Attachments

func (h *CallLogHandler) UploadAttachment(c *fiber.Ctx) error {
	callUUID := c.Params("call_uuid")
	if callUUID == "" {
		return utils.ErrorResponse(c, fiber.StatusBadRequest, i18n.T(c.UserContext(), "call_uuid_required"))
	}

	file, err := c.FormFile("file")
	if err != nil {
		return utils.ErrorResponse(c, fiber.StatusBadRequest, i18n.T(c.UserContext(), "no_file_uploaded"))
	}

	src, err := file.Open()
	if err != nil {
		return utils.ErrorResponse(c, fiber.StatusInternalServerError, i18n.T(c.UserContext(), "failed_to_read_file"))
	}
	defer src.Close()

	log.Printf("[UploadAttachment] call_uuid=%s filename=%s declared_size=%d mime=%s",
		callUUID, file.Filename, file.Size, file.Header.Get("Content-Type"))

	folder := fmt.Sprintf("calls/%s", callUUID)
	filePath, err := h.storage.UploadFile(c.UserContext(), src, file, folder)
	if err != nil {
		return utils.ErrorResponse(c, fiber.StatusInternalServerError, i18n.T(c.UserContext(), "failed_to_upload_file"))
	}

	log.Printf("[UploadAttachment] stored at path=%s", filePath)

	userID := c.Locals(constants.ContextKeys.UserID).(uuid.UUID)

	mimeType := file.Header.Get("Content-Type")
	if mimeType == "audio/wave" {
		mimeType = "audio/wav"
	}

	attachment := &models.CallLogAttachment{
		FileName:     file.Filename,
		FileSize:     file.Size,
		MimeType:     mimeType,
		FilePath:     filePath,
		UploadedByID: userID,
	}

	if err := h.service.AddAttachment(c.UserContext(), callUUID, attachment); err != nil {
		return utils.InternalErrorResponse(c, err, i18n.T(c.UserContext(), "internal_server_error"))
	}

	return utils.SuccessResponse(c, fiber.StatusCreated, i18n.T(c.UserContext(), "attachment_uploaded"), map[string]interface{}{"success": true})
}

func (h *CallLogHandler) GetSipInfo(c *fiber.Ctx) error {
	sipInfo, err := h.service.GetSipInfo(c.UserContext())
	if err != nil {
		return utils.InternalErrorResponse(c, err, i18n.T(c.UserContext(), "internal_server_error"))
	}

	return c.JSON(fiber.Map{
		"success": true,
		"data":    sipInfo,
	})
}

// parseCallSearchParams parses agent_id (comma-separated), checks the numbers
// are digits with an optional leading + and that end_date is not before
// start_date. Returns an i18n error key, or "".
func parseCallSearchParams(agentIDStr string, filter *models.CallLogFilter) string {
	for _, n := range []*string{&filter.CallerNumber, &filter.DialedNumber} {
		// The + is dropped so +9665… also finds numbers stored as 9665…; an
		// unencoded + arrives as a space, hence the TrimSpace.
		*n = strings.TrimPrefix(strings.TrimSpace(*n), "+")
		if !isDigits(*n) {
			return "call_search_invalid_number"
		}
	}
	if filter.StartDate != nil && filter.EndDate != nil && filter.EndDate.Before(*filter.StartDate) {
		return "call_search_end_before_start"
	}
	if agentIDStr != "" {
		var ids []uuid.UUID
		seen := map[uuid.UUID]bool{}
		for _, part := range strings.Split(agentIDStr, ",") {
			id, err := uuid.Parse(strings.TrimSpace(part))
			if err != nil {
				return "call_search_invalid_agent_ids"
			}
			if !seen[id] {
				seen[id] = true
				ids = append(ids, id)
			}
		}
		filter.AgentIDs = ids
	}
	return ""
}

// widenCallLogScope applies agent_id / all for a view_all user and returns the
// scope. One agent wins over all and is shown from that agent's side.
func widenCallLogScope(filter *models.CallLogFilter, perspectiveID *uuid.UUID) string {
	switch {
	case len(filter.AgentIDs) == 1:
		id := filter.AgentIDs[0]
		filter.ParticipantID = &id
		filter.AgentIDs = nil // scoped by ParticipantID
		*perspectiveID = id
		return "agent"
	case len(filter.AgentIDs) > 1:
		filter.ParticipantID = nil
		return "agents"
	default: // all
		filter.ParticipantID = nil
		return "all"
	}
}

// isDigits reports whether s has only 0-9 (empty is allowed).
func isDigits(s string) bool {
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}
