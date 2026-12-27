package dvr

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// slowReader makes the test card behave like an SD card in a USB reader (each read takes a
// while), and notices reads after it's closed.
type slowReader struct {
	f        DiskReader
	delay    time.Duration
	closed   atomic.Bool
	afterUse atomic.Int32
	reads    atomic.Int64
}

func (r *slowReader) ReadAt(b []byte, off int64) (int, error) {
	if r.closed.Load() {
		r.afterUse.Add(1)
		return 0, os.ErrClosed
	}
	r.reads.Add(1)
	time.Sleep(r.delay)
	return r.f.ReadAt(b, off)
}
func (r *slowReader) Close() error { r.closed.Store(true); return r.f.Close() }

func openSlow(t *testing.T, delay time.Duration) (*slowReader, testIDs) {
	d, _, ids := testDisk(t)
	return &slowReader{f: d, delay: delay}, ids
}

func waitIndexed(t *testing.T, x *placeIndex) indexStatus {
	t.Helper()
	deadline := time.Now().Add(3 * time.Minute)
	for time.Now().Before(deadline) {
		if st := x.status(); !st.Running {
			return st
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("indexing didn't finish")
	return indexStatus{}
}

func TestPlaceIndexSaveAndReload(t *testing.T) {
	c, _ := openTestCard(t)
	defer c.Close()
	dir := t.TempDir()
	var act cardActivity
	x := newPlaceIndex(c, dir, &act)
	x.start()
	st := waitIndexed(t, x)
	if st.Done != st.Total || st.Percent != 100 || st.Points < 300 {
		t.Fatalf("status %+v", st)
	}
	// The index is written to disk just after it's complete: wait for that.
	var files []string
	for i := 0; i < 50 && len(files) == 0; i++ {
		files, _ = filepath.Glob(filepath.Join(dir, "*.json.gz"))
		time.Sleep(100 * time.Millisecond)
	}
	if len(files) != 1 {
		t.Fatalf("saved files %v", files)
	}
	// Reopened: everything is there without reading the card again.
	y := newPlaceIndex(c, dir, &act)
	if s := y.status(); s.Done != s.Total || s.Points != st.Points {
		t.Fatalf("reloaded %+v, want %+v", s, st)
	}
	y.start()
	if y.status().Running {
		t.Fatal("a complete index started reading again")
	}
	// A recording that's no longer on the card is dropped; a new one gets read.
	y.mu.Lock()
	for k := range y.recs {
		delete(y.recs, k) // pretend this recording is new
		break
	}
	y.recs["999-0-20000101000000-f"] = &idxRec{Key: "999-0-20000101000000-f", P: []int32{0, 1, 2, 3, 0, 0, 0, 0}}
	y.mu.Unlock()
	y.save()
	z := newPlaceIndex(c, dir, &act)
	if _, ok := z.recs["999-0-20000101000000-f"]; ok {
		t.Fatal("recording gone from the card wasn't dropped")
	}
	if s := z.status(); s.Done != s.Total-1 {
		t.Fatalf("after drop %+v", s)
	}
	z.start()
	if s := waitIndexed(t, z); s.Done != s.Total || s.Points != st.Points {
		t.Fatalf("after re-index %+v", s)
	}
	z.stop() // waits for its save, which Windows won't let anyone delete halfway
	if err := clearIndexDir(dir); err != nil || indexDirSize(dir) != 0 {
		t.Fatalf("clearing failed: %v, %d bytes left", err, indexDirSize(dir))
	}
}

func TestPlaceSearch(t *testing.T) {
	c, ids := openTestCard(t)
	defer c.Close()
	var act cardActivity
	x := newPlaceIndex(c, "", &act)
	x.start()
	waitIndexed(t, x)

	// A spot in the middle of recording ids.B.
	var rec *Recording
	for _, r := range c.Recordings {
		if r.ID == ids.B {
			rec = r
		}
	}
	pts, _ := c.Track(ids.B)
	if rec == nil || len(pts) < 100 {
		t.Skip("test card lacks the recording")
	}
	mid := pts[len(pts)/2]
	res := x.search(searchRequest{Places: []searchPlace{{Lat: mid.Lat, Lon: mid.Lon}}, Radius: 100}, nil)
	found := false
	for _, v := range res.Visits {
		if v.Rec == ids.B && v.At <= mid.Offset+5 && v.At+float64(v.Duration) >= mid.Offset-5 {
			found = true
			if v.Offset != max(0, v.At-10) || v.Lat == 0 || len(v.Path) == 0 {
				t.Errorf("visit %+v", v)
			}
		}
	}
	if !found || res.Counts[0] != len(res.Visits) {
		t.Fatalf("no visit at %+v: %+v", mid, res)
	}

	// The end of ids.B and the start of ids.C are one visit, starting in ids.B.
	last := pts[len(pts)-1]
	res = x.search(searchRequest{Places: []searchPlace{{Lat: last.Lat, Lon: last.Lon}}, Radius: 150}, nil)
	for _, v := range res.Visits {
		if v.Rec == ids.C && v.At < 20 {
			t.Errorf("visit split at the recording change: %+v", v)
		}
	}

	// Filters: a date range without that day, and a time of day it wasn't driving.
	day := rec.Start.Format("2006-01-02")
	other := rec.Start.AddDate(0, 0, 2).Format("2006-01-02")
	if r := x.search(searchRequest{Places: []searchPlace{{Lat: mid.Lat, Lon: mid.Lon}}, From: other, To: other}, nil); len(r.Visits) != 0 {
		t.Errorf("date filter: %d visits", len(r.Visits))
	}
	if r := x.search(searchRequest{Places: []searchPlace{{Lat: mid.Lat, Lon: mid.Lon}}, From: day, To: day}, nil); len(r.Visits) == 0 {
		t.Error("date filter dropped the right day")
	}
	tod := map[bool]string{true: "night", false: "afternoon"}[rec.Start.Hour() >= 5 && rec.Start.Hour() < 12]
	if r := x.search(searchRequest{Places: []searchPlace{{Lat: mid.Lat, Lon: mid.Lon}}, TimeOfDay: tod}, nil); len(r.Visits) != 0 {
		t.Errorf("time of day %s: %d visits", tod, len(r.Visits))
	}

	// Speed over, with no place: every visit is faster than asked.
	fastest := 0
	for _, p := range pts {
		fastest = max(fastest, p.Speed)
	}
	r := x.search(searchRequest{SpeedOver: float64(fastest - 5)}, nil)
	if len(r.Visits) == 0 {
		t.Fatal("no speed visits")
	}
	for _, v := range r.Visits {
		if v.MaxKmh <= fastest-5 || v.Place != -1 {
			t.Errorf("speed visit %+v", v)
		}
	}
	// Neither a place nor a speed: nothing.
	if r := x.search(searchRequest{}, nil); len(r.Visits) != 0 {
		t.Error("empty search found visits")
	}
	if rt := x.routes("", "", 1000); len(rt) == 0 {
		t.Error("no routes")
	} else {
		n := 0
		for _, l := range rt {
			n += len(l)
		}
		if n > 1100 {
			t.Errorf("routes not thinned: %d points", n)
		}
	}
}

func TestSegDist(t *testing.T) {
	// A fast pass: positions 200 m either side of the place, the route through it.
	d, u := segDistM(40, -84, 40, -84.00235, 40, -83.99765)
	if d > 1 || u < 0.45 || u > 0.55 {
		t.Fatalf("segDist %v %v", d, u)
	}
	if d := distM(40, -84, 40.001, -84); d < 110 || d > 112 {
		t.Fatalf("distM %v", d)
	}
}

// The location index never gets in the way: starting a video while it runs is no
// slower than without it (by more than 100 ms), and closing the card stops it cleanly.
func TestIndexDoesNotBlock(t *testing.T) {
	start := func(withIndex bool) time.Duration {
		r, ids := openSlow(t, 2*time.Millisecond)
		s := NewServer(Options{Version: "dev", DataDir: t.TempDir()})
		if err := s.OpenReader(r, "slow"); err != nil {
			t.Fatal(err)
		}
		h := s.mux
		if withIndex {
			req := httptest.NewRequest("POST", "/api/index", nil)
			h.ServeHTTP(httptest.NewRecorder(), req)
			time.Sleep(300 * time.Millisecond) // let it get going
			if !s.index().status().Running {
				t.Fatal("index not running")
			}
		}
		var worst time.Duration
		for i := 0; i < 3; i++ {
			ctx, cancel := context.WithCancel(context.Background())
			req := httptest.NewRequest("GET", fmt.Sprintf("/api/stream?id=%d&cameras=0,1,2,3&t=", ids.B)+[]string{"30", "120", "200"}[i], nil).WithContext(ctx)
			w := &firstWrite{ResponseRecorder: httptest.NewRecorder(), started: time.Now(), got: make(chan time.Duration, 1)}
			go h.ServeHTTP(w, req)
			select {
			case d := <-w.got:
				worst = max(worst, d)
			case <-time.After(10 * time.Second):
				t.Fatal("stream didn't start")
			}
			cancel()
			time.Sleep(100 * time.Millisecond)
		}
		before := r.reads.Load()
		s.CloseCard("")
		if withIndex && r.afterUse.Load() != 0 {
			t.Errorf("%d reads after the card was closed", r.afterUse.Load())
		}
		_ = before
		return worst
	}
	// A busy computer can hold up any one start (GitHub's Macs now and then take 50 ms over
	// a 2 ms wait), so only a delay that comes back every time counts.
	const tries = 3
	for i := 1; ; i++ {
		without := start(false)
		with := start(true)
		t.Logf("stream start: %v without indexing, %v while indexing", without, with)
		if with <= without+100*time.Millisecond {
			break
		}
		if i == tries {
			t.Fatalf("indexing slowed starting a video %d times in a row: %v vs %v", tries, with, without)
		}
	}
}

type firstWrite struct {
	*httptest.ResponseRecorder
	once    sync.Once
	started time.Time
	got     chan time.Duration
}

func (w *firstWrite) Write(b []byte) (int, error) {
	w.once.Do(func() { w.got <- time.Since(w.started) })
	return w.ResponseRecorder.Write(b)
}
func (w *firstWrite) Flush() {}

func TestNominatim(t *testing.T) {
	var mu sync.Mutex
	var times []time.Time
	var last *http.Request
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		times = append(times, time.Now())
		last = r
		mu.Unlock()
		io.WriteString(w, `[{"name":"Kroger","display_name":"Kroger, Main Street, Dayton","category":"shop","type":"supermarket","lat":"39.75","lon":"-84.19"},
			{"name":"","display_name":"Main Street, Dayton","category":"highway","type":"residential","lat":"39.76","lon":"-84.2"},{"lat":"x","lon":"1"}]`)
	}))
	defer srv.Close()
	n := newNominatim("1.2.3")
	n.base = srv.URL
	box := &[4]float64{39.7, -84.3, 39.8, -84.1}
	ps, err := n.search(context.Background(), "Kroger on Main Street", "en", box)
	if err != nil || len(ps) != 2 || ps[0].Name != "Kroger" || ps[0].Kind != "shop/supermarket" || ps[1].Name != "Main Street" {
		t.Fatalf("%v %+v", err, ps)
	}
	q := last.URL.Query()
	if q.Get("q") != "Kroger on Main Street" || q.Get("bounded") != "1" || q.Get("accept-language") != "en" ||
		q.Get("viewbox") != "-84.35000,39.85000,-84.05000,39.65000" || q.Get("format") != "jsonv2" {
		t.Fatalf("query %v", q)
	}
	if ua := last.Header.Get("User-Agent"); !strings.HasPrefix(ua, "DVR-Viewer/1.2.3 (+https://github.com/dlfarl2/") {
		t.Fatalf("User-Agent %q", ua)
	}
	// The same search again comes from the cache; a different one waits a second.
	n.search(context.Background(), "Kroger on Main Street", "en", box)
	n.search(context.Background(), "school", "en", box)
	mu.Lock()
	defer mu.Unlock()
	if len(times) != 2 {
		t.Fatalf("%d requests, want 2 (one cached)", len(times))
	}
	if gap := times[1].Sub(times[0]); gap < 950*time.Millisecond {
		t.Fatalf("requests %v apart", gap)
	}
}

func TestPlaceRoutes(t *testing.T) {
	d, name, _ := testDisk(t)
	s := NewServer(Options{Version: "dev", DataDir: t.TempDir()})
	if err := s.OpenReader(d, name); err != nil {
		t.Fatal(err)
	}
	defer s.Shutdown()
	geo := &fakeGeo{}
	s.geo = geo
	h := s.mux
	do := func(method, url, body string) map[string]any {
		var rd io.Reader
		if body != "" {
			rd = strings.NewReader(body)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest(method, url, rd))
		var m map[string]any
		json.Unmarshal(w.Body.Bytes(), &m)
		m["_code"] = float64(w.Code)
		return m
	}
	if m := do("POST", "/api/search", `{"speedOver":10}`); m["_code"] != 200.0 {
		t.Fatalf("search %v", m)
	}
	waitIndexed(t, s.index())
	if m := do("POST", "/api/search", `{"speedOver":10}`); len(m["visits"].([]any)) == 0 {
		t.Fatalf("no visits %v", m["index"])
	}
	if m := do("GET", "/api/search", ""); m["_code"] != 405.0 {
		t.Fatal("GET search allowed")
	}
	if m := do("POST", "/api/search", strings.Repeat("x", 70000)); m["_code"] != 400.0 {
		t.Fatal("bad body accepted")
	}
	m := do("GET", "/api/places?q=Kroger&lang=fr", "")
	if m["_code"] != 200.0 || geo.lang != "fr" || geo.box == nil {
		t.Fatalf("places %v %+v", m, geo)
	}
	if m := do("GET", "/api/places?q=", ""); m["_code"] != 400.0 {
		t.Fatal("empty place accepted")
	}
	// The index is written to disk just after it's complete: wait for that.
	for i := 0; ; i++ {
		m := do("GET", "/api/index", "")
		if m["saved"].(float64) > 0 {
			break
		}
		if i == 50 {
			t.Fatalf("index %v", m)
		}
		time.Sleep(100 * time.Millisecond)
	}
	if m := do("DELETE", "/api/index", ""); m["saved"].(float64) != 0 {
		t.Fatalf("clear %v", m)
	}
}

type fakeGeo struct {
	lang string
	box  *[4]float64
}

func (g *fakeGeo) search(_ context.Context, q, lang string, box *[4]float64) ([]place, error) {
	g.lang, g.box = lang, box
	return []place{{Name: q, Lat: 1, Lon: 2}}, nil
}

// "Only where it stopped" with no place: stops of a minute or more.
func TestStopsSearch(t *testing.T) {
	_, x, _ := indexed(t)
	res := x.search(searchRequest{Stopped: true}, nil)
	for _, v := range res.Visits {
		if v.Duration < 60 || v.MinKmh > stoppedKmh || v.Place != -1 || !v.Stopped {
			t.Errorf("stop %+v", v)
		}
	}
	t.Logf("%d stops", len(res.Visits))
	// A made-up recording: still for 2 min across a recording change, then a 30 s stop.
	a := &idxRec{Key: "a", Start: 1000}
	for s := int32(0); s <= 60; s += 3 {
		a.P = append(a.P, s, 36e6, -82e6, 0, 0, 0, 0, 0)
	}
	b := &idxRec{Key: "b", Start: 1065}
	for s := int32(0); s <= 60; s += 3 {
		b.P = append(b.P, s, 36e6, -82e6, 0, 0, 0, 0, 0)
	}
	for s := int32(63); s <= 90; s += 3 {
		b.P = append(b.P, s, 36e6, -82e6, 50, 0, 0, 0, 0)
	}
	for s := int32(93); s <= 120; s += 3 {
		b.P = append(b.P, s, 36e6, -82e6, 0, 0, 0, 0, 0)
	}
	vs := mergeVisits(append(stopVisits(a), stopVisits(b)...))
	long := 0
	for _, v := range vs {
		if v.end-v.start >= 60 {
			long++
			if v.start != 1000 || v.end != 1125 {
				t.Errorf("joined stop %d-%d", v.start, v.end)
			}
		}
	}
	if long != 1 {
		t.Errorf("%d long stops in %+v", long, vs)
	}
}

// A request that got the index just before the card was closed must not start reading
// the closed card again.
func TestIndexNoRestartAfterStop(t *testing.T) {
	x := &placeIndex{recs: map[string]*idxRec{}, byKey: map[string]*Recording{"a": {}}}
	x.stop()
	x.start()
	if x.running {
		t.Fatal("index restarted after stop")
	}
}
