package service

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/anthropic/airesourcemanager/internal/model"
	"github.com/anthropic/airesourcemanager/internal/util"
)

func TestDeleteResourceConfirmationAndCleanupFailure(t *testing.T) {
	for _, fault := range []string{"none", "target", "metadata"} {
		t.Run(fault, func(t *testing.T) {
			svc, presets, _, rr, dir := setupDeploySvc(t)
			resources := NewResourceService(rr, dir)
			resources.SetDeployService(svc)
			resources.SetPresetRepo(presets)
			r := createConfigResource(t, rr, dir, "", "delete", `{"managed":{"drop":1},"shared":[1]}`)
			keep := createConfigResource(t, rr, dir, "", "keep", `{"managed":{"keep":2},"shared":[2]}`)
			if err := presets.InsertPreset(&model.Preset{ID: "linked", Name: "linked"}); err != nil {
				t.Fatal(err)
			}
			if err := presets.LinkResources("linked", []string{r.ID}); err != nil {
				t.Fatal(err)
			}
			groupID := "source-group"
			if err := svc.groupRepo.InsertGroup(&model.Group{ID: groupID, Name: groupID, Type: "config"}); err != nil {
				t.Fatal(err)
			}
			if err := svc.groupRepo.AddResourcesToGroup(groupID, []string{r.ID, keep.ID}); err != nil {
				t.Fatal(err)
			}
			target := filepath.Join(dir, "target.json")
			if err := os.WriteFile(target, []byte(`{"unmanaged":true}`), 0644); err != nil {
				t.Fatal(err)
			}
			dep, err := svc.Deploy(&model.DeployRequest{GroupID: &groupID, TargetPath: target})
			if err != nil {
				t.Fatal(err)
			}
			original, err := os.ReadFile(target)
			if err != nil {
				t.Fatal(err)
			}
			metaPath := filepath.Join(metaDirFor(target), "_meta.json")
			meta, err := os.ReadFile(metaPath)
			if err != nil {
				t.Fatal(err)
			}
			assertSourceAndLink := func() {
				t.Helper()
				if got, err := rr.GetResourceByID(r.ID); err != nil || got == nil {
					t.Fatalf("failed or cancelled delete lost resource: %v %v", got, err)
				}
				if _, err := os.Stat(r.Path); err != nil {
					t.Fatalf("failed or cancelled delete lost source: %v", err)
				}
				if links, err := presets.ListPresetsByResourceID(r.ID); err != nil || len(links) != 1 {
					t.Fatalf("failed or cancelled delete lost Preset link: %v %v", links, err)
				}
			}
			for _, confirm := range []bool{false, true} {
				if _, err := resources.DeleteResource(r.ID, confirm, false); err == nil || err.(*model.BizError).Code != model.ErrResourceLockedByPreset {
					t.Fatalf("missing Preset confirmation: %v", err)
				}
			}
			if _, err := resources.DeleteResource(r.ID, false, true); err == nil || err.(*model.BizError).Code != model.ErrResourceHasDeploy {
				t.Fatalf("missing deployment confirmation: %v", err)
			}
			assertSourceAndLink()
			if data, _ := os.ReadFile(target); string(data) != string(original) {
				t.Fatal("confirmation changed deployed content")
			}

			if fault != "none" {
				broken := target
				if fault == "metadata" {
					broken = metaPath
				}
				if err := os.Remove(broken); err != nil {
					t.Fatal(err)
				}
				if err := os.Mkdir(broken, 0755); err != nil {
					t.Fatal(err)
				}
				if _, err := resources.DeleteResource(r.ID, true, true); err == nil {
					t.Fatal("cleanup failure reported success")
				}
				assertSourceAndLink()
				if fault == "metadata" {
					if data, err := os.ReadFile(target); err != nil || string(data) != string(original) {
						t.Fatalf("metadata failure changed merged content before retry: %s %v", data, err)
					}
				}
				if items, err := svc.deployRepo.GetDeploymentItems(dep.ID); err != nil || len(items) != 2 {
					t.Fatalf("cleanup failure lost retry records: %v %v", items, err)
				}
				if err := os.Remove(broken); err != nil {
					t.Fatal(err)
				}
				restore := original
				if fault == "metadata" {
					restore = meta
				}
				if err := os.WriteFile(broken, restore, 0644); err != nil {
					t.Fatal(err)
				}
			}
			if _, err := resources.DeleteResource(r.ID, true, true); err != nil {
				t.Fatal(err)
			}
			if got, err := rr.GetResourceByID(r.ID); err != nil || got != nil {
				t.Fatalf("resource not deleted: %v %v", got, err)
			}
			if _, err := os.Stat(r.Path); !os.IsNotExist(err) {
				t.Fatalf("source not deleted: %v", err)
			}
			if links, err := presets.ListPresetsByResourceID(r.ID); err != nil || len(links) != 0 {
				t.Fatalf("Preset link remains: %v %v", links, err)
			}
			if items, err := svc.deployRepo.GetDeploymentItems(dep.ID); err != nil || len(items) != 1 || items[0].ResourceID != keep.ID {
				t.Fatalf("other deployed resource changed: %v %v", items, err)
			}
			data, err := os.ReadFile(target)
			var actual map[string]interface{}
			if err != nil || json.Unmarshal(data, &actual) != nil || actual["unmanaged"] != true || actual["managed"].(map[string]interface{})["keep"] != float64(2) || len(actual["shared"].([]interface{})) != 1 || actual["shared"].([]interface{})[0] != float64(2) {
				t.Fatalf("other content changed: %s %v", data, err)
			}
			data, err = os.ReadFile(metaPath)
			var remaining model.MetaJSON
			if err != nil || json.Unmarshal(data, &remaining) != nil || len(remaining.Deployments) != 1 || remaining.Deployments[0].ResourceUUID != keep.ID {
				t.Fatalf("wrong metadata after partial deletion: %s %v", data, err)
			}
		})
	}
}

func TestDeleteResourceSourceFailureKeepsRecordAndPreset(t *testing.T) {
	svc, presets, _, rr, dir := setupDeploySvc(t)
	resources := NewResourceService(rr, dir)
	resources.SetPresetRepo(presets)
	path := filepath.Join(dir, "blocked.md")
	if err := os.Mkdir(path, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(path, "content"), []byte("keep"), 0644); err != nil {
		t.Fatal(err)
	}
	r := &model.Resource{ID: "blocked", Name: "blocked", Type: "prompt", Path: path}
	if err := rr.InsertResource(r); err != nil {
		t.Fatal(err)
	}
	if err := presets.InsertPreset(&model.Preset{ID: "linked", Name: "linked"}); err != nil {
		t.Fatal(err)
	}
	if err := presets.LinkResources("linked", []string{r.ID}); err != nil {
		t.Fatal(err)
	}
	resources.SetDeployService(svc)
	if _, err := resources.DeleteResource(r.ID, true, true); err == nil {
		t.Fatal("source deletion failure reported success")
	}
	if got, err := rr.GetResourceByID(r.ID); err != nil || got == nil {
		t.Fatalf("resource record lost: %v %v", got, err)
	}
	if links, err := presets.ListPresetsByResourceID(r.ID); err != nil || len(links) != 1 {
		t.Fatalf("Preset link lost: %v %v", links, err)
	}
}

func TestDeleteResourceAllDeploymentTypes(t *testing.T) {
	for _, kind := range []string{"skill", "mdconfig", "config", "prompt", "config-yaml", "config-toml"} {
		t.Run(kind, func(t *testing.T) {
			resourceType, targetExt := kind, ".json"
			if kind == "config-yaml" {
				resourceType, targetExt = "config", ".yaml"
			} else if kind == "config-toml" {
				resourceType, targetExt = "config", ".toml"
			}
			svc, _, _, rr, dir := setupDeploySvc(t)
			resources := NewResourceService(rr, dir)
			resources.SetDeployService(svc)
			source := filepath.Join(dir, "source-"+kind)
			if kind == "skill" {
				if err := os.Mkdir(source, 0755); err != nil {
					t.Fatal(err)
				}
			} else {
				content := "resource content"
				if resourceType == "config" {
					source += ".json"
					content = `{"managed":true}`
				}
				if err := os.WriteFile(source, []byte(content), 0644); err != nil {
					t.Fatal(err)
				}
			}
			r := &model.Resource{ID: "delete-" + kind, Name: "delete-" + kind, Type: resourceType, Path: source}
			if err := rr.InsertResource(r); err != nil {
				t.Fatal(err)
			}
			target := filepath.Join(dir, "deployed")
			if resourceType == "config" {
				target += targetExt
				initial := `{"unmanaged":true}`
				if targetExt == ".yaml" {
					initial = "unmanaged: true\n"
				} else if targetExt == ".toml" {
					initial = "unmanaged = true\n"
				}
				if err := os.WriteFile(target, []byte(initial), 0644); err != nil {
					t.Fatal(err)
				}
			} else if kind == "prompt" {
				target += ".md"
				if err := os.WriteFile(target, []byte("unmanaged text\n"), 0644); err != nil {
					t.Fatal(err)
				}
			}
			dep, err := svc.Deploy(&model.DeployRequest{ResourceID: &r.ID, TargetPath: target})
			if err != nil {
				t.Fatal(err)
			}
			// 模拟历史恢复/混合部署的聚合类型与单项实际语义不一致。
			items, err := svc.deployRepo.GetDeploymentItems(dep.ID)
			if err != nil {
				t.Fatal(err)
			}
			if err := svc.deployRepo.DeleteDeployment(dep.ID); err != nil {
				t.Fatal(err)
			}
			if dep.DeployType == "merge" {
				dep.DeployType = "symlink"
			} else {
				dep.DeployType = "merge"
			}
			if _, err := svc.deployRepo.InsertDeployment(dep); err != nil {
				t.Fatal(err)
			}
			for _, item := range items {
				if err := svc.deployRepo.InsertDeploymentItem(&item); err != nil {
					t.Fatal(err)
				}
			}
			if _, err := resources.DeleteResource(r.ID, true, false); err != nil {
				t.Fatal(err)
			}
			if deps, err := rr.GetResourceDeployments(r.ID); err != nil || len(deps) != 0 {
				t.Fatalf("deployment remains: %v %v", deps, err)
			}
			if _, err := os.Stat(source); !os.IsNotExist(err) {
				t.Fatalf("source remains: %v", err)
			}
			if kind == "prompt" {
				if data, err := os.ReadFile(target); err != nil || string(data) != "unmanaged text\n" {
					t.Fatalf("other prompt content changed: %q %v", data, err)
				}
			} else if resourceType == "config" {
				data, err := os.ReadFile(target)
				if err != nil {
					t.Fatal(err)
				}
				actual, err := util.ParseConfigBytes(data, util.DetectConfigFormat(target))
				if err != nil || len(actual) != 1 || actual["unmanaged"] != true {
					t.Fatalf("other Config content changed: %s %v", data, err)
				}
			}
		})
	}
}

func TestMetaDirForFileAndDirectoryTargets(t *testing.T) {
	dir := t.TempDir()
	for _, ext := range []string{".json", ".yaml", ".toml", ".md"} {
		path := filepath.Join(dir, "target"+ext)
		for _, exists := range []bool{true, false} {
			if exists {
				if err := os.WriteFile(path, nil, 0644); err != nil {
					t.Fatal(err)
				}
			} else if err := os.Remove(path); err != nil {
				t.Fatal(err)
			}
			if got := metaDirFor(path); got != filepath.Join(dir, ".aiResource") {
				t.Fatalf("file target metadata misplaced: %s", got)
			}
		}
		if err := os.Mkdir(path, 0755); err != nil {
			t.Fatal(err)
		}
		if got := metaDirFor(path); got != filepath.Join(path, ".aiResource") {
			t.Fatalf("directory suffix treated as file: %s", got)
		}
	}
}
