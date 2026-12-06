package service

import (
	"path/filepath"
	"testing"

	"github.com/anthropic/airesourcemanager/internal/model"
	"github.com/anthropic/airesourcemanager/internal/repo"
)

func TestFolderBackupRoundTrip(t *testing.T) {
	res, groups, presets, base := setupDataTest(t)
	folders := repo.NewGroupFolderRepo(groups)
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	gf, err := folders.Save("", "分类", "skill")
	must(err)
	pf, err := folders.Save("", "分类", "preset")
	must(err)
	must(groups.InsertGroup(&model.Group{ID: "g", Name: "group", Type: "skill", FolderID: gf.ID}))
	must(presets.InsertPreset(&model.Preset{ID: "p", Name: "preset", FolderID: pf.ID}))
	archive := filepath.Join(t.TempDir(), "backup")
	_, err = NewDataService(res, groups, presets, base).Export(archive, false)
	must(err)
	dr, dg, dp, dest := setupDataTest(t)
	svc := NewDataService(dr, dg, dp, dest)
	for _, strategy := range []string{"keep_both", "skip", "overwrite", "keep_both"} {
		_, err = svc.Import(archive, strategy)
		must(err)
		gs, _, err := dg.ListGroups("skill", 1, 100)
		must(err)
		ps, err := dp.ListPresets()
		must(err)
		fs, err := repo.NewGroupFolderRepo(dg).List("")
		must(err)
		if len(fs) != 2 {
			t.Fatalf("重复导入应复用文件夹，实际 %d", len(fs))
		}
		for _, g := range gs {
			if g.FolderID == "" || g.FolderID == gf.ID {
				t.Fatal("分组未重映射文件夹")
			}
			if g.FolderID != gs[0].FolderID {
				t.Fatal("keep_both复制丢失文件夹")
			}
		}
		for _, p := range ps {
			if p.FolderID == "" || p.FolderID == pf.ID {
				t.Fatal("preset未重映射文件夹")
			}
		}
	}
	legacy := filepath.Join(t.TempDir(), "legacy")
	must(writeJSON(filepath.Join(legacy, "data.json"), bundle{Groups: []bundleGroup{{ID: "legacy", Name: "legacy", Type: "skill"}}}))
	_, err = svc.Import(legacy, "keep_both")
	must(err)
	g, err := dg.GetGroupByID("legacy")
	must(err)
	if g.FolderID != "" {
		t.Fatal("旧备份应回根目录")
	}
	broken := filepath.Join(t.TempDir(), "broken")
	must(writeJSON(filepath.Join(broken, "data.json"), bundle{Groups: []bundleGroup{{ID: "broken", Name: "broken", Type: "skill", FolderID: "missing"}}}))
	if _, err := svc.Import(broken, "keep_both"); err == nil {
		t.Fatal("不能导入悬挂的文件夹引用")
	}
	g, err = dg.GetGroupByID("broken")
	must(err)
	if g != nil {
		t.Fatal("无效备份不应导入分组")
	}
}
