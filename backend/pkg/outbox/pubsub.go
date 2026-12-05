package outbox

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"
)

// PubSubHTTPPublisher publishes outbox events to GCP Pub/Sub (or the local Pub/Sub Emulator) over REST.
type PubSubHTTPPublisher struct {
	BaseURL   string
	ProjectID string
	AuthToken string
	Client    *http.Client

	tokMu     sync.Mutex
	cachedTok string
	tokExpiry time.Time
}

func NewPubSubHTTPPublisher(projectID, emulatorHost, authToken string) *PubSubHTTPPublisher {
	if projectID == "" {
		projectID = "khata-erp-local"
	}
	baseURL := "https://pubsub.googleapis.com"
	if emulatorHost != "" {
		if !strings.HasPrefix(emulatorHost, "http://") && !strings.HasPrefix(emulatorHost, "https://") {
			emulatorHost = "http://" + emulatorHost
		}
		baseURL = strings.TrimRight(emulatorHost, "/")
	}
	return &PubSubHTTPPublisher{
		BaseURL:   baseURL,
		ProjectID: projectID,
		AuthToken: authToken,
		Client:    &http.Client{Timeout: 5 * time.Second},
	}
}

// NewDefaultPubSubPublisher reads PUBSUB_EMULATOR_HOST / GCP_PROJECT_ID from env.
func NewDefaultPubSubPublisher() *PubSubHTTPPublisher {
	return NewPubSubHTTPPublisher(
		os.Getenv("GCP_PROJECT_ID"),
		os.Getenv("PUBSUB_EMULATOR_HOST"),
		os.Getenv("GCP_ACCESS_TOKEN"),
	)
}

func (p *PubSubHTTPPublisher) EnsureTopic(ctx context.Context, topic string) error {
	url := fmt.Sprintf("%s/v1/projects/%s/topics/%s", p.BaseURL, p.ProjectID, topic)
	req, err := http.NewRequestWithContext(ctx, http.MethodPut, url, nil)
	if err != nil {
		return err
	}
	if p.AuthToken != "" {
		req.Header.Set("Authorization", "Bearer "+p.AuthToken)
	}
	resp, err := p.Client.Do(req)
	if err != nil {
		return err
	}
	_ = resp.Body.Close()
	return nil
}

func (p *PubSubHTTPPublisher) Publish(ctx context.Context, evt Event) error {
	if evt.Topic == "" {
		return fmt.Errorf("missing topic on outbox event %s", evt.EventID)
	}
	bodyMap := map[string]any{
		"messages": []map[string]any{
			{
				"data": base64.StdEncoding.EncodeToString(evt.Payload),
				"attributes": map[string]string{
					"event_id":     evt.EventID,
					"topic":        evt.Topic,
					"tenant_id":    evt.TenantID,
					"event_type":   evt.EventType,
					"aggregate_id": evt.AggregateID,
					"txn_id":       evt.TxnID,
					"trace_id":     evt.TraceID,
				},
			},
		},
	}
	raw, err := json.Marshal(bodyMap)
	if err != nil {
		return err
	}
	url := fmt.Sprintf("%s/v1/projects/%s/topics/%s:publish", p.BaseURL, p.ProjectID, evt.Topic)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(raw))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	if tok := p.bearerToken(ctx); tok != "" {
		req.Header.Set("Authorization", "Bearer "+tok)
	}
	resp, err := p.Client.Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode >= 300 {
		return fmt.Errorf("pubsub publish %s returned %d", evt.Topic, resp.StatusCode)
	}
	return nil
}

func (p *PubSubHTTPPublisher) bearerToken(ctx context.Context) string {
	if p.AuthToken != "" {
		return p.AuthToken
	}
	if !strings.HasPrefix(p.BaseURL, "https://pubsub.googleapis.com") {
		return ""
	}
	p.tokMu.Lock()
	defer p.tokMu.Unlock()
	if p.cachedTok != "" && time.Now().Add(30*time.Second).Before(p.tokExpiry) {
		return p.cachedTok
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://metadata.google.internal/computeMetadata/v1/instance/service-accounts/default/token", nil)
	if err != nil {
		return ""
	}
	req.Header.Set("Metadata-Flavor", "Google")
	resp, err := p.Client.Do(req)
	if err != nil {
		return ""
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return ""
	}
	var res struct {
		AccessToken string `json:"access_token"`
		ExpiresIn   int    `json:"expires_in"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&res); err != nil || res.AccessToken == "" {
		return ""
	}
	p.cachedTok = res.AccessToken
	if res.ExpiresIn <= 60 {
		res.ExpiresIn = 300
	}
	p.tokExpiry = time.Now().Add(time.Duration(res.ExpiresIn) * time.Second)
	return p.cachedTok
}

// PubSubPushEnvelope mirrors the HTTP push payload delivered by GCP Pub/Sub subscriptions.
type PubSubPushEnvelope struct {
	Subscription string `json:"subscription"`
	Message      struct {
		MessageID  string            `json:"messageId"`
		Data       string            `json:"data"`
		Attributes map[string]string `json:"attributes"`
	} `json:"message"`
}

// DecodePubSubPush parses a Pub/Sub push request body into a normalized Event.
func DecodePubSubPush(r io.Reader) (Event, error) {
	var env PubSubPushEnvelope
	if err := json.NewDecoder(r).Decode(&env); err != nil {
		return Event{}, err
	}
	var payload []byte
	if env.Message.Data != "" {
		dec, err := base64.StdEncoding.DecodeString(env.Message.Data)
		if err != nil {
			return Event{}, err
		}
		payload = dec
	}
	attrs := env.Message.Attributes
	evt := Event{
		EventID:     attrs["event_id"],
		Topic:       attrs["topic"],
		TenantID:    attrs["tenant_id"],
		EventType:   attrs["event_type"],
		AggregateID: attrs["aggregate_id"],
		TxnID:       attrs["txn_id"],
		TraceID:     attrs["trace_id"],
		Payload:     payload,
	}
	if (evt.EventType == "" || evt.TenantID == "") && len(payload) > 0 {
		var embedded Event
		if json.Unmarshal(payload, &embedded) == nil && embedded.EventType != "" {
			if evt.EventID == "" {
				evt.EventID = embedded.EventID
			}
			if evt.Topic == "" {
				evt.Topic = embedded.Topic
			}
			if evt.TenantID == "" {
				evt.TenantID = embedded.TenantID
			}
			if evt.EventType == "" {
				evt.EventType = embedded.EventType
			}
			if evt.AggregateID == "" {
				evt.AggregateID = embedded.AggregateID
			}
			if evt.TxnID == "" {
				evt.TxnID = embedded.TxnID
			}
			if evt.TraceID == "" {
				evt.TraceID = embedded.TraceID
			}
			if len(embedded.Payload) > 0 {
				evt.Payload = embedded.Payload
			}
		}
	}
	return evt, nil
}

// LogBrokerPublisher logs events locally when no Pub/Sub emulator/cloud endpoint is configured.
type LogBrokerPublisher struct {
	Logger *slog.Logger
}

func (l LogBrokerPublisher) Publish(_ context.Context, evt Event) error {
	if l.Logger != nil {
		l.Logger.Info("outbox event published locally", "topic", evt.Topic, "event_type", evt.EventType, "tenant_id", evt.TenantID, "txn_id", evt.TxnID)
	}
	return nil
}

// StartRelayLoop runs a non-blocking periodic relay flushing pending outbox events until ctx cancels.
func StartRelayLoop(ctx context.Context, interval time.Duration, batchSize int, relay *Relay, logger *slog.Logger) {
	if interval <= 0 {
		interval = 2 * time.Second
	}
	if batchSize <= 0 {
		batchSize = 50
	}
	go func() {
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				if _, err := relay.FlushBatch(ctx, batchSize); err != nil && logger != nil {
					logger.Warn("outbox relay flush error", "error", err)
				}
			}
		}
	}()
}
