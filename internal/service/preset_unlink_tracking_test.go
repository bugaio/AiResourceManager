package service

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/anthropic/airesourcemanager/internal/model"
)

func TestPresetUnlinkTrackingCleanupBeforeUnlink(t *testing.T) {
	for _, fault := range []string{"none", "metadata", "target"} {
		t.Run(fault, func(t *testing.T) {
			deploy, presets, _, rr, dir := setupDeploySvc(t)
			rs := NewResourceService(rr, dir)
			svc := NewPresetService(presets, rr, rs, deploy, nil, nil)
			for _, id := range []string{"p", "other"} {
				if err := presets.InsertPreset(&model.Preset{ID: id, Name: id}); err != nil {
					t.Fatal(err)
				}
			}
			drop := createConfigResource(t, rr, dir, "", "drop", `{"drop":1}`)
			keep := createConfigResource(t, rr, dir, "", "keep", `{"keep":2}`)
			for _, id := range []string{"p", "other"} {
				if err := presets.LinkResources(id, []string{drop.ID, keep.ID}); err != nil {
					t.Fatal(err)
				}
			}
			targets := []string{filepath.Join(dir, "tracked", "config.json"), filepath.Join(dir, "static", "config.json")}
			var deps []model.Deployment
			for i, target := range targets {
				if err := os.MkdirAll(filepath.Dir(target), 0755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(target, []byte(`{"external":true}`), 0644); err != nil {
					t.Fatal(err)
				}
				got, err := deploy.DeployPreset(&model.DeployPresetReq{ManualPaths: &model.PathSpec{ConfigPath: target}, Track: i == 0}, "p")
				if err != nil {
					t.Fatal(err)
				}
				deps = append(deps, got...)
			}
			if fault != "none" {
				broken := targets[0]
				if fault == "metadata" {
					broken = filepath.Join(metaDirFor(broken), "_meta.json")
				}
				original, err := os.ReadFile(broken)
				if err != nil {
					t.Fatal(err)
				}
				if err := os.Remove(broken); err != nil {
					t.Fatal(err)
				}
				if err := os.Mkdir(broken, 0755); err != nil {
					t.Fatal(err)
				}
				if err := svc.UnlinkResources("p", []string{drop.ID}); err == nil {
					t.Fatal("cleanup failure reported success")
				}
				linked, err := presets.ListPresetResources("p")
				if err != nil || len(linked) != 2 {
					t.Fatalf("failure lost retry association: %v %v", linked, err)
				}
				if err := os.Remove(broken); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(broken, original, 0644); err != nil {
					t.Fatal(err)
				}
			}
			if err := svc.UnlinkResources("p", []string{drop.ID, drop.ID}); err != nil {
				t.Fatal(err)
			}
			for i, target := range targets {
				data, err := os.ReadFile(target)
				var content map[string]interface{}
				if err != nil || json.Unmarshal(data, &content) != nil || content["external"] != true || content["keep"] != float64(2) {
					t.Fatalf("other contribution lost: %s %v", data, err)
				}
				_, hasDrop := content["drop"]
				if hasDrop != (i == 1) {
					t.Fatalf("tracked/static semantics wrong: %s", data)
				}
			}
			if links, err := presets.ListPresetResources("other"); err != nil || len(links) != 2 {
				t.Fatalf("other Preset modified: %v %v", links, err)
			}
			if _, err := os.Stat(drop.Path); err != nil {
				t.Fatal("global source removed", err)
			}
			if err := svc.UnlinkResources("p", []string{keep.ID}); err != nil {
				t.Fatal(err)
			}
			if remaining, err := deploy.deployRepo.GetDeploymentItems(deps[0].ID); err != nil || len(remaining) != 0 {
				t.Fatalf("tracked items remain: %v %v", remaining, err)
			}
			if dep, err := deploy.deployRepo.GetDeploymentByID(deps[0].ID); err != nil || dep == nil || dep.Track != 1 {
				t.Fatalf("empty tracking subscription lost: %v %v", dep, err)
			}
			if err := svc.LinkResources("p", []string{drop.ID}); err != nil {
				t.Fatal(err)
			}
			if items, err := deploy.deployRepo.GetDeploymentItems(deps[0].ID); err != nil || len(items) != 1 || items[0].ResourceID != drop.ID {
				t.Fatalf("tracking did not resume: %v %v", items, err)
			}
		})
	}
}
