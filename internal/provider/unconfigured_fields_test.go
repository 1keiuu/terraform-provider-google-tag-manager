package provider

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"sync"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

// replacingGTMObject serves one GTM object and, like the GTM API, replaces it
// on update: fields that the request omits are removed.
type replacingGTMObject struct {
	mutex   sync.Mutex
	object  map[string]any
	keep    []string
	updates []map[string]any
}

func (f *replacingGTMObject) ServeHTTP(response http.ResponseWriter, request *http.Request) {
	f.mutex.Lock()
	defer f.mutex.Unlock()
	response.Header().Set("Content-Type", "application/json")
	switch request.Method {
	case http.MethodGet:
	case http.MethodPut:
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
