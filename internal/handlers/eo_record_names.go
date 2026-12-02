package handlers

import (
	"github.com/automax/backend/internal/models"
	"github.com/automax/backend/internal/repository"
	"github.com/automax/backend/pkg/i18n"
	"github.com/automax/backend/pkg/utils"
	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"
)

const eoNamesMaxIDs = 500

type eoNamesRequest struct {
	Users  []string `json:"users"`
	Bodies []string `json:"bodies"`
}

type eoNamedBody struct {
	Name   string `json:"name"`
	NameAr string `json:"name_ar"`
}

type eoNamesResponse struct {
	Users  map[string]string      `json:"users"`
	Bodies map[string]eoNamedBody `json:"bodies"`
}

func eoParseIDList(raw []string) []uuid.UUID {
	seen := map[uuid.UUID]bool{}
	out := make([]uuid.UUID, 0, len(raw))
	for _, s := range raw {
		id, err := uuid.Parse(s)
		if err != nil || id == uuid.Nil || seen[id] {
			continue
		}
		seen[id] = true
		out = append(out, id)
		if len(out) == eoNamesMaxIDs {
			break
		}
	}
	return out
}

func (h *EORecordHandler) Names(c *fiber.Ctx) error {
	if _, ok, err := eoActor(c); !ok {
		return err
	}
	var req eoNamesRequest
	if err := c.BodyParser(&req); err != nil {
		return utils.ErrorResponse(c, fiber.StatusBadRequest, i18n.T(c.UserContext(), "invalid_request_body"))
	}
	ctx := c.UserContext()
	users, err := h.records.UserNames(ctx, eoParseIDList(req.Users))
	if err != nil {
		return utils.InternalErrorResponse(c, err, i18n.T(ctx, "internal_server_error"))
	}
	bodies, err := h.records.BodyNames(ctx, eoParseIDList(req.Bodies))
	if err != nil {
		return utils.InternalErrorResponse(c, err, i18n.T(ctx, "internal_server_error"))
	}
	out := eoNamesResponse{Users: map[string]string{}, Bodies: map[string]eoNamedBody{}}
	for id, name := range users {
		out.Users[id.String()] = name
	}
	for id, n := range bodies {
		out.Bodies[id.String()] = eoNamedBody{Name: n[0], NameAr: n[1]}
	}
	return utils.SuccessResponse(c, fiber.StatusOK, i18n.T(ctx, "eo_names_loaded"), out)
}

type eoDirectoryBodyNode struct {
	repository.EODirectoryBody
	Children []*eoDirectoryBodyNode `json:"children,omitempty"`
}

type eoDirectoryResponse struct {
	Users       []repository.EODirectoryUser `json:"users"`
	Departments []*eoDirectoryBodyNode       `json:"departments"`
}

func eoBodyTree(rows []repository.EODirectoryBody) []*eoDirectoryBodyNode {
	nodes := make(map[uuid.UUID]*eoDirectoryBodyNode, len(rows))
	for _, row := range rows {
		nodes[row.ID] = &eoDirectoryBodyNode{EODirectoryBody: row}
	}
	roots := []*eoDirectoryBodyNode{}
	for _, row := range rows {
		n := nodes[row.ID]
		if row.ParentID != nil {
			if p, ok := nodes[*row.ParentID]; ok && p != n {
				p.Children = append(p.Children, n)
				continue
			}
		}
		roots = append(roots, n)
	}
	return roots
}

func (h *EORecordHandler) Directory(c *fiber.Ctx) error {
	if _, ok, err := eoActor(c); !ok {
		return err
	}
	ctx := c.UserContext()
	users, err := h.records.DirectoryUsers(ctx)
	if err != nil {
		return utils.InternalErrorResponse(c, err, i18n.T(ctx, "internal_server_error"))
	}
	bodies, err := h.records.DirectoryBodies(ctx)
	if err != nil {
		return utils.InternalErrorResponse(c, err, i18n.T(ctx, "internal_server_error"))
	}
	if users == nil {
		users = []repository.EODirectoryUser{}
	}
	return utils.SuccessResponse(c, fiber.StatusOK, i18n.T(ctx, "eo_names_loaded"), eoDirectoryResponse{Users: users, Departments: eoBodyTree(bodies)})
}

func (h *EORecordHandler) WorkflowStates(c *fiber.Ctx) error {
	if _, ok, err := eoActor(c); !ok {
		return err
	}
	id, ok, err := eoParamUUID(c, "workflow_id")
	if !ok {
		return err
	}
	ctx := c.UserContext()
	states, err := h.records.EOWorkflowStates(ctx, id)
	if err != nil {
		return utils.InternalErrorResponse(c, err, i18n.T(ctx, "internal_server_error"))
	}
	if states == nil {
		states = []models.WorkflowState{}
	}
	return utils.SuccessResponse(c, fiber.StatusOK, i18n.T(ctx, "states_retrieved"), states)
}
