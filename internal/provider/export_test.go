package provider

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
)

const exportTestWorkspace = "accounts/1/containers/2/workspaces/3"

type fakeExportAPI struct {
	mutex    sync.Mutex
	features map[string]any
	lists    map[string][]map[string]any
	requests []string
}

func newFakeExportAPI() *fakeExportAPI {
	object := func(collection, idField, id string, values map[string]any) map[string]any {
		result := map[string]any{
			"accountId": "1", "containerId": "2", "workspaceId": "3", idField: id, "fingerprint": "one",
			"path": exportTestWorkspace + "/" + collection + "/" + id, "tagManagerUrl": "https://tagmanager.google.com/",
		}
		for name, value := range values {
			result[name] = value
		}
		return result
	}
	return &fakeExportAPI{
		features: map[string]any{
			"supportFolders": true, "supportBuiltInVariables": true, "supportTemplates": true, "supportVariables": true,
			"supportTriggers": true, "supportTags": true, "supportGtagConfigs": true, "supportZones": true,
			"supportClients": false,
		},
		lists: map[string][]map[string]any{
			"folders": {object("folders", "folderId", "5", map[string]any{"name": "Marketing"})},
			"built_in_variables": {{
				"accountId": "1", "containerId": "2", "workspaceId": "3", "name": "Page URL", "type": "pageUrl",
				"path": exportTestWorkspace + "/built_in_variables",
			}},
			"templates": {object("templates", "templateId", "6", map[string]any{
				"name": "My Template", "templateData": "___INFO___\n\n{\"a\": \"${b}\"}\n",
			})},
			"variables": {object("variables", "variableId", "7", map[string]any{
				"name": "計測ID", "type": "c",
				"parameter": []any{map[string]any{"key": "value", "type": "template", "value": "G-日本語"}},
			})},
			"triggers": {object("triggers", "triggerId", "9", map[string]any{
				"name": "Sign up", "type": "customEvent", "parentFolderId": "5",
				"customEventFilter": []any{map[string]any{"type": "equals", "parameter": []any{
					map[string]any{"type": "template", "key": "arg0", "value": "{{_event}}"},
					map[string]any{"type": "template", "key": "arg1", "value": "sign_up"},
				}}},
			})},
			"tags": {
				object("tags", "tagId", "10", map[string]any{
					"name": "Pixel", "type": "html", "paused": true, "tagFiringOption": "oncePerEvent",
					"firingTriggerId": []any{"9", "2147479553"}, "parentFolderId": "5",
					"consentSettings": map[string]any{"consentStatus": "notSet"},
					"parameter": []any{map[string]any{
						"key": "html", "type": "template",
						"value": "<script>\n\tconst a = `${x}` + \"%{y}\" + '\\\\' && 1;\n</script>",
					}},
				}),
				object("tags", "tagId", "11", map[string]any{"name": "pixel!", "type": "img"}),
				object("tags", "tagId", "12", map[string]any{"name": "404 page", "type": "img"}),
			},
		},
	}
}

func (f *fakeExportAPI) ServeHTTP(response http.ResponseWriter, request *http.Request) {
	f.mutex.Lock()
	defer f.mutex.Unlock()
	f.requests = append(f.requests, request.Method+" "+request.URL.Path)
	response.Header().Set("Content-Type", "application/json")
	if request.Method == http.MethodDelete {
		response.WriteHeader(http.StatusNoContent)
		return
	}
	if request.Method != http.MethodGet {
		http.Error(response, "unexpected method", http.StatusMethodNotAllowed)
		return
	}
	resourcePath := strings.TrimPrefix(request.URL.Path, "/tagmanager/v2/")
	if resourcePath == "accounts/1/containers/2" {
		_ = json.NewEncoder(response).Encode(map[string]any{"path": resourcePath, "features": f.features})
		return
	}
	fields := map[string]string{
		"folders": "folder", "built_in_variables": "builtInVariable", "templates": "template", "variables": "variable",
		"triggers": "trigger", "tags": "tag", "gtag_config": "gtagConfig", "zones": "zone",
	}
	parts := strings.Split(strings.TrimPrefix(resourcePath, exportTestWorkspace+"/"), "/")
	field, known := fields[parts[0]]
	entries := f.lists[parts[0]]
	switch {
	case !known:
		http.NotFound(response, request)
	case len(parts) == 2:
		for _, entry := range entries {
			if entry["path"] == resourcePath {
				_ = json.NewEncoder(response).Encode(entry)
				return
			}
		}
		http.NotFound(response, request)
	case len(entries) > 1 && request.URL.Query().Get("pageToken") == "":
		_ = json.NewEncoder(response).Encode(map[string]any{field: entries[:1], "nextPageToken": "next"})
	case len(entries) > 1:
		_ = json.NewEncoder(response).Encode(map[string]any{field: entries[1:]})
	default:
		_ = json.NewEncoder(response).Encode(map[string]any{field: entries})
	}
}

func exportTestFiles(t *testing.T, endpoint string) map[string][]byte {
	t.Helper()
	t.Setenv("GOOGLE_CREDENTIALS", "")
	t.Setenv("GOOGLE_IMPERSONATE_SERVICE_ACCOUNT", "")
	t.Setenv("GOOGLE_OAUTH_ACCESS_TOKEN", "test-token")
	files, err := ExportWorkspace(context.Background(), ExportOptions{
		Version: "test", Workspace: exportTestWorkspace, RequestsPerSecond: 1000, endpoint: endpoint,
	})
	if err != nil {
		t.Fatal(err)
	}
	return files
}

func TestExportedWorkspaceImportsWithoutChanges(t *testing.T) {
	api := newFakeExportAPI()
	server := httptest.NewServer(api)
	defer server.Close()
	files := exportTestFiles(t, server.URL)
	for _, request := range api.requests {
		if !strings.HasPrefix(request, "GET ") {
			t.Errorf("export sent %s", request)
		}
		if strings.HasSuffix(request, "/clients") {
			t.Error("export listed clients of a container that does not support them")
		}
	}

	directory := t.TempDir()
	if err := WriteExport(directory, files); err != nil {
		t.Fatal(err)
	}
	// The test framework writes one file to its own directory, so the template
	// is read from the export directory instead of path.module.
	var configuration strings.Builder
	configuration.WriteString(testProviderConfig())
	for name, content := range files {
		if strings.HasSuffix(name, ".tf") {
			configuration.WriteString(strings.ReplaceAll(string(content), "${path.module}", filepath.ToSlash(directory)) + "\n")
		}
	}
	addresses := []string{
		"gtm_folder.marketing", "gtm_built_in_variable.page_url", "gtm_custom_template.my_template",
		"gtm_variable.id", "gtm_trigger.sign_up", "gtm_tag.pixel", "gtm_tag.pixel_11", "gtm_tag.tag_404_page",
	}
	var checks []plancheck.PlanCheck
	for _, address := range addresses {
		checks = append(checks, plancheck.ExpectResourceAction(address, plancheck.ResourceActionNoop))
	}
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviderFactories(server.URL),
		Steps: []resource.TestStep{{
			Config:           configuration.String(),
			ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: checks},
		}},
	})
}

func TestExportRendersReferences(t *testing.T) {
	server := httptest.NewServer(newFakeExportAPI())
	defer server.Close()
	files := exportTestFiles(t, server.URL)
	for name, fragments := range map[string][]string{
		"gtm_workspace.tf":       {`gtm_workspace = "accounts/1/containers/2/workspaces/3"`},
		"gtm_tag.tf":             {`[gtm_trigger.sign_up.trigger_id, "2147479553"]`, "gtm_folder.marketing.folder_id", "jsonencode("},
		"gtm_custom_template.tf": {`file("${path.module}/templates/my_template.tpl")`},
		"gtm_imports.tf":         {"# Delete this file after", `"${local.gtm_workspace}/tags/10"`, `"${local.gtm_workspace}/built_in_variables/pageUrl"`},
	} {
		for _, fragment := range fragments {
			if !strings.Contains(string(files[name]), fragment) {
				t.Errorf("%s does not contain %s:\n%s", name, fragment, files[name])
			}
		}
	}
}

func TestExportNames(t *testing.T) {
	t.Parallel()
	used := make(map[string]bool)
	spec := ResourceSpec{TypeName: "gtm_tag"}
	for _, test := range []struct{ displayName, identifier, want string }{
		{"GA4 - Page View", "1", "ga4_page_view"},
		{"ga4 page view", "2", "ga4_page_view_2"},
		{"タグ", "3", "tag_3"},
		{"404", "4", "tag_404"},
		{"ga4 page view 5", "9", "ga4_page_view_5"},
		{"GA4 page view", "5", "ga4_page_view_5_2"},
	} {
		if got := exportName(spec, map[string]any{"name": test.displayName}, test.identifier, used); got != test.want {
			t.Errorf("exportName(%q) = %q, want %q", test.displayName, got, test.want)
		}
	}
}

func TestExportRejectsInvalidWorkspace(t *testing.T) {
	t.Parallel()
	for _, workspace := range []string{"", "accounts/1/containers/2", "accounts/1/containers/2/workspaces/3/tags/4", "accounts/../containers/2/workspaces/3"} {
		if _, err := ExportWorkspace(context.Background(), ExportOptions{Workspace: workspace}); err == nil {
			t.Errorf("workspace %q was accepted", workspace)
		}
	}
}

func TestWriteExportDoesNotOverwrite(t *testing.T) {
	t.Parallel()
	directory := t.TempDir()
	existing := filepath.Join(directory, "b.tf")
	if err := os.WriteFile(existing, []byte("mine"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := WriteExport(directory, map[string][]byte{"a.tf": []byte("a"), "b.tf": []byte("b")}); err == nil {
		t.Fatal("an existing file was accepted")
	}
	if content, _ := os.ReadFile(existing); string(content) != "mine" {
		t.Errorf("existing file was changed to %q", content)
	}
	if _, err := os.Stat(filepath.Join(directory, "a.tf")); !os.IsNotExist(err) {
		t.Error("a file was written although another one already existed")
	}
}
