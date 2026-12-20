package dvr

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

func indexed(t *testing.T) (*Card, *placeIndex) {
	c, err := OpenCard(testImage(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	var act cardActivity
	x := newPlaceIndex(c, "", &act)
	x.start()
	waitIndexed(t, x)
	return c, x
}

// Driving along a road, and crossing one, both count.
func TestRoadSearch(t *testing.T) {
	c, x := indexed(t)
	pts, _ := c.Track(1433)
	if len(pts) < 100 {
		t.Skip("test card lacks recording 1433")
	}
	// A "road" along the second half of the route, about 20 m to one side of it.
	var line [][2]float64
	for _, p := range pts[len(pts)/2:] {
		line = append(line, [2]float64{p.Lat + 0.00018, p.Lon})
	}
	rd := newRoad([][][2]float64{line}, "Test Road", "")
	shapes := func(string) any { return rd }
	res := x.search(searchRequest{Places: []searchPlace{{Area: "r"}}, Radius: 91}, shapes)
	var along *visit
	for i, v := range res.Visits {
		if v.Rec == 1433 {
			along = &res.Visits[i]
		}
	}
	first, last := pts[len(pts)/2], pts[len(pts)-1]
	if along == nil || along.At > first.Offset+10 || along.At < first.Offset-10 || along.Duration < int(last.Offset-first.Offset)-10 {
		t.Fatalf("along the road: %+v (expected from %.0f for %.0f s)", along, first.Offset, last.Offset-first.Offset)
	}
	// A short side road crossing the route between two index positions, searched with a
	// tiny distance: only the crossing check can find it.
	a, b := pts[len(pts)/2], pts[len(pts)/2+2]
	mid := [2]float64{(a.Lat + b.Lat) / 2, (a.Lon + b.Lon) / 2}
	dLat, dLon := (b.Lon-a.Lon)*0.5, -(b.Lat-a.Lat)*0.5 // perpendicular
	cross := newRoad([][][2]float64{{{mid[0] - dLat, mid[1] - dLon}, {mid[0] + dLat, mid[1] + dLon}}}, "Side St", "")
	res = x.search(searchRequest{Places: []searchPlace{{Area: "c"}}, Radius: 2}, func(string) any { return cross })
	found := false
	for _, v := range res.Visits {
		found = found || v.Rec == 1433
	}
	if !found {
		t.Fatalf("crossing not found: %+v", res.Visits)
	}
	// Far away: nothing.
	far := newRoad([][][2]float64{{{40, -100}, {40.01, -100}}}, "Elsewhere", "")
	if r := x.search(searchRequest{Places: []searchPlace{{Area: "f"}}, Radius: 91}, func(string) any { return far }); len(r.Visits) != 0 {
		t.Fatalf("far road found %d visits", len(r.Visits))
	}
}

func TestSegSegDist(t *testing.T) {
	if d := segSegDist(xy{0, 0}, xy{10, 0}, xy{5, -5}, xy{5, 5}); d != 0 {
		t.Errorf("crossing %v", d)
	}
	if d := segSegDist(xy{0, 0}, xy{10, 0}, xy{5, 3}, xy{5, 8}); d != 3 {
		t.Errorf("gap %v", d)
	}
	if d := segSegDist(xy{0, 0}, xy{10, 0}, xy{13, 4}, xy{20, 4}); d != 5 {
		t.Errorf("ends %v", d)
	}
}

// The search returns one section of a road; the rest comes from Overpass: by route number
// near the routes, or by name near the section.
func TestWholeRoad(t *testing.T) {
	var got []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		v, _ := url.ParseQuery(string(b))
		got = append(got, v.Get("data"))
		if !strings.HasPrefix(r.Header.Get("User-Agent"), "DVR-Viewer/") {
			t.Errorf("User-Agent %q", r.Header.Get("User-Agent"))
		}
		io.WriteString(w, `{"elements":[{"type":"way","geometry":[{"lat":40.1,"lon":-105.9},{"lat":40.2,"lon":-105.8}]},{"type":"way","geometry":[{"lat":40.2,"lon":-105.8},{"lat":40.3,"lon":-105.7}]}]}`)
	}))
	defer srv.Close()
	o := newOverpass("DVR-Viewer/dev")
	o.base = srv.URL
	routes := &[4]float64{40, -106, 40.4, -105.5}

	i70 := newRoad([][][2]float64{{{40.15, -105.85}, {40.16, -105.84}}}, "Interstate 70", "I 70")
	i70.whole(context.Background(), o, routes)
	if len(i70.lines) != 3 || !strings.Contains(got[0], `["ref"~"(^|;) *I 70 *($|;)"]`) || strings.Contains(got[0], `"name"`) ||
		!strings.Contains(got[0], "(39.95000,-106.05000,40.45000,-105.45000)") {
		t.Fatalf("by number: %d lines, query %s", len(i70.lines), got[0])
	}
	i70.whole(context.Background(), o, routes) // once only
	main := newRoad([][][2]float64{{{40.15, -105.85}, {40.16, -105.84}}}, `Main "Street"`, "")
	main.whole(context.Background(), o, routes)
	if len(got) != 2 || !strings.Contains(got[1], `["name"="Main \"Street\""]`) || !strings.Contains(got[1], "(40.10000,-105.90000,40.21000,-105.79000)") {
		t.Fatalf("by name: %v", got)
	}
	// The service failing keeps the section.
	srv.Close()
	side := newRoad([][][2]float64{{{40.15, -105.85}, {40.16, -105.84}}}, "Side St", "")
	side.whole(context.Background(), o, routes)
	if len(side.lines) != 1 {
		t.Fatal("lost the section")
	}
}

func TestNominatimRoad(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("namedetails") != "1" {
			t.Error("no namedetails")
		}
		io.WriteString(w, `[{"name":"Interstate 70","display_name":"Interstate 70","category":"highway","type":"motorway","lat":"40.1","lon":"-105.8",
			"namedetails":{"name":"Interstate 70","ref":"I 70"},"geojson":{"type":"LineString","coordinates":[[-105.8,40.1],[-105.79,40.11]]}}]`)
	}))
	defer srv.Close()
	n := newNominatim("dev")
	n.base = srv.URL
	ps, err := n.search(context.Background(), "I-70", "en", nil)
	if err != nil || len(ps) != 1 || ps[0].road == nil || ps[0].road.ref != "I 70" || ps[0].road.lines[0][0] != [2]float64{40.1, -105.8} {
		t.Fatalf("%v %+v", err, ps)
	}
}
