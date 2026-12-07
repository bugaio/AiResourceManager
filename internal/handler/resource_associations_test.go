package handler

import (
	"encoding/json"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"github.com/anthropic/airesourcemanager/internal/model"
	"github.com/anthropic/airesourcemanager/internal/repo"
	"github.com/anthropic/airesourcemanager/internal/service"
	"github.com/gin-gonic/gin"
)

func TestExistingResourceRoutesSerializeCompleteAssociations(t *testing.T) {
	db, err := repo.NewDB(filepath.Join(t.TempDir(), "associations.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := repo.RunMigrations(db); err != nil {
		t.Fatal(err)
	}
	rr, gr, pr := repo.NewResourceRepo(db), repo.NewGroupRepo(db), repo.NewPresetRepo(db)
	svc := service.NewResourceService(rr, t.TempDir())
	svc.SetPresetRepo(pr)
	for _, id := range []string{"linked", "empty"} {
		if err := rr.InsertResource(&model.Resource{ID: id, Name: id, Type: "skill", Path: id}); err != nil {
			t.Fatal(err)
		}
	}
	for _, id := range []string{"first", "second"} {
		if err := gr.InsertGroup(&model.Group{ID: id, Name: "group-" + id, Type: "skill"}); err != nil {
			t.Fatal(err)
		}
		if err := pr.InsertPreset(&model.Preset{ID: id, Name: "preset-" + id}); err != nil {
			t.Fatal(err)
		}
		if err := rr.InsertGroupResource(id, "linked"); err != nil {
			t.Fatal(err)
		}
		if err := pr.LinkResources(id, []string{"linked"}); err != nil {
			t.Fatal(err)
		}
	}
	router := gin.New()
	RegisterResourceRoutes(router.Group("/api/v1"), NewResourceHandler(svc))
	for _, path := range []string{"/linked", "/empty", "?type=skill&include_links=true&page_size=100"} {
		response := httptest.NewRecorder()
		router.ServeHTTP(response, httptest.NewRequest("GET", "/api/v1/resources"+path, nil))
		var payload struct {
			Code int
			Data json.RawMessage
		}
		if err := json.Unmarshal(response.Body.Bytes(), &payload); err != nil {
			t.Fatal(err)
		}
		if response.Code != 200 || payload.Code != 0 {
			t.Fatalf("%s: %s", path, response.Body.String())
		}
		var resources []map[string]json.RawMessage
		if path[0] == '/' {
			var resource map[string]json.RawMessage
			if err := json.Unmarshal(payload.Data, &resource); err != nil {
				t.Fatal(err)
			}
			resources = append(resources, resource)
		} else {
			var list struct{ List []map[string]json.RawMessage }
			if err := json.Unmarshal(payload.Data, &list); err != nil {
				t.Fatal(err)
			}
			resources = list.List
		}
		for _, resource := range resources {
			var id string
			if err := json.Unmarshal(resource["id"], &id); err != nil {
				t.Fatal(err)
			}
			if id == "empty" {
				if string(resource["group_links"]) != "[]" || string(resource["preset_links"]) != "[]" {
					t.Fatalf("%s: queried empty links are not explicit arrays: %s", path, payload.Data)
				}
			} else {
				for _, field := range []string{"group_links", "preset_links"} {
					var links []struct{ ID, Name string }
					if err := json.Unmarshal(resource[field], &links); err != nil {
						t.Fatal(err)
					}
					if len(links) != 2 || links[0].Name == "" || links[1].Name == "" {
						t.Fatalf("%s lost names: %s", path, resource[field])
					}
				}
			}
		}
	}
}
