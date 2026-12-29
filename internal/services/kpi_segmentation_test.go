package services

import (
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/automax/backend/internal/models"
	"github.com/google/uuid"
)

func available(v float64) SegmentationActual {
	return SegmentationActual{Available: true, Actual: &v, RequiredPeriods: 1, ApprovedPeriods: 1}
}

func TestSegmentationPeriodCodes(t *testing.T) {
	cases := []struct {
		freq    string
		quarter int
		want    []string
	}{
		{"monthly", 1, []string{"jan", "feb", "mar"}},
		{"Monthly", 4, []string{"oct", "nov", "dec"}},
		{"quarterly", 3, []string{"q3"}},
		{"Quarterly", 2, []string{"q2"}},
		{"semi_annual", 1, nil},
		{"Semiannual", 1, nil},
		{"annually", 1, nil},
		{"Ad Hoc", 1, nil},
		{"", 1, nil},
		{"monthly", 0, nil},
		{"monthly", 5, nil},
	}
	for _, tc := range cases {
		if got := SegmentationPeriodCodes(tc.freq, tc.quarter); !reflect.DeepEqual(got, tc.want) {
			t.Errorf("SegmentationPeriodCodes(%q, %d) = %v, want %v", tc.freq, tc.quarter, got, tc.want)
		}
	}
}

func TestCheckSegmentAllocation(t *testing.T) {
	// Within the Actual, equal to it, or below it: allowed.
	for _, total := range []float64{0, 50, 110} {
		if err := CheckSegmentAllocation(available(110), 0, total); err != nil {
			t.Errorf("total %v of 110: unexpected error %v", total, err)
		}
	}

	// Float error must not reject an exact split.
	if err := CheckSegmentAllocation(available(100), 0, 33.33+33.33+33.34); err != nil {
		t.Errorf("33.33+33.33+33.34 of 100: unexpected error %v", err)
	}

	// Percentage metric split as the client asked: 40 + 25 + 15 of 80.
	if err := CheckSegmentAllocation(available(80), 0, 40+25+15); err != nil {
		t.Errorf("80%% split: unexpected error %v", err)
	}

	// Over the Actual: rejected with the over amount.
	err := CheckSegmentAllocation(available(110), 100, 120)
	var exceeded *ErrSegmentAllocationExceeded
	if !errors.As(err, &exceeded) {
		t.Fatalf("total 120 of 110: want ErrSegmentAllocationExceeded, got %v", err)
	}
	if exceeded.Over != 10 || exceeded.Actual != 110 || exceeded.Allocated != 120 {
		t.Errorf("exceeded = %+v", exceeded)
	}

	// The Actual dropped to 104 while the segments total 124: lowering the
	// total (even if still over) and deleting are allowed, raising is not.
	if err := CheckSegmentAllocation(available(104), 124, 114); err != nil {
		t.Errorf("reducing an over-allocated split: unexpected error %v", err)
	}
	if err := CheckSegmentAllocation(available(104), 124, 124); err != nil {
		t.Errorf("renaming in an over-allocated split: unexpected error %v", err)
	}
	if err := CheckSegmentAllocation(available(104), 124, 125); !errors.As(err, &exceeded) {
		t.Errorf("raising an over-allocated split: want ErrSegmentAllocationExceeded, got %v", err)
	}

	// No Actual: only changes that do not raise the total.
	none := SegmentationActual{Reason: SegmentActualIncompleteQuarter, RequiredPeriods: 3, ApprovedPeriods: 2}
	var unavailable *ErrSegmentActualUnavailable
	if err := CheckSegmentAllocation(none, 0, 10); !errors.As(err, &unavailable) {
		t.Errorf("adding without an Actual: want ErrSegmentActualUnavailable, got %v", err)
	}
	if err := CheckSegmentAllocation(none, 10, 0); err != nil {
		t.Errorf("deleting without an Actual: unexpected error %v", err)
	}
}

func TestAllocationStatus(t *testing.T) {
	cases := []struct {
		actual    SegmentationActual
		allocated float64
		status    string
		remaining *float64
	}{
		{available(110), 85, SegmentStatusRemaining, ptr(25)},
		{available(110), 110, SegmentStatusFull, ptr(0)},
		{available(100), 33.33 + 33.33 + 33.34, SegmentStatusFull, ptr(0)},
		{available(104), 124, SegmentStatusOver, ptr(-20)},
		{SegmentationActual{Reason: SegmentActualNoActual}, 10, SegmentStatusUnavailable, nil},
	}
	for _, tc := range cases {
		got := AllocationStatus(tc.actual, tc.allocated)
		if got.Status != tc.status {
			t.Errorf("AllocationStatus(%v, %v).Status = %q, want %q", tc.actual.Actual, tc.allocated, got.Status, tc.status)
		}
		if (got.Remaining == nil) != (tc.remaining == nil) || (got.Remaining != nil && *got.Remaining != *tc.remaining) {
			t.Errorf("AllocationStatus(%v, %v).Remaining = %v, want %v", tc.actual.Actual, tc.allocated, got.Remaining, tc.remaining)
		}
	}
}

func TestSegmentShare(t *testing.T) {
	if got := SegmentShare(available(110), 50); got == nil || *got != 45.454545 {
		t.Errorf("share of 50 in 110 = %v, want 45.454545", got)
	}
	if got := SegmentShare(available(0), 0); got != nil {
		t.Errorf("share with a zero Actual = %v, want nil", *got)
	}
	if got := SegmentShare(SegmentationActual{}, 5); got != nil {
		t.Errorf("share without an Actual = %v, want nil", *got)
	}
}

func TestEvaluateSegmentationActual(t *testing.T) {
	monthly := SegmentationActual{Frequency: "monthly", RequiredPeriods: 3}

	full := monthly
	full.ApprovedPeriods = 3
	got := evaluateSegmentationActual(full, MetricPeriodRollup{HasData: true, Actual: ptr(124)})
	if !got.Available || got.Actual == nil || *got.Actual != 124 {
		t.Errorf("3 of 3 months: got %+v", got)
	}

	partial := monthly
	partial.ApprovedPeriods = 2
	got = evaluateSegmentationActual(partial, MetricPeriodRollup{HasData: true, Actual: ptr(80)})
	// PARTIAL-QUARTER: with AllowPartialQuarter 2 of 3 months give a partial
	// Actual; without it the quarter is unavailable (original rule).
	if AllowPartialQuarter {
		if !got.Available || !got.Partial || got.Actual == nil || *got.Actual != 80 {
			t.Errorf("2 of 3 months (partial allowed): got %+v", got)
		}
	} else if got.Available || got.Reason != SegmentActualIncompleteQuarter {
		t.Errorf("2 of 3 months: got %+v", got)
	}
	// PARTIAL-QUARTER: a complete quarter is never marked partial.
	if got := evaluateSegmentationActual(full, MetricPeriodRollup{HasData: true, Actual: ptr(124)}); got.Partial {
		t.Errorf("3 of 3 months marked partial: %+v", got)
	}

	got = evaluateSegmentationActual(monthly, MetricPeriodRollup{})
	if got.Available || got.Reason != SegmentActualNoActual {
		t.Errorf("no entries: got %+v", got)
	}

	got = evaluateSegmentationActual(full, MetricPeriodRollup{HasData: true, Actual: ptr(-5)})
	if got.Available || got.Reason != SegmentActualNegative {
		t.Errorf("negative Actual: got %+v", got)
	}
}

// A monthly Percentage - Ratio metric's quarter Actual is the ratio of the
// summed numerators and denominators, not a sum of monthly percentages.
func TestQuarterActualOfMonthlyRatioMetric(t *testing.T) {
	metric := &models.KpiMetric{CalculationType: "Percentage - Ratio"}
	entries := []models.KpiEntry{
		{PeriodCode: "jan", NumeratorValue: ptr(8), DenominatorValue: ptr(10)},
		{PeriodCode: "feb", NumeratorValue: ptr(6), DenominatorValue: ptr(10)},
		{PeriodCode: "mar", NumeratorValue: ptr(10), DenominatorValue: ptr(10)},
	}
	rollup := AggregateEntries(metric, entries)
	if rollup.Actual == nil || *rollup.Actual != 80 {
		t.Fatalf("quarter ratio = %v, want 80", rollup.Actual)
	}

	sum := &models.KpiMetric{CalculationType: "Direct Value", AggregationMethod: "Sum"}
	rollup = AggregateEntries(sum, []models.KpiEntry{{ActualValue: 40}, {ActualValue: 50}, {ActualValue: 34}})
	if rollup.Actual == nil || *rollup.Actual != 124 {
		t.Fatalf("quarter sum = %v, want 124", rollup.Actual)
	}
}

func TestValidateSegmentDrafts(t *testing.T) {
	id := uuid.New()
	existing := []models.KpiSegmentation{{ID: id, Version: 2, SegmentName: "IT"}}
	other := uuid.New()

	cases := []struct {
		name   string
		drafts []SegmentDraft
		want   error
	}{
		{"ok", []SegmentDraft{{ID: &id, Version: 2, SegmentName: "IT", Actual: 5}, {SegmentName: "HR", Actual: 3}}, nil},
		{"missing version is a conflict", []SegmentDraft{{ID: &id, SegmentName: "IT", Actual: 5}}, ErrSegmentVersionConflict},
		{"same name, other zone", []SegmentDraft{{SegmentName: "IT", Zone: "East"}, {SegmentName: "it", Zone: "West"}}, nil},
		{"stale version", []SegmentDraft{{ID: &id, Version: 1, SegmentName: "IT"}}, ErrSegmentVersionConflict},
		{"unknown id", []SegmentDraft{{ID: &other, Version: 1, SegmentName: "IT"}}, ErrSegmentNotFound},
		{"id twice", []SegmentDraft{{ID: &id, Version: 2, SegmentName: "IT"}, {ID: &id, Version: 2, SegmentName: "HR"}}, ErrSegmentNotFound},
		{"duplicate name", []SegmentDraft{{SegmentName: "IT"}, {SegmentName: " it "}}, ErrSegmentDuplicate},
		{"negative", []SegmentDraft{{SegmentName: "IT", Actual: -1}}, ErrSegmentInvalid},
		{"no name", []SegmentDraft{{SegmentName: "  ", Actual: 1}}, ErrSegmentInvalid},
	}
	for _, tc := range cases {
		if err := validateSegmentDrafts(existing, tc.drafts); !errors.Is(err, tc.want) {
			t.Errorf("%s: got %v, want %v", tc.name, err, tc.want)
		}
	}
}

func ptr(v float64) *float64 { return &v }

// SEG-MONTH: a month belongs to exactly one quarter.
func TestMonthInQuarter(t *testing.T) {
	cases := []struct {
		month, quarter int
		want           bool
	}{
		{1, 1, true}, {3, 1, true}, {4, 1, false}, {4, 2, true}, {12, 4, true},
		{9, 3, true}, {10, 3, false}, {0, 1, false}, {13, 4, false}, {-1, 1, false},
	}
	for _, c := range cases {
		if got := MonthInQuarter(c.month, c.quarter); got != c.want {
			t.Errorf("MonthInQuarter(%d, %d) = %v, want %v", c.month, c.quarter, got, c.want)
		}
	}
}

// SEG-PERIOD: every period is its own split, locked separately.
func TestSegmentKeyLockIncludesPeriod(t *testing.T) {
	k := SegmentKey{KpiCode: "K", KpiType: "strategic", Year: 2026, PeriodCode: "q1", DimensionName: "Department"}
	seen := map[string]bool{}
	for _, p := range []string{"q1", "jan", "h1", "annual"} {
		k.PeriodCode = p
		if seen[k.lockKey()] {
			t.Fatalf("period %s shares a lock key", p)
		}
		seen[k.lockKey()] = true
	}
}

// SEG-PERIOD: roll up only — a metric is segmented by its own period or a
// longer one, and the entries of the period are its own entry codes.
func TestSegmentEntryCodes(t *testing.T) {
	cases := []struct {
		freq, period string
		want         []string
	}{
		{"monthly", "feb", []string{"feb"}},
		{"Monthly", "q2", []string{"apr", "may", "jun"}},
		{"monthly", "h2", []string{"jul", "aug", "sep", "oct", "nov", "dec"}},
		{"monthly", "annual", []string{"jan", "feb", "mar", "apr", "may", "jun", "jul", "aug", "sep", "oct", "nov", "dec"}},
		{"quarterly", "q3", []string{"q3"}},
		{"quarterly", "h1", []string{"q1", "q2"}},
		{"quarterly", "annual", []string{"q1", "q2", "q3", "q4"}},
		{"quarterly", "jan", nil},
		{"semi_annual", "h2", []string{"h2"}},
		{"Semiannual", "annual", []string{"h1", "h2"}},
		{"semi_annual", "q1", nil},
		{"annually", "annual", []string{"annual"}},
		{"Annual", "h1", nil},
		{"custom", "annual", nil},
		{"", "q1", nil},
	}
	for _, c := range cases {
		got := SegmentEntryCodes(c.freq, c.period)
		if strings.Join(got, ",") != strings.Join(c.want, ",") {
			t.Errorf("SegmentEntryCodes(%q, %q) = %v, want %v", c.freq, c.period, got, c.want)
		}
	}
}

func TestSegmentPeriodHelpers(t *testing.T) {
	for in, want := range map[string]string{"Feb": "feb", " Q1 ": "q1", "H2": "h2", "annual": "annual", "year": "annual", "q5": "", "2026": "", "": ""} {
		if got := NormalizeSegmentPeriod(in); got != want {
			t.Errorf("NormalizeSegmentPeriod(%q) = %q, want %q", in, got, want)
		}
	}
	for code, want := range map[string][2]int{"feb": {1, 2}, "q1": {1, 0}, "q4": {4, 0}, "h1": {0, 0}, "annual": {0, 0}} {
		q, m := SegmentPeriodQuarterMonth(code)
		if q != want[0] || m != want[1] {
			t.Errorf("SegmentPeriodQuarterMonth(%q) = %d,%d want %v", code, q, m, want)
		}
	}
	if got := LegacySegmentPeriod(1, 2); got != "feb" {
		t.Errorf("LegacySegmentPeriod(1,2) = %q", got)
	}
	if got := LegacySegmentPeriod(3, 0); got != "q3" {
		t.Errorf("LegacySegmentPeriod(3,0) = %q", got)
	}
	if got := strings.Join(SegmentPeriodCodesOfType(SegPeriodMonth, 4, 6), ","); got != "apr,may,jun" {
		t.Errorf("months of Q2 = %s", got)
	}
	if got := SegmentPeriodCodesOfType(SegPeriodYear, 1, 3); len(got) != 0 {
		t.Errorf("year inside Q1 = %v, want none", got)
	}
	for code, want := range map[string]string{"feb": "Feb 2026", "q1": "Q1 2026", "h2": "H2 2026", "annual": "2026"} {
		if got := SegmentPeriodLabel(code, 2026); got != want {
			t.Errorf("SegmentPeriodLabel(%q) = %q, want %q", code, got, want)
		}
	}
}

// SEG-EXACT: a saved split must total at most the Actual, even when lowering an over split.
func TestCheckSegmentAllocationExact(t *testing.T) {
	v := 86.0
	avail := SegmentationActual{Available: true, Actual: &v}
	var over *ErrSegmentAllocationExceeded
	var notEqual *ErrSegmentAllocationNotEqual
	var unavailable *ErrSegmentActualUnavailable

	if err := CheckSegmentAllocationExact(avail, 2, 86, true); err != nil {
		t.Fatalf("equal total: %v", err)
	}
	if err := CheckSegmentAllocationExact(avail, 2, 92, true); !errors.As(err, &over) || over.Over != 6 {
		t.Fatalf("over total: %v", err)
	}
	if err := CheckSegmentAllocationExact(avail, 2, 80, true); err != nil { // SEG-EXACT v2: less than the Actual is allowed
		t.Fatalf("partial total: %v", err)
	}
	_ = notEqual
	if err := CheckSegmentAllocationExact(SegmentationActual{}, 1, 5, true); !errors.As(err, &unavailable) {
		t.Fatalf("unavailable Actual: %v", err)
	}
	if err := CheckSegmentAllocationExact(SegmentationActual{}, 0, 0, true); err != nil {
		t.Fatalf("clearing a split: %v", err)
	}
}

// SEG-LIMIT: "Limit total to the metric Actual" ticked / unticked.
func TestCheckSegmentAllocationExactLimit(t *testing.T) {
	v := 145.0
	avail := SegmentationActual{Available: true, Actual: &v}
	var over *ErrSegmentAllocationExceeded
	var unavailable *ErrSegmentActualUnavailable

	// Ticked: equal and below save, a little above (145.5) is over.
	for _, total := range []float64{145, 144.5, 80} {
		if err := CheckSegmentAllocationExact(avail, 3, total, true); err != nil {
			t.Fatalf("limit on, total %v: %v", total, err)
		}
	}
	if err := CheckSegmentAllocationExact(avail, 3, 145.5, true); !errors.As(err, &over) || over.Over != 0.5 {
		t.Fatalf("limit on, 145.5: %v", err)
	}
	if err := CheckSegmentAllocationExact(avail, 4, 174.5, true); !errors.As(err, &over) || over.Over != 29.5 || over.Allocated != 174.5 || over.Actual != 145 {
		t.Fatalf("limit on, 174.5: %v", err)
	}

	// Unticked: any total saves, but an approved Actual is still needed.
	for _, total := range []float64{174.5, 145.5, 145, 80} {
		if err := CheckSegmentAllocationExact(avail, 4, total, false); err != nil {
			t.Fatalf("limit off, total %v: %v", total, err)
		}
	}
	if err := CheckSegmentAllocationExact(SegmentationActual{}, 1, 5, false); !errors.As(err, &unavailable) {
		t.Fatalf("limit off, no Actual: %v", err)
	}
}
