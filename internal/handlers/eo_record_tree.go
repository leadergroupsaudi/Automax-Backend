package handlers

import (
	"context"
	"encoding/json"
	"strconv"
	"time"

	"github.com/automax/backend/internal/models"
	"github.com/automax/backend/pkg/i18n"
	"github.com/automax/backend/pkg/utils"
	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"
)

const (
	eoTreeDefaultDepth = 6
	eoTreeMaxDepth     = 10
	eoTreeMaxNodes     = 500
)

func (h *EORecordHandler) Tree(c *fiber.Ctx) error {
	user, ok, err := eoActor(c)
	if !ok {
		return err
	}
	id, ok, err := eoParamUUID(c, "id")
	if !ok {
		return err
	}
	depth := eoTreeDefaultDepth
	if raw := c.Query("depth"); raw != "" {
		n, convErr := strconv.Atoi(raw)
		if convErr != nil || n < 1 || n > eoTreeMaxDepth {
			return eoFieldErrors(c, map[string]string{"depth": i18n.Tf(c.UserContext(), "eo_tree_depth_invalid", eoTreeMaxDepth)})
		}
		depth = n
	}
	root, loaded, loadErr := h.eoLoadRecord(c, id, user)
	if !loaded {
		return loadErr
	}
	tree, err := h.buildTree(c.UserContext(), root, user, depth)
	if err != nil {
		return utils.InternalErrorResponse(c, err, i18n.T(c.UserContext(), "internal_server_error"))
	}
	return utils.SuccessResponse(c, fiber.StatusOK, i18n.T(c.UserContext(), "eo_tree_loaded"), tree)
}

func (h *EORecordHandler) buildTree(ctx context.Context, root *models.EORecord, user *models.User, maxDepth int) (*models.EORecordTree, error) {
	records, depthOf, truncated, err := h.collectDescendants(ctx, root, user, maxDepth, eoTreeMaxNodes)
	if err != nil {
		return nil, err
	}

	types, err := h.types.List(ctx)
	if err != nil {
		return nil, err
	}
	typeByID := make(map[uuid.UUID]models.EORecordType, len(types))
	for _, t := range types {
		typeByID[t.ID] = t
	}
	var stateIDs []uuid.UUID
	for _, r := range records {
		if r.StateID != nil {
			stateIDs = append(stateIDs, *r.StateID)
		}
	}
	states, err := h.records.StateNames(ctx, stateIDs)
	if err != nil {
		return nil, err
	}

	people, err := h.treeBodyAndResponsible(ctx, records, typeByID)
	if err != nil {
		return nil, err
	}

	nodes := make(map[uuid.UUID]*models.EORecordTreeNode, len(records))
	order := make([]uuid.UUID, 0, len(records))
	for _, r := range records {
		n := eoTreeNode(r, typeByID[r.RecordTypeID], states, depthOf[r.ID])
		if it, ok := people[r.ID]; ok {
			n.Body, n.Responsible = it.Body, it.Responsible
		}
		nodes[r.ID] = &n
		order = append(order, r.ID)
	}
	for i := len(order) - 1; i >= 1; i-- {
		n := nodes[order[i]]
		if n.ParentRecordID == nil {
			continue
		}
		if parent, ok := nodes[*n.ParentRecordID]; ok {
			parent.Children = append([]models.EORecordTreeNode{*n}, parent.Children...)
		}
	}
	return &models.EORecordTree{
		Root:       *nodes[root.ID],
		TotalNodes: len(records),
		MaxDepth:   maxDepth,
		Truncated:  truncated,
	}, nil
}

func (h *EORecordHandler) collectDescendants(ctx context.Context, root *models.EORecord, user *models.User, maxDepth, maxNodes int) ([]models.EORecord, map[uuid.UUID]int, bool, error) {
	records := []models.EORecord{*root}
	depthOf := map[uuid.UUID]int{root.ID: 0}
	truncated := false
	level := []uuid.UUID{root.ID}

	for d := 1; d <= maxDepth && len(level) > 0 && !truncated; d++ {
		var next []uuid.UUID
		for page := 1; ; page++ {
			f := models.EORecordFilter{ParentIDs: level, Page: page, Limit: eoMaxPageLimit, SortBy: "created_at", SortDir: "asc"}
			eoScopeFilter(&f, user)
			rows, total, err := h.records.List(ctx, &f)
			if err != nil {
				return nil, nil, false, err
			}
			for _, r := range rows {
				if _, seen := depthOf[r.ID]; seen {
					continue
				}
				if len(records) >= maxNodes {
					truncated = true
					break
				}
				depthOf[r.ID] = d
				records = append(records, r)
				next = append(next, r.ID)
			}
			if truncated || int64(page*eoMaxPageLimit) >= total || len(rows) == 0 {
				break
			}
		}
		level = next
	}
	if !truncated && len(level) > 0 {
		f := models.EORecordFilter{ParentIDs: level, Page: 1, Limit: 1}
		eoScopeFilter(&f, user)
		if _, total, err := h.records.List(ctx, &f); err != nil {
			return nil, nil, false, err
		} else if total > 0 {
			truncated = true
		}
	}
	return records, depthOf, truncated, nil
}

func eoTreeNode(r models.EORecord, t models.EORecordType, states map[uuid.UUID][2]string, depth int) models.EORecordTreeNode {
	n := models.EORecordTreeNode{
		ID:               r.ID,
		Reference:        r.Reference,
		RecordTypeID:     r.RecordTypeID,
		RecordTypeKey:    t.Key,
		RecordTypeName:   t.Name,
		RecordTypeNameAr: t.NameAr,
		ParentRecordID:   r.ParentRecordID,
		SubjectAr:        r.SubjectAr,
		SubjectEn:        r.SubjectEn,
		StateID:          r.StateID,
		Priority:         r.Priority,
		Sensitivity:      r.Sensitivity,
		OwningBodyID:     r.OwningBodyID,
		AssignedUserID:   r.AssignedUserID,
		DueDate:          r.DueDate,
		ClosedAt:         r.ClosedAt,
		Depth:            depth,
		Children:         []models.EORecordTreeNode{},
	}
	if r.StateID != nil {
		if s, ok := states[*r.StateID]; ok {
			n.StateName, n.StateNameAr = s[0], s[1]
		}
	}
	if len(r.Values) > 0 {
		var vals map[string]any
		if json.Unmarshal(r.Values, &vals) == nil {
			if v, ok := vals["completion_rate"].(float64); ok {
				n.CompletionRate = &v
			}
		}
	}
	return n
}

func (h *EORecordHandler) treeBodyAndResponsible(ctx context.Context, records []models.EORecord, typeByID map[uuid.UUID]models.EORecordType) (map[uuid.UUID]models.EOTrackerItem, error) {
	lk := &eoTrackerLookup{typeKey: map[uuid.UUID]string{}, now: time.Now()}
	for id, t := range typeByID {
		lk.typeKey[id] = t.Key
	}
	values := make(map[uuid.UUID]map[string]any, len(records))
	var userIDs, bodyIDs []uuid.UUID
	for _, r := range records {
		v := map[string]any{}
		if len(r.Values) > 0 {
			_ = json.Unmarshal(r.Values, &v)
		}
		values[r.ID] = v
		if r.AssignedUserID != nil {
			userIDs = append(userIDs, *r.AssignedUserID)
		}
		if r.OwningBodyID != nil {
			bodyIDs = append(bodyIDs, *r.OwningBodyID)
		}
		for _, k := range []string{"assignment_owner", "owner"} {
			if id := eoTrackerUUID(v[k]); id != nil {
				userIDs = append(userIDs, *id)
			}
		}
		if id := eoTrackerUUID(v["assigned_body"]); id != nil {
			bodyIDs = append(bodyIDs, *id)
		}
	}
	var err error
	if lk.users, err = h.records.UserNames(ctx, userIDs); err != nil {
		return nil, err
	}
	if lk.bodies, err = h.records.BodyNames(ctx, bodyIDs); err != nil {
		return nil, err
	}
	out := make(map[uuid.UUID]models.EOTrackerItem, len(records))
	for i := range records {
		out[records[i].ID] = lk.item(&records[i], values[records[i].ID])
	}
	return out, nil
}
