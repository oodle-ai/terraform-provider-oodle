package notificationPolicy

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/types"
	amlabels "github.com/prometheus/alertmanager/pkg/labels"
	"github.com/rubrikinc/testwell/assert"

	"terraform-provider-oodle/internal/oodlehttp/clientmodels"
	"terraform-provider-oodle/internal/validatorutils"
)

func newID() clientmodels.ID {
	return clientmodels.ID{UUID: uuid.New()}
}

// teamRoutes is a tree that uses every route field, down to the last
// level that the provider declares.
func teamRoutes() []clientmodels.NotificationRoute {
	pager, chat := newID(), newID()
	return []clientmodels.NotificationRoute{
		{
			Matchers: []clientmodels.LabelMatcher{
				{Type: amlabels.MatchEqual, Name: "team", Value: "core"},
				{Type: amlabels.MatchEqual, Name: "severity", Value: "critical"},
			},
			Notifiers:      clientmodels.NotifiersByCondition{Any: []clientmodels.ID{pager}},
			Continue:       true,
			GroupBy:        []string{"alertname", "org_id"},
			GroupWait:      "30s",
			GroupInterval:  "5m",
			RepeatInterval: "4h",
		},
		{
			Matchers:  []clientmodels.LabelMatcher{{Type: amlabels.MatchRegexp, Name: "team", Value: "core|db"}},
			Notifiers: clientmodels.NotifiersByCondition{Critical: []clientmodels.ID{pager}, Warn: []clientmodels.ID{chat}},
			Routes: []clientmodels.NotificationRoute{{
				Matchers: []clientmodels.LabelMatcher{{Type: amlabels.MatchNotRegexp, Name: "env", Value: "dev.*"}},
				Routes: []clientmodels.NotificationRoute{{
					Matchers: []clientmodels.LabelMatcher{{Type: amlabels.MatchNotEqual, Name: "region", Value: "eu"}},
					Routes: []clientmodels.NotificationRoute{{
						Notifiers: clientmodels.NotifiersByCondition{NoData: []clientmodels.ID{chat}},
						GroupBy:   []string{"..."},
					}},
				}},
			}},
		},
	}
}

func TestNotificationPolicyRoutesRoundTrip(t *testing.T) {
	ctx := context.Background()
	clientModel := &clientmodels.NotificationPolicy{
		ID:     newID(),
		Name:   "teams",
		Routes: teamRoutes(),
	}

	resourceModel := &notificationPolicyResourceModel{}
	diags := &diag.Diagnostics{}
	resourceModel.FromClientModel(ctx, clientModel, diags)
	if !assert.False(t, diags.HasError(), diags) {
		t.FailNow()
	}
	assert.Nil(t, resourceModel.Notifiers, "a policy with only routes has no notifiers in state")

	got := &clientmodels.NotificationPolicy{}
	if !assert.Nil(t, resourceModel.ToClientModel(ctx, got)) {
		t.FailNow()
	}
	assert.DeepEqual(t, clientModel, got)
}

func TestNotificationPolicyRoutesKeepTheEmptyValuesOfTheConfig(t *testing.T) {
	ctx := context.Background()
	emptyStrings := types.ListValueMust(types.StringType, []attr.Value{})
	route := types.ObjectValueMust(routeAttrTypes(1), map[string]attr.Value{
		"matchers": types.ListValueMust(types.ObjectType{AttrTypes: matcherAttrTypes()}, []attr.Value{}),
		"notifiers": types.ObjectValueMust(routeNotifiersAttrTypes(), map[string]attr.Value{
			"any":      emptyStrings,
			"critical": types.ListNull(types.StringType),
			"warn":     types.ListNull(types.StringType),
			"no_data":  types.ListNull(types.StringType),
		}),
		"continue":        types.BoolValue(false),
		"group_by":        emptyStrings,
		"group_wait":      validatorutils.NewDurationNull(),
		"group_interval":  validatorutils.NewDurationNull(),
		"repeat_interval": validatorutils.NewDurationValue("60m"),
		"routes":          types.ListValueMust(types.ObjectType{AttrTypes: routeAttrTypes(2)}, []attr.Value{}),
	})
	plan := &notificationPolicyResourceModel{
		Routes: types.ListValueMust(types.ObjectType{AttrTypes: routeAttrTypes(1)}, []attr.Value{route}),
	}

	sent := &clientmodels.NotificationPolicy{}
	if !assert.Nil(t, plan.ToClientModel(ctx, sent)) {
		t.FailNow()
	}
	// Empty lists and false are left out of the request. An empty
	// notifiers object means "use the parent notifiers" to the API.
	body, err := json.Marshal(sent.Routes)
	assert.Nil(t, err)
	assert.Equal(t, `[{"notifiers":{},"repeat_interval":"60m"}]`, string(body))

	// The API drops empty lists and false, and writes 60m as 1h.
	answer := &clientmodels.NotificationPolicy{
		ID:     newID(),
		Routes: []clientmodels.NotificationRoute{{RepeatInterval: "1h"}},
	}
	state := &notificationPolicyResourceModel{}
	state.TakeNamesFrom(plan)
	diags := &diag.Diagnostics{}
	state.FromClientModel(ctx, answer, diags)
	if !assert.False(t, diags.HasError(), diags) {
		t.FailNow()
	}

	gotRoute, ok := state.Routes.Elements()[0].(types.Object)
	if !assert.True(t, ok, "route is not an object") {
		t.FailNow()
	}
	got := gotRoute.Attributes()
	want := route.Attributes()
	for _, key := range []string{"matchers", "notifiers", "continue", "group_by", "routes"} {
		assert.True(t, want[key].Equal(got[key]), key, want[key], got[key])
	}

	// 1h is the same duration as 60m, so Terraform keeps the planned value.
	wantRepeat, okWant := want["repeat_interval"].(validatorutils.DurationValue)
	gotRepeat, okGot := got["repeat_interval"].(validatorutils.DurationValue)
	if !assert.True(t, okWant && okGot, "repeat_interval is not a duration") {
		t.FailNow()
	}
	equal, d := wantRepeat.StringSemanticEquals(ctx, gotRepeat)
	if !assert.False(t, d.HasError()) {
		t.FailNow()
	}
	assert.True(t, equal)
}

func TestNotificationPolicyRoutesNullWhenNotSet(t *testing.T) {
	ctx := context.Background()
	answer := &clientmodels.NotificationPolicy{
		ID:        newID(),
		Notifiers: clientmodels.NotifiersByCondition{Critical: []clientmodels.ID{newID()}},
	}

	state := &notificationPolicyResourceModel{}
	diags := &diag.Diagnostics{}
	state.FromClientModel(ctx, answer, diags)
	if !assert.False(t, diags.HasError(), diags) {
		t.FailNow()
	}
	assert.True(t, state.Routes.IsNull())
	if !assert.NotNil(t, state.Notifiers) {
		t.FailNow()
	}
}

func TestNotificationPolicySchemaIsValid(t *testing.T) {
	ctx := context.Background()
	r := NewNotificationPolicyResource()
	resp := &resource.SchemaResponse{}
	r.Schema(ctx, resource.SchemaRequest{}, resp)
	if !assert.False(t, resp.Diagnostics.HasError(), resp.Diagnostics) {
		t.FailNow()
	}
	if !assert.False(t, resp.Schema.ValidateImplementation(ctx).HasError()) {
		t.FailNow()
	}

	// The object types used to build values must match the schema, or
	// writing state fails at run time.
	routesType := resp.Schema.Attributes["routes"].GetType()
	assert.True(t, routesType.Equal(types.ListType{ElemType: types.ObjectType{AttrTypes: routeAttrTypes(1)}}))
}
