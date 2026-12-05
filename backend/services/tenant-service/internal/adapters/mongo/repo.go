package mongoadapter

import (
	"context"
	"errors"
	"strings"

	"github.com/khata-erp/backend/services/tenant-service/internal/application"
	"github.com/khata-erp/backend/services/tenant-service/internal/domain"
	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/mongo"
)

type Repo struct {
	col      *mongo.Collection
	branches *mongo.Collection
}

func NewRepo(database *mongo.Database) *Repo {
	return &Repo{
		col:      database.Collection("tenants"),
		branches: database.Collection("branches"),
	}
}

func (r *Repo) Create(ctx context.Context, t domain.Tenant) error {
	_, err := r.col.InsertOne(ctx, t)
	return err
}

func (r *Repo) GetByID(ctx context.Context, tenantID string) (domain.Tenant, error) {
	var t domain.Tenant
	err := r.col.FindOne(ctx, bson.M{"_id": tenantID}).Decode(&t)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return domain.Tenant{}, application.ErrTenantNotFound
	}
	return t, err
}

func (r *Repo) GetByCodeOrDomain(ctx context.Context, code, domainHost string) (domain.Tenant, error) {
	var clauses []bson.M
	if code = strings.ToLower(strings.TrimSpace(code)); code != "" {
		clauses = append(clauses, bson.M{"tenant_code": code})
	}
	if domainHost = strings.ToLower(strings.TrimSpace(domainHost)); domainHost != "" {
		clauses = append(clauses, bson.M{"custom_domain": domainHost})
	}
	if len(clauses) == 0 {
		return domain.Tenant{}, application.ErrTenantNotFound
	}
	var t domain.Tenant
	err := r.col.FindOne(ctx, bson.M{"$or": clauses}).Decode(&t)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return domain.Tenant{}, application.ErrTenantNotFound
	}
	return t, err
}

func (r *Repo) ListAll(ctx context.Context) ([]domain.Tenant, error) {
	cur, err := r.col.Find(ctx, bson.M{})
	if err != nil {
		return nil, err
	}
	defer func() { _ = cur.Close(ctx) }()
	var out []domain.Tenant
	if err := cur.All(ctx, &out); err != nil {
		return nil, err
	}
	return out, nil
}

func (r *Repo) Update(ctx context.Context, t domain.Tenant) error {
	res, err := r.col.ReplaceOne(ctx, bson.M{"_id": t.TenantID}, t)
	if err != nil {
		return err
	}
	if res.MatchedCount == 0 {
		return application.ErrTenantNotFound
	}
	return nil
}

func (r *Repo) CreateBranch(ctx context.Context, b domain.Branch) error {
	_, err := r.branches.InsertOne(ctx, b)
	return err
}

func (r *Repo) ListBranches(ctx context.Context, tenantID string) ([]domain.Branch, error) {
	cur, err := r.branches.Find(ctx, bson.M{"tenant_id": tenantID})
	if err != nil {
		return nil, err
	}
	defer func() { _ = cur.Close(ctx) }()
	var out []domain.Branch
	return out, cur.All(ctx, &out)
}
