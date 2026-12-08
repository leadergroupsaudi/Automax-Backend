package handlers

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/automax/backend/internal/middleware"
	"github.com/automax/backend/internal/models"
	"github.com/automax/backend/internal/storage"
	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"
)

// ── fakes ───────────────────────────────────────────────────────────────────

// eoFakeFileRepo is eo_record_files in memory.
type eoFakeFileRepo struct {
	mu      sync.Mutex
	rows    []models.EORecordFile
	users   map[uuid.UUID]*models.User
	created []models.EORecordFile
	err     error
}

func (f *eoFakeFileRepo) Create(_ context.Context, row *models.EORecordFile) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.err != nil {
		return f.err
	}
	f.created = append(f.created, *row)
	f.rows = append(f.rows, *row)
	return nil
}

func (f *eoFakeFileRepo) ListByRecord(_ context.Context, recordID uuid.UUID, ids []string) ([]models.EORecordFile, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	want := map[string]bool{}
	for _, id := range ids {
		want[id] = true
	}
	var out []models.EORecordFile
	for _, r := range f.rows {
		if r.RecordID == recordID && want[r.DocumentaFileID] {
			if r.UploadedByID != nil {
				r.UploadedBy = f.users[*r.UploadedByID]
			}
			out = append(out, r)
		}
	}
	return out, nil
}

func (f *eoFakeFileRepo) Get(_ context.Context, recordID uuid.UUID, fileID string) (*models.EORecordFile, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for i := range f.rows {
		if f.rows[i].RecordID == recordID && f.rows[i].DocumentaFileID == fileID {
			r := f.rows[i]
			return &r, nil
		}
	}
	return nil, nil
}

// eoListTypeRepo adds Ancestors to the shared type fake, which the effective
// field resolution walks.
type eoListTypeRepo struct {
	*eoFakeTypeRepo
	ancestors []models.EORecordType
}

func (f *eoListTypeRepo) Ancestors(_ context.Context, _ *models.EORecordType) ([]models.EORecordType, error) {
	return f.ancestors, nil
}

// eoListDocumenta answers GetFileInfo per id and counts the calls.
type eoListDocumenta struct {
	storage.DocumentaClient
	mu    sync.Mutex
	infos map[string]*storage.DmsFile
	errs  map[string]error
	asked []string
}

func (f *eoListDocumenta) GetFileInfo(_ context.Context, fileID string) (*storage.DmsFile, error) {
	f.mu.Lock()
	f.asked = append(f.asked, fileID)
	f.mu.Unlock()
	if err := f.errs[fileID]; err != nil {
		return nil, err
	}
	return f.infos[fileID], nil
}

// ── harness ─────────────────────────────────────────────────────────────────

// eoListFixture is an Incoming Correspondence record whose type inherits
// `attachments` (multi_file) from a parent type and declares `evidence`
// (file) itself, plus a text field that happens to hold a uuid.
type eoListFixture struct {
	rec   *models.EORecord
	types *eoListTypeRepo
	files *eoFakeFileRepo
	doc   *eoListDocumenta
	repo  *eoFakeRecordRepo
}

func newEOListFixture(t *testing.T, values map[string]any) *eoListFixture {
	t.Helper()
	rec := eoRecordHolding(t, values)
	parentID := uuid.New()
	parent := models.EORecordType{ID: parentID, Key: "eo_base"}
	child := &models.EORecordType{ID: rec.RecordTypeID, Key: "eo_incoming_correspondence", ParentTypeID: &parentID}
	types := &eoListTypeRepo{
		eoFakeTypeRepo: &eoFakeTypeRepo{
			byID: child,
			fieldDefs: []models.EOFieldDef{
				{RecordTypeID: parentID, Key: "subject_ar", Kind: "text", SortOrder: 1},
				{RecordTypeID: parentID, Key: "attachments", Kind: models.EOKindMultiFile, SortOrder: 2},
				{RecordTypeID: rec.RecordTypeID, Key: "notes", Kind: "text", SortOrder: 1},
				{RecordTypeID: rec.RecordTypeID, Key: "evidence", Kind: models.EOKindFile, SortOrder: 2},
			},
		},
		ancestors: []models.EORecordType{parent},
	}
	return &eoListFixture{
		rec:   rec,
		types: types,
		files: &eoFakeFileRepo{users: map[uuid.UUID]*models.User{}},
		doc:   &eoListDocumenta{infos: map[string]*storage.DmsFile{}, errs: map[string]error{}},
		repo: &eoFakeRecordRepo{
			byID:       map[uuid.UUID]*models.EORecord{rec.ID: rec},
			visibleIDs: map[uuid.UUID]bool{rec.ID: true},
		},
	}
}

func (f *eoListFixture) handler() *EOFileHandler {
	return NewEOFileHandler(f.repo, f.doc).WithFileRegister(f.types, f.files)
}

// addRow records an upload of fileID on the fixture's record by uploader.
func (f *eoListFixture) addRow(fileID, name, mime string, size int64, uploader *models.User) {
	row := models.EORecordFile{
		ID: uuid.New(), RecordID: f.rec.ID, DocumentaFileID: fileID,
		FileName: name, MimeType: mime, FileSize: size,
		CreatedAt: time.Date(2026, 12, 7, 10, 15, 0, 0, time.UTC),
	}
	if uploader != nil {
		row.UploadedByID = &uploader.ID
		f.files.users[uploader.ID] = uploader
	}
	f.files.rows = append(f.files.rows, row)
}

type eoListResponse struct {
	Success bool             `json:"success"`
	Data    []map[string]any `json:"data"`
}

func eoGetFileList(t *testing.T, app *fiber.App, recID uuid.UUID) (int, eoListResponse, string) {
	t.Helper()
	resp, err := app.Test(httptest.NewRequest("GET", "/eo-records/"+recID.String()+"/files", nil))
	if err != nil {
		t.Fatalf("app.Test: %v", err)
	}
	raw, _ := io.ReadAll(resp.Body)
	var out eoListResponse
	if resp.StatusCode == fiber.StatusOK {
		if err := json.Unmarshal(raw, &out); err != nil {
			t.Fatalf("decode %q: %v", raw, err)
		}
	}
	return resp.StatusCode, out, string(raw)
}

func eoListUploader() *models.User {
	return &models.User{
		ID: uuid.New(), FirstName: "Sara", LastName: "Al-Harbi", Username: "sara.h",
		Roles:       []models.Role{{ID: uuid.New(), Name: "Registry Clerk", NameAr: "كاتب السجل"}},
		Departments: []models.Department{{ID: uuid.New(), Name: "Executive Office", NameAr: "المكتب التنفيذي"}},
	}
}

// ── tests ───────────────────────────────────────────────────────────────────

// Only ids the record's file fields hold are listed — inherited fields
// included — in field order and then id order. A uuid in a text field is not
// a file. Rows supply the metadata, so Documenta is not asked at all.
func TestEOFileListListsOnlyIdsReferencedByFields(t *testing.T) {
	a, b, c, inText := uuid.New().String(), uuid.New().String(), uuid.New().String(), uuid.New().String()
	f := newEOListFixture(t, map[string]any{
		"attachments": []any{a, b},
		"evidence":    c,
		"notes":       inText,
	})
	uploader := eoListUploader()
	// Rows inserted in a different order from the fields, to prove the
	// order comes from the fields.
	f.addRow(c, "evidence.png", "image/png", 300, uploader)
	f.addRow(b, "Puppy.jpeg", "application/octet-stream", 40960, uploader)
	f.addRow(a, "letter.pdf", "application/pdf", 1200, uploader)

	status, body, raw := eoGetFileList(t, eoUploadApp(f.handler(), eoTestUser()), f.rec.ID)
	if status != fiber.StatusOK || !body.Success {
		t.Fatalf("status = %d: %s", status, raw)
	}
	if len(body.Data) != 3 {
		t.Fatalf("listed %d files, want 3: %s", len(body.Data), raw)
	}
	want := []struct{ id, field, name, mime string }{
		{a, "attachments", "letter.pdf", "application/pdf"},
		{b, "attachments", "Puppy.jpeg", "image/jpeg"}, // octet-stream derived from the extension
		{c, "evidence", "evidence.png", "image/png"},
	}
	for i, w := range want {
		got := body.Data[i]
		if got["id"] != w.id || got["field_key"] != w.field || got["file_name"] != w.name || got["mime_type"] != w.mime {
			t.Errorf("entry %d = %v, want id=%s field=%s name=%s mime=%s", i, got, w.id, w.field, w.name, w.mime)
		}
		if got["unavailable"] != false {
			t.Errorf("entry %d unavailable = %v, want false", i, got["unavailable"])
		}
		if got["created_at"] != "2026-12-07T10:15:00Z" {
			t.Errorf("entry %d created_at = %v", i, got["created_at"])
		}
	}
	if body.Data[1]["file_size"] != float64(40960) {
		t.Errorf("file_size = %v, want 40960", body.Data[1]["file_size"])
	}

	up, ok := body.Data[0]["uploaded_by"].(map[string]any)
	if !ok {
		t.Fatalf("uploaded_by = %v, want the uploader", body.Data[0]["uploaded_by"])
	}
	if up["id"] != uploader.ID.String() || up["first_name"] != "Sara" || up["last_name"] != "Al-Harbi" || up["username"] != "sara.h" {
		t.Errorf("uploaded_by = %v", up)
	}
	roles, _ := up["roles"].([]any)
	depts, _ := up["departments"].([]any)
	if len(roles) != 1 || roles[0].(map[string]any)["name_ar"] != "كاتب السجل" {
		t.Errorf("roles = %v", up["roles"])
	}
	if len(depts) != 1 || depts[0].(map[string]any)["name"] != "Executive Office" {
		t.Errorf("departments = %v", up["departments"])
	}
	if len(f.doc.asked) != 0 {
		t.Errorf("Documenta was asked about %v; every file had an upload row", f.doc.asked)
	}
}

// A file removed from its field is not listed, even though its upload row is
// still there, and Documenta is not asked about it.
func TestEOFileListOmitsRemovedFiles(t *testing.T) {
	kept, removed := uuid.New().String(), uuid.New().String()
	f := newEOListFixture(t, map[string]any{"attachments": []any{kept}})
	f.addRow(kept, "kept.pdf", "application/pdf", 10, eoListUploader())
	f.addRow(removed, "removed.pdf", "application/pdf", 10, eoListUploader())

	status, body, raw := eoGetFileList(t, eoUploadApp(f.handler(), eoTestUser()), f.rec.ID)
	if status != fiber.StatusOK {
		t.Fatalf("status = %d: %s", status, raw)
	}
	if len(body.Data) != 1 || body.Data[0]["id"] != kept {
		t.Fatalf("data = %v, want only %s", body.Data, kept)
	}
	if strings.Contains(raw, removed) || strings.Contains(raw, "removed.pdf") {
		t.Errorf("the removed file leaked into the list: %s", raw)
	}
	if len(f.doc.asked) != 0 {
		t.Errorf("Documenta was asked about %v", f.doc.asked)
	}
}

// A file uploaded before upload rows existed is described by Documenta and
// has no known uploader.
func TestEOFileListLegacyIdHasNullUploader(t *testing.T) {
	legacy := uuid.New().String()
	f := newEOListFixture(t, map[string]any{"evidence": legacy})
	f.doc.infos[legacy] = &storage.DmsFile{
		UUID: legacy, Name: "scan.PDF", MimeType: "application/octet-stream", Size: 2048,
		ParentUUID: f.rec.DocumentaFolderID, CreatedAt: "2026-11-30T08:00:00Z",
	}

	status, body, raw := eoGetFileList(t, eoUploadApp(f.handler(), eoTestUser()), f.rec.ID)
	if status != fiber.StatusOK || len(body.Data) != 1 {
		t.Fatalf("status = %d: %s", status, raw)
	}
	got := body.Data[0]
	if v, present := got["uploaded_by"]; !present || v != nil {
		t.Errorf("uploaded_by = %v (present=%v), want an explicit null", v, present)
	}
	if got["file_name"] != "scan.PDF" || got["mime_type"] != "application/pdf" || got["file_size"] != float64(2048) {
		t.Errorf("entry = %v", got)
	}
	if got["created_at"] != "2026-11-30T08:00:00Z" || got["unavailable"] != false {
		t.Errorf("entry = %v", got)
	}
}

// A Documenta failure on one legacy file marks that entry unavailable and
// leaves the rest of the list intact.
func TestEOFileListDocumentaFailureMarksOneEntryUnavailable(t *testing.T) {
	good, bad, recorded := uuid.New().String(), uuid.New().String(), uuid.New().String()
	f := newEOListFixture(t, map[string]any{"attachments": []any{good, bad, recorded}})
	f.addRow(recorded, "minute.docx", "", 77, eoListUploader())
	f.doc.infos[good] = &storage.DmsFile{UUID: good, Name: "ok.png", MimeType: "image/png", Size: 5, ParentUUID: f.rec.DocumentaFolderID}
	f.doc.errs[bad] = errors.New("documenta: 502 bad gateway")

	status, body, raw := eoGetFileList(t, eoUploadApp(f.handler(), eoTestUser()), f.rec.ID)
	if status != fiber.StatusOK || len(body.Data) != 3 {
		t.Fatalf("status = %d, want 200 with 3 entries: %s", status, raw)
	}
	if body.Data[0]["unavailable"] != false || body.Data[0]["file_name"] != "ok.png" {
		t.Errorf("good entry = %v", body.Data[0])
	}
	if body.Data[1]["id"] != bad || body.Data[1]["field_key"] != "attachments" || body.Data[1]["unavailable"] != true {
		t.Errorf("failed entry = %v, want id, field_key and unavailable=true", body.Data[1])
	}
	if body.Data[2]["unavailable"] != false || body.Data[2]["mime_type"] != "application/vnd.openxmlformats-officedocument.wordprocessingml.document" {
		t.Errorf("recorded entry = %v", body.Data[2])
	}
}

// A legacy id Documenta files under another folder is listed as unavailable
// with none of its metadata: the register can be made to hold a foreign id.
func TestEOFileListHidesMetadataOfAFileFiledElsewhere(t *testing.T) {
	foreign := uuid.New().String()
	f := newEOListFixture(t, map[string]any{"attachments": []any{foreign}})
	f.doc.infos[foreign] = &storage.DmsFile{UUID: foreign, Name: "someone-elses.pdf", Size: 9, ParentUUID: uuid.New().String()}

	status, body, raw := eoGetFileList(t, eoUploadApp(f.handler(), eoTestUser()), f.rec.ID)
	if status != fiber.StatusOK || len(body.Data) != 1 {
		t.Fatalf("status = %d: %s", status, raw)
	}
	if body.Data[0]["unavailable"] != true || strings.Contains(raw, "someone-elses") {
		t.Errorf("a foreign file's metadata was disclosed: %s", raw)
	}
}

// The list is gated like a download: eo:<type_key>:view on the real gate.
func TestEOFileListRefusedWithoutTypeViewPermission(t *testing.T) {
	const typeKey = "eo_incoming_correspondence"
	withCodes := func(codes ...string) *models.User {
		perms := make([]models.Permission, 0, len(codes))
		for _, code := range codes {
			perms = append(perms, models.Permission{Code: code, IsActive: true})
		}
		return &models.User{ID: uuid.New(), Email: "clerk@eo.gov", Roles: []models.Role{{Permissions: perms}}}
	}
	run := func(user *models.User) (int, *eoListFixture, string) {
		fileID := uuid.New().String()
		f := newEOListFixture(t, map[string]any{"attachments": []any{fileID}})
		f.addRow(fileID, "x.pdf", "application/pdf", 1, nil)
		gate := middleware.NewEOTypePermission(f.repo, f.types)
		app := fiber.New()
		app.Use(eoTestActor(user))
		f.handler().RegisterRoutes(app.Group("/eo-records"), eoNoPerm, gate.RequireEOTypePermission)
		status, _, raw := eoGetFileList(t, app, f.rec.ID)
		return status, f, raw
	}

	status, f, raw := run(withCodes(
		models.EOTypePermissionCode(typeKey, models.EOTypePermissionUpdate),
		models.EOTypePermissionCode("eo_directive", models.EOTypePermissionView),
	))
	if status != fiber.StatusForbidden {
		t.Fatalf("status = %d, want 403: %s", status, raw)
	}
	if len(f.doc.asked) != 0 {
		t.Errorf("Documenta was asked for a refused caller")
	}

	if status, _, raw := run(withCodes(models.EOTypePermissionCode(typeKey, models.EOTypePermissionView))); status != fiber.StatusOK {
		t.Fatalf("status = %d, want 200 with the view code: %s", status, raw)
	}
}

// The list route carries eo:view and the per-type view action, in that order.
func TestEOFileListRouteCarriesTheViewGates(t *testing.T) {
	f := newEOListFixture(t, map[string]any{})
	gates := &eoGateRecorder{}
	app := fiber.New()
	app.Use(eoTestActor(eoTestUser()))
	f.handler().RegisterRoutes(app.Group("/eo-records"), gates.perm, gates.typePerm)
	if _, err := app.Test(httptest.NewRequest("GET", "/eo-records/"+f.rec.ID.String()+"/files", nil)); err != nil {
		t.Fatalf("app.Test: %v", err)
	}
	if len(gates.module) != 1 || gates.module[0] != "eo:view" || gates.action != models.EOTypePermissionView {
		t.Errorf("gates = module %v, action %q; want [eo:view] and %q", gates.module, gates.action, models.EOTypePermissionView)
	}
}

// A record that is not visible to the caller answers 404, as on GET /:id.
func TestEOFileListHonoursRowLevelVisibility(t *testing.T) {
	f := newEOListFixture(t, map[string]any{"attachments": []any{uuid.New().String()}})
	f.repo.visibleIDs = map[uuid.UUID]bool{}
	status, _, raw := eoGetFileList(t, eoUploadApp(f.handler(), &models.User{ID: uuid.New(), Email: "outsider@eo.gov"}), f.rec.ID)
	if status != fiber.StatusNotFound {
		t.Fatalf("status = %d, want 404: %s", status, raw)
	}
}

// An upload records who uploaded the file, with the name, type and size it
// answers with.
func TestEOFileUploadRecordsTheUploader(t *testing.T) {
	rec := eoUploadRecord()
	fileID := uuid.New().String()
	doc := &eoFakeDocumenta{uploadID: fileID}
	repo := &eoFakeRecordRepo{byID: map[uuid.UUID]*models.EORecord{rec.ID: rec}}
	files := &eoFakeFileRepo{}
	user := eoTestUser()

	app := eoUploadApp(NewEOFileHandler(repo, doc).WithFileRegister(nil, files), user)
	resp, err := app.Test(eoUploadRequest(t, "/eo-records/"+rec.ID.String()+"/files", "file", "Puppy.jpeg", []byte("JPEGBYTES")))
	if err != nil {
		t.Fatalf("app.Test: %v", err)
	}
	raw, _ := eoUploadBody(t, resp)
	if resp.StatusCode != fiber.StatusCreated {
		t.Fatalf("status = %d: %s", resp.StatusCode, raw)
	}
	if len(files.created) != 1 {
		t.Fatalf("wrote %d eo_record_files rows, want 1", len(files.created))
	}
	row := files.created[0]
	if row.RecordID != rec.ID || row.DocumentaFileID != fileID || row.FileName != "Puppy.jpeg" || row.FileSize != 9 {
		t.Errorf("row = %+v", row)
	}
	if row.UploadedByID == nil || *row.UploadedByID != user.ID {
		t.Errorf("uploaded_by_id = %v, want %s", row.UploadedByID, user.ID)
	}
}

// A failed metadata insert is logged and the upload still succeeds: the file
// is already in Documenta.
func TestEOFileUploadSurvivesAMetadataInsertFailure(t *testing.T) {
	rec := eoUploadRecord()
	fileID := uuid.New().String()
	repo := &eoFakeRecordRepo{byID: map[uuid.UUID]*models.EORecord{rec.ID: rec}}
	files := &eoFakeFileRepo{err: errors.New("db down")}

	app := eoUploadApp(NewEOFileHandler(repo, &eoFakeDocumenta{uploadID: fileID}).WithFileRegister(nil, files), eoTestUser())
	resp, err := app.Test(eoUploadRequest(t, "/eo-records/"+rec.ID.String()+"/files", "file", "a.pdf", []byte("x")))
	if err != nil {
		t.Fatalf("app.Test: %v", err)
	}
	raw, env := eoUploadBody(t, resp)
	if resp.StatusCode != fiber.StatusCreated {
		t.Fatalf("status = %d, want 201: %s", resp.StatusCode, raw)
	}
	if data, _ := env["data"].(map[string]any); data["documenta_file_id"] != fileID {
		t.Errorf("data = %v", env["data"])
	}
}

// ── Content-Type when serving ───────────────────────────────────────────────

// When Documenta declares octet-stream, the stored type is used, else the
// extension's; nosniff stays.
func TestEOFileServeCorrectsAGenericContentType(t *testing.T) {
	fromRow, fromExt := uuid.New().String(), uuid.New().String()
	rec := eoRecordHolding(t, map[string]any{"attachments": []any{fromRow, fromExt}})
	repo := &eoFakeRecordRepo{byID: map[uuid.UUID]*models.EORecord{rec.ID: rec}}
	files := &eoFakeFileRepo{rows: []models.EORecordFile{{RecordID: rec.ID, DocumentaFileID: fromRow, MimeType: "image/png"}}}

	for _, tc := range []struct{ id, name, want string }{
		{fromRow, "photo", "image/png"},
		{fromExt, "report.pdf", "application/pdf"},
	} {
		doc := eoReadFake(rec, "BYTES", &storage.DmsFile{UUID: tc.id, Name: tc.name, MimeType: "application/octet-stream"})
		app := eoUploadApp(NewEOFileHandler(repo, doc).WithFileRegister(nil, files), eoTestUser())
		for routeName, path := range eoReadPaths(rec.ID.String(), tc.id) {
			resp, err := app.Test(httptest.NewRequest("GET", path, nil))
			if err != nil {
				t.Fatalf("app.Test: %v", err)
			}
			if resp.StatusCode != fiber.StatusOK {
				t.Fatalf("%s %s: status = %d", routeName, tc.name, resp.StatusCode)
			}
			if got := resp.Header.Get("Content-Type"); got != tc.want {
				t.Errorf("%s %s: Content-Type = %q, want %q", routeName, tc.name, got, tc.want)
			}
			if resp.Header.Get("X-Content-Type-Options") != "nosniff" {
				t.Errorf("%s %s: nosniff missing", routeName, tc.name)
			}
		}
	}
}

// SVG and HTML are never served inline, whether Documenta declares the type or
// the extension implies it. The preview keeps its CSP.
func TestEOFilePreviewNeverServesActiveContentInline(t *testing.T) {
	for _, tc := range []struct{ name, mime string }{
		{"logo.svg", "application/octet-stream"},
		{"logo.svg", "image/svg+xml"},
		{"page.html", ""},
		{"page.bin", "text/html; charset=utf-8"},
	} {
		fileID := uuid.New().String()
		rec := eoRecordHolding(t, map[string]any{"attachments": []any{fileID}})
		repo := &eoFakeRecordRepo{byID: map[uuid.UUID]*models.EORecord{rec.ID: rec}}
		doc := eoReadFake(rec, "<svg/>", &storage.DmsFile{UUID: fileID, Name: tc.name, MimeType: tc.mime})
		app := eoUploadApp(NewEOFileHandler(repo, doc), eoTestUser())
		resp, err := app.Test(httptest.NewRequest("GET", eoReadPaths(rec.ID.String(), fileID)["preview"], nil))
		if err != nil {
			t.Fatalf("app.Test: %v", err)
		}
		if cd := resp.Header.Get("Content-Disposition"); !strings.HasPrefix(cd, "attachment") {
			t.Errorf("%s (%s): Content-Disposition = %q, want attachment", tc.name, tc.mime, cd)
		}
		if ct := resp.Header.Get("Content-Type"); strings.Contains(ct, "html") || strings.Contains(ct, "svg") {
			t.Errorf("%s (%s): Content-Type = %q", tc.name, tc.mime, ct)
		}
		if resp.Header.Get("Content-Security-Policy") == "" || resp.Header.Get("X-Content-Type-Options") != "nosniff" {
			t.Errorf("%s: preview lost its CSP or nosniff", tc.name)
		}
	}
}
