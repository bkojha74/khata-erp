package storage

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"
)

// ObjectUploader uploads immutable objects (WORM audit archives, EOD reports) to Google Cloud Storage.
type ObjectUploader interface {
	UploadObject(ctx context.Context, bucket, objectName, contentType string, data []byte) (string, error)
}

// GCSHTTPClient uploads objects to the GCS JSON Upload API using GCP Metadata Server ADC
// or GCS_ACCESS_TOKEN / GCS_ENDPOINT_OVERRIDE (useful for emulators and tests).
type GCSHTTPClient struct {
	EndpointBase   string
	MetadataToken  string
	AccessTokenEnv string
	HTTPClient     *http.Client
}

func NewGCSHTTPClient() *GCSHTTPClient {
	ep := strings.TrimRight(os.Getenv("GCS_ENDPOINT_OVERRIDE"), "/")
	if ep == "" {
		ep = "https://storage.googleapis.com"
	}
	return &GCSHTTPClient{
		EndpointBase: ep,
		HTTPClient:   &http.Client{Timeout: 15 * time.Second},
	}
}

func (c *GCSHTTPClient) UploadObject(ctx context.Context, bucket, objectName, contentType string, data []byte) (string, error) {
	if bucket == "" || objectName == "" {
		return "", fmt.Errorf("bucket and objectName are required")
	}
	ep := c.EndpointBase
	if ep == "" {
		ep = "https://storage.googleapis.com"
	}
	client := c.HTTPClient
	if client == nil {
		client = &http.Client{Timeout: 15 * time.Second}
	}
	uploadURL := fmt.Sprintf("%s/upload/storage/v1/b/%s/o?uploadType=media&name=%s",
		ep, url.PathEscape(bucket), url.QueryEscape(objectName))

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, uploadURL, bytes.NewReader(data))
	if err != nil {
		return "", err
	}
	if contentType == "" {
		contentType = "application/octet-stream"
	}
	req.Header.Set("Content-Type", contentType)

	if tok := c.resolveToken(ctx, client); tok != "" {
		req.Header.Set("Authorization", "Bearer "+tok)
	}

	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode >= 300 {
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return "", fmt.Errorf("gcs upload failed (%d): %s", resp.StatusCode, strings.TrimSpace(string(raw)))
	}
	return fmt.Sprintf("gs://%s/%s", bucket, objectName), nil
}

func (c *GCSHTTPClient) resolveToken(ctx context.Context, client *http.Client) string {
	if tok := strings.TrimSpace(os.Getenv("GCS_ACCESS_TOKEN")); tok != "" {
		return tok
	}
	if c.MetadataToken != "" {
		return c.MetadataToken
	}
	if strings.Contains(c.EndpointBase, "127.0.0.1") || strings.Contains(c.EndpointBase, "localhost") {
		return ""
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://metadata.google.internal/computeMetadata/v1/instance/service-accounts/default/token", nil)
	if err != nil {
		return ""
	}
	req.Header.Set("Metadata-Flavor", "Google")
	resp, err := client.Do(req)
	if err != nil {
		return ""
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return ""
	}
	var tokResp struct {
		AccessToken string `json:"access_token"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&tokResp); err != nil {
		return ""
	}
	return tokResp.AccessToken
}
