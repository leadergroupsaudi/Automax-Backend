package handlers

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/automax/backend/internal/models"
	"github.com/automax/backend/pkg/constants"
	"github.com/automax/backend/pkg/validation"
	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"
)

// A transition that assigns a unit needs dispatch:update. The handler has no
// service, so reaching the transition itself would panic: the 403 must come
// first and nothing is committed.
func TestTransitionWithUnitNeedsDispatchUpdate(t *testing.T) {
	if !validation.IsValidatorInitialized() {
		validation.InitValidatorRegistry()
	}
	user := &models.User{} // has incidents:transition via the route, not dispatch:update
	app := fiber.New()
	app.Post("/incidents/:id/transition", func(c *fiber.Ctx) error {
		c.Locals(constants.ContextKeys.User, user)
		c.Locals(constants.ContextKeys.UserID, uuid.New())
		return c.Next()
	}, (&IncidentHandler{}).ExecuteTransition)

	body := `{"transition_id":"` + uuid.NewString() + `","version":1,"unit_id":"` + uuid.NewString() + `"}`
	req := httptest.NewRequest(http.MethodPost, "/incidents/"+uuid.NewString()+"/transition", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	resp, err := app.Test(req, 5000)
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("status %d, want 403", resp.StatusCode)
	}
}
