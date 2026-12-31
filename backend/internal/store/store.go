package store

import (
	"context"
	"errors"
	"sort"
	"sync"
	"time"
)

var (
	ErrNotFound     = errors.New("store: not found")
	ErrUnauthorized = errors.New("store: unauthorized")
)

type Account struct {
	CustomerID     string    `json:"customer_id"`
	SubscriptionID string    `json:"subscription_id"`
	Email          string    `json:"email"`
	Plan           string    `json:"plan"` // "starter" | "team"
	Status         string    `json:"status"`
	APIKeyHash     string    `json:"api_key_hash"`
	UpdatedAt      time.Time `json:"updated_at"`
}

type Monitor struct {
	ID            string    `json:"id"`
	CustomerID    string    `json:"customer_id"`
	Name          string    `json:"name"`
	URL           string    `json:"url"`
	WebhookURL    string    `json:"webhook_url"`
	MaxLatencyMs  int64     `json:"max_latency_ms"`
	MinTLSDays    int       `json:"min_tls_days"`
	Enabled       bool      `json:"enabled"`
	BaselineJSON  string    `json:"baseline_json,omitempty"`
	LastCheckedAt time.Time `json:"last_checked_at,omitempty"`
	LastStatus    int       `json:"last_status,omitempty"`
	CreatedAt     time.Time `json:"created_at"`
}

type RunLog struct {
	ID            string    `json:"id"`
	MonitorID     string    `json:"monitor_id"`
	CheckedAt     time.Time `json:"checked_at"`
	StatusCode    int       `json:"status_code"`
	LatencyMs     int64     `json:"latency_ms"`
	TLSDaysLeft   int       `json:"tls_days_left,omitempty"`
	BreakingCount int       `json:"breaking_count"`
	AlertSent     bool      `json:"alert_sent"`
	Error         string    `json:"error,omitempty"`
	Summary       string    `json:"summary"`
}

type Store interface {
	UpsertAccount(ctx context.Context, acc Account) error
	GetAccountByKeyHash(ctx context.Context, keyHash string) (Account, error)
	GetAccountByCustomerID(ctx context.Context, customerID string) (Account, error)
	UpsertMonitor(ctx context.Context, mon Monitor) error
	GetMonitor(ctx context.Context, customerID, monitorID string) (Monitor, error)
	ListMonitorsByCustomer(ctx context.Context, customerID string) ([]Monitor, error)
	ListAllEnabledMonitors(ctx context.Context) ([]Monitor, error)
	DeleteMonitor(ctx context.Context, customerID, monitorID string) error
	AppendRunLog(ctx context.Context, log RunLog) error
	ListRunLogs(ctx context.Context, monitorID string, limit int) ([]RunLog, error)
}

type MemoryStore struct {
	mu       sync.RWMutex
	accounts map[string]Account
	keyIndex map[string]string
	monitors map[string]Monitor
	runs     map[string][]RunLog
}

func NewMemoryStore() *MemoryStore {
	return &MemoryStore{
		accounts: make(map[string]Account),
		keyIndex: make(map[string]string),
		monitors: make(map[string]Monitor),
		runs:     make(map[string][]RunLog),
	}
}

func (m *MemoryStore) UpsertAccount(_ context.Context, acc Account) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if prev, ok := m.accounts[acc.CustomerID]; ok && prev.APIKeyHash != "" && prev.APIKeyHash != acc.APIKeyHash {
		delete(m.keyIndex, prev.APIKeyHash)
	}
	m.accounts[acc.CustomerID] = acc
	if acc.APIKeyHash != "" {
		m.keyIndex[acc.APIKeyHash] = acc.CustomerID
	}
	return nil
}

func (m *MemoryStore) GetAccountByKeyHash(_ context.Context, keyHash string) (Account, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	cid, ok := m.keyIndex[keyHash]
	if !ok {
		return Account{}, ErrUnauthorized
	}
	acc, ok := m.accounts[cid]
	if !ok {
		return Account{}, ErrUnauthorized
	}
	return acc, nil
}

func (m *MemoryStore) GetAccountByCustomerID(_ context.Context, customerID string) (Account, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	acc, ok := m.accounts[customerID]
	if !ok {
		return Account{}, ErrNotFound
	}
	return acc, nil
}

func (m *MemoryStore) UpsertMonitor(_ context.Context, mon Monitor) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.monitors[mon.ID] = mon
	return nil
}

func (m *MemoryStore) GetMonitor(_ context.Context, customerID, monitorID string) (Monitor, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	mon, ok := m.monitors[monitorID]
	if !ok || mon.CustomerID != customerID {
		return Monitor{}, ErrNotFound
	}
	return mon, nil
}

func (m *MemoryStore) ListMonitorsByCustomer(_ context.Context, customerID string) ([]Monitor, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	var out []Monitor
	for _, mon := range m.monitors {
		if mon.CustomerID == customerID {
			out = append(out, mon)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt.Before(out[j].CreatedAt) })
	return out, nil
}

func (m *MemoryStore) ListAllEnabledMonitors(_ context.Context) ([]Monitor, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	var out []Monitor
	for _, mon := range m.monitors {
		if mon.Enabled {
			out = append(out, mon)
		}
	}
	return out, nil
}

func (m *MemoryStore) DeleteMonitor(_ context.Context, customerID, monitorID string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	mon, ok := m.monitors[monitorID]
	if !ok || mon.CustomerID != customerID {
		return ErrNotFound
	}
	delete(m.monitors, monitorID)
	delete(m.runs, monitorID)
	return nil
}

func (m *MemoryStore) AppendRunLog(_ context.Context, entry RunLog) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	list := append([]RunLog{entry}, m.runs[entry.MonitorID]...)
	if len(list) > 200 {
		list = list[:200]
	}
	m.runs[entry.MonitorID] = list
	return nil
}

func (m *MemoryStore) ListRunLogs(_ context.Context, monitorID string, limit int) ([]RunLog, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	list := m.runs[monitorID]
	if limit <= 0 || limit > len(list) {
		limit = len(list)
	}
	out := make([]RunLog, limit)
	copy(out, list[:limit])
	return out, nil
}
