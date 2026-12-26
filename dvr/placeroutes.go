package dvr

// HTTP routes of place search (see placeindex.go, placesearch.go, geocode.go).

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
)

// index returns the current card's location index, creating it (and loading what was
// saved) the first time; nil if no card is open.
func (s *Server) index() *placeIndex {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.card == nil {
		return nil
	}
	if s.idx == nil || s.idx.card != s.card {
		s.idx = newPlaceIndex(s.card, s.idxDir, &s.act)
		c := s.card
		s.idx.extra = func() []*idxRec { return s.routeRecsFor(c) }
		s.idx.fixLog = s.fixLog
	}
	return s.idx
}

// stopIndex stops indexing the current card (before it's closed or replaced).
func (s *Server) stopIndex() {
	s.mu.Lock()
	x := s.idx
	s.idx = nil
	s.mu.Unlock()
	if x != nil {
		x.stop()
	}
}

func (s *Server) placeRoutes() {
	mux := s.mux

	// GET: progress; POST: start (or resume) indexing; DELETE: remove all saved indexes.
	mux.HandleFunc("/api/index", func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "DELETE" {
			s.stopIndex()
			s.stopReports() // its saved reports go too; read again when next wanted
			if err := clearIndexDir(s.idxDir); err != nil {
				errJSON(w, 500, err.Error())
				return
			}
			writeJSON(w, 200, map[string]any{"saved": indexDirSize(s.idxDir)})
			return
		}
		x := s.index()
		if x == nil {
			writeJSON(w, 200, map[string]any{"saved": indexDirSize(s.idxDir)})
			return
		}
		if r.Method == "POST" {
			x.start()
		}
		writeJSON(w, 200, map[string]any{"index": x.status(), "saved": indexDirSize(s.idxDir)})
	})

	mux.HandleFunc("/api/search", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" {
			errJSON(w, 405, "POST only")
			return
		}
		x := s.index()
		if x == nil {
			errJSON(w, 409, "no card open")
			return
		}
		var q searchRequest
		if err := json.NewDecoder(io.LimitReader(r.Body, 64<<10)).Decode(&q); err != nil || len(q.Places) > 50 {
			errJSON(w, 400, "bad search")
			return
		}
		x.start()
		// Roads: fetch the rest of the road (once) before searching it.
		for _, p := range q.Places {
			if rd, ok := s.areas.get(p.Area).(*road); ok && p.Area != "" {
				rd.whole(r.Context(), s.overpass, boxOf(x.snapshot()))
			}
		}
		writeJSON(w, 200, x.search(q, s.areas.get))
	})

	mux.HandleFunc("/api/routes", func(w http.ResponseWriter, r *http.Request) {
		x := s.index()
		if x == nil {
			errJSON(w, 409, "no card open")
			return
		}
		q := r.URL.Query()
		writeJSON(w, 200, map[string]any{"routes": x.routes(q.Get("from"), q.Get("to"), 20000), "index": x.status()})
	})

	mux.HandleFunc("/api/places", func(w http.ResponseWriter, r *http.Request) {
		x := s.index()
		if x == nil {
			errJSON(w, 409, "no card open")
			return
		}
		q := r.URL.Query()
		text := strings.TrimSpace(q.Get("q"))
		if text == "" || len(text) > 200 {
			errJSON(w, 400, "bad place")
			return
		}
		lang := q.Get("lang")
		if len(lang) > 16 {
			lang = ""
		}
		places, err := s.geo.search(r.Context(), text, lang, boxOf(x.snapshot()))
		if err != nil {
			code := 502
			if errors.Is(err, errGeocoder) {
				code = 503
			}
			errJSON(w, code, err.Error())
			return
		}
		out := make([]place, len(places))
		for i, p := range places {
			out[i] = p
			if p.geom != nil {
				out[i].Area, out[i].Shape = s.areas.add(p.geom), "area"
			} else if p.road != nil {
				out[i].Area, out[i].Shape = s.areas.add(p.road), "road"
			}
		}
		writeJSON(w, 200, map[string]any{"places": out})
	})
}
