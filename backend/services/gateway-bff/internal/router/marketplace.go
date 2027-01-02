package router

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"math/big"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/khata-erp/backend/pkg/auth"
	"github.com/khata-erp/backend/pkg/httpx"
	"github.com/khata-erp/backend/pkg/payment"
	"github.com/khata-erp/backend/pkg/telemetry"
	"github.com/khata-erp/backend/pkg/tenant"
)

type inventoryItemRaw struct {
	ItemID             string `json:"item_id"`
	TenantID           string `json:"tenant_id"`
	BranchID           string `json:"branch_id,omitempty"`
	SKU                string `json:"sku"`
	Name               string `json:"name"`
	Category           string `json:"category,omitempty"`
	UOM                string `json:"uom"`
	HSNCode            string `json:"hsn_code,omitempty"`
	TaxCategory        string `json:"tax_category"`
	GSTRateBps         int64  `json:"gst_rate_bps"`
	CessBps            int64  `json:"cess_bps,omitempty"`
	TaxInclusive       bool   `json:"tax_inclusive"`
	SellingPricePaise  int64  `json:"selling_price_paise"`
	OfferLabel         string `json:"offer_label,omitempty"`
	OfferDiscountBps   int64  `json:"offer_discount_bps,omitempty"`
	OfferDiscountPaise int64  `json:"offer_discount_paise,omitempty"`
	ImageURL           string `json:"image_url,omitempty"`
	CurrentStockMilli  int64  `json:"current_stock_milli"`
	Active             *bool  `json:"active,omitempty"`
}

func toPublicItemMap(it inventoryItemRaw) map[string]any {
	return map[string]any{
		"item_id":              it.ItemID,
		"branch_id":            it.BranchID,
		"sku":                  it.SKU,
		"name":                 it.Name,
		"category":             it.Category,
		"uom":                  it.UOM,
		"hsn_code":             it.HSNCode,
		"tax_category":         it.TaxCategory,
		"gst_rate_bps":         it.GSTRateBps,
		"cess_bps":             it.CessBps,
		"tax_inclusive":        it.TaxInclusive,
		"selling_price_paise":  it.SellingPricePaise,
		"offer_label":          it.OfferLabel,
		"offer_discount_bps":   it.OfferDiscountBps,
		"offer_discount_paise": it.OfferDiscountPaise,
		"image_url":            it.ImageURL,
		"current_stock_milli":  it.CurrentStockMilli,
	}
}

func handleMarketplaceShops(cfg Config) http.HandlerFunc {
	client := httpx.NewCloudRunClient(8 * time.Second)
	return func(w http.ResponseWriter, r *http.Request) {
		tenBase := strings.TrimRight(cfg.TenantURL, "/")
		q := r.URL.Query()
		target := tenBase + "/internal/v1/marketplace/shops?postal_code=" + url.QueryEscape(q.Get("postal_code")) + "&q=" + url.QueryEscape(q.Get("q"))
		code, body, err := callServiceJSON(r.Context(), client, http.MethodGet, target, nil, nil, cfg.InternalSecret)
		if err != nil || code >= 300 {
			forwardError(w, code, body, err)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(code)
		_, _ = w.Write(body)
	}
}

func fetchShopInventory(r *http.Request, cfg Config, tenantID, tenantCode string) ([]inventoryItemRaw, int, []byte, error) {
	client := httpx.NewCloudRunClient(8 * time.Second)
	invBase := strings.TrimRight(cfg.InventoryURL, "/")
	readCtx := tenant.SecurityContext{
		TenantID:    tenantID,
		TenantCode:  tenantCode,
		ActorID:     "marketplace",
		RoleName:    "MARKETPLACE_VIEWER",
		BranchIDs:   []string{"*"},
		Permissions: map[string]struct{}{"inventory:item:read": {}},
	}
	var all []inventoryItemRaw
	cursor := ""
	for page := 0; page < 50; page++ {
		target := invBase + "/api/v1/inventory/items?limit=200&all_branches=true"
		if cursor != "" {
			target += "&cursor=" + url.QueryEscape(cursor)
		}
		code, body, err := callServiceJSON(r.Context(), client, http.MethodGet, target, nil, &readCtx, cfg.InternalSecret)
		if err != nil || code >= 300 {
			return nil, code, body, err
		}
		var res struct {
			Items      []inventoryItemRaw `json:"items"`
			NextCursor string             `json:"next_cursor"`
			HasMore    bool               `json:"has_more"`
		}
		_ = json.Unmarshal(body, &res)
		all = append(all, res.Items...)
		if res.NextCursor == "" || res.NextCursor == cursor {
			break
		}
		cursor = res.NextCursor
	}
	return all, http.StatusOK, nil, nil
}

func handleMarketplaceShopItems(cfg Config) http.HandlerFunc {
	client := httpx.NewCloudRunClient(8 * time.Second)
	return func(w http.ResponseWriter, r *http.Request) {
		tenantCode := strings.TrimSpace(r.PathValue("tenantCode"))
		if tenantCode == "" {
			http.Error(w, `{"code":"BAD_REQUEST","message":"tenantCode required"}`, http.StatusBadRequest)
			return
		}
		tenBase := strings.TrimRight(cfg.TenantURL, "/")
		code, tenBody, err := callServiceJSON(r.Context(), client, http.MethodGet, tenBase+"/internal/v1/tenants/resolve?code="+url.QueryEscape(tenantCode), nil, nil, cfg.InternalSecret)
		if err != nil || code >= 300 {
			forwardError(w, code, tenBody, err)
			return
		}
		var resolved struct {
			TenantID   string `json:"tenant_id"`
			TenantCode string `json:"tenant_code"`
			Status     string `json:"status"`
		}
		_ = json.Unmarshal(tenBody, &resolved)
		if resolved.Status != "" && resolved.Status != "ACTIVE" {
			http.Error(w, `{"code":"NOT_FOUND","message":"shop unavailable"}`, http.StatusNotFound)
			return
		}

		items, iCode, iBody, iErr := fetchShopInventory(r, cfg, resolved.TenantID, resolved.TenantCode)
		if iErr != nil || iCode >= 300 {
			forwardError(w, iCode, iBody, iErr)
			return
		}
		pub := make([]map[string]any, 0, len(items))
		for _, it := range items {
			if it.Active != nil && !*it.Active {
				continue
			}
			pub = append(pub, toPublicItemMap(it))
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"items": pub})
	}
}

func computeOfferDiscountPaise(it inventoryItemRaw, qtyMilli int64) int64 {
	gross := int64(math.Round(float64(it.SellingPricePaise*qtyMilli) / 1000.0))
	if gross <= 0 {
		return 0
	}
	var disc int64
	if it.OfferDiscountBps > 0 {
		disc += int64(math.Round(float64(gross*it.OfferDiscountBps) / 10000.0))
	}
	if it.OfferDiscountPaise > 0 {
		disc += int64(math.Round(float64(it.OfferDiscountPaise*qtyMilli) / 1000.0))
	}
	if disc > gross {
		disc = gross
	}
	return disc
}

func estimateLineTotalPaise(it inventoryItemRaw, qtyMilli, offerDisc int64) int64 {
	gross := int64(math.Round(float64(it.SellingPricePaise*qtyMilli) / 1000.0))
	net := gross - offerDisc
	if net < 0 {
		net = 0
	}
	if it.TaxInclusive || it.TaxCategory == "EXEMPT" || it.TaxCategory == "ZERO_RATED" || it.GSTRateBps <= 0 {
		return net
	}
	tax := int64(math.Round(float64(net*(it.GSTRateBps+it.CessBps)) / 10000.0))
	return net + tax
}

const (
	phoneOTPTtl          = 5 * time.Minute
	phoneOTPRetrySeconds = 15
	phoneOTPMaxAttempts  = 5
	phoneOTPMaxPerHour   = 5
)

type storedPhoneOTP struct {
	Hash          []byte `json:"hash"`
	AttemptsLeft  int    `json:"attempts_left"`
	SentAtUnix    int64  `json:"sent_at_unix"`
	ExpiresAtUnix int64  `json:"expires_at_unix"`
}

func isProdEnv(env string) bool {
	e := strings.ToLower(strings.TrimSpace(env))
	return e == "production" || e == "prod"
}

func isDevFallbackEnv(env string) bool {
	e := strings.ToLower(strings.TrimSpace(env))
	return e == "" || e == "development" || e == "dev" || e == "local" || e == "test"
}

func isSafeReturnURL(raw, allowedOriginsCSV, env string) bool {
	s := strings.TrimSpace(raw)
	if s == "" {
		return true
	}
	if strings.HasPrefix(s, "/") {
		// Reject protocol-relative //evil.com and backslash /\evil.com bypasses
		return !strings.HasPrefix(s, "//") && !strings.HasPrefix(s, `/\`)
	}
	u, err := url.Parse(s)
	if err != nil || u.Host == "" {
		return false
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme != "https" && scheme != "http" {
		return false
	}
	origin := scheme + "://" + strings.ToLower(u.Host)
	for _, entry := range strings.Split(allowedOriginsCSV, ",") {
		if o := strings.TrimRight(strings.ToLower(strings.TrimSpace(entry)), "/"); o != "" && o != "*" && o == origin {
			return true
		}
	}
	if !isProdEnv(env) {
		h := strings.ToLower(u.Hostname())
		return h == "localhost" || h == "127.0.0.1"
	}
	return false
}

func verifyCustomerBearer(r *http.Request, tm *auth.TokenManager, rev auth.RevocationChecker) (auth.Claims, error) {
	rawAuth := strings.TrimSpace(r.Header.Get("Authorization"))
	if !strings.HasPrefix(strings.ToLower(rawAuth), "bearer ") {
		return auth.Claims{}, errors.New("sign in required")
	}
	claims, err := tm.Verify(strings.TrimSpace(rawAuth[7:]))
	if err != nil || claims.Subject == "" {
		return auth.Claims{}, errors.New("invalid or expired token")
	}
	if !strings.EqualFold(claims.TenantID, "marketplace") || !strings.EqualFold(claims.RoleName, "CUSTOMER") {
		return auth.Claims{}, errors.New("customer marketplace session required")
	}
	if rev != nil {
		if revoked, rErr := rev.IsRevoked(r.Context(), claims.TenantID, claims.Subject, claims.TokenVersion); rErr != nil || revoked {
			return auth.Claims{}, errors.New("session revoked")
		}
	}
	return claims, nil
}

func phoneOTPKey(userID, normPhone string) string {
	_, digits := auth.NormalizePhone(normPhone)
	return "mp:phone_otp:" + userID + ":" + digits
}

func hashOTP(userID, normPhone, otp string) []byte {
	_, digits := auth.NormalizePhone(normPhone)
	sum := sha256.Sum256([]byte(userID + ":" + digits + ":" + strings.TrimSpace(otp)))
	return sum[:]
}

func generateNumericOTP() (string, error) {
	n, err := rand.Int(rand.Reader, big.NewInt(900000))
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("%06d", 100000+n.Int64()), nil
}

func checkIAMPhoneVerified(ctx context.Context, client *http.Client, cfg Config, userID, phone string) (bool, []string, int, []byte, error) {
	iamBase := strings.TrimRight(cfg.IAMURL, "/")
	sc := tenant.SecurityContext{
		TenantID:     "marketplace",
		TenantCode:   "marketplace",
		ActorID:      userID,
		PlatformRole: "SOFTWARE_MANAGER",
		RoleName:     "CUSTOMER",
		Permissions:  map[string]struct{}{"customer:shop": {}},
	}
	target := iamBase + "/internal/v1/iam/users/" + url.PathEscape(userID) + "/phone-status?phone=" + url.QueryEscape(phone)
	code, body, err := callServiceJSON(ctx, client, http.MethodGet, target, nil, &sc, cfg.InternalSecret)
	if err != nil || code >= 300 {
		return false, nil, code, body, err
	}
	var res struct {
		Verified       bool     `json:"verified"`
		VerifiedPhones []string `json:"verified_phones"`
	}
	_ = json.Unmarshal(body, &res)
	return res.Verified, res.VerifiedPhones, code, body, nil
}

func markIAMPhoneVerified(ctx context.Context, client *http.Client, cfg Config, userID, phone string) ([]string, int, []byte, error) {
	iamBase := strings.TrimRight(cfg.IAMURL, "/")
	sc := tenant.SecurityContext{
		TenantID:     "marketplace",
		TenantCode:   "marketplace",
		ActorID:      userID,
		PlatformRole: "SOFTWARE_MANAGER",
		RoleName:     "CUSTOMER",
		Permissions:  map[string]struct{}{"customer:shop": {}},
	}
	target := iamBase + "/internal/v1/iam/users/" + url.PathEscape(userID) + "/verify-phone"
	code, body, err := callServiceJSON(ctx, client, http.MethodPost, target, map[string]string{"phone": phone}, &sc, cfg.InternalSecret)
	if err != nil || code >= 300 {
		return nil, code, body, err
	}
	var res struct {
		Verified       bool     `json:"verified"`
		VerifiedPhones []string `json:"verified_phones"`
	}
	_ = json.Unmarshal(body, &res)
	return res.VerifiedPhones, code, body, nil
}

func verifyPhoneOTPChallenge(ctx context.Context, client *http.Client, cfg Config, userID, normPhone, otp string) ([]string, int, string) {
	otp = strings.TrimSpace(otp)
	if len(otp) < 4 {
		return nil, http.StatusBadRequest, "valid 6-digit OTP is required"
	}
	key := phoneOTPKey(userID, normPhone)
	raw, err := cfg.CacheStore.Get(ctx, key)
	if err != nil || len(raw) == 0 {
		return nil, http.StatusBadRequest, "OTP expired or not requested; please request a new OTP"
	}
	var challenge storedPhoneOTP
	if err := json.Unmarshal(raw, &challenge); err != nil {
		return nil, http.StatusBadRequest, "invalid OTP session; please request a new OTP"
	}
	if challenge.AttemptsLeft <= 0 {
		_ = cfg.CacheStore.Delete(ctx, key)
		return nil, http.StatusTooManyRequests, "too many incorrect OTP attempts; please request a new OTP"
	}
	expected := hashOTP(userID, normPhone, otp)
	if !hmac.Equal(challenge.Hash, expected) {
		attemptKey := "mp:phone_otp_att:" + key + ":" + fmt.Sprintf("%d", challenge.SentAtUnix)
		var remaining int
		if cfg.CacheStore != nil {
			cnt, _, incrErr := cfg.CacheStore.IncrWithTTL(ctx, attemptKey, phoneOTPTtl)
			if incrErr == nil {
				remaining64 := int64(phoneOTPMaxAttempts) - cnt
				if remaining64 > int64(math.MaxInt) {
					remaining = math.MaxInt
				} else if remaining64 < int64(math.MinInt) {
					remaining = math.MinInt
				} else {
					remaining = int(remaining64)
				}
			} else {
				remaining = challenge.AttemptsLeft - 1
			}
		} else {
			remaining = challenge.AttemptsLeft - 1
		}
		if remaining <= 0 {
			_ = cfg.CacheStore.Delete(ctx, key)
			return nil, http.StatusTooManyRequests, "incorrect OTP; max attempts exceeded, please request a new OTP"
		}
		challenge.AttemptsLeft = remaining
		remTTL := time.Until(time.Unix(challenge.ExpiresAtUnix, 0))
		if remTTL <= 0 {
			remTTL = phoneOTPTtl
		}
		if updated, mErr := json.Marshal(challenge); mErr == nil && cfg.CacheStore != nil {
			_ = cfg.CacheStore.Set(ctx, key, updated, remTTL)
		}
		return nil, http.StatusUnauthorized, fmt.Sprintf("incorrect OTP (%d attempts remaining)", remaining)
	}
	_ = cfg.CacheStore.Delete(ctx, key)
	_ = cfg.CacheStore.Delete(ctx, "mp:phone_otp_att:"+key+":"+fmt.Sprintf("%d", challenge.SentAtUnix))
	phones, code, body, mErr := markIAMPhoneVerified(ctx, client, cfg, userID, normPhone)
	if mErr != nil || code >= 300 {
		msg := "failed to verify phone"
		if len(body) > 0 {
			msg = string(body)
		}
		if code == 0 {
			code = http.StatusBadGateway
		}
		return nil, code, msg
	}
	return phones, http.StatusOK, ""
}

func handleMarketplacePhoneStatus(cfg Config, tm *auth.TokenManager, rev auth.RevocationChecker) http.HandlerFunc {
	client := httpx.NewCloudRunClient(8 * time.Second)
	return func(w http.ResponseWriter, r *http.Request) {
		claims, err := verifyCustomerBearer(r, tm, rev)
		if err != nil {
			httpx.WriteJSONError(w, http.StatusUnauthorized, "UNAUTHORIZED", err.Error())
			return
		}
		phone := strings.TrimSpace(r.URL.Query().Get("phone"))
		verified, phones, code, body, err := checkIAMPhoneVerified(r.Context(), client, cfg, claims.Subject, phone)
		if err != nil || code >= 300 {
			forwardError(w, code, body, err)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"verified":        verified,
			"verified_phones": phones,
		})
	}
}

func handleMarketplaceSendPhoneOTP(cfg Config, tm *auth.TokenManager, rev auth.RevocationChecker) http.HandlerFunc {
	client := httpx.NewCloudRunClient(8 * time.Second)
	return func(w http.ResponseWriter, r *http.Request) {
		claims, err := verifyCustomerBearer(r, tm, rev)
		if err != nil {
			httpx.WriteJSONError(w, http.StatusUnauthorized, "UNAUTHORIZED", err.Error())
			return
		}
		var body struct {
			Phone string `json:"phone"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			httpx.WriteJSONError(w, http.StatusBadRequest, "BAD_REQUEST", "invalid json")
			return
		}
		normPhone, vErr := auth.ValidatePhone(body.Phone)
		if vErr != nil {
			httpx.WriteJSONError(w, http.StatusBadRequest, "VALIDATION_ERROR", vErr.Error())
			return
		}
		_, phoneDigits := auth.NormalizePhone(normPhone)

		// Enforce 15s cooldown + per-user-phone, global-phone, and per-user hourly caps to prevent SMS flooding.
		key := phoneOTPKey(claims.Subject, normPhone)
		if existingRaw, gErr := cfg.CacheStore.Get(r.Context(), key); gErr == nil && len(existingRaw) > 0 {
			var existing storedPhoneOTP
			if json.Unmarshal(existingRaw, &existing) == nil && time.Now().Unix()-existing.SentAtUnix < phoneOTPRetrySeconds {
				waitSec := phoneOTPRetrySeconds - (time.Now().Unix() - existing.SentAtUnix)
				httpx.WriteJSONError(w, http.StatusTooManyRequests, "RATE_LIMITED", fmt.Sprintf("Please wait %d seconds before requesting another OTP.", waitSec))
				return
			}
		}
		hrKey := "otp_hr:" + claims.Subject + ":" + phoneDigits
		phoneHrKey := "otp_phone_hr:" + phoneDigits
		userHrKey := "otp_user_hr:" + claims.Subject
		if cfg.CacheStore != nil {
			if cnt, _, incrErr := cfg.CacheStore.IncrWithTTL(r.Context(), hrKey, time.Hour); incrErr == nil && cnt > phoneOTPMaxPerHour {
				httpx.WriteJSONError(w, http.StatusTooManyRequests, "RATE_LIMITED", "Hourly OTP send limit reached for this phone number. Try again later.")
				return
			}
			if cnt, _, incrErr := cfg.CacheStore.IncrWithTTL(r.Context(), phoneHrKey, time.Hour); incrErr == nil && cnt > phoneOTPMaxPerHour*2 {
				httpx.WriteJSONError(w, http.StatusTooManyRequests, "RATE_LIMITED", "OTP rate limit reached for destination phone number. Try again later.")
				return
			}
			if cnt, _, incrErr := cfg.CacheStore.IncrWithTTL(r.Context(), userHrKey, time.Hour); incrErr == nil && cnt > phoneOTPMaxPerHour*3 {
				httpx.WriteJSONError(w, http.StatusTooManyRequests, "RATE_LIMITED", "Hourly account OTP request limit reached. Try again later.")
				return
			}
		}

		otp, err := generateNumericOTP()
		if err != nil {
			httpx.WriteJSONError(w, http.StatusInternalServerError, "INTERNAL_ERROR", "failed to generate OTP")
			return
		}
		nowUnix := time.Now().Unix()
		payload, err := json.Marshal(storedPhoneOTP{
			Hash:          hashOTP(claims.Subject, normPhone, otp),
			AttemptsLeft:  phoneOTPMaxAttempts,
			SentAtUnix:    nowUnix,
			ExpiresAtUnix: nowUnix + int64(phoneOTPTtl.Seconds()),
		})
		if err != nil {
			http.Error(w, `{"code":"INTERNAL_ERROR"}`, http.StatusInternalServerError)
			return
		}
		if err := cfg.CacheStore.Set(r.Context(), key, payload, phoneOTPTtl); err != nil {
			http.Error(w, `{"code":"INTERNAL_ERROR","message":"failed to persist OTP challenge"}`, http.StatusInternalServerError)
			return
		}

		otpChannel := strings.ToUpper(strings.TrimSpace(cfg.OTPChannel))
		if otpChannel != "WHATSAPP" {
			otpChannel = "SMS"
		}

		if audBase := strings.TrimRight(cfg.AuditURL, "/"); audBase != "" {
			audCtx := tenant.SecurityContext{
				TenantID:    "marketplace",
				TenantCode:  "marketplace",
				ActorID:     claims.Subject,
				RoleName:    "CUSTOMER",
				Permissions: map[string]struct{}{"customer:shop": {}},
			}
			nCode, nBody, nErr := callServiceJSON(r.Context(), client, http.MethodPost, audBase+"/internal/v1/notifications/send", map[string]any{
				"channel":     otpChannel,
				"recipient":   normPhone,
				"customer_id": claims.Subject,
				"message":     fmt.Sprintf("Your Khata-ERP verification OTP is %s. Valid for 5 minutes.", otp),
			}, &audCtx, cfg.InternalSecret)
			if !isDevFallbackEnv(cfg.Env) && (nErr != nil || nCode >= 300) {
				forwardError(w, nCode, nBody, nErr)
				return
			}
		}

		resp := map[string]any{
			"sent":               true,
			"phone":              normPhone,
			"channel":            otpChannel,
			"expires_in_seconds": int(phoneOTPTtl.Seconds()),
		}
		if isDevFallbackEnv(cfg.Env) {
			resp["dev_otp"] = otp
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(resp)
	}
}

func handleMarketplaceVerifyPhoneOTP(cfg Config, tm *auth.TokenManager, rev auth.RevocationChecker) http.HandlerFunc {
	client := httpx.NewCloudRunClient(8 * time.Second)
	return func(w http.ResponseWriter, r *http.Request) {
		claims, err := verifyCustomerBearer(r, tm, rev)
		if err != nil {
			httpx.WriteJSONError(w, http.StatusUnauthorized, "UNAUTHORIZED", err.Error())
			return
		}
		var body struct {
			Phone string `json:"phone"`
			OTP   string `json:"otp"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			httpx.WriteJSONError(w, http.StatusBadRequest, "BAD_REQUEST", "invalid json")
			return
		}
		normPhone, vErr := auth.ValidatePhone(body.Phone)
		if vErr != nil {
			httpx.WriteJSONError(w, http.StatusBadRequest, "VALIDATION_ERROR", vErr.Error())
			return
		}
		phones, status, msg := verifyPhoneOTPChallenge(r.Context(), client, cfg, claims.Subject, normPhone, body.OTP)
		if status >= 300 {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(status)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"code":    "OTP_VERIFICATION_FAILED",
				"message": msg,
			})
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"verified":        true,
			"phone":           normPhone,
			"verified_phones": phones,
		})
	}
}

func handleMarketplacePlaceOrder(cfg Config, tm *auth.TokenManager, rev auth.RevocationChecker) http.HandlerFunc {
	client := httpx.NewCloudRunClient(8 * time.Second)
	return func(w http.ResponseWriter, r *http.Request) {
		claims, err := verifyCustomerBearer(r, tm, rev)
		if err != nil {
			httpx.WriteJSONError(w, http.StatusUnauthorized, "UNAUTHORIZED", err.Error())
			return
		}

		var body struct {
			TenantCode       string `json:"tenant_code"`
			BranchID         string `json:"branch_id,omitempty"`
			CustomerName     string `json:"customer_name"`
			CustomerPhone    string `json:"customer_phone"`
			CustomerEmail    string `json:"customer_email,omitempty"`
			PostalCode       string `json:"postal_code,omitempty"`
			DeliveryAddress  string `json:"delivery_address,omitempty"`
			FulfillmentType  string `json:"fulfillment_type"` // DELIVERY | PICKUP
			PaymentMethod    string `json:"payment_method"`   // PAY_ONLINE | PAY_ON_DELIVERY
			OnlinePaymentRef string `json:"online_payment_ref,omitempty"`
			ReturnURL        string `json:"return_url,omitempty"`
			OTP              string `json:"otp,omitempty"`
			Items            []struct {
				ItemID   string `json:"item_id"`
				QtyMilli int64  `json:"qty_milli"`
			} `json:"items"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			http.Error(w, `{"code":"BAD_REQUEST","message":"invalid json"}`, http.StatusBadRequest)
			return
		}
		tCode := strings.TrimSpace(body.TenantCode)
		if tCode == "" || len(body.Items) == 0 {
			http.Error(w, `{"code":"VALIDATION_ERROR","message":"tenant_code and at least one item are required"}`, http.StatusBadRequest)
			return
		}
		normPhone, vErr := auth.ValidatePhone(body.CustomerPhone)
		if vErr != nil {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusBadRequest)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"code":    "VALIDATION_ERROR",
				"message": vErr.Error(),
			})
			return
		}
		body.CustomerPhone = normPhone

		verified, _, pCode, pBody, pErr := checkIAMPhoneVerified(r.Context(), client, cfg, claims.Subject, normPhone)
		if pErr != nil || pCode >= 300 {
			forwardError(w, pCode, pBody, pErr)
			return
		}
		if !verified {
			if strings.TrimSpace(body.OTP) != "" {
				_, otpStatus, otpMsg := verifyPhoneOTPChallenge(r.Context(), client, cfg, claims.Subject, normPhone, body.OTP)
				if otpStatus >= 300 {
					w.Header().Set("Content-Type", "application/json")
					w.WriteHeader(otpStatus)
					_ = json.NewEncoder(w).Encode(map[string]any{
						"code":    "OTP_VERIFICATION_FAILED",
						"message": otpMsg,
					})
					return
				}
			} else {
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusForbidden)
				_ = json.NewEncoder(w).Encode(map[string]any{
					"code":    "PHONE_VERIFICATION_REQUIRED",
					"message": "First-time purchase with this phone number requires OTP verification.",
					"phone":   normPhone,
				})
				return
			}
		}

		tenBase := strings.TrimRight(cfg.TenantURL, "/")
		code, tenBody, err := callServiceJSON(r.Context(), client, http.MethodGet, tenBase+"/internal/v1/tenants/resolve?code="+url.QueryEscape(tCode), nil, nil, cfg.InternalSecret)
		if err != nil || code >= 300 {
			forwardError(w, code, tenBody, err)
			return
		}
		var resolved struct {
			TenantID    string `json:"tenant_id"`
			TenantCode  string `json:"tenant_code"`
			CompanyName string `json:"company_name"`
		}
		_ = json.Unmarshal(tenBody, &resolved)

		catalog, iCode, iBody, iErr := fetchShopInventory(r, cfg, resolved.TenantID, resolved.TenantCode)
		if iErr != nil || iCode >= 300 {
			forwardError(w, iCode, iBody, iErr)
			return
		}
		byID := make(map[string]inventoryItemRaw, len(catalog))
		for _, it := range catalog {
			byID[it.ItemID] = it
		}

		lines := make([]map[string]any, 0, len(body.Items))
		branchID := strings.TrimSpace(body.BranchID)
		for _, reqLine := range body.Items {
			it, ok := byID[reqLine.ItemID]
			if !ok {
				http.Error(w, `{"code":"VALIDATION_ERROR","message":"ordered item not found in shop"}`, http.StatusBadRequest)
				return
			}
			if reqLine.QtyMilli <= 0 || it.CurrentStockMilli < reqLine.QtyMilli {
				http.Error(w, `{"code":"CONFLICT","message":"insufficient stock for `+it.Name+`"}`, http.StatusConflict)
				return
			}
			if branchID == "" && it.BranchID != "" {
				branchID = it.BranchID
			}
			offerDisc := computeOfferDiscountPaise(it, reqLine.QtyMilli)
			lines = append(lines, map[string]any{
				"item_id":              it.ItemID,
				"branch_id":            it.BranchID,
				"sku":                  it.SKU,
				"name":                 it.Name,
				"uom":                  it.UOM,
				"hsn_code":             it.HSNCode,
				"tax_category":         it.TaxCategory,
				"qty_milli":            reqLine.QtyMilli,
				"unit_price_paise":     it.SellingPricePaise,
				"offer_discount_paise": offerDisc,
				"gst_rate_bps":         it.GSTRateBps,
				"cess_bps":             it.CessBps,
				"tax_inclusive":        it.TaxInclusive,
				"line_total_paise":     estimateLineTotalPaise(it, reqLine.QtyMilli, offerDisc),
			})
		}

		salesBase := strings.TrimRight(cfg.SalesURL, "/")
		ordCtx := tenant.SecurityContext{
			TenantID:    resolved.TenantID,
			TenantCode:  resolved.TenantCode,
			BranchID:    branchID,
			ActorID:     claims.Subject,
			RoleName:    "CUSTOMER",
			Permissions: map[string]struct{}{"customer:shop": {}},
		}

		useOnlineGateway := strings.EqualFold(strings.TrimSpace(body.PaymentMethod), "PAY_ONLINE") && cfg.Payment != nil && cfg.Payment.Enabled()
		initPayStatus := ""
		initPayProvider := ""
		if useOnlineGateway {
			initPayStatus = "PENDING_ONLINE"
			initPayProvider = cfg.Payment.Name()
		}

		oCode, oBody, oErr := callServiceJSON(r.Context(), client, http.MethodPost, salesBase+"/internal/v1/orders", map[string]any{
			"tenant_id":            resolved.TenantID,
			"tenant_code":          resolved.TenantCode,
			"company_name":         resolved.CompanyName,
			"branch_id":            branchID,
			"customer_user_id":     claims.Subject,
			"customer_name":        strings.TrimSpace(body.CustomerName),
			"customer_phone":       strings.TrimSpace(body.CustomerPhone),
			"customer_email":       strings.TrimSpace(body.CustomerEmail),
			"customer_postal_code": strings.TrimSpace(body.PostalCode),
			"delivery_address":     strings.TrimSpace(body.DeliveryAddress),
			"fulfillment_type":     body.FulfillmentType,
			"payment_method":       body.PaymentMethod,
			"payment_status":       initPayStatus,
			"payment_provider":     initPayProvider,
			"online_payment_ref":   body.OnlinePaymentRef,
			"lines":                lines,
		}, &ordCtx, cfg.InternalSecret)
		if oErr != nil || oCode >= 300 {
			forwardError(w, oCode, oBody, oErr)
			return
		}
		if useOnlineGateway {
			var ordMap map[string]any
			if uErr := json.Unmarshal(oBody, &ordMap); uErr != nil {
				http.Error(w, `{"code":"INTERNAL_ERROR","message":"invalid order response"}`, http.StatusBadGateway)
				return
			}
			ordID, _ := ordMap["order_id"].(string)
			ordNo, _ := ordMap["order_number"].(string)
			estTotalF, _ := ordMap["estimated_total_paise"].(float64)
			estTotal := int64(math.Round(estTotalF))

			safeRetURL := ""
			if isSafeReturnURL(body.ReturnURL, cfg.AllowedOrigins, cfg.Env) {
				safeRetURL = strings.TrimSpace(body.ReturnURL)
			}
			paySess, pErr := cfg.Payment.CreateOrder(r.Context(), payment.CreateOrderRequest{
				OrderID:       ordID,
				OrderNumber:   ordNo,
				TenantID:      resolved.TenantID,
				AmountPaise:   estTotal,
				CustomerID:    claims.Subject,
				CustomerName:  strings.TrimSpace(body.CustomerName),
				CustomerPhone: normPhone,
				CustomerEmail: strings.TrimSpace(body.CustomerEmail),
				ReturnURL:     safeRetURL,
			})
			if pErr != nil {
				_, _, _ = recordOrderPaymentUpdate(r.Context(), client, salesBase, ordID, &ordCtx, cfg.InternalSecret, map[string]any{
					"payment_status":    "PAYMENT_FAILED",
					"payment_provider":  cfg.Payment.Name(),
					"error_code":        "GATEWAY_ORDER_CREATE_FAILED",
					"error_reason":      "gateway_order_creation_failed",
					"error_source":      "gateway",
					"error_step":        "order_creation",
					"error_description": pErr.Error(),
					"trace_id":          requestTraceID(r),
				})
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusBadGateway)
				_ = json.NewEncoder(w).Encode(map[string]any{
					"code":     "PAYMENT_GATEWAY_ERROR",
					"message":  pErr.Error(),
					"order_id": ordID,
				})
				return
			}
			_, updBody, updErr := recordOrderPaymentUpdate(r.Context(), client, salesBase, ordID, &ordCtx, cfg.InternalSecret, map[string]any{
				"payment_status":   "PENDING_ONLINE",
				"payment_provider": paySess.Provider,
				"gateway_order_id": paySess.GatewayOrderID,
				"trace_id":         requestTraceID(r),
			})
			if updErr == nil && len(updBody) > 0 {
				var updatedMap map[string]any
				if json.Unmarshal(updBody, &updatedMap) == nil {
					ordMap = updatedMap
				}
			} else {
				ordMap["gateway_order_id"] = paySess.GatewayOrderID
			}
			ordMap["payment_session"] = paySess
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusCreated)
			_ = json.NewEncoder(w).Encode(ordMap)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write(oBody)
	}
}

func handleMarketplacePaymentConfig(cfg Config) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		p := cfg.Payment
		if p == nil {
			p = payment.NewNoneProvider()
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(p.ClientConfig())
	}
}

type marketplaceOrderSummary struct {
	OrderID         string `json:"order_id"`
	OrderNumber     string `json:"order_number"`
	TenantID        string `json:"tenant_id"`
	CustomerUserID  string `json:"customer_user_id"`
	CustomerName    string `json:"customer_name"`
	CustomerPhone   string `json:"customer_phone"`
	CustomerEmail   string `json:"customer_email"`
	EstimatedTotal  int64  `json:"estimated_total_paise"`
	PaymentMethod   string `json:"payment_method"`
	PaymentStatus   string `json:"payment_status"`
	PaymentProvider string `json:"payment_provider"`
	GatewayOrderID  string `json:"gateway_order_id"`
	Status          string `json:"status"`
	PaymentAttempts []any  `json:"payment_attempts"`
}

func requestTraceID(r *http.Request) string {
	if r == nil {
		return ""
	}
	if tc, ok := telemetry.TraceFromContext(r.Context()); ok && tc.TraceID != "" {
		return tc.TraceID
	}
	return strings.TrimSpace(r.Header.Get("X-Trace-Id"))
}

func recordOrderPaymentUpdate(ctx context.Context, client *http.Client, salesBase, orderID string, sc *tenant.SecurityContext, internalSecret []byte, payload map[string]any) (int, []byte, error) {
	return callServiceJSON(ctx, client, http.MethodPost, salesBase+"/internal/v1/orders/"+url.PathEscape(strings.TrimSpace(orderID))+"/payment", payload, sc, internalSecret)
}

func handleMarketplaceVerifyPayment(cfg Config, tm *auth.TokenManager, rev auth.RevocationChecker) http.HandlerFunc {
	client := httpx.NewCloudRunClient(10 * time.Second)
	return func(w http.ResponseWriter, r *http.Request) {
		claims, err := verifyCustomerBearer(r, tm, rev)
		if err != nil {
			httpx.WriteJSONError(w, http.StatusUnauthorized, "UNAUTHORIZED", err.Error())
			return
		}
		if cfg.Payment == nil || !cfg.Payment.Enabled() {
			http.Error(w, `{"code":"BAD_REQUEST","message":"online payment gateway is not enabled"}`, http.StatusBadRequest)
			return
		}
		var body struct {
			OrderID        string `json:"order_id"`
			GatewayOrderID string `json:"gateway_order_id"`
			PaymentID      string `json:"payment_id,omitempty"`
			Signature      string `json:"signature,omitempty"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil || strings.TrimSpace(body.OrderID) == "" {
			http.Error(w, `{"code":"BAD_REQUEST","message":"order_id is required"}`, http.StatusBadRequest)
			return
		}

		traceID := requestTraceID(r)
		salesBase := strings.TrimRight(cfg.SalesURL, "/")
		sc := tenant.SecurityContext{
			TenantID:    "marketplace",
			ActorID:     claims.Subject,
			RoleName:    "CUSTOMER",
			TraceID:     traceID,
			Permissions: map[string]struct{}{"customer:shop": {}},
		}
		oCode, oBody, oErr := callServiceJSON(r.Context(), client, http.MethodGet, salesBase+"/internal/v1/orders/"+url.PathEscape(strings.TrimSpace(body.OrderID)), nil, &sc, cfg.InternalSecret)
		if oErr != nil || oCode >= 300 {
			forwardError(w, oCode, oBody, oErr)
			return
		}
		var ord marketplaceOrderSummary
		if err := json.Unmarshal(oBody, &ord); err != nil {
			http.Error(w, `{"code":"INTERNAL_ERROR"}`, http.StatusInternalServerError)
			return
		}
		if ord.CustomerUserID != claims.Subject {
			http.Error(w, `{"code":"FORBIDDEN","message":"order does not belong to current customer"}`, http.StatusForbidden)
			return
		}
		if ord.TenantID != "" {
			sc.TenantID = ord.TenantID
		}
		gwOrdID := strings.TrimSpace(ord.GatewayOrderID)
		if gwOrdID == "" {
			httpx.WriteJSONError(w, http.StatusConflict, "GATEWAY_ORDER_MISSING", "order does not have an active online payment session")
			return
		}
		if body.GatewayOrderID != "" && gwOrdID != strings.TrimSpace(body.GatewayOrderID) {
			httpx.WriteJSONError(w, http.StatusBadRequest, "VALIDATION_ERROR", "gateway_order_id mismatch")
			return
		}

		res, vErr := cfg.Payment.VerifyPayment(r.Context(), payment.VerifyRequest{
			OrderID:             ord.OrderID,
			ExpectedAmountPaise: ord.EstimatedTotal,
			GatewayOrderID:      gwOrdID,
			PaymentID:           strings.TrimSpace(body.PaymentID),
			Signature:           strings.TrimSpace(body.Signature),
		})
		if vErr != nil {
			details := &payment.PaymentFailureDetails{
				PaymentID:        strings.TrimSpace(body.PaymentID),
				ErrorCode:        "PAYMENT_VERIFICATION_FAILED",
				ErrorReason:      "gateway_verification_failed",
				ErrorSource:      "gateway",
				ErrorStep:        "payment_verification",
				ErrorDescription: vErr.Error(),
			}
			var failErr *payment.PaymentFailureError
			if errors.As(vErr, &failErr) && failErr.Details != nil {
				details = failErr.Details
				if details.PaymentID == "" {
					details.PaymentID = strings.TrimSpace(body.PaymentID)
				}
			} else if errors.Is(vErr, payment.ErrInvalidSignature) {
				details.ErrorCode = "INVALID_SIGNATURE"
				details.ErrorReason = "signature_mismatch"
				details.ErrorSource = "security"
			}
			_, failBody, failSaveErr := recordOrderPaymentUpdate(r.Context(), client, salesBase, ord.OrderID, &sc, cfg.InternalSecret, map[string]any{
				"payment_status":     "PAYMENT_FAILED",
				"payment_provider":   cfg.Payment.Name(),
				"gateway_order_id":   gwOrdID,
				"online_payment_ref": details.PaymentID,
				"method":             details.Method,
				"error_code":         details.ErrorCode,
				"error_reason":       details.ErrorReason,
				"error_source":       details.ErrorSource,
				"error_step":         details.ErrorStep,
				"error_description":  details.ErrorDescription,
				"trace_id":           traceID,
			})
			var updatedOrd any
			if failSaveErr == nil && len(failBody) > 0 {
				_ = json.Unmarshal(failBody, &updatedOrd)
			}
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusBadRequest)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"code":                "PAYMENT_VERIFICATION_FAILED",
				"message":             vErr.Error(),
				"failure_code":        details.ErrorCode,
				"failure_reason":      details.ErrorReason,
				"failure_source":      details.ErrorSource,
				"failure_step":        details.ErrorStep,
				"failure_description": details.ErrorDescription,
				"trace_id":            traceID,
				"order":               updatedOrd,
			})
			return
		}

		uCode, uBody, uErr := recordOrderPaymentUpdate(r.Context(), client, salesBase, ord.OrderID, &sc, cfg.InternalSecret, map[string]any{
			"payment_status":     res.Status,
			"payment_provider":   res.Provider,
			"gateway_order_id":   res.GatewayOrderID,
			"online_payment_ref": res.PaymentID,
			"method":             res.Method,
			"trace_id":           traceID,
		})
		if uErr != nil || uCode >= 300 {
			forwardError(w, uCode, uBody, uErr)
			return
		}
		var updatedOrder any
		_ = json.Unmarshal(uBody, &updatedOrder)
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"verified": true,
			"trace_id": traceID,
			"order":    updatedOrder,
		})
	}
}

func handleMarketplaceReportPaymentFailure(cfg Config, tm *auth.TokenManager, rev auth.RevocationChecker) http.HandlerFunc {
	client := httpx.NewCloudRunClient(10 * time.Second)
	return func(w http.ResponseWriter, r *http.Request) {
		claims, err := verifyCustomerBearer(r, tm, rev)
		if err != nil {
			httpx.WriteJSONError(w, http.StatusUnauthorized, "UNAUTHORIZED", err.Error())
			return
		}
		var body struct {
			OrderID          string `json:"order_id"`
			GatewayOrderID   string `json:"gateway_order_id,omitempty"`
			PaymentID        string `json:"payment_id,omitempty"`
			Method           string `json:"method,omitempty"`
			ErrorCode        string `json:"error_code,omitempty"`
			ErrorReason      string `json:"error_reason,omitempty"`
			ErrorSource      string `json:"error_source,omitempty"`
			ErrorStep        string `json:"error_step,omitempty"`
			ErrorDescription string `json:"error_description,omitempty"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil || strings.TrimSpace(body.OrderID) == "" {
			http.Error(w, `{"code":"BAD_REQUEST","message":"order_id is required"}`, http.StatusBadRequest)
			return
		}

		traceID := requestTraceID(r)
		salesBase := strings.TrimRight(cfg.SalesURL, "/")
		sc := tenant.SecurityContext{
			TenantID:    "marketplace",
			ActorID:     claims.Subject,
			RoleName:    "CUSTOMER",
			TraceID:     traceID,
			Permissions: map[string]struct{}{"customer:shop": {}},
		}
		oCode, oBody, oErr := callServiceJSON(r.Context(), client, http.MethodGet, salesBase+"/internal/v1/orders/"+url.PathEscape(strings.TrimSpace(body.OrderID)), nil, &sc, cfg.InternalSecret)
		if oErr != nil || oCode >= 300 {
			forwardError(w, oCode, oBody, oErr)
			return
		}
		var ord marketplaceOrderSummary
		if err := json.Unmarshal(oBody, &ord); err != nil {
			http.Error(w, `{"code":"INTERNAL_ERROR"}`, http.StatusInternalServerError)
			return
		}
		if ord.CustomerUserID != claims.Subject {
			http.Error(w, `{"code":"FORBIDDEN","message":"order does not belong to current customer"}`, http.StatusForbidden)
			return
		}
		if ord.TenantID != "" {
			sc.TenantID = ord.TenantID
		}

		gwOrdID := strings.TrimSpace(body.GatewayOrderID)
		if gwOrdID == "" {
			gwOrdID = strings.TrimSpace(ord.GatewayOrderID)
		}
		payID := strings.TrimSpace(body.PaymentID)
		method := strings.TrimSpace(body.Method)
		errCode := strings.TrimSpace(body.ErrorCode)
		errReason := strings.TrimSpace(body.ErrorReason)
		errSource := strings.TrimSpace(body.ErrorSource)
		errStep := strings.TrimSpace(body.ErrorStep)
		errDesc := strings.TrimSpace(body.ErrorDescription)

		if cfg.Payment != nil && cfg.Payment.Enabled() && gwOrdID != "" && errSource != "user_cancelled" {
			if gwFail, fErr := cfg.Payment.FetchLatestFailure(r.Context(), gwOrdID); fErr == nil && gwFail != nil {
				if gwFail.PaymentID != "" {
					payID = gwFail.PaymentID
				}
				if gwFail.Method != "" {
					method = gwFail.Method
				}
				if gwFail.ErrorCode != "" {
					errCode = gwFail.ErrorCode
				}
				if gwFail.ErrorReason != "" {
					errReason = gwFail.ErrorReason
				}
				if gwFail.ErrorSource != "" {
					errSource = gwFail.ErrorSource
				}
				if gwFail.ErrorStep != "" {
					errStep = gwFail.ErrorStep
				}
				if gwFail.ErrorDescription != "" {
					errDesc = gwFail.ErrorDescription
				}
			}
		}

		if errSource == "" {
			errSource = "gateway"
		}
		if errDesc == "" {
			errDesc = firstNonEmpty(errReason, "Payment attempt failed")
		}
		provider := strings.TrimSpace(ord.PaymentProvider)
		if provider == "" && cfg.Payment != nil {
			provider = cfg.Payment.Name()
		}

		uCode, uBody, uErr := recordOrderPaymentUpdate(r.Context(), client, salesBase, ord.OrderID, &sc, cfg.InternalSecret, map[string]any{
			"payment_status":     "PAYMENT_FAILED",
			"payment_provider":   provider,
			"gateway_order_id":   gwOrdID,
			"online_payment_ref": payID,
			"method":             method,
			"error_code":         errCode,
			"error_reason":       errReason,
			"error_source":       errSource,
			"error_step":         errStep,
			"error_description":  errDesc,
			"trace_id":           traceID,
		})
		if uErr != nil || uCode >= 300 {
			forwardError(w, uCode, uBody, uErr)
			return
		}
		var updatedOrder any
		_ = json.Unmarshal(uBody, &updatedOrder)
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"recorded": true,
			"trace_id": traceID,
			"order":    updatedOrder,
		})
	}
}

func handleMarketplaceRetryPayment(cfg Config, tm *auth.TokenManager, rev auth.RevocationChecker) http.HandlerFunc {
	client := httpx.NewCloudRunClient(10 * time.Second)
	return func(w http.ResponseWriter, r *http.Request) {
		claims, err := verifyCustomerBearer(r, tm, rev)
		if err != nil {
			httpx.WriteJSONError(w, http.StatusUnauthorized, "UNAUTHORIZED", err.Error())
			return
		}
		if cfg.Payment == nil || !cfg.Payment.Enabled() {
			http.Error(w, `{"code":"BAD_REQUEST","message":"online payment gateway is not enabled"}`, http.StatusBadRequest)
			return
		}
		orderID := strings.TrimSpace(r.PathValue("orderID"))
		if orderID == "" {
			http.Error(w, `{"code":"BAD_REQUEST","message":"orderID is required"}`, http.StatusBadRequest)
			return
		}
		var body struct {
			ReturnURL string `json:"return_url,omitempty"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)

		traceID := requestTraceID(r)
		salesBase := strings.TrimRight(cfg.SalesURL, "/")
		sc := tenant.SecurityContext{
			TenantID:    "marketplace",
			ActorID:     claims.Subject,
			RoleName:    "CUSTOMER",
			TraceID:     traceID,
			Permissions: map[string]struct{}{"customer:shop": {}},
		}
		oCode, oBody, oErr := callServiceJSON(r.Context(), client, http.MethodGet, salesBase+"/internal/v1/orders/"+url.PathEscape(orderID), nil, &sc, cfg.InternalSecret)
		if oErr != nil || oCode >= 300 {
			forwardError(w, oCode, oBody, oErr)
			return
		}
		var ord marketplaceOrderSummary
		if err := json.Unmarshal(oBody, &ord); err != nil {
			http.Error(w, `{"code":"INTERNAL_ERROR"}`, http.StatusInternalServerError)
			return
		}
		if ord.CustomerUserID != claims.Subject {
			http.Error(w, `{"code":"FORBIDDEN","message":"order does not belong to current customer"}`, http.StatusForbidden)
			return
		}
		if ord.TenantID != "" {
			sc.TenantID = ord.TenantID
		}
		if ord.Status == "CANCELLED" {
			http.Error(w, `{"code":"CONFLICT","message":"cancelled order cannot be paid"}`, http.StatusConflict)
			return
		}
		if ord.PaymentStatus == "PAID_ONLINE" {
			http.Error(w, `{"code":"CONFLICT","message":"order is already paid online"}`, http.StatusConflict)
			return
		}
		if !strings.EqualFold(ord.PaymentMethod, "PAY_ONLINE") {
			http.Error(w, `{"code":"BAD_REQUEST","message":"order was not placed with PAY_ONLINE"}`, http.StatusBadRequest)
			return
		}

		reqOrderID := ord.OrderID
		if cfg.Payment.Name() == payment.ProviderCashfree && ord.GatewayOrderID != "" {
			reqOrderID = fmt.Sprintf("%s-r%d", ord.OrderID, len(ord.PaymentAttempts)+2)
		}
		safeRetURL := ""
		if isSafeReturnURL(body.ReturnURL, cfg.AllowedOrigins, cfg.Env) {
			safeRetURL = strings.TrimSpace(body.ReturnURL)
		}
		paySess, pErr := cfg.Payment.CreateOrder(r.Context(), payment.CreateOrderRequest{
			OrderID:       reqOrderID,
			OrderNumber:   ord.OrderNumber,
			TenantID:      ord.TenantID,
			AmountPaise:   ord.EstimatedTotal,
			CustomerID:    claims.Subject,
			CustomerName:  ord.CustomerName,
			CustomerPhone: ord.CustomerPhone,
			CustomerEmail: ord.CustomerEmail,
			ReturnURL:     safeRetURL,
		})
		if pErr != nil {
			_, _, _ = recordOrderPaymentUpdate(r.Context(), client, salesBase, ord.OrderID, &sc, cfg.InternalSecret, map[string]any{
				"payment_status":    "PAYMENT_FAILED",
				"payment_provider":  cfg.Payment.Name(),
				"error_code":        "GATEWAY_RETRY_CREATE_FAILED",
				"error_reason":      "gateway_order_creation_failed",
				"error_source":      "gateway",
				"error_step":        "retry_order_creation",
				"error_description": pErr.Error(),
				"trace_id":          traceID,
			})
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusBadGateway)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"code":     "PAYMENT_GATEWAY_ERROR",
				"message":  pErr.Error(),
				"trace_id": traceID,
			})
			return
		}

		uCode, uBody, uErr := recordOrderPaymentUpdate(r.Context(), client, salesBase, ord.OrderID, &sc, cfg.InternalSecret, map[string]any{
			"payment_status":   "PENDING_ONLINE",
			"payment_provider": paySess.Provider,
			"gateway_order_id": paySess.GatewayOrderID,
			"trace_id":         traceID,
		})
		if uErr != nil || uCode >= 300 {
			forwardError(w, uCode, uBody, uErr)
			return
		}
		var updatedOrder any
		_ = json.Unmarshal(uBody, &updatedOrder)
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"order":           updatedOrder,
			"payment_session": paySess,
			"trace_id":        traceID,
		})
	}
}

func firstNonEmpty(a, b string) string {
	if strings.TrimSpace(a) != "" {
		return a
	}
	return b
}

func handlePaymentWebhook(cfg Config) http.HandlerFunc {
	client := httpx.NewCloudRunClient(10 * time.Second)
	return func(w http.ResponseWriter, r *http.Request) {
		if cfg.Payment == nil || !cfg.Payment.Enabled() {
			http.Error(w, `{"code":"BAD_REQUEST","message":"payment webhooks disabled"}`, http.StatusBadRequest)
			return
		}
		rawBody, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
		if err != nil {
			http.Error(w, `{"code":"BAD_REQUEST"}`, http.StatusBadRequest)
			return
		}
		evt, err := cfg.Payment.ParseWebhook(r.PathValue("provider"), r.Header, rawBody)
		if err != nil {
			httpx.WriteJSONError(w, http.StatusUnauthorized, "UNAUTHORIZED", "invalid webhook signature")
			return
		}
		if evt.Status == "IGNORE" {
			w.WriteHeader(http.StatusOK)
			return
		}
		if cfg.CacheStore != nil {
			evtID := strings.TrimSpace(evt.EventID)
			if evtID == "" {
				evtID = firstNonEmpty(evt.PaymentID, evt.GatewayOrderID) + ":" + evt.Status
			}
			if evtID != ":" {
				dedupKey := "pay_wh_evt:" + evt.Provider + ":" + evtID
				if cnt, _, incrErr := cfg.CacheStore.IncrWithTTL(r.Context(), dedupKey, 24*time.Hour); incrErr == nil && cnt > 1 {
					w.WriteHeader(http.StatusOK)
					return
				}
			}
		}
		orderID := strings.TrimSpace(evt.OrderID)
		if idx := strings.Index(orderID, "-r"); idx > 0 {
			orderID = orderID[:idx]
		}
		if orderID == "" {
			orderID = strings.TrimSpace(evt.GatewayOrderID)
		}
		if orderID == "" {
			w.WriteHeader(http.StatusOK)
			return
		}
		targetStatus := "PAID_ONLINE"
		if evt.Status == "FAILED" {
			targetStatus = "PAYMENT_FAILED"
		}
		traceID := requestTraceID(r)
		salesBase := strings.TrimRight(cfg.SalesURL, "/")
		sc := tenant.SecurityContext{
			TenantID:    "marketplace",
			ActorID:     "payment_webhook_" + evt.Provider,
			RoleName:    "SYSTEM_WEBHOOK",
			TraceID:     traceID,
			Permissions: map[string]struct{}{"customer:shop": {}},
		}
		payload := map[string]any{
			"payment_status":       targetStatus,
			"payment_provider":     evt.Provider,
			"gateway_order_id":     evt.GatewayOrderID,
			"online_payment_ref":   evt.PaymentID,
			"webhook_amount_paise": evt.AmountPaise,
			"webhook_currency":     evt.Currency,
			"method":               evt.Method,
			"trace_id":             traceID,
		}
		if evt.Failure != nil {
			if evt.Failure.PaymentID != "" {
				payload["online_payment_ref"] = evt.Failure.PaymentID
			}
			if evt.Failure.Method != "" {
				payload["method"] = evt.Failure.Method
			}
			payload["error_code"] = evt.Failure.ErrorCode
			payload["error_reason"] = evt.Failure.ErrorReason
			payload["error_source"] = evt.Failure.ErrorSource
			payload["error_step"] = evt.Failure.ErrorStep
			payload["error_description"] = evt.Failure.ErrorDescription
		}
		code, body, callErr := recordOrderPaymentUpdate(r.Context(), client, salesBase, orderID, &sc, cfg.InternalSecret, payload)
		if callErr != nil || code >= 300 {
			forwardError(w, code, body, callErr)
			return
		}
		w.WriteHeader(http.StatusOK)
	}
}

func handleMarketplaceMyOrders(cfg Config, tm *auth.TokenManager, rev auth.RevocationChecker) http.HandlerFunc {
	client := httpx.NewCloudRunClient(8 * time.Second)
	return func(w http.ResponseWriter, r *http.Request) {
		claims, err := verifyCustomerBearer(r, tm, rev)
		if err != nil {
			httpx.WriteJSONError(w, http.StatusUnauthorized, "UNAUTHORIZED", err.Error())
			return
		}
		salesBase := strings.TrimRight(cfg.SalesURL, "/")
		ctxSc := tenant.SecurityContext{
			TenantID:    "marketplace",
			ActorID:     claims.Subject,
			RoleName:    "CUSTOMER",
			Permissions: map[string]struct{}{"customer:shop": {}},
		}
		code, body, err := callServiceJSON(r.Context(), client, http.MethodGet, salesBase+"/internal/v1/orders/my?user_id="+url.QueryEscape(claims.Subject), nil, &ctxSc, cfg.InternalSecret)
		if err != nil || code >= 300 {
			forwardError(w, code, body, err)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(code)
		_, _ = w.Write(body)
	}
}
