package service

import (
	"path/filepath"
	"testing"

	"github.com/anthropic/airesourcemanager/internal/model"
	"github.com/anthropic/airesourcemanager/internal/repo"
)

func TestSidebarOrderBackupRoundTripAndStrategies(t *testing.T) {
	res, gr, pr, base := setupDataTest(t)
	folders := repo.NewGroupFolderRepo(gr)
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	for _, kind := range []string{"skill", "mdconfig", "config", "prompt", "preset"} {
		f, err := folders.Save("", "folder", kind)
		must(err)
		for _, id := range []string{"root", "a", "b"} {
			parent := ""
			if id != "root" {
				parent = f.ID
			}
			if kind == "preset" {
				must(pr.InsertPreset(&model.Preset{ID: kind + id, Name: kind + id, FolderID: parent}))
			} else {
				must(gr.InsertGroup(&model.Group{ID: kind + id, Name: kind + id, Type: kind, FolderID: parent}))
			}
		}
		must(folders.Reorder(kind, "", []model.FolderOrderItem{{Kind: "item", ID: kind + "root"}, {Kind: "folder", ID: f.ID}}))
		must(folders.Reorder(kind, f.ID, []model.FolderOrderItem{{Kind: "item", ID: kind + "b"}, {Kind: "item", ID: kind + "a"}}))
	}
	archive := filepath.Join(t.TempDir(), "backup")
	_, err := NewDataService(res, gr, pr, base).Export(archive, false)
	must(err)
	dr, dg, dp, dest := setupDataTest(t)
	svc := NewDataService(dr, dg, dp, dest)
	_, err = svc.Import(archive, "keep_both")
	must(err)
	df := repo.NewGroupFolderRepo(dg)
	check := func() {
		t.Helper()
		fs, err := df.List("")
		must(err)
		for _, f := range fs {
			if f.SortOrder != 1 {
				t.Fatalf("根混排folder rank丢失: %+v", f)
			}
		}
		gs, _, err := dg.ListGroups("", 1, 100)
		must(err)
		for _, g := range gs {
			want := 0
			if g.Name == g.Type+"a" {
				want = 1
			}
			if g.SortOrder != want {
				t.Fatalf("组排序丢失: %+v", g)
			}
		}
		ps, err := dp.ListPresets()
		must(err)
		for _, p := range ps {
			want := 0
			if p.Name == "preseta" {
				want = 1
			}
			if p.SortOrder != want {
				t.Fatalf("Preset排序丢失: %+v", p)
			}
		}
	}
	check()
	fs, err := df.List("")
	must(err)
	for _, f := range fs {
		must(df.Reorder(f.Type, "", []model.FolderOrderItem{{Kind: "folder", ID: f.ID}, {Kind: "item", ID: f.Type + "root"}}))
	}
	_, err = svc.Import(archive, "skip")
	must(err)
	fs, err = df.List("")
	must(err)
	for _, f := range fs {
		if f.SortOrder != 0 {
			t.Fatal("skip覆盖了已有排序")
		}
	}
	_, err = svc.Import(archive, "overwrite")
	must(err)
	check()
	_, err = svc.Import(archive, "keep_both")
	must(err)
	gs, _, err := dg.ListGroups("", 1, 100)
	must(err)
	for _, g := range gs {
		if g.ID != g.Type+"root" && g.ID != g.Type+"a" && g.ID != g.Type+"b" && g.SortOrder < 2 {
			t.Fatal("keep_both副本未追加同级末尾")
		}
	}
	ps, err := dp.ListPresets()
	must(err)
	for _, p := range ps {
		if p.ID != "presetroot" && p.ID != "preseta" && p.ID != "presetb" && p.SortOrder < 2 {
			t.Fatal("keep_both Preset未追加")
		}
	}
}
