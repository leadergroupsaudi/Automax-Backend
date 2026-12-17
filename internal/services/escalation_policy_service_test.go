package services

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/automax/backend/internal/models"
	"github.com/automax/backend/internal/repository"
)

type epPolicies struct {
	repository.EscalationPolicyRepository
	byID   map[uuid.UUID]*models.EscalationPolicy
	byDept map[uuid.UUID]*models.EscalationPolicy
}

func (f *epPolicies) FindActiveByDepartment(_ context.Context, id uuid.UUID) (*models.EscalationPolicy, error) {
	return f.byDept[id], nil
}

func (f *epPolicies) FindByID(_ context.Context, id uuid.UUID) (*models.EscalationPolicy, error) {
	p := f.byID[id]
	if p == nil {
		return nil, errors.New("not found")
	}
	cp := *p
	return &cp, nil
}

func (f *epPolicies) Create(_ context.Context, p *models.EscalationPolicy) error {
	p.ID = uuid.New()
	f.byID[p.ID] = p
	return nil
}

func (f *epPolicies) Update(_ context.Context, p *models.EscalationPolicy) error {
	f.byID[p.ID] = p
	return nil
}

func TestEscalationPolicyDepartmentStepUsers(t *testing.T) {
	media := &models.Department{ID: uuid.New(), Name: "Media Office"}
	legal := &models.Department{ID: uuid.New(), Name: "Legal Affairs"}
	office := &models.Department{ID: uuid.New(), Name: "Executive Office"}
	manager := &models.Role{ID: uuid.New(), Name: "Department Manager"}
	officeRole := &models.Role{ID: uuid.New(), Name: "Executive Office"}
	u1, u2, u3, u4 := models.User{ID: uuid.New()}, models.User{ID: uuid.New()}, models.User{ID: uuid.New()}, models.User{ID: uuid.New()}

	// one policy for Media Office and Legal Affairs
	policy := &models.EscalationPolicy{ID: uuid.New(), Name: "Late alerts", IsActive: true,
		DepartmentIDs: models.TextArray{media.ID.String(), legal.ID.String()}, Departments: []models.Department{*media, *legal},
		Steps: []models.EscalationPolicyStep{
			{StepOrder: 1, Targets: []models.EscalationPolicyStepTarget{{PolicyDepartments: true, RoleID: &manager.ID, Role: manager,
				ExcludedUserIDs: models.TextArray{u2.ID.String()}}}},
			{StepOrder: 2, Targets: []models.EscalationPolicyStepTarget{{DepartmentID: &legal.ID, Department: legal, RoleID: &manager.ID, Role: manager}}},
			{StepOrder: 3, Targets: []models.EscalationPolicyStepTarget{{DepartmentID: &office.ID, Department: office, RoleID: &officeRole.ID, Role: officeRole}}},
		}}
	users := &eoEscUsers{holders: map[[2]uuid.UUID][]models.User{
		{media.ID, manager.ID}:     {u1, u2},
		{legal.ID, manager.ID}:     {u4},
		{office.ID, officeRole.ID}: {u3},
	}}
	s := NewEscalationPolicyService(&epPolicies{byDept: map[uuid.UUID]*models.EscalationPolicy{media.ID: policy, legal.ID: policy}}, users)

	cases := []struct {
		name  string
		dept  uuid.UUID
		step  int
		want  []models.User
		label string
	}{
		{"step 1 goes to the managers of both departments, without the removed user", media.ID, 1, []models.User{u1, u4},
			`Media Office + Legal Affairs · Department Manager (escalation policy "Late alerts")`},
		{"a Legal Affairs record uses the same policy", legal.ID, 1, []models.User{u1, u4}, `Media Office + Legal Affairs · Department Manager`},
		{"step 2 picks only Legal Affairs", media.ID, 2, []models.User{u4}, `Legal Affairs · Department Manager (escalation policy "Late alerts")`},
		{"step 3", media.ID, 3, []models.User{u3}, `Executive Office · Executive Office (escalation policy "Late alerts")`},
		{"a level with no step", media.ID, 4, nil, ""},
		{"a department with no policy", office.ID, 1, nil, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, label, err := s.DepartmentStepUsers(context.Background(), tc.dept, tc.step)
			if err != nil || !reflect.DeepEqual(got, tc.want) || !strings.HasPrefix(label, tc.label) {
				t.Errorf("got %v %q %v, want %v %q", got, label, err, tc.want, tc.label)
			}
		})
	}

	// the incident engine has no departments to split by, so it sends nothing for such a target
	if got, err := s.ResolveStepTargetUsers(context.Background(), policy.Steps[0].Targets); err != nil || len(got) != 0 {
		t.Errorf("a target for the policy's departments outside DepartmentStepUsers: %v %v", got, err)
	}
}

func TestEscalationPolicyOnePerDepartment(t *testing.T) {
	media, legal, health := uuid.New().String(), uuid.New().String(), uuid.New().String()
	mediaID := uuid.MustParse(media)
	existing := &models.EscalationPolicy{ID: uuid.New(), Name: "Media Office", IsActive: true, DepartmentIDs: models.TextArray{media}}
	other := &models.EscalationPolicy{ID: uuid.New(), Name: "Incidents", IsActive: true}
	repo := &epPolicies{
		byID:   map[uuid.UUID]*models.EscalationPolicy{existing.ID: existing, other.ID: other},
		byDept: map[uuid.UUID]*models.EscalationPolicy{mediaID: existing},
	}
	s := NewEscalationPolicyService(repo, &eoEscUsers{})
	ctx := context.Background()
	off, name := false, "Media Office v2"

	if _, err := s.Create(ctx, &models.CreateEscalationPolicyRequest{Name: "Second", DepartmentIDs: []string{media}}); !errors.Is(err, ErrEscalationPolicyDepartmentTaken) {
		t.Errorf("a second active policy for the department: err %v", err)
	}
	if _, err := s.Create(ctx, &models.CreateEscalationPolicyRequest{Name: "Legal and Media", DepartmentIDs: []string{legal, media}}); !errors.Is(err, ErrEscalationPolicyDepartmentTaken) {
		t.Errorf("a policy where one of the departments is taken: err %v", err)
	}
	if _, err := s.Create(ctx, &models.CreateEscalationPolicyRequest{Name: "Draft", DepartmentIDs: []string{media}, IsActive: &off}); err != nil {
		t.Errorf("an inactive policy for the department: %v", err)
	}
	created, err := s.Create(ctx, &models.CreateEscalationPolicyRequest{Name: "Legal and Health", DepartmentIDs: []string{legal, health, legal}})
	if err != nil || !reflect.DeepEqual(created.DepartmentIDs, []string{legal, health}) {
		t.Errorf("a policy for two other departments, one picked twice: %v %v", created, err)
	}
	if _, err := s.Update(ctx, existing.ID, &models.UpdateEscalationPolicyRequest{Name: &name}); err != nil {
		t.Errorf("the department's own policy can be edited: %v", err)
	}
	if _, err := s.Update(ctx, other.ID, &models.UpdateEscalationPolicyRequest{DepartmentIDs: []string{media}}); !errors.Is(err, ErrEscalationPolicyDepartmentTaken) {
		t.Errorf("moving another policy onto the department: err %v", err)
	}
	if updated, err := s.Update(ctx, existing.ID, &models.UpdateEscalationPolicyRequest{DepartmentIDs: []string{}}); err != nil || len(updated.DepartmentIDs) != 0 {
		t.Errorf("clearing the departments: %v %v", updated, err)
	}
}
