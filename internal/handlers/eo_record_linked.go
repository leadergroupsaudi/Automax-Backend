package handlers

import (
	"github.com/automax/backend/internal/models"
	"github.com/automax/backend/pkg/i18n"
	"github.com/automax/backend/pkg/utils"
	"github.com/gofiber/fiber/v2"
)

func (h *EORecordHandler) Linked(c *fiber.Ctx) error {
	user, ok, err := eoActor(c)
	if !ok {
		return err
	}
	id, ok, err := eoParamUUID(c, "id")
	if !ok {
		return err
	}
	rec, ok, err := h.eoLoadRecord(c, id, user)
	if !ok {
		return err
	}
	ctx := c.UserContext()
	linkType := c.Query("link_type_key")
	from, err := h.records.LinksFrom(ctx, rec.ID)
	if err != nil {
		return utils.InternalErrorResponse(c, err, i18n.T(ctx, "internal_server_error"))
	}
	to, err := h.records.LinksTo(ctx, rec.ID)
	if err != nil {
		return utils.InternalErrorResponse(c, err, i18n.T(ctx, "internal_server_error"))
	}
	type side struct {
		link      models.EORecordLink
		direction string
	}
	sides := make([]side, 0, len(from)+len(to))
	for _, l := range from {
		sides = append(sides, side{l, "outgoing"})
	}
	for _, l := range to {
		sides = append(sides, side{l, "incoming"})
	}
	out := make([]models.EOLinkedRecord, 0, len(sides))
	for _, s := range sides {
		if linkType != "" && s.link.LinkTypeKey != linkType {
			continue
		}
		otherID, otherType := s.link.ToRecordID, s.link.ToRecordTypeID
		if s.direction == "incoming" {
			otherID, otherType = s.link.FromRecordID, s.link.FromRecordTypeID
		}
		other, err := h.records.GetByID(ctx, otherID, otherType)
		if err != nil {
			return utils.InternalErrorResponse(c, err, i18n.T(ctx, "internal_server_error"))
		}
		if other == nil {
			continue
		}
		visible, err := eoVisibleScoped(c, h.records, other, user)
		if err != nil {
			return utils.InternalErrorResponse(c, err, i18n.T(ctx, "internal_server_error"))
		}
		if !visible {
			continue
		}
		out = append(out, models.EOLinkedRecord{LinkTypeKey: s.link.LinkTypeKey, Direction: s.direction, Record: *other})
	}
	return utils.SuccessResponse(c, fiber.StatusOK, i18n.T(ctx, "eo_linked_loaded"), out)
}
