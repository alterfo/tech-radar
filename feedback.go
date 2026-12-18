package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"html/template"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

const (
	feedbackMaxMessage = 4000
	feedbackStoreLimit = 2000
	feedbackBodyLimit  = 64 << 10
)

var (
	errFeedbackFull = errors.New("feedback store full")
	reFeedbackEmail = regexp.MustCompile("^[A-Za-z0-9._%+-]+@[A-Za-z0-9.-]+\\.[A-Za-z]{2,}$")
)

type feedbackEntry struct {
	ID      string    `json:"id"`
	Created time.Time `json:"created"`
	Lang    string    `json:"lang"`
	Email   string    `json:"email,omitempty"`
	Message string    `json:"message"`
}

type feedbackStore struct {
	mu      sync.Mutex
	path    string
	limit   int
	loadErr error
	Items   []feedbackEntry `json:"items"`
}

func newFeedbackStore(path string) *feedbackStore {
	s := &feedbackStore{path: path, limit: feedbackStoreLimit}
	b, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return s
	}
	if err != nil {
		s.loadErr = err
		return s
	}
	if len(b) > 0 {
		if err := json.Unmarshal(b, s); err != nil {
			s.loadErr = err
		}
	}
	return s
}

func (s *feedbackStore) add(e feedbackEntry) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.loadErr != nil {
		return s.loadErr
	}
	if s.limit > 0 && len(s.Items) >= s.limit {
		return errFeedbackFull
	}
	s.Items = append(s.Items, e)
	if err := s.save(); err != nil {
		s.Items = s.Items[:len(s.Items)-1]
		return err
	}
	return nil
}

func (s *feedbackStore) save() error {
	b, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	if dir := filepath.Dir(s.path); dir != "" {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return err
		}
	}
	tmp := s.path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	if err := os.Rename(tmp, s.path); err != nil {
		os.Remove(tmp)
		return err
	}
	return nil
}

func (s *feedbackStore) snapshot() []feedbackEntry {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]feedbackEntry, len(s.Items))
	copy(out, s.Items)
	return out
}

type feedbackView struct {
	Message     string
	Email       string
	Notice      string
	NoticeClass string
	NoticeRole  string
}

type feedbackPageData struct {
	Lang        locale
	SEO         template.HTML
	LangSwitch  template.HTML
	Home        string
	Action      string
	Brand       string
	Tagline     string
	Slice       string
	NavLabel    string
	Back        string
	Link        string
	Eyebrow     string
	Heading     string
	Lead        string
	MessageText string
	MessageHint string
	EmailLabel  string
	Optional    string
	Submit      string
	Footer      string
	Message     string
	Email       string
	Notice      string
	NoticeClass string
	NoticeRole  string
}

var feedbackPageTemplate = template.Must(template.New("feedback").Parse(`<!doctype html>
<html lang="{{.Lang}}" data-theme="dark" data-accent="radar">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width,initial-scale=1">
{{.SEO}}<link rel="stylesheet" href="/tokens.css">
<link rel="stylesheet" href="/components.css">
</head>
<body class="feedback-page">
<div class="shell">
<header class="bar">
  <a class="brand" href="{{.Home}}">{{.Brand}}</a>
  <span class="brand-note">{{.Tagline}}</span>
  {{.LangSwitch}}
  <div class="health"><span>{{.Slice}}</span></div>
</header>
<nav class="crumbs" aria-label="{{.NavLabel}}">
  <a href="{{.Home}}">{{.Back}}</a>
  <span>/</span>
  <span>{{.Link}}</span>
</nav>
<header class="tech-head">
  <div>
    <p class="eyebrow">{{.Eyebrow}}</p>
    <h1 class="tech-title">{{.Heading}}</h1>
    <p class="tech-deck">{{.Lead}}</p>
  </div>
</header>
<section class="panel feedback-panel">
{{if .Notice}}  <p class="feedback-notice {{.NoticeClass}}" role="{{.NoticeRole}}">{{.Notice}}</p>{{end}}
  <form class="feedback-form" method="post" action="{{.Action}}">
    <label class="fb-field" for="fb-message">
      <span class="fb-label"><span class="qcap">{{.MessageText}}</span><span class="fb-hint" id="fb-message-hint">{{.MessageHint}}</span></span>
      <textarea class="fb-area" id="fb-message" name="message" rows="10" maxlength="4000" required aria-describedby="fb-message-hint">{{.Message}}</textarea>
    </label>
    <label class="fb-field" for="fb-email">
      <span class="fb-label"><span class="qcap">{{.EmailLabel}}</span><span class="fb-hint">{{.Optional}}</span></span>
      <input class="fb-input" id="fb-email" name="email" type="email" maxlength="254" autocomplete="email" value="{{.Email}}">
    </label>
    <div class="fb-trap" aria-hidden="true"><label>Website<input type="text" name="website" tabindex="-1" autocomplete="off"></label></div>
    <div class="fb-actions">
      <button class="btn" type="submit">{{.Submit}}</button>
    </div>
  </form>
</section>
<footer class="foot">{{.Footer}}</footer>
</div>
</body>
</html>`))

func feedbackFooterLink(l locale) string {
	return `<a class="foot-link" href="` + html.EscapeString(localePath(l, "/feedback")) + `">` + html.EscapeString(message(l, "feedback.link")) + `</a>`
}

func feedbackPageFor(l locale, base *sphere, view feedbackView) ([]byte, error) {
	title := message(l, "feedback.title")
	desc := message(l, "feedback.description")
	data := feedbackPageData{
		Lang:        l,
		SEO:         template.HTML(seoBlock(l, "/feedback", title, desc) + structuredData(l, "/feedback", title, desc, "ContactPage", base.Generated)),
		LangSwitch:  template.HTML(langSwitch(l, "/feedback", "")),
		Home:        localePath(l, "/"),
		Action:      localePath(l, "/feedback"),
		Brand:       message(l, "brand"),
		Tagline:     message(l, "tagline"),
		Slice:       messagef(l, "slice", longDateFor(l, base.To)),
		NavLabel:    message(l, "nav.label"),
		Back:        message(l, "brand.back"),
		Link:        message(l, "feedback.link"),
		Eyebrow:     message(l, "feedback.eyebrow"),
		Heading:     message(l, "feedback.heading"),
		Lead:        message(l, "feedback.lead"),
		MessageText: message(l, "feedback.message"),
		MessageHint: message(l, "feedback.messageHint"),
		EmailLabel:  message(l, "feedback.email"),
		Optional:    message(l, "feedback.optional"),
		Submit:      message(l, "feedback.submit"),
		Footer:      messagef(l, "page.sphere.footer", longDateFor(l, base.To)),
		Message:     view.Message,
		Email:       view.Email,
		Notice:      view.Notice,
		NoticeClass: view.NoticeClass,
		NoticeRole:  view.NoticeRole,
	}
	var b bytes.Buffer
	if err := feedbackPageTemplate.Execute(&b, data); err != nil {
		return nil, err
	}
	return b.Bytes(), nil
}

func feedbackHandler(store *feedbackStore, lim *limiter, base *sphere) http.HandlerFunc {
	respond := func(w http.ResponseWriter, l locale, status int, view feedbackView) {
		body, err := feedbackPageFor(l, base, view)
		if err != nil {
			http.Error(w, "render failed", http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Cache-Control", "no-store")
		w.WriteHeader(status)
		w.Write(body)
	}
	messageError := func(w http.ResponseWriter, l locale, status int, key, messageText, email string) {
		respond(w, l, status, feedbackView{Message: messageText, Email: email, Notice: message(l, key), NoticeClass: "err", NoticeRole: "alert"})
	}
	return func(w http.ResponseWriter, r *http.Request) {
		l := langOf(r)
		switch r.Method {
		case http.MethodGet, http.MethodHead:
			view := feedbackView{}
			if r.URL.Query().Get("sent") == "1" {
				view.Notice = message(l, "feedback.sent")
				view.NoticeClass = "ok"
				view.NoticeRole = "status"
			}
			respond(w, l, http.StatusOK, view)
			return
		case http.MethodPost:
		default:
			w.Header().Set("Allow", "GET, HEAD, POST")
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}

		if !lim.allow(clientIP(r)) {
			messageError(w, l, http.StatusTooManyRequests, "feedback.error.rate", "", "")
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, feedbackBodyLimit)
		if err := r.ParseForm(); err != nil {
			messageError(w, l, http.StatusBadRequest, "feedback.error.bad", "", "")
			return
		}
		if r.PostForm.Get("website") != "" {
			http.Redirect(w, r, localePath(l, "/feedback")+"?sent=1", http.StatusSeeOther)
			return
		}
		messageText := strings.TrimSpace(r.PostForm.Get("message"))
		email := strings.TrimSpace(r.PostForm.Get("email"))
		if messageText == "" {
			messageError(w, l, http.StatusBadRequest, "feedback.error.message", messageText, email)
			return
		}
		if !utf8.ValidString(messageText) || utf8.RuneCountInString(messageText) > feedbackMaxMessage {
			messageError(w, l, http.StatusBadRequest, "feedback.error.long", messageText, email)
			return
		}
		if email != "" && (len(email) > 254 || !reFeedbackEmail.MatchString(email)) {
			messageError(w, l, http.StatusBadRequest, "feedback.error.email", messageText, email)
			return
		}
		entry := feedbackEntry{ID: newID(), Created: time.Now().UTC(), Lang: string(l), Email: email, Message: messageText}
		if err := store.add(entry); err != nil {
			fmt.Println("feedback store:", err)
			status, key := http.StatusInternalServerError, "feedback.error.generic"
			if errors.Is(err, errFeedbackFull) {
				status, key = http.StatusServiceUnavailable, "feedback.error.full"
			}
			messageError(w, l, status, key, messageText, email)
			return
		}
		notifyFeedback(l, entry)
		http.Redirect(w, r, localePath(l, "/feedback")+"?sent=1", http.StatusSeeOther)
	}
}

func notifyFeedback(l locale, e feedbackEntry) {
	to := strings.TrimSpace(os.Getenv("RADAR_FEEDBACK_TO"))
	if to == "" || !mailerConfigured() {
		return
	}
	var b strings.Builder
	b.WriteString("Language: " + string(l) + "\n")
	if e.Email != "" {
		b.WriteString("Reply email: " + e.Email + "\n")
	}
	b.WriteString("\n" + e.Message + "\n\n--\nFeedback ID: " + e.ID + "\n")
	if err := sendMail(to, "Tech Radar feedback", b.String()); err != nil {
		fmt.Println("feedback mail:", err)
	}
}
