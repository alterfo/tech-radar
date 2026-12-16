package main

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestParseManifestJSON(t *testing.T) {
	body := []byte(`{
		"name": "@scope/app",
		"dependencies": {"react": "^19.0.0", "@mui/material": "^6.0.0"},
		"devDependencies": {"vite": "^6.0.0", "typescript": "^5.7.0"},
		"packageManager": "pnpm@9.15.0"
	}`)
	name, deps := parseManifest("json", body)
	if name != "@scope/app" {
		t.Fatalf("name = %q", name)
	}
	for _, want := range []string{"react", "@mui/material", "vite", "typescript", "pnpm"} {
		if !slices.Contains(deps, want) {
			t.Errorf("missing dependency %q in %v", want, deps)
		}
	}
}

func TestParseManifestGoAndCargo(t *testing.T) {
	gomod := []byte("module github.com/alterfo/tech-radar\n\ngo 1.26\n\nrequire (\n\tgithub.com/spf13/cobra v1.8.1\n)\n")
	if name, deps := parseManifest("gomod", gomod); name != "tech-radar" || !slices.Contains(deps, "cobra") {
		t.Fatalf("gomod = %q %v", name, deps)
	}
	cargo := []byte("[package]\nname = \"demo\"\n\n[dependencies]\nserde = \"1\"\ntokio = { version = \"1\" }\n")
	_, deps := parseManifest("cargo", cargo)
	for _, want := range []string{"serde", "tokio", "__build:cargo"} {
		if !slices.Contains(deps, want) {
			t.Errorf("cargo missing %q in %v", want, deps)
		}
	}
}

func TestNormalizeImport(t *testing.T) {
	cases := []struct{ spec, eco, want string }{
		{"react", "js", "react"},
		{"@mui/material/Button", "js", "@mui/material"},
		{"react-dom/client", "js", "react-dom"},
		{"./local", "js", ""},
		{"node:fs", "js", "node:fs"},
		{"github.com/spf13/cobra", "go", "github.com/spf13/cobra"},
		{"serde::Serialize", "rust", "serde"},
	}
	for _, c := range cases {
		if got := normalizeImport(c.spec, c.eco); got != c.want {
			t.Errorf("normalizeImport(%q, %q) = %q, want %q", c.spec, c.eco, got, c.want)
		}
	}
}

func TestExtractImportsJS(t *testing.T) {
	body := `import react from "react";
import { Button } from "@mui/material";
const fs = require("node:fs");
import local from "./local";
export { x } from "rxjs";
`
	got := extractImports("js", body)
	for _, want := range []string{"react", "@mui/material", "node:fs", "rxjs"} {
		if !slices.Contains(got, want) {
			t.Errorf("missing %q in %v", want, got)
		}
	}
	if slices.Contains(got, "./local") {
		t.Errorf("relative import leaked: %v", got)
	}
}

func TestPickSourceFilesSkipsVendor(t *testing.T) {
	paths := []string{
		"packages/ui/src/Button.ts",
		"packages/ui/src/index.ts",
		"packages/ui/src/theme.ts",
		"packages/ui/src/utils.ts",
		"packages/ui/src/hooks.ts",
		"packages/ui/src/api.ts",
		"packages/ui/src/store.ts",
		"node_modules/react/index.js",
		"dist/bundle.js",
		"vite.config.ts",
		"packages/ui/src/Button.test.ts",
		"README.md",
	}
	got := pickSourceFiles(paths, 12)
	for _, p := range got {
		if slices.Contains([]string{"node_modules/react/index.js", "dist/bundle.js", "vite.config.ts", "README.md"}, p) {
			t.Errorf("picked excluded path %q", p)
		}
	}
	if len(got) == 0 {
		t.Fatal("no files picked")
	}
}

func TestDiffSpheres(t *testing.T) {
	old := &sphere{Metrics: map[string][]metric{
		"UI kits": {{ID: "react", Label: "React", End: 40, Denom: 20}, {ID: "vue", Label: "Vue", End: 10, ImpEnd: 20, Denom: 20}},
	}}
	cur := &sphere{Metrics: map[string][]metric{
		"UI kits": {{ID: "react", Label: "React", End: 30, Denom: 20}, {ID: "vue", Label: "Vue", End: 10, ImpEnd: 25, Denom: 20}, {ID: "svelte", Label: "Svelte", End: 5, Denom: 20}},
	}}
	rows := diffSpheres(old, cur)
	if len(rows) != 2 {
		t.Fatalf("rows = %d, want 2: %+v", len(rows), rows)
	}
	if rows[0].ID != "react" || rows[0].Delta != -10 {
		t.Errorf("first row = %+v, want react -10", rows[0])
	}
	if rows[1].ID != "vue" || rows[1].ImpNow != 25 || rows[1].Denom != 20 {
		t.Errorf("second row = %+v, want vue code 25 denom 20", rows[1])
	}
}

func TestBadgeAndCSV(t *testing.T) {
	svg := string(badgeSVG("radar ui kits", "6 risk / 4 gap", "#f85149"))
	if !strings.Contains(svg, "radar ui kits") || !strings.Contains(svg, "<svg") {
		t.Fatalf("badge = %q", svg)
	}
	res := scanResult{Sphere: "UI kits", Rows: []verdictRow{{Label: "React", Eco: "js", Verdict: "risk", Start: 40, End: 30, Growth: -10, ImpFiles: 12}}}
	var buf strings.Builder
	writeCSV(&buf, res)
	lines := strings.Split(strings.TrimSpace(buf.String()), "\n")
	if len(lines) != 2 || !strings.Contains(lines[0], "code_growth") || !strings.Contains(lines[1], "React") {
		t.Fatalf("csv = %q", buf.String())
	}
}

func TestSphereSlugRoundTrip(t *testing.T) {
	cfg := config{Collections: []collection{{Name: "Data and ML"}, {Name: "UI kits"}}}
	base := &sphere{Metrics: map[string][]metric{"Data and ML": {}}}
	for _, name := range []string{"Data and ML", "UI kits"} {
		slug := sphereSlug(name)
		if got := sphereFromSlug(base, cfg, slug); got != name {
			t.Errorf("slug %q -> %q, want %q", slug, got, name)
		}
	}
}

func TestTokenFromFile(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "token")
	os.WriteFile(p, []byte("# comment\nGITHUB_TOKEN=\"abc123\"\n"), 0o600)
	if got := tokenFromFile(p); got != "abc123" {
		t.Fatalf("token = %q, want abc123", got)
	}
	if got := tokenFromFile(filepath.Join(dir, "missing")); got != "" {
		t.Fatalf("missing file token = %q, want empty", got)
	}
}

func TestClassify(t *testing.T) {
	repl := &metric{ID: "vitest", Label: "Vitest", Growth: 20}
	cases := []struct {
		name string
		m    metric
		want string
	}{
		{"standard", metric{End: 70, Growth: 1}, "standard"},
		{"removed with replacement", metric{End: 20, Growth: -8, ImpDenom: 20, ImpGrowth: -10}, "removed"},
		{"removed by manifests only", metric{End: 20, Growth: -14}, "removed"},
		{"majority falling is removed", metric{End: 75, Growth: -25}, "removed"},
		{"removed at the threshold", metric{End: 75, Growth: -5}, "removed"},
		{"fading, manifests hold", metric{End: 40, Growth: -1, ImpDenom: 20, ImpGrowth: -9}, "fading"},
		{"rising", metric{End: 20, Growth: 9}, "rising"},
		{"niche", metric{End: 20, Growth: 1}, "niche"},
	}
	for _, c := range cases {
		got, action := classify(c.m, repl)
		if got != c.want {
			t.Errorf("%s: state = %q, want %q", c.name, got, c.want)
		}
		if action == "" {
			t.Errorf("%s: empty action", c.name)
		}
	}
	if st, _ := classify(metric{End: 20, Growth: -8, ImpDenom: 20, ImpGrowth: -10}, repl); st != "removed" {
		t.Errorf("state = %q", st)
	}
	if st, _ := classify(metric{End: 20, Growth: -8}, nil); st != "removed" {
		t.Errorf("removed without replacement = %q", st)
	}
}
