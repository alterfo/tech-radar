package main

import (
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
)

var (
	reJSImport   = regexp.MustCompile(`(?:from\s+|require\(\s*|import\s+|import\(\s*)["']([^"']+)["']`)
	rePyImport   = regexp.MustCompile(`(?m)^\s*(?:from\s+([A-Za-z0-9_.]+)\s+import|import\s+([A-Za-z0-9_., \t]+))`)
	reGoImport   = regexp.MustCompile(`(?m)^\s*(?:import\s+)?(?:[A-Za-z0-9_.]+\s+)?"([^"\n]+)"`)
	reRsUse      = regexp.MustCompile(`(?m)^\s*(?:pub\s+)?use\s+([A-Za-z0-9_:]+)`)
	reJavaImport = regexp.MustCompile(`(?m)^\s*import\s+(?:static\s+)?([A-Za-z0-9_.]+)`)
	reCInclude   = regexp.MustCompile(`(?m)^\s*#\s*include\s+[<"]([^>"\n]+)[>"]`)
)

var sourceExt = map[string]string{
	".js": "js", ".jsx": "js", ".mjs": "js", ".cjs": "js", ".ts": "js", ".tsx": "js",
	".go": "go", ".py": "python", ".rs": "rust", ".java": "java", ".kt": "java",
	".c": "c", ".cc": "c", ".cpp": "c", ".h": "c", ".hpp": "c",
}

var reConfigFile = regexp.MustCompile(`(?i)(^|/)(vite|webpack|rollup|eslint|jest|babel|tsup|esbuild|next|nuxt|astro|tailwind|postcss|playwright|vitest|tsconfig|prettier|ava|karma|nyc|commitlint|lint-staged)[.-]config`)

var skipDir = []string{"vendor/", "node_modules/", "third_party/", "dist/", "build/", "target/", ".git/", "testdata/", "examples/", "__pycache__/"}

func treePaths(owner, repo, sha string) ([]string, error) {
	var out struct {
		Tree []struct {
			Path string `json:"path"`
			Type string `json:"type"`
		} `json:"tree"`
	}
	u := fmt.Sprintf("https://api.github.com/repos/%s/%s/git/trees/%s?recursive=1", owner, repo, sha)
	if err := apiGet(u, &out); err != nil {
		return nil, err
	}
	paths := make([]string, 0, len(out.Tree))
	for _, t := range out.Tree {
		if t.Type != "blob" {
			continue
		}
		paths = append(paths, t.Path)
	}
	return paths, nil
}

func pickSourceFiles(paths []string, limit int) []string {
	locals := make([]string, 0, limit)
	for _, p := range paths {
		low := strings.ToLower(p)
		skip := false
		for _, d := range skipDir {
			if strings.Contains(low, d) {
				skip = true
				break
			}
		}
		if skip || strings.Contains(low, "min.") || strings.Contains(low, ".test.") || strings.Contains(low, "_test.") || strings.Contains(low, ".spec.") {
			continue
		}
		if reConfigFile.MatchString(low) {
			continue
		}
		if _, ok := sourceExt[strings.ToLower(path.Ext(p))]; ok {
			locals = append(locals, p)
		}
	}
	srcOnly := make([]string, 0, len(locals))
	for _, p := range locals {
		low := "/" + strings.ToLower(p)
		if strings.Contains(low, "/src/") || strings.Contains(low, "/lib/") || strings.Contains(low, "/app/") || strings.Contains(low, "/internal/") {
			srcOnly = append(srcOnly, p)
		}
	}
	if len(srcOnly) >= 6 {
		locals = srcOnly
	}
	sort.Slice(locals, func(i, j int) bool {
		di, dj := strings.Count(locals[i], "/"), strings.Count(locals[j], "/")
		if di != dj {
			return di < dj
		}
		return locals[i] < locals[j]
	})
	if len(locals) > limit {
		locals = locals[:limit]
	}
	return locals
}

func normalizeImport(spec, eco string) string {
	spec = strings.TrimSpace(spec)
	if spec == "" || strings.HasPrefix(spec, ".") || strings.HasPrefix(spec, "/") {
		return ""
	}
	spec = strings.TrimSuffix(spec, ".js")
	switch eco {
	case "js":
		parts := strings.Split(spec, "/")
		if strings.HasPrefix(spec, "@") && len(parts) >= 2 {
			return strings.ToLower(parts[0] + "/" + parts[1])
		}
		if len(parts) > 1 && (parts[0] == "node" || parts[0] == "bun") {
			return strings.ToLower(parts[0] + ":" + parts[1])
		}
		return strings.ToLower(parts[0])
	case "python":
		spec = strings.SplitN(spec, ".", 2)[0]
		return strings.ToLower(spec)
	case "rust":
		spec = strings.SplitN(spec, "::", 2)[0]
		return strings.ToLower(spec)
	case "java":
		return strings.ToLower(spec)
	case "go":
		return strings.ToLower(spec)
	case "c":
		return "__pkg:" + strings.ToLower(path.Base(spec))
	}
	return strings.ToLower(spec)
}

func extractImports(eco, body string) []string {
	var out []string
	add := func(spec string) {
		if n := normalizeImport(spec, eco); n != "" {
			out = append(out, n)
		}
	}
	switch eco {
	case "js":
		for _, m := range reJSImport.FindAllStringSubmatch(body, -1) {
			add(m[1])
		}
	case "python":
		for _, m := range rePyImport.FindAllStringSubmatch(body, -1) {
			if m[1] != "" {
				add(m[1])
			} else {
				for _, tok := range strings.FieldsFunc(m[2], func(r rune) bool { return r == ',' || r == ' ' || r == '\t' }) {
					add(tok)
				}
			}
		}
	case "go":
		for _, m := range reGoImport.FindAllStringSubmatch(body, -1) {
			add(m[1])
		}
	case "rust":
		for _, m := range reRsUse.FindAllStringSubmatch(body, -1) {
			add(m[1])
		}
	case "java":
		for _, m := range reJavaImport.FindAllStringSubmatch(body, -1) {
			add(m[1])
		}
	case "c":
		for _, m := range reCInclude.FindAllStringSubmatch(body, -1) {
			add(m[1])
		}
	}
	return out
}

func headAt(owner, repo string, at time.Time) (string, error) {
	u := fmt.Sprintf("https://api.github.com/repos/%s/%s/commits?until=%s&per_page=1",
		owner, repo, url.QueryEscape(at.UTC().Format(time.RFC3339)))
	var batch []commit
	if err := apiGet(u, &batch); err != nil {
		return "", err
	}
	if len(batch) == 0 {
		return "", nil
	}
	return batch[0].SHA, nil
}

func importsAt(owner, repo, sha, eco string, paths []string, limit int) ([]string, map[string]int) {
	if sha == "" || len(paths) == 0 {
		return nil, nil
	}
	files := map[string]int{}
	seen := map[string]bool{}
	out := make([]string, 0, 64)
	for _, p := range pickSourceFiles(paths, limit) {
		body, err := rawFile(owner, repo, sha, p)
		if err != nil {
			continue
		}
		for _, spec := range extractImports(eco, string(body)) {
			files[spec]++
			if !seen[spec] {
				seen[spec] = true
				out = append(out, spec)
			}
		}
	}
	if len(out) > 400 {
		out = out[:400]
	}
	return out, files
}

type impRec struct {
	Date  time.Time      `json:"date"`
	Imps  []string       `json:"imps"`
	Files map[string]int `json:"files,omitempty"`
}

func impsCachePath(repo string, dates []time.Time) string {
	name := strings.ReplaceAll(repo, "/", "__") + "_v1_" + dates[0].Format("2006") + "_" + dates[len(dates)-1].Format("2006") + ".json"
	return filepath.Join(cacheDir, "imps", name)
}

func loadImps(path string) ([]impRec, bool) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, false
	}
	var recs []impRec
	if json.Unmarshal(b, &recs) != nil || len(recs) == 0 {
		return nil, false
	}
	for _, r := range recs {
		if len(r.Imps) > 0 {
			return recs, true
		}
	}
	return nil, false
}

func recHasFiles(recs []impRec) bool {
	for _, r := range recs {
		if len(r.Files) > 0 {
			return true
		}
	}
	return false
}

func saveImps(path string, recs []impRec) {
	if len(recs) == 0 {
		return
	}
	if os.MkdirAll(filepath.Dir(path), 0o755) != nil {
		return
	}
	if b, err := json.Marshal(recs); err == nil {
		os.WriteFile(path, b, 0o644)
	}
}
