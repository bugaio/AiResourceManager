package service

import (
	"os"
	"testing"

	"github.com/anthropic/airesourcemanager/internal/model"
	"github.com/anthropic/airesourcemanager/internal/repo"
)

func TestDeleteFolderUsesExistingGroupSemantics(t *testing.T) {
	for _, kind := range []string{"skill", "mdconfig", "config", "prompt", "preset"} {
		t.Run(kind, func(t *testing.T) {
			db, gs, ps, rs := setupContainerCopy(t)
			folders := repo.NewGroupFolderRepo(gs.repo)
			must := func(err error) {
				t.Helper()
				if err != nil {
					t.Fatal(err)
				}
			}
			folder, err := folders.Save("", "folder", kind)
			must(err)
			var id string
			global := copyTestResource(t, db, rs, "prompt", "global", nil)
			var private *model.Resource
			if kind == "preset" {
				p, err := ps.CreatePreset(&model.CreatePresetReq{Name: "preset"})
				must(err)
				id = p.ID
				must(ps.repo.LinkResources(id, []string{global.ID}))
				private = copyTestResource(t, db, rs, "prompt", "private", &id)
			} else {
				g, err := gs.CreateGroup(&model.CreateGroupReq{Name: "group", Type: kind})
				must(err)
				id = g.ID
				must(gs.repo.AddResourcesToGroup(id, []string{global.ID}))
			}
			must(folders.Move(kind, id, folder.ID))
			deployment := &model.Deployment{ID: "tracking", TargetPath: t.TempDir(), Track: 1}
			if kind == "preset" {
				deployment.PresetID = &id
			} else {
				deployment.GroupID = &id
			}
			_, err = ps.deploySvc.deployRepo.InsertDeployment(deployment)
			must(err)
			svc := NewGroupFolderService(folders, gs, ps)
			for _, ids := range [][]string{nil, {"wrong"}, {id, id}} {
				if err := svc.Delete(folder.ID, ids); err == nil {
					t.Fatal("未确认/陈旧/重复快照必须拒绝")
				}
				contents, err := folders.Contents(folder.ID)
				must(err)
				if len(contents.Groups) != 1 {
					t.Fatal("拒绝应零删除")
				}
			}
			must(svc.Delete(folder.ID, []string{id}))
			if _, err := folders.Contents(folder.ID); err == nil {
				t.Fatal("文件夹未删除")
			}
			dep, err := ps.deploySvc.deployRepo.GetDeploymentByID("tracking")
			must(err)
			if dep != nil {
				t.Fatal("未复用撤部署语义")
			}
			resource, err := ps.resourceRepo.GetResourceByID(global.ID)
			must(err)
			if resource == nil {
				t.Fatal("全局资源必须保留")
			}
			if private != nil {
				r, err := ps.resourceRepo.GetResourceByID(private.ID)
				must(err)
				if r != nil {
					t.Fatal("私有资源未删除")
				}
				if _, err := os.Stat(private.Path); !os.IsNotExist(err) {
					t.Fatal("私有文件未删除")
				}
			}
		})
	}
}

func TestDeleteFolderStopsOnCleanupFailureAndCanRetry(t *testing.T) {
	for _, kind := range []string{"skill", "preset"} {
		t.Run(kind, func(t *testing.T) {
			db, gs, ps, _ := setupContainerCopy(t)
			folders := repo.NewGroupFolderRepo(gs.repo)
			must := func(err error) {
				t.Helper()
				if err != nil {
					t.Fatal(err)
				}
			}
			f, err := folders.Save("", "failure", kind)
			must(err)
			if kind == "preset" {
				must(ps.repo.InsertPreset(&model.Preset{ID: "a", Name: "a"}))
				must(ps.repo.InsertPreset(&model.Preset{ID: "b", Name: "b"}))
			} else {
				must(gs.repo.InsertGroup(&model.Group{ID: "a", Name: "a", Type: kind}))
				must(gs.repo.InsertGroup(&model.Group{ID: "b", Name: "b", Type: kind}))
			}
			must(folders.Move(kind, "a", f.ID))
			must(folders.Move(kind, "b", f.ID))
			dep := &model.Deployment{ID: "blocked", TargetPath: t.TempDir(), Track: 1}
			id := "a"
			if kind == "preset" {
				dep.PresetID = &id
			} else {
				dep.GroupID = &id
			}
			_, err = ps.deploySvc.deployRepo.InsertDeployment(dep)
			must(err)
			_, err = db.Conn.Exec(`CREATE TRIGGER fail_deployment BEFORE DELETE ON deployment BEGIN SELECT RAISE(ABORT, 'cleanup failed'); END`)
			must(err)
			svc := NewGroupFolderService(folders, gs, ps)
			if err := svc.Delete(f.ID, []string{"a", "b"}); err == nil {
				t.Fatal("不能吞清理失败")
			}
			contents, err := folders.Contents(f.ID)
			must(err)
			if len(contents.Groups) != 2 {
				t.Fatal("失败必须保留目录与未删组")
			}
			_, err = db.Conn.Exec(`DROP TRIGGER fail_deployment`)
			must(err)
			must(svc.Delete(f.ID, []string{"a", "b"}))
		})
	}
}
