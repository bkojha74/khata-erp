package application

import (
	"bytes"
	"context"
	"encoding/csv"
	"errors"
	"fmt"
	"time"

	"github.com/khata-erp/backend/pkg/audit"
	"github.com/khata-erp/backend/pkg/outbox"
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
	repo   Repository
	outbox outbox.Store
	audit  audit.Publisher
}

func NewService(repo Repository, ob outbox.Store, aud audit.Publisher) *Service {
	return &Service{repo: repo, outbox: ob, audit: aud}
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

	snap := domain.GenerateEODSnapshot(
		sc.TenantID, branchID, in.BusinessDate, sc.ActorID,
		in.SalesSummary, in.COGSPaise, in.DamageWriteOffPaise, opexTotal, in.InventorySnapshot,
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
			line.SKU,
			line.Name,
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
