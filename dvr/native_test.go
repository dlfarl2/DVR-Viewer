package dvr

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestNativeGuardAndSave(t *testing.T) {
	dir := t.TempDir()
	var opened []string
	saveTo := filepath.Join(dir, "out", "b.mov")
	os.MkdirAll(filepath.Dir(saveTo), 0o755)
	s := NewServer(Options{Version: "t", Platform: "desktop", Token: "secret", Native: &NativeHooks{
		ChooseSave:   func(name string) (string, error) { return strings.TrimSuffix(saveTo, ".mov"), nil },
		ChooseFolder: func(string) (string, error) { return filepath.Dir(saveTo), nil },
		OpenURL:      func(u string) error { opened = append(opened, u); return nil },
		Reveal:       func(string) error { return nil },
	}})
	h := s.Handler()
	do := func(method, target, body string, cookie bool) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, target, strings.NewReader(body))
		r.Host = "127.0.0.1:5000"
		if cookie {
			r.AddCookie(&http.Cookie{Name: "dvrviewer", Value: "secret"})
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}

	if w := do("GET", "/api/status", "", false); w.Code != 403 {
		t.Fatalf("no cookie: %d", w.Code)
	}
	w := do("GET", "/?k=wrong", "", false)
	if w.Code != 403 {
		t.Fatalf("wrong token: %d", w.Code)
	}
	w = do("GET", "/?k=secret", "", false)
	if w.Code != 302 || !strings.Contains(w.Header().Get("Set-Cookie"), "dvrviewer=secret") {
		t.Fatalf("token: %d %v", w.Code, w.Header())
	}
	r := httptest.NewRequest("GET", "/api/status", nil)
	r.Host = "evil.example:5000"
	r.AddCookie(&http.Cookie{Name: "dvrviewer", Value: "secret"})
	rw := httptest.NewRecorder()
	h.ServeHTTP(rw, r)
	if rw.Code != 403 {
		t.Fatalf("foreign host: %d", rw.Code)
	}
	w = do("GET", "/api/status", "", true)
	var st map[string]any
	json.Unmarshal(w.Body.Bytes(), &st)
	if w.Code != 200 || st["native"] != true {
		t.Fatalf("status: %d %s", w.Code, w.Body)
	}

	// A finished export job with two files.
	jd := t.TempDir()
	for _, n := range []string{"a.mov", "b.mov"} {
		os.WriteFile(filepath.Join(jd, n), []byte("video "+n), 0o644)
	}
	s.jobs.mu.Lock()
	s.jobs.jobs[7] = &exportJob{ID: 7, State: "done", dir: jd, Files: []exportFile{
		{Name: "a.mov", path: filepath.Join(jd, "a.mov")}, {Name: "b.mov", path: filepath.Join(jd, "b.mov")}}}
	s.jobs.mu.Unlock()

	w = do("POST", "/api/native/save", `{"id":7,"index":1}`, true)
	if w.Code != 200 {
		t.Fatalf("save one: %d %s", w.Code, w.Body)
	}
	if b, _ := os.ReadFile(saveTo); string(b) != "video b.mov" {
		t.Fatalf("saved %q", b)
	}
	w = do("POST", "/api/native/save", `{"id":7}`, true)
	var res struct{ Saved []string }
	json.Unmarshal(w.Body.Bytes(), &res)
	if w.Code != 200 || len(res.Saved) != 2 || filepath.Base(res.Saved[0]) != "a.mov" || filepath.Base(res.Saved[1]) != "b 2.mov" {
		t.Fatalf("save all: %d %s", w.Code, w.Body)
	}
	if w := do("POST", "/api/native/reveal", `{"path":"/etc/passwd"}`, true); w.Code != 403 {
		t.Fatalf("reveal unknown: %d", w.Code)
	}
	body, _ := json.Marshal(map[string]string{"path": res.Saved[1]}) // Windows paths have backslashes
	if w := do("POST", "/api/native/reveal", string(body), true); w.Code != 200 {
		t.Fatalf("reveal: %d %s", w.Code, w.Body)
	}
	if w := do("POST", "/api/native/openurl", `{"url":"file:///etc/passwd"}`, true); w.Code != 400 {
		t.Fatalf("file url: %d", w.Code)
	}
	if w := do("POST", "/api/native/openurl", `{"url":"https://www.openstreetmap.org/copyright"}`, true); w.Code != 200 || len(opened) != 1 {
		t.Fatalf("openurl: %d", w.Code)
	}
}
