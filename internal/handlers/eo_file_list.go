package handlers

import (
	"context"
	"fmt"
	"log"
	"strings"
	"sync"
	"time"

	"github.com/automax/backend/internal/models"
	"github.com/automax/backend/internal/services"
	"github.com/automax/backend/internal/storage"
	"github.com/automax/backend/pkg/i18n"
	"github.com/automax/backend/pkg/utils"
	"github.com/gofiber/fiber/v2"
)

// eoFileInfoConcurrency bounds the Documenta GetFileInfo calls one list
// request makes for files uploaded before eo_record_files existed.
const eoFileInfoConcurrency = 4

// List answers GET /eo-records/:id/files: the metadata of every file the
// record's `file` / `multi_file` fields hold now, without the bytes.
//
// WHICH files: the record's current field values (effective field
// definitions, inherited ones included; columns and the values jsonb). A row
// in eo_record_files for an id no field holds any more is not listed.
//
// WHAT about them: the eo_record_files row when there is one (name, type,
// size, time, uploader). An id with no row was uploaded before rows were
// written; its name, type, size and time come from Documenta's GetFileInfo
// and its uploader is null. A Documenta failure on one file marks that entry
// unavailable and never fails the list.
//
// Gated exactly as Download: eo:view, the type's view action, and §7.11
// visibility (an invisible record is 404).
func (h *EOFileHandler) List(c *fiber.Ctx) error {
	user, ok, err := eoActor(c)
	if !ok {
		return err
	}
	id, ok, err := eoParamUUID(c, "id")
	if !ok {
		return err
	}
	rec, ok, err := eoLoadRecordScoped(c, h.records, id, user)
	if !ok {
		return err
	}
	if h.types == nil {
		return utils.InternalErrorResponse(c, fmt.Errorf("eo file list: record type repository not wired"), i18n.T(c.UserContext(), "failed_to_retrieve_file"))
	}

	ctx := c.UserContext()
	rt, err := h.types.GetByID(ctx, rec.RecordTypeID)
	if err != nil || rt == nil {
		if err == nil {
			err = fmt.Errorf("record type %s not found", rec.RecordTypeID)
		}
		log.Printf("[EO] record %s: loading record type for the file list: %v", rec.Reference, err)
		return utils.InternalErrorResponse(c, err, i18n.T(c.UserContext(), "failed_to_retrieve_file"))
	}
	fields, err := services.EOEffectiveFieldsOf(ctx, h.types, rt)
	if err != nil {
		log.Printf("[EO] record %s: resolving effective fields for the file list: %v", rec.Reference, err)
		return utils.InternalErrorResponse(c, err, i18n.T(c.UserContext(), "failed_to_retrieve_file"))
	}

	refs := services.EORecordFileRefs(fields, rec)
	entries := make([]models.EORecordFileEntry, len(refs))
	if len(refs) == 0 {
		return utils.SuccessResponse(c, fiber.StatusOK, "", entries)
	}

	// Rows recorded at upload, keyed by lower-cased id (a uuid is
	// case-insensitive; the record's spelling is what is returned).
	rows := map[string]*models.EORecordFile{}
	if h.files != nil {
		ids := make([]string, len(refs))
		for i, r := range refs {
			ids[i] = r.FileID
		}
		found, rowsErr := h.files.ListByRecord(ctx, rec.ID, ids)
		if rowsErr != nil {
			// Not fatal: every file then falls back to Documenta.
			log.Printf("[EO] record %s: reading upload metadata: %v", rec.Reference, rowsErr)
		}
		for i := range found {
			rows[strings.ToLower(found[i].DocumentaFileID)] = &found[i]
		}
	}

	var legacy []int
	for i, ref := range refs {
		entries[i] = models.EORecordFileEntry{ID: ref.FileID, FieldKey: ref.FieldKey}
		row, ok := rows[strings.ToLower(ref.FileID)]
		if !ok {
			legacy = append(legacy, i)
			continue
		}
		created := row.CreatedAt.UTC()
		entries[i].FileName = row.FileName
		entries[i].MimeType = services.EOResolveMime(row.FileName, row.MimeType)
		entries[i].FileSize = row.FileSize
		entries[i].CreatedAt = &created
		entries[i].UploadedBy = models.ToEOFileUploader(row.UploadedBy)
	}

	if len(legacy) > 0 {
		h.fillFromDocumenta(ctx, user, rec, entries, legacy)
	}
	return utils.SuccessResponse(c, fiber.StatusOK, "", entries)
}

// fillFromDocumenta completes the entries at the given indexes from
// GetFileInfo, at most eoFileInfoConcurrency at a time. Each goroutine writes
// only its own entry.
//
// A file Documenta files under another folder than the record's is marked
// unavailable WITHOUT its metadata: the register can be made to hold a
// foreign id, and its name must not be disclosed through this record (the
// same placement rule the download route applies).
func (h *EOFileHandler) fillFromDocumenta(ctx context.Context, user *models.User, rec *models.EORecord, entries []models.EORecordFileEntry, idx []int) {
	if h.documenta == nil {
		for _, i := range idx {
			entries[i].Unavailable = true
		}
		return
	}
	ctx, cancel := context.WithTimeout(ctx, eoFileReadTimeout)
	defer cancel()
	folder := strings.TrimSpace(rec.DocumentaFolderID)
	sem := make(chan struct{}, eoFileInfoConcurrency)
	var wg sync.WaitGroup
	for _, i := range idx {
		wg.Add(1)
		sem <- struct{}{}
		go func(e *models.EORecordFileEntry) {
			defer wg.Done()
			defer func() { <-sem }()
			defer func() {
				if p := recover(); p != nil {
					log.Printf("[EO] record %s: GetFileInfo for file %s panicked: %v", rec.Reference, e.ID, p)
					e.Unavailable = true
				}
			}()
			var info *storage.DmsFile
			err := h.readFromDocumenta(ctx, rec, e.ID, user, func(ctx context.Context) error {
				var infoErr error
				info, infoErr = h.documenta.GetFileInfo(ctx, e.ID)
				return infoErr
			})
			if err != nil || info == nil {
				if err != nil {
					log.Printf("[EO] record %s: GetFileInfo for file %s failed: %v", rec.Reference, e.ID, err)
				}
				e.Unavailable = true
				return
			}
			if folder != "" && !strings.EqualFold(strings.TrimSpace(info.ParentUUID), folder) {
				log.Printf("[EO] record %s: file %s is filed under %q, not the record's folder; listed as unavailable", rec.Reference, e.ID, info.ParentUUID)
				e.Unavailable = true
				return
			}
			if strings.TrimSpace(info.Name) != "" {
				e.FileName = eoSanitiseFileName(info.Name)
			}
			e.MimeType = services.EOResolveMime(e.FileName, info.MimeType)
			e.FileSize = info.Size
			e.CreatedAt = eoParseDocumentaTime(info.CreatedAt)
		}(&entries[i])
	}
	wg.Wait()
}

// eoParseDocumentaTime reads the timestamp formats Documenta answers with;
// anything else is unknown (nil).
func eoParseDocumentaTime(s string) *time.Time {
	s = strings.TrimSpace(s)
	if s == "" {
		return nil
	}
	for _, layout := range []string{time.RFC3339Nano, time.RFC3339, "2006-01-02T15:04:05", "2006-01-02 15:04:05"} {
		if t, err := time.Parse(layout, s); err == nil {
			u := t.UTC()
			return &u
		}
	}
	return nil
}
