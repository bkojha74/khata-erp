package outbox

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"strings"
	"time"
)

// PubSubHTTPPublisher publishes outbox events to GCP Pub/Sub (or the local Pub/Sub Emulator) over REST.
type PubSubHTTPPublisher struct {
	BaseURL   string
	ProjectID string
	AuthToken string
	Client    *http.Client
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
	if p.AuthToken != "" {
		req.Header.Set("Authorization", "Bearer "+p.AuthToken)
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
