package service

import (
	"github.com/anthropic/airesourcemanager/internal/model"
	"strings"
)

func containerCopyName(source string, req model.CopyContainerReq) (string, error) {
	if req.Name == nil {
		return source + "-copy", nil
	}
	name := strings.TrimSpace(*req.Name)
	if name == "" {
		return "", model.NewBizError(model.ErrParamValidation, "name 不能为空")
	}
	return name, nil
}

// selectCopyIDs 先完整校验输入，再允许调用方准备任何副本文件。
func selectCopyIDs(available []string, requested []string) ([]string, error) {
	if requested == nil {
		return available, nil
	}
	allowed := make(map[string]bool, len(available))
	for _, id := range available {
		allowed[id] = true
	}
	seen := make(map[string]bool, len(requested))
	for _, id := range requested {
		if !allowed[id] {
			return nil, model.NewBizError(model.ErrParamValidation, "资源不属于来源容器或已失效: "+id)
		}
		if seen[id] {
			return nil, model.NewBizError(model.ErrParamValidation, "resource_ids 不能重复: "+id)
		}
		seen[id] = true
	}
	return requested, nil
}
