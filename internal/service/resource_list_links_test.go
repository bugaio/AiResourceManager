package service

import (
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"testing"

	"github.com/anthropic/airesourcemanager/internal/model"
	"github.com/anthropic/airesourcemanager/internal/repo"
)

func TestListResourcesPagedAssociationsAndFailure(t *testing.T) {
	db, err := repo.NewDB(filepath.Join(t.TempDir(), "links.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Conn.Close()
	if err := repo.RunMigrations(db); err != nil {
		t.Fatal(err)
	}
	rr, gr, pr := repo.NewResourceRepo(db), repo.NewGroupRepo(db), repo.NewPresetRepo(db)
	svc := NewResourceService(rr, t.TempDir())
	if empty, err := svc.ListResources("skill", "", "0", "", 1, 100, true); err != nil || len(empty.List) != 0 {
		t.Fatalf("empty strict list must not require Preset repo: %#v, %v", empty, err)
	}
	svc.SetPresetRepo(pr)
	for _, id := range []string{"first", "second"} {
		if err := gr.InsertGroup(&model.Group{ID: id, Name: id, Type: "skill"}); err != nil {
			t.Fatal(err)
		}
		if err := pr.InsertPreset(&model.Preset{ID: id, Name: id}); err != nil {
			t.Fatal(err)
		}
	}
	for i := 0; i < 105; i++ {
		id := fmt.Sprintf("resource-%03d", i)
		if err := rr.InsertResource(&model.Resource{ID: id, Name: id, Type: "skill", Path: id}); err != nil {
			t.Fatal(err)
		}
		for _, group := range []string{"first", "second"} {
			if err := rr.InsertGroupResource(group, id); err != nil {
				t.Fatal(err)
			}
			if err := pr.LinkResources(group, []string{id}); err != nil {
				t.Fatal(err)
			}
		}
	}
	seen := make(map[string]bool)
	for page := 1; page <= 2; page++ {
		result, err := svc.ListResources("skill", "", "first", "", page, 100, true)
		if err != nil {
			t.Fatal(err)
		}
		if result.Total != 105 {
			t.Fatalf("total: %d", result.Total)
		}
		for _, resource := range result.List {
			if seen[resource.ID] {
				t.Fatalf("duplicate page member: %s", resource.ID)
			}
			seen[resource.ID] = true
			if len(resource.GroupLinks) != 2 || len(resource.PresetLinks) != 2 {
				t.Fatalf("incomplete links: %#v", resource)
			}
		}
	}
	if len(seen) != 105 {
		t.Fatalf("missing members: %d", len(seen))
	}
	got, err := svc.GetResource("resource-000")
	if err != nil || len(got.GroupLinks) != 2 || len(got.PresetLinks) != 2 {
		t.Fatalf("detail lost associations: %#v, %v", got, err)
	}
	if err := rr.InsertResource(&model.Resource{ID: "empty", Name: "empty", Type: "skill", Path: "empty"}); err != nil {
		t.Fatal(err)
	}
	withoutPreset := NewResourceService(rr, t.TempDir())
	unknown, err := withoutPreset.GetResource("empty")
	if err != nil || unknown.GroupLinks == nil || unknown.PresetLinks != nil {
		t.Fatalf("optional Preset dependency must remain unknown rather than fake empty: %#v, %v", unknown, err)
	}
	empty, err := svc.GetResource("empty")
	if err != nil || empty.GroupLinks == nil || empty.PresetLinks == nil {
		t.Fatalf("queried empty links must be arrays: %#v, %v", empty, err)
	}
	payload, err := json.Marshal(empty)
	if err != nil {
		t.Fatal(err)
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(payload, &fields); err != nil {
		t.Fatal(err)
	}
	if string(fields["group_links"]) != "[]" || string(fields["preset_links"]) != "[]" {
		t.Fatalf("empty detail JSON must explicitly contain arrays: %s", payload)
	}
	emptyList, err := svc.ListResources("skill", "empty", "0", "", 1, 100, true)
	if err != nil || len(emptyList.List) != 1 || emptyList.List[0].GroupLinks == nil || emptyList.List[0].PresetLinks == nil {
		t.Fatalf("empty strict list links must be arrays: %#v, %v", emptyList, err)
	}
	if _, err := db.Conn.Exec(`ALTER TABLE "group" RENAME TO unavailable_group`); err != nil {
		t.Fatal(err)
	}
	ordinaryWithoutGroups, ordinaryErr := svc.ListResources("skill", "", "first", "", 1, 100)
	if ordinaryErr != nil || len(ordinaryWithoutGroups.List) != 100 {
		t.Fatalf("ordinary listing must not query group links: %#v, %v", ordinaryWithoutGroups, ordinaryErr)
	}
	if _, err := svc.GetResource("resource-000"); err == nil {
		t.Fatal("detail group query failure must block response")
	}
	_, groupErr := svc.ListResources("skill", "", "first", "", 1, 100, true)
	var groupBusiness *model.BizError
	if !errors.As(groupErr, &groupBusiness) || groupBusiness.Code != model.ErrSystemDB {
		t.Fatalf("group association failure must block response: %v", groupErr)
	}
	if _, err := db.Conn.Exec(`ALTER TABLE unavailable_group RENAME TO "group"`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Conn.Exec("DROP TABLE preset_resource"); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.GetResource("resource-000"); err == nil {
		t.Fatal("detail Preset query failure must block response")
	}
	ordinary, err := svc.ListResources("skill", "", "first", "", 1, 100)
	if err != nil || len(ordinary.List) != 100 || len(ordinary.List[0].GroupLinks) != 0 {
		t.Fatalf("ordinary listing must retain legacy behavior: %#v, %v", ordinary, err)
	}
	_, err = svc.ListResources("skill", "", "first", "", 1, 100, true)
	var business *model.BizError
	if !errors.As(err, &business) || business.Code != model.ErrSystemDB {
		t.Fatalf("association failure must block response: %v", err)
	}
}
