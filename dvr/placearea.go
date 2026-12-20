package dvr

// Places that are areas (a town, county, ZIP code, state, neighbourhood): OpenStreetMap
// gives their boundary, and a visit is a stretch of driving inside it, however far from
// the centre. Boundaries stay here in the server (a state's can be large); the page refers
// to one by its id.

import (
	"encoding/json"
	"fmt"
	"sync"
)

// area is a boundary: polygons, each an outer ring followed by any holes, as [lat, lon].
type area struct {
	polys [][][][2]float64
	box   [4]float64 // south, west, north, east
}

func (a *area) contains(lat, lon float64) bool {
	if lat < a.box[0] || lat > a.box[2] || lon < a.box[1] || lon > a.box[3] {
		return false
	}
	for _, poly := range a.polys {
		in := false
		for _, ring := range poly { // even-odd over the outer ring and its holes
			for i, j := 0, len(ring)-1; i < len(ring); j, i = i, i+1 {
				yi, xi, yj, xj := ring[i][0], ring[i][1], ring[j][0], ring[j][1]
				if (yi > lat) != (yj > lat) && lon < (xj-xi)*(lat-yi)/(yj-yi)+xi {
					in = !in
				}
			}
		}
		if in {
			return true
		}
	}
	return false
}

// parseArea reads a GeoJSON Polygon or MultiPolygon; nil for anything else (a point or a
// road is searched by distance instead).
func parseArea(raw json.RawMessage) *area {
	if len(raw) == 0 {
		return nil
	}
	var g struct {
		Type        string          `json:"type"`
		Coordinates json.RawMessage `json:"coordinates"`
	}
	if json.Unmarshal(raw, &g) != nil {
		return nil
	}
	var polys [][][][2]float64 // GeoJSON order: [lon, lat]
	switch g.Type {
	case "Polygon":
		var p [][][2]float64
		if json.Unmarshal(g.Coordinates, &p) != nil {
			return nil
		}
		polys = [][][][2]float64{p}
	case "MultiPolygon":
		if json.Unmarshal(g.Coordinates, &polys) != nil {
			return nil
		}
	default:
		return nil
	}
	a := &area{box: [4]float64{90, 180, -90, -180}}
	for _, p := range polys {
		var poly [][][2]float64
		for _, ring := range p {
			if len(ring) < 3 {
				continue
			}
			r := make([][2]float64, len(ring))
			for i, c := range ring {
				r[i] = [2]float64{c[1], c[0]}
				a.box[0], a.box[1] = min(a.box[0], c[1]), min(a.box[1], c[0])
				a.box[2], a.box[3] = max(a.box[2], c[1]), max(a.box[3], c[0])
			}
			poly = append(poly, r)
		}
		if len(poly) > 0 {
			a.polys = append(a.polys, poly)
		}
	}
	if len(a.polys) == 0 {
		return nil
	}
	return a
}

// areaStore keeps the boundaries and roads (*area, *road) of recent place look-ups for
// searches to use.
type areaStore struct {
	mu   sync.Mutex
	next int
	byID map[string]any
}

func (s *areaStore) add(a any) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.byID == nil || len(s.byID) > 500 {
		s.byID = map[string]any{}
	}
	s.next++
	id := fmt.Sprintf("a%d", s.next)
	s.byID[id] = a
	return id
}

func (s *areaStore) get(id string) any {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.byID[id]
}

// areaVisits finds the stretches of r inside a.
func areaVisits(r *idxRec, pi int, a *area) []visit {
	var out []visit
	var cur *visit
	for i := 0; i < r.n(); i++ {
		t, lat, lon, kmh := r.at(i)
		in := a.contains(lat, lon)
		if cur != nil && (!in || t-cur.end > maxGap) {
			out = append(out, *cur)
			cur = nil
		}
		if !in {
			continue
		}
		if cur == nil {
			// The map marks where it entered.
			cur = &visit{Place: pi, start: t, end: t, MinKmh: kmh, MaxKmh: kmh, key: r.Key, Lat: lat, Lon: lon}
		}
		cur.extend(t, lat, lon, kmh)
	}
	if cur != nil {
		out = append(out, *cur)
	}
	return out
}
