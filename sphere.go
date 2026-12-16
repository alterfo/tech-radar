package main

import (
	"encoding/json"
	"fmt"
	"os"
	"sort"
	"time"
)

type sphere struct {
	Generated string              `json:"generated"`
	From      string              `json:"from"`
	To        string              `json:"to"`
	Ecos      []string            `json:"ecos"`
	Repos     map[string]int      `json:"repos"`
	Missing   int                 `json:"missing,omitempty"`
	Metrics   map[string][]metric `json:"metrics"`
}

type projTech struct {
	ID        string `json:"id"`
	Label     string `json:"label"`
	Category  string `json:"category"`
	SlotLabel string `json:"slotLabel"`
	Eco       string `json:"eco"`
	Repos     int    `json:"repos"`
}

type verdictRow struct {
	ID          string   `json:"id"`
	Label       string   `json:"label"`
	Category    string   `json:"category"`
	Slot        string   `json:"slot"`
	SlotLabel   string   `json:"slotLabel"`
	Eco         string   `json:"eco"`
	Mine        int      `json:"mine"`
	Start       float64  `json:"start"`
	End         float64  `json:"end"`
	Growth      float64  `json:"growth"`
	Denom       int      `json:"denom"`
	ImpStart    float64  `json:"impStart"`
	ImpEnd      float64  `json:"impEnd"`
	ImpGrowth   float64  `json:"impGrowth"`
	ImpRepos    int      `json:"impRepos"`
	ImpDenom    int      `json:"impDenom"`
	ImpFiles    int      `json:"impFiles"`
	Adopters    []string `json:"adopters,omitempty"`
	Verdict     string   `json:"verdict"`
	Action      string   `json:"action"`
	Replacement string   `json:"replacement,omitempty"`
	ReplGrowth  float64  `json:"replGrowth,omitempty"`
}

type scanResult struct {
	Target        string         `json:"target"`
	Collection    bool           `json:"collection,omitempty"`
	Sphere        string         `json:"sphere"`
	From          string         `json:"from"`
	To            string         `json:"to"`
	Repos         int            `json:"repos"`
	Pkgs          int            `json:"pkgs"`
	Failed        []string       `json:"failed"`
	Ecos          map[string]int `json:"ecos"`
	Mine          []projTech     `json:"mine"`
	Rows          []verdictRow   `json:"rows"`
	SphereMetrics []metric       `json:"sphereMetrics"`
	Baseline      string         `json:"baseline"`
	Elapsed       string         `json:"elapsed"`
	CompareTo     string         `json:"compareTo,omitempty"`
	Compare       []deltaRow     `json:"compare,omitempty"`
}

func buildBaseline(cfg config, from, to time.Time, workers int, refresh bool) sphere {
	dates := spread(from, to, 7)
	s := sphere{
		Generated: time.Now().UTC().Format(time.RFC3339),
		From:      from.Format("2006-01-02"),
		To:        to.Format("2006-01-02"),
		Repos:     map[string]int{},
		Metrics:   map[string][]metric{},
	}
	seen := map[string]bool{}
	for _, c := range cfg.Collections {
		results := scanAll([]collection{c}, workers, refresh, dates)
		p := compute(results, from, to)
		if p.Techs == nil {
			p.Techs = []metric{}
		}
		s.Metrics[c.Name] = p.Techs
		s.Repos[c.Name] = p.Repos
		for _, e := range p.Ecos {
			if !seen[e] {
				seen[e] = true
				s.Ecos = append(s.Ecos, e)
			}
		}
	}
	uniq := map[string]bool{}
	for _, c := range cfg.Collections {
		for _, r := range c.Repos {
			uniq[r] = true
		}
	}
	got := 0
	for _, n := range s.Repos {
		got += n
	}
	if got < len(uniq) {
		s.Missing = len(uniq) - got
		fmt.Fprintf(os.Stderr, "baseline incomplete: %d of %d repositories\n", got, len(uniq))
	}
	sort.Strings(s.Ecos)
	return s
}

func loadSphere(path string) (*sphere, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var s sphere
	if err := json.Unmarshal(b, &s); err != nil {
		return nil, err
	}
	return &s, nil
}

func projectTechs(results []repoResult, to time.Time) []projTech {
	count := map[string]int{}
	for _, r := range results {
		for _, t := range techs {
			if len(ecoAt(r, t.Eco, to)) == 0 {
				continue
			}
			ss := ecoAt(r, t.Eco, to)
			if matchesAny(t, ss) {
				count[t.ID]++
			}
		}
	}
	out := make([]projTech, 0, len(count))
	for _, t := range techs {
		if n, ok := count[t.ID]; ok {
			out = append(out, projTech{ID: t.ID, Label: t.Label, Category: t.Category, SlotLabel: slotLabel(t.Eco, t.Slot), Eco: t.Eco, Repos: n})
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Eco != out[j].Eco {
			return out[i].Eco < out[j].Eco
		}
		return out[i].Repos > out[j].Repos
	})
	return out
}

func join(sphereName string, s *sphere, mine []projTech, repos int, failed []string, ecos map[string]int, elapsed string, collection bool) scanResult {
	base := s.Metrics[sphereName]
	byID := map[string]metric{}
	for _, m := range base {
		byID[m.ID] = m
	}
	res := scanResult{
		Sphere:        sphereName,
		Collection:    collection,
		From:          s.From,
		To:            s.To,
		Repos:         repos,
		Failed:        failed,
		Ecos:          map[string]int{},
		Mine:          mine,
		Baseline:      s.Generated,
		Elapsed:       elapsed,
		SphereMetrics: base,
	}
	mineIDs := map[string]int{}
	for _, t := range mine {
		mineIDs[t.ID] = t.Repos
	}
	absentShown := 0
	for _, t := range techs {
		m, known := byID[t.ID]
		if !known && t.ID == "" {
			continue
		}
		n := mineIDs[t.ID]
		if n == 0 && !known {
			continue
		}
		row := verdictRow{ID: t.ID, Label: t.Label, Category: t.Category, Slot: t.Slot, SlotLabel: slotLabel(t.Eco, t.Slot), Eco: t.Eco, Mine: n, Denom: m.Denom, Start: m.Start, End: m.End, Growth: m.Growth,
			ImpStart: m.ImpStart, ImpEnd: m.ImpEnd, ImpGrowth: m.ImpGrowth, ImpRepos: m.ImpRepos, ImpDenom: m.ImpDenom,
			ImpFiles: m.ImpFiles, Adopters: m.Adopters, Action: m.Action,
			Replacement: m.Replacement, ReplGrowth: m.ReplGrowth}
		switch {
		case !known:
			if n == 0 || collection {
				continue
			}
			row.Verdict = "local"
			row.Action = "решать самому"
		case n > 0:
			row.Verdict = m.State
		case m.State == "removed" || m.State == "fading":
			row.Verdict = m.State
		case ecos[t.Eco] == 0 || absentShown >= 3:
			continue
		case m.State == stateStandard:
			row.Verdict = "absent"
			row.Action = "добавить"
			absentShown++
		case m.State == "rising":
			row.Verdict = "absent"
			row.Action = "брать, если нужен слот"
			absentShown++
		default:
			continue
		}
		res.Rows = append(res.Rows, row)
	}
	sort.SliceStable(res.Rows, func(i, j int) bool {
		rank := func(v string) int {
			switch v {
			case "removed":
				return 0
			case "fading":
				return 1
			case "absent":
				return 2
			case stateStandard:
				return 3
			case "rising":
				return 4
			case "niche":
				return 5
			}
			return 6
		}
		a, b := res.Rows[i], res.Rows[j]
		if rank(a.Verdict) != rank(b.Verdict) {
			return rank(a.Verdict) < rank(b.Verdict)
		}
		return a.Growth > b.Growth
	})
	return res
}
