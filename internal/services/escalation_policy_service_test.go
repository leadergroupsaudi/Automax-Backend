package services

import (
	"context"
	"errors"
	"reflect"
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
	office := &models.Department{ID: uuid.New(), Name: "Executive Office"}
	manager := &models.Role{ID: uuid.New(), Name: "Department Manager"}
	officeRole := &models.Role{ID: uuid.New(), Name: "Executive Office"}
	u1, u2, u3 := models.User{ID: uuid.New()}, models.User{ID: uuid.New()}, models.User{ID: uuid.New()}

	policy := &models.EscalationPolicy{ID: uuid.New(), Name: "Media Office late alerts", IsActive: true, DepartmentID: &media.ID,
		Steps: []models.EscalationPolicyStep{
			{StepOrder: 1, Targets: []models.EscalationPolicyStepTarget{{DepartmentID: &media.ID, Department: media, RoleID: &manager.ID, Role: manager,
				ExcludedUserIDs: models.TextArray{u2.ID.String()}}}},
			{StepOrder: 3, Targets: []models.EscalationPolicyStepTarget{{DepartmentID: &office.ID, Department: office, RoleID: &officeRole.ID, Role: officeRole}}},
		}}
	users := &eoEscUsers{holders: map[[2]uuid.UUID][]models.User{
		{media.ID, manager.ID}:     {u1, u2},
		{office.ID, officeRole.ID}: {u3},
	}}
	s := NewEscalationPolicyService(&epPolicies{byDept: map[uuid.UUID]*models.EscalationPolicy{media.ID: policy}}, users)

	cases := []struct {
		name  string
		dept  uuid.UUID
		step  int
		want  []models.User
		label string
	}{
		{"step 1, without the removed user", media.ID, 1, []models.User{u1}, `Media Office · Department Manager (escalation policy "Media Office late alerts")`},
		{"step 3", media.ID, 3, []models.User{u3}, `Executive Office · Executive Office (escalation policy "Media Office late alerts")`},
		{"no step 2", media.ID, 2, nil, ""},
		{"a department with no policy", office.ID, 1, nil, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, label, err := s.DepartmentStepUsers(context.Background(), tc.dept, tc.step)
			if err != nil || !reflect.DeepEqual(got, tc.want) || label != tc.label {
				t.Errorf("got %v %q %v, want %v %q", got, label, err, tc.want, tc.label)
			}
		})
	}
}

func TestEscalationPolicyOnePerDepartment(t *testing.T) {
	media, legal := uuid.New().String(), uuid.New().String()
	mediaID := uuid.MustParse(media)
	existing := &models.EscalationPolicy{ID: uuid.New(), Name: "Media Office", IsActive: true, DepartmentID: &mediaID}
	other := &models.EscalationPolicy{ID: uuid.New(), Name: "Incidents", IsActive: true}
	repo := &epPolicies{
		byID:   map[uuid.UUID]*models.EscalationPolicy{existing.ID: existing, other.ID: other},
		byDept: map[uuid.UUID]*models.EscalationPolicy{mediaID: existing},
	}
	s := NewEscalationPolicyService(repo, &eoEscUsers{})
	ctx := context.Background()
	off, name, none := false, "Media Office v2", ""

	if _, err := s.Create(ctx, &models.CreateEscalationPolicyRequest{Name: "Second", DepartmentID: &media}); !errors.Is(err, ErrEscalationPolicyDepartmentTaken) {
		t.Errorf("a second active policy for the department: err %v", err)
	}
	if _, err := s.Create(ctx, &models.CreateEscalationPolicyRequest{Name: "Draft", DepartmentID: &media, IsActive: &off}); err != nil {
		t.Errorf("an inactive policy for the department: %v", err)
	}
	created, err := s.Create(ctx, &models.CreateEscalationPolicyRequest{Name: "Legal", DepartmentID: &legal})
	if err != nil || created.DepartmentID == nil || created.DepartmentID.String() != legal {
		t.Errorf("a policy for another department: %v %v", created, err)
	}
	if _, err := s.Update(ctx, existing.ID, &models.UpdateEscalationPolicyRequest{Name: &name}); err != nil {
		t.Errorf("the department's own policy can be edited: %v", err)
	}
	if _, err := s.Update(ctx, other.ID, &models.UpdateEscalationPolicyRequest{DepartmentID: &media}); !errors.Is(err, ErrEscalationPolicyDepartmentTaken) {
		t.Errorf("moving another policy onto the department: err %v", err)
	}
	if updated, err := s.Update(ctx, existing.ID, &models.UpdateEscalationPolicyRequest{DepartmentID: &none}); err != nil || updated.DepartmentID != nil {
		t.Errorf("clearing the department: %v %v", updated, err)
	}
}
