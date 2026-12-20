package clientmodels

// NotificationPolicy represents a policy for sending notifications based on severity.
// A notification policy is associated with a monitor.
type NotificationPolicy struct {
	ID        ID                   `json:"id,omitempty" yaml:"id,omitempty"`
	Name      string               `json:"name,omitempty" yaml:"name,omitempty"`
	Notifiers NotifiersByCondition `json:"notifiers,omitempty" yaml:"notifiers,omitempty"`
	// Routes send alerts to other notifiers by their labels. A PUT
	// replaces the whole policy, so leaving them out removes them.
	Routes []NotificationRoute `json:"routes,omitempty" yaml:"routes,omitempty"`
	// Global policy is applied to all monitors in addition to any monitor specific policies.
	Global     bool `json:"global,omitempty" yaml:"global,omitempty"`
	MuteGlobal bool `json:"mute_global,omitempty" yaml:"mute_global,omitempty"`
	// MuteNonGlobal is used to disable all non-global policies. It can only be set for a Global
	// notification policy. Global policy would still be effective when MuteNonGlobal is true.
	MuteNonGlobal bool `json:"mute_non_global,omitempty" yaml:"mute_non_global,omitempty"`
}

func (np *NotificationPolicy) GetID() string {
	return np.ID.UUID.String()
}

// NotifiersByCondition represents notifiers for each severity level.
type NotifiersByCondition struct {
	Any      []ID `json:"any,omitempty" yaml:"any,omitempty"`
	Warn     []ID `json:"warn,omitempty" yaml:"warn,omitempty"`
	Critical []ID `json:"critical,omitempty" yaml:"critical,omitempty"`
	NoData   []ID `json:"no_data,omitempty" yaml:"no_data,omitempty"`
}

// NotificationRoute sends the alerts that match its matchers to its
// notifiers. Routes are checked in order, and the first route that
// matches gets the alert unless it sets Continue.
type NotificationRoute struct {
	Matchers       []LabelMatcher       `json:"matchers,omitempty" yaml:"matchers,omitempty"`
	Notifiers      NotifiersByCondition `json:"notifiers,omitempty" yaml:"notifiers,omitempty"`
	Continue       bool                 `json:"continue,omitempty" yaml:"continue,omitempty"`
	GroupBy        []string             `json:"group_by,omitempty" yaml:"group_by,omitempty"`
	GroupWait      string               `json:"group_wait,omitempty" yaml:"group_wait,omitempty"`
	GroupInterval  string               `json:"group_interval,omitempty" yaml:"group_interval,omitempty"`
	RepeatInterval string               `json:"repeat_interval,omitempty" yaml:"repeat_interval,omitempty"`
	Routes         []NotificationRoute  `json:"routes,omitempty" yaml:"routes,omitempty"`
}
