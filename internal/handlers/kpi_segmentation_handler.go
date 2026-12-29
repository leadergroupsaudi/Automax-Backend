package handlers

import (
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/automax/backend/internal/middleware"
	"github.com/automax/backend/internal/models"
	"github.com/automax/backend/internal/services"
	"github.com/automax/backend/pkg/constants"
	"github.com/automax/backend/pkg/i18n"
	"github.com/automax/backend/pkg/utils"
	"github.com/automax/backend/pkg/validation"
	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

// KPI Segmentation (Goal Management > KPI Management > Segmentation). The
// rules live in services/kpi_segmentation.go; these handlers resolve the
// KPI and metric, run the save through services.SaveSegmentSplit and shape
// the split (metric Actual, allocated total, status, segments) for the
// screen's grouped list, stacked graph and Add/Edit Segment dialog.

// kpiNameUnionSQL maps every KPI (any type) to its code and names.
const kpiNameUnionSQL = `(
	SELECT id, code, name_en, name_ar, 'strategic' AS kpi_type FROM strategic_kpis WHERE deleted_at IS NULL
	UNION ALL
	SELECT id, code, name_en, name_ar, 'operational' FROM operational_kpis WHERE deleted_at IS NULL
	UNION ALL
	SELECT id, code, name_en, name_ar, 'award' FROM award_kpis WHERE deleted_at IS NULL
) k`

// SegmentResponse is one segment of a split, with its share of the Actual.
type SegmentResponse struct {
	models.KpiSegmentationResponse
	SharePct *float64 `json:"share_pct"`
}

// SegmentGroupResponse is one split: the segments of one dimension dividing
// one metric's Actual for one quarter. Legacy segments recorded before
// segments split a metric (no metric) are grouped per KPI + quarter +
// dimension with Legacy set and no Actual.
type SegmentGroupResponse struct {
	KpiID      *uuid.UUID `json:"kpi_id"`
	KpiCode    string     `json:"kpi_code"`
	KpiType    string     `json:"kpi_type"`
	KpiNameEn  string     `json:"kpi_name_en"`
	KpiNameAr  string     `json:"kpi_name_ar"`
	MetricID   *uuid.UUID `json:"metric_id"`
	MetricCode string     `json:"metric_code"`
	MetricName string     `json:"metric_name"`
	Unit       string     `json:"unit"`
	Precision  int        `json:"decimal_precision"`
	CalcType   string     `json:"calculation_type"`
	Year       int        `json:"year"`
	Quarter    int        `json:"quarter"`
	Month      int        `json:"month"` // SEG-MONTH: 0 = whole quarter
	// SEG-PERIOD: "feb", "q1", "h1" or "annual". Quarter / Month above are
	// derived from it (0 for a half-year or the year).
	PeriodCode    string `json:"period_code"`
	DimensionName string `json:"dimension_name"`
	Legacy        bool   `json:"legacy"`

	Actual services.SegmentationActual `json:"actual"`
	services.SegmentAllocation
	Segments []SegmentResponse `json:"segments"`
}

type kpiNameRow struct {
	ID     uuid.UUID
	Code   string
	NameEn string
	NameAr string
	Type   string `gorm:"column:kpi_type"`
}

// segmentGroupBuilder caches KPI and metric lookups while building groups.
type segmentGroupBuilder struct {
	db      *gorm.DB
	kpis    map[string]*kpiNameRow
	metrics map[uuid.UUID]*models.KpiMetric
}

func newSegmentGroupBuilder(db *gorm.DB) *segmentGroupBuilder {
	return &segmentGroupBuilder{db: db, kpis: map[string]*kpiNameRow{}, metrics: map[uuid.UUID]*models.KpiMetric{}}
}

func (b *segmentGroupBuilder) kpi(kpiType, code string) *kpiNameRow {
	key := kpiType + "|" + code
	if row, ok := b.kpis[key]; ok {
		return row
	}
	var row kpiNameRow
	b.db.Table(kpiNameUnionSQL).Select("k.id, k.code, k.name_en, k.name_ar, k.kpi_type").
		Where("k.kpi_type = ? AND k.code = ?", kpiType, code).Limit(1).Scan(&row)
	var out *kpiNameRow
	if row.ID != uuid.Nil {
		out = &row
	}
	b.kpis[key] = out
	return out
}

func (b *segmentGroupBuilder) metric(id uuid.UUID) *models.KpiMetric {
	if m, ok := b.metrics[id]; ok {
		return m
	}
	var m models.KpiMetric
	var out *models.KpiMetric
	if err := b.db.Where("id = ?", id).First(&m).Error; err == nil {
		out = &m
	}
	b.metrics[id] = out
	return out
}

// group builds the response for one split from its segments.
// SEG-PERIOD: period code instead of quarter + month.
func (b *segmentGroupBuilder) group(kpiType, kpiCode string, metricID *uuid.UUID, year int, period string, dimension string, segments []models.KpiSegmentation) SegmentGroupResponse {
	quarter, month := services.SegmentPeriodQuarterMonth(period)
	g := SegmentGroupResponse{
		KpiCode: kpiCode, KpiType: kpiType, MetricID: metricID,
		Year: year, Quarter: quarter, Month: month, PeriodCode: period, DimensionName: dimension,
	}
	kpi := b.kpi(kpiType, kpiCode)
	if kpi != nil {
		id := kpi.ID
		g.KpiID = &id
		g.KpiNameEn, g.KpiNameAr = kpi.NameEn, kpi.NameAr
	}

	switch {
	case metricID == nil:
		g.Legacy = true
		g.Actual = services.SegmentationActual{Reason: services.SegmentActualNoMetric}
	case kpi == nil || b.metric(*metricID) == nil:
		g.Actual = services.SegmentationActual{Reason: services.SegmentActualNoMetric}
	default:
		m := b.metric(*metricID)
		g.MetricCode, g.MetricName, g.Unit, g.Precision, g.CalcType = m.MetricCode, m.Name, m.Unit, m.DecimalPrecision, m.CalculationType
		g.Actual = services.ResolveSegmentationActual(b.db, m, kpi.ID, kpiType, kpiCode, year, period) // SEG-PERIOD
	}

	var total float64
	g.Segments = make([]SegmentResponse, 0, len(segments))
	for i := range segments {
		total += segments[i].Actual
		g.Segments = append(g.Segments, SegmentResponse{
			KpiSegmentationResponse: segments[i].ToSegmentationResponse(),
			SharePct:                services.SegmentShare(g.Actual, segments[i].Actual),
		})
	}
	g.SegmentAllocation = services.AllocationStatus(g.Actual, total)
	return g
}

// segmentationQuery applies the KPI access scope and the screen's filters.
func (h *KpiPerformanceHandler) segmentationQuery(c *fiber.Ctx) *gorm.DB {
	// SEG-CHART: filters moved to applySegmentationFilters so the paged
	// groups query can reuse them without the Preload.
	return h.applySegmentationFilters(c, h.db.WithContext(c.UserContext()).Model(&models.KpiSegmentation{}).Preload("Department"))
}

// applySegmentationFilters adds the KPI access scope and the screen's
// filters to q (a query on kpi_segmentations). SEG-CHART.
func (h *KpiPerformanceHandler) applySegmentationFilters(c *fiber.Ctx, q *gorm.DB) *gorm.DB {
	scope := kpiScope(c)
	q = scope.Apply(q, scope.CodeCondition("kpi_type", "kpi_code"))

	if search := strings.TrimSpace(c.Query("search", c.Query("kpi_code"))); search != "" {
		q = q.Where("kpi_code ILIKE ?", "%"+escapeLike(search)+"%")
	}
	if kpiType := c.Query("kpi_type"); kpiType != "" {
		q = q.Where("kpi_type = ?", kpiType)
	}
	if metricID, err := uuid.Parse(c.Query("metric_id")); err == nil {
		q = q.Where("metric_id = ?", metricID)
	}
	if year, err := strconv.Atoi(c.Query("year")); err == nil {
		q = q.Where("year = ?", year)
	}
	// SEG-PERIOD: period filters. period = one period code; period_type =
	// month / quarter / half / year; quarter = the quarter and its months
	// (was quarter = ?); month = one month (0 = quarter splits, as SEG-MONTH).
	if period := services.NormalizeSegmentPeriod(c.Query("period")); period != "" {
		q = q.Where("period_code = ?", period)
	}
	if pt := c.Query("period_type"); pt != "" {
		q = q.Where("period_code IN ?", services.SegmentPeriodCodesOfType(pt, 1, 12))
	}
	if quarter, err := strconv.Atoi(c.Query("quarter")); err == nil && quarter >= 1 && quarter <= 4 {
		q = q.Where("period_code IN ?", append(services.QuarterMonthCodes(quarter), fmt.Sprintf("q%d", quarter)))
	}
	if month, err := strconv.Atoi(c.Query("month")); err == nil {
		if month == 0 {
			q = q.Where("period_code IN ?", services.SegmentPeriodCodesOfType(services.SegPeriodQuarter, 1, 12))
		} else if month <= 12 {
			q = q.Where("period_code = ?", services.LegacySegmentPeriod(0, month))
		}
	}
	if dim := c.Query("dimension"); dim != "" {
		q = q.Where("lower(dimension_name) = lower(?)", dim)
	}
	if deptID := c.Query("department_id"); deptID != "" {
		q = q.Where("department_id = ?", deptID)
	}
	if zone := c.Query("zone"); zone != "" {
		q = q.Where("zone = ?", zone)
	}
	return q
}

func escapeLike(s string) string {
	return strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(s)
}

// ListSegmentation — GET /kpi/segmentation: the segments as a flat list.
func (h *KpiPerformanceHandler) ListSegmentation(c *fiber.Ctx) error {
	var items []models.KpiSegmentation
	if err := h.segmentationQuery(c).Order("year DESC").Order(services.SegmentPeriodOrderSQL).Order("kpi_code ASC, dimension_name ASC, created_at ASC"). /* SEG-PERIOD */ Find(&items).Error; err != nil {
		return utils.ErrorResponse(c, fiber.StatusInternalServerError, i18n.T(c.UserContext(), "kpi_segment_load_failed"))
	}
	resp := make([]models.KpiSegmentationResponse, len(items))
	for i := range items {
		resp[i] = items[i].ToSegmentationResponse()
	}
	return utils.SuccessResponse(c, fiber.StatusOK, "", resp)
}

// ListSegmentationGroups — GET /kpi/segmentation/groups: the segments grouped
// per split, each with its metric Actual, allocated total and status. Feeds
// the grouped list and the stacked column graph.
//
// SEG-CHART: paged (page, limit; default 20, at most 100 splits a page) so
// the screen stays fast with any number of segments. Splits are ordered by
// KPI, metric, then newest period first, so one metric's periods stay
// together on a page. Previously every split was returned at once, newest
// quarter first.
func (h *KpiPerformanceHandler) ListSegmentationGroups(c *fiber.Ctx) error {
	ctx := c.UserContext()
	page, _ := strconv.Atoi(c.Query("page", "1"))
	limit, _ := strconv.Atoi(c.Query("limit", "20"))
	if page < 1 {
		page = 1
	}
	if limit < 1 {
		limit = 20
	}
	if limit > 100 {
		limit = 100
	}

	type splitKey struct {
		KpiType  string
		KpiCode  string
		MetricID *uuid.UUID
		Year     int
		Period   string `gorm:"column:period_code"` // SEG-PERIOD (was Quarter, Month)
		Dim      string
	}
	keysQuery := func() *gorm.DB {
		return h.applySegmentationFilters(c, h.db.WithContext(ctx).Model(&models.KpiSegmentation{})).
			Select("kpi_type, kpi_code, metric_id, year, period_code, lower(dimension_name) AS dim").
			Group("kpi_type, kpi_code, metric_id, year, period_code, lower(dimension_name)")
	}

	var total int64
	if err := h.db.WithContext(ctx).Table("(?) AS split_keys", keysQuery()).Count(&total).Error; err != nil {
		return utils.ErrorResponse(c, fiber.StatusInternalServerError, i18n.T(ctx, "kpi_segment_load_failed"))
	}

	var keys []splitKey
	if err := keysQuery().
		Order("kpi_code ASC").
		Order("(SELECT COALESCE(NULLIF(km.metric_code, ''), km.name) FROM kpi_metrics km WHERE km.id = kpi_segmentations.metric_id) ASC NULLS LAST").
		Order("metric_id ASC, year DESC").Order(services.SegmentPeriodOrderSQL).Order("lower(dimension_name) ASC"). // SEG-PERIOD
		Offset((page - 1) * limit).Limit(limit).
		Scan(&keys).Error; err != nil {
		return utils.ErrorResponse(c, fiber.StatusInternalServerError, i18n.T(ctx, "kpi_segment_load_failed"))
	}

	groups := make([]SegmentGroupResponse, 0, len(keys))
	if len(keys) > 0 {
		conds := make([]string, 0, len(keys))
		args := make([]interface{}, 0, len(keys)*7)
		for _, k := range keys {
			conds = append(conds, "(kpi_type = ? AND kpi_code = ? AND metric_id IS NOT DISTINCT FROM ? AND year = ? AND period_code = ? AND lower(dimension_name) = ?)")
			args = append(args, k.KpiType, k.KpiCode, k.MetricID, k.Year, k.Period, k.Dim)
		}
		var items []models.KpiSegmentation
		if err := h.segmentationQuery(c).Where(strings.Join(conds, " OR "), args...).
			Order("created_at ASC").Find(&items).Error; err != nil {
			return utils.ErrorResponse(c, fiber.StatusInternalServerError, i18n.T(ctx, "kpi_segment_load_failed"))
		}

		keyOf := func(kpiType, kpiCode string, metricID *uuid.UUID, year int, period string, dim string) string {
			metric := ""
			if metricID != nil {
				metric = metricID.String()
			}
			return fmt.Sprintf("%s|%s|%s|%d|%s|%s", kpiType, kpiCode, metric, year, period, strings.ToLower(dim))
		}
		grouped := map[string][]models.KpiSegmentation{}
		for _, s := range items {
			k := keyOf(s.KpiType, s.KpiCode, s.MetricID, s.Year, s.PeriodCode, s.DimensionName)
			grouped[k] = append(grouped[k], s)
		}

		builder := newSegmentGroupBuilder(h.db.WithContext(ctx))
		for _, k := range keys {
			segs := grouped[keyOf(k.KpiType, k.KpiCode, k.MetricID, k.Year, k.Period, k.Dim)]
			if len(segs) == 0 {
				continue
			}
			groups = append(groups, builder.group(k.KpiType, k.KpiCode, segs[0].MetricID, k.Year, k.Period, segs[0].DimensionName, segs))
		}
	}
	return utils.PaginatedSuccessResponse(c, groups, page, limit, total)
}

// GetSegmentationSplit — GET /kpi/segmentation/split?kpi_type&kpi_code&
// metric_id&year&quarter&dimension: one split, even with no segments yet, so
// the dialog can show the metric Actual (read-only) and what is left.
func (h *KpiPerformanceHandler) GetSegmentationSplit(c *fiber.Ctx) error {
	year, _ := strconv.Atoi(c.Query("year"))
	quarter, _ := strconv.Atoi(c.Query("quarter"))
	month, _ := strconv.Atoi(c.Query("month"))
	// SEG-PERIOD: ?period=feb|q1|h1|annual; quarter + month still accepted.
	key, _, _, err := h.resolveSegmentKey(c, c.Query("kpi_type"), c.Query("kpi_code"), c.Query("metric_id"), year, periodOf(c.Query("period"), quarter, month), c.Query("dimension"))
	if err != nil {
		return segmentErrorResponse(c, err)
	}

	var segments []models.KpiSegmentation
	if err := h.db.WithContext(c.UserContext()).Preload("Department").
		Where("kpi_type = ? AND kpi_code = ? AND metric_id = ? AND year = ? AND period_code = ? AND lower(dimension_name) = lower(?)",
			key.KpiType, key.KpiCode, key.MetricID, key.Year, key.PeriodCode, key.DimensionName). // SEG-PERIOD
		Order("created_at ASC").Find(&segments).Error; err != nil {
		return utils.ErrorResponse(c, fiber.StatusInternalServerError, i18n.T(c.UserContext(), "kpi_segment_load_failed"))
	}
	metricID := key.MetricID
	builder := newSegmentGroupBuilder(h.db.WithContext(c.UserContext()))
	return utils.SuccessResponse(c, fiber.StatusOK, "", builder.group(key.KpiType, key.KpiCode, &metricID, key.Year, key.PeriodCode, key.DimensionName, segments)) // SEG-PERIOD
}

// CreateSegmentation — POST /kpi/segmentation: adds one segment to a split.
func (h *KpiPerformanceHandler) CreateSegmentation(c *fiber.Ctx) error {
	var req models.KpiSegmentationRequest
	if err := c.BodyParser(&req); err != nil {
		return utils.ErrorResponse(c, fiber.StatusBadRequest, i18n.T(c.UserContext(), "invalid_request_body"))
	}
	if validationErrors := validation.ValidateStruct(c.UserContext(), &req); len(validationErrors) != 0 {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"success": false, "errors": validationErrors})
	}
	key, metric, kpiID, err := h.resolveSegmentKey(c, req.KpiType, req.KpiCode, req.MetricID, req.Year, periodOf(req.PeriodCode, req.Quarter, req.Month), req.DimensionName) // SEG-PERIOD
	if err != nil {
		return segmentErrorResponse(c, err)
	}

	draft := services.SegmentDraft{SegmentName: req.SegmentName, Zone: req.Zone, DepartmentID: parseOptionalUUID(req.DepartmentID), Actual: req.Actual}
	result, err := services.SaveSegmentSplit(c.UserContext(), h.db, key, metric, kpiID, segmentUserID(c),
		func(existing []models.KpiSegmentation) ([]services.SegmentDraft, error) {
			drafts := make([]services.SegmentDraft, 0, len(existing)+1)
			for _, s := range existing {
				drafts = append(drafts, services.DraftOf(s))
			}
			return append(drafts, draft), nil
		})
	if err != nil {
		return segmentErrorResponse(c, err)
	}
	h.logSegmentChanges(c, result)
	return utils.SuccessResponse(c, fiber.StatusCreated, "", h.splitResponse(c, key, result))
}

// UpdateSegmentation — PUT /kpi/segmentation/:id: edits one segment. The
// segment's KPI, metric, period and dimension cannot change.
func (h *KpiPerformanceHandler) UpdateSegmentation(c *fiber.Ctx) error {
	id, err := uuid.Parse(c.Params("id"))
	if err != nil {
		return utils.ErrorResponse(c, fiber.StatusBadRequest, i18n.T(c.UserContext(), "invalid_id"))
	}
	var req models.KpiSegmentationUpdateRequest
	if err := c.BodyParser(&req); err != nil {
		return utils.ErrorResponse(c, fiber.StatusBadRequest, i18n.T(c.UserContext(), "invalid_request_body"))
	}
	if validationErrors := validation.ValidateStruct(c.UserContext(), &req); len(validationErrors) != 0 {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"success": false, "errors": validationErrors})
	}

	var row models.KpiSegmentation
	if err := h.db.WithContext(c.UserContext()).First(&row, "id = ?", id).Error; err != nil {
		return utils.ErrorResponse(c, fiber.StatusNotFound, i18n.T(c.UserContext(), "not_found"))
	}
	if row.MetricID == nil {
		return segmentErrorResponse(c, errSegmentLegacy)
	}
	key, metric, kpiID, err := h.resolveSegmentKey(c, row.KpiType, row.KpiCode, row.MetricID.String(), row.Year, rowPeriod(row), row.DimensionName) // SEG-PERIOD
	if err != nil {
		return segmentErrorResponse(c, err)
	}

	result, err := services.SaveSegmentSplit(c.UserContext(), h.db, key, metric, kpiID, segmentUserID(c),
		func(existing []models.KpiSegmentation) ([]services.SegmentDraft, error) {
			found := false
			drafts := make([]services.SegmentDraft, 0, len(existing))
			for _, s := range existing {
				d := services.DraftOf(s)
				if s.ID == id {
					found = true
					d.Version = req.Version
					d.SegmentName, d.Zone, d.Actual = req.SegmentName, req.Zone, req.Actual
					d.DepartmentID = departmentOrKeep(req.DepartmentID, s.DepartmentID)
				}
				drafts = append(drafts, d)
			}
			if !found {
				return nil, services.ErrSegmentNotFound
			}
			return drafts, nil
		})
	if err != nil {
		return segmentErrorResponse(c, err)
	}
	h.logSegmentChanges(c, result)
	return utils.SuccessResponse(c, fiber.StatusOK, "", h.splitResponse(c, key, result))
}

// SaveSegmentationSplit — PUT /kpi/segmentation/split: saves every segment
// of one split at once (the multi-row Add/Edit Segment dialog). Segments of
// the split left out of the request are deleted.
func (h *KpiPerformanceHandler) SaveSegmentationSplit(c *fiber.Ctx) error {
	var req models.KpiSegmentationSplitRequest
	if err := c.BodyParser(&req); err != nil {
		return utils.ErrorResponse(c, fiber.StatusBadRequest, i18n.T(c.UserContext(), "invalid_request_body"))
	}
	if validationErrors := validation.ValidateStruct(c.UserContext(), &req); len(validationErrors) != 0 {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"success": false, "errors": validationErrors})
	}
	key, metric, kpiID, err := h.resolveSegmentKey(c, req.KpiType, req.KpiCode, req.MetricID, req.Year, periodOf(req.PeriodCode, req.Quarter, req.Month), req.DimensionName) // SEG-PERIOD
	if err != nil {
		return segmentErrorResponse(c, err)
	}

	// SEG-EXACT: the dialog's save needs segments == metric Actual (was SaveSegmentSplit).
	// SEG-LIMIT: unless "Limit total to the metric Actual" is unticked.
	limitTotal := req.LimitTotal == nil || *req.LimitTotal
	result, err := services.SaveSegmentSplitExact(c.UserContext(), h.db, key, metric, kpiID, segmentUserID(c), limitTotal,
		func(existing []models.KpiSegmentation) ([]services.SegmentDraft, error) {
			current := make(map[uuid.UUID]*uuid.UUID, len(existing))
			for _, s := range existing {
				current[s.ID] = s.DepartmentID
			}
			drafts := make([]services.SegmentDraft, 0, len(req.Segments))
			for _, item := range req.Segments {
				id := parseOptionalUUID(item.ID)
				var keep *uuid.UUID
				if id != nil {
					keep = current[*id]
				}
				drafts = append(drafts, services.SegmentDraft{
					ID: id, Version: item.Version,
					SegmentName: item.SegmentName, Zone: item.Zone,
					DepartmentID: departmentOrKeep(item.DepartmentID, keep), Actual: item.Actual,
				})
			}
			return drafts, nil
		})
	if err != nil {
		return segmentSplitErrorResponse(c, err) // SEG-LIMIT
	}
	h.logSegmentChanges(c, result)
	// SEG-LIMIT: record a split saved above the Actual with the limit off.
	if !limitTotal && result.Allocation.Status == services.SegmentStatusOver && result.Allocation.Remaining != nil {
		middleware.LogAction(c, h.actionLogSvc, &services.LogActionParams{
			Action: "update", Module: "kpi", ResourceID: key.MetricID.String(),
			Description: fmt.Sprintf("Saved %s segments for %s %s with the total limit off: %v, %v over the metric Actual",
				key.DimensionName, key.KpiCode, services.SegmentPeriodLabel(key.PeriodCode, key.Year), result.Allocation.Allocated, -*result.Allocation.Remaining),
			Status: "success",
		})
	}
	return utils.SuccessResponse(c, fiber.StatusOK, "", h.splitResponse(c, key, result))
}

// DeleteSegmentation — DELETE /kpi/segmentation/:id. Deleting never raises
// the total, so it is always allowed.
func (h *KpiPerformanceHandler) DeleteSegmentation(c *fiber.Ctx) error {
	id, err := uuid.Parse(c.Params("id"))
	if err != nil {
		return utils.ErrorResponse(c, fiber.StatusBadRequest, i18n.T(c.UserContext(), "invalid_id"))
	}
	var row models.KpiSegmentation
	if err := h.db.WithContext(c.UserContext()).First(&row, "id = ?", id).Error; err != nil {
		return utils.ErrorResponse(c, fiber.StatusNotFound, i18n.T(c.UserContext(), "not_found"))
	}

	if row.MetricID == nil {
		// Legacy segment (no metric): no split to keep within an Actual.
		if err := h.db.WithContext(c.UserContext()).Delete(&models.KpiSegmentation{}, "id = ?", id).Error; err != nil {
			return utils.ErrorResponse(c, fiber.StatusInternalServerError, i18n.T(c.UserContext(), "kpi_segment_delete_failed"))
		}
		h.logSegmentChanges(c, &services.SegmentSaveResult{Deleted: []models.KpiSegmentation{row}})
		return utils.SuccessResponse(c, fiber.StatusOK, "", nil)
	}

	key, metric, kpiID, err := h.resolveSegmentKey(c, row.KpiType, row.KpiCode, row.MetricID.String(), row.Year, rowPeriod(row), row.DimensionName) // SEG-PERIOD
	if errors.Is(err, errSegmentNoKpi) || errors.Is(err, errSegmentNoMetric) || errors.Is(err, services.ErrSegmentMetricMismatch) {
		// The segment's KPI or metric was deleted: there is no Actual left to
		// keep within, and the segment must still be removable.
		if err := h.db.WithContext(c.UserContext()).Delete(&models.KpiSegmentation{}, "id = ?", id).Error; err != nil {
			return utils.ErrorResponse(c, fiber.StatusInternalServerError, i18n.T(c.UserContext(), "kpi_segment_delete_failed"))
		}
		h.logSegmentChanges(c, &services.SegmentSaveResult{Deleted: []models.KpiSegmentation{row}})
		return utils.SuccessResponse(c, fiber.StatusOK, "", nil)
	}
	if err != nil {
		return segmentErrorResponse(c, err)
	}
	result, err := services.SaveSegmentSplit(c.UserContext(), h.db, key, metric, kpiID, segmentUserID(c),
		func(existing []models.KpiSegmentation) ([]services.SegmentDraft, error) {
			drafts := make([]services.SegmentDraft, 0, len(existing))
			for _, s := range existing {
				if s.ID != id {
					drafts = append(drafts, services.DraftOf(s))
				}
			}
			return drafts, nil
		})
	if err != nil {
		return segmentErrorResponse(c, err)
	}
	h.logSegmentChanges(c, result)
	return utils.SuccessResponse(c, fiber.StatusOK, "", h.splitResponse(c, key, result))
}

// ListSegmentationSummary — GET /kpi/segmentation/summary: total Actual per
// dimension + segment, with its share of all segmented Actual.
func (h *KpiPerformanceHandler) ListSegmentationSummary(c *fiber.Ctx) error {
	type SegSummary struct {
		DimensionName string  `json:"dimension_name"`
		SegmentName   string  `json:"segment_name"`
		TotalActual   float64 `json:"total_actual"`
		SharePct      float64 `json:"share_pct"`
		TotalRecords  int64   `json:"total_records"`
	}

	var results []SegSummary
	scope := kpiScope(c)
	// SEG-PERIOD: one period level only (?level=month|quarter|half|year,
	// default year), so splits of overlapping periods are not counted twice.
	// Was .Where("month = 0") (quarter splits only) under SEG-MONTH.
	if err := scope.Apply(h.db.WithContext(c.UserContext()).Model(&models.KpiSegmentation{}), scope.CodeCondition("kpi_type", "kpi_code")).
		Where("period_code IN ?", services.SegmentPeriodCodesOfType(segmentLevel(c.Query("level")), 1, 12)).
		Select("dimension_name, segment_name, " +
			"SUM(actual) AS total_actual, " +
			"CASE WHEN SUM(SUM(actual)) OVER (PARTITION BY dimension_name) > 0 " +
			"THEN SUM(actual) * 100 / SUM(SUM(actual)) OVER (PARTITION BY dimension_name) ELSE 0 END AS share_pct, " +
			"COUNT(*) AS total_records").
		Group("dimension_name, segment_name").
		Order("dimension_name ASC, segment_name ASC").
		Scan(&results).Error; err != nil {
		return utils.ErrorResponse(c, fiber.StatusInternalServerError, i18n.T(c.UserContext(), "kpi_segment_load_failed"))
	}
	return utils.SuccessResponse(c, fiber.StatusOK, "", results)
}

// ─── helpers ────────────────────────────────────────────────────────────────

var (
	errSegmentLegacy    = errors.New("legacy segment")
	errSegmentBadKey    = errors.New("invalid segment key")
	errSegmentNoKpi     = errors.New("kpi not found")
	errSegmentNoMetric  = errors.New("metric not found")
	errSegmentBadPeriod = errors.New("invalid period")
)

// resolveSegmentKey validates a split's key and loads its KPI and metric;
// the metric must belong to the KPI.
// SEG-PERIOD: period is a period code (was quarter + month).
func (h *KpiPerformanceHandler) resolveSegmentKey(c *fiber.Ctx, kpiType, kpiCode, metricIDRaw string, year int, period string, dimension string) (services.SegmentKey, *models.KpiMetric, uuid.UUID, error) {
	dimension = strings.TrimSpace(dimension)
	if !isValidKpiType(kpiType) || strings.TrimSpace(kpiCode) == "" || dimension == "" {
		return services.SegmentKey{}, nil, uuid.Nil, errSegmentBadKey
	}
	period = services.NormalizeSegmentPeriod(period)
	if year < 2020 || year > 2040 || period == "" {
		return services.SegmentKey{}, nil, uuid.Nil, errSegmentBadPeriod
	}
	metricID, err := uuid.Parse(metricIDRaw)
	if err != nil {
		return services.SegmentKey{}, nil, uuid.Nil, errSegmentNoMetric
	}

	db := h.db.WithContext(c.UserContext())
	var kpi kpiNameRow
	db.Table(kpiNameUnionSQL).Select("k.id, k.code, k.name_en, k.name_ar, k.kpi_type").
		Where("k.kpi_type = ? AND k.code = ?", kpiType, kpiCode).Limit(1).Scan(&kpi)
	if kpi.ID == uuid.Nil {
		return services.SegmentKey{}, nil, uuid.Nil, errSegmentNoKpi
	}
	var metric models.KpiMetric
	if err := db.Where("id = ?", metricID).First(&metric).Error; err != nil {
		return services.SegmentKey{}, nil, uuid.Nil, errSegmentNoMetric
	}
	if metric.KpiID != kpi.ID || metric.KpiType != kpiType {
		return services.SegmentKey{}, nil, uuid.Nil, services.ErrSegmentMetricMismatch
	}
	return services.SegmentKey{
		KpiCode: kpiCode, KpiType: kpiType, MetricID: metricID,
		Year: year, PeriodCode: period, DimensionName: dimension, // SEG-PERIOD
	}, &metric, kpi.ID, nil
}

func (h *KpiPerformanceHandler) splitResponse(c *fiber.Ctx, key services.SegmentKey, result *services.SegmentSaveResult) SegmentGroupResponse {
	metricID := key.MetricID
	builder := newSegmentGroupBuilder(h.db.WithContext(c.UserContext()))
	return builder.group(key.KpiType, key.KpiCode, &metricID, key.Year, key.PeriodCode, key.DimensionName, result.Segments) // SEG-PERIOD
}

// logSegmentChanges writes one audit entry per created, updated or deleted
// segment, with the values before and after.
func (h *KpiPerformanceHandler) logSegmentChanges(c *fiber.Ctx, result *services.SegmentSaveResult) {
	for i := range result.Created {
		s := result.Created[i]
		middleware.LogAction(c, h.actionLogSvc, &services.LogActionParams{
			Action: "create", Module: "kpi", ResourceID: s.ID.String(),
			Description: fmt.Sprintf("Created segment %s/%s (%v) for %s %s", s.DimensionName, s.SegmentName, s.Actual, s.KpiCode, segmentPeriodLabel(s)), // SEG-MONTH: period label (was Q%d %d)
			NewValue:    s.ToSegmentationResponse(), Status: "success",
		})
	}
	for i := range result.Updated {
		ch := result.Updated[i]
		middleware.LogAction(c, h.actionLogSvc, &services.LogActionParams{
			Action: "update", Module: "kpi", ResourceID: ch.After.ID.String(),
			Description: fmt.Sprintf("Updated segment %s/%s (%v → %v) for %s %s", ch.After.DimensionName, ch.After.SegmentName, ch.Before.Actual, ch.After.Actual, ch.After.KpiCode, segmentPeriodLabel(ch.After)), // SEG-MONTH: period label
			OldValue:    ch.Before.ToSegmentationResponse(), NewValue: ch.After.ToSegmentationResponse(), Status: "success",
		})
	}
	for i := range result.Deleted {
		s := result.Deleted[i]
		middleware.LogAction(c, h.actionLogSvc, &services.LogActionParams{
			Action: "delete", Module: "kpi", ResourceID: s.ID.String(),
			Description: fmt.Sprintf("Deleted segment %s/%s (%v) for %s %s", s.DimensionName, s.SegmentName, s.Actual, s.KpiCode, segmentPeriodLabel(s)), // SEG-MONTH: period label
			OldValue:    s.ToSegmentationResponse(), Status: "success",
		})
	}
}

// segmentPeriodLabel is "Feb 2026", "Q1 2026", "H1 2026" or "2026".
// SEG-PERIOD (was quarter / month based, SEG-MONTH).
func segmentPeriodLabel(s models.KpiSegmentation) string {
	return services.SegmentPeriodLabel(rowPeriod(s), s.Year)
}

// periodOf is a request's period: period_code, or else the quarter and
// optional month older clients send. SEG-PERIOD.
func periodOf(code string, quarter, month int) string {
	if code != "" {
		return code
	}
	return services.LegacySegmentPeriod(quarter, month)
}

// rowPeriod is a segment's period code (from quarter + month on a row
// saved before period_code existed). SEG-PERIOD.
func rowPeriod(s models.KpiSegmentation) string {
	if s.PeriodCode != "" {
		return s.PeriodCode
	}
	return services.LegacySegmentPeriod(s.Quarter, s.Month)
}

// segmentLevel is a valid period type for summaries, year by default.
// SEG-PERIOD.
func segmentLevel(level string) string {
	switch level {
	case services.SegPeriodMonth, services.SegPeriodQuarter, services.SegPeriodHalf, services.SegPeriodYear:
		return level
	}
	return services.SegPeriodYear
}

func segmentUserID(c *fiber.Ctx) *uuid.UUID {
	if id, ok := c.Locals(constants.ContextKeys.UserID).(uuid.UUID); ok && id != uuid.Nil {
		return &id
	}
	return nil
}

// departmentOrKeep is the department a save gives a segment: raw when the
// request sent department_id ("" clears it), otherwise the current one, so a
// client that does not send the field never wipes it.
func departmentOrKeep(raw *string, current *uuid.UUID) *uuid.UUID {
	if raw == nil {
		return current
	}
	return parseOptionalUUID(raw)
}

func parseOptionalUUID(raw *string) *uuid.UUID {
	if raw == nil || *raw == "" {
		return nil
	}
	id, err := uuid.Parse(*raw)
	if err != nil {
		return nil
	}
	return &id
}

// segmentErrorResponse maps segmentation errors to HTTP responses. Rule
// violations carry a machine-readable code and details for the dialog.
func segmentErrorResponse(c *fiber.Ctx, err error) error {
	return segmentErrorResponseWith(c, err, "kpi_segment_allocation_exceeded_fmt")
}

// SEG-LIMIT: the Add/Edit Segment dialog's over-total message also says the
// "Limit total to the metric Actual" box can be unticked.
func segmentSplitErrorResponse(c *fiber.Ctx, err error) error {
	return segmentErrorResponseWith(c, err, "kpi_segment_split_limit_exceeded_fmt")
}

func segmentErrorResponseWith(c *fiber.Ctx, err error, exceededKey string) error {
	ctx := c.UserContext()
	fail := func(status int, code, message string, details fiber.Map) error {
		c.Locals(utils.LocalErrorMessage, message)
		body := fiber.Map{"success": false, "error": message, "code": code}
		if details != nil {
			body["details"] = details
		}
		return c.Status(status).JSON(body)
	}

	var exceeded *services.ErrSegmentAllocationExceeded
	var notEqual *services.ErrSegmentAllocationNotEqual // SEG-EXACT
	var unavailable *services.ErrSegmentActualUnavailable
	switch {
	case errors.As(err, &notEqual): // SEG-EXACT
		return fail(fiber.StatusUnprocessableEntity, "SEGMENT_ALLOCATION_NOT_EQUAL",
			i18n.Tf(ctx, "kpi_segment_allocation_not_equal_fmt", notEqual.Allocated, notEqual.Actual, notEqual.Remaining),
			fiber.Map{"actual": notEqual.Actual, "allocated": notEqual.Allocated, "remaining": notEqual.Remaining})
	case errors.As(err, &exceeded):
		return fail(fiber.StatusUnprocessableEntity, "SEGMENT_ALLOCATION_EXCEEDED",
			i18n.Tf(ctx, exceededKey, exceeded.Allocated, exceeded.Over, exceeded.Actual),
			fiber.Map{"actual": exceeded.Actual, "allocated": exceeded.Allocated, "over": exceeded.Over})
	case errors.As(err, &unavailable):
		a := unavailable.Actual
		msg := i18n.T(ctx, "kpi_segment_actual_"+a.Reason)
		if a.Reason == services.SegmentActualIncompleteQuarter {
			msg = i18n.Tf(ctx, "kpi_segment_actual_incomplete_quarter", a.ApprovedPeriods, a.RequiredPeriods)
		}
		return fail(fiber.StatusUnprocessableEntity, "SEGMENT_ACTUAL_UNAVAILABLE", msg, fiber.Map{"actual": a})
	case errors.Is(err, services.ErrSegmentVersionConflict):
		return fail(fiber.StatusConflict, "SEGMENT_VERSION_CONFLICT", i18n.T(ctx, "kpi_segment_version_conflict"), nil)
	case errors.Is(err, services.ErrSegmentDuplicate):
		return fail(fiber.StatusConflict, "SEGMENT_DUPLICATE", i18n.T(ctx, "kpi_segment_duplicate"), nil)
	case errors.Is(err, services.ErrSegmentNotFound):
		return fail(fiber.StatusNotFound, "SEGMENT_NOT_FOUND", i18n.T(ctx, "not_found"), nil)
	case errors.Is(err, services.ErrSegmentInvalid):
		return fail(fiber.StatusBadRequest, "SEGMENT_INVALID", i18n.T(ctx, "kpi_segment_invalid"), nil)
	case errors.Is(err, services.ErrSegmentMetricMismatch):
		return fail(fiber.StatusBadRequest, "SEGMENT_METRIC_MISMATCH", i18n.T(ctx, "kpi_segment_metric_mismatch"), nil)
	case errors.Is(err, errSegmentLegacy):
		return fail(fiber.StatusUnprocessableEntity, "SEGMENT_LEGACY", i18n.T(ctx, "kpi_segment_legacy"), nil)
	case errors.Is(err, errSegmentNoKpi):
		return fail(fiber.StatusNotFound, "SEGMENT_KPI_NOT_FOUND", i18n.T(ctx, "kpi_segment_kpi_not_found"), nil)
	case errors.Is(err, errSegmentNoMetric):
		return fail(fiber.StatusBadRequest, "SEGMENT_METRIC_NOT_FOUND", i18n.T(ctx, "kpi_segment_metric_required"), nil)
	case errors.Is(err, errSegmentBadKey), errors.Is(err, errSegmentBadPeriod):
		return fail(fiber.StatusBadRequest, "SEGMENT_INVALID_KEY", i18n.T(ctx, "kpi_segment_invalid_key"), nil)
	}
	return utils.InternalErrorResponse(c, err, i18n.T(ctx, "kpi_segment_save_failed"))
}
