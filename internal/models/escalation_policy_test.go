package models_test

import (
	"context"
	"testing"

	"github.com/automax/backend/internal/models"
	"github.com/automax/backend/pkg/validation"
)

// A policy without departments is sent with an empty department_ids list, which means none.
func TestEscalationPolicyRequestDepartments(t *testing.T) {
	validation.InitValidatorRegistry()
	ctx := context.Background()
	good, other := "6f1c2b3a-1d2e-4f5a-8b9c-0d1e2f3a4b5c", "0b9d6a1e-2f3c-4d5e-8a7b-1c2d3e4f5a6b"
	name := "Late alerts"

	cases := []struct {
		name  string
		depts []string
		valid bool
	}{
		{"not sent", nil, true},
		{"empty list", []string{}, true},
		{"one department", []string{good}, true},
		{"two departments", []string{good, other}, true},
		{"a broken id", []string{good, "abc"}, false},
		{"an empty id", []string{""}, false},
	}
	for _, tc := range cases {
		create := models.CreateEscalationPolicyRequest{Name: name, DepartmentIDs: tc.depts}
		update := models.UpdateEscalationPolicyRequest{Name: &name, DepartmentIDs: tc.depts}
		for kind, errs := range map[string]map[string]string{
			"create": validation.ValidateStruct(ctx, &create),
			"update": validation.ValidateStruct(ctx, &update),
		} {
			if got := len(errs) == 0; got != tc.valid {
				t.Errorf("%s, %s: valid %v, want %v (%v)", kind, tc.name, got, tc.valid, errs)
			}
		}
	}
}
