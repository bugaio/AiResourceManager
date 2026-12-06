package service

import (
	"github.com/anthropic/airesourcemanager/internal/model"
	"github.com/anthropic/airesourcemanager/internal/util"
	"testing"
)

func TestCopySubsetTransactionRechecksSelectedMembership(t *testing.T) {
	for _, preset := range []bool{false, true} {
		for _, change := range []string{"unselected-add", "selected-remove", "selected-rename"} {
			t.Run(change+map[bool]string{false: "-group", true: "-preset"}[preset], func(t *testing.T) {
				db, gs, ps, rs := setupContainerCopy(t)
				group, _ := gs.CreateGroup(&model.CreateGroupReq{Name: "来源", Type: "prompt"})
				p, _ := ps.CreatePreset(&model.CreatePresetReq{Name: "来源"})
				resource := copyTestResource(t, db, rs, "prompt", "选中", nil)
				extra := copyTestResource(t, db, rs, "prompt", "未选", nil)
				if err := gs.repo.AddResourcesToGroup(group.ID, []string{resource.ID}); err != nil {
					t.Fatal(err)
				}
				if err := ps.repo.LinkResources(p.ID, []string{resource.ID}); err != nil {
					t.Fatal(err)
				}
				table, column, sourceID := "group_resource", "group_id", group.ID
				if preset {
					table, column, sourceID = "preset_resource", "preset_id", p.ID
				}
				var err error
				switch change {
				case "unselected-add":
					_, err = db.Conn.Exec("INSERT INTO "+table+" ("+column+", resource_id, created_at) VALUES (?, ?, ?)", sourceID, extra.ID, timeNow())
				case "selected-remove":
					_, err = db.Conn.Exec("DELETE FROM "+table+" WHERE "+column+" = ? AND resource_id = ?", sourceID, resource.ID)
				case "selected-rename":
					_, err = db.Conn.Exec("UPDATE resource SET name = ? WHERE id = ?", "已更名", resource.ID)
				}
				if err != nil {
					t.Fatal(err)
				}
				insert := func(subset bool) error {
					if preset {
						target := *p
						target.ID, target.Name = util.NewUUID(), "副本"
						return ps.repo.InsertPresetCopy(p, &target, nil, nil, []*model.Resource{resource}, subset)
					}
					target := *group
					target.ID, target.Name = util.NewUUID(), "副本"
					copy := *resource
					copy.ID, copy.Name = util.NewUUID(), "选中-copy"
					return gs.repo.InsertGroupCopy(group, &target, []*model.Resource{resource}, []*model.Resource{&copy}, subset)
				}
				if change == "unselected-add" {
					if err := insert(false); err == nil {
						t.Fatal("旧全量调用必须拒绝来源集合改变")
					}
					if err := insert(true); err != nil {
						t.Fatalf("未选资源变化不能阻止子集复制: %v", err)
					}
				} else if err := insert(true); err == nil {
					t.Fatal("子集复制必须拒绝选中资源变化")
				}
			})
		}
	}
}
