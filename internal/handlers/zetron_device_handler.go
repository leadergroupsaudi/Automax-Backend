package handlers

import (
	"strconv"

	"github.com/automax/backend/internal/models"
	"github.com/automax/backend/internal/services"
	"github.com/automax/backend/pkg/utils"
	"github.com/gofiber/fiber/v2"
)

type ZetronDeviceHandler struct {
	svc *services.ZetronDeviceService
}

func NewZetronDeviceHandler(svc *services.ZetronDeviceService) *ZetronDeviceHandler {
	return &ZetronDeviceHandler{svc: svc}
}

func (h *ZetronDeviceHandler) Get(c *fiber.Ctx) error {
	row, err := h.svc.Get(c.UserContext())
	if err != nil {
		return utils.ErrorResponse(c, fiber.StatusInternalServerError, "Failed to load Zetron device settings")
	}
	return utils.SuccessResponse(c, fiber.StatusOK, "Zetron device settings", row)
}

func (h *ZetronDeviceHandler) Update(c *fiber.Ctx) error {
	var req models.ZetronDeviceSettingsUpdate
	if err := c.BodyParser(&req); err != nil {
		return utils.ErrorResponse(c, fiber.StatusBadRequest, "invalid request body")
	}
	row, err := h.svc.Update(c.UserContext(), req)
	if err != nil {
		if services.ZetronDisabled(err) {
			return utils.ErrorResponse(c, fiber.StatusConflict, "Zetron is disabled in the environment")
		}
		return utils.ErrorResponse(c, fiber.StatusBadRequest, err.Error())
	}
	return utils.SuccessResponse(c, fiber.StatusOK, "Zetron device settings saved", row)
}

func (h *ZetronDeviceHandler) ListLogs(c *fiber.Ctx) error {
	page, _ := strconv.Atoi(c.Query("page", "1"))
	limit, _ := strconv.Atoi(c.Query("limit", "20"))
	rows, total, err := h.svc.ListLogs(c.UserContext(), page, limit)
	if err != nil {
		return utils.ErrorResponse(c, fiber.StatusInternalServerError, "Failed to load Zetron audit logs")
	}
	if page < 1 {
		page = 1
	}
	if limit < 1 || limit > 100 {
		limit = 20
	}
	return c.JSON(fiber.Map{
		"success":     true,
		"message":     "Zetron audit logs",
		"data":        rows,
		"page":        page,
		"limit":       limit,
		"total_items": total,
	})
}
