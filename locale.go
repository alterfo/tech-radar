package main

import (
	"context"
	"embed"
	"encoding/json"
	"fmt"
	"html"
	"net/http"
	"strconv"
	"strings"
	"time"
)

type locale string

const (
	langRU locale = "ru"
	langET locale = "et"
)

const (
	siteOrigin             = "https://radar.oleg-sidorkin.ru"
	googleSiteVerification = "gOmoB2MD5otGYCowu1GKh64v2jjpcbj1R6H817Uwb0Q"
	yandexSiteVerification = "f18e91040bf979d1"
)

//go:embed web/i18n/messages.json
var i18nFS embed.FS

var messages = loadMessages()

func loadMessages() map[string][2]string {
	b, err := i18nFS.ReadFile("web/i18n/messages.json")
	if err != nil {
		panic(err)
	}
	var raw map[string][]string
	if err := json.Unmarshal(b, &raw); err != nil {
		panic(err)
	}
	out := make(map[string][2]string, len(raw))
	for key, values := range raw {
		if len(values) != 2 || values[0] == "" || values[1] == "" {
			panic(fmt.Sprintf("i18n: %q must have two non-empty values", key))
		}
		out[key] = [2]string{values[0], values[1]}
	}
	return out
}

func message(l locale, key string) string {
	pair, ok := messages[key]
	if !ok {
		return ""
	}
	if l == langET {
		return pair[1]
	}
	return pair[0]
}

func messagef(l locale, key string, args ...any) string {
	var pairs []string
	for i, arg := range args {
		pairs = append(pairs, "{"+strconv.Itoa(i)+"}", fmt.Sprint(arg))
	}
	return strings.NewReplacer(pairs...).Replace(message(l, key))
}

func stateText(l locale, state string) string {
	if s := message(l, "state."+state); s != "" {
		return s
	}
	return message(l, "state.niche")
}

func stateExplain(l locale, m metric) string {
	if s := message(l, "explain."+m.State); s != "" {
		return s
	}
	return message(l, "explain.niche")
}

func actionText(l locale, action string) string {
	if s := message(l, "action."+action); s != "" {
		return s
	}
	return action
}

func slotText(l locale, eco, slot, fallback string) string {
	if s := message(l, "slot."+eco+"."+slot); s != "" {
		return s
	}
	return fallback
}

func sphereName(l locale, name string) string {
	if s := message(l, "sphere."+name); s != "" {
		return s
	}
	return name
}

var shortMonths = map[locale][12]string{
	langRU: {"янв", "фев", "мар", "апр", "май", "июн", "июл", "авг", "сен", "окт", "ноя", "дек"},
	langET: {"jaan", "veebr", "märts", "apr", "mai", "juuni", "juuli", "aug", "sept", "okt", "nov", "dets"},
}

var longMonths = map[locale][12]string{
	langRU: {"января", "февраля", "марта", "апреля", "мая", "июня", "июля", "августа", "сентября", "октября", "ноября", "декабря"},
	langET: {"jaanuar", "veebruar", "märts", "aprill", "mai", "juuni", "juuli", "august", "september", "oktoober", "november", "detsember"},
}

func shortMonthFor(l locale, s string) string {
	t, err := time.Parse("2006-01-02", s)
	if err != nil {
		return s
	}
	return fmt.Sprintf("%s %02d", shortMonths[l][int(t.Month())-1], t.Year()%100)
}

func longDateFor(l locale, s string) string {
	t, err := time.Parse("2006-01-02", s)
	if err != nil {
		return s
	}
	return fmt.Sprintf("%d %s %d", t.Day(), longMonths[l][int(t.Month())-1], t.Year())
}

func localePath(l locale, path string) string {
	if l != langET {
		return path
	}
	if !strings.HasPrefix(path, "/") {
		path = "/" + path
	}
	return "/et" + path
}

func absoluteURL(l locale, path string) string {
	return siteOrigin + localePath(l, path)
}

func langSwitch(l locale, path, rawQuery string) string {
	var b strings.Builder
	b.WriteString(`<nav class="lang" aria-label="`)
	b.WriteString(html.EscapeString(message(l, "language")))
	b.WriteString(`">`)
	add := func(target locale, code, label string) {
		href := localePath(target, path)
		if rawQuery != "" {
			href += "?" + rawQuery
		}
		class := ""
		current := ""
		if target == l {
			class = ` class="on"`
			current = ` aria-current="page"`
		}
		fmt.Fprintf(&b, `<a href="%s" hreflang="%s" lang="%s" aria-label="%s"%s%s>%s</a>`,
			html.EscapeString(href), code, code, label, class, current, strings.ToUpper(code))
	}
	add(langRU, "ru", "Русский")
	b.WriteString(`<span aria-hidden="true">/</span>`)
	add(langET, "et", "Eesti")
	b.WriteString(`</nav>`)
	return b.String()
}

func seoBlock(l locale, path, title, description string) string {
	var b strings.Builder
	ruURL := absoluteURL(langRU, path)
	etURL := absoluteURL(langET, path)
	curURL := absoluteURL(l, path)
	ogLocale := "ru_RU"
	altLocale := "et_EE"
	if l == langET {
		ogLocale, altLocale = "et_EE", "ru_RU"
	}
	ogImage := siteOrigin + "/og-ru.png"
	if l == langET {
		ogImage = siteOrigin + "/og-et.png"
	}
	ogImage = html.EscapeString(ogImage)
	fmt.Fprintf(&b, `<title>%s</title>
<meta name="description" content="%s">
<link rel="canonical" href="%s">
<link rel="alternate" hreflang="ru" href="%s">
<link rel="alternate" hreflang="et" href="%s">
<link rel="alternate" hreflang="x-default" href="%s">
<meta property="og:title" content="%s">
<meta property="og:description" content="%s">
<meta property="og:url" content="%s">
<meta property="og:type" content="website">
<meta property="og:locale" content="%s">
<meta property="og:locale:alternate" content="%s">
<meta property="og:site_name" content="Tech Radar">
<meta property="og:image" content="%s">
<meta property="og:image:type" content="image/png">
<meta property="og:image:width" content="1200">
<meta property="og:image:height" content="630">
<meta property="og:image:alt" content="%s">
<meta name="twitter:card" content="summary_large_image">
<meta name="twitter:title" content="%s">
<meta name="twitter:description" content="%s">
<meta name="twitter:image" content="%s">
<meta name="google-site-verification" content="%s">
<meta name="yandex-verification" content="%s">
`,
		html.EscapeString(title), html.EscapeString(description), html.EscapeString(curURL),
		html.EscapeString(ruURL), html.EscapeString(etURL), html.EscapeString(ruURL),
		html.EscapeString(title), html.EscapeString(description), html.EscapeString(curURL), ogLocale, altLocale,
		ogImage, html.EscapeString(message(l, "app.title")), html.EscapeString(title), html.EscapeString(description), ogImage, googleSiteVerification, yandexSiteVerification)
	return b.String()
}

func structuredData(l locale, path, title, description, kind, modified string) string {
	data := map[string]any{
		"@context":    "https://schema.org",
		"@type":       kind,
		"name":        title,
		"description": description,
		"url":         absoluteURL(l, path),
		"inLanguage":  string(l),
		"isPartOf": map[string]any{
			"@type": "WebSite",
			"name":  "Tech Radar",
			"url":   absoluteURL(l, "/"),
		},
	}
	if kind == "TechArticle" {
		data["headline"] = title
	}
	if modified != "" {
		data["dateModified"] = modified
	}
	b, err := json.Marshal(data)
	if err != nil {
		return ""
	}
	return `<script type="application/ld+json">` + string(b) + "</script>\n"
}

func sitemapEntry(path, lastmod string) string {
	var b strings.Builder
	ruURL := html.EscapeString(absoluteURL(langRU, path))
	etURL := html.EscapeString(absoluteURL(langET, path))
	last := ""
	if lastmod != "" {
		last = "<lastmod>" + html.EscapeString(lastmod) + "</lastmod>"
	}
	add := func(loc string) {
		fmt.Fprintf(&b, `<url><loc>%s</loc>%s<xhtml:link rel="alternate" hreflang="ru" href="%s"/><xhtml:link rel="alternate" hreflang="et" href="%s"/><xhtml:link rel="alternate" hreflang="x-default" href="%s"/></url>`, loc, last, ruURL, etURL, ruURL)
	}
	add(ruURL)
	add(etURL)
	return b.String()
}

type localeKey struct{}

func withLocale(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/et" {
			target := "/et/"
			if r.URL.RawQuery != "" {
				target += "?" + r.URL.RawQuery
			}
			http.Redirect(w, r, target, http.StatusMovedPermanently)
			return
		}
		l := langRU
		if strings.HasPrefix(r.URL.Path, "/et/") {
			l = langET
			r2 := r.Clone(context.WithValue(r.Context(), localeKey{}, l))
			u := *r.URL
			u.Path = strings.TrimPrefix(u.Path, "/et")
			if u.Path == "" {
				u.Path = "/"
			}
			u.RawPath = ""
			r2.URL = &u
			r = r2
		} else {
			r = r.Clone(context.WithValue(r.Context(), localeKey{}, l))
		}
		w.Header().Set("Content-Language", string(l))
		next.ServeHTTP(w, r)
	})
}

func langOf(r *http.Request) locale {
	if l, ok := r.Context().Value(localeKey{}).(locale); ok {
		return l
	}
	return langRU
}
