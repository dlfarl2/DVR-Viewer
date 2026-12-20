package dvr

// Roads in place search. A road looked up by name comes back from OpenStreetMap's search
// as one section of it, so the whole road (every section with that name, or that route
// number, near where the vehicle drove) is fetched from OpenStreetMap's map data service
// (Overpass) when it's first searched; if that service doesn't answer, the one section is
// used. A visit is a stretch of driving within the "Within" distance of the road, checked
// between positions too, so crossing it counts.

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"time"
)

// road is a set of lines ([lat, lon]) with the name and route number they were found by.
type road struct {
	name, ref string
	lines     [][][2]float64
	box       [4]float64

	once sync.Once // fetching the whole road
	grid *roadGrid // built for the radius of the last search
	gr   float64
	mu   sync.Mutex
}

func newRoad(lines [][][2]float64, name, ref string) *road {
	r := &road{name: name, ref: ref}
	r.setLines(lines)
	if len(r.lines) == 0 {
		return nil
	}
	return r
}

func (r *road) setLines(lines [][][2]float64) {
	r.lines, r.box = nil, [4]float64{90, 180, -90, -180}
	for _, l := range lines {
		if len(l) < 2 {
			continue
		}
		r.lines = append(r.lines, l)
		for _, p := range l {
			r.box[0], r.box[1] = min(r.box[0], p[0]), min(r.box[1], p[1])
			r.box[2], r.box[3] = max(r.box[2], p[0]), max(r.box[3], p[1])
		}
	}
	r.grid = nil
}

// parseLines reads a GeoJSON LineString or MultiLineString ([lon, lat]).
func parseLines(raw json.RawMessage) [][][2]float64 {
	var g struct {
		Type        string          `json:"type"`
		Coordinates json.RawMessage `json:"coordinates"`
	}
	if len(raw) == 0 || json.Unmarshal(raw, &g) != nil {
		return nil
	}
	var lines [][][2]float64
	switch g.Type {
	case "LineString":
		var l [][2]float64
		if json.Unmarshal(g.Coordinates, &l) != nil {
			return nil
		}
		lines = [][][2]float64{l}
	case "MultiLineString":
		if json.Unmarshal(g.Coordinates, &lines) != nil {
			return nil
		}
	default:
		return nil
	}
	for _, l := range lines {
		for i, c := range l {
			l[i] = [2]float64{c[1], c[0]}
		}
	}
	return lines
}

// ---------- matching: segments in metres, in a grid for speed ----------

type xy struct{ x, y float64 }

type roadGrid struct {
	lat0, lon0, kx, ky, cell float64
	segs                     [][2]xy
	cells                    map[[2]int][]int
}

func (r *road) gridFor(radius float64) *roadGrid {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.grid != nil && r.gr == radius {
		return r.grid
	}
	g := &roadGrid{lat0: (r.box[0] + r.box[2]) / 2, lon0: (r.box[1] + r.box[3]) / 2, cells: map[[2]int][]int{}}
	g.ky = math.Pi / 180 * earthRadiusM
	g.kx = g.ky * math.Cos(g.lat0*math.Pi/180)
	g.cell = math.Max(200, 2*radius)
	for _, l := range r.lines {
		for i := 0; i+1 < len(l); i++ {
			a, b := g.at(l[i][0], l[i][1]), g.at(l[i+1][0], l[i+1][1])
			n := len(g.segs)
			g.segs = append(g.segs, [2]xy{a, b})
			x0, x1 := g.c(min(a.x, b.x)-radius), g.c(max(a.x, b.x)+radius)
			y0, y1 := g.c(min(a.y, b.y)-radius), g.c(max(a.y, b.y)+radius)
			for cx := x0; cx <= x1; cx++ {
				for cy := y0; cy <= y1; cy++ {
					g.cells[[2]int{cx, cy}] = append(g.cells[[2]int{cx, cy}], n)
				}
			}
		}
	}
	r.grid, r.gr = g, radius
	return g
}

func (g *roadGrid) at(lat, lon float64) xy { return xy{(lon - g.lon0) * g.kx, (lat - g.lat0) * g.ky} }
func (g *roadGrid) c(v float64) int        { return int(math.Floor(v / g.cell)) }

// near reports whether the driving from a to b (b == a for a single position) comes
// within radius of the road.
func (g *roadGrid) near(a, b xy, radius float64) bool {
	seen := map[int]bool{}
	for cx := g.c(min(a.x, b.x)); cx <= g.c(max(a.x, b.x)); cx++ {
		for cy := g.c(min(a.y, b.y)); cy <= g.c(max(a.y, b.y)); cy++ {
			for _, i := range g.cells[[2]int{cx, cy}] {
				if seen[i] {
					continue
				}
				seen[i] = true
				if segSegDist(a, b, g.segs[i][0], g.segs[i][1]) <= radius {
					return true
				}
			}
		}
	}
	return false
}

func ptSegDist(p, a, b xy) float64 {
	dx, dy := b.x-a.x, b.y-a.y
	u := 0.0
	if l := dx*dx + dy*dy; l > 0 {
		u = math.Max(0, math.Min(1, ((p.x-a.x)*dx+(p.y-a.y)*dy)/l))
	}
	return math.Hypot(p.x-a.x-u*dx, p.y-a.y-u*dy)
}

func segSegDist(a, b, c, d xy) float64 {
	cross := func(o, p, q xy) float64 { return (p.x-o.x)*(q.y-o.y) - (p.y-o.y)*(q.x-o.x) }
	if d1, d2, d3, d4 := cross(c, d, a), cross(c, d, b), cross(a, b, c), cross(a, b, d); (d1 > 0) != (d2 > 0) && (d3 > 0) != (d4 > 0) && d1 != 0 && d2 != 0 && d3 != 0 && d4 != 0 {
		return 0 // they cross
	}
	return math.Min(math.Min(ptSegDist(a, c, d), ptSegDist(b, c, d)), math.Min(ptSegDist(c, a, b), ptSegDist(d, a, b)))
}

// roadVisits finds the stretches of rec near rd.
func roadVisits(rec *idxRec, pi int, rd *road, radius float64) []visit {
	// Quick check: is any of this recording near the road at all?
	pad := radius/111000 + 0.001
	g := rd.gridFor(radius)
	var out []visit
	var cur *visit
	n := rec.n()
	for i := 0; i < n; i++ {
		t, lat, lon, kmh := rec.at(i)
		near := false
		if lat >= rd.box[0]-pad && lat <= rd.box[2]+pad && lon >= rd.box[1]-pad*2 && lon <= rd.box[3]+pad*2 {
			a := g.at(lat, lon)
			near = g.near(a, a, radius)
			if !near && i+1 < n {
				if t2, lat2, lon2, _ := rec.at(i + 1); t2-t <= maxGap {
					near = g.near(a, g.at(lat2, lon2), radius)
				}
			}
		} else if i+1 < n {
			// A long step can cross the road from outside its box.
			if t2, lat2, lon2, _ := rec.at(i + 1); t2-t <= maxGap && math.Abs(lat2-lat)+math.Abs(lon2-lon) > pad {
				near = g.near(g.at(lat, lon), g.at(lat2, lon2), radius)
			}
		}
		if cur != nil && (!near || t-cur.end > maxGap) {
			out = append(out, *cur)
			cur = nil
		}
		if !near {
			continue
		}
		if cur == nil {
			cur = &visit{Place: pi, start: t, end: t, MinKmh: kmh, MaxKmh: kmh, key: rec.Key, Lat: lat, Lon: lon}
		}
		cur.extend(t, lat, lon, kmh)
	}
	if cur != nil {
		out = append(out, *cur)
	}
	return out
}

// ---------- the whole road, from Overpass ----------

type overpass struct {
	base   string
	agent  string
	client *http.Client
	mu     sync.Mutex
	last   time.Time
}

func newOverpass(agent string) *overpass {
	return &overpass{base: "https://overpass-api.de/api/interpreter", agent: agent, client: &http.Client{Timeout: 40 * time.Second}}
}

func ovEsc(s string) string { return strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(s) }

// fetch returns every section of the road named name (or numbered ref) within box.
func (o *overpass) fetch(ctx context.Context, name, ref string, box [4]float64) ([][][2]float64, error) {
	bb := fmt.Sprintf("(%.5f,%.5f,%.5f,%.5f)", box[0], box[1], box[2], box[3])
	q := "[out:json][timeout:30];("
	if name != "" {
		q += `way["highway"]["name"="` + ovEsc(name) + `"]` + bb + ";"
	}
	if ref != "" {
		// Route numbers can be listed together ("I 81;US 11E").
		q += `way["highway"]["ref"~"(^|;) *` + ovEsc(regexp.QuoteMeta(ref)) + ` *($|;)"]` + bb + ";"
	}
	q += ");out geom;"

	o.mu.Lock()
	wait := time.Until(o.last.Add(time.Second))
	o.last = time.Now().Add(max(wait, 0))
	o.mu.Unlock()
	if wait > 0 {
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(wait):
		}
	}
	req, err := http.NewRequestWithContext(ctx, "POST", o.base, strings.NewReader(url.Values{"data": {q}}.Encode()))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("User-Agent", o.agent)
	resp, err := o.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return nil, fmt.Errorf("road data: %s", resp.Status)
	}
	var data struct {
		Elements []struct {
			Geometry []struct{ Lat, Lon float64 } `json:"geometry"`
		} `json:"elements"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 32<<20)).Decode(&data); err != nil {
		return nil, err
	}
	var lines [][][2]float64
	for _, e := range data.Elements {
		l := make([][2]float64, len(e.Geometry))
		for i, g := range e.Geometry {
			l[i] = [2]float64{g.Lat, g.Lon}
		}
		lines = append(lines, l)
	}
	return lines, nil
}

// whole replaces the one section from the search with the whole road near the routes
// (once; on failure the section is kept). Streets are looked for within about 5 km of the
// section (a "Main Street" in the next town is another street); numbered routes anywhere
// near where the vehicle drove.
func (r *road) whole(ctx context.Context, o *overpass, routes *[4]float64) {
	r.once.Do(func() {
		if o == nil || (r.name == "" && r.ref == "") {
			return
		}
		const m = 0.05
		box := [4]float64{r.box[0] - m, r.box[1] - m, r.box[2] + m, r.box[3] + m}
		name := r.name
		if r.ref != "" {
			if routes != nil {
				box = [4]float64{routes[0] - m, routes[1] - m, routes[2] + m, routes[3] + m}
			}
			name = "" // by number: the same road keeps its number across towns, not its name
		}
		ctx, cancel := context.WithTimeout(ctx, 45*time.Second)
		defer cancel()
		lines, err := o.fetch(ctx, name, r.ref, box)
		if err != nil || len(lines) == 0 {
			return
		}
		r.mu.Lock()
		r.setLines(append(lines, r.lines...))
		r.mu.Unlock()
	})
}
