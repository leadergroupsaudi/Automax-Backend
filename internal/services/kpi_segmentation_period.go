package services

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/automax/backend/internal/models"
)

// SEG-PERIOD (CR change, 2026-12-17): a split's period is one period code —
// a month ("jan".."dec"), quarter ("q1".."q4"), half-year ("h1"/"h2") or the
// year ("annual"), the codes KPI entries already use. A metric is segmented
// by its own reporting period or any longer one (roll up, never break down):
//
//	monthly     -> month, quarter, half-year, year
//	quarterly   -> quarter, half-year, year
//	semi-annual -> half-year, year
//	annual      -> year
//	custom      -> not segmentable (its dates do not follow calendar periods)
//
// Replaces the quarter + optional month key (SEG-MONTH); the quarter and
// month columns are still written so the change can be reverted.

// Period types of a split, shortest first.
const (
	SegPeriodMonth   = "month"
	SegPeriodQuarter = "quarter"
	SegPeriodHalf    = "half"
	SegPeriodYear    = "year"
)

var segPeriodRank = map[string]int{SegPeriodMonth: 1, SegPeriodQuarter: 2, SegPeriodHalf: 3, SegPeriodYear: 4}

// SegmentActualPeriodTooShort: the chosen period is shorter than the
// metric's reporting period (a quarterly metric has no monthly values).
const SegmentActualPeriodTooShort = "period_too_short"

// NormalizeSegmentPeriod returns the canonical period code ("feb", "q1",
// "h2", "annual"), or "" when code is not one.
func NormalizeSegmentPeriod(code string) string {
	c := strings.ToLower(strings.TrimSpace(code))
	switch c {
	case "annual", "year", "fy":
		return "annual"
	case "q1", "q2", "q3", "q4", "h1", "h2":
		return c
	}
	if slices.Contains(monthPeriodCodes, c) {
		return c
	}
	return ""
}

// SegmentPeriodType is the type of a canonical period code ("" if invalid).
func SegmentPeriodType(code string) string {
	switch {
	case code == "annual":
		return SegPeriodYear
	case code == "h1" || code == "h2":
		return SegPeriodHalf
	case len(code) == 2 && code[0] == 'q':
		return SegPeriodQuarter
	case NormalizeSegmentPeriod(code) != "":
		return SegPeriodMonth
	}
	return ""
}

// SegmentPeriodMonths is the first and last month (1-12) a period covers.
func SegmentPeriodMonths(code string) (int, int) {
	switch SegmentPeriodType(code) {
	case SegPeriodYear:
		return 1, 12
	case SegPeriodHalf:
		if code == "h1" {
			return 1, 6
		}
		return 7, 12
	case SegPeriodQuarter:
		q, _ := strconv.Atoi(code[1:])
		return 3*q - 2, 3 * q
	case SegPeriodMonth:
		for i, m := range monthPeriodCodes {
			if m == code {
				return i + 1, i + 1
			}
		}
	}
	return 0, 0
}

// SegmentPeriodQuarterMonth are the values the legacy quarter / month
// columns get for a period: a month -> its quarter and month; a quarter ->
// (q, 0); a half-year or the year -> (0, 0).
func SegmentPeriodQuarterMonth(code string) (int, int) {
	from, to := SegmentPeriodMonths(code)
	switch SegmentPeriodType(code) {
	case SegPeriodMonth:
		return (from-1)/3 + 1, from
	case SegPeriodQuarter:
		return to / 3, 0
	}
	return 0, 0
}

// LegacySegmentPeriod is the period code of a quarter (1-4) and optional
// month (0 = whole quarter), as requests and rows before SEG-PERIOD had.
func LegacySegmentPeriod(quarter, month int) string {
	if month >= 1 && month <= 12 {
		return monthPeriodCodes[month-1]
	}
	if quarter >= 1 && quarter <= 4 {
		return fmt.Sprintf("q%d", quarter)
	}
	return ""
}

// FrequencyPeriodType is the period type a reporting frequency produces,
// or "" when it cannot be segmented (custom / unknown).
func FrequencyPeriodType(frequency string) string {
	switch NormalizeFrequency(frequency) {
	case models.KPIFrequencyMonthly:
		return SegPeriodMonth
	case models.KPIFrequencyQuarterly:
		return SegPeriodQuarter
	case models.KPIFrequencySemiAnnual:
		return SegPeriodHalf
	case models.KPIFrequencyAnnually:
		return SegPeriodYear
	}
	return ""
}

// SegmentPeriodAllowed reports whether a metric of frequency may be
// segmented for period code (its own period or a longer one).
func SegmentPeriodAllowed(frequency, code string) bool {
	own := FrequencyPeriodType(frequency)
	return own != "" && segPeriodRank[SegmentPeriodType(code)] >= segPeriodRank[own]
}

// SegmentEntryCodes lists the entry period codes of a metric of frequency
// that make up period code, in calendar order (e.g. monthly + "h1" ->
// jan..jun; quarterly + "annual" -> q1..q4), or nil when not allowed.
func SegmentEntryCodes(frequency, code string) []string {
	if !SegmentPeriodAllowed(frequency, code) {
		return nil
	}
	from, to := SegmentPeriodMonths(code)
	var out []string
	for _, c := range PeriodCodesForFrequency(frequency) {
		f, t := SegmentPeriodMonths(c)
		if f >= from && t <= to {
			out = append(out, c)
		}
	}
	return out
}

// SegmentPeriodCodesOfType lists the period codes of one type that lie
// within months from..to (1-12), in calendar order.
func SegmentPeriodCodesOfType(periodType string, from, to int) []string {
	var all []string
	switch periodType {
	case SegPeriodMonth:
		all = monthPeriodCodes
	case SegPeriodQuarter:
		all = []string{"q1", "q2", "q3", "q4"}
	case SegPeriodHalf:
		all = []string{"h1", "h2"}
	case SegPeriodYear:
		all = []string{"annual"}
	}
	var out []string
	for _, c := range all {
		f, t := SegmentPeriodMonths(c)
		if f >= from && t <= to {
			out = append(out, c)
		}
	}
	return out
}

// SegmentPeriodLabel is "Feb 2026", "Q1 2026", "H2 2026" or "2026".
func SegmentPeriodLabel(code string, year int) string {
	switch SegmentPeriodType(code) {
	case SegPeriodMonth:
		from, _ := SegmentPeriodMonths(code)
		return fmt.Sprintf("%s %d", monthLabels[from-1], year)
	case SegPeriodQuarter, SegPeriodHalf:
		return fmt.Sprintf("%s %d", strings.ToUpper(code), year)
	case SegPeriodYear:
		return strconv.Itoa(year)
	}
	return fmt.Sprintf("%s %d", code, year)
}

// SegmentPeriodOrderSQL orders splits of one year by period: the year first,
// then half-years, quarters and months, each in calendar order.
const SegmentPeriodOrderSQL = `CASE
	WHEN period_code = 'annual' THEN 0
	WHEN period_code IN ('h1','h2') THEN 10 + CAST(substr(period_code, 2) AS int)
	WHEN period_code IN ('q1','q2','q3','q4') THEN 20 + CAST(substr(period_code, 2) AS int)
	ELSE 30 + array_position(ARRAY['jan','feb','mar','apr','may','jun','jul','aug','sep','oct','nov','dec']::text[], period_code::text)
END`
