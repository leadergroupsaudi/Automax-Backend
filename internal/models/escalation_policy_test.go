package models_test

import (
	"context"
	"testing"

	"github.com/automax/backend/internal/models"
	"github.com/automax/backend/pkg/validation"
)

// A policy without a department is sent with department_id "", which means none.
func TestEscalationPolicyRequestDepartment(t *testing.T) {
	validation.InitValidatorRegistry()
	ctx := context.Background()
	empty, bad, good := "", "abc", "6f1c2b3a-1d2e-4f5a-8b9c-0d1e2f3a4b5c"
	name := "Late alerts"

	cases := []struct {
		dept  *string
		valid bool
	}{
		{nil, true},
		{&empty, true},
		{&good, true},
		{&bad, false},
	}
	for _, tc := range cases {
		create := models.CreateEscalationPolicyRequest{Name: name, DepartmentID: tc.dept}
		update := models.UpdateEscalationPolicyRequest{Name: &name, DepartmentID: tc.dept}
		for kind, errs := range map[string]map[string]string{
			"create": validation.ValidateStruct(ctx, &create),
			"update": validation.ValidateStruct(ctx, &update),
		} {
			if got := len(errs) == 0; got != tc.valid {
				dept := "nil"
				if tc.dept != nil {
					dept = *tc.dept
				}
				t.Errorf("%s with department %q: valid %v, want %v (%v)", kind, dept, got, tc.valid, errs)
			}
		}
	}
}
