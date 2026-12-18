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
	"net/url"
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
	Lang   string    `json:"lang,omitempty"`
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
				l := locale(e.Lang)
				if l != langET {
					l = langRU
				}
				subject := messagef(l, "watch.subject", e.Target)
				body := messagef(l, "watch.body", e.Target, e.Sphere, strings.Join(fresh, ", "), e.Target)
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
	rows := [][]string{{"technology", "slot", "slot_label", "eco", "verdict", "manifest_start", "manifest_end", "manifest_growth", "code_start", "code_end", "code_growth", "files", "repos", "denom"}}
	for _, r := range res.Rows {
		rows = append(rows, []string{
			r.Label, r.Slot, r.SlotLabel, r.Eco, r.Verdict,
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
			"properties": map[string]any{"slot": r.Slot, "slotLabel": r.SlotLabel, "eco": r.Eco, "verdict": r.Verdict, "repos": r.Mine},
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
	feedbackStore := newFeedbackStore(filepath.Join(filepath.Dir(store.path), "feedback.json"))
	mux.HandleFunc("/feedback", feedbackHandler(feedbackStore, newLimiter(5, time.Hour), base))
	mux.HandleFunc("/api/changes", func(w http.ResponseWriter, r *http.Request) {
		l := langOf(r)
		names := listSnapshots(snapDir)
		if len(names) < 2 {
			writeJSON(w, 200, map[string]any{"snapshots": names, "rows": []deltaRow{}, "note": message(l, "error.noTwoSnapshots")})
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
			writeJSON(w, 400, map[string]string{"error": messagef(l, "error.noSnapshot", from)})
			return
		}
		curS, err := loadSnapshot(snapDir, to)
		if err != nil {
			writeJSON(w, 400, map[string]string{"error": messagef(l, "error.noSnapshot", to)})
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
		l := langOf(r)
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
				writeJSON(w, 429, map[string]string{"error": message(l, "error.tooMany")})
				return
			}
			var req watchEntry
			r.Body = http.MaxBytesReader(w, r.Body, 2048)
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
				writeJSON(w, 400, map[string]string{"error": message(l, "error.badRequest")})
				return
			}
			if _, ok := base.Metrics[req.Sphere]; !ok {
				writeJSON(w, 400, map[string]string{"error": message(l, "error.unknownSphere")})
				return
			}
			if _, err := resolveTargetsLang(l, req.Target); err != nil {
				writeJSON(w, 400, map[string]string{"error": err.Error()})
				return
			}
			if req.Email != "" && !strings.Contains(req.Email, "@") {
				writeJSON(w, 400, map[string]string{"error": message(l, "error.badEmail")})
				return
			}
			req.Added = time.Now().UTC()
			req.Lang = string(l)
			if !store.add(req) {
				writeJSON(w, 200, map[string]string{"status": message(l, "watch.already")})
				return
			}
			writeJSON(w, 200, map[string]string{"status": message(l, "watch.added")})
		default:
			writeJSON(w, 405, map[string]string{"error": "method not allowed"})
		}
	})

	mux.HandleFunc("/api/export", func(w http.ResponseWriter, r *http.Request) {
		l := langOf(r)
		id := r.URL.Query().Get("id")
		job := sc.get(id)
		if job == nil || job.Result == nil {
			writeJSON(w, 404, map[string]string{"error": message(l, "error.noResult")})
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
		rest := strings.Split(strings.Trim(strings.TrimPrefix(r.URL.Path, "/sphere/"), "/"), "/")
		name := sphereFromSlug(base, cfg, rest[0])
		if name == "" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		if len(rest) == 1 {
			w.Write(spherePageFor(langOf(r), name, base))
			return
		}
		if len(rest) == 3 && rest[1] == "tech" {
			for _, m := range base.Metrics[name] {
				if m.ID == rest[2] {
					w.Write(techPageFor(langOf(r), name, base, m))
					return
				}
			}
		}
		http.NotFound(w, r)
	})

	mux.HandleFunc("/sitemap.xml", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/xml; charset=utf-8")
		var b strings.Builder
		b.WriteString(`<?xml version="1.0" encoding="UTF-8"?><urlset xmlns="http://www.sitemaps.org/schemas/sitemap/0.9" xmlns:xhtml="http://www.w3.org/1999/xhtml">`)
		b.WriteString(sitemapEntry("/", base.Generated))
		b.WriteString(sitemapEntry("/feedback", base.Generated))
		for _, c := range cfg.Collections {
			slug := sphereSlug(c.Name)
			b.WriteString(sitemapEntry("/sphere/"+slug, base.Generated))
			for _, m := range base.Metrics[c.Name] {
				b.WriteString(sitemapEntry("/sphere/"+slug+"/tech/"+m.ID, base.Generated))
			}
		}
		b.WriteString("</urlset>")
		w.Write([]byte(b.String()))
	})
	mux.HandleFunc("/robots.txt", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		fmt.Fprintf(w, "User-agent: *\nAllow: /\nSitemap: %s/sitemap.xml\n", siteOrigin)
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

func spherePage(name string, base *sphere) []byte {
	return spherePageFor(langRU, name, base)
}

func spherePageFor(l locale, name string, base *sphere) []byte {
	rows := append([]metric(nil), base.Metrics[name]...)
	rank := map[string]int{"removed": 0, "fading": 1, stateStandard: 2, "rising": 3, "niche": 4}
	sort.SliceStable(rows, func(i, j int) bool {
		if rank[rows[i].State] != rank[rows[j].State] {
			return rank[rows[i].State] < rank[rows[j].State]
		}
		return rows[i].Growth > rows[j].Growth
	})
	slug := sphereSlug(name)
	path := "/sphere/" + slug
	title := messagef(l, "page.sphere.title", sphereName(l, name))
	desc := messagef(l, "page.sphere.description", sphereName(l, name))
	var b strings.Builder
	fmt.Fprintf(&b, `<!doctype html>
<html lang="%s" data-theme="dark" data-accent="radar">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width,initial-scale=1">
%s<link rel="stylesheet" href="%stokens.css">
<link rel="stylesheet" href="%scomponents.css">
</head>
<body class="sphere-page">
<div class="shell">
<header class="bar">
  <a class="brand" href="%s">%s</a>
  <span class="brand-note">%s</span>
  %s
  <div class="health"><span>%s</span></div>
</header>
<nav class="crumbs" aria-label="%s"><a href="%s">%s</a><span>/</span><span>%s</span></nav>
<header class="tech-head">
  <div>
    <p class="eyebrow">%s</p>
    <h1 class="tech-title">%s</h1>
    <p class="tech-deck">%s</p>
  </div>
  <a class="inline-act" href="%s">%s</a>
</header>
<section class="panel">
  <div class="panel-head"><div><h2>%s</h2><p>%s <a href="#method">%s →</a></p></div><span class="panel-side">%s</span></div>
  <div class="table-wrap">
    <table class="tech-table">
      <colgroup><col class="c-tech"><col class="c-repos"><col class="c-share"><col class="c-delta"><col class="c-code"><col class="c-decision"></colgroup>
      <thead><tr><th>%s</th><th class="num">%s</th><th class="num">%s</th><th class="num">%s</th><th class="num">%s</th><th>%s</th></tr></thead>
      <tbody>
`,
		l, seoBlock(l, path, title, desc)+structuredData(l, path, title, desc, "WebPage", base.Generated), localePath(l, "/"), localePath(l, "/"), localePath(l, "/"),
		html.EscapeString(message(l, "brand")), html.EscapeString(message(l, "tagline")), langSwitch(l, path, ""),
		html.EscapeString(messagef(l, "slice", longDateFor(l, base.To))), html.EscapeString(message(l, "nav.label")),
		localePath(l, "/"), html.EscapeString(message(l, "brand.back")), html.EscapeString(message(l, "page.sphere.crumbsSet")),
		html.EscapeString(messagef(l, "page.sphere.eyebrow", longDateFor(l, base.To))), html.EscapeString(sphereName(l, name)),
		html.EscapeString(messagef(l, "page.sphere.deck", longDateFor(l, base.From), longDateFor(l, base.To))),
		html.EscapeString(localePath(l, "/?mode=set&sphere="+url.QueryEscape(name))), html.EscapeString(message(l, "page.sphere.open")),
		html.EscapeString(messagef(l, "page.sphere.techs", len(rows))), html.EscapeString(message(l, "page.sphere.sort")),
		html.EscapeString(message(l, "method.summary")), html.EscapeString(messagef(l, "page.sphere.count", base.Repos[name])),
		html.EscapeString(message(l, "table.tech")), html.EscapeString(message(l, "table.reposShort")), html.EscapeString(message(l, "table.manifest")),
		html.EscapeString(message(l, "table.delta")), html.EscapeString(message(l, "table.code")), html.EscapeString(message(l, "table.decision")))
	for _, m := range rows {
		deltaClass := "keep"
		if m.Growth < 0 {
			deltaClass = "risk"
		}
		code := "—"
		if m.ImpDenom > 0 {
			code = fmt.Sprintf("%.0f%% → %.0f%%", m.ImpStart, m.ImpEnd)
		}
		fmt.Fprintf(&b, `<tr class="tech-row"><td class="tech-cell"><div class="tech-name"><span class="dot %s"></span><a class="tech-link" href="%s">%s</a></div><div class="tech-sub"><span class="eco-tag">%s</span>%s</div></td><td class="num">%d</td><td class="num">%.0f%% → %.0f%%</td><td class="num delta %s">%s</td><td class="num">%s</td><td class="decision"><div class="v %s">%s</div><div class="verdict-note">%s</div></td></tr>`,
			html.EscapeString(m.State), localePath(l, "/sphere/"+slug+"/tech/"+m.ID), html.EscapeString(m.Label),
			html.EscapeString(ecoRu(m.Eco)), html.EscapeString(slotText(l, m.Eco, m.Slot, m.SlotLabel)), m.Repos, m.Start, m.End,
			deltaClass, signedNum(m.Growth), code, html.EscapeString(m.State), html.EscapeString(stateText(l, m.State)), html.EscapeString(actionText(l, m.Action)))
	}
	b.WriteString(`      </tbody>
    </table>
  </div>
</section>
<details class="method" id="method">
  <summary>` + html.EscapeString(message(l, "method.summary")) + `</summary>
` + methodologyBodyFor(l) + `
</details>
<footer class="foot">` + html.EscapeString(messagef(l, "page.sphere.footer", longDateFor(l, base.To))) + ` · ` + feedbackFooterLink(l) + `</footer>
</div>
</body>
</html>`)
	return []byte(b.String())
}
