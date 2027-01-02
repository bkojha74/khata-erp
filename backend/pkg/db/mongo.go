package db

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"os"
	"time"

	"github.com/khata-erp/backend/pkg/auth"
	"github.com/khata-erp/backend/pkg/idempotency"
	"github.com/khata-erp/backend/pkg/outbox"
	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/mongo"
	"go.mongodb.org/mongo-driver/mongo/options"
)

// ConnectMongo connects to MongoDB Atlas (over GCP Private Service Connect) or a local Replica Set.
func ConnectMongo(ctx context.Context, cfg AtlasPSCConfig) (*mongo.Client, *mongo.Database, error) {
	if cfg.URI == "" {
		return nil, nil, errors.New("mongodb URI is required")
	}
	if cfg.DatabaseName == "" {
		cfg.DatabaseName = "khata_erp"
	}
	if !cfg.CSFLEEnabled && os.Getenv("MONGODB_CSFLE_ENABLED") == "true" {
		cfg.CSFLEEnabled = true
	}
	if cfg.CSFLEKeyVaultNamespace == "" {
		cfg.CSFLEKeyVaultNamespace = os.Getenv("MONGODB_CSFLE_KEY_VAULT_NS")
	}
	if cfg.CSFLEKMSProvider == "" {
		cfg.CSFLEKMSProvider = os.Getenv("MONGODB_CSFLE_KMS_PROVIDER")
	}
	if cfg.CSFLEMasterKeyB64 == "" {
		cfg.CSFLEMasterKeyB64 = os.Getenv("MONGODB_CSFLE_LOCAL_KEY_B64")
	}
	if cfg.CSFLECryptSharedLibPath == "" {
		cfg.CSFLECryptSharedLibPath = os.Getenv("MONGODB_CSFLE_CRYPT_SHARED_LIB_PATH")
	}
	timeout := time.Duration(cfg.ConnectTimeoutS) * time.Second
	if timeout <= 0 {
		timeout = 10 * time.Second
	}
	cctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	opts := options.Client().ApplyURI(cfg.URI)
	if cfg.MaxPoolSize > 0 {
		opts.SetMaxPoolSize(cfg.MaxPoolSize)
	}
	if cfg.CSFLEEnabled {
		ae, err := BuildAutoEncryptionOptions(cfg)
		if err != nil {
			return nil, nil, err
		}
		opts.SetAutoEncryptionOptions(ae)
	}
	client, err := mongo.Connect(cctx, opts)
	if err != nil {
		return nil, nil, err
	}
	if err := client.Ping(cctx, nil); err != nil {
		_ = client.Disconnect(context.Background())
		return nil, nil, err
	}
	return client, client.Database(cfg.DatabaseName), nil
}

// BuildAutoEncryptionOptions builds MongoDB CSFLE options supporting GCP KMS and local CMK modes.
func BuildAutoEncryptionOptions(cfg AtlasPSCConfig) (*options.AutoEncryptionOptions, error) {
	kvNS := cfg.CSFLEKeyVaultNamespace
	if kvNS == "" {
		kvNS = "encryption.__keyVault"
	}
	provider := cfg.CSFLEKMSProvider
	if provider == "" {
		provider = "gcp"
	}
	kmsProviders := make(map[string]map[string]any)
	switch provider {
	case "gcp":
		kmsProviders["gcp"] = map[string]any{}
	case "local":
		raw, err := base64.StdEncoding.DecodeString(cfg.CSFLEMasterKeyB64)
		if err != nil || len(raw) != 96 {
			return nil, errors.New("csfle local master key must be base64-encoded 96 bytes")
		}
		kmsProviders["local"] = map[string]any{"key": raw}
	default:
		return nil, fmt.Errorf("unsupported csfle kms provider: %s", provider)
	}
	ae := options.AutoEncryption().
		SetKeyVaultNamespace(kvNS).
		SetKmsProviders(kmsProviders)
	if cfg.CSFLECryptSharedLibPath != "" {
		ae.SetExtraOptions(map[string]any{"cryptSharedLibPath": cfg.CSFLECryptSharedLibPath})
	}
	return ae, nil
}

// MongoTxRunner executes callbacks inside a MongoDB multi-document ACID transaction.
type MongoTxRunner struct {
	Client *mongo.Client
}

func NewMongoTxRunner(client *mongo.Client) *MongoTxRunner {
	return &MongoTxRunner{Client: client}
}

func (r *MongoTxRunner) WithTransaction(ctx context.Context, fn func(ctx context.Context) error) error {
	sess, err := r.Client.StartSession()
	if err != nil {
		return err
	}
	defer sess.EndSession(ctx)

	_, err = sess.WithTransaction(ctx, func(sc mongo.SessionContext) (any, error) {
		return nil, fn(sc)
	})
	return err
}

// MongoSequenceGenerator issues atomic gap-safe sequential doc numbers via `sequences`.
type MongoSequenceGenerator struct {
	col *mongo.Collection
}

func NewMongoSequenceGenerator(database *mongo.Database) *MongoSequenceGenerator {
	return &MongoSequenceGenerator{col: database.Collection("sequences")}
}

func (g *MongoSequenceGenerator) NextDocNumber(ctx context.Context, tenantID, docType, fiscalYear string) (string, error) {
	if tenantID == "" || docType == "" {
		return "", ErrUnscopedQuery
	}
	if fiscalYear == "" {
		fiscalYear = FiscalYearIndia(time.Now().UTC())
	}
	id := tenantID + ":" + docType + ":" + fiscalYear
	var res struct {
		Seq int64 `bson:"seq"`
	}
	opts := options.FindOneAndUpdate().SetUpsert(true).SetReturnDocument(options.After)
	err := g.col.FindOneAndUpdate(ctx, bson.M{"_id": id}, bson.M{"$inc": bson.M{"seq": 1}}, opts).Decode(&res)
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("%s/%s/%06d", docType, fiscalYear, res.Seq), nil
}

// MongoIdempotencyStore persists idempotency keys in MongoDB with a 24h TTL index.
type MongoIdempotencyStore struct {
	col *mongo.Collection
}

func NewMongoIdempotencyStore(database *mongo.Database) *MongoIdempotencyStore {
	return &MongoIdempotencyStore{col: database.Collection("idempotency_keys")}
}

type mongoIdemDoc struct {
	ID         string    `bson:"_id"`
	TenantID   string    `bson:"tenant_id"`
	Key        string    `bson:"key"`
	StatusCode int       `bson:"status_code"`
	Body       []byte    `bson:"body"`
	CreatedAt  time.Time `bson:"created_at"`
}

func (s *MongoIdempotencyStore) Get(ctx context.Context, tenantID, key string) (idempotency.Record, bool, error) {
	var doc mongoIdemDoc
	err := s.col.FindOne(ctx, bson.M{"_id": tenantID + ":" + key, "tenant_id": tenantID}).Decode(&doc)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return idempotency.Record{}, false, nil
	}
	if err != nil {
		return idempotency.Record{}, false, err
	}
	return idempotency.Record{
		TenantID:   doc.TenantID,
		Key:        doc.Key,
		StatusCode: doc.StatusCode,
		Body:       doc.Body,
		CreatedAt:  doc.CreatedAt,
	}, true, nil
}

func (s *MongoIdempotencyStore) Save(ctx context.Context, rec idempotency.Record) error {
	doc := mongoIdemDoc{
		ID:         rec.TenantID + ":" + rec.Key,
		TenantID:   rec.TenantID,
		Key:        rec.Key,
		StatusCode: rec.StatusCode,
		Body:       rec.Body,
		CreatedAt:  rec.CreatedAt,
	}
	_, err := s.col.UpdateByID(ctx, doc.ID, bson.M{"$setOnInsert": doc}, options.Update().SetUpsert(true))
	return err
}

// MongoOutboxStore persists transactional outbox events in MongoDB (`outbox_events`).
type MongoOutboxStore struct {
	col    *mongo.Collection
	cipher *auth.DataCipher
}

func NewMongoOutboxStore(database *mongo.Database) *MongoOutboxStore {
	return &MongoOutboxStore{col: database.Collection("outbox_events")}
}

// NewMongoOutboxStoreWithCipher persists outbox events with encrypted Payload blobs at rest.
func NewMongoOutboxStoreWithCipher(database *mongo.Database, cipher *auth.DataCipher) *MongoOutboxStore {
	return &MongoOutboxStore{col: database.Collection("outbox_events"), cipher: cipher}
}

func (s *MongoOutboxStore) Append(ctx context.Context, evt outbox.Event) error {
	if evt.Status == "" {
		evt.Status = outbox.StatusPending
	}
	enc := evt
	if s.cipher != nil && s.cipher.Enabled() && len(evt.Payload) > 0 && !auth.IsEncrypted(string(evt.Payload)) {
		cipherText, err := s.cipher.EncryptString(string(evt.Payload))
		if err != nil {
			return err
		}
		enc.Payload = []byte(cipherText)
	}
	_, err := s.col.InsertOne(ctx, enc)
	return err
}

func (s *MongoOutboxStore) ListPending(ctx context.Context, limit int) ([]outbox.Event, error) {
	now := time.Now().UTC()
	opts := options.Find().SetSort(bson.D{{Key: "created_at", Value: 1}})
	if limit > 0 {
		opts.SetLimit(int64(limit))
	}
	filter := bson.M{
		"status": outbox.StatusPending,
		"$or": []bson.M{
			{"next_retry_at": bson.M{"$exists": false}},
			{"next_retry_at": nil},
			{"next_retry_at": bson.M{"$lte": now}},
		},
	}
	cur, err := s.col.Find(ctx, filter, opts)
	if err != nil {
		return nil, err
	}
	defer func() { _ = cur.Close(ctx) }()
	var out []outbox.Event
	if err := cur.All(ctx, &out); err != nil {
		return nil, err
	}
	if s.cipher != nil && s.cipher.Enabled() {
		for i := range out {
			if len(out[i].Payload) > 0 && auth.IsEncrypted(string(out[i].Payload)) {
				plain, err := s.cipher.DecryptString(string(out[i].Payload))
				if err != nil {
					return nil, err
				}
				out[i].Payload = []byte(plain)
			}
		}
	}
	return out, nil
}

func (s *MongoOutboxStore) MarkPublished(ctx context.Context, eventID string) error {
	now := time.Now().UTC()
	res, err := s.col.UpdateByID(ctx, eventID, bson.M{
		"$set": bson.M{"status": outbox.StatusPublished, "published_at": now},
		"$inc": bson.M{"attempts": 1},
	})
	if err != nil {
		return err
	}
	if res.MatchedCount == 0 {
		return outbox.ErrNotFound
	}
	return nil
}

func (s *MongoOutboxStore) MarkFailed(ctx context.Context, eventID, errMsg string) error {
	var curDoc outbox.Event
	if err := s.col.FindOne(ctx, bson.M{"_id": eventID}).Decode(&curDoc); err != nil {
		if errors.Is(err, mongo.ErrNoDocuments) {
			return outbox.ErrNotFound
		}
		return err
	}
	attempts := curDoc.Attempts + 1
	status := outbox.StatusPending
	var nextRetry *time.Time
	if attempts >= outbox.MaxDeliveryAttempts {
		status = outbox.StatusFailed
	} else {
		t := time.Now().UTC().Add(outbox.RetryBackoff(attempts))
		nextRetry = &t
	}
	res, err := s.col.UpdateByID(ctx, eventID, bson.M{
		"$set": bson.M{
			"status":        status,
			"last_error":    errMsg,
			"attempts":      attempts,
			"next_retry_at": nextRetry,
		},
	})
	if err != nil {
		return err
	}
	if res.MatchedCount == 0 {
		return outbox.ErrNotFound
	}
	return nil
}

func (s *MongoOutboxStore) CountPendingBefore(ctx context.Context, tenantID string, cutoffUTC time.Time) (int, error) {
	n, err := s.col.CountDocuments(ctx, bson.M{
		"tenant_id":  tenantID,
		"status":     outbox.StatusPending,
		"created_at": bson.M{"$lte": cutoffUTC},
	})
	return int(n), err
}

// EnsureCoreIndexes creates mandatory tenant-scoped unique & TTL indexes idempotently.
func EnsureCoreIndexes(ctx context.Context, db *mongo.Database) error {
	specs := []struct {
		col   string
		model mongo.IndexModel
	}{
		{"tenants", mongo.IndexModel{Keys: bson.D{{Key: "tenant_code", Value: 1}}, Options: options.Index().SetUnique(true)}},
		{"tenants", mongo.IndexModel{Keys: bson.D{{Key: "custom_domain", Value: 1}}, Options: options.Index().SetUnique(true).SetSparse(true)}},
		{"branches", mongo.IndexModel{Keys: bson.D{{Key: "tenant_id", Value: 1}, {Key: "code", Value: 1}}, Options: options.Index().SetUnique(true)}},
		{"users", mongo.IndexModel{Keys: bson.D{{Key: "email", Value: 1}}, Options: options.Index().SetUnique(true).SetSparse(true)}},
		{"users", mongo.IndexModel{Keys: bson.D{{Key: "phone", Value: 1}}, Options: options.Index().SetUnique(true).SetSparse(true)}},
		{"users", mongo.IndexModel{Keys: bson.D{{Key: "email_hash", Value: 1}}, Options: options.Index().SetSparse(true)}},
		{"users", mongo.IndexModel{Keys: bson.D{{Key: "phone_hash", Value: 1}}, Options: options.Index().SetSparse(true)}},
		{"refresh_tokens", mongo.IndexModel{Keys: bson.D{{Key: "token_hash", Value: 1}}, Options: options.Index().SetUnique(true)}},
		{"refresh_tokens", mongo.IndexModel{Keys: bson.D{{Key: "expires_at", Value: 1}}, Options: options.Index().SetExpireAfterSeconds(0)}},
		{"tenant_memberships", mongo.IndexModel{Keys: bson.D{{Key: "user_id", Value: 1}, {Key: "tenant_id", Value: 1}}, Options: options.Index().SetUnique(true)}},
		{"roles", mongo.IndexModel{Keys: bson.D{{Key: "tenant_id", Value: 1}, {Key: "name", Value: 1}}, Options: options.Index().SetUnique(true)}},
		{"items", mongo.IndexModel{Keys: bson.D{{Key: "tenant_id", Value: 1}, {Key: "branch_id", Value: 1}, {Key: "sku", Value: 1}}, Options: options.Index().SetUnique(true)}},
		{"items", mongo.IndexModel{Keys: bson.D{{Key: "tenant_id", Value: 1}, {Key: "barcode", Value: 1}}, Options: options.Index().SetSparse(true)}},
		{"stock_transfers", mongo.IndexModel{Keys: bson.D{{Key: "tenant_id", Value: 1}, {Key: "doc_number", Value: 1}}, Options: options.Index().SetUnique(true)}},
		{"stock_transfers", mongo.IndexModel{Keys: bson.D{{Key: "tenant_id", Value: 1}, {Key: "created_at", Value: -1}}}},
		{"stock_movements", mongo.IndexModel{Keys: bson.D{{Key: "tenant_id", Value: 1}, {Key: "item_id", Value: 1}, {Key: "created_at", Value: -1}}}},
		{"stock_reservations", mongo.IndexModel{Keys: bson.D{{Key: "tenant_id", Value: 1}, {Key: "txn_id", Value: 1}}, Options: options.Index().SetUnique(true)}},
		{"stock_reservations", mongo.IndexModel{Keys: bson.D{{Key: "status", Value: 1}, {Key: "expires_at", Value: 1}}}},
		{"suppliers", mongo.IndexModel{Keys: bson.D{{Key: "tenant_id", Value: 1}, {Key: "phone_hash", Value: 1}}, Options: options.Index().SetSparse(true)}},
		{"purchase_bills", mongo.IndexModel{Keys: bson.D{{Key: "tenant_id", Value: 1}, {Key: "doc_number", Value: 1}}, Options: options.Index().SetUnique(true)}},
		{"customers", mongo.IndexModel{Keys: bson.D{{Key: "tenant_id", Value: 1}, {Key: "phone", Value: 1}}, Options: options.Index().SetUnique(true)}},
		{"customers", mongo.IndexModel{Keys: bson.D{{Key: "tenant_id", Value: 1}, {Key: "phone_hash", Value: 1}}, Options: options.Index().SetUnique(true).SetSparse(true)}},
		{"customers", mongo.IndexModel{Keys: bson.D{{Key: "tenant_id", Value: 1}, {Key: "phone_search_tokens", Value: 1}}}},
		{"customer_orders", mongo.IndexModel{Keys: bson.D{{Key: "tenant_id", Value: 1}, {Key: "created_at", Value: -1}}}},
		{"customer_orders", mongo.IndexModel{Keys: bson.D{{Key: "customer_user_id", Value: 1}, {Key: "created_at", Value: -1}}}},
		{"khata_entries", mongo.IndexModel{Keys: bson.D{{Key: "tenant_id", Value: 1}, {Key: "customer_id", Value: 1}, {Key: "created_at", Value: 1}}}},
		{"khata_entries", mongo.IndexModel{Keys: bson.D{{Key: "tenant_id", Value: 1}, {Key: "txn_id", Value: 1}, {Key: "source_type", Value: 1}}}},
		{"sales_invoices", mongo.IndexModel{Keys: bson.D{{Key: "tenant_id", Value: 1}, {Key: "invoice_number", Value: 1}}, Options: options.Index().SetUnique(true)}},
		{"sales_invoices", mongo.IndexModel{Keys: bson.D{{Key: "tenant_id", Value: 1}, {Key: "txn_id", Value: 1}}, Options: options.Index().SetUnique(true)}},
		{"sales_returns", mongo.IndexModel{Keys: bson.D{{Key: "tenant_id", Value: 1}, {Key: "credit_note_number", Value: 1}}, Options: options.Index().SetUnique(true)}},
		{"sale_sagas", mongo.IndexModel{Keys: bson.D{{Key: "tenant_id", Value: 1}, {Key: "txn_id", Value: 1}}, Options: options.Index().SetUnique(true)}},
		{"sale_sagas", mongo.IndexModel{Keys: bson.D{{Key: "state", Value: 1}, {Key: "updated_at", Value: 1}}}},
		{"cash_shifts", mongo.IndexModel{Keys: bson.D{{Key: "tenant_id", Value: 1}, {Key: "cashier_id", Value: 1}, {Key: "status", Value: 1}}}},
		{"expenses", mongo.IndexModel{Keys: bson.D{{Key: "tenant_id", Value: 1}, {Key: "branch_id", Value: 1}, {Key: "business_date", Value: 1}}}},
		{"offline_conflicts", mongo.IndexModel{Keys: bson.D{{Key: "tenant_id", Value: 1}, {Key: "txn_id", Value: 1}}, Options: options.Index().SetUnique(true)}},
		{"daily_eod_snapshots", mongo.IndexModel{Keys: bson.D{{Key: "tenant_id", Value: 1}, {Key: "branch_id", Value: 1}, {Key: "business_date", Value: 1}}, Options: options.Index().SetUnique(true)}},
		{"idempotency_keys", mongo.IndexModel{Keys: bson.D{{Key: "created_at", Value: 1}}, Options: options.Index().SetExpireAfterSeconds(86400)}},
		{"outbox_events", mongo.IndexModel{Keys: bson.D{{Key: "status", Value: 1}, {Key: "next_retry_at", Value: 1}, {Key: "created_at", Value: 1}}}},
		{"audit_logs", mongo.IndexModel{Keys: bson.D{{Key: "tenant_id", Value: 1}, {Key: "timestamp_utc", Value: 1}}}},
		{"notifications", mongo.IndexModel{Keys: bson.D{{Key: "tenant_id", Value: 1}, {Key: "sent_at", Value: -1}}}},
	}
	// Allow multi-branch SKU entries when migrating from legacy single-branch SKU uniqueness.
	_, _ = db.Collection("items").Indexes().DropOne(ctx, "tenant_id_1_sku_1")
	for _, sp := range specs {
		if _, err := db.Collection(sp.col).Indexes().CreateOne(ctx, sp.model); err != nil {
			return err
		}
	}
	return nil
}
