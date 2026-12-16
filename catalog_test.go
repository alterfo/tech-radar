package main

import (
	"strings"
	"testing"
)

func TestCatalogSlotsArePerEcosystem(t *testing.T) {
	seenID := map[string]bool{}
	used := map[string]map[string]bool{}
	for _, tech := range techs {
		if seenID[tech.ID] {
			t.Errorf("duplicate technology id %q", tech.ID)
		}
		seenID[tech.ID] = true
		labels := slotLabels[tech.Eco]
		if labels == nil {
			t.Errorf("%s: unknown ecosystem %q", tech.ID, tech.Eco)
			continue
		}
		if labels[tech.Slot] == "" {
			t.Errorf("%s: slot %q has no label for %s", tech.ID, tech.Slot, tech.Eco)
		}
		if used[tech.Eco] == nil {
			used[tech.Eco] = map[string]bool{}
		}
		used[tech.Eco][tech.Slot] = true
	}
	for eco, labels := range slotLabels {
		for slot := range labels {
			if !used[eco][slot] {
				t.Errorf("%s: slot %q has a label but no technologies", eco, slot)
			}
		}
	}
}

func TestCatalogBundlersAndMonorepo(t *testing.T) {
	labels := map[string]string{}
	for _, tech := range techs {
		labels[tech.ID] = tech.Slot
	}
	if labels["rspack"] != "bundler" || labels["turbopack"] != "bundler" {
		t.Errorf("bundlers = rspack:%q turbopack:%q", labels["rspack"], labels["turbopack"])
	}
	if labels["turbo"] != "monorepo" {
		t.Errorf("turbo slot = %q, want monorepo", labels["turbo"])
	}
}

func TestSpherePageShowsEcosystemAndCategory(t *testing.T) {
	base := &sphere{
		From: "2023-01-01",
		To:   "2026-01-01",
		Metrics: map[string][]metric{
			"UI kits": {{ID: "rspack", Label: "Rspack", Slot: "bundler", SlotLabel: "сборщик", Eco: "js"}},
		},
	}
	page := string(spherePage("UI kits", base))
	if !strings.Contains(page, "JS / TS") || !strings.Contains(page, "сборщик") {
		t.Errorf("sphere page misses ecosystem or category: %s", page)
	}
}
