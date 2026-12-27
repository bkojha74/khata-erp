package mongoadapter

import (
	"context"
	"errors"
	"strings"

	"github.com/khata-erp/backend/pkg/auth"
	"github.com/khata-erp/backend/services/tenant-service/internal/application"
	"github.com/khata-erp/backend/services/tenant-service/internal/domain"
	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/mongo"
	"go.mongodb.org/mongo-driver/mongo/options"
)

type Repo struct {
	col            *mongo.Collection
	branches       *mongo.Collection
	platformConfig *mongo.Collection
	cipher         *auth.DataCipher
}

func NewRepo(database *mongo.Database) *Repo {
	return &Repo{
		col:            database.Collection("tenants"),
		branches:       database.Collection("branches"),
		platformConfig: database.Collection("platform_config"),
	}
}

func NewRepoWithCipher(database *mongo.Database, cipher *auth.DataCipher) *Repo {
	r := NewRepo(database)
	r.cipher = cipher
	return r
}

func (r *Repo) encryptTenant(t domain.Tenant) (domain.Tenant, error) {
	if err := r.cipher.EncryptFields(
		&t.TaxProfile.GSTIN,
		&t.TaxProfile.LegalName,
		&t.TaxProfile.PostalCode,
		&t.Branding.LogoLightURL,
		&t.Branding.LogoDarkURL,
		&t.Branding.ShopImageURL,
		&t.Branding.FaviconURL,
		&t.Branding.StampURL,
	); err != nil {
		return domain.Tenant{}, err
	}
	return t, nil
}

func (r *Repo) decryptTenant(t *domain.Tenant) error {
	return r.cipher.DecryptFields(
		&t.TaxProfile.GSTIN,
		&t.TaxProfile.LegalName,
		&t.TaxProfile.PostalCode,
		&t.Branding.LogoLightURL,
		&t.Branding.LogoDarkURL,
		&t.Branding.ShopImageURL,
		&t.Branding.FaviconURL,
		&t.Branding.StampURL,
	)
}

func (r *Repo) encryptBranch(b domain.Branch) (domain.Branch, error) {
	if err := r.cipher.EncryptFields(&b.Address, &b.ManagerName, &b.ManagerEmail); err != nil {
		return domain.Branch{}, err
	}
	return b, nil
}

func (r *Repo) decryptBranch(b *domain.Branch) error {
	return r.cipher.DecryptFields(&b.Address, &b.ManagerName, &b.ManagerEmail)
}

func (r *Repo) Create(ctx context.Context, t domain.Tenant) error {
	enc, err := r.encryptTenant(t)
	if err != nil {
		return err
	}
	_, err = r.col.InsertOne(ctx, enc)
	return err
}

func (r *Repo) GetByID(ctx context.Context, tenantID string) (domain.Tenant, error) {
	var t domain.Tenant
	err := r.col.FindOne(ctx, bson.M{"_id": tenantID}).Decode(&t)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return domain.Tenant{}, application.ErrTenantNotFound
	}
	if err != nil {
		return domain.Tenant{}, err
	}
	if err := r.decryptTenant(&t); err != nil {
		return domain.Tenant{}, err
	}
	return t, nil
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
	if err != nil {
		return domain.Tenant{}, err
	}
	if err := r.decryptTenant(&t); err != nil {
		return domain.Tenant{}, err
	}
	return t, nil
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
	for i := range out {
		if err := r.decryptTenant(&out[i]); err != nil {
			return nil, err
		}
	}
	return out, nil
}

func (r *Repo) Update(ctx context.Context, t domain.Tenant) error {
	enc, err := r.encryptTenant(t)
	if err != nil {
		return err
	}
	res, err := r.col.ReplaceOne(ctx, bson.M{"_id": enc.TenantID}, enc)
	if err != nil {
		return err
	}
	if res.MatchedCount == 0 {
		return application.ErrTenantNotFound
	}
	return nil
}

func (r *Repo) CreateBranch(ctx context.Context, b domain.Branch) error {
	enc, err := r.encryptBranch(b)
	if err != nil {
		return err
	}
	_, err = r.branches.InsertOne(ctx, enc)
	return err
}

func (r *Repo) ListBranches(ctx context.Context, tenantID string) ([]domain.Branch, error) {
	cur, err := r.branches.Find(ctx, bson.M{"tenant_id": tenantID})
	if err != nil {
		return nil, err
	}
	defer func() { _ = cur.Close(ctx) }()
	var out []domain.Branch
	if err := cur.All(ctx, &out); err != nil {
		return nil, err
	}
	for i := range out {
		if err := r.decryptBranch(&out[i]); err != nil {
			return nil, err
		}
	}
	return out, nil
}

func (r *Repo) GetBranch(ctx context.Context, tenantID, branchID string) (domain.Branch, error) {
	var b domain.Branch
	err := r.branches.FindOne(ctx, bson.M{"_id": branchID, "tenant_id": tenantID}).Decode(&b)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return domain.Branch{}, application.ErrBranchNotFound
	}
	if err != nil {
		return domain.Branch{}, err
	}
	if err := r.decryptBranch(&b); err != nil {
		return domain.Branch{}, err
	}
	return b, nil
}

func (r *Repo) UpdateBranch(ctx context.Context, b domain.Branch) error {
	enc, err := r.encryptBranch(b)
	if err != nil {
		return err
	}
	res, err := r.branches.ReplaceOne(ctx, bson.M{"_id": enc.BranchID, "tenant_id": enc.TenantID}, enc)
	if err != nil {
		return err
	}
	if res.MatchedCount == 0 {
		return application.ErrBranchNotFound
	}
	return nil
}

func (r *Repo) GetPlatformConfig(ctx context.Context) (domain.PlatformConfig, error) {
	var cfg domain.PlatformConfig
	err := r.platformConfig.FindOne(ctx, bson.M{"_id": "global"}).Decode(&cfg)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return domain.PlatformConfig{}, application.ErrPlatformConfigNotFound
	}
	return cfg, err
}

func (r *Repo) SavePlatformConfig(ctx context.Context, cfg domain.PlatformConfig) error {
	if cfg.ConfigID == "" {
		cfg.ConfigID = "global"
	}
	_, err := r.platformConfig.ReplaceOne(ctx, bson.M{"_id": cfg.ConfigID}, cfg, options.Replace().SetUpsert(true))
	return err
}
