package handlers

import (
	"encoding/json"
	"io"
	"strconv"
	"strings"
	"time"

	"github.com/automax/backend/internal/models"
	"github.com/automax/backend/internal/repository"
	"github.com/automax/backend/pkg/i18n"
	"github.com/automax/backend/pkg/utils"
	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"
	"gorm.io/datatypes"
)

const (
	eoTypeExportFormat  = "automax-eo-record-type"
	eoTypeExportVersion = 1
	eoTypeImportMaxSize = 10 * 1024 * 1024
)

type eoTypeExportFile struct {
	Format     string              `json:"format"`
	Version    int                 `json:"version"`
	ExportedAt time.Time           `json:"exported_at"`
	RecordType eoTypeExportType    `json:"record_type"`
	Fields     []eoTypeExportField `json:"fields"`
}

type eoTypeExportType struct {
	Key              string         `json:"key"`
	Name             string         `json:"name"`
	NameAr           string         `json:"name_ar"`
	Icon             string         `json:"icon"`
	ParentTypeKey    string         `json:"parent_type_key"`
	IsAbstract       bool           `json:"is_abstract"`
	ReferencePrefix  string         `json:"reference_prefix"`
	ReferenceMode    string         `json:"reference_mode"`
	ReferencePattern string         `json:"reference_pattern"`
	WorkflowCode     string         `json:"workflow_code"`
	Capabilities     datatypes.JSON `json:"capabilities"`
	IsActive         bool           `json:"is_active"`
}

type eoTypeExportField struct {
	Key              string         `json:"key"`
	Label            string         `json:"label"`
	LabelAr          string         `json:"label_ar"`
	Kind             string         `json:"kind"`
	Config           datatypes.JSON `json:"config"`
	Provenance       string         `json:"provenance"`
	RequiredMode     string         `json:"required_mode"`
	RequiredRule     string         `json:"required_rule"`
	RequiredAtStates []string       `json:"required_at_states"`
	Formula          string         `json:"formula"`
	RecomputeOn      datatypes.JSON `json:"recompute_on"`
	IsIndexed        bool           `json:"is_indexed"`
	LockedAfterState string         `json:"locked_after_state"`
	SortOrder        int            `json:"sort_order"`
	HelpText         string         `json:"help_text"`
	HelpTextAr       string         `json:"help_text_ar"`
	ArUntranslated   bool           `json:"ar_untranslated"`
}

type eoTypeImportResult struct {
	RecordType    *models.EORecordType `json:"record_type"`
	Created       bool                 `json:"created"`
	FieldsCreated []string             `json:"fields_created"`
	FieldsUpdated []string             `json:"fields_updated"`
}

func (h *EORecordTypeHandler) WithWorkflows(workflows repository.WorkflowRepository) *EORecordTypeHandler {
	h.workflows = workflows
	return h
}

func (h *EORecordTypeHandler) Export(c *fiber.Ctx) error {
	id, ok, err := eoParamUUID(c, "id")
	if !ok {
		return err
	}
	t, ok, err := h.eoLoadType(c, id)
	if !ok {
		return err
	}
	fields, ok, err := h.eoOwnFields(c, id)
	if !ok {
		return err
	}
	ctx := c.UserContext()
	out := eoTypeExportFile{
		Format:     eoTypeExportFormat,
		Version:    eoTypeExportVersion,
		ExportedAt: time.Now().UTC(),
		RecordType: eoTypeExportType{
			Key:              t.Key,
			Name:             t.Name,
			NameAr:           t.NameAr,
			Icon:             t.Icon,
			IsAbstract:       t.IsAbstract,
			ReferencePrefix:  t.ReferencePrefix,
			ReferenceMode:    t.ReferenceMode,
			ReferencePattern: t.ReferencePattern,
			Capabilities:     t.Capabilities,
			IsActive:         t.IsActive,
		},
		Fields: make([]eoTypeExportField, 0, len(fields)),
	}
	if len(out.RecordType.Capabilities) == 0 {
		out.RecordType.Capabilities = datatypes.JSON("[]")
	}
	if t.ParentTypeID != nil {
		parent, err := h.types.GetByID(ctx, *t.ParentTypeID)
		if err != nil {
			return utils.InternalErrorResponse(c, err, i18n.T(ctx, "internal_server_error"))
		}
		if parent != nil {
			out.RecordType.ParentTypeKey = parent.Key
		}
	}
	if t.WorkflowID != nil && h.workflows != nil {
		wf, err := h.workflows.FindByID(ctx, *t.WorkflowID)
		if err == nil && wf != nil {
			out.RecordType.WorkflowCode = wf.Code
		}
	}
	stateIDs := map[uuid.UUID]bool{}
	for _, f := range fields {
		for _, sid := range eoStateIDList(f.RequiredAtStateIDs) {
			stateIDs[sid] = true
		}
		if f.IsLockedAfterStateID != nil {
			stateIDs[*f.IsLockedAfterStateID] = true
		}
	}
	codes := map[uuid.UUID]string{}
	if len(stateIDs) > 0 {
		ids := make([]uuid.UUID, 0, len(stateIDs))
		for sid := range stateIDs {
			ids = append(ids, sid)
		}
		if codes, err = h.records.StateCodes(ctx, ids); err != nil {
			return utils.InternalErrorResponse(c, err, i18n.T(ctx, "internal_server_error"))
		}
	}
	for _, f := range fields {
		ef := eoTypeExportField{
			Key:              f.Key,
			Label:            f.Label,
			LabelAr:          f.LabelAr,
			Kind:             f.Kind,
			Config:           f.Config,
			Provenance:       f.Provenance,
			RequiredMode:     f.RequiredMode,
			RequiredRule:     f.RequiredRule,
			RequiredAtStates: []string{},
			Formula:          f.Formula,
			RecomputeOn:      f.RecomputeOn,
			IsIndexed:        f.IsIndexed,
			SortOrder:        f.SortOrder,
			HelpText:         f.HelpText,
			HelpTextAr:       f.HelpTextAr,
			ArUntranslated:   f.ArUntranslated,
		}
		for _, sid := range eoStateIDList(f.RequiredAtStateIDs) {
			if code := codes[sid]; code != "" {
				ef.RequiredAtStates = append(ef.RequiredAtStates, code)
			}
		}
		if f.IsLockedAfterStateID != nil {
			ef.LockedAfterState = codes[*f.IsLockedAfterStateID]
		}
		out.Fields = append(out.Fields, ef)
	}
	body, err := json.MarshalIndent(out, "", "  ")
	if err != nil {
		return utils.InternalErrorResponse(c, err, i18n.T(ctx, "internal_server_error"))
	}
	c.Set("Content-Type", "application/json")
	c.Set("Content-Disposition", `attachment; filename="eo-record-type-`+t.Key+`.json"`)
	return c.Send(body)
}

func (h *EORecordTypeHandler) Import(c *fiber.Ctx) error {
	if _, actorOK, actorErr := eoActor(c); !actorOK {
		return actorErr
	}
	ctx := c.UserContext()
	file, err := c.FormFile("file")
	if err != nil {
		return utils.ErrorResponse(c, fiber.StatusBadRequest, i18n.T(ctx, "no_file_uploaded"))
	}
	if file.Size > eoTypeImportMaxSize {
		return utils.ErrorResponse(c, fiber.StatusRequestEntityTooLarge, i18n.T(ctx, "file_size_10mb"))
	}
	reader, err := file.Open()
	if err != nil {
		return utils.ErrorResponse(c, fiber.StatusBadRequest, i18n.T(ctx, "failed_to_read_file"))
	}
	defer reader.Close()
	raw, err := io.ReadAll(reader)
	if err != nil {
		return utils.ErrorResponse(c, fiber.StatusBadRequest, i18n.T(ctx, "failed_to_read_file"))
	}
	var in eoTypeExportFile
	if err := json.Unmarshal(raw, &in); err != nil {
		return utils.ErrorResponse(c, fiber.StatusBadRequest, i18n.T(ctx, "invalid_json_format"))
	}
	if in.Format != eoTypeExportFormat || in.Version != eoTypeExportVersion {
		return utils.ErrorResponse(c, fiber.StatusBadRequest, i18n.T(ctx, "eo_type_import_bad_format"))
	}
	if errs := h.eoCheckImportFieldKeys(c, in.Fields); len(errs) > 0 {
		return eoFieldErrors(c, errs)
	}

	errs := map[string]string{}
	var parentID *uuid.UUID
	if key := strings.TrimSpace(in.RecordType.ParentTypeKey); key != "" {
		parent, err := h.types.GetByKey(ctx, key)
		if err != nil {
			return utils.InternalErrorResponse(c, err, i18n.T(ctx, "internal_server_error"))
		}
		if parent == nil {
			errs["parent_type_key"] = i18n.Tf(ctx, "eo_type_import_parent_missing", key)
		} else {
			parentID = &parent.ID
		}
	}
	var workflowID *uuid.UUID
	stateByCode := map[string]uuid.UUID{}
	if code := strings.TrimSpace(in.RecordType.WorkflowCode); code != "" {
		var wf *models.Workflow
		if h.workflows != nil {
			if found, err := h.workflows.FindByCode(ctx, code); err == nil && found != nil {
				wf, _ = h.workflows.FindByIDWithRelations(ctx, found.ID)
			}
		}
		if wf == nil {
			errs["workflow_code"] = i18n.Tf(ctx, "eo_type_import_workflow_missing", code)
		} else {
			workflowID = &wf.ID
			for _, st := range wf.States {
				stateByCode[st.Code] = st.ID
			}
		}
	}
	if len(errs) > 0 {
		return eoFieldErrors(c, errs)
	}

	existing, err := h.types.GetByKey(ctx, strings.TrimSpace(in.RecordType.Key))
	if err != nil {
		return utils.InternalErrorResponse(c, err, i18n.T(ctx, "internal_server_error"))
	}
	var before models.EORecordType
	after := models.EORecordType{ID: uuid.New(), IsActive: true, PartitionPending: true}
	var fieldsBefore []models.EOFieldDef
	if existing != nil {
		before = *existing
		after = *existing
		if fieldsBefore, err = h.types.FieldDefs(ctx, []uuid.UUID{existing.ID}); err != nil {
			return utils.InternalErrorResponse(c, err, i18n.T(ctx, "internal_server_error"))
		}
	}
	rt := in.RecordType
	after.Key = strings.TrimSpace(rt.Key)
	after.Name = strings.TrimSpace(rt.Name)
	after.NameAr = strings.TrimSpace(rt.NameAr)
	after.Icon = strings.TrimSpace(rt.Icon)
	after.ParentTypeID = parentID
	after.IsAbstract = rt.IsAbstract
	after.ReferencePrefix = strings.TrimSpace(rt.ReferencePrefix)
	after.ReferenceMode = strings.TrimSpace(rt.ReferenceMode)
	after.ReferencePattern = strings.TrimSpace(rt.ReferencePattern)
	after.WorkflowID = workflowID
	if len(rt.Capabilities) > 0 {
		after.Capabilities = rt.Capabilities
	}
	after.IsActive = rt.IsActive
	if fieldErrs := eoValidateTypeShape(c, &after); len(fieldErrs) > 0 {
		return eoFieldErrors(c, fieldErrs)
	}

	byKey := map[string]models.EOFieldDef{}
	for _, f := range fieldsBefore {
		byKey[f.Key] = f
	}
	result := eoTypeImportResult{Created: existing == nil, FieldsCreated: []string{}, FieldsUpdated: []string{}}
	var toCreate, toUpdate []models.EOFieldDef
	imported := map[string]models.EOFieldDef{}
	for i, ef := range in.Fields {
		def, isOld := byKey[strings.TrimSpace(ef.Key)]
		if !isOld {
			def = models.EOFieldDef{ID: uuid.New(), RecordTypeID: after.ID}
		}
		if msg := eoApplyImportField(c, &def, ef, stateByCode); msg != "" {
			return eoFieldErrors(c, map[string]string{eoImportFieldPath(i, ef.Key): msg})
		}
		if fieldErrs := eoValidateFieldShape(c, &def); len(fieldErrs) > 0 {
			out := map[string]string{}
			for k, v := range fieldErrs {
				out[eoImportFieldPath(i, ef.Key)+"."+k] = v
			}
			return eoFieldErrors(c, out)
		}
		imported[def.Key] = def
		if isOld {
			toUpdate = append(toUpdate, def)
			result.FieldsUpdated = append(result.FieldsUpdated, def.Key)
		} else {
			toCreate = append(toCreate, def)
			result.FieldsCreated = append(result.FieldsCreated, def.Key)
		}
	}
	fieldsAfter := make([]models.EOFieldDef, 0, len(fieldsBefore)+len(toCreate))
	for _, f := range fieldsBefore {
		if def, ok := imported[f.Key]; ok {
			fieldsAfter = append(fieldsAfter, def)
			continue
		}
		fieldsAfter = append(fieldsAfter, f)
	}
	fieldsAfter = append(fieldsAfter, toCreate...)

	if existing != nil {
		allowed, _, err := h.eoGuardTypeEdit(c, before, after, fieldsBefore, fieldsAfter, nil)
		if !allowed {
			return err
		}
	}
	if allowed, err := h.eoCheckReferencePrefix(c, &after); !allowed {
		return err
	}
	if err := h.types.Transaction(ctx, func(r repository.EORecordTypeRepository) error {
		if existing == nil {
			if err := r.Create(ctx, &after); err != nil {
				return err
			}
		} else if err := r.Update(ctx, &after); err != nil {
			return err
		}
		for i := range toUpdate {
			if err := r.UpdateFieldDef(ctx, &toUpdate[i]); err != nil {
				return err
			}
		}
		for i := range toCreate {
			if err := r.CreateFieldDef(ctx, &toCreate[i]); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		return eoTypeWriteError(c, err)
	}
	result.RecordType = &after
	status := fiber.StatusOK
	if result.Created {
		status = fiber.StatusCreated
	}
	return utils.SuccessResponse(c, status, i18n.T(ctx, "eo_type_imported"), result)
}

func (h *EORecordTypeHandler) eoCheckImportFieldKeys(c *fiber.Ctx, fields []eoTypeExportField) map[string]string {
	errs := map[string]string{}
	seen := map[string]bool{}
	for i, f := range fields {
		key := strings.TrimSpace(f.Key)
		if key == "" {
			continue
		}
		if seen[key] {
			errs[eoImportFieldPath(i, key)] = i18n.T(c.UserContext(), "eo_field_key_exists")
		}
		seen[key] = true
	}
	return errs
}

func eoApplyImportField(c *fiber.Ctx, def *models.EOFieldDef, ef eoTypeExportField, stateByCode map[string]uuid.UUID) string {
	ids := make([]string, 0, len(ef.RequiredAtStates))
	for _, code := range ef.RequiredAtStates {
		sid, ok := stateByCode[code]
		if !ok {
			return i18n.Tf(c.UserContext(), "eo_type_import_state_missing", code)
		}
		ids = append(ids, sid.String())
	}
	var locked *uuid.UUID
	if code := strings.TrimSpace(ef.LockedAfterState); code != "" {
		sid, ok := stateByCode[code]
		if !ok {
			return i18n.Tf(c.UserContext(), "eo_type_import_state_missing", code)
		}
		locked = &sid
	}
	atStates, _ := json.Marshal(ids)
	def.Key = strings.TrimSpace(ef.Key)
	def.Label = strings.TrimSpace(ef.Label)
	def.LabelAr = strings.TrimSpace(ef.LabelAr)
	def.Kind = strings.TrimSpace(ef.Kind)
	def.Config = eoJSONOr(ef.Config, "{}")
	def.Provenance = strings.TrimSpace(ef.Provenance)
	def.RequiredMode = strings.TrimSpace(ef.RequiredMode)
	def.RequiredRule = ef.RequiredRule
	def.RequiredAtStateIDs = datatypes.JSON(atStates)
	def.Formula = ef.Formula
	def.RecomputeOn = eoJSONOr(ef.RecomputeOn, "[]")
	def.IsIndexed = ef.IsIndexed
	def.IsLockedAfterStateID = locked
	def.SortOrder = ef.SortOrder
	def.HelpText = strings.TrimSpace(ef.HelpText)
	def.HelpTextAr = strings.TrimSpace(ef.HelpTextAr)
	def.ArUntranslated = ef.ArUntranslated
	return ""
}

func eoImportFieldPath(i int, key string) string {
	if key = strings.TrimSpace(key); key != "" {
		return "fields." + key
	}
	return "fields." + strconv.Itoa(i)
}

func eoJSONOr(v datatypes.JSON, fallback string) datatypes.JSON {
	if len(v) == 0 || string(v) == "null" {
		return datatypes.JSON(fallback)
	}
	return v
}

func eoStateIDList(raw datatypes.JSON) []uuid.UUID {
	var ids []string
	if len(raw) == 0 || json.Unmarshal(raw, &ids) != nil {
		return nil
	}
	out := make([]uuid.UUID, 0, len(ids))
	for _, s := range ids {
		if id, err := uuid.Parse(s); err == nil {
			out = append(out, id)
		}
	}
	return out
}
