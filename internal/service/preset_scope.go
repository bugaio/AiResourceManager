package service

import (
	"github.com/anthropic/airesourcemanager/internal/model"
)

// scopePresetResources filters the current preset snapshot by existing deployment scopes.
// A nil scope on any deployment preserves legacy dynamic full-scope behavior.
func (s *DeployService) scopePresetResources(presetID string, deployments []model.Deployment, byType map[string][]model.Resource) (map[string][]model.Resource, bool, error) {
	ids := map[string]bool{}
	for _, dep := range deployments {
		scope, err := s.deployRepo.GetPresetDeploymentScope(dep.ID)
		if err != nil {
			return nil, false, err
		}
		if scope == nil {
			return byType, true, nil
		}
		for _, id := range scope {
			ids[id] = true
		}
	}
	filtered := make(map[string][]model.Resource, len(byType))
	for typ, resources := range byType {
		for _, resource := range resources {
			if ids[resource.ID] {
				filtered[typ] = append(filtered[typ], resource)
			}
		}
	}
	return filtered, false, nil
}
