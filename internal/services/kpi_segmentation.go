package services

import (
	"context"
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"

	"github.com/automax/backend/internal/models"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

// KPI Segmentation (CR "KPI Segmentation" V0.1, Jira FR-01..FR-09).
//
// A segment divides the Actual of one metric of a KPI for one quarter between
// the segments of a dimension (Department by default). Agreed rules:
//
//   - The Actual split is the metric's, not the KPI's: a KPI has no single
//     Actual, only a weighted composite score (C1).
//   - Quarterly metrics use their own qN Actual. Monthly metrics use the
//     quarter's three months, combined the way the metric aggregates entries
//     (AggregateEntries), and only once all three months have an approved
//     Actual. PARTIAL-QUARTER: with AllowPartialQuarter, from whichever
//     months are approved so far. Half-yearly, annual and ad hoc metrics
//     cannot be segmented (C2).
//   - Every calculation type can be segmented: the Actual itself is divided,
//     so 80% may be split 40% + 25% + 15% (C3, client answer).
//   - Only the unscoped Actual (no organization) is divided, as in the
//     annual rollup.
//   - Within one dimension the segments total at most the Actual. A save
//     that does not raise the total is always allowed, so a split left over
//     the Actual after the Actual dropped can still be corrected.

// Reasons a metric's quarter Actual cannot be segmented.
const (
	SegmentActualUnsupportedFrequency = "unsupported_frequency"
	SegmentActualIncompleteQuarter    = "incomplete_quarter"
	SegmentActualNoActual             = "no_actual"
	SegmentActualNegative             = "negative_actual"
	SegmentActualNoMetric             = "no_metric"
	// SEG-MONTH: a month was chosen but the metric has no monthly values
	// (quarterly metric: one value per quarter).
	SegmentActualNoMonthlyValues = "no_monthly_values" // SEG-MONTH; replaced by SegmentActualPeriodTooShort (SEG-PERIOD)
)

// Allocation states of a split, as shown on the status line.
const (
	SegmentStatusRemaining   = "remaining"
	SegmentStatusFull        = "full"
	SegmentStatusOver        = "over"
	SegmentStatusUnavailable = "unavailable"
)

// PARTIAL-QUARTER (CR change, 2026-12-16): AllowPartialQuarter lets a
// monthly metric's quarter be segmented from whichever of its three months
// are approved so far (Jan 50 + Mar 30 = 80; a later Feb 20 makes it 100,
// leaving 20 unallocated). The Actual can also drop as months arrive (an
// Average metric, an edited month): the split then shows as "over" and only
// saves that lower its total are allowed, as before.
// To revert to the original rule (all three months approved), set this to
// false; every related change is tagged PARTIAL-QUARTER
// (grep -rn PARTIAL-QUARTER) and can be removed.
const AllowPartialQuarter = true

// segmentPrecision is the number of decimals totals are compared at, so
// 33.33 + 33.33 + 33.34 against 100 is not rejected by float error.
const segmentPrecision = 6

// SegmentationActual is a metric's Actual for one quarter, as available for
// segmentation.
type SegmentationActual struct {
	Available bool     `json:"available"`
	Actual    *float64 `json:"actual"`
	// Reason says why Available is false (SegmentActual* constants).
	Reason    string `json:"reason,omitempty"`
	Frequency string `json:"frequency"`
	// ApprovedPeriods / RequiredPeriods count the periods of the quarter that
	// have an approved Actual (3 months for a monthly metric, 1 otherwise).
	ApprovedPeriods int `json:"approved_periods"`
	RequiredPeriods int `json:"required_periods"`
	// PARTIAL-QUARTER: Partial is true when the Actual is available but built
	// from fewer than RequiredPeriods months; Periods lists the approved
	// period codes it was built from, in order (e.g. ["jan","mar"]).
	Partial bool     `json:"partial"`
	Periods []string `json:"periods"`
	// SEG-PERIOD: the metric's own period type (month / quarter / half /
	// year): the unit of ApprovedPeriods and RequiredPeriods.
	PeriodUnit string `json:"period_unit"`
}

// QuarterMonthCodes returns the bare month period codes of quarter (1-4).
func QuarterMonthCodes(quarter int) []string {
	if quarter < 1 || quarter > 4 {
		return nil
	}
	start := (quarter - 1) * 3
	return append([]string{}, monthPeriodCodes[start:start+3]...)
}

// MonthInQuarter reports whether month (1-12) falls in quarter (1-4).
// SEG-MONTH.
func MonthInQuarter(month, quarter int) bool {
	return month >= 1 && month <= 12 && (month-1)/3+1 == quarter
}

// SegmentationPeriodCodes lists the entry period codes that make up a
// quarter for a metric of the given reporting frequency, or nil when a metric
// of that frequency cannot be segmented by quarter.
func SegmentationPeriodCodes(frequency string, quarter int) []string {
	if quarter < 1 || quarter > 4 {
		return nil
	}
	switch NormalizeFrequency(frequency) {
	case models.KPIFrequencyMonthly:
		return QuarterMonthCodes(quarter)
	case models.KPIFrequencyQuarterly:
		return []string{fmt.Sprintf("q%d", quarter)}
	}
	return nil
}

// ResolveSegmentationActual works out the Actual of metric (of the KPI kpiID/
// kpiType/kpiCode) for year and period that its segments may divide.
// SEG-PERIOD: period is a period code (month, quarter, half-year or
// "annual"); the metric's entries inside it are combined the way the metric
// aggregates entries. Was (year, quarter, month int) under SEG-MONTH.
func ResolveSegmentationActual(db *gorm.DB, metric *models.KpiMetric, kpiID uuid.UUID, kpiType, kpiCode string, year int, period string) SegmentationActual {
	frequency := NormalizeFrequency(MetricFrequency(db, metric, kpiCode, kpiType))
	result := SegmentationActual{Frequency: frequency, PeriodUnit: FrequencyPeriodType(frequency)}

	period = NormalizeSegmentPeriod(period)
	if result.PeriodUnit == "" {
		result.Reason = SegmentActualUnsupportedFrequency
		return result
	}
	codes := SegmentEntryCodes(frequency, period)
	if len(codes) == 0 {
		result.Reason = SegmentActualPeriodTooShort
		return result
	}
	result.RequiredPeriods = len(codes)

	// An annual entry may be recorded as "annual" or as the year ("2026").
	query := codes
	if result.PeriodUnit == SegPeriodYear {
		query = []string{"annual", strconv.Itoa(year)}
	}
	var entries []models.KpiEntry
	db.Where("kpi_id = ? AND kpi_type = ? AND metric_id = ? AND reporting_year = ? AND lower(period_code) IN ? AND status = ? AND organization_id IS NULL",
		kpiID, kpiType, metric.ID, year, query, models.KpiEntryStatusApproved).
		Order(entryChronologicalOrder).Find(&entries)

	approved := map[string]bool{}
	for _, e := range entries {
		c := strings.ToLower(e.PeriodCode)
		if result.PeriodUnit == SegPeriodYear {
			c = "annual"
		}
		approved[c] = true
	}
	result.ApprovedPeriods = len(approved)
	// PARTIAL-QUARTER: the approved months the Actual is built from, in
	// quarter order.
	result.Periods = []string{}
	for _, c := range codes {
		if approved[c] {
			result.Periods = append(result.Periods, c)
		}
	}

	return evaluateSegmentationActual(result, AggregateEntries(metric, entries))
}

// evaluateSegmentationActual finishes ResolveSegmentationActual from the
// approved period count and the aggregated entries (split out for tests).
func evaluateSegmentationActual(result SegmentationActual, rollup MetricPeriodRollup) SegmentationActual {
	if result.ApprovedPeriods == 0 || !rollup.HasData || rollup.Actual == nil {
		result.Reason = SegmentActualNoActual
		return result
	}
	if result.ApprovedPeriods < result.RequiredPeriods {
		// PARTIAL-QUARTER: with AllowPartialQuarter the months approved so
		// far are used and the Actual is marked Partial. Original rule (when
		// reverting, keep only the two lines in the else branch):
		if AllowPartialQuarter {
			result.Partial = true
		} else {
			result.Reason = SegmentActualIncompleteQuarter
			return result
		}
	}
	actual := *rollup.Actual
	result.Actual = &actual
	if roundSegment(actual) < 0 {
		result.Reason = SegmentActualNegative
		return result
	}
	result.Available = true
	return result
}

func roundSegment(v float64) float64 {
	p := math.Pow(10, segmentPrecision)
	return math.Round(v*p) / p
}

// SegmentAllocation is the allocation state of one split.
type SegmentAllocation struct {
	Allocated float64 `json:"allocated"`
	// Remaining is Actual - Allocated (negative when over); nil when the
	// Actual is not available.
	Remaining *float64 `json:"remaining"`
	Status    string   `json:"status"`
}

// AllocationStatus compares the segments' total with the Actual.
func AllocationStatus(actual SegmentationActual, allocated float64) SegmentAllocation {
	allocated = roundSegment(allocated)
	out := SegmentAllocation{Allocated: allocated, Status: SegmentStatusUnavailable}
	if actual.Actual == nil {
		return out
	}
	remaining := roundSegment(*actual.Actual - allocated)
	out.Remaining = &remaining
	switch {
	case remaining > 0:
		out.Status = SegmentStatusRemaining
	case remaining == 0:
		out.Status = SegmentStatusFull
	default:
		out.Status = SegmentStatusOver
	}
	return out
}

// SegmentShare is a segment's share of the Actual in percent, nil when the
// Actual is not available or is zero.
func SegmentShare(actual SegmentationActual, segmentActual float64) *float64 {
	if actual.Actual == nil || roundSegment(*actual.Actual) == 0 {
		return nil
	}
	share := roundSegment(segmentActual / *actual.Actual * 100)
	return &share
}

// ErrSegmentAllocationExceeded: the segments would total more than the Actual.
type ErrSegmentAllocationExceeded struct {
	Actual    float64
	Allocated float64
	Over      float64
}

func (e *ErrSegmentAllocationExceeded) Error() string {
	return fmt.Sprintf("segments total %v, %v over the Actual of %v", e.Allocated, e.Over, e.Actual)
}

// ErrSegmentActualUnavailable: the metric's quarter Actual cannot be divided.
type ErrSegmentActualUnavailable struct {
	Actual SegmentationActual
}

func (e *ErrSegmentActualUnavailable) Error() string {
	return "the metric's Actual for this quarter is not available for segmentation: " + e.Actual.Reason
}

var (
	ErrSegmentNotFound        = errors.New("segment not found")
	ErrSegmentVersionConflict = errors.New("segment was changed by someone else")
	ErrSegmentDuplicate       = errors.New("duplicate segment")
	ErrSegmentMetricMismatch  = errors.New("metric does not belong to this KPI")
)

// CheckSegmentAllocation decides whether a split may change from currentTotal
// to newTotal. A change that does not raise the total is always allowed (it
// can only bring an over-allocated split back within the Actual); any other
// change needs an available Actual of at least newTotal.
func CheckSegmentAllocation(actual SegmentationActual, currentTotal, newTotal float64) error {
	currentTotal, newTotal = roundSegment(currentTotal), roundSegment(newTotal)
	if newTotal <= currentTotal {
		return nil
	}
	if !actual.Available || actual.Actual == nil {
		return &ErrSegmentActualUnavailable{Actual: actual}
	}
	limit := roundSegment(*actual.Actual)
	if newTotal > limit {
		return &ErrSegmentAllocationExceeded{Actual: limit, Allocated: newTotal, Over: roundSegment(newTotal - limit)}
	}
	return nil
}

// SEG-EXACT: ErrSegmentAllocationNotEqual — the segments of a saved split
// must total exactly the metric Actual (CR rule: no partial, no over).
type ErrSegmentAllocationNotEqual struct {
	Actual    float64
	Allocated float64
	Remaining float64 // Actual - Allocated; negative when over
}

func (e *ErrSegmentAllocationNotEqual) Error() string {
	return fmt.Sprintf("segments total %v, the Actual is %v: they must be equal", e.Allocated, e.Actual)
}

// SEG-EXACT: CheckSegmentAllocationExact allows a split only when its total
// is at most the available Actual — never over, even when the change lowers
// an already-over total (unlike CheckSegmentAllocation). An empty split (newTotal 0 with no segments)
// is always allowed so a split can be cleared.
// Revert: call CheckSegmentAllocation instead (see saveSegmentSplit).
//
// SEG-LIMIT: limitTotal false ("Limit total to the metric Actual"
// unticked) allows a total above the Actual. An approved Actual is still
// required.
func CheckSegmentAllocationExact(actual SegmentationActual, segments int, newTotal float64, limitTotal bool) error {
	newTotal = roundSegment(newTotal)
	if segments == 0 {
		return nil
	}
	if !actual.Available || actual.Actual == nil {
		return &ErrSegmentActualUnavailable{Actual: actual}
	}
	limit := roundSegment(*actual.Actual)
	if limitTotal && newTotal > limit { // SEG-LIMIT
		return &ErrSegmentAllocationExceeded{Actual: limit, Allocated: newTotal, Over: roundSegment(newTotal - limit)}
	}
	// SEG-EXACT v2 (user: "equal and less than equal both allow"): a total
	// below the Actual is allowed too. To require an exact total again,
	// uncomment:
	// if newTotal != limit {
	// 	return &ErrSegmentAllocationNotEqual{Actual: limit, Allocated: newTotal, Remaining: roundSegment(limit - newTotal)}
	// }
	return nil
}

// SegmentKey identifies one split: the segments of one dimension dividing
// one metric's Actual for one quarter.
type SegmentKey struct {
	KpiCode       string
	KpiType       string
	MetricID      uuid.UUID
	Year          int
	PeriodCode    string // SEG-PERIOD: "feb", "q1", "h1", "annual" (was Quarter + Month)
	DimensionName string
}

func (k SegmentKey) lockKey() string {
	// SEG-PERIOD: the period code identifies the period (was quarter|month).
	return fmt.Sprintf("kpi_segmentation|%s|%s|%s|%d|%s|%s",
		k.KpiType, k.KpiCode, k.MetricID, k.Year, k.PeriodCode, strings.ToLower(strings.TrimSpace(k.DimensionName)))
}

// SegmentDraft is a segment as a save wants it to be. ID is nil for a new
// segment; Version is the version the client read, checked for existing ones.
type SegmentDraft struct {
	ID           *uuid.UUID
	Version      int
	SegmentName  string
	Zone         string
	DepartmentID *uuid.UUID
	Actual       float64
}

// DraftOf turns a saved segment into an unchanged draft.
func DraftOf(s models.KpiSegmentation) SegmentDraft {
	id := s.ID
	return SegmentDraft{ID: &id, Version: s.Version, SegmentName: s.SegmentName, Zone: s.Zone, DepartmentID: s.DepartmentID, Actual: s.Actual}
}

// SegmentSaveResult is a split after a save.
type SegmentSaveResult struct {
	Segments   []models.KpiSegmentation
	Created    []models.KpiSegmentation
	Updated    []SegmentChange
	Deleted    []models.KpiSegmentation
	Actual     SegmentationActual
	Allocation SegmentAllocation
}

// SegmentChange is an updated segment before and after the save.
type SegmentChange struct {
	Before models.KpiSegmentation
	After  models.KpiSegmentation
}

// SaveSegmentSplit changes the split of key in one transaction. mutate gets
// the split's current segments and returns every segment the split should
// have afterwards; existing segments it leaves out are deleted. The split is
// locked (advisory transaction lock) while totals are checked, so concurrent
// saves cannot together push it over the Actual.
func SaveSegmentSplit(ctx context.Context, db *gorm.DB, key SegmentKey, metric *models.KpiMetric, kpiID uuid.UUID, userID *uuid.UUID,
	mutate func(existing []models.KpiSegmentation) ([]SegmentDraft, error)) (*SegmentSaveResult, error) {
	return saveSegmentSplit(ctx, db, key, metric, kpiID, userID, false, true, mutate)
}

// SEG-EXACT: SaveSegmentSplitExact is SaveSegmentSplit for the Add/Edit
// Segment dialog: the split is saved only when its segments total at most
// the metric Actual (or it has no segments left).
// Revert: have SaveSegmentationSplit call SaveSegmentSplit again.
// SEG-LIMIT: limitTotal false lets the total go above the Actual.
func SaveSegmentSplitExact(ctx context.Context, db *gorm.DB, key SegmentKey, metric *models.KpiMetric, kpiID uuid.UUID, userID *uuid.UUID,
	limitTotal bool, mutate func(existing []models.KpiSegmentation) ([]SegmentDraft, error)) (*SegmentSaveResult, error) {
	return saveSegmentSplit(ctx, db, key, metric, kpiID, userID, true, limitTotal, mutate)
}

func saveSegmentSplit(ctx context.Context, db *gorm.DB, key SegmentKey, metric *models.KpiMetric, kpiID uuid.UUID, userID *uuid.UUID,
	exact, limitTotal bool, mutate func(existing []models.KpiSegmentation) ([]SegmentDraft, error)) (*SegmentSaveResult, error) {

	result := &SegmentSaveResult{}
	err := db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Exec("SELECT pg_advisory_xact_lock(hashtext(?))", key.lockKey()).Error; err != nil {
			return err
		}

		var existing []models.KpiSegmentation
		if err := tx.Where("kpi_type = ? AND kpi_code = ? AND metric_id = ? AND year = ? AND period_code = ? AND lower(dimension_name) = lower(?)",
			key.KpiType, key.KpiCode, key.MetricID, key.Year, key.PeriodCode, key.DimensionName). // SEG-PERIOD: period_code (was quarter + month)
			Order("created_at ASC").Find(&existing).Error; err != nil {
			return err
		}

		drafts, err := mutate(existing)
		if err != nil {
			return err
		}
		if err := validateSegmentDrafts(existing, drafts); err != nil {
			return err
		}

		var currentTotal, newTotal float64
		for _, s := range existing {
			currentTotal += s.Actual
		}
		for _, d := range drafts {
			newTotal += d.Actual
		}

		result.Actual = ResolveSegmentationActual(tx, metric, kpiID, key.KpiType, key.KpiCode, key.Year, key.PeriodCode) // SEG-PERIOD
		check := CheckSegmentAllocation(result.Actual, currentTotal, newTotal)
		if exact { // SEG-EXACT
			check = CheckSegmentAllocationExact(result.Actual, len(drafts), newTotal, limitTotal) // SEG-LIMIT
		}
		if err := check; err != nil {
			return err
		}

		byID := make(map[uuid.UUID]models.KpiSegmentation, len(existing))
		for _, s := range existing {
			byID[s.ID] = s
		}
		kept := map[uuid.UUID]bool{}
		for _, d := range drafts {
			if d.ID != nil {
				kept[*d.ID] = true
			}
		}
		metricID := key.MetricID

		// Order matters for the unique (name, zone) index, which Postgres
		// checks row by row: deletes first (so a removed name can be added
		// again in the same save), then renamed rows move to a temporary
		// name (so two rows can swap names), then updates, then creates.
		for _, s := range existing {
			if kept[s.ID] {
				continue
			}
			if err := tx.Delete(&models.KpiSegmentation{}, "id = ?", s.ID).Error; err != nil {
				return err
			}
			result.Deleted = append(result.Deleted, s)
		}

		type pending struct{ before, after models.KpiSegmentation }
		var updates []pending
		for _, d := range drafts {
			if d.ID == nil {
				continue
			}
			before := byID[*d.ID]
			after := before
			after.SegmentName = strings.TrimSpace(d.SegmentName)
			after.Zone = strings.TrimSpace(d.Zone)
			after.DepartmentID = d.DepartmentID
			after.Actual = d.Actual
			if segmentUnchanged(before, after) {
				continue
			}
			if !strings.EqualFold(before.SegmentName, after.SegmentName) || !strings.EqualFold(before.Zone, after.Zone) {
				res := tx.Model(&models.KpiSegmentation{}).
					Where("id = ? AND version = ?", before.ID, before.Version).
					Update("segment_name", "~renaming~"+before.ID.String())
				if res.Error != nil {
					return res.Error
				}
				if res.RowsAffected == 0 {
					return ErrSegmentVersionConflict
				}
			}
			updates = append(updates, pending{before, after})
		}

		for _, u := range updates {
			before, after := u.before, u.after
			after.Version = before.Version + 1
			after.UpdatedByID = userID
			res := tx.Model(&models.KpiSegmentation{}).
				Where("id = ? AND version = ?", before.ID, before.Version).
				Updates(map[string]interface{}{
					"segment_name":  after.SegmentName,
					"zone":          after.Zone,
					"department_id": after.DepartmentID,
					"actual":        after.Actual,
					"version":       after.Version,
					"updated_by_id": userID,
				})
			if res.Error != nil {
				return res.Error
			}
			if res.RowsAffected == 0 {
				return ErrSegmentVersionConflict
			}
			result.Updated = append(result.Updated, SegmentChange{Before: before, After: after})
		}

		for _, d := range drafts {
			if d.ID != nil {
				continue
			}
			quarter, month := SegmentPeriodQuarterMonth(key.PeriodCode) // SEG-PERIOD: legacy columns kept filled
			row := models.KpiSegmentation{
				KpiCode: key.KpiCode, KpiType: key.KpiType, MetricID: &metricID,
				Year: key.Year, PeriodCode: key.PeriodCode, Quarter: quarter, Month: month, DimensionName: key.DimensionName, // SEG-PERIOD
				SegmentName: strings.TrimSpace(d.SegmentName), Zone: strings.TrimSpace(d.Zone),
				DepartmentID: d.DepartmentID, Actual: d.Actual, Version: 1,
				CreatedByID: userID, UpdatedByID: userID,
			}
			if err := tx.Create(&row).Error; err != nil {
				return err
			}
			result.Created = append(result.Created, row)
		}

		if err := tx.Preload("Department").
			Where("kpi_type = ? AND kpi_code = ? AND metric_id = ? AND year = ? AND period_code = ? AND lower(dimension_name) = lower(?)",
				key.KpiType, key.KpiCode, key.MetricID, key.Year, key.PeriodCode, key.DimensionName). // SEG-PERIOD: period_code (was quarter + month)
			Order("created_at ASC").Find(&result.Segments).Error; err != nil {
			return err
		}
		var total float64
		for _, s := range result.Segments {
			total += s.Actual
		}
		result.Allocation = AllocationStatus(result.Actual, total)
		return nil
	})
	if err != nil {
		if isUniqueViolation(err) {
			return nil, ErrSegmentDuplicate
		}
		return nil, err
	}
	return result, nil
}

func segmentUnchanged(a, b models.KpiSegmentation) bool {
	sameDept := (a.DepartmentID == nil && b.DepartmentID == nil) ||
		(a.DepartmentID != nil && b.DepartmentID != nil && *a.DepartmentID == *b.DepartmentID)
	return a.SegmentName == b.SegmentName && a.Zone == b.Zone && sameDept && a.Actual == b.Actual
}

// validateSegmentDrafts checks the drafts of one split: existing IDs only,
// each at most once and at the version read (required), non-negative values, and no two
// segments with the same name and zone.
func validateSegmentDrafts(existing []models.KpiSegmentation, drafts []SegmentDraft) error {
	versions := make(map[uuid.UUID]int, len(existing))
	for _, s := range existing {
		versions[s.ID] = s.Version
	}
	seenIDs := map[uuid.UUID]bool{}
	seenNames := map[string]bool{}
	for _, d := range drafts {
		if strings.TrimSpace(d.SegmentName) == "" || d.Actual < 0 || math.IsNaN(d.Actual) || math.IsInf(d.Actual, 0) {
			return ErrSegmentInvalid
		}
		if d.ID != nil {
			version, ok := versions[*d.ID]
			if !ok || seenIDs[*d.ID] {
				return ErrSegmentNotFound
			}
			// An existing segment must carry the version the client read, so
			// a save never silently overwrites someone else's change.
			if d.Version != version {
				return ErrSegmentVersionConflict
			}
			seenIDs[*d.ID] = true
		}
		name := strings.ToLower(strings.TrimSpace(d.SegmentName)) + "|" + strings.ToLower(strings.TrimSpace(d.Zone))
		if seenNames[name] {
			return ErrSegmentDuplicate
		}
		seenNames[name] = true
	}
	return nil
}

// ErrSegmentInvalid: a segment without a name or with a negative Actual.
var ErrSegmentInvalid = errors.New("a segment needs a name and an Actual of 0 or more")

func isUniqueViolation(err error) bool {
	return err != nil && (strings.Contains(err.Error(), "SQLSTATE 23505") || strings.Contains(err.Error(), "duplicate key value"))
}
