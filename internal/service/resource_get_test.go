package service

import (
	"testing"

	"github.com/anthropic/airesourcemanager/internal/model"
)

func TestGetResourceIncludesAllPresetLinks(t *testing.T) {
	for _, resourceType := range []string{"skill", "mdconfig", "config", "prompt"} {
		t.Run(resourceType, func(t *testing.T) {
			_, presets, _, rr, dir := setupDeploySvc(t)
			resources := NewResourceService(rr, dir)
			resources.SetPresetRepo(presets)
			r := &model.Resource{ID: "resource", Name: resourceType, Type: resourceType, Path: "unused"}
			if err := rr.InsertResource(r); err != nil {
				t.Fatal(err)
			}
			for _, id := range []string{"first", "second"} {
				if err := presets.InsertPreset(&model.Preset{ID: id, Name: id}); err != nil {
					t.Fatal(err)
				}
				if err := presets.LinkResources(id, []string{r.ID}); err != nil {
					t.Fatal(err)
				}
			}
			got, err := resources.GetResource(r.ID)
			if err != nil {
				t.Fatal(err)
			}
			links := map[string]string{}
			for _, link := range got.PresetLinks {
				links[link.ID] = link.Name
			}
			if len(links) != 2 || links["first"] != "first" || links["second"] != "second" {
				t.Fatalf("incomplete Preset links: %#v", got.PresetLinks)
			}
			for _, id := range []string{"first", "second"} {
				if err := presets.UnlinkResources(id, []string{r.ID}); err != nil {
					t.Fatal(err)
				}
			}
			got, err = resources.GetResource(r.ID)
			if err != nil || len(got.PresetLinks) != 0 {
				t.Fatalf("unlinked resource retained links: %#v, %v", got, err)
			}
		})
	}
}
