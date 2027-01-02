package mongoadapter

import (
	"context"
	"errors"
	"os"
	"strings"
	"time"

	"github.com/khata-erp/backend/pkg/auth"
	"github.com/khata-erp/backend/services/iam-service/internal/application"
	"github.com/khata-erp/backend/services/iam-service/internal/domain"
	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/mongo"
	"go.mongodb.org/mongo-driver/mongo/options"
)

type Repo struct {
	users       *mongo.Collection
	memberships *mongo.Collection
	roles       *mongo.Collection
	refresh     *mongo.Collection
	consents    *mongo.Collection
	blindKey    []byte
	cipher      *auth.DataCipher
}

func NewRepo(database *mongo.Database) *Repo {
	return &Repo{
		users:       database.Collection("users"),
		memberships: database.Collection("tenant_memberships"),
		roles:       database.Collection("roles"),
		refresh:     database.Collection("refresh_tokens"),
		consents:    database.Collection("support_consents"),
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

func (r *Repo) encryptUser(u domain.User) (domain.User, error) {
	if len(r.blindKey) > 0 {
		if u.Email != "" && !auth.IsEncrypted(u.Email) && u.EmailHash == "" {
			u.EmailHash = auth.BlindIndexHMAC(r.blindKey, u.Email)
		}
		if u.Phone != "" && !auth.IsEncrypted(u.Phone) {
			if u.PhoneHash == "" {
				u.PhoneHash = auth.BlindIndexHMAC(r.blindKey, u.Phone)
			}
			if len(u.PhoneSearchTokens) == 0 {
				u.PhoneSearchTokens = auth.PhoneSearchTokens(r.blindKey, u.Phone)
			}
		}
	}
	if err := r.cipher.EncryptFields(&u.Name, &u.Email, &u.Phone, &u.PostalCode, &u.City, &u.Address, &u.MFASecretEnc); err != nil {
		return domain.User{}, err
	}
	if len(u.VerifiedPhones) > 0 && r.cipher != nil && r.cipher.Enabled() {
		vp := make([]string, len(u.VerifiedPhones))
		for i, p := range u.VerifiedPhones {
			encP, err := r.cipher.EncryptString(p)
			if err != nil {
				return domain.User{}, err
			}
			vp[i] = encP
		}
		u.VerifiedPhones = vp
	}
	return u, nil
}

func (r *Repo) decryptUser(u *domain.User) error {
	if err := r.cipher.DecryptFields(&u.Name, &u.Email, &u.Phone, &u.PostalCode, &u.City, &u.Address, &u.MFASecretEnc); err != nil {
		return err
	}
	if len(u.VerifiedPhones) > 0 && r.cipher != nil && r.cipher.Enabled() {
		for i := range u.VerifiedPhones {
			decP, err := r.cipher.DecryptString(u.VerifiedPhones[i])
			if err != nil {
				return err
			}
			u.VerifiedPhones[i] = decP
		}
	}
	return nil
}

func (r *Repo) encryptMembership(m domain.TenantMembership) (domain.TenantMembership, error) {
	if err := r.cipher.EncryptFields(&m.Email, &m.Phone); err != nil {
		return domain.TenantMembership{}, err
	}
	return m, nil
}

func (r *Repo) decryptMembership(m *domain.TenantMembership) error {
	return r.cipher.DecryptFields(&m.Email, &m.Phone)
}

func (r *Repo) CreateUser(ctx context.Context, u domain.User) error {
	enc, err := r.encryptUser(u)
	if err != nil {
		return err
	}
	_, err = r.users.InsertOne(ctx, enc)
	return err
}

func (r *Repo) GetUserByIdentifier(ctx context.Context, emailOrPhone string) (domain.User, error) {
	norm := strings.TrimSpace(emailOrPhone)
	clauses := []bson.M{
		{"email": strings.ToLower(norm)},
		{"phone": norm},
	}
	if len(r.blindKey) > 0 {
		h := auth.BlindIndexHMAC(r.blindKey, norm)
		clauses = append(clauses, bson.M{"email_hash": h}, bson.M{"phone_hash": h})
	}
	var u domain.User
	err := r.users.FindOne(ctx, bson.M{"$or": clauses}).Decode(&u)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return domain.User{}, application.ErrUserNotFound
	}
	if err != nil {
		return domain.User{}, err
	}
	if err := r.decryptUser(&u); err != nil {
		return domain.User{}, err
	}
	return u, nil
}

func (r *Repo) GetUserByID(ctx context.Context, userID string) (domain.User, error) {
	var u domain.User
	err := r.users.FindOne(ctx, bson.M{"_id": userID}).Decode(&u)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return domain.User{}, application.ErrUserNotFound
	}
	if err != nil {
		return domain.User{}, err
	}
	if err := r.decryptUser(&u); err != nil {
		return domain.User{}, err
	}
	return u, nil
}

func (r *Repo) UpdateUser(ctx context.Context, u domain.User) error {
	enc, err := r.encryptUser(u)
	if err != nil {
		return err
	}
	_, err = r.users.ReplaceOne(ctx, bson.M{"_id": enc.UserID}, enc)
	return err
}

func (r *Repo) UpsertMembership(ctx context.Context, m domain.TenantMembership) error {
	enc, err := r.encryptMembership(m)
	if err != nil {
		return err
	}
	_, err = r.memberships.ReplaceOne(
		ctx,
		bson.M{"user_id": enc.UserID, "tenant_id": enc.TenantID},
		enc,
		options.Replace().SetUpsert(true),
	)
	return err
}

func (r *Repo) ListMembershipsByUser(ctx context.Context, userID string) ([]domain.TenantMembership, error) {
	cur, err := r.memberships.Find(ctx, bson.M{"user_id": userID})
	if err != nil {
		return nil, err
	}
	defer func() { _ = cur.Close(ctx) }()
	var out []domain.TenantMembership
	if err := cur.All(ctx, &out); err != nil {
		return nil, err
	}
	for i := range out {
		if err := r.decryptMembership(&out[i]); err != nil {
			return nil, err
		}
	}
	return out, nil
}

func (r *Repo) ListMembershipsByTenant(ctx context.Context, tenantID string) ([]domain.TenantMembership, error) {
	cur, err := r.memberships.Find(ctx, bson.M{"tenant_id": tenantID})
	if err != nil {
		return nil, err
	}
	defer func() { _ = cur.Close(ctx) }()
	var out []domain.TenantMembership
	if err := cur.All(ctx, &out); err != nil {
		return nil, err
	}
	for i := range out {
		if err := r.decryptMembership(&out[i]); err != nil {
			return nil, err
		}
	}
	return out, nil
}

func (r *Repo) SaveRole(ctx context.Context, role domain.Role) error {
	_, err := r.roles.ReplaceOne(ctx, bson.M{"_id": role.RoleID, "tenant_id": role.TenantID}, role, options.Replace().SetUpsert(true))
	return err
}

func (r *Repo) GetRole(ctx context.Context, tenantID, roleID string) (domain.Role, error) {
	var role domain.Role
	err := r.roles.FindOne(ctx, bson.M{"_id": roleID, "tenant_id": tenantID}).Decode(&role)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return domain.Role{}, application.ErrRoleNotFound
	}
	return role, err
}

func (r *Repo) ListRolesByTenant(ctx context.Context, tenantID string) ([]domain.Role, error) {
	cur, err := r.roles.Find(ctx, bson.M{"tenant_id": tenantID})
	if err != nil {
		return nil, err
	}
	defer func() { _ = cur.Close(ctx) }()
	var out []domain.Role
	return out, cur.All(ctx, &out)
}

func (r *Repo) SaveRefreshToken(ctx context.Context, rec domain.RefreshTokenRecord) error {
	_, err := r.refresh.InsertOne(ctx, rec)
	return err
}

func (r *Repo) GetRefreshTokenByHash(ctx context.Context, hash string) (domain.RefreshTokenRecord, error) {
	var rec domain.RefreshTokenRecord
	err := r.refresh.FindOne(ctx, bson.M{"token_hash": hash}).Decode(&rec)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return domain.RefreshTokenRecord{}, application.ErrRefreshTokenInvalid
	}
	return rec, err
}

func (r *Repo) MarkRefreshUsed(ctx context.Context, tokenID string) error {
	now := time.Now().UTC()
	res := r.refresh.FindOneAndUpdate(
		ctx,
		bson.M{"_id": tokenID, "revoked_at": nil},
		bson.M{"$set": bson.M{"revoked_at": now}},
	)
	if errors.Is(res.Err(), mongo.ErrNoDocuments) {
		return application.ErrRefreshTokenInvalid
	}
	return res.Err()
}

func (r *Repo) RevokeRefreshFamily(ctx context.Context, familyID string) error {
	now := time.Now().UTC()
	_, err := r.refresh.UpdateMany(ctx, bson.M{"family_id": familyID}, bson.M{"$set": bson.M{"revoked_at": now}})
	return err
}

func (r *Repo) SaveSupportConsent(ctx context.Context, c domain.SupportConsent) error {
	enc := c
	if err := r.cipher.EncryptFields(&enc.Reason); err != nil {
		return err
	}
	_, err := r.consents.ReplaceOne(ctx, bson.M{"_id": enc.ConsentID, "tenant_id": enc.TenantID}, enc, options.Replace().SetUpsert(true))
	return err
}

func (r *Repo) GetSupportConsent(ctx context.Context, consentID string) (domain.SupportConsent, error) {
	var c domain.SupportConsent
	err := r.consents.FindOne(ctx, bson.M{"_id": consentID}).Decode(&c)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return domain.SupportConsent{}, application.ErrSupportConsentInvalid
	}
	if err != nil {
		return domain.SupportConsent{}, err
	}
	if err := r.cipher.DecryptFields(&c.Reason); err != nil {
		return domain.SupportConsent{}, err
	}
	return c, nil
}
