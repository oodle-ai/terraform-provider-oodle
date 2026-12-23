package clientmodels

// SLO is a service level objective: the share of good events, or of good
// time, in a rolling window, and the target for that share.
type SLO struct {
	// ID is the unique ID that Oodle gives the SLO. It cannot change.
	ID string `json:"id,omitempty"`

	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	Service     string `json:"service,omitempty"`
	Env         string `json:"env,omitempty"`

	// Kind is "events", "time_slice" or "monitor". It cannot change.
	Kind string `json:"kind,omitempty"`

	Window         string      `json:"window,omitempty"`
	TargetPercent  float64     `json:"target_percent"`
	WarningPercent *float64    `json:"warning_percent,omitempty"`
	MoreWindows    []SLOWindow `json:"more_windows,omitempty"`

	GoodExpr   string   `json:"good_expr,omitempty"`
	TotalExpr  string   `json:"total_expr,omitempty"`
	GroupBy    []string `json:"group_by,omitempty"`
	MonitorIDs []string `json:"monitor_ids,omitempty"`

	// IntervalSecs is how often Oodle calculates the SLO. 0 uses the
	// server default.
	IntervalSecs int64             `json:"interval_secs,omitempty"`
	Labels       map[string]string `json:"labels,omitempty"`

	// Editors has no omitempty. The server keeps the stored editors when
	// a request has none, and removes them only for an empty list.
	Editors []string `json:"editors"`

	// Alerts are kept by the server when a request has none. An empty
	// object removes them.
	Alerts *SLOAlerts `json:"alerts,omitempty"`

	// CreatedBy is set by the server.
	CreatedBy string `json:"created_by,omitempty"`
}

// SLOWindow is one more window of an SLO.
type SLOWindow struct {
	Window         string   `json:"window"`
	TargetPercent  float64  `json:"target_percent"`
	WarningPercent *float64 `json:"warning_percent,omitempty"`
}

// SLOAlerts are the alerts that Oodle makes and changes with the SLO.
type SLOAlerts struct {
	ErrorBudget *SLOBudgetAlert   `json:"error_budget,omitempty"`
	BurnRate    *SLOBurnRateAlert `json:"burn_rate,omitempty"`
}

// SLOBudgetAlert alerts on the share of the error budget that is used.
type SLOBudgetAlert struct {
	CriticalPercent float64  `json:"critical_percent,omitempty"`
	WarningPercent  *float64 `json:"warning_percent,omitempty"`
	NotifierIDs     []string `json:"notifier_ids,omitempty"`
	Message         string   `json:"message,omitempty"`

	// MonitorID is the monitor of the alert. The server sets it.
	MonitorID string `json:"monitor_id,omitempty"`
}

// SLOBurnRateAlert alerts on how fast the error budget is used.
type SLOBurnRateAlert struct {
	Period      string   `json:"period,omitempty"`
	BurnRate    float64  `json:"burn_rate,omitempty"`
	NotifierIDs []string `json:"notifier_ids,omitempty"`
	Message     string   `json:"message,omitempty"`

	// MonitorID is the monitor of the alert. The server sets it.
	MonitorID string `json:"monitor_id,omitempty"`
}

// SLOEnvelope is the request and response body of the SLO API, which holds
// the SLO under "slo".
type SLOEnvelope struct {
	SLO *SLO `json:"slo"`

	// RequestID is a UUID for one new SLO. The server makes one SLO for
	// all create requests that have it.
	RequestID string `json:"request_id,omitempty"`
}

// GetID returns the ID of the SLO.
func (e *SLOEnvelope) GetID() string {
	if e.SLO == nil {
		return ""
	}
	return e.SLO.ID
}

// SLOCorrection is a time that does not count against an SLO, such as a
// planned maintenance.
type SLOCorrection struct {
	// ID is the unique ID that Oodle gives the correction.
	ID string `json:"id,omitempty"`

	// SLOID or SLOQuery selects the SLOs. They cannot change.
	SLOID    string `json:"slo_id,omitempty"`
	SLOQuery string `json:"slo_query,omitempty"`

	Category    string `json:"category"`
	Description string `json:"description,omitempty"`

	// Start and End are RFC 3339 times. A correction that repeats has
	// RRule and DurationSecs, and no End.
	Start        string `json:"start"`
	End          string `json:"end,omitempty"`
	RRule        string `json:"rrule,omitempty"`
	DurationSecs int64  `json:"duration_secs,omitempty"`
	Timezone     string `json:"timezone,omitempty"`

	// CreatedBy is set by the server.
	CreatedBy string `json:"created_by,omitempty"`
}

// SLOCorrectionEnvelope is the request and response body of the SLO
// corrections API, which holds the correction under "correction".
type SLOCorrectionEnvelope struct {
	Correction *SLOCorrection `json:"correction"`

	// RequestID is a UUID for one new correction, as for an SLO.
	RequestID string `json:"request_id,omitempty"`
}

// GetID returns the ID of the correction.
func (e *SLOCorrectionEnvelope) GetID() string {
	if e.Correction == nil {
		return ""
	}
	return e.Correction.ID
}
