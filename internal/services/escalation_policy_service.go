package services

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/automax/backend/internal/models"
	"github.com/automax/backend/internal/repository"
	"github.com/automax/backend/pkg/i18n"
	"github.com/google/uuid"
)

// EscalationPolicyService handles CRUD for escalation policies and provides a
// shared helper for resolving the target user list from dept+role+exclusions.
type EscalationPolicyService struct {
	repo     repository.EscalationPolicyRepository
	userRepo repository.UserRepository
}

// ErrEscalationPolicyDepartmentTaken is returned when a department already has an active policy.
var ErrEscalationPolicyDepartmentTaken = errors.New("department already has an active escalation policy")

func NewEscalationPolicyService(repo repository.EscalationPolicyRepository, userRepo repository.UserRepository) *EscalationPolicyService {
	return &EscalationPolicyService{repo: repo, userRepo: userRepo}
}

// ─── CRUD ─────────────────────────────────────────────────────────────────────

func (s *EscalationPolicyService) Create(ctx context.Context, req *models.CreateEscalationPolicyRequest) (*models.EscalationPolicyResponse, error) {
	isActive := true
	if req.IsActive != nil {
		isActive = *req.IsActive
	}

	policy := &models.EscalationPolicy{
		Name:          req.Name,
		Description:   req.Description,
		IsActive:      isActive,
		DepartmentIDs: uniqueIDs(req.DepartmentIDs),
	}
	if err := s.checkDepartmentFree(ctx, policy); err != nil {
		return nil, err
	}

	if err := s.repo.Create(ctx, policy); err != nil {
		return nil, err
	}

	if len(req.Steps) > 0 {
		steps, err := buildSteps(req.Steps)
		if err != nil {
			return nil, err
		}
		if err := s.repo.SetSteps(ctx, policy.ID, steps); err != nil {
			return nil, err
		}
	}

	created, err := s.repo.FindByID(ctx, policy.ID)
	if err != nil {
		return nil, err
	}
	resp := models.ToEscalationPolicyResponse(created)
	return &resp, nil
}

func (s *EscalationPolicyService) Update(ctx context.Context, id uuid.UUID, req *models.UpdateEscalationPolicyRequest) (*models.EscalationPolicyResponse, error) {
	policy, err := s.repo.FindByID(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("%s", i18n.T(ctx, "escalation_policy_not_found"))
	}

	if req.Name != nil {
		policy.Name = *req.Name
	}
	if req.Description != nil {
		policy.Description = *req.Description
	}
	if req.IsActive != nil {
		policy.IsActive = *req.IsActive
	}
	if req.DepartmentIDs != nil {
		policy.DepartmentIDs = uniqueIDs(req.DepartmentIDs)
	}
	if err := s.checkDepartmentFree(ctx, policy); err != nil {
		return nil, err
	}

	if err := s.repo.Update(ctx, policy); err != nil {
		return nil, err
	}

	// nil Steps slice = no change; non-nil (even empty) = full replacement
	if req.Steps != nil {
		steps, err := buildSteps(req.Steps)
		if err != nil {
			return nil, err
		}
		if err := s.repo.SetSteps(ctx, id, steps); err != nil {
			return nil, err
		}
	}

	updated, err := s.repo.FindByID(ctx, id)
	if err != nil {
		return nil, err
	}
	resp := models.ToEscalationPolicyResponse(updated)
	return &resp, nil
}

func (s *EscalationPolicyService) Delete(ctx context.Context, id uuid.UUID) error {
	if _, err := s.repo.FindByID(ctx, id); err != nil {
		return fmt.Errorf("%s", i18n.T(ctx, "escalation_policy_not_found"))
	}
	return s.repo.Delete(ctx, id)
}

func (s *EscalationPolicyService) GetByID(ctx context.Context, id uuid.UUID) (*models.EscalationPolicyResponse, error) {
	policy, err := s.repo.FindByID(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("%s", i18n.T(ctx, "escalation_policy_not_found"))
	}
	resp := models.ToEscalationPolicyResponse(policy)
	return &resp, nil
}

func (s *EscalationPolicyService) List(ctx context.Context) ([]models.EscalationPolicyResponse, error) {
	policies, err := s.repo.List(ctx)
	if err != nil {
		return nil, err
	}
	result := make([]models.EscalationPolicyResponse, len(policies))
	for i, p := range policies {
		result[i] = models.ToEscalationPolicyResponse(&p)
	}
	return result, nil
}

// ResolveUsers returns the active users for a given dept+role combination,
// minus any explicitly excluded user IDs. Used by both the escalation group
// service and the policy-driven escalation engine.
func (s *EscalationPolicyService) ResolveUsers(ctx context.Context, departmentID, roleID *uuid.UUID, excludedUserIDs []string) ([]models.User, error) {
	users, err := s.userRepo.FindByDepartmentAndRole(ctx, departmentID, roleID)
	if err != nil {
		return nil, err
	}
	if len(excludedUserIDs) == 0 {
		return users, nil
	}

	excluded := make(map[string]struct{}, len(excludedUserIDs))
	for _, id := range excludedUserIDs {
		excluded[id] = struct{}{}
	}

	filtered := users[:0]
	for _, u := range users {
		if _, skip := excluded[u.ID.String()]; !skip {
			filtered = append(filtered, u)
		}
	}
	return filtered, nil
}

// ResolveStepTargetUsers resolves the full user list for a policy step by
// iterating over all targets, calling ResolveUsers for each, and deduplicating.
func (s *EscalationPolicyService) ResolveStepTargetUsers(ctx context.Context, targets []models.EscalationPolicyStepTarget) ([]models.User, error) {
	seen := make(map[uuid.UUID]struct{})
	var result []models.User

	for _, t := range targets {
		// only DepartmentStepUsers knows the policy's departments, and it splits these per department
		if t.PolicyDepartments {
			continue
		}
		users, err := s.ResolveUsers(ctx, t.DepartmentID, t.RoleID, []string(t.ExcludedUserIDs))
		if err != nil {
			return nil, err
		}
		for _, u := range users {
			if _, ok := seen[u.ID]; !ok {
				seen[u.ID] = struct{}{}
				result = append(result, u)
			}
		}
	}
	return result, nil
}

// ResolveGroupTargetUsers resolves users for an EscalationGroup's Targets.
func (s *EscalationPolicyService) ResolveGroupTargetUsers(ctx context.Context, targets []models.EscalationGroupTarget) ([]models.User, error) {
	seen := make(map[uuid.UUID]struct{})
	var result []models.User

	for _, t := range targets {
		users, err := s.ResolveUsers(ctx, t.DepartmentID, t.RoleID, []string(t.ExcludedUserIDs))
		if err != nil {
			return nil, err
		}
		for _, u := range users {
			if _, ok := seen[u.ID]; !ok {
				seen[u.ID] = struct{}{}
				result = append(result, u)
			}
		}
	}
	return result, nil
}

// UpdateTargetExcludedUsers replaces the excluded_user_ids list for a single
// step target identified by targetID. The target must belong to policyID.
func (s *EscalationPolicyService) UpdateTargetExcludedUsers(ctx context.Context, policyID, targetID uuid.UUID, excludedUserIDs []string) error {
	if _, err := s.repo.FindByID(ctx, policyID); err != nil {
		return fmt.Errorf("%s", i18n.T(ctx, "escalation_policy_not_found"))
	}
	return s.repo.UpdateTargetExcludedUsers(ctx, policyID, targetID, excludedUserIDs)
}

// DepartmentStepUsers returns the users of one step of the department's active policy, and
// who they are as "Department · Role" names. No policy, or no such step, gives no users.
func (s *EscalationPolicyService) DepartmentStepUsers(ctx context.Context, departmentID uuid.UUID, step int) ([]models.User, string, error) {
	policy, err := s.repo.FindActiveByDepartment(ctx, departmentID)
	if err != nil || policy == nil {
		return nil, "", err
	}
	for _, st := range policy.Steps {
		if st.StepOrder != step {
			continue
		}
		users, err := s.ResolveStepTargetUsers(ctx, policyDepartmentTargets(policy, st.Targets))
		if err != nil {
			return nil, "", err
		}
		names := make([]string, 0, len(st.Targets))
		for _, t := range st.Targets {
			var parts []string
			if t.PolicyDepartments {
				deptNames := make([]string, 0, len(policy.Departments))
				for _, d := range policy.Departments {
					deptNames = append(deptNames, d.Name)
				}
				parts = append(parts, strings.Join(deptNames, " + "))
			} else if t.Department != nil {
				parts = append(parts, t.Department.Name)
			}
			if t.Role != nil {
				parts = append(parts, t.Role.Name)
			}
			if len(parts) > 0 {
				names = append(names, strings.Join(parts, " · "))
			}
		}
		return users, fmt.Sprintf("%s (escalation policy %q)", strings.Join(names, ", "), policy.Name), nil
	}
	return nil, "", nil
}

// ─── helpers ─────────────────────────────────────────────────────────────────

// checkDepartmentFree stops a department from being in two active policies.
func (s *EscalationPolicyService) checkDepartmentFree(ctx context.Context, policy *models.EscalationPolicy) error {
	if !policy.IsActive {
		return nil
	}
	for _, d := range policy.DepartmentIDs {
		id, err := uuid.Parse(d)
		if err != nil {
			return err
		}
		other, err := s.repo.FindActiveByDepartment(ctx, id)
		if err != nil {
			return err
		}
		if other != nil && other.ID != policy.ID {
			return ErrEscalationPolicyDepartmentTaken
		}
	}
	return nil
}

// uniqueIDs drops department ids picked twice, keeping the order they were picked in.
func uniqueIDs(ids []string) models.TextArray {
	out := models.TextArray{}
	seen := map[string]bool{}
	for _, id := range ids {
		if !seen[id] {
			seen[id] = true
			out = append(out, id)
		}
	}
	return out
}

// policyDepartmentTargets turns a target for all the policy's departments into one target per
// department, with the same role.
func policyDepartmentTargets(policy *models.EscalationPolicy, targets []models.EscalationPolicyStepTarget) []models.EscalationPolicyStepTarget {
	out := make([]models.EscalationPolicyStepTarget, 0, len(targets))
	for _, t := range targets {
		if !t.PolicyDepartments {
			out = append(out, t)
			continue
		}
		for _, d := range policy.DepartmentIDs {
			id, err := uuid.Parse(d)
			if err != nil {
				continue
			}
			out = append(out, models.EscalationPolicyStepTarget{DepartmentID: &id, RoleID: t.RoleID, ExcludedUserIDs: t.ExcludedUserIDs})
		}
	}
	return out
}

// buildSteps converts the API request steps into model structs.
func buildSteps(reqs []models.EscalationPolicyStepRequest) ([]models.EscalationPolicyStep, error) {
	steps := make([]models.EscalationPolicyStep, 0, len(reqs))
	for _, sr := range reqs {
		step := models.EscalationPolicyStep{
			StepOrder:         sr.StepOrder,
			DelayHours:        sr.DelayHours,
			Channel:           sr.Channel,
			EmailTemplateCode: sr.EmailTemplateCode,
			SMSTemplateCode:   sr.SMSTemplateCode,
		}
		for _, tr := range sr.Targets {
			target := models.EscalationPolicyStepTarget{
				PolicyDepartments: tr.PolicyDepartments,
				ExcludedUserIDs:   tr.ExcludedUserIDs,
			}
			if target.ExcludedUserIDs == nil {
				target.ExcludedUserIDs = []string{}
			}
			if tr.DepartmentID != nil && !tr.PolicyDepartments {
				deptID, err := uuid.Parse(*tr.DepartmentID)
				if err != nil {
					return nil, fmt.Errorf("invalid department_id: %w", err)
				}
				target.DepartmentID = &deptID
			}
			if tr.RoleID != nil {
				roleID, err := uuid.Parse(*tr.RoleID)
				if err != nil {
					return nil, fmt.Errorf("invalid role_id: %w", err)
				}
				target.RoleID = &roleID
			}
			step.Targets = append(step.Targets, target)
		}
		steps = append(steps, step)
	}
	return steps, nil
}
