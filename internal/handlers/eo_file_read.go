package handlers

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"strings"
	"time"

	"github.com/automax/backend/internal/models"
	"github.com/automax/backend/internal/storage"
	"github.com/google/uuid"
)

const eoFileReadTimeout = 50 * time.Second

var eoFileReadRetryDelays = []time.Duration{300 * time.Millisecond, 900 * time.Millisecond}

var (
	errEOFileMisfiled = errors.New("eo file: not filed in the record's folder")
	errEOFileRefused  = errors.New("eo file: documenta does not hold the file or refuses every reader")
)

type eoUserFinder interface {
	FindByID(ctx context.Context, id uuid.UUID) (*models.User, error)
}

type eoFileReader struct {
	role  string
	email string
}

func (h *EOFileHandler) WithFallbackReaders(readerEmail string, users eoUserFinder) *EOFileHandler {
	h.readerEmail = strings.TrimSpace(readerEmail)
	h.users = users
	return h
}

func (h *EOFileHandler) fallbackReaders(ctx context.Context, rec *models.EORecord, fileID, userEmail string) []eoFileReader {
	var uploaderID *uuid.UUID
	recorded := false
	if h.files != nil {
		row, err := h.files.Get(ctx, rec.ID, fileID)
		if err != nil {
			log.Printf("[EO] record %s: reading upload metadata for file %s: %v", rec.Reference, fileID, err)
		} else if row != nil {
			recorded = true
			uploaderID = row.UploadedByID
		}
	}
	if !recorded && strings.TrimSpace(rec.DocumentaFolderID) == "" {
		return nil
	}

	seen := map[string]bool{strings.ToLower(strings.TrimSpace(userEmail)): true}
	var readers []eoFileReader
	add := func(role, email string) {
		email = strings.TrimSpace(email)
		key := strings.ToLower(email)
		if key == "" || seen[key] {
			return
		}
		seen[key] = true
		readers = append(readers, eoFileReader{role: role, email: email})
	}
	addUser := func(role string, id uuid.UUID) {
		if h.users == nil || id == uuid.Nil {
			return
		}
		u, err := h.users.FindByID(ctx, id)
		if err != nil || u == nil {
			log.Printf("[EO] record %s: the %s of file %s could not be loaded: %v", rec.Reference, role, fileID, err)
			return
		}
		add(role, u.Email)
	}

	add("configured reader", h.readerEmail)
	if uploaderID != nil {
		addUser("uploader", *uploaderID)
	}
	addUser("record creator", rec.CreatedByID)
	return readers
}

func (h *EOFileHandler) readFromDocumenta(ctx context.Context, rec *models.EORecord, fileID string, user *models.User, op func(context.Context) error) error {
	err := eoRetryRead(storage.ContextWithOnBehalf(ctx, user.Email), op)
	if !eoReaderRefused(err) {
		return err
	}
	missing := storage.DocumentaErrorStatus(err) != http.StatusUnauthorized
	log.Printf("[EO] record %s: Documenta refused file %s to user %s: %v", rec.Reference, fileID, user.ID, err)

	for _, reader := range h.fallbackReaders(ctx, rec, fileID, user.Email) {
		next := eoRetryRead(storage.ContextWithOnBehalf(ctx, reader.email), op)
		if next == nil {
			log.Printf("[EO] record %s: file %s was read for user %s through the %s's Documenta access", rec.Reference, fileID, user.ID, reader.role)
			return nil
		}
		if !eoReaderRefused(next) {
			return next
		}
		log.Printf("[EO] record %s: Documenta refused file %s to the %s: %v", rec.Reference, fileID, reader.role, next)
		if storage.DocumentaErrorStatus(next) != http.StatusUnauthorized {
			missing = true
		}
		err = next
	}
	if missing {
		return fmt.Errorf("%w: %w", errEOFileRefused, err)
	}
	return err
}

func eoReaderRefused(err error) bool {
	switch storage.DocumentaErrorStatus(err) {
	case http.StatusUnauthorized, http.StatusForbidden, http.StatusNotFound:
		return true
	}
	return false
}

func eoRetryRead(ctx context.Context, op func(context.Context) error) error {
	err := op(ctx)
	for _, delay := range eoFileReadRetryDelays {
		if !storage.IsTransientDocumentaError(err) {
			return err
		}
		select {
		case <-ctx.Done():
			return err
		case <-time.After(delay):
		}
		err = op(ctx)
	}
	return err
}

func (h *EOFileHandler) fetchFile(ctx context.Context, rec *models.EORecord, fileID string) ([]byte, *storage.DmsFile, error) {
	if folder := strings.TrimSpace(rec.DocumentaFolderID); folder != "" {
		placement, err := h.documenta.GetFileInfo(ctx, fileID)
		if err != nil {
			return nil, nil, err
		}
		if placement == nil || !strings.EqualFold(strings.TrimSpace(placement.ParentUUID), folder) {
			parent := "<none>"
			if placement != nil {
				parent = placement.ParentUUID
			}
			return nil, nil, fmt.Errorf("%w: filed under %q, expected %q", errEOFileMisfiled, parent, folder)
		}
	}

	reader, info, err := h.documenta.DownloadFile(ctx, fileID)
	if err != nil {
		return nil, nil, err
	}
	if reader == nil {
		return nil, nil, fmt.Errorf("documenta: nil body for file %s", fileID)
	}
	defer reader.Close()
	var payload bytes.Buffer
	if _, err := io.Copy(&payload, reader); err != nil {
		return nil, nil, fmt.Errorf("documenta: reading file %s: %w", fileID, err)
	}
	return payload.Bytes(), info, nil
}
