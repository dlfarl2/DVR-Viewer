package dvr

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

// Only the viewer's own page gets answers: right address, the key's cookie, not from
// another web site; and the page gets its Content-Security-Policy.
func TestGuard(t *testing.T) {
	s := NewServer(Options{Version: "test", Platform: "desktop", Token: "secret"})
	h := s.Handler()
	do := func(host, path string, cookie bool, hdr map[string]string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("GET", "http://"+host+path, nil)
		if cookie {
			r.AddCookie(&http.Cookie{Name: "dvrviewer", Value: "secret"})
		}
		for k, v := range hdr {
			r.Header.Set(k, v)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
	if w := do("127.0.0.1:1", "/api/status", false, nil); w.Code != 403 {
		t.Errorf("no cookie: %d", w.Code)
	}
	if w := do("evil.example:1", "/api/status", true, nil); w.Code != 403 {
		t.Errorf("rebinding (other host name): %d", w.Code)
	}
	if w := do("127.0.0.1:1", "/api/status", true, map[string]string{"Sec-Fetch-Site": "cross-site", "Sec-Fetch-Mode": "cors"}); w.Code != 403 {
		t.Errorf("another web site's request: %d", w.Code)
	}
	if w := do("127.0.0.1:1", "/?k=wrong", false, nil); w.Code != 403 {
		t.Errorf("wrong key: %d", w.Code)
	}
	w := do("127.0.0.1:1", "/?k=secret", false, map[string]string{"Sec-Fetch-Site": "cross-site", "Sec-Fetch-Mode": "navigate"})
	if w.Code != 302 || len(w.Result().Cookies()) != 1 {
		t.Errorf("start address: %d %v", w.Code, w.Result().Cookies())
	}
	w = do("127.0.0.1:1", "/api/status", true, map[string]string{"Sec-Fetch-Site": "same-origin"})
	if w.Code != 200 || w.Header().Get("Content-Security-Policy") == "" {
		t.Errorf("the page's own request: %d, CSP %q", w.Code, w.Header().Get("Content-Security-Policy"))
	}
	if w := do("localhost:1", "/", true, nil); w.Code != 200 {
		t.Errorf("localhost: %d", w.Code)
	}
}
