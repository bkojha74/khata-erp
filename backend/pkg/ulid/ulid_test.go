package ulid_test

import (
	"testing"
	"time"

	"github.com/khata-erp/backend/pkg/ulid"
)

func TestULID_MonotonicAndValid(t *testing.T) {
	now := time.UnixMilli(1764660000000).UTC()
	prev := ulid.NewAt(now)
	if err := ulid.Validate(prev); err != nil {
		t.Fatalf("expected valid ULID, got %v", err)
	}

	for i := 0; i < 20; i++ {
		next := ulid.NewAt(now)
		if err := ulid.Validate(next); err != nil {
			t.Fatalf("invalid ULID %q: %v", next, err)
		}
		if next <= prev {
			t.Fatalf("expected monotonic ordering: prev=%s next=%s", prev, next)
		}
		prev = next
	}

	if err := ulid.Validate("01JTESTINVALIDCHARIIIIIII0"); err == nil {
		t.Fatalf("expected Validate to reject ambiguous Crockford char I")
	}
	if err := ulid.Validate("short"); err == nil {
		t.Fatalf("expected Validate to reject wrong length")
	}
}
