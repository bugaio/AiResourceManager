package repo

import (
	"database/sql"
	"fmt"
	"strings"
	"time"

	"github.com/anthropic/airesourcemanager/internal/model"
	"github.com/anthropic/airesourcemanager/internal/util"
)

type GroupFolderRepo struct{ db *DB }

func NewGroupFolderRepo(groups *GroupRepo) *GroupFolderRepo { return &GroupFolderRepo{db: groups.db} }

func validFolderType(kind string) bool {
	switch kind {
	case "skill", "mdconfig", "config", "prompt", "preset":
		return true
	}
	return false
}

func folderError(message string) error { return model.NewBizError(model.ErrGroupInvalid, message) }

// 同时支持事务和已持有数据库锁的插入操作。
func validateGroupFolder(q interface{ QueryRow(string, ...any) *sql.Row }, id, kind string) error {
	if id == "" {
		return nil
	}
	var count int
	if err := q.QueryRow(`SELECT COUNT(*) FROM group_folder WHERE id = ? AND type = ?`, id, kind).Scan(&count); err != nil {
		return err
	}
	if count != 1 {
		return folderError("目标文件夹不存在或不属于当前模块")
	}
	return nil
}

func (r *GroupFolderRepo) List(kind string) ([]model.GroupFolder, error) {
	if kind != "" && !validFolderType(kind) {
		return nil, folderError("文件夹类型无效")
	}
	r.db.RLock()
	defer r.db.RUnlock()
	query := `SELECT id, name, type, created_at, updated_at, sort_order FROM group_folder`
	var args []any
	if kind != "" {
		query += ` WHERE type = ?`
		args = append(args, kind)
	}
	rows, err := r.db.Conn.Query(query+` ORDER BY sort_order, created_at, id`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	list := []model.GroupFolder{}
	for rows.Next() {
		var f model.GroupFolder
		if err := rows.Scan(&f.ID, &f.Name, &f.Type, &f.CreatedAt, &f.UpdatedAt, &f.SortOrder); err != nil {
			return nil, err
		}
		list = append(list, f)
	}
	return list, rows.Err()
}

// Save 在同一写锁和事务中检查重名；空 id 表示新建。
func (r *GroupFolderRepo) Save(id, name, kind string) (*model.GroupFolder, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return nil, folderError("文件夹名称不能为空")
	}
	r.db.Lock()
	defer r.db.Unlock()
	tx, err := r.db.Conn.Begin()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	f := &model.GroupFolder{ID: id, Name: name, Type: kind, CreatedAt: time.Now(), UpdatedAt: time.Now()}
	if id != "" {
		if err := tx.QueryRow(`SELECT type, created_at, sort_order FROM group_folder WHERE id = ?`, id).Scan(&f.Type, &f.CreatedAt, &f.SortOrder); err == sql.ErrNoRows {
			return nil, folderError("文件夹不存在")
		} else if err != nil {
			return nil, err
		}
	}
	if !validFolderType(f.Type) {
		return nil, folderError("文件夹类型无效")
	}
	var count int
	if err := tx.QueryRow(`SELECT COUNT(*) FROM group_folder WHERE type = ? AND name = ? AND id != ?`, f.Type, name, id).Scan(&count); err != nil {
		return nil, err
	}
	if count > 0 {
		return nil, folderError("当前模块已存在同名文件夹")
	}
	if id == "" {
		f.ID = util.NewUUID()
		f.SortOrder, err = nextFolderOrder(tx, f.Type, "")
		if err != nil {
			return nil, err
		}
		_, err = tx.Exec(`INSERT INTO group_folder (id, name, type, created_at, updated_at, sort_order) VALUES (?, ?, ?, ?, ?, ?)`, f.ID, f.Name, f.Type, f.CreatedAt, f.UpdatedAt, f.SortOrder)
	} else {
		_, err = tx.Exec(`UPDATE group_folder SET name = ?, updated_at = ? WHERE id = ?`, f.Name, f.UpdatedAt, id)
	}
	if err != nil {
		return nil, err
	}
	return f, tx.Commit()
}

// Move 只改分类，不触发资源或部署操作。一个组只存一个 folder_id。
func (r *GroupFolderRepo) Move(kind, id, target string) error {
	r.db.folderMu.Lock()
	defer r.db.folderMu.Unlock()
	if !validFolderType(kind) {
		return folderError("文件夹类型无效")
	}
	r.db.Lock()
	defer r.db.Unlock()
	tx, err := r.db.Conn.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	table := `"group"`
	if kind == "preset" {
		table = "preset"
	}
	var sourceType, sourceParent string
	query := `SELECT type, COALESCE(folder_id, '') FROM "group" WHERE id = ?`
	if kind == "preset" {
		query = `SELECT 'preset', COALESCE(folder_id, '') FROM preset WHERE id = ?`
	}
	if err := tx.QueryRow(query, id).Scan(&sourceType, &sourceParent); err == sql.ErrNoRows {
		return folderError("分组不存在")
	} else if err != nil {
		return err
	}
	if sourceType != kind {
		return folderError("分组不属于当前模块")
	}
	if err := validateGroupFolder(tx, target, kind); err != nil {
		return err
	}
	if sourceParent == target {
		return nil
	}
	order, err := nextFolderOrder(tx, kind, target)
	if err != nil {
		return err
	}
	if _, err := tx.Exec(`UPDATE `+table+` SET folder_id = NULLIF(?, ''), sort_order = ?, updated_at = ? WHERE id = ?`, target, order, time.Now(), id); err != nil {
		return err
	}
	return tx.Commit()
}

// Contents 在同一读锁内取得确认用快照，查询不修改任何数据。
func (r *GroupFolderRepo) Contents(id string) (*model.GroupFolderContents, error) {
	r.db.RLock()
	defer r.db.RUnlock()
	result := &model.GroupFolderContents{Groups: []model.GroupFolderMember{}}
	f := &result.Folder
	if err := r.db.Conn.QueryRow(`SELECT id, name, type, created_at, updated_at, sort_order FROM group_folder WHERE id = ?`, id).Scan(&f.ID, &f.Name, &f.Type, &f.CreatedAt, &f.UpdatedAt, &f.SortOrder); err == sql.ErrNoRows {
		return nil, folderError("文件夹不存在")
	} else if err != nil {
		return nil, err
	}
	table := `"group"`
	if f.Type == "preset" {
		table = "preset"
	}
	rows, err := r.db.Conn.Query(`SELECT id, name FROM `+table+` WHERE folder_id = ? ORDER BY id`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var member model.GroupFolderMember
		if err := rows.Scan(&member.ID, &member.Name); err != nil {
			return nil, err
		}
		result.Groups = append(result.Groups, member)
	}
	return result, rows.Err()
}

// DeleteConfirmed 的分类锁跨仓库实例共享，覆盖确认快照到清理结束。
// 回调只调用既有组删除服务，不能再次调用分类移动/释放接口。
func (r *GroupFolderRepo) DeleteConfirmed(id string, confirmedIDs []string, deleteMember func(kind, id string) error) error {
	r.db.folderMu.Lock()
	defer r.db.folderMu.Unlock()
	contents, err := r.Contents(id)
	if err != nil {
		return err
	}
	confirmed := make(map[string]bool, len(confirmedIDs))
	for _, memberID := range confirmedIDs {
		confirmed[memberID] = true
	}
	if len(confirmedIDs) != len(confirmed) || len(contents.Groups) != len(confirmed) {
		return folderError("文件夹内容已变化，请重新确认删除")
	}
	for _, member := range contents.Groups {
		if !confirmed[member.ID] {
			return folderError("文件夹内容已变化，请重新确认删除")
		}
	}
	for _, member := range contents.Groups {
		// ponytail: 文件与数据库不能组成同一事务；失败即停并保留目录，重试只处理剩余组。
		if err := deleteMember(contents.Folder.Type, member.ID); err != nil {
			return fmt.Errorf("删除「%s」失败，文件夹及未删除内容已保留，请刷新后重试: %w", member.Name, err)
		}
	}
	// 插入/复制可以新增未经确认的成员，最终目录非空时拒绝删除，保留新成员。
	return r.remove(id, "", false)
}

// Remove 只删除空文件夹；release 时把内部组整体移到指定目录后删除文件夹。
func (r *GroupFolderRepo) Remove(id, target string, release bool) error {
	r.db.folderMu.Lock()
	defer r.db.folderMu.Unlock()
	return r.remove(id, target, release)
}

func (r *GroupFolderRepo) remove(id, target string, release bool) error {
	if release && id == target {
		return folderError("不能释放到自身")
	}
	r.db.Lock()
	defer r.db.Unlock()
	tx, err := r.db.Conn.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var kind string
	if err := tx.QueryRow(`SELECT type FROM group_folder WHERE id = ?`, id).Scan(&kind); err == sql.ErrNoRows {
		return folderError("文件夹不存在")
	} else if err != nil {
		return err
	}
	table := `"group"`
	if kind == "preset" {
		table = "preset"
	}
	if release {
		if err := validateGroupFolder(tx, target, kind); err != nil {
			return err
		}
		order, err := nextFolderOrder(tx, kind, target)
		if err != nil {
			return err
		}
		rows, err := tx.Query(`SELECT id FROM `+table+` WHERE folder_id = ? ORDER BY sort_order, created_at DESC, id`, id)
		if err != nil {
			return err
		}
		var ids []string
		for rows.Next() {
			var memberID string
			if err := rows.Scan(&memberID); err != nil {
				rows.Close()
				return err
			}
			ids = append(ids, memberID)
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			return err
		}
		rows.Close()
		for i, memberID := range ids {
			if _, err := tx.Exec(`UPDATE `+table+` SET folder_id = NULLIF(?, ''), sort_order = ?, updated_at = ? WHERE id = ?`, target, order+i, time.Now(), memberID); err != nil {
				return err
			}
		}
	} else {
		var count int
		if err := tx.QueryRow(`SELECT COUNT(*) FROM `+table+` WHERE folder_id = ?`, id).Scan(&count); err != nil {
			return err
		}
		if count > 0 {
			return folderError("文件夹内还有分组，请先释放到指定目录")
		}
	}
	if _, err := tx.Exec(`DELETE FROM group_folder WHERE id = ?`, id); err != nil {
		return fmt.Errorf("删除文件夹失败: %w", err)
	}
	return tx.Commit()
}
