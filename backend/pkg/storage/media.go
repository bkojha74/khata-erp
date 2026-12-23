package storage

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const MaxMediaUploadBytes int64 = 5 << 20 // 5 MB max image upload

var allowedImageTypes = map[string]string{
	"image/jpeg": ".jpg",
	"image/png":  ".png",
	"image/webp": ".webp",
	"image/gif":  ".gif",
}

type MediaUploadResult struct {
	URL         string `json:"url"`
	ObjectKey   string `json:"object_key"`
	ContentType string `json:"content_type"`
	SizeBytes   int64  `json:"size_bytes"`
	Provider    string `json:"provider"` // gcs-cdn | s3-cdn | local
}

type MediaStore interface {
	Upload(ctx context.Context, objectKey, contentType string, data []byte, publicBaseHint string) (MediaUploadResult, error)
	OpenLocal(objectKey string) ([]byte, string, error)
}

// ValidateImageUpload inspects actual magic bytes to allow only safe raster image formats.
func ValidateImageUpload(data []byte) (string, string, error) {
	if len(data) == 0 {
		return "", "", errors.New("empty image payload")
	}
	if int64(len(data)) > MaxMediaUploadBytes {
		return "", "", fmt.Errorf("image exceeds maximum size of %d MB", MaxMediaUploadBytes>>20)
	}
	ct := http.DetectContentType(data)
	if idx := strings.Index(ct, ";"); idx > 0 {
		ct = strings.TrimSpace(ct[:idx])
	}
	ext, ok := allowedImageTypes[ct]
	if !ok {
		return "", "", fmt.Errorf("unsupported image type %q (allowed: jpeg, png, webp, gif)", ct)
	}
	return ct, ext, nil
}

type MultiMediaStore struct {
	GCSBucket   string
	GCSClient   *GCSHTTPClient
	CDNBaseURL  string
	S3Endpoint  string
	S3Bucket    string
	S3Region    string
	S3AccessKey string
	S3SecretKey string
	LocalDir    string
	HTTPClient  *http.Client
}

func NewMediaStoreFromEnv() *MultiMediaStore {
	localDir := strings.TrimSpace(os.Getenv("MEDIA_LOCAL_DIR"))
	if localDir == "" {
		localDir = filepath.Join(os.TempDir(), "khata-media")
	}
	region := strings.TrimSpace(os.Getenv("MEDIA_S3_REGION"))
	if region == "" {
		region = "auto"
	}
	return &MultiMediaStore{
		GCSBucket:   strings.TrimSpace(os.Getenv("MEDIA_BUCKET")),
		GCSClient:   NewGCSHTTPClient(),
		CDNBaseURL:  strings.TrimRight(strings.TrimSpace(os.Getenv("MEDIA_CDN_BASE_URL")), "/"),
		S3Endpoint:  strings.TrimRight(strings.TrimSpace(os.Getenv("MEDIA_S3_ENDPOINT")), "/"),
		S3Bucket:    strings.TrimSpace(os.Getenv("MEDIA_S3_BUCKET")),
		S3Region:    region,
		S3AccessKey: strings.TrimSpace(os.Getenv("MEDIA_S3_ACCESS_KEY")),
		S3SecretKey: strings.TrimSpace(os.Getenv("MEDIA_S3_SECRET_KEY")),
		LocalDir:    localDir,
		HTTPClient:  &http.Client{Timeout: 20 * time.Second},
	}
}

func cleanObjectKey(k string) (string, error) {
	k = strings.TrimLeft(strings.ReplaceAll(k, "\\", "/"), "/")
	if k == "" || strings.Contains(k, "..") {
		return "", errors.New("invalid media object key")
	}
	return k, nil
}

func (m *MultiMediaStore) Upload(ctx context.Context, objectKey, contentType string, data []byte, publicBaseHint string) (MediaUploadResult, error) {
	key, err := cleanObjectKey(objectKey)
	if err != nil {
		return MediaUploadResult{}, err
	}
	ct, _, err := ValidateImageUpload(data)
	if err != nil {
		return MediaUploadResult{}, err
	}
	contentType = ct

	// 1. S3-compatible object store (Cloudflare R2 / AWS S3 + CloudFront)
	if m.S3Bucket != "" && m.S3AccessKey != "" && m.S3SecretKey != "" {
		if err := m.uploadS3(ctx, key, contentType, data); err != nil {
			return MediaUploadResult{}, err
		}
		pubURL := ""
		if m.CDNBaseURL != "" {
			pubURL = m.CDNBaseURL + "/" + key
		} else if m.S3Endpoint != "" {
			pubURL = m.S3Endpoint + "/" + m.S3Bucket + "/" + key
		} else {
			pubURL = fmt.Sprintf("https://%s.s3.%s.amazonaws.com/%s", m.S3Bucket, m.S3Region, key)
		}
		return MediaUploadResult{
			URL:         pubURL,
			ObjectKey:   key,
			ContentType: contentType,
			SizeBytes:   int64(len(data)),
			Provider:    "s3-cdn",
		}, nil
	}

	// 2. Google Cloud Storage + Cloud CDN
	if m.GCSBucket != "" {
		client := m.GCSClient
		if client == nil {
			client = NewGCSHTTPClient()
		}
		gcsObj := "media/" + key
		if _, err := client.UploadObject(ctx, m.GCSBucket, gcsObj, contentType, data); err != nil {
			return MediaUploadResult{}, err
		}
		pubURL := fmt.Sprintf("https://storage.googleapis.com/%s/%s", m.GCSBucket, gcsObj)
		if m.CDNBaseURL != "" {
			pubURL = m.CDNBaseURL + "/" + key
		}
		return MediaUploadResult{
			URL:         pubURL,
			ObjectKey:   key,
			ContentType: contentType,
			SizeBytes:   int64(len(data)),
			Provider:    "gcs-cdn",
		}, nil
	}

	// 3. Local Disk Fallback (for local dev / Docker Compose testing without cloud credentials)
	fullPath := filepath.Join(m.LocalDir, filepath.FromSlash(key))
	if err := os.MkdirAll(filepath.Dir(fullPath), 0o750); err != nil {
		return MediaUploadResult{}, err
	}
	if err := os.WriteFile(fullPath, data, 0o640); err != nil {
		return MediaUploadResult{}, err
	}
	_ = os.WriteFile(fullPath+".ct", []byte(contentType), 0o640)

	base := m.CDNBaseURL
	if base == "" {
		base = strings.TrimRight(publicBaseHint, "/")
	}
	if base == "" {
		base = "/api/v1/media"
	}
	return MediaUploadResult{
		URL:         base + "/" + key,
		ObjectKey:   key,
		ContentType: contentType,
		SizeBytes:   int64(len(data)),
		Provider:    "local",
	}, nil
}

func (m *MultiMediaStore) OpenLocal(objectKey string) ([]byte, string, error) {
	key, err := cleanObjectKey(objectKey)
	if err != nil {
		return nil, "", err
	}
	fullPath := filepath.Join(m.LocalDir, filepath.FromSlash(key))
	data, err := os.ReadFile(fullPath)
	if err != nil {
		return nil, "", err
	}
	ctBytes, _ := os.ReadFile(fullPath + ".ct")
	ct := strings.TrimSpace(string(ctBytes))
	if ct == "" {
		ct = http.DetectContentType(data)
	}
	return data, ct, nil
}

// uploadS3 performs an AWS Signature Version 4 PUT Object to AWS S3 or Cloudflare R2.
func (m *MultiMediaStore) uploadS3(ctx context.Context, key, contentType string, data []byte) error {
	endpoint := m.S3Endpoint
	if endpoint == "" {
		endpoint = fmt.Sprintf("https://%s.s3.%s.amazonaws.com", m.S3Bucket, m.S3Region)
		keyPath := "/" + escapeS3Path(key)
		endpoint += keyPath
	} else {
		endpoint = endpoint + "/" + url.PathEscape(m.S3Bucket) + "/" + escapeS3Path(key)
	}
	u, err := url.Parse(endpoint)
	if err != nil {
		return err
	}
	now := time.Now().UTC()
	amzDate := now.Format("20060102T150405Z")
	dateStamp := now.Format("20060102")
	payloadHashBytes := sha256.Sum256(data)
	payloadHash := hex.EncodeToString(payloadHashBytes[:])

	req, err := http.NewRequestWithContext(ctx, http.MethodPut, u.String(), bytes.NewReader(data))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", contentType)
	req.Header.Set("Cache-Control", "public, max-age=31536000, immutable")
	req.Header.Set("X-Amz-Date", amzDate)
	req.Header.Set("X-Amz-Content-Sha256", payloadHash)

	canonicalHeaders := fmt.Sprintf("content-type:%s\nhost:%s\nx-amz-content-sha256:%s\nx-amz-date:%s\n",
		contentType, u.Host, payloadHash, amzDate)
	signedHeaders := "content-type;host;x-amz-content-sha256;x-amz-date"
	canonicalRequest := fmt.Sprintf("PUT\n%s\n%s\n%s\n%s\n%s",
		u.EscapedPath(), u.RawQuery, canonicalHeaders, signedHeaders, payloadHash)
	reqHash := sha256.Sum256([]byte(canonicalRequest))
	scope := fmt.Sprintf("%s/%s/s3/aws4_request", dateStamp, m.S3Region)
	stringToSign := fmt.Sprintf("AWS4-HMAC-SHA256\n%s\n%s\n%s",
		amzDate, scope, hex.EncodeToString(reqHash[:]))

	kDate := hmacSHA256([]byte("AWS4"+m.S3SecretKey), []byte(dateStamp))
	kRegion := hmacSHA256(kDate, []byte(m.S3Region))
	kService := hmacSHA256(kRegion, []byte("s3"))
	kSigning := hmacSHA256(kService, []byte("aws4_request"))
	sig := hex.EncodeToString(hmacSHA256(kSigning, []byte(stringToSign)))

	req.Header.Set("Authorization", fmt.Sprintf(
		"AWS4-HMAC-SHA256 Credential=%s/%s, SignedHeaders=%s, Signature=%s",
		m.S3AccessKey, scope, signedHeaders, sig,
	))

	client := m.HTTPClient
	if client == nil {
		client = &http.Client{Timeout: 20 * time.Second}
	}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode >= 300 {
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return fmt.Errorf("s3/r2 upload failed (%d): %s", resp.StatusCode, strings.TrimSpace(string(raw)))
	}
	return nil
}

func hmacSHA256(key, data []byte) []byte {
	mac := hmac.New(sha256.New, key)
	_, _ = mac.Write(data)
	return mac.Sum(nil)
}

func escapeS3Path(p string) string {
	parts := strings.Split(p, "/")
	for i := range parts {
		parts[i] = url.PathEscape(parts[i])
	}
	return strings.Join(parts, "/")
}
