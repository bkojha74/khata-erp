package mongoadapter

import (
	"context"
	"errors"
	"time"

	"github.com/khata-erp/backend/pkg/auth"
	"github.com/khata-erp/backend/services/inventory-service/internal/application"
	"github.com/khata-erp/backend/services/inventory-service/internal/domain"
	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/mongo"
	"go.mongodb.org/mongo-driver/mongo/options"
)

type Repo struct {
	items        *mongo.Collection
	movements    *mongo.Collection
	reservations *mongo.Collection
	suppliers    *mongo.Collection
	bills        *mongo.Collection
	transfers    *mongo.Collection
	tenants      *mongo.Collection
	blindKey     []byte
	cipher       *auth.DataCipher
}

func NewRepo(database *mongo.Database) *Repo {
	return &Repo{
		items:        database.Collection("items"),
		movements:    database.Collection("stock_movements"),
		reservations: database.Collection("stock_reservations"),
		suppliers:    database.Collection("suppliers"),
		bills:        database.Collection("purchase_bills"),
		transfers:    database.Collection("stock_transfers"),
		tenants:      database.Collection("tenants"),
	}
}

func NewRepoWithCipher(database *mongo.Database, blindKey []byte, cipher *auth.DataCipher) *Repo {
	r := NewRepo(database)
	r.blindKey = blindKey
	r.cipher = cipher
	return r
}

func (r *Repo) SaveItem(ctx context.Context, item domain.Item) error {
	enc := item
	if err := r.cipher.EncryptFields(&enc.ImageURL); err != nil {
		return err
	}
	_, err := r.items.ReplaceOne(ctx, bson.M{"_id": enc.ItemID, "tenant_id": enc.TenantID}, enc, options.Replace().SetUpsert(true))
	return err
}

func (r *Repo) GetItem(ctx context.Context, tenantID, itemID string) (domain.Item, error) {
	var it domain.Item
	err := r.items.FindOne(ctx, bson.M{"_id": itemID, "tenant_id": tenantID}).Decode(&it)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return domain.Item{}, application.ErrItemNotFound
	}
	if err != nil {
		return domain.Item{}, err
	}
	if err := r.cipher.DecryptFields(&it.ImageURL); err != nil {
		return domain.Item{}, err
	}
	return it, nil
}

func (r *Repo) applyBranchFilter(ctx context.Context, q bson.M, tenantID, branchID string) {
	if branchID == "" {
		return
	}
	if branchID == "default" {
		q["$or"] = []bson.M{
			{"branch_id": "default"},
			{"branch_id": ""},
			{"branch_id": bson.M{"$exists": false}},
		}
		return
	}
	var ten struct {
		DefaultBranchID string `bson:"default_branch_id"`
	}
	if r.tenants != nil && r.tenants.FindOne(ctx, bson.M{"_id": tenantID}, options.FindOne().SetProjection(bson.M{"default_branch_id": 1})).Decode(&ten) == nil && ten.DefaultBranchID == branchID {
		q["$or"] = []bson.M{
			{"branch_id": branchID},
			{"branch_id": "default"},
			{"branch_id": ""},
			{"branch_id": bson.M{"$exists": false}},
		}
		return
	}
	q["branch_id"] = branchID
}

func (r *Repo) ListItems(ctx context.Context, tenantID, branchID string) ([]domain.Item, error) {
	q := bson.M{"tenant_id": tenantID}
	r.applyBranchFilter(ctx, q, tenantID, branchID)
	cur, err := r.items.Find(ctx, q)
	if err != nil {
		return nil, err
	}
	defer func() { _ = cur.Close(ctx) }()
	var out []domain.Item
	if err := cur.All(ctx, &out); err != nil {
		return nil, err
	}
	for i := range out {
		if err := r.cipher.DecryptFields(&out[i].ImageURL); err != nil {
			return nil, err
		}
	}
	return out, nil
}

func (r *Repo) AppendMovement(ctx context.Context, mov domain.StockMovement) error {
	_, err := r.movements.InsertOne(ctx, mov)
	return err
}

func (r *Repo) ListMovements(ctx context.Context, tenantID, branchID, itemID string) ([]domain.StockMovement, error) {
	q := bson.M{"tenant_id": tenantID}
	r.applyBranchFilter(ctx, q, tenantID, branchID)
	if itemID != "" {
		q["item_id"] = itemID
	}
	cur, err := r.movements.Find(ctx, q, options.Find().SetSort(bson.D{{Key: "created_at", Value: -1}}))
	if err != nil {
		return nil, err
	}
	defer func() { _ = cur.Close(ctx) }()
	var out []domain.StockMovement
	return out, cur.All(ctx, &out)
}

func (r *Repo) SaveReservation(ctx context.Context, res domain.StockReservation) error {
	_, err := r.reservations.ReplaceOne(ctx, bson.M{"tenant_id": res.TenantID, "txn_id": res.TxnID}, res, options.Replace().SetUpsert(true))
	return err
}

func (r *Repo) GetReservationByTxn(ctx context.Context, tenantID, txnID string) (domain.StockReservation, error) {
	var res domain.StockReservation
	err := r.reservations.FindOne(ctx, bson.M{"tenant_id": tenantID, "txn_id": txnID}).Decode(&res)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return domain.StockReservation{}, application.ErrReservationNotFound
	}
	return res, err
}

func (r *Repo) SaveSupplier(ctx context.Context, s domain.Supplier) error {
	enc := s
	if len(r.blindKey) > 0 && enc.Phone != "" && !auth.IsEncrypted(enc.Phone) && enc.PhoneHash == "" {
		enc.PhoneHash = auth.BlindIndexHMAC(r.blindKey, enc.Phone)
	}
	if err := r.cipher.EncryptFields(&enc.Name, &enc.Phone, &enc.GSTIN); err != nil {
		return err
	}
	_, err := r.suppliers.ReplaceOne(ctx, bson.M{"_id": enc.SupplierID, "tenant_id": enc.TenantID}, enc, options.Replace().SetUpsert(true))
	return err
}

func (r *Repo) GetSupplier(ctx context.Context, tenantID, supplierID string) (domain.Supplier, error) {
	var s domain.Supplier
	err := r.suppliers.FindOne(ctx, bson.M{"_id": supplierID, "tenant_id": tenantID}).Decode(&s)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return domain.Supplier{}, application.ErrSupplierNotFound
	}
	if err != nil {
		return domain.Supplier{}, err
	}
	if err := r.cipher.DecryptFields(&s.Name, &s.Phone, &s.GSTIN); err != nil {
		return domain.Supplier{}, err
	}
	return s, nil
}

func (r *Repo) ListSuppliers(ctx context.Context, tenantID string) ([]domain.Supplier, error) {
	cur, err := r.suppliers.Find(ctx, bson.M{"tenant_id": tenantID})
	if err != nil {
		return nil, err
	}
	defer func() { _ = cur.Close(ctx) }()
	var out []domain.Supplier
	if err := cur.All(ctx, &out); err != nil {
		return nil, err
	}
	for i := range out {
		if err := r.cipher.DecryptFields(&out[i].Name, &out[i].Phone, &out[i].GSTIN); err != nil {
			return nil, err
		}
	}
	return out, nil
}

func (r *Repo) SavePurchaseBill(ctx context.Context, bill domain.PurchaseBill) error {
	_, err := r.bills.InsertOne(ctx, bill)
	return err
}

func (r *Repo) ListPurchaseBills(ctx context.Context, tenantID, branchID, businessDate string) ([]domain.PurchaseBill, error) {
	q := bson.M{"tenant_id": tenantID}
	r.applyBranchFilter(ctx, q, tenantID, branchID)
	if businessDate != "" {
		q["business_date"] = businessDate
	}
	cur, err := r.bills.Find(ctx, q, options.Find().SetSort(bson.D{{Key: "created_at", Value: -1}}))
	if err != nil {
		return nil, err
	}
	defer func() { _ = cur.Close(ctx) }()
	var out []domain.PurchaseBill
	return out, cur.All(ctx, &out)
}

func (r *Repo) ListExpiredReservations(ctx context.Context, before time.Time) ([]domain.StockReservation, error) {
	cur, err := r.reservations.Find(ctx, bson.M{
		"status":     domain.ResReserved,
		"expires_at": bson.M{"$lt": before},
	})
	if err != nil {
		return nil, err
	}
	defer func() { _ = cur.Close(ctx) }()
	var out []domain.StockReservation
	return out, cur.All(ctx, &out)
}

func (r *Repo) SaveTransfer(ctx context.Context, tr domain.StockTransfer) error {
	_, err := r.transfers.ReplaceOne(ctx, bson.M{"_id": tr.TransferID, "tenant_id": tr.TenantID}, tr, options.Replace().SetUpsert(true))
	return err
}

func (r *Repo) GetTransfer(ctx context.Context, tenantID, transferID string) (domain.StockTransfer, error) {
	var tr domain.StockTransfer
	err := r.transfers.FindOne(ctx, bson.M{"_id": transferID, "tenant_id": tenantID}).Decode(&tr)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return domain.StockTransfer{}, application.ErrTransferNotFound
	}
	return tr, err
}

func (r *Repo) ListTransfers(ctx context.Context, tenantID, branchID, status string) ([]domain.StockTransfer, error) {
	q := bson.M{"tenant_id": tenantID}
	if branchID != "" && branchID != "default" {
		q["$or"] = []bson.M{
			{"from_branch_id": branchID},
			{"to_branch_id": branchID},
		}
	}
	if status != "" {
		q["status"] = status
	}
	cur, err := r.transfers.Find(ctx, q, options.Find().SetSort(bson.D{{Key: "created_at", Value: -1}}))
	if err != nil {
		return nil, err
	}
	defer func() { _ = cur.Close(ctx) }()
	var out []domain.StockTransfer
	return out, cur.All(ctx, &out)
}
