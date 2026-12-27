package mongoadapter

import (
	"context"
	"testing"

	"github.com/khata-erp/backend/pkg/audit"
	"github.com/khata-erp/backend/pkg/auth"
	"github.com/khata-erp/backend/pkg/tenant"
)

func TestRepoEncryption_AuditEventPreservesHashChain(t *testing.T) {
	key := []byte("audit-repo-enc-test-key-32bytes!")
	c, err := auth.NewDataCipher(key, auth.AlgChaCha20Poly1305)
	if err != nil {
		t.Fatalf("NewDataCipher error: %v", err)
	}

	ctx := tenant.WithContext(context.Background(), tenant.SecurityContext{
		TenantID: "ten_1",
		BranchID: "br_1",
		ActorID:  "usr_1",
		RoleName: "TENANT_ADMIN",
		TraceID:  "tr_1",
	})
	evt, err := audit.BuildChainedEvent(ctx, "", "USER_REGISTERED", "user", "usr_1", "txn_1",
		nil, map[string]any{"email": "owner@sharma.in", "phone": "+919876543210"})
	if err != nil {
		t.Fatalf("BuildChainedEvent error: %v", err)
	}
	evt.IPAddress = "203.0.113.10"
	evt.UserAgent = "Mozilla/5.0"
	evt.IntegrityHash = audit.ComputeHash(evt)

	enc := evt
	if err := c.EncryptFields(&enc.IPAddress, &enc.UserAgent, &enc.DeviceID); err != nil {
		t.Fatalf("EncryptFields error: %v", err)
	}
	if enc.AfterState, err = c.EncryptAny(evt.AfterState); err != nil {
		t.Fatalf("EncryptAny error: %v", err)
	}
	if s, ok := enc.AfterState.(string); !ok || !auth.IsEncrypted(s) {
		t.Fatalf("expected encrypted AfterState string, got %#v", enc.AfterState)
	}

	if err := c.DecryptFields(&enc.IPAddress, &enc.UserAgent, &enc.DeviceID); err != nil {
		t.Fatalf("DecryptFields error: %v", err)
	}
	if enc.AfterState, err = c.DecryptAny(enc.AfterState); err != nil {
		t.Fatalf("DecryptAny error: %v", err)
	}
	enc.BeforeState = normalizeBSONValue(enc.BeforeState)
	enc.AfterState = normalizeBSONValue(enc.AfterState)

	if err := audit.VerifyChain([]audit.Event{enc}); err != nil {
		t.Fatalf("expected hash chain to verify after decrypt: %v", err)
	}
}
