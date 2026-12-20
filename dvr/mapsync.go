package dvr

// The map in its own window: a page in the user's web browser (web/map.html) that shows
// the playing recording's route and follows playback, kept in step through this server.
//
// The viewer (the app's window, or the browser tab of the browser version) sends a
// "scene" whenever what's shown changes (the route, the rest of the drive, the map layer,
// labels in the viewer's language) and the position a few times a second while a map
// window is connected. Map windows receive both as server-sent events; a click on their
// route comes back to the viewer the same way.
//
// The map window gets its own key, through a one-time link: it opens the map page and its
// event stream and nothing else (not the card, files, exports or settings), so a browser
// left open on it can't do more than show the map.

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"sync"
	"time"
)

const (
	mapCookie      = "dvrmap"
	mapTicketLife  = 2 * time.Minute
	mapSceneLimit  = 8 << 20
	mapPingEvery   = 20 * time.Second
	mapClientQueue = 64
)

// mapWindowPaths are what the map window's key opens.
var mapWindowPaths = map[string]bool{
	"/map.html": true, "/mapwin.js": true, "/mapwin.css": true,
	"/leaflet.js": true, "/leaflet.css": true, "/api/mapsync/events": true, "/api/mapsync/cmd": true,
}

type mapSync struct {
	mu      sync.Mutex
	key     string               // the map windows' key (made once per run)
	tickets map[string]time.Time // one-time links not yet used, and when they expire
	scene   []byte               // the last scene, sent to each new map window
	pos     []byte               // the last position
	viewers map[chan []byte]bool // connected map windows
	mains   map[chan []byte]bool // viewers listening for clicks and the window count
}

func newMapSync() *mapSync {
	return &mapSync{key: randHex(24), tickets: map[string]time.Time{}, viewers: map[chan []byte]bool{}, mains: map[chan []byte]bool{}}
}

func randHex(n int) string {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return hex.EncodeToString(b)
}

// ticket makes a one-time link key.
func (m *mapSync) ticket() string {
	m.mu.Lock()
	defer m.mu.Unlock()
	now := time.Now()
	for t, exp := range m.tickets {
		if now.After(exp) {
			delete(m.tickets, t)
		}
	}
	t := randHex(16)
	m.tickets[t] = now.Add(mapTicketLife)
	return t
}

// useTicket: t is a link key not used before (it can't be used again).
func (m *mapSync) useTicket(t string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	exp, ok := m.tickets[t]
	delete(m.tickets, t)
	return ok && time.Now().Before(exp)
}

func (m *mapSync) keyOK(k string) bool {
	return subtle.ConstantTimeCompare([]byte(k), []byte(m.key)) == 1
}

// event formats a server-sent event.
func event(name string, data []byte) []byte {
	return fmt.Appendf(nil, "event: %s\ndata: %s\n\n", name, data)
}

// send queues ev for each client, dropping it for one that has fallen behind (a window
// the browser has put to sleep catches up with the next position).
func send(to map[chan []byte]bool, ev []byte) {
	for c := range to {
		select {
		case c <- ev:
		default:
		}
	}
}

func (m *mapSync) countEvent() []byte {
	return event("windows", fmt.Appendf(nil, `{"n":%d}`, len(m.viewers)))
}

// stream serves a server-sent event stream until the client leaves; first are sent first.
func stream(w http.ResponseWriter, r *http.Request, add func(chan []byte) [][]byte, remove func(chan []byte)) {
	fl, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "streaming not supported", 500)
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-store")
	c := make(chan []byte, mapClientQueue)
	first := add(c)
	defer remove(c)
	for _, ev := range first {
		w.Write(ev)
	}
	fl.Flush()
	ping := time.NewTicker(mapPingEvery)
	defer ping.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case ev := <-c:
			if _, err := w.Write(ev); err != nil {
				return
			}
			fl.Flush()
		case <-ping.C:
			if _, err := io.WriteString(w, ": ping\n\n"); err != nil {
				return
			}
			fl.Flush()
		}
	}
}

func (s *Server) mapSyncRoutes() {
	m := s.msync
	mux := s.mux

	// The viewer asks for a map window: a one-time link to it, opened in the browser by
	// the desktop app (the browser version opens it itself).
	mux.HandleFunc("/api/mapsync/open", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			errJSON(w, 405, "POST only")
			return
		}
		n := s.opts.Native
		if n != nil && n.OpenURL != nil {
			// The desktop app opens one: it can't bring a browser window to the front,
			// so another click would only pile up windows.
			m.mu.Lock()
			open := len(m.viewers) > 0
			m.mu.Unlock()
			if open {
				writeJSON(w, 200, map[string]any{"already": true})
				return
			}
		}
		u := fmt.Sprintf("http://%s/map?t=%s", r.Host, m.ticket())
		opened := false
		if n != nil && n.OpenURL != nil {
			if err := n.OpenURL(u); err != nil {
				errJSON(w, 500, err.Error())
				return
			}
			opened = true
		}
		writeJSON(w, 200, map[string]any{"url": u, "opened": opened})
	})

	// What the map windows show, and where the vehicle is.
	mux.HandleFunc("/api/mapsync/scene", func(w http.ResponseWriter, r *http.Request) {
		b, err := io.ReadAll(http.MaxBytesReader(w, r.Body, mapSceneLimit))
		if err != nil || r.Method != http.MethodPost || !json.Valid(b) {
			errJSON(w, 400, "bad scene")
			return
		}
		m.mu.Lock()
		m.scene, m.pos = b, nil
		send(m.viewers, event("scene", b))
		m.mu.Unlock()
		writeJSON(w, 200, map[string]any{})
	})
	mux.HandleFunc("/api/mapsync/pos", func(w http.ResponseWriter, r *http.Request) {
		b, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 4096))
		if err != nil || r.Method != http.MethodPost || !json.Valid(b) {
			errJSON(w, 400, "bad position")
			return
		}
		m.mu.Lock()
		m.pos = b
		send(m.viewers, event("pos", b))
		m.mu.Unlock()
		w.WriteHeader(http.StatusNoContent)
	})

	// The map windows' stream: the scene and position now, then each change.
	mux.HandleFunc("/api/mapsync/events", func(w http.ResponseWriter, r *http.Request) {
		stream(w, r, func(c chan []byte) [][]byte {
			m.mu.Lock()
			defer m.mu.Unlock()
			m.viewers[c] = true
			send(m.mains, m.countEvent())
			var first [][]byte
			if m.scene != nil {
				first = append(first, event("scene", m.scene))
			}
			if m.pos != nil {
				first = append(first, event("pos", m.pos))
			}
			return first
		}, func(c chan []byte) {
			m.mu.Lock()
			delete(m.viewers, c)
			send(m.mains, m.countEvent())
			m.mu.Unlock()
		})
	})

	// A click in a map window, for the viewer.
	mux.HandleFunc("/api/mapsync/cmd", func(w http.ResponseWriter, r *http.Request) {
		var cmd struct {
			Rec int     `json:"rec"`
			At  float64 `json:"at"`
		}
		if r.Method != http.MethodPost || json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024)).Decode(&cmd) != nil {
			errJSON(w, 400, "bad command")
			return
		}
		b, _ := json.Marshal(cmd)
		m.mu.Lock()
		send(m.mains, event("seek", b))
		m.mu.Unlock()
		w.WriteHeader(http.StatusNoContent)
	})

	// The viewer's stream: how many map windows are open, and their clicks.
	mux.HandleFunc("/api/mapsync/main", func(w http.ResponseWriter, r *http.Request) {
		stream(w, r, func(c chan []byte) [][]byte {
			m.mu.Lock()
			defer m.mu.Unlock()
			m.mains[c] = true
			return [][]byte{m.countEvent()}
		}, func(c chan []byte) {
			m.mu.Lock()
			delete(m.mains, c)
			m.mu.Unlock()
		})
	})
}
