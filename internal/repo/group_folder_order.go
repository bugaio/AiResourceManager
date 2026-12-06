package repo

import (
	"database/sql"

	"github.com/anthropic/airesourcemanager/internal/model"
)

func folderItemTable(kind string) string {
	if kind == "preset" {
		return "preset"
	}
	return `"group"`
}

// 调用者已持有数据库写锁；根目录的组与文件夹共用一个序号空间。
func nextFolderOrder(q interface{ QueryRow(string, ...any) *sql.Row }, kind, parent string) (int, error) {
	query := `SELECT sort_order FROM ` + folderItemTable(kind) + ` WHERE COALESCE(folder_id, '') = ?`
	args := []any{parent}
	if kind != "preset" {
		query += ` AND type = ?`
		args = append(args, kind)
	}
	if parent == "" {
		query += ` UNION ALL SELECT sort_order FROM group_folder WHERE type = ?`
		args = append(args, kind)
	}
	var next int
	err := q.QueryRow(`SELECT COALESCE(MAX(sort_order), -1) + 1 FROM (`+query+`)`, args...).Scan(&next)
	return next, err
}

func siblingOrder(tx *sql.Tx, kind, parent string) ([]model.FolderOrderItem, error) {
	if !validFolderType(kind) {
		return nil, folderError("排序模块无效")
	}
	if err := validateGroupFolder(tx, parent, kind); err != nil {
		return nil, err
	}
	query := `SELECT 'item', id FROM ` + folderItemTable(kind) + ` WHERE COALESCE(folder_id, '') = ?`
	args := []any{parent}
	if kind != "preset" {
		query += ` AND type = ?`
		args = append(args, kind)
	}
	if parent == "" {
		query += ` UNION ALL SELECT 'folder', id FROM group_folder WHERE type = ?`
		args = append(args, kind)
	}
	rows, err := tx.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []model.FolderOrderItem{}
	for rows.Next() {
		var item model.FolderOrderItem
		if err := rows.Scan(&item.Kind, &item.ID); err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

func writeFolderRank(tx *sql.Tx, entry model.FolderSortEntry) error {
	if !validFolderType(entry.Type) {
		return folderError("排序模块无效")
	}
	var result sql.Result
	var err error
	if entry.Kind == "folder" && entry.FolderID == "" {
		result, err = tx.Exec(`UPDATE group_folder SET sort_order = ? WHERE id = ? AND type = ?`, entry.SortOrder, entry.ID, entry.Type)
	} else if entry.Kind == "item" {
		query := `UPDATE ` + folderItemTable(entry.Type) + ` SET sort_order = ? WHERE id = ? AND COALESCE(folder_id, '') = ?`
		args := []any{entry.SortOrder, entry.ID, entry.FolderID}
		if entry.Type != "preset" {
			query += ` AND type = ?`
			args = append(args, entry.Type)
		}
		result, err = tx.Exec(query, args...)
	} else {
		return folderError("排序条目类型无效")
	}
	if err != nil {
		return err
	}
	count, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if count != 1 {
		return folderError("排序条目已变化，请刷新后重试")
	}
	return nil
}

// Reorder 校验完整同级集合后单事务写入，失败不留部分排序。
func (r *GroupFolderRepo) Reorder(kind, parent string, items []model.FolderOrderItem) error {
	r.db.folderMu.Lock()
	defer r.db.folderMu.Unlock()
	r.db.Lock()
	defer r.db.Unlock()
	tx, err := r.db.Conn.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	current, err := siblingOrder(tx, kind, parent)
	if err != nil {
		return err
	}
	if len(current) != len(items) {
		return folderError("目录内容已变化，请刷新后重新排序")
	}
	remaining := make(map[model.FolderOrderItem]bool, len(current))
	for _, item := range current {
		remaining[item] = true
	}
	for _, item := range items {
		if !remaining[item] {
			return folderError("排序条目重复或不属于当前目录")
		}
		delete(remaining, item)
	}
	for rank, item := range items {
		if err := writeFolderRank(tx, model.FolderSortEntry{FolderOrderItem: item, Type: kind, FolderID: parent, SortOrder: rank}); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// RestoreSortOrders 仅供备份还原指定记录，不影响未导入的同级条目。
func (r *GroupFolderRepo) RestoreSortOrders(entries []model.FolderSortEntry) error {
	r.db.folderMu.Lock()
	defer r.db.folderMu.Unlock()
	r.db.Lock()
	defer r.db.Unlock()
	tx, err := r.db.Conn.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, entry := range entries {
		if err := validateGroupFolder(tx, entry.FolderID, entry.Type); err != nil {
			return err
		}
		if err := writeFolderRank(tx, entry); err != nil {
			return err
		}
	}
	return tx.Commit()
}
