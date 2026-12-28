package provider

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/hashicorp/hcl/v2"
	"github.com/hashicorp/hcl/v2/hclsyntax"
	"github.com/hashicorp/hcl/v2/hclwrite"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	frameworkprovider "github.com/hashicorp/terraform-plugin-framework/provider"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/zclconf/go-cty/cty"
	ctyjson "github.com/zclconf/go-cty/cty/json"
)

const exportWorkspaceLocal = "gtm_workspace"

// exportImportsHeader explains why gtm_imports.tf must be deleted after the
// import: an import block whose resource is later removed from the
// configuration makes every plan fail.
const exportImportsHeader = `# Import blocks written by gtm-export.
#
# Delete this file after "terraform apply" has imported the objects. While it
# exists, removing a resource from the configuration fails with
# "Configuration for import target does not exist" instead of deleting the
# object. To import another workspace, run gtm-export again.

`

var (
	exportWorkspacePattern = regexp.MustCompile(`^accounts/[0-9]+/containers/[0-9]+/workspaces/[0-9]+$`)
	exportNameSeparators   = regexp.MustCompile(`[^a-z0-9]+`)
)

// exportedTypes lists the workspace resources that can be exported, with the
// container feature that tells whether the container supports them.
var exportedTypes = []struct{ typeName, feature string }{
	{"gtm_folder", "supportFolders"},
	{"gtm_built_in_variable", "supportBuiltInVariables"},
	{"gtm_custom_template", "supportTemplates"},
	{"gtm_variable", "supportVariables"},
	{"gtm_trigger", "supportTriggers"},
	{"gtm_tag", "supportTags"},
	{"gtm_google_tag_config", "supportGtagConfigs"},
	{"gtm_client", "supportClients"},
	{"gtm_transformation", "supportTransformations"},
	{"gtm_zone", "supportZones"},
}

// exportedReferences maps API fields that hold object IDs to the resource type
// and attribute they refer to.
var exportedReferences = map[string]struct{ typeName, attribute string }{
	"firingTriggerId":   {"gtm_trigger", "trigger_id"},
	"blockingTriggerId": {"gtm_trigger", "trigger_id"},
	"parentFolderId":    {"gtm_folder", "folder_id"},
}

// ExportOptions configures ExportWorkspace.
type ExportOptions struct {
	// Version is sent to the API in the user agent.
	Version string
	// Workspace is the API-relative workspace path.
	Workspace string
	// RequestsPerSecond limits the request rate. Zero uses the provider default.
	RequestsPerSecond float64
	// Logf receives progress messages.
	Logf func(format string, arguments ...any)

	endpoint string
}

type exportedObject struct {
	resource *genericResource
	name     string
	path     string
	values   map[string]any
}

// ExportWorkspace reads a workspace and returns, by relative file name,
// Terraform configuration with import blocks for every object in it. It only
// reads from the API. The configuration contains GTM values in plain text.
func ExportWorkspace(ctx context.Context, options ExportOptions) (map[string][]byte, error) {
	workspace := strings.Trim(options.Workspace, "/")
	if !exportWorkspacePattern.MatchString(workspace) {
		return nil, fmt.Errorf("workspace %q must have the form accounts/<id>/containers/<id>/workspaces/<id>", options.Workspace)
	}
	logf := options.Logf
	if logf == nil {
		logf = func(string, ...any) {}
	}
	data, err := exportProviderData(ctx, options)
	if err != nil {
		return nil, err
	}
	document := data.documents["v2"]

	containerMethod, err := document.Method("accounts.containers.get")
	if err != nil {
		return nil, err
	}
	containerPath := parentPath(workspace)
	container, err := data.client.Call(ctx, document, containerMethod, map[string]any{"path": containerPath}, nil)
	if err != nil {
		return nil, fmt.Errorf("read container %s: %w", containerPath, err)
	}
	features, hasFeatures := container["features"].(map[string]any)

	specs := make(map[string]ResourceSpec)
	for _, spec := range resourceSpecs() {
		specs[spec.TypeName] = spec
	}
	objects := make(map[string][]*exportedObject)
	// names maps resource type and GTM object ID to the Terraform name.
	names := make(map[string]map[string]string)
	for _, exported := range exportedTypes {
		if supported, _ := features[exported.feature].(bool); hasFeatures && !supported {
			logf("%s: skipped, the container does not report %s", exported.typeName, exported.feature)
			continue
		}
		spec := specs[exported.typeName]
		_, definitions, err := resourceSchemaAttributes(spec, document)
		if err != nil {
			return nil, err
		}
		target := &genericResource{spec: spec, data: data, document: document, definitions: definitions}
		entries, err := listWorkspaceObjects(ctx, target, workspace)
		if err != nil {
			return nil, fmt.Errorf("list %s: %w", exported.typeName, err)
		}
		logf("%s: %d", exported.typeName, len(entries))
		used := make(map[string]bool)
		names[spec.TypeName] = make(map[string]string)
		for _, values := range entries {
			objectPath, err := target.createdPath(workspace, values)
			if err != nil {
				return nil, fmt.Errorf("%s: %w", spec.TypeName, err)
			}
			if !strings.HasPrefix(objectPath, workspace+"/") {
				return nil, fmt.Errorf("%s: object path %q is outside the workspace", spec.TypeName, objectPath)
			}
			identifier := objectPath[strings.LastIndex(objectPath, "/")+1:]
			name := exportName(spec, values, identifier, used)
			names[spec.TypeName][identifier] = name
			objects[spec.TypeName] = append(objects[spec.TypeName], &exportedObject{resource: target, name: name, path: objectPath, values: values})
		}
	}
	return renderExport(workspace, objects, names)
}

// exportProviderData configures the API client in the same way as a provider
// block without arguments, but requests only the read scope.
func exportProviderData(ctx context.Context, options ExportOptions) (*providerData, error) {
	configured := &tagManagerProvider{version: options.Version, endpoint: options.endpoint}
	var schemaResponse frameworkprovider.SchemaResponse
	configured.Schema(ctx, frameworkprovider.SchemaRequest{}, &schemaResponse)
	objectType := schemaResponse.Schema.Type().TerraformType(ctx).(tftypes.Object)
	values := make(map[string]tftypes.Value, len(objectType.AttributeTypes))
	for name, attributeType := range objectType.AttributeTypes {
		values[name] = tftypes.NewValue(attributeType, nil)
	}
	values["scopes"] = tftypes.NewValue(objectType.AttributeTypes["scopes"], []tftypes.Value{
		tftypes.NewValue(tftypes.String, "https://www.googleapis.com/auth/tagmanager.readonly"),
	})
	if options.RequestsPerSecond != 0 {
		values["requests_per_second"] = tftypes.NewValue(tftypes.Number, options.RequestsPerSecond)
	}
	var response frameworkprovider.ConfigureResponse
	configured.Configure(ctx, frameworkprovider.ConfigureRequest{
		Config: tfsdk.Config{Schema: schemaResponse.Schema, Raw: tftypes.NewValue(objectType, values)},
	}, &response)
	if err := diagnosticsError(response.Diagnostics); err != nil {
		return nil, err
	}
	data, ok := response.ResourceData.(*providerData)
	if !ok {
		return nil, errors.New("provider configuration did not return an API client")
	}
	return data, nil
}

func diagnosticsError(diagnostics diag.Diagnostics) error {
	var result []error
	for _, diagnostic := range diagnostics.Errors() {
		result = append(result, fmt.Errorf("%s: %s", diagnostic.Summary(), diagnostic.Detail()))
	}
	return errors.Join(result...)
}

func listWorkspaceObjects(ctx context.Context, target *genericResource, workspace string) ([]map[string]any, error) {
	method, err := target.document.Method("accounts.containers.workspaces." + target.spec.Collection + ".list")
	if err != nil {
		return nil, err
	}
	responseSchema, err := target.document.Schema(method.Response.Ref)
	if err != nil {
		return nil, err
	}
	var field string
	for name, property := range responseSchema.Properties {
		if property.Type == "array" {
			field = name
		}
	}
	values := map[string]any{"parent": workspace}
	result, err := target.data.client.Call(ctx, target.document, method, values, nil)
	if err != nil {
		return nil, err
	}
	source := &genericDataSource{data: target.data, document: target.document, method: method}
	if result, err = source.readRemainingPages(ctx, values, result); err != nil {
		return nil, err
	}
	entries, _ := result[field].([]any)
	objects := make([]map[string]any, 0, len(entries))
	for _, entry := range entries {
		object, ok := entry.(map[string]any)
		if !ok {
			return nil, fmt.Errorf("response field %q entry has type %T", field, entry)
		}
		objects = append(objects, object)
	}
	return objects, nil
}

// exportName derives a unique Terraform name from the GTM display name. Names
// without ASCII letters or digits fall back to the object ID.
func exportName(spec ResourceSpec, values map[string]any, identifier string, used map[string]bool) string {
	displayName, _ := values["name"].(string)
	if spec.BuiltInVariable {
		displayName = snakeCase(identifier)
	}
	slug := func(value string) string {
		return strings.Trim(exportNameSeparators.ReplaceAllString(strings.ToLower(value), "_"), "_")
	}
	prefix := strings.TrimPrefix(spec.TypeName, "gtm_")
	base := slug(displayName)
	if base == "" {
		base = prefix + "_" + slug(identifier)
	} else if base[0] >= '0' && base[0] <= '9' {
		base = prefix + "_" + base
	}
	name := base
	for attempt := 1; used[name]; attempt++ {
		name = base + "_" + slug(identifier)
		if attempt > 1 {
			name = fmt.Sprintf("%s_%d", name, attempt)
		}
	}
	used[name] = true
	return name
}

func renderExport(workspace string, objects map[string][]*exportedObject, names map[string]map[string]string) (map[string][]byte, error) {
	files := make(map[string][]byte)
	locals := hclwrite.NewEmptyFile()
	locals.Body().AppendNewBlock("locals", nil).Body().SetAttributeValue(exportWorkspaceLocal, cty.StringVal(workspace))
	files["gtm_workspace.tf"] = locals.Bytes()

	imports := hclwrite.NewEmptyFile()
	for _, exported := range exportedTypes {
		if len(objects[exported.typeName]) == 0 {
			continue
		}
		file := hclwrite.NewEmptyFile()
		for index, object := range objects[exported.typeName] {
			if index > 0 {
				file.Body().AppendNewline()
			}
			block := file.Body().AppendNewBlock("resource", []string{exported.typeName, object.name})
			if err := renderResource(block.Body(), object, names, files); err != nil {
				return nil, fmt.Errorf("%s %q: %w", exported.typeName, object.name, err)
			}

			importBody := imports.Body().AppendNewBlock("import", nil).Body()
			importBody.SetAttributeTraversal("to", traversal(exported.typeName, object.name))
			importBody.SetAttributeRaw("id", workspacePathTokens(strings.TrimPrefix(object.path, workspace)))
			imports.Body().AppendNewline()
		}
		files[exported.typeName+".tf"] = hclwrite.Format(file.Bytes())
	}
	if content := imports.Bytes(); len(content) > 0 {
		files["gtm_imports.tf"] = hclwrite.Format([]byte(exportImportsHeader + strings.TrimRight(string(content), "\n") + "\n"))
	}
	return files, nil
}

func renderResource(body *hclwrite.Body, object *exportedObject, names map[string]map[string]string, files map[string][]byte) error {
	body.SetAttributeTraversal("parent", traversal("local", exportWorkspaceLocal))
	definitions := make([]fieldDefinition, 0, len(object.resource.definitions))
	for _, definition := range object.resource.definitions {
		if definition.Terraform != "parent" && (definition.Required || definition.Optional) {
			definitions = append(definitions, definition)
		}
	}
	sort.Slice(definitions, func(left, right int) bool {
		if definitions[left].Required != definitions[right].Required {
			return definitions[left].Required
		}
		return definitions[left].Terraform < definitions[right].Terraform
	})
	for _, definition := range definitions {
		remote, ok := object.values[definition.APIName]
		if !ok || remote == nil {
			if definition.Required {
				return fmt.Errorf("the API response does not contain %s", definition.APIName)
			}
			continue
		}
		if text, isText := remote.(string); isText && object.resource.spec.TypeName == "gtm_custom_template" && definition.APIName == "templateData" {
			name := "templates/" + object.name + ".tpl"
			files[name] = []byte(text)
			body.SetAttributeRaw(definition.Terraform, hclwrite.TokensForFunctionCall("file", pathModuleTokens("/"+name)))
			continue
		}
		tokens, err := fieldTokens(definition, remote, names)
		if err != nil {
			return fmt.Errorf("%s: %w", definition.APIName, err)
		}
		body.SetAttributeRaw(definition.Terraform, tokens)
	}
	return nil
}

func fieldTokens(definition fieldDefinition, remote any, names map[string]map[string]string) (hclwrite.Tokens, error) {
	converted, err := responseFieldValue(definition, remote)
	if err != nil {
		return nil, err
	}
	if definition.Kind == fieldJSON {
		value, err := ctyFromJSON(converted.(string))
		if err != nil {
			return nil, err
		}
		return hclwrite.TokensForFunctionCall("jsonencode", hclwrite.TokensForValue(value)), nil
	}
	if reference, ok := exportedReferences[definition.APIName]; ok {
		element := func(identifier string) hclwrite.Tokens {
			if name, exported := names[reference.typeName][identifier]; exported {
				return hclwrite.TokensForTraversal(traversal(reference.typeName, name, reference.attribute))
			}
			// Built-in triggers, such as All Pages, are not workspace objects.
			return hclwrite.TokensForValue(cty.StringVal(identifier))
		}
		switch typed := converted.(type) {
		case string:
			return element(typed), nil
		case []string:
			elements := make([]hclwrite.Tokens, 0, len(typed))
			for _, identifier := range typed {
				elements = append(elements, element(identifier))
			}
			return hclwrite.TokensForTuple(elements), nil
		}
	}
	encoded, err := canonicalJSON(converted)
	if err != nil {
		return nil, err
	}
	value, err := ctyFromJSON(encoded)
	if err != nil {
		return nil, err
	}
	return hclwrite.TokensForValue(value), nil
}

func ctyFromJSON(encoded string) (cty.Value, error) {
	valueType, err := ctyjson.ImpliedType([]byte(encoded))
	if err != nil {
		return cty.NilVal, err
	}
	return ctyjson.Unmarshal([]byte(encoded), valueType)
}

func traversal(root string, attributes ...string) hcl.Traversal {
	result := hcl.Traversal{hcl.TraverseRoot{Name: root}}
	for _, name := range attributes {
		result = append(result, hcl.TraverseAttr{Name: name})
	}
	return result
}

func workspacePathTokens(suffix string) hclwrite.Tokens {
	return templateTokens(traversal("local", exportWorkspaceLocal), suffix)
}

func pathModuleTokens(suffix string) hclwrite.Tokens {
	return templateTokens(traversal("path", "module"), suffix)
}

// templateTokens renders "${<expression>}<suffix>". The suffix contains only
// characters of API paths and exported names, which need no escaping.
func templateTokens(expression hcl.Traversal, suffix string) hclwrite.Tokens {
	tokens := hclwrite.Tokens{
		{Type: hclsyntax.TokenOQuote, Bytes: []byte(`"`)},
		{Type: hclsyntax.TokenTemplateInterp, Bytes: []byte("${")},
	}
	tokens = append(tokens, hclwrite.TokensForTraversal(expression)...)
	return append(tokens,
		&hclwrite.Token{Type: hclsyntax.TokenTemplateSeqEnd, Bytes: []byte("}")},
		&hclwrite.Token{Type: hclsyntax.TokenQuotedLit, Bytes: []byte(suffix)},
		&hclwrite.Token{Type: hclsyntax.TokenCQuote, Bytes: []byte(`"`)},
	)
}

// WriteExport writes exported files below directory. It does not write
// anything when one of the files already exists.
func WriteExport(directory string, files map[string][]byte) error {
	names := make([]string, 0, len(files))
	for name := range files {
		target := filepath.Join(directory, filepath.FromSlash(name))
		if _, err := os.Lstat(target); err == nil {
			return fmt.Errorf("%s already exists; choose another output directory", target)
		} else if !errors.Is(err, os.ErrNotExist) {
			return err
		}
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		target := filepath.Join(directory, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return err
		}
		// GTM values can contain credentials, so only the user can read them.
		file, err := os.OpenFile(target, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
		if err != nil {
			return err
		}
		_, writeErr := file.Write(files[name])
		if err := errors.Join(writeErr, file.Close()); err != nil {
			return err
		}
	}
	return nil
}
