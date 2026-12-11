package main

import (
	"embed"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"strings"
	"time"
)

//go:embed web/index.html
var webFS embed.FS

type collection struct {
	Name  string   `json:"name"`
	Repos []string `json:"repos"`
}

type config struct {
	Collections []collection `json:"collections"`
}

func loadConfig(path string) (config, error) {
	var c config
	b, err := os.ReadFile(path)
	if err != nil {
		return c, err
	}
	err = json.Unmarshal(b, &c)
	return c, err
}

func orgRepos(org string) ([]string, error) {
	var out []struct {
		FullName string `json:"full_name"`
		Archived bool   `json:"archived"`
		Fork     bool   `json:"fork"`
	}
	u := fmt.Sprintf("https://api.github.com/orgs/%s/repos?per_page=100&sort=pushed&type=public", org)
	if err := apiGet(u, &out); err != nil {
		alt := fmt.Sprintf("https://api.github.com/users/%s/repos?per_page=100&sort=pushed&type=owner", org)
		if err2 := apiGet(alt, &out); err2 != nil {
			return nil, fmt.Errorf("аккаунт %s не найден или закрыт", org)
		}
	}
	var repos []string
	for _, r := range out {
		if r.Archived || r.Fork {
			continue
		}
		repos = append(repos, r.FullName)
	}
	return repos, nil
}

func parseDate(s string) time.Time {
	t, err := time.Parse("2006-01-02", s)
	if err != nil {
		panic(err)
	}
	return t
}

func main() {
	cfgPath := flag.String("config", "repos.json", "collections file")
	outPath := flag.String("out", "radar.html", "html output")
	dataPath := flag.String("data", "data.json", "json output")
	workers := flag.Int("workers", 6, "parallel workers")
	refresh := flag.Bool("refresh", false, "ignore cache")
	imps := flag.Bool("imports", false, "sample import statements from source files")
	impN := flag.Int("import-files", 12, "source files sampled per repository and date")
	impRefresh := flag.Bool("imports-refresh", false, "recompute import samples, keep manifest cache")
	pkgs := flag.Int("pkgs", 6, "package manifests read per monorepo, 0 disables")
	reposFlag := flag.String("repos", "", "comma separated owner/name list")
	orgFlag := flag.String("org", "", "github org to scan")
	fromFlag := flag.String("from", "2023-01-01", "baseline date")
	toFlag := flag.String("to", "2026-01-01", "current date")
	maxFlag := flag.Int("max", 0, "limit repos in org mode")
	serveFlag := flag.String("serve", "", "serve the report on this address, e.g. 127.0.0.1:8099")
	cacheFlag := flag.String("cache", ".cache", "cache directory")
	serviceFlag := flag.String("service", "", "run the web service on this address, e.g. 127.0.0.1:8099")
	baselineFlag := flag.String("baseline", "baseline.json", "sphere baseline file")
	snapDirFlag := flag.String("baseline-dir", "baselines", "directory of dated baseline snapshots")
	stateFlag := flag.String("state", "state", "directory for service state")
	watchFlag := flag.Duration("watch-every", 6*time.Hour, "how often watched targets are rescanned")
	dumpFlag := flag.Bool("dump-baseline", false, "rebuild the sphere baseline and exit")
	flag.Parse()

	initToken()
	scanImports = *imps
	flag.Visit(func(f *flag.Flag) {
		if f.Name == "imports" {
			importsSet = true
		}
	})
	if *dumpFlag && !importsSet {
		scanImports = true
	}
	refreshImports = *impRefresh
	if *watchFlag > 0 {
		watchEvery = *watchFlag
	}
	monoPkgs = *pkgs
	importFiles = *impN

	cfg, err := loadConfig(*cfgPath)
	if err != nil {
		fmt.Fprintln(os.Stderr, "config:", err)
		os.Exit(1)
	}

	var cols []collection
	switch {
	case *orgFlag != "":
		repos, err := orgRepos(*orgFlag)
		if err != nil {
			fmt.Fprintln(os.Stderr, "org:", err)
			os.Exit(1)
		}
		fmt.Printf("org %s: %d repos\n", *orgFlag, len(repos))
		if *maxFlag > 0 && len(repos) > *maxFlag {
			repos = repos[:*maxFlag]
		}
		cols = []collection{{Name: *orgFlag, Repos: repos}}
	case *reposFlag != "":
		cols = []collection{{Name: "custom", Repos: strings.Split(*reposFlag, ",")}}
	default:
		cols = cfg.Collections
	}

	start := time.Now()
	fromD, toD := parseDate(*fromFlag), parseDate(*toFlag)
	if *dumpFlag {
		s := buildBaseline(cfg, fromD, toD, *workers, *refresh)
		b, _ := json.MarshalIndent(s, "", " ")
		if err := os.WriteFile(*baselineFlag, b, 0o644); err != nil {
			fmt.Fprintln(os.Stderr, "baseline:", err)
			os.Exit(1)
		}
		if err := saveSnapshot(*snapDirFlag, &s); err != nil {
			fmt.Fprintln(os.Stderr, "snapshot:", err)
		} else {
			fmt.Printf("snapshot -> %s\n", *snapDirFlag)
		}
		fmt.Printf("baseline: %d spheres -> %s\n", len(s.Metrics), *baselineFlag)
		return
	}
	if *serviceFlag != "" {
		cacheDir = *cacheFlag
		os.MkdirAll(cacheDir, 0o755)
		base, err := loadSphere(*baselineFlag)
		if err != nil {
			fmt.Fprintln(os.Stderr, "baseline:", err)
			os.Exit(1)
		}
		fmt.Printf("baseline %s: %d spheres\n", base.Generated, len(base.Metrics))
		os.MkdirAll(*stateFlag, 0o700)
		if err := serveService(*serviceFlag, cfg, base, cacheDir, fromD, toD, *snapDirFlag, *stateFlag); err != nil {
			fmt.Fprintln(os.Stderr, "service:", err)
			os.Exit(1)
		}
		return
	}

	dates := spread(parseDate(*fromFlag), parseDate(*toFlag), 7)
	results := scanAll(cols, *workers, *refresh, dates)
	fmt.Printf("scanned in %s\n", time.Since(start).Round(time.Second))

	p := compute(results, parseDate(*fromFlag), parseDate(*toFlag))
	p.Repos = 0
	for _, r := range results {
		if len(r.Samples) > 0 {
			p.Repos++
		}
	}
	b, _ := json.MarshalIndent(p, "", " ")
	if err := os.WriteFile(*dataPath, b, 0o644); err != nil {
		fmt.Fprintln(os.Stderr, "data:", err)
		os.Exit(1)
	}

	tpl, err := webFS.ReadFile("web/index.html")
	if err != nil {
		fmt.Fprintln(os.Stderr, "template:", err)
		os.Exit(1)
	}
	compact, _ := json.Marshal(p)
	html := strings.Replace(string(tpl), "__DATA__", string(compact), 1)
	if err := os.WriteFile(*outPath, []byte(html), 0o644); err != nil {
		fmt.Fprintln(os.Stderr, "html:", err)
		os.Exit(1)
	}
	fmt.Printf("repos=%d techs=%d -> %s, %s\n", p.Repos, len(p.Techs), *outPath, *dataPath)
	if *serveFlag != "" {
		serveOrExit(*serveFlag, *outPath)
	}
}

func spread(from, to time.Time, n int) []time.Time {
	out := make([]time.Time, 0, n)
	for i := 0; i < n; i++ {
		d := from.Add(time.Duration(float64(to.Sub(from)) * float64(i) / float64(n-1)))
		out = append(out, d)
	}
	return out
}
