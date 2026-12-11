package main

import (
	"os"
	"regexp"
	"strings"
	"testing"
)

var (
	reColorLiteral = regexp.MustCompile(`(?i)#[0-9a-f]{3,8}\b|\brgba?\(|\bhsla?\(|\boklch\(`)
	reVarUse       = regexp.MustCompile(`var\((--[a-z0-9-]+)`)
	reVarDef       = regexp.MustCompile(`(?m)^\s*(--[a-z0-9-]+)\s*:`)
	rePx           = regexp.MustCompile(`(\d+(?:\.\d+)?)px`)
	reRem          = regexp.MustCompile(`(\d+(?:\.\d+)?)rem`)
	reDecl         = regexp.MustCompile(`(?m)^\s*([a-z-]+)\s*:\s*([^;]+);`)
)

var (
	reSpacingDecl = regexp.MustCompile("^(margin|margin-top|margin-right|margin-bottom|margin-left|padding|padding-top|padding-right|padding-bottom|padding-left|gap|row-gap|column-gap|top|right|bottom|left)$")
	reSizeDecl    = regexp.MustCompile("^(width|height|max-width|max-height|min-width|min-height|flex|grid-template-columns|background-position|background-size)$")
	reSpaceToken  = regexp.MustCompile(`var\(--space-[0-9]+\)`)
)

func readAsset(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	return string(b)
}

func TestComponentsUseTokensOnly(t *testing.T) {
	css := readAsset(t, "web/components.css")
	if m := reColorLiteral.FindString(css); m != "" {
		t.Errorf("components.css carries a raw colour %q; use a semantic token", m)
	}
	if strings.Contains(css, "/*") {
		t.Error("components.css carries comments; the component layer documents itself by its declarations")
	}
	for _, m := range rePx.FindAllStringSubmatch(css, -1) {
		if m[1] != "1" && m[1] != "2" {
			t.Errorf("components.css uses %spx; derive it from a --space-* token", m[1])
		}
	}
	for _, d := range reDecl.FindAllStringSubmatch(css, -1) {
		prop, val := d[1], strings.TrimSpace(d[2])
		if reSizeDecl.MatchString(prop) {
			continue
		}
		if reSpacingDecl.MatchString(prop) {
			if reRem.MatchString(val) || (rePx.MatchString(val) && !reSpaceToken.MatchString(val)) {
				t.Errorf("%s: %s mixes raw units into spacing; use a --space-* token", prop, val)
			}
		}
		if prop == "font-size" && !strings.HasPrefix(val, "var(--text-") {
			t.Errorf("font-size: %s is not a --text-* token", val)
		}
		if prop == "border-radius" && !strings.HasPrefix(val, "var(--radius-") && val != "50%" {
			t.Errorf("border-radius: %s is not a --radius-* token", val)
		}
	}
	tokens := readAsset(t, "web/tokens.css")
	defined := map[string]bool{}
	for _, m := range reVarDef.FindAllStringSubmatch(tokens, -1) {
		defined[m[1]] = true
	}
	for _, m := range reVarUse.FindAllStringSubmatch(css, -1) {
		name := m[1]
		if strings.HasPrefix(name, "--btn-") || strings.HasPrefix(name, "--control-") {
			continue
		}
		if !defined[name] {
			t.Errorf("components.css uses %s, which tokens.css does not define", name)
		}
	}
}

func TestPageUsesComponentsOnly(t *testing.T) {
	page := readAsset(t, "web/app.html")
	if m := reColorLiteral.FindString(page); m != "" {
		t.Errorf("app.html carries a raw colour %q; move it into components.css", m)
	}
	if strings.Contains(page, "<style>") {
		t.Error("app.html defines inline styles; components.css is the only style layer")
	}
	if strings.Contains(page, "style=\"background:#") {
		t.Error("app.html sets a background inline; move it into a component class")
	}
	if !strings.Contains(page, `data-accent="radar"`) || !strings.Contains(page, `data-theme="dark"`) {
		t.Error("app.html must set data-theme and data-accent on <html>")
	}
	for _, asset := range []string{"/tokens.css", "/components.css"} {
		if !strings.Contains(page, asset) {
			t.Errorf("app.html does not link %s", asset)
		}
	}
}
