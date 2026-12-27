package mongoadapter

import (
	"context"
	"errors"

	"github.com/khata-erp/backend/pkg/auth"
	"github.com/khata-erp/backend/services/reporting-service/internal/application"
	"github.com/khata-erp/backend/services/reporting-service/internal/domain"
	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/mongo"
	"go.mongodb.org/mongo-driver/mongo/options"
)

type Repo struct {
	expenses  *mongo.Collection
	snapshots *mongo.Collection
	sales     *mongo.Collection
	cipher    *auth.DataCipher
}

func NewRepo(database *mongo.Database) *Repo {
	return &Repo{
		expenses:  database.Collection("expenses"),
		snapshots: database.Collection("daily_eod_snapshots"),
		sales:     database.Collection("reporting_projected_sales"),
	}
}

func NewRepoWithCipher(database *mongo.Database, cipher *auth.DataCipher) *Repo {
	r := NewRepo(database)
	r.cipher = cipher
	return r
}

func (r *Repo) SaveExpense(ctx context.Context, exp domain.Expense) error {
	enc := exp
	if err := r.cipher.EncryptFields(&enc.Description); err != nil {
		return err
	}
	_, err := r.expenses.InsertOne(ctx, enc)
	return err
}

func (r *Repo) ListExpenses(ctx context.Context, tenantID, businessDate string) ([]domain.Expense, error) {
	q := bson.M{"tenant_id": tenantID}
	if businessDate != "" {
		q["business_date"] = businessDate
	}
	cur, err := r.expenses.Find(ctx, q, options.Find().SetSort(bson.D{{Key: "created_at", Value: -1}}))
	if err != nil {
		return nil, err
	}
	defer func() { _ = cur.Close(ctx) }()
	var out []domain.Expense
	if err := cur.All(ctx, &out); err != nil {
		return nil, err
	}
	for i := range out {
		if err := r.cipher.DecryptFields(&out[i].Description); err != nil {
			return nil, err
		}
	}
	return out, nil
}

func (r *Repo) SaveEODSnapshot(ctx context.Context, snap domain.DailyEODSnapshot) error {
	_, err := r.snapshots.InsertOne(ctx, snap)
	if mongo.IsDuplicateKeyError(err) {
		return application.ErrDayAlreadyClosed
	}
	return err
}

func (r *Repo) GetEODSnapshot(ctx context.Context, tenantID, branchID, businessDate string) (domain.DailyEODSnapshot, error) {
	var snap domain.DailyEODSnapshot
	err := r.snapshots.FindOne(ctx, bson.M{
		"tenant_id":     tenantID,
		"branch_id":     branchID,
		"business_date": businessDate,
	}).Decode(&snap)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return domain.DailyEODSnapshot{}, application.ErrSnapshotNotFound
	}
	return snap, err
}

func (r *Repo) SaveProjectedSale(ctx context.Context, sale domain.ProjectedSale) error {
	enc := sale
	if err := r.cipher.EncryptFields(&enc.CustomerGSTIN); err != nil {
		return err
	}
	_, err := r.sales.ReplaceOne(ctx,
		bson.M{"_id": enc.InvoiceID, "tenant_id": enc.TenantID},
		enc,
		options.Replace().SetUpsert(true),
	)
	return err
}

func (r *Repo) ListProjectedSales(ctx context.Context, tenantID, businessDate string) ([]domain.ProjectedSale, error) {
	q := bson.M{"tenant_id": tenantID}
	if businessDate != "" {
		q["business_date"] = businessDate
	}
	cur, err := r.sales.Find(ctx, q)
	if err != nil {
		return nil, err
	}
	defer func() { _ = cur.Close(ctx) }()
	var out []domain.ProjectedSale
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
