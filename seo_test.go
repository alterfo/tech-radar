package main

import (
	"bytes"
	"encoding/json"
	"image/png"
	"strings"
	"testing"
)

func structuredDataOf(t *testing.T, page string) map[string]any {
	t.Helper()
	const marker = `<script type="application/ld+json">`
	i := strings.Index(page, marker)
	if i < 0 {
		t.Fatal("page misses JSON-LD")
	}
	rest := page[i+len(marker):]
	j := strings.Index(rest, "</script>")
	if j < 0 {
		t.Fatal("JSON-LD misses closing script tag")
	}
	var data map[string]any
	if err := json.Unmarshal([]byte(rest[:j]), &data); err != nil {
		t.Fatalf("invalid JSON-LD: %v", err)
	}
	return data
}

func TestHomeHasServerRenderedSphereLinks(t *testing.T) {
	base, err := loadSphere("baseline.json")
	if err != nil {
		t.Fatal(err)
	}
	for _, l := range []locale{langRU, langET} {
		page, err := renderAppFor(l, "", base)
		if err != nil {
			t.Fatal(err)
		}
		i := strings.Index(string(page), `class="crumbs sphere-links"`)
		if i < 0 {
			t.Fatal("home misses server-rendered sphere navigation")
		}
		rest := string(page[i:])
		j := strings.Index(rest, "</nav>")
		if j < 0 {
			t.Fatal("sphere navigation misses closing tag")
		}
		nav := rest[:j]
		for name := range base.Metrics {
			href := `href="` + localePath(l, "/sphere/"+sphereSlug(name)) + `"`
			if !strings.Contains(nav, href) {
				t.Errorf("%s navigation misses %s", l, href)
			}
		}
	}
}

func TestStructuredDataAndSocialMetadata(t *testing.T) {
	base, err := loadSphere("baseline.json")
	if err != nil {
		t.Fatal(err)
	}
	for _, l := range []locale{langRU, langET} {
		home, err := renderAppFor(l, "", base)
		if err != nil {
			t.Fatal(err)
		}
		m := base.Metrics["AI"][0]
		pages := []struct {
			name string
			body string
			path string
			kind string
		}{
			{"home", string(home), "/", "WebSite"},
			{"sphere", string(spherePageFor(l, "AI", base)), "/sphere/ai", "WebPage"},
			{"tech", string(techPageFor(l, "AI", base, m)), "/sphere/ai/tech/" + m.ID, "TechArticle"},
		}
		for _, p := range pages {
			if strings.Count(p.body, `<script type="application/ld+json">`) != 1 {
				t.Errorf("%s %s must contain one JSON-LD block", l, p.name)
			}
			data := structuredDataOf(t, p.body)
			if data["@type"] != p.kind {
				t.Errorf("%s %s has JSON-LD type %q, want %q", l, p.name, data["@type"], p.kind)
			}
			if data["url"] != absoluteURL(l, p.path) || data["inLanguage"] != string(l) {
				t.Errorf("%s %s has wrong JSON-LD url or language", l, p.name)
			}
			if data["description"] == "" || data["name"] == "" {
				t.Errorf("%s %s has incomplete JSON-LD", l, p.name)
			}
			image := `<meta property="og:image" content="https://radar.oleg-sidorkin.ru/og-` + string(l) + `.png">`
			if !strings.Contains(p.body, image) {
				t.Errorf("%s %s misses %s", l, p.name, image)
			}
			for _, meta := range []string{
				`<meta property="og:image:width" content="1200">`,
				`<meta property="og:image:height" content="630">`,
				`<meta name="google-site-verification" content="` + googleSiteVerification + `">`,
				`<meta name="yandex-verification" content="` + yandexSiteVerification + `">`,
			} {
				if !strings.Contains(p.body, meta) {
					t.Errorf("%s %s misses %s", l, p.name, meta)
				}
			}
		}
	}
}

func TestTechMetadataIsUnique(t *testing.T) {
	base, err := loadSphere("baseline.json")
	if err != nil {
		t.Fatal(err)
	}
	for _, l := range []locale{langRU, langET} {
		titles := make(map[string]string)
		descs := make(map[string]string)
		total := 0
		for name, rows := range base.Metrics {
			for _, m := range rows {
				total++
				path := "/sphere/" + sphereSlug(name) + "/tech/" + m.ID
				title, desc := techMetadata(l, name, m)
				if title == "" || desc == "" {
					t.Errorf("%s %s has empty metadata", l, path)
				}
				if prev, ok := titles[title]; ok {
					t.Errorf("%s duplicate title for %s and %s", l, prev, path)
				}
				if prev, ok := descs[desc]; ok {
					t.Errorf("%s duplicate description for %s and %s", l, prev, path)
				}
				titles[title] = path
				descs[desc] = path
			}
		}
		if len(titles) != total || len(descs) != total {
			t.Errorf("%s has %d titles and %d descriptions for %d pages", l, len(titles), len(descs), total)
		}
	}
}

func TestOpenGraphImages(t *testing.T) {
	for _, name := range []string{"og-ru.png", "og-et.png"} {
		b, err := appFS.ReadFile("web/" + name)
		if err != nil {
			t.Fatal(err)
		}
		cfg, err := png.DecodeConfig(bytes.NewReader(b))
		if err != nil {
			t.Fatal(err)
		}
		if cfg.Width != 1200 || cfg.Height != 630 {
			t.Errorf("%s is %dx%d", name, cfg.Width, cfg.Height)
		}
	}
}
