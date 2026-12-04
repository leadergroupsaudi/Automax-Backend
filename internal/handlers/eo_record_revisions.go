package handlers

import (
	"strings"
	"unicode/utf8"

	"github.com/automax/backend/internal/models"
	"github.com/automax/backend/internal/services"
	"github.com/automax/backend/pkg/i18n"
	"github.com/automax/backend/pkg/utils"
	"github.com/automax/backend/pkg/validation"
	"github.com/gofiber/fiber/v2"
)

const eoCommentMaxLength = 5000

func (h *EORecordHandler) Revisions(c *fiber.Ctx) error {
	user, ok, err := eoActor(c)
	if !ok {
		return err
	}
	id, ok, err := eoParamUUID(c, "id")
	if !ok {
		return err
	}
	rec, ok, err := h.eoLoadRecord(c, id, user)
	if !ok {
		return err
	}
	var q eoHistoryQuery
	if err := c.QueryParser(&q); err != nil {
		return utils.ErrorResponse(c, fiber.StatusBadRequest, i18n.T(c.UserContext(), "invalid_request_body"))
	}
	if fieldErrs := validation.ValidateStruct(c.UserContext(), &q); len(fieldErrs) > 0 {
		return eoFieldErrors(c, fieldErrs)
	}
	ctx := c.UserContext()
	t, err := h.types.GetByID(ctx, rec.RecordTypeID)
	if err != nil || t == nil {
		return utils.InternalErrorResponse(c, err, i18n.T(ctx, "internal_server_error"))
	}
	fields, err := services.EOEffectiveFieldsOf(ctx, h.types, t)
	if err != nil {
		return utils.InternalErrorResponse(c, err, i18n.T(ctx, "internal_server_error"))
	}
	page, limit := eoClampPaging(q.Page, q.Limit)
	rows, total, err := h.records.Revisions(ctx, rec.ID, rec.RecordTypeID, fields, page, limit)
	if err != nil {
		return utils.InternalErrorResponse(c, err, i18n.T(ctx, "internal_server_error"))
	}
	if rows == nil {
		rows = []models.EORecordRevision{}
	}
	return utils.PaginatedSuccessResponse(c, rows, page, limit, total)
}

func (h *EORecordHandler) Comments(c *fiber.Ctx) error {
	user, ok, err := eoActor(c)
	if !ok {
		return err
	}
	id, ok, err := eoParamUUID(c, "id")
	if !ok {
		return err
	}
	rec, ok, err := h.eoLoadRecord(c, id, user)
	if !ok {
		return err
	}
	ctx := c.UserContext()
	rows, err := h.records.Comments(ctx, rec.ID, rec.RecordTypeID)
	if err != nil {
		return utils.InternalErrorResponse(c, err, i18n.T(ctx, "internal_server_error"))
	}
	return utils.SuccessResponse(c, fiber.StatusOK, i18n.T(ctx, "eo_comments_loaded"), rows)
}

func (h *EORecordHandler) AddComment(c *fiber.Ctx) error {
	user, ok, err := eoActor(c)
	if !ok {
		return err
	}
	id, ok, err := eoParamUUID(c, "id")
	if !ok {
		return err
	}
	rec, ok, err := h.eoLoadRecord(c, id, user)
	if !ok {
		return err
	}
	ctx := c.UserContext()
	var req models.EORecordCommentRequest
	if err := c.BodyParser(&req); err != nil {
		return utils.ErrorResponse(c, fiber.StatusBadRequest, i18n.T(ctx, "invalid_request_body"))
	}
	body := strings.TrimSpace(req.Body)
	if body == "" {
		return eoFieldErrors(c, map[string]string{"body": i18n.T(ctx, "eo_comment_body_required")})
	}
	if utf8.RuneCountInString(body) > eoCommentMaxLength {
		return eoFieldErrors(c, map[string]string{"body": i18n.T(ctx, "eo_comment_too_long")})
	}
	if req.RevisionID != nil {
		belongs, err := h.records.HistoryBelongsTo(ctx, *req.RevisionID, rec.ID, rec.RecordTypeID)
		if err != nil {
			return utils.InternalErrorResponse(c, err, i18n.T(ctx, "internal_server_error"))
		}
		if !belongs {
			return eoFieldErrors(c, map[string]string{"revision_id": i18n.T(ctx, "eo_comment_revision_unknown")})
		}
	}
	authorID := user.ID
	comment := &models.EORecordComment{
		RecordID:     rec.ID,
		RecordTypeID: rec.RecordTypeID,
		HistoryID:    req.RevisionID,
		Kind:         models.EOCommentKindComment,
		Body:         body,
		AuthorID:     &authorID,
	}
	if err := h.records.CreateComment(ctx, comment); err != nil {
		return utils.InternalErrorResponse(c, err, i18n.T(ctx, "internal_server_error"))
	}
	return utils.SuccessResponse(c, fiber.StatusCreated, i18n.T(ctx, "eo_comment_created"), models.EORecordCommentEntry{
		ID:         comment.ID,
		RecordID:   comment.RecordID,
		RevisionID: comment.HistoryID,
		Kind:       comment.Kind,
		Body:       comment.Body,
		AuthorID:   comment.AuthorID,
		AuthorName: models.PersonDisplayName(user.FirstName, user.MiddleName, user.LastName, user.Username),
		CreatedAt:  comment.CreatedAt,
	})
}
