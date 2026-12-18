package main

import (
	"crypto/rand"
	"embed"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
)

//go:embed web/app.html web/tokens.css web/components.css web/fonts web/og-ru.png web/og-et.png
var appFS embed.FS

var (
	reRepo = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,38}/[A-Za-z0-9._-]{1,100}$`)
	reOrg  = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9-]{0,38}$`)
)

const (
	maxReposPerJob = 20
	maxOrgRepos    = 30
	jobTTL         = time.Hour
	scansPerHour   = 40
	scansNoToken   = 7
)

type jobState struct {
	ID      string      `json:"id"`
	State   string      `json:"state"`
	Step    string      `json:"step"`
	Error   string      `json:"error,omitempty"`
	Result  *scanResult `json:"result,omitempty"`
	Created time.Time   `json:"created"`
}

type scanner struct {
	mu       sync.Mutex
	jobs     map[string]*jobState
	queue    chan *pendingJob
	order    []*pendingJob
	cfg      config
	base     *sphere
	cache    map[string]*scanResult
	from, to time.Time
	dir      string
	hourMu   sync.Mutex
	hourFrom time.Time
	hourN    int
	hourMax  int
	busy     int
	mon      *monitor
}

type pendingJob struct {
	j          *jobState
	targets    []string
	sphere     string
	ip         string
	collection bool
	compareTo  time.Time
	lang       locale
}

func newScanner(cfg config, base *sphere, dir string, from, to time.Time) *scanner {
	s := &scanner{
		jobs:    map[string]*jobState{},
		queue:   make(chan *pendingJob, 64),
		cfg:     cfg,
		base:    base,
		cache:   map[string]*scanResult{},
		from:    from,
		to:      to,
		hourMax: scansPerHour,
		dir:     dir,
	}
	if apiToken == "" {
		s.hourMax = scansNoToken
	}
	for i := 0; i < 2; i++ {
		go s.worker()
	}
	go s.sweep()
	return s
}

func newID() string {
	b := make([]byte, 12)
	rand.Read(b)
	return hex.EncodeToString(b)
}

func (s *scanner) sweep() {
	for range time.Tick(5 * time.Minute) {
		s.mu.Lock()
		for id, j := range s.jobs {
			if time.Since(j.Created) > jobTTL {
				delete(s.jobs, id)
			}
		}
		s.mu.Unlock()
	}
}

func (s *scanner) take(n int) bool {
	s.hourMu.Lock()
	defer s.hourMu.Unlock()
	if time.Since(s.hourFrom) > time.Hour {
		s.hourFrom = time.Now()
		s.hourN = 0
	}
	if s.hourN+n > s.hourMax {
		return false
	}
	s.hourN += n
	return true
}

func (s *scanner) submit(targets []string, sphereName, ip string, collection bool, compareTo time.Time, l locale) (*jobState, error) {
	key := sphereName + "|" + strings.Join(targets, ",")
	if !compareTo.IsZero() {
		key += "|cmp:" + compareTo.Format("2006-01-02")
	}
	s.mu.Lock()
	if r, ok := s.cache[key]; ok {
		j := &jobState{ID: newID(), State: "done", Result: r, Created: time.Now()}
		s.jobs[j.ID] = j
		if len(s.jobs) > 400 {
			for id, v := range s.jobs {
				if time.Since(v.Created) > 10*time.Minute {
					delete(s.jobs, id)
				}
			}
		}
		s.mu.Unlock()
		return j, nil
	}
	j := &jobState{ID: newID(), State: "queued", Step: message(l, "job.queued"), Created: time.Now()}
	s.jobs[j.ID] = j
	s.mu.Unlock()
	s.queue <- &pendingJob{j: j, targets: targets, sphere: sphereName, ip: ip, collection: collection, compareTo: compareTo, lang: l}
	return j, nil
}

func (s *scanner) get(id string) *jobState {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.jobs[id]
}

func (s *scanner) worker() {
	for p := range s.queue {
		s.run(p)
	}
}

func (s *scanner) set(p *pendingJob, state, step string) {
	s.mu.Lock()
	p.j.State = state
	p.j.Step = step
	s.mu.Unlock()
}

func (s *scanner) run(p *pendingJob) {
	started := time.Now()
	s.set(p, "running", message(p.lang, "job.reading"))
	dates := spread(s.from, s.to, 7)
	results := scanAll([]collection{{Name: p.sphere, Repos: p.targets}}, 4, false, dates)
	okRepos := 0
	pkgs := 0
	failed := []string{}
	reports := []string{}
	ecos := map[string]int{}
	for _, r := range results {
		if len(r.Samples) == 0 {
			failed = append(failed, r.Repo)
			if r.Err != "" {
				reports = append(reports, r.Repo+": "+r.Err)
			}
			continue
		}
		okRepos++
		pkgs += r.Pkgs
		if r.Err != "" {
			reports = append(reports, r.Repo+": "+r.Err)
		}
		seen := map[string]bool{}
		for _, smp := range r.Samples {
			seen[smp.Eco] = true
		}
		for e := range seen {
			ecos[e]++
		}
	}
	s.set(p, "running", message(p.lang, "job.comparing"))
	mine := projectTechs(results, s.to)
	res := join(p.sphere, s.base, mine, okRepos, failed, ecos, time.Since(started).Round(time.Second).String(), p.collection)
	res.Pkgs = pkgs
	res.Target = strings.Join(p.targets, ", ")
	if p.collection {
		res.Target = "готовый набор · " + p.sphere
	}
	res.Ecos = ecos
	if !p.compareTo.IsZero() {
		oldDates := spread(s.from, p.compareTo, 7)
		oldResults := scanAll([]collection{{Name: p.sphere, Repos: p.targets}}, 4, false, oldDates)
		oldMine := projectTechs(oldResults, p.compareTo)
		oldRes := join(p.sphere, s.base, oldMine, okRepos, nil, ecos, "", p.collection)
		res.CompareTo = p.compareTo.Format("2006-01-02")
		res.Compare = diffRows(oldRes.Rows, res.Rows)
	}
	if okRepos == 0 {
		baseMsg := message(p.lang, "job.noManifest")
		msg := baseMsg
		for _, f := range reports {
			if strings.Contains(f, "rate limit") || strings.Contains(f, "403") {
				msg = message(p.lang, "job.rateLimit")
				break
			}
			if strings.Contains(f, "404") {
				msg = message(p.lang, "job.notFound")
				break
			}
		}
		if msg == baseMsg && len(reports) > 0 {
			shown := reports
			if len(shown) > 3 {
				shown = shown[:3]
			}
			msg += ": " + strings.Join(shown, "; ")
			msg += ". " + message(p.lang, "job.supported")
		}
		if s.mon != nil {
			s.mon.scanFailed(msg)
		}
		s.set(p, "error", msg)
		s.mu.Lock()
		p.j.Error = msg
		s.mu.Unlock()
		return
	}
	if s.mon != nil {
		s.mon.scanDone(time.Since(started))
	}
	s.mu.Lock()
	key := p.sphere + "|" + strings.Join(p.targets, ",")
	s.cache[key] = &res
	p.j.Result = &res
	p.j.State = "done"
	p.j.Step = ""
	s.mu.Unlock()
}

type limiter struct {
	mu    sync.Mutex
	hits  map[string][]time.Time
	limit int
	win   time.Duration
}

func newLimiter(limit int, win time.Duration) *limiter {
	l := &limiter{hits: map[string][]time.Time{}, limit: limit, win: win}
	go func() {
		for range time.Tick(10 * time.Minute) {
			l.mu.Lock()
			for k, v := range l.hits {
				if len(v) == 0 || time.Since(v[len(v)-1]) > 2*win {
					delete(l.hits, k)
				}
			}
			l.mu.Unlock()
		}
	}()
	return l
}

func (l *limiter) allow(key string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := time.Now()
	v := l.hits[key]
	cut := 0
	for cut < len(v) && now.Sub(v[cut]) > l.win {
		cut++
	}
	v = v[cut:]
	if len(v) >= l.limit {
		l.hits[key] = v
		return false
	}
	l.hits[key] = append(v, now)
	return true
}

type scanReq struct {
	Target     string `json:"target"`
	Sphere     string `json:"sphere"`
	Collection bool   `json:"collection"`
	CompareTo  string `json:"compareTo"`
}

func clientIP(r *http.Request) string {
	if v := r.Header.Get("X-Forwarded-For"); v != "" {
		parts := strings.Split(v, ",")
		return strings.TrimSpace(parts[len(parts)-1])
	}
	h, _, _ := strings.Cut(r.RemoteAddr, ":")
	return h
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(code)
	json.NewEncoder(w).Encode(v)
}

func serveService(addr string, cfg config, base *sphere, dir string, from, to time.Time, snapDir, stateDir string) error {
	sc := newScanner(cfg, base, dir, from, to)
	sc.mon = newMonitor()
	page := newLimiter(60, time.Minute)
	scanLimit := newLimiter(6, time.Hour)
	suggestLimit := newLimiter(400, time.Hour)
	sg := newSuggester(cfg, dir)
	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/" {
			http.NotFound(w, r)
			return
		}
		if !page.allow(clientIP(r)) {
			http.Error(w, "too many requests", http.StatusTooManyRequests)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		b, err := renderAppFor(langOf(r), r.URL.RawQuery, base)
		if err != nil {
			http.Error(w, "render failed", http.StatusInternalServerError)
			return
		}
		w.Write(b)
	})
	for _, asset := range []string{"tokens.css", "components.css"} {
		name := asset
		mux.HandleFunc("/"+name, func(w http.ResponseWriter, r *http.Request) {
			b, err := appFS.ReadFile("web/" + name)
			if err != nil {
				http.NotFound(w, r)
				return
			}
			w.Header().Set("Content-Type", "text/css; charset=utf-8")
			w.Header().Set("Cache-Control", "public, max-age=600")
			w.Write(b)
		})
	}
	for _, asset := range []string{"og-ru.png", "og-et.png"} {
		name := asset
		mux.HandleFunc("/"+name, func(w http.ResponseWriter, r *http.Request) {
			b, err := appFS.ReadFile("web/" + name)
			if err != nil {
				http.NotFound(w, r)
				return
			}
			w.Header().Set("Content-Type", "image/png")
			w.Header().Set("Cache-Control", "public, max-age=86400")
			w.Write(b)
		})
	}
	mux.HandleFunc("/fonts/", func(w http.ResponseWriter, r *http.Request) {
		name := strings.TrimPrefix(r.URL.Path, "/fonts/")
		if name == "" || strings.Contains(name, "/") || !strings.HasSuffix(name, ".woff2") {
			http.NotFound(w, r)
			return
		}
		b, err := appFS.ReadFile("web/fonts/" + name)
		if err != nil {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "font/woff2")
		w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
		w.Write(b)
	})

	mux.HandleFunc("/api/spheres", func(w http.ResponseWriter, r *http.Request) {
		names := make([]string, 0, len(cfg.Collections))
		for _, c := range cfg.Collections {
			names = append(names, c.Name)
		}
		sort.Strings(names)
		writeJSON(w, 200, map[string]any{"spheres": names, "repos": base.Repos, "generated": base.Generated})
	})
	mux.HandleFunc("/api/suggest", func(w http.ResponseWriter, r *http.Request) {
		if !suggestLimit.allow(clientIP(r)) {
			writeJSON(w, 429, map[string]string{"error": message(langOf(r), "error.tooMany")})
			return
		}
		items := sg.query(r.URL.Query().Get("q"), 8)
		if items == nil {
			items = []suggestion{}
		}
		writeJSON(w, 200, map[string]any{"items": items})
	})
	mux.HandleFunc("/api/scan", func(w http.ResponseWriter, r *http.Request) {
		l := langOf(r)
		if r.Method != http.MethodPost {
			writeJSON(w, 405, map[string]string{"error": "method not allowed"})
			return
		}
		ip := clientIP(r)
		if !scanLimit.allow(ip) {
			writeJSON(w, 429, map[string]string{"error": message(l, "error.scanLimit")})
			return
		}
		var req scanReq
		r.Body = http.MaxBytesReader(w, r.Body, 4096)
		dec := json.NewDecoder(r.Body)
		dec.DisallowUnknownFields()
		if err := dec.Decode(&req); err != nil {
			writeJSON(w, 400, map[string]string{"error": message(l, "error.badRequest")})
			return
		}
		if _, ok := base.Metrics[req.Sphere]; !ok {
			writeJSON(w, 400, map[string]string{"error": message(l, "error.unknownSphere")})
			return
		}
		var targets []string
		if req.Collection {
			for _, c := range cfg.Collections {
				if c.Name != req.Sphere {
					continue
				}
				targets = append(targets, c.Repos...)
				if len(targets) > maxReposPerJob {
					targets = targets[:maxReposPerJob]
				}
			}
			if len(targets) == 0 {
				writeJSON(w, 400, map[string]string{"error": message(l, "error.emptySet")})
				return
			}
		} else {
			var err error
			targets, err = resolveTargetsLang(l, req.Target)
			if err != nil {
				writeJSON(w, 400, map[string]string{"error": err.Error()})
				return
			}
		}
		need := len(targets) - cachedRepos(targets, spread(sc.from, sc.to, 7))
		if need > 0 && !sc.take(need) {
			writeJSON(w, 429, map[string]string{"error": message(l, "error.globalGithub")})
			return
		}
		var compareTo time.Time
		if req.CompareTo != "" {
			t, err := time.Parse("2006-01-02", req.CompareTo)
			if err != nil || !t.After(sc.from) || !t.Before(sc.to) {
				writeJSON(w, 400, map[string]string{"error": message(l, "error.compareOutOfWindow")})
				return
			}
			compareTo = t
		}
		j, err := sc.submit(targets, req.Sphere, ip, req.Collection, compareTo, l)
		if err != nil {
			writeJSON(w, 400, map[string]string{"error": err.Error()})
			return
		}
		writeJSON(w, 200, map[string]string{"id": j.ID})
	})
	mux.HandleFunc("/api/job", func(w http.ResponseWriter, r *http.Request) {
		l := langOf(r)
		id := r.URL.Query().Get("id")
		if id == "" || len(id) > 40 {
			writeJSON(w, 400, map[string]string{"error": message(l, "error.noID")})
			return
		}
		j := sc.get(id)
		if j == nil {
			writeJSON(w, 404, map[string]string{"error": message(l, "error.noResult")})
			return
		}
		writeJSON(w, 200, j)
	})
	cacheRepos := func() int {
		n := 0
		if files, err := filepath.Glob(filepath.Join(dir, "*.json")); err == nil {
			n = len(files)
		}
		return n
	}
	mux.HandleFunc("/api/health", func(w http.ResponseWriter, r *http.Request) {
		sc.mu.Lock()
		jobs := len(sc.jobs)
		sc.mu.Unlock()
		out := sc.mon.snapshot()
		out["jobs"] = jobs
		out["queued"] = len(sc.queue)
		out["baseline"] = base.Generated
		out["cache_repos"] = cacheRepos()
		writeJSON(w, 200, out)
	})
	store := newWatchStore(filepath.Join(stateDir, "watch.json"))
	go sc.watchLoop(watchEvery, store)
	registerExtras(mux, sc, cfg, base, snapDir, store, scanLimit)

	mux.HandleFunc("/metrics", func(w http.ResponseWriter, r *http.Request) {
		sc.mu.Lock()
		jobs := len(sc.jobs)
		sc.mu.Unlock()
		ts, err := time.Parse(time.RFC3339, base.Generated)
		if err != nil {
			ts = time.Time{}
		}
		sc.mon.prometheus(w, cacheRepos(), jobs, len(sc.queue), ts)
	})

	srv := &http.Server{
		Addr:              addr,
		Handler:           withLocale(mux),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      20 * time.Second,
		IdleTimeout:       60 * time.Second,
		MaxHeaderBytes:    16 << 10,
	}
	fmt.Printf("service: http://%s/\n", addr)
	return srv.ListenAndServe()
}

func resolveTargets(raw string) ([]string, error) {
	return resolveTargetsLang(langRU, raw)
}

func resolveTargetsLang(l locale, raw string) ([]string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, fmt.Errorf("%s", message(l, "error.needTarget"))
	}
	var out []string
	seen := map[string]bool{}
	for _, tok := range strings.FieldsFunc(raw, func(r rune) bool {
		return r == ',' || r == '\n' || r == ' ' || r == '\t' || r == '\r'
	}) {
		tok = strings.TrimSpace(tok)
		if tok == "" {
			continue
		}
		tok = strings.TrimPrefix(tok, "https://")
		tok = strings.TrimPrefix(tok, "http://")
		tok = strings.TrimPrefix(tok, "www.github.com/")
		tok = strings.TrimPrefix(tok, "github.com/")
		tok = strings.TrimPrefix(tok, "git@github.com:")
		tok = strings.TrimSuffix(tok, ".git")
		tok = strings.TrimSuffix(tok, "/")
		if i := strings.IndexAny(tok, "?#"); i >= 0 {
			tok = tok[:i]
		}
		for _, cut := range []string{"/tree/", "/blob/", "/issues", "/pulls"} {
			if i := strings.Index(tok, cut); i > 0 {
				tok = tok[:i]
			}
		}
		tok = strings.TrimSuffix(tok, "/")
		if reRepo.MatchString(tok) && !strings.Contains(tok, "..") {
			if !seen[tok] {
				seen[tok] = true
				out = append(out, tok)
			}
			continue
		}
		if reOrg.MatchString(tok) {
			repos, err := orgRepos(tok)
			if err != nil {
				return nil, fmt.Errorf("%s", messagef(l, "error.org", tok, err))
			}
			if len(repos) > maxOrgRepos {
				repos = repos[:maxOrgRepos]
			}
			for _, r := range repos {
				if !seen[r] {
					seen[r] = true
					out = append(out, r)
				}
			}
			continue
		}
		return nil, fmt.Errorf("%s", messagef(l, "error.badTarget", fmt.Sprintf("%q", tok)))
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("%s", message(l, "error.noRepos"))
	}
	if len(out) > maxReposPerJob {
		out = out[:maxReposPerJob]
	}
	return out, nil
}
