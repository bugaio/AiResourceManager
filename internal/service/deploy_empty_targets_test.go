package service

import (
	"testing"

	"github.com/anthropic/airesourcemanager/internal/model"
)

func TestGetTargetsShowsEmptyTrackingInSourceTypeOnly(t *testing.T) {
	svc, presets, _, rr, dir := setupDeploySvc(t)
	types := []string{"skill", "mdconfig", "config", "prompt"}
	for _, kind := range types {
		groupID := "group-" + kind
		if err := svc.groupRepo.InsertGroup(&model.Group{ID: groupID, Name: groupID, Type: kind}); err != nil {
			t.Fatal(err)
		}
		if _, err := svc.deployRepo.InsertDeployment(&model.Deployment{
			ID: kind, GroupID: &groupID, TargetPath: dir, Track: 1,
		}); err != nil {
			t.Fatal(err)
		}
	}
	// Nonempty deployments filtered to zero items are not empty subscriptions.
	groupID := "group-skill"
	r := &model.Resource{ID: "skill-resource", Name: "skill-resource", Type: "skill", Path: dir}
	if err := rr.InsertResource(r); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.deployRepo.InsertDeployment(&model.Deployment{ID: "nonempty-skill", GroupID: &groupID, TargetPath: dir, Track: 1}); err != nil {
		t.Fatal(err)
	}
	if err := svc.deployRepo.InsertDeploymentItem(&model.DeploymentItem{ID: "item", ResourceID: r.ID, DeploymentID: "nonempty-skill", LinkPath: dir}); err != nil {
		t.Fatal(err)
	}
	// Preset deployments keep their existing independent management surface.
	presetID := "preset"
	if err := presets.InsertPreset(&model.Preset{ID: presetID, Name: presetID}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.deployRepo.InsertDeployment(&model.Deployment{ID: "preset", PresetID: &presetID, TargetPath: dir, Track: 1}); err != nil {
		t.Fatal(err)
	}
	for _, kind := range append(types, "") {
		targets, err := svc.GetTargets(kind)
		if err != nil || len(targets) != 1 {
			t.Fatalf("%s targets: %v %v", kind, targets, err)
		}
		ids := map[string]bool{}
		for _, dep := range targets[0].Deployments {
			ids[dep.ID] = true
		}
		if kind == "" {
			if len(ids) != 5 || ids["preset"] {
				t.Fatalf("all targets lost subscriptions or leaked Preset: %v", ids)
			}
		} else {
			want := 1
			if kind == "skill" {
				want = 2
			}
			if !ids[kind] || len(ids) != want || ids["preset"] {
				t.Fatalf("%s targets leaked other resource types: %v", kind, ids)
			}
		}
	}
	for _, kind := range types {
		if err := svc.Undeploy(kind); err != nil {
			t.Fatal(err)
		}
	}
	targets, err := svc.GetTargets("config")
	if err != nil || len(targets) != 0 {
		t.Fatalf("explicitly undeployed empty subscriptions remain visible: %v %v", targets, err)
	}
}
