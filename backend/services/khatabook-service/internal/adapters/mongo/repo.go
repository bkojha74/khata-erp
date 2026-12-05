package mongoadapter

import (
	"context"
	"errors"
	"strings"

	"github.com/khata-erp/backend/pkg/auth"
	"github.com/khata-erp/backend/services/khatabook-service/internal/application"
	"github.com/khata-erp/backend/services/khatabook-service/internal/domain"
	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/bson/primitive"
	"go.mongodb.org/mongo-driver/mongo"
	"go.mongodb.org/mongo-driver/mongo/options"
)

type Repo struct {
	customers *mongo.Collection
	entries   *mongo.Collection
	blindKey  []byte
}

func NewRepo(database *mongo.Database) *Repo {
	return &Repo{
		customers: database.Collection("customers"),
		entries:   database.Collection("khata_entries"),
	}
}

func NewRepoWithKey(database *mongo.Database, blindKey []byte) *Repo {
	r := NewRepo(database)
	r.blindKey = blindKey
	return r
}

func (r *Repo) SaveCustomer(ctx context.Context, c domain.Customer) error {
	_, err := r.customers.ReplaceOne(ctx, bson.M{"_id": c.CustomerID, "tenant_id": c.TenantID}, c, options.Replace().SetUpsert(true))
	return err
}

func (r *Repo) GetCustomer(ctx context.Context, tenantID, customerID string) (domain.Customer, error) {
	var c domain.Customer
	err := r.customers.FindOne(ctx, bson.M{"_id": customerID, "tenant_id": tenantID}).Decode(&c)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return domain.Customer{}, application.ErrCustomerNotFound
	}
	return c, err
}

func (r *Repo) ListCustomers(ctx context.Context, tenantID, query string) ([]domain.Customer, error) {
	filter := bson.M{"tenant_id": tenantID}
	if q := strings.TrimSpace(query); q != "" {
		re := primitive.Regex{Pattern: q, Options: "i"}
		orClauses := []bson.M{
			{"name": re},
			{"phone": re},
		}
		if len(r.blindKey) > 0 {
			orClauses = append(orClauses, bson.M{"phone_search_tokens": auth.BlindIndexHMAC(r.blindKey, q)})
		}
		filter["$or"] = orClauses
	}
	cur, err := r.customers.Find(ctx, filter)
	if err != nil {
		return nil, err
	}
	defer func() { _ = cur.Close(ctx) }()
	var out []domain.Customer
	return out, cur.All(ctx, &out)
}

func (r *Repo) AppendEntry(ctx context.Context, e domain.KhataEntry) error {
	_, err := r.entries.InsertOne(ctx, e)
	return err
}

func (r *Repo) GetEntry(ctx context.Context, tenantID, entryID string) (domain.KhataEntry, error) {
	var e domain.KhataEntry
	err := r.entries.FindOne(ctx, bson.M{"_id": entryID, "tenant_id": tenantID}).Decode(&e)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return domain.KhataEntry{}, application.ErrEntryNotFound
	}
	return e, err
}

func (r *Repo) FindEntryByTxn(ctx context.Context, tenantID, txnID string, src domain.SourceType) (domain.KhataEntry, bool, error) {
	q := bson.M{"tenant_id": tenantID, "txn_id": txnID}
	if src != "" {
		q["source_type"] = src
	}
	var e domain.KhataEntry
	err := r.entries.FindOne(ctx, q).Decode(&e)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return domain.KhataEntry{}, false, nil
	}
	if err != nil {
		return domain.KhataEntry{}, false, err
	}
	return e, true, nil
}

func (r *Repo) ListEntriesByCustomer(ctx context.Context, tenantID, customerID string) ([]domain.KhataEntry, error) {
	cur, err := r.entries.Find(ctx, bson.M{"tenant_id": tenantID, "customer_id": customerID}, options.Find().SetSort(bson.D{{Key: "created_at", Value: 1}}))
	if err != nil {
		return nil, err
	}
	defer func() { _ = cur.Close(ctx) }()
	var out []domain.KhataEntry
	return out, cur.All(ctx, &out)
}
