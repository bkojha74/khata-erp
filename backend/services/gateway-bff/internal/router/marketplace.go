package router

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"math/big"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/khata-erp/backend/pkg/auth"
	"github.com/khata-erp/backend/pkg/httpx"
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
)

type storedPhoneOTP struct {
	Hash         []byte `json:"hash"`
	AttemptsLeft int    `json:"attempts_left"`
	SentAtUnix   int64  `json:"sent_at_unix"`
}

func verifyCustomerBearer(r *http.Request, tm *auth.TokenManager) (auth.Claims, error) {
	rawAuth := strings.TrimSpace(r.Header.Get("Authorization"))
	if !strings.HasPrefix(strings.ToLower(rawAuth), "bearer ") {
		return auth.Claims{}, errors.New("sign in required")
	}
	claims, err := tm.Verify(strings.TrimSpace(rawAuth[7:]))
	if err != nil || claims.Subject == "" {
		return auth.Claims{}, errors.New("invalid or expired token")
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
		challenge.AttemptsLeft--
		if challenge.AttemptsLeft <= 0 {
			_ = cfg.CacheStore.Delete(ctx, key)
			return nil, http.StatusTooManyRequests, "incorrect OTP; max attempts exceeded, please request a new OTP"
		}
		if updated, mErr := json.Marshal(challenge); mErr == nil {
			_ = cfg.CacheStore.Set(ctx, key, updated, phoneOTPTtl)
		}
		return nil, http.StatusUnauthorized, fmt.Sprintf("incorrect OTP (%d attempts remaining)", challenge.AttemptsLeft)
	}
	_ = cfg.CacheStore.Delete(ctx, key)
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

func handleMarketplacePhoneStatus(cfg Config, tm *auth.TokenManager) http.HandlerFunc {
	client := httpx.NewCloudRunClient(8 * time.Second)
	return func(w http.ResponseWriter, r *http.Request) {
		claims, err := verifyCustomerBearer(r, tm)
		if err != nil {
			http.Error(w, `{"code":"UNAUTHORIZED","message":"`+err.Error()+`"}`, http.StatusUnauthorized)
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

func handleMarketplaceSendPhoneOTP(cfg Config, tm *auth.TokenManager) http.HandlerFunc {
	client := httpx.NewCloudRunClient(8 * time.Second)
	return func(w http.ResponseWriter, r *http.Request) {
		claims, err := verifyCustomerBearer(r, tm)
		if err != nil {
			http.Error(w, `{"code":"UNAUTHORIZED","message":"`+err.Error()+`"}`, http.StatusUnauthorized)
			return
		}
		var body struct {
			Phone string `json:"phone"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			http.Error(w, `{"code":"BAD_REQUEST","message":"invalid json"}`, http.StatusBadRequest)
			return
		}
		normPhone, vErr := auth.ValidatePhone(body.Phone)
		if vErr != nil {
			http.Error(w, `{"code":"VALIDATION_ERROR","message":"`+vErr.Error()+`"}`, http.StatusBadRequest)
			return
		}

		// Check cooldown to avoid SMS flooding.
		key := phoneOTPKey(claims.Subject, normPhone)
		if existingRaw, gErr := cfg.CacheStore.Get(r.Context(), key); gErr == nil && len(existingRaw) > 0 {
			var existing storedPhoneOTP
			if json.Unmarshal(existingRaw, &existing) == nil && time.Now().Unix()-existing.SentAtUnix < phoneOTPRetrySeconds {
				waitSec := phoneOTPRetrySeconds - (time.Now().Unix() - existing.SentAtUnix)
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusTooManyRequests)
				_ = json.NewEncoder(w).Encode(map[string]any{
					"code":    "RATE_LIMITED",
					"message": fmt.Sprintf("Please wait %d seconds before requesting another OTP.", waitSec),
				})
				return
			}
		}

		otp, err := generateNumericOTP()
		if err != nil {
			http.Error(w, `{"code":"INTERNAL_ERROR","message":"failed to generate OTP"}`, http.StatusInternalServerError)
			return
		}
		payload, err := json.Marshal(storedPhoneOTP{
			Hash:         hashOTP(claims.Subject, normPhone, otp),
			AttemptsLeft: phoneOTPMaxAttempts,
			SentAtUnix:   time.Now().Unix(),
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
			if strings.EqualFold(strings.TrimSpace(cfg.Env), "production") && (nErr != nil || nCode >= 300) {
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
		if !strings.EqualFold(strings.TrimSpace(cfg.Env), "production") {
			resp["dev_otp"] = otp
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(resp)
	}
}

func handleMarketplaceVerifyPhoneOTP(cfg Config, tm *auth.TokenManager) http.HandlerFunc {
	client := httpx.NewCloudRunClient(8 * time.Second)
	return func(w http.ResponseWriter, r *http.Request) {
		claims, err := verifyCustomerBearer(r, tm)
		if err != nil {
			http.Error(w, `{"code":"UNAUTHORIZED","message":"`+err.Error()+`"}`, http.StatusUnauthorized)
			return
		}
		var body struct {
			Phone string `json:"phone"`
			OTP   string `json:"otp"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			http.Error(w, `{"code":"BAD_REQUEST","message":"invalid json"}`, http.StatusBadRequest)
			return
		}
		normPhone, vErr := auth.ValidatePhone(body.Phone)
		if vErr != nil {
			http.Error(w, `{"code":"VALIDATION_ERROR","message":"`+vErr.Error()+`"}`, http.StatusBadRequest)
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

func handleMarketplacePlaceOrder(cfg Config, tm *auth.TokenManager) http.HandlerFunc {
	client := httpx.NewCloudRunClient(8 * time.Second)
	return func(w http.ResponseWriter, r *http.Request) {
		claims, err := verifyCustomerBearer(r, tm)
		if err != nil {
			http.Error(w, `{"code":"UNAUTHORIZED","message":"`+err.Error()+`"}`, http.StatusUnauthorized)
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
			"online_payment_ref":   body.OnlinePaymentRef,
			"lines":                lines,
		}, &ordCtx, cfg.InternalSecret)
		if oErr != nil || oCode >= 300 {
			forwardError(w, oCode, oBody, oErr)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write(oBody)
	}
}

func handleMarketplaceMyOrders(cfg Config, tm *auth.TokenManager) http.HandlerFunc {
	client := httpx.NewCloudRunClient(8 * time.Second)
	return func(w http.ResponseWriter, r *http.Request) {
		rawAuth := strings.TrimSpace(r.Header.Get("Authorization"))
		if !strings.HasPrefix(strings.ToLower(rawAuth), "bearer ") {
			http.Error(w, `{"code":"UNAUTHORIZED","message":"sign in to view orders"}`, http.StatusUnauthorized)
			return
		}
		claims, err := tm.Verify(strings.TrimSpace(rawAuth[7:]))
		if err != nil || claims.Subject == "" {
			http.Error(w, `{"code":"UNAUTHORIZED","message":"invalid or expired token"}`, http.StatusUnauthorized)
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
