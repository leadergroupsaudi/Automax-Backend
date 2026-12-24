package handlers

import (
	"github.com/automax/backend/internal/models"
	"github.com/automax/backend/internal/services"
	"github.com/automax/backend/pkg/i18n"
	"github.com/automax/backend/pkg/utils"
	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"
)

// Escalations is the escalation log of one record, one row per person, newest first.
func (h *EORecordHandler) Escalations(c *fiber.Ctx) error {
	_, entries, ok, err := h.eoEscalationLog(c)
	if !ok {
		return err
	}
	return utils.SuccessResponse(c, fiber.StatusOK, i18n.T(c.UserContext(), "eo_escalations_loaded"), entries)
}

// ExportEscalations is the same log as an Excel file.
func (h *EORecordHandler) ExportEscalations(c *fiber.Ctx) error {
	rec, entries, ok, err := h.eoEscalationLog(c)
	if !ok {
		return err
	}
	data, err := services.EOEscalationLogExcel(rec.Reference, entries, utils.ResolveTimezone(c.Query("timezone")))
	if err != nil {
		return utils.InternalErrorResponse(c, err, i18n.T(c.UserContext(), "internal_server_error"))
	}
	c.Set(fiber.HeaderContentType, "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet")
	c.Set(fiber.HeaderContentDisposition, eoContentDisposition("attachment", "escalation-log-"+rec.Reference+".xlsx"))
	return c.Send(data)
}

func (h *EORecordHandler) eoEscalationLog(c *fiber.Ctx) (*models.EORecord, []models.EORecordEscalationEntry, bool, error) {
	user, ok, err := eoActor(c)
	if !ok {
		return nil, nil, false, err
	}
	id, ok, err := eoParamUUID(c, "id")
	if !ok {
		return nil, nil, false, err
	}
	rec, ok, err := h.eoLoadRecord(c, id, user)
	if !ok {
		return nil, nil, false, err
	}
	ctx := c.UserContext()
	notices, err := h.records.EscalationNotices(ctx, rec)
	if err != nil {
		return nil, nil, false, utils.InternalErrorResponse(c, err, i18n.T(ctx, "internal_server_error"))
	}
	ids := make([]uuid.UUID, 0, len(notices))
	for _, n := range notices {
		if n.ReceivedBy != nil {
			ids = append(ids, *n.ReceivedBy)
		}
	}
	names, err := h.records.UserNames(ctx, ids)
	if err != nil {
		return nil, nil, false, utils.InternalErrorResponse(c, err, i18n.T(ctx, "internal_server_error"))
	}
	return rec, services.EOEscalationLog(notices, names), true, nil
}
