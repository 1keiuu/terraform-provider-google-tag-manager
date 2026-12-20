package provider

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
)

// configuredFieldsKey is the private state key that lists the optional
// attributes set by the configuration of the last create or update.
//
// Optional attributes are also computed, because GTM fills in defaults, so a
// null configuration value alone does not tell whether the attribute was removed
// from the configuration or was never in it. Only removed attributes are
// cleared in GTM; the others, such as those of an imported object, are kept.
const configuredFieldsKey = "configured_fields"

type privateStateGetter interface {
	GetKey(context.Context, string) ([]byte, diag.Diagnostics)
}

type privateStateSetter interface {
	SetKey(context.Context, string, []byte) diag.Diagnostics
}

// recordConfiguredFields stores the configured optional attributes. Call it
// only after GTM accepted the values, so that a failed update is planned again.
func (r *genericResource) recordConfiguredFields(ctx context.Context, config tfsdk.Config, private privateStateSetter) diag.Diagnostics {
	var diagnostics diag.Diagnostics
	var values map[string]tftypes.Value
	if err := config.Raw.As(&values); err != nil {
		diagnostics.AddError("Unable to read resource configuration", err.Error())
		return diagnostics
	}
	names := make([]string, 0, len(values))
	for name, value := range values {
		if definition := r.definitions[name]; definition.Optional && definition.Computed && !value.IsNull() {
			names = append(names, name)
		}
	}
	sort.Strings(names)
	encoded, err := json.Marshal(names)
	if err != nil {
		diagnostics.AddError("Unable to record configured attributes", err.Error())
		return diagnostics
	}
	diagnostics.Append(private.SetKey(ctx, configuredFieldsKey, encoded)...)
	return diagnostics
}

// removedFields returns the attributes that were configured at the last create
// or update and are no longer in the configuration.
func (r *genericResource) removedFields(ctx context.Context, config tfsdk.Config, private privateStateGetter) ([]string, diag.Diagnostics) {
	encoded, diagnostics := private.GetKey(ctx, configuredFieldsKey)
	if diagnostics.HasError() || len(encoded) == 0 {
		return nil, diagnostics
	}
	var recorded []string
	if err := json.Unmarshal(encoded, &recorded); err != nil {
		diagnostics.AddError("Unable to read recorded attributes", err.Error())
		return nil, diagnostics
	}
	var values map[string]tftypes.Value
	if err := config.Raw.As(&values); err != nil {
		diagnostics.AddError("Unable to read resource configuration", err.Error())
		return nil, diagnostics
	}
	var removed []string
	for _, name := range recorded {
		definition := r.definitions[name]
		if value, ok := values[name]; ok && definition.Optional && definition.Computed && value.IsNull() {
			removed = append(removed, name)
		}
	}
	return removed, diagnostics
}

// ModifyPlan plans an update when an attribute that still has a value in GTM
// was removed from the configuration. The new value is unknown rather than
// null, because GTM can replace a cleared value with its default.
func (r *genericResource) ModifyPlan(ctx context.Context, request resource.ModifyPlanRequest, response *resource.ModifyPlanResponse) {
	if request.State.Raw.IsNull() || request.Plan.Raw.IsNull() || r.spec.UpdateMethod == "" {
		return
	}
	removed, diagnostics := r.removedFields(ctx, request.Config, request.Private)
	response.Diagnostics.Append(diagnostics...)
	if response.Diagnostics.HasError() {
		return
	}
	clears := false
	for _, name := range removed {
		empty, currentDiagnostics := fieldValueIsNullOrZero(ctx, request.State, r.definitions[name])
		response.Diagnostics.Append(currentDiagnostics...)
		clears = clears || !empty
	}
	if response.Diagnostics.HasError() || !clears {
		return
	}

	var config, plan map[string]tftypes.Value
	if err := request.Config.Raw.As(&config); err != nil {
		response.Diagnostics.AddError("Unable to read resource configuration", err.Error())
		return
	}
	if err := response.Plan.Raw.As(&plan); err != nil {
		response.Diagnostics.AddError("Unable to read resource plan", err.Error())
		return
	}
	// The framework marks computed values as unknown only when it finds a
	// difference itself, so do the same for the update that is planned here.
	for name, definition := range r.definitions {
		if definition.Computed && !definition.KeepState && config[name].IsNull() {
			plan[name] = tftypes.NewValue(plan[name].Type(), tftypes.UnknownValue)
		}
	}
	planType := response.Plan.Raw.Type()
	if err := tftypes.ValidateValue(planType, plan); err != nil {
		response.Diagnostics.AddError("Unable to update resource plan", fmt.Sprintf("%s: %s", r.spec.TypeName, err))
		return
	}
	response.Plan.Raw = tftypes.NewValue(planType, plan)
}
