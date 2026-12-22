package repository

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/automax/backend/internal/models"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

var eoRevisionHiddenKeys = map[string]bool{
	"referral_tree": true,
	"created_at":    true,
	"updated_at":    true,
}

func (r *eoRecordRepository) CreateComment(ctx context.Context, c *models.EORecordComment) error {
	if err := r.db.WithContext(ctx).Create(c).Error; err != nil {
		return fmt.Errorf("create comment on eo record %s: %w", c.RecordID, err)
	}
	return nil
}

func (r *eoRecordRepository) HistoryBelongsTo(ctx context.Context, historyID, recordID, recordTypeID uuid.UUID) (bool, error) {
	var n int64
	if err := r.db.WithContext(ctx).
		Model(&models.EORecordHistory{}).
		Where("id = ? AND record_id = ? AND record_type_id = ?", historyID, recordID, recordTypeID).
		Count(&n).Error; err != nil {
		return false, fmt.Errorf("check revision %s: %w", historyID, err)
	}
	return n > 0, nil
}

func (r *eoRecordRepository) Comments(ctx context.Context, recordID, recordTypeID uuid.UUID) ([]models.EORecordCommentEntry, error) {
	var rows []models.EORecordComment
	if err := r.db.WithContext(ctx).
		Where("record_id = ? AND record_type_id = ?", recordID, recordTypeID).
		Order("created_at DESC, id ASC").
		Find(&rows).Error; err != nil {
		return nil, fmt.Errorf("read comments of eo record %s: %w", recordID, err)
	}
	return r.commentEntries(ctx, rows)
}

func (r *eoRecordRepository) CommentsOf(ctx context.Context, recordIDs []uuid.UUID) ([]models.EORecordCommentEntry, error) {
	if len(recordIDs) == 0 {
		return []models.EORecordCommentEntry{}, nil
	}
	var rows []models.EORecordComment
	if err := r.db.WithContext(ctx).
		Where("record_id IN ?", recordIDs).
		Order("created_at DESC, id ASC").
		Find(&rows).Error; err != nil {
		return nil, fmt.Errorf("read comments of %d eo records: %w", len(recordIDs), err)
	}
	return r.commentEntries(ctx, rows)
}

func (r *eoRecordRepository) commentEntries(ctx context.Context, rows []models.EORecordComment) ([]models.EORecordCommentEntry, error) {
	out := make([]models.EORecordCommentEntry, 0, len(rows))
	if len(rows) == 0 {
		return out, nil
	}
	seen := map[uuid.UUID]bool{}
	var ids []uuid.UUID
	for _, c := range rows {
		if c.AuthorID != nil && !seen[*c.AuthorID] {
			seen[*c.AuthorID] = true
			ids = append(ids, *c.AuthorID)
		}
	}
	names, err := r.eoActorNames(ctx, ids)
	if err != nil {
		return nil, err
	}
	for _, c := range rows {
		e := models.EORecordCommentEntry{
			ID:           c.ID,
			RecordID:     c.RecordID,
			RecordTypeID: c.RecordTypeID,
			RevisionID:   c.HistoryID,
			Kind:         c.Kind,
			Body:         c.Body,
			AuthorID:     c.AuthorID,
			CreatedAt:    c.CreatedAt,
		}
		if c.AuthorID != nil {
			e.AuthorName = names[*c.AuthorID]
		}
		out = append(out, e)
	}
	return out, nil
}

func (r *eoRecordRepository) Revisions(ctx context.Context, recordID, recordTypeID uuid.UUID, fields []models.EOFieldDef, page, limit int) ([]models.EORecordRevision, int64, error) {
	page, limit = eoClampPaging(page, limit)
	scope := func() *gorm.DB {
		return r.db.WithContext(ctx).
			Model(&models.EORecordHistory{}).
			Where("eo_record_history.record_id = ? AND eo_record_history.record_type_id = ?", recordID, recordTypeID)
	}

	var total int64
	if err := scope().Count(&total).Error; err != nil {
		return nil, 0, fmt.Errorf("count revisions of eo record %s: %w", recordID, err)
	}
	var rows []models.EORecordHistory
	if err := scope().
		Order(eoHistoryOrder).
		Offset((page - 1) * limit).
		Limit(limit).
		Find(&rows).Error; err != nil {
		return nil, 0, fmt.Errorf("read revisions of eo record %s: %w", recordID, err)
	}
	out := make([]models.EORecordRevision, 0, len(rows))
	if len(rows) == 0 {
		return out, total, nil
	}

	actors, err := r.eoActorNames(ctx, eoDistinctIDs(rows, func(h *models.EORecordHistory) []*uuid.UUID {
		return []*uuid.UUID{h.PerformedByID}
	}))
	if err != nil {
		return nil, 0, err
	}
	states, err := r.eoStateNames(ctx, eoDistinctIDs(rows, func(h *models.EORecordHistory) []*uuid.UUID {
		return []*uuid.UUID{h.FromStateID, h.ToStateID}
	}))
	if err != nil {
		return nil, 0, err
	}

	historyIDs := make([]uuid.UUID, 0, len(rows))
	for _, h := range rows {
		historyIDs = append(historyIDs, h.ID)
	}
	var commentRows []models.EORecordComment
	if err := r.db.WithContext(ctx).
		Where("history_id IN ?", historyIDs).
		Order("created_at ASC, id ASC").
		Find(&commentRows).Error; err != nil {
		return nil, 0, fmt.Errorf("read revision comments of eo record %s: %w", recordID, err)
	}
	commentEntries, err := r.commentEntries(ctx, commentRows)
	if err != nil {
		return nil, 0, err
	}
	byHistory := map[uuid.UUID][]models.EORecordCommentEntry{}
	for _, c := range commentEntries {
		if c.RevisionID != nil {
			byHistory[*c.RevisionID] = append(byHistory[*c.RevisionID], c)
		}
	}

	offset := (page - 1) * limit
	for i, h := range rows {
		rev := models.EORecordRevision{
			ID:             h.ID,
			RevisionNumber: int(total) - offset - i,
			Action:         eoRevisionAction(h),
			TransitionID:   h.TransitionID,
			FromStateID:    h.FromStateID,
			ToStateID:      h.ToStateID,
			PerformedByID:  h.PerformedByID,
			IsSystemAction: h.IsSystemAction,
			Comment:        h.Comment,
			CreatedAt:      h.CreatedAt,
			Changes:        eoRevisionChanges(fields, h.OldValues, h.NewValues),
			Comments:       byHistory[h.ID],
		}
		if rev.Comments == nil {
			rev.Comments = []models.EORecordCommentEntry{}
		}
		if h.PerformedByID != nil {
			rev.PerformedByName = actors[*h.PerformedByID]
		}
		if h.FromStateID != nil {
			rev.FromStateName, rev.FromStateNameAr = states[*h.FromStateID].Name, states[*h.FromStateID].NameAr
		}
		if h.ToStateID != nil {
			rev.ToStateName, rev.ToStateNameAr = states[*h.ToStateID].Name, states[*h.ToStateID].NameAr
		}
		out = append(out, rev)
	}
	return out, total, nil
}

func eoRevisionAction(h models.EORecordHistory) string {
	switch {
	case h.TransitionID != nil:
		return "transition"
	case h.IsSystemAction:
		return "system"
	case h.FromStateID == nil && h.ToStateID != nil:
		return "created"
	default:
		return "updated"
	}
}

func eoRevisionChanges(fields []models.EOFieldDef, oldRaw, newRaw []byte) []models.EORevisionChange {
	oldV, newV := map[string]any{}, map[string]any{}
	if len(oldRaw) > 0 {
		_ = json.Unmarshal(oldRaw, &oldV)
	}
	if len(newRaw) > 0 {
		_ = json.Unmarshal(newRaw, &newV)
	}
	out := []models.EORevisionChange{}
	for _, f := range fields {
		if eoRevisionHiddenKeys[f.Key] {
			continue
		}
		o, hasOld := oldV[f.Key]
		n, hasNew := newV[f.Key]
		if !hasOld && !hasNew {
			continue
		}
		if eoRevisionSame(o, n) {
			continue
		}
		label := strings.TrimSpace(f.Label)
		if label == "" {
			label = f.Key
		}
		out = append(out, models.EORevisionChange{
			Field:   f.Key,
			Label:   label,
			LabelAr: f.LabelAr,
			Kind:    f.Kind,
			Old:     o,
			New:     n,
		})
	}
	return out
}

func eoRevisionSame(a, b any) bool {
	if eoRevisionEmpty(a) && eoRevisionEmpty(b) {
		return true
	}
	ja, errA := json.Marshal(a)
	jb, errB := json.Marshal(b)
	return errA == nil && errB == nil && string(ja) == string(jb)
}

func eoRevisionEmpty(v any) bool {
	switch x := v.(type) {
	case nil:
		return true
	case string:
		return strings.TrimSpace(x) == ""
	case []any:
		return len(x) == 0
	}
	return false
}
