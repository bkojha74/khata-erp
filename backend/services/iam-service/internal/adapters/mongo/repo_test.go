package mongoadapter

import (
	"strings"
	"testing"

	"github.com/khata-erp/backend/pkg/auth"
	"github.com/khata-erp/backend/services/iam-service/internal/domain"
)

func TestRepoEncryption_UserAndMembership(t *testing.T) {
	key := []byte("iam-repo-encryption-test-key-32b!")
	c, err := auth.NewDataCipher(key, auth.AlgChaCha20Poly1305)
	if err != nil {
		t.Fatalf("NewDataCipher error: %v", err)
	}
	r := &Repo{blindKey: key, cipher: c}

	orig := domain.User{
		UserID:         "usr_1",
		Name:           "Ravi Verma",
		Email:          "ravi@sharma.in",
		Phone:          "+919876543210",
		VerifiedPhones: []string{"+919876543210"},
		PostalCode:     "400001",
		City:           "Mumbai",
		Address:        "12 MG Road, Fort",
	}
	enc, err := r.encryptUser(orig)
	if err != nil {
		t.Fatalf("encryptUser error: %v", err)
	}
	for _, val := range []string{enc.Name, enc.Email, enc.Phone, enc.VerifiedPhones[0], enc.PostalCode, enc.City, enc.Address} {
		if !strings.HasPrefix(val, "enc:chacha20-poly1305:v1:") {
			t.Fatalf("expected encrypted field prefix, got %q", val)
		}
	}
	if enc.EmailHash == "" || enc.PhoneHash == "" || len(enc.PhoneSearchTokens) == 0 {
		t.Fatalf("expected blind indexes populated alongside ciphertext")
	}

	if err := r.decryptUser(&enc); err != nil {
		t.Fatalf("decryptUser error: %v", err)
	}
	if enc.Name != orig.Name || enc.Email != orig.Email || enc.Phone != orig.Phone ||
		len(enc.VerifiedPhones) != 1 || enc.VerifiedPhones[0] != orig.VerifiedPhones[0] ||
		enc.PostalCode != orig.PostalCode || enc.City != orig.City || enc.Address != orig.Address {
		t.Fatalf("decrypted user mismatch: got %+v want %+v", enc, orig)
	}

	mem := domain.TenantMembership{TenantID: "ten_1", UserID: "usr_1", Email: "ravi@sharma.in", Phone: "+919876543210"}
	encMem, err := r.encryptMembership(mem)
	if err != nil || encMem.Email == mem.Email || encMem.Phone == mem.Phone {
		t.Fatalf("expected encrypted membership contact fields, got %+v err=%v", encMem, err)
	}
	if err := r.decryptMembership(&encMem); err != nil || encMem.Email != mem.Email || encMem.Phone != mem.Phone {
		t.Fatalf("decrypted membership mismatch: %+v err=%v", encMem, err)
	}
}
