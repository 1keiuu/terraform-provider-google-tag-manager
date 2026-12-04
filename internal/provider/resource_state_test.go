package provider

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/knownvalue"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/tfjsonpath"

	"github.com/1keiuu/terraform-provider-google-tag-manager/internal/discovery"
)

// fakeGTMObject serves one GTM object. Like the GTM API, it omits fields that
// hold their default value (false, 0, "", empty lists and objects).
type fakeGTMObject struct {
	mutex  sync.Mutex
	object map[string]any
	update func(map[string]any)
}

func newFakeGTMObject(t *testing.T, object map[string]any) (*fakeGTMObject, *httptest.Server) {
	t.Helper()
	fake := &fakeGTMObject{object: object}
	server := httptest.NewServer(http.HandlerFunc(fake.serve))
	t.Cleanup(server.Close)
	return fake, server
}

func (f *fakeGTMObject) set(name string, value any) {
	f.mutex.Lock()
	defer f.mutex.Unlock()
	if value == nil {
		delete(f.object, name)
		return
	}
	f.object[name] = value
}

func (f *fakeGTMObject) serve(response http.ResponseWriter, request *http.Request) {
	f.mutex.Lock()
	defer f.mutex.Unlock()
	response.Header().Set("Content-Type", "application/json")
	switch request.Method {
	case http.MethodPost, http.MethodPut:
		var body map[string]any
		if err := json.NewDecoder(request.Body).Decode(&body); err != nil {
			http.Error(response, err.Error(), http.StatusBadRequest)
			return
		}
		for key, value := range body {
			f.object[key] = value
		}
		if f.update != nil && request.Method == http.MethodPut {
			f.update(f.object)
		}
	case http.MethodGet:
	case http.MethodDelete:
		response.WriteHeader(http.StatusNoContent)
		return
	default:
		http.Error(response, "unexpected method", http.StatusMethodNotAllowed)
		return
	}
	_ = json.NewEncoder(response).Encode(withoutDefaultValues(f.object))
}

func withoutDefaultValues(object map[string]any) map[string]any {
	result := make(map[string]any, len(object))
	for key, value := range object {
		switch typed := value.(type) {
		case nil:
			continue
		case bool:
			if !typed {
				continue
			}
		case string:
			if typed == "" {
				continue
			}
		case float64:
			if typed == 0 {
				continue
			}
		case []any:
			if len(typed) == 0 {
				continue
			}
		case map[string]any:
			if len(typed) == 0 {
				continue
			}
		}
		result[key] = value
	}
	return result
}

func TestReadDetectsFieldsRemovedInGTM(t *testing.T) {
	fake, server := newFakeGTMObject(t, map[string]any{
		"accountId":   "1",
		"containerId": "2",
		"workspaceId": "3",
		"path":        "accounts/1/containers/2/workspaces/3",
		"fingerprint": "one",
	})
	config := testProviderConfig() + `
resource "gtm_workspace" "test" {
  parent      = "accounts/1/containers/2"
  name        = "test"
  description = "managed"
}
`
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviderFactories(server.URL),
		Steps: []resource.TestStep{
			{
				Config: config,
				Check:  resource.TestCheckResourceAttr("gtm_workspace.test", "description", "managed"),
			},
			{
				// Someone clears the description in the GTM UI.
				PreConfig: func() { fake.set("description", nil) },
				Config:    config,
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction("gtm_workspace.test", plancheck.ResourceActionUpdate),
					},
				},
				Check: resource.TestCheckResourceAttr("gtm_workspace.test", "description", "managed"),
			},
		},
	})
}

func TestDefaultValuesOmittedByGTMDoNotCauseDifferences(t *testing.T) {
	_, server := newFakeGTMObject(t, map[string]any{
		"accountId":   "1",
		"containerId": "2",
		"workspaceId": "3",
		"tagId":       "4",
		"path":        "accounts/1/containers/2/workspaces/3/tags/4",
		"fingerprint": "one",
	})
	config := testProviderConfig() + `
resource "gtm_tag" "test" {
  parent         = "accounts/1/containers/2/workspaces/3"
  name           = "test"
  type           = "html"
  paused         = false
  notes          = ""
  parameter_json = "[]"
}
`
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviderFactories(server.URL),
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("gtm_tag.test", "paused", "false"),
					resource.TestCheckResourceAttr("gtm_tag.test", "notes", ""),
					resource.TestCheckResourceAttr("gtm_tag.test", "parameter_json", "[]"),
				),
			},
			{
				ResourceName:      "gtm_tag.test",
				ImportState:       true,
				ImportStateVerify: true,
				// GTM does not return default values, so an import cannot
				// recover the configured spelling of an empty value.
				ImportStateVerifyIgnore: []string{"paused", "notes", "parameter_json"},
			},
		},
	})
}

func TestEquivalentJSONKeepsConfiguredSpelling(t *testing.T) {
	fake, server := newFakeGTMObject(t, map[string]any{
		"accountId":   "1",
		"containerId": "2",
		"workspaceId": "3",
		"variableId":  "4",
		"path":        "accounts/1/containers/2/workspaces/3/variables/4",
		"fingerprint": "one",
	})
	parameter := `[
    { "value": "G-XXXXXXXXXX", "type": "template", "key": "value" }
  ]`
	config := testProviderConfig() + `
resource "gtm_variable" "test" {
  parent         = "accounts/1/containers/2/workspaces/3"
  name           = "measurement id"
  type           = "c"
  parameter_json = <<-JSON
  ` + parameter + `
  JSON
}
`
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviderFactories(server.URL),
		Steps: []resource.TestStep{
			{
				Config: config,
				Check:  resource.TestCheckResourceAttrSet("gtm_variable.test", "parameter_json"),
			},
			{
				// A real change in GTM is still reported.
				PreConfig: func() {
					fake.set("parameter", []any{map[string]any{"key": "value", "type": "template", "value": "G-CHANGED"}})
				},
				Config: config,
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction("gtm_variable.test", plancheck.ResourceActionUpdate),
					},
				},
			},
		},
	})
}

func TestUpdatePlanKeepsStableIdentifiers(t *testing.T) {
	fake, server := newFakeGTMObject(t, map[string]any{
		"accountId":     "1",
		"containerId":   "2",
		"workspaceId":   "3",
		"tagId":         "4",
		"path":          "accounts/1/containers/2/workspaces/3/tags/4",
		"tagManagerUrl": "https://tagmanager.google.com/#/container/accounts/1/containers/2/workspaces/3/tags/4",
		"fingerprint":   "one",
	})
	fake.update = func(object map[string]any) { object["fingerprint"] = "two" }
	config := func(name string) string {
		return testProviderConfig() + `
resource "gtm_tag" "test" {
  parent = "accounts/1/containers/2/workspaces/3"
  name   = "` + name + `"
  type   = "html"
}
`
	}
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviderFactories(server.URL),
		Steps: []resource.TestStep{
			{Config: config("initial")},
			{
				Config: config("updated"),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectKnownValue("gtm_tag.test", tfjsonpath.New("id"), knownvalue.StringExact("accounts/1/containers/2/workspaces/3/tags/4")),
						plancheck.ExpectKnownValue("gtm_tag.test", tfjsonpath.New("tag_id"), knownvalue.StringExact("4")),
						plancheck.ExpectKnownValue("gtm_tag.test", tfjsonpath.New("workspace_id"), knownvalue.StringExact("3")),
						plancheck.ExpectUnknownValue("gtm_tag.test", tfjsonpath.New("fingerprint")),
					},
				},
				Check: resource.TestCheckResourceAttr("gtm_tag.test", "fingerprint", "two"),
			},
		},
	})
}

func TestKeepStateIsOnlyUsedForStringIdentifiers(t *testing.T) {
	t.Parallel()
	for _, spec := range resourceSpecs() {
		document, err := discovery.Load(spec.Version)
		if err != nil {
			t.Fatal(err)
		}
		_, definitions, err := resourceSchemaAttributes(spec, document)
		if err != nil {
			t.Fatal(err)
		}
		for name, definition := range definitions {
			if !definition.KeepState {
				continue
			}
			if definition.Kind != fieldString || definition.Optional || !definition.Computed {
				t.Errorf("%s.%s: KeepState needs a computed-only string attribute", spec.TypeName, name)
			}
			if name == "fingerprint" {
				t.Errorf("%s.fingerprint changes on update and must not keep its prior value", spec.TypeName)
			}
		}
	}
}
