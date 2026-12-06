package service

import (
	"fmt"

	"github.com/anthropic/airesourcemanager/internal/repo"
)

// GroupFolderService 删除内部组时复用现有服务，保留资源/部署的清理语义。
type GroupFolderService struct {
	folders *repo.GroupFolderRepo
	groups  *GroupService
	presets *PresetService
}

func NewGroupFolderService(folders *repo.GroupFolderRepo, groups *GroupService, presets *PresetService) *GroupFolderService {
	return &GroupFolderService{folders: folders, groups: groups, presets: presets}
}

func (s *GroupFolderService) Delete(id string, confirmedIDs []string) error {
	return s.folders.DeleteConfirmed(id, confirmedIDs, func(kind, memberID string) error {
		if kind == "preset" {
			if s.presets == nil {
				return fmt.Errorf("Preset 删除服务不可用")
			}
			return s.presets.DeletePreset(memberID)
		}
		if s.groups == nil {
			return fmt.Errorf("分组删除服务不可用")
		}
		return s.groups.DeleteGroup(memberID)
	})
}
