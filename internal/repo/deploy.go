// Package repo deploy.go 提供部署表的数据库操作
// 包括部署记录的增删改查、部署子项操作、目标路径聚合
package repo

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/anthropic/airesourcemanager/internal/model"
)

// DeployRepo 部署数据仓库
type DeployRepo struct {
	db *DB
}

// NewDeployRepo 创建部署数据仓库实例
// 参数 db: 数据库连接
// 返回: DeployRepo 指针
func NewDeployRepo(db *DB) *DeployRepo {
	return &DeployRepo{db: db}
}

// SetPresetDeploymentScope stores the resource snapshot for one preset deployment.
func (r *DeployRepo) SetPresetDeploymentScope(deploymentID string, resourceIDs []string) error {
	if len(resourceIDs) == 0 {
		return fmt.Errorf("preset 部署范围不能为空")
	}
	encoded, err := json.Marshal(resourceIDs)
	if err != nil {
		return err
	}
	r.db.Lock()
	defer r.db.Unlock()
	_, err = r.db.Conn.Exec(`INSERT INTO preset_deployment_scope (deployment_id, resource_ids) VALUES (?, ?)
		ON CONFLICT(deployment_id) DO UPDATE SET resource_ids = excluded.resource_ids`, deploymentID, string(encoded))
	return err
}

// GetPresetDeploymentScope returns nil for legacy/full deployments and a slice for scoped deployments.
func (r *DeployRepo) GetPresetDeploymentScope(deploymentID string) ([]string, error) {
	r.db.RLock()
	defer r.db.RUnlock()
	var encoded string
	err := r.db.Conn.QueryRow(`SELECT resource_ids FROM preset_deployment_scope WHERE deployment_id = ?`, deploymentID).Scan(&encoded)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var ids []string
	if err := json.Unmarshal([]byte(encoded), &ids); err != nil {
		return nil, fmt.Errorf("解析 preset deployment 范围失败: %w", err)
	}
	if ids == nil {
		return nil, fmt.Errorf("preset deployment 范围不能为 null")
	}
	return ids, nil
}

// DeletePresetDeploymentScope restores dynamic full-scope behavior for this deployment.
func (r *DeployRepo) DeletePresetDeploymentScope(deploymentID string) error {
	r.db.Lock()
	defer r.db.Unlock()
	_, err := r.db.Conn.Exec(`DELETE FROM preset_deployment_scope WHERE deployment_id = ?`, deploymentID)
	return err
}

// InsertDeployment inserts a deployment record.
func (r *DeployRepo) InsertDeployment(d *model.Deployment) (string, error) {
	r.db.Lock()
	defer r.db.Unlock()

	_, err := r.db.Conn.Exec(
		`INSERT INTO deployment (id, group_id, resource_id, target_path, alias_id, deploy_type, track, created_at, preset_id)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		d.ID, d.GroupID, d.ResourceID, d.TargetPath, d.AliasID, d.DeployType, d.Track, d.CreatedAt, d.PresetID,
	)
	if err != nil {
		return "", fmt.Errorf("插入部署记录失败: %w", err)
	}
	return d.ID, nil
}

// InsertDeploymentItem 插入部署明细
// 参数 item: 部署明细实体
// 返回: 错误信息
func (r *DeployRepo) InsertDeploymentItem(item *model.DeploymentItem) error {
	r.db.Lock()
	defer r.db.Unlock()

	_, err := r.db.Conn.Exec(
		`INSERT INTO deployment_item (id, deployment_id, resource_id, link_path)
		 VALUES (?, ?, ?, ?)`,
		item.ID, item.DeploymentID, item.ResourceID, item.LinkPath,
	)
	if err != nil {
		return fmt.Errorf("插入部署明细失败: %w", err)
	}
	return nil
}

// GetDeploymentByID 根据 ID 查询部署记录
// 参数 id: 部署 UUID
// 返回: 部署实体指针、错误信息
func (r *DeployRepo) GetDeploymentByID(id string) (*model.Deployment, error) {
	r.db.RLock()
	defer r.db.RUnlock()

	d := &model.Deployment{}
	err := r.db.Conn.QueryRow(
		`SELECT id, group_id, resource_id, target_path, alias_id, deploy_type, track, created_at, preset_id
		 FROM deployment WHERE id = ?`, id,
	).Scan(&d.ID, &d.GroupID, &d.ResourceID, &d.TargetPath, &d.AliasID, &d.DeployType, &d.Track, &d.CreatedAt, &d.PresetID)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("查询部署记录失败: %w", err)
	}
	return d, nil
}

// UpdateDeploymentAliasID 更新 deployment 的 alias_id
func (r *DeployRepo) UpdateDeploymentAliasID(deploymentID, aliasID string) error {
	r.db.Lock()
	defer r.db.Unlock()
	_, err := r.db.Conn.Exec(
		`UPDATE deployment SET alias_id = ? WHERE id = ?`, aliasID, deploymentID,
	)
	return err
}

// ListDeployments 分页查询部署列表
// 参数 page: 页码
// 参数 pageSize: 每页数量
// 返回: 部署列表、总数、错误信息
func (r *DeployRepo) ListDeployments(page, pageSize int) ([]model.Deployment, int, error) {
	r.db.RLock()
	defer r.db.RUnlock()

	var total int
	if err := r.db.Conn.QueryRow(`SELECT COUNT(*) FROM deployment`).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("查询部署总数失败: %w", err)
	}

	offset := (page - 1) * pageSize
	rows, err := r.db.Conn.Query(
		`SELECT id, group_id, resource_id, target_path, alias_id, deploy_type, track, created_at, preset_id
		 FROM deployment ORDER BY created_at DESC LIMIT ? OFFSET ?`, pageSize, offset,
	)
	if err != nil {
		return nil, 0, fmt.Errorf("查询部署列表失败: %w", err)
	}
	defer rows.Close()

	var list []model.Deployment
	for rows.Next() {
		var d model.Deployment
		if err := rows.Scan(&d.ID, &d.GroupID, &d.ResourceID, &d.TargetPath, &d.AliasID, &d.DeployType, &d.Track, &d.CreatedAt, &d.PresetID); err != nil {
			return nil, 0, fmt.Errorf("扫描部署行失败: %w", err)
		}
		list = append(list, d)
	}
	if list == nil {
		list = []model.Deployment{}
	}
	return list, total, nil
}

// RemoveResourceFromDeployments removes target items and updates partial preset scopes atomically.
func (r *DeployRepo) RemoveResourceFromDeployments(resourceID, targetPath string) ([]string, error) {
	r.db.Lock()
	defer r.db.Unlock()
	tx, err := r.db.Conn.Begin()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	rows, err := tx.Query(`SELECT di.id, di.deployment_id FROM deployment_item di JOIN deployment d ON d.id = di.deployment_id WHERE di.resource_id = ? AND d.target_path = ?`, resourceID, targetPath)
	if err != nil {
		return nil, err
	}
	type entry struct{ itemID, deploymentID string }
	var entries []entry
	for rows.Next() {
		var e entry
		if err := rows.Scan(&e.itemID, &e.deploymentID); err != nil {
			rows.Close()
			return nil, err
		}
		entries = append(entries, e)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, err
	}
	rows.Close()
	affected := map[string]bool{}
	for _, e := range entries {
		affected[e.deploymentID] = true
		if _, err := tx.Exec(`DELETE FROM deployment_item WHERE id = ?`, e.itemID); err != nil {
			return nil, err
		}
	}
	var empty []string
	for id := range affected {
		var count int
		if err := tx.QueryRow(`SELECT COUNT(*) FROM deployment_item WHERE deployment_id = ?`, id).Scan(&count); err != nil {
			return nil, err
		}
		if count == 0 {
			if _, err := tx.Exec(`DELETE FROM deployment WHERE id = ?`, id); err != nil {
				return nil, err
			}
			empty = append(empty, id)
			continue
		}
		var encoded string
		err := tx.QueryRow(`SELECT resource_ids FROM preset_deployment_scope WHERE deployment_id = ?`, id).Scan(&encoded)
		if err == sql.ErrNoRows {
			continue
		}
		if err != nil {
			return nil, err
		}
		var ids []string
		if err := json.Unmarshal([]byte(encoded), &ids); err != nil {
			return nil, err
		}
		var remaining []string
		for _, rid := range ids {
			var exists int
			if err := tx.QueryRow(`SELECT COUNT(*) FROM deployment_item WHERE deployment_id = ? AND resource_id = ?`, id, rid).Scan(&exists); err != nil {
				return nil, err
			}
			if exists > 0 {
				remaining = append(remaining, rid)
			}
		}
		if len(remaining) == 0 {
			return nil, fmt.Errorf("partial preset deployment %s has no remaining scoped items", id)
		}
		updated, err := json.Marshal(remaining)
		if err != nil {
			return nil, err
		}
		if _, err := tx.Exec(`UPDATE preset_deployment_scope SET resource_ids = ? WHERE deployment_id = ?`, string(updated), id); err != nil {
			return nil, err
		}
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return empty, nil
}

// GetDeploymentItems 获取部署的所有明细
// 参数 deploymentID: 部署 ID
// 返回: 明细列表、错误信息
func (r *DeployRepo) GetDeploymentItems(deploymentID string) ([]model.DeploymentItem, error) {
	r.db.RLock()
	defer r.db.RUnlock()

	rows, err := r.db.Conn.Query(
		`SELECT id, deployment_id, resource_id, link_path
		 FROM deployment_item WHERE deployment_id = ?`, deploymentID,
	)
	if err != nil {
		return nil, fmt.Errorf("查询部署明细失败: %w", err)
	}
	defer rows.Close()

	var list []model.DeploymentItem
	for rows.Next() {
		var item model.DeploymentItem
		if err := rows.Scan(&item.ID, &item.DeploymentID, &item.ResourceID, &item.LinkPath); err != nil {
			return nil, fmt.Errorf("扫描部署明细行失败: %w", err)
		}
		list = append(list, item)
	}
	if list == nil {
		list = []model.DeploymentItem{}
	}
	return list, nil
}

// DeleteDeployment 删除部署记录及其级联明细和范围

// 参数 id: 部署 ID
// 返回: 错误信息
func (r *DeployRepo) DeleteDeployment(id string) error {
	r.db.Lock()
	defer r.db.Unlock()

	tx, err := r.db.Conn.Begin()
	if err != nil {
		return fmt.Errorf("开始事务失败: %w", err)
	}

	if _, err := tx.Exec("DELETE FROM deployment_item WHERE deployment_id = ?", id); err != nil {
		tx.Rollback()
		return fmt.Errorf("删除部署明细失败: %w", err)
	}
	if _, err := tx.Exec("DELETE FROM deployment WHERE id = ?", id); err != nil {
		tx.Rollback()
		return fmt.Errorf("删除部署记录失败: %w", err)
	}

	return tx.Commit()
}

// DeleteDeploymentItem 删除单条部署明细
// 参数 itemID: 明细 ID
// 返回: 错误信息
func (r *DeployRepo) DeleteDeploymentItem(itemID string) error {
	r.db.Lock()
	defer r.db.Unlock()

	_, err := r.db.Conn.Exec("DELETE FROM deployment_item WHERE id = ?", itemID)
	if err != nil {
		return fmt.Errorf("删除部署明细失败: %w", err)
	}
	return nil
}

// GetDeploymentsByTarget 按目标路径聚合查询所有部署
// 返回: target_path → []Deployment 映射、错误信息
func (r *DeployRepo) GetDeploymentsByTarget() (map[string][]model.Deployment, error) {
	r.db.RLock()
	defer r.db.RUnlock()

	rows, err := r.db.Conn.Query(
		`SELECT id, group_id, resource_id, target_path, alias_id, deploy_type, track, created_at, preset_id
		 FROM deployment ORDER BY target_path, created_at DESC`,
	)
	if err != nil {
		return nil, fmt.Errorf("查询部署失败: %w", err)
	}
	defer rows.Close()

	result := make(map[string][]model.Deployment)
	for rows.Next() {
		var d model.Deployment
		if err := rows.Scan(&d.ID, &d.GroupID, &d.ResourceID, &d.TargetPath, &d.AliasID, &d.DeployType, &d.Track, &d.CreatedAt, &d.PresetID); err != nil {
			return nil, fmt.Errorf("扫描部署行失败: %w", err)
		}
		result[d.TargetPath] = append(result[d.TargetPath], d)
	}
	return result, nil
}

// GetAllDeploymentItems 获取所有部署明细
// 返回: 明细列表、错误信息
func (r *DeployRepo) GetAllDeploymentItems() ([]model.DeploymentItem, error) {
	r.db.RLock()
	defer r.db.RUnlock()

	rows, err := r.db.Conn.Query(
		`SELECT id, deployment_id, resource_id, link_path FROM deployment_item`,
	)
	if err != nil {
		return nil, fmt.Errorf("查询所有部署明细失败: %w", err)
	}
	defer rows.Close()

	var list []model.DeploymentItem
	for rows.Next() {
		var item model.DeploymentItem
		if err := rows.Scan(&item.ID, &item.DeploymentID, &item.ResourceID, &item.LinkPath); err != nil {
			return nil, fmt.Errorf("扫描部署明细行失败: %w", err)
		}
		list = append(list, item)
	}
	if list == nil {
		list = []model.DeploymentItem{}
	}
	return list, nil
}

// GetDeploymentItemsByTargetPaths 获取指定目标路径集合下的部署明细
// targetPaths 为空时回退到全量查询
func (r *DeployRepo) GetDeploymentItemsByTargetPaths(targetPaths []string) ([]model.DeploymentItem, error) {
	if len(targetPaths) == 0 {
		return r.GetAllDeploymentItems()
	}
	r.db.RLock()
	defer r.db.RUnlock()

	// 构造 IN 占位符
	placeholders := make([]string, len(targetPaths))
	args := make([]interface{}, len(targetPaths))
	for i, p := range targetPaths {
		placeholders[i] = "?"
		args[i] = p
	}
	query := fmt.Sprintf(
		`SELECT di.id, di.deployment_id, di.resource_id, di.link_path
		 FROM deployment_item di
		 JOIN deployment d ON di.deployment_id = d.id
		 WHERE d.target_path IN (%s)`,
		strings.Join(placeholders, ","),
	)
	rows, err := r.db.Conn.Query(query, args...)
	if err != nil {
		return nil, fmt.Errorf("查询目标路径部署明细失败: %w", err)
	}
	defer rows.Close()

	var list []model.DeploymentItem
	for rows.Next() {
		var item model.DeploymentItem
		if err := rows.Scan(&item.ID, &item.DeploymentID, &item.ResourceID, &item.LinkPath); err != nil {
			return nil, fmt.Errorf("扫描部署明细行失败: %w", err)
		}
		list = append(list, item)
	}
	if list == nil {
		list = []model.DeploymentItem{}
	}
	return list, nil
}

// GetDeploymentItemByID 根据 ID 查询单条部署明细
// 参数 itemID: 明细 ID
// 返回: 明细实体指针、错误信息
func (r *DeployRepo) GetDeploymentItemByID(itemID string) (*model.DeploymentItem, error) {
	r.db.RLock()
	defer r.db.RUnlock()

	item := &model.DeploymentItem{}
	err := r.db.Conn.QueryRow(
		`SELECT id, deployment_id, resource_id, link_path
		 FROM deployment_item WHERE id = ?`, itemID,
	).Scan(&item.ID, &item.DeploymentID, &item.ResourceID, &item.LinkPath)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("查询部署明细失败: %w", err)
	}
	return item, nil
}

// GetDeploymentItemCount 查询部署下的明细数量
// 参数 deploymentID: 部署 ID
// 返回: 数量、错误信息
func (r *DeployRepo) GetDeploymentItemCount(deploymentID string) (int, error) {
	r.db.RLock()
	defer r.db.RUnlock()

	var count int
	err := r.db.Conn.QueryRow(
		`SELECT COUNT(*) FROM deployment_item WHERE deployment_id = ?`, deploymentID,
	).Scan(&count)
	if err != nil {
		return 0, fmt.Errorf("查询部署明细数量失败: %w", err)
	}
	return count, nil
}

// GetTrackDeploymentsByGroupID 查询分组的追踪部署
// 参数 groupID: 分组 ID
// 返回: 部署列表、错误信息
func (r *DeployRepo) GetTrackDeploymentsByGroupID(groupID string) ([]model.Deployment, error) {
	r.db.RLock()
	defer r.db.RUnlock()

	rows, err := r.db.Conn.Query(
		`SELECT id, group_id, resource_id, target_path, alias_id, deploy_type, track, created_at, preset_id
		 FROM deployment WHERE group_id = ? AND track = 1`, groupID,
	)
	if err != nil {
		return nil, fmt.Errorf("查询追踪部署失败: %w", err)
	}
	defer rows.Close()

	var list []model.Deployment
	for rows.Next() {
		var d model.Deployment
		if err := rows.Scan(&d.ID, &d.GroupID, &d.ResourceID, &d.TargetPath, &d.AliasID, &d.DeployType, &d.Track, &d.CreatedAt, &d.PresetID); err != nil {
			return nil, fmt.Errorf("扫描部署行失败: %w", err)
		}
		list = append(list, d)
	}
	return list, nil
}

// GetDeploymentItemsByResourceAndTarget 根据资源 ID 和目标路径查询部署明细
// 参数 resourceID: 资源 ID
// 参数 targetPath: 目标路径
// 返回: 明细列表、错误信息
func (r *DeployRepo) GetDeploymentItemsByResourceAndTarget(resourceID, targetPath string) ([]model.DeploymentItem, error) {
	r.db.RLock()
	defer r.db.RUnlock()

	rows, err := r.db.Conn.Query(
		`SELECT di.id, di.deployment_id, di.resource_id, di.link_path
		 FROM deployment_item di
		 JOIN deployment d ON di.deployment_id = d.id
		 WHERE di.resource_id = ? AND d.target_path = ?`, resourceID, targetPath,
	)
	if err != nil {
		return nil, fmt.Errorf("查询资源目标部署明细失败: %w", err)
	}
	defer rows.Close()

	var list []model.DeploymentItem
	for rows.Next() {
		var item model.DeploymentItem
		if err := rows.Scan(&item.ID, &item.DeploymentID, &item.ResourceID, &item.LinkPath); err != nil {
			return nil, fmt.Errorf("扫描部署明细行失败: %w", err)
		}
		list = append(list, item)
	}
	return list, nil
}

// GetDeploymentItemsByResourceID 根据资源 ID 查询相关部署明细
// 参数 resourceID: 资源 ID
// 返回: 明细列表、错误信息
func (r *DeployRepo) GetDeploymentItemsByResourceID(resourceID string) ([]model.DeploymentItem, error) {
	r.db.RLock()
	defer r.db.RUnlock()

	rows, err := r.db.Conn.Query(
		`SELECT id, deployment_id, resource_id, link_path
		 FROM deployment_item WHERE resource_id = ?`, resourceID,
	)
	if err != nil {
		return nil, fmt.Errorf("查询资源部署明细失败: %w", err)
	}
	defer rows.Close()

	var list []model.DeploymentItem
	for rows.Next() {
		var item model.DeploymentItem
		if err := rows.Scan(&item.ID, &item.DeploymentID, &item.ResourceID, &item.LinkPath); err != nil {
			return nil, fmt.Errorf("扫描部署明细行失败: %w", err)
		}
		list = append(list, item)
	}
	return list, nil
}

// ListDeploymentsByPreset 查询某 preset 下所有部署
// 参数 presetID: preset ID
// 返回: 部署列表、错误信息
func (r *DeployRepo) ListDeploymentsByPreset(presetID string) ([]model.Deployment, error) {
	r.db.RLock()
	defer r.db.RUnlock()

	rows, err := r.db.Conn.Query(
		`SELECT id, group_id, resource_id, target_path, alias_id, deploy_type, track, created_at, preset_id
		 FROM deployment WHERE preset_id = ?`, presetID,
	)
	if err != nil {
		return nil, fmt.Errorf("查询 preset 部署失败: %w", err)
	}
	defer rows.Close()

	var list []model.Deployment
	for rows.Next() {
		var d model.Deployment
		if err := rows.Scan(&d.ID, &d.GroupID, &d.ResourceID, &d.TargetPath, &d.AliasID, &d.DeployType, &d.Track, &d.CreatedAt, &d.PresetID); err != nil {
			return nil, fmt.Errorf("扫描 preset 部署行失败: %w", err)
		}
		list = append(list, d)
	}
	return list, nil
}
