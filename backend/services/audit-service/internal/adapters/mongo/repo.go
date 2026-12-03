package mongoadapter

import (
	"context"
	"errors"

	"github.com/khata-erp/backend/pkg/audit"
	"github.com/khata-erp/backend/services/audit-service/internal/application"
	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/mongo"
	"go.mongodb.org/mongo-driver/mongo/options"
)

type Repo struct {
	col *mongo.Collection
}

func NewRepo(database *mongo.Database) *Repo {
	return &Repo{col: database.Collection("audit_logs")}
}

func (r *Repo) Append(ctx context.Context, evt audit.Event) error {
	_, err := r.col.InsertOne(ctx, evt)
	return err
}

func (r *Repo) LastHash(ctx context.Context, tenantID string) (string, error) {
	var evt audit.Event
	opts := options.FindOne().SetSort(bson.D{{Key: "timestamp_utc", Value: -1}, {Key: "_id", Value: -1}})
	err := r.col.FindOne(ctx, bson.M{"tenant_id": tenantID}, opts).Decode(&evt)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	return evt.IntegrityHash, nil
}

func (r *Repo) Query(ctx context.Context, filter application.AuditFilter) ([]audit.Event, error) {
	q := bson.M{"tenant_id": filter.TenantID}
	if filter.EntityType != "" {
		q["entity_type"] = filter.EntityType
	}
	if filter.TxnID != "" {
		q["txn_id"] = filter.TxnID
	}
	opts := options.Find().SetSort(bson.D{{Key: "timestamp_utc", Value: 1}, {Key: "_id", Value: 1}})
	if filter.Limit > 0 {
		opts.SetLimit(int64(filter.Limit))
	}
	cur, err := r.col.Find(ctx, q, opts)
	if err != nil {
		return nil, err
	}
	defer func() { _ = cur.Close(ctx) }()
	var out []audit.Event
	if err := cur.All(ctx, &out); err != nil {
		return nil, err
	}
	return out, nil
}
