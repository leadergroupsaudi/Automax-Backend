package handlers

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/automax/backend/internal/models"
	"github.com/automax/backend/internal/repository"
	"github.com/automax/backend/internal/services"
	"github.com/automax/backend/pkg/constants"
	"github.com/automax/backend/pkg/validation"
	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"
)

// ── fakes ───────────────────────────────────────────────────────────────────
//
// Every fake EMBEDS the interface and overrides only the methods the test
// under it calls. A hand-written method set would quietly become more capable
// than the real repository, which is how a guard in this plan became dead code.

type eoFakeRecordService struct {
	services.EORecordService
	created     *models.EORecord
	createErr   error
	updated     *models.EORecord
	updateErr   error
	createCalls int
	updateCalls int
}

func (f *eoFakeRecordService) Create(_ context.Context, _ *models.EORecordCreateRequest, _ *models.User) (*models.EORecord, error) {
	f.createCalls++
	return f.created, f.createErr
}

func (f *eoFakeRecordService) Update(_ context.Context, _ uuid.UUID, _ *models.EORecordUpdateRequest, _ *models.User) (*models.EORecord, error) {
	f.updateCalls++
	return f.updated, f.updateErr
}

type eoFakeRecordRepo struct {
	repository.EORecordRepository
	listFilter *models.EORecordFilter
	listOut    []models.EORecord
	listTotal  int64
	listErr    error
	anyByID    *models.EORecord
	byID       map[uuid.UUID]*models.EORecord
	// visibleRows is what the register returns for a scoped read. It stands
	// in for applyEORecordVisibility's WHERE clause and is NOT a second
	// implementation of it: the rule itself is the repository's and is
	// covered there (repository.TestEORecordListFilterByParentID).
	visibleRows  []models.EORecord
	visibleTotal int64
	// visibleIDs, when non-nil, is the set of ids a SINGLE-record visibility
	// probe (filter.RecordID) finds. It is strictly narrower than the real
	// WHERE clause, never wider.
	//
	// It models the BODY axis of §7.11 only, and it is keyed on the bare id,
	// which the schema does not guarantee to be unique — see visibleKeys for
	// the case where that matters.
	visibleIDs map[uuid.UUID]bool
	// visibleKeys, when non-nil, replaces visibleIDs for the single-record
	// probe and decides on the COMPOSITE key (id, record_type_id), which is
	// what eo_records is actually keyed by. It exists so a test can express
	// two records that share an id in two registers with DIFFERENT
	// visibility — legal, since the partition key must appear in the primary
	// key — which visibleIDs cannot represent at all.
	visibleKeys map[eoFakeRecordKey]bool
	// typeViewKeys, when non-nil, turns on the PER-TYPE axis of §7.11: it
	// maps a record type id to its key, and List then answers a probe only
	// if filter.PermissionCodes carries that type's eo:<key>:view. This is
	// the repository's own clause (applyEORecordVisibility narrows to the
	// types the codes grant view on) modelled just far enough to be driven
	// from a handler test; the clause itself is covered in the repository.
	typeViewKeys  map[uuid.UUID]string
	childrenCalls int
	linksFrom     []models.EORecordLink
	createdLinks  []*models.EORecordLink
	// totalByType, when non-nil, is how many records each record type holds.
	// List then answers only for the types the filter NAMES, which is what
	// makes "the ancestor has none of its own, its descendant has some" a
	// distinguishable case rather than one flat number.
	totalByType map[uuid.UUID]int64
}

func (f *eoFakeRecordRepo) List(_ context.Context, filter *models.EORecordFilter) ([]models.EORecord, int64, error) {
	copied := *filter
	f.listFilter = &copied
	if f.listErr != nil {
		return nil, 0, f.listErr
	}
	if f.totalByType != nil {
		var total int64
		for _, id := range filter.RecordTypeID {
			parsed, err := uuid.Parse(id)
			if err != nil {
				return nil, 0, err
			}
			total += f.totalByType[parsed]
		}
		return nil, total, nil
	}
	if (f.visibleIDs != nil || f.visibleKeys != nil) && filter.RecordID != nil {
		typeID, err := f.probeTypeID(filter)
		if err != nil {
			return nil, 0, err
		}
		// The per-type gate first: a caller holding no view code on this
		// register sees nothing of it, whatever the body rule would say.
		if !f.typeViewGranted(typeID, filter.PermissionCodes) {
			return nil, 0, nil
		}
		if f.probeVisible(eoFakeRecordKey{ID: *filter.RecordID, TypeID: typeID}) {
			return []models.EORecord{{ID: *filter.RecordID, RecordTypeID: typeID}}, 1, nil
		}
		return nil, 0, nil
	}
	if f.visibleRows != nil {
		return f.visibleRows, f.visibleTotal, nil
	}
	return f.listOut, f.listTotal, nil
}

// eoFakeRecordKey is the register's REAL key for a record: eo_records is
// partitioned by record_type_id, so the primary key is composite and an id
// alone identifies nothing.
type eoFakeRecordKey struct {
	ID     uuid.UUID
	TypeID uuid.UUID
}

// probeTypeID is the single type a visibility probe names. eoVisibleScoped
// always sets exactly one; anything else is the handler asking a question the
// repository was never asked, so the fake fails rather than guessing.
func (f *eoFakeRecordRepo) probeTypeID(filter *models.EORecordFilter) (uuid.UUID, error) {
	if len(filter.RecordTypeID) != 1 {
		return uuid.Nil, fmt.Errorf("visibility probe named %d record types, want exactly 1", len(filter.RecordTypeID))
	}
	return uuid.Parse(filter.RecordTypeID[0])
}

func (f *eoFakeRecordRepo) probeVisible(key eoFakeRecordKey) bool {
	if f.visibleKeys != nil {
		return f.visibleKeys[key]
	}
	return f.visibleIDs[key.ID]
}

func (f *eoFakeRecordRepo) typeViewGranted(typeID uuid.UUID, codes []string) bool {
	if f.typeViewKeys == nil {
		return true
	}
	want := models.EOTypePermissionCode(f.typeViewKeys[typeID], models.EOTypePermissionView)
	for _, code := range codes {
		if code == want {
			return true
		}
	}
	return false
}

func (f *eoFakeRecordRepo) GetAnyByID(_ context.Context, id uuid.UUID) (*models.EORecord, error) {
	if rec, ok := f.byID[id]; ok {
		return rec, nil
	}
	return f.anyByID, nil
}

func (f *eoFakeRecordRepo) LinksFrom(_ context.Context, _ uuid.UUID) ([]models.EORecordLink, error) {
	return f.linksFrom, nil
}

func (f *eoFakeRecordRepo) CreateLink(_ context.Context, link *models.EORecordLink) error {
	f.createdLinks = append(f.createdLinks, link)
	return nil
}

// Children is overridden only to prove nothing calls it any more: it takes no
// actor and applies no visibility, so the children endpoint must not use it.
func (f *eoFakeRecordRepo) Children(_ context.Context, _ uuid.UUID, _ *uuid.UUID) ([]models.EORecord, error) {
	f.childrenCalls++
	return nil, nil
}

type eoFakeTypeRepo struct {
	repository.EORecordTypeRepository
	byID             *models.EORecordType
	fieldDefs        []models.EOFieldDef
	all              []models.EORecordType
	linkTypes        []models.EOLinkType
	linkTypeByKey    *models.EOLinkType
	updateCalls      int
	deleteCalls      int
	createFieldCalls int
	deleteFieldCalls int
	// children is the inheritance tree, keyed by parent type id. The §7.14
	// guard rails are now asked about a type's whole SUBTREE, so a fake that
	// answered "no children" unconditionally would be MORE PERMISSIVE than
	// the repository — which is exactly the shape of dead guard this plan
	// keeps producing.
	children map[uuid.UUID][]models.EORecordType
}

func (f *eoFakeTypeRepo) GetLinkTypeByKey(_ context.Context, key string) (*models.EOLinkType, error) {
	if f.linkTypeByKey != nil && f.linkTypeByKey.Key == key {
		return f.linkTypeByKey, nil
	}
	return nil, nil
}

func (f *eoFakeTypeRepo) GetByID(_ context.Context, _ uuid.UUID) (*models.EORecordType, error) {
	return f.byID, nil
}

func (f *eoFakeTypeRepo) Ancestors(_ context.Context, _ *models.EORecordType) ([]models.EORecordType, error) {
	return nil, nil
}

func (f *eoFakeTypeRepo) GetByKey(_ context.Context, _ string) (*models.EORecordType, error) {
	return nil, nil
}

func (f *eoFakeTypeRepo) FieldDefs(_ context.Context, _ []uuid.UUID) ([]models.EOFieldDef, error) {
	return f.fieldDefs, nil
}

func (f *eoFakeTypeRepo) ChildTypes(_ context.Context, parentID uuid.UUID) ([]models.EORecordType, error) {
	return f.children[parentID], nil
}

// DescendantIDs walks the same tree the repository walks: rootID, then
// everything beneath it.
func (f *eoFakeTypeRepo) DescendantIDs(_ context.Context, rootID uuid.UUID) ([]uuid.UUID, error) {
	out := []uuid.UUID{rootID}
	for i := 0; i < len(out); i++ {
		for _, c := range f.children[out[i]] {
			out = append(out, c.ID)
		}
	}
	return out, nil
}

func (f *eoFakeTypeRepo) Delete(_ context.Context, _ uuid.UUID) error {
	f.deleteCalls++
	return nil
}

func (f *eoFakeTypeRepo) CreateFieldDef(_ context.Context, _ *models.EOFieldDef) error {
	f.createFieldCalls++
	return nil
}

func (f *eoFakeTypeRepo) DeleteFieldDef(_ context.Context, _ uuid.UUID) error {
	f.deleteFieldCalls++
	return nil
}

func (f *eoFakeTypeRepo) List(_ context.Context) ([]models.EORecordType, error) {
	return f.all, nil
}

func (f *eoFakeTypeRepo) ListLinkTypes(_ context.Context) ([]models.EOLinkType, error) {
	return f.linkTypes, nil
}

func (f *eoFakeTypeRepo) Update(_ context.Context, _ *models.EORecordType) error {
	f.updateCalls++
	return nil
}

// eoTestActor installs an authenticated user, the way the auth middleware does.
func eoTestActor(user *models.User) fiber.Handler {
	return func(c *fiber.Ctx) error {
		c.Locals(constants.ContextKeys.User, user)
		return c.Next()
	}
}

// eoNoPerm stands in for authMiddleware.RequirePermission in a test app: the
// route SET is what is under test, not the permission check.
func eoNoPerm(_ ...string) fiber.Handler {
	return func(c *fiber.Ctx) error { return c.Next() }
}

// eoNoTypePerm is the same stand-in for §7.11's per-type gate. Tests that are
// about the route SET or about a handler's body use it; the gate itself is
// tested in internal/middleware, and the routes that must CARRY it are pinned
// by TestEORecordRoutesCarryThePerTypeGate.
func eoNoTypePerm(_ string) fiber.Handler {
	return func(c *fiber.Ctx) error { return c.Next() }
}

func eoTestUser() *models.User {
	return &models.User{ID: uuid.New(), IsSuperAdmin: true}
}

// eoInitValidator installs the process-wide validator the list path runs the
// filter through. main.go calls it at startup; a test app does not.
func eoInitValidator(t *testing.T) {
	t.Helper()
	validation.InitValidatorRegistry()
}

// ── tests ───────────────────────────────────────────────────────────────────

func TestCreateEORecordReturns201WithEnvelope(t *testing.T) {
	rec := &models.EORecord{ID: uuid.New(), RecordTypeID: uuid.New(), Reference: "EO-DIR-2026-001"}
	svc := &eoFakeRecordService{created: rec}
	h := NewEORecordHandler(svc, nil, &eoFakeRecordRepo{}, &eoFakeTypeRepo{})

	app := fiber.New()
	app.Use(eoTestActor(eoTestUser()))
	app.Post("/eo-records", h.Create)

	body, _ := json.Marshal(models.EORecordCreateRequest{RecordTypeID: rec.RecordTypeID})
	req := httptest.NewRequest("POST", "/eo-records", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	resp, err := app.Test(req)
	if err != nil {
		t.Fatalf("app.Test: %v", err)
	}
	if resp.StatusCode != fiber.StatusCreated {
		t.Errorf("status = %d, want %d", resp.StatusCode, fiber.StatusCreated)
	}
	var out struct {
		Success bool `json:"success"`
		Data    struct {
			Reference string `json:"reference"`
		} `json:"data"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if !out.Success {
		t.Errorf("success = %v, want true", out.Success)
	}
	if out.Data.Reference != rec.Reference {
		t.Errorf("data.reference = %q, want %q", out.Data.Reference, rec.Reference)
	}
}

func TestCreateEORecordValidationErrorShape(t *testing.T) {
	svc := &eoFakeRecordService{createErr: &services.EOValidationError{
		Fields: map[string]string{"subject_ar": "is required"},
	}}
	h := NewEORecordHandler(svc, nil, &eoFakeRecordRepo{}, &eoFakeTypeRepo{})

	app := fiber.New()
	app.Use(eoTestActor(eoTestUser()))
	app.Post("/eo-records", h.Create)

	body, _ := json.Marshal(models.EORecordCreateRequest{RecordTypeID: uuid.New()})
	req := httptest.NewRequest("POST", "/eo-records", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	resp, err := app.Test(req)
	if err != nil {
		t.Fatalf("app.Test: %v", err)
	}
	if resp.StatusCode != fiber.StatusBadRequest {
		t.Errorf("status = %d, want %d", resp.StatusCode, fiber.StatusBadRequest)
	}
	var out struct {
		Success bool              `json:"success"`
		Error   string            `json:"error"`
		Errors  map[string]string `json:"errors"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if out.Success {
		t.Errorf("success = %v, want false", out.Success)
	}
	// BOTH KEYS. The map is what the form needs, and `error` is what any
	// client that is not that form shows the user: the EO client renders
	// `message || error` and had nothing to render, so a refusal naming the
	// exact field read as a generic failure.
	if !strings.Contains(out.Error, "subject_ar") {
		t.Errorf("error = %q, want a human-readable line naming subject_ar: a client that reads `message || error` shows a generic failure without it", out.Error)
	}
	if got := out.Errors["subject_ar"]; got != "is required" {
		t.Errorf("errors[subject_ar] = %q, want %q: the field map must NOT be removed, it is what a form needs", got, "is required")
	}
}

func TestListEORecordsClampsLimit(t *testing.T) {
	cases := []struct {
		name      string
		query     string
		wantLimit int
		wantPage  int
	}{
		{"limit=0 is clamped to the default", "?limit=0", 20, 1},
		{"no limit at all", "", 20, 1},
		{"page=0 is clamped to 1", "?page=0", 20, 1},

		{"a valid limit is kept", "?limit=5&page=3", 5, 3},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			eoInitValidator(t)
			repo := &eoFakeRecordRepo{listOut: []models.EORecord{}, listTotal: 0}
			h := NewEORecordHandler(&eoFakeRecordService{}, nil, repo, &eoFakeTypeRepo{})

			app := fiber.New()
			app.Use(eoTestActor(eoTestUser()))
			app.Get("/eo-records", h.List)

			resp, err := app.Test(httptest.NewRequest("GET", "/eo-records"+tc.query, nil))
			if err != nil {
				t.Fatalf("app.Test: %v", err)
			}
			if resp.StatusCode != fiber.StatusOK {
				t.Fatalf("status = %d, want 200", resp.StatusCode)
			}
			var out struct {
				Limit      int   `json:"limit"`
				Page       int   `json:"page"`
				TotalPages int   `json:"total_pages"`
				TotalItems int64 `json:"total_items"`
			}
			if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
				t.Fatalf("decode: %v", err)
			}
			if out.Limit != tc.wantLimit {
				t.Errorf("limit = %d, want %d", out.Limit, tc.wantLimit)
			}
			if out.Page != tc.wantPage {
				t.Errorf("page = %d, want %d", out.Page, tc.wantPage)
			}
			if repo.listFilter == nil {
				t.Fatal("repository List was never called")
			}
			if repo.listFilter.Limit < 1 {
				t.Errorf("filter.Limit = %d, want >= 1", repo.listFilter.Limit)
			}
		})
	}

	// Above the declared maximum is the caller's mistake, not something to
	// clamp silently: EORecordFilter declares max=100 and the field-error map
	// says which key was wrong. The register is never queried.
	t.Run("limit above the maximum is rejected before the register is read", func(t *testing.T) {
		eoInitValidator(t)
		repo := &eoFakeRecordRepo{}
		h := NewEORecordHandler(&eoFakeRecordService{}, nil, repo, &eoFakeTypeRepo{})

		app := fiber.New()
		app.Use(eoTestActor(eoTestUser()))
		app.Get("/eo-records", h.List)

		resp, err := app.Test(httptest.NewRequest("GET", "/eo-records?limit=5000", nil))
		if err != nil {
			t.Fatalf("app.Test: %v", err)
		}
		if resp.StatusCode != fiber.StatusBadRequest {
			t.Errorf("status = %d, want 400", resp.StatusCode)
		}
		if repo.listFilter != nil {
			t.Errorf("repository List was called with %+v, want no call", repo.listFilter)
		}
	})
}

func TestEORecordRoutesOrderStaticBeforeParam(t *testing.T) {
	eoInitValidator(t)
	repo := &eoFakeRecordRepo{listOut: []models.EORecord{}, listTotal: 0}
	h := NewEORecordHandler(&eoFakeRecordService{}, nil, repo, &eoFakeTypeRepo{})

	app := fiber.New()
	app.Use(eoTestActor(eoTestUser()))
	// The REAL route set, in the order main.go registers it.
	h.RegisterRoutes(app.Group("/eo-records"), eoNoPerm, eoNoTypePerm)

	resp, err := app.Test(httptest.NewRequest("GET", "/eo-records/my-assigned", nil))
	if err != nil {
		t.Fatalf("app.Test: %v", err)
	}
	// /:id would reject "my-assigned" as an id with 400; the literal route
	// answers with the paginated envelope.
	if resp.StatusCode != fiber.StatusOK {
		t.Fatalf("GET /eo-records/my-assigned status = %d, want 200: the /:id route matched first", resp.StatusCode)
	}
	var out map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if _, ok := out["total_items"]; !ok {
		t.Errorf("body = %v, want the paginated envelope from the my-assigned handler", out)
	}
	if repo.listFilter == nil {
		t.Fatal("the my-assigned handler never listed: the /:id route matched first")
	}
	if len(repo.listFilter.AssignedUser) != 1 {
		t.Errorf("filter.AssignedUser = %v, want the actor's id", repo.listFilter.AssignedUser)
	}
}

// The designer has the same hazard one level down: /eo-record-types/link-types
// is a literal that /:id would swallow, and the by-id handler would answer 400
// for an unparseable id rather than listing the link types.
func TestEORecordTypeRoutesOrderStaticBeforeParam(t *testing.T) {
	types := &eoFakeTypeRepo{}
	h := NewEORecordTypeHandler(types, &eoFakeRecordRepo{})

	app := fiber.New()
	app.Use(eoTestActor(eoTestUser()))
	h.RegisterRoutes(app.Group("/eo-record-types"), eoNoPerm)

	resp, err := app.Test(httptest.NewRequest("GET", "/eo-record-types/link-types", nil))
	if err != nil {
		t.Fatalf("app.Test: %v", err)
	}
	if resp.StatusCode != fiber.StatusOK {
		t.Fatalf("GET /eo-record-types/link-types status = %d, want 200: the /:id route matched first", resp.StatusCode)
	}
	var out struct {
		Success bool                `json:"success"`
		Data    []models.EOLinkType `json:"data"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if !out.Success {
		t.Errorf("success = %v, want true", out.Success)
	}
}

func TestUpdateEORecordTypeRejectsDestructiveEdit(t *testing.T) {
	typeID := uuid.New()
	before := &models.EORecordType{
		ID:               typeID,
		Key:              "eo_directive",
		Name:             "Directive",
		ReferencePrefix:  "EO-DIR",
		ReferencePattern: "EO-DIR-YYYY-NNN",
	}
	cases := []struct {
		name        string
		body        map[string]any
		hasRecords  int64
		wantStatus  int
		wantUpdates int
	}{
		{
			name: "changing the reference prefix while records exist",
			body: map[string]any{
				"key": "eo_directive", "name": "Directive",
				"reference_prefix": "EO-NEW", "reference_pattern": "EO-DIR-YYYY-NNN",
			},
			hasRecords: 1, wantStatus: fiber.StatusBadRequest, wantUpdates: 0,
		},
		{
			name: "changing the reference pattern while records exist",
			body: map[string]any{
				"key": "eo_directive", "name": "Directive",
				"reference_prefix": "EO-DIR", "reference_pattern": "EO-DIR-YYYY-NNNN",
			},
			hasRecords: 1, wantStatus: fiber.StatusBadRequest, wantUpdates: 0,
		},
		{
			name: "a non-destructive rename is accepted",
			body: map[string]any{
				"key": "eo_directive", "name": "Directive (revised)",
				"reference_prefix": "EO-DIR", "reference_pattern": "EO-DIR-YYYY-NNN",
			},
			hasRecords: 1, wantStatus: fiber.StatusOK, wantUpdates: 1,
		},
		{
			name: "the same prefix change with no records is allowed",
			body: map[string]any{
				"key": "eo_directive", "name": "Directive",
				"reference_prefix": "EO-NEW", "reference_pattern": "EO-DIR-YYYY-NNN",
			},
			hasRecords: 0, wantStatus: fiber.StatusOK, wantUpdates: 1,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			copied := *before
			types := &eoFakeTypeRepo{byID: &copied, all: []models.EORecordType{*before}}
			records := &eoFakeRecordRepo{listTotal: tc.hasRecords}
			h := NewEORecordTypeHandler(types, records)

			app := fiber.New()
			app.Use(eoTestActor(eoTestUser()))
			app.Put("/eo-record-types/:id", h.Update)

			raw, _ := json.Marshal(tc.body)
			req := httptest.NewRequest("PUT", "/eo-record-types/"+typeID.String(), bytes.NewReader(raw))
			req.Header.Set("Content-Type", "application/json")
			resp, err := app.Test(req)
			if err != nil {
				t.Fatalf("app.Test: %v", err)
			}
			if resp.StatusCode != tc.wantStatus {
				t.Errorf("status = %d, want %d", resp.StatusCode, tc.wantStatus)
			}
			if types.updateCalls != tc.wantUpdates {
				t.Errorf("repository Update calls = %d, want %d", types.updateCalls, tc.wantUpdates)
			}
		})
	}
}

// TestEOWiringUsesSLAConstructors reads cmd/server/main.go as TEXT. It is
// deliberately crude: no unit test in this package notices when main.go is
// rewired to a constructor that compiles, runs and silently does nothing —
// NewEORecordService and NewEOTransitionService both delegate with a nil
// policy repository, so the SLA clocks never start and nothing fails.
func TestEOWiringUsesSLAConstructors(t *testing.T) {
	const mainPath = "../../cmd/server/main.go"
	raw, err := os.ReadFile(mainPath)
	if err != nil {
		t.Fatalf("read %s: %v", mainPath, err)
	}
	src := string(raw)

	for _, want := range []string{
		"services.RegisterEOCapabilities()",
		"repository.NewEOEscalationEventRepository(",
		// Task C1's third Documenta client: its own config block, default off.
		// The FULL call, including the nil Redis client: the HTTP client's
		// Redis token and folder-cache keys carry no client identity, so
		// passing redisClient here would serve EO another client's token.
		"storage.NewHTTPDocumentaClient(cfg.EODocumenta, nil)",
		"cfg.EODocumenta.Enabled",
		// Task C2 consumes that client: without this option the record
		// service is built exactly as before and every EO record is created
		// folderless, which nothing else in the suite would notice. The
		// workspace name is part of the pin because the client constructor
		// ignores cfg.WorkspaceName — the per-call argument is the only way
		// EO_DOCUMENTA_WORKSPACE_NAME reaches Documenta.
		//
		// It is built INSIDE the cfg.EODocumenta.Enabled branch, and the stub
		// client is not used for EO at all: the stub invents
		// "stub-folder-<uuid>", and persisting that would file every record of
		// a disabled deployment — the default — under an id that resolves to
		// nothing, and hide it from the only query that finds these records at
		// all: documenta_folder_id = ''. There is no EO backfill in this
		// repository; that query and services.eoFolderFailureNote are the two
		// handles a manual repair has.
		// (the call itself is pinned whitespace-insensitively below, so a
		// reformat of this statement does not fail the test)
		"var eoFolderOption services.EORecordOption",
		// The boot guard, BOTH HALVES. Pinning only the check lets the
		// log.Fatalf be downgraded to a log.Printf with the suite still
		// green, and the deployment would then boot with a dead Documenta
		// URL — exactly what the guard exists to prevent. A folder failure
		// does not block a record, so nothing else would say so except the
		// history of every record.
		"services.EOCheckDocumentaBaseURL(cfg.EODocumenta.BaseURL)",
		`log.Fatalf("EO_DOCUMENTA_ENABLED=true but %v`,
		"services.NewEORecordServiceWithSLA(",
		"services.NewEOActionExecutor(",
		"services.NewEOTransitionServiceWithSLA(",
		// Task A5's `close_parent` action — the client's "a Decision Record
		// closes its study", "an Outgoing Reply closes its letter" — runs a
		// transition on the PARENT through the transition service, which
		// already holds the executor. The cycle is closed by this setter, and
		// without the call the action fails on every record. Nothing else in
		// the suite reads main.go, so this line is the only thing that would
		// notice it going missing.
		"eoActionExecutor.SetTransitions(eoTransitionService)",
		"services.NewEOEscalationHandler(",
		"services.NewEOTimerRouter(",
		// The router's map must be KEYED on the exported constant the
		// scheduler stamps onto the timer and the handler checks on receipt.
		// A string literal here would route nothing and every SLA timer would
		// take the retry-then-fail path.
		"services.EOEscalationCapabilityKey:",
		"services.NewEOTimerMonitor(",
		"eoTimerMonitor.Start(",
		// Constructing the handlers proves nothing if nothing mounts them.
		// Without these two lines the routes do not exist, and the only thing
		// that would notice is Go's unused-variable error.
		"eoRecordHandler.RegisterRoutes(",
		"eoRecordTypeHandler.RegisterRoutes(",
	} {
		if !strings.Contains(src, want) {
			t.Errorf("cmd/server/main.go does not contain %q: the EO engine is constructed but unreachable", want)
		}
	}

	for _, banned := range []string{
		"services.NewEORecordService(",
		"services.NewEOTransitionService(",
	} {
		if strings.Contains(src, banned) {
			t.Errorf("cmd/server/main.go contains %q: that constructor passes a nil policy repository, so SLA clocks never start", banned)
		}
	}

	// Whitespace-insensitive pins, for statements that gofmt wraps. Matching
	// the wrapped form pins the INDENTATION as much as the code: a correct
	// one-line rewrite would fail, and the thing actually under test — which
	// call is made with which argument — would be no better guarded. ALL
	// whitespace is removed rather than collapsed to single spaces, because
	// collapsing still encodes where the line breaks fall.
	flat := strings.Join(strings.Fields(src), "")
	for _, want := range []string{
		// Task C2: the record service is given its folders, and they are
		// built from the EO block's own HTTP client. The workspace name is
		// part of the pin because the client constructor ignores
		// cfg.WorkspaceName — the per-call argument is the only way
		// EO_DOCUMENTA_WORKSPACE_NAME reaches Documenta.
		// The client itself is pinned above ("storage.NewHTTPDocumentaClient(cfg.EODocumenta, nil)");
		// here it is pinned that the folder option is built FROM IT. Task B1
		// gave the same handle to the upload route, so the expression holds
		// the variable rather than the constructor call — one client, one
		// token, one workspace for both filing a folder and filling it.
		// handlers.TestEOFileRoutesAreWiredInMain pins the assignment and
		// that the disabled branch leaves it nil.
		"services.EOWithDocumentaFolders(eoDocumentaClient,cfg.EODocumenta.WorkspaceName)",
		"escalationPolicyRepo,eoFolderOption)",
	} {
		if !strings.Contains(flat, want) {
			t.Errorf("cmd/server/main.go does not contain %q (whitespace-insensitive): the EO engine is constructed but unreachable", want)
		}
	}

	// The stub must not reach the EO record path. StubDocumentaClient invents
	// "stub-folder-<uuid>", and persisting that would file every record of a
	// DISABLED deployment — the default, and what the pilot runs — under an
	// id that resolves to nothing, and hide it from the only query that finds
	// these records at all: documenta_folder_id = ''. There is no EO backfill
	// in this repository.
	//
	// Counting is what pins it. The positive pin above fixes what the ONE
	// call is built from, but adding a SECOND call in the else branch —
	// which is precisely the defect this replaced — satisfies every pin here
	// and reinstates it. The stub is still legitimately used elsewhere in
	// main.go (Goals, KPI), so the ban has to be on this call, not on the
	// stub's name.
	if n := strings.Count(src, "services.EOWithDocumentaFolders("); n != 1 {
		t.Errorf("cmd/server/main.go calls services.EOWithDocumentaFolders %d times, want exactly 1: a second call outside the cfg.EODocumenta.Enabled branch would file every record of a disabled deployment under a fabricated stub id", n)
	}
	// And the disabled branch does nothing but log. The WHOLE branch is
	// extracted — from `} else {` to its closing brace — not just the part
	// after its log line, or an assignment placed above that line would slip
	// through.
	_, afterDecl, found := strings.Cut(src, "var eoFolderOption services.EORecordOption")
	if !found {
		t.Fatalf("cmd/server/main.go no longer declares eoFolderOption: the EO folder option must be nil unless EO Documenta is enabled")
	}
	_, elseBranch, found := strings.Cut(afterDecl, "\n\t} else {\n")
	if !found {
		t.Fatalf("cmd/server/main.go has no EO-Documenta-disabled branch")
	}
	elseBranch, _, found = strings.Cut(elseBranch, "\n\t}")
	if !found {
		t.Fatalf("cmd/server/main.go's EO-Documenta-disabled branch does not close")
	}
	if strings.Contains(elseBranch, "eoFolderOption") || strings.Contains(elseBranch, "DocumentaClient") {
		t.Errorf("the EO-Documenta-disabled branch touches the folder option or a client:\n%s\nit must leave eoFolderOption nil, so records are created with an empty documenta_folder_id rather than a fabricated stub id", elseBranch)
	}
}

// ── authorization ───────────────────────────────────────────────────────────

// TestUpdateEORecordHonoursVisibilityEvenWithARecordTypeID covers the gate
// that was bypassable: the visibility check used to run only when the body
// omitted record_type_id, so a caller who supplied the right one skipped it
// entirely and could update a record GET would 404 for.
func TestUpdateEORecordHonoursVisibilityEvenWithARecordTypeID(t *testing.T) {
	eoInitValidator(t)
	hidden := &models.EORecord{ID: uuid.New(), RecordTypeID: uuid.New(), Reference: "EO-DIR-2026-009"}

	cases := []struct {
		name string
		body map[string]any
	}{
		{"with the correct record_type_id", map[string]any{
			"record_type_id": hidden.RecordTypeID.String(),
			"values":         map[string]any{"subject_en": "taken over"},
		}},
		{"with no record_type_id", map[string]any{
			"values": map[string]any{"subject_en": "taken over"},
		}},
		{"with a wrong record_type_id", map[string]any{
			"record_type_id": uuid.New().String(),
			"values":         map[string]any{"subject_en": "taken over"},
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			// The record exists across the partitions, but the register
			// returns nothing for this caller: it is restricted to a body
			// they do not belong to.
			repo := &eoFakeRecordRepo{anyByID: hidden, visibleRows: []models.EORecord{}, visibleTotal: 0}
			svc := &eoFakeRecordService{updated: hidden}
			h := NewEORecordHandler(svc, nil, repo, &eoFakeTypeRepo{})

			app := fiber.New()
			// NOT a super admin: row-level visibility is in play.
			app.Use(eoTestActor(&models.User{ID: uuid.New()}))
			app.Put("/eo-records/:id", h.Update)

			raw, _ := json.Marshal(tc.body)
			req := httptest.NewRequest("PUT", "/eo-records/"+hidden.ID.String(), bytes.NewReader(raw))
			req.Header.Set("Content-Type", "application/json")
			resp, err := app.Test(req)
			if err != nil {
				t.Fatalf("app.Test: %v", err)
			}
			if resp.StatusCode != fiber.StatusNotFound {
				t.Errorf("status = %d, want 404", resp.StatusCode)
			}
			// A 404 that still called the service would mean the record was
			// modified before the response was written.
			if svc.updateCalls != 0 {
				t.Errorf("service Update calls = %d, want 0", svc.updateCalls)
			}
		})
	}
}

// TestUpdateEORecordUsesTheStoredRecordType proves the composite key the
// service is handed comes from the stored record, never from the request.
func TestUpdateEORecordUsesTheStoredRecordType(t *testing.T) {
	eoInitValidator(t)
	rec := &models.EORecord{ID: uuid.New(), RecordTypeID: uuid.New(), Reference: "EO-DIR-2026-010"}
	repo := &eoFakeRecordRepo{anyByID: rec}
	svc := &eoFakeRecordService{updated: rec}
	h := NewEORecordHandler(svc, nil, repo, &eoFakeTypeRepo{})

	app := fiber.New()
	app.Use(eoTestActor(eoTestUser()))
	app.Put("/eo-records/:id", h.Update)

	raw, _ := json.Marshal(map[string]any{"values": map[string]any{"subject_en": "revised"}})
	req := httptest.NewRequest("PUT", "/eo-records/"+rec.ID.String(), bytes.NewReader(raw))
	req.Header.Set("Content-Type", "application/json")
	resp, err := app.Test(req)
	if err != nil {
		t.Fatalf("app.Test: %v", err)
	}
	if resp.StatusCode != fiber.StatusOK {
		t.Fatalf("status = %d, want 200", resp.StatusCode)
	}
	if svc.updateCalls != 1 {
		t.Errorf("service Update calls = %d, want 1", svc.updateCalls)
	}
}

// TestEOChildrenAreVisibilityScoped covers the leak: the parent was checked
// and then every child was returned raw from a repository method that takes no
// actor. The children now come from the register's own scoped query.
func TestEOChildrenAreVisibilityScoped(t *testing.T) {
	eoInitValidator(t)
	parent := &models.EORecord{ID: uuid.New(), RecordTypeID: uuid.New(), Reference: "EO-DIR-2026-001"}
	actor := &models.User{ID: uuid.New(), DepartmentID: &[]uuid.UUID{uuid.New()}[0]}
	// Two children exist; the register returns only the one this caller may
	// see. The other is restricted to a body they do not belong to.
	visibleChild := models.EORecord{ID: uuid.New(), RecordTypeID: parent.RecordTypeID, Reference: "EO-DIR-2026-001-A"}

	repo := &eoFakeRecordRepo{
		anyByID:      parent,
		visibleRows:  []models.EORecord{visibleChild},
		visibleTotal: 1,
	}
	h := NewEORecordHandler(&eoFakeRecordService{}, nil, repo, &eoFakeTypeRepo{})

	app := fiber.New()
	app.Use(eoTestActor(actor))
	app.Get("/eo-records/:id/children", h.Children)

	resp, err := app.Test(httptest.NewRequest("GET", "/eo-records/"+parent.ID.String()+"/children", nil))
	if err != nil {
		t.Fatalf("app.Test: %v", err)
	}
	if resp.StatusCode != fiber.StatusOK {
		t.Fatalf("status = %d, want 200", resp.StatusCode)
	}
	var out struct {
		Data       []models.EORecord `json:"data"`
		TotalItems int64             `json:"total_items"`
		Limit      int               `json:"limit"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(out.Data) != 1 || out.Data[0].Reference != visibleChild.Reference {
		t.Errorf("children = %v, want exactly the visible one", out.Data)
	}
	if out.Limit < 1 {
		t.Errorf("limit = %d, want >= 1: PaginatedSuccessResponse divides by it", out.Limit)
	}
	// The unscoped repository method must not be reached at all.
	if repo.childrenCalls != 0 {
		t.Errorf("repository Children calls = %d, want 0: it applies no visibility", repo.childrenCalls)
	}
	// The LAST List call is the children query (the first was the parent's
	// own visibility check).
	if repo.listFilter == nil {
		t.Fatal("the register was never queried for the children")
	}
	if repo.listFilter.ParentID == nil || *repo.listFilter.ParentID != parent.ID.String() {
		t.Errorf("filter.ParentID = %v, want the parent in the path", repo.listFilter.ParentID)
	}
	// The three scope fields are what make visibility unforgeable; they must
	// be filled on this path too.
	if repo.listFilter.UserID != actor.ID {
		t.Errorf("filter.UserID = %v, want the actor %v", repo.listFilter.UserID, actor.ID)
	}
	if repo.listFilter.IsAdmin {
		t.Errorf("filter.IsAdmin = true, want false for a non-admin actor")
	}
	if len(repo.listFilter.VisibleToDepartmentIDs) != 1 || repo.listFilter.VisibleToDepartmentIDs[0] != *actor.DepartmentID {
		t.Errorf("filter.VisibleToDepartmentIDs = %v, want the actor's body", repo.listFilter.VisibleToDepartmentIDs)
	}
}

// TestEOChildrenRefuseAnInvisibleParent: the children of a record the caller
// may not see are not theirs to enumerate.
func TestEOChildrenRefuseAnInvisibleParent(t *testing.T) {
	eoInitValidator(t)
	parent := &models.EORecord{ID: uuid.New(), RecordTypeID: uuid.New(), Reference: "EO-DIR-2026-002"}
	repo := &eoFakeRecordRepo{anyByID: parent, visibleRows: []models.EORecord{}, visibleTotal: 0}
	h := NewEORecordHandler(&eoFakeRecordService{}, nil, repo, &eoFakeTypeRepo{})

	app := fiber.New()
	app.Use(eoTestActor(&models.User{ID: uuid.New()}))
	app.Get("/eo-records/:id/children", h.Children)

	resp, err := app.Test(httptest.NewRequest("GET", "/eo-records/"+parent.ID.String()+"/children", nil))
	if err != nil {
		t.Fatalf("app.Test: %v", err)
	}
	if resp.StatusCode != fiber.StatusNotFound {
		t.Errorf("status = %d, want 404", resp.StatusCode)
	}
	if repo.childrenCalls != 0 {
		t.Errorf("repository Children calls = %d, want 0", repo.childrenCalls)
	}
}

// ── links ───────────────────────────────────────────────────────────────────

// eoAnyTypeJSON is the literal a link type's endpoint list carries to mean
// "a record of any type" (services/eo_links.go).
const eoAnyTypeJSON = `"any"`

func eoLinkApp(t *testing.T, h *EORecordHandler, actor *models.User) *fiber.App {
	t.Helper()
	app := fiber.New()
	app.Use(eoTestActor(actor))
	app.Post("/eo-records/:id/links", h.CreateLink)
	return app
}

func eoPostLink(t *testing.T, app *fiber.App, fromID uuid.UUID, body map[string]any) (int, map[string]any) {
	t.Helper()
	raw, _ := json.Marshal(body)
	req := httptest.NewRequest("POST", "/eo-records/"+fromID.String()+"/links", bytes.NewReader(raw))
	req.Header.Set("Content-Type", "application/json")
	resp, err := app.Test(req)
	if err != nil {
		t.Fatalf("app.Test: %v", err)
	}
	var out map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		t.Fatalf("decode: %v", err)
	}
	return resp.StatusCode, out
}

func TestCreateEORecordLinkEnforcesTheLinkTypeRules(t *testing.T) {
	directiveType, taskType := uuid.New(), uuid.New()
	from := &models.EORecord{ID: uuid.New(), RecordTypeID: taskType, Reference: "EO-DIR-2026-001-A"}
	to := &models.EORecord{ID: uuid.New(), RecordTypeID: directiveType, Reference: "EO-DIR-2026-001"}

	// parent_record: a task may point at a directive, at most once.
	parentLink := func() *models.EOLinkType {
		return &models.EOLinkType{
			ID: uuid.New(), Key: "parent_record", Label: "Parent record",
			SourceTypeIDs: []byte(`["` + taskType.String() + `"]`),
			TargetTypeIDs: []byte(`["` + directiveType.String() + `"]`),
			Cardinality:   models.EOCardinalityOne,
		}
	}

	cases := []struct {
		name        string
		linkType    func() *models.EOLinkType
		existing    []models.EORecordLink
		body        map[string]any
		wantStatus  int
		wantWritten int
		wantErrKey  string
	}{
		{
			name:     "a permitted pair is written",
			linkType: parentLink,
			body: map[string]any{
				"to_record_id": to.ID.String(), "link_type_key": "parent_record",
			},
			wantStatus: fiber.StatusCreated, wantWritten: 1,
		},
		{
			name: "an endpoint type the link type does not allow is refused",
			linkType: func() *models.EOLinkType {
				lt := parentLink()
				// This link type accepts no task as a source.
				lt.SourceTypeIDs = []byte(`["` + directiveType.String() + `"]`)
				return lt
			},
			body: map[string]any{
				"to_record_id": to.ID.String(), "link_type_key": "parent_record",
			},
			wantStatus: fiber.StatusBadRequest, wantWritten: 0, wantErrKey: "link_type_key",
		},
		{
			name:     "a duplicate of an existing link is refused",
			linkType: parentLink,
			existing: []models.EORecordLink{
				{FromRecordID: from.ID, ToRecordID: to.ID, LinkTypeKey: "parent_record"},
			},
			body: map[string]any{
				"to_record_id": to.ID.String(), "link_type_key": "parent_record",
			},
			wantStatus: fiber.StatusBadRequest, wantWritten: 0, wantErrKey: "link_type_key",
		},
		{
			name:     "a second outgoing link breaks cardinality one",
			linkType: parentLink,
			existing: []models.EORecordLink{
				{FromRecordID: from.ID, ToRecordID: uuid.New(), LinkTypeKey: "parent_record"},
			},
			body: map[string]any{
				"to_record_id": to.ID.String(), "link_type_key": "parent_record",
			},
			wantStatus: fiber.StatusBadRequest, wantWritten: 0, wantErrKey: "link_type_key",
		},
		{
			name:     "a link type nobody configured is refused",
			linkType: parentLink,
			body: map[string]any{
				"to_record_id": to.ID.String(), "link_type_key": "no_such_link",
			},
			wantStatus: fiber.StatusBadRequest, wantWritten: 0, wantErrKey: "link_type_key",
		},
		{
			name:       "a missing target is a field error, not a 500",
			linkType:   parentLink,
			body:       map[string]any{"link_type_key": "parent_record"},
			wantStatus: fiber.StatusBadRequest, wantWritten: 0, wantErrKey: "to_record_id",
		},
		{
			name:       "a missing link type is a field error",
			linkType:   parentLink,
			body:       map[string]any{"to_record_id": to.ID.String()},
			wantStatus: fiber.StatusBadRequest, wantWritten: 0, wantErrKey: "link_type_key",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			records := &eoFakeRecordRepo{
				byID:      map[uuid.UUID]*models.EORecord{from.ID: from, to.ID: to},
				linksFrom: tc.existing,
			}
			types := &eoFakeTypeRepo{linkTypeByKey: tc.linkType()}
			h := NewEORecordHandler(&eoFakeRecordService{}, nil, records, types)

			// A super admin: row-level visibility is covered separately, and
			// this case is about the link type's own rules.
			status, body := eoPostLink(t, eoLinkApp(t, h, eoTestUser()), from.ID, tc.body)

			if status != tc.wantStatus {
				t.Errorf("status = %d, want %d (body %v)", status, tc.wantStatus, body)
			}
			if len(records.createdLinks) != tc.wantWritten {
				t.Errorf("links written = %d, want %d", len(records.createdLinks), tc.wantWritten)
			}
			if tc.wantErrKey != "" {
				errs, _ := body["errors"].(map[string]any)
				if _, ok := errs[tc.wantErrKey]; !ok {
					t.Errorf("errors = %v, want a message under %q", body["errors"], tc.wantErrKey)
				}
				// BOTH KEYS: the per-field map a form needs, and the one
				// line a client that is not that form can show. The EO
				// client renders `message || error`.
				line, _ := body["error"].(string)
				if !strings.Contains(line, tc.wantErrKey) {
					t.Errorf("error = %q, want a human-readable line naming %q alongside the field map", line, tc.wantErrKey)
				}
			}
			if tc.wantStatus == fiber.StatusCreated {
				written := records.createdLinks[0]
				if written.FromRecordID != from.ID || written.ToRecordID != to.ID {
					t.Errorf("link endpoints = %s -> %s, want %s -> %s", written.FromRecordID, written.ToRecordID, from.ID, to.ID)
				}
				// Both endpoints carry their record type, because a foreign
				// key into a partitioned table must name the partition key.
				if written.FromRecordTypeID != from.RecordTypeID || written.ToRecordTypeID != to.RecordTypeID {
					t.Errorf("link types = %s -> %s, want %s -> %s",
						written.FromRecordTypeID, written.ToRecordTypeID, from.RecordTypeID, to.RecordTypeID)
				}
				if ok, _ := body["success"].(bool); !ok {
					t.Errorf("success = %v, want true", body["success"])
				}
			}
		})
	}
}

// TestCreateEORecordLinkChecksBothEndpointsForVisibility: CreateLink loads
// both records through eoLoadRecord, so a caller who cannot see EITHER end
// gets 404 and nothing is written. Seeing only one end is not enough to link
// them — the link would otherwise reveal that the other record exists.
func TestCreateEORecordLinkChecksBothEndpointsForVisibility(t *testing.T) {
	from := &models.EORecord{ID: uuid.New(), RecordTypeID: uuid.New(), Reference: "EO-A"}
	to := &models.EORecord{ID: uuid.New(), RecordTypeID: uuid.New(), Reference: "EO-B"}
	anyLink := &models.EOLinkType{
		ID: uuid.New(), Key: "related", Label: "Related",
		SourceTypeIDs: []byte("[" + eoAnyTypeJSON + "]"),
		TargetTypeIDs: []byte("[" + eoAnyTypeJSON + "]"),
		Cardinality:   models.EOCardinalityMany,
	}

	cases := []struct {
		name    string
		visible map[uuid.UUID]bool
	}{
		{"neither endpoint is visible", map[uuid.UUID]bool{}},
		{"only the source is visible", map[uuid.UUID]bool{from.ID: true}},
		{"only the target is visible", map[uuid.UUID]bool{to.ID: true}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			records := &eoFakeRecordRepo{
				byID:       map[uuid.UUID]*models.EORecord{from.ID: from, to.ID: to},
				visibleIDs: tc.visible,
			}
			types := &eoFakeTypeRepo{linkTypeByKey: anyLink}
			h := NewEORecordHandler(&eoFakeRecordService{}, nil, records, types)

			// NOT a super admin.
			app := eoLinkApp(t, h, &models.User{ID: uuid.New()})
			status, _ := eoPostLink(t, app, from.ID, map[string]any{
				"to_record_id": to.ID.String(), "link_type_key": "related",
			})
			if status != fiber.StatusNotFound {
				t.Errorf("status = %d, want 404", status)
			}
			if len(records.createdLinks) != 0 {
				t.Errorf("links written = %d, want 0", len(records.createdLinks))
			}
		})
	}

	t.Run("both visible: the link is written", func(t *testing.T) {
		records := &eoFakeRecordRepo{
			byID:       map[uuid.UUID]*models.EORecord{from.ID: from, to.ID: to},
			visibleIDs: map[uuid.UUID]bool{from.ID: true, to.ID: true},
		}
		types := &eoFakeTypeRepo{linkTypeByKey: anyLink}
		h := NewEORecordHandler(&eoFakeRecordService{}, nil, records, types)

		app := eoLinkApp(t, h, &models.User{ID: uuid.New()})
		status, _ := eoPostLink(t, app, from.ID, map[string]any{
			"to_record_id": to.ID.String(), "link_type_key": "related",
		})
		if status != fiber.StatusCreated {
			t.Errorf("status = %d, want 201", status)
		}
		if len(records.createdLinks) != 1 {
			t.Errorf("links written = %d, want 1", len(records.createdLinks))
		}
	})
}

// ── transitions ─────────────────────────────────────────────────────────────

type eoFakeTransitionService struct {
	services.EOTransitionService
	available     []models.WorkflowTransition
	availableErr  error
	executed      *models.EORecord
	executeErr    error
	executeCalls  int
	seenTransitID uuid.UUID
	seenInput     models.EOTransitionInput
}

func (f *eoFakeTransitionService) AvailableTransitions(_ context.Context, _ *models.EORecord, _ *models.User) ([]models.WorkflowTransition, error) {
	return f.available, f.availableErr
}

func (f *eoFakeTransitionService) Execute(_ context.Context, _ *models.EORecord, transitionID uuid.UUID, _ *models.User, input models.EOTransitionInput) (*models.EORecord, error) {
	f.executeCalls++
	f.seenTransitID = transitionID
	f.seenInput = input
	return f.executed, f.executeErr
}

func TestListEOAvailableTransitions(t *testing.T) {
	rec := &models.EORecord{ID: uuid.New(), RecordTypeID: uuid.New(), Reference: "EO-DIR-2026-001"}

	t.Run("returns what the executor permits", func(t *testing.T) {
		svc := &eoFakeTransitionService{available: []models.WorkflowTransition{
			{ID: uuid.New(), Code: "submit"},
			{ID: uuid.New(), Code: "reject"},
		}}
		records := &eoFakeRecordRepo{anyByID: rec}
		h := NewEORecordHandler(&eoFakeRecordService{}, svc, records, &eoFakeTypeRepo{})

		app := fiber.New()
		app.Use(eoTestActor(eoTestUser()))
		app.Get("/eo-records/:id/transitions", h.AvailableTransitions)

		resp, err := app.Test(httptest.NewRequest("GET", "/eo-records/"+rec.ID.String()+"/transitions", nil))
		if err != nil {
			t.Fatalf("app.Test: %v", err)
		}
		if resp.StatusCode != fiber.StatusOK {
			t.Fatalf("status = %d, want 200", resp.StatusCode)
		}
		var out struct {
			Success bool                        `json:"success"`
			Data    []models.WorkflowTransition `json:"data"`
		}
		if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
			t.Fatalf("decode: %v", err)
		}
		if !out.Success || len(out.Data) != 2 {
			t.Errorf("body = %+v, want the two permitted transitions", out)
		}
	})

	t.Run("none permitted is an empty list, not null", func(t *testing.T) {
		svc := &eoFakeTransitionService{available: nil}
		records := &eoFakeRecordRepo{anyByID: rec}
		h := NewEORecordHandler(&eoFakeRecordService{}, svc, records, &eoFakeTypeRepo{})

		app := fiber.New()
		app.Use(eoTestActor(eoTestUser()))
		app.Get("/eo-records/:id/transitions", h.AvailableTransitions)

		resp, err := app.Test(httptest.NewRequest("GET", "/eo-records/"+rec.ID.String()+"/transitions", nil))
		if err != nil {
			t.Fatalf("app.Test: %v", err)
		}
		var out struct {
			Data []models.WorkflowTransition `json:"data"`
		}
		if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
			t.Fatalf("decode: %v", err)
		}
		if out.Data == nil || len(out.Data) != 0 {
			t.Errorf("data = %v, want an empty list", out.Data)
		}
	})

	t.Run("a record the caller cannot see is 404 and the executor is not asked", func(t *testing.T) {
		svc := &eoFakeTransitionService{}
		records := &eoFakeRecordRepo{anyByID: rec, visibleIDs: map[uuid.UUID]bool{}}
		h := NewEORecordHandler(&eoFakeRecordService{}, svc, records, &eoFakeTypeRepo{})

		app := fiber.New()
		app.Use(eoTestActor(&models.User{ID: uuid.New()}))
		app.Get("/eo-records/:id/transitions", h.AvailableTransitions)

		resp, err := app.Test(httptest.NewRequest("GET", "/eo-records/"+rec.ID.String()+"/transitions", nil))
		if err != nil {
			t.Fatalf("app.Test: %v", err)
		}
		if resp.StatusCode != fiber.StatusNotFound {
			t.Errorf("status = %d, want 404", resp.StatusCode)
		}
	})
}

// TestExecuteEOTransitionMapsRefusalsToStatuses is the point of the explicit
// switch in eoServiceError: a governance refusal must not read as a server
// fault. Every one of these would be a 500 under a default-only mapping.
func TestExecuteEOTransitionMapsRefusalsToStatuses(t *testing.T) {
	rec := &models.EORecord{ID: uuid.New(), RecordTypeID: uuid.New(), Reference: "EO-DIR-2026-001"}
	transitionID := uuid.New()

	cases := []struct {
		name       string
		err        error
		wantStatus int
		wantErrKey string
	}{
		{"not permitted for this actor", services.ErrEOTransitionNotPermitted, fiber.StatusForbidden, ""},
		{"not available from this state", services.ErrEOTransitionNotAvailable, fiber.StatusConflict, ""},
		{"blocked by an open child", services.ErrEOTransitionBlocked, fiber.StatusConflict, ""},
		{"the record went away", services.ErrEORecordNotFound, fiber.StatusNotFound, ""},
		{
			"a requirement the actor did not satisfy",
			&services.EOValidationError{Fields: map[string]string{"comment": "is required"}},
			fiber.StatusBadRequest, "comment",
		},
		{
			"a record type naming an unregistered capability",
			fmt.Errorf("record type %q: %w %q", "eo_directive", services.ErrEOUnknownCapability, "ghost"),
			fiber.StatusInternalServerError, "",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			svc := &eoFakeTransitionService{executeErr: tc.err}
			records := &eoFakeRecordRepo{anyByID: rec}
			h := NewEORecordHandler(&eoFakeRecordService{}, svc, records, &eoFakeTypeRepo{})

			app := fiber.New()
			app.Use(eoTestActor(eoTestUser()))
			app.Post("/eo-records/:id/transition", h.Transition)

			raw, _ := json.Marshal(map[string]any{
				"transition_id": transitionID.String(), "comment": "please proceed",
			})
			req := httptest.NewRequest("POST", "/eo-records/"+rec.ID.String()+"/transition", bytes.NewReader(raw))
			req.Header.Set("Content-Type", "application/json")
			resp, err := app.Test(req)
			if err != nil {
				t.Fatalf("app.Test: %v", err)
			}
			if resp.StatusCode != tc.wantStatus {
				t.Errorf("status = %d, want %d", resp.StatusCode, tc.wantStatus)
			}
			if tc.wantErrKey != "" {
				var out struct {
					Errors map[string]string `json:"errors"`
					Error  string            `json:"error"`
				}
				if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
					t.Fatalf("decode: %v", err)
				}
				if out.Errors[tc.wantErrKey] == "" {
					t.Errorf("errors = %v, want a message under %q", out.Errors, tc.wantErrKey)
				}
				// A transition refused for a missing field value must be
				// SHOWABLE. Every other refusal on this route answers
				// through utils.ErrorResponse and carries `error`; this one
				// carried only the map, and the EO client reads
				// `message || error`, so the user saw a generic failure for
				// the one refusal they could actually act on. The pilot
				// seeds at-state-required non-file fields, so it is reached.
				if !strings.Contains(out.Error, tc.wantErrKey) {
					t.Errorf("error = %q, want a human-readable line naming %q alongside the field map", out.Error, tc.wantErrKey)
				}
			}
		})
	}
}

func TestExecuteEOTransitionHappyPathAndGuards(t *testing.T) {
	rec := &models.EORecord{ID: uuid.New(), RecordTypeID: uuid.New(), Reference: "EO-DIR-2026-001"}
	transitionID := uuid.New()

	t.Run("the executor is handed the transition and the actor's input", func(t *testing.T) {
		svc := &eoFakeTransitionService{executed: rec}
		records := &eoFakeRecordRepo{anyByID: rec}
		h := NewEORecordHandler(&eoFakeRecordService{}, svc, records, &eoFakeTypeRepo{})

		app := fiber.New()
		app.Use(eoTestActor(eoTestUser()))
		app.Post("/eo-records/:id/transition", h.Transition)

		raw, _ := json.Marshal(map[string]any{
			"transition_id": transitionID.String(),
			"comment":       "approved by the committee",
			"values":        map[string]any{"decision": "approve"},
		})
		req := httptest.NewRequest("POST", "/eo-records/"+rec.ID.String()+"/transition", bytes.NewReader(raw))
		req.Header.Set("Content-Type", "application/json")
		resp, err := app.Test(req)
		if err != nil {
			t.Fatalf("app.Test: %v", err)
		}
		if resp.StatusCode != fiber.StatusOK {
			t.Fatalf("status = %d, want 200", resp.StatusCode)
		}
		if svc.seenTransitID != transitionID {
			t.Errorf("transition id = %s, want %s", svc.seenTransitID, transitionID)
		}
		if svc.seenInput.Comment != "approved by the committee" {
			t.Errorf("comment = %q, want it passed through", svc.seenInput.Comment)
		}
		if svc.seenInput.Values["decision"] != "approve" {
			t.Errorf("values = %v, want the transition's field changes passed through", svc.seenInput.Values)
		}
	})

	t.Run("no transition id is a field error and the executor is never called", func(t *testing.T) {
		svc := &eoFakeTransitionService{executed: rec}
		records := &eoFakeRecordRepo{anyByID: rec}
		h := NewEORecordHandler(&eoFakeRecordService{}, svc, records, &eoFakeTypeRepo{})

		app := fiber.New()
		app.Use(eoTestActor(eoTestUser()))
		app.Post("/eo-records/:id/transition", h.Transition)

		raw, _ := json.Marshal(map[string]any{"comment": "no transition named"})
		req := httptest.NewRequest("POST", "/eo-records/"+rec.ID.String()+"/transition", bytes.NewReader(raw))
		req.Header.Set("Content-Type", "application/json")
		resp, err := app.Test(req)
		if err != nil {
			t.Fatalf("app.Test: %v", err)
		}
		if resp.StatusCode != fiber.StatusBadRequest {
			t.Errorf("status = %d, want 400", resp.StatusCode)
		}
		if svc.executeCalls != 0 {
			t.Errorf("executor calls = %d, want 0", svc.executeCalls)
		}
	})

	t.Run("a record the caller cannot see is 404 and nothing is executed", func(t *testing.T) {
		svc := &eoFakeTransitionService{executed: rec}
		records := &eoFakeRecordRepo{anyByID: rec, visibleIDs: map[uuid.UUID]bool{}}
		h := NewEORecordHandler(&eoFakeRecordService{}, svc, records, &eoFakeTypeRepo{})

		app := fiber.New()
		app.Use(eoTestActor(&models.User{ID: uuid.New()}))
		app.Post("/eo-records/:id/transition", h.Transition)

		raw, _ := json.Marshal(map[string]any{"transition_id": transitionID.String()})
		req := httptest.NewRequest("POST", "/eo-records/"+rec.ID.String()+"/transition", bytes.NewReader(raw))
		req.Header.Set("Content-Type", "application/json")
		resp, err := app.Test(req)
		if err != nil {
			t.Fatalf("app.Test: %v", err)
		}
		if resp.StatusCode != fiber.StatusNotFound {
			t.Errorf("status = %d, want 404", resp.StatusCode)
		}
		if svc.executeCalls != 0 {
			t.Errorf("executor calls = %d, want 0", svc.executeCalls)
		}
	})
}

// TestEOVisibilityProbeFailureIsNotAMissingRecord: a database failure on the
// visibility probe must read as an outage, not as a deletion.
func TestEOVisibilityProbeFailureIsNotAMissingRecord(t *testing.T) {
	rec := &models.EORecord{ID: uuid.New(), RecordTypeID: uuid.New(), Reference: "EO-DIR-2026-001"}
	records := &eoFakeRecordRepo{anyByID: rec, listErr: errors.New("connection reset by peer")}
	h := NewEORecordHandler(&eoFakeRecordService{}, nil, records, &eoFakeTypeRepo{})

	app := fiber.New()
	app.Use(eoTestActor(&models.User{ID: uuid.New()})) // not an admin: the probe runs
	app.Get("/eo-records/:id", h.Get)

	resp, err := app.Test(httptest.NewRequest("GET", "/eo-records/"+rec.ID.String(), nil))
	if err != nil {
		t.Fatalf("app.Test: %v", err)
	}
	if resp.StatusCode != fiber.StatusInternalServerError {
		t.Errorf("status = %d, want 500: a failed probe is an outage, not a missing record", resp.StatusCode)
	}
}

// TestListEORecordsRejectsAnUnknownSortKey: the allow-list refusal is the
// caller's mistake. Without the sentinel branch it was a 500 plus an
// "internal error" log line for somebody's typo.
func TestListEORecordsRejectsAnUnknownSortKey(t *testing.T) {
	eoInitValidator(t)
	records := &eoFakeRecordRepo{
		listErr: fmt.Errorf("list eo records: %w sort_by %q", repository.ErrEOUnsupportedSort, "bogus"),
	}
	h := NewEORecordHandler(&eoFakeRecordService{}, nil, records, &eoFakeTypeRepo{})

	app := fiber.New()
	app.Use(eoTestActor(eoTestUser()))
	app.Get("/eo-records", h.List)

	resp, err := app.Test(httptest.NewRequest("GET", "/eo-records?sort_by=bogus", nil))
	if err != nil {
		t.Fatalf("app.Test: %v", err)
	}
	if resp.StatusCode != fiber.StatusBadRequest {
		t.Fatalf("status = %d, want 400", resp.StatusCode)
	}
	var out struct {
		Success bool              `json:"success"`
		Errors  map[string]string `json:"errors"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if out.Success {
		t.Errorf("success = %v, want false", out.Success)
	}
	// The message names what the caller may ask for instead.
	if msg := out.Errors["sort_by"]; msg == "" || !strings.Contains(msg, "created_at") {
		t.Errorf("errors[sort_by] = %q, want it to name the allow-listed keys", msg)
	}
}

// TestEOChildrenReportTheFullCountWhenTruncated is the Plan 3 fix wave's
// IMPORTANT 4.
//
// Children goes through the paginated List, so a Directive with 30 Tasks
// answers with the default page of 20. What makes that acceptable rather
// than a silent truncation is the ENVELOPE: total_items says 30 and
// total_pages says 2, so the client knows there is more and how to ask for
// it. Returning a bare array — which is what this route would become under
// an "it only has children, just send them" simplification — would drop
// exactly that, and the caller could not tell 20 children from 20 of 30.
//
// Mutation that makes it fail: answer with utils.SuccessResponse and the
// rows, or stop passing the repository's total through.
func TestEOChildrenReportTheFullCountWhenTruncated(t *testing.T) {
	eoInitValidator(t)
	parent := &models.EORecord{ID: uuid.New(), RecordTypeID: uuid.New(), Reference: "EO-DIR-2026-001"}

	// One page's worth of rows out of a far larger set: what the repository
	// returns when the register clamps to the default limit.
	page := make([]models.EORecord, eoDefaultPageLimit)
	for i := range page {
		page[i] = models.EORecord{ID: uuid.New(), RecordTypeID: parent.RecordTypeID}
	}
	const children = 30
	repo := &eoFakeRecordRepo{anyByID: parent, visibleRows: page, visibleTotal: children}
	h := NewEORecordHandler(&eoFakeRecordService{}, nil, repo, &eoFakeTypeRepo{})

	app := fiber.New()
	app.Use(eoTestActor(eoTestUser()))
	app.Get("/eo-records/:id/children", h.Children)

	resp, err := app.Test(httptest.NewRequest("GET", "/eo-records/"+parent.ID.String()+"/children", nil))
	if err != nil {
		t.Fatalf("app.Test: %v", err)
	}
	if resp.StatusCode != fiber.StatusOK {
		t.Fatalf("status = %d, want 200", resp.StatusCode)
	}
	var out struct {
		Data       []models.EORecord `json:"data"`
		Page       int               `json:"page"`
		Limit      int               `json:"limit"`
		TotalItems int64             `json:"total_items"`
		TotalPages int               `json:"total_pages"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(out.Data) != eoDefaultPageLimit {
		t.Errorf("len(data) = %d, want the default page of %d", len(out.Data), eoDefaultPageLimit)
	}
	if out.TotalItems != children {
		t.Errorf("total_items = %d, want %d: without it a client cannot tell %d children from %d of %d", out.TotalItems, children, eoDefaultPageLimit, eoDefaultPageLimit, children)
	}
	if out.TotalPages != 2 {
		t.Errorf("total_pages = %d, want 2", out.TotalPages)
	}
	if out.Page != 1 || out.Limit != eoDefaultPageLimit {
		t.Errorf("page/limit = %d/%d, want 1/%d: the client needs both to ask for the rest", out.Page, out.Limit, eoDefaultPageLimit)
	}
}

// ── blocked transitions: counted, never named, when the caller cannot see them ──

type eoBlockedFixture struct {
	app                  *fiber.App
	rec                  *models.EORecord
	visible, hiddenChild models.EORecord
}

func eoNewBlockedFixture(t *testing.T, svc *eoFakeTransitionService) *eoBlockedFixture {
	t.Helper()
	f := &eoBlockedFixture{
		rec:         &models.EORecord{ID: uuid.New(), RecordTypeID: uuid.New(), Reference: "IN-2026-0003"},
		visible:     models.EORecord{ID: uuid.New(), RecordTypeID: uuid.New(), Reference: "IN-2026-0003-R1"},
		hiddenChild: models.EORecord{ID: uuid.New(), RecordTypeID: uuid.New(), Reference: "IN-2026-0003-R2-SECRET"},
	}
	// The caller may open the parent and R1 only.
	records := &eoFakeRecordRepo{anyByID: f.rec, visibleIDs: map[uuid.UUID]bool{f.rec.ID: true, f.visible.ID: true}}
	f.app = eoMountBlocked(svc, records, &models.User{ID: uuid.New()})
	return f
}

// eoMountBlocked wires the two transition routes over the register and caller
// given. It is split out of eoNewBlockedFixture so a test can vary the
// caller's permission codes and the register's answers — the two axes of
// §7.11 — without a second copy of the fixture's request helpers.
func eoMountBlocked(svc services.EOTransitionService, records repository.EORecordRepository, user *models.User) *fiber.App {
	h := NewEORecordHandler(&eoFakeRecordService{}, svc, records, &eoFakeTypeRepo{})
	app := fiber.New()
	app.Use(eoTestActor(user))
	app.Get("/eo-records/:id/transitions", h.AvailableTransitions)
	app.Post("/eo-records/:id/transition", h.Transition)
	return app
}

func (f *eoBlockedFixture) get(t *testing.T) (int, string) {
	t.Helper()
	resp, err := f.app.Test(httptest.NewRequest("GET", "/eo-records/"+f.rec.ID.String()+"/transitions", nil))
	if err != nil {
		t.Fatalf("app.Test: %v", err)
	}
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(b)
}

func (f *eoBlockedFixture) post(t *testing.T) (int, string) {
	t.Helper()
	raw, _ := json.Marshal(map[string]any{"transition_id": uuid.New().String()})
	req := httptest.NewRequest("POST", "/eo-records/"+f.rec.ID.String()+"/transition", bytes.NewReader(raw))
	req.Header.Set("Content-Type", "application/json")
	resp, err := f.app.Test(req)
	if err != nil {
		t.Fatalf("app.Test: %v", err)
	}
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(b)
}

func TestTransitionBlockedRefusalNamesTheBlockingRecords(t *testing.T) {
	// Baseline: the sentence of a plain refusal, which must not change.
	plain := eoNewBlockedFixture(t, &eoFakeTransitionService{executeErr: services.ErrEOTransitionBlocked})
	_, plainBody := plain.post(t)
	var plainOut struct {
		Error string `json:"error"`
	}
	if err := json.Unmarshal([]byte(plainBody), &plainOut); err != nil || plainOut.Error == "" {
		t.Fatalf("baseline body %q: %v", plainBody, err)
	}

	svc := &eoFakeTransitionService{}
	f := eoNewBlockedFixture(t, svc)
	svc.executeErr = &services.EOTransitionBlockedError{Code: "close", Blocked: []models.EORecord{f.visible}}
	status, body := f.post(t)
	if status != fiber.StatusConflict {
		t.Fatalf("status = %d, want 409", status)
	}
	var out struct {
		Success bool     `json:"success"`
		Error   string   `json:"error"`
		Refs    []string `json:"blocking_references"`
		Hidden  int      `json:"blocking_hidden_count"`
	}
	if err := json.Unmarshal([]byte(body), &out); err != nil {
		t.Fatalf("decode %q: %v", body, err)
	}
	// Pin the bytes the Plan 5 frontend was verified against, not just the key.
	const wantSentence = "An open child record blocks this transition"
	if plainOut.Error != wantSentence {
		t.Errorf("baseline sentence = %q, want %q", plainOut.Error, wantSentence)
	}
	if out.Error != wantSentence {
		t.Errorf("refusal sentence = %q, want the literal %q", out.Error, wantSentence)
	}
	if out.Error != plainOut.Error {
		t.Errorf("sentence changed: %q, was %q", out.Error, plainOut.Error)
	}
	if out.Success || len(out.Refs) != 1 || out.Refs[0] != f.visible.Reference || out.Hidden != 0 {
		t.Errorf("body = %s, want the visible reference and no hidden count", body)
	}
}

func TestBlockedReasonHidesInvisibleChildren(t *testing.T) {
	svc := &eoFakeTransitionService{}
	f := eoNewBlockedFixture(t, svc)
	mixed := []models.EORecord{f.visible, f.hiddenChild}
	svc.executeErr = &services.EOTransitionBlockedError{Code: "close", Blocked: mixed}
	svc.available = []models.WorkflowTransition{{ID: uuid.New(), Code: "close", Blocked: true, BlockedBy: mixed}}

	t.Run("refusal: visible named, hidden counted, never named", func(t *testing.T) {
		_, body := f.post(t)
		if strings.Contains(body, f.hiddenChild.Reference) || strings.Contains(body, f.hiddenChild.ID.String()) {
			t.Fatalf("the refusal leaks a child the caller cannot see: %s", body)
		}
		var out struct {
			Refs   []string `json:"blocking_references"`
			Hidden int      `json:"blocking_hidden_count"`
		}
		_ = json.Unmarshal([]byte(body), &out)
		if len(out.Refs) != 1 || out.Refs[0] != f.visible.Reference || out.Hidden != 1 {
			t.Errorf("body = %s, want [R1] and hidden 1", body)
		}
	})

	t.Run("available transitions: same split, no leak", func(t *testing.T) {
		status, body := f.get(t)
		if status != fiber.StatusOK {
			t.Fatalf("status = %d", status)
		}
		if strings.Contains(body, f.hiddenChild.Reference) || strings.Contains(body, f.hiddenChild.ID.String()) {
			t.Fatalf("available transitions leak a hidden child: %s", body)
		}
		var out struct {
			Data []struct {
				Blocked bool     `json:"blocked"`
				Refs    []string `json:"blocking_references"`
				Hidden  int      `json:"blocking_hidden_count"`
			} `json:"data"`
		}
		_ = json.Unmarshal([]byte(body), &out)
		if len(out.Data) != 1 || !out.Data[0].Blocked || len(out.Data[0].Refs) != 1 || out.Data[0].Hidden != 1 {
			t.Errorf("body = %s, want blocked, [R1], hidden 1", body)
		}
	})

	t.Run("all hidden: a count only", func(t *testing.T) {
		svc.executeErr = &services.EOTransitionBlockedError{Code: "close", Blocked: []models.EORecord{f.hiddenChild}}
		_, body := f.post(t)
		if strings.Contains(body, f.hiddenChild.Reference) {
			t.Fatalf("leak: %s", body)
		}
		var out struct {
			Refs   []string `json:"blocking_references"`
			Hidden int      `json:"blocking_hidden_count"`
		}
		_ = json.Unmarshal([]byte(body), &out)
		if out.Refs == nil || len(out.Refs) != 0 || out.Hidden != 1 {
			t.Errorf("body = %s, want [] and hidden 1", body)
		}
	})
}

// TestBlockedReasonProbesTheCompositeKey is the collision the probe's cache
// must survive.
//
// An EO record id is NOT unique: eo_records is partitioned by record_type_id,
// Postgres requires the partition key in every unique constraint, so the
// primary key is (id, record_type_id) and two records in two registers may
// share an id — repository.TestEORecordHistoryIsScopedToOneRecord builds that
// pair deliberately. Two blockers of one parent can therefore collide, and a
// cache keyed on the bare id would give them ONE visibility verdict: whichever
// was probed first decides for both, so a concealed blocker gets NAMED (or a
// visible one wrongly counted) depending on the order the service happened to
// return them in. The order is the mutation's lever, so the test drives both.
func TestBlockedReasonProbesTheCompositeKey(t *testing.T) {
	shared := uuid.New() // the one id, in two registers
	parent := &models.EORecord{ID: uuid.New(), RecordTypeID: uuid.New(), Reference: "IN-2026-0003"}
	seen := models.EORecord{ID: shared, RecordTypeID: uuid.New(), Reference: "IN-2026-0003-R1"}
	concealed := models.EORecord{ID: shared, RecordTypeID: uuid.New(), Reference: "SEC-2026-0007-SECRET"}

	// Visibility is decided on the COMPOSITE key, which is the only way to
	// say "this id is visible in one register and not in the other".
	records := &eoFakeRecordRepo{anyByID: parent, visibleKeys: map[eoFakeRecordKey]bool{
		{ID: parent.ID, TypeID: parent.RecordTypeID}: true,
		{ID: seen.ID, TypeID: seen.RecordTypeID}:     true,
		// concealed is absent: §7.11 restricts it to another body.
	}}

	for _, order := range []struct {
		name    string
		blocked []models.EORecord
	}{
		{"visible first", []models.EORecord{seen, concealed}},
		{"concealed first", []models.EORecord{concealed, seen}},
	} {
		t.Run(order.name, func(t *testing.T) {
			svc := &eoFakeTransitionService{
				available: []models.WorkflowTransition{
					{ID: uuid.New(), Code: "close", Blocked: true, BlockedBy: order.blocked},
				},
			}
			f := &eoBlockedFixture{rec: parent}
			f.app = eoMountBlocked(svc, records, &models.User{ID: uuid.New()})

			status, body := f.get(t)
			if status != fiber.StatusOK {
				t.Fatalf("status = %d: %s", status, body)
			}
			if strings.Contains(body, concealed.Reference) {
				t.Fatalf("the concealed blocker is NAMED — the probe's cache collided on the bare id: %s", body)
			}
			var out struct {
				Data []struct {
					Refs   []string `json:"blocking_references"`
					Hidden int      `json:"blocking_hidden_count"`
				} `json:"data"`
			}
			if err := json.Unmarshal([]byte(body), &out); err != nil {
				t.Fatalf("decode %q: %v", body, err)
			}
			if len(out.Data) != 1 {
				t.Fatalf("body = %s, want one transition", body)
			}
			if len(out.Data[0].Refs) != 1 || out.Data[0].Refs[0] != seen.Reference {
				t.Errorf("blocking_references = %v, want only %q: the visible blocker must still be named",
					out.Data[0].Refs, seen.Reference)
			}
			if out.Data[0].Hidden != 1 {
				t.Errorf("blocking_hidden_count = %d, want 1: the concealed blocker is counted", out.Data[0].Hidden)
			}
		})
	}
}

// TestBlockedReasonHidesABlockerInAnUnreadableRegister drives the PER-TYPE
// axis of §7.11, which the body axis above does not reach.
//
// A caller can be entitled to every body a record belongs to and still hold no
// eo:<type_key>:view code on the register it lives in. eoScopeFilter puts
// those codes on every scoped read, including the single-record probe, and the
// repository narrows the query to the types they grant view on. This asserts
// the consequence at the route: a blocker in a register the caller cannot read
// is COUNTED, never NAMED — exactly as one hidden by the body rule is.
func TestBlockedReasonHidesABlockerInAnUnreadableRegister(t *testing.T) {
	const (
		parentKey    = "eo_incoming_correspondence"
		readableKey  = "eo_task"
		forbiddenKey = "eo_security_memo"
	)
	parent := &models.EORecord{ID: uuid.New(), RecordTypeID: uuid.New(), Reference: "IN-2026-0003"}
	readable := models.EORecord{ID: uuid.New(), RecordTypeID: uuid.New(), Reference: "TSK-2026-0011"}
	forbidden := models.EORecord{ID: uuid.New(), RecordTypeID: uuid.New(), Reference: "SEC-2026-0007-SECRET"}

	// EVERY record passes the body rule: all three ids are visible. The only
	// thing that separates them is the caller's per-type view codes, so a
	// route that ignored PermissionCodes would name all three.
	records := &eoFakeRecordRepo{
		anyByID: parent,
		visibleIDs: map[uuid.UUID]bool{
			parent.ID: true, readable.ID: true, forbidden.ID: true,
		},
		typeViewKeys: map[uuid.UUID]string{
			parent.RecordTypeID:    parentKey,
			readable.RecordTypeID:  readableKey,
			forbidden.RecordTypeID: forbiddenKey,
		},
	}
	// The caller reads the letter register and the task register, and holds
	// nothing at all on the security-memo register.
	user := &models.User{ID: uuid.New(), Roles: []models.Role{{Permissions: []models.Permission{
		{Code: models.EOTypePermissionCode(parentKey, models.EOTypePermissionView), IsActive: true},
		{Code: models.EOTypePermissionCode(readableKey, models.EOTypePermissionView), IsActive: true},
	}}}}

	blocked := []models.EORecord{readable, forbidden}
	svc := &eoFakeTransitionService{
		available: []models.WorkflowTransition{
			{ID: uuid.New(), Code: "close", Blocked: true, BlockedBy: blocked},
		},
		executeErr: &services.EOTransitionBlockedError{Code: "close", Blocked: blocked},
	}
	f := &eoBlockedFixture{rec: parent}
	f.app = eoMountBlocked(svc, records, user)

	for _, tc := range []struct {
		name string
		call func(*testing.T) (int, string)
		want int
	}{
		{"available transitions", f.get, fiber.StatusOK},
		{"the refusal", f.post, fiber.StatusConflict},
	} {
		t.Run(tc.name, func(t *testing.T) {
			status, body := tc.call(t)
			if status != tc.want {
				t.Fatalf("status = %d, want %d: %s", status, tc.want, body)
			}
			if strings.Contains(body, forbidden.Reference) || strings.Contains(body, forbidden.ID.String()) {
				t.Fatalf("a blocker in a register the caller holds no view code on is NAMED: %s", body)
			}
			if !strings.Contains(body, readable.Reference) {
				t.Errorf("the blocker the caller CAN read is missing, so the split proves nothing: %s", body)
			}
			if !strings.Contains(body, `"blocking_hidden_count":1`) {
				t.Errorf("body = %s, want blocking_hidden_count 1", body)
			}
		})
	}
}
