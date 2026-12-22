package services

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"math"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/automax/backend/internal/models"
	"github.com/automax/backend/internal/repository"
	"github.com/automax/backend/pkg/constants"
	"github.com/automax/backend/pkg/fonts"
	"github.com/automax/backend/pkg/i18n"
	"github.com/automax/backend/pkg/utils"
	"github.com/google/uuid"
	"github.com/jung-kurt/gofpdf"
	"github.com/xuri/excelize/v2"
	"golang.org/x/text/cases"
	"golang.org/x/text/language"
)

type ReportService interface {
	// Report CRUD
	CreateReport(ctx context.Context, req *models.ReportCreateRequest, userID uuid.UUID) (*models.ReportResponse, error)
	GetReport(ctx context.Context, id uuid.UUID, userID uuid.UUID) (*models.ReportResponse, error)
	ListReports(ctx context.Context, filter *models.ReportFilter) ([]models.ReportResponse, int64, error)
	UpdateReport(ctx context.Context, id uuid.UUID, req *models.ReportUpdateRequest, userID uuid.UUID) (*models.ReportResponse, error)
	DeleteReport(ctx context.Context, id uuid.UUID, userID uuid.UUID) error
	DuplicateReport(ctx context.Context, id uuid.UUID, userID uuid.UUID) (*models.ReportResponse, error)

	// Report Execution
	ExecuteReport(ctx context.Context, id uuid.UUID, req *models.ReportExecuteRequest, userID uuid.UUID) (*models.ReportResultResponse, error)
	PreviewReport(ctx context.Context, req *models.ReportCreateRequest) (*models.ReportResultResponse, error)
	QueryReport(ctx context.Context, req *models.ReportQueryRequest) (*models.ReportQueryResponse, error)
	ExportReport(ctx context.Context, req *models.ReportExportRequest) ([]byte, string, string, error)
	GetExecutionHistory(ctx context.Context, reportID uuid.UUID, page, limit int) ([]models.ReportExecutionResponse, int64, error)

	// Metadata
	GetDataSources(ctx context.Context) []models.DataSourceInfo
}

// queryHandlerFn is the unified signature all data-source handlers must satisfy.
type queryHandlerFn func(
	ctx context.Context,
	filters []models.ReportFilterConfig,
	sorting *models.ReportSortConfig,
	page, limit int,
) ([]map[string]interface{}, int64, error)

type reportService struct {
	reportRepo         repository.ReportRepository
	rejectionLogRepo   repository.RejectionLogRepository
	locationRepo       repository.LocationRepository
	classificationRepo repository.ClassificationRepository
	workflowRepo       repository.WorkflowRepository
	queryHandlers      map[string]queryHandlerFn // ← single registry
}

func NewReportService(
	reportRepo repository.ReportRepository,
	rejectionLogRepo repository.RejectionLogRepository,
	locationRepo repository.LocationRepository,
	classificationRepo repository.ClassificationRepository,
	workflowRepo repository.WorkflowRepository,

) ReportService {
	// return &reportService{
	// 	reportRepo:       reportRepo,
	// 	rejectionLogRepo: rejectionLogRepo,
	// }
	s := &reportService{
		reportRepo:         reportRepo,
		rejectionLogRepo:   rejectionLogRepo,
		locationRepo:       locationRepo,
		classificationRepo: classificationRepo,
		workflowRepo:       workflowRepo,
	}
	// All four switch statements collapse into this one map.
	// Adding a new data source = one line here, zero changes elsewhere.
	s.queryHandlers = map[string]queryHandlerFn{
		"incidents":                 reportRepo.ExecuteIncidentQuery,
		"requests":                  reportRepo.ExecuteRequestQuery,
		"users":                     reportRepo.ExecuteUserQuery,
		"users_performance":         reportRepo.ExecuteUserPerformanceQuery,
		"performance_department":    reportRepo.ExecuteDepartmentPerformanceQuery,
		"performance_closure":       reportRepo.ExecuteClosurePerformanceQuery,
		"performance_sla":           reportRepo.ExecuteSLAPerformanceQuery,
		"performance_channel":       reportRepo.ExecuteChannelPerformanceQuery,
		"workflows":                 reportRepo.ExecuteWorkflowQuery,
		"departments":               reportRepo.ExecuteDepartmentQuery,
		"locations":                 reportRepo.ExecuteLocationQuery,
		"classifications":           reportRepo.ExecuteClassificationQuery,
		"rejection_logs":            rejectionLogRepo.ExecuteRejectionLogQuery,
		"action_logs":               reportRepo.ExecuteActionLogQuery,
		"locations_by_count":        reportRepo.ExecuteLocationCountQuery,
		"locations_by_status":       reportRepo.ExecuteLocationCountByStatusQuery,
		"classifications_by_count":  reportRepo.ExecuteClassificationCountQuery,
		"classifications_by_status": reportRepo.ExecuteClassificationCountByStatusQuery,
		"departments_by_count":      reportRepo.ExecuteDepartmentCountQuery,
		"departments_by_status":     reportRepo.ExecuteDepartmentCountByStatusQuery,
		"eo_records":                reportRepo.ExecuteEORecordQuery,
	}
	return s
}

// Report CRUD

func (s *reportService) CreateReport(ctx context.Context, req *models.ReportCreateRequest, userID uuid.UUID) (*models.ReportResponse, error) {
	columnsJSON, _ := json.Marshal(req.Config.Columns)
	filtersJSON, _ := json.Marshal(req.Config.Filters)
	sortingJSON, _ := json.Marshal(req.Config.Sorting)

	report := &models.Report{
		Name:          req.Name,
		NameAr:        req.NameAr,
		Description:   req.Description,
		DescriptionAr: req.DescriptionAr,
		TimestampKey:  req.TimestampKey,
		DataSource:    req.DataSource,
		Columns:       string(columnsJSON),
		Filters:       string(filtersJSON),
		Sorting:       string(sortingJSON),
		OutputFormat:  "table",
		IsPublic:      req.IsPublic,
		CreatedByID:   userID,
	}

	if err := s.reportRepo.Create(ctx, report); err != nil {
		return nil, err
	}

	return s.GetReport(ctx, report.ID, userID)
}

// ErrReportAccessDenied is returned when a caller is neither the report's
// creator nor allowed by its public flag.
var ErrReportAccessDenied = errors.New("you do not have access to this report")

// assertReportVisible allows access only to the report's creator, or to anyone
// once the report has been marked public.
func assertReportVisible(report *models.Report, userID uuid.UUID) error {
	if report.CreatedByID == userID || report.IsPublic {
		return nil
	}
	return ErrReportAccessDenied
}

func (s *reportService) GetReport(ctx context.Context, id uuid.UUID, userID uuid.UUID) (*models.ReportResponse, error) {
	report, err := s.reportRepo.FindByIDWithRelations(ctx, id)
	if err != nil {
		return nil, err
	}
	if err := assertReportVisible(report, userID); err != nil {
		return nil, err
	}

	return toReportResponse(report), nil
}

func (s *reportService) ListReports(ctx context.Context, filter *models.ReportFilter) ([]models.ReportResponse, int64, error) {
	reports, total, err := s.reportRepo.List(ctx, filter)
	if err != nil {
		return nil, 0, err
	}

	responses := make([]models.ReportResponse, len(reports))
	for i, r := range reports {
		responses[i] = *toReportResponse(&r)
	}

	return responses, total, nil
}

func (s *reportService) UpdateReport(ctx context.Context, id uuid.UUID, req *models.ReportUpdateRequest, userID uuid.UUID) (*models.ReportResponse, error) {
	report, err := s.reportRepo.FindByID(ctx, id)
	if err != nil {
		return nil, err
	}

	// Only creator can update (or implement permission check)
	if report.CreatedByID != userID {
		return nil, errors.New(i18n.T(ctx, "only_update_own_reports"))
	}

	if req.Name != "" {
		report.Name = req.Name
	}
	if req.NameAr != "" {
		report.NameAr = req.NameAr
	}
	if req.Description != "" {
		report.Description = req.Description
	}
	if req.DescriptionAr != "" {
		report.DescriptionAr = req.DescriptionAr
	}
	if req.Config != nil {
		if req.Config.Columns != nil {
			columnsJSON, _ := json.Marshal(req.Config.Columns)
			report.Columns = string(columnsJSON)
		}
		if req.Config.Filters != nil {
			filtersJSON, _ := json.Marshal(req.Config.Filters)
			report.Filters = string(filtersJSON)
		}
		if req.Config.Sorting != nil {
			sortingJSON, _ := json.Marshal(req.Config.Sorting)
			report.Sorting = string(sortingJSON)
		}
	}
	if req.IsPublic != nil {
		report.IsPublic = *req.IsPublic
	}
	if req.TimestampKey != "" {
		report.TimestampKey = req.TimestampKey
	}

	if err := s.reportRepo.Update(ctx, report); err != nil {
		return nil, err
	}

	return s.GetReport(ctx, id, userID)
}

func (s *reportService) DeleteReport(ctx context.Context, id uuid.UUID, userID uuid.UUID) error {
	report, err := s.reportRepo.FindByID(ctx, id)
	if err != nil {
		return err
	}

	// Only creator can delete
	if report.CreatedByID != userID {
		return errors.New(i18n.T(ctx, "only_delete_own_reports"))
	}

	return s.reportRepo.Delete(ctx, id)
}

func (s *reportService) DuplicateReport(ctx context.Context, id uuid.UUID, userID uuid.UUID) (*models.ReportResponse, error) {
	original, err := s.reportRepo.FindByID(ctx, id)
	if err != nil {
		return nil, err
	}
	if err := assertReportVisible(original, userID); err != nil {
		return nil, err
	}

	duplicate := &models.Report{
		Name:         original.Name + " (Copy)",
		Description:  original.Description,
		DataSource:   original.DataSource,
		Columns:      original.Columns,
		Filters:      original.Filters,
		Sorting:      original.Sorting,
		Grouping:     original.Grouping,
		OutputFormat: original.OutputFormat,
		IsPublic:     false, // New report is private by default
		IsScheduled:  false, // Don't copy schedule
		Schedule:     "",
		CreatedByID:  userID,
	}

	if err := s.reportRepo.Create(ctx, duplicate); err != nil {
		return nil, err
	}

	return s.GetReport(ctx, duplicate.ID, userID)
}

// dispatchQuery resolves the handler for dataSource and runs it.
// This is the single place that returns "unsupported data source".
func (s *reportService) dispatchQuery(
	ctx context.Context,
	dataSource string,
	filters []models.ReportFilterConfig,
	sorting *models.ReportSortConfig,
	page, limit int,
) ([]map[string]interface{}, int64, error) {
	handler, ok := s.queryHandlers[dataSource]
	if !ok {
		return nil, 0, fmt.Errorf("unsupported data source: %q", dataSource)
	}
	return handler(ctx, filters, sorting, page, limit)
}

// firstSorting extracts the first sort config or nil — used by every caller.
func firstSorting(sorting []models.ReportSortConfig) *models.ReportSortConfig {
	if len(sorting) > 0 {
		return &sorting[0]
	}
	return nil
}

// Report Execution
// resolveColumnLabel returns label_ar when lang=="ar" and it is non-empty, otherwise label.
func resolveColumnLabel(label, labelAr, lang string) string {
	if lang == "ar" && labelAr != "" {
		return labelAr
	}
	return label
}

// applyLangToColumns remaps column labels and matching data-row keys to Arabic when lang=="ar".
func applyLangToColumns(data []map[string]interface{}, cols []models.ColumnField, lang string) ([]map[string]interface{}, []models.ColumnField) {
	if lang != "ar" {
		return data, cols
	}
	remap := make(map[string]string)
	newCols := make([]models.ColumnField, len(cols))
	for i, c := range cols {
		newCols[i] = c
		if c.LabelAr != "" {
			remap[c.Label] = c.LabelAr
			newCols[i].Label = c.LabelAr
		}
	}
	if len(remap) == 0 {
		return data, cols
	}
	newData := make([]map[string]interface{}, len(data))
	for i, row := range data {
		newRow := make(map[string]interface{}, len(row))
		for k, v := range row {
			if ar, ok := remap[k]; ok {
				newRow[ar] = v
			} else {
				newRow[k] = v
			}
		}
		newData[i] = newRow
	}
	return newData, newCols
}

func (s *reportService) QueryReport(ctx context.Context, req *models.ReportQueryRequest) (*models.ReportQueryResponse, error) {
	data, total, err := s.dispatchQuery(ctx,
		req.DataSource, req.Filters, firstSorting(req.Sorting), req.Page, req.Limit,
	)
	if err != nil {
		return nil, err
	}

	lang, _ := ctx.Value(constants.ContextKeys.ACCEPT_LANGUAGE).(string)
	data, resolvedCols := applyLangToColumns(data, req.Columns, lang)

	totalPages := int(total) / req.Limit
	if int(total)%req.Limit > 0 {
		totalPages++
	}
	return &models.ReportQueryResponse{
		Success:    true,
		Data:       data,
		Columns:    resolvedCols,
		TotalItems: total,
		TotalPages: totalPages,
		Page:       req.Page,
		Limit:      req.Limit,
	}, nil
}

func (s *reportService) PreviewReport(ctx context.Context, req *models.ReportCreateRequest) (*models.ReportResultResponse, error) {
	const previewLimit = 50
	data, total, err := s.dispatchQuery(ctx,
		req.DataSource, req.Config.Filters, firstSorting(req.Config.Sorting), 1, previewLimit,
	)
	if err != nil {
		return nil, err
	}
	return &models.ReportResultResponse{
		Columns: req.Config.Columns,
		Data:    data,
		Total:   total,
		Page:    1,
		Limit:   previewLimit,
	}, nil
}

func (s *reportService) ExportReport(ctx context.Context, req *models.ReportExportRequest) ([]byte, string, string, error) {
	const exportLimit = int(math.MaxInt32)
	data, _, err := s.dispatchQuery(ctx,
		req.DataSource, req.Filters, firstSorting(req.Sorting), 1, exportLimit,
	)
	if err != nil {
		return nil, "", "", err
	}

	lang, _ := ctx.Value(constants.ContextKeys.ACCEPT_LANGUAGE).(string)

	title := ""
	if req.Options != nil && req.Options.Title != "" {
		title = req.Options.Title
	}

	if title == "" {
		title = resolveTitle(title, req.DataSource, lang)
	}

	// Resolve user timezone for timestamps and date values
	var tz string
	if req.Options != nil {
		tz = req.Options.Timezone
	}
	loc := utils.ResolveTimezone(tz)
	convertDataTimezone(data, loc)

	filename := "Report"
	if req.DataSource != "" {
		filename = cases.Title(language.English).String(req.DataSource) + "_Report"
	}
	filename += "_" + time.Now().In(loc).Format("2006-01-02_150405")
	filters := s.buildFilterDisplay(ctx, req.Filters)
	if req.Format == "xlsx" {
		xlsxData, err := s.generateExcel(data, req.Columns, title, req.Options, filters, lang)
		if err != nil {
			return nil, "", "", err
		}
		return xlsxData, filename + ".xlsx",
			"application/vnd.openxmlformats-officedocument.spreadsheetml.sheet", nil
	}
	// in ExportReport, change the generatePDF call:
	pdfData, err := s.generatePDF(ctx, data, req.Columns, title, req.Options, filters)
	if err != nil {
		return nil, "", "", err
	}
	return pdfData, filename + ".pdf", "application/pdf", nil
}

func (s *reportService) ExecuteReport(
	ctx context.Context,
	id uuid.UUID,
	req *models.ReportExecuteRequest,
	userID uuid.UUID,
) (*models.ReportResultResponse, error) {
	report, err := s.reportRepo.FindByID(ctx, id)
	if err != nil {
		return nil, err
	}
	if err := assertReportVisible(report, userID); err != nil {
		return nil, err
	}

	// Parse stored config
	var columns []models.ReportColumnConfig
	var filters []models.ReportFilterConfig
	var storedSorting []models.ReportSortConfig
	json.Unmarshal([]byte(report.Columns), &columns)
	json.Unmarshal([]byte(report.Filters), &filters)
	json.Unmarshal([]byte(report.Sorting), &storedSorting)

	if len(req.Filters) > 0 {
		filters = req.Filters
	}

	page := max(req.Page, 1)
	limit := req.Limit
	if limit < 1 || limit > 1000 {
		limit = 100
	}

	// Record execution start
	now := time.Now()
	execution := &models.ReportExecution{
		ReportID:     id,
		ExecutedByID: userID,
		Status:       "running",
		StartedAt:    &now,
	}
	s.reportRepo.CreateExecution(ctx, execution)

	data, total, queryErr := s.dispatchQuery(ctx,
		report.DataSource, filters, firstSorting(storedSorting), page, limit,
	)

	// Record execution result regardless of error
	completedAt := time.Now()
	execution.CompletedAt = &completedAt
	if queryErr != nil {
		execution.Status = "failed"
		execution.Error = queryErr.Error()
	} else {
		execution.Status = "completed"
		execution.ResultCount = int(total)
	}
	s.reportRepo.UpdateExecution(ctx, execution)

	if queryErr != nil {
		return nil, queryErr
	}
	return &models.ReportResultResponse{
		Columns: columns,
		Data:    data,
		Total:   total,
		Page:    page,
		Limit:   limit,
	}, nil
}
func (s *reportService) generateExcel(
	data []map[string]interface{},
	columns []models.ColumnField,
	title string,
	options *models.ReportExportOptions,
	filterDisplay map[string]interface{},
	lang string,
) ([]byte, error) {

	f := excelize.NewFile()
	sheet := "Report"

	// logErr reports a failed layout call instead of discarding it. These are one-off
	// setup calls, so a log line per failure is proportionate; per-cell writes are
	// counted and summarised once at the end of the row loop.
	logErr := func(op string, err error) {
		if err != nil {
			log.Printf("report export: %s failed: %v", op, err)
		}
	}

	logErr("SetSheetName", f.SetSheetName("Sheet1", sheet))

	// Attachment columns expand to one physical column per attachment so every
	// file gets its own cell and its own hyperlink. All layout below is driven
	// by this expanded list, not by the requested columns.
	expanded := expandExportColumns(columns, data)

	// ── Column widths ─────────────────────────────────────────────────────
	if len(expanded) > 0 {
		logErr("SetColWidth(A)", f.SetColWidth(sheet, "A", "A", 8)) // S.No. column
		lastCol, _ := excelize.ColumnNumberToName(len(expanded) + 1)
		logErr("SetColWidth(body)", f.SetColWidth(sheet, "B", lastCol, 27))
	}

	// Determine starting row
	headerRow := 1
	if title != "" {
		headerRow = 2
	}
	dataStartRow := headerRow + 1

	// ── Title row ─────────────────────────────────────────────────────────
	if title != "" {
		lastCol, _ := excelize.ColumnNumberToName(len(expanded) + 1)
		logErr("MergeCell(title)", f.MergeCell(sheet, "A1", lastCol+"1"))
		titleStyle, err := f.NewStyle(&excelize.Style{
			Font:      &excelize.Font{Bold: true, Size: 14},
			Alignment: &excelize.Alignment{Horizontal: "center", Vertical: "center"},
		})
		logErr("NewStyle(title)", err)
		logErr("SetCellValue(title)", f.SetCellValue(sheet, "A1", title))
		logErr("SetCellStyle(title)", f.SetCellStyle(sheet, "A1", "A1", titleStyle))
		logErr("SetRowHeight(title)", f.SetRowHeight(sheet, 1, 32))
	}

	// ── Header style — same as working version ────────────────────────────
	headerStyleId, err := f.NewStyle(&excelize.Style{
		Alignment: &excelize.Alignment{Horizontal: "center", Vertical: "center"},
		Font:      &excelize.Font{Bold: true, Size: 15, Color: "FFFFFF"},
		Fill:      excelize.Fill{Type: "pattern", Color: []string{"3B82F6"}, Pattern: 1},
	})
	if err == nil {
		logErr("SetRowStyle(header)", f.SetRowStyle(sheet, headerRow, headerRow, headerStyleId))
	} else {
		logErr("NewStyle(header)", err)
	}
	logErr("SetRowHeight(header)", f.SetRowHeight(sheet, headerRow, 30))

	// ── Body style ────────────────────────────────────────────────────────
	// Applied to exactly the rows that hold data. It used to be a hardcoded 1000,
	// which left every row past ~1001 of a larger export unformatted.
	bodyStyleId, err := f.NewStyle(&excelize.Style{
		Alignment: &excelize.Alignment{Horizontal: "center", Vertical: "center"},
	})
	if err == nil && len(data) > 0 {
		lastDataRow := dataStartRow + len(data) - 1
		if lastDataRow > excelize.TotalRows {
			lastDataRow = excelize.TotalRows
		}
		logErr("SetRowStyle(body)", f.SetRowStyle(sheet, dataStartRow, lastDataRow, bodyStyleId))
	} else {
		logErr("NewStyle(body)", err)
	}

	// ── Hyperlink style — applied per-cell for attachment/task-id columns ──
	hyperlinkStyleId, _ := f.NewStyle(&excelize.Style{
		Alignment: &excelize.Alignment{Horizontal: "center", Vertical: "center"},
		Font:      &excelize.Font{Color: "0000EE", Underline: "single"},
	})

	// ── Plain-URL style — for cells past the worksheet hyperlink budget.
	// Deliberately not blue/underlined: a cell that is not a link must not look
	// like one.
	plainURLStyleId, _ := f.NewStyle(&excelize.Style{
		Alignment: &excelize.Alignment{Horizontal: "left", Vertical: "center"},
	})

	// excelize stores at most TotalSheetHyperlinks (65529) hyperlinks per worksheet
	// and returns ErrTotalSheetHyperlinks beyond that. That error used to be
	// discarded, so over-cap cells kept their "Attachment N" label and the
	// hyperlink styling while carrying no link at all — on a 90k-row export that
	// silently affected 109k cells. Past the budget we now write the raw URL as
	// plain text instead, so nothing is lost and nothing looks clickable in error.
	linkBudget := excelize.TotalSheetHyperlinks
	linkCount, degradedLinks := 0, 0

	// ── Overflow style — for the last attachment cell of a row that carries more
	// attachments than the sheet is wide. Wrapped so the spilled URLs stay readable.
	overflowStyleId, _ := f.NewStyle(&excelize.Style{
		Alignment: &excelize.Alignment{Horizontal: "left", Vertical: "top", WrapText: true},
		Font:      &excelize.Font{Color: "0000EE", Underline: "single"},
	})

	// failedWrites counts per-cell write errors. Logging each one on a 90k-row export
	// would flood the log, so they are summarised once after the row loop.
	failedWrites := 0
	setCell := func(cell string, v interface{}) {
		if err := f.SetCellValue(sheet, cell, v); err != nil {
			failedWrites++
		}
	}

	// writeLink writes a labelled hyperlink under the given style, falling back to
	// the raw URL as plain text once the budget is spent or if excelize rejects it.
	writeLink := func(cell, label, url string, styleID int) {
		if linkCount < linkBudget {
			setCell(cell, label)
			if err := f.SetCellHyperLink(sheet, cell, url, "External"); err == nil {
				f.SetCellStyle(sheet, cell, cell, styleID)
				linkCount++
				return
			}
		}
		setCell(cell, url)
		f.SetCellStyle(sheet, cell, cell, plainURLStyleId)
		degradedLinks++
	}

	// ── Write headers ─────────────────────────────────────────────────────
	headerRowStr := strconv.Itoa(headerRow)
	setCell("A"+headerRowStr, "#")
	for i, ec := range expanded {
		colName, _ := excelize.ColumnNumberToName(i + 2)
		label := resolveColumnLabel(ec.field.Label, ec.field.LabelAr, lang)
		// Only number the header when the field actually spans several columns,
		// so single-attachment reports keep their plain label.
		if ec.attachIdx >= 0 && ec.attachSpan > 1 {
			label = fmt.Sprintf("%s %d", label, ec.attachIdx+1)
		}
		setCell(colName+headerRowStr, label)
	}

	// ── Write data rows ───────────────────────────────────────────────────
	for rowIdx, row := range data {
		rowNum := dataStartRow + rowIdx
		excelRow := strconv.Itoa(rowNum)
		setCell("A"+excelRow, rowIdx+1)
		for colIdx, ec := range expanded {
			colName, _ := excelize.ColumnNumberToName(colIdx + 2)
			cell := colName + excelRow
			col := ec.field
			raw := row[col.Label]

			switch {
			case ec.attachIdx >= 0:
				// One attachment per cell, one hyperlink per cell. Read the raw value —
				// formatting the slice first would collapse it to a single token.
				urls := attachmentURLs(raw)
				switch {
				case ec.attachIdx >= len(urls):
					setCell(cell, "-")

				case ec.attachIdx == ec.attachSpan-1 && len(urls) > ec.attachSpan:
					// Safety net only. attachmentColumnSpan uses the exact maximum, so
					// no row should exceed the width; this can fire only if the span was
					// clamped by excelMaxColumns. Keep a working link to this one and
					// spill the rest into the same cell so no URL is ever dropped.
					extra := urls[ec.attachIdx+1:]
					label, spilled := spillLabel(ec.attachIdx+1, extra)
					writeLink(cell, label, urls[ec.attachIdx], overflowStyleId)
					// Without an explicit height the wrapped URLs are invisible.
					h := float64(spilled+1) * 14
					if h > excelize.MaxRowHeight {
						h = excelize.MaxRowHeight
					}
					logErr("SetRowHeight(spill)", f.SetRowHeight(sheet, rowNum, h))

				default:
					writeLink(cell, fmt.Sprintf("Attachment %d", ec.attachIdx+1),
						urls[ec.attachIdx], hyperlinkStyleId)
				}

			default:
				val := ""
				if raw != nil {
					val = formatExportValue(col.Label, raw)
				}
				switch {
				case isTaskIdCol(col.Label) && val != "" &&
					(strings.HasPrefix(val, "http://") || strings.HasPrefix(val, "https://")):
					// Task-id links draw on the same per-worksheet budget.
					writeLink(cell, extractTaskLabel(val), val, hyperlinkStyleId)
				default:
					if val == "" {
						val = "-"
					}
					setCell(cell, val)
				}
			}
		}
	}

	if degradedLinks > 0 {
		log.Printf("report export: worksheet hyperlink cap (%d) reached — %d cell(s) written as plain-text URLs instead of links",
			linkBudget, degradedLinks)
	}
	if failedWrites > 0 {
		log.Printf("report export: %d cell write(s) were rejected by excelize and are missing from the sheet", failedWrites)
	}

	// ── Freeze pane ───────────────────────────────────────────────────────
	freezeCell := "A" + strconv.Itoa(dataStartRow)
	logErr("SetPanes", f.SetPanes(sheet, &excelize.Panes{
		Freeze:      true,
		YSplit:      headerRow,
		TopLeftCell: freezeCell,
		ActivePane:  "bottomLeft",
	}))

	// ── Filters & Stats ───────────────────────────────────────────────────
	currentRow := dataStartRow + len(data) + 2 // one blank row after last data row
	lastDataCol, _ := excelize.ColumnNumberToName(len(expanded) + 1)

	if len(filterDisplay) > 0 {
		filterKeys := make([]string, 0, len(filterDisplay))
		for k := range filterDisplay {
			filterKeys = append(filterKeys, k)
		}
		sort.Strings(filterKeys)

		filterHeaderStyle, _ := f.NewStyle(&excelize.Style{
			Font: &excelize.Font{Bold: true, Size: 10},
			Fill: excelize.Fill{Type: "pattern", Color: []string{"E8EDF5"}, Pattern: 1},
		})
		rowStr := strconv.Itoa(currentRow)
		logErr("MergeCell(filters)", f.MergeCell(sheet, "A"+rowStr, lastDataCol+rowStr))
		setCell("A"+rowStr, "Filters:")
		f.SetCellStyle(sheet, "A"+rowStr, lastDataCol+rowStr, filterHeaderStyle)
		currentRow++

		filterRowStyle, _ := f.NewStyle(&excelize.Style{
			Fill: excelize.Fill{Type: "pattern", Color: []string{"F5F7FA"}, Pattern: 1},
		})
		for _, k := range filterKeys {
			v := filterDisplay[k]
			rawKey := stripSortPrefix(k)
			label := cases.Title(language.English).String(strings.ReplaceAll(rawKey, "_", " "))
			rowStr = strconv.Itoa(currentRow)
			setCell("A"+rowStr, label+":")
			setCell("B"+rowStr, formatFilterValue("", v))
			f.SetCellStyle(sheet, "A"+rowStr, "B"+rowStr, filterRowStyle)
			currentRow++
		}

		statsStyle, _ := f.NewStyle(&excelize.Style{
			Font: &excelize.Font{Bold: true, Size: 10, Color: "3B82F6"},
			Fill: excelize.Fill{Type: "pattern", Color: []string{"E8EDF5"}, Pattern: 1},
		})
		rowStr = strconv.Itoa(currentRow)
		setCell("A"+rowStr, fmt.Sprintf("Total Rows: %d", len(data)))
		f.SetCellStyle(sheet, "A"+rowStr, "A"+rowStr, statsStyle)
		currentRow += 2 // blank row before timestamp
	}

	// ── Timestamp (uses user timezone) ────────────────────────────────────
	if options != nil && options.IncludeTimestamp {
		loc := utils.ResolveTimezone(options.Timezone)
		setCell("A"+strconv.Itoa(currentRow),
			fmt.Sprintf("Generated: %s", time.Now().In(loc).Format("2006-01-02 15:04:05")))
	}

	// ── Output ────────────────────────────────────────────────────────────
	var buf bytes.Buffer
	if err := f.Write(&buf); err != nil {
		return nil, fmt.Errorf("excel write error: %w", err)
	}
	return buf.Bytes(), nil
}

// computeFilterBoxH returns the height of the filter+stats box drawn by drawFiltersAndStats.
func computeFilterBoxH(filterDisplay map[string]interface{}) float64 {
	const lineH = 5.5
	const padding = 3.0
	filterLines := 1 + len(filterDisplay) // "Filters:" header + one line per entry
	statsLines := 2                       // "Total Rows" + "Total Pages"
	maxLines := filterLines
	if statsLines > maxLines {
		maxLines = statsLines
	}
	return float64(maxLines)*lineH + padding*2
}

// computeActualPageCount simulates the row-drawing loop to return the real page count.
// firstPageDataY is the Y coordinate where the first data row will be drawn.
func computeActualPageCount(
	pdf *gofpdf.Fpdf,
	data []map[string]interface{},
	columns []models.ColumnField,
	colWidths []float64,
	firstPageDataY float64,
	hdrH float64,
	lineH float64,
	baseFontSize float64,
	rtlMode bool,
	setFont func(string, float64, string),
) int {
	const pageH = 210.0
	const leftMargin = 16.0
	bottomBound := pageH - leftMargin

	colCount := len(columns)
	minRowH := lineH + 2
	currentY := firstPageDataY
	pages := 1

	renderWidths := colWidths
	if rtlMode {
		renderWidths = reverseWidths(colWidths)
	}

	for _, row := range data {
		vals := make([]string, colCount)
		// attachLines mirrors the per-URL row-height rule generatePDF applies to
		// attachment columns. Without it this pre-pass measured attachment cells as
		// ordinary text and the page count drifted from what actually got rendered.
		attachLines := make([]int, colCount)
		for i, col := range columns {
			v := row[col.Label]
			if isAttachmentCol(col.Label) {
				if n := len(attachmentURLs(v)); n > 0 {
					attachLines[i] = n
				} else {
					attachLines[i] = 1
				}
				continue
			}
			if v == nil {
				vals[i] = ""
			} else {
				vals[i] = formatExportValue(col.Label, v)
			}
		}
		if rtlMode {
			vals = reverseStrings(vals)
			attachLines = reverseInts(attachLines)
		}

		rowH := minRowH
		for i := range columns {
			if attachLines[i] > 0 {
				if needed := float64(attachLines[i])*lineH + 2; needed > rowH {
					rowH = needed
				}
				continue
			}
			setFont("", baseFontSize, vals[i])
			nb := len(pdf.SplitLines([]byte(vals[i]), renderWidths[i]-2))
			if nb < 1 {
				nb = 1
			}
			if needed := float64(nb)*lineH + 2; needed > rowH {
				rowH = needed
			}
		}

		if currentY+rowH > bottomBound {
			pages++
			currentY = leftMargin + hdrH
		}
		currentY += rowH
	}

	if pages < 1 {
		return 1
	}
	return pages
}

func computeColWidths(pageWidth float64, colCount int) []float64 {
	if colCount == 0 {
		return nil
	}
	// Always divide equally — same as table-layout:fixed in HTML
	// No clamping min/max: let the math decide, just like the browser does
	colWidth := pageWidth / float64(colCount)
	widths := make([]float64, colCount)
	for i := range widths {
		widths[i] = colWidth
	}
	return widths
}

func truncateRunes(s string, maxRunes int) string {
	runes := []rune(s)
	if len(runes) <= maxRunes {
		return s
	}
	return string(runes[:maxRunes-3]) + "..."
}

func isRTL(s string) bool {
	for _, r := range s {
		if r >= 0x0600 && r <= 0x06FF {
			return true
		}
		if r >= 0x0590 && r <= 0x05FF {
			return true
		}
	}
	return false
}

func reverseColumns(cols []models.ColumnField) []models.ColumnField {
	out := make([]models.ColumnField, len(cols))
	for i, c := range cols {
		out[len(cols)-1-i] = c
	}
	return out
}

func reverseWidths(w []float64) []float64 {
	out := make([]float64, len(w))
	for i, v := range w {
		out[len(w)-1-i] = v
	}
	return out
}

func reverseStrings(s []string) []string {
	out := make([]string, len(s))
	for i, v := range s {
		out[len(s)-1-i] = v
	}
	return out
}

func reverseInts(s []int) []int {
	out := make([]int, len(s))
	for i, v := range s {
		out[len(s)-1-i] = v
	}
	return out
}

func reverseStringSlices(s [][]string) [][]string {
	out := make([][]string, len(s))
	for i, v := range s {
		out[len(s)-1-i] = v
	}
	return out
}

func setupArabicFont(pdf *gofpdf.Fpdf) {
	if len(fonts.NotoArabicRegular) == 0 {
		log.Println("WARNING: Arabic font not loaded, will fall back to Arial")
		return
	}
	pdf.AddUTF8FontFromBytes("NotoArabic", "", fonts.NotoArabicRegular)
	pdf.AddUTF8FontFromBytes("NotoArabic", "B", fonts.NotoArabicRegular)
}

func (s *reportService) generatePDF(
	ctx context.Context,
	data []map[string]interface{},
	columns []models.ColumnField,
	title string,
	options *models.ReportExportOptions,
	filterDisplay map[string]interface{}, // NEW
) ([]byte, error) {

	lang, _ := ctx.Value(constants.ContextKeys.ACCEPT_LANGUAGE).(string)
	rtlMode := lang == "ar" || lang == "he" || isRTL(title)
	arabicLoaded := len(fonts.NotoArabicRegular) > 0
	// log.Println("RTL Mode: ", rtlMode)
	pdf := gofpdf.New("L", "mm", "A4", "")
	pdf.SetMargins(16, 16, 16) // match HTML template: @page { margin: 16mm }
	pdf.SetAutoPageBreak(true, 16)

	setupArabicFont(pdf)
	pdf.AddPage()

	// A4 landscape = 297mm wide; 297 - 16 - 16 = 265mm usable (matches HTML template)
	pageWidth := 265.0
	const snoWidth = 12.0 // fixed width for the serial-number column
	colCount := len(columns)
	colWidths := computeColWidths(pageWidth-snoWidth, colCount)

	// Body font: 9pt (≈ HTML 12px). Scale down for many columns.
	baseFontSize := 9.0
	switch {
	case colCount > 20:
		baseFontSize = 6.5
	case colCount > 15:
		baseFontSize = 7.5
	case colCount > 10:
		baseFontSize = 8.0
	}
	// Header font: 1pt above body — readable but never larger than the column width allows.
	headerFontSize := baseFontSize + 1.0

	// lineH: height of one wrapped text line — 1pt ≈ 0.353mm, add ~2mm padding
	lineH := baseFontSize*0.353 + 2.2

	const leftMargin = 16.0
	const pageH = 210.0 // A4 height in mm

	setFont := func(style string, size float64, text string) {
		if arabicLoaded && (rtlMode || isRTL(text)) {
			pdf.SetFont("NotoArabic", style, size)
		} else {
			pdf.SetFont("Arial", style, size)
		}
	}

	drawHeader := func() {
		pdf.SetFillColor(244, 246, 248)
		pdf.SetTextColor(34, 34, 34)

		orderedCols := columns
		orderedWidths := colWidths
		if rtlMode {
			orderedCols = reverseColumns(columns)
			orderedWidths = reverseWidths(colWidths)
		}

		// Measure every label at the header font to find the tallest column,
		// then size the row to fit — prevents text being clipped or overflowing.
		setFont("B", headerFontSize, "")
		maxLines := 1
		for i, col := range orderedCols {
			hdrLabel := resolveColumnLabel(col.Label, col.LabelAr, lang)
			nb := len(pdf.SplitLines([]byte(hdrLabel), orderedWidths[i]-2))
			if nb < 1 {
				nb = 1
			}
			if nb > maxLines {
				maxLines = nb
			}
		}
		hdrH := float64(maxLines)*lineH + 3.5

		startY := pdf.GetY()
		curX := leftMargin

		// Serial number header cell (always at the visual left)
		pdf.SetFillColor(244, 246, 248)
		pdf.Rect(curX, startY, snoWidth, hdrH, "FD")
		pdf.SetXY(curX+1, startY+1)
		setFont("B", headerFontSize, "")
		pdf.MultiCell(snoWidth-2, lineH, "#", "", "C", false)
		curX += snoWidth

		for i, col := range orderedCols {
			hdrLabel := resolveColumnLabel(col.Label, col.LabelAr, lang)
			pdf.SetFillColor(244, 246, 248)
			pdf.Rect(curX, startY, orderedWidths[i], hdrH, "FD")
			pdf.SetXY(curX+1, startY+1)
			setFont("B", headerFontSize, hdrLabel)
			pdf.MultiCell(orderedWidths[i]-2, lineH, hdrLabel, "", "C", false)
			curX += orderedWidths[i]
		}
		pdf.SetXY(leftMargin, startY+hdrH)

		pdf.SetTextColor(0, 0, 0)
		pdf.SetFillColor(255, 255, 255)
	}

	// ── Title ────────────────────────────────────────────────────────────────
	setFont("B", 14, title)
	pdf.SetTextColor(0, 0, 0)
	pdf.CellFormat(0, 10, title, "", 1, "C", false, 0, "")
	pdf.Ln(3)

	// ── Timestamp ────────────────────────────────────────────────────────────
	// ── Timestamp (uses user timezone) ───────────────────────────────────────────
	if options != nil && options.IncludeTimestamp {
		loc := utils.ResolveTimezone(options.Timezone)
		setFont("", 9, "")
		pdf.SetTextColor(128, 128, 128)
		if lang == "ar" {
			pdf.CellFormat(0, 6, fmt.Sprintf("تاريخ الإنشاء: %s", time.Now().In(loc).Format("2006-01-02 15:04:05")), "", 1, "C", false, 0, "")
		} else {
			pdf.CellFormat(0, 6, fmt.Sprintf("Generated: %s", time.Now().In(loc).Format("2006-01-02 15:04:05")), "", 1, "C", false, 0, "")
		}
		pdf.SetTextColor(0, 0, 0)
		pdf.Ln(3)
	}

	// ── Filters + Stats (first page only) ────────────────────────────────────────
	// Measure header height (same logic as drawHeader) so we can compute the real
	// Y where data rows start on the first page — needed for accurate page count.
	setFont("B", headerFontSize, "")
	hdrMaxLines := 1
	for i, col := range columns {
		nb := len(pdf.SplitLines([]byte(resolveColumnLabel(col.Label, col.LabelAr, lang)), colWidths[i]-2))
		if nb < 1 {
			nb = 1
		}
		if nb > hdrMaxLines {
			hdrMaxLines = nb
		}
	}
	measuredHdrH := float64(hdrMaxLines)*lineH + 3.5
	// firstPageDataY = current cursor + filter-box height + 4mm gap + Ln(2) + header
	firstPageDataY := pdf.GetY() + computeFilterBoxH(filterDisplay) + 4.0 + 2.0 + measuredHdrH
	actualPageCount := computeActualPageCount(pdf, data, columns, colWidths, firstPageDataY, measuredHdrH, lineH, baseFontSize, rtlMode, setFont)

	drawFiltersAndStats(pdf, filterDisplay, len(data), actualPageCount, setFont, lang)
	pdf.Ln(2)

	// ── Table header ─────────────────────────────────────────────────────────────
	drawHeader()

	// ── Rows ─────────────────────────────────────────────────────────────────
	// minRowH: a row must be at least this tall even when content is short
	minRowH := lineH + 2
	bottomBound := pageH - leftMargin // leave 16mm bottom margin

	fill := false
	for rowIdx, row := range data {
		// Build values without truncation — MultiCell will wrap long text
		vals := make([]string, colCount)
		// Attachment columns are read from the raw row value: they hold a []string, and
		// formatting it first would collapse the list into a single unusable token.
		attachVals := make([][]string, colCount)
		for i, col := range columns {
			v := row[col.Label]
			if isAttachmentCol(col.Label) {
				attachVals[i] = attachmentURLs(v)
				continue
			}
			if v == nil {
				vals[i] = ""
			} else {
				vals[i] = formatExportValue(col.Label, v)
			}
		}

		renderCols := columns
		renderWidths := colWidths
		renderVals := vals
		renderAttach := attachVals
		if rtlMode {
			renderCols = reverseColumns(columns)
			renderWidths = reverseWidths(colWidths)
			renderVals = reverseStrings(vals)
			renderAttach = reverseStringSlices(attachVals)
		}

		// Calculate the tallest cell in this row to fix uniform row height
		rowH := minRowH
		for i := range renderCols {
			if isAttachmentCol(renderCols[i].Label) {
				n := len(renderAttach[i])
				if n < 1 {
					n = 1
				}
				if needed := float64(n)*lineH + 2; needed > rowH {
					rowH = needed
				}
				continue
			}
			setFont("", baseFontSize, renderVals[i])
			nb := len(pdf.SplitLines([]byte(renderVals[i]), renderWidths[i]-2))
			if nb < 1 {
				nb = 1
			}
			needed := float64(nb)*lineH + 2
			if needed > rowH {
				rowH = needed
			}
		}

		startY := pdf.GetY()

		// Page break before drawing (check combined height)
		if startY+rowH > bottomBound {
			pdf.AddPage()
			drawHeader()
			startY = pdf.GetY()
		}

		// Alternating row background
		var fillR, fillG, fillB int
		if fill {
			fillR, fillG, fillB = 240, 245, 255
		} else {
			fillR, fillG, fillB = 255, 255, 255
		}

		curX := leftMargin

		// Serial number cell (always at the visual left)
		snoVal := strconv.Itoa(rowIdx + 1)
		setFont("", baseFontSize, "")
		pdf.SetFillColor(fillR, fillG, fillB)
		pdf.Rect(curX, startY, snoWidth, rowH, "F")
		pdf.SetDrawColor(51, 51, 51)
		pdf.Rect(curX, startY, snoWidth, rowH, "D")
		pdf.SetXY(curX+1, startY+1)
		pdf.MultiCell(snoWidth-2, lineH, snoVal, "", "C", false)
		curX += snoWidth

		for i := range renderCols {
			val := renderVals[i]
			// Background fill
			pdf.SetFillColor(fillR, fillG, fillB)
			pdf.Rect(curX, startY, renderWidths[i], rowH, "F")
			// Border (border: 1px solid #333)
			pdf.SetDrawColor(51, 51, 51)
			pdf.Rect(curX, startY, renderWidths[i], rowH, "D")

			if isAttachmentCol(renderCols[i].Label) {
				urls := renderAttach[i]
				pdf.SetFont("Arial", "U", baseFontSize)
				pdf.SetTextColor(0, 0, 238)
				for j, u := range urls {
					pdf.SetXY(curX+1, startY+1+float64(j)*lineH)
					pdf.WriteLinkString(lineH, fmt.Sprintf("Attachment %d", j+1), u)
				}
				pdf.SetTextColor(0, 0, 0)
			} else if isTaskIdCol(renderCols[i].Label) {
				if val != "" {
					isURL := strings.HasPrefix(val, "http://") || strings.HasPrefix(val, "https://")
					pdf.SetXY(curX+1, startY+1)
					if isURL {
						displayText := extractTaskLabel(val)
						pdf.SetFont("Arial", "U", baseFontSize)
						pdf.SetTextColor(0, 0, 238)
						pdf.WriteLinkString(lineH, displayText, val)
						pdf.SetTextColor(0, 0, 0)
					} else {
						setFont("", baseFontSize, val)
						pdf.MultiCell(renderWidths[i]-2, lineH, val, "", "L", false)
					}
				}
			} else {
				setFont("", baseFontSize, val)
				align := "L"
				if rtlMode || isRTL(val) {
					align = "R"
				}
				// Text with 1mm inset on each side so it doesn't touch the border
				pdf.SetXY(curX+1, startY+1)
				pdf.MultiCell(renderWidths[i]-2, lineH, val, "", align, false)
			}
			curX += renderWidths[i]
		}
		pdf.SetXY(leftMargin, startY+rowH)
		fill = !fill
	}

	// ── Footer ───────────────────────────────────────────────────────────────
	pdf.Ln(5)
	setFont("", 9, "")
	pdf.SetTextColor(100, 100, 100)
	footerText := fmt.Sprintf("Total records: %d", len(data))
	if rtlMode {
		footerText = fmt.Sprintf("إجمالي السجلات: %d", len(data))
	}
	pdf.CellFormat(0, 6, footerText, "", 1, "L", false, 0, "")

	// ── Output ───────────────────────────────────────────────────────────────
	var buf bytes.Buffer
	if err := pdf.Output(&buf); err != nil {
		return nil, fmt.Errorf("pdf output error: %w", err)
	}
	return buf.Bytes(), nil
}

func (s *reportService) buildFilterDisplay(ctx context.Context, filters []models.ReportFilterConfig) map[string]interface{} {
	lang, _ := ctx.Value(constants.ContextKeys.ACCEPT_LANGUAGE).(string)

	allLabel, multipleLabel := "All", "Multiple"
	if lang == "ar" {
		allLabel, multipleLabel = "الكل", "متعدد"
	}

	// Always-present entries sorted to the top via numeric prefix.
	// drawFiltersAndStats strips the "N_" prefix before rendering.
	display := map[string]interface{}{
		"1_Location":       allLabel,
		"2_Classification": allLabel,
		"3_From Date":      "-",
		"4_To Date":        "-",
	}

	for _, f := range filters {
		if f.Value == nil {
			continue
		}
		switch f.Field {
		case "location_id":
			ids := leafIDs(ctx, toStringSlice(f.Value), s.locationRepo.IsChild)
			if len(ids) > 1 {
				display["1_Location"] = multipleLabel
				continue
			}
			if len(ids) == 1 {
				if loc, err := s.locationRepo.FindByID(ctx, ids[0]); err == nil && loc != nil {
					display["1_Location"] = loc.Name
				}
			}

		case "classification_id":
			ids := leafIDs(ctx, toStringSlice(f.Value), s.classificationRepo.IsChild)
			if len(ids) > 1 {
				display["2_Classification"] = multipleLabel
				continue
			}
			if len(ids) == 1 {
				if cls, err := s.classificationRepo.FindByID(ctx, ids[0]); err == nil && cls != nil {
					display["2_Classification"] = cls.Name
				}
			}
		// case "status_id":
		// 	ids := toStringSlice(f.Value)
		// 	if len(ids) > 1 {
		// 		display["5_Status"] = "Multiple"
		// 		continue
		// 	}
		// 	if id, err := uuid.Parse(ids[0]); err == nil {
		// 		if wrflw, err := s.workflowRepo.FindStateByID(ctx, id); err == nil && wrflw != nil {
		// 			display["5_Status"] = wrflw.Name
		// 		}
		// 	}

		// case "status_name", "status":
		// 	ids := toStringSlice(f.Value)
		// 	if len(ids) > 1 {
		// 		display["5_Status"] = "Multiple"
		// 	} else {
		// 		display["5_Status"] = ids[0]
		// 	}

		// Both "created_at" (incidents/requests) and "incident_created_at"
		// (count-group queries) map to From / To Date.
		case "created_at", "incident_created_at":
			switch f.Operator {
			case "between":
				if m, ok := f.Value.(map[string]interface{}); ok {
					if from, ok := m["from"].(string); ok && from != "" {
						display["3_From Date"] = cleanDateStr(from)
					}
					if to, ok := m["to"].(string); ok && to != "" {
						display["4_To Date"] = cleanDateStr(to)
					}
				}
			case "gte":
				display["3_From Date"] = cleanDateStr(fmt.Sprintf("%v", f.Value))
			case "lte":
				display["4_To Date"] = cleanDateStr(fmt.Sprintf("%v", f.Value))
			}

			// default:
			// 	label := cases.Title(language.English).String(strings.ReplaceAll(f.Field, "_", " "))
			// 	display[label] = formatFilterValue(f.Operator, f.Value)
		}
	}

	return display
}

// leafIDs keeps only the valid UUIDs that are leaves (no children); parents and ids
// that fail the lookup are ignored.
func leafIDs(ctx context.Context, raw []string, isLeaf func(context.Context, uuid.UUID) (bool, error)) []uuid.UUID {
	out := make([]uuid.UUID, 0, len(raw))
	for _, r := range raw {
		id, err := uuid.Parse(r)
		if err != nil {
			continue
		}
		if leaf, err := isLeaf(ctx, id); err == nil && leaf {
			out = append(out, id)
		}
	}
	return out
}

func toStringSlice(v interface{}) []string {
	switch val := v.(type) {
	case []interface{}:
		out := make([]string, 0, len(val))
		for _, item := range val {
			out = append(out, fmt.Sprintf("%v", item))
		}
		return out
	case []string:
		return val
	case string:
		return []string{val}
	default:
		return []string{fmt.Sprintf("%v", v)}
	}
}

func formatValue(v interface{}) string {
	switch val := v.(type) {
	case string:
		return val
	case time.Time:
		if val.IsZero() {
			return ""
		}
		return val.Format("2006-01-02 15:04:05")
	case float64:
		if val == float64(int64(val)) {
			return strconv.FormatInt(int64(val), 10)
		}
		return strconv.FormatFloat(val, 'f', 2, 64)
	case int:
		return strconv.Itoa(val)
	case int64:
		return strconv.FormatInt(val, 10)
	case bool:
		if val {
			return "Yes"
		}
		return "No"
	case nil:
		return ""
	// Slice-valued columns (attachment URL lists, feedback and comment arrays) used to
	// fall through to %v and render as Go syntax — "[https://a https://b]". Join them
	// instead. Attachment columns never reach here: the exporters read the raw slice so
	// each URL gets its own cell and hyperlink.
	case []string:
		return strings.Join(val, ", ")
	case []interface{}:
		return strings.Join(toStringSlice(val), ", ")
	default:
		return fmt.Sprintf("%v", val)
	}
}

// convertDataTimezone converts all time.Time values in report data to the given timezone.
// Called once before rendering so all formatters automatically use the correct timezone.
func convertDataTimezone(data []map[string]interface{}, loc *time.Location) {
	for _, row := range data {
		for k, v := range row {
			if t, ok := v.(time.Time); ok {
				row[k] = t.In(loc)
			}
		}
	}
}

// formatExportValue formats a value for export, handling enums like priority
func formatExportValue(col string, v interface{}) string {
	if v == nil {
		return ""
	}

	// Handle priority enum
	if col == "priority" {
		switch val := v.(type) {
		case float64:
			return getPriorityLabel(int(val))
		case int:
			return getPriorityLabel(val)
		case int64:
			return getPriorityLabel(int(val))
		}
	}

	// Handle boolean fields
	if col == "sla_breached" || col == "is_active" || col == "is_default" || col == "is_public" || col == "is_super_admin" {
		switch val := v.(type) {
		case bool:
			if val {
				return "Yes"
			}
			return "No"
		}
	}

	return formatValue(v)
}

func isAttachmentCol(label string) bool {
	return strings.Contains(strings.ToLower(label), "attachment")
}

// spillLabel builds the label for an attachment cell that has to carry the URLs which
// did not get a column of their own, and returns how many of them fit.
//
// Excel rejects any cell longer than TotalCellChars (32767). That error used to be
// discarded, so a cell spilling a few hundred URLs was silently written as nothing at
// all; here the list is truncated to fit and the shortfall is stated in the cell.
func spillLabel(attachNo int, extra []string) (string, int) {
	var b strings.Builder
	head := fmt.Sprintf("Attachment %d (+%d more)", attachNo, len(extra))
	b.WriteString(head)

	// Leave room for the "N URL(s) omitted" tail we may have to append.
	const tailReserve = 64
	fit := 0
	for _, u := range extra {
		if b.Len()+len(u)+1+tailReserve > excelize.TotalCellChars {
			break
		}
		b.WriteString("\n")
		b.WriteString(u)
		fit++
	}
	if omitted := len(extra) - fit; omitted > 0 {
		log.Printf("report export: attachment cell exceeds the %d-character limit — %d URL(s) omitted from the spill list",
			excelize.TotalCellChars, omitted)
		b.WriteString(fmt.Sprintf("\n… %d more URL(s) omitted (cell character limit)", omitted))
	}
	return b.String(), fit
}

// exportColumn is one physical spreadsheet column. Most report columns map to
// exactly one; an attachment column expands into one column per attachment so
// each cell can carry its own hyperlink (Excel allows only one per cell).
type exportColumn struct {
	field      models.ColumnField
	attachIdx  int // -1 for normal columns, else zero-based attachment slot
	attachSpan int // total columns produced for this attachment field
}

// excelMaxColumns is the hard per-worksheet column limit; past it
// excelize.ColumnNumberToName can no longer produce a valid cell reference.
const excelMaxColumns = 16384

// attachmentColumnSpan returns how many physical columns one attachment column
// should occupy: the exact largest attachment count across the exported rows.
//
// `data` is the complete exported set (ExportReport queries with no practical row
// limit), so this maximum is exact for the sheet being written — every column it
// creates is used by at least one row, and no row has an attachment without a
// column to put it in. A spreadsheet grid cannot be ragged, so rows holding fewer
// than the maximum still show "-" in the trailing cells; that is unavoidable, not
// overfilling.
func attachmentColumnSpan(label string, data []map[string]interface{}) int {
	span := 0
	for _, row := range data {
		v, ok := row[label]
		if !ok || v == nil {
			continue
		}
		if n := len(attachmentURLs(v)); n > span {
			span = n
		}
	}
	if span > 0 {
		return span
	}
	return 1 // keep one column so a requested field never vanishes
}

// expandExportColumns widens every attachment column so each attachment gets its
// own cell and its own hyperlink. Non-attachment columns pass through unchanged.
func expandExportColumns(columns []models.ColumnField, data []map[string]interface{}) []exportColumn {
	expanded := make([]exportColumn, 0, len(columns))
	dropped := 0
	for ci, col := range columns {
		remaining := excelMaxColumns - 1 - len(expanded) // -1 for the leading S.No. column
		if remaining <= 0 {
			dropped = len(columns) - ci
			break
		}

		if !isAttachmentCol(col.Label) {
			expanded = append(expanded, exportColumn{field: col, attachIdx: -1})
			continue
		}

		// Clamp the span to the columns actually available BEFORE emitting, so attachSpan
		// always equals the number of columns written. Clamping inside the loop instead
		// left attachSpan at the unclamped value, so the last emitted cell never matched
		// the attachIdx == attachSpan-1 spill branch and its trailing URLs were dropped.
		span := attachmentColumnSpan(col.Label, data)
		if span > remaining {
			log.Printf("report export: attachment column %q needs %d columns, only %d left on the sheet — the last cell will carry the remaining URLs",
				col.Label, span, remaining)
			span = remaining
		}
		for i := 0; i < span; i++ {
			expanded = append(expanded, exportColumn{field: col, attachIdx: i, attachSpan: span})
		}
	}
	if dropped > 0 {
		log.Printf("report export: worksheet column limit (%d) reached — %d requested column(s) omitted", excelMaxColumns, dropped)
	}
	return expanded
}

func isTaskIdCol(label string) bool {
	lower := strings.ToLower(label)
	return strings.Contains(lower, "task_id") || strings.Contains(lower, "task id")
}

var taskIDPattern = regexp.MustCompile(`[A-Z]+-\d+`)

// extractTaskLabel pulls out the task ID token (e.g. "TSK-06745") from a URL or plain string.
func extractTaskLabel(val string) string {
	if m := taskIDPattern.FindString(val); m != "" {
		return m
	}
	return val
}

// attachmentURLs normalizes a raw report-row value into its list of attachment URLs.
//
// The repository always writes attachment fields as a []string. Taking the raw value
// rather than a formatted string is what makes the count reliable: formatting a slice
// collapses it to one "[a b c]" token, which is why attachment columns used to expand
// to a single cell no matter how many files an incident had.
//
// A plain string is treated as one URL. It is deliberately not split on "|" — the
// joined form no longer exists, and splitting would corrupt any URL containing a pipe.
func attachmentURLs(v interface{}) []string {
	if v == nil {
		return nil
	}
	if s, ok := v.(string); ok {
		if s = strings.TrimSpace(s); s != "" {
			return []string{s}
		}
		return nil
	}
	var urls []string
	for _, u := range toStringSlice(v) {
		if u = strings.TrimSpace(u); u != "" {
			urls = append(urls, u)
		}
	}
	return urls
}

func getPriorityLabel(priority int) string {
	switch priority {
	case 1:
		return "Critical"
	case 2:
		return "High"
	case 3:
		return "Medium"
	case 4:
		return "Low"
	case 5:
		return "Minimal"
	default:
		return strconv.Itoa(priority)
	}
}
func drawFiltersAndStats(
	pdf *gofpdf.Fpdf,
	filterDisplay map[string]interface{},
	totalRows int,
	totalPages int,
	setFont func(string, float64, string),
	lang string,
) {
	arFilterLabels := map[string]string{
		"Location":       "الموقع",
		"Classification": "التصنيف",
		"From Date":      "من تاريخ",
		"To Date":        "إلى تاريخ",
	}

	filtersHeader := "Filters:"
	totalRowsFmt := "Total Rows  : %d"
	totalPagesFmt := "Total Pages : %d"
	if lang == "ar" {
		filtersHeader = "الفلاتر:"
		totalRowsFmt = "إجمالي الصفوف: %d"
		totalPagesFmt = "إجمالي الصفحات: %d"
	}

	// Sort filter keys for consistent ordering (numeric "N_" prefixes sort to top)
	filterKeys := make([]string, 0, len(filterDisplay))
	for k := range filterDisplay {
		filterKeys = append(filterKeys, k)
	}
	sort.Strings(filterKeys)

	// Build filter lines; strip any "N_" sort prefix before rendering the label
	filterLines := []string{filtersHeader}
	for _, k := range filterKeys {
		v := filterDisplay[k]
		rawKey := stripSortPrefix(k)
		label := cases.Title(language.English).String(strings.ReplaceAll(rawKey, "_", " "))
		if lang == "ar" {
			if arLabel, ok := arFilterLabels[label]; ok {
				label = arLabel
			}
		}
		filterLines = append(filterLines, fmt.Sprintf("  %s: %s", label, formatFilterValue("", v)))
	}

	statsLines := []string{
		fmt.Sprintf(totalRowsFmt, totalRows),
		fmt.Sprintf(totalPagesFmt, totalPages),
	}

	const (
		lineH     = 5.5
		padding   = 3.0
		leftX     = 16.0  // match left margin
		pageWidth = 265.0 // 297 - 16 - 16 (A4 landscape with 16mm margins)
		rightColW = 55.0
	)
	leftColW := pageWidth - rightColW - 4

	maxLines := len(filterLines)
	if len(statsLines) > maxLines {
		maxLines = len(statsLines)
	}
	boxH := float64(maxLines)*lineH + padding*2

	boxTopY := pdf.GetY()

	// Background box
	pdf.SetFillColor(245, 247, 250)
	pdf.Rect(leftX, boxTopY, pageWidth, boxH, "F")

	// Left: filter lines
	for i, line := range filterLines {
		pdf.SetXY(leftX+2, boxTopY+padding+float64(i)*lineH)
		if i == 0 {
			setFont("B", 8, "")
		} else {
			setFont("", 8, "")
		}
		pdf.SetTextColor(60, 60, 60)
		pdf.CellFormat(leftColW, lineH, truncateRunes(line, 80), "", 0, "L", false, 0, "")
	}

	// Right: stats lines
	for i, line := range statsLines {
		pdf.SetXY(leftX+leftColW+2, boxTopY+padding+float64(i)*lineH)
		setFont("B", 8, "")
		pdf.SetTextColor(59, 130, 246)
		pdf.CellFormat(rightColW, lineH, line, "", 0, "R", false, 0, "")
	}

	// Move cursor below box
	pdf.SetY(boxTopY + boxH + 4)
	pdf.SetTextColor(0, 0, 0)
}

// stripSortPrefix removes a leading "N_" numeric sort prefix from a filter display key,
// e.g. "1_Location" → "Location", "3_From Date" → "From Date".
func stripSortPrefix(k string) string {
	idx := strings.Index(k, "_")
	if idx <= 0 {
		return k
	}
	for _, c := range k[:idx] {
		if c < '0' || c > '9' {
			return k
		}
	}
	return k[idx+1:]
}

// formatFilterValue formats filter values cleanly for display
func formatFilterValue(operator string, value interface{}) string {
	switch v := value.(type) {

	case string:
		return cleanDateStr(v)

	// between — map{"from": "...", "to": "..."}
	case map[string]interface{}:
		from, _ := v["from"].(string)
		to, _ := v["to"].(string)
		from = cleanDateStr(from)
		to = cleanDateStr(to)
		if from != "" && to != "" {
			return fmt.Sprintf("%s -> %s", from, to)
		}
		if from != "" {
			return fmt.Sprintf("from %s", from)
		}
		if to != "" {
			return fmt.Sprintf("until %s", to)
		}
		return fmt.Sprintf("%v", value)

	// array / IN operator
	case []interface{}:
		parts := make([]string, len(v))
		for i, item := range v {
			parts[i] = fmt.Sprintf("%v", item)
		}
		return strings.Join(parts, ", ")

	case []string:
		return strings.Join(v, ", ")

	default:
		return fmt.Sprintf("%v", value)
	}
}

// cleanDateStr formats a date/datetime string for display in the report filter section.
// Handles datetime-local ("2026-06-01T00:01"), ISO ("2026-06-01T00:01:00.000Z"),
// and plain date ("2026-06-01") formats.
func cleanDateStr(s string) string {
	if idx := strings.Index(s, "T"); idx != -1 {
		timePart := s[idx+1:]
		// Strip trailing Z and fractional seconds for cleaner display
		timePart = strings.TrimSuffix(timePart, "Z")
		if dotIdx := strings.Index(timePart, "."); dotIdx != -1 {
			timePart = timePart[:dotIdx]
		}
		// If time is midnight (00:00 or 00:00:00), show date only
		if timePart == "00:00" || timePart == "00:00:00" {
			return s[:idx]
		}
		return s[:idx] + " " + timePart
	}
	return s
}

func (s *reportService) GetExecutionHistory(ctx context.Context, reportID uuid.UUID, page, limit int) ([]models.ReportExecutionResponse, int64, error) {
	executions, total, err := s.reportRepo.ListExecutions(ctx, reportID, page, limit)
	if err != nil {
		return nil, 0, err
	}

	responses := make([]models.ReportExecutionResponse, len(executions))
	for i, e := range executions {
		responses[i] = toExecutionResponse(&e)
	}

	return responses, total, nil
}

// Metadata

func (s *reportService) GetDataSources(ctx context.Context) []models.DataSourceInfo {
	return []models.DataSourceInfo{
		{
			Name:  "incidents",
			Label: "Incidents",
			Fields: []models.DataSourceField{
				{Field: "incident_number", Label: "Incident Number", Type: "string", Filterable: true, Sortable: true},
				{Field: "title", Label: "Title", Type: "string", Filterable: true, Sortable: true},
				{Field: "description", Label: "Description", Type: "string", Filterable: true, Sortable: false},
				{Field: "priority", Label: "Priority", Type: "number", Filterable: true, Sortable: true},
				{Field: "current_state_name", Label: "Status", Type: "string", Filterable: true, Sortable: true},
				{Field: "classification_name", Label: "Classification", Type: "string", Filterable: true, Sortable: true},
				{Field: "department_name", Label: "Department", Type: "string", Filterable: true, Sortable: true},
				{Field: "location_name", Label: "Location", Type: "string", Filterable: true, Sortable: true},
				{Field: "reporter_email", Label: "Reporter Email", Type: "string", Filterable: true, Sortable: true},
				{Field: "caller_identity_text", Label: "Caller Identity", Type: "string", Filterable: false, Sortable: false},
				{Field: "cooperation_status", Label: "Cooperation Status", Type: "string", Filterable: false, Sortable: false},
				{Field: "assignee_email", Label: "Assignee Email", Type: "string", Filterable: true, Sortable: true},
				{Field: "sla_breached", Label: "SLA Breached", Type: "boolean", Filterable: true, Sortable: true},
				{Field: "created_at", Label: "Created At", Type: "date", Filterable: true, Sortable: true},
				{Field: "updated_at", Label: "Updated At", Type: "date", Filterable: true, Sortable: true},
				{Field: "resolved_at", Label: "Resolved At", Type: "date", Filterable: true, Sortable: true},
				{Field: "closed_at", Label: "Closed At", Type: "date", Filterable: true, Sortable: true},
				// First Response Time. Derived from the incident_revisions audit trail at read
				// time, so it can never drift from it. first_responder_name and
				// responded_by_creator are projection-only, hence not filterable/sortable.
				{Field: "first_response_at", Label: "First Response At", Type: "date", Filterable: true, Sortable: true},
				{Field: "first_response_minutes", Label: "First Response Time (Minutes)", Type: "number", Filterable: true, Sortable: true},
				// Humanized form of first_response_minutes ("3 hours 20 minutes"), derived
				// in the repository. Projection-only: filter and sort on the numeric
				// column above, which is what the SQL actually holds.
				{Field: "first_response_time", Label: "First Response Time", Type: "string", Filterable: false, Sortable: false},
				{Field: "first_response_action", Label: "First Response Action", Type: "string", Filterable: true, Sortable: true},
				{Field: "first_response_description", Label: "First Response Description", Type: "string", Filterable: true, Sortable: false},
				{Field: "first_responder_username", Label: "First Responding User", Type: "string", Filterable: true, Sortable: true},
				{Field: "first_responder_name", Label: "First Responding User (Name)", Type: "string", Filterable: false, Sortable: false},
				{Field: "responded_by_creator", Label: "Responded By Creator", Type: "boolean", Filterable: false, Sortable: false},
				// Resolution and closure elapsed time, for comparison against response time.
				{Field: "resolution_minutes", Label: "Resolution Time (Minutes)", Type: "number", Filterable: true, Sortable: true},
				{Field: "closure_minutes", Label: "Closure Time (Minutes)", Type: "number", Filterable: true, Sortable: true},
			},
		},
		{
			Name:  "users",
			Label: "Users",
			Fields: []models.DataSourceField{
				{Field: "email", Label: "Email", Type: "string", Filterable: true, Sortable: true},
				{Field: "username", Label: "Username", Type: "string", Filterable: true, Sortable: true},
				{Field: "first_name", Label: "First Name", Type: "string", Filterable: true, Sortable: true},
				{Field: "last_name", Label: "Last Name", Type: "string", Filterable: true, Sortable: true},
				{Field: "phone", Label: "Phone", Type: "string", Filterable: true, Sortable: false},
				{Field: "is_active", Label: "Active", Type: "boolean", Filterable: true, Sortable: true},
				{Field: "is_super_admin", Label: "Super Admin", Type: "boolean", Filterable: true, Sortable: true},
				{Field: "department_name", Label: "Department", Type: "string", Filterable: true, Sortable: true},
				{Field: "location_name", Label: "Location", Type: "string", Filterable: true, Sortable: true},
				{Field: "created_at", Label: "Created At", Type: "date", Filterable: true, Sortable: true},
			},
		},
		{
			Name:  "workflows",
			Label: "Workflows",
			Fields: []models.DataSourceField{
				{Field: "name", Label: "Name", Type: "string", Filterable: true, Sortable: true},
				{Field: "code", Label: "Code", Type: "string", Filterable: true, Sortable: true},
				{Field: "description", Label: "Description", Type: "string", Filterable: true, Sortable: false},
				{Field: "is_active", Label: "Active", Type: "boolean", Filterable: true, Sortable: true},
				{Field: "is_default", Label: "Default", Type: "boolean", Filterable: true, Sortable: true},
				{Field: "created_at", Label: "Created At", Type: "date", Filterable: true, Sortable: true},
			},
		},
		{
			Name:  "departments",
			Label: "Departments",
			Fields: []models.DataSourceField{
				{Field: "name", Label: "Name", Type: "string", Filterable: true, Sortable: true},
				{Field: "code", Label: "Organization Code", Type: "string", Filterable: true, Sortable: true},
				{Field: "description", Label: "Description", Type: "string", Filterable: true, Sortable: false},
				{Field: "parent_name", Label: "Parent Department", Type: "string", Filterable: true, Sortable: true},
				{Field: "is_active", Label: "Active", Type: "boolean", Filterable: true, Sortable: true},
				{Field: "created_at", Label: "Created At", Type: "date", Filterable: true, Sortable: true},
			},
		},
		{
			Name:  "locations",
			Label: "Locations",
			Fields: []models.DataSourceField{
				{Field: "name", Label: "Name", Type: "string", Filterable: true, Sortable: true},
				{Field: "code", Label: "Code", Type: "string", Filterable: true, Sortable: true},
				{Field: "location_type", Label: "Type", Type: "string", Filterable: true, Sortable: true},
				{Field: "address", Label: "Address", Type: "string", Filterable: true, Sortable: false},
				{Field: "parent_name", Label: "Parent Location", Type: "string", Filterable: true, Sortable: true},
				{Field: "is_active", Label: "Active", Type: "boolean", Filterable: true, Sortable: true},
				{Field: "created_at", Label: "Created At", Type: "date", Filterable: true, Sortable: true},
			},
		},
		{
			Name:  "classifications",
			Label: "Classifications",
			Fields: []models.DataSourceField{
				{Field: "name", Label: "Name", Type: "string", Filterable: true, Sortable: true},
				{Field: "code", Label: "Code", Type: "string", Filterable: true, Sortable: true},
				{Field: "description", Label: "Description", Type: "string", Filterable: true, Sortable: false},
				{Field: "parent_name", Label: "Parent Classification", Type: "string", Filterable: true, Sortable: true},
				{Field: "is_active", Label: "Active", Type: "boolean", Filterable: true, Sortable: true},
				{Field: "created_at", Label: "Created At", Type: "date", Filterable: true, Sortable: true},
			},
		},
		{
			Name:  "action_logs",
			Label: "Action Logs",
			Fields: []models.DataSourceField{
				{Field: "action", Label: "Action", Type: "string", Filterable: true, Sortable: true},
				{Field: "module", Label: "Module", Type: "string", Filterable: true, Sortable: true},
				{Field: "resource_id", Label: "Resource ID", Type: "string", Filterable: true, Sortable: false},
				{Field: "description", Label: "Description", Type: "string", Filterable: true, Sortable: false},
				{Field: "status", Label: "Status", Type: "string", Filterable: true, Sortable: true},
				{Field: "ip_address", Label: "IP Address", Type: "string", Filterable: true, Sortable: false},
				{Field: "user_agent", Label: "User Agent", Type: "string", Filterable: false, Sortable: false},
				{Field: "duration", Label: "Duration (ms)", Type: "number", Filterable: true, Sortable: true},
				{Field: "user_email", Label: "User Email", Type: "string", Filterable: false, Sortable: true},
				{Field: "user_username", Label: "Username", Type: "string", Filterable: false, Sortable: true},
				{Field: "user_full_name", Label: "User Full Name", Type: "string", Filterable: false, Sortable: false},
				{Field: "created_at", Label: "Created At", Type: "date", Filterable: true, Sortable: true},
			},
		},
		{
			Name:  "locations_by_count",
			Label: "Locations by Incident Count",
			Fields: []models.DataSourceField{
				{Field: "location_name", Label: "Location", Type: "string", Filterable: false, Sortable: true},
				{Field: "parent_location_name", Label: "Parent Location", Type: "string", Filterable: false, Sortable: true},
				{Field: "incident_count", Label: "No. of Incidents", Type: "number", Filterable: false, Sortable: true},
				{Field: "status_name", Label: "Status", Type: "uuid", Filterable: true, Sortable: false},
			},
		},
		{
			Name:  "locations_by_status",
			Label: "Locations by Status",
			Fields: []models.DataSourceField{
				{Field: "location_name", Label: "Location", Type: "string", Filterable: false, Sortable: true},
				{Field: "parent_location_name", Label: "Parent Location", Type: "string", Filterable: false, Sortable: true},
				{Field: "status_name", Label: "Status", Type: "string", Filterable: false, Sortable: true},
				{Field: "incident_count", Label: "No. of Incidents", Type: "number", Filterable: false, Sortable: true},
			},
		},
		{
			Name:  "classifications_by_count",
			Label: "Classifications by Incident Count",
			Fields: []models.DataSourceField{
				{Field: "classification_name", Label: "Classification", Type: "string", Filterable: false, Sortable: true},
				{Field: "parent_classification_name", Label: "Parent Classification", Type: "string", Filterable: false, Sortable: true},
				{Field: "incident_count", Label: "No. of Incidents", Type: "number", Filterable: false, Sortable: true},
				{Field: "status_name", Label: "Status", Type: "uuid", Filterable: true, Sortable: false},
			},
		},
		{
			Name:  "classifications_by_status",
			Label: "Classifications by Status",
			Fields: []models.DataSourceField{
				{Field: "classification_name", Label: "Classification", Type: "string", Filterable: false, Sortable: true},
				{Field: "parent_classification_name", Label: "Parent Classification", Type: "string", Filterable: false, Sortable: true},
				{Field: "status_name", Label: "Status", Type: "string", Filterable: false, Sortable: true},
				{Field: "incident_count", Label: "No. of Incidents", Type: "number", Filterable: false, Sortable: true},
			},
		},
		{
			Name:  "departments_by_count",
			Label: "Departments by Incident Count",
			Fields: []models.DataSourceField{
				{Field: "department_name", Label: "Department", Type: "string", Filterable: false, Sortable: true},
				{Field: "parent_department_name", Label: "Parent Department", Type: "string", Filterable: false, Sortable: true},
				{Field: "incident_count", Label: "No. of Incidents", Type: "number", Filterable: false, Sortable: true},
				{Field: "status_name", Label: "Status", Type: "uuid", Filterable: true, Sortable: false},
			},
		},
		{
			Name:  "departments_by_status",
			Label: "Departments by Status",
			Fields: []models.DataSourceField{
				{Field: "department_name", Label: "Department", Type: "string", Filterable: false, Sortable: true},
				{Field: "parent_department_name", Label: "Parent Department", Type: "string", Filterable: false, Sortable: true},
				{Field: "status_name", Label: "Status", Type: "string", Filterable: false, Sortable: true},
				{Field: "incident_count", Label: "No. of Incidents", Type: "number", Filterable: false, Sortable: true},
			},
		},
		{
			Name:  "performance_department",
			Label: "Department Performance",
			Fields: []models.DataSourceField{
				{Field: "department_name", Label: "Department", Type: "string", Filterable: false, Sortable: true},
				{Field: "total", Label: "Total Incidents", Type: "number", Filterable: false, Sortable: true},
				{Field: "closed", Label: "Closed", Type: "number", Filterable: false, Sortable: true},
				{Field: "under_resolution", Label: "Under Resolution", Type: "number", Filterable: false, Sortable: true},
				{Field: "closed_pct", Label: "Closed %", Type: "number", Filterable: false, Sortable: true},
				{Field: "satisfaction_pct", Label: "Satisfaction %", Type: "number", Filterable: false, Sortable: true},
				{Field: "sla_breach_count", Label: "No. SLA Breach", Type: "number", Filterable: false, Sortable: true},
				{Field: "sla_breach_pct", Label: "SLA Breach %", Type: "number", Filterable: false, Sortable: true},
				{Field: "speed_pct", Label: "Speed of Performance %", Type: "number", Filterable: false, Sortable: true},
				{Field: "department_id", Label: "Department", Type: "uuid", Filterable: true, Sortable: false},
				{Field: "classification_id", Label: "Classification", Type: "uuid", Filterable: true, Sortable: false},
				{Field: "location_id", Label: "Location", Type: "uuid", Filterable: true, Sortable: false},
				{Field: "channel", Label: "Channel", Type: "string", Filterable: true, Sortable: false},
				{Field: "created_at", Label: "Created At", Type: "date", Filterable: true, Sortable: false},
			},
		},
		{
			Name:  "performance_closure",
			Label: "Closure & Reopen Performance",
			Fields: []models.DataSourceField{
				{Field: "department_name", Label: "Department", Type: "string", Filterable: false, Sortable: true},
				{Field: "total", Label: "Total", Type: "number", Filterable: false, Sortable: true},
				{Field: "closed", Label: "Closed", Type: "number", Filterable: false, Sortable: true},
				{Field: "reopened_count", Label: "No. Reopened", Type: "number", Filterable: false, Sortable: true},
				{Field: "reopened_pct", Label: "Reopened %", Type: "number", Filterable: false, Sortable: true},
				{Field: "converted_count", Label: "No. Converted to Request", Type: "number", Filterable: false, Sortable: true},
				{Field: "converted_pct", Label: "Converted to Request %", Type: "number", Filterable: false, Sortable: true},
				{Field: "not_belong_count", Label: "No. Not Belong", Type: "number", Filterable: false, Sortable: true},
				{Field: "not_belong_pct", Label: "Not Belong %", Type: "number", Filterable: false, Sortable: true},
				{Field: "missing_info_count", Label: "No. Missing Information", Type: "number", Filterable: false, Sortable: true},
				{Field: "missing_info_pct", Label: "Missing Information %", Type: "number", Filterable: false, Sortable: true},
				{Field: "department_id", Label: "Department", Type: "uuid", Filterable: true, Sortable: false},
				{Field: "classification_id", Label: "Classification", Type: "uuid", Filterable: true, Sortable: false},
				{Field: "location_id", Label: "Location", Type: "uuid", Filterable: true, Sortable: false},
				{Field: "channel", Label: "Channel", Type: "string", Filterable: true, Sortable: false},
				{Field: "created_at", Label: "Created At", Type: "date", Filterable: true, Sortable: false},
			},
		},
		{
			Name:  "performance_sla",
			Label: "Speed of Performance (SLA)",
			Fields: []models.DataSourceField{
				{Field: "department_name", Label: "Department", Type: "string", Filterable: false, Sortable: true},
				{Field: "total_closed", Label: "Total Closed", Type: "number", Filterable: false, Sortable: true},
				{Field: "closed_within_sla", Label: "Closed Within SLA", Type: "number", Filterable: false, Sortable: true},
				{Field: "sla_breach_count", Label: "SLA Breach No.", Type: "number", Filterable: false, Sortable: true},
				{Field: "speed_pct", Label: "Performance % (SLA)", Type: "number", Filterable: false, Sortable: true},
				{Field: "sla_breach_pct", Label: "Breach %", Type: "number", Filterable: false, Sortable: true},
				{Field: "department_id", Label: "Department", Type: "uuid", Filterable: true, Sortable: false},
				{Field: "classification_id", Label: "Classification", Type: "uuid", Filterable: true, Sortable: false},
				{Field: "location_id", Label: "Location", Type: "uuid", Filterable: true, Sortable: false},
				{Field: "channel", Label: "Channel", Type: "string", Filterable: true, Sortable: false},
				{Field: "created_at", Label: "Created At", Type: "date", Filterable: true, Sortable: false},
			},
		},
		{
			Name:  "performance_channel",
			Label: "Incidents by Channel",
			Fields: []models.DataSourceField{
				{Field: "channel", Label: "Channel", Type: "string", Filterable: false, Sortable: true},
				{Field: "total_incidents", Label: "Total Incidents", Type: "number", Filterable: false, Sortable: true},
				{Field: "incidents_pct", Label: "Incidents %", Type: "number", Filterable: false, Sortable: true},
				{Field: "department_id", Label: "Department", Type: "uuid", Filterable: true, Sortable: false},
				{Field: "classification_id", Label: "Classification", Type: "uuid", Filterable: true, Sortable: false},
				{Field: "location_id", Label: "Location", Type: "uuid", Filterable: true, Sortable: false},
				{Field: "channel", Label: "Channel", Type: "string", Filterable: true, Sortable: false},
				{Field: "created_at", Label: "Created At", Type: "date", Filterable: true, Sortable: false},
			},
		},
		{
			Name:  "rejection_logs",
			Label: "Rejected Incidents",
			Fields: []models.DataSourceField{
				{Field: "incident_number", Label: "Incident Number", Type: "string", Filterable: true, Sortable: true},
				{Field: "incident_title", Label: "Incident Title", Type: "string", Filterable: true, Sortable: true},
				{Field: "record_type", Label: "Record Type", Type: "string", Filterable: true, Sortable: true},
				{Field: "rejection_sequence", Label: "Rejection Sequence", Type: "number", Filterable: true, Sortable: true},
				{Field: "total_rejection_count", Label: "Total Rejection Count", Type: "number", Filterable: true, Sortable: true},
				{Field: "received_at", Label: "Received At", Type: "date", Filterable: true, Sortable: true},
				{Field: "rejected_at", Label: "Rejected At", Type: "date", Filterable: true, Sortable: true},
				{Field: "reaction_time_minutes", Label: "Reaction Time (Minutes)", Type: "number", Filterable: true, Sortable: true},
				{Field: "rejection_reason", Label: "Rejection Reason", Type: "string", Filterable: true, Sortable: false},
				{Field: "rejected_by_username", Label: "Rejected By (Username)", Type: "string", Filterable: true, Sortable: true},
				{Field: "rejected_by.full_name", Label: "Rejected By (Full Name)", Type: "string", Filterable: false, Sortable: false},
				{Field: "sla_threshold_hours", Label: "SLA Threshold (Hours)", Type: "number", Filterable: true, Sortable: true},
				{Field: "sla_threshold_minutes", Label: "SLA Threshold (Minutes)", Type: "number", Filterable: true, Sortable: true},
				{Field: "sla_status", Label: "SLA Status", Type: "string", Filterable: true, Sortable: true},
				{Field: "sla_breached_at_rejection", Label: "SLA Breached at Rejection", Type: "boolean", Filterable: true, Sortable: true},
				{Field: "from_state.name", Label: "From State", Type: "string", Filterable: false, Sortable: false},
				{Field: "to_state.name", Label: "To State (Rejected State)", Type: "string", Filterable: false, Sortable: false},
				{Field: "department.name", Label: "Department", Type: "string", Filterable: false, Sortable: false},
				{Field: "classification.name", Label: "Classification", Type: "string", Filterable: false, Sortable: false},
				{Field: "created_at", Label: "Log Created At", Type: "date", Filterable: true, Sortable: true},
			},
		},
		{
			Name:  "eo_records",
			Label: "EO Records",
			Fields: []models.DataSourceField{
				{Field: "reference", Label: "Reference", Type: "string", Filterable: true, Sortable: true},
				{Field: "subject", Label: "Subject", Type: "string", Filterable: true, Sortable: true},
				{Field: "record_type", Label: "Record Type", Type: "uuid", Filterable: true, Sortable: true},
				{Field: "state_name", Label: "Status", Type: "string", Filterable: true, Sortable: true},
				{Field: "priority", Label: "Priority", Type: "string", Filterable: true, Sortable: true},
				{Field: "due_date", Label: "Due Date", Type: "date", Filterable: true, Sortable: true},
				{Field: "created_at", Label: "Created At", Type: "date", Filterable: true, Sortable: true},
				{Field: "closed_at", Label: "Closed At", Type: "date", Filterable: true, Sortable: true},
			},
		},
	}
}

// Helper functions

func toReportResponse(r *models.Report) *models.ReportResponse {
	var columns []models.ReportColumnConfig
	var filters []models.ReportFilterConfig
	var sorting []models.ReportSortConfig

	json.Unmarshal([]byte(r.Columns), &columns)
	json.Unmarshal([]byte(r.Filters), &filters)
	json.Unmarshal([]byte(r.Sorting), &sorting)

	// Build the config object matching frontend structure
	config := models.ReportTemplateConfig{
		Columns: columns,
		Filters: filters,
		Sorting: sorting,
	}

	resp := &models.ReportResponse{
		ID:            r.ID.String(),
		Name:          r.Name,
		NameAr:        r.NameAr,
		TimestampKey:  r.TimestampKey,
		Description:   r.Description,
		DescriptionAr: r.DescriptionAr,
		DataSource:    r.DataSource,
		Config:        config,
		IsPublic:      r.IsPublic,
		IsSystem:      false, // Reports created by users are not system reports
		CanEdit:       true,  // Will be set based on permissions later
		CreatedAt:     r.CreatedAt.Format(time.RFC3339),
		UpdatedAt:     r.UpdatedAt.Format(time.RFC3339),
	}

	if r.CreatedBy != nil {
		resp.CreatedBy = &models.UserBasicResponse{
			ID:        r.CreatedBy.ID.String(),
			Email:     r.CreatedBy.Email,
			Username:  r.CreatedBy.Username,
			FirstName: r.CreatedBy.FirstName,
			LastName:  r.CreatedBy.LastName,
			Avatar:    r.CreatedBy.Avatar,
		}
	}

	return resp
}

func toExecutionResponse(e *models.ReportExecution) models.ReportExecutionResponse {
	resp := models.ReportExecutionResponse{
		ID:          e.ID.String(),
		ReportID:    e.ReportID.String(),
		Status:      e.Status,
		ResultCount: e.ResultCount,
		FilePath:    e.FilePath,
		Error:       e.Error,
		CreatedAt:   e.CreatedAt.Format(time.RFC3339),
	}

	if e.StartedAt != nil {
		resp.StartedAt = e.StartedAt.Format(time.RFC3339)
	}
	if e.CompletedAt != nil {
		resp.CompletedAt = e.CompletedAt.Format(time.RFC3339)
	}

	if e.ExecutedBy != nil {
		resp.ExecutedBy = &models.UserBasicResponse{
			ID:        e.ExecutedBy.ID.String(),
			Email:     e.ExecutedBy.Email,
			Username:  e.ExecutedBy.Username,
			FirstName: e.ExecutedBy.FirstName,
			LastName:  e.ExecutedBy.LastName,
			Avatar:    e.ExecutedBy.Avatar,
		}
	}

	return resp
}

func resolveTitle(title, dataSource, lang string) string {
	if title != "" {
		return title
	}
	// Fallback titles per data source
	titles := map[string]map[string]string{
		"incidents": {
			"ar": "تقرير الحوادث",
			"en": "Incidents_Report",
		},
		"requests": {
			"ar": "تقرير الطلبات",
			"en": "Requests_Report",
		},
		"users": {
			"ar": "تقرير المستخدمين",
			"en": "Users_Report",
		},
		"location": {
			"ar": "تقرير الموقع",
			"en": "Location_Report",
		},
		"departments": {
			"ar": "تقرير الأقسام",
			"en": "Departments_Report",
		},
		"classifications": {
			"ar": "تقرير التصنيفات",
			"en": "Classifications_Report",
		},
		"workflows": {
			"ar": "تقرير سير العمل",
			"en": "Workflows_Report",
		},
		"action_logs": {
			"ar": "تقرير سجلات الإجراءات",
			"en": "Action_Logs_Report",
		},
		"rejection_logs": {
			"ar": "تقرير سجلات الرفض",
			"en": "Rejection_Logs_Report",
		},
		"eo_records": {
			"ar": "تقرير سجلات المكتب التنفيذي",
			"en": "EO_Records_Report",
		},
	}

	if langs, ok := titles[dataSource]; ok {
		if lang == "ar" {
			return langs["ar"]
		}
		return langs["en"]
	}

	// Unknown data source — generic fallback
	if lang == "ar" {
		return "تقرير"
	}
	return "Report"
}

// estimateRowHeight returns a row height tall enough for wrapped content
// based on the longest cell value in that row at col width 27
func estimateRowHeight(row map[string]interface{}, columns []models.ColumnField, colWidth float64) float64 {
	const charPerLine = 30.0 // ~chars that fit in width 27 at font size 11
	const lineHeight = 15.0  // points per line in Excel
	const minHeight = 20.0
	const maxHeight = 120.0

	maxLines := 1.0
	for _, col := range columns {
		v, ok := row[col.Label]
		if !ok || v == nil {
			continue
		}
		val := formatExportValue(col.Label, v)
		// Count lines needed: length / chars per line, minimum 1
		lines := math.Ceil(float64(len([]rune(val))) / charPerLine)
		if lines > maxLines {
			maxLines = lines
		}
	}

	height := maxLines * lineHeight
	if height < minHeight {
		return minHeight
	}
	if height > maxHeight {
		return maxHeight
	}
	return height
}
