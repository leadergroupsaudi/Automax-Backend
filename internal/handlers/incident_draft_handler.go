package handlers

import (
	"context"
	"errors"
	"fmt"
	"io"
	"mime"
	"strings"
	"unicode/utf8"

	"github.com/automax/backend/internal/config"
	"github.com/automax/backend/internal/middleware"
	"github.com/automax/backend/internal/models"
	"github.com/automax/backend/internal/repository"
	"github.com/automax/backend/internal/services"
	"github.com/automax/backend/pkg/constants"
	"github.com/automax/backend/pkg/i18n"
	"github.com/automax/backend/pkg/utils"
	"github.com/automax/backend/pkg/validation"
	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"
)

// IncidentDraftHandler serves owner-only draft endpoints; another user's draft looks missing.
// Publishing goes through POST /incidents with draft_id, so it gets the normal create checks.
type IncidentDraftHandler struct {
	service      services.IncidentDraftService
	cfg          *config.Config
	actionLogSvc services.ActionLogService
}

func NewIncidentDraftHandler(service services.IncidentDraftService, cfg *config.Config, actionLogSvc services.ActionLogService) *IncidentDraftHandler {
	return &IncidentDraftHandler{service: service, cfg: cfg, actionLogSvc: actionLogSvc}
}

func draftOwner(c *fiber.Ctx) uuid.UUID {
	return c.Locals(constants.ContextKeys.UserID).(uuid.UUID)
}

// draftFormatErrors runs Create Incident's format and length checks, not the required ones.
// It normalizes req like Create does and uses the same error keys.
func draftFormatErrors(ctx context.Context, cfg *config.Config, req *models.IncidentCreateRequest) map[string]string {
	// Pickers not chosen yet arrive as "": no value, not a malformed id.
	for _, p := range []**string{&req.ClassificationID, &req.LocationID, &req.AssigneeID, &req.DepartmentID,
		&req.DueDate, &req.ConcernedAuthorityID, &req.ReporterNationalityID} {
		if *p != nil && strings.TrimSpace(**p) == "" {
			*p = nil
		}
	}
	req.CallerIdentityText = strings.TrimSpace(req.CallerIdentityText)
	req.CooperationStatus = strings.ToLower(strings.TrimSpace(req.CooperationStatus))

	errs := validation.ValidateStructFormat(ctx, req)
	if errs == nil {
		errs = map[string]string{}
	}
	if req.AlternateMobile != "" && utils.SameMobile(req.AlternateMobile, req.ReporterPhone) {
		errs["alternate_mobile"] = i18n.T(ctx, "alternate_mobile_same_as_primary")
	}
	if cfg.IsNazaha() {
		req.TrimNazahaFields()
		if req.CallerNumber != "" {
			req.CallerNumber = utils.NormalizeMobile(req.CallerNumber, utils.SystemCountryCode())
		}
		for field, msg := range validateNazahaFields(ctx, req) {
			if _, exists := errs[field]; !exists {
				errs[field] = msg
			}
		}
	} else {
		req.ClearNazahaFields()
	}
	// Same EPM940 description limit as Create.
	if strings.EqualFold(strings.TrimSpace(cfg.ClientCode), constants.CLIENT_CODE.EPM940) &&
		utf8.RuneCountInString(req.Description) > cfg.MaxDescriptionLength {
		errs["Description"] = i18n.T(ctx, "max_description_length_exceeded")
	}
	return errs
}

// parseSaveRequest binds and checks a save body; on failure it writes the response.
func (h *IncidentDraftHandler) parseSaveRequest(c *fiber.Ctx) (req models.IncidentDraftSaveRequest, ok bool, err error) {
	ctx := c.UserContext()
	if perr := c.BodyParser(&req); perr != nil {
		return req, false, utils.ErrorResponse(c, fiber.StatusBadRequest, i18n.T(ctx, "invalid_request_body"))
	}
	errs := draftFormatErrors(ctx, h.cfg, &req.Data)
	if req.Completion != nil {
		for field, msg := range validation.ValidateStruct(ctx, req.Completion) {
			errs["completion."+field] = msg
		}
	}
	for field, msg := range validation.ValidateStruct(ctx, &struct {
		Version         int    `validate:"omitempty,min=0"`
		ClientRequestID string `validate:"omitempty,max=100"`
	}{req.Version, req.ClientRequestID}) {
		errs[field] = msg
	}
	if len(errs) != 0 {
		return req, false, c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
			"success": false,
			"error":   i18n.T(ctx, "incident_draft_invalid_fields"),
			"errors":  errs,
		})
	}
	return req, true, nil
}

// draftError maps service errors to HTTP responses.
func (h *IncidentDraftHandler) draftError(c *fiber.Ctx, err error) error {
	ctx := c.UserContext()
	switch {
	case errors.Is(err, services.ErrDraftNotFound), errors.Is(err, repository.ErrDraftAttachmentNotFound):
		return utils.ErrorResponse(c, fiber.StatusNotFound, i18n.T(ctx, err.Error()))
	case errors.Is(err, services.ErrDraftVersionConflict), errors.Is(err, services.ErrDraftRequestPending):
		return utils.ErrorResponse(c, fiber.StatusConflict, i18n.T(ctx, err.Error()))
	case errors.Is(err, services.ErrDraftEmpty):
		return utils.ErrorResponse(c, fiber.StatusBadRequest, i18n.T(ctx, err.Error()))
	default:
		return utils.InternalErrorResponse(c, err, i18n.T(ctx, "internal_server_error"))
	}
}

func (h *IncidentDraftHandler) logAction(c *fiber.Ctx, action, resourceID, description string) {
	if h.actionLogSvc == nil {
		return
	}
	middleware.LogAction(c, h.actionLogSvc, &services.LogActionParams{
		Action:      action,
		Module:      "incident_drafts",
		ResourceID:  resourceID,
		Description: description,
		Status:      "success",
	})
}

func parseDraftID(c *fiber.Ctx) (uuid.UUID, error) {
	id, err := uuid.Parse(c.Params("id"))
	if err != nil {
		return uuid.Nil, utils.ErrorResponse(c, fiber.StatusBadRequest, i18n.T(c.UserContext(), "invalid_draft_id"))
	}
	return id, nil
}

// Settings handles GET /incident-drafts/settings
func (h *IncidentDraftHandler) Settings(c *fiber.Ctx) error {
	return utils.SuccessResponse(c, fiber.StatusOK, i18n.T(c.UserContext(), "incident_draft_settings_retrieved"), h.service.Settings())
}

// Create handles POST /incident-drafts
func (h *IncidentDraftHandler) Create(c *fiber.Ctx) error {
	req, ok, err := h.parseSaveRequest(c)
	if !ok {
		return err
	}
	resp, err := h.service.Create(c.UserContext(), &req, draftOwner(c))
	if err != nil {
		return h.draftError(c, err)
	}
	h.logAction(c, "create", resp.ID.String(), fmt.Sprintf("Saved incident draft %s", resp.DraftNumber))
	return utils.SuccessResponse(c, fiber.StatusCreated, i18n.T(c.UserContext(), "incident_draft_created"), resp)
}

// Update handles PUT /incident-drafts/:id. Not action-logged because auto-save calls it.
func (h *IncidentDraftHandler) Update(c *fiber.Ctx) error {
	id, err := parseDraftID(c)
	if err != nil {
		return err
	}
	req, ok, err := h.parseSaveRequest(c)
	if !ok {
		return err
	}
	resp, err := h.service.Update(c.UserContext(), id, &req, draftOwner(c))
	if err != nil {
		return h.draftError(c, err)
	}
	return utils.SuccessResponse(c, fiber.StatusOK, i18n.T(c.UserContext(), "incident_draft_updated"), resp)
}

// GetByID handles GET /incident-drafts/:id
func (h *IncidentDraftHandler) GetByID(c *fiber.Ctx) error {
	id, err := parseDraftID(c)
	if err != nil {
		return err
	}
	resp, err := h.service.Get(c.UserContext(), id, draftOwner(c))
	if err != nil {
		return h.draftError(c, err)
	}
	return utils.SuccessResponse(c, fiber.StatusOK, i18n.T(c.UserContext(), "incident_draft_retrieved"), resp)
}

// List handles GET /incident-drafts
func (h *IncidentDraftHandler) List(c *fiber.Ctx) error {
	var filter models.IncidentDraftFilter
	if err := c.QueryParser(&filter); err != nil {
		return utils.ErrorResponse(c, fiber.StatusBadRequest, i18n.T(c.UserContext(), "invalid_request_body"))
	}
	if validationErrors := validation.ValidateStruct(c.UserContext(), &filter); len(validationErrors) != 0 {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"success": false, "errors": validationErrors})
	}
	if filter.Page < 1 {
		filter.Page = 1
	}
	if filter.Limit < 1 || filter.Limit > 100 {
		filter.Limit = 20
	}

	items, total, err := h.service.List(c.UserContext(), draftOwner(c), &filter)
	if err != nil {
		return h.draftError(c, err)
	}
	return utils.PaginatedSuccessResponse(c, items, filter.Page, filter.Limit, total)
}

// Count handles GET /incident-drafts/count
func (h *IncidentDraftHandler) Count(c *fiber.Ctx) error {
	n, err := h.service.Count(c.UserContext(), draftOwner(c))
	if err != nil {
		return h.draftError(c, err)
	}
	return utils.SuccessResponse(c, fiber.StatusOK, i18n.T(c.UserContext(), "incident_drafts_retrieved"), fiber.Map{"count": n})
}

// Delete handles DELETE /incident-drafts/:id
func (h *IncidentDraftHandler) Delete(c *fiber.Ctx) error {
	id, err := parseDraftID(c)
	if err != nil {
		return err
	}
	if err := h.service.Delete(c.UserContext(), id, draftOwner(c)); err != nil {
		return h.draftError(c, err)
	}
	h.logAction(c, "delete", id.String(), "Deleted incident draft")
	return utils.SuccessResponse(c, fiber.StatusOK, i18n.T(c.UserContext(), "incident_draft_deleted"), nil)
}

// UploadAttachment handles POST /incident-drafts/:id/attachments (multipart field "file").
func (h *IncidentDraftHandler) UploadAttachment(c *fiber.Ctx) error {
	id, err := parseDraftID(c)
	if err != nil {
		return err
	}
	header, ferr := c.FormFile("file")
	if ferr != nil {
		return utils.ErrorResponse(c, fiber.StatusBadRequest, i18n.T(c.UserContext(), "incident_draft_file_required"))
	}
	src, oerr := header.Open()
	if oerr != nil {
		return utils.ErrorResponse(c, fiber.StatusInternalServerError, i18n.T(c.UserContext(), "failed_to_read_file"))
	}
	defer src.Close()

	resp, err := h.service.AddAttachment(c.UserContext(), id, draftOwner(c), src, header)
	if err != nil {
		if errors.Is(err, services.ErrDraftNotFound) {
			return h.draftError(c, err)
		}
		return utils.InternalErrorResponse(c, err, i18n.T(c.UserContext(), "failed_to_upload_file"))
	}
	return utils.SuccessResponse(c, fiber.StatusCreated, i18n.T(c.UserContext(), "incident_draft_attachment_uploaded"), resp)
}

// ListAttachments handles GET /incident-drafts/:id/attachments
func (h *IncidentDraftHandler) ListAttachments(c *fiber.Ctx) error {
	id, err := parseDraftID(c)
	if err != nil {
		return err
	}
	resp, err := h.service.ListAttachments(c.UserContext(), id, draftOwner(c))
	if err != nil {
		return h.draftError(c, err)
	}
	return utils.SuccessResponse(c, fiber.StatusOK, i18n.T(c.UserContext(), "incident_draft_attachments_retrieved"), resp)
}

// DownloadAttachment handles GET /incident-drafts/:id/attachments/:attachment_id
func (h *IncidentDraftHandler) DownloadAttachment(c *fiber.Ctx) error {
	id, err := parseDraftID(c)
	if err != nil {
		return err
	}
	attID, perr := uuid.Parse(c.Params("attachment_id"))
	if perr != nil {
		return utils.ErrorResponse(c, fiber.StatusBadRequest, i18n.T(c.UserContext(), "invalid_attachment_id"))
	}
	att, file, err := h.service.OpenAttachment(c.UserContext(), id, attID, draftOwner(c))
	if err != nil {
		if errors.Is(err, services.ErrDraftNotFound) || errors.Is(err, repository.ErrDraftAttachmentNotFound) {
			return h.draftError(c, err)
		}
		return utils.ErrorResponse(c, fiber.StatusInternalServerError, i18n.T(c.UserContext(), "failed_to_retrieve_file"))
	}
	defer file.Close()

	data, rerr := io.ReadAll(file)
	if rerr != nil {
		return utils.ErrorResponse(c, fiber.StatusInternalServerError, i18n.T(c.UserContext(), "failed_to_read_file"))
	}
	contentType := att.MimeType
	if contentType == "" {
		contentType = "application/octet-stream"
	}
	c.Set("Content-Type", contentType)
	// FormatMediaType encodes non-ASCII (e.g. Arabic) names, like incident downloads.
	if cd := mime.FormatMediaType("attachment", map[string]string{"filename": att.FileName}); cd != "" {
		c.Set("Content-Disposition", cd)
	} else {
		c.Set("Content-Disposition", "attachment")
	}
	return c.Send(data)
}

// DeleteAttachment handles DELETE /incident-drafts/:id/attachments/:attachment_id
func (h *IncidentDraftHandler) DeleteAttachment(c *fiber.Ctx) error {
	id, err := parseDraftID(c)
	if err != nil {
		return err
	}
	attID, perr := uuid.Parse(c.Params("attachment_id"))
	if perr != nil {
		return utils.ErrorResponse(c, fiber.StatusBadRequest, i18n.T(c.UserContext(), "invalid_attachment_id"))
	}
	if err := h.service.DeleteAttachment(c.UserContext(), id, attID, draftOwner(c)); err != nil {
		return h.draftError(c, err)
	}
	return utils.SuccessResponse(c, fiber.StatusOK, i18n.T(c.UserContext(), "incident_draft_attachment_deleted"), nil)
}
