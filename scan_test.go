package main

import (
	"slices"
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
