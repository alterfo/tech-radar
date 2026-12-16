package main

import "testing"

func TestTechSeriesUsesSampleDatesAndMarksMissingCode(t *testing.T) {
	from, to := parseDate("2023-01-01"), parseDate("2026-01-01")
	tc := tech{ID: "webpack", Label: "Webpack", Eco: "js", Names: []string{"webpack"}}
	dates := spread(from, to, 7)
	mk := func(repo string, deps []string) repoResult {
		r := repoResult{Repo: repo}
		for i, d := range dates {
			s := sample{Date: d, Eco: "js", Deps: deps}
			if (i == 0 || i == len(dates)-1) && repo == "a" {
				s.Imps = deps
			}
			r.Samples = append(r.Samples, s)
		}
		return r
	}
	series := techSeries([]repoResult{mk("a", []string{"webpack"}), mk("b", []string{"react"})}, tc, from, to)
	if len(series) != 7 {
		t.Fatalf("series len = %d, want 7", len(series))
	}
	for i, p := range series {
		if p.Manifest != 50 {
			t.Errorf("series[%d].manifest = %v, want 50", i, p.Manifest)
		}
		hasCode := p.Code != nil
		if want := i == 0 || i == 6; hasCode != want {
			t.Errorf("series[%d].code present = %v, want %v", i, hasCode, want)
		}
		if hasCode && *p.Code != 100 {
			t.Errorf("series[%d].code = %v, want 100", i, *p.Code)
		}
	}
}

func TestTechEvidenceListsManifestAndCode(t *testing.T) {
	at := parseDate("2026-01-01")
	tc := tech{ID: "webpack", Label: "Webpack", Eco: "js", Names: []string{"webpack"}}
	results := []repoResult{
		{Repo: "a", Samples: []sample{{Date: at, Eco: "js", Deps: []string{"webpack"}, Imps: []string{"webpack"}, ImpFiles: map[string]int{"webpack": 2}}}},
		{Repo: "b", Samples: []sample{{Date: at, Eco: "js", Deps: []string{"webpack"}}}},
		{Repo: "c", Samples: []sample{{Date: at, Eco: "js", Deps: []string{"react"}}}},
	}
	total, ev := techEvidence(results, tc, at)
	if total != 2 || len(ev) != 2 {
		t.Fatalf("evidence total = %d len = %d, want 2", total, len(ev))
	}
	if ev[0].Repo != "a" || !ev[0].Manifest || !ev[0].Code || ev[0].Files != 2 {
		t.Errorf("first evidence = %+v", ev[0])
	}
	if ev[1].Repo != "b" || !ev[1].Manifest || ev[1].Code {
		t.Errorf("second evidence = %+v", ev[1])
	}
}
