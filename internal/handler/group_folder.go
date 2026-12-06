package handler

import (
	"github.com/anthropic/airesourcemanager/internal/model"
	"github.com/anthropic/airesourcemanager/internal/repo"
	"github.com/anthropic/airesourcemanager/internal/service"
	"github.com/gin-gonic/gin"
)

// RegisterGroupFolderRoutes 移动/释放仅更新分类，确认删除则调用现有删除服务。
func RegisterGroupFolderRoutes(group *gin.RouterGroup, folders *repo.GroupFolderRepo, deletion *service.GroupFolderService) {
	r := group.Group("/group-folders")
	r.GET("", func(c *gin.Context) {
		list, err := folders.List(c.Query("type"))
		if err != nil {
			handleBizError(c, err)
			return
		}
		Success(c, list)
	})
	save := func(c *gin.Context) {
		var req struct {
			Name string `json:"name"`
			Type string `json:"type"`
		}
		if err := c.ShouldBindJSON(&req); err != nil {
			Error(c, model.ErrParamValidation, "参数无效")
			return
		}
		folder, err := folders.Save(c.Param("id"), req.Name, req.Type)
		if err != nil {
			handleBizError(c, err)
			return
		}
		Success(c, folder)
	}
	r.PUT("/order/:type", func(c *gin.Context) {
		var req struct {
			FolderID *string                  `json:"folder_id"`
			Items    *[]model.FolderOrderItem `json:"items"`
		}
		if err := c.ShouldBindJSON(&req); err != nil || req.FolderID == nil || req.Items == nil {
			Error(c, model.ErrParamValidation, "请选择完整同级排序列表")
			return
		}
		if err := folders.Reorder(c.Param("type"), *req.FolderID, *req.Items); err != nil {
			handleBizError(c, err)
			return
		}
		Success(c, nil)
	})
	r.POST("", save)
	r.PUT("/:id", save)
	r.GET("/:id/delete-preview", func(c *gin.Context) {
		contents, err := folders.Contents(c.Param("id"))
		if err != nil {
			handleBizError(c, err)
			return
		}
		Success(c, contents)
	})
	r.DELETE("/:id", func(c *gin.Context) {
		var req struct {
			GroupIDs []string `json:"group_ids"`
		}
		if c.Request.ContentLength > 0 {
			if err := c.ShouldBindJSON(&req); err != nil {
				Error(c, model.ErrParamValidation, "确认参数无效")
				return
			}
		}
		if err := deletion.Delete(c.Param("id"), req.GroupIDs); err != nil {
			handleBizError(c, err)
			return
		}
		Success(c, nil)
	})
	r.POST("/:id/release", func(c *gin.Context) {
		var req struct {
			FolderID *string `json:"folder_id"`
		}
		if err := c.ShouldBindJSON(&req); err != nil || req.FolderID == nil {
			Error(c, model.ErrParamValidation, "请选择目标目录")
			return
		}
		if err := folders.Remove(c.Param("id"), *req.FolderID, true); err != nil {
			handleBizError(c, err)
			return
		}
		Success(c, nil)
	})
	r.PUT("/move/:type/:id", func(c *gin.Context) {
		var req struct {
			FolderID *string `json:"folder_id"`
		}
		if err := c.ShouldBindJSON(&req); err != nil || req.FolderID == nil {
			Error(c, model.ErrParamValidation, "请选择目标目录")
			return
		}
		if err := folders.Move(c.Param("type"), c.Param("id"), *req.FolderID); err != nil {
			handleBizError(c, err)
			return
		}
		Success(c, nil)
	})
}
