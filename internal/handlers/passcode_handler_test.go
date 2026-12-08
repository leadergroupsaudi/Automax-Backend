package handlers

import (
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/automax/backend/pkg/validation"
	"github.com/gofiber/fiber/v2"
	"github.com/redis/go-redis/v9"
)

// deadRedis returns a client for an address nothing listens on.
func deadRedis(t *testing.T) *redis.Client {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := ln.Addr().String()
	_ = ln.Close()
	c := redis.NewClient(&redis.Options{Addr: addr, DialTimeout: 200 * time.Millisecond, MaxRetries: -1})
	t.Cleanup(func() { _ = c.Close() })
	return c
}

func passcodeStatus(t *testing.T, app *fiber.App, method, path, body string) int {
	t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	resp, err := app.Test(req, 5000)
	if err != nil {
		t.Fatal(err)
	}
	return resp.StatusCode
}

func TestPasscodeLoginFailsClosedWithoutRedis(t *testing.T) {
	if !validation.IsValidatorInitialized() {
		validation.InitValidatorRegistry()
	}
	body := `{"user_id":"7b0f2b8e-6f0a-4c1e-9d3a-2a4c5e6f7a8b","passcode":"1234"}`
	for name, rc := range map[string]*redis.Client{"down": deadRedis(t), "nil": nil} {
		app := fiber.New()
		// svc is nil: the login must be rejected before the passcode is checked.
		app.Post("/auth/login/passcode", NewPassCodeHandler(nil, rc).Login)
		if got := passcodeStatus(t, app, http.MethodPost, "/auth/login/passcode", body); got != http.StatusServiceUnavailable {
			t.Fatalf("redis %s: status %d, want 503", name, got)
		}
	}
}

func TestPasscodeAdminRoutesNeedTargetUserID(t *testing.T) {
	app := fiber.New()
	h := NewPassCodeHandler(nil, nil)
	app.Put("/users/:userID/passcode", h.Set)
	app.Delete("/users/:userID/passcode", h.Remove)
	if got := passcodeStatus(t, app, http.MethodPut, "/users/not-a-uuid/passcode", `{"passcode":"1234"}`); got != http.StatusBadRequest {
		t.Fatalf("PUT with bad user id: status %d, want 400", got)
	}
	if got := passcodeStatus(t, app, http.MethodDelete, "/users/00000000-0000-0000-0000-000000000000/passcode", ""); got != http.StatusBadRequest {
		t.Fatalf("DELETE with nil user id: status %d, want 400", got)
	}
}
