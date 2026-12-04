package main

import (
	"encoding/json"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

type suggestion struct {
	Full   string `json:"full"`
	Eco    string `json:"eco"`
	Sphere string `json:"sphere"`
	Stars  int    `json:"stars"`
	Known  bool   `json:"known"`
}

type suggestEntry struct {
	at    time.Time
	items []suggestion
}

type suggester struct {
	mu    sync.Mutex
	local map[string]string
	eco   map[string]string
	cache map[string]suggestEntry
}

func newSuggester(cfg config, dir string) *suggester {
	ix := &suggester{local: map[string]string{}, eco: map[string]string{}, cache: map[string]suggestEntry{}}
	for _, c := range cfg.Collections {
		for _, r := range c.Repos {
			key := strings.ToLower(r)
			if _, ok := ix.local[key]; !ok {
				ix.local[key] = c.Name
			}
		}
	}
	ix.loadEco(dir)
	return ix
}

func (ix *suggester) loadEco(dir string) {
	files, err := filepath.Glob(filepath.Join(dir, "*.json"))
	if err != nil {
		return
	}
	for _, f := range files {
		raw, err := os.ReadFile(f)
		if err != nil {
			continue
		}
		var c struct {
			Repo    string   `json:"repo"`
			Samples []sample `json:"samples"`
		}
		if json.Unmarshal(raw, &c) != nil || len(c.Samples) == 0 {
			continue
		}
		if e := c.Samples[len(c.Samples)-1].Eco; e != "" {
			ix.eco[strings.ToLower(c.Repo)] = e
		}
	}
}

func langEco(lang string) string {
	switch strings.ToLower(lang) {
	case "typescript", "javascript":
		return "js"
	case "go":
		return "go"
	case "rust":
		return "rust"
	case "java", "kotlin", "scala":
		return "java"
	case "python":
		return "python"
	case "c", "c++", "objective-c":
		return "c"
	}
	return ""
}

func (ix *suggester) localMatches(q string) []suggestion {
	q = strings.ToLower(q)
	var pref, sub []suggestion
	for full, sphere := range ix.local {
		name := full
		if i := strings.LastIndex(full, "/"); i >= 0 {
			name = full[i+1:]
		}
		switch {
		case strings.HasPrefix(name, q) || strings.HasPrefix(full, q):
			pref = append(pref, suggestion{Full: full, Sphere: sphere, Known: true})
		case strings.Contains(full, q):
			sub = append(sub, suggestion{Full: full, Sphere: sphere, Known: true})
		}
	}
	sort.Slice(pref, func(i, j int) bool { return pref[i].Full < pref[j].Full })
	sort.Slice(sub, func(i, j int) bool { return sub[i].Full < sub[j].Full })
	out := append(pref, sub...)
	for i := range out {
		out[i].Eco = ix.eco[strings.ToLower(out[i].Full)]
	}
	return out
}

type ghSearch struct {
	Items []struct {
		FullName string `json:"full_name"`
		Language string `json:"language"`
		Stars    int    `json:"stargazers_count"`
		Archived bool   `json:"archived"`
		Fork     bool   `json:"fork"`
	} `json:"items"`
}

func (ix *suggester) remote(q string) []suggestion {
	if strings.Contains(q, "/") {
		return ix.direct(q)
	}
	raw := "https://api.github.com/search/repositories?q=" + url.QueryEscape(q+" in:name") + "&sort=stars&order=desc&per_page=15"
	var res ghSearch
	if err := apiGet(raw, &res); err != nil {
		return nil
	}
	low := strings.ToLower(q)
	out := make([]suggestion, 0, len(res.Items))
	for _, it := range res.Items {
		if it.Archived || it.Fork {
			continue
		}
		name := it.FullName[strings.LastIndex(it.FullName, "/")+1:]
		if !strings.HasPrefix(strings.ToLower(name), low) {
			continue
		}
		out = append(out, suggestion{Full: it.FullName, Eco: langEco(it.Language), Stars: it.Stars})
	}
	return out
}

func (ix *suggester) direct(q string) []suggestion {
	var repo struct {
		FullName string `json:"full_name"`
		Language string `json:"language"`
		Stars    int    `json:"stargazers_count"`
		Archived bool   `json:"archived"`
	}
	if err := apiGet("https://api.github.com/repos/"+q, &repo); err != nil {
		return nil
	}
	return []suggestion{{Full: repo.FullName, Eco: langEco(repo.Language), Stars: repo.Stars}}
}

func (ix *suggester) query(q string, limit int) []suggestion {
	q = strings.TrimSpace(q)
	if len(q) < 2 || len(q) > 64 {
		return nil
	}
	key := strings.ToLower(q)
	ix.mu.Lock()
	if e, ok := ix.cache[key]; ok && time.Since(e.at) < 10*time.Minute {
		ix.mu.Unlock()
		return e.items
	}
	ix.mu.Unlock()

	out := make([]suggestion, 0, limit)
	seen := map[string]bool{}
	for _, s := range ix.localMatches(key) {
		if len(out) >= limit {
			break
		}
		seen[strings.ToLower(s.Full)] = true
		out = append(out, s)
	}
	if len(out) < limit {
		for _, s := range ix.remote(q) {
			l := strings.ToLower(s.Full)
			if seen[l] {
				continue
			}
			if sp, ok := ix.local[l]; ok {
				s.Sphere, s.Known = sp, true
			}
			seen[l] = true
			out = append(out, s)
			if len(out) >= limit {
				break
			}
		}
	}
	ix.mu.Lock()
	if len(ix.cache) > 512 {
		ix.cache = map[string]suggestEntry{}
	}
	ix.cache[key] = suggestEntry{at: time.Now(), items: out}
	ix.mu.Unlock()
	return out
}
