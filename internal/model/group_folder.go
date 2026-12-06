package model

import "time"

// GroupFolder 是五个模块各自独立的单层分类，不是磁盘目录。
type GroupFolderMember struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type GroupFolderContents struct {
	Folder GroupFolder         `json:"folder"`
	Groups []GroupFolderMember `json:"groups"`
}

type FolderOrderItem struct {
	Kind string `json:"kind"`
	ID   string `json:"id"`
}

// FolderSortEntry 备份还原时携带实际归属，防止改动其他模块/目录的排序。
type FolderSortEntry struct {
	FolderOrderItem
	Type      string
	FolderID  string
	SortOrder int
}

type GroupFolder struct {
	SortOrder int       `json:"sort_order"`
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	Type      string    `json:"type"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}
