package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"html"
	"html/template"
	"sort"
	"strings"
)

func languageMessages(l locale) map[string]string {
	out := make(map[string]string, len(messages))
	for key, pair := range messages {
		if l == langET {
			out[key] = pair[1]
		} else {
			out[key] = pair[0]
		}
	}
	return out
}

func renderApp(l locale, rawQuery string) ([]byte, error) {
	return renderAppFor(l, rawQuery, nil)
}

func sphereNav(l locale, base *sphere) template.HTML {
	if base == nil || len(base.Metrics) == 0 {
		return ""
	}
	names := make([]string, 0, len(base.Metrics))
	for name := range base.Metrics {
		names = append(names, name)
	}
	sort.Slice(names, func(i, j int) bool {
		return strings.ToLower(sphereName(l, names[i])) < strings.ToLower(sphereName(l, names[j]))
	})
	var b strings.Builder
	for i, name := range names {
		if i > 0 {
			b.WriteString(`<span aria-hidden="true">/</span>`)
		}
		fmt.Fprintf(&b, `<a href="%s">%s</a>`, html.EscapeString(localePath(l, "/sphere/"+sphereSlug(name))), html.EscapeString(sphereName(l, name)))
	}
	return template.HTML(b.String())
}

func renderAppFor(l locale, rawQuery string, spheres *sphere) ([]byte, error) {
	src, err := appFS.ReadFile("web/app.html")
	if err != nil {
		return nil, err
	}
	tpl, err := template.New("app").Funcs(template.FuncMap{
		"t": func(key string) (string, error) {
			s := message(l, key)
			if s == "" {
				return "", fmt.Errorf("i18n: missing key %q", key)
			}
			return s, nil
		},
	}).Parse(string(src))
	if err != nil {
		return nil, err
	}
	i18nJSON, err := json.Marshal(languageMessages(l))
	if err != nil {
		return nil, err
	}
	title := message(l, "app.title")
	description := message(l, "app.description")
	modified := ""
	if spheres != nil {
		modified = spheres.Generated
	}
	seo := seoBlock(l, "/", title, description) + structuredData(l, "/", title, description, "WebSite", modified)
	base := ""
	if l == langET {
		base = "/et"
	}
	data := struct {
		Lang        locale
		Base        string
		SEO         template.HTML
		LangSwitch  template.HTML
		Methodology template.HTML
		SphereNav   template.HTML
		I18N        template.JS
	}{
		Lang:        l,
		Base:        base,
		SEO:         template.HTML(seo),
		LangSwitch:  template.HTML(langSwitch(l, "/", rawQuery)),
		Methodology: template.HTML(methodologyBodyFor(l)),
		SphereNav:   sphereNav(l, spheres),
		I18N:        template.JS(i18nJSON),
	}
	var buf bytes.Buffer
	if err := tpl.Execute(&buf, data); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}
