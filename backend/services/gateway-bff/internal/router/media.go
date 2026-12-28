package router

import (
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"strconv"
	"strings"

	"github.com/khata-erp/backend/pkg/storage"
	"github.com/khata-erp/backend/pkg/tenant"
	"github.com/khata-erp/backend/pkg/ulid"
)

func resolvePublicMediaBase(r *http.Request) string {
	if explicit := strings.TrimSpace(os.Getenv("PUBLIC_MEDIA_BASE_URL")); explicit != "" {
		return strings.TrimRight(explicit, "/")
	}
	scheme := "http"
	if r.TLS != nil {
		scheme = "https"
	}
	host := r.Host
	if hops, err := strconv.Atoi(os.Getenv("TRUST_PROXY_HOPS")); err == nil && hops > 0 {
		if proto := strings.TrimSpace(r.Header.Get("X-Forwarded-Proto")); proto != "" {
			p := strings.ToLower(strings.TrimSpace(strings.Split(proto, ",")[0]))
			if p == "http" || p == "https" {
				scheme = p
			}
		}
		if fh := strings.TrimSpace(r.Header.Get("X-Forwarded-Host")); fh != "" {
			host = strings.TrimSpace(strings.Split(fh, ",")[0])
		}
	}
	// Strip whitespace / control chars and refuse path injection in host header.
	host = strings.TrimSpace(host)
	if host == "" || strings.ContainsAny(host, "/\\@ \t\r\n") {
		return "/api/v1/media"
	}
	return scheme + "://" + host + "/api/v1/media"
}

func readUploadedImagePayload(r *http.Request) ([]byte, string, string, error) {
	ctHeader := strings.ToLower(r.Header.Get("Content-Type"))
	if strings.Contains(ctHeader, "multipart/form-data") {
		if err := r.ParseMultipartForm(storage.MaxMediaUploadBytes + (64 << 10)); err != nil {
			return nil, "", "", err
		}
		file, header, err := r.FormFile("file")
		if err != nil {
			return nil, "", "", err
		}
		defer func() { _ = file.Close() }()
		data, err := io.ReadAll(io.LimitReader(file, storage.MaxMediaUploadBytes+1))
		if err != nil {
			return nil, "", "", err
		}
		scope := strings.TrimSpace(r.FormValue("scope"))
		return data, header.Header.Get("Content-Type"), scope, nil
	}

	var body struct {
		DataURL string `json:"data_url"`
		Scope   string `json:"scope,omitempty"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		return nil, "", "", err
	}
	raw := strings.TrimSpace(body.DataURL)
	if idx := strings.Index(raw, ","); idx > 0 && strings.HasPrefix(raw, "data:") {
		raw = raw[idx+1:]
	}
	decoded, err := base64.StdEncoding.DecodeString(raw)
	if err != nil {
		return nil, "", "", err
	}
	return decoded, "", body.Scope, nil
}

func handleMediaUpload(cfg Config, requireTenant bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		data, declaredCT, scope, err := readUploadedImagePayload(r)
		if err != nil {
			http.Error(w, `{"code":"BAD_REQUEST","message":"invalid image upload: `+err.Error()+`"}`, http.StatusBadRequest)
			return
		}
		ct, ext, err := storage.ValidateImageUpload(data)
		if err != nil {
			http.Error(w, `{"code":"VALIDATION_ERROR","message":"`+err.Error()+`"}`, http.StatusBadRequest)
			return
		}
		if declaredCT == "" {
			declaredCT = ct
		}

		cleanScope := strings.ToLower(strings.TrimSpace(scope))
		switch cleanScope {
		case "shop", "logo", "items", "onboarding":
		default:
			if requireTenant {
				cleanScope = "items"
			} else {
				cleanScope = "onboarding"
			}
		}

		objectKey := cleanScope + "/" + ulid.New() + ext
		if requireTenant {
			sc, err := tenant.FromContext(r.Context())
			if err != nil || sc.TenantID == "" {
				http.Error(w, `{"code":"UNAUTHORIZED","message":"tenant context required"}`, http.StatusUnauthorized)
				return
			}
			objectKey = "tenants/" + sc.TenantID + "/" + cleanScope + "/" + ulid.New() + ext
		}

		res, err := cfg.MediaStore.Upload(r.Context(), objectKey, declaredCT, data, resolvePublicMediaBase(r))
		if err != nil {
			http.Error(w, `{"code":"UPLOAD_FAILED","message":"`+err.Error()+`"}`, http.StatusBadGateway)
			return
		}

		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		_ = json.NewEncoder(w).Encode(res)
	}
}

func handleMediaServe(cfg Config) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		key := strings.TrimSpace(r.PathValue("key"))
		if key == "" {
			http.NotFound(w, r)
			return
		}
		data, ct, err := cfg.MediaStore.OpenLocal(key)
		if err != nil {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", ct)
		w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Content-Security-Policy", "sandbox")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(data)
	}
}
