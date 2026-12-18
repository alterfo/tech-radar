package main

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func testFeedbackBase(t *testing.T) *sphere {
	t.Helper()
	base, err := loadSphere("baseline.json")
	if err != nil {
		t.Fatal(err)
	}
	return base
}

func TestFeedbackPagesAndLinks(t *testing.T) {
	base := testFeedbackBase(t)
	for _, l := range []locale{langRU, langET} {
		page, err := feedbackPageFor(l, base, feedbackView{})
		if err != nil {
			t.Fatal(err)
		}
		body := string(page)
		path := localePath(l, "/feedback")
		if !strings.Contains(body, `action="`+path+`"`) {
			t.Errorf("%s feedback page misses its form action", l)
		}
		for _, want := range []string{`name="message"`, `name="email"`, `name="website"`, `type="email"`, `maxlength="4000"`} {
			if !strings.Contains(body, want) {
				t.Errorf("%s feedback page misses %s", l, want)
			}
		}
		if data := structuredDataOf(t, body); data["@type"] != "ContactPage" {
			t.Errorf("%s feedback page has JSON-LD type %v", l, data["@type"])
		}

		home, err := renderAppFor(l, "", base)
		if err != nil {
			t.Fatal(err)
		}
		sphere := spherePageFor(l, "AI", base)
		tech := techPageFor(l, "AI", base, base.Metrics["AI"][0])
		link := `<a class="foot-link" href="` + path + `">`
		for name, body := range map[string]string{"home": string(home), "sphere": string(sphere), "tech": string(tech)} {
			if !strings.Contains(body, link) {
				t.Errorf("%s %s misses the feedback footer link", l, name)
			}
		}
	}
	if strings.Contains(string(mustFeedbackPage(t, langET)), "Обратная связь") {
		t.Error("Estonian feedback page contains Russian copy")
	}
}

func mustFeedbackPage(t *testing.T, l locale) []byte {
	t.Helper()
	page, err := feedbackPageFor(l, testFeedbackBase(t), feedbackView{})
	if err != nil {
		t.Fatal(err)
	}
	return page
}

func TestFeedbackNoticeAndEscaping(t *testing.T) {
	base := testFeedbackBase(t)
	page, err := feedbackPageFor(langRU, base, feedbackView{
		Message:     `<script>alert(1)</script>`,
		Email:       `bad"@example.com`,
		Notice:      message(langRU, "feedback.error.email"),
		NoticeRole:  "alert",
		NoticeClass: "err",
	})
	if err != nil {
		t.Fatal(err)
	}
	body := string(page)
	if strings.Contains(body, `<script>alert(1)</script>`) {
		t.Error("feedback message was not escaped")
	}
	if !strings.Contains(body, `&lt;script&gt;alert(1)&lt;/script&gt;`) {
		t.Error("feedback message is missing from the error page")
	}
	if !strings.Contains(body, `role="alert"`) || !strings.Contains(body, message(langRU, "feedback.error.email")) {
		t.Error("feedback error notice is missing")
	}
}

func TestFeedbackSubmissionStoresMessage(t *testing.T) {
	base := testFeedbackBase(t)
	path := filepath.Join(t.TempDir(), "feedback.json")
	store := newFeedbackStore(path)
	h := feedbackHandler(store, newLimiter(10, time.Hour), base)
	form := url.Values{"message": {"Ссылка ведёт не туда <важно>"}, "email": {"reader@example.com"}}
	req := httptest.NewRequest(http.MethodPost, "/feedback", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/feedback?sent=1" {
		t.Fatalf("submit = %d %q", rec.Code, rec.Header().Get("Location"))
	}
	items := store.snapshot()
	if len(items) != 1 {
		t.Fatalf("stored %d feedback items, want 1", len(items))
	}
	if items[0].Message != form.Get("message") || items[0].Email != "reader@example.com" || items[0].Lang != "ru" || items[0].ID == "" {
		t.Errorf("stored entry = %+v", items[0])
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if perm := info.Mode().Perm(); perm != 0o600 {
		t.Errorf("feedback file mode = %o, want 600", perm)
	}
	reloaded := newFeedbackStore(path).snapshot()
	if len(reloaded) != 1 || reloaded[0].Message != items[0].Message {
		t.Error("feedback did not survive reload")
	}
}

func TestFeedbackSubmissionLocalizedValidation(t *testing.T) {
	base := testFeedbackBase(t)
	store := newFeedbackStore(filepath.Join(t.TempDir(), "feedback.json"))
	h := withLocale(feedbackHandler(store, newLimiter(100, time.Hour), base))
	cases := []struct {
		name   string
		path   string
		form   url.Values
		status int
		notice string
	}{
		{"empty", "/feedback", url.Values{"message": {"   "}}, http.StatusBadRequest, "Напишите сообщение."},
		{"long", "/feedback", url.Values{"message": {strings.Repeat("я", feedbackMaxMessage+1)}}, http.StatusBadRequest, "Сообщение длиннее 4000 символов."},
		{"email", "/feedback", url.Values{"message": {"текст"}, "email": {"not-an-email"}}, http.StatusBadRequest, "Проверьте адрес email."},
		{"estonian", "/et/feedback", url.Values{"message": {"tekst"}, "email": {"not-an-email"}}, http.StatusBadRequest, "Kontrolli e-posti aadressi."},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodPost, tc.path, strings.NewReader(tc.form.Encode()))
			req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)
			if rec.Code != tc.status || !strings.Contains(rec.Body.String(), tc.notice) {
				t.Errorf("got %d, missing %q", rec.Code, tc.notice)
			}
		})
	}
	if len(store.snapshot()) != 0 {
		t.Error("invalid feedback was stored")
	}

	req := httptest.NewRequest(http.MethodPost, "/et/feedback", strings.NewReader(url.Values{
		"message": {"Viga lehel"},
		"email":   {"reader@example.com"},
	}.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/et/feedback?sent=1" {
		t.Fatalf("Estonian submit = %d %q", rec.Code, rec.Header().Get("Location"))
	}
	items := store.snapshot()
	if len(items) != 1 || items[0].Lang != "et" {
		t.Errorf("Estonian feedback = %+v", items)
	}
}

func TestFeedbackHoneypotAndRateLimit(t *testing.T) {
	base := testFeedbackBase(t)
	store := newFeedbackStore(filepath.Join(t.TempDir(), "feedback.json"))
	h := feedbackHandler(store, newLimiter(2, time.Hour), base)
	post := func(values url.Values) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, "/feedback", strings.NewReader(values.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec
	}
	if rec := post(url.Values{"message": {"spam"}, "website": {"https://example.com"}}); rec.Code != http.StatusSeeOther {
		t.Errorf("honeypot response = %d", rec.Code)
	}
	if len(store.snapshot()) != 0 {
		t.Error("honeypot submission was stored")
	}
	if rec := post(url.Values{"message": {"real message"}}); rec.Code != http.StatusSeeOther {
		t.Errorf("first real submission = %d", rec.Code)
	}
	if rec := post(url.Values{"message": {"second message"}}); rec.Code != http.StatusTooManyRequests {
		t.Errorf("rate-limited submission = %d, want 429", rec.Code)
	}
	if len(store.snapshot()) != 1 {
		t.Error("rate-limited submission was stored")
	}
}

func TestFeedbackStoreRefusesFullOrCorruptState(t *testing.T) {
	path := filepath.Join(t.TempDir(), "feedback.json")
	store := newFeedbackStore(path)
	store.limit = 1
	if err := store.add(feedbackEntry{ID: "one", Message: "one"}); err != nil {
		t.Fatal(err)
	}
	if err := store.add(feedbackEntry{ID: "two", Message: "two"}); !errors.Is(err, errFeedbackFull) {
		t.Fatalf("full store error = %v", err)
	}
	if len(store.snapshot()) != 1 {
		t.Error("full store lost its first message")
	}

	if err := os.WriteFile(path, []byte("{broken"), 0o600); err != nil {
		t.Fatal(err)
	}
	broken := newFeedbackStore(path)
	if err := broken.add(feedbackEntry{ID: "three", Message: "three"}); err == nil {
		t.Error("corrupt state was overwritten")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "{broken") {
		t.Error("corrupt feedback state was silently replaced")
	}

	bad := &feedbackStore{path: t.TempDir(), limit: 5}
	if err := bad.add(feedbackEntry{ID: "four", Message: "four"}); err == nil {
		t.Error("store accepted a message after a failed write")
	}
	if len(bad.snapshot()) != 0 {
		t.Error("failed write left the message in memory")
	}
}

func TestFeedbackSavedMessageIsJSON(t *testing.T) {
	base := testFeedbackBase(t)
	store := newFeedbackStore(filepath.Join(t.TempDir(), "feedback.json"))
	h := feedbackHandler(store, newLimiter(10, time.Hour), base)
	req := httptest.NewRequest(http.MethodPost, "/feedback", strings.NewReader(url.Values{"message": {"проверка"}}.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	h.ServeHTTP(httptest.NewRecorder(), req)
	data, err := json.Marshal(store.snapshot())
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), `"message":"проверка"`) {
		t.Errorf("feedback JSON = %s", data)
	}
}
