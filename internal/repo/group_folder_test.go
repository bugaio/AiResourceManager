package repo

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/anthropic/airesourcemanager/internal/model"
)

func TestFolderDeleteSerializesClassificationAcrossRepoInstances(t *testing.T) {
	for _, operation := range []string{"move", "release", "delete", "reorder"} {
		t.Run(operation, func(t *testing.T) {
			db, err := NewDB(filepath.Join(t.TempDir(), "race.db"))
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			if err := RunMigrations(db); err != nil {
				t.Fatal(err)
			}
			groups := NewGroupRepo(db)
			first, second := NewGroupFolderRepo(groups), NewGroupFolderRepo(groups)
			f, err := first.Save("", "source", "skill")
			if err != nil {
				t.Fatal(err)
			}
			target, err := second.Save("", "target", "skill")
			if err != nil {
				t.Fatal(err)
			}
			if err := groups.InsertGroup(&model.Group{ID: "g", Name: "g", Type: "skill", FolderID: f.ID}); err != nil {
				t.Fatal(err)
			}
			entered, resume, finished := make(chan struct{}), make(chan struct{}), make(chan error, 1)
			go func() {
				finished <- first.DeleteConfirmed(f.ID, []string{"g"}, func(_, id string) error {
					close(entered)
					<-resume
					return groups.DeleteGroup(id)
				})
			}()
			<-entered
			if db.folderMu.TryLock() {
				db.folderMu.Unlock()
				close(resume)
				t.Fatal("删除清理期间必须持有共享分类锁")
			}
			attempted, concurrent := make(chan struct{}), make(chan error, 1)
			go func() {
				close(attempted)
				switch operation {
				case "move":
					concurrent <- second.Move("skill", "g", target.ID)
				case "release":
					concurrent <- second.Remove(f.ID, target.ID, true)
				case "delete":
					concurrent <- second.DeleteConfirmed(f.ID, []string{"g"}, func(_, id string) error { return groups.DeleteGroup(id) })
				case "reorder":
					concurrent <- second.Reorder("skill", f.ID, []model.FolderOrderItem{{Kind: "item", ID: "g"}})
				}
			}()
			<-attempted
			select {
			case err := <-concurrent:
				close(resume)
				t.Fatalf("并发%s不应越过删除占用: %v", operation, err)
			case <-time.After(30 * time.Millisecond):
			}
			close(resume)
			select {
			case err := <-finished:
				if err != nil {
					t.Fatal(err)
				}
			case <-time.After(2 * time.Second):
				t.Fatal("删除发生死锁")
			}
			select {
			case err := <-concurrent:
				if err == nil {
					t.Fatal("已删除组/目录的并发操作应拒绝")
				}
			case <-time.After(2 * time.Second):
				t.Fatal("分类锁未释放")
			}
		})
	}
}

func TestFolderDeletePreservesUnconfirmedInsertsAndCopies(t *testing.T) {
	for _, kind := range []string{"skill", "preset"} {
		t.Run(kind, func(t *testing.T) {
			db, err := NewDB(filepath.Join(t.TempDir(), "new-member.db"))
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			if err := RunMigrations(db); err != nil {
				t.Fatal(err)
			}
			groups, presets := NewGroupRepo(db), NewPresetRepo(db)
			folders := NewGroupFolderRepo(groups)
			f, err := folders.Save("", "source", kind)
			if err != nil {
				t.Fatal(err)
			}
			if kind == "preset" {
				err = presets.InsertPreset(&model.Preset{ID: "old", Name: "old", FolderID: f.ID})
			} else {
				err = groups.InsertGroup(&model.Group{ID: "old", Name: "old", Type: kind, FolderID: f.ID})
			}
			if err != nil {
				t.Fatal(err)
			}
			err = folders.DeleteConfirmed(f.ID, []string{"old"}, func(_, id string) error {
				if kind == "preset" {
					source, err := presets.GetPresetByID(id)
					if err != nil {
						return err
					}
					copy := &model.Preset{ID: "copy", Name: "copy"}
					if err := presets.InsertPresetCopy(source, copy, nil, nil, nil); err != nil {
						return err
					}
					if err := presets.InsertPreset(&model.Preset{ID: "new", Name: "new", FolderID: f.ID}); err != nil {
						return err
					}
					return presets.DeletePreset(id)
				}
				source, err := groups.GetGroupByID(id)
				if err != nil {
					return err
				}
				copy := *source
				copy.ID = "copy"
				copy.Name = "copy"
				if err := groups.InsertGroupCopy(source, &copy, nil, nil); err != nil {
					return err
				}
				if err := groups.InsertGroup(&model.Group{ID: "new", Name: "new", Type: kind, FolderID: f.ID}); err != nil {
					return err
				}
				return groups.DeleteGroup(id)
			})
			if err == nil {
				t.Fatal("未经确认的新增成员应阻止最终目录删除")
			}
			contents, err := folders.Contents(f.ID)
			if err != nil {
				t.Fatal(err)
			}
			if len(contents.Groups) != 2 || contents.Groups[0].ID != "copy" || contents.Groups[1].ID != "new" {
				t.Fatalf("新增/复制成员丢失: %+v", contents.Groups)
			}
		})
	}
}

func TestGroupFolderLifecycle(t *testing.T) {
	db, err := NewDB(filepath.Join(t.TempDir(), "folders.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := RunMigrations(db); err != nil {
		t.Fatal(err)
	}
	groups, presets := NewGroupRepo(db), NewPresetRepo(db)
	folders := NewGroupFolderRepo(groups)
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	for _, kind := range []string{"skill", "mdconfig", "config", "prompt", "preset"} {
		t.Run(kind, func(t *testing.T) {
			a, err := folders.Save("", " A ", kind)
			must(err)
			b, err := folders.Save("", "B", kind)
			must(err)
			if a.Name != "A" {
				t.Fatal("名称未去空白")
			}
			if _, err := folders.Save("", "A", kind); err == nil {
				t.Fatal("同模块重名应拒绝")
			}
			_, err = folders.Save(a.ID, "renamed", "invalid")
			must(err)
			list, err := folders.List(kind)
			must(err)
			found := false
			for _, f := range list {
				if f.Type != kind {
					t.Fatal("模块混入")
				}
				if f.ID == a.ID && f.Name == "renamed" {
					found = true
				}
			}
			if !found {
				t.Fatalf("改名失败: %+v", list)
			}
			id := kind + "-group"
			if kind == "preset" {
				must(presets.InsertPreset(&model.Preset{ID: id, Name: id}))
			} else {
				must(groups.InsertGroup(&model.Group{ID: id, Name: id, Type: kind}))
			}
			readFolder := func() string {
				t.Helper()
				if kind == "preset" {
					p, err := presets.GetPresetByID(id)
					must(err)
					return p.FolderID
				}
				g, err := groups.GetGroupByID(id)
				must(err)
				return g.FolderID
			}
			if readFolder() != "" {
				t.Fatal("现有分组应在根目录")
			}
			must(folders.Move(kind, id, a.ID))
			if readFolder() != a.ID {
				t.Fatal("移动失败")
			}
			otherKind := "preset"
			if kind == "preset" {
				otherKind = "skill"
			}
			other, err := folders.Save("", kind+"-other", otherKind)
			must(err)
			for _, target := range []string{"missing", other.ID} {
				if err := folders.Move(kind, id, target); err == nil {
					t.Fatal("无效目标应拒绝")
				}
				if err := folders.Remove(a.ID, target, true); err == nil {
					t.Fatal("无效释放目标应拒绝")
				}
				if readFolder() != a.ID {
					t.Fatal("失败不应改变归属")
				}
			}
			if err := folders.Move(otherKind, id, ""); err == nil {
				t.Fatal("源类型不符应拒绝")
			}
			if err := folders.Remove(a.ID, a.ID, true); err == nil {
				t.Fatal("不能释放到自身")
			}
			if err := folders.Remove(a.ID, "", false); err == nil {
				t.Fatal("未确认语义前不能直接删除非空文件夹")
			}
			// 复制在同一事务中继承源文件夹，避免读取后移动造成悬挂引用。
			if kind == "preset" {
				source, err := presets.GetPresetByID(id)
				must(err)
				copy := &model.Preset{ID: id + "-copy", Name: id + "-copy", CreatedAt: time.Now(), UpdatedAt: time.Now()}
				must(presets.InsertPresetCopy(source, copy, nil, nil, nil))
				if copy.FolderID != a.ID {
					t.Fatal("preset复制丢失归属")
				}
			} else {
				source, err := groups.GetGroupByID(id)
				must(err)
				copy := *source
				copy.ID += "-copy"
				copy.Name += "-copy"
				must(groups.InsertGroupCopy(source, &copy, nil, nil))
				if copy.FolderID != a.ID {
					t.Fatal("分组复制丢失归属")
				}
			}
			// 在删除步骤制造错误，证明之前的整体移动会回滚。
			_, err = db.Conn.Exec(`CREATE TRIGGER block_folder_delete BEFORE DELETE ON group_folder WHEN old.id = '` + a.ID + `' BEGIN SELECT RAISE(ABORT, 'test rollback'); END`)
			must(err)
			if err := folders.Remove(a.ID, b.ID, true); err == nil {
				t.Fatal("触发器应中断释放")
			}
			if readFolder() != a.ID {
				t.Fatal("释放未原子回滚")
			}
			_, err = db.Conn.Exec(`DROP TRIGGER block_folder_delete`)
			must(err)
			must(folders.Remove(a.ID, b.ID, true))
			if readFolder() != b.ID {
				t.Fatal("释放到目标失败")
			}
			must(folders.Move(kind, id, ""))
			if readFolder() != "" {
				t.Fatal("移到根目录失败")
			}
			must(folders.Remove(b.ID, "", true))
		})
	}
	if _, err := folders.Save("", " ", "skill"); err == nil {
		t.Fatal("空名应拒绝")
	}
	if _, err := folders.Save("", "invalid", "agent"); err == nil {
		t.Fatal("无效模块应拒绝")
	}
	if err := folders.Move("skill", "missing", ""); err == nil {
		t.Fatal("不存在的源应拒绝")
	}
	if err := folders.Remove("missing", "", false); err == nil {
		t.Fatal("不存在的文件夹应拒绝")
	}
}
