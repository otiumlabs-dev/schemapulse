package api

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"
	"time"

	"github.com/otiumlabs-dev/otium-serverless-kit/pkg/polar"
	"github.com/otiumlabs-dev/otium-serverless-kit/pkg/safehttp"
	"github.com/otiumlabs-dev/schemapulse-backend/internal/store"
)

func TestPublicDiffAuthAndSSRFGuard(t *testing.T) {
	now := time.Unix(1735600000, 0).UTC()
	secret := "whsec_" + base64.StdEncoding.EncodeToString([]byte("schemapulse-polar-secret-32bytes"))
	ms := store.NewMemoryStore()

	h := NewHandler(Config{
		Store:              ms,
		PolarWebhookSecret: secret,
		HTTPClient:         safehttp.NewClient(),
		Now:                func() time.Time { return now },
	})

	// 1. Public /v1/diff
	diffBody := []byte(`{"baseline":{"id":1,"status":"ok"},"current":{"id":"1"}}`)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/v1/diff", bytes.NewReader(diffBody)))
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 on /v1/diff, got %d: %s", rec.Code, rec.Body.String())
	}

	// 2. Provision via Polar webhook
	activeBody := []byte(`{"type":"subscription.active","data":{"id":"sub_9","status":"active","customer":{"id":"cust_9","email":"ops@example.com"}}}`)
	sig, _ := polar.SignPayload(secret, "msg_9", now, activeBody)
	req := httptest.NewRequest(http.MethodPost, "/webhooks/polar", bytes.NewReader(activeBody))
	req.Header.Set(polar.HeaderWebhookID, "msg_9")
	req.Header.Set(polar.HeaderWebhookTimestamp, strconv.FormatInt(now.Unix(), 10))
	req.Header.Set(polar.HeaderWebhookSignature, sig)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 on webhook, got %d", rec.Code)
	}
	var prov struct {
		APIKey string `json:"api_key"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &prov)

	// 3. SSRF block on monitor creation
	badMon := []byte(`{"name":"imds","url":"http://169.254.169.254/latest/meta-data/"}`)
	req = httptest.NewRequest(http.MethodPost, "/v1/monitors", bytes.NewReader(badMon))
	req.Header.Set("Authorization", "Bearer "+prov.APIKey)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 SSRF block, got %d: %s", rec.Code, rec.Body.String())
	}

	// 4. Unauthorized access rejected
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/v1/monitors", nil))
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 without key, got %d", rec.Code)
	}
}
