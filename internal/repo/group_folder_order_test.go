package repo

import (
	"path/filepath"
	"reflect"
	"testing"

	"github.com/anthropic/airesourcemanager/internal/model"
)

func TestFolderSiblingOrdering(t *testing.T) {
	for _, kind := range []string{"skill", "mdconfig", "config", "prompt", "preset"} {
		t.Run(kind, func(t *testing.T) {
			db, err := NewDB(filepath.Join(t.TempDir(), "order.db"))
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			if err := RunMigrations(db); err != nil {
				t.Fatal(err)
			}
			gr, pr := NewGroupRepo(db), NewPresetRepo(db)
			folders := NewGroupFolderRepo(gr)
			must := func(err error) {
				t.Helper()
				if err != nil {
					t.Fatal(err)
				}
			}
			insert := func(id, parent string) int {
				t.Helper()
				if kind == "preset" {
					p := &model.Preset{ID: id, Name: id, FolderID: parent}
					must(pr.InsertPreset(p))
					return p.SortOrder
				}
				g := &model.Group{ID: id, Name: id, Type: kind, FolderID: parent}
				must(gr.InsertGroup(g))
				return g.SortOrder
			}
			rank := func(id string) int {
				t.Helper()
				if kind == "preset" {
					p, err := pr.GetPresetByID(id)
					must(err)
					return p.SortOrder
				}
				g, err := gr.GetGroupByID(id)
				must(err)
				return g.SortOrder
			}
			rootA := insert("a", "")
			f, err := folders.Save("", "folder", kind)
			must(err)
			rootB := insert("b", "")
			if rootA != 0 || f.SortOrder != 1 || rootB != 2 {
				t.Fatal("根混排新建未追加末尾")
			}
			order := []model.FolderOrderItem{{Kind: "item", ID: "b"}, {Kind: "folder", ID: f.ID}, {Kind: "item", ID: "a"}}
			must(folders.Reorder(kind, "", order))
			if rank("b") != 0 || rank("a") != 2 {
				t.Fatal("根排序未持久化")
			}
			insert("inside-a", f.ID)
			insert("inside-b", f.ID)
			must(folders.Reorder(kind, f.ID, []model.FolderOrderItem{{Kind: "item", ID: "inside-b"}, {Kind: "item", ID: "inside-a"}}))
			before := []int{rank("a"), rank("b"), rank("inside-a"), rank("inside-b")}
			invalid := [][]model.FolderOrderItem{nil, {{Kind: "item", ID: "b"}, {Kind: "item", ID: "b"}, {Kind: "item", ID: "a"}}, {{Kind: "item", ID: "inside-a"}, {Kind: "folder", ID: f.ID}, {Kind: "item", ID: "a"}}, {{Kind: "item", ID: "b"}, {Kind: "folder", ID: "missing"}, {Kind: "item", ID: "a"}}, {{Kind: "oops", ID: "b"}, {Kind: "folder", ID: f.ID}, {Kind: "item", ID: "a"}}}
			for _, items := range invalid {
				if err := folders.Reorder(kind, "", items); err == nil {
					t.Fatal("非法/不完整/重复/跨目录排序应拒绝")
				}
				if got := []int{rank("a"), rank("b"), rank("inside-a"), rank("inside-b")}; !reflect.DeepEqual(got, before) {
					t.Fatal("无效排序改变记录")
				}
			}
			if err := folders.Reorder("invalid", "", nil); err == nil {
				t.Fatal("无效类型应拒绝")
			}
			if err := folders.Reorder(kind, f.ID, []model.FolderOrderItem{{Kind: "folder", ID: f.ID}, {Kind: "item", ID: "inside-a"}}); err == nil {
				t.Fatal("子目录不允许folder")
			}
			_, err = db.Conn.Exec(`CREATE TRIGGER fail_rank BEFORE UPDATE OF sort_order ON ` + folderItemTable(kind) + ` WHEN old.id = 'a' BEGIN SELECT RAISE(ABORT, 'rollback'); END`)
			must(err)
			if err := folders.Reorder(kind, "", []model.FolderOrderItem{{Kind: "item", ID: "a"}, {Kind: "folder", ID: f.ID}, {Kind: "item", ID: "b"}}); err == nil {
				t.Fatal("排序触发器应失败")
			}
			if rank("a") != 2 || rank("b") != 0 {
				t.Fatal("排序失败未回滚")
			}
			_, err = db.Conn.Exec(`DROP TRIGGER fail_rank`)
			must(err)
			must(folders.Move(kind, "inside-b", f.ID))
			if rank("inside-b") != 0 {
				t.Fatal("同目录移动不应改变排序")
			}
			must(folders.Move(kind, "a", f.ID))
			if rank("a") != 2 {
				t.Fatal("跨目录移动未追加")
			}
			must(folders.Remove(f.ID, "", true))
			if rank("inside-b") != 2 || rank("inside-a") != 3 || rank("a") != 4 {
				t.Fatalf("释放未按内部顺序追加: %d %d %d", rank("inside-b"), rank("inside-a"), rank("a"))
			}
			insert("new", "")
			if rank("new") != 5 {
				t.Fatal("新增未保留末尾位置")
			}
			if err := folders.Reorder(kind, "", order); err == nil {
				t.Fatal("陈旧根集合应拒绝")
			}
		})
	}
}

func TestSidebarOrderMigrationPreservesLegacySequence(t *testing.T) {
	db, err := NewDB(filepath.Join(t.TempDir(), "legacy.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	// 从010真实表结构升级，故意让ID与旧顺序相反。
	for _, name := range []string{"001_init.sql", "002_group_enhancements.sql", "003_deploy.sql", "004_group_color.sql", "005_alias_type.sql", "006_preset.sql", "007_path_group_config_paths.sql", "008_agent_to_mdconfig.sql", "009_path_group_mdconfig_paths.sql", "010_group_folder.sql"} {
		sql, err := migrationsFS.ReadFile("migrations/" + name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := db.Conn.Exec(string(sql)); err != nil {
			t.Fatal(name, err)
		}
	}
	for _, query := range []string{
		`INSERT INTO "group" (id,name,type,sort_order,created_at) VALUES ('z','z','skill',1,'2025-01-01'),('a','a','skill',2,'2026-01-01')`,
		`INSERT INTO preset (id,name,created_at) VALUES ('z','z','2026-01-01'),('a','a','2025-01-01')`,
		`INSERT INTO group_folder (id,name,type,created_at) VALUES ('f','f','skill','2020-01-01'),('p','p','preset','2020-01-01')`,
	} {
		if _, err := db.Conn.Exec(query); err != nil {
			t.Fatal(err)
		}
	}
	sql, err := migrationsFS.ReadFile("migrations/011_sidebar_order.sql")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Conn.Exec(string(sql)); err != nil {
		t.Fatal(err)
	}
	groups, _, err := NewGroupRepo(db).ListGroups("skill", 1, 10)
	if err != nil {
		t.Fatal(err)
	}
	presets, err := NewPresetRepo(db).ListPresets()
	if err != nil {
		t.Fatal(err)
	}
	folders, err := NewGroupFolderRepo(NewGroupRepo(db)).List("")
	if err != nil {
		t.Fatal(err)
	}
	if groups[0].ID != "z" || groups[1].ID != "a" || presets[0].ID != "z" || presets[1].ID != "a" {
		t.Fatal("迁移改变旧组顺序")
	}
	for _, f := range folders {
		if f.SortOrder != 2 {
			t.Fatal("旧文件夹应追加旧组之后")
		}
	}
}
