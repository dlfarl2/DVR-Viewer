package dvr

// HTTP routes for the DVR's tracking reports and log (see reports.go): routes without
// video, and the DVR health panel.

import (
	"bytes"
	"context"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// reports returns the current card's tracking reports, starting to read them the first
// time; nil if no card is open.
func (s *Server) reports() *cardReports {
	s.mu.Lock()
	if s.card == nil {
		s.mu.Unlock()
		return nil
	}
	if s.rep == nil || s.rep.card != s.card {
		s.rep = newCardReports(s.card, &s.act, s.idxDir)
	}
	x := s.rep
	s.mu.Unlock()
	x.start()
	return x
}

// stopReports stops reading the current card's reports (before it's closed or replaced).
func (s *Server) stopReports() {
	s.mu.Lock()
	x := s.rep
	s.rep = nil
	s.mu.Unlock()
	if x != nil {
		x.stop()
	}
}

// routeRecsFor gives place search the route drives of a card, once its reports are read.
func (s *Server) routeRecsFor(c *Card) []*idxRec {
	s.mu.Lock()
	x := s.rep
	s.mu.Unlock()
	if x == nil || x.card != c || !x.status().Done {
		return nil
	}
	return x.routeRecs()
}

// CameraFacts describes one camera's video, from the newest recording that has some.
type CameraFacts struct {
	Camera int    `json:"camera"`
	Width  int    `json:"width,omitempty"`
	Height int    `json:"height,omitempty"`
	Codec  string `json:"codec"` // "H.264" or "H.265"
}

var factsCache sync.Map // *Card -> videoFacts

type videoFacts struct {
	Fps     int           `json:"fps"`
	Cameras []CameraFacts `json:"cameras"`
	Sound   []int         `json:"sound"` // cameras whose sound is recorded (0-based)
}

// VideoFacts reads the start of the newest recording with video for each camera's size
// and codec, and the frame rate.
func (c *Card) VideoFacts() videoFacts {
	if v, ok := factsCache.Load(c); ok {
		return v.(videoFacts)
	}
	f := videoFacts{Cameras: []CameraFacts{}, Sound: []int{}}
	for k := len(c.Recordings) - 1; k >= 0 && k >= len(c.Recordings)-20; k-- {
		r := c.Recordings[k]
		c.measure(r)
		if r.nPackets == 0 {
			continue
		}
		seen := map[int]bool{}
		// Each camera's packets come round within the first few dozen; one with no signal
		// sends none, so don't read on for it (each packet is 64 KB).
		for i := 0; i < r.nPackets && i < 40 && len(seen) < len(r.Cameras); i++ {
			p, ok := c.readPacket(r, i)
			if !ok || seen[p.camera] {
				continue
			}
			if p.fps > 0 {
				f.Fps = p.fps
			}
			if j := findSPS(p.video); j >= 0 {
				sps := p.video[j+bytes.IndexByte(p.video[j:], 0x67):]
				cf := CameraFacts{Camera: p.camera, Codec: "H.264"}
				cf.Width, cf.Height, _ = spsSize(sps)
				f.Cameras, seen[p.camera] = append(f.Cameras, cf), true
			} else if bytes.Contains(p.video, []byte{0, 0, 1, 0x40, 0x01}) { // H.265 VPS
				f.Cameras, seen[p.camera] = append(f.Cameras, CameraFacts{Camera: p.camera, Codec: "H.265"}), true
			}
		}
		f.Sound = append(f.Sound, c.soundCams(r)...)
		break
	}
	factsCache.Store(c, f)
	return f
}

func (s *Server) reportRoutes() {
	mux := s.mux

	// Drives the reports show that no recording covers (once read).
	mux.HandleFunc("/api/routedrives", func(w http.ResponseWriter, r *http.Request) {
		x := s.reports()
		if x == nil {
			errJSON(w, 409, "no card open")
			return
		}
		st := x.status()
		drives := []RouteDrive{}
		if st.Done {
			if d := x.routeDrives(); d != nil {
				drives = d
			}
		}
		writeJSON(w, 200, map[string]any{"status": st, "drives": drives})
	})

	mux.HandleFunc("/api/routepoints", func(w http.ResponseWriter, r *http.Request) {
		x := s.reports()
		if x == nil {
			errJSON(w, 409, "no card open")
			return
		}
		q := r.URL.Query()
		writeJSON(w, 200, map[string]any{"points": x.routePoints(q.Get("start"), q.Get("end"))})
	})

	mux.HandleFunc("/api/drivetrack", func(w http.ResponseWriter, r *http.Request) {
		var ids []int
		for _, f := range strings.Split(r.URL.Query().Get("ids"), ",") {
			if n, err := strconv.Atoi(f); err == nil && len(ids) < 200 {
				ids = append(ids, n)
			}
		}
		// The drive being watched is indexed first; cached=1 gives only what's indexed (no
		// card reads), so the map can draw that at once and ask for the rest later.
		if c, x := s.current(), s.index(); c != nil && x != nil {
			var rs []*Recording
			for _, id := range ids {
				if rr, ok := c.byID[id]; ok {
					rs = append(rs, rr)
				}
			}
			x.prefer(rs)
		}
		writeJSON(w, 200, map[string]any{"tracks": s.driveTracks(r.Context(), ids, r.URL.Query().Get("cached") == "1")})
	})

	// The area a drive covers, [south, west, north, east] or null: read in a moment, so the
	// map can show the whole drive before its tracks have been read (see drivebox.go).
	mux.HandleFunc("/api/drivebox", func(w http.ResponseWriter, r *http.Request) {
		var ids []int
		for _, f := range strings.Split(r.URL.Query().Get("ids"), ",") {
			if n, err := strconv.Atoi(f); err == nil && len(ids) < 200 {
				ids = append(ids, n)
			}
		}
		writeJSON(w, 200, map[string]any{"box": s.driveBox(r.Context(), ids)})
	})

	// Satellites in use, from the tracking reports around a recording (the count shown
	// with the speed): [seconds after the recording's start, satellites]. The reports are
	// logged every few seconds while moving and every 30 s when still; done is false while
	// they're still being read.
	mux.HandleFunc("/api/sats", func(w http.ResponseWriter, r *http.Request) {
		c, x := s.current(), s.reports()
		if c == nil || x == nil {
			errJSON(w, 409, "no card open")
			return
		}
		id, _ := strconv.Atoi(r.URL.Query().Get("id"))
		rec, ok := c.byID[id]
		if !ok {
			errJSON(w, 404, "no such recording")
			return
		}
		st := x.status()
		out := [][2]int64{}
		if st.Done {
			c.measure(rec)
			start := rec.Start.Unix()
			end := start + 3600
			if !rec.endTime.IsZero() {
				end = rec.endTime.Unix()
			}
			pts := x.points()
			for i := sort.Search(len(pts), func(i int) bool { return pts[i].T >= start-60 }); i < len(pts) && pts[i].T <= end+60; i++ {
				if n := len(out); n > 0 && out[n-1][0] == pts[i].T-start {
					continue // the recorder stores each report several times
				}
				out = append(out, [2]int64{pts[i].T - start, int64(pts[i].Sats)})
			}
		}
		writeJSON(w, 200, map[string]any{"done": st.Done, "sats": out})
	})

	mux.HandleFunc("/api/health", func(w http.ResponseWriter, r *http.Request) {
		c := s.current()
		x := s.reports()
		if c == nil || x == nil {
			errJSON(w, 409, "no card open")
			return
		}
		st := x.status()
		out := map[string]any{"status": st, "log": c.DVRLog(), "video": c.VideoFacts()}
		if st.Done {
			out["reports"] = x.stats()
		}
		writeJSON(w, 200, out)
	})
}

func isRouteKey(k string) bool { return strings.HasPrefix(k, "route:") }

// driveTracks gives the positions of several recordings (a drive), for the map: from the
// location index where it has them (no card reads), else from the card.
// indexedTrack is recording id's track from the place index (about a position a second,
// the same as reading the card), or nil when the index doesn't have it yet.
func (s *Server) indexedTrack(c *Card, id int) []TrackPoint {
	r, ok := c.byID[id]
	if !ok {
		return nil
	}
	x := s.index()
	if x == nil {
		return nil
	}
	x.mu.RLock()
	ir := x.recs[recKey(r)]
	x.mu.RUnlock()
	if ir == nil || ir.n() == 0 {
		return nil
	}
	pts := make([]TrackPoint, 0, ir.n())
	for k := 0; k < ir.n(); k++ {
		t, lat, lon, kmh := ir.at(k)
		pts = append(pts, TrackPoint{Time: time.Unix(t, 0).UTC().Format("2006-01-02 15:04:05"), Offset: float64(t - r.Start.Unix()),
			Lat: lat, Lon: lon, Speed: kmh, Heading: ir.hdg(k), G: ir.g(k)})
	}
	return pts
}

func (s *Server) driveTracks(ctx context.Context, ids []int, cachedOnly bool) [][][3]float64 {
	c := s.current()
	out := make([][][3]float64, len(ids))
	if c == nil {
		return out
	}
	x := s.index()
	for i, id := range ids {
		r, ok := c.byID[id]
		out[i] = [][3]float64{}
		if !ok {
			continue
		}
		if x != nil {
			x.mu.RLock()
			ir := x.recs[recKey(r)]
			x.mu.RUnlock()
			if ir != nil {
				for k := 0; k < ir.n(); k++ {
					t, lat, lon, _ := ir.at(k)
					out[i] = append(out[i], [3]float64{lat, lon, float64(t - r.Start.Unix())})
				}
				continue
			}
		}
		if ctx.Err() != nil || cachedOnly {
			continue
		}
		s.act.touch()
		pts, _ := c.TrackCtx(ctx, id, s.act.touch)
		if x != nil && len(pts) > 0 {
			x.addTrack(r, pts)
		}
		pts = s.dropNoFix(c, r, pts)
		for _, p := range pts {
			out[i] = append(out[i], [3]float64{p.Lat, p.Lon, p.Offset})
		}
	}
	return out
}
