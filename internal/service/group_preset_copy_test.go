package service

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/anthropic/airesourcemanager/internal/model"
	"github.com/anthropic/airesourcemanager/internal/repo"
	"go.uber.org/zap"
)

func setupContainerCopy(t *testing.T) (*repo.DB, *GroupService, *PresetService, *ResourceService) {
	t.Helper()
	base := t.TempDir()
	db, err := repo.NewDB(filepath.Join(base, "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	db.Conn.SetMaxOpenConns(1)
	t.Cleanup(func() { db.Close() })
	if err := repo.RunMigrations(db); err != nil {
		t.Fatal(err)
	}
	rr, gr, pr := repo.NewResourceRepo(db), repo.NewGroupRepo(db), repo.NewPresetRepo(db)
	rs := NewResourceService(rr, base)
	rs.SetPresetRepo(pr)
	ds := NewDeployService(repo.NewDeployRepo(db), rr, repo.NewAliasRepo(db), gr, base)
	ds.SetPresetRepo(pr)
	gs := NewGroupService(gr, nil, zap.NewNop())
	gs.SetResourceService(rs)
	gs.SetDeployService(ds)
	return db, gs, NewPresetService(pr, rr, rs, ds, nil, zap.NewNop()), rs
}

func copyTestResource(t *testing.T, db *repo.DB, rs *ResourceService, typ, name string, owner *string) *model.Resource {
	t.Helper()
	req := &model.CreateResourceReq{Type: typ, Name: name, Description: "中文说明"}
	var r *model.Resource
	var err error
	if owner == nil {
		r, err = rs.CreateResource(req)
	} else {
		r, err = rs.CreatePrivateResource(*owner, req)
	}
	if err != nil {
		t.Fatal(err)
	}
	path := r.Path
	body := []byte("中文\n\x00\xff")
	if typ == "config" {
		path = strings.TrimSuffix(path, filepath.Ext(path)) + ".yaml"
		if err := os.Rename(r.Path, path); err != nil {
			t.Fatal(err)
		}
		r.Path = path
		body = []byte("# keep format\nhello: 世界\n")
		if _, err := db.Conn.Exec(`UPDATE resource SET path = ? WHERE id = ?`, path, r.ID); err != nil {
			t.Fatal(err)
		}
	}
	if typ == "skill" {
		path = filepath.Join(path, "SKILL.md")
		for rel, content := range map[string][]byte{"nested/run.sh": []byte("#!/bin/sh\nexit 0\n"), ".hidden/asset.bin": {0, 255, 127}} {
			dst := filepath.Join(r.Path, rel)
			if err := os.MkdirAll(filepath.Dir(dst), 0755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(dst, content, 0755); err != nil {
				t.Fatal(err)
			}
		}
		if err := os.Symlink(t.TempDir(), filepath.Join(r.Path, "outside")); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(path, body, 0640); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Conn.Exec(`UPDATE resource SET metadata = ? WHERE id = ?`, `{"business":{"nested":[1,true,"中文"]},"preset_copy_source":{"resource_id":"old","preset_id":"old"}}`, r.ID); err != nil {
		t.Fatal(err)
	}
	r, err = rs.repo.GetResourceByID(r.ID)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func assertIndependentCopy(t *testing.T, source, target *model.Resource) {
	t.Helper()
	if source.ID == target.ID || source.Path == target.Path || source.Description != target.Description || source.Type != target.Type || len(target.PresetLinks) != 0 {
		t.Fatalf("副本身份或业务字段错误: %+v", target)
	}
	paths := []string{""}
	if source.Type == "skill" {
		paths = []string{"SKILL.md", "meta.json", "nested/run.sh", ".hidden/asset.bin"}
	}
	for _, rel := range paths {
		a, b := source.Path, target.Path
		if rel != "" {
			a, b = filepath.Join(a, rel), filepath.Join(b, rel)
		}
		want, err := os.ReadFile(a)
		if err != nil {
			t.Fatal(err)
		}
		got, err := os.ReadFile(b)
		if err != nil || !bytes.Equal(want, got) {
			t.Fatalf("内容不一致 %s: %v", rel, err)
		}
		ai, _ := os.Stat(a)
		bi, _ := os.Stat(b)
		if ai.Mode().Perm() != bi.Mode().Perm() {
			t.Fatalf("权限丢失 %s", rel)
		}
		if err := os.WriteFile(b, []byte("目标变更"), 0644); err != nil {
			t.Fatal(err)
		}
		got, err = os.ReadFile(a)
		if err != nil || !bytes.Equal(want, got) {
			t.Fatal("修改目标影响来源")
		}
	}
	if source.Type == "skill" {
		if _, err := os.Lstat(filepath.Join(target.Path, "outside")); !os.IsNotExist(err) {
			t.Fatal("副本不应包含外部链接")
		}
	}
}

func TestCopyGroupAllTypes(t *testing.T) {
	for _, typ := range []string{"skill", "mdconfig", "config", "prompt"} {
		t.Run(typ, func(t *testing.T) {
			db, gs, ps, rs := setupContainerCopy(t)
			source, err := gs.CreateGroup(&model.CreateGroupReq{Name: "分组", Type: typ})
			if err != nil {
				t.Fatal(err)
			}
			description, order := "分组描述", 42
			if err := gs.UpdateGroup(source.ID, &model.UpdateGroupReq{Description: &description, SortOrder: &order}); err != nil {
				t.Fatal(err)
			}
			source, _ = gs.repo.GetGroupByID(source.ID)
			other, _ := gs.CreateGroup(&model.CreateGroupReq{Name: "其他", Type: typ})
			preset, _ := ps.CreatePreset(&model.CreatePresetReq{Name: "引用"})
			var originals []*model.Resource
			for i := 0; i < 2; i++ {
				r := copyTestResource(t, db, rs, typ, fmt.Sprintf("资源%d", i), nil)
				originals = append(originals, r)
				if err := gs.repo.AddResourcesToGroup(source.ID, []string{r.ID}); err != nil {
					t.Fatal(err)
				}
				if err := gs.repo.AddResourcesToGroup(other.ID, []string{r.ID}); err != nil {
					t.Fatal(err)
				}
				if err := ps.repo.LinkResources(preset.ID, []string{r.ID}); err != nil {
					t.Fatal(err)
				}
			}
			copied, err := gs.CopyGroup(source.ID)
			if err != nil {
				t.Fatal(err)
			}
			if copied.ID == source.ID || copied.Name != "分组-copy" || copied.Description != description || copied.SortOrder != other.SortOrder+1 || copied.Color != source.Color || copied.ResourceCount != 2 {
				t.Fatalf("分组字段错误: %+v", copied)
			}
			ids, _ := gs.repo.GetGroupResources(copied.ID)
			if len(ids) != len(originals) {
				t.Fatalf("数量错误: %v", ids)
			}
			for _, id := range ids {
				r, _ := rs.repo.GetResourceByID(id)
				var original *model.Resource
				for _, candidate := range originals {
					if r.Name == candidate.Name+"-copy" {
						original = candidate
					}
				}
				if original == nil || r.OwnerPresetID != nil || r.Metadata != original.Metadata {
					t.Fatalf("副本名称、归属或metadata错误: %+v", r)
				}
				assertIndependentCopy(t, original, r)
				var count int
				if err := db.Conn.QueryRow(`SELECT COUNT(*) FROM group_resource WHERE resource_id = ?`, id).Scan(&count); err != nil {
					t.Fatal(err)
				}
				links, _ := ps.repo.ListPresetsByResourceID(id)
				if count != 1 || !gs.repo.IsResourceInGroup(copied.ID, id) || len(links) != 0 {
					t.Fatalf("继承了来源关联: %d %v", count, links)
				}
			}
			if _, err := gs.CopyGroup(source.ID); err == nil {
				t.Fatal("重复名称必须失败")
			}
			if err := gs.DeleteGroup(copied.ID); err != nil {
				t.Fatal(err)
			}
			if got, _ := gs.repo.GetGroupResources(source.ID); len(got) != 2 {
				t.Fatal("删除副本影响来源")
			}
		})
	}
}

func TestCopyPresetMixedAllTypes(t *testing.T) {
	db, _, ps, rs := setupContainerCopy(t)
	source, _ := ps.CreatePreset(&model.CreatePresetReq{Name: "混合", Description: "说明"})
	var originals []*model.Resource
	var globals []string
	for _, typ := range []string{"skill", "mdconfig", "config", "prompt"} {
		private := copyTestResource(t, db, rs, typ, "私有", &source.ID)
		originals = append(originals, private)
		global := copyTestResource(t, db, rs, typ, "全局", nil)
		globals = append(globals, global.ID)
	}
	if err := ps.repo.LinkResources(source.ID, globals); err != nil {
		t.Fatal(err)
	}
	copied, err := ps.CopyPreset(source.ID)
	if err != nil {
		t.Fatal(err)
	}
	if copied.ID == source.ID || copied.Name != "混合-copy" || copied.Description != source.Description || copied.ResourceCount != 8 || copied.PrivateCount != 4 || copied.LinkedCount != 4 || len(copied.Deployments) != 0 || len(copied.GroupDrifts) != 0 {
		t.Fatalf("Preset字段错误: %+v", copied)
	}
	linked, _ := ps.repo.ListPresetResources(copied.ID)
	if len(linked) != 4 {
		t.Fatal("全局关联丢失")
	}
	for _, id := range linked {
		found := false
		for _, global := range globals {
			found = found || global == id
		}
		if !found {
			t.Fatal("全局资源被重新创建")
		}
	}
	ids, _ := ps.repo.ListPrivateResourceIDs(copied.ID)
	for _, id := range ids {
		r, _ := rs.repo.GetResourceByID(id)
		var original *model.Resource
		for _, candidate := range originals {
			if candidate.Type == r.Type {
				original = candidate
			}
		}
		if original == nil || r.Name != original.Name || r.OwnerPresetID == nil || *r.OwnerPresetID != copied.ID || !strings.HasPrefix(r.Path, filepath.Join(rs.baseDir, "presets", copied.ID)+string(filepath.Separator)) {
			t.Fatalf("私有副本错误: %+v", r)
		}
		origin := readPrivateCopySource(r.Metadata)
		if origin.ResourceID != original.ID || origin.PresetID != source.ID || !strings.Contains(r.Metadata, `"business"`) {
			t.Fatalf("直接来源或业务metadata丢失: %s", r.Metadata)
		}
		assertIndependentCopy(t, original, r)
	}
	if _, err := ps.CopyPreset(source.ID); err == nil {
		t.Fatal("Preset重名必须失败")
	}
	if err := ps.DeletePreset(source.ID); err != nil {
		t.Fatal(err)
	}
	for _, id := range ids {
		r, _ := rs.repo.GetResourceByID(id)
		if r == nil {
			t.Fatal("删除来源影响副本")
		}
		if _, err := os.Stat(r.Path); err != nil {
			t.Fatal(err)
		}
	}
}

func TestCopyContainerEmptyAndComplete(t *testing.T) {
	_, gs, ps, rs := setupContainerCopy(t)
	for _, typ := range []string{"skill", "mdconfig", "config", "prompt"} {
		g, _ := gs.CreateGroup(&model.CreateGroupReq{Name: "空", Type: typ})
		copy, err := gs.CopyGroup(g.ID)
		if err != nil || copy.ResourceCount != 0 {
			t.Fatalf("空分组复制错误: %+v %v", copy, err)
		}
	}
	p, _ := ps.CreatePreset(&model.CreatePresetReq{Name: "空"})
	if copy, err := ps.CopyPreset(p.ID); err != nil || copy.ResourceCount != 0 {
		t.Fatalf("空Preset复制错误: %+v %v", copy, err)
	}
	g, _ := gs.CreateGroup(&model.CreateGroupReq{Name: "全量", Type: "prompt"})
	for i := 0; i < 105; i++ {
		r, err := rs.CreateResource(&model.CreateResourceReq{Type: "prompt", Name: fmt.Sprintf("p%d", i)})
		if err != nil {
			t.Fatal(err)
		}
		if err := gs.repo.AddResourcesToGroup(g.ID, []string{r.ID}); err != nil {
			t.Fatal(err)
		}
	}
	copy, err := gs.CopyGroup(g.ID)
	if err != nil || copy.ResourceCount != 105 {
		t.Fatalf("全量复制截断: %+v %v", copy, err)
	}
	if _, err := gs.CopyGroup("missing"); err == nil {
		t.Fatal("来源不存在必须失败")
	}
	if _, err := ps.CopyPreset("missing"); err == nil {
		t.Fatal("来源不存在必须失败")
	}
}

func copyStoragePaths(t *testing.T, rs *ResourceService) string {
	t.Helper()
	var paths []string
	err := filepath.Walk(rs.baseDir, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if !info.IsDir() && !strings.HasPrefix(info.Name(), "test.db") {
			paths = append(paths, path)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return strings.Join(paths, "\n")
}

func TestCopyContainerRollback(t *testing.T) {
	for _, kind := range []string{"group", "preset"} {
		for _, fault := range []string{"file", "resource", "association", "name", "invalid-owner", "invalid-path"} {
			t.Run(kind+"/"+fault, func(t *testing.T) {
				db, gs, ps, rs := setupContainerCopy(t)
				var sourceID string
				var owner *string
				if kind == "group" {
					g, _ := gs.CreateGroup(&model.CreateGroupReq{Name: "源", Type: "prompt"})
					sourceID = g.ID
				} else {
					p, _ := ps.CreatePreset(&model.CreatePresetReq{Name: "源"})
					sourceID = p.ID
					owner = &sourceID
				}
				var sources []*model.Resource
				for i := 0; i < 2; i++ {
					r := copyTestResource(t, db, rs, "prompt", fmt.Sprintf("r%d", i), owner)
					sources = append(sources, r)
					if kind == "group" {
						if err := gs.repo.AddResourcesToGroup(sourceID, []string{r.ID}); err != nil {
							t.Fatal(err)
						}
					}
				}
				var err error
				switch fault {
				case "file":
					err = os.Remove(sources[1].Path)
				case "resource":
					_, err = db.Conn.Exec(`CREATE TRIGGER copy_fail BEFORE INSERT ON resource WHEN (SELECT COUNT(*) FROM resource)>2 BEGIN SELECT RAISE(ABORT, 'resource failure'); END`)
				case "association":
					if kind == "group" {
						_, err = db.Conn.Exec(`CREATE TRIGGER copy_fail BEFORE INSERT ON group_resource WHEN NEW.group_id != '` + sourceID + `' AND (SELECT COUNT(*) FROM group_resource)>2 BEGIN SELECT RAISE(ABORT, 'association failure'); END`)
					} else {
						for i := 0; i < 2; i++ {
							r := copyTestResource(t, db, rs, "prompt", fmt.Sprintf("global%d", i), nil)
							if err := ps.repo.LinkResources(sourceID, []string{r.ID}); err != nil {
								t.Fatal(err)
							}
						}
						_, err = db.Conn.Exec(`CREATE TRIGGER copy_fail BEFORE INSERT ON preset_resource WHEN NEW.preset_id != '` + sourceID + `' AND (SELECT COUNT(*) FROM preset_resource)>2 BEGIN SELECT RAISE(ABORT, 'association failure'); END`)
					}
				case "name":
					if kind == "group" {
						_, err = rs.CreateResource(&model.CreateResourceReq{Type: "prompt", Name: "r0-copy"})
					} else {
						_, err = ps.CreatePreset(&model.CreatePresetReq{Name: "源-copy"})
					}
				case "invalid-owner":
					other, _ := ps.CreatePreset(&model.CreatePresetReq{Name: "other"})
					if kind == "group" {
						_, err = db.Conn.Exec(`UPDATE resource SET owner_preset_id = ? WHERE id = ?`, other.ID, sources[1].ID)
					} else {
						_, err = db.Conn.Exec(`INSERT INTO preset_resource (preset_id, resource_id, created_at) VALUES (?, ?, CURRENT_TIMESTAMP)`, sourceID, sources[1].ID)
					}
				case "invalid-path":
					_, err = db.Conn.Exec(`UPDATE resource SET path = ? WHERE id = ?`, filepath.Join(t.TempDir(), "outside.md"), sources[1].ID)
				}
				if err != nil {
					t.Fatal(err)
				}
				before := copyStoragePaths(t, rs)
				var resourceCount, groupCount, presetCount int
				db.Conn.QueryRow(`SELECT COUNT(*) FROM resource`).Scan(&resourceCount)
				db.Conn.QueryRow(`SELECT COUNT(*) FROM "group"`).Scan(&groupCount)
				db.Conn.QueryRow(`SELECT COUNT(*) FROM preset`).Scan(&presetCount)
				if kind == "group" {
					_, err = gs.CopyGroup(sourceID)
				} else {
					_, err = ps.CopyPreset(sourceID)
				}
				if err == nil {
					t.Fatal("故障复制不应成功")
				}
				if after := copyStoragePaths(t, rs); after != before {
					t.Fatalf("失败遗留文件\n%s\n=>\n%s", before, after)
				}
				for query, want := range map[string]int{`SELECT COUNT(*) FROM resource`: resourceCount, `SELECT COUNT(*) FROM "group"`: groupCount, `SELECT COUNT(*) FROM preset`: presetCount} {
					var got int
					if err := db.Conn.QueryRow(query).Scan(&got); err != nil || got != want {
						t.Fatalf("失败遗留数据库记录: %s: %d != %d %v", query, got, want, err)
					}
				}
				if fault == "resource" || fault == "association" {
					if _, err := db.Conn.Exec(`DROP TRIGGER copy_fail`); err != nil {
						t.Fatal(err)
					}
					if kind == "group" {
						_, err = gs.CopyGroup(sourceID)
					} else {
						_, err = ps.CopyPreset(sourceID)
					}
					if err != nil {
						t.Fatalf("修复故障后应能重试: %v", err)
					}
				}
			})
		}
	}
}

func TestCopyContainerConcurrent(t *testing.T) {
	for _, kind := range []string{"group", "preset"} {
		t.Run(kind, func(t *testing.T) {
			db, gs, ps, rs := setupContainerCopy(t)
			var sourceID string
			if kind == "group" {
				g, _ := gs.CreateGroup(&model.CreateGroupReq{Name: "源", Type: "prompt"})
				sourceID = g.ID
				r := copyTestResource(t, db, rs, "prompt", "资源", nil)
				gs.repo.AddResourcesToGroup(sourceID, []string{r.ID})
			} else {
				p, _ := ps.CreatePreset(&model.CreatePresetReq{Name: "源"})
				sourceID = p.ID
				copyTestResource(t, db, rs, "prompt", "资源", &sourceID)
			}
			var wg sync.WaitGroup
			results := make(chan error, 2)
			for i := 0; i < 2; i++ {
				wg.Add(1)
				go func() {
					defer wg.Done()
					var err error
					if kind == "group" {
						_, err = gs.CopyGroup(sourceID)
					} else {
						_, err = ps.CopyPreset(sourceID)
					}
					results <- err
				}()
			}
			wg.Wait()
			close(results)
			success := 0
			for err := range results {
				if err == nil {
					success++
				}
			}
			if success != 1 {
				t.Fatalf("同名并发应仅成功一次: %d", success)
			}
		})
	}
}

func TestCopyContainerRejectsBrokenSource(t *testing.T) {
	for _, kind := range []string{"group", "preset"} {
		for _, fault := range []string{"dangling", "type", "metadata", "symlink", "outside"} {
			t.Run(kind+"/"+fault, func(t *testing.T) {
				db, gs, ps, rs := setupContainerCopy(t)
				var sourceID string
				var owner *string
				if kind == "group" {
					g, _ := gs.CreateGroup(&model.CreateGroupReq{Name: "源", Type: "prompt"})
					sourceID = g.ID
				} else {
					p, _ := ps.CreatePreset(&model.CreatePresetReq{Name: "源"})
					sourceID = p.ID
					owner = &sourceID
				}
				r := copyTestResource(t, db, rs, "prompt", "资源", owner)
				if kind == "group" {
					if err := gs.repo.AddResourcesToGroup(sourceID, []string{r.ID}); err != nil {
						t.Fatal(err)
					}
				}
				var err error
				switch fault {
				case "dangling":
					if _, err = db.Conn.Exec(`PRAGMA foreign_keys=OFF`); err != nil {
						t.Fatal(err)
					}
					if kind == "group" {
						_, err = db.Conn.Exec(`INSERT INTO group_resource (group_id, resource_id, created_at) VALUES (?, 'missing', CURRENT_TIMESTAMP)`, sourceID)
					} else {
						_, err = db.Conn.Exec(`INSERT INTO preset_resource (preset_id, resource_id, created_at) VALUES (?, 'missing', CURRENT_TIMESTAMP)`, sourceID)
					}
				case "type":
					_, err = db.Conn.Exec(`UPDATE resource SET type = 'invalid' WHERE id = ?`, r.ID)
				case "metadata":
					_, err = db.Conn.Exec(`UPDATE resource SET metadata = '[]' WHERE id = ?`, r.ID)
				case "outside":
					outside := filepath.Join(t.TempDir(), "outside.md")
					if err = os.WriteFile(outside, []byte("outside"), 0644); err != nil {
						t.Fatal(err)
					}
					_, err = db.Conn.Exec(`UPDATE resource SET path = ? WHERE id = ?`, outside, r.ID)
				case "symlink":
					if err = os.Remove(r.Path); err != nil {
						t.Fatal(err)
					}
					outside := filepath.Join(t.TempDir(), "outside.md")
					if err = os.WriteFile(outside, []byte("outside"), 0644); err != nil {
						t.Fatal(err)
					}
					err = os.Symlink(outside, r.Path)
				}
				if err != nil {
					t.Fatal(err)
				}
				before := copyStoragePaths(t, rs)
				if kind == "group" {
					_, err = gs.CopyGroup(sourceID)
				} else {
					_, err = ps.CopyPreset(sourceID)
				}
				if err == nil {
					t.Fatal("损坏来源被静默复制")
				}
				if before != copyStoragePaths(t, rs) {
					t.Fatal("校验失败遗留副本")
				}
			})
		}
	}
}

func TestCopySkillRejectsNestedDestination(t *testing.T) {
	db, gs, _, rs := setupContainerCopy(t)
	g, _ := gs.CreateGroup(&model.CreateGroupReq{Name: "源", Type: "skill"})
	r := copyTestResource(t, db, rs, "skill", "资源", nil)
	if err := gs.repo.AddResourcesToGroup(g.ID, []string{r.ID}); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{rs.baseDir, rs.typeDir("skill", nil)} {
		if _, err := db.Conn.Exec(`UPDATE resource SET path = ? WHERE id = ?`, path, r.ID); err != nil {
			t.Fatal(err)
		}
		if _, err := gs.CopyGroup(g.ID); err == nil || !strings.Contains(err.Error(), "来源 Skill 内") {
			t.Fatalf("嵌套目标未拦截: %v", err)
		}
	}
}

func TestCopyContainerWatcher(t *testing.T) {
	for _, kind := range []string{"group", "preset"} {
		t.Run(kind, func(t *testing.T) {
			db, gs, ps, rs := setupContainerCopy(t)
			var sourceID string
			if kind == "group" {
				g, _ := gs.CreateGroup(&model.CreateGroupReq{Name: "源", Type: "skill"})
				sourceID = g.ID
				r := copyTestResource(t, db, rs, "skill", "资源", nil)
				if err := gs.repo.AddResourcesToGroup(sourceID, []string{r.ID}); err != nil {
					t.Fatal(err)
				}
			} else {
				p, _ := ps.CreatePreset(&model.CreatePresetReq{Name: "源"})
				sourceID = p.ID
				copyTestResource(t, db, rs, "skill", "资源", &sourceID)
			}
			hub := NewHub(zap.NewNop())
			gs.hub, ps.hub = hub, hub
			watcher := NewWatcherService(hub, rs.repo, rs.baseDir, zap.NewNop())
			watcher.SetPresetRepo(ps.repo)
			rs.SetWatcherService(watcher)
			if err := watcher.Start(); err != nil {
				t.Fatal(err)
			}
			defer watcher.Stop()
			var err error
			if kind == "group" {
				_, err = gs.CopyGroup(sourceID)
			} else {
				_, err = ps.CopyPreset(sourceID)
			}
			if err != nil {
				t.Fatal(err)
			}
			if !watcher.isWriteLocked() {
				t.Fatal("复制未抑制自写文件事件")
			}
			deadline := time.Now().Add(3 * time.Second)
			for watcher.isWriteLocked() && time.Now().Before(deadline) {
				time.Sleep(10 * time.Millisecond)
			}
			if watcher.isWriteLocked() {
				t.Fatal("复制未释放watcher抑制")
			}
			if len(hub.broadcast) != 1 {
				t.Fatalf("成功应只广播一次: %d", len(hub.broadcast))
			}
		})
	}
}

func TestCopyPresetLeavesDeploymentsUntouched(t *testing.T) {
	db, gs, ps, rs := setupContainerCopy(t)
	source, _ := ps.CreatePreset(&model.CreatePresetReq{Name: "部署来源"})
	r, err := rs.CreatePrivateResource(source.ID, &model.CreateResourceReq{Type: "config", Name: "private"})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(r.Path, []byte(`{"private":1}`), 0644); err != nil {
		t.Fatal(err)
	}
	global, err := rs.CreateResource(&model.CreateResourceReq{Type: "config", Name: "global"})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(global.Path, []byte(`{"global":2}`), 0644); err != nil {
		t.Fatal(err)
	}
	if err := ps.repo.LinkResources(source.ID, []string{global.ID}); err != nil {
		t.Fatal(err)
	}
	g, _ := gs.CreateGroup(&model.CreateGroupReq{Name: "部署组", Type: "config"})
	if err := gs.repo.AddResourcesToGroup(g.ID, []string{global.ID}); err != nil {
		t.Fatal(err)
	}
	var targets []string
	for i := 0; i < 2; i++ {
		target := filepath.Join(rs.baseDir, fmt.Sprintf("target%d", i), "config.json")
		if err := os.MkdirAll(filepath.Dir(target), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(target, []byte(`{"external":true}`), 0644); err != nil {
			t.Fatal(err)
		}
		if _, err := ps.deploySvc.DeployPreset(&model.DeployPresetReq{ManualPaths: &model.PathSpec{ConfigPath: target}, Track: i == 0}, source.ID); err != nil {
			t.Fatal(err)
		}
		targets = append(targets, target, filepath.Join(metaDirFor(target), "_meta.json"))
	}
	snapshot := func() string {
		var parts []string
		for _, table := range []string{"deployment", "deployment_item"} {
			rows, err := db.Conn.Query(`SELECT * FROM ` + table + ` ORDER BY id`)
			if err != nil {
				t.Fatal(err)
			}
			cols, _ := rows.Columns()
			for rows.Next() {
				vals := make([]interface{}, len(cols))
				ptrs := make([]interface{}, len(cols))
				for i := range vals {
					ptrs[i] = &vals[i]
				}
				if err := rows.Scan(ptrs...); err != nil {
					t.Fatal(err)
				}
				body, _ := json.Marshal(vals)
				parts = append(parts, string(body))
			}
			rows.Close()
		}
		for _, path := range targets {
			body, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			parts = append(parts, path+string(body))
		}
		return strings.Join(parts, "\n")
	}
	for i := 0; i < 2; i++ {
		target := filepath.Join(rs.baseDir, fmt.Sprintf("group-target%d", i), "config.json")
		if err := os.MkdirAll(filepath.Dir(target), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(target, []byte(`{"external":true}`), 0644); err != nil {
			t.Fatal(err)
		}
		if _, err := ps.deploySvc.Deploy(&model.DeployRequest{GroupID: &g.ID, TargetPath: target, Track: i == 0}); err != nil {
			t.Fatal(err)
		}
		targets = append(targets, target, filepath.Join(metaDirFor(target), "_meta.json"))
	}
	before := snapshot()
	copied, err := ps.CopyPreset(source.ID)
	if err != nil {
		t.Fatal(err)
	}
	groupCopy, err := gs.CopyGroup(g.ID)
	if err != nil {
		t.Fatal(err)
	}
	privateIDs, _ := ps.repo.ListPrivateResourceIDs(copied.ID)
	for _, id := range privateIDs {
		content := `{"private":99}`
		if err := rs.UpdateContent(id, content); err != nil {
			t.Fatal(err)
		}
	}
	groupIDs, _ := gs.repo.GetGroupResources(groupCopy.ID)
	for _, id := range groupIDs {
		content := `{"global":99}`
		if err := rs.UpdateContent(id, content); err != nil {
			t.Fatal(err)
		}
	}
	if after := snapshot(); after != before {
		t.Fatal("复制改变了部署或贡献文件")
	}
	var count int
	if err := db.Conn.QueryRow(`SELECT COUNT(*) FROM deployment WHERE preset_id = ?`, copied.ID).Scan(&count); err != nil || count != 0 {
		t.Fatalf("继承了部署: %d %v", count, err)
	}
}
