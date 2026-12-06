package handler

import (
	"bytes"
	"encoding/json"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"github.com/anthropic/airesourcemanager/internal/model"
	"github.com/anthropic/airesourcemanager/internal/repo"
	"github.com/anthropic/airesourcemanager/internal/service"
	"github.com/gin-gonic/gin"
)

func TestGroupFolderRoutes(t *testing.T) {
	db, err := repo.NewDB(filepath.Join(t.TempDir(), "routes.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := repo.RunMigrations(db); err != nil {
		t.Fatal(err)
	}
	groups := repo.NewGroupRepo(db)
	if err := groups.InsertGroup(&model.Group{ID: "g", Name: "g", Type: "skill"}); err != nil {
		t.Fatal(err)
	}
	router := gin.New()
	folders := repo.NewGroupFolderRepo(groups)
	RegisterGroupFolderRoutes(router.Group("/api/v1"), folders, service.NewGroupFolderService(folders, nil, nil))
	call := func(method, path, body string) struct {
		Code int
		Data json.RawMessage
	} {
		t.Helper()
		w := httptest.NewRecorder()
		req := httptest.NewRequest(method, "/api/v1/group-folders"+path, bytes.NewBufferString(body))
		req.Header.Set("Content-Type", "application/json")
		router.ServeHTTP(w, req)
		var response struct {
			Code int
			Data json.RawMessage
		}
		if err := json.Unmarshal(w.Body.Bytes(), &response); err != nil {
			t.Fatalf("%s: %s", path, w.Body.String())
		}
		return response
	}
	response := call("POST", "", `{"name":"folder","type":"skill"}`)
	if response.Code != 0 {
		t.Fatal("创建失败")
	}
	var f model.GroupFolder
	if err := json.Unmarshal(response.Data, &f); err != nil {
		t.Fatal(err)
	}
	if call("PUT", "/move/skill/g", `{"folder_id":"`+f.ID+`"}`).Code != 0 {
		t.Fatal("移动路由失败")
	}
	for _, body := range []string{`{}`, `{"folder_id":null}`, `{"folder_id":"missing"}`} {
		if call("PUT", "/move/skill/g", body).Code == 0 {
			t.Fatal("应拒绝无效移动参数")
		}
	}
	if call("POST", "/"+f.ID+"/release", `{"folder_id":""}`).Code != 0 {
		t.Fatal("释放路由失败")
	}
	g, err := groups.GetGroupByID("g")
	if err != nil || g.FolderID != "" {
		t.Fatalf("归属未还原: %+v %v", g, err)
	}
}
