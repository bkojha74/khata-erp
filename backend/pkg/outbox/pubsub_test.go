package outbox_test

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/khata-erp/backend/pkg/outbox"
	"github.com/khata-erp/backend/pkg/tenant"
)

func TestPubSubHTTPPublisher_PublishesToEmulatorEndpoint(t *testing.T) {
	var gotPath string
	var gotBody map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		_ = json.NewDecoder(r.Body).Decode(&gotBody)
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"messageIds":["1"]}`))
	}))
	defer srv.Close()

	pub := outbox.NewPubSubHTTPPublisher("khata-test", srv.URL, "")
	ctx := tenant.WithContext(context.Background(), tenant.SecurityContext{
		TenantID: "ten_1",
		ActorID:  "usr_1",
		TraceID:  "tr_1",
	})
	evt, _ := outbox.NewEvent(ctx, "sales.invoice.finalized", "SaleCompleted", "inv_1", "txn_1", map[string]any{"total": 100})
	if err := pub.Publish(ctx, evt); err != nil {
		t.Fatalf("pubsub publish failed: %v", err)
	}
	if gotPath != "/v1/projects/khata-test/topics/sales.invoice.finalized:publish" {
		t.Fatalf("unexpected publish path: %s", gotPath)
	}
	if _, ok := gotBody["messages"]; !ok {
		t.Fatalf("expected messages array in Pub/Sub payload: %+v", gotBody)
	}

	// Decode PubSubPushEnvelope round-trip
	pushBody, _ := json.Marshal(map[string]any{
		"subscription": "projects/khata-test/subscriptions/sub1",
		"message": map[string]any{
			"messageId":  "1",
			"data":       base64.StdEncoding.EncodeToString([]byte(`{"total":100}`)),
			"attributes": map[string]string{"event_id": evt.EventID, "tenant_id": "ten_1", "event_type": "SaleCompleted"},
		},
	})
	decEvt, err := outbox.DecodePubSubPush(bytes.NewReader(pushBody))
	if err != nil || decEvt.TenantID != "ten_1" || decEvt.EventType != "SaleCompleted" {
		t.Fatalf("unexpected decoded push event: %+v err=%v", decEvt, err)
	}

	// Retry backoff before permanent FAILED
	ms := outbox.NewMemoryStore()
	_ = ms.Append(ctx, evt)
	_ = ms.MarkFailed(ctx, evt.EventID, "temp err")
	all := ms.All()
	if all[0].Status != outbox.StatusPending || all[0].Attempts != 1 {
		t.Fatalf("expected PENDING retry after 1st failure, got %+v", all[0])
	}
}
