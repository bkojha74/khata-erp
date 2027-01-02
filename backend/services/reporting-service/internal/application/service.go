package application

import (
	"bytes"
	"context"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/khata-erp/backend/pkg/audit"
	"github.com/khata-erp/backend/pkg/outbox"
	"github.com/khata-erp/backend/pkg/storage"
	"github.com/khata-erp/backend/pkg/tenant"
	"github.com/khata-erp/backend/pkg/ulid"
	"github.com/khata-erp/backend/services/reporting-service/internal/domain"
)

var (
	ErrSnapshotNotFound     = errors.New("daily EOD snapshot not found")
	ErrDayAlreadyClosed     = errors.New("EOD snapshot already sealed for this branch and business date")
	ErrPendingOutboxEvents  = errors.New("cannot close EOD: pending outbox events remain before cutoff watermark")
	ErrInvalidExpenseAmount = errors.New("expense amount must be positive")
)

type Repository interface {
	SaveExpense(ctx context.Context, exp domain.Expense) error
	ListExpenses(ctx context.Context, tenantID, businessDate string) ([]domain.Expense, error)

	SaveEODSnapshot(ctx context.Context, snap domain.DailyEODSnapshot) error
	GetEODSnapshot(ctx context.Context, tenantID, branchID, businessDate string) (domain.DailyEODSnapshot, error)

	SaveProjectedSale(ctx context.Context, sale domain.ProjectedSale) error
	ListProjectedSales(ctx context.Context, tenantID, businessDate string) ([]domain.ProjectedSale, error)
}

type SalesReadClient interface {
	ListSalesByDate(ctx context.Context, businessDate string) ([]domain.ProjectedSale, error)
}

type PurchaseReadClient interface {
	ListPurchasesByDate(ctx context.Context, businessDate string) ([]domain.PurchaseITCInput, error)
}

type SalesShiftClient interface {
	RecordShiftCashAdjustment(ctx context.Context, cashKhataCollectedPaise, cashDrawerExpensesPaise int64) error
}

type TenantScheduleInfo struct {
	TenantID        string
	DefaultBranchID string
	Timezone        string
	EODCutoffHour   int
}

type TenantScheduleClient interface {
	ListActiveTenants(ctx context.Context) ([]TenantScheduleInfo, error)
}

type RecordExpenseInput struct {
	BusinessDate string `json:"business_date,omitempty"`
	Category     string `json:"category"`
	Description  string `json:"description"`
	AmountPaise  int64  `json:"amount_paise"`
	PaymentMode  string `json:"payment_mode"` // CASH_DRAWER | PETTY_CASH | BANK_UPI
	ShiftID      string `json:"shift_id,omitempty"`
}

type CloseDayInput struct {
	BusinessDate        string                    `json:"business_date"`
	CutoffUTC           *time.Time                `json:"cutoff_utc,omitempty"`
	SalesSummary        domain.DailySalesSummary  `json:"sales_summary"`
	COGSPaise           int64                     `json:"cogs_paise"`
	DamageWriteOffPaise int64                     `json:"damage_write_off_paise"`
	CashReconciliation  domain.CashReconciliation `json:"cash_reconciliation"`
	InventorySnapshot   []domain.InventoryEODLine `json:"inventory_snapshot"`
}

type Service struct {
	repo         Repository
	outbox       outbox.Store
	audit        audit.Publisher
	salesClient  SalesReadClient
	invClient    PurchaseReadClient
	shiftClient  SalesShiftClient
	tenantClient TenantScheduleClient
	uploader     storage.ObjectUploader
	exportBucket string
}

func NewService(repo Repository, ob outbox.Store, aud audit.Publisher) *Service {
	return &Service{repo: repo, outbox: ob, audit: aud}
}

func (s *Service) WithSalesClient(client SalesReadClient) *Service {
	s.salesClient = client
	if shc, ok := client.(SalesShiftClient); ok {
		s.shiftClient = shc
	}
	return s
}

func (s *Service) WithInventoryClient(client PurchaseReadClient) *Service {
	s.invClient = client
	return s
}

func (s *Service) WithSalesShiftClient(client SalesShiftClient) *Service {
	s.shiftClient = client
	return s
}

func (s *Service) WithTenantScheduleClient(client TenantScheduleClient) *Service {
	s.tenantClient = client
	return s
}

func (s *Service) WithReportArchiveBucket(uploader storage.ObjectUploader, bucket string) *Service {
	s.uploader = uploader
	s.exportBucket = bucket
	return s
}

// ArchiveExport uploads an EOD report artifact (csv/pdf/xlsx) to GCS when configured and returns its gs:// URI.
func (s *Service) ArchiveExport(ctx context.Context, businessDate, ext, contentType string, data []byte) string {
	if s.uploader == nil || s.exportBucket == "" || len(data) == 0 {
		return ""
	}
	sc, err := tenant.FromContext(ctx)
	if err != nil {
		return ""
	}
	if businessDate == "" {
		businessDate = time.Now().UTC().Format("2006-01-02")
	}
	objName := fmt.Sprintf("reports/%s/%s/eod-report-%s.%s", sc.TenantID, businessDate, ulid.New(), ext)
	uri, err := s.uploader.UploadObject(ctx, s.exportBucket, objName, contentType, data)
	if err != nil {
		return ""
	}
	return uri
}

// RunScheduledEODCutoff checks each active tenant's local time against its configured EODCutoffHour
// and seals EOD snapshots idempotently when cutoff has passed.
func (s *Service) RunScheduledEODCutoff(ctx context.Context, now time.Time) (int, error) {
	if s.tenantClient == nil {
		return 0, nil
	}
	tenants, err := s.tenantClient.ListActiveTenants(ctx)
	if err != nil {
		return 0, err
	}
	sealed := 0
	for _, t := range tenants {
		tzName := t.Timezone
		if tzName == "" {
			tzName = "Asia/Kolkata"
		}
		loc, err := time.LoadLocation(tzName)
		if err != nil {
			loc = time.FixedZone("IST", 5*3600+30*60)
		}
		localNow := now.In(loc)
		cutoffHour := t.EODCutoffHour
		if cutoffHour <= 0 || cutoffHour > 23 {
			cutoffHour = 23
		}
		if localNow.Hour() < cutoffHour {
			continue
		}
		branchID := t.DefaultBranchID
		if branchID == "" {
			branchID = "default"
		}
		businessDate := localNow.Format("2006-01-02")
		tctx := tenant.WithContext(ctx, tenant.SecurityContext{
			TenantID:     t.TenantID,
			BranchID:     branchID,
			ActorID:      "eod-scheduler",
			PlatformRole: "SOFTWARE_MANAGER",
			RoleName:     "SOFTWARE_MANAGER",
			Permissions:  map[string]struct{}{"*": {}},
		})
		if _, err := s.repo.GetEODSnapshot(tctx, t.TenantID, branchID, businessDate); err == nil {
			continue
		}
		if _, err := s.CloseDayEOD(tctx, CloseDayInput{BusinessDate: businessDate}); err == nil {
			sealed++
		}
	}
	return sealed, nil
}

func (s *Service) RecordExpense(ctx context.Context, in RecordExpenseInput) (domain.Expense, error) {
	sc, err := tenant.FromContext(ctx)
	if err != nil {
		return domain.Expense{}, err
	}
	if in.AmountPaise <= 0 {
		return domain.Expense{}, ErrInvalidExpenseAmount
	}
	if in.BusinessDate == "" {
		in.BusinessDate = time.Now().UTC().Format("2006-01-02")
	}
	branchID := sc.BranchID
	if branchID == "" {
		branchID = "default"
	}
	exp := domain.Expense{
		ExpenseID:    ulid.New(),
		TenantID:     sc.TenantID,
		BranchID:     branchID,
		TxnID:        ulid.New(),
		BusinessDate: in.BusinessDate,
		Category:     in.Category,
		Description:  in.Description,
		AmountPaise:  in.AmountPaise,
		PaymentMode:  in.PaymentMode,
		ShiftID:      in.ShiftID,
		ActorID:      sc.ActorID,
		CreatedAt:    time.Now().UTC(),
	}
	if err := s.repo.SaveExpense(ctx, exp); err != nil {
		return domain.Expense{}, err
	}
	if s.audit != nil {
		if evt, err := audit.BuildEvent(ctx, "EXPENSE_RECORDED", "expense", exp.ExpenseID, exp.TxnID, nil, exp); err == nil {
			_ = s.audit.Publish(ctx, evt)
		}
	}
	if s.outbox != nil {
		if obEvt, err := outbox.NewEvent(ctx, "reporting.eod.closed", "ExpenseRecorded", exp.ExpenseID, exp.TxnID, exp); err == nil {
			_ = s.outbox.Append(ctx, obEvt)
		}
	}
	if s.shiftClient != nil && strings.EqualFold(strings.TrimSpace(exp.PaymentMode), "CASH_DRAWER") {
		_ = s.shiftClient.RecordShiftCashAdjustment(ctx, 0, exp.AmountPaise)
	}
	return exp, nil
}

func (s *Service) ListExpenses(ctx context.Context, businessDate string) ([]domain.Expense, error) {
	tid, err := tenant.MustTenantID(ctx)
	if err != nil {
		return nil, err
	}
	return s.repo.ListExpenses(ctx, tid, businessDate)
}

func (s *Service) CloseDayEOD(ctx context.Context, in CloseDayInput) (domain.DailyEODSnapshot, error) {
	sc, err := tenant.FromContext(ctx)
	if err != nil {
		return domain.DailyEODSnapshot{}, err
	}
	branchID := sc.BranchID
	if branchID == "" {
		branchID = "default"
	}
	if existing, err := s.repo.GetEODSnapshot(ctx, sc.TenantID, branchID, in.BusinessDate); err == nil {
		return existing, ErrDayAlreadyClosed
	}

	cutoff := time.Now().UTC()
	if in.CutoffUTC != nil {
		cutoff = *in.CutoffUTC
	}
	if s.outbox != nil {
		pending, err := s.outbox.CountPendingBefore(ctx, sc.TenantID, cutoff)
		if err != nil {
			return domain.DailyEODSnapshot{}, err
		}
		if pending > 0 {
			return domain.DailyEODSnapshot{}, fmt.Errorf("%w: %d pending", ErrPendingOutboxEvents, pending)
		}
	}

	expenses, err := s.repo.ListExpenses(ctx, sc.TenantID, in.BusinessDate)
	if err != nil {
		return domain.DailyEODSnapshot{}, err
	}
	var opexTotal int64
	for _, ex := range expenses {
		if ex.BranchID == branchID {
			opexTotal += ex.AmountPaise
		}
	}

	salesSummary := in.SalesSummary
	cogsPaise := in.COGSPaise
	if salesSummary.InvoiceCount == 0 {
		if sales, err := s.loadSalesForDate(ctx, sc.TenantID, in.BusinessDate); err == nil && len(sales) > 0 {
			for _, sale := range sales {
				if sale.Status == "VOIDED" {
					continue
				}
				salesSummary.InvoiceCount++
				if sale.GrandTotalPaise >= 0 {
					salesSummary.GrossSalesPaise += sale.GrandTotalPaise
				} else {
					salesSummary.ReturnsPaise += -sale.GrandTotalPaise
				}
				salesSummary.NetSalesPaise += sale.GrandTotalPaise
				salesSummary.TaxCollectedPaise += sale.TaxTotalPaise
				salesSummary.RoundOffNetPaise += sale.RoundOffPaise
				salesSummary.CashPaise += sale.Payments.CashPaise
				salesSummary.DigitalPaise += sale.Payments.DigitalPaise
				salesSummary.CreditToKhataPaise += sale.Payments.CreditToKhataPaise
				cogsPaise += sale.COGSTotalPaise
			}
		}
	}

	snap := domain.GenerateEODSnapshot(
		sc.TenantID, branchID, in.BusinessDate, sc.ActorID,
		salesSummary, cogsPaise, in.DamageWriteOffPaise, opexTotal, in.InventorySnapshot,
	)
	snap.CashReconciliation = in.CashReconciliation

	if err := s.repo.SaveEODSnapshot(ctx, snap); err != nil {
		return domain.DailyEODSnapshot{}, err
	}
	if s.audit != nil {
		if evt, err := audit.BuildEvent(ctx, "DAY_CLOSED_EOD", "daily_eod_snapshot", snap.SnapshotID, snap.SnapshotID, nil, snap); err == nil {
			_ = s.audit.Publish(ctx, evt)
		}
	}
	return snap, nil
}

func (s *Service) GetEODSnapshot(ctx context.Context, businessDate string) (domain.DailyEODSnapshot, error) {
	sc, err := tenant.FromContext(ctx)
	if err != nil {
		return domain.DailyEODSnapshot{}, err
	}
	branchID := sc.BranchID
	if branchID == "" {
		branchID = "default"
	}
	return s.repo.GetEODSnapshot(ctx, sc.TenantID, branchID, businessDate)
}

// csvSafe mitigates Excel/Sheets formula injection on user-supplied string cells.
func csvSafe(v string) string {
	trimmed := strings.TrimLeft(v, " \t\r\n")
	if trimmed == "" {
		return v
	}
	switch trimmed[0] {
	case '=', '+', '@':
		return "'" + v
	case '-':
		if len(trimmed) == 1 || (trimmed[1] < '0' || trimmed[1] > '9') {
			return "'" + v
		}
	}
	if v[0] == '\t' || v[0] == '\r' || v[0] == '\n' {
		return "'" + v
	}
	return v
}

func (s *Service) ExportEODCSV(ctx context.Context, businessDate string) (string, error) {
	snap, err := s.GetEODSnapshot(ctx, businessDate)
	if err != nil {
		return "", err
	}
	var buf bytes.Buffer
	w := csv.NewWriter(&buf)
	_ = w.Write([]string{"SKU", "Item Name", "Opening", "Purchased", "Sold", "Adjusted", "Closing", "Closing Value (Paise)"})
	for _, line := range snap.InventorySnapshot {
		_ = w.Write([]string{
			csvSafe(line.SKU),
			csvSafe(line.Name),
			fmt.Sprintf("%d", line.OpeningMilli),
			fmt.Sprintf("%d", line.PurchasedInMilli),
			fmt.Sprintf("%d", line.SoldOutMilli),
			fmt.Sprintf("%d", line.AdjustedMilli),
			fmt.Sprintf("%d", line.ClosingMilli),
			fmt.Sprintf("%d", line.ClosingValuePaise),
		})
	}
	w.Flush()
	return buf.String(), nil
}

func (s *Service) ExportEODPDF(ctx context.Context, businessDate string) ([]byte, error) {
	snap, err := s.GetEODSnapshot(ctx, businessDate)
	if err != nil {
		return nil, err
	}
	return buildEODPDF(snap)
}

func (s *Service) ExportEODXLSX(ctx context.Context, businessDate string) ([]byte, error) {
	snap, err := s.GetEODSnapshot(ctx, businessDate)
	if err != nil {
		return nil, err
	}
	return buildEODXLSX(snap)
}

func (s *Service) loadSalesForDate(ctx context.Context, tenantID, businessDate string) ([]domain.ProjectedSale, error) {
	if s.salesClient != nil {
		if live, err := s.salesClient.ListSalesByDate(ctx, businessDate); err == nil && len(live) > 0 {
			return live, nil
		}
	}
	return s.repo.ListProjectedSales(ctx, tenantID, businessDate)
}

func (s *Service) GetGSTRSummary(ctx context.Context, businessDate string) (domain.GSTRSummary, error) {
	tid, err := tenant.MustTenantID(ctx)
	if err != nil {
		return domain.GSTRSummary{}, err
	}
	if businessDate == "" {
		businessDate = time.Now().UTC().Format("2006-01-02")
	}
	sales, err := s.loadSalesForDate(ctx, tid, businessDate)
	if err != nil {
		return domain.GSTRSummary{}, err
	}
	return domain.ComputeGSTRSummary(tid, businessDate, sales), nil
}

func (s *Service) ExportGSTRCSV(ctx context.Context, businessDate string) (string, error) {
	summary, err := s.GetGSTRSummary(ctx, businessDate)
	if err != nil {
		return "", err
	}
	var buf bytes.Buffer
	w := csv.NewWriter(&buf)
	_ = w.Write([]string{"Business Date", "B2B Invoices", "B2C Invoices", "GST Rate (%)", "Taxable (INR)", "CGST (INR)", "SGST (INR)", "IGST (INR)", "Cess (INR)"})
	for _, b := range summary.RateBreakdown {
		_ = w.Write([]string{
			csvSafe(summary.BusinessDate),
			fmt.Sprintf("%d", summary.B2BCount),
			fmt.Sprintf("%d", summary.B2CCount),
			fmt.Sprintf("%.2f", float64(b.GSTRateBps)/100.0),
			fmt.Sprintf("%.2f", float64(b.TaxablePaise)/100.0),
			fmt.Sprintf("%.2f", float64(b.CGSTPaise)/100.0),
			fmt.Sprintf("%.2f", float64(b.SGSTPaise)/100.0),
			fmt.Sprintf("%.2f", float64(b.IGSTPaise)/100.0),
			fmt.Sprintf("%.2f", float64(b.CessPaise)/100.0),
		})
	}
	_ = w.Write([]string{
		csvSafe(summary.BusinessDate),
		fmt.Sprintf("%d", summary.B2BCount),
		fmt.Sprintf("%d", summary.B2CCount),
		"TOTAL",
		fmt.Sprintf("%.2f", float64(summary.TotalTaxable)/100.0),
		"",
		"",
		"",
		fmt.Sprintf("%.2f", float64(summary.TotalTax)/100.0),
	})
	w.Flush()
	return buf.String(), nil
}

func normalizeMonthParam(raw string) (string, error) {
	m := strings.TrimSpace(raw)
	if m == "" {
		return time.Now().UTC().Format("2006-01"), nil
	}
	if len(m) >= 7 {
		m = m[:7]
	}
	if _, err := time.Parse("2006-01", m); err != nil {
		return "", errors.New("month must be in YYYY-MM format")
	}
	return m, nil
}

func (s *Service) GetMonthlyGSTReport(ctx context.Context, month string) (domain.MonthlyGSTReport, error) {
	tid, err := tenant.MustTenantID(ctx)
	if err != nil {
		return domain.MonthlyGSTReport{}, err
	}
	normMonth, err := normalizeMonthParam(month)
	if err != nil {
		return domain.MonthlyGSTReport{}, err
	}

	var sales []domain.ProjectedSale
	if s.salesClient != nil {
		if live, lErr := s.salesClient.ListSalesByDate(ctx, ""); lErr == nil {
			sales = append(sales, live...)
		}
	}
	proj, pErr := s.repo.ListProjectedSales(ctx, tid, "")
	if pErr != nil && len(sales) == 0 {
		return domain.MonthlyGSTReport{}, pErr
	}
	seenID := make(map[string]struct{}, len(sales))
	for _, sl := range sales {
		seenID[sl.InvoiceID] = struct{}{}
	}
	for _, ps := range proj {
		if _, exists := seenID[ps.InvoiceID]; !exists {
			sales = append(sales, ps)
		}
	}

	var purchases []domain.PurchaseITCInput
	if s.invClient != nil {
		if pList, invErr := s.invClient.ListPurchasesByDate(ctx, ""); invErr == nil {
			purchases = pList
		}
	}
	return domain.ComputeMonthlyGSTReport(tid, normMonth, sales, purchases), nil
}

func (s *Service) ExportMonthlyGSTCSV(ctx context.Context, month string) (string, error) {
	rpt, err := s.GetMonthlyGSTReport(ctx, month)
	if err != nil {
		return "", err
	}
	var buf bytes.Buffer
	w := csv.NewWriter(&buf)
	_ = w.Write([]string{"Section", "Month", "Taxable (INR)", "CGST (INR)", "SGST (INR)", "IGST (INR)", "Cess (INR)", "Total Tax (INR)"})
	writeRow := func(section string, b domain.GSTTaxBreakdown) {
		_ = w.Write([]string{
			section,
			rpt.Month,
			fmt.Sprintf("%.2f", float64(b.TaxablePaise)/100.0),
			fmt.Sprintf("%.2f", float64(b.CGSTPaise)/100.0),
			fmt.Sprintf("%.2f", float64(b.SGSTPaise)/100.0),
			fmt.Sprintf("%.2f", float64(b.IGSTPaise)/100.0),
			fmt.Sprintf("%.2f", float64(b.CessPaise)/100.0),
			fmt.Sprintf("%.2f", float64(b.TotalTaxPaise)/100.0),
		})
	}
	writeRow("OUTPUT_GST_SALES", rpt.OutputTax)
	writeRow("INPUT_TAX_CREDIT_PURCHASES", rpt.InputTaxCredit)
	writeRow("NET_GST_PAYABLE", rpt.NetTaxPayable)
	_ = w.Write([]string{"SUMMARY_STATUS", rpt.Month, rpt.Status, "", "", "", "ITC_CARRY_FORWARD_INR", fmt.Sprintf("%.2f", float64(rpt.ITCCarryForwardPaise)/100.0)})
	_ = w.Write([]string{})
	_ = w.Write([]string{"Rate Breakdown (%)", "Taxable (INR)", "CGST (INR)", "SGST (INR)", "IGST (INR)", "Cess (INR)"})
	for _, b := range rpt.RateBreakdown {
		_ = w.Write([]string{
			fmt.Sprintf("%.2f", float64(b.GSTRateBps)/100.0),
			fmt.Sprintf("%.2f", float64(b.TaxablePaise)/100.0),
			fmt.Sprintf("%.2f", float64(b.CGSTPaise)/100.0),
			fmt.Sprintf("%.2f", float64(b.SGSTPaise)/100.0),
			fmt.Sprintf("%.2f", float64(b.IGSTPaise)/100.0),
			fmt.Sprintf("%.2f", float64(b.CessPaise)/100.0),
		})
	}
	w.Flush()
	return buf.String(), nil
}

func (s *Service) ExportProfitCSV(ctx context.Context, businessDate string) (string, error) {
	rpt, err := s.GetProfitBreakdown(ctx, businessDate)
	if err != nil {
		return "", err
	}
	var buf bytes.Buffer
	w := csv.NewWriter(&buf)
	_ = w.Write([]string{"Dimension", "Key", "Label", "Invoices", "Revenue (INR)", "COGS (INR)", "Gross Profit (INR)", "Margin (%)"})
	writeDims := func(dimName string, dims []domain.ProfitDimension) {
		for _, d := range dims {
			_ = w.Write([]string{
				dimName,
				csvSafe(d.Key),
				csvSafe(d.Label),
				fmt.Sprintf("%d", d.InvoiceCount),
				fmt.Sprintf("%.2f", float64(d.RevenuePaise)/100.0),
				fmt.Sprintf("%.2f", float64(d.COGSPaise)/100.0),
				fmt.Sprintf("%.2f", float64(d.GrossProfitPaise)/100.0),
				fmt.Sprintf("%.2f", float64(d.MarginBps)/100.0),
			})
		}
	}
	writeDims("ITEM", rpt.ByItem)
	writeDims("CATEGORY", rpt.ByCategory)
	writeDims("CASHIER", rpt.ByCashier)
	writeDims("PAYMENT_MODE", rpt.ByPaymentMode)
	_ = w.Write([]string{
		"SUMMARY",
		csvSafe(rpt.BusinessDate),
		fmt.Sprintf("OpEx=%.2f | NetProfit=%.2f", float64(rpt.Summary.OperatingExpensePaise)/100.0, float64(rpt.Summary.NetProfitPaise)/100.0),
		"",
		fmt.Sprintf("%.2f", float64(rpt.Summary.NetTaxableRevenuePaise)/100.0),
		fmt.Sprintf("%.2f", float64(rpt.Summary.COGS_Paise)/100.0),
		fmt.Sprintf("%.2f", float64(rpt.Summary.GrossProfitPaise)/100.0),
		fmt.Sprintf("%.2f", float64(rpt.Summary.GrossMarginBps)/100.0),
	})
	w.Flush()
	return buf.String(), nil
}

func (s *Service) GetProfitBreakdown(ctx context.Context, businessDate string) (domain.ProfitBreakdownReport, error) {
	sc, err := tenant.FromContext(ctx)
	if err != nil {
		return domain.ProfitBreakdownReport{}, err
	}
	if businessDate == "" {
		businessDate = time.Now().UTC().Format("2006-01-02")
	}
	branchID := sc.BranchID
	if branchID == "" {
		branchID = "default"
	}
	sales, err := s.loadSalesForDate(ctx, sc.TenantID, businessDate)
	if err != nil {
		return domain.ProfitBreakdownReport{}, err
	}
	expenses, err := s.repo.ListExpenses(ctx, sc.TenantID, businessDate)
	if err != nil {
		return domain.ProfitBreakdownReport{}, err
	}
	var opexTotal int64
	for _, ex := range expenses {
		if ex.BranchID == branchID || branchID == "default" {
			opexTotal += ex.AmountPaise
		}
	}
	return domain.ComputeProfitBreakdown(sc.TenantID, branchID, businessDate, sales, opexTotal), nil
}

// HandlePubSubEvent projects domain events published over Cloud Pub/Sub into reporting storage.
func (s *Service) HandlePubSubEvent(ctx context.Context, evt outbox.Event) error {
	switch evt.EventType {
	case "SaleCompleted":
		var sale domain.ProjectedSale
		if err := json.Unmarshal(evt.Payload, &sale); err != nil {
			return err
		}
		if sale.TenantID == "" {
			sale.TenantID = evt.TenantID
		}
		if sale.InvoiceID == "" {
			sale.InvoiceID = evt.AggregateID
		}
		if sale.BusinessDate == "" {
			sale.BusinessDate = time.Now().UTC().Format("2006-01-02")
		}
		return s.repo.SaveProjectedSale(ctx, sale)
	case "SaleReturned":
		var ret struct {
			ReturnID          string `json:"return_id"`
			OriginalInvoiceID string `json:"original_invoice_id"`
			TenantID          string `json:"tenant_id"`
			BranchID          string `json:"branch_id"`
			BusinessDate      string `json:"business_date"`
			TotalRefundPaise  int64  `json:"total_refund_paise"`
			ReturnType        string `json:"return_type"`
			ActorID           string `json:"actor_id"`
			Lines             []struct {
				CGSTReversedPaise int64 `json:"cgst_reversed_paise"`
				SGSTReversedPaise int64 `json:"sgst_reversed_paise"`
				IGSTReversedPaise int64 `json:"igst_reversed_paise"`
				CessReversedPaise int64 `json:"cess_reversed_paise"`
				COGSReversedPaise int64 `json:"cogs_reversed_paise"`
			} `json:"lines"`
			RefundBreakdown struct {
				KhataCreditReducedPaise int64 `json:"khata_credit_reduced_paise"`
				CashRefundPaise         int64 `json:"cash_refund_paise"`
				DigitalRefundPaise      int64 `json:"digital_refund_paise"`
			} `json:"refund_breakdown"`
		}
		if err := json.Unmarshal(evt.Payload, &ret); err != nil {
			return err
		}
		tid := ret.TenantID
		if tid == "" {
			tid = evt.TenantID
		}
		id := ret.ReturnID
		if id == "" {
			id = "ret-" + evt.AggregateID
		}
		var taxRefund, cogsReverse int64
		for _, ln := range ret.Lines {
			taxRefund += ln.CGSTReversedPaise + ln.SGSTReversedPaise + ln.IGSTReversedPaise + ln.CessReversedPaise
			cogsReverse += ln.COGSReversedPaise
		}
		bDate := ret.BusinessDate
		if bDate == "" {
			bDate = time.Now().UTC().Format("2006-01-02")
		}
		return s.repo.SaveProjectedSale(ctx, domain.ProjectedSale{
			InvoiceID:         id,
			TenantID:          tid,
			BranchID:          ret.BranchID,
			BusinessDate:      bDate,
			CashierID:         ret.ActorID,
			Status:            ret.ReturnType,
			TaxableTotalPaise: -(ret.TotalRefundPaise - taxRefund),
			TaxTotalPaise:     -taxRefund,
			GrandTotalPaise:   -ret.TotalRefundPaise,
			COGSTotalPaise:    -cogsReverse,
			Payments: domain.ProjectedPayment{
				CashPaise:          -ret.RefundBreakdown.CashRefundPaise,
				DigitalPaise:       -ret.RefundBreakdown.DigitalRefundPaise,
				CreditToKhataPaise: -ret.RefundBreakdown.KhataCreditReducedPaise,
			},
		})
	}
	return nil
}
