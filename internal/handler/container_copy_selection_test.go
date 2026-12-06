package handler

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"github.com/anthropic/airesourcemanager/internal/model"
	"github.com/anthropic/airesourcemanager/internal/repo"
	"github.com/anthropic/airesourcemanager/internal/service"
	"github.com/gin-gonic/gin"
)

func TestCopyContainerRequestContract(t *testing.T) {
	for _, kind := range []string{"groups", "presets"} {
		for _, input := range []struct {
			name, body string
			count      int
			valid      bool
		}{
			{"legacy", "", 1, true}, {"object", `{}`, 1, true}, {"null IDs", `{"resource_ids":null}`, 1, true},
			{"selection", `{"name":"  自定义  ","resource_ids":["%s"]}`, 1, true}, {"empty", `{"resource_ids":[]}`, 0, true},
			{"blank name", `{"name":"  "}`, 0, false}, {"external", `{"resource_ids":["external"]}`, 0, false},
			{"duplicate", `{"resource_ids":["%s","%s"]}`, 0, false}, {"malformed", `{`, 0, false},
			{"wrong type", `{"resource_ids":"wrong"}`, 0, false},
		} {
			t.Run(kind+"/"+input.name, func(t *testing.T) {
				base := t.TempDir()
				db, err := repo.NewDB(filepath.Join(base, "test.db"))
				if err != nil {
					t.Fatal(err)
				}
				defer db.Close()
				if err := repo.RunMigrations(db); err != nil {
					t.Fatal(err)
				}
				rr, gr, pr := repo.NewResourceRepo(db), repo.NewGroupRepo(db), repo.NewPresetRepo(db)
				rs := service.NewResourceService(rr, base)
				gs := service.NewGroupService(gr, nil, nil)
				gs.SetResourceService(rs)
				ps := service.NewPresetService(pr, rr, rs, nil, nil, nil)
				resource, err := rs.CreateResource(&model.CreateResourceReq{Name: "资源", Type: "prompt"})
				if err != nil {
					t.Fatal(err)
				}
				var sourceID string
				router := gin.New()
				if kind == "groups" {
					source, err := gs.CreateGroup(&model.CreateGroupReq{Name: "来源", Type: "prompt"})
					if err != nil {
						t.Fatal(err)
					}
					sourceID = source.ID
					if err := gr.AddResourcesToGroup(sourceID, []string{resource.ID}); err != nil {
						t.Fatal(err)
					}
					RegisterGroupRoutes(router.Group("/api/v1"), NewGroupHandler(gs))
				} else {
					source, err := ps.CreatePreset(&model.CreatePresetReq{Name: "来源"})
					if err != nil {
						t.Fatal(err)
					}
					sourceID = source.ID
					if err := pr.LinkResources(sourceID, []string{resource.ID}); err != nil {
						t.Fatal(err)
					}
					RegisterPresetRoutes(router.Group("/api/v1"), NewPresetHandler(ps))
				}
				body := input.body
				if input.name == "selection" {
					body = fmt.Sprintf(body, resource.ID)
				}
				if input.name == "duplicate" {
					body = fmt.Sprintf(body, resource.ID, resource.ID)
				}
				request := httptest.NewRequest("POST", "/api/v1/"+kind+"/"+sourceID+"/copy", bytes.NewBufferString(body))
				request.Header.Set("Content-Type", "application/json")
				response := httptest.NewRecorder()
				router.ServeHTTP(response, request)
				var got struct {
					Code int
					Data struct {
						Name          string
						ResourceCount int `json:"resource_count"`
					}
				}
				if err := json.Unmarshal(response.Body.Bytes(), &got); err != nil {
					t.Fatal(err)
				}
				if (got.Code == 0) != input.valid {
					t.Fatalf("unexpected response: %s", response.Body.String())
				}
				if input.valid {
					wantName := "来源-copy"
					if input.name == "selection" {
						wantName = "自定义"
					}
					if got.Data.Name != wantName || got.Data.ResourceCount != input.count {
						t.Fatalf("wrong copy: %s", response.Body.String())
					}
				}
			})
		}
	}
}
