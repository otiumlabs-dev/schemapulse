package api

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/otiumlabs-dev/otium-serverless-kit/pkg/httputil"
	"github.com/otiumlabs-dev/otium-serverless-kit/pkg/polar"
	"github.com/otiumlabs-dev/otium-serverless-kit/pkg/safehttp"
	"github.com/otiumlabs-dev/schemapulse-backend/internal/schema"
	"github.com/otiumlabs-dev/schemapulse-backend/internal/store"
)

type Config struct {
	Store              store.Store
	PolarWebhookSecret string
	HTTPClient         *safehttp.Client
	PublicRateLimit    int
	AllowOrigin        string
	Now                func() time.Time
}

type Server struct {
	store       store.Store
	polarSecret string
	safeClient  *safehttp.Client
	limiter     *httputil.InMemoryRateLimiter
	nowFn       func() time.Time
}

type diffRequest struct {
	Baseline json.RawMessage `json:"baseline"`
	Current  json.RawMessage `json:"current"`
}

type createMonitorRequest struct {
	Name         string          `json:"name"`
	URL          string          `json:"url"`
	WebhookURL   string          `json:"webhook_url"`
	MaxLatencyMs int64           `json:"max_latency_ms"`
	MinTLSDays   int             `json:"min_tls_days"`
	Baseline     json.RawMessage `json:"baseline"`
}

func NewHandler(cfg Config) http.Handler {
	sc := cfg.HTTPClient
	if sc == nil {
		sc = safehttp.NewClient()
	}
	nowFn := cfg.Now
	if nowFn == nil {
		nowFn = func() time.Time { return time.Now().UTC() }
	}
	rl := cfg.PublicRateLimit
	if rl <= 0 {
		rl = 60
	}
	s := &Server{
		store:       cfg.Store,
		polarSecret: cfg.PolarWebhookSecret,
		safeClient:  sc,
		limiter:     httputil.NewRateLimiter(rl, time.Minute),
		nowFn:       nowFn,
	}

	mux := http.NewServeMux()
	mux.HandleFunc("GET /health", s.handleHealth)
	mux.HandleFunc("POST /v1/diff", s.withRateLimit(s.handlePublicDiff))
	mux.HandleFunc("GET /v1/monitors", s.withAuth(s.handleListMonitors))
	mux.HandleFunc("POST /v1/monitors", s.withAuth(s.handleCreateMonitor))
	mux.HandleFunc("GET /v1/monitors/{id}/runs", s.withAuth(s.handleListRuns))
	mux.HandleFunc("DELETE /v1/monitors/{id}", s.withAuth(s.handleDeleteMonitor))
	mux.HandleFunc("POST /webhooks/polar", s.handlePolarWebhook)

	return httputil.SecurityHeaders(mux, cfg.AllowOrigin)
}

type ctxKey string

const accountCtxKey ctxKey = "account"

func (s *Server) withRateLimit(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !s.limiter.Allow(httputil.ClientIP(r)) {
			httputil.WriteError(w, http.StatusTooManyRequests, "rate_limited", "Too many requests; please retry shortly.")
			return
		}
		next(w, r)
	}
}

func (s *Server) withAuth(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		rawKey := httputil.ExtractBearerToken(r.Header)
		if rawKey == "" {
			httputil.WriteError(w, http.StatusUnauthorized, "missing_api_key", "Provide Authorization: Bearer sp_live_...")
			return
		}
		acc, err := s.store.GetAccountByKeyHash(r.Context(), httputil.HashAPIKey(rawKey))
		if err != nil {
			httputil.WriteError(w, http.StatusUnauthorized, "invalid_api_key", "API key not recognized.")
			return
		}
		if acc.Status != "active" {
			httputil.WriteError(w, http.StatusForbidden, "subscription_inactive", "Subscription is not active.")
			return
		}
		ctx := context.WithValue(r.Context(), accountCtxKey, acc)
		next(w, r.WithContext(ctx))
	}
}

func (s *Server) handleHealth(w http.ResponseWriter, _ *http.Request) {
	httputil.WriteJSON(w, http.StatusOK, map[string]string{
		"status":  "ok",
		"service": "schemapulse-backend",
	})
}

func (s *Server) handlePublicDiff(w http.ResponseWriter, r *http.Request) {
	var req diffRequest
	if err := httputil.DecodeJSON(r.Body, &req, 512<<10); err != nil {
		httputil.WriteError(w, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}
	baseVal, err := schema.ParseJSON(req.Baseline)
	if err != nil {
		httputil.WriteError(w, http.StatusBadRequest, "invalid_baseline", err.Error())
		return
	}
	currVal, err := schema.ParseJSON(req.Current)
	if err != nil {
		httputil.WriteError(w, http.StatusBadRequest, "invalid_current", err.Error())
		return
	}
	report := schema.Compare(baseVal, currVal)
	httputil.WriteJSON(w, http.StatusOK, map[string]any{
		"report": report,
		"schema": schema.InferJSONSchema(currVal),
	})
}

func (s *Server) handleListMonitors(w http.ResponseWriter, r *http.Request) {
	acc := r.Context().Value(accountCtxKey).(store.Account)
	list, err := s.store.ListMonitorsByCustomer(r.Context(), acc.CustomerID)
	if err != nil {
		httputil.WriteError(w, http.StatusInternalServerError, "store_error", "Failed to list monitors.")
		return
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]any{
		"count":    len(list),
		"monitors": list,
	})
}

func (s *Server) handleCreateMonitor(w http.ResponseWriter, r *http.Request) {
	acc := r.Context().Value(accountCtxKey).(store.Account)
	var req createMonitorRequest
	if err := httputil.DecodeJSON(r.Body, &req, 256<<10); err != nil {
		httputil.WriteError(w, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}
	req.URL = strings.TrimSpace(req.URL)
	req.WebhookURL = strings.TrimSpace(req.WebhookURL)
	if req.URL == "" {
		httputil.WriteError(w, http.StatusBadRequest, "missing_url", "url is required.")
		return
	}
	if err := s.safeClient.ValidatePublicURL(r.Context(), req.URL); err != nil {
		httputil.WriteError(w, http.StatusBadRequest, "invalid_url", err.Error())
		return
	}
	if req.WebhookURL != "" {
		if err := s.safeClient.ValidatePublicURL(r.Context(), req.WebhookURL); err != nil {
			httputil.WriteError(w, http.StatusBadRequest, "invalid_webhook_url", err.Error())
			return
		}
	}

	baselineStr := ""
	if len(req.Baseline) > 0 {
		if _, err := schema.ParseJSON(req.Baseline); err != nil {
			httputil.WriteError(w, http.StatusBadRequest, "invalid_baseline", err.Error())
			return
		}
		baselineStr = string(req.Baseline)
	}

	existing, err := s.store.ListMonitorsByCustomer(r.Context(), acc.CustomerID)
	if err != nil {
		httputil.WriteError(w, http.StatusInternalServerError, "store_error", "Failed to check monitor quota.")
		return
	}
	limit := 10
	if acc.Plan == "team" {
		limit = 50
	}
	if len(existing) >= limit {
		httputil.WriteError(w, http.StatusBadRequest, "quota_exceeded", "Monitor plan quota reached.")
		return
	}

	name := strings.TrimSpace(req.Name)
	if name == "" {
		name = req.URL
	}
	minTLS := req.MinTLSDays
	if minTLS <= 0 {
		minTLS = 14
	}
	mon := store.Monitor{
		ID:           randomID("mon_"),
		CustomerID:   acc.CustomerID,
		Name:         name,
		URL:          req.URL,
		WebhookURL:   req.WebhookURL,
		MaxLatencyMs: req.MaxLatencyMs,
		MinTLSDays:   minTLS,
		Enabled:      true,
		BaselineJSON: baselineStr,
		CreatedAt:    s.nowFn(),
	}
	if err := s.store.UpsertMonitor(r.Context(), mon); err != nil {
		httputil.WriteError(w, http.StatusInternalServerError, "store_error", "Failed to save monitor.")
		return
	}
	httputil.WriteJSON(w, http.StatusCreated, mon)
}

func (s *Server) handleListRuns(w http.ResponseWriter, r *http.Request) {
	acc := r.Context().Value(accountCtxKey).(store.Account)
	id := r.PathValue("id")
	if _, err := s.store.GetMonitor(r.Context(), acc.CustomerID, id); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			httputil.WriteError(w, http.StatusNotFound, "not_found", "Monitor not found.")
			return
		}
		httputil.WriteError(w, http.StatusInternalServerError, "store_error", "Failed to load monitor.")
		return
	}
	limit := 30
	if raw := r.URL.Query().Get("limit"); raw != "" {
		if n, err := strconv.Atoi(raw); err == nil && n > 0 && n <= 200 {
			limit = n
		}
	}
	runs, err := s.store.ListRunLogs(r.Context(), id, limit)
	if err != nil {
		httputil.WriteError(w, http.StatusInternalServerError, "store_error", "Failed to load run logs.")
		return
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]any{
		"monitor_id": id,
		"count":      len(runs),
		"runs":       runs,
	})
}

func (s *Server) handleDeleteMonitor(w http.ResponseWriter, r *http.Request) {
	acc := r.Context().Value(accountCtxKey).(store.Account)
	id := r.PathValue("id")
	if err := s.store.DeleteMonitor(r.Context(), acc.CustomerID, id); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			httputil.WriteError(w, http.StatusNotFound, "not_found", "Monitor not found.")
			return
		}
		httputil.WriteError(w, http.StatusInternalServerError, "store_error", "Failed to delete monitor.")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handlePolarWebhook(w http.ResponseWriter, r *http.Request) {
	if s.polarSecret == "" {
		httputil.WriteError(w, http.StatusServiceUnavailable, "webhook_unconfigured", "POLAR_WEBHOOK_SECRET is not set.")
		return
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, 512<<10))
	if err != nil {
		httputil.WriteError(w, http.StatusBadRequest, "read_error", "Failed to read webhook body.")
		return
	}
	ev, err := polar.VerifyWebhook(s.polarSecret, r.Header, body, s.nowFn())
	if err != nil {
		httputil.WriteError(w, http.StatusUnauthorized, "invalid_signature", err.Error())
		return
	}

	if polar.IsEntitlementActive(ev.Type) {
		sub, err := ev.ParseSubscription()
		if err != nil || sub.CustomerID == "" {
			httputil.WriteError(w, http.StatusBadRequest, "invalid_payload", "Missing customer_id.")
			return
		}
		apiKey, err := httputil.GenerateAPIKey("sp_live_")
		if err != nil {
			httputil.WriteError(w, http.StatusInternalServerError, "keygen_error", "Failed to generate API key.")
			return
		}
		acc := store.Account{
			CustomerID:     sub.CustomerID,
			SubscriptionID: sub.ID,
			Email:          sub.CustomerEmail(),
			Plan:           "starter",
			Status:         "active",
			APIKeyHash:     httputil.HashAPIKey(apiKey),
			UpdatedAt:      s.nowFn(),
		}
		if err := s.store.UpsertAccount(r.Context(), acc); err != nil {
			httputil.WriteError(w, http.StatusInternalServerError, "store_error", "Failed to persist account.")
			return
		}
		httputil.WriteJSON(w, http.StatusOK, map[string]any{
			"status":      "provisioned",
			"customer_id": acc.CustomerID,
			"api_key":     apiKey,
		})
		return
	}

	if polar.IsEntitlementRevoked(ev.Type) {
		sub, err := ev.ParseSubscription()
		if err != nil || sub.CustomerID == "" {
			httputil.WriteError(w, http.StatusBadRequest, "invalid_payload", "Missing customer_id.")
			return
		}
		acc, err := s.store.GetAccountByCustomerID(r.Context(), sub.CustomerID)
		if err == nil {
			acc.Status = "revoked"
			acc.UpdatedAt = s.nowFn()
			_ = s.store.UpsertAccount(r.Context(), acc)
		}
		httputil.WriteJSON(w, http.StatusOK, map[string]string{
			"status":      "revoked",
			"customer_id": sub.CustomerID,
		})
		return
	}

	httputil.WriteJSON(w, http.StatusOK, map[string]string{"status": "ignored", "event_type": ev.Type})
}

func randomID(prefix string) string {
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	return prefix + hex.EncodeToString(b)
}
