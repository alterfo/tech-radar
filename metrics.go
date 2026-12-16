package main

import (
	"sort"
	"strings"
	"time"
)

type tech struct {
	ID       string
	Label    string
	Category string
	Slot     string
	Eco      string
	Names    []string
}

type metric struct {
	ID            string         `json:"id"`
	Label         string         `json:"label"`
	Category      string         `json:"category"`
	Slot          string         `json:"slot"`
	SlotLabel     string         `json:"slotLabel"`
	Eco           string         `json:"eco"`
	Start         float64        `json:"start"`
	End           float64        `json:"end"`
	Growth        float64        `json:"growth"`
	Repos         int            `json:"repos"`
	Denom         int            `json:"denom"`
	ImpStart      float64        `json:"impStart"`
	ImpEnd        float64        `json:"impEnd"`
	ImpGrowth     float64        `json:"impGrowth"`
	ImpRepos      int            `json:"impRepos"`
	ImpDenom      int            `json:"impDenom"`
	ImpFiles      int            `json:"impFiles"`
	Adopters      []string       `json:"adopters,omitempty"`
	Collections   []string       `json:"collections"`
	State         string         `json:"state"`
	Action        string         `json:"action"`
	Replacement   string         `json:"replacement,omitempty"`
	ReplGrowth    float64        `json:"replGrowth,omitempty"`
	Series        []seriesPoint  `json:"series,omitempty"`
	Evidence      []repoEvidence `json:"evidence,omitempty"`
	EvidenceTotal int            `json:"evidenceTotal,omitempty"`
}

type seriesPoint struct {
	Date     string   `json:"date"`
	Manifest float64  `json:"manifest"`
	Code     *float64 `json:"code,omitempty"`
}

type repoEvidence struct {
	Repo     string `json:"repo"`
	Manifest bool   `json:"manifest"`
	Code     bool   `json:"code"`
	Files    int    `json:"files"`
}

type payload struct {
	Generated   string   `json:"generated"`
	From        string   `json:"from"`
	To          string   `json:"to"`
	Repos       int      `json:"repos"`
	Collections []string `json:"collections"`
	Ecos        []string `json:"ecos"`
	Techs       []metric `json:"techs"`
}

func depsSet(s sample) map[string]bool {
	m := make(map[string]bool, len(s.Deps))
	for _, d := range s.Deps {
		m[d] = true
	}
	return m
}

func ecoAt(r repoResult, eco string, at time.Time) []sample {
	var best time.Time
	var out []sample
	for _, s := range r.Samples {
		if s.Eco != eco || s.Date.After(at) {
			continue
		}
		if best.IsZero() || s.Date.After(best) {
			best = s.Date
			out = out[:0]
		}
		if s.Date.Equal(best) {
			out = append(out, s)
		}
	}
	return out
}

func matchesAny(t tech, ss []sample) bool {
	for _, s := range ss {
		if t.isSelf(s.Name) {
			continue
		}
		if t.matchDeps(depsSet(s)) {
			return true
		}
	}
	return false
}

func impsSet(s sample) map[string]bool {
	m := make(map[string]bool, len(s.Imps))
	for _, d := range s.Imps {
		m[d] = true
	}
	return m
}

func matchesImps(t tech, ss []sample) bool {
	for _, s := range ss {
		if t.isSelf(s.Name) {
			continue
		}
		if t.matchDeps(impsSet(s)) {
			return true
		}
	}
	return false
}

func compute(results []repoResult, from, to time.Time) payload {
	p := payload{
		Generated: to.Format("2006-01-02"),
		From:      from.Format("2006-01-02"),
		To:        to.Format("2006-01-02"),
	}
	seenColl := map[string]bool{}
	seenEco := map[string]bool{}
	for _, r := range results {
		if len(r.Samples) == 0 {
			continue
		}
		p.Repos++
		if !seenColl[r.Collection] {
			seenColl[r.Collection] = true
			p.Collections = append(p.Collections, r.Collection)
		}
		for _, s := range r.Samples {
			seenEco[s.Eco] = true
		}
	}
	sort.Strings(p.Collections)
	for e := range seenEco {
		p.Ecos = append(p.Ecos, e)
	}
	sort.Strings(p.Ecos)

	startDen := map[string]int{}
	endDen := map[string]int{}
	impStartDen := map[string]int{}
	impEndDen := map[string]int{}
	for _, r := range results {
		for _, e := range p.Ecos {
			s0, s1 := ecoAt(r, e, from), ecoAt(r, e, to)
			if len(s0) > 0 {
				startDen[e]++
				if hasImps(s0) {
					impStartDen[e]++
				}
			}
			if len(s1) > 0 {
				endDen[e]++
				if hasImps(s1) {
					impEndDen[e]++
				}
			}
		}
	}

	collOf := map[string]string{}
	for _, r := range results {
		collOf[r.Repo] = r.Collection
	}

	for _, t := range techs {
		var endN, startN int
		colls := map[string]bool{}
		for _, r := range results {
			ss := ecoAt(r, t.Eco, to)
			if len(ss) == 0 {
				continue
			}
			if matchesAny(t, ss) {
				endN++
				colls[collOf[r.Repo]] = true
			}
			if s0 := ecoAt(r, t.Eco, from); len(s0) > 0 && matchesAny(t, s0) {
				startN++
			}
		}
		if endN == 0 {
			continue
		}
		m := metric{ID: t.ID, Label: t.Label, Category: t.Category, Slot: t.Slot, SlotLabel: slotLabel(t.Eco, t.Slot), Eco: t.Eco, Repos: endN, Denom: endDen[t.Eco]}
		if endDen[t.Eco] > 0 {
			m.End = float64(endN) / float64(endDen[t.Eco]) * 100
		}
		if startDen[t.Eco] > 0 {
			m.Start = float64(startN) / float64(startDen[t.Eco]) * 100
		}
		m.Growth = m.End - m.Start
		var impEnd, impStart int
		for _, r := range results {
			if ss := ecoAt(r, t.Eco, to); len(ss) > 0 && hasImps(ss) && matchesImps(t, ss) {
				impEnd++
			}
			if ss := ecoAt(r, t.Eco, from); len(ss) > 0 && hasImps(ss) && matchesImps(t, ss) {
				impStart++
			}
		}
		if m.Denom < 3 {
			continue
		}
		m.ImpRepos, m.ImpDenom = impEnd, impEndDen[t.Eco]
		files := 0
		adopters := make([]string, 0, 6)
		for _, r := range results {
			ss := ecoAt(r, t.Eco, to)
			if len(ss) == 0 {
				continue
			}
			hit := false
			for _, sm := range ss {
				for spec, n := range sm.ImpFiles {
					if t.matchDeps(map[string]bool{spec: true}) {
						files += n
						hit = true
					}
				}
				if len(sm.Imps) > 0 && matchesImps(t, []sample{sm}) {
					hit = true
				}
			}
			if hit && len(adopters) < 6 {
				adopters = append(adopters, r.Repo)
			}
		}
		m.ImpFiles = files
		sort.Strings(adopters)
		m.Adopters = adopters
		if impEndDen[t.Eco] > 0 {
			m.ImpEnd = float64(impEnd) / float64(impEndDen[t.Eco]) * 100
		}
		if impStartDen[t.Eco] > 0 {
			m.ImpStart = float64(impStart) / float64(impStartDen[t.Eco]) * 100
		}
		m.ImpGrowth = m.ImpEnd - m.ImpStart
		for c := range colls {
			m.Collections = append(m.Collections, c)
		}
		sort.Strings(m.Collections)
		m.Series = techSeries(results, t, from, to)
		m.EvidenceTotal, m.Evidence = techEvidence(results, t, to)
		p.Techs = append(p.Techs, m)
	}
	sort.Slice(p.Techs, func(i, j int) bool { return p.Techs[i].Label < p.Techs[j].Label })
	classifyMetrics(p.Techs)
	return p
}

const stateStandard = "standard"

func classifyMetrics(ms []metric) {
	bySlot := map[string][]int{}
	for i := range ms {
		k := ms[i].Eco + "|" + ms[i].Slot
		bySlot[k] = append(bySlot[k], i)
	}
	for i := range ms {
		m := &ms[i]
		var repl *metric
		if m.Growth < 0 || m.ImpGrowth < 0 {
			best := -1e9
			for _, j := range bySlot[m.Eco+"|"+m.Slot] {
				c := &ms[j]
				if c.ID == m.ID || c.Growth < 3 || c.End < 3 {
					continue
				}
				if c.Growth > best {
					best, repl = c.Growth, c
				}
			}
		}
		m.State, m.Action = classify(*m, repl)
		if repl != nil && (m.State == "removed" || m.State == "fading") {
			m.Replacement, m.ReplGrowth = repl.Label, repl.Growth
		}
	}
}

func classify(m metric, repl *metric) (string, string) {
	codeFalls := m.ImpDenom >= 3 && m.ImpGrowth <= -5
	switch {
	case codeFalls && m.Growth > -5:
		return "fading", "не добавлять новое"
	case m.Growth <= -5:
		if repl != nil {
			return "removed", "заменить"
		}
		return "removed", "убрать"
	case m.End >= 50 && m.Growth > -5:
		return stateStandard, "оставить"
	case m.Growth >= 8 && m.End >= 10:
		return "rising", "можно брать"
	}
	return "niche", "по ситуации"
}

func hasImps(ss []sample) bool {
	for _, s := range ss {
		if len(s.Imps) > 0 {
			return true
		}
	}
	return false
}

func (t tech) matchDeps(ds map[string]bool) bool {
	for _, n := range t.Names {
		if strings.HasSuffix(n, "*") && strings.HasPrefix(n, "*") {
			mid := strings.Trim(n, "*")
			for d := range ds {
				if strings.Contains(d, mid) {
					return true
				}
			}
		} else if strings.HasSuffix(n, "*") {
			p := strings.TrimSuffix(n, "*")
			for d := range ds {
				if strings.HasPrefix(d, p) {
					return true
				}
			}
		} else if ds[n] {
			return true
		}
	}
	return false
}

func (t tech) isSelf(name string) bool {
	if name == "" {
		return false
	}
	for _, n := range t.Names {
		if n == name {
			return true
		}
	}
	return false
}

func techSeries(results []repoResult, t tech, from, to time.Time) []seriesPoint {
	dates := spread(from, to, 7)
	out := make([]seriesPoint, 0, len(dates))
	for _, d := range dates {
		p := seriesPoint{Date: d.Format("2006-01-02")}
		var n, den, code, impDen int
		for _, r := range results {
			ss := ecoAt(r, t.Eco, d)
			if len(ss) == 0 {
				continue
			}
			den++
			if matchesAny(t, ss) {
				n++
			}
			if hasImps(ss) {
				impDen++
				if matchesImps(t, ss) {
					code++
				}
			}
		}
		if den > 0 {
			p.Manifest = float64(n) / float64(den) * 100
		}
		if impDen > 0 {
			v := float64(code) / float64(impDen) * 100
			p.Code = &v
		}
		out = append(out, p)
	}
	return out
}

func techEvidence(results []repoResult, t tech, at time.Time) (int, []repoEvidence) {
	all := make([]repoEvidence, 0, 8)
	for _, r := range results {
		ss := ecoAt(r, t.Eco, at)
		if len(ss) == 0 {
			continue
		}
		manifest := matchesAny(t, ss)
		code := hasImps(ss) && matchesImps(t, ss)
		if !manifest && !code {
			continue
		}
		files := 0
		for _, sm := range ss {
			for spec, n := range sm.ImpFiles {
				if t.matchDeps(map[string]bool{spec: true}) {
					files += n
				}
			}
		}
		all = append(all, repoEvidence{Repo: r.Repo, Manifest: manifest, Code: code, Files: files})
	}
	sort.Slice(all, func(i, j int) bool {
		if all[i].Code != all[j].Code {
			return all[i].Code
		}
		return all[i].Repo < all[j].Repo
	})
	total := len(all)
	if len(all) > 12 {
		all = all[:12]
	}
	return total, all
}
