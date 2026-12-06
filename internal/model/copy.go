package model

// CopyContainerReq 省略或 null resource_ids 保持全量；显式空数组复制空容器。
type CopyContainerReq struct {
	Name        *string  `json:"name"`
	ResourceIDs []string `json:"resource_ids"`
}
