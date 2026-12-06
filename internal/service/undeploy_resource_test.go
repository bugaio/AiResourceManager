package service

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/anthropic/airesourcemanager/internal/model"
)

func TestUndeployAfterPartialDeleteUsesResourceType(t *testing.T) {
	for _, kind := range []string{"config", "prompt"} {
		for _, tracked := range []bool{false, true} {
			name := kind
			if tracked {
				name += "-tracked"
			}
			t.Run(name, func(t *testing.T) {
				svc, _, _, rr, dir := setupDeploySvc(t)
				groupID := "mixed-history"
				if err := svc.groupRepo.InsertGroup(&model.Group{ID: groupID, Name: groupID, Type: kind}); err != nil {
					t.Fatal(err)
				}
				var resources []*model.Resource
				for _, id := range []string{"first", "second"} {
					path := filepath.Join(dir, id+".json")
					content := `{"` + id + `":true}`
					if kind == "prompt" {
						path = filepath.Join(dir, id+".md")
						content = "content of " + id
					}
					if err := os.WriteFile(path, []byte(content), 0644); err != nil {
						t.Fatal(err)
					}
					r := &model.Resource{ID: id, Name: id, Type: kind, Path: path}
					if err := rr.InsertResource(r); err != nil {
						t.Fatal(err)
					}
					resources = append(resources, r)
				}
				if err := svc.groupRepo.AddResourcesToGroup(groupID, []string{resources[0].ID, resources[1].ID}); err != nil {
					t.Fatal(err)
				}
				target, external := filepath.Join(dir, "target.json"), `{"external":true}`
				if kind == "prompt" {
					target, external = filepath.Join(dir, "target.md"), "external text\n"
				}
				if err := os.WriteFile(target, []byte(external), 0644); err != nil {
					t.Fatal(err)
				}
				dep, err := svc.Deploy(&model.DeployRequest{GroupID: &groupID, TargetPath: target, Track: tracked})
				if err != nil {
					t.Fatal(err)
				}
				items, err := svc.deployRepo.GetDeploymentItems(dep.ID)
				if err != nil {
					t.Fatal(err)
				}
				if err := svc.deployRepo.DeleteDeployment(dep.ID); err != nil {
					t.Fatal(err)
				}
				dep.DeployType = "symlink"
				if _, err := svc.deployRepo.InsertDeployment(dep); err != nil {
					t.Fatal(err)
				}
				for _, item := range items {
					if err := svc.deployRepo.InsertDeploymentItem(&item); err != nil {
						t.Fatal(err)
					}
				}
				resourceSvc := NewResourceService(rr, dir)
				resourceSvc.SetDeployService(svc)
				if _, err := resourceSvc.DeleteResource(resources[0].ID, true, false); err != nil {
					t.Fatal(err)
				}
				before, err := os.ReadFile(target)
				if err != nil {
					t.Fatal(err)
				}
				// Metadata failures must not change the target or discard retry records.
				metaPath := filepath.Join(metaDirFor(target), "_meta.json")
				metaBefore, err := os.ReadFile(metaPath)
				if err != nil {
					t.Fatal(err)
				}
				if err := os.Remove(metaPath); err != nil {
					t.Fatal(err)
				}
				if err := os.Mkdir(metaPath, 0755); err != nil {
					t.Fatal(err)
				}
				if err := svc.Undeploy(dep.ID); err == nil {
					t.Fatal("metadata failure reported successful undeploy")
				}
				if data, err := os.ReadFile(target); err != nil || string(data) != string(before) {
					t.Fatalf("metadata failure changed target: %s %v", data, err)
				}
				if err := os.Remove(metaPath); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(metaPath, metaBefore, 0644); err != nil {
					t.Fatal(err)
				}
				// A real target failure must retain the remaining deployment for retry.
				if err := os.Remove(target); err != nil {
					t.Fatal(err)
				}
				if err := os.Mkdir(target, 0755); err != nil {
					t.Fatal(err)
				}
				if err := svc.Undeploy(dep.ID); err == nil {
					t.Fatal("target failure reported successful undeploy")
				}
				if remaining, err := svc.deployRepo.GetDeploymentItems(dep.ID); err != nil || len(remaining) != 1 || remaining[0].ResourceID != resources[1].ID {
					t.Fatalf("failed undeploy lost retry item: %v %v", remaining, err)
				}
				if err := os.Remove(target); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(target, before, 0644); err != nil {
					t.Fatal(err)
				}
				if err := svc.deployRepo.InsertDeploymentItem(&model.DeploymentItem{
					ID: "duplicate-item", DeploymentID: dep.ID, ResourceID: resources[1].ID, LinkPath: items[0].LinkPath,
				}); err != nil {
					t.Fatal(err)
				}
				if err := svc.Undeploy(dep.ID); err != nil {
					t.Fatal(err)
				}
				if got, err := svc.deployRepo.GetDeploymentByID(dep.ID); err != nil || got != nil {
					t.Fatalf("explicit undeploy did not stop tracking: %v %v", got, err)
				}
				data, err := os.ReadFile(target)
				if err != nil {
					t.Fatal(err)
				}
				if kind == "prompt" {
					if string(data) != external {
						t.Fatalf("external prompt content changed: %q", data)
					}
				} else {
					var content map[string]interface{}
					if json.Unmarshal(data, &content) != nil || len(content) != 1 || content["external"] != true {
						t.Fatalf("external Config content changed: %s", data)
					}
				}
				meta, err := os.ReadFile(filepath.Join(metaDirFor(target), "_meta.json"))
				if err != nil || strings.Contains(string(meta), dep.ID) {
					t.Fatalf("undeployed metadata remains: %s %v", meta, err)
				}
				if _, err := os.Stat(resources[1].Path); err != nil {
					t.Fatalf("undeploy deleted resource source: %v", err)
				}
			})
		}
	}
}
