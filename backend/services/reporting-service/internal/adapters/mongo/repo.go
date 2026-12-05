package mongoadapter

import (
	"context"
	"errors"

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
}

func NewRepo(database *mongo.Database) *Repo {
	return &Repo{
		expenses:  database.Collection("expenses"),
		snapshots: database.Collection("daily_eod_snapshots"),
		sales:     database.Collection("reporting_projected_sales"),
	}
}

func (r *Repo) SaveExpense(ctx context.Context, exp domain.Expense) error {
	_, err := r.expenses.InsertOne(ctx, exp)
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
	return out, cur.All(ctx, &out)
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
	_, err := r.sales.ReplaceOne(ctx,
		bson.M{"_id": sale.InvoiceID, "tenant_id": sale.TenantID},
		sale,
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
	return out, cur.All(ctx, &out)
}
