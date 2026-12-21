package main

import "testing"

func TestReviewRejectsReferencedFileMounts(t *testing.T) {
	for _, kind := range []string{"secrets", "configs"} {
		t.Run(kind, func(t *testing.T) {
			service := map[string]any{"image": "example"}
			model := map[string]any{
				"services": map[string]any{"web": map[string]any{}, "api": service},
				kind:       map[string]any{"settings": map[string]any{"file": "/checkout/settings"}},
			}
			if err := validateComposeStructure(model, projectConfig{}, "review", "demo"); err != nil {
				t.Fatal("unused declaration rejected", err)
			}
			service[kind] = []any{map[string]any{"source": "settings", "target": "custom-name"}}
			if err := validateComposeStructure(model, projectConfig{}, "review", "demo"); err == nil {
				t.Fatal("accepted a host file in review")
			}
			if err := validateComposeStructure(model, projectConfig{}, "live", "demo"); err != nil {
				t.Fatal("live file mount rejected", err)
			}
		})
	}
}
