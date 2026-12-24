package models

import (
	"strings"
	"time"

	"github.com/google/uuid"
	"gorm.io/datatypes"
	"gorm.io/gorm"
)

// EORecord is one record of any configured type.
//
// Its table is NOT created by AutoMigrate and models.EORecord must never be
// added to that list: eo_records is LIST-partitioned by record_type_id, which
// GORM cannot express, so migrations.MigrateEOPlatform creates it with raw SQL.
// AutoMigrate would create a plain table first and that DDL would then fail
// against an existing relation.
//
// Postgres requires the partition key in the primary key and in every unique
// constraint, so the primary key is composite — (id, record_type_id) — and
// reference is unique per partition only. Global uniqueness of reference rests
// on ValidateReferencePrefix keeping type prefixes from overlapping (§7.7).
//
// No GORM associations are declared here on purpose. First(&rec, id), Preload
// and the association machinery assume a single-column primary key and
// misbehave with a composite one; the record repository queries with explicit
// Where clauses instead (plan decision 3).
//
// The 17 fields every type inherits are real columns, not values keys, because
// they are filtered, joined and sorted on every register screen (§7.7). The
// matrix's attachments field lives in Values.
type EORecord struct {
	ID           uuid.UUID `gorm:"type:uuid;primary_key" json:"id"`
	RecordTypeID uuid.UUID `gorm:"type:uuid;primary_key" json:"record_type_id"`

	Reference string `gorm:"size:100;not null" json:"reference"`
	SubjectAr string `gorm:"size:500;not null" json:"subject_ar"`
	// SubjectEn is the secondary display name and is nullable: the field
	// matrix marks subject_ar Required Yes and subject_en Required No.
	SubjectEn string `gorm:"size:500" json:"subject_en"`

	ParentRecordID *uuid.UUID `gorm:"type:uuid" json:"parent_record_id"`
	StateID        *uuid.UUID `gorm:"type:uuid" json:"state_id"`

	Priority string `gorm:"size:50;not null" json:"priority"`
	// Sensitivity is the field matrix's `classification`, renamed throughout
	// this design because Classification already means the incident taxonomy
	// in this codebase (§7.11). It is captured, displayed and reportable; it
	// does not gate access. Its options are configured on the field def.
	Sensitivity string `gorm:"size:50;not null" json:"sensitivity"`
	Source      string `gorm:"size:100;not null" json:"source"`

	OwningBodyID   *uuid.UUID `gorm:"type:uuid" json:"owning_body_id"`
	AssignedUserID *uuid.UUID `gorm:"type:uuid" json:"assigned_user_id"`

	DueDate  *time.Time `json:"due_date"`
	ClosedAt *time.Time `json:"closed_at"`

	// CreatedByID is a value type, never a pointer: every record has a
	// creator, so the column is NOT NULL.
	CreatedByID uuid.UUID `gorm:"type:uuid;not null" json:"created_by_id"`

	ChangeReason string `gorm:"type:text;not null" json:"change_reason"`
	DelayReason  string `gorm:"type:text;not null" json:"delay_reason"`

	// Values holds the type-specific fields, served by a GIN index.
	// "values" is a Postgres reserved word. GORM quotes it when it builds a
	// statement from this tag, but it will NOT quote it inside a raw fragment:
	// Where(`"values" @> ?`) and Order(`"values"->>'key'`) must quote it by hand.
	Values datatypes.JSON `gorm:"column:values;type:jsonb;not null;default:'{}'::jsonb" json:"values"`

	// DocumentaFolderID is the id of the record's Documenta folder, or "" when
	// it has none. Empty is a legible state, not an error: the column is NOT
	// NULL DEFAULT '', and every record created before its folder existed has
	// an empty one. Nothing may treat "" as a folder id.
	DocumentaFolderID string `gorm:"column:documenta_folder_id;size:100;not null;default:''" json:"documenta_folder_id"`

	Escalated bool `gorm:"-" json:"escalated"`
	Late      bool `gorm:"-" json:"late"`
	Archived  bool `gorm:"-" json:"archived"`

	EditBlocked bool `gorm:"-" json:"edit_blocked"`

	CreateBlocked []string `gorm:"-" json:"create_blocked,omitempty"`

	PlanNeeded bool `gorm:"-" json:"plan_needed,omitempty"`

	CreatedAt time.Time      `json:"created_at"`
	UpdatedAt time.Time      `json:"updated_at"`
	DeletedAt gorm.DeletedAt `gorm:"index" json:"-"`
}

func (EORecord) TableName() string { return "eo_records" }

func (x *EORecord) BeforeCreate(tx *gorm.DB) error {
	if x.ID == uuid.Nil {
		x.ID = uuid.New()
	}
	return nil
}

// EORecordCreateRequest is the payload of the record create pipeline.
//
// Values is keyed by FIELD KEY and spans both kinds of storage: the inherited
// fields that are real columns (subject_ar, priority, due_date, …) and the
// type-specific tail that lives in the values jsonb. Which key goes where is
// the engine's business, not the caller's — a client fills in the form the
// field definitions describe and nothing else. Keys the engine owns
// (reference, state_id, created_by_id, the timestamps) are rejected rather
// than written.
type EORecordCreateRequest struct {
	RecordTypeID   uuid.UUID  `json:"record_type_id"`
	ParentRecordID *uuid.UUID `json:"parent_record_id"`
	// ParentLinkTypeKey names the link type tying this record to its parent.
	// Its rules — derive_deadline_from_parent, cascade_sensitivity — are
	// applied while saving, and the link row is written with it. Empty means
	// the hierarchy is recorded by parent_record_id alone, with no typed link
	// and therefore no link rules.
	ParentLinkTypeKey string         `json:"parent_link_type_key"`
	Values            map[string]any `json:"values"`
}

// EORecordUpdateRequest is a partial edit: keys absent from Values keep their
// stored value. RecordTypeID is required beside the record id because the
// primary key is composite.
type EORecordUpdateRequest struct {
	RecordTypeID uuid.UUID      `json:"record_type_id"`
	Values       map[string]any `json:"values"`
}

// EOTransitionInput is what an actor supplies when running a transition: the
// comment and attachments the transition's requirements ask for, and the
// values of the fields the transition declares as field changes.
//
// Values is keyed by FIELD KEY, like the create and update requests, and only
// keys the transition declares in its FieldChanges may appear: the transition
// modal is a form the configuration describes, not a second edit path around
// the field rules.
type EOTransitionInput struct {
	Comment string `json:"comment"`
	// Attachments are Documenta FILE IDS, and they are STORED: the engine
	// files them into the record's `attachments` values key — the multi_file
	// field every type inherits (§7.12) — after the transition's field
	// changes are applied, so a transition that demands a letter leaves the
	// letter on the record instead of discarding it.
	//
	// The type is []string, not []uuid.UUID, because a Documenta id is an
	// OPAQUE STRING. storage.DocumentaClient takes and returns file ids as
	// strings everywhere, and StubDocumentaClient — what a deployment with
	// DOCUMENTA_ENABLED=false runs — returns storage.StubFileIDPrefix + a
	// uuid, which uuid.Parse rejects outright. Parsing an id into a
	// uuid.UUID would therefore refuse ids Documenta itself handed out, and
	// re-rendering the parsed value would normalise an id the engine does
	// not own. The SHAPE of an id is checked by services.ValidateRecordValues
	// (eo_fields.go), which never calls Documenta: EO Documenta is disabled
	// in the pilot's default deployment, and validation must not depend on
	// that switch.
	Attachments []string       `json:"attachments"`
	Values      map[string]any `json:"values"`
}

// EORecordLink is one typed relationship between two records (spec §7.6).
// Both endpoints carry the record's type because a foreign key referencing a
// partitioned table must name the partition key; the link resolver reads the
// type from the row instead of a second lookup.
type EORecordLink struct {
	ID               uuid.UUID  `gorm:"type:uuid;primary_key" json:"id"`
	FromRecordID     uuid.UUID  `gorm:"type:uuid;not null" json:"from_record_id"`
	FromRecordTypeID uuid.UUID  `gorm:"type:uuid;not null" json:"from_record_type_id"`
	ToRecordID       uuid.UUID  `gorm:"type:uuid;not null" json:"to_record_id"`
	ToRecordTypeID   uuid.UUID  `gorm:"type:uuid;not null" json:"to_record_type_id"`
	LinkTypeKey      string     `gorm:"size:100;not null" json:"link_type_key"`
	CreatedByID      *uuid.UUID `gorm:"type:uuid" json:"created_by_id"`
	CreatedAt        time.Time  `json:"created_at"`
}

func (EORecordLink) TableName() string { return "eo_record_links" }

type EOLinkedRecord struct {
	LinkTypeKey string   `json:"link_type_key"`
	Direction   string   `json:"direction"`
	Record      EORecord `json:"record"`
}

func (x *EORecordLink) BeforeCreate(tx *gorm.DB) error {
	if x.ID == uuid.Nil {
		x.ID = uuid.New()
	}
	return nil
}

// EORecordHistory is the audit trail of one record: transitions and the field
// changes that came with them. It carries the record's type for the same
// reason EORecordLink does.
type EORecordHistory struct {
	ID           uuid.UUID `gorm:"type:uuid;primary_key" json:"id"`
	RecordID     uuid.UUID `gorm:"type:uuid;not null" json:"record_id"`
	RecordTypeID uuid.UUID `gorm:"type:uuid;not null" json:"record_type_id"`

	// TransitionID is nil for a change that was not a configured transition.
	TransitionID *uuid.UUID `gorm:"type:uuid" json:"transition_id"`
	FromStateID  *uuid.UUID `gorm:"type:uuid" json:"from_state_id"`
	ToStateID    *uuid.UUID `gorm:"type:uuid" json:"to_state_id"`

	// PerformedByID is nil for a system action (a timer, an escalation sweep).
	PerformedByID *uuid.UUID `gorm:"type:uuid" json:"performed_by_id"`

	Comment        string         `gorm:"type:text;not null" json:"comment"`
	OldValues      datatypes.JSON `gorm:"type:jsonb;not null;default:'{}'::jsonb" json:"old_values"`
	NewValues      datatypes.JSON `gorm:"type:jsonb;not null;default:'{}'::jsonb" json:"new_values"`
	IsSystemAction bool           `gorm:"not null;default:false" json:"is_system_action"`

	CreatedAt time.Time `json:"created_at"`

	CommentKind string `gorm:"-" json:"-"`
}

func (EORecordHistory) TableName() string { return "eo_record_history" }

func (x *EORecordHistory) BeforeCreate(tx *gorm.DB) error {
	if x.ID == uuid.Nil {
		x.ID = uuid.New()
	}
	return nil
}

// EORecordHistoryEntry is one audit row AS THE API SERVES IT: the trail the
// history view renders, plus the display names its three ids stand for.
//
// IT LISTS ITS FIELDS RATHER THAN EMBEDDING EORecordHistory, and that is the
// point of the type. Embedding served whatever the table happened to hold, so
// the route shipped old_values and new_values — two jsonb diffs nobody asked
// for, no consumer reads, and which are by far the widest thing on it (one
// referral_tree snapshot is about a kilobyte, twice per row, up to
// eoMaxPageLimit rows a page). They are also a second path by which a
// §7.11-restricted record's reference can reach a caller, including values the
// current record no longer shows. An audit payload carries what the audit view
// needs and no more; re-adding a column here is then a deliberate act with a
// use case behind it, not a side effect of a migration. THE COLUMNS STAY in
// EORecordHistory and in the table — this is about what the route serves, not
// what is stored.
//
// It exists because the consumer cannot resolve those ids itself. There is no
// route that turns a user id into a name, and adding one so that a history tab
// could render would be a worse design than resolving the names where the rows
// are already being read. A trail that says "user 3f2a… moved 9b1c… → 7d4e…"
// is unreadable to the officer the record detail page is for.
//
// THE IDS STAY. The names are added BESIDE them, never in place of them: a
// consumer may legitimately key on an id, and dropping one from an audit
// payload would be a lossy change.
//
// The state names follow the bilingual convention the rest of the EO payloads
// already use (WorkflowState, EORecordType): `name` is the primary name and
// `name_ar` its Arabic counterpart, both returned. There is deliberately no
// performed_by_name_ar: models.User has no Arabic name column — the schema
// carries first/middle/last and a username and nothing else — so the field
// would be a third convention standing for data that does not exist.
//
// AN UNRESOLVABLE NAME IS THE EMPTY STRING, never a placeholder sentence, and
// never a reason to blank or drop the row: every id, timestamp and comment is
// still served, and the client renders its own wording in its own language —
// which an English literal baked in here could not do. Three cases reach it,
// and the payload tells them apart:
//
//   - performed_by_id is null and is_system_action is true: a timer or an
//     escalation sweep acted and there is no person to name.
//   - performed_by_id is set but resolves to nobody: the user row was purged.
//     (A merely soft-deleted one still resolves — see the repository.)
//   - from_state_id is null: a create row has no state to come from.
type EORecordHistoryEntry struct {
	ID           uuid.UUID `json:"id"`
	RecordID     uuid.UUID `json:"record_id"`
	RecordTypeID uuid.UUID `json:"record_type_id"`

	TransitionID *uuid.UUID `json:"transition_id"`
	FromStateID  *uuid.UUID `json:"from_state_id"`
	ToStateID    *uuid.UUID `json:"to_state_id"`

	PerformedByID *uuid.UUID `json:"performed_by_id"`

	Comment        string    `json:"comment"`
	IsSystemAction bool      `json:"is_system_action"`
	CreatedAt      time.Time `json:"created_at"`

	PerformedByName string `json:"performed_by_name"`
	FromStateName   string `json:"from_state_name"`
	FromStateNameAr string `json:"from_state_name_ar"`
	ToStateName     string `json:"to_state_name"`
	ToStateNameAr   string `json:"to_state_name_ar"`

	Changes []EOHistoryChange `json:"changes,omitempty"`

	OldValues datatypes.JSON `json:"-"`
	NewValues datatypes.JSON `json:"-"`
}

type EOHistoryChange struct {
	Key     string `json:"key"`
	Label   string `json:"label"`
	LabelAr string `json:"label_ar"`
	Kind    string `json:"kind"`
	Old     any    `json:"old"`
	New     any    `json:"new"`
}

// EOHistoryEntryOf is the ONE place a stored row becomes a served entry.
// Everything the route serves is copied here by name, so a column added to
// EORecordHistory does not appear on the API until someone adds it here on
// purpose — which is exactly the property old_values and new_values were
// shipped for want of.
func EOHistoryEntryOf(h EORecordHistory) EORecordHistoryEntry {
	return EORecordHistoryEntry{
		ID:             h.ID,
		RecordID:       h.RecordID,
		RecordTypeID:   h.RecordTypeID,
		TransitionID:   h.TransitionID,
		FromStateID:    h.FromStateID,
		ToStateID:      h.ToStateID,
		PerformedByID:  h.PerformedByID,
		Comment:        h.Comment,
		IsSystemAction: h.IsSystemAction,
		CreatedAt:      h.CreatedAt,
		OldValues:      h.OldValues,
		NewValues:      h.NewValues,
	}
}

// PersonDisplayName is the one rule for rendering a person as a line of text:
// the name parts that are present, joined by spaces, falling back to the
// username when a user carries no name at all.
//
// It is a package-level function over the four strings rather than a method on
// User so that a caller holding only those columns — the EO history read,
// which selects five columns from `users` and never materialises a User — uses
// the same rule as a caller holding the whole row, instead of writing a second
// one beside it.
func PersonDisplayName(firstName, middleName, lastName, username string) string {
	parts := make([]string, 0, 3)
	for _, p := range []string{firstName, middleName, lastName} {
		if p = strings.TrimSpace(p); p != "" {
			parts = append(parts, p)
		}
	}
	if len(parts) == 0 {
		return strings.TrimSpace(username)
	}
	return strings.Join(parts, " ")
}

// EORecordFilter selects and pages the records of one register (spec §7.7).
//
// The query-tagged fields are client-settable. The json:"-" fields are filled
// by the handler from the authenticated session. They carry query:"-" as well
// as json:"-": json:"-" stops body binding only, and Fiber's QueryParser falls
// back to the Go field name, so without it ?IsAdmin=true would switch
// row-level visibility off. A zero-value filter is the most
// restrictive one: IsAdmin false and an empty VisibleToDepartmentIDs hide every
// record that is restricted to a body (§7.11).
type EORecordFilter struct {
	// Search matches reference, subject_ar and subject_en, case-insensitively.
	Search       string      `query:"search" json:"search" validate:"omitempty,max=200"`
	RecordTypeID []string    `query:"record_type_id" json:"record_type_id" validate:"omitempty,dive,uuid"`
	StateID      []string    `query:"state_id" json:"state_id" validate:"omitempty,dive,uuid"`
	OwningBodyID []string    `query:"owning_body_id" json:"owning_body_id" validate:"omitempty,dive,uuid"`
	DepartmentID []string    `query:"department_id" json:"department_id" validate:"omitempty,dive,uuid"`
	AssignedUser []string    `query:"assigned_user_id" json:"assigned_user_id" validate:"omitempty,dive,uuid"`
	ParentID     *string     `query:"parent_record_id" json:"parent_record_id" validate:"omitempty,uuid"`
	ParentIDs    []uuid.UUID `query:"-" json:"-"`
	Priority     []string    `query:"priority" json:"priority" validate:"omitempty,dive,max=50"`
	Sensitivity  []string    `query:"sensitivity" json:"sensitivity" validate:"omitempty,dive,max=50"`
	Source       []string    `query:"source" json:"source" validate:"omitempty,dive,max=50"`

	// Values filters on type-specific fields: every key must hold the given
	// value (jsonb containment, served by the GIN index). Request body only.
	Values map[string]any `query:"-" json:"values"`

	// The two periods a register is searched by. Request body only.
	CreatedFrom *time.Time `query:"-" json:"created_from"`
	CreatedTo   *time.Time `query:"-" json:"created_to"`
	DueFrom     *time.Time `query:"-" json:"due_from"`
	DueTo       *time.Time `query:"-" json:"due_to"`

	// Set by the tracker list only.
	TrackerStatus      []string `query:"-" json:"-"`
	TrackerBody        []string `query:"-" json:"-"`
	TrackerResponsible []string `query:"-" json:"-"`

	// SortBy is one of the repository's allow-listed keys; any other value is
	// rejected. SortDir is "asc" or "desc" (default desc).
	SortBy  string `query:"sort_by" json:"sort_by" validate:"omitempty,max=50"`
	SortDir string `query:"sort_dir" json:"sort_dir" validate:"omitempty,oneof=asc desc"`
	Page    int    `query:"page" json:"page" validate:"omitempty,min=1"`
	Limit   int    `query:"limit" json:"limit" validate:"omitempty,min=1,max=100"`

	// RecordID narrows the register to ONE record. It is how a single-record
	// read (GET /eo-records/:id) asks the §7.11 visibility rule about that
	// record instead of re-implementing it: the rule lives in exactly one
	// WHERE clause and a second copy would drift. Handler-set only.
	RecordID *uuid.UUID `query:"-" json:"-"`

	// PermissionCodes is every permission code the caller holds, set by the
	// handler from models.User.PermissionCodes. The register restricts itself
	// to the record types those codes grant eo:<type_key>:view on — spec
	// §7.11's per-type mechanism, applied here so that a new endpoint cannot
	// serve the register without it.
	//
	// IT FAILS CLOSED. An empty list is a caller who holds no per-type code,
	// and the register answers EMPTY for them rather than whole: a filter
	// whose absent input means "no restriction" is a filter that every caller
	// who forgets to set it switches off. IsAdmin still bypasses it, as it
	// bypasses row-level visibility.
	PermissionCodes []string `query:"-" json:"-"`

	// Set by the handler. VisibleToDepartmentIDs are the bodies the caller
	// belongs to; UserID is the caller, who always sees records they created;
	// IsAdmin bypasses row-level visibility.
	UserID                 uuid.UUID   `query:"-" json:"-"`
	IsAdmin                bool        `query:"-" json:"-"`
	VisibleToDepartmentIDs []uuid.UUID `query:"-" json:"-"`

	ViewAllClassifications bool `query:"-" json:"-"`

	// ViewAllBodies lifts the row-level body restriction (visible_to) for an
	// oversight caller, on EVERY path that builds this filter, including the
	// ones that locate a record for update, transition or delete (not only
	// reads). It is set by the handler from the caller's own
	// permission codes (models.EOCanViewAllBodies) and nowhere else.
	//
	// IT COMPOSES WITH THE PER-TYPE GATE; it does not replace it. It is
	// consulted ONLY by applyEORecordVisibility. applyEORecordTypePermissions
	// still restricts the register to the types the caller holds a view code
	// on, so this widens nothing across registers. The zero value is the
	// restrictive one.
	ViewAllBodies bool `query:"-" json:"-"`
}

type EORecordTreeNode struct {
	ID               uuid.UUID          `json:"id"`
	Reference        string             `json:"reference"`
	RecordTypeID     uuid.UUID          `json:"record_type_id"`
	RecordTypeKey    string             `json:"record_type_key"`
	RecordTypeName   string             `json:"record_type_name"`
	RecordTypeNameAr string             `json:"record_type_name_ar"`
	ParentRecordID   *uuid.UUID         `json:"parent_record_id"`
	SubjectAr        string             `json:"subject_ar"`
	SubjectEn        string             `json:"subject_en"`
	StateID          *uuid.UUID         `json:"state_id"`
	StateName        string             `json:"state_name"`
	StateNameAr      string             `json:"state_name_ar"`
	Priority         string             `json:"priority"`
	Sensitivity      string             `json:"sensitivity"`
	OwningBodyID     *uuid.UUID         `json:"owning_body_id"`
	AssignedUserID   *uuid.UUID         `json:"assigned_user_id"`
	Body             *EOTrackerBody     `json:"body"`
	Responsible      *EOTrackerPerson   `json:"responsible"`
	DueDate          *time.Time         `json:"due_date"`
	ClosedAt         *time.Time         `json:"closed_at"`
	CompletionRate   *float64           `json:"completion_rate"`
	Depth            int                `json:"depth"`
	Children         []EORecordTreeNode `json:"children"`
}

type EORecordTree struct {
	Root       EORecordTreeNode `json:"root"`
	TotalNodes int              `json:"total_nodes"`
	MaxDepth   int              `json:"max_depth"`
	Truncated  bool             `json:"truncated"`
}

type EOTrackerPerson struct {
	ID   uuid.UUID `json:"id"`
	Name string    `json:"name"`
}

type EOTrackerBody struct {
	ID     uuid.UUID `json:"id"`
	Name   string    `json:"name"`
	NameAr string    `json:"name_ar"`
}

type EOTrackerItem struct {
	ID             uuid.UUID        `json:"id"`
	Reference      string           `json:"reference"`
	RecordTypeKey  string           `json:"record_type_key"`
	SubjectAr      string           `json:"subject_ar"`
	SubjectEn      string           `json:"subject_en"`
	Description    string           `json:"description"`
	StateID        *uuid.UUID       `json:"state_id"`
	StateCode      string           `json:"state_code"`
	StateName      string           `json:"state_name"`
	StateNameAr    string           `json:"state_name_ar"`
	Body           *EOTrackerBody   `json:"body"`
	Responsible    *EOTrackerPerson `json:"responsible"`
	StartDate      *string          `json:"start_date"`
	DueDate        *time.Time       `json:"due_date"`
	ClosedAt       *time.Time       `json:"closed_at"`
	CompletionRate *float64         `json:"completion_rate"`
	Overdue        bool             `json:"overdue"`
	Tasks          []EOTrackerItem  `json:"tasks,omitempty"`
}

type EOTrackerStage struct {
	ID          uuid.UUID       `json:"id"`
	Reference   string          `json:"reference"`
	Order       int             `json:"order"`
	Stage       string          `json:"stage"`
	Weeks       *float64        `json:"weeks"`
	Output      string          `json:"output"`
	Body        *EOTrackerBody  `json:"body"`
	StartDate   *string         `json:"start_date"`
	EndDate     *string         `json:"end_date"`
	Assignments []EOTrackerItem `json:"assignments"`
}

type EOTrackerPlan struct {
	ID           uuid.UUID        `json:"id"`
	Reference    string           `json:"reference"`
	StateCode    string           `json:"state_code"`
	StateName    string           `json:"state_name"`
	StateNameAr  string           `json:"state_name_ar"`
	Approved     bool             `json:"approved"`
	PlanStart    *string          `json:"plan_start"`
	PlanEnd      *string          `json:"plan_end"`
	ApprovedBy   *EOTrackerPerson `json:"approved_by"`
	ApprovalDate *string          `json:"approval_date"`
}

type EOTrackerSummary struct {
	Assignments        int `json:"assignments"`
	Tasks              int `json:"tasks"`
	ClosedTasks        int `json:"closed_tasks"`
	OverdueTasks       int `json:"overdue_tasks"`
	OverdueAssignments int `json:"overdue_assignments"`
}

type EOExecutionTracker struct {
	Record                  EOTrackerItem    `json:"record"`
	Plan                    *EOTrackerPlan   `json:"plan"`
	Stages                  []EOTrackerStage `json:"stages"`
	AssignmentsWithoutStage []EOTrackerItem  `json:"assignments_without_stage"`
	DirectTasks             []EOTrackerItem  `json:"direct_tasks"`
	Summary                 EOTrackerSummary `json:"summary"`
	Truncated               bool             `json:"truncated"`
}

// EOTrackerFilter is the query of GET /eo-records/tracker, besides page, limit and search.
type EOTrackerFilter struct {
	Status        []string `query:"status" validate:"omitempty,dive,oneof=not_started in_progress overdue done"`
	RecordTypeKey []string `query:"record_type_key" validate:"omitempty,dive,oneof=eo_assignment eo_task"`
	BodyID        []string `query:"body_id" validate:"omitempty,dive,uuid"`
	ResponsibleID []string `query:"responsible_id" validate:"omitempty,dive,uuid"`
	DueFrom       string   `query:"due_from" validate:"omitempty,datetime=2006-01-02"`
	DueTo         string   `query:"due_to" validate:"omitempty,datetime=2006-01-02"`
}

type EOTrackerSource struct {
	RecordID   uuid.UUID `json:"record_id"`
	Reference  string    `json:"reference"`
	TypeKey    string    `json:"type_key"`
	TypeName   string    `json:"type_name"`
	TypeNameAr string    `json:"type_name_ar"`
}

type EOTrackerStageRef struct {
	ID    uuid.UUID `json:"id"`
	Order int       `json:"order"`
	Name  string    `json:"name"`
}

type EOTrackerRow struct {
	EOTrackerItem
	RecordTypeName   string             `json:"record_type_name"`
	RecordTypeNameAr string             `json:"record_type_name_ar"`
	Stage            *EOTrackerStageRef `json:"stage"`
	ComesFrom        *EOTrackerSource   `json:"comes_from"`
	Status           string             `json:"status"`
}
