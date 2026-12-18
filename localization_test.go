package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestMessageCatalogHasTwoNonEmptyValues(t *testing.T) {
	for key, pair := range messages {
		if pair[0] == "" || pair[1] == "" {
			t.Errorf("%q has an empty translation", key)
		}
	}
	for eco, labels := range slotLabels {
		for slot := range labels {
			key := "slot." + eco + "." + slot
			if message(langRU, key) == "" || message(langET, key) == "" {
				t.Errorf("%q misses a translation", key)
			}
		}
	}
	for _, action := range []string{"не добавлять новое", "заменить", "убрать", "оставить", "можно брать", "по ситуации", "решать самому", "добавить", "брать, если нужен слот"} {
		if message(langET, "action."+action) == "" {
			t.Errorf("action %q misses an estonian translation", action)
		}
	}
}

func TestRenderAppInBothLocales(t *testing.T) {
	ru, err := renderApp(langRU, "mode=set&sphere=AI")
	if err != nil {
		t.Fatalf("render ru: %v", err)
	}
	et, err := renderApp(langET, "mode=set&sphere=AI")
	if err != nil {
		t.Fatalf("render et: %v", err)
	}
	if !strings.Contains(string(ru), `lang="ru"`) || !strings.Contains(string(ru), "Готовый набор") {
		t.Error("russian page is not russian")
	}
	for _, want := range []string{`lang="et"`, `const BASE="\/et"`, "Valmisvalik", `href="/et/?mode=set&amp;sphere=AI"`} {
		if !strings.Contains(string(et), want) {
			t.Errorf("estonian page misses %q", want)
		}
	}
	for _, bad := range []string{"Готовый набор", "Как считается", "репозиториев"} {
		if strings.Contains(string(et), bad) {
			t.Errorf("estonian page contains russian marker %q", bad)
		}
	}
}

func TestLocalizedSphereAndTechPages(t *testing.T) {
	base := &sphere{From: "2023-01-01", To: "2026-01-01", Repos: map[string]int{"UI kits": 12}, Metrics: map[string][]metric{"UI kits": {{ID: "rspack", Label: "Rspack", Slot: "bundler", SlotLabel: "сборщик", Eco: "js", State: "removed", Action: "заменить", Growth: -10, Start: 40, End: 30, Repos: 12, Denom: 20}}}}
	sphere := string(spherePageFor(langET, "UI kits", base))
	tech := string(techPageFor(langET, "UI kits", base, base.Metrics["UI kits"][0]))
	for _, page := range []string{sphere, tech} {
		if !strings.Contains(page, `hreflang="et"`) || !strings.Contains(page, `href="/et/sphere/ui-kits"`) {
			t.Error("page misses estonian hreflang or localized links")
		}
		for _, bad := range []string{"Как считается", "выпиливается", "уходит тихо", "репозиториев", "сборщик"} {
			if strings.Contains(page, bad) {
				t.Errorf("estonian page contains russian marker %q", bad)
			}
		}
	}
	if !strings.Contains(tech, "kaob kasutusest") || !strings.Contains(tech, "koostaja") || !strings.Contains(tech, "asendada") {
		t.Error("tech page misses translated state, slot or action")
	}
}

func TestLocaleMiddlewareStripsOnlyEstonianPrefix(t *testing.T) {
	h := withLocale(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, "%s|%s", langOf(r), r.URL.Path)
	}))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", "/et/sphere/ai?x=1", nil))
	if rec.Body.String() != "et|/sphere/ai" || rec.Header().Get("Content-Language") != "et" {
		t.Errorf("et request = %q, header %q", rec.Body.String(), rec.Header().Get("Content-Language"))
	}
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", "/sphere/ai", nil))
	if rec.Body.String() != "ru|/sphere/ai" {
		t.Errorf("ru request = %q", rec.Body.String())
	}
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", "/et?x=1", nil))
	if rec.Code != http.StatusMovedPermanently || rec.Header().Get("Location") != "/et/?x=1" {
		t.Errorf("redirect = %d %q", rec.Code, rec.Header().Get("Location"))
	}
}

func TestLocalizedDatesAndCollectionFlag(t *testing.T) {
	if got := shortMonthFor(langET, "2026-01-01"); got != "jaan 26" {
		t.Errorf("estonian short month = %q", got)
	}
	if got := longDateFor(langET, "2026-03-01"); got != "1 märts 2026" {
		t.Errorf("estonian long date = %q", got)
	}
	b, _ := json.Marshal(scanResult{Collection: true})
	if !strings.Contains(string(b), `"collection":true`) {
		t.Errorf("collection flag is not in JSON: %s", b)
	}
}

func TestSitemapListsBothLocaleURLs(t *testing.T) {
	entry := sitemapEntry("/sphere/ai", "2026-12-16T05:57:15Z")
	for _, want := range []string{
		"<loc>https://radar.oleg-sidorkin.ru/sphere/ai</loc>",
		"<loc>https://radar.oleg-sidorkin.ru/et/sphere/ai</loc>",
		"<lastmod>2026-12-16T05:57:15Z</lastmod>",
	} {
		if !strings.Contains(entry, want) {
			t.Errorf("sitemap misses %q", want)
		}
	}
}

func TestBaselineTermsHaveEstonianTranslations(t *testing.T) {
	base, err := loadSphere("baseline.json")
	if err != nil {
		t.Fatal(err)
	}
	for name := range base.Metrics {
		if message(langET, "sphere."+name) == "" {
			t.Errorf("sphere %q misses a translation", name)
		}
		for _, m := range base.Metrics[name] {
			if message(langET, "state."+m.State) == "" {
				t.Errorf("state %q misses a translation", m.State)
			}
			if message(langET, "action."+m.Action) == "" {
				t.Errorf("action %q misses a translation", m.Action)
			}
			if message(langET, "slot."+m.Eco+"."+m.Slot) == "" {
				t.Errorf("slot %s|%s misses a translation", m.Eco, m.Slot)
			}
		}
	}
}
