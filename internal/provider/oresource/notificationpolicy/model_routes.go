package notificationPolicy

import (
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	amlabels "github.com/prometheus/alertmanager/pkg/labels"

	"terraform-provider-oodle/internal/oodlehttp/clientmodels"
	"terraform-provider-oodle/internal/validatorutils"
)

// maxRouteDepth is the number of route levels that the API accepts.
// Terraform schemas cannot refer to themselves, so each level is
// declared on its own, down to this depth.
const maxRouteDepth = 4

var validMatchTypes = map[string]struct{}{
	"=":  {},
	"!=": {},
	"=~": {},
	"!~": {},
}

var notifierKeys = []string{"any", "critical", "warn", "no_data"}

func matcherAttrTypes() map[string]attr.Type {
	return map[string]attr.Type{
		"type":  types.StringType,
		"name":  types.StringType,
		"value": types.StringType,
	}
}

func routeNotifiersAttrTypes() map[string]attr.Type {
	list := types.ListType{ElemType: types.StringType}
	out := make(map[string]attr.Type, len(notifierKeys))
	for _, key := range notifierKeys {
		out[key] = list
	}
	return out
}

// routeAttrTypes is the object type of a route at depth, where 1 is the
// top level. Only routes above the last level have child routes.
func routeAttrTypes(depth int) map[string]attr.Type {
	out := map[string]attr.Type{
		"matchers":        types.ListType{ElemType: types.ObjectType{AttrTypes: matcherAttrTypes()}},
		"notifiers":       types.ObjectType{AttrTypes: routeNotifiersAttrTypes()},
		"continue":        types.BoolType,
		"group_by":        types.ListType{ElemType: types.StringType},
		"group_wait":      validatorutils.NewDurationType(),
		"group_interval":  validatorutils.NewDurationType(),
		"repeat_interval": validatorutils.NewDurationType(),
	}
	if depth < maxRouteDepth {
		out["routes"] = types.ListType{ElemType: types.ObjectType{AttrTypes: routeAttrTypes(depth + 1)}}
	}
	return out
}

func routesSchema(depth int) schema.ListNestedAttribute {
	description := "Routes send alerts to other notifiers by their labels. " +
		"They are checked in order, and the first route that matches gets the alert, " +
		"unless that route sets `continue`. Alerts that match no route go to the " +
		"notifiers of the policy. A global policy cannot have routes."
	if depth > 1 {
		description = "Child routes. They are checked when this route matches."
	}

	notifierList := func(desc string) schema.ListAttribute {
		return schema.ListAttribute{
			Optional:    true,
			Description: desc,
			ElementType: types.StringType,
		}
	}
	duration := func(desc string) schema.StringAttribute {
		return schema.StringAttribute{
			Optional:    true,
			CustomType:  validatorutils.NewDurationType(),
			Description: desc + " If not set, the route uses the value of its parent.",
			Validators:  []validator.String{validatorutils.NewPromDurationValidator()},
		}
	}

	attrs := map[string]schema.Attribute{
		"matchers": schema.ListNestedAttribute{
			Optional:    true,
			Description: "Label matchers that select the alerts of the route. All matchers must match. A route without matchers matches all alerts.",
			NestedObject: schema.NestedAttributeObject{
				Attributes: map[string]schema.Attribute{
					"type": schema.StringAttribute{
						Required:    true,
						Description: "The type of match: '=' (equals), '!=' (not equals), '=~' (regex match), '!~' (regex not match).",
						Validators:  []validator.String{validatorutils.NewChoiceValidator(validMatchTypes)},
					},
					"name": schema.StringAttribute{
						Required:    true,
						Description: "The name of the label to match.",
					},
					"value": schema.StringAttribute{
						Required:    true,
						Description: "The value to match. For a regex match, a regular expression that must match the whole value.",
					},
				},
			},
		},
		"notifiers": schema.SingleNestedAttribute{
			Optional:    true,
			Description: "Notifiers for the alerts that match the route and no child route. If not set, the route uses the notifiers of its parent route, or of the policy.",
			Validators:  []validator.Object{validatorutils.NewNotifiersValidator()},
			Attributes: map[string]schema.Attribute{
				"any":      notifierList("Notifier IDs for alerts of all severities. Set it alone, without the other lists."),
				"critical": notifierList("Notifier IDs for critical severity."),
				"warn":     notifierList("Notifier IDs for warning severity."),
				"no_data":  notifierList("Notifier IDs for no data alerts."),
			},
		},
		"continue": schema.BoolAttribute{
			Optional:    true,
			Description: "Whether to check the routes after this one when it matches. Use it to send one alert to more than one route.",
		},
		"group_by": schema.ListAttribute{
			Optional:    true,
			ElementType: types.StringType,
			Description: "Labels that put alerts into one notification. Use [\"...\"] to send each alert alone. If not set, the route uses the grouping of its parent route, or of the monitor.",
		},
		"group_wait":      duration("Time to wait before the first notification of a new group, such as 30s."),
		"group_interval":  duration("Time to wait before a notification about new alerts in a group, such as 5m."),
		"repeat_interval": duration("Time to wait before a notification is sent again for an alert that still fires, such as 4h."),
	}
	if depth < maxRouteDepth {
		attrs["routes"] = routesSchema(depth + 1)
	}

	return schema.ListNestedAttribute{
		Optional:     true,
		Description:  description,
		NestedObject: schema.NestedAttributeObject{Attributes: attrs},
	}
}

func parseMatchType(s string) (amlabels.MatchType, error) {
	switch s {
	case "=":
		return amlabels.MatchEqual, nil
	case "!=":
		return amlabels.MatchNotEqual, nil
	case "=~":
		return amlabels.MatchRegexp, nil
	case "!~":
		return amlabels.MatchNotRegexp, nil
	}
	return 0, fmt.Errorf("unknown match type %q", s)
}

func stringsFromList(list attr.Value) []string {
	l, ok := list.(types.List)
	if !ok || l.IsNull() || l.IsUnknown() {
		return nil
	}
	out := make([]string, 0, len(l.Elements()))
	for _, el := range l.Elements() {
		if s, ok := el.(types.String); ok {
			out = append(out, s.ValueString())
		}
	}
	return out
}

func durationString(v attr.Value) string {
	d, ok := v.(validatorutils.DurationValue)
	if !ok || d.IsNull() || d.IsUnknown() {
		return ""
	}
	return d.ValueString()
}

// routesToClient reads the routes of the plan into the API model.
func routesToClient(list types.List) ([]clientmodels.NotificationRoute, error) {
	if list.IsNull() || list.IsUnknown() {
		return nil, nil
	}

	out := make([]clientmodels.NotificationRoute, 0, len(list.Elements()))
	for _, el := range list.Elements() {
		obj, ok := el.(types.Object)
		if !ok {
			return nil, fmt.Errorf("expected a route object, got %T", el)
		}
		attrs := obj.Attributes()

		var route clientmodels.NotificationRoute
		if matchers, ok := attrs["matchers"].(types.List); ok && !matchers.IsNull() && !matchers.IsUnknown() {
			for _, m := range matchers.Elements() {
				mObj, ok := m.(types.Object)
				if !ok {
					return nil, fmt.Errorf("expected a matcher object, got %T", m)
				}
				ma := mObj.Attributes()
				matchType, err := parseMatchType(stringValue(ma["type"]))
				if err != nil {
					return nil, err
				}
				route.Matchers = append(route.Matchers, clientmodels.LabelMatcher{
					Type:  matchType,
					Name:  stringValue(ma["name"]),
					Value: stringValue(ma["value"]),
				})
			}
		}

		if notifiers, ok := attrs["notifiers"].(types.Object); ok && !notifiers.IsNull() && !notifiers.IsUnknown() {
			na := notifiers.Attributes()
			lists := map[string]*[]clientmodels.ID{
				"any":      &route.Notifiers.Any,
				"critical": &route.Notifiers.Critical,
				"warn":     &route.Notifiers.Warn,
				"no_data":  &route.Notifiers.NoData,
			}
			for key, target := range lists {
				l, ok := na[key].(types.List)
				if !ok || l.IsNull() || l.IsUnknown() {
					continue
				}
				ids, err := validatorutils.AttrListToIDs(l)
				if err != nil {
					return nil, err
				}
				*target = ids
			}
		}

		if c, ok := attrs["continue"].(types.Bool); ok {
			route.Continue = c.ValueBool()
		}
		route.GroupBy = stringsFromList(attrs["group_by"])
		route.GroupWait = durationString(attrs["group_wait"])
		route.GroupInterval = durationString(attrs["group_interval"])
		route.RepeatInterval = durationString(attrs["repeat_interval"])

		if children, ok := attrs["routes"].(types.List); ok {
			var err error
			route.Routes, err = routesToClient(children)
			if err != nil {
				return nil, err
			}
		}

		out = append(out, route)
	}

	return out, nil
}

func stringValue(v attr.Value) string {
	s, ok := v.(types.String)
	if !ok {
		return ""
	}
	return s.ValueString()
}

// isKnownEmptyList tells whether the prior value is a set, empty list.
// The API leaves out empty lists, so the state must keep `[]` from the
// config, or Terraform reports a result that differs from the plan.
func isKnownEmptyList(prior attr.Value) bool {
	l, ok := prior.(types.List)
	return ok && !l.IsNull() && !l.IsUnknown() && len(l.Elements()) == 0
}

func stringListFromClient(values []string, prior attr.Value, diags *diag.Diagnostics) types.List {
	if len(values) == 0 {
		if isKnownEmptyList(prior) {
			return types.ListValueMust(types.StringType, []attr.Value{})
		}
		return types.ListNull(types.StringType)
	}
	elems := make([]attr.Value, len(values))
	for i, v := range values {
		elems[i] = types.StringValue(v)
	}
	list, d := types.ListValue(types.StringType, elems)
	diags.Append(d...)
	return list
}

func idListFromClient(ids []clientmodels.ID, prior attr.Value, diags *diag.Diagnostics) types.List {
	if len(ids) == 0 {
		if isKnownEmptyList(prior) {
			return types.ListValueMust(types.StringType, []attr.Value{})
		}
		return types.ListNull(types.StringType)
	}
	return validatorutils.IDsToAttrList(ids, diags)
}

func notifiersFromClient(n clientmodels.NotifiersByCondition, prior attr.Value, diags *diag.Diagnostics) types.Object {
	objType := routeNotifiersAttrTypes()
	priorObj, ok := prior.(types.Object)
	priorSet := ok && !priorObj.IsNull() && !priorObj.IsUnknown()
	if len(n.Any)+len(n.Critical)+len(n.Warn)+len(n.NoData) == 0 && !priorSet {
		return types.ObjectNull(objType)
	}

	var priorAttrs map[string]attr.Value
	if priorSet {
		priorAttrs = priorObj.Attributes()
	}
	values := map[string]attr.Value{
		"any":      idListFromClient(n.Any, priorAttrs["any"], diags),
		"critical": idListFromClient(n.Critical, priorAttrs["critical"], diags),
		"warn":     idListFromClient(n.Warn, priorAttrs["warn"], diags),
		"no_data":  idListFromClient(n.NoData, priorAttrs["no_data"], diags),
	}
	obj, d := types.ObjectValue(objType, values)
	diags.Append(d...)
	return obj
}

func matchersFromClient(matchers []clientmodels.LabelMatcher, prior attr.Value, diags *diag.Diagnostics) types.List {
	objType := types.ObjectType{AttrTypes: matcherAttrTypes()}
	if len(matchers) == 0 {
		if isKnownEmptyList(prior) {
			return types.ListValueMust(objType, []attr.Value{})
		}
		return types.ListNull(objType)
	}

	elems := make([]attr.Value, 0, len(matchers))
	for _, m := range matchers {
		obj, d := types.ObjectValue(matcherAttrTypes(), map[string]attr.Value{
			"type":  types.StringValue(m.Type.String()),
			"name":  types.StringValue(m.Name),
			"value": types.StringValue(m.Value),
		})
		diags.Append(d...)
		elems = append(elems, obj)
	}
	list, d := types.ListValue(objType, elems)
	diags.Append(d...)
	return list
}

func durationFromClient(s string) validatorutils.DurationValue {
	if s == "" {
		return validatorutils.NewDurationNull()
	}
	return validatorutils.NewDurationValue(s)
}

// routesFromClient writes the routes from the API into state. prior is
// the plan or the state before the call. It is used only to keep the
// choice of the config between null and an empty value, which the API
// does not keep.
func routesFromClient(
	routes []clientmodels.NotificationRoute,
	prior types.List,
	depth int,
	diags *diag.Diagnostics,
) types.List {
	objType := types.ObjectType{AttrTypes: routeAttrTypes(depth)}
	if len(routes) == 0 {
		if isKnownEmptyList(prior) {
			return types.ListValueMust(objType, []attr.Value{})
		}
		return types.ListNull(objType)
	}

	var priorElems []attr.Value
	if !prior.IsNull() && !prior.IsUnknown() {
		priorElems = prior.Elements()
	}

	elems := make([]attr.Value, 0, len(routes))
	for i, route := range routes {
		var priorAttrs map[string]attr.Value
		if i < len(priorElems) {
			if obj, ok := priorElems[i].(types.Object); ok && !obj.IsNull() && !obj.IsUnknown() {
				priorAttrs = obj.Attributes()
			}
		}

		continueValue := types.BoolValue(route.Continue)
		if !route.Continue {
			if c, ok := priorAttrs["continue"].(types.Bool); !ok || c.IsNull() {
				continueValue = types.BoolNull()
			}
		}

		values := map[string]attr.Value{
			"matchers":        matchersFromClient(route.Matchers, priorAttrs["matchers"], diags),
			"notifiers":       notifiersFromClient(route.Notifiers, priorAttrs["notifiers"], diags),
			"continue":        continueValue,
			"group_by":        stringListFromClient(route.GroupBy, priorAttrs["group_by"], diags),
			"group_wait":      durationFromClient(route.GroupWait),
			"group_interval":  durationFromClient(route.GroupInterval),
			"repeat_interval": durationFromClient(route.RepeatInterval),
		}
		if depth < maxRouteDepth {
			priorChildren, ok := priorAttrs["routes"].(types.List)
			if !ok {
				priorChildren = types.ListNull(types.ObjectType{AttrTypes: routeAttrTypes(depth + 1)})
			}
			values["routes"] = routesFromClient(route.Routes, priorChildren, depth+1, diags)
		} else if len(route.Routes) > 0 {
			diags.AddError(
				"Notification policy routes are too deep",
				fmt.Sprintf("The provider reads at most %d levels of routes.", maxRouteDepth),
			)
		}

		obj, d := types.ObjectValue(routeAttrTypes(depth), values)
		diags.Append(d...)
		elems = append(elems, obj)
	}

	list, d := types.ListValue(objType, elems)
	diags.Append(d...)
	return list
}
