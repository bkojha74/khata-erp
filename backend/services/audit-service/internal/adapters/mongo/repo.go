package mongoadapter

import (
	"context"
	"errors"

	"github.com/khata-erp/backend/pkg/audit"
	"github.com/khata-erp/backend/pkg/auth"
	"github.com/khata-erp/backend/services/audit-service/internal/application"
	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/bson/primitive"
	"go.mongodb.org/mongo-driver/mongo"
	"go.mongodb.org/mongo-driver/mongo/options"
)

func normalizeBSONValue(v any) any {
	switch x := v.(type) {
	case bson.D:
		m := make(map[string]any, len(x))
		for _, elem := range x {
			m[elem.Key] = normalizeBSONValue(elem.Value)
		}
		return m
	case bson.A:
		arr := make([]any, len(x))
		for i, item := range x {
			arr[i] = normalizeBSONValue(item)
		}
		return arr
	case primitive.DateTime:
		return x.Time().UTC()
	case map[string]any:
		m := make(map[string]any, len(x))
		for k, val := range x {
			m[k] = normalizeBSONValue(val)
		}
		return m
	case []any:
		arr := make([]any, len(x))
		for i, item := range x {
			arr[i] = normalizeBSONValue(item)
		}
		return arr
	default:
		return v
	}
}

type Repo struct {
	col           *mongo.Collection
	notifications *mongo.Collection
	cipher        *auth.DataCipher
}

func NewRepo(database *mongo.Database) *Repo {
	return &Repo{
		col:           database.Collection("audit_logs"),
		notifications: database.Collection("notifications"),
	}
}

func NewRepoWithCipher(database *mongo.Database, cipher *auth.DataCipher) *Repo {
	r := NewRepo(database)
	r.cipher = cipher
	return r
}

func (r *Repo) Append(ctx context.Context, evt audit.Event) error {
	enc := evt
	if r.cipher != nil && r.cipher.Enabled() {
		if err := r.cipher.EncryptFields(&enc.IPAddress, &enc.UserAgent, &enc.DeviceID); err != nil {
			return err
		}
		var err error
		if enc.BeforeState, err = r.cipher.EncryptAny(evt.BeforeState); err != nil {
			return err
		}
		if enc.AfterState, err = r.cipher.EncryptAny(evt.AfterState); err != nil {
			return err
		}
	}
	_, err := r.col.InsertOne(ctx, enc)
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

func (r *Repo) DistinctTenants(ctx context.Context) ([]string, error) {
	vals, err := r.col.Distinct(ctx, "tenant_id", bson.M{})
	if err != nil {
		return nil, err
	}
	out := make([]string, 0, len(vals))
	for _, v := range vals {
		if s, ok := v.(string); ok && s != "" {
			out = append(out, s)
		}
	}
	return out, nil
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
	for i := range out {
		out[i].TimestampUTC = out[i].TimestampUTC.UTC()
		if r.cipher != nil && r.cipher.Enabled() {
			if err := r.cipher.DecryptFields(&out[i].IPAddress, &out[i].UserAgent, &out[i].DeviceID); err != nil {
				return nil, err
			}
			var err error
			if out[i].BeforeState, err = r.cipher.DecryptAny(out[i].BeforeState); err != nil {
				return nil, err
			}
			if out[i].AfterState, err = r.cipher.DecryptAny(out[i].AfterState); err != nil {
				return nil, err
			}
		}
		out[i].BeforeState = normalizeBSONValue(out[i].BeforeState)
		out[i].AfterState = normalizeBSONValue(out[i].AfterState)
	}
	return out, nil
}

func (r *Repo) SaveNotification(ctx context.Context, rec application.NotificationReceipt) error {
	enc := rec
	if err := r.cipher.EncryptFields(&enc.Recipient, &enc.Message, &enc.ErrorMessage); err != nil {
		return err
	}
	_, err := r.notifications.InsertOne(ctx, enc)
	return err
}

func (r *Repo) ListNotifications(ctx context.Context, tenantID, channel string, limit int) ([]application.NotificationReceipt, error) {
	q := bson.M{"tenant_id": tenantID}
	if channel != "" {
		q["channel"] = channel
	}
	opts := options.Find().SetSort(bson.D{{Key: "sent_at", Value: -1}, {Key: "_id", Value: -1}})
	if limit > 0 {
		opts.SetLimit(int64(limit))
	}
	cur, err := r.notifications.Find(ctx, q, opts)
	if err != nil {
		return nil, err
	}
	defer func() { _ = cur.Close(ctx) }()
	var out []application.NotificationReceipt
	if err := cur.All(ctx, &out); err != nil {
		return nil, err
	}
	for i := range out {
		if err := r.cipher.DecryptFields(&out[i].Recipient, &out[i].Message, &out[i].ErrorMessage); err != nil {
			return nil, err
		}
	}
	return out, nil
}
