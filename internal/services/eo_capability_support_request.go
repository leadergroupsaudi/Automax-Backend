package services

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/automax/backend/internal/models"
	"github.com/automax/backend/pkg/i18n"
	"github.com/google/uuid"
	"gorm.io/datatypes"
)

const EOSupportRequestKey = "support_request"

type eoSupportRequestCapability struct {
	eoReservesNoKeys
	eoConstrainsNoWorkflow
}

type eoSupportRequestConfig struct {
	TaskTypeKey  string `json:"task_type_key"`
	AssistantKey string `json:"assistant_key"`
	NeededByKey  string `json:"needed_by_key"`
	OwnerKey     string `json:"owner_key"`
}

func NewEOSupportRequestCapability() Capability { return &eoSupportRequestCapability{} }

func (c *eoSupportRequestCapability) Key() string { return EOSupportRequestKey }

func (c *eoSupportRequestCapability) parse(cfg datatypes.JSON) (eoSupportRequestConfig, error) {
	var out eoSupportRequestConfig
	if len(bytes.TrimSpace(cfg)) == 0 {
		return out, fmt.Errorf("support_request: config is required (task_type_key, assistant_key)")
	}
	dec := json.NewDecoder(bytes.NewReader(cfg))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&out); err != nil {
		return out, fmt.Errorf("support_request: bad config: %w", err)
	}
	out.TaskTypeKey = strings.TrimSpace(out.TaskTypeKey)
	out.AssistantKey = strings.TrimSpace(out.AssistantKey)
	if out.TaskTypeKey == "" || out.AssistantKey == "" {
		return out, fmt.Errorf("support_request: config needs task_type_key and assistant_key")
	}
	if out.NeededByKey == "" {
		out.NeededByKey = "needed_by"
	}
	if out.OwnerKey == "" {
		out.OwnerKey = "owner"
	}
	return out, nil
}

func eoSupportUserID(v any) *uuid.UUID {
	s := strings.TrimSpace(eoString(v))
	if s == "" {
		return nil
	}
	id, err := uuid.Parse(s)
	if err != nil || id == uuid.Nil {
		return nil
	}
	return &id
}

func (c *eoSupportRequestCapability) Validate(ctx context.Context, read EOCapabilityReader, rec *models.EORecord, cfg datatypes.JSON) (map[string]string, error) {
	conf, err := c.parse(cfg)
	if err != nil {
		return nil, err
	}
	stored, err := read.Record(ctx, rec.ID)
	if err != nil {
		return nil, fmt.Errorf("support_request: load stored record: %w", err)
	}
	if stored != nil {
		return nil, nil
	}
	if rec.ParentRecordID == nil {
		return map[string]string{"parent_record_id": i18n.T(ctx, "eo_support_needs_task")}, nil
	}
	task, err := read.Record(ctx, *rec.ParentRecordID)
	if err != nil {
		return nil, fmt.Errorf("support_request: load task: %w", err)
	}
	taskType, err := read.RecordType(ctx, conf.TaskTypeKey)
	if err != nil {
		return nil, fmt.Errorf("support_request: %w", err)
	}
	if taskType == nil {
		return nil, fmt.Errorf("support_request: task_type_key %q names no record type", conf.TaskTypeKey)
	}
	if task == nil || task.RecordTypeID != taskType.ID {
		return map[string]string{"parent_record_id": i18n.T(ctx, "eo_support_needs_task")}, nil
	}

	mine := eoFlattenStored(rec)
	errs := map[string]string{}

	if assistant := eoSupportUserID(mine[conf.AssistantKey]); assistant != nil {
		taskValues := eoFlattenStored(task)
		owner := eoSupportUserID(taskValues[conf.OwnerKey])
		if owner == nil {
			owner = task.AssignedUserID
		}
		if owner == nil {
			id := rec.CreatedByID
			owner = &id
		}
		headed, err := read.HeadedBodies(ctx, *assistant)
		if err != nil {
			return nil, fmt.Errorf("support_request: read the assistant's departments: %w", err)
		}
		switch {
		case *assistant == *owner || *assistant == rec.CreatedByID:
			errs[conf.AssistantKey] = i18n.T(ctx, "eo_support_assistant_self")
		case len(headed) == 0:
			errs[conf.AssistantKey] = i18n.T(ctx, "eo_support_assistant_not_head")
		default:
			reports, err := read.ReportsTo(ctx, *assistant, *owner)
			if err != nil {
				return nil, fmt.Errorf("support_request: check reporting line: %w", err)
			}
			if reports {
				errs[conf.AssistantKey] = i18n.T(ctx, "eo_support_assistant_reports")
				break
			}
			ownerHeaded, err := read.HeadedBodies(ctx, *owner)
			if err != nil {
				return nil, fmt.Errorf("support_request: read the owner's departments: %w", err)
			}
			if eoSupportSameBody(headed, ownerHeaded) {
				errs[conf.AssistantKey] = i18n.T(ctx, "eo_support_assistant_same_body")
			}
		}

		if due := eoParseDay(eoFlattenStored(task)["due_date"]); due != nil {
			if needed := eoParseDay(mine[conf.NeededByKey]); needed != nil && needed.After(*due) {
				errs[conf.NeededByKey] = i18n.Tf(ctx, "eo_support_needed_after_task", eoDay(due))
			}
		}
	}

	if len(errs) == 0 {
		return nil, nil
	}
	return errs, nil
}

func eoSupportSameBody(a, b []uuid.UUID) bool {
	for _, x := range a {
		for _, y := range b {
			if x == y {
				return true
			}
		}
	}
	return false
}

func (c *eoSupportRequestCapability) Derive(ctx context.Context, read EOCapabilityReader, rec *models.EORecord, cfg datatypes.JSON) (map[string]any, error) {
	if _, err := c.parse(cfg); err != nil {
		return nil, err
	}
	return nil, nil
}

func (c *eoSupportRequestCapability) OnTransition(ctx context.Context, read EOCapabilityReader, rec *models.EORecord, t *models.WorkflowTransition, cfg datatypes.JSON) error {
	return nil
}

func (c *eoSupportRequestCapability) Timers(ctx context.Context, read EOCapabilityReader, rec *models.EORecord, cfg datatypes.JSON) ([]models.EOTimer, error) {
	return nil, nil
}
