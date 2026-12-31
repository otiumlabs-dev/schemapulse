package monitor

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"strings"
	"time"

	"github.com/otiumlabs-dev/otium-serverless-kit/pkg/safehttp"
	"github.com/otiumlabs-dev/schemapulse-backend/internal/schema"
	"github.com/otiumlabs-dev/schemapulse-backend/internal/store"
)

type Runner struct {
	client *safehttp.Client
	nowFn  func() time.Time
}

func NewRunner(client *safehttp.Client) *Runner {
	if client == nil {
		client = safehttp.NewClient()
	}
	return &Runner{
		client: client,
		nowFn:  func() time.Time { return time.Now().UTC() },
	}
}

func (r *Runner) Check(ctx context.Context, st store.Store, mon store.Monitor) (store.RunLog, error) {
	now := r.nowFn()
	entry := store.RunLog{
		ID:        randomID("run_"),
		MonitorID: mon.ID,
		CheckedAt: now,
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, mon.URL, nil)
	if err != nil {
		entry.Error = err.Error()
		entry.Summary = "Invalid request URL"
		_ = st.AppendRunLog(ctx, entry)
		return entry, err
	}

	start := time.Now()
	resp, err := r.client.Do(req)
	entry.LatencyMs = time.Since(start).Milliseconds()

	var issues []string
	var body []byte
	if err != nil {
		entry.Error = err.Error()
		issues = append(issues, fmt.Sprintf("Request failed: %v", err))
	} else {
		defer resp.Body.Close()
		entry.StatusCode = resp.StatusCode
		if resp.StatusCode >= 400 {
			issues = append(issues, fmt.Sprintf("HTTP status %d", resp.StatusCode))
		}
		if mon.MaxLatencyMs > 0 && entry.LatencyMs > mon.MaxLatencyMs {
			issues = append(issues, fmt.Sprintf("Latency %dms exceeded threshold %dms", entry.LatencyMs, mon.MaxLatencyMs))
		}
		if resp.TLS != nil && len(resp.TLS.PeerCertificates) > 0 {
			days := int(math.Floor(time.Until(resp.TLS.PeerCertificates[0].NotAfter).Hours() / 24.0))
			entry.TLSDaysLeft = days
			if mon.MinTLSDays > 0 && days < mon.MinTLSDays {
				issues = append(issues, fmt.Sprintf("TLS certificate expires in %d days", days))
			}
		}

		body, err = r.client.ReadBody(resp.Body)
		if err != nil {
			issues = append(issues, fmt.Sprintf("Body read error: %v", err))
		} else if len(body) > 0 {
			currVal, parseErr := schema.ParseJSON(body)
			if parseErr == nil {
				if strings.TrimSpace(mon.BaselineJSON) == "" {
					mon.BaselineJSON = string(body)
				} else {
					baseVal, baseErr := schema.ParseJSON([]byte(mon.BaselineJSON))
					if baseErr == nil {
						rep := schema.Compare(baseVal, currVal)
						entry.BreakingCount = rep.BreakingCount
						if rep.HasBreaking {
							for _, ch := range rep.Changes {
								if ch.Severity == schema.SeverityBreaking {
									issues = append(issues, ch.Message)
								}
							}
						}
					}
				}
			}
		}
	}

	mon.LastCheckedAt = now
	mon.LastStatus = entry.StatusCode
	_ = st.UpsertMonitor(ctx, mon)

	if len(issues) > 0 {
		entry.Summary = strings.Join(issues, "; ")
		if strings.TrimSpace(mon.WebhookURL) != "" {
			if alertErr := r.sendAlert(ctx, mon, entry, issues); alertErr == nil {
				entry.AlertSent = true
			}
		}
	} else {
		entry.Summary = fmt.Sprintf("OK (%d, %dms)", entry.StatusCode, entry.LatencyMs)
	}

	if err := st.AppendRunLog(ctx, entry); err != nil {
		return entry, err
	}
	return entry, nil
}

func (r *Runner) sendAlert(ctx context.Context, mon store.Monitor, entry store.RunLog, issues []string) error {
	text := fmt.Sprintf("SchemaPulse Alert — %s (%s)\n%s", mon.Name, mon.URL, "- "+strings.Join(issues, "\n- "))
	payload := map[string]any{
		"text":    text,
		"content": text,
		"source":  "SchemaPulse by Otium Labs",
		"run":     entry,
	}
	b, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, mon.WebhookURL, bytes.NewReader(b))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := r.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		return fmt.Errorf("webhook returned HTTP %d", resp.StatusCode)
	}
	return nil
}

func randomID(prefix string) string {
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	return prefix + hex.EncodeToString(b)
}
