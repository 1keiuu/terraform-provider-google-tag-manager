package provider

import (
	"context"
	"encoding/json"
	"reflect"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// writeResourceResponse stores a GTM API response in resource state.
//
// When GTM returns a value that is equivalent to the planned or prior one
// (JSON with different spacing or key order, or custom template data that GTM
// rewrote), the planned or prior spelling is kept so that apply results stay
// consistent with the configuration and refreshes do not report differences.
//
// With clearMissing, fields that the API object schema defines but the
// response omits are set to null, so that values removed in GTM show up as
// drift. A prior zero value (false, 0, "", an empty list or empty JSON) is
// kept, because GTM omits fields that hold their default value.
//
// Data sources call writeResponse directly: they must return the API value.
func (r *genericResource) writeResourceResponse(ctx context.Context, state attributeState, result map[string]any, clearMissing bool) diag.Diagnostics {
	preserved, diagnostics := r.equivalentPriorValues(ctx, state, result)
	if diagnostics.HasError() {
		return diagnostics
	}
	diagnostics.Append(writeResponse(ctx, state, r.definitions, result)...)
	for name, value := range preserved {
		diagnostics.Append(state.SetAttribute(ctx, path.Root(name), value)...)
	}
	if clearMissing {
		diagnostics.Append(clearMissingFields(ctx, state, r.definitions, result)...)
	}
	return diagnostics
}

// equivalentPriorValues returns, by Terraform attribute name, the prior
// values that are equivalent to the values in the response.
func (r *genericResource) equivalentPriorValues(ctx context.Context, state attributeGetter, result map[string]any) (map[string]string, diag.Diagnostics) {
	preserved := make(map[string]string)
	var diagnostics diag.Diagnostics
	for _, definition := range r.definitions {
		remote, ok := result[definition.APIName]
		if !ok || remote == nil {
			continue
		}
		var equal func(prior string) bool
		switch {
		case definition.Kind == fieldJSON:
			remoteJSON, err := canonicalJSON(remote)
			if err != nil {
				continue
			}
			equal = func(prior string) bool { return jsonEqual(prior, remoteJSON) }
		case r.spec.TypeName == "gtm_custom_template" && definition.APIName == "templateData":
			remoteText, isString := remote.(string)
			if !isString {
				continue
			}
			equal = func(prior string) bool { return templateDataEqual(prior, remoteText) }
		default:
			continue
		}
		var prior types.String
		diagnostics.Append(state.GetAttribute(ctx, path.Root(definition.Terraform), &prior)...)
		if diagnostics.HasError() {
			return nil, diagnostics
		}
		if prior.IsNull() || prior.IsUnknown() {
			continue
		}
		if equal(prior.ValueString()) {
			preserved[definition.Terraform] = prior.ValueString()
		}
	}
	return preserved, diagnostics
}

func jsonEqual(left, right string) bool {
	if left == right {
		return true
	}
	var leftValue, rightValue any
	if json.Unmarshal([]byte(left), &leftValue) != nil || json.Unmarshal([]byte(right), &rightValue) != nil {
		return false
	}
	return reflect.DeepEqual(leftValue, rightValue)
}

func clearMissingFields(ctx context.Context, state attributeState, definitions map[string]fieldDefinition, result map[string]any) diag.Diagnostics {
	var diagnostics diag.Diagnostics
	for _, definition := range definitions {
		if !definition.Returned {
			continue
		}
		if value, ok := result[definition.APIName]; ok && value != nil {
			continue
		}
		empty, currentDiagnostics := fieldValueIsNullOrZero(ctx, state, definition)
		diagnostics.Append(currentDiagnostics...)
		if currentDiagnostics.HasError() || empty {
			continue
		}
		diagnostics.Append(state.SetAttribute(ctx, path.Root(definition.Terraform), nullFieldValue(definition))...)
	}
	return diagnostics
}

func fieldValueIsNullOrZero(ctx context.Context, getter attributeGetter, definition fieldDefinition) (bool, diag.Diagnostics) {
	attributePath := path.Root(definition.Terraform)
	var diagnostics diag.Diagnostics
	switch definition.Kind {
	case fieldBool:
		var value types.Bool
		diagnostics.Append(getter.GetAttribute(ctx, attributePath, &value)...)
		return value.IsNull() || value.IsUnknown() || !value.ValueBool(), diagnostics
	case fieldInt64:
		var value types.Int64
		diagnostics.Append(getter.GetAttribute(ctx, attributePath, &value)...)
		return value.IsNull() || value.IsUnknown() || value.ValueInt64() == 0, diagnostics
	case fieldFloat64:
		var value types.Float64
		diagnostics.Append(getter.GetAttribute(ctx, attributePath, &value)...)
		return value.IsNull() || value.IsUnknown() || value.ValueFloat64() == 0, diagnostics
	case fieldStringList, fieldBoolList, fieldInt64List, fieldFloat64List:
		var value types.List
		diagnostics.Append(getter.GetAttribute(ctx, attributePath, &value)...)
		return value.IsNull() || value.IsUnknown() || len(value.Elements()) == 0, diagnostics
	case fieldJSON:
		var value types.String
		diagnostics.Append(getter.GetAttribute(ctx, attributePath, &value)...)
		if value.IsNull() || value.IsUnknown() {
			return true, diagnostics
		}
		var decoded any
		if json.Unmarshal([]byte(value.ValueString()), &decoded) != nil {
			return false, diagnostics
		}
		switch typed := decoded.(type) {
		case nil:
			return true, diagnostics
		case map[string]any:
			return len(typed) == 0, diagnostics
		case []any:
			return len(typed) == 0, diagnostics
		default:
			return false, diagnostics
		}
	default:
		var value types.String
		diagnostics.Append(getter.GetAttribute(ctx, attributePath, &value)...)
		return value.IsNull() || value.IsUnknown() || value.ValueString() == "", diagnostics
	}
}
