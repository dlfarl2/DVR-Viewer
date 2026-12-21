package dvr

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

func ring(s, w, n, e float64) string { // GeoJSON ring, [lon, lat]
	return fmt.Sprintf("[[%v,%v],[%v,%v],[%v,%v],[%v,%v],[%v,%v]]", w, s, e, s, e, n, w, n, w, s)
}

func TestAreaContains(t *testing.T) {
	// A square town with a hole (an excluded area) and a second, separate piece.
	a := parseArea(json.RawMessage(`{"type":"MultiPolygon","coordinates":[[` + ring(40, -106, 40.2, -105.8) + `,` + ring(40.08, -105.92, 40.12, -105.88) + `],[` + ring(41, -105, 41.1, -104.9) + `]]}`))
	if a == nil {
		t.Fatal("not parsed")
	}
	for _, c := range []struct {
		lat, lon float64
		in       bool
	}{{40.05, -105.95, true}, {40.1, -105.9, false}, {41.05, -104.95, true}, {40.5, -105.9, false}, {40.1, -105.7, false}} {
		if got := a.contains(c.lat, c.lon); got != c.in {
			t.Errorf("contains(%v,%v) = %v", c.lat, c.lon, got)
		}
	}
	if parseArea(json.RawMessage(`{"type":"Point","coordinates":[-105,40]}`)) != nil || parseArea(nil) != nil {
		t.Error("a point is not an area")
	}
}

// Searching an area finds driving anywhere inside it, not just near its centre.
func TestAreaSearch(t *testing.T) {
	s := NewServer(Options{Version: "dev", DataDir: t.TempDir()})
	d, name, ids := testDisk(t)
	if err := s.OpenReader(d, name); err != nil {
		t.Fatal(err)
	}
	defer s.Shutdown()
	pts, _ := s.card.Track(ids.B)
	if len(pts) < 100 {
		t.Skip("test card lacks the recording")
	}
	// A "town" around the second half of ids.B's route, its centre far from most of it.
	p1, p2 := pts[len(pts)/2], pts[len(pts)-1]
	sLat, nLat, wLon, eLon := 90.0, -90.0, 180.0, -180.0
	for _, p := range pts[len(pts)/2:] {
		sLat, nLat, wLon, eLon = min(sLat, p.Lat), max(nLat, p.Lat), min(wLon, p.Lon), max(eLon, p.Lon)
	}
	sLat, nLat, wLon, eLon = sLat-0.0005, nLat+0.0005, wLon-0.0005, eLon+0.0005
	geo := &fakeAreaGeo{geom: parseArea(json.RawMessage(`{"type":"Polygon","coordinates":[` + ring(sLat, wLon, nLat, eLon) + `]}`))}
	s.geo = geo
	x := s.index()
	x.start()
	waitIndexed(t, x)

	w := httptest.NewRecorder()
	s.mux.ServeHTTP(w, httptest.NewRequest("GET", "/api/places?q=Town", nil))
	var pl struct{ Places []place }
	json.Unmarshal(w.Body.Bytes(), &pl)
	if len(pl.Places) != 1 || pl.Places[0].Area == "" {
		t.Fatalf("places %s", w.Body)
	}
	body := fmt.Sprintf(`{"places":[{"lat":%v,"lon":%v,"area":%q}],"radius":30}`, (sLat+nLat)/2, (wLon+eLon)/2, pl.Places[0].Area)
	w = httptest.NewRecorder()
	s.mux.ServeHTTP(w, httptest.NewRequest("POST", "/api/search", strings.NewReader(body)))
	var res searchResult
	json.Unmarshal(w.Body.Bytes(), &res)
	var in *visit
	for i, v := range res.Visits {
		if v.Rec == ids.B {
			in = &res.Visits[i]
		}
	}
	if in == nil {
		t.Fatalf("no visit inside the area: %s", w.Body)
	}
	// It enters about half-way through ids.B and stays inside to the end of the recording
	// (merged with ids.C if the route stays inside), much longer than a 30 m circle allows.
	if in.At < p1.Offset-10 || in.At > p1.Offset+10 || in.Duration < int(p2.Offset-p1.Offset)-10 {
		t.Fatalf("area visit %+v (expected from %.0f s for %.0f s)", *in, p1.Offset, p2.Offset-p1.Offset)
	}
	// An unknown (expired) area id falls back to distance from the point.
	w = httptest.NewRecorder()
	s.mux.ServeHTTP(w, httptest.NewRequest("POST", "/api/search", strings.NewReader(strings.Replace(body, pl.Places[0].Area, "nope", 1))))
	if w.Code != 200 {
		t.Fatal(w.Code)
	}
}

type fakeAreaGeo struct{ geom *area }

func (g *fakeAreaGeo) search(_ context.Context, q, lang string, box *[4]float64) ([]place, error) {
	return []place{{Name: q, Lat: 1, Lon: 2, geom: g.geom}}, nil
}

// A big area (a county, a state) has its centre far from the routes: the bounded look-up
// finds nothing, so it looks again anywhere and keeps areas that overlap the routes.
func TestNominatimAreas(t *testing.T) {
	var mu sync.Mutex
	var reqs []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		reqs = append(reqs, r.URL.RawQuery)
		mu.Unlock()
		q := r.URL.Query()
		if q.Get("polygon_geojson") != "1" || q.Get("polygon_threshold") == "" {
			t.Errorf("no boundaries asked for: %v", q)
		}
		if q.Get("bounded") == "1" {
			io.WriteString(w, `[]`)
			return
		}
		io.WriteString(w, `[{"name":"Colorado","display_name":"Colorado, United States","category":"boundary","type":"administrative","lat":"39.7","lon":"-109.3",
			"geojson":{"type":"Polygon","coordinates":[`+ring(39, -113, 40.7, -104.6)+`]}},
			{"name":"Colorado City","display_name":"Colorado City, Pueblo County","category":"place","type":"town","lat":"40.3","lon":"-110.7",
			"geojson":{"type":"Polygon","coordinates":[`+ring(40.2, -110.8, 40.4, -110.6)+`]}},
			{"name":"Colorado Blvd","display_name":"Colorado Boulevard","category":"highway","type":"residential","lat":"40.1","lon":"-105.8","geojson":{"type":"LineString","coordinates":[[-105.8,40.1],[-105.79,40.1]]}}]`)
	}))
	defer srv.Close()
	n := newNominatim("dev")
	n.base = srv.URL
	ps, err := n.search(context.Background(), "Colorado", "en", &[4]float64{40.1, -105.9, 40.2, -105.7})
	// The state (an area) and a road on the routes are kept; the far-away town isn't.
	if err != nil || len(ps) != 2 || ps[0].Name != "Colorado" || ps[0].geom == nil || ps[1].road == nil {
		t.Fatalf("%v %+v", err, ps)
	}
	if len(reqs) != 2 || !strings.Contains(reqs[0], "bounded=1") || strings.Contains(reqs[1], "bounded") {
		t.Fatalf("requests %v", reqs)
	}
}
