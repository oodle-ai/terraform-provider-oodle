package provider

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"terraform-provider-oodle/internal/oodlehttp/clientmodels"
)

// fakeSLOAPI keeps SLOs and corrections in memory. It fills defaults and
// writes values in another form as the API does, because those differences
// are what can give a permanent diff.
type fakeSLOAPI struct {
	t *testing.T

	mu          sync.Mutex
	slos        map[string]*clientmodels.SLO
	corrections map[string]*clientmodels.SLOCorrection
	requests    map[string]string
	bodies      []map[string]any
	made        int
}

func newFakeSLOAPI(t *testing.T) *fakeSLOAPI {
	return &fakeSLOAPI{
		t:           t,
		slos:        map[string]*clientmodels.SLO{},
		corrections: map[string]*clientmodels.SLOCorrection{},
		requests:    map[string]string{},
	}
}

func (f *fakeSLOAPI) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()

	kind, id, _ := strings.Cut(strings.TrimPrefix(r.URL.Path, "/v1/api/instance/inst/"), "/")
	var raw json.RawMessage
	if r.Method == http.MethodPost || r.Method == http.MethodPut {
		if err := json.NewDecoder(r.Body).Decode(&raw); err != nil {
			f.t.Errorf("request body is not JSON: %v", err)
		}
		body := map[string]any{}
		_ = json.Unmarshal(raw, &body)
		f.bodies = append(f.bodies, body)
	}

	switch kind {
	case "slos":
		f.serveSLO(w, r.Method, id, raw)
	case "slo-corrections":
		f.serveCorrection(w, r.Method, id, raw)
	default:
		f.t.Errorf("unexpected path %s", r.URL.Path)
		http.NotFound(w, r)
	}
}

func (f *fakeSLOAPI) serveSLO(w http.ResponseWriter, method, id string, raw json.RawMessage) {
	stored := f.slos[id]
	if id != "" && stored == nil {
		http.Error(w, "SLO not found", http.StatusNotFound)
		return
	}

	if method == http.MethodDelete {
		delete(f.slos, id)
		_, _ = w.Write([]byte("{}"))
		return
	}

	if raw != nil {
		var req clientmodels.SLOEnvelope
		if err := json.Unmarshal(raw, &req); err != nil {
			f.t.Errorf("bad SLO: %v", err)
		}
		if method == http.MethodPost {
			if id = f.requests[req.RequestID]; id == "" {
				f.made++
				id = fmt.Sprintf("slo-%d", f.made)
				f.requests[req.RequestID] = id
			}
		}
		if stored != nil && stored.Kind != req.SLO.Kind {
			http.Error(w, "the kind of an SLO cannot change", http.StatusBadRequest)
			return
		}
		f.slos[id] = storeSLO(id, stored, req.SLO)
	}

	_ = json.NewEncoder(w).Encode(clientmodels.SLOEnvelope{SLO: f.slos[id]})
}

func storeSLO(id string, stored, slo *clientmodels.SLO) *clientmodels.SLO {
	slo.ID, slo.CreatedBy = id, "creator@example.com"
	for _, text := range []*string{&slo.Name, &slo.Description, &slo.Service, &slo.GoodExpr, &slo.TotalExpr} {
		*text = strings.TrimSpace(*text)
	}
	if slo.Window == "" {
		slo.Window = "7d"
	}

	long := slo.Window == "30d" || slo.Window == "90d"
	switch {
	case slo.Kind == "monitor":
		slo.IntervalSecs = 60
		slo.GroupBy = []string{"monitor_id"}
		slo.MonitorIDs = lower(slo.MonitorIDs)
		slo.GoodExpr = "monitors " + strings.Join(slo.MonitorIDs, "|")
	case slo.Kind == "events" && long:
		slo.IntervalSecs = 300
	case slo.IntervalSecs == 0:
		slo.IntervalSecs = 60
	}

	if slo.Editors == nil && stored != nil {
		slo.Editors = stored.Editors
	}
	slo.Editors = lower(slo.Editors)
	if stored != nil && stored.Labels["migrated_from"] != "" {
		if slo.Labels == nil {
			slo.Labels = map[string]string{}
		}
		slo.Labels["migrated_from"] = stored.Labels["migrated_from"]
	}

	if slo.Alerts == nil && stored != nil {
		slo.Alerts = stored.Alerts
	}
	if slo.Alerts != nil {
		if a := slo.Alerts.ErrorBudget; a != nil {
			a.MonitorID = "budget-monitor"
			if a.CriticalPercent == 0 {
				a.CriticalPercent = 75
			}
		}
		if a := slo.Alerts.BurnRate; a != nil {
			a.MonitorID = "burn-monitor"
			if a.Period == "" {
				a.Period = "1h"
			}
			if a.BurnRate == 0 {
				a.BurnRate = 16.8
				if long {
					a.BurnRate = 14.4
				}
			}
		}
		if slo.Alerts.ErrorBudget == nil && slo.Alerts.BurnRate == nil {
			slo.Alerts = nil
		}
	}

	return slo
}

func lower(values []string) []string {
	out := make([]string, 0, len(values))
	for _, value := range values {
		out = append(out, strings.ToLower(value))
	}
	return out
}

func (f *fakeSLOAPI) serveCorrection(w http.ResponseWriter, method, id string, raw json.RawMessage) {
	stored := f.corrections[id]
	if id != "" && stored == nil {
		http.Error(w, "correction not found", http.StatusNotFound)
		return
	}

	if method == http.MethodDelete {
		delete(f.corrections, id)
		_, _ = w.Write([]byte("{}"))
		return
	}

	if raw != nil {
		var req clientmodels.SLOCorrectionEnvelope
		if err := json.Unmarshal(raw, &req); err != nil {
			f.t.Errorf("bad correction: %v", err)
		}
		c := req.Correction
		if stored != nil && (stored.SLOID != c.SLOID || stored.SLOQuery != c.SLOQuery ||
			(stored.RRule == "") != (c.RRule == "")) {
			http.Error(w, "create a new correction", http.StatusBadRequest)
			return
		}
		if method == http.MethodPost {
			f.made++
			id = fmt.Sprintf("correction-%d", f.made)
		}
		c.ID, c.CreatedBy = id, ""
		c.RRule = strings.TrimPrefix(c.RRule, "RRULE:")
		c.Start, c.End = f.utc(c.Start), f.utc(c.End)
		f.corrections[id] = c
	}

	_ = json.NewEncoder(w).Encode(clientmodels.SLOCorrectionEnvelope{Correction: f.corrections[id]})
}

func (f *fakeSLOAPI) utc(text string) string {
	if text == "" {
		return ""
	}
	at, err := time.Parse(time.RFC3339, text)
	if err != nil {
		f.t.Errorf("bad time: %v", err)
	}
	return at.UTC().Truncate(time.Second).Format(time.RFC3339)
}
