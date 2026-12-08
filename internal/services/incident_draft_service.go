package services

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"math"
	"mime/multipart"
	"reflect"
	"strings"
	"time"
	"unicode"

	"github.com/automax/backend/internal/config"
	"github.com/automax/backend/internal/models"
	"github.com/automax/backend/internal/repository"
	pkgutils "github.com/automax/backend/pkg/utils"
	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"
	"gorm.io/datatypes"
)

// Sentinels carry their i18n key as the message.
var (
	ErrDraftNotFound        = repository.ErrDraftNotFound
	ErrDraftVersionConflict = repository.ErrDraftVersionConflict
	ErrDraftEmpty           = errors.New("incident_draft_empty")
	ErrDraftRequestPending  = errors.New("incident_draft_request_in_progress")
)

// IncidentDraftSettingsKey is the configs row (module.name) admins edit the draft settings in.
const (
	IncidentDraftSettingsModule = "incidents"
	IncidentDraftSettingsName   = "draft_settings"
)

const draftRequestKeyTTL = 5 * time.Minute

func draftRequestKey(owner uuid.UUID, clientID string) string {
	return "incident_draft:req:" + owner.String() + ":" + clientID
}

type IncidentDraftService interface {
	// Create and Update take a request the handler has already format-checked.
	Create(ctx context.Context, req *models.IncidentDraftSaveRequest, ownerID uuid.UUID) (*models.IncidentDraftResponse, error)
	Update(ctx context.Context, id uuid.UUID, req *models.IncidentDraftSaveRequest, ownerID uuid.UUID) (*models.IncidentDraftResponse, error)
	Get(ctx context.Context, id, ownerID uuid.UUID) (*models.IncidentDraftResponse, error)
	List(ctx context.Context, ownerID uuid.UUID, filter *models.IncidentDraftFilter) ([]models.IncidentDraftListItem, int64, error)
	Count(ctx context.Context, ownerID uuid.UUID) (int64, error)
	Delete(ctx context.Context, id, ownerID uuid.UUID) error
	// PruneExpired hard-deletes expired drafts with their attachments and files.
	PruneExpired(ctx context.Context) (int64, error)
	// Settings returns the effective draft settings (admin config over env defaults).
	Settings() models.IncidentDraftSettings

	AddAttachment(ctx context.Context, draftID, ownerID uuid.UUID, file multipart.File, header *multipart.FileHeader) (*models.IncidentDraftAttachmentResponse, error)
	ListAttachments(ctx context.Context, draftID, ownerID uuid.UUID) ([]models.IncidentDraftAttachmentResponse, error)
	DeleteAttachment(ctx context.Context, draftID, attachmentID, ownerID uuid.UUID) error
	// OpenAttachment returns the attachment and its file; the caller must close the reader.
	OpenAttachment(ctx context.Context, draftID, attachmentID, ownerID uuid.UUID) (*models.IncidentDraftAttachment, io.ReadCloser, error)
}

// DraftFileStorage is the part of object storage that draft attachments use.
type DraftFileStorage interface {
	UploadFile(ctx context.Context, file multipart.File, header *multipart.FileHeader, folder string) (string, error)
	DeleteFile(ctx context.Context, objectName string) error
	GetFile(ctx context.Context, objectName string) (io.ReadCloser, error)
}

// DraftSettingsSource reads runtime configs; ConfigService satisfies it.
type DraftSettingsSource interface {
	GetValue(key string) (datatypes.JSON, bool)
}

type incidentDraftService struct {
	repo        repository.IncidentDraftRepository
	fileStorage DraftFileStorage
	redis       *redis.Client
	cfg         config.IncidentDraftConfig
	settings    DraftSettingsSource
}

func NewIncidentDraftService(repo repository.IncidentDraftRepository, fileStorage DraftFileStorage, redisClient *redis.Client, cfg config.IncidentDraftConfig, settings DraftSettingsSource) IncidentDraftService {
	return &incidentDraftService{repo: repo, fileStorage: fileStorage, redis: redisClient, cfg: cfg, settings: settings}
}

func (s *incidentDraftService) Settings() models.IncidentDraftSettings {
	out := models.IncidentDraftSettings{
		TTLDays:         s.cfg.TTLDays,
		ExpiryWarnDays:  s.cfg.ExpiryWarnDays,
		AutoSaveSeconds: s.cfg.AutoSaveSeconds,
	}
	if s.settings != nil {
		if raw, ok := s.settings.GetValue(models.ConfigCacheKey(IncidentDraftSettingsModule, IncidentDraftSettingsName)); ok {
			// Only the keys present in the config override the env defaults.
			var v struct {
				TTLDays         *int `json:"ttl_days"`
				ExpiryWarnDays  *int `json:"expiry_warn_days"`
				AutoSaveSeconds *int `json:"autosave_seconds"`
			}
			if err := json.Unmarshal(raw, &v); err == nil {
				if v.TTLDays != nil {
					out.TTLDays = *v.TTLDays
				}
				if v.ExpiryWarnDays != nil {
					out.ExpiryWarnDays = *v.ExpiryWarnDays
				}
				if v.AutoSaveSeconds != nil {
					out.AutoSaveSeconds = *v.AutoSaveSeconds
				}
			} else {
				log.Printf("[IncidentDraft] ignoring invalid %s.%s config: %v", IncidentDraftSettingsModule, IncidentDraftSettingsName, err)
			}
		}
	}
	return clampDraftSettings(out)
}

// clampDraftSettings keeps admin input in a sane range.
func clampDraftSettings(s models.IncidentDraftSettings) models.IncidentDraftSettings {
	clamp := func(v, lo, hi int) int { return max(lo, min(hi, v)) }
	s.TTLDays = clamp(s.TTLDays, 0, 3650)
	s.ExpiryWarnDays = clamp(s.ExpiryWarnDays, 0, max(s.TTLDays, 0))
	s.AutoSaveSeconds = clamp(s.AutoSaveSeconds, 10, 3600)
	return s
}

func (s *incidentDraftService) Create(ctx context.Context, req *models.IncidentDraftSaveRequest, ownerID uuid.UUID) (*models.IncidentDraftResponse, error) {
	if IsDraftDataEmpty(&req.Data) {
		return nil, ErrDraftEmpty
	}

	// Idempotency: a repeated first save with the same client_request_id returns the
	// draft the first request created instead of making a second one.
	reqKey := ""
	if req.ClientRequestID != "" && s.redis != nil {
		reqKey = draftRequestKey(ownerID, req.ClientRequestID)
		ok, err := s.redis.SetNX(ctx, reqKey, "pending", draftRequestKeyTTL).Result()
		if err != nil {
			log.Printf("[IncidentDraft] request key SetNX failed: %v", err)
			reqKey = ""
		} else if !ok {
			if val, gerr := s.redis.Get(ctx, reqKey).Result(); gerr == nil {
				if existingID, perr := uuid.Parse(val); perr == nil {
					return s.Get(ctx, existingID, ownerID)
				}
			}
			return nil, ErrDraftRequestPending
		}
	}

	draft, err := buildDraft(req)
	if err != nil {
		s.releaseRequestKey(ctx, reqKey)
		return nil, err
	}
	draft.CreatedBy = ownerID

	if err := s.repo.Create(ctx, draft); err != nil {
		s.releaseRequestKey(ctx, reqKey)
		return nil, err
	}
	if reqKey != "" {
		if err := s.redis.Set(ctx, reqKey, draft.ID.String(), draftRequestKeyTTL).Err(); err != nil {
			log.Printf("[IncidentDraft] request key store failed: %v", err)
		}
	}
	return s.toResponse(draft, nil), nil
}

func (s *incidentDraftService) Update(ctx context.Context, id uuid.UUID, req *models.IncidentDraftSaveRequest, ownerID uuid.UUID) (*models.IncidentDraftResponse, error) {
	if IsDraftDataEmpty(&req.Data) {
		return nil, ErrDraftEmpty
	}
	if req.Version < 1 {
		return nil, ErrDraftVersionConflict
	}
	draft, err := buildDraft(req)
	if err != nil {
		return nil, err
	}
	draft.ID = id
	draft.CreatedBy = ownerID
	if err := s.repo.UpdateWithVersion(ctx, draft, req.Version); err != nil {
		return nil, err
	}
	return s.Get(ctx, id, ownerID)
}

func (s *incidentDraftService) Get(ctx context.Context, id, ownerID uuid.UUID) (*models.IncidentDraftResponse, error) {
	draft, err := s.repo.FindByID(ctx, id, ownerID)
	if err != nil {
		return nil, err
	}
	atts, err := s.repo.ListAttachments(ctx, id)
	if err != nil {
		return nil, err
	}
	return s.toResponse(draft, atts), nil
}

func (s *incidentDraftService) List(ctx context.Context, ownerID uuid.UUID, filter *models.IncidentDraftFilter) ([]models.IncidentDraftListItem, int64, error) {
	drafts, total, err := s.repo.List(ctx, ownerID, parseDraftSearch(filter.Search), filter)
	if err != nil {
		return nil, 0, err
	}
	settings := s.Settings()
	items := make([]models.IncidentDraftListItem, 0, len(drafts))
	for i := range drafts {
		d := &drafts[i]
		expiresAt, days := draftExpiry(d.UpdatedAt, settings)
		item := models.IncidentDraftListItem{
			ID:               d.ID,
			DraftNumber:      d.DraftNumber,
			RecordType:       d.RecordType,
			ClassificationID: d.ClassificationID,
			LocationID:       d.LocationID,
			CallerName:       d.CallerName,
			Completion:       draftCompletion(d),
			Version:          d.Version,
			CreatedAt:        d.CreatedAt,
			UpdatedAt:        d.UpdatedAt,
			ExpiresAt:        expiresAt,
			DaysToExpiry:     days,
		}
		if d.CallerPhone != "" {
			item.CallerPhone = models.MaskPhone(d.CallerPhone)
		}
		if d.Classification != nil {
			item.ClassificationName, item.ClassificationNameAr = d.Classification.Name, d.Classification.NameAr
		}
		if d.Location != nil {
			item.LocationName, item.LocationNameAr = d.Location.Name, d.Location.NameAr
		}
		items = append(items, item)
	}
	return items, total, nil
}

func (s *incidentDraftService) Count(ctx context.Context, ownerID uuid.UUID) (int64, error) {
	return s.repo.Count(ctx, ownerID)
}

func (s *incidentDraftService) Delete(ctx context.Context, id, ownerID uuid.UUID) error {
	var paths []string
	// Lock the row so a delete can't race a publish.
	err := s.repo.Transaction(ctx, func(tx repository.IncidentDraftRepository) error {
		if _, err := tx.FindByIDForUpdate(ctx, id, ownerID); err != nil {
			return err
		}
		p, err := tx.Delete(ctx, id, ownerID)
		paths = p
		return err
	})
	if err != nil {
		return err
	}
	s.removeObjects(ctx, paths)
	return nil
}

func (s *incidentDraftService) PruneExpired(ctx context.Context) (int64, error) {
	settings := s.Settings()
	if settings.TTLDays <= 0 {
		return 0, nil
	}
	cutoff := time.Now().Add(-time.Duration(settings.TTLDays) * 24 * time.Hour)
	n, _, paths, err := s.repo.PruneExpired(ctx, cutoff)
	if err != nil {
		return 0, err
	}
	s.removeObjects(ctx, paths)
	return n, nil
}

// moveAttachments hands the draft's files to the incident: each becomes an
// IncidentAttachment pointing at the same stored object. It returns the names of the
// files that could not be moved.
// removeObjects deletes stored files best-effort; a leftover object is only wasted space.
// A key an incident attachment still references is never deleted. If the lookup fails
// nothing is deleted, because a stray file costs less than a lost one.
func (s *incidentDraftService) removeObjects(ctx context.Context, paths []string) {
	if s.fileStorage == nil || len(paths) == 0 {
		return
	}
	referenced, err := s.repo.ReferencedPaths(ctx, paths)
	if err != nil {
		log.Printf("[IncidentDraft] skipping delete of %d objects, reference check failed: %v", len(paths), err)
		return
	}
	for _, p := range paths {
		if referenced[p] {
			continue
		}
		if err := s.fileStorage.DeleteFile(ctx, p); err != nil {
			log.Printf("[IncidentDraft] delete object %q failed: %v", p, err)
		}
	}
}

func (s *incidentDraftService) AddAttachment(ctx context.Context, draftID, ownerID uuid.UUID, file multipart.File, header *multipart.FileHeader) (*models.IncidentDraftAttachmentResponse, error) {
	if _, err := s.repo.FindByID(ctx, draftID, ownerID); err != nil {
		return nil, err
	}
	key, err := s.fileStorage.UploadFile(ctx, file, header, "incident-drafts/"+draftID.String())
	if err != nil {
		return nil, err
	}
	att := &models.IncidentDraftAttachment{
		DraftID:      draftID,
		FileName:     header.Filename,
		FileSize:     header.Size,
		MimeType:     header.Header.Get("Content-Type"),
		FilePath:     key,
		UploadedByID: ownerID,
	}
	// Insert under the draft's row lock. Publish and delete take the same lock, so a draft
	// that was published or removed while the file uploaded is caught here instead of
	// receiving an attachment nobody will move or clean up.
	err = s.repo.Transaction(ctx, func(tx repository.IncidentDraftRepository) error {
		if _, ferr := tx.FindByIDForUpdate(ctx, draftID, ownerID); ferr != nil {
			return ferr
		}
		return tx.CreateAttachment(ctx, att)
	})
	if err != nil {
		s.removeObjects(ctx, []string{key})
		return nil, err
	}
	s.touch(ctx, draftID, ownerID)
	return toDraftAttachmentResponse(att), nil
}

func (s *incidentDraftService) ListAttachments(ctx context.Context, draftID, ownerID uuid.UUID) ([]models.IncidentDraftAttachmentResponse, error) {
	if _, err := s.repo.FindByID(ctx, draftID, ownerID); err != nil {
		return nil, err
	}
	atts, err := s.repo.ListAttachments(ctx, draftID)
	if err != nil {
		return nil, err
	}
	return toDraftAttachmentResponses(atts), nil
}

func (s *incidentDraftService) DeleteAttachment(ctx context.Context, draftID, attachmentID, ownerID uuid.UUID) error {
	var att *models.IncidentDraftAttachment
	// Lock the draft so a delete can't slip in while publish moves the files.
	err := s.repo.Transaction(ctx, func(tx repository.IncidentDraftRepository) error {
		if _, ferr := tx.FindByIDForUpdate(ctx, draftID, ownerID); ferr != nil {
			return ferr
		}
		found, aerr := tx.FindAttachment(ctx, draftID, attachmentID)
		if aerr != nil {
			return aerr
		}
		att = found
		return tx.DeleteAttachment(ctx, draftID, attachmentID)
	})
	if err != nil {
		return err
	}
	s.removeObjects(ctx, []string{att.FilePath})
	s.touch(ctx, draftID, ownerID)
	return nil
}

func (s *incidentDraftService) OpenAttachment(ctx context.Context, draftID, attachmentID, ownerID uuid.UUID) (*models.IncidentDraftAttachment, io.ReadCloser, error) {
	if _, err := s.repo.FindByID(ctx, draftID, ownerID); err != nil {
		return nil, nil, err
	}
	att, err := s.repo.FindAttachment(ctx, draftID, attachmentID)
	if err != nil {
		return nil, nil, err
	}
	f, err := s.fileStorage.GetFile(ctx, att.FilePath)
	if err != nil {
		return nil, nil, err
	}
	return att, f, nil
}

// touch resets the expiry clock after an attachment change without bumping version, so
// it cannot make the form's next auto-save fail with 409.
func (s *incidentDraftService) touch(ctx context.Context, draftID, ownerID uuid.UUID) {
	if err := s.repo.Touch(ctx, draftID, ownerID); err != nil {
		log.Printf("[IncidentDraft] touch %s failed: %v", draftID, err)
	}
}

func (s *incidentDraftService) releaseRequestKey(ctx context.Context, key string) {
	if key != "" {
		_ = s.redis.Del(ctx, key).Err()
	}
}

func toDraftAttachmentResponse(a *models.IncidentDraftAttachment) *models.IncidentDraftAttachmentResponse {
	return &models.IncidentDraftAttachmentResponse{
		ID:        a.ID,
		DraftID:   a.DraftID,
		FileName:  a.FileName,
		FileSize:  a.FileSize,
		MimeType:  a.MimeType,
		URL:       fmt.Sprintf("/api/v1/incident-drafts/%s/attachments/%s", a.DraftID, a.ID),
		CreatedAt: a.CreatedAt,
	}
}

func toDraftAttachmentResponses(atts []models.IncidentDraftAttachment) []models.IncidentDraftAttachmentResponse {
	out := make([]models.IncidentDraftAttachmentResponse, 0, len(atts))
	for i := range atts {
		out = append(out, *toDraftAttachmentResponse(&atts[i]))
	}
	return out
}

// buildDraft stores the form data and copies the list/search columns.
func buildDraft(req *models.IncidentDraftSaveRequest) (*models.IncidentDraft, error) {
	data := req.Data
	data.DraftID = ""
	raw, err := json.Marshal(data)
	if err != nil {
		return nil, err
	}
	d := &models.IncidentDraft{
		Data:        raw,
		RecordType:  "incident",
		CallerName:  clipRunes(strings.TrimSpace(data.ReporterName), 200),
		CallerPhone: clipRunes(strings.TrimSpace(data.ReporterPhone), 20),
	}
	if d.CallerPhone == "" {
		d.CallerPhone = clipRunes(strings.TrimSpace(data.CallerNumber), 20) // Nazaha: the calling number
	}
	d.ClassificationID = parseOptionalUUID(data.ClassificationID)
	d.LocationID = parseOptionalUUID(data.LocationID)

	if c := req.Completion; c != nil {
		d.FilledFields, d.RequiredFields = c.Filled, c.Required
		missing := c.Missing
		if missing == nil {
			missing = []string{}
		}
		if d.MissingFields, err = json.Marshal(missing); err != nil {
			return nil, err
		}
	}
	return d, nil
}

func parseOptionalUUID(v *string) *uuid.UUID {
	if v == nil {
		return nil
	}
	if u, err := uuid.Parse(strings.TrimSpace(*v)); err == nil {
		return &u
	}
	return nil
}

func clipRunes(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n])
}

func (s *incidentDraftService) toResponse(d *models.IncidentDraft, atts []models.IncidentDraftAttachment) *models.IncidentDraftResponse {
	resp := &models.IncidentDraftResponse{
		ID:          d.ID,
		DraftNumber: d.DraftNumber,
		RecordType:  d.RecordType,
		Version:     d.Version,
		Completion:  draftCompletion(d),
		Attachments: toDraftAttachmentResponses(atts),
		CreatedAt:   d.CreatedAt,
		UpdatedAt:   d.UpdatedAt,
	}
	if len(d.Data) > 0 {
		if err := json.Unmarshal(d.Data, &resp.Data); err != nil {
			log.Printf("[IncidentDraft] draft %s has unreadable data: %v", d.DraftNumber, err)
		}
	}
	resp.ExpiresAt, resp.DaysToExpiry = draftExpiry(d.UpdatedAt, s.Settings())
	return resp
}

func draftCompletion(d *models.IncidentDraft) models.IncidentDraftCompletionResponse {
	c := models.IncidentDraftCompletionResponse{Filled: d.FilledFields, Required: d.RequiredFields, Missing: []string{}}
	if len(d.MissingFields) > 0 {
		_ = json.Unmarshal(d.MissingFields, &c.Missing)
	}
	return c
}

// draftExpiry returns the expiry time and, inside the warning window, the days left.
// Both are nil when expiry is off.
func draftExpiry(updatedAt time.Time, s models.IncidentDraftSettings) (*time.Time, *int) {
	if s.TTLDays <= 0 {
		return nil, nil
	}
	expiresAt := updatedAt.Add(time.Duration(s.TTLDays) * 24 * time.Hour)
	days := int(math.Ceil(time.Until(expiresAt).Hours() / 24))
	if days < 0 {
		days = 0
	}
	if days > s.ExpiryWarnDays {
		return &expiresAt, nil
	}
	return &expiresAt, &days
}

// parseDraftSearch keeps the text and, for phone-like input, its digits without prefix.
func parseDraftSearch(raw string) repository.IncidentDraftSearch {
	text := strings.TrimSpace(raw)
	out := repository.IncidentDraftSearch{Text: text}
	if text == "" {
		return out
	}
	digits := strings.Builder{}
	for _, r := range text {
		switch {
		case unicode.IsDigit(r):
			digits.WriteRune(r)
		case r == '+' || r == ' ' || r == '-' || r == '(' || r == ')':
		default:
			return out // not a phone number
		}
	}
	d := digits.String()
	d = strings.TrimPrefix(d, "00")
	if cc := pkgutils.SystemCountryCode(); cc != "" {
		d = strings.TrimPrefix(d, strings.TrimPrefix(cc, "+"))
	}
	d = strings.TrimLeft(d, "0")
	if len(d) >= 3 {
		out.PhoneDigits = d
	}
	return out
}

// draftPrefilledFields are set by the form itself, so they don't make a draft non-empty.
var draftPrefilledFields = map[string]bool{
	"Source": true, "RecordType": true, "WorkflowID": true, "DepartmentID": true,
	"DraftID": true, "DraftNumber": true, "LinkedIncidentID": true, "ReporterGender": true,
}

// IsDraftDataEmpty reports whether the user has entered nothing at all.
func IsDraftDataEmpty(req *models.IncidentCreateRequest) bool {
	v := reflect.ValueOf(req).Elem()
	t := v.Type()
	for i := 0; i < v.NumField(); i++ {
		if draftPrefilledFields[t.Field(i).Name] {
			continue
		}
		f := v.Field(i)
		switch f.Kind() {
		case reflect.String:
			if strings.TrimSpace(f.String()) != "" {
				return false
			}
		case reflect.Ptr:
			if f.IsNil() {
				continue
			}
			if e := f.Elem(); e.Kind() == reflect.String && strings.TrimSpace(e.String()) == "" {
				continue
			}
			return false
		case reflect.Slice, reflect.Map:
			if f.Len() == 0 {
				continue
			}
			// json.RawMessage: "null", "{}" and "[]" carry nothing.
			if f.Type().Elem().Kind() == reflect.Uint8 {
				switch strings.TrimSpace(string(f.Bytes())) {
				case "null", "{}", "[]", `""`:
					continue
				}
			}
			return false
		default:
			if !f.IsZero() {
				return false
			}
		}
	}
	return true
}
