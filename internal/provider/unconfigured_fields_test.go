package provider

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"regexp"
	"strings"
	"sync"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

// replacingGTMObject serves one GTM object and, like the GTM API, replaces it
// on update: fields that the request omits are removed.
type replacingGTMObject struct {
	mutex   sync.Mutex
	object  map[string]any
	keep    []string
	updates []map[string]any
	// defaults are stored when a request omits the field, like the defaults
	// that GTM fills in.
	defaults map[string]any
	fail     bool
}

func (f *replacingGTMObject) ServeHTTP(response http.ResponseWriter, request *http.Request) {
	f.mutex.Lock()
	defer f.mutex.Unlock()
	response.Header().Set("Content-Type", "application/json")
	switch request.Method {
	case http.MethodGet:
	case http.MethodPost, http.MethodPut:
		if f.fail {
			http.Error(response, "test failure", http.StatusBadRequest)
			return
		}
		var body map[string]any
		if err := json.NewDecoder(request.Body).Decode(&body); err != nil {
			http.Error(response, err.Error(), http.StatusBadRequest)
			return
		}
		f.updates = append(f.updates, body)
		replaced := map[string]any{"fingerprint": "two"}
		for _, name := range f.keep {
			replaced[name] = f.object[name]
		}
		for name, value := range f.defaults {
			replaced[name] = value
		}
		for name, value := range body {
			replaced[name] = value
		}
		f.object = replaced
	case http.MethodDelete:
		response.WriteHeader(http.StatusNoContent)
		return
	default:
		http.Error(response, "unexpected method", http.StatusMethodNotAllowed)
		return
	}
	_ = json.NewEncoder(response).Encode(withoutDefaultValues(f.object))
}

func (f *replacingGTMObject) lastUpdate(t *testing.T) map[string]any {
	t.Helper()
	f.mutex.Lock()
	defer f.mutex.Unlock()
	if len(f.updates) == 0 {
		t.Fatal("no update request was sent")
	}
	return f.updates[len(f.updates)-1]
}

func TestUpdateKeepsUnconfiguredFieldsOfImportedResource(t *testing.T) {
	parameter := []any{map[string]any{"key": "html", "type": "template", "value": "<b>keep</b>"}}
	fake := &replacingGTMObject{
		keep: []string{"accountId", "containerId", "workspaceId", "tagId", "path"},
		object: map[string]any{
			"accountId": "1", "containerId": "2", "workspaceId": "3", "tagId": "4",
			"path":            "accounts/1/containers/2/workspaces/3/tags/4",
			"fingerprint":     "one",
			"name":            "initial",
			"type":            "html",
			"notes":           "keep",
			"paused":          true,
			"firingTriggerId": []any{"9"},
			"parameter":       parameter,
		},
	}
	server := httptest.NewServer(fake)
	defer server.Close()
	config := func(name, tagType, extra string) string {
		return testProviderConfig() + `
import {
  to = gtm_tag.test
  id = "accounts/1/containers/2/workspaces/3/tags/4"
}

resource "gtm_tag" "test" {
  parent = "accounts/1/containers/2/workspaces/3"
  name   = "` + name + `"
  type   = "` + tagType + `"
` + extra + `
}
`
	}
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviderFactories(server.URL),
		Steps: []resource.TestStep{
			{Config: config("initial", "html", "")},
			{
				Config: config("renamed", "html", ""),
				Check: func(*terraform.State) error {
					sent := fake.lastUpdate(t)
					if sent["name"] != "renamed" || sent["notes"] != "keep" || sent["paused"] != true {
						t.Errorf("unexpected update request: %v", sent)
					}
					if !reflect.DeepEqual(sent["parameter"], parameter) {
						t.Errorf("parameter = %v, want %v", sent["parameter"], parameter)
					}
					if !reflect.DeepEqual(sent["firingTriggerId"], []any{"9"}) {
						t.Errorf("firingTriggerId = %v, want [9]", sent["firingTriggerId"])
					}
					if _, ok := sent["fingerprint"]; ok {
						t.Error("the request body contains the previous fingerprint")
					}
					return nil
				},
			},
			{
				// Empty values still clear a field.
				Config: config("renamed", "html", `  notes = ""`),
				Check: func(*terraform.State) error {
					if sent := fake.lastUpdate(t); sent["notes"] != "" {
						t.Errorf("notes = %v, want an empty string", sent["notes"])
					}
					return nil
				},
			},
			{
				// Parameters belong to the previous type.
				Config: config("renamed", "img", ""),
				Check: func(*terraform.State) error {
					sent := fake.lastUpdate(t)
					if _, ok := sent["parameter"]; ok {
						t.Errorf("parameter of the previous type was sent: %v", sent["parameter"])
					}
					if sent["paused"] != true {
						t.Errorf("paused = %v, want true", sent["paused"])
					}
					return nil
				},
			},
		},
	})
}

func TestAccountSettingsKeepUnconfiguredFieldsWhenAdopted(t *testing.T) {
	fake := &replacingGTMObject{
		keep: []string{"accountId", "path", "features"},
		object: map[string]any{
			"accountId": "1", "path": "accounts/1", "fingerprint": "one", "name": "initial", "shareData": true,
			"features": map[string]any{"supportUserPermissions": true},
		},
	}
	server := httptest.NewServer(fake)
	defer server.Close()
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviderFactories(server.URL),
		Steps: []resource.TestStep{{
			Config: testProviderConfig() + `
resource "gtm_account_settings" "test" {
  path = "accounts/1"
  name = "renamed"
}
`,
			Check: func(*terraform.State) error {
				sent := fake.lastUpdate(t)
				if sent["name"] != "renamed" || sent["shareData"] != true {
					t.Errorf("unexpected update request: %v", sent)
				}
				if _, ok := sent["features"]; ok {
					t.Error("the request body contains the read-only features")
				}
				return nil
			},
		}},
	})
}

func TestRemovedAttributesAreCleared(t *testing.T) {
	fake := &replacingGTMObject{
		keep: []string{"accountId", "containerId", "workspaceId", "tagId", "path"},
		object: map[string]any{
			"accountId": "1", "containerId": "2", "workspaceId": "3", "tagId": "4",
			"path": "accounts/1/containers/2/workspaces/3/tags/4",
		},
		defaults: map[string]any{"tagFiringOption": "oncePerEvent"},
	}
	server := httptest.NewServer(fake)
	defer server.Close()
	config := func(attributes string) string {
		return testProviderConfig() + `
resource "gtm_tag" "test" {
  parent = "accounts/1/containers/2/workspaces/3"
  name   = "test"
  type   = "html"
` + attributes + `
}
`
	}
	planned := func(action plancheck.ResourceActionType) resource.ConfigPlanChecks {
		return resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction("gtm_tag.test", action)}}
	}
	setInGTM := func(name string, value any) {
		fake.mutex.Lock()
		defer fake.mutex.Unlock()
		fake.object[name] = value
	}
	setFail := func(fail bool) {
		fake.mutex.Lock()
		defer fake.mutex.Unlock()
		fake.fail = fail
	}
	all := `
  notes             = "note"
  paused            = true
  firing_trigger_id = ["9"]
  tag_firing_option = "unlimited"
  parameter_json    = jsonencode([{ key = "html", type = "template", value = "<b>a</b>" }])
`
	withoutNotes := strings.Replace(all, `notes             = "note"`, "", 1)
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviderFactories(server.URL),
		Steps: []resource.TestStep{
			{Config: config(all)},
			{
				// A failed update must not lose track of the removed attribute.
				PreConfig:   func() { setFail(true) },
				Config:      config(withoutNotes),
				ExpectError: regexp.MustCompile("Unable to update GTM resource"),
			},
			{
				PreConfig:        func() { setFail(false) },
				Config:           config(withoutNotes),
				ConfigPlanChecks: planned(plancheck.ResourceActionUpdate),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckNoResourceAttr("gtm_tag.test", "notes"),
					resource.TestCheckResourceAttr("gtm_tag.test", "paused", "true"),
					func(*terraform.State) error {
						sent := fake.lastUpdate(t)
						if _, ok := sent["notes"]; ok {
							t.Errorf("removed notes were sent: %v", sent["notes"])
						}
						if sent["paused"] != true || sent["parameter"] == nil {
							t.Errorf("configured fields are missing: %v", sent)
						}
						return nil
					},
				),
			},
			{
				// GTM replaces a cleared value with its default.
				Config:           config(""),
				ConfigPlanChecks: planned(plancheck.ResourceActionUpdate),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckNoResourceAttr("gtm_tag.test", "parameter_json"),
					resource.TestCheckNoResourceAttr("gtm_tag.test", "paused"),
					resource.TestCheckNoResourceAttr("gtm_tag.test", "firing_trigger_id.#"),
					resource.TestCheckResourceAttr("gtm_tag.test", "tag_firing_option", "oncePerEvent"),
				),
			},
			{
				// Values that the configuration never set are left alone.
				PreConfig:        func() { setInGTM("notes", "from the GTM UI") },
				Config:           config(""),
				ConfigPlanChecks: planned(plancheck.ResourceActionNoop),
			},
		},
	})
}
