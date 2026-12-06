package service

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/anthropic/airesourcemanager/internal/model"
	"github.com/anthropic/airesourcemanager/internal/repo"
	"github.com/anthropic/airesourcemanager/internal/util"
)

func TestDeployPresetPartialScopeAndValidation(t *testing.T) {
	svc, presetRepo, pathGroupRepo, resourceRepo, dir := setupDeploySvc(t)
	presetID := util.NewUUID()
	if err := presetRepo.InsertPreset(&model.Preset{ID: presetID, Name: "partial"}); err != nil {
		t.Fatal(err)
	}
	first := createConfigResource(t, resourceRepo, dir, presetID, "first", `{"first":1}`)
	second := createConfigResource(t, resourceRepo, dir, presetID, "second", `{"second":1}`)
	target := filepath.Join(dir, "target.json")
	if err := os.WriteFile(target, []byte(`{}`), 0644); err != nil {
		t.Fatal(err)
	}
	groupID := util.NewUUID()
	if err := pathGroupRepo.InsertPathGroup(&model.PathGroup{ID: groupID, Name: "partial-target", ConfigPaths: []string{target}}); err != nil {
		t.Fatal(err)
	}
	deployments, err := svc.DeployPreset(&model.DeployPresetReq{PathGroupID: &groupID, ResourceIDs: []string{first.ID}}, presetID)
	if err != nil {
		t.Fatal(err)
	}
	if len(deployments) != 1 {
		t.Fatalf("got %d deployments", len(deployments))
	}
	scope, err := svc.deployRepo.GetPresetDeploymentScope(deployments[0].ID)
	if err != nil || len(scope) != 1 || scope[0] != first.ID {
		t.Fatalf("scope = %v, err=%v", scope, err)
	}
	content, err := os.ReadFile(target)
	if err != nil {
		t.Fatal(err)
	}
	if contains(string(content), "second") {
		t.Fatalf("unselected resource deployed: %s", content)
	}
	status, err := svc.GetPresetGroupStatus(presetID, groupID)
	if err != nil {
		t.Fatal(err)
	}
	if status.Pending != 0 {
		t.Fatalf("unselected resource counted pending: %d", status.Pending)
	}
	if len(status.Targets) != 1 || len(status.Targets[0].Resources) != 1 || status.Targets[0].Resources[0].ResourceID != first.ID {
		t.Fatalf("unexpected scoped status: %+v", status.Targets)
	}
	fullDeployments, err := svc.DeployPreset(&model.DeployPresetReq{PathGroupID: &groupID, ResourceIDs: []string{first.ID, second.ID}}, presetID)
	if err != nil {
		t.Fatal(err)
	}
	if scope, err := svc.deployRepo.GetPresetDeploymentScope(fullDeployments[0].ID); err != nil || scope != nil {
		t.Fatalf("full selection scope = %v, err=%v", scope, err)
	}
	if _, err := svc.DeployPreset(&model.DeployPresetReq{PathGroupID: &groupID, ResourceIDs: []string{}}, presetID); err == nil {
		t.Fatal("empty explicit selection accepted")
	}
	if _, err := svc.DeployPreset(&model.DeployPresetReq{PathGroupID: &groupID, ResourceIDs: []string{util.NewUUID()}}, presetID); err == nil {
		t.Fatal("foreign resource accepted")
	}
	if _, err := svc.DeployPreset(&model.DeployPresetReq{PathGroupID: &groupID, ResourceIDs: []string{first.ID, first.ID}}, presetID); err == nil {
		t.Fatal("duplicate resource accepted")
	}
}

func TestPresetDeploymentScopeCascadesOnDelete(t *testing.T) {
	svc, _, _, _, _ := setupDeploySvc(t)
	presetID := util.NewUUID()
	dep := &model.Deployment{ID: util.NewUUID(), TargetPath: "/tmp/scope-test", DeployType: "symlink", PresetID: &presetID}
	if _, err := svc.deployRepo.InsertDeployment(dep); err != nil {
		t.Fatal(err)
	}
	if err := svc.deployRepo.SetPresetDeploymentScope(dep.ID, []string{"resource"}); err != nil {
		t.Fatal(err)
	}
	if err := svc.deployRepo.DeleteDeployment(dep.ID); err != nil {
		t.Fatal(err)
	}
	if scope, err := svc.deployRepo.GetPresetDeploymentScope(dep.ID); err != nil || scope != nil {
		t.Fatalf("scope after cascade = %v, err=%v", scope, err)
	}
}

func TestDeployPresetScopeWriteFailureRollsBackDeployment(t *testing.T) {
	svc, presetRepo, pathGroupRepo, resourceRepo, dir := setupDeploySvc(t)
	presetID := util.NewUUID()
	if err := presetRepo.InsertPreset(&model.Preset{ID: presetID, Name: "scope-failure"}); err != nil {
		t.Fatal(err)
	}
	resource := createConfigResource(t, resourceRepo, dir, presetID, "config", `{"key":1}`)
	_ = createConfigResource(t, resourceRepo, dir, presetID, "unselected", `{"other":1}`)
	target := filepath.Join(dir, "failure.json")
	if err := os.WriteFile(target, []byte(`{}`), 0644); err != nil {
		t.Fatal(err)
	}
	groupID := util.NewUUID()
	if err := pathGroupRepo.InsertPathGroup(&model.PathGroup{ID: groupID, Name: "scope-failure-target", ConfigPaths: []string{target}}); err != nil {
		t.Fatal(err)
	}
	db, err := repo.NewDB(filepath.Join(dir, "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Conn.Exec(`DROP TABLE preset_deployment_scope`); err != nil {
		t.Fatal(err)
	}
	_ = db.Close()
	if _, err := svc.DeployPreset(&model.DeployPresetReq{PathGroupID: &groupID, ResourceIDs: []string{resource.ID}}, presetID); err == nil {
		t.Fatal("scope write failure ignored")
	}
	deployments, err := svc.deployRepo.ListDeploymentsByPreset(presetID)
	if err != nil {
		t.Fatal(err)
	}
	if len(deployments) != 0 {
		t.Fatalf("deployment without a scope remained: %+v", deployments)
	}
}

func TestForceCleanupScopeUpdateFailureIsAtomic(t *testing.T) {
	svc, presetRepo, pathGroupRepo, resourceRepo, dir := setupDeploySvc(t)
	presetID := util.NewUUID()
	if err := presetRepo.InsertPreset(&model.Preset{ID: presetID, Name: "force-atomic"}); err != nil {
		t.Fatal(err)
	}
	first := createConfigResource(t, resourceRepo, dir, presetID, "first", `{"first":1}`)
	second := createConfigResource(t, resourceRepo, dir, presetID, "second", `{"second":1}`)
	_ = createConfigResource(t, resourceRepo, dir, presetID, "unselected", `{"third":1}`)
	target := filepath.Join(dir, "atomic.json")
	if err := os.WriteFile(target, []byte(`{}`), 0644); err != nil {
		t.Fatal(err)
	}
	groupID := util.NewUUID()
	if err := pathGroupRepo.InsertPathGroup(&model.PathGroup{ID: groupID, Name: "atomic-target", ConfigPaths: []string{target}}); err != nil {
		t.Fatal(err)
	}
	deps, err := svc.DeployPreset(&model.DeployPresetReq{PathGroupID: &groupID, Track: true, ResourceIDs: []string{first.ID, second.ID}}, presetID)
	if err != nil {
		t.Fatal(err)
	}
	if len(deps) != 1 {
		t.Fatalf("got %d initial deployments", len(deps))
	}
	db, err := repo.NewDB(filepath.Join(dir, "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Conn.Exec(`CREATE TRIGGER reject_scope_update BEFORE UPDATE ON preset_deployment_scope BEGIN SELECT RAISE(FAIL, 'reject scope update'); END`); err != nil {
		t.Fatal(err)
	}
	_ = db.Close()
	if _, err := svc.DeployPreset(&model.DeployPresetReq{PathGroupID: &groupID, ResourceIDs: []string{first.ID}}, presetID); err == nil {
		t.Fatal("Force cleanup scope update failure ignored")
	}
	items, err := svc.deployRepo.GetDeploymentItems(deps[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 2 {
		t.Fatalf("old items partially removed: %+v", items)
	}
	scope, err := svc.deployRepo.GetPresetDeploymentScope(deps[0].ID)
	if err != nil || len(scope) != 2 {
		t.Fatalf("old scope changed: %v, err=%v", scope, err)
	}
	svc.SyncPresetDeployments(presetID)
	items, err = svc.deployRepo.GetDeploymentItems(deps[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 2 {
		t.Fatalf("tracking changed old deployment after rollback: %+v", items)
	}
}
