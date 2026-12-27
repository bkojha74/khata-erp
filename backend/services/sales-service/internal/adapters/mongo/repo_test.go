package mongoadapter

import (
	"testing"

	"github.com/khata-erp/backend/pkg/auth"
	"github.com/khata-erp/backend/services/sales-service/internal/domain"
)

func TestRepoEncryption_OrderFields(t *testing.T) {
	key := []byte("sales-repo-enc-test-key-32bytes!")
	c, err := auth.NewDataCipher(key, auth.AlgXChaCha20Poly1305)
	if err != nil {
		t.Fatalf("NewDataCipher error: %v", err)
	}
	r := &Repo{cipher: c}
	ord := domain.CustomerOrder{
		OrderID:            "ord_1",
		CustomerName:       "Priya Nair",
		CustomerPhone:      "+919820012345",
		CustomerEmail:      "priya@example.com",
		CustomerPostalCode: "400050",
		DeliveryAddress:    "Flat 302, Bandra West",
		OnlinePaymentRef:   "pay_12345",
		DiscountNotes:      "Loyalty 5%",
		DeliveryNotes:      "Ring bell twice",
	}
	if err := r.cipher.EncryptFields(
		&ord.CustomerName,
		&ord.CustomerPhone,
		&ord.CustomerEmail,
		&ord.CustomerPostalCode,
		&ord.DeliveryAddress,
		&ord.OnlinePaymentRef,
		&ord.DiscountNotes,
		&ord.DeliveryNotes,
	); err != nil {
		t.Fatalf("EncryptFields error: %v", err)
	}
	for _, v := range []string{ord.CustomerName, ord.CustomerPhone, ord.CustomerEmail, ord.DeliveryAddress} {
		if !auth.IsEncrypted(v) {
			t.Fatalf("expected encrypted order field, got %q", v)
		}
	}
	if err := r.decryptOrder(&ord); err != nil {
		t.Fatalf("decryptOrder error: %v", err)
	}
	if ord.CustomerName != "Priya Nair" || ord.DeliveryAddress != "Flat 302, Bandra West" || ord.OnlinePaymentRef != "pay_12345" {
		t.Fatalf("decrypted order mismatch: %+v", ord)
	}
}
