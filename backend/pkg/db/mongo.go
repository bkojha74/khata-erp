package db

import (
	"context"
	"errors"
	"fmt"
	"time"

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
	col *mongo.Collection
}

func NewMongoOutboxStore(database *mongo.Database) *MongoOutboxStore {
	return &MongoOutboxStore{col: database.Collection("outbox_events")}
}

func (s *MongoOutboxStore) Append(ctx context.Context, evt outbox.Event) error {
	if evt.Status == "" {
		evt.Status = outbox.StatusPending
	}
	_, err := s.col.InsertOne(ctx, evt)
	return err
}

func (s *MongoOutboxStore) ListPending(ctx context.Context, limit int) ([]outbox.Event, error) {
	opts := options.Find().SetSort(bson.D{{Key: "created_at", Value: 1}})
	if limit > 0 {
		opts.SetLimit(int64(limit))
	}
	cur, err := s.col.Find(ctx, bson.M{"status": outbox.StatusPending}, opts)
	if err != nil {
		return nil, err
	}
	defer func() { _ = cur.Close(ctx) }()
	var out []outbox.Event
	if err := cur.All(ctx, &out); err != nil {
		return nil, err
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
	res, err := s.col.UpdateByID(ctx, eventID, bson.M{
		"$set": bson.M{"status": outbox.StatusFailed, "last_error": errMsg},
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
		{"items", mongo.IndexModel{Keys: bson.D{{Key: "tenant_id", Value: 1}, {Key: "sku", Value: 1}}, Options: options.Index().SetUnique(true)}},
		{"customers", mongo.IndexModel{Keys: bson.D{{Key: "tenant_id", Value: 1}, {Key: "phone", Value: 1}}, Options: options.Index().SetUnique(true)}},
		{"sales_invoices", mongo.IndexModel{Keys: bson.D{{Key: "tenant_id", Value: 1}, {Key: "invoice_number", Value: 1}}, Options: options.Index().SetUnique(true)}},
		{"sales_invoices", mongo.IndexModel{Keys: bson.D{{Key: "tenant_id", Value: 1}, {Key: "txn_id", Value: 1}}, Options: options.Index().SetUnique(true)}},
		{"daily_eod_snapshots", mongo.IndexModel{Keys: bson.D{{Key: "tenant_id", Value: 1}, {Key: "branch_id", Value: 1}, {Key: "business_date", Value: 1}}, Options: options.Index().SetUnique(true)}},
		{"idempotency_keys", mongo.IndexModel{Keys: bson.D{{Key: "created_at", Value: 1}}, Options: options.Index().SetExpireAfterSeconds(86400)}},
		{"outbox_events", mongo.IndexModel{Keys: bson.D{{Key: "status", Value: 1}, {Key: "created_at", Value: 1}}}},
		{"audit_logs", mongo.IndexModel{Keys: bson.D{{Key: "tenant_id", Value: 1}, {Key: "timestamp_utc", Value: 1}}}},
	}
	for _, sp := range specs {
		if _, err := db.Collection(sp.col).Indexes().CreateOne(ctx, sp.model); err != nil {
			return err
		}
	}
	return nil
}
