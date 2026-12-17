package handlers

import (
	"strings"

	"github.com/automax/backend/internal/services"
	"github.com/gofiber/fiber/v2"
)

const eoChangedEvent = "eo_changed"

func EOChangeBroadcast(hub *services.WSHub) fiber.Handler {
	return func(c *fiber.Ctx) error {
		err := c.Next()
		if hub == nil || err != nil || c.Method() == fiber.MethodGet || c.Method() == fiber.MethodHead {
			return err
		}
		path := strings.TrimRight(c.Path(), "/")
		if strings.HasSuffix(path, "/search") || strings.HasSuffix(path, "/names") {
			return nil
		}
		if status := c.Response().StatusCode(); status >= 200 && status < 300 {
			hub.BroadcastToAll(eoChangedEvent, nil)
		}
		return nil
	}
}
