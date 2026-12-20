package dvr

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
)

// The map window's one-time link gives a key that opens the map page and its stream and
// nothing else; the link works once.
func TestMapWindowKey(t *testing.T) {
	var opened string
	s := NewServer(Options{Version: "test", Platform: "desktop", Token: "secret",
		Native: &NativeHooks{OpenURL: func(u string) error { opened = u; return nil }}})
	srv := httptest.NewServer(s.Handler())
	defer srv.Close()
	base := srv.URL

	// The viewer (with the app's key) asks for a window; the app opens the link.
	app := clientWith(t, base, &http.Cookie{Name: "dvrviewer", Value: "secret"})
	res, err := app.Post(base+"/api/mapsync/open", "application/json", strings.NewReader("{}"))
	if err != nil || res.StatusCode != 200 {
		t.Fatalf("open: %v %v", err, res)
	}
	var o struct {
		URL    string
		Opened bool
	}
	json.NewDecoder(res.Body).Decode(&o)
	res.Body.Close()
	if !o.Opened || opened != o.URL || !strings.Contains(o.URL, "/map?t=") {
		t.Fatalf("open gave %+v, opened %q", o, opened)
	}

	// The browser follows it: the map page.
	br := clientWith(t, base)
	res, err = br.Get(o.URL)
	if err != nil || res.StatusCode != 200 || res.Request.URL.Path != "/map.html" {
		t.Fatalf("link: %v %v", err, res)
	}
	res.Body.Close()
	get := func(c *http.Client, path string) int {
		r, err := c.Get(base + path)
		if err != nil {
			t.Fatal(err)
		}
		r.Body.Close()
		return r.StatusCode
	}
	for _, p := range []string{"/mapwin.js", "/leaflet.js"} {
		if c := get(br, p); c != 200 {
			t.Errorf("map key, %s: %d", p, c)
		}
	}
	for _, p := range []string{"/", "/index.html", "/app.js", "/api/status", "/api/track?id=1", "/api/mapsync/main", "/api/health"} {
		if c := get(br, p); c != 403 {
			t.Errorf("map key opened %s: %d", p, c)
		}
	}
	if r, _ := br.Post(base+"/api/mapsync/scene", "application/json", strings.NewReader("{}")); r.StatusCode != 403 {
		t.Errorf("map key posted a scene: %d", r.StatusCode)
	}
	// With that window connected, the desktop app opens no second one.
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, "GET", base+"/api/mapsync/events", nil)
	evr, err := (&http.Client{Jar: br.Jar}).Do(req)
	if err != nil || evr.StatusCode != 200 {
		t.Fatalf("events: %v %v", err, evr)
	}
	defer evr.Body.Close()
	time.Sleep(50 * time.Millisecond)
	opened = ""
	res, _ = app.Post(base+"/api/mapsync/open", "application/json", strings.NewReader("{}"))
	var again struct{ Already bool }
	json.NewDecoder(res.Body).Decode(&again)
	res.Body.Close()
	if !again.Already || opened != "" {
		t.Errorf("second window: %+v, opened %q", again, opened)
	}
	// The link again (another browser): refused.
	if c := get(clientWith(t, base), strings.TrimPrefix(o.URL, base)); c != 403 {
		t.Errorf("link used twice: %d", c)
	}
}

func clientWith(t *testing.T, base string, cs ...*http.Cookie) *http.Client {
	jar, _ := cookiejar.New(nil)
	u, _ := url.Parse(base)
	jar.SetCookies(u, cs)
	return &http.Client{Jar: jar, Timeout: 5 * time.Second}
}

// What the viewer sends reaches a map window, the current scene first; a click in the
// window reaches the viewer, which also hears how many windows are open.
func TestMapSyncStreams(t *testing.T) {
	s := NewServer(Options{Version: "test", Platform: "desktop"})
	srv := httptest.NewServer(s.Handler())
	defer srv.Close()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	events := func(path string) <-chan [2]string {
		req, _ := http.NewRequestWithContext(ctx, "GET", srv.URL+path, nil)
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		ch := make(chan [2]string, 16)
		go func() {
			defer res.Body.Close()
			sc := bufio.NewScanner(res.Body)
			var name string
			for sc.Scan() {
				l := sc.Text()
				switch {
				case strings.HasPrefix(l, "event: "):
					name = l[7:]
				case strings.HasPrefix(l, "data: "):
					ch <- [2]string{name, l[6:]}
				}
			}
		}()
		return ch
	}
	next := func(ch <-chan [2]string) [2]string {
		select {
		case e := <-ch:
			return e
		case <-time.After(3 * time.Second):
			t.Fatal("no event")
		}
		return [2]string{}
	}
	post := func(path, body string) {
		r, err := http.Post(srv.URL+path, "application/json", strings.NewReader(body))
		if err != nil || r.StatusCode >= 300 {
			t.Fatalf("%s: %v %v", path, err, r)
		}
		io.Copy(io.Discard, r.Body)
		r.Body.Close()
	}
	main := events("/api/mapsync/main")
	if e := next(main); e != [2]string{"windows", `{"n":0}`} {
		t.Fatalf("first: %v", e)
	}
	post("/api/mapsync/scene", `{"rec":7,"route":[[1,2,0]]}`)
	win := events("/api/mapsync/events")
	if e := next(main); e != [2]string{"windows", `{"n":1}`} {
		t.Fatalf("count: %v", e)
	}
	if e := next(win); e[0] != "scene" || !strings.Contains(e[1], `"rec":7`) {
		t.Fatalf("scene: %v", e)
	}
	post("/api/mapsync/pos", `{"rec":7,"lat":1,"lon":2}`)
	if e := next(win); e[0] != "pos" {
		t.Fatalf("pos: %v", e)
	}
	post("/api/mapsync/cmd", `{"rec":7,"at":12.5}`)
	if e := next(main); e != [2]string{"seek", `{"rec":7,"at":12.5}`} {
		t.Fatalf("seek: %v", e)
	}
}
