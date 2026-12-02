package handlers

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/automax/backend/internal/models"
	"github.com/automax/backend/pkg/i18n"
	"github.com/automax/backend/pkg/utils"
	"github.com/automax/backend/pkg/validation"
	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"
)

const (
	eoTrackerDepth    = 4
	eoTrackerMaxNodes = 1000

	eoTrackerPlanType       = "eo_execution_plan"
	eoTrackerStageType      = "eo_execution_plan_stage"
	eoTrackerAssignmentType = "eo_assignment"
	eoTrackerTaskType       = "eo_task"
	eoTrackerApprovedState  = "approved"
	eoTrackerClosedState    = "closed"
)

func (h *EORecordHandler) Tracker(c *fiber.Ctx) error {
	user, ok, err := eoActor(c)
	if !ok {
		return err
	}
	id, ok, err := eoParamUUID(c, "id")
	if !ok {
		return err
	}
	root, loaded, loadErr := h.eoLoadRecord(c, id, user)
	if !loaded {
		return loadErr
	}
	tracker, err := h.buildTracker(c.UserContext(), root, user)
	if err != nil {
		return utils.InternalErrorResponse(c, err, i18n.T(c.UserContext(), "internal_server_error"))
	}
	return utils.SuccessResponse(c, fiber.StatusOK, i18n.T(c.UserContext(), "eo_tracker_loaded"), tracker)
}

type eoTrackerLookup struct {
	typeKey map[uuid.UUID]string
	codes   map[uuid.UUID]string
	states  map[uuid.UUID][2]string
	users   map[uuid.UUID]string
	bodies  map[uuid.UUID][2]string
	now     time.Time
}

func (h *EORecordHandler) buildTracker(ctx context.Context, root *models.EORecord, user *models.User) (*models.EOExecutionTracker, error) {
	records, _, truncated, err := h.collectDescendants(ctx, root, user, eoTrackerDepth, eoTrackerMaxNodes)
	if err != nil {
		return nil, err
	}
	types, err := h.types.List(ctx)
	if err != nil {
		return nil, err
	}
	lk := &eoTrackerLookup{typeKey: map[uuid.UUID]string{}, now: time.Now()}
	for _, t := range types {
		lk.typeKey[t.ID] = t.Key
	}

	values := make(map[uuid.UUID]map[string]any, len(records))
	var stateIDs, userIDs, bodyIDs []uuid.UUID
	for _, r := range records {
		v := map[string]any{}
		if len(r.Values) > 0 {
			_ = json.Unmarshal(r.Values, &v)
		}
		values[r.ID] = v
		if r.StateID != nil {
			stateIDs = append(stateIDs, *r.StateID)
		}
		if r.AssignedUserID != nil {
			userIDs = append(userIDs, *r.AssignedUserID)
		}
		if r.OwningBodyID != nil {
			bodyIDs = append(bodyIDs, *r.OwningBodyID)
		}
		for _, k := range []string{"assignment_owner", "owner", "approved_by"} {
			if id := eoTrackerUUID(v[k]); id != nil {
				userIDs = append(userIDs, *id)
			}
		}
		for _, k := range []string{"assigned_body", "body"} {
			if id := eoTrackerUUID(v[k]); id != nil {
				bodyIDs = append(bodyIDs, *id)
			}
		}
	}
	if lk.codes, err = h.records.StateCodes(ctx, stateIDs); err != nil {
		return nil, err
	}
	if lk.states, err = h.records.StateNames(ctx, stateIDs); err != nil {
		return nil, err
	}
	if lk.users, err = h.records.UserNames(ctx, userIDs); err != nil {
		return nil, err
	}
	if lk.bodies, err = h.records.BodyNames(ctx, bodyIDs); err != nil {
		return nil, err
	}

	byID := make(map[uuid.UUID]*models.EORecord, len(records))
	for i := range records {
		byID[records[i].ID] = &records[i]
	}

	out := &models.EOExecutionTracker{
		Record:                  lk.item(root, values[root.ID]),
		Stages:                  []models.EOTrackerStage{},
		AssignmentsWithoutStage: []models.EOTrackerItem{},
		DirectTasks:             []models.EOTrackerItem{},
		Truncated:               truncated,
	}

	var plan *models.EORecord
	if lk.typeKey[root.RecordTypeID] == eoTrackerPlanType {
		plan = root
	} else {
		for i := range records {
			r := &records[i]
			if lk.typeKey[r.RecordTypeID] != eoTrackerPlanType || r.ParentRecordID == nil || *r.ParentRecordID != root.ID {
				continue
			}
			if plan == nil || lk.code(r) == eoTrackerApprovedState {
				plan = r
			}
		}
	}

	stageIndex := map[uuid.UUID]int{}
	if plan != nil {
		pv := values[plan.ID]
		p := &models.EOTrackerPlan{
			ID:           plan.ID,
			Reference:    plan.Reference,
			StateCode:    lk.code(plan),
			Approved:     lk.code(plan) == eoTrackerApprovedState,
			PlanStart:    eoTrackerDate(pv["plan_start"]),
			PlanEnd:      eoTrackerDate(pv["plan_end"]),
			ApprovalDate: eoTrackerDate(pv["approval_date"]),
			ApprovedBy:   lk.person(eoTrackerUUID(pv["approved_by"])),
		}
		p.StateName, p.StateNameAr = lk.stateName(plan)
		out.Plan = p

		cursor := eoTrackerParseDate(p.PlanStart)
		for i := range records {
			r := &records[i]
			if lk.typeKey[r.RecordTypeID] != eoTrackerStageType || r.ParentRecordID == nil || *r.ParentRecordID != plan.ID {
				continue
			}
			sv := values[r.ID]
			st := models.EOTrackerStage{
				ID:          r.ID,
				Reference:   r.Reference,
				Order:       len(out.Stages) + 1,
				Stage:       eoTrackerString(sv["stage"]),
				Output:      eoTrackerString(sv["output"]),
				Body:        lk.body(eoTrackerUUID(sv["body"])),
				Assignments: []models.EOTrackerItem{},
			}
			if w, ok := eoTrackerNumber(sv["weeks"]); ok {
				st.Weeks = &w
				if cursor != nil {
					start := cursor.Format("2006-01-02")
					end := cursor.AddDate(0, 0, int(w*7)).Format("2006-01-02")
					st.StartDate, st.EndDate = &start, &end
					next := cursor.AddDate(0, 0, int(w*7))
					cursor = &next
				}
			} else {
				cursor = nil
			}
			stageIndex[r.ID] = len(out.Stages)
			out.Stages = append(out.Stages, st)
		}
	}

	assignmentItems := map[uuid.UUID]*models.EOTrackerItem{}
	var assignmentOrder []uuid.UUID
	for i := range records {
		r := &records[i]
		if lk.typeKey[r.RecordTypeID] != eoTrackerAssignmentType {
			continue
		}
		it := lk.item(r, values[r.ID])
		assignmentItems[r.ID] = &it
		assignmentOrder = append(assignmentOrder, r.ID)
	}
	for i := range records {
		r := &records[i]
		if lk.typeKey[r.RecordTypeID] != eoTrackerTaskType || r.ID == root.ID {
			continue
		}
		it := lk.item(r, values[r.ID])
		out.Summary.Tasks++
		if lk.code(r) == eoTrackerClosedState || r.ClosedAt != nil {
			out.Summary.ClosedTasks++
		}
		if it.Overdue {
			out.Summary.OverdueTasks++
		}
		if r.ParentRecordID != nil {
			if a, ok := assignmentItems[*r.ParentRecordID]; ok {
				a.Tasks = append(a.Tasks, it)
				continue
			}
			if p, ok := byID[*r.ParentRecordID]; ok && lk.typeKey[p.RecordTypeID] == eoTrackerTaskType {
				continue
			}
		}
		out.DirectTasks = append(out.DirectTasks, it)
	}
	for _, id := range assignmentOrder {
		it := assignmentItems[id]
		if it.Tasks == nil {
			it.Tasks = []models.EOTrackerItem{}
		}
		out.Summary.Assignments++
		if it.Overdue {
			out.Summary.OverdueAssignments++
		}
		if s := eoTrackerUUID(values[id]["from_stage"]); s != nil {
			if idx, ok := stageIndex[*s]; ok {
				out.Stages[idx].Assignments = append(out.Stages[idx].Assignments, *it)
				continue
			}
		}
		out.AssignmentsWithoutStage = append(out.AssignmentsWithoutStage, *it)
	}
	return out, nil
}

func (lk *eoTrackerLookup) code(r *models.EORecord) string {
	if r.StateID == nil {
		return ""
	}
	return lk.codes[*r.StateID]
}

func (lk *eoTrackerLookup) stateName(r *models.EORecord) (string, string) {
	if r.StateID == nil {
		return "", ""
	}
	s := lk.states[*r.StateID]
	return s[0], s[1]
}

func (lk *eoTrackerLookup) person(id *uuid.UUID) *models.EOTrackerPerson {
	if id == nil {
		return nil
	}
	return &models.EOTrackerPerson{ID: *id, Name: lk.users[*id]}
}

func (lk *eoTrackerLookup) body(id *uuid.UUID) *models.EOTrackerBody {
	if id == nil {
		return nil
	}
	n := lk.bodies[*id]
	return &models.EOTrackerBody{ID: *id, Name: n[0], NameAr: n[1]}
}

func (lk *eoTrackerLookup) item(r *models.EORecord, v map[string]any) models.EOTrackerItem {
	key := lk.typeKey[r.RecordTypeID]
	it := models.EOTrackerItem{
		ID:            r.ID,
		Reference:     r.Reference,
		RecordTypeKey: key,
		SubjectAr:     r.SubjectAr,
		SubjectEn:     r.SubjectEn,
		StateID:       r.StateID,
		StateCode:     lk.code(r),
		StartDate:     eoTrackerDate(v["start_date"]),
		DueDate:       r.DueDate,
		ClosedAt:      r.ClosedAt,
	}
	it.StateName, it.StateNameAr = lk.stateName(r)

	bodyID, ownerID := r.OwningBodyID, r.AssignedUserID
	switch key {
	case eoTrackerAssignmentType:
		it.Description = eoTrackerString(v["scope"])
		if id := eoTrackerUUID(v["assigned_body"]); id != nil {
			bodyID = id
		}
		if id := eoTrackerUUID(v["assignment_owner"]); id != nil {
			ownerID = id
		}
	case eoTrackerTaskType:
		it.Description = eoTrackerString(v["task_text"])
		if id := eoTrackerUUID(v["owner"]); id != nil {
			ownerID = id
		}
	}
	it.Body = lk.body(bodyID)
	it.Responsible = lk.person(ownerID)
	if rate, ok := eoTrackerNumber(v["completion_rate"]); ok {
		it.CompletionRate = &rate
	}
	closed := r.ClosedAt != nil || it.StateCode == eoTrackerClosedState
	it.Overdue = !closed && r.DueDate != nil && r.DueDate.Before(lk.now)
	return it
}

func eoTrackerString(v any) string {
	switch x := v.(type) {
	case nil:
		return ""
	case string:
		return strings.TrimSpace(x)
	default:
		return strings.TrimSpace(fmt.Sprint(x))
	}
}

func eoTrackerUUID(v any) *uuid.UUID {
	s := eoTrackerString(v)
	if s == "" {
		return nil
	}
	id, err := uuid.Parse(s)
	if err != nil || id == uuid.Nil {
		return nil
	}
	return &id
}

func eoTrackerNumber(v any) (float64, bool) {
	switch x := v.(type) {
	case float64:
		return x, true
	case string:
		f, err := strconv.ParseFloat(strings.TrimSpace(x), 64)
		return f, err == nil
	}
	return 0, false
}

func eoTrackerDate(v any) *string {
	t := eoTrackerParseDate(eoTrackerStringPtr(v))
	if t == nil {
		return nil
	}
	s := t.Format("2006-01-02")
	return &s
}

func eoTrackerStringPtr(v any) *string {
	s := eoTrackerString(v)
	if s == "" {
		return nil
	}
	return &s
}

func eoTrackerParseDate(s *string) *time.Time {
	if s == nil {
		return nil
	}
	for _, layout := range []string{"2006-01-02", time.RFC3339, time.RFC3339Nano} {
		if t, err := time.Parse(layout, *s); err == nil {
			d := time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC)
			return &d
		}
	}
	return nil
}

const (
	eoTrackerStatusNotStarted = "not_started"
	eoTrackerStatusInProgress = "in_progress"
	eoTrackerStatusOverdue    = "overdue"
	eoTrackerStatusDone       = "done"
	eoTrackerMaxAncestors     = 10
)

func (h *EORecordHandler) TrackerList(c *fiber.Ctx) error {
	user, ok, err := eoActor(c)
	if !ok {
		return err
	}
	ctx := c.UserContext()
	page, limit := 1, 50
	if raw := c.Query("page"); raw != "" {
		if n, convErr := strconv.Atoi(raw); convErr == nil && n > 0 {
			page = n
		}
	}
	if raw := c.Query("limit"); raw != "" {
		if n, convErr := strconv.Atoi(raw); convErr == nil && n > 0 && n <= eoMaxPageLimit {
			limit = n
		}
	}
	var tf models.EOTrackerFilter
	if err := c.QueryParser(&tf); err != nil {
		return utils.ErrorResponse(c, fiber.StatusBadRequest, i18n.T(ctx, "invalid_request_body"))
	}
	if fieldErrs := validation.ValidateStruct(ctx, &tf); len(fieldErrs) > 0 {
		return eoFieldErrors(c, fieldErrs)
	}

	types, err := h.types.List(ctx)
	if err != nil {
		return utils.InternalErrorResponse(c, err, i18n.T(ctx, "internal_server_error"))
	}
	typeByID := make(map[uuid.UUID]models.EORecordType, len(types))
	var itemTypes []string
	var stageTypeID *uuid.UUID
	for _, t := range types {
		typeByID[t.ID] = t
		switch t.Key {
		case eoTrackerAssignmentType, eoTrackerTaskType:
			if len(tf.RecordTypeKey) == 0 || slices.Contains(tf.RecordTypeKey, t.Key) {
				itemTypes = append(itemTypes, t.ID.String())
			}
		case eoTrackerStageType:
			id := t.ID
			stageTypeID = &id
		}
	}
	if len(itemTypes) == 0 {
		return utils.SuccessResponse(c, fiber.StatusOK, i18n.T(ctx, "eo_tracker_loaded"), fiber.Map{"items": []models.EOTrackerRow{}, "total": 0, "page": page, "limit": limit})
	}

	f := models.EORecordFilter{RecordTypeID: itemTypes, Search: c.Query("search"), Page: page, Limit: limit, SortBy: "due_date", SortDir: "asc"}
	f.TrackerStatus = tf.Status
	f.TrackerBody = tf.BodyID
	f.TrackerResponsible = tf.ResponsibleID
	f.DueFrom = eoTrackerParseDate(eoTrackerStringPtr(tf.DueFrom))
	if to := eoTrackerParseDate(eoTrackerStringPtr(tf.DueTo)); to != nil {
		// due_to includes the whole day
		end := to.AddDate(0, 0, 1).Add(-time.Microsecond)
		f.DueTo = &end
	}
	eoScopeFilter(&f, user)
	rows, total, err := h.records.List(ctx, &f)
	if err != nil {
		return utils.InternalErrorResponse(c, err, i18n.T(ctx, "internal_server_error"))
	}
	items, err := h.trackerRows(ctx, rows, typeByID, stageTypeID)
	if err != nil {
		return utils.InternalErrorResponse(c, err, i18n.T(ctx, "internal_server_error"))
	}
	return utils.SuccessResponse(c, fiber.StatusOK, i18n.T(ctx, "eo_tracker_loaded"), fiber.Map{
		"items": items,
		"total": total,
		"page":  page,
		"limit": limit,
	})
}

func (h *EORecordHandler) trackerRows(ctx context.Context, rows []models.EORecord, typeByID map[uuid.UUID]models.EORecordType, stageTypeID *uuid.UUID) ([]models.EOTrackerRow, error) {
	lk := &eoTrackerLookup{typeKey: map[uuid.UUID]string{}, now: time.Now()}
	for id, t := range typeByID {
		lk.typeKey[id] = t.Key
	}
	values := make(map[uuid.UUID]map[string]any, len(rows))
	var stateIDs, userIDs, bodyIDs []uuid.UUID
	for _, r := range rows {
		v := map[string]any{}
		if len(r.Values) > 0 {
			_ = json.Unmarshal(r.Values, &v)
		}
		values[r.ID] = v
		if r.StateID != nil {
			stateIDs = append(stateIDs, *r.StateID)
		}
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
	if lk.codes, err = h.records.StateCodes(ctx, stateIDs); err != nil {
		return nil, err
	}
	if lk.states, err = h.records.StateNames(ctx, stateIDs); err != nil {
		return nil, err
	}
	kinds, err := h.records.StateTypes(ctx, stateIDs)
	if err != nil {
		return nil, err
	}
	if lk.users, err = h.records.UserNames(ctx, userIDs); err != nil {
		return nil, err
	}
	if lk.bodies, err = h.records.BodyNames(ctx, bodyIDs); err != nil {
		return nil, err
	}

	cache := map[uuid.UUID]*models.EORecord{}
	load := func(id uuid.UUID) (*models.EORecord, error) {
		if r, ok := cache[id]; ok {
			return r, nil
		}
		r, err := h.records.GetAnyByID(ctx, id)
		if err != nil {
			return nil, err
		}
		cache[id] = r
		return r, nil
	}
	stageOrder := map[uuid.UUID]int{}

	out := make([]models.EOTrackerRow, 0, len(rows))
	for i := range rows {
		r := &rows[i]
		cache[r.ID] = r
		t := typeByID[r.RecordTypeID]
		row := models.EOTrackerRow{
			EOTrackerItem:    lk.item(r, values[r.ID]),
			RecordTypeName:   t.Name,
			RecordTypeNameAr: t.NameAr,
		}

		root := r
		for n := 0; n < eoTrackerMaxAncestors && root.ParentRecordID != nil; n++ {
			p, err := load(*root.ParentRecordID)
			if err != nil {
				return nil, err
			}
			if p == nil {
				break
			}
			root = p
		}
		rt := typeByID[root.RecordTypeID]
		row.ComesFrom = &models.EOTrackerSource{RecordID: root.ID, Reference: root.Reference, TypeKey: rt.Key, TypeName: rt.Name, TypeNameAr: rt.NameAr}

		if sid := eoTrackerUUID(values[r.ID]["from_stage"]); sid != nil && stageTypeID != nil {
			st, err := load(*sid)
			if err != nil {
				return nil, err
			}
			if st != nil {
				if _, ok := stageOrder[st.ID]; !ok && st.ParentRecordID != nil {
					siblings, err := h.records.Children(ctx, *st.ParentRecordID, stageTypeID)
					if err != nil {
						return nil, err
					}
					sort.SliceStable(siblings, func(a, b int) bool { return siblings[a].CreatedAt.Before(siblings[b].CreatedAt) })
					for n, s := range siblings {
						stageOrder[s.ID] = n + 1
					}
				}
				sv := map[string]any{}
				if len(st.Values) > 0 {
					_ = json.Unmarshal(st.Values, &sv)
				}
				row.Stage = &models.EOTrackerStageRef{ID: st.ID, Order: stageOrder[st.ID], Name: eoTrackerString(sv["stage"])}
			}
		}

		switch {
		case r.ClosedAt != nil || (r.StateID != nil && kinds[*r.StateID] == "terminal"):
			row.Status = eoTrackerStatusDone
			row.Overdue = false
		case row.Overdue:
			row.Status = eoTrackerStatusOverdue
		case r.StateID == nil || kinds[*r.StateID] == "initial":
			row.Status = eoTrackerStatusNotStarted
		default:
			row.Status = eoTrackerStatusInProgress
		}
		out = append(out, row)
	}
	return out, nil
}
