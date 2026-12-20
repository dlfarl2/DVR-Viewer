package dvr

// Place search over the location index: "visits" are the stretches of driving within a
// distance of a place (checked along the route between positions, so a fast pass isn't
// missed), or above a speed when no place is given, narrowed by date, time of day and
// whether the vehicle stopped. A visit that runs from one recording into the next counts
// once.

import (
	"math"
	"sort"
	"strings"
	"time"
)

type searchPlace struct {
	Lat  float64 `json:"lat"`
	Lon  float64 `json:"lon"`
	Area string  `json:"area,omitempty"` // a boundary from a place look-up: inside it, not near
}

type searchRequest struct {
	Places    []searchPlace `json:"places"`
	Radius    float64       `json:"radius"`    // metres
	From      string        `json:"from"`      // "2006-01-02", "" = no limit
	To        string        `json:"to"`        // inclusive
	TimeOfDay string        `json:"timeOfDay"` // "", "morning", "afternoon", "evening", "night"
	Stopped   bool          `json:"stopped"`   // only visits where it stopped
	SpeedOver float64       `json:"speedOver"` // km/h, 0 = any
	Events    []string      `json:"events"`    // driving events instead of visits: "brake", "turn"
	Brake     string        `json:"brake"`     // sensitivity: "high", "" (normal), "low"
	Turn      string        `json:"turn"`
}

type visit struct {
	Rec      int          `json:"rec"`    // recording to play
	Offset   float64      `json:"offset"` // seconds into it to start (10 s before arrival)
	At       float64      `json:"at"`     // seconds into it of the arrival
	Start    string       `json:"start"`  // recorder clock
	End      string       `json:"end"`
	Duration int          `json:"duration"` // seconds
	MinKmh   int          `json:"minKmh"`
	MaxKmh   int          `json:"maxKmh"`
	Stopped  bool         `json:"stopped"`
	Place    int          `json:"place"` // index in the request's places, -1 for speed only
	Lat      float64      `json:"lat"`   // closest position to the place (or fastest)
	Lon      float64      `json:"lon"`
	Path     [][2]float64 `json:"-"`               // the visit's positions (not sent: the player's map shows the route)
	Route    string       `json:"route,omitempty"` // a drive with no video (its start): Rec is -1
	Event    string       `json:"event,omitempty"` // a driving event: "brake" or "turn" (MaxKmh → MinKmh)
	G        float64      `json:"g,omitempty"`     // its force, g

	start, end int64
	key        string
}

type searchResult struct {
	Visits []visit     `json:"visits"`
	More   bool        `json:"more"`   // more visits than shown
	Counts []int       `json:"counts"` // visits per place
	Index  indexStatus `json:"index"`
	Box    *[4]float64 `json:"box,omitempty"` // south, west, north, east of all indexed positions
}

const (
	maxVisits    = 2000 // the page filters by date and time of day (in its corrected clock) and shows the newest
	maxGap       = 15   // seconds between positions still treated as continuous driving
	mergeGap     = 20   // seconds between visits (in adjacent recordings) merged into one
	stoppedKmh   = 3    // at or below this counts as stopped
	leadIn       = 10   // seconds of video before the arrival
	earthRadiusM = 6371000.0
)

// metres between two positions (equirectangular; fine at these distances).
func distM(lat1, lon1, lat2, lon2 float64) float64 {
	x := (lon2 - lon1) * math.Pi / 180 * math.Cos((lat1+lat2)/2*math.Pi/180)
	y := (lat2 - lat1) * math.Pi / 180
	return math.Hypot(x, y) * earthRadiusM
}

// segDistM is the closest distance from p to the segment a-b, and how far along it (0..1).
func segDistM(plat, plon, alat, alon, blat, blon float64) (float64, float64) {
	k := math.Cos(plat*math.Pi/180) * math.Pi / 180 * earthRadiusM
	m := math.Pi / 180 * earthRadiusM
	ax, ay := (alon-plon)*k, (alat-plat)*m
	bx, by := (blon-plon)*k, (blat-plat)*m
	dx, dy := bx-ax, by-ay
	u := 0.0
	if l := dx*dx + dy*dy; l > 0 {
		u = math.Max(0, math.Min(1, -(ax*dx+ay*dy)/l))
	}
	return math.Hypot(ax+u*dx, ay+u*dy), u
}

func inTimeOfDay(t time.Time, tod string) bool {
	h := t.Hour()
	switch tod {
	case "morning":
		return h >= 5 && h < 12
	case "afternoon":
		return h >= 12 && h < 17
	case "evening":
		return h >= 17 && h < 21
	case "night":
		return h >= 21 || h < 5
	}
	return true
}

func (x *placeIndex) search(q searchRequest, shapes func(string) any) searchResult {
	recs := x.snapshot()
	if x.extra != nil {
		recs = append(recs, x.extra()...)
	}
	res := searchResult{Visits: []visit{}, Counts: make([]int, len(q.Places)), Index: x.status()}
	if b := boxOf(recs); b != nil {
		res.Box = b
	}
	if q.Radius <= 0 {
		q.Radius = 100
	}
	q.Radius = math.Min(q.Radius, 5000)
	var all []visit
	if len(q.Places) == 0 {
		switch {
		case len(q.Events) > 0: // driving events anywhere (below)
		case q.SpeedOver > 0: // every time it went faster
			for _, r := range recs {
				all = append(all, speedVisits(r, q.SpeedOver)...)
			}
		case q.Stopped: // every stop of a minute or more while recording
			for _, r := range recs {
				all = append(all, stopVisits(r)...)
			}
		default:
			return res
		}
	} else {
		for pi, p := range q.Places {
			var shape any
			if p.Area != "" && shapes != nil {
				shape = shapes(p.Area)
			}
			for _, r := range recs {
				switch sh := shape.(type) {
				case *area:
					all = append(all, areaVisits(r, pi, sh)...)
				case *road:
					all = append(all, roadVisits(r, pi, sh, q.Radius)...)
				default: // a point, or a look-up too old to remember
					all = append(all, placeVisits(r, pi, p, q.Radius)...)
				}
			}
		}
	}
	all = mergeVisits(all)
	if len(q.Places) == 0 && q.SpeedOver <= 0 && q.Stopped {
		long := all[:0]
		for _, v := range all {
			if v.end-v.start >= 60 {
				long = append(long, v)
			}
		}
		all = long
	}
	if len(q.Events) > 0 { // driving events, near the places if any
		var near []visit
		if len(q.Places) > 0 {
			near = all
		}
		all = x.eventVisits(q, recs, near)
	}
	// Filters.
	var from, to time.Time
	if t, err := time.Parse("2006-01-02", q.From); err == nil {
		from = t
	}
	if t, err := time.Parse("2006-01-02", q.To); err == nil {
		to = t.Add(24 * time.Hour)
	}
	out := all[:0]
	for _, v := range all {
		st := time.Unix(v.start, 0).UTC()
		if (!from.IsZero() && st.Before(from)) || (!to.IsZero() && !st.Before(to)) ||
			!inTimeOfDay(st, q.TimeOfDay) || (v.Event == "" && q.Stopped && !v.Stopped) ||
			(v.Event == "" && len(q.Places) > 0 && q.SpeedOver > 0 && float64(v.MaxKmh) <= q.SpeedOver) {
			continue
		}
		out = append(out, v)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].start > out[j].start }) // newest first
	for _, v := range out {
		if v.Place >= 0 {
			res.Counts[v.Place]++
		}
	}
	if len(out) > maxVisits {
		out, res.More = out[:maxVisits], true
	}
	for i := range out {
		v := &out[i]
		var recStart int64
		if r := x.recording(v.key); r != nil {
			v.Rec, recStart = r.ID, r.Start.Unix()
		} else if isRouteKey(v.key) {
			v.Rec, v.Route = -1, strings.TrimPrefix(v.key, "route:")
			if t, err := time.Parse(timeLayout, v.Route); err == nil {
				recStart = t.Unix()
			}
		} else {
			continue
		}
		v.At = float64(v.start - recStart)
		lead := float64(leadIn)
		if v.Event == "brake" || v.Event == "turn" {
			lead = 5
		}
		v.Offset = math.Max(0, v.At-lead)
		v.Start = time.Unix(v.start, 0).UTC().Format(timeLayout)
		v.End = time.Unix(v.end, 0).UTC().Format(timeLayout)
		v.Duration = int(v.end - v.start)
		res.Visits = append(res.Visits, *v)
	}
	return res
}

// placeVisits finds the stretches of r within radius of p.
func placeVisits(r *idxRec, pi int, p searchPlace, radius float64) []visit {
	var out []visit
	var cur *visit
	best := math.Inf(1)
	n := r.n()
	for i := 0; i < n; i++ {
		t, lat, lon, kmh := r.at(i)
		d := distM(p.Lat, p.Lon, lat, lon)
		near := d <= radius
		if !near && i+1 < n {
			t2, lat2, lon2, _ := r.at(i + 1)
			if t2-t <= maxGap {
				if sd, _ := segDistM(p.Lat, p.Lon, lat, lon, lat2, lon2); sd <= radius {
					near = true
				}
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
			cur = &visit{Place: pi, start: t, end: t, MinKmh: kmh, MaxKmh: kmh, key: r.Key}
			best = math.Inf(1)
		}
		cur.extend(t, lat, lon, kmh)
		if d < best {
			best, cur.Lat, cur.Lon = d, lat, lon
		}
	}
	if cur != nil {
		out = append(out, *cur)
	}
	return out
}

// speedVisits finds the stretches of r above a speed.
func speedVisits(r *idxRec, over float64) []visit {
	var out []visit
	var cur *visit
	for i := 0; i < r.n(); i++ {
		t, lat, lon, kmh := r.at(i)
		fast := float64(kmh) > over
		if cur != nil && (!fast || t-cur.end > maxGap) {
			out = append(out, *cur)
			cur = nil
		}
		if !fast {
			continue
		}
		if cur == nil {
			cur = &visit{Place: -1, start: t, end: t, MinKmh: kmh, MaxKmh: kmh, key: r.Key}
		}
		if kmh >= cur.MaxKmh {
			cur.Lat, cur.Lon = lat, lon
		}
		cur.extend(t, lat, lon, kmh)
	}
	if cur != nil {
		out = append(out, *cur)
	}
	return out
}

// stopVisits finds the stretches of r where the vehicle stood still (at or below
// stoppedKmh) while the DVR was recording; search keeps those of a minute or more once
// joined across recordings.
func stopVisits(r *idxRec) []visit {
	var out []visit
	var cur *visit
	flush := func() {
		if cur != nil {
			out = append(out, *cur)
		}
		cur = nil
	}
	for i := 0; i < r.n(); i++ {
		t, lat, lon, kmh := r.at(i)
		still := kmh <= stoppedKmh
		if cur != nil && (!still || t-cur.end > maxGap) {
			flush()
		}
		if !still {
			continue
		}
		if cur == nil {
			cur = &visit{Place: -1, start: t, end: t, MinKmh: kmh, MaxKmh: kmh, key: r.Key, Lat: lat, Lon: lon}
		}
		cur.extend(t, lat, lon, kmh)
	}
	flush()
	return out
}

func (v *visit) extend(t int64, lat, lon float64, kmh int) {
	v.end = t
	v.MinKmh = min(v.MinKmh, kmh)
	v.MaxKmh = max(v.MaxKmh, kmh)
	v.Stopped = v.MinKmh <= stoppedKmh
	if len(v.Path) < 400 {
		v.Path = append(v.Path, [2]float64{lat, lon})
	}
}

// mergeVisits joins a visit with the next one for the same place when the recording
// changed in between (the DVR starts a new file every few minutes).
func mergeVisits(vs []visit) []visit {
	sort.Slice(vs, func(i, j int) bool {
		if vs[i].Place != vs[j].Place {
			return vs[i].Place < vs[j].Place
		}
		return vs[i].start < vs[j].start
	})
	var out []visit
	for _, v := range vs {
		if n := len(out); n > 0 {
			last := &out[n-1]
			if last.Place == v.Place && last.key != v.key && v.start-last.end <= mergeGap && v.start >= last.start {
				last.end = max(last.end, v.end)
				last.MinKmh = min(last.MinKmh, v.MinKmh)
				last.MaxKmh = max(last.MaxKmh, v.MaxKmh)
				last.Stopped = last.MinKmh <= stoppedKmh
				if room := 400 - len(last.Path); room > 0 {
					last.Path = append(last.Path, v.Path[:min(room, len(v.Path))]...)
				}
				continue
			}
		}
		out = append(out, v)
	}
	return out
}

func boxOf(recs []*idxRec) *[4]float64 {
	b := [4]float64{90, 180, -90, -180}
	any := false
	for _, r := range recs {
		for i := 0; i < r.n(); i++ {
			_, lat, lon, _ := r.at(i)
			b[0], b[1] = math.Min(b[0], lat), math.Min(b[1], lon)
			b[2], b[3] = math.Max(b[2], lat), math.Max(b[3], lon)
			any = true
		}
	}
	if !any {
		return nil
	}
	return &b
}

// routes returns the indexed routes (optionally for a date range), thinned to at most
// about maxPts positions in all, for drawing on the map.
func (x *placeIndex) routes(from, to string, maxPts int) [][][2]float64 {
	recs := x.snapshot()
	if x.extra != nil {
		recs = append(recs, x.extra()...)
	}
	var f, t time.Time
	if v, err := time.Parse("2006-01-02", from); err == nil {
		f = v
	}
	if v, err := time.Parse("2006-01-02", to); err == nil {
		t = v.Add(24 * time.Hour)
	}
	total := 0
	var keep []*idxRec
	for _, r := range recs {
		st := time.Unix(r.Start, 0).UTC()
		if (!f.IsZero() && st.Before(f)) || (!t.IsZero() && !st.Before(t)) {
			continue
		}
		keep = append(keep, r)
		total += r.n()
	}
	step := 1
	if maxPts > 0 && total > maxPts {
		step = (total + maxPts - 1) / maxPts
	}
	out := [][][2]float64{}
	for _, r := range keep {
		var line [][2]float64
		lastT := int64(0)
		for i := 0; i < r.n(); i += step {
			ts, lat, lon, _ := r.at(i)
			if len(line) > 0 && ts-lastT > maxGap*int64(step) {
				out = append(out, line)
				line = nil
			}
			line = append(line, [2]float64{lat, lon})
			lastT = ts
		}
		if len(line) > 1 {
			out = append(out, line)
		}
	}
	return out
}

// eventVisits finds hard braking and sharp turns in the indexed positions, and power cuts
// in the middle of drives. With near (visits to the searched places), only events during
// those visits count, and power cuts (which have no place) don't.
func (x *placeIndex) eventVisits(q searchRequest, recs []*idxRec, near []visit) []visit {
	want := map[string]bool{}
	for _, e := range q.Events {
		want[e] = true
	}
	brake, turn := q.Brake, q.Turn
	if !want["brake"] {
		brake = "off"
	}
	if !want["turn"] {
		turn = "off"
	}
	sens := sensFor(brake, turn)
	during := func(t int64) (int, bool) {
		if near == nil {
			return -1, true
		}
		for _, v := range near {
			if t >= v.start-maxGap && t <= v.end+maxGap {
				return v.Place, true
			}
		}
		return 0, false
	}
	out := []visit{}
	if sens.brakeG > 0 || sens.turn > 0 {
		for _, r := range recs {
			if isRouteKey(r.Key) {
				continue // the DVR's reports: too sparse and their headings too unsteady, and no video
			}
			for _, e := range detectEvents(r.evPoints(), sens) {
				pi, ok := during(e.T)
				if !ok {
					continue
				}
				out = append(out, visit{Place: pi, start: e.T, end: e.T, key: r.Key, Lat: e.Lat, Lon: e.Lon,
					MaxKmh: e.FromKmh, MinKmh: e.ToKmh, Event: e.Kind, G: e.G})
			}
		}
	}
	return out
}
