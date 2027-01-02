package mongoadapter

import (
	"context"
	"errors"
	"os"
	"regexp"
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
	cipher    *auth.DataCipher
}

func NewRepo(database *mongo.Database) *Repo {
	return &Repo{
		customers: database.Collection("customers"),
		entries:   database.Collection("khata_entries"),
	}
}

func NewRepoWithKey(database *mongo.Database, blindKey []byte) *Repo {
	c, _ := auth.NewDataCipher(blindKey, os.Getenv("DATA_ENCRYPTION_ALGORITHM"))
	return NewRepoWithCipher(database, blindKey, c)
}

func NewRepoWithCipher(database *mongo.Database, blindKey []byte, cipher *auth.DataCipher) *Repo {
	r := NewRepo(database)
	r.blindKey = blindKey
	r.cipher = cipher
	return r
}

func (r *Repo) encryptCustomer(c domain.Customer) (domain.Customer, error) {
	if len(r.blindKey) > 0 && c.Phone != "" && !auth.IsEncrypted(c.Phone) {
		if c.PhoneHash == "" {
			c.PhoneHash = auth.BlindIndexHMAC(r.blindKey, c.Phone)
		}
		if len(c.PhoneSearchTokens) == 0 {
			c.PhoneSearchTokens = auth.PhoneSearchTokens(r.blindKey, c.Phone)
		}
	}
	if err := r.cipher.EncryptFields(&c.Name, &c.Phone, &c.GSTIN); err != nil {
		return domain.Customer{}, err
	}
	return c, nil
}

func (r *Repo) decryptCustomer(c *domain.Customer) error {
	return r.cipher.DecryptFields(&c.Name, &c.Phone, &c.GSTIN)
}

func (r *Repo) encryptEntry(e domain.KhataEntry) (domain.KhataEntry, error) {
	if err := r.cipher.EncryptFields(&e.Notes); err != nil {
		return domain.KhataEntry{}, err
	}
	return e, nil
}

func (r *Repo) decryptEntry(e *domain.KhataEntry) error {
	return r.cipher.DecryptFields(&e.Notes)
}

func extractDigits(s string) string {
	var b strings.Builder
	for _, r := range s {
		if r >= '0' && r <= '9' {
			b.WriteRune(r)
		}
	}
	return b.String()
}

func (r *Repo) SaveCustomer(ctx context.Context, c domain.Customer) error {
	enc, err := r.encryptCustomer(c)
	if err != nil {
		return err
	}
	_, err = r.customers.ReplaceOne(ctx, bson.M{"_id": enc.CustomerID, "tenant_id": enc.TenantID}, enc, options.Replace().SetUpsert(true))
	return err
}

func (r *Repo) GetCustomer(ctx context.Context, tenantID, customerID string) (domain.Customer, error) {
	var c domain.Customer
	err := r.customers.FindOne(ctx, bson.M{"_id": customerID, "tenant_id": tenantID}).Decode(&c)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return domain.Customer{}, application.ErrCustomerNotFound
	}
	if err != nil {
		return domain.Customer{}, err
	}
	if err := r.decryptCustomer(&c); err != nil {
		return domain.Customer{}, err
	}
	return c, nil
}

func (r *Repo) ListCustomers(ctx context.Context, tenantID, query string) ([]domain.Customer, error) {
	q := strings.TrimSpace(query)
	cipherEnabled := r.cipher != nil && r.cipher.Enabled()
	filter := bson.M{"tenant_id": tenantID}
	if q != "" && !cipherEnabled {
		if len(q) > 64 {
			q = q[:64]
		}
		re := primitive.Regex{Pattern: regexp.QuoteMeta(q), Options: "i"}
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
	if err := cur.All(ctx, &out); err != nil {
		return nil, err
	}
	for i := range out {
		if err := r.decryptCustomer(&out[i]); err != nil {
			return nil, err
		}
	}
	if q != "" && cipherEnabled {
		qLower := strings.ToLower(q)
		qDigits := extractDigits(q)
		filtered := make([]domain.Customer, 0, len(out))
		for _, c := range out {
			if strings.Contains(strings.ToLower(c.Name), qLower) ||
				strings.Contains(strings.ToLower(c.Phone), qLower) ||
				(qDigits != "" && strings.Contains(extractDigits(c.Phone), qDigits)) {
				filtered = append(filtered, c)
			}
		}
		return filtered, nil
	}
	return out, nil
}

func (r *Repo) AppendEntry(ctx context.Context, e domain.KhataEntry) error {
	enc, err := r.encryptEntry(e)
	if err != nil {
		return err
	}
	_, err = r.entries.InsertOne(ctx, enc)
	return err
}

func (r *Repo) GetEntry(ctx context.Context, tenantID, entryID string) (domain.KhataEntry, error) {
	var e domain.KhataEntry
	err := r.entries.FindOne(ctx, bson.M{"_id": entryID, "tenant_id": tenantID}).Decode(&e)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return domain.KhataEntry{}, application.ErrEntryNotFound
	}
	if err != nil {
		return domain.KhataEntry{}, err
	}
	if err := r.decryptEntry(&e); err != nil {
		return domain.KhataEntry{}, err
	}
	return e, nil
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
	if err := r.decryptEntry(&e); err != nil {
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
	if err := cur.All(ctx, &out); err != nil {
		return nil, err
	}
	for i := range out {
		if err := r.decryptEntry(&out[i]); err != nil {
			return nil, err
		}
	}
	return out, nil
}
