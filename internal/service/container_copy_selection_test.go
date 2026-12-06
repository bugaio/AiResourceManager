package service

import (
	"fmt"
	"os"
	"testing"

	"github.com/anthropic/airesourcemanager/internal/model"
)

func TestCopyGroupSelection(t *testing.T) {
	for _, typ := range []string{"skill", "mdconfig", "config", "prompt"} {
		t.Run(typ, func(t *testing.T) {
			db, gs, _, rs := setupContainerCopy(t)
			group, err := gs.CreateGroup(&model.CreateGroupReq{Name: "来源", Type: typ})
			if err != nil {
				t.Fatal(err)
			}
			first := copyTestResource(t, db, rs, typ, "选中", nil)
			ignored := copyTestResource(t, db, rs, typ, "忽略", nil)
			copyTestResource(t, db, rs, typ, "忽略-copy", nil) // 未选资源的重名不应阻止复制。
			if err := gs.repo.AddResourcesToGroup(group.ID, []string{first.ID, ignored.ID}); err != nil {
				t.Fatal(err)
			}
			name := "  自定义  "
			copied, err := gs.CopyGroup(group.ID, model.CopyContainerReq{Name: &name, ResourceIDs: []string{first.ID}})
			if err != nil {
				t.Fatal(err)
			}
			if copied.Name != "自定义" || copied.ResourceCount != 1 {
				t.Fatalf("unexpected copy: %+v", copied)
			}
			ids, err := gs.repo.GetGroupResources(copied.ID)
			if err != nil || len(ids) != 1 {
				t.Fatalf("IDs: %v %v", ids, err)
			}
			r, _ := rs.repo.GetResourceByID(ids[0])
			if r.Name != first.Name+"-copy" {
				t.Fatalf("wrong copied resource: %+v", r)
			}
			empty, err := gs.CopyGroup(group.ID, model.CopyContainerReq{ResourceIDs: []string{}})
			if err != nil || empty.ResourceCount != 0 {
				t.Fatalf("empty: %+v %v", empty, err)
			}
		})
	}
}

func TestCopyPresetSelection(t *testing.T) {
	db, _, ps, rs := setupContainerCopy(t)
	source, err := ps.CreatePreset(&model.CreatePresetReq{Name: "来源"})
	if err != nil {
		t.Fatal(err)
	}
	global := copyTestResource(t, db, rs, "prompt", "全局", nil)
	private := copyTestResource(t, db, rs, "mdconfig", "私有", &source.ID)
	ignored := copyTestResource(t, db, rs, "config", "忽略", &source.ID)
	if err := os.Remove(ignored.Path); err != nil {
		t.Fatal(err)
	}
	if err := ps.repo.LinkResources(source.ID, []string{global.ID}); err != nil {
		t.Fatal(err)
	}
	name := "复制选择"
	copied, err := ps.CopyPreset(source.ID, model.CopyContainerReq{Name: &name, ResourceIDs: []string{private.ID, global.ID}})
	if err != nil {
		t.Fatal(err)
	}
	if copied.ResourceCount != 2 || copied.PrivateCount != 1 || copied.LinkedCount != 1 {
		t.Fatalf("counts: %+v", copied)
	}
	ids, err := ps.repo.ListPresetResources(copied.ID)
	if err != nil || len(ids) != 1 || ids[0] != global.ID {
		t.Fatalf("linked: %v %v", ids, err)
	}
	privateIDs, _ := ps.repo.ListPrivateResourceIDs(copied.ID)
	r, _ := rs.repo.GetResourceByID(privateIDs[0])
	if r.ID == private.ID || r.Name != private.Name || r.OwnerPresetID == nil || *r.OwnerPresetID != copied.ID {
		t.Fatalf("private: %+v", r)
	}
	empty, err := ps.CopyPreset(source.ID, model.CopyContainerReq{ResourceIDs: []string{}})
	if err != nil || empty.ResourceCount != 0 {
		t.Fatalf("empty: %+v %v", empty, err)
	}
}

func TestCopySelectionInvalidInputHasNoWrites(t *testing.T) {
	for _, preset := range []bool{false, true} {
		t.Run(fmt.Sprint(preset), func(t *testing.T) {
			db, gs, ps, rs := setupContainerCopy(t)
			group, _ := gs.CreateGroup(&model.CreateGroupReq{Name: "来源", Type: "prompt"})
			p, _ := ps.CreatePreset(&model.CreatePresetReq{Name: "来源"})
			selected := copyTestResource(t, db, rs, "prompt", "合法", nil)
			external := copyTestResource(t, db, rs, "prompt", "外部", nil)
			if err := gs.repo.AddResourcesToGroup(group.ID, []string{selected.ID}); err != nil {
				t.Fatal(err)
			}
			if err := ps.repo.LinkResources(p.ID, []string{selected.ID}); err != nil {
				t.Fatal(err)
			}
			blank := "  "
			for _, req := range []model.CopyContainerReq{
				{Name: &blank}, {ResourceIDs: []string{selected.ID, external.ID}},
				{ResourceIDs: []string{selected.ID, selected.ID}}, {ResourceIDs: []string{selected.ID, "missing"}},
			} {
				var err error
				if preset {
					_, err = ps.CopyPreset(p.ID, req)
				} else {
					_, err = gs.CopyGroup(group.ID, req)
				}
				if err == nil {
					t.Fatalf("accepted invalid request: %+v", req)
				}
				var count int
				if err := db.Conn.QueryRow(`SELECT COUNT(*) FROM resource`).Scan(&count); err != nil || count != 2 {
					t.Fatalf("resource writes: %d %v", count, err)
				}
				if err := db.Conn.QueryRow(`SELECT COUNT(*) FROM "group"`).Scan(&count); err != nil || count != 1 {
					t.Fatalf("group writes: %d %v", count, err)
				}
				if err := db.Conn.QueryRow(`SELECT COUNT(*) FROM preset`).Scan(&count); err != nil || count != 1 {
					t.Fatalf("preset writes: %d %v", count, err)
				}
			}
		})
	}
}
