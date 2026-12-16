package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"html/template"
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
		I18N        template.JS
	}{
		Lang:        l,
		Base:        base,
		SEO:         template.HTML(seoBlock(l, "/", message(l, "app.title"), message(l, "app.description"))),
		LangSwitch:  template.HTML(langSwitch(l, "/", rawQuery)),
		Methodology: template.HTML(methodologyBodyFor(l)),
		I18N:        template.JS(i18nJSON),
	}
	var buf bytes.Buffer
	if err := tpl.Execute(&buf, data); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}
