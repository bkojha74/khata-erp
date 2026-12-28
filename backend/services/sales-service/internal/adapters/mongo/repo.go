package mongoadapter

import (
	"context"
	"errors"
	"time"

	"github.com/khata-erp/backend/pkg/auth"
	"github.com/khata-erp/backend/services/sales-service/internal/application"
	"github.com/khata-erp/backend/services/sales-service/internal/domain"
	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/mongo"
	"go.mongodb.org/mongo-driver/mongo/options"
)

type Repo struct {
	invoices  *mongo.Collection
	sagas     *mongo.Collection
	returns   *mongo.Collection
	shifts    *mongo.Collection
	conflicts *mongo.Collection
	orders    *mongo.Collection
	cipher    *auth.DataCipher
}

func NewRepo(database *mongo.Database) *Repo {
	return &Repo{
		invoices:  database.Collection("sales_invoices"),
		sagas:     database.Collection("sale_sagas"),
		returns:   database.Collection("sales_returns"),
		shifts:    database.Collection("cash_shifts"),
		conflicts: database.Collection("offline_conflicts"),
		orders:    database.Collection("customer_orders"),
	}
}

func NewRepoWithCipher(database *mongo.Database, cipher *auth.DataCipher) *Repo {
	r := NewRepo(database)
	r.cipher = cipher
	return r
}

func (r *Repo) decryptOrder(o *domain.CustomerOrder) error {
	if err := r.cipher.DecryptFields(
		&o.CustomerName,
		&o.CustomerPhone,
		&o.CustomerEmail,
		&o.CustomerPostalCode,
		&o.DeliveryAddress,
		&o.OnlinePaymentRef,
		&o.DiscountNotes,
		&o.DeliveryNotes,
		&o.PaymentFailureReason,
	); err != nil {
		return err
	}
	for i := range o.PaymentAttempts {
		if err := r.cipher.DecryptFields(
			&o.PaymentAttempts[i].PaymentID,
			&o.PaymentAttempts[i].ErrorDescription,
		); err != nil {
			return err
		}
	}
	return nil
}

func (r *Repo) SaveInvoice(ctx context.Context, inv domain.Invoice) error {
	enc := inv
	if err := r.cipher.EncryptFields(&enc.CustomerGSTIN); err != nil {
		return err
	}
	_, err := r.invoices.ReplaceOne(ctx, bson.M{"_id": enc.InvoiceID, "tenant_id": enc.TenantID}, enc, options.Replace().SetUpsert(true))
	return err
}

func (r *Repo) GetInvoice(ctx context.Context, tenantID, invoiceID string) (domain.Invoice, error) {
	var inv domain.Invoice
	err := r.invoices.FindOne(ctx, bson.M{"_id": invoiceID, "tenant_id": tenantID}).Decode(&inv)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return domain.Invoice{}, application.ErrInvoiceNotFound
	}
	if err != nil {
		return domain.Invoice{}, err
	}
	if err := r.cipher.DecryptFields(&inv.CustomerGSTIN); err != nil {
		return domain.Invoice{}, err
	}
	return inv, nil
}

func (r *Repo) GetInvoiceByTxn(ctx context.Context, tenantID, txnID string) (domain.Invoice, error) {
	var inv domain.Invoice
	err := r.invoices.FindOne(ctx, bson.M{"tenant_id": tenantID, "txn_id": txnID}).Decode(&inv)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return domain.Invoice{}, application.ErrInvoiceNotFound
	}
	if err != nil {
		return domain.Invoice{}, err
	}
	if err := r.cipher.DecryptFields(&inv.CustomerGSTIN); err != nil {
		return domain.Invoice{}, err
	}
	return inv, nil
}

func (r *Repo) ListInvoices(ctx context.Context, tenantID, businessDate string) ([]domain.Invoice, error) {
	q := bson.M{"tenant_id": tenantID}
	if businessDate != "" {
		q["business_date"] = businessDate
	}
	cur, err := r.invoices.Find(ctx, q, options.Find().SetSort(bson.D{{Key: "created_at", Value: -1}}))
	if err != nil {
		return nil, err
	}
	defer func() { _ = cur.Close(ctx) }()
	var out []domain.Invoice
	if err := cur.All(ctx, &out); err != nil {
		return nil, err
	}
	for i := range out {
		if err := r.cipher.DecryptFields(&out[i].CustomerGSTIN); err != nil {
			return nil, err
		}
	}
	return out, nil
}

func (r *Repo) SaveSaga(ctx context.Context, saga domain.SaleSaga) error {
	_, err := r.sagas.ReplaceOne(ctx, bson.M{"tenant_id": saga.TenantID, "txn_id": saga.TxnID}, saga, options.Replace().SetUpsert(true))
	return err
}

func (r *Repo) ListStuckSagas(ctx context.Context, olderThan time.Time) ([]domain.SaleSaga, error) {
	cur, err := r.sagas.Find(ctx, bson.M{
		"state":      bson.M{"$in": []domain.SagaState{domain.SagaStockReserved, domain.SagaKhataPosted, domain.SagaCompensating}},
		"updated_at": bson.M{"$lt": olderThan},
	})
	if err != nil {
		return nil, err
	}
	defer func() { _ = cur.Close(ctx) }()
	var out []domain.SaleSaga
	return out, cur.All(ctx, &out)
}

func (r *Repo) SaveReturn(ctx context.Context, ret domain.SalesReturn) error {
	_, err := r.returns.InsertOne(ctx, ret)
	return err
}

func (r *Repo) SaveShift(ctx context.Context, shift domain.CashShift) error {
	_, err := r.shifts.ReplaceOne(ctx, bson.M{"_id": shift.ShiftID, "tenant_id": shift.TenantID}, shift, options.Replace().SetUpsert(true))
	return err
}

func (r *Repo) GetShift(ctx context.Context, tenantID, shiftID string) (domain.CashShift, error) {
	var sh domain.CashShift
	err := r.shifts.FindOne(ctx, bson.M{"_id": shiftID, "tenant_id": tenantID}).Decode(&sh)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return domain.CashShift{}, application.ErrShiftNotFound
	}
	return sh, err
}

func (r *Repo) GetOpenShift(ctx context.Context, tenantID, branchID, cashierID string) (domain.CashShift, error) {
	var sh domain.CashShift
	err := r.shifts.FindOne(ctx, bson.M{
		"tenant_id":  tenantID,
		"branch_id":  branchID,
		"cashier_id": cashierID,
		"status":     "OPEN",
	}).Decode(&sh)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return domain.CashShift{}, application.ErrShiftNotFound
	}
	return sh, err
}

func (r *Repo) ListShifts(ctx context.Context, tenantID, branchID, cashierID, status string) ([]domain.CashShift, error) {
	filter := bson.M{"tenant_id": tenantID}
	if branchID != "" {
		filter["branch_id"] = branchID
	}
	if cashierID != "" {
		filter["cashier_id"] = cashierID
	}
	if status != "" {
		filter["status"] = status
	}
	cur, err := r.shifts.Find(ctx, filter, options.Find().SetSort(bson.D{{Key: "opened_at", Value: -1}}))
	if err != nil {
		return nil, err
	}
	defer func() { _ = cur.Close(ctx) }()
	out := make([]domain.CashShift, 0)
	if err := cur.All(ctx, &out); err != nil {
		return nil, err
	}
	return out, nil
}

func (r *Repo) SaveConflict(ctx context.Context, c domain.OfflineConflict) error {
	enc := c
	if err := r.cipher.EncryptFields(&enc.ResolutionNote); err != nil {
		return err
	}
	_, err := r.conflicts.ReplaceOne(ctx, bson.M{"_id": enc.ConflictID, "tenant_id": enc.TenantID}, enc, options.Replace().SetUpsert(true))
	return err
}

func (r *Repo) GetConflict(ctx context.Context, tenantID, conflictID string) (domain.OfflineConflict, error) {
	var c domain.OfflineConflict
	err := r.conflicts.FindOne(ctx, bson.M{"_id": conflictID, "tenant_id": tenantID}).Decode(&c)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return domain.OfflineConflict{}, application.ErrConflictNotFound
	}
	if err != nil {
		return domain.OfflineConflict{}, err
	}
	if err := r.cipher.DecryptFields(&c.ResolutionNote); err != nil {
		return domain.OfflineConflict{}, err
	}
	return c, nil
}

func (r *Repo) ListConflicts(ctx context.Context, tenantID string) ([]domain.OfflineConflict, error) {
	cur, err := r.conflicts.Find(ctx, bson.M{"tenant_id": tenantID}, options.Find().SetSort(bson.D{{Key: "created_at", Value: -1}}))
	if err != nil {
		return nil, err
	}
	defer func() { _ = cur.Close(ctx) }()
	var out []domain.OfflineConflict
	if err := cur.All(ctx, &out); err != nil {
		return nil, err
	}
	for i := range out {
		if err := r.cipher.DecryptFields(&out[i].ResolutionNote); err != nil {
			return nil, err
		}
	}
	return out, nil
}

func (r *Repo) SaveOrder(ctx context.Context, order domain.CustomerOrder) error {
	enc := order
	if len(order.PaymentAttempts) > 0 {
		enc.PaymentAttempts = append([]domain.PaymentAttempt(nil), order.PaymentAttempts...)
	}
	if err := r.cipher.EncryptFields(
		&enc.CustomerName,
		&enc.CustomerPhone,
		&enc.CustomerEmail,
		&enc.CustomerPostalCode,
		&enc.DeliveryAddress,
		&enc.OnlinePaymentRef,
		&enc.DiscountNotes,
		&enc.DeliveryNotes,
		&enc.PaymentFailureReason,
	); err != nil {
		return err
	}
	for i := range enc.PaymentAttempts {
		if err := r.cipher.EncryptFields(
			&enc.PaymentAttempts[i].PaymentID,
			&enc.PaymentAttempts[i].ErrorDescription,
		); err != nil {
			return err
		}
	}
	_, err := r.orders.ReplaceOne(ctx, bson.M{"_id": enc.OrderID, "tenant_id": enc.TenantID}, enc, options.Replace().SetUpsert(true))
	return err
}

func (r *Repo) GetOrder(ctx context.Context, tenantID, orderID string) (domain.CustomerOrder, error) {
	var ord domain.CustomerOrder
	err := r.orders.FindOne(ctx, bson.M{"_id": orderID, "tenant_id": tenantID}).Decode(&ord)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return domain.CustomerOrder{}, application.ErrOrderNotFound
	}
	if err != nil {
		return domain.CustomerOrder{}, err
	}
	if err := r.decryptOrder(&ord); err != nil {
		return domain.CustomerOrder{}, err
	}
	return ord, nil
}

func (r *Repo) GetOrderByID(ctx context.Context, orderID string) (domain.CustomerOrder, error) {
	var ord domain.CustomerOrder
	err := r.orders.FindOne(ctx, bson.M{"_id": orderID}).Decode(&ord)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return domain.CustomerOrder{}, application.ErrOrderNotFound
	}
	if err != nil {
		return domain.CustomerOrder{}, err
	}
	if err := r.decryptOrder(&ord); err != nil {
		return domain.CustomerOrder{}, err
	}
	return ord, nil
}

func (r *Repo) ListOrdersByTenant(ctx context.Context, tenantID string) ([]domain.CustomerOrder, error) {
	cur, err := r.orders.Find(ctx, bson.M{"tenant_id": tenantID}, options.Find().SetSort(bson.D{{Key: "created_at", Value: -1}}))
	if err != nil {
		return nil, err
	}
	defer func() { _ = cur.Close(ctx) }()
	var out []domain.CustomerOrder
	if err := cur.All(ctx, &out); err != nil {
		return nil, err
	}
	for i := range out {
		if err := r.decryptOrder(&out[i]); err != nil {
			return nil, err
		}
	}
	return out, nil
}

func (r *Repo) ListOrdersByCustomer(ctx context.Context, customerUserID string) ([]domain.CustomerOrder, error) {
	cur, err := r.orders.Find(ctx, bson.M{"customer_user_id": customerUserID}, options.Find().SetSort(bson.D{{Key: "created_at", Value: -1}}))
	if err != nil {
		return nil, err
	}
	defer func() { _ = cur.Close(ctx) }()
	var out []domain.CustomerOrder
	if err := cur.All(ctx, &out); err != nil {
		return nil, err
	}
	for i := range out {
		if err := r.decryptOrder(&out[i]); err != nil {
			return nil, err
		}
	}
	return out, nil
}
