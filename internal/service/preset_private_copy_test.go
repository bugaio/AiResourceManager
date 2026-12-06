package service

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/anthropic/airesourcemanager/internal/model"
)

func TestPresetPrivateCopy(t *testing.T) {
	for _, typ := range []string{"skill", "mdconfig", "config", "prompt"} {
		t.Run(typ, func(t *testing.T) {
			deploy, presets, _, resources, base := setupDeploySvc(t)
			rs := NewResourceService(resources, base)
			rs.SetPresetRepo(presets)
			svc := NewPresetService(presets, resources, rs, deploy, nil, nil)
			for _, id := range []string{"source", "target"} {
				if err := presets.InsertPreset(&model.Preset{ID: id, Name: id}); err != nil {
					t.Fatal(err)
				}
			}
			source, err := svc.CreatePrivateResource("source", &model.CreateResourceReq{Type: typ, Name: "示例", Description: "中文描述"})
			if err != nil {
				t.Fatal(err)
			}
			path := source.Path
			body := []byte("非空中文内容\n")
			if typ == "config" {
				body = []byte(`{"private":{"value":"中文"}}`)
			}
			if typ == "skill" {
				path = filepath.Join(path, "SKILL.md")
				if err := os.MkdirAll(filepath.Join(source.Path, "nested"), 0755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(source.Path, "nested", "run.sh"), []byte("#!/bin/sh\nexit 0\n"), 0755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(source.Path, "nested", "asset.bin"), []byte{0, 255, 1, 128}, 0644); err != nil {
					t.Fatal(err)
				}
				if err := os.Symlink(t.TempDir(), filepath.Join(source.Path, "outside")); err != nil {
					t.Fatal(err)
				}
			}
			if err := os.WriteFile(path, body, 0644); err != nil {
				t.Fatal(err)
			}
			req := &model.CreateResourceReq{Type: typ, Name: source.Name, SourceResourceID: source.ID}
			copied, err := svc.CreatePrivateResource("target", req)
			if err != nil {
				t.Fatal(err)
			}
			if copied.ID == source.ID || copied.Path == source.Path || copied.OwnerPresetID == nil || *copied.OwnerPresetID != "target" || copied.Description != source.Description {
				t.Fatalf("复制身份、归属或元数据错误: %+v", copied)
			}
			listed, err := svc.ListPresetResources("target")
			if err != nil || len(listed) != 1 || readPrivateCopySource(listed[0].Metadata) != (privateCopySource{ResourceID: source.ID, PresetID: "source"}) {
				t.Fatalf("持久化来源未随资源列表返回: %+v, %v", listed, err)
			}
			copyPath := copied.Path
			if typ == "skill" {
				copyPath = filepath.Join(copyPath, "SKILL.md")
				for _, rel := range []string{"nested/run.sh", "nested/asset.bin"} {
					a, err := os.ReadFile(filepath.Join(source.Path, rel))
					if err != nil {
						t.Fatal(err)
					}
					b, err := os.ReadFile(filepath.Join(copied.Path, rel))
					if err != nil {
						t.Fatal(err)
					}
					if !bytes.Equal(a, b) {
						t.Fatalf("文件字节不同: %s", rel)
					}
				}
				info, err := os.Stat(filepath.Join(copied.Path, "nested", "run.sh"))
				if err != nil {
					t.Fatal(err)
				}
				if info.Mode().Perm() != 0755 {
					t.Fatalf("脚本权限丢失: %v", info.Mode())
				}
				if _, err := os.Lstat(filepath.Join(copied.Path, "outside")); !os.IsNotExist(err) {
					t.Fatal("不应复制符号链接")
				}
			}
			got, err := os.ReadFile(copyPath)
			if err != nil || !bytes.Equal(got, body) {
				t.Fatalf("未完整复制内容: %q, %v", got, err)
			}
			if err := os.WriteFile(copyPath, []byte("目标修改"), 0644); err != nil {
				t.Fatal(err)
			}
			got, err = os.ReadFile(path)
			if err != nil || !bytes.Equal(got, body) {
				t.Fatal("修改目标影响了来源")
			}
			if _, err := svc.CreatePrivateResource("target", req); err == nil {
				t.Fatal("重名复制必须失败")
			}
			targetName, sourceName := "目标已改名", "来源已改名"
			if _, err := rs.UpdateResource(copied.ID, &model.UpdateResourceReq{Name: &targetName}); err != nil {
				t.Fatal(err)
			}
			if _, err := rs.UpdateResource(source.ID, &model.UpdateResourceReq{Name: &sourceName}); err != nil {
				t.Fatal(err)
			}
			if _, err := svc.CreatePrivateResource("target", req); err == nil || !strings.Contains(err.Error(), "已复制") {
				t.Fatalf("改名/编辑后仍应按来源身份阻止重复复制: %v", err)
			}
			if err := svc.DeletePrivateResource("target", copied.ID); err != nil {
				t.Fatal(err)
			}
			recopied, err := svc.CreatePrivateResource("target", req)
			if err != nil {
				t.Fatalf("删除目标副本后应可重新复制: %v", err)
			}
			copyPath = recopied.Path
			if typ == "skill" {
				copyPath = filepath.Join(copyPath, "SKILL.md")
			}
			if err := os.WriteFile(copyPath, []byte("目标修改"), 0644); err != nil {
				t.Fatal(err)
			}
			if _, err := svc.CreatePrivateResource("source", req); err == nil {
				t.Fatal("不能复制目标自己的私有资源")
			}
			if _, err := svc.CreatePrivateResource("missing", req); err == nil {
				t.Fatal("目标不存在必须失败")
			}
			global, err := rs.CreateResource(&model.CreateResourceReq{Type: typ, Name: "global"})
			if err != nil {
				t.Fatal(err)
			}
			if _, err := svc.CreatePrivateResource("target", &model.CreateResourceReq{Type: typ, Name: "global", SourceResourceID: global.ID}); err == nil {
				t.Fatal("不能通过私有复制入口复制全局资源")
			}
			if err := svc.DeletePreset("source"); err != nil {
				t.Fatal(err)
			}
			got, err = os.ReadFile(copyPath)
			if err != nil || string(got) != "目标修改" {
				t.Fatal("删除来源 preset 影响了目标")
			}
			if _, err := svc.CreatePrivateResource("target", req); err == nil {
				t.Fatal("失效来源必须失败")
			}
		})
	}
}

func TestPresetPrivateCopyConfigConflicts(t *testing.T) {
	deploy, presets, _, resources, base := setupDeploySvc(t)
	rs := NewResourceService(resources, base)
	rs.SetPresetRepo(presets)
	svc := NewPresetService(presets, resources, rs, deploy, nil, nil)
	for _, id := range []string{"a", "b", "target"} {
		if err := presets.InsertPreset(&model.Preset{ID: id, Name: id}); err != nil {
			t.Fatal(err)
		}
	}
	a := createConfigResource(t, resources, base, "a", "a", `{"nested":{"key":1}}`)
	b := createConfigResource(t, resources, base, "b", "b", `{"nested":{"key":2}}`)
	conf, err := svc.CheckPresetConfigConflicts("target", []string{a.ID, b.ID})
	if err != nil || !conf.HasConflict {
		t.Fatalf("本批候选互冲突未拦截: %+v, %v", conf, err)
	}
	if _, err := svc.CreatePrivateResource("target", &model.CreateResourceReq{Type: "config", Name: a.Name, SourceResourceID: a.ID}); err != nil {
		t.Fatal(err)
	}
	before, _ := presets.ListPrivateResourceIDs("target")
	if _, err := svc.CreatePrivateResource("target", &model.CreateResourceReq{Type: "config", Name: b.Name, SourceResourceID: b.ID}); err == nil {
		t.Fatal("与目标已有 config 冲突必须失败")
	}
	after, _ := presets.ListPrivateResourceIDs("target")
	if len(before) != len(after) {
		t.Fatal("冲突失败留下了资源记录")
	}
	conf, err = svc.CheckPresetConfigConflicts("target", after)
	if err != nil || conf.HasConflict {
		t.Fatalf("编辑时不能与自身冲突: %+v, %v", conf, err)
	}
}
