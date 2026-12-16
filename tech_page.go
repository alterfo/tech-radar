package main

import (
	"fmt"
	"html"
	"math"
	"strings"
	"time"
)

var sphereRuNames = map[string]string{
	"AI":             "AI и агенты",
	"Backend":        "Бэкенд",
	"Build tools":    "Сборка",
	"Data and ML":    "Данные и ML",
	"Databases":      "Базы данных",
	"Dev tools":      "Чем пишут код",
	"Systems":        "Системный софт",
	"Testing":        "Тестирование",
	"UI kits":        "UI-компоненты",
	"Web frameworks": "Веб-фреймворки",
}

func sphereRu(name string) string {
	if s := sphereRuNames[name]; s != "" {
		return s
	}
	return name
}

func fmtPct(v float64) string {
	return fmt.Sprintf("%.0f%%", v)
}

func signedNum(v float64) string {
	if v > 0 {
		return fmt.Sprintf("+%.0f", v)
	}
	if v < 0 {
		return fmt.Sprintf("−%.0f", -v)
	}
	return "0"
}

func shortMonth(s string) string {
	t, err := time.Parse("2006-01-02", s)
	if err != nil {
		return s
	}
	months := [...]string{"янв", "фев", "мар", "апр", "май", "июн", "июл", "авг", "сен", "окт", "ноя", "дек"}
	return fmt.Sprintf("%s %02d", months[int(t.Month())-1], t.Year()%100)
}

func ruDate(s string) string {
	t, err := time.Parse("2006-01-02", s)
	if err != nil {
		return s
	}
	months := [...]string{"января", "февраля", "марта", "апреля", "мая", "июня", "июля", "августа", "сентября", "октября", "ноября", "декабря"}
	return fmt.Sprintf("%d %s %d", t.Day(), months[int(t.Month())-1], t.Year())
}

func stateExplain(m metric) string {
	switch m.State {
	case "removed":
		return "Доля в манифестах упала на 5 п.п. или сильнее: Growth ≤ −5 п.п. Абсолютная доля не учитывается."
	case "fading":
		return "Импорты в коде упали на 5 п.п. или сильнее при выборке от 3 репозиториев, а доля в манифестах упала меньше чем на 5 п.п."
	case stateStandard:
		return "Доля в манифестах не меньше 50%, упала меньше чем на 5 п.п. и не сработал «уходит тихо»."
	case "rising":
		return "Доля в манифестах выросла на 8 п.п. или сильнее и составляет не меньше 10%; правила выше не сработали."
	default:
		return "Не сработало ни одно правило выше: заметного роста или падения нет."
	}
}

func replacementMetric(rows []metric, m metric) (metric, bool) {
	if m.Replacement == "" {
		return metric{}, false
	}
	for _, r := range rows {
		if r.Label == m.Replacement && r.Eco == m.Eco && r.Slot == m.Slot {
			return r, true
		}
	}
	return metric{}, false
}

func techChart(m metric) string {
	if len(m.Series) == 0 {
		return `<div class="empty">В этой базе нет истории срезов.</div>`
	}
	const width, height = 760, 360
	const left, right, top, bottom = 46, 18, 16, 44
	var maxVal float64
	for _, p := range m.Series {
		if p.Manifest > maxVal {
			maxVal = p.Manifest
		}
		if p.Code != nil && *p.Code > maxVal {
			maxVal = *p.Code
		}
	}
	step := 10.0
	for step*4 < maxVal {
		step += 10
	}
	topVal := math.Ceil(maxVal/step) * step
	if topVal < step {
		topVal = step
	}
	iw := float64(width - left - right)
	ih := float64(height - top - bottom)
	x := func(i int) float64 {
		if len(m.Series) == 1 {
			return float64(left) + iw/2
		}
		return float64(left) + float64(i)*iw/float64(len(m.Series)-1)
	}
	y := func(v float64) float64 {
		return float64(top) + (1-v/topVal)*ih
	}
	var b strings.Builder
	b.WriteString(`<svg viewBox="0 0 760 360" role="img" aria-label="Доля репозиториев по срезам">`)
	for v := 0.0; v <= topVal+0.01; v += step {
		yy := y(v)
		fmt.Fprintf(&b, `<line x1="%d" y1="%.1f" x2="%d" y2="%.1f" stroke="var(--border)"/>`, left, yy, width-right, yy)
		fmt.Fprintf(&b, `<text x="%d" y="%.1f" text-anchor="end" fill="var(--text-muted)" font-size="11">%.0f%%</text>`, left-8, yy+4, v)
	}
	for i, p := range m.Series {
		fmt.Fprintf(&b, `<text x="%.1f" y="%d" text-anchor="middle" fill="var(--text-muted)" font-size="11">%s</text>`, x(i), height-16, html.EscapeString(shortMonth(p.Date)))
	}
	var manifest, code strings.Builder
	codePoints := 0
	for i, p := range m.Series {
		fmt.Fprintf(&manifest, "%.1f,%.1f ", x(i), y(p.Manifest))
		if p.Code != nil {
			fmt.Fprintf(&code, "%.1f,%.1f ", x(i), y(*p.Code))
			codePoints++
			fmt.Fprintf(&b, `<circle cx="%.1f" cy="%.1f" r="3" fill="var(--text-muted)"/>`, x(i), y(*p.Code))
		}
	}
	fmt.Fprintf(&b, `<polyline points="%s" fill="none" stroke="var(--accent)" stroke-width="2"/>`, strings.TrimSpace(manifest.String()))
	if codePoints > 1 {
		fmt.Fprintf(&b, `<polyline points="%s" fill="none" stroke="var(--text-muted)" stroke-width="1.5" stroke-dasharray="5 5"/>`, strings.TrimSpace(code.String()))
	}
	for i, p := range m.Series {
		fmt.Fprintf(&b, `<circle cx="%.1f" cy="%.1f" r="3.5" fill="var(--accent)"/>`, x(i), y(p.Manifest))
	}
	b.WriteString(`</svg>`)
	return b.String()
}

func techPage(name string, base *sphere, m metric) []byte {
	slug := sphereSlug(name)
	rows := base.Metrics[name]
	var b strings.Builder
	title := fmt.Sprintf("%s — %s — радар", m.Label, sphereRu(name))
	desc := fmt.Sprintf("Доля %s в манифестах %s → %s и динамика за три года по истории коммитов.", m.Label, fmtPct(m.Start), fmtPct(m.End))
	fmt.Fprintf(&b, `<!doctype html>
<html lang="ru" data-theme="dark" data-accent="radar">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width,initial-scale=1">
<title>%s</title>
<meta name="description" content="%s">
<link rel="canonical" href="/sphere/%s/tech/%s">
<link rel="stylesheet" href="/tokens.css">
<link rel="stylesheet" href="/components.css">
</head>
<body class="tech-page">
<div class="shell">
<header class="bar">
  <a class="brand" href="/">радар</a>
  <span class="brand-note">тек-радар по истории git</span>
  <div class="health"><span>срез %s</span></div>
</header>
<nav class="crumbs" aria-label="Навигация">
  <a href="/sphere/%s">← готовый набор</a>
  <span>/</span>
  <a href="/sphere/%s">%s</a>
  <span>/</span>
  <span>%s</span>
</nav>
`, html.EscapeString(title), html.EscapeString(desc), slug, html.EscapeString(m.ID), ruDate(base.To), slug, slug, html.EscapeString(sphereRu(name)), html.EscapeString(m.Label))
	b.WriteString(`
<header class="tech-head">
  <div>
    <p class="eyebrow">технология · ` + html.EscapeString(ecoRu(m.Eco)) + ` · ` + html.EscapeString(m.SlotLabel) + `</p>
    <h1 class="tech-title">` + html.EscapeString(m.Label) + `</h1>
    <p class="tech-deck">Доля в манифестах ` + fmtPct(m.Start) + ` → ` + fmtPct(m.End) + ` за три года. В коде — ` + fmtPct(m.ImpStart) + ` → ` + fmtPct(m.ImpEnd) + `.`)
	if m.Replacement != "" {
		b.WriteString(` Замена в том же слоте — ` + html.EscapeString(m.Replacement) + `.`)
	}
	b.WriteString(`</p>
  </div>
  <span class="state-pill ` + html.EscapeString(m.State) + `"><span class="dot ` + html.EscapeString(m.State) + `"></span>` + html.EscapeString(stateRu(m.State)) + `</span>
</header>
`)
	deltaClass := "keep"
	if m.Growth < 0 {
		deltaClass = "risk"
	}
	codeValue := "—"
	codeNote := "мало выборки исходников"
	if m.ImpDenom > 0 {
		codeValue = fmtPct(m.ImpStart) + " → " + fmtPct(m.ImpEnd)
		codeNote = fmt.Sprintf("%d реп. из %d с выборкой импортов", m.ImpRepos, m.ImpDenom)
	}
	deltaNote := ""
	if m.ImpDenom > 0 {
		deltaNote = "код " + signedNum(m.ImpGrowth) + " п.п."
	}
	b.WriteString(`<dl class="facts">
  <div class="fact"><dt>репозиториев</dt><dd>` + fmt.Sprintf("%d", m.Repos) + `</dd><small>из ` + fmt.Sprintf("%d", m.Denom) + ` репозиториев сферы</small></div>
  <div class="fact"><dt>в манифесте</dt><dd>` + fmtPct(m.End) + `</dd><small>было ` + fmtPct(m.Start) + ` · ` + fmt.Sprintf("%d", m.Repos) + ` репозиториев</small></div>
  <div class="fact"><dt>в коде</dt><dd>` + codeValue + `</dd><small>` + codeNote + `</small></div>
  <div class="fact"><dt>Δ за три года</dt><dd class="` + deltaClass + `">` + signedNum(m.Growth) + ` п.п.</dd><small>` + deltaNote + `</small></div>
</dl>
`)
	b.WriteString(`<div class="tech-grid">
  <section class="panel">
    <div class="panel-head"><div><h2>Проникновение</h2><p>Доля репозиториев набора, где ` + html.EscapeString(m.Label) + ` есть в манифесте и в коде. Код есть только на датах, где была выборка исходников.</p></div><span class="panel-side">` + fmt.Sprintf("%d срезов", len(m.Series)) + `</span></div>
    <div class="wide-chart">` + techChart(m) + `</div>
    <div class="chart-key"><span><i class="solid-key"></i>в манифесте</span><span><i class="dash-key"></i>в коде</span></div>
  </section>
  <div class="tech-stack">
`)
	if m.Replacement != "" {
		repl, ok := replacementMetric(rows, m)
		replLabel := html.EscapeString(m.Replacement)
		if ok {
			replLabel = `<a href="/sphere/` + slug + `/tech/` + html.EscapeString(repl.ID) + `">` + html.EscapeString(repl.Label) + `</a>`
		}
		replDelta := ""
		if ok {
			replDelta = `<span class="replacement-delta">` + signedNum(repl.Growth) + ` п.п.</span>`
		}
		button := `<span class="inline-act">замена недоступна в базе</span>`
		if ok {
			button = `<a class="btn" href="/sphere/` + slug + `/tech/` + html.EscapeString(repl.ID) + `">Заменить на ` + html.EscapeString(repl.Label) + `</a>`
		}
		b.WriteString(`<section class="panel">
    <div class="panel-head"><div><h2>Замена</h2><p>Растёт там, где ` + html.EscapeString(m.Label) + ` сдаёт.</p></div></div>
    <div class="panel-body">
      <div class="replacement-main">` + replLabel + ` ` + replDelta + `</div>
      <p class="replacement-note">` + html.EscapeString(ecoRu(m.Eco)) + ` · ` + html.EscapeString(m.SlotLabel) + `</p>
      <div class="replacement-actions">` + button + `<a class="inline-act" href="#method">Почему</a></div>
    </div>
  </section>
`)
	}
	b.WriteString(`<section class="panel" id="evidence">
    <div class="panel-head"><div><h2>Где встречается</h2><p>` + fmt.Sprintf("%d", m.EvidenceTotal) + ` репозиториев набора</p></div></div>
`)
	if len(m.Evidence) == 0 {
		b.WriteString(`<p class="empty">В этой базе технология не встречается.</p>`)
	} else {
		b.WriteString(`<div class="repo-head"><span>репозиторий</span><span>манифест</span><span>в коде</span></div><ul class="repo-list">`)
		for _, e := range m.Evidence {
			b.WriteString(`<li class="repo-item"><div><div class="repo-name">` + html.EscapeString(e.Repo) + `</div><div class="repo-sub">` + fmt.Sprintf("%d", e.Files) + ` файлов</div></div>`)
			b.WriteString(`<span class="repo-flag ` + yesClass(e.Manifest) + `">` + yesNo(e.Manifest) + `</span>`)
			b.WriteString(`<span class="repo-flag ` + yesClass(e.Code) + `">` + yesNo(e.Code) + `</span></li>`)
		}
		b.WriteString(`</ul>`)
		if m.EvidenceTotal > len(m.Evidence) {
			b.WriteString(`<div class="panel-hint">Показаны первые ` + fmt.Sprintf("%d", len(m.Evidence)) + ` из ` + fmt.Sprintf("%d", m.EvidenceTotal) + `.</div>`)
		}
	}
	b.WriteString(`</section>
  </div>
</div>
<details class="method" id="method">
  <summary>Почему такой вердикт</summary>
  <p>` + html.EscapeString(stateExplain(m)) + ` ` + html.EscapeString(m.Action) + `. Порог и правила считаются по доле репозиториев своей экосистемы; подробнее — на <a href="/#method">главной радара</a>.</p>
</details>
<footer class="foot">Срез ` + ruDate(base.To) + ` · сфера <a href="/sphere/` + slug + `">` + html.EscapeString(sphereRu(name)) + `</a></footer>
</div>
</body>
</html>`)
	return []byte(b.String())
}

func yesNo(v bool) string {
	if v {
		return "да"
	}
	return "нет"
}

func yesClass(v bool) string {
	if v {
		return "yes"
	}
	return ""
}
