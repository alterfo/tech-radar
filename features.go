package main

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/csv"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"html"
	"io"
	"net/http"
	"net/smtp"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
)

type deltaRow struct {
	Sphere  string  `json:"sphere"`
	ID      string  `json:"id"`
	Label   string  `json:"label"`
	Then    float64 `json:"then"`
	Now     float64 `json:"now"`
	Delta   float64 `json:"delta"`
	ImpThen float64 `json:"impThen"`
	ImpNow  float64 `json:"impNow"`
	Denom   int     `json:"denom"`
}

func snapshotPath(dir string, t time.Time) string {
	return filepath.Join(dir, t.Format("2006-01-02")+".json")
}

func saveSnapshot(dir string, s *sphere) error {
	if dir == "" {
		return nil
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	b, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	name := snapshotPath(dir, time.Now().UTC())
	if err := os.WriteFile(name, b, 0o644); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, "latest.json"), b, 0o644)
}

func listSnapshots(dir string) []string {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	out := make([]string, 0, len(entries))
	for _, e := range entries {
		n := e.Name()
		if strings.HasSuffix(n, ".json") && n != "latest.json" {
			out = append(out, strings.TrimSuffix(n, ".json"))
		}
	}
	sort.Strings(out)
	return out
}

func loadSnapshot(dir, name string) (*sphere, error) {
	b, err := os.ReadFile(filepath.Join(dir, name+".json"))
	if err != nil {
		return nil, err
	}
	var s sphere
	if err := json.Unmarshal(b, &s); err != nil {
		return nil, err
	}
	return &s, nil
}

func diffSpheres(old, cur *sphere) []deltaRow {
	out := make([]deltaRow, 0, 64)
	for name, curRows := range cur.Metrics {
		oldRows := old.Metrics[name]
		oldByID := map[string]metric{}
		for _, m := range oldRows {
			oldByID[m.ID] = m
		}
		for _, m := range curRows {
			prev, ok := oldByID[m.ID]
			if !ok {
				continue
			}
			if prev.Denom < 8 || m.Denom < 8 {
				continue
			}
			d := m.End - prev.End
			di := m.ImpEnd - prev.ImpEnd
			if d == 0 && di == 0 {
				continue
			}
			out = append(out, deltaRow{Sphere: name, ID: m.ID, Label: m.Label, Then: prev.End, Now: m.End, Delta: d,
				ImpThen: prev.ImpEnd, ImpNow: m.ImpEnd, Denom: m.Denom})
		}
	}
	sort.Slice(out, func(i, j int) bool {
		return abs(out[i].Delta)+abs(out[i].ImpNow-out[i].ImpThen) > abs(out[j].Delta)+abs(out[j].ImpNow-out[j].ImpThen)
	})
	return out
}

func diffRows(then, now []verdictRow) []deltaRow {
	byID := map[string]verdictRow{}
	for _, r := range then {
		byID[r.ID] = r
	}
	out := make([]deltaRow, 0, len(now))
	for _, r := range now {
		prev, ok := byID[r.ID]
		if !ok {
			continue
		}
		if prev.Denom < 8 || r.Denom < 8 {
			continue
		}
		out = append(out, deltaRow{ID: r.ID, Label: r.Label, Then: float64(prev.Mine), Now: float64(r.Mine), Delta: float64(r.Mine - prev.Mine), ImpThen: prev.ImpStart, ImpNow: r.ImpStart, Denom: r.Denom})
	}
	sort.Slice(out, func(i, j int) bool { return abs(out[i].Delta) > abs(out[j].Delta) })
	return out
}

func abs(f float64) float64 {
	if f < 0 {
		return -f
	}
	return f
}

type watchEntry struct {
	Target string    `json:"target"`
	Sphere string    `json:"sphere"`
	Email  string    `json:"email,omitempty"`
	Added  time.Time `json:"added"`
	Last   time.Time `json:"last,omitempty"`
	Risks  []string  `json:"risks,omitempty"`
}

type watchStore struct {
	mu    chan struct{}
	path  string
	Items []watchEntry `json:"items"`
}

func newWatchStore(path string) *watchStore {
	w := &watchStore{mu: make(chan struct{}, 1), path: path}
	w.mu <- struct{}{}
	if b, err := os.ReadFile(path); err == nil {
		json.Unmarshal(b, &w.Items)
	}
	return w
}

func (w *watchStore) save() {
	b, err := json.MarshalIndent(w.Items, "", "  ")
	if err != nil {
		return
	}
	if dir := filepath.Dir(w.path); dir != "" {
		os.MkdirAll(dir, 0o755)
	}
	os.WriteFile(w.path, b, 0o600)
}

func (w *watchStore) add(e watchEntry) bool {
	<-w.mu
	defer func() { w.mu <- struct{}{} }()
	for _, it := range w.Items {
		if strings.EqualFold(it.Target, e.Target) && it.Sphere == e.Sphere {
			return false
		}
	}
	if len(w.Items) >= 500 {
		return false
	}
	w.Items = append(w.Items, e)
	w.save()
	return true
}

func (w *watchStore) snapshot() []watchEntry {
	<-w.mu
	defer func() { w.mu <- struct{}{} }()
	out := make([]watchEntry, len(w.Items))
	copy(out, w.Items)
	return out
}

func (w *watchStore) update(e watchEntry) {
	<-w.mu
	defer func() { w.mu <- struct{}{} }()
	for i := range w.Items {
		if strings.EqualFold(w.Items[i].Target, e.Target) && w.Items[i].Sphere == e.Sphere {
			w.Items[i] = e
			break
		}
	}
	w.save()
}

func mailerConfigured() bool {
	return os.Getenv("RADAR_SMTP_HOST") != ""
}

func sendMail(to, subject, body string) error {
	if !mailerConfigured() || to == "" {
		return fmt.Errorf("smtp not configured")
	}
	host := os.Getenv("RADAR_SMTP_HOST")
	port := os.Getenv("RADAR_SMTP_PORT")
	if port == "" {
		port = "587"
	}
	from := os.Getenv("RADAR_SMTP_FROM")
	if from == "" {
		from = "radar@localhost"
	}
	var auth smtp.Auth
	if u := os.Getenv("RADAR_SMTP_USER"); u != "" {
		auth = smtp.PlainAuth("", u, os.Getenv("RADAR_SMTP_PASS"), host)
	}
	msg := "From: " + from + "\r\nTo: " + to + "\r\nSubject: " + subject + "\r\nMIME-Version: 1.0\r\nContent-Type: text/plain; charset=utf-8\r\n\r\n" + body
	return smtp.SendMail(host+":"+port, auth, from, []string{to}, []byte(msg))
}

func riskList(rows []verdictRow) []string {
	out := make([]string, 0, 8)
	for _, r := range rows {
		if r.Verdict == "removed" || r.Verdict == "fading" {
			out = append(out, r.Label)
		}
	}
	return out
}

func (s *scanner) watchLoop(every time.Duration, store *watchStore) {
	if every <= 0 {
		return
	}
	for range time.Tick(every) {
		for _, e := range store.snapshot() {
			targets, err := resolveTargets(e.Target)
			if err != nil || len(targets) == 0 {
				continue
			}
			dates := spread(s.from, s.to, 7)
			results := scanAll([]collection{{Name: e.Sphere, Repos: targets}}, 2, false, dates)
			mine := projectTechs(results, s.to)
			ecos := map[string]int{}
			for _, r := range results {
				for _, smp := range r.Samples {
					ecos[smp.Eco]++
				}
			}
			res := join(e.Sphere, s.base, mine, len(targets), nil, ecos, "", false)
			risks := riskList(res.Rows)
			fresh := make([]string, 0, len(risks))
			known := map[string]bool{}
			for _, r := range e.Risks {
				known[r] = true
			}
			for _, r := range risks {
				if !known[r] {
					fresh = append(fresh, r)
				}
			}
			if len(fresh) > 0 {
				subject := "Tech Radar: " + e.Target + " — новые риски"
				body := "Репозитории: " + e.Target + "\nСфера: " + e.Sphere + "\nНовые риски: " + strings.Join(fresh, ", ") + "\n\nhttps://radar.oleg-sidorkin.ru/?target=" + e.Target
				if err := sendMail(e.Email, subject, body); err != nil {
					fmt.Println("watch mail:", err)
				}
			}
			e.Last = time.Now().UTC()
			e.Risks = risks
			store.update(e)
		}
	}
}

func verifySignature(secret string, body []byte, header string) bool {
	if secret == "" {
		return false
	}
	const prefix = "sha256="
	if !strings.HasPrefix(header, prefix) {
		return false
	}
	got, err := hex.DecodeString(strings.TrimPrefix(header, prefix))
	if err != nil {
		return false
	}
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write(body)
	return hmac.Equal(mac.Sum(nil), got)
}

type prPayload struct {
	Action      string `json:"action"`
	Number      int    `json:"number"`
	PullRequest struct {
		Head struct {
			SHA string `json:"sha"`
		} `json:"head"`
	} `json:"pull_request"`
	Repository struct {
		FullName string `json:"full_name"`
	} `json:"repository"`
}

func sphereForRepo(cfg config, repo string) string {
	for _, c := range cfg.Collections {
		for _, r := range c.Repos {
			if strings.EqualFold(r, repo) {
				return c.Name
			}
		}
	}
	return ""
}

func commentBody(res scanResult) string {
	var b strings.Builder
	b.WriteString("**Tech Radar** — сравнение с открытыми проектами сферы «" + res.Sphere + "»\n\n")
	removed, fading := 0, 0
	for _, r := range res.Rows {
		switch r.Verdict {
		case "removed":
			removed++
		case "fading":
			fading++
		}
	}
	fmt.Fprintf(&b, "Выпиливается: %d, тихо уходит из кода: %d, технологий сопоставлено: %d.\n\n", removed, fading, len(res.Rows))
	b.WriteString("| Технология | Манифест | В коде | Решение |\n|---|---|---|---|\n")
	n := 0
	for _, r := range res.Rows {
		if r.Verdict != "removed" && r.Verdict != "fading" {
			continue
		}
		if n >= 8 {
			break
		}
		n++
		fmt.Fprintf(&b, "| %s | %.0f → %.0f | %.0f → %.0f | %s |\n", r.Label, r.Start, r.End, r.ImpStart, r.ImpEnd, r.Action)
	}
	if n == 0 {
		b.WriteString("| — | — | — | нет изменений |\n")
	}
	return b.String()
}

func postComment(owner, repo string, number int, body string) error {
	if apiToken == "" {
		return fmt.Errorf("no token")
	}
	payload, _ := json.Marshal(map[string]string{"body": body})
	u := fmt.Sprintf("https://api.github.com/repos/%s/%s/issues/%d/comments", owner, repo, number)
	req, err := http.NewRequest("POST", u, strings.NewReader(string(payload)))
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "tech-radar")
	if apiToken != "" {
		req.Header.Set("Authorization", "Bearer "+apiToken)
	}
	resp, err := httpClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	io.Copy(io.Discard, resp.Body)
	if resp.StatusCode >= 300 {
		return fmt.Errorf("comment: %s", resp.Status)
	}
	return nil
}

func csvRows(res scanResult) [][]string {
	rows := [][]string{{"technology", "slot", "eco", "verdict", "manifest_start", "manifest_end", "manifest_growth", "code_start", "code_end", "code_growth", "files", "repos", "denom"}}
	for _, r := range res.Rows {
		rows = append(rows, []string{
			r.Label, r.Slot, r.Eco, r.Verdict,
			strconv.FormatFloat(r.Start, 'f', 1, 64),
			strconv.FormatFloat(r.End, 'f', 1, 64),
			strconv.FormatFloat(r.Growth, 'f', 1, 64),
			strconv.FormatFloat(r.ImpStart, 'f', 1, 64),
			strconv.FormatFloat(r.ImpEnd, 'f', 1, 64),
			strconv.FormatFloat(r.ImpGrowth, 'f', 1, 64),
			strconv.Itoa(r.ImpFiles),
			strconv.Itoa(r.Mine),
			strconv.Itoa(r.Denom),
		})
	}
	return rows
}

func writeCSV(w io.Writer, res scanResult) {
	cw := csv.NewWriter(w)
	for _, row := range csvRows(res) {
		cw.Write(row)
	}
	cw.Flush()
}

func sarifPayload(res scanResult) map[string]any {
	results := make([]map[string]any, 0, len(res.Rows))
	for _, r := range res.Rows {
		level := "note"
		switch r.Verdict {
		case "removed", "fading":
			level = "warning"
		case "absent":
			level = "recommendation"
		}
		results = append(results, map[string]any{
			"ruleId":  "tech-radar/" + r.ID,
			"level":   level,
			"message": map[string]string{"text": fmt.Sprintf("%s: манифест %.0f%% → %.0f%%, в коде %.0f%% → %.0f%%", r.Label, r.Start, r.End, r.ImpStart, r.ImpEnd)},
			"locations": []map[string]any{{
				"physicalLocation": map[string]any{
					"artifactLocation": map[string]string{"uri": "package.json"},
				},
			}},
			"properties": map[string]any{"slot": r.Slot, "eco": r.Eco, "verdict": r.Verdict, "repos": r.Mine},
		})
	}
	return map[string]any{
		"$schema": "https://json.schemastore.org/sarif-2.1.0.json",
		"version": "2.1.0",
		"runs": []map[string]any{{
			"tool":    map[string]any{"driver": map[string]any{"name": "tech-radar", "version": "1.0.0"}},
			"results": results,
		}},
	}
}

func badgeSVG(label, value, color string) []byte {
	w := 20 + len(label)*7 + len(value)*8
	return []byte(fmt.Sprintf(`<svg xmlns="http://www.w3.org/2000/svg" width="%d" height="20" role="img" aria-label="%s: %s">
<rect width="%d" height="20" fill="#24292f"/>
<rect x="%d" width="%d" height="20" fill="%s"/>
<g fill="#fff" font-family="Verdana,DejaVu Sans,sans-serif" font-size="11">
<text x="10" y="14">%s</text>
<text x="%d" y="14">%s</text>
</g></svg>`, w, html.EscapeString(label), html.EscapeString(value), w,
		20+len(label)*7, len(value)*8+10, color, html.EscapeString(label), 26+len(label)*7, html.EscapeString(value)))
}

func sphereSlug(name string) string {
	s := strings.ToLower(name)
	s = strings.ReplaceAll(s, " and ", "-")
	s = strings.ReplaceAll(s, " ", "-")
	return s
}

func sphereFromSlug(base *sphere, cfg config, slug string) string {
	for _, c := range cfg.Collections {
		if sphereSlug(c.Name) == slug {
			return c.Name
		}
	}
	for n := range base.Metrics {
		if sphereSlug(n) == slug {
			return n
		}
	}
	return ""
}

func registerExtras(mux *http.ServeMux, sc *scanner, cfg config, base *sphere, snapDir string, store *watchStore, scanLimit *limiter) {
	mux.HandleFunc("/api/changes", func(w http.ResponseWriter, r *http.Request) {
		names := listSnapshots(snapDir)
		if len(names) < 2 {
			writeJSON(w, 200, map[string]any{"snapshots": names, "rows": []deltaRow{}, "note": "нужно минимум два снапшота базы"})
			return
		}
		from := r.URL.Query().Get("from")
		to := r.URL.Query().Get("to")
		if from == "" {
			from = names[len(names)-2]
		}
		if to == "" {
			to = names[len(names)-1]
		}
		oldS, err := loadSnapshot(snapDir, from)
		if err != nil {
			writeJSON(w, 400, map[string]string{"error": "нет снапшота " + from})
			return
		}
		curS, err := loadSnapshot(snapDir, to)
		if err != nil {
			writeJSON(w, 400, map[string]string{"error": "нет снапшота " + to})
			return
		}
		rows := diffSpheres(oldS, curS)
		if len(rows) > 60 {
			rows = rows[:60]
		}
		oldTotal, curTotal := 0, 0
		for _, n := range oldS.Repos {
			oldTotal += n
		}
		for _, n := range curS.Repos {
			curTotal += n
		}
		writeJSON(w, 200, map[string]any{"from": from, "to": to, "snapshots": names, "rows": rows,
			"reposFrom": oldTotal, "reposTo": curTotal})
	})

	mux.HandleFunc("/api/watch", func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet:
			items := store.snapshot()
			masked := make([]map[string]any, 0, len(items))
			for _, it := range items {
				hasMail := it.Email != ""
				masked = append(masked, map[string]any{"target": it.Target, "sphere": it.Sphere, "email": hasMail, "last": it.Last, "risks": it.Risks})
			}
			writeJSON(w, 200, map[string]any{"items": masked, "mail": mailerConfigured()})
		case http.MethodPost:
			if !scanLimit.allow(clientIP(r)) {
				writeJSON(w, 429, map[string]string{"error": "слишком много запросов"})
				return
			}
			var req watchEntry
			r.Body = http.MaxBytesReader(w, r.Body, 2048)
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
				writeJSON(w, 400, map[string]string{"error": "плохой запрос"})
				return
			}
			if _, ok := base.Metrics[req.Sphere]; !ok {
				writeJSON(w, 400, map[string]string{"error": "неизвестная сфера"})
				return
			}
			if _, err := resolveTargets(req.Target); err != nil {
				writeJSON(w, 400, map[string]string{"error": err.Error()})
				return
			}
			if req.Email != "" && !strings.Contains(req.Email, "@") {
				writeJSON(w, 400, map[string]string{"error": "плохой email"})
				return
			}
			req.Added = time.Now().UTC()
			if !store.add(req) {
				writeJSON(w, 200, map[string]string{"status": "уже следим"})
				return
			}
			writeJSON(w, 200, map[string]string{"status": "следим"})
		default:
			writeJSON(w, 405, map[string]string{"error": "method not allowed"})
		}
	})

	mux.HandleFunc("/api/export", func(w http.ResponseWriter, r *http.Request) {
		id := r.URL.Query().Get("id")
		job := sc.get(id)
		if job == nil || job.Result == nil {
			writeJSON(w, 404, map[string]string{"error": "нет результата"})
			return
		}
		switch r.URL.Query().Get("format") {
		case "csv":
			w.Header().Set("Content-Type", "text/csv; charset=utf-8")
			w.Header().Set("Content-Disposition", `attachment; filename="radar.csv"`)
			writeCSV(w, *job.Result)
		case "sarif":
			w.Header().Set("Content-Type", "application/sarif+json; charset=utf-8")
			json.NewEncoder(w).Encode(sarifPayload(*job.Result))
		default:
			writeJSON(w, 400, map[string]string{"error": "format=csv|sarif"})
		}
	})

	mux.HandleFunc("/badge.svg", func(w http.ResponseWriter, r *http.Request) {
		sphereName := r.URL.Query().Get("sphere")
		var rows []metric
		if id := r.URL.Query().Get("id"); id != "" {
			if job := sc.get(id); job != nil && job.Result != nil {
				sphereName = job.Result.Sphere
			}
		}
		rows = base.Metrics[sphereName]
		if len(rows) == 0 {
			w.Header().Set("Content-Type", "image/svg+xml")
			w.Write(badgeSVG("tech radar", "unknown sphere", "#8b949e"))
			return
		}
		removed, standard := 0, 0
		for _, m := range rows {
			if m.State == "removed" || m.State == "fading" {
				removed++
			}
			if m.State == stateStandard {
				standard++
			}
		}
		color := "#3fb950"
		if removed > 0 {
			color = "#f85149"
		}
		w.Header().Set("Content-Type", "image/svg+xml")
		w.Header().Set("Cache-Control", "public, max-age=300")
		w.Write(badgeSVG("radar "+strings.ToLower(sphereName), fmt.Sprintf("%d leaving / %d standard", removed, standard), color))
	})

	mux.HandleFunc("/sphere/", func(w http.ResponseWriter, r *http.Request) {
		slug := strings.TrimPrefix(r.URL.Path, "/sphere/")
		name := sphereFromSlug(base, cfg, slug)
		if name == "" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Write(spherePage(name, base))
	})

	mux.HandleFunc("/sitemap.xml", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/xml; charset=utf-8")
		var b strings.Builder
		b.WriteString(`<?xml version="1.0" encoding="UTF-8"?><urlset xmlns="http://www.sitemaps.org/schemas/sitemap/0.9">`)
		b.WriteString("<url><loc>/</loc></url>")
		for _, c := range cfg.Collections {
			fmt.Fprintf(&b, "<url><loc>/sphere/%s</loc></url>", sphereSlug(c.Name))
		}
		b.WriteString("</urlset>")
		w.Write([]byte(b.String()))
	})

	mux.HandleFunc("/api/github/webhook", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 1<<20))
		if err != nil {
			http.Error(w, "bad body", http.StatusBadRequest)
			return
		}
		if !verifySignature(os.Getenv("RADAR_WEBHOOK_SECRET"), body, r.Header.Get("X-Hub-Signature-256")) {
			http.Error(w, "bad signature", http.StatusUnauthorized)
			return
		}
		if r.Header.Get("X-GitHub-Event") != "pull_request" {
			w.WriteHeader(http.StatusAccepted)
			return
		}
		var p prPayload
		if err := json.Unmarshal(body, &p); err != nil {
			http.Error(w, "bad payload", http.StatusBadRequest)
			return
		}
		if p.Action != "opened" && p.Action != "synchronize" && p.Action != "reopened" {
			w.WriteHeader(http.StatusAccepted)
			return
		}
		sphereName := sphereForRepo(cfg, p.Repository.FullName)
		if sphereName == "" {
			w.WriteHeader(http.StatusAccepted)
			return
		}
		dates := spread(sc.from, sc.to, 7)
		results := scanAll([]collection{{Name: sphereName, Repos: []string{p.Repository.FullName}}}, 2, false, dates)
		mine := projectTechs(results, sc.to)
		res := join(sphereName, sc.base, mine, 1, nil, map[string]int{}, "", false)
		owner, repoName, _ := strings.Cut(p.Repository.FullName, "/")
		if err := postComment(owner, repoName, p.Number, commentBody(res)); err != nil {
			fmt.Println("webhook comment:", err)
		}
		w.WriteHeader(http.StatusAccepted)
	})
}

func stateRu(s string) string {
	switch s {
	case "removed":
		return "выпиливается"
	case "fading":
		return "уходит из кода"
	case stateStandard:
		return "стандарт"
	case "rising":
		return "приходит"
	}
	return "ниша"
}

func spherePage(name string, base *sphere) []byte {
	rows := append([]metric(nil), base.Metrics[name]...)
	sort.Slice(rows, func(i, j int) bool { return rows[i].Growth > rows[j].Growth })
	var b strings.Builder
	fmt.Fprintf(&b, `<!doctype html><html lang="ru"><head><meta charset="utf-8">
<title>%s — Tech Radar</title>
<meta name="description" content="Динамика технологий в сфере «%s» по истории коммитов: что растёт и что уходит.">
<link rel="canonical" href="/sphere/%s">
<style>body{background:#0d1117;color:#e6edf3;font:15px/1.5 -apple-system,Segoe UI,Roboto,sans-serif;margin:0;padding:40px 20px}
main{max-width:960px;margin:0 auto}h1{font-size:26px;margin:0 0 6px}p.lead{color:#8b949e;margin:0 0 24px}
table{border-collapse:collapse;width:100%%}th,td{text-align:left;padding:8px 10px;border-bottom:1px solid #21262d;font-size:14px}
th{color:#8b949e;font-weight:500}td.n{font-variant-numeric:tabular-nums}.up{color:#3fb950}.down{color:#f85149}
a{color:#58a6ff}</style></head><body><main>
<h1>Сфера: %s</h1><p class="lead">Данные из истории коммитов %s — %s. <a href="/">Открыть радар</a></p>
<table><tr><th>Технология</th><th>Статус</th><th>Начало</th><th>Конец</th><th>Рост</th><th>В коде</th><th>Решение</th></tr>`,
		html.EscapeString(name), html.EscapeString(name), sphereSlug(name), html.EscapeString(name), base.From, base.To)
	for _, m := range rows {
		cls := "up"
		if m.Growth < 0 {
			cls = "down"
		}
		fmt.Fprintf(&b, `<tr><td>%s</td><td>%s</td><td class="n">%.0f%%</td><td class="n">%.0f%%</td><td class="n %s">%+.0f</td><td class="n">%.0f%%</td><td>%s</td></tr>`,
			html.EscapeString(m.Label), html.EscapeString(stateRu(m.State)), m.Start, m.End, cls, m.Growth, m.ImpEnd, html.EscapeString(m.Action))
	}
	b.WriteString("</table></main></body></html>")
	return []byte(b.String())
}
