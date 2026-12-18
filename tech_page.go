package main

import (
	"fmt"
	"html"
	"math"
	"strings"
)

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

func techChart(l locale, m metric) string {
	if len(m.Series) == 0 {
		return `<div class="empty">` + html.EscapeString(message(l, "page.tech.chartEmpty")) + `</div>`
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
	b.WriteString(`<svg viewBox="0 0 760 360" role="img" aria-label="` + html.EscapeString(message(l, "page.tech.chartAria")) + `">`)
	for v := 0.0; v <= topVal+0.01; v += step {
		yy := y(v)
		fmt.Fprintf(&b, `<line x1="%d" y1="%.1f" x2="%d" y2="%.1f" stroke="var(--border)"/>`, left, yy, width-right, yy)
		fmt.Fprintf(&b, `<text x="%d" y="%.1f" text-anchor="end" fill="var(--text-muted)" font-size="11">%.0f%%</text>`, left-8, yy+4, v)
	}
	for i, p := range m.Series {
		fmt.Fprintf(&b, `<text x="%.1f" y="%d" text-anchor="middle" fill="var(--text-muted)" font-size="11">%s</text>`, x(i), height-16, html.EscapeString(shortMonthFor(l, p.Date)))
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
	return techPageFor(langRU, name, base, m)
}

func techMetadata(l locale, name string, m metric) (string, string) {
	title := messagef(l, "page.tech.title", m.Label, ecoRu(m.Eco), sphereName(l, name))
	desc := messagef(l, "page.tech.description", m.Label, ecoRu(m.Eco), sphereName(l, name), fmtPct(m.Start), fmtPct(m.End))
	return title, desc
}

func techPageFor(l locale, name string, base *sphere, m metric) []byte {
	slug := sphereSlug(name)
	path := "/sphere/" + slug + "/tech/" + m.ID
	rows := base.Metrics[name]
	var b strings.Builder
	title, desc := techMetadata(l, name, m)
	fmt.Fprintf(&b, `<!doctype html>
<html lang="%s" data-theme="dark" data-accent="radar">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width,initial-scale=1">
%s<link rel="stylesheet" href="%stokens.css">
<link rel="stylesheet" href="%scomponents.css">
</head>
<body class="tech-page">
<div class="shell">
<header class="bar">
  <a class="brand" href="%s">%s</a>
  <span class="brand-note">%s</span>
  %s
  <div class="health"><span>%s</span></div>
</header>
<nav class="crumbs" aria-label="%s">
  <a href="%s">← %s</a>
  <span>/</span>
  <a href="%s">%s</a>
  <span>/</span>
  <span>%s</span>
</nav>
`, l, seoBlock(l, path, title, desc)+structuredData(l, path, title, desc, "TechArticle", base.Generated), localePath(l, "/"), localePath(l, "/"), localePath(l, "/"), html.EscapeString(message(l, "brand")), html.EscapeString(message(l, "tagline")), langSwitch(l, path, ""), html.EscapeString(messagef(l, "slice", longDateFor(l, base.To))), html.EscapeString(message(l, "nav.label")), localePath(l, "/sphere/"+slug), html.EscapeString(sphereName(l, name)), localePath(l, "/sphere/"+slug), html.EscapeString(sphereName(l, name)), html.EscapeString(m.Label))
	b.WriteString(`
<header class="tech-head">
  <div>
    <p class="eyebrow">` + html.EscapeString(messagef(l, "page.tech.eyebrow", ecoRu(m.Eco), slotText(l, m.Eco, m.Slot, m.SlotLabel))) + `</p>
    <h1 class="tech-title">` + html.EscapeString(m.Label) + `</h1>
    <p class="tech-deck">` + html.EscapeString(messagef(l, "page.tech.deck", fmtPct(m.Start), fmtPct(m.End), fmtPct(m.ImpStart), fmtPct(m.ImpEnd))))
	if m.Replacement != "" {
		b.WriteString(html.EscapeString(messagef(l, "page.tech.deckReplacement", m.Replacement)))
	}
	b.WriteString(`</p>
  </div>
  <span class="state-pill ` + html.EscapeString(m.State) + `"><span class="dot ` + html.EscapeString(m.State) + `"></span>` + html.EscapeString(stateText(l, m.State)) + `</span>
</header>
`)
	deltaClass := "keep"
	if m.Growth < 0 {
		deltaClass = "risk"
	}
	codeValue := "—"
	codeNote := message(l, "page.tech.codeSampleSmall")
	if m.ImpDenom > 0 {
		codeValue = fmtPct(m.ImpStart) + " → " + fmtPct(m.ImpEnd)
		codeNote = messagef(l, "page.tech.codeSampleNote", m.ImpRepos, m.ImpDenom)
	}
	deltaNote := ""
	if m.ImpDenom > 0 {
		deltaNote = messagef(l, "page.tech.codeDelta", signedNum(m.ImpGrowth))
	}
	b.WriteString(`<dl class="facts">
  <div class="fact"><dt>` + html.EscapeString(message(l, "page.tech.repos")) + `</dt><dd>` + fmt.Sprintf("%d", m.Repos) + `</dd><small>` + html.EscapeString(messagef(l, "page.tech.ofSphere", m.Denom)) + `</small></div>
  <div class="fact"><dt>` + html.EscapeString(message(l, "page.tech.inManifest")) + `</dt><dd>` + fmtPct(m.End) + `</dd><small>` + html.EscapeString(messagef(l, "page.tech.was", fmtPct(m.Start), m.Repos)) + `</small></div>
  <div class="fact"><dt>` + html.EscapeString(message(l, "page.tech.inCode")) + `</dt><dd>` + codeValue + `</dd><small>` + html.EscapeString(codeNote) + `</small></div>
  <div class="fact"><dt>` + html.EscapeString(message(l, "page.tech.deltaThree")) + `</dt><dd class="` + deltaClass + `">` + signedNum(m.Growth) + ` ` + html.EscapeString(message(l, "unit.points")) + `</dd><small>` + html.EscapeString(deltaNote) + `</small></div>
</dl>
`)
	b.WriteString(`<div class="tech-grid">
  <section class="panel">
    <div class="panel-head"><div><h2>` + html.EscapeString(message(l, "page.tech.penetration")) + `</h2><p>` + html.EscapeString(messagef(l, "page.tech.penetrationNote", m.Label)) + `</p></div><span class="panel-side">` + html.EscapeString(messagef(l, "page.tech.slices", len(m.Series))) + `</span></div>
    <div class="wide-chart">` + techChart(l, m) + `</div>
    <div class="chart-key"><span><i class="solid-key"></i>` + html.EscapeString(message(l, "page.tech.chartManifest")) + `</span><span><i class="dash-key"></i>` + html.EscapeString(message(l, "page.tech.chartCode")) + `</span></div>
  </section>
  <div class="tech-stack">
`)
	if m.Replacement != "" {
		repl, ok := replacementMetric(rows, m)
		replLabel := html.EscapeString(m.Replacement)
		if ok {
			replLabel = `<a href="` + localePath(l, "/sphere/"+slug+"/tech/"+repl.ID) + `">` + html.EscapeString(repl.Label) + `</a>`
		}
		replDelta := ""
		if ok {
			replDelta = `<span class="replacement-delta">` + signedNum(repl.Growth) + ` ` + html.EscapeString(message(l, "unit.points")) + `</span>`
		}
		button := `<span class="inline-act">` + html.EscapeString(message(l, "page.tech.replacementUnavailable")) + `</span>`
		if ok {
			button = `<a class="btn" href="` + localePath(l, "/sphere/"+slug+"/tech/"+repl.ID) + `">` + html.EscapeString(messagef(l, "page.tech.replacementAction", repl.Label)) + `</a>`
		}
		b.WriteString(`<section class="panel">
    <div class="panel-head"><div><h2>` + html.EscapeString(message(l, "page.tech.replacementTitle")) + `</h2><p>` + html.EscapeString(messagef(l, "page.tech.replacementNote", m.Label)) + `</p></div></div>
    <div class="panel-body">
      <div class="replacement-main">` + replLabel + ` ` + replDelta + `</div>
      <p class="replacement-note">` + html.EscapeString(ecoRu(m.Eco)) + ` · ` + html.EscapeString(slotText(l, m.Eco, m.Slot, m.SlotLabel)) + `</p>
      <div class="replacement-actions">` + button + `<a class="inline-act" href="#method">` + html.EscapeString(message(l, "page.tech.why")) + `</a></div>
    </div>
  </section>
`)
	}
	b.WriteString(`<section class="panel" id="evidence">
    <div class="panel-head"><div><h2>` + html.EscapeString(message(l, "page.tech.evidenceTitle")) + `</h2><p>` + html.EscapeString(messagef(l, "page.tech.evidenceCount", m.EvidenceTotal)) + `</p></div></div>
`)
	if len(m.Evidence) == 0 {
		b.WriteString(`<p class="empty">` + html.EscapeString(message(l, "page.tech.evidenceEmpty")) + `</p>`)
	} else {
		b.WriteString(`<div class="repo-head"><span>` + html.EscapeString(message(l, "page.tech.evidenceRepo")) + `</span><span>` + html.EscapeString(message(l, "page.tech.inManifest")) + `</span><span>` + html.EscapeString(message(l, "page.tech.inCode")) + `</span></div><ul class="repo-list">`)
		for _, e := range m.Evidence {
			b.WriteString(`<li class="repo-item"><div><div class="repo-name">` + html.EscapeString(e.Repo) + `</div><div class="repo-sub">` + html.EscapeString(messagef(l, "page.tech.evidenceFiles", e.Files)) + `</div></div>`)
			b.WriteString(`<span class="repo-flag ` + yesClass(e.Manifest) + `">` + yesNo(l, e.Manifest) + `</span>`)
			b.WriteString(`<span class="repo-flag ` + yesClass(e.Code) + `">` + yesNo(l, e.Code) + `</span></li>`)
		}
		b.WriteString(`</ul>`)
		if m.EvidenceTotal > len(m.Evidence) {
			b.WriteString(`<div class="panel-hint">` + html.EscapeString(messagef(l, "page.tech.evidenceMore", len(m.Evidence), m.EvidenceTotal)) + `</div>`)
		}
	}
	b.WriteString(`</section>
  </div>
</div>
<details class="method" id="method">
  <summary>` + html.EscapeString(message(l, "page.tech.whyTitle")) + `</summary>
  <p>` + html.EscapeString(stateExplain(l, m)) + ` ` + html.EscapeString(actionText(l, m.Action)) + `. ` + messagef(l, "page.tech.whySuffix", "#method") + `</p>
</details>
<footer class="foot">` + html.EscapeString(messagef(l, "page.sphere.footer", longDateFor(l, base.To))) + ` ` + html.EscapeString(message(l, "page.tech.footerSphere")) + `<a href="` + localePath(l, "/sphere/"+slug) + `">` + html.EscapeString(sphereName(l, name)) + `</a> · ` + feedbackFooterLink(l) + `</footer>
</div>
</body>
</html>`)
	return []byte(b.String())
}

func yesNo(l locale, v bool) string {
	if v {
		return html.EscapeString(message(l, "yes"))
	}
	return html.EscapeString(message(l, "no"))
}

func yesClass(v bool) string {
	if v {
		return "yes"
	}
	return ""
}
