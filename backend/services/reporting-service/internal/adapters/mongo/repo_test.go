package mongoadapter

import (
	"testing"

	"github.com/khata-erp/backend/pkg/auth"
	"github.com/khata-erp/backend/services/reporting-service/internal/domain"
)

func TestRepoEncryption_ReportingFields(t *testing.T) {
	key := []byte("reporting-repo-enc-test-32bytes!")
	c, err := auth.NewDataCipher(key, auth.AlgAES256GCM)
	if err != nil {
		t.Fatalf("NewDataCipher error: %v", err)
	}
	exp := domain.Expense{ExpenseID: "exp_1", Description: "Paid Ganesh Courier +919876543210"}
	sale := domain.ProjectedSale{InvoiceID: "inv_1", CustomerGSTIN: "27AABCU9603R1ZM"}

	if err := c.EncryptFields(&exp.Description, &sale.CustomerGSTIN); err != nil {
		t.Fatalf("EncryptFields error: %v", err)
	}
	if !auth.IsEncrypted(exp.Description) || !auth.IsEncrypted(sale.CustomerGSTIN) {
		t.Fatalf("expected encrypted reporting fields")
	}
	if err := c.DecryptFields(&exp.Description, &sale.CustomerGSTIN); err != nil {
		t.Fatalf("DecryptFields error: %v", err)
	}
	if exp.Description != "Paid Ganesh Courier +919876543210" || sale.CustomerGSTIN != "27AABCU9603R1ZM" {
		t.Fatalf("decrypted reporting mismatch: exp=%+v sale=%+v", exp, sale)
	}
}
