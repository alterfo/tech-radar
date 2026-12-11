package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
)

type commit struct {
	SHA    string `json:"sha"`
	Commit struct {
		Committer struct {
			Date time.Time `json:"date"`
		} `json:"committer"`
	} `json:"commit"`
}

type sample struct {
	Date     time.Time      `json:"date"`
	Eco      string         `json:"eco"`
	Deps     []string       `json:"deps"`
	Imps     []string       `json:"imps,omitempty"`
	ImpFiles map[string]int `json:"impFiles,omitempty"`
	Name     string         `json:"name"`
}

type repoResult struct {
	Repo       string   `json:"repo"`
	Collection string   `json:"collection"`
	Samples    []sample `json:"samples"`
	Pkgs       int      `json:"pkgs,omitempty"`
	Err        string   `json:"err,omitempty"`
}

type manifestSpec struct {
	Path string
	Eco  string
	Kind string
}

var specs = []manifestSpec{
	{"package.json", "js", "json"},
	{"go.mod", "go", "gomod"},
	{"Cargo.toml", "rust", "cargo"},
	{"pom.xml", "java", "pom"},
	{"build.gradle", "java", "gradle"},
	{"build.gradle.kts", "java", "gradle"},
	{"pyproject.toml", "python", "pyproj"},
	{"requirements.txt", "python", "reqs"},
	{"setup.py", "python", "setup"},
	{"Pipfile", "python", "pipfile"},
	{"CMakeLists.txt", "c", "cmake"},
	{"configure.ac", "c", "autoconf"},
}

var (
	httpClient = &http.Client{Timeout: 30 * time.Second}
	apiToken   string
	cacheDir   = ".cache"
)

var (
	monoPkgs       = 6
	watchEvery     = 6 * time.Hour
	importsSet     = false
	scanImports    = true
	importFiles    = 12
	refreshImports = false
)

func initToken() {
	apiToken = os.Getenv("GITHUB_TOKEN")
	if apiToken == "" {
		apiToken = tokenFromFile("/usr/local/etc/radar/token")
	}
	if apiToken != "" {
		return
	}
	out, err := exec.Command("gh", "auth", "token").Output()
	if err == nil {
		apiToken = strings.TrimSpace(string(out))
	}
}

func tokenFromFile(path string) string {
	b, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	for _, line := range strings.Split(string(b), "\n") {
		line = strings.TrimSpace(line)
		if v, ok := strings.CutPrefix(line, "GITHUB_TOKEN="); ok {
			return strings.Trim(strings.TrimSpace(v), "\"'")
		}
	}
	return ""
}

func apiGet(rawURL string, out any) error {
	for attempt := 0; attempt < 3; attempt++ {
		req, err := http.NewRequest("GET", rawURL, nil)
		if err != nil {
			return err
		}
		req.Header.Set("Accept", "application/vnd.github+json")
		req.Header.Set("User-Agent", "radar-demo")
		if apiToken != "" {
			req.Header.Set("Authorization", "Bearer "+apiToken)
		}
		resp, err := httpClient.Do(req)
		if err != nil {
			return err
		}
		body, err := io.ReadAll(resp.Body)
		resp.Body.Close()
		if err != nil {
			return err
		}
		if v := resp.Header.Get("X-RateLimit-Remaining"); v != "" {
			setQuota(v, resp.Header.Get("X-RateLimit-Reset"), resp.Header.Get("X-RateLimit-Limit"))
		}
		if resp.StatusCode == http.StatusForbidden || resp.StatusCode == http.StatusTooManyRequests {
			if resp.Header.Get("X-RateLimit-Remaining") == "0" {
				return errors.New("rate limit: " + rawURL)
			}
			wait := 10 * time.Second
			if v := resp.Header.Get("X-RateLimit-Reset"); v != "" {
				var ts int64
				fmt.Sscanf(v, "%d", &ts)
				if d := time.Until(time.Unix(ts, 0)); d > 0 && d < 10*time.Minute {
					wait = d + time.Second
				}
			}
			time.Sleep(wait)
			continue
		}
		if resp.StatusCode != http.StatusOK {
			return fmt.Errorf("%s: %s", rawURL, resp.Status)
		}
		return json.Unmarshal(body, out)
	}
	return errors.New("rate limited: " + rawURL)
}

func commitBefore(owner, repo, path string, at time.Time) (commit, bool, error) {
	u := fmt.Sprintf("https://api.github.com/repos/%s/%s/commits?path=%s&until=%s&per_page=1",
		owner, repo, url.QueryEscape(path), url.QueryEscape(at.UTC().Format(time.RFC3339)))
	var batch []commit
	if err := apiGet(u, &batch); err != nil {
		return commit{}, false, err
	}
	if len(batch) == 0 {
		return commit{}, false, nil
	}
	return batch[0], true, nil
}

func rootFiles(owner, repo string) (map[string]bool, error) {
	var items []struct {
		Name string `json:"name"`
	}
	u := fmt.Sprintf("https://api.github.com/repos/%s/%s/contents/", owner, repo)
	if err := apiGet(u, &items); err != nil {
		return nil, err
	}
	m := make(map[string]bool, len(items))
	for _, it := range items {
		m[it.Name] = true
	}
	return m, nil
}

func rawFile(owner, repo, sha, path string) ([]byte, error) {
	u := fmt.Sprintf("https://raw.githubusercontent.com/%s/%s/%s/%s", owner, repo, url.PathEscape(sha), path)
	resp, err := httpClient.Get(u)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("raw %s", resp.Status)
	}
	return io.ReadAll(resp.Body)
}

var (
	reSetupBlock = regexp.MustCompile(`(?s)install_requires\s*=\s*\[(.*?)\]`)
	rePipBlock   = regexp.MustCompile(`(?s)\[packages\](.*?)(?:\n\[|$)`)
	reQuoted     = regexp.MustCompile(`["']([A-Za-z0-9][A-Za-z0-9_.\-]*)`)
	rePipKey     = regexp.MustCompile(`(?m)^\s*([A-Za-z0-9][A-Za-z0-9_.\-]*)\s*=`)
	reGoRequire  = regexp.MustCompile(`(?m)^\s*([A-Za-z0-9][\w.\-]*\.[A-Za-z]{2,}/[\w./\-]+)\s+v[0-9]`)
	reGoModule   = regexp.MustCompile(`(?m)^module\s+(\S+)`)
	reCargoKey   = regexp.MustCompile(`(?m)^\s*([A-Za-z0-9_-]+)\s*=`)
	reCargoTbl   = regexp.MustCompile(`(?m)^\[(?:dependencies|dev-dependencies|workspace\.dependencies)\.([A-Za-z0-9_-]+)\]`)
	rePomArt     = regexp.MustCompile(`<artifactId>\s*([^<\s]+)\s*</artifactId>`)
	reGradleDep  = regexp.MustCompile(`(?:implementation|api|compileOnly|runtimeOnly|testImplementation|kapt)\s*[\(\s]["']([\w.\-]+):([\w.\-]+)`)
	reGradleID   = regexp.MustCompile(`id\s*[\(\s]["']([\w.\-]+)["']`)
	reReqLine    = regexp.MustCompile(`(?m)^\s*([A-Za-z0-9][A-Za-z0-9_.\-]*)\s*[=<>!~]`)
	rePyQuote    = regexp.MustCompile(`["']([A-Za-z0-9][A-Za-z0-9_.\-]*)(?:\[[^\]]*\])?[<>=!~]`)
	reCmakeFind  = regexp.MustCompile(`(?i)find_package\s*\(\s*([A-Za-z0-9_]+)`)
	reCmakeLink  = regexp.MustCompile(`(?is)target_link_libraries\s*\(([^)]*)\)`)
	reAcLib      = regexp.MustCompile(`AC_CHECK_LIB\s*\(\s*\[?([A-Za-z0-9_]+)`)
	reAcPkg      = regexp.MustCompile(`PKG_CHECK_MODULES\s*\(\s*\[?[A-Za-z0-9_]+[,\s]*\[?([A-Za-z0-9_.\-]+)`)
)

var cargoNoise = map[string]bool{
	"name": true, "version": true, "edition": true, "authors": true, "description": true,
	"license": true, "repository": true, "homepage": true, "documentation": true,
	"readme": true, "keywords": true, "categories": true, "rust-version": true,
	"workspace": true, "package": true, "default-run": true, "publish": true,
	"include": true, "exclude": true, "build": true, "links": true, "metadata": true,
}

var reGoMajor = regexp.MustCompile(`^v[0-9]+$`)

func goBase(p string) string {
	parts := strings.Split(strings.Trim(p, "/"), "/")
	if len(parts) >= 2 && reGoMajor.MatchString(parts[len(parts)-1]) {
		return strings.ToLower(parts[len(parts)-2])
	}
	return baseName(p)
}

func baseName(p string) string {
	p = strings.TrimSuffix(p, "/")
	if i := strings.LastIndex(p, "/"); i >= 0 {
		p = p[i+1:]
	}
	return strings.ToLower(p)
}

func parseManifest(kind string, data []byte) (string, []string) {
	s := string(data)
	seen := map[string]bool{}
	add := func(v string) {
		v = strings.ToLower(strings.TrimSpace(v))
		if v == "" || len(v) > 80 || !strings.ContainsAny(v, "abcdefghijklmnopqrstuvwxyz") {
			return
		}
		seen[v] = true
	}
	name := ""
	switch kind {
	case "json":
		var p struct {
			Name                 string            `json:"name"`
			Dependencies         map[string]string `json:"dependencies"`
			DevDependencies      map[string]string `json:"devDependencies"`
			PeerDependencies     map[string]string `json:"peerDependencies"`
			OptionalDependencies map[string]string `json:"optionalDependencies"`
			PackageManager       string            `json:"packageManager"`
		}
		if json.Unmarshal(data, &p) != nil {
			break
		}
		name = p.Name
		for _, m := range []map[string]string{p.Dependencies, p.DevDependencies, p.PeerDependencies, p.OptionalDependencies} {
			for k := range m {
				add(k)
			}
		}
		if p.PackageManager != "" {
			add(strings.SplitN(p.PackageManager, "@", 2)[0])
		}
	case "gomod":
		if m := reGoModule.FindStringSubmatch(s); len(m) > 1 {
			name = baseName(m[1])
		}
		for _, m := range reGoRequire.FindAllStringSubmatch(s, -1) {
			add(goBase(m[1]))
			add(m[1])
		}
	case "cargo":
		for _, m := range reCargoTbl.FindAllStringSubmatch(s, -1) {
			add(m[1])
		}
		for _, m := range reCargoKey.FindAllStringSubmatch(s, -1) {
			if !cargoNoise[strings.ToLower(m[1])] {
				add(m[1])
			}
		}
		add("__build:cargo")
	case "pom":
		for _, m := range rePomArt.FindAllStringSubmatch(s, -1) {
			add(m[1])
		}
		add("__build:maven")
	case "gradle":
		for _, m := range reGradleDep.FindAllStringSubmatch(s, -1) {
			add(m[2])
		}
		for _, m := range reGradleID.FindAllStringSubmatch(s, -1) {
			add(m[1])
		}
		add("__build:gradle")
	case "pyproj":
		for _, m := range rePyQuote.FindAllStringSubmatch(s, -1) {
			add(m[1])
		}
	case "reqs":
		for _, m := range reReqLine.FindAllStringSubmatch(s, -1) {
			add(m[1])
		}
	case "setup":
		if blk := reSetupBlock.FindStringSubmatch(s); len(blk) > 1 {
			for _, q := range reQuoted.FindAllStringSubmatch(blk[1], -1) {
				add(q[1])
			}
		}
	case "pipfile":
		if blk := rePipBlock.FindStringSubmatch(s); len(blk) > 1 {
			for _, m := range rePipKey.FindAllStringSubmatch(blk[1], -1) {
				add(m[1])
			}
		}
	case "cmake":
		for _, m := range reCmakeFind.FindAllStringSubmatch(s, -1) {
			add("__pkg:" + strings.ToLower(m[1]))
		}
		for _, blk := range reCmakeLink.FindAllStringSubmatch(s, -1) {
			for _, tok := range strings.Fields(blk[1]) {
				tok = strings.Trim(tok, " \t\r\n()")
				if strings.Contains(tok, "::") {
					tok = strings.SplitN(tok, "::", 2)[0]
				}
				if tok != "" && !strings.HasPrefix(tok, "$") && !strings.HasPrefix(tok, "-") {
					add("__pkg:" + strings.ToLower(tok))
				}
			}
		}
		add("__build:cmake")
	case "autoconf":
		for _, m := range reAcLib.FindAllStringSubmatch(s, -1) {
			add("__pkg:" + strings.ToLower(m[1]))
		}
		for _, m := range reAcPkg.FindAllStringSubmatch(s, -1) {
			add("__pkg:" + strings.ToLower(m[1]))
		}
		add("__build:autotools")
	}
	out := make([]string, 0, len(seen))
	for k := range seen {
		out = append(out, k)
	}
	sort.Strings(out)
	return name, out
}

func attachImports(owner, repoName, repo string, res *repoResult, dates []time.Time) {
	if !scanImports || len(res.Samples) < 2 {
		return
	}
	targets := []time.Time{dates[0], dates[len(dates)-1]}
	idx := make([]int, 0, 2)
	for _, tgt := range targets {
		best := -1
		for i := range res.Samples {
			if res.Samples[i].Date.After(tgt) {
				continue
			}
			if best < 0 || res.Samples[i].Date.After(res.Samples[best].Date) {
				best = i
			}
		}
		if best < 0 {
			continue
		}
		dup := false
		for _, j := range idx {
			if j == best {
				dup = true
			}
		}
		if !dup {
			idx = append(idx, best)
		}
	}
	if len(idx) == 0 {
		return
	}
	cachePath := impsCachePath(repo, dates)
	apply := func(recs []impRec) bool {
		if len(recs) == 0 {
			return false
		}
		hit := false
		for _, r := range recs {
			for i := range res.Samples {
				if res.Samples[i].Date.Equal(r.Date) {
					res.Samples[i].Imps = r.Imps
					res.Samples[i].ImpFiles = r.Files
					hit = true
				}
			}
		}
		return hit
	}
	if recs, ok := loadImps(cachePath); ok && recHasFiles(recs) && apply(recs) {
		return
	}
	recs := make([]impRec, 0, len(idx))
	for _, i := range idx {
		sm := &res.Samples[i]
		if sm.Eco == "" {
			continue
		}
		sha, err := headAt(owner, repoName, sm.Date)
		if err != nil || sha == "" {
			continue
		}
		tree, err := treePaths(owner, repoName, sha)
		if err != nil {
			continue
		}
		sm.Imps, sm.ImpFiles = importsAt(owner, repoName, sha, sm.Eco, tree, importFiles)
		recs = append(recs, impRec{Date: sm.Date, Imps: sm.Imps, Files: sm.ImpFiles})
	}
	saveImps(cachePath, recs)
}

func scanRepo(repo, collection string, dates []time.Time) repoResult {
	res := repoResult{Repo: repo, Collection: collection}
	parts := strings.SplitN(repo, "/", 2)
	if len(parts) != 2 {
		res.Err = "bad repo name"
		return res
	}
	owner, repoName := parts[0], parts[1]
	files, err := rootFiles(owner, repoName)
	if err != nil {
		res.Err = err.Error()
		return res
	}
	seen := map[string]bool{}
	for _, sp := range specs {
		if !files[sp.Path] {
			continue
		}
		for _, d := range dates {
			c, ok, err := commitBefore(owner, repoName, sp.Path, d)
			if err != nil {
				res.Err = err.Error()
				return res
			}
			if !ok {
				continue
			}
			key := sp.Path + "@" + c.SHA
			if seen[key] {
				continue
			}
			seen[key] = true
			body, err := rawFile(owner, repoName, c.SHA, sp.Path)
			if err != nil {
				continue
			}
			n, deps := parseManifest(sp.Kind, body)
			res.Samples = append(res.Samples, sample{
				Date: c.Commit.Committer.Date,
				Eco:  sp.Eco,
				Deps: deps,
				Name: n,
			})
		}
	}
	if monoPkgs > 0 {
		paths := workspaceManifests(owner, repoName, files, dates[len(dates)-1])
		if len(paths) > monoPkgs {
			paths = paths[:monoPkgs]
		}
		for _, p := range paths {
			var sp manifestSpec
			name := p[strings.LastIndex(p, "/")+1:]
			for _, c := range specs {
				if c.Path == name {
					sp = c
					break
				}
			}
			if sp.Path == "" {
				continue
			}
			res.Pkgs++
			for _, d := range dates {
				c, ok, err := commitBefore(owner, repoName, p, d)
				if err != nil || !ok {
					continue
				}
				key := p + "@" + c.SHA
				if seen[key] {
					continue
				}
				seen[key] = true
				body, err := rawFile(owner, repoName, c.SHA, p)
				if err != nil {
					continue
				}
				n, deps := parseManifest(sp.Kind, body)
				res.Samples = append(res.Samples, sample{Date: c.Commit.Committer.Date, Eco: sp.Eco, Deps: deps, Name: n})
			}
		}
	}
	attachImports(owner, repoName, repo, &res, dates)
	if len(res.Samples) == 0 {
		res.Err = "no manifest history"
	}
	return res
}

var reSkipPkg = regexp.MustCompile(`(?i)(^|/)(node_modules|vendor|third_party|third-party|dist|build|out|target|\.next|\.nuxt|examples?|samples?|testdata|fixtures?|docs?|__tests__|e2e)(/|$)`)

func workspaceManifests(owner, repo string, files map[string]bool, at time.Time) []string {
	markers := []string{"pnpm-workspace.yaml", "lerna.json", "go.work", "settings.gradle", "settings.gradle.kts", "turbo.json", "nx.json", "rush.json"}
	isMono := false
	for _, m := range markers {
		if files[m] {
			isMono = true
			break
		}
	}
	if !isMono && files["package.json"] {
		if sha, err := headAt(owner, repo, at); err == nil && sha != "" {
			if body, err := rawFile(owner, repo, sha, "package.json"); err == nil && strings.Contains(string(body), `"workspaces"`) {
				isMono = true
			}
		}
	}
	if !isMono {
		return nil
	}
	sha, err := headAt(owner, repo, at)
	if err != nil || sha == "" {
		return nil
	}
	paths, err := treePaths(owner, repo, sha)
	if err != nil {
		return nil
	}
	base := map[string]manifestSpec{}
	for _, sp := range specs {
		base[sp.Path] = sp
	}
	found := make([]string, 0, 16)
	for _, p := range paths {
		if strings.Count(p, "/") == 0 || strings.Count(p, "/") > 4 {
			continue
		}
		if reSkipPkg.MatchString(p) {
			continue
		}
		name := p[strings.LastIndex(p, "/")+1:]
		if _, ok := base[name]; !ok {
			continue
		}
		if name == "requirements.txt" || name == "Pipfile" {
			continue
		}
		found = append(found, p)
	}
	sort.Slice(found, func(i, j int) bool {
		di, dj := strings.Count(found[i], "/"), strings.Count(found[j], "/")
		if di != dj {
			return di < dj
		}
		return found[i] < found[j]
	})
	uniq := make([]string, 0, len(found))
	seen := map[string]bool{}
	for _, p := range found {
		if seen[p] {
			continue
		}
		seen[p] = true
		uniq = append(uniq, p)
	}
	return uniq
}

func cacheKey(repo string, dates []time.Time) string {
	return strings.ReplaceAll(repo, "/", "__") + "_v5_" + dates[0].Format("2006") + "_" + dates[len(dates)-1].Format("2006") + ".json"
}

func cachedRepos(targets []string, dates []time.Time) int {
	n := 0
	for _, t := range targets {
		b, err := os.ReadFile(filepath.Join(cacheDir, cacheKey(t, dates)))
		if err != nil {
			continue
		}
		var r repoResult
		if json.Unmarshal(b, &r) == nil && len(r.Samples) > 0 {
			n++
		}
	}
	return n
}

func cachedScan(repo, collection string, refresh bool, dates []time.Time) repoResult {
	key := cacheKey(repo, dates)
	path := filepath.Join(cacheDir, key)
	if !refresh {
		if b, err := os.ReadFile(path); err == nil {
			var r repoResult
			if json.Unmarshal(b, &r) == nil && len(r.Samples) > 0 {
				r.Collection = collection
				if refreshImports {
					parts := strings.SplitN(repo, "/", 2)
					if len(parts) == 2 {
						for i := range r.Samples {
							r.Samples[i].Imps = nil
							r.Samples[i].ImpFiles = nil
						}
						attachImports(parts[0], parts[1], repo, &r, dates)
						if out, e := json.Marshal(r); e == nil {
							os.WriteFile(path, out, 0o644)
						}
					}
				}
				return r
			}
		}
	}
	r := scanRepo(repo, collection, dates)
	if b, err := json.Marshal(r); err == nil {
		os.WriteFile(path, b, 0o644)
	}
	return r
}

func scanAll(cols []collection, workers int, refresh bool, dates []time.Time) []repoResult {
	os.MkdirAll(cacheDir, 0o755)
	type job struct {
		repo string
		coll string
	}
	jobs := make(chan job)
	results := make([]repoResult, 0, 64)
	var mu sync.Mutex
	var wg sync.WaitGroup
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := range jobs {
				r := cachedScan(j.repo, j.coll, refresh, dates)
				mu.Lock()
				results = append(results, r)
				mu.Unlock()
				status := "ok"
				if r.Err != "" {
					status = r.Err
				}
				fmt.Printf("%-40s %-8d %s\n", j.repo, len(r.Samples), status)
			}
		}()
	}
	for _, c := range cols {
		for _, r := range c.Repos {
			jobs <- job{repo: r, coll: c.Name}
		}
	}
	close(jobs)
	wg.Wait()
	return results
}
