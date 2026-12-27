package dvr

// The local web server: JSON API, video streams, export jobs and the embedded viewer.
// Used by the desktop program (main.go) and the Android app (mobile package).

import (
	"embed"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

//go:embed web
var webFS embed.FS

// Version of DVR Viewer (semantic version, e.g. "0.1.0" or "0.1.0-beta.1"), shared by the
// desktop program and the Android app. Builds set it with
// -ldflags "-X github.com/dlfarl2/dvr-viewer/dvr.Version=…" (see VERSION and the build
// scripts); a plain "go build" is a development build.
var Version = "dev"

// Options configure a Server.
type Options struct {
	Version  string
	Platform string // "desktop" or "android"; the viewer adapts its UI
	// Detect finds and opens a card. Nil means the desktop search of the computer's disks.
	Detect func() (DiskReader, string, error)
	// AllowPaths lets the viewer open image files/folders by path (desktop only).
	AllowPaths bool
	// TempDir holds export files until downloaded ("" = system default).
	TempDir string
	// DataDir keeps the saved location indexes of place search ("" = the user's config
	// folder, "DVR Viewer").
	DataDir string
	// UseFFmpeg enables .mp4 export when ffmpeg is found (desktop only).
	UseFFmpeg bool
	// Native dialogs etc. of the installable desktop app (nil in the browser version).
	Native *NativeHooks
	// Token, if set, is required from every request (see guard); used by the desktop app.
	Token string
	// UpdateFile is which file of an update this app installs ("mac", "windows", …), or ""
	// when Native.InstallUpdate updates without a download (Linux package manager).
	UpdateFile string
}

type Server struct {
	opts   Options
	mu     sync.Mutex
	card   *Card
	err    string
	jobs   *jobManager
	mux    *http.ServeMux
	msync  *mapSync // the map in its own window (mapsync.go)
	native nativeState
	update updateState

	act      cardActivity // tells the location index when the viewer is using the card
	idx      *placeIndex  // place search index of the current card (nil until first used)
	rep      *cardReports // the current card's tracking reports (nil until first used)
	idxDir   string
	geo      geocoder
	areas    areaStore // boundaries and roads from recent place look-ups
	overpass *overpass // whole roads
}

func NewServer(opts Options) *Server {
	s := &Server{opts: opts, jobs: newJobManager(opts.TempDir, opts.UseFFmpeg), mux: http.NewServeMux(), msync: newMapSync()}
	s.jobs.act, s.jobs.fixLog = &s.act, s.fixLog
	nom := newNominatim(opts.Version)
	// Tests can point place look-ups at a stand-in service, in development builds only.
	s.overpass = newOverpass(nom.agent)
	if u := os.Getenv("DVRVIEWER_TEST_PLACES_URL"); u != "" && (Version == "dev" || strings.Contains(Version, "-dev")) {
		nom.base = u
		s.overpass.base = u + "/interpreter"
	}
	s.geo = nom
	dir := opts.DataDir
	if dir == "" {
		if d, err := os.UserConfigDir(); err == nil {
			dir = filepath.Join(d, "DVR Viewer")
		}
	}
	if dir != "" {
		s.idxDir = filepath.Join(dir, "index")
	}
	s.routes()
	s.placeRoutes()
	s.reportRoutes()
	s.mapSyncRoutes()
	return s
}

func (s *Server) Handler() http.Handler { return s.guard(s.mux) }

// FFmpegPath returns the ffmpeg in use for .mp4 export, or "".
func (s *Server) FFmpegPath() string { return s.jobs.ffmpeg }

func (s *Server) current() *Card {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.card
}

// SetError sets the message shown when no card is open.
func (s *Server) SetError(msg string) {
	s.mu.Lock()
	s.err = msg
	s.mu.Unlock()
}

func (s *Server) errorText() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.err
}

// OpenPath opens a device, image file or partial image folder.
func (s *Server) OpenPath(path string) error {
	c, err := OpenCard(path)
	if err != nil && isPermission(err) && s.opts.Native != nil && s.opts.Native.OpenDevice != nil {
		r, err2 := s.opts.Native.OpenDevice(path)
		if err2 != nil {
			return err2
		}
		return s.OpenReader(r, path)
	}
	if err != nil {
		if isPermission(err) {
			err = fmt.Errorf("permission denied opening %s. %s", path, AdminHint())
		}
		return err
	}
	s.setCard(c)
	return nil
}

func isPermission(err error) bool { return errors.Is(err, fs.ErrPermission) || os.IsPermission(err) }

// OpenReader opens a card from an already opened source (e.g. the Android USB reader).
func (s *Server) OpenReader(r DiskReader, name string) error {
	c, err := NewCard(r, name)
	if err != nil {
		return err
	}
	s.setCard(c)
	return nil
}

func (s *Server) setCard(c *Card) {
	s.stopIndex()
	s.stopReports()
	s.mu.Lock()
	old := s.card
	s.card = c
	s.err = ""
	s.mu.Unlock()
	if old != nil {
		old.Close()
	}
	log.Printf("Opened %s: %d recordings", c.Path, len(c.Recordings))
}

// CloseCard forgets the current card (e.g. when the reader is unplugged).
func (s *Server) CloseCard(msg string) {
	s.stopIndex()
	s.stopReports()
	s.mu.Lock()
	old := s.card
	s.card = nil
	s.err = msg
	s.mu.Unlock()
	if old != nil {
		old.Close()
	}
}

// Detect searches for a card and opens it.
func (s *Server) Detect() error {
	if s.opts.Detect != nil {
		r, name, err := s.opts.Detect()
		if err != nil {
			return err
		}
		return s.OpenReader(r, name)
	}
	d := DetectCards()
	if len(d.Found) == 0 {
		msg := "No DVR SD card found."
		if d.PermissionHint {
			msg += " " + AdminHint()
		}
		return errors.New(msg)
	}
	return s.OpenPath(d.Found[0])
}

// Shutdown removes temporary export files.
func (s *Server) Shutdown() {
	s.jobs.removeAll()
	s.stopIndex()
	s.stopReports()
	s.mu.Lock()
	c := s.card
	s.card = nil
	s.mu.Unlock()
	if c != nil {
		c.Close()
	}
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	json.NewEncoder(w).Encode(v)
}

func errJSON(w http.ResponseWriter, code int, msg string) {
	writeJSON(w, code, map[string]string{"error": msg})
}

func (s *Server) routes() {
	mux := s.mux
	web, _ := fs.Sub(webFS, "web")
	mux.Handle("/", http.FileServer(http.FS(web)))

	mux.HandleFunc("/api/status", func(w http.ResponseWriter, r *http.Request) {
		c := s.current()
		resp := map[string]any{"version": s.opts.Version, "error": s.errorText(), "ffmpeg": s.jobs.ffmpeg != "",
			"platform": s.opts.Platform, "allowPaths": s.opts.AllowPaths, "native": s.opts.Native != nil, "testVersion": IsTestVersion(s.opts.Version), "releasesPage": ReleasesPage,
			"nativeFullscreen": s.opts.Native != nil && s.opts.Native.WindowFullscreen != nil}
		if c != nil {
			resp["source"] = c.Path
			resp["count"] = len(c.Recordings)
		}
		writeJSON(w, 200, resp)
	})

	mux.HandleFunc("/api/detect", func(w http.ResponseWriter, r *http.Request) {
		if err := s.Detect(); err != nil {
			errJSON(w, 404, err.Error())
			return
		}
		writeJSON(w, 200, map[string]any{"source": s.current().Path})
	})

	mux.HandleFunc("/api/open", func(w http.ResponseWriter, r *http.Request) {
		if !s.opts.AllowPaths {
			errJSON(w, 403, "opening files by path isn't available here")
			return
		}
		if r.Method != http.MethodPost {
			errJSON(w, 405, "POST only")
			return
		}
		var req struct{ Path string }
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.Path == "" {
			errJSON(w, 400, "missing path")
			return
		}
		if err := s.OpenPath(req.Path); err != nil {
			errJSON(w, 400, err.Error())
			return
		}
		writeJSON(w, 200, map[string]any{"source": req.Path})
	})

	mux.HandleFunc("/api/recordings", func(w http.ResponseWriter, r *http.Request) {
		c := s.current()
		if c == nil {
			errJSON(w, 409, "no card open")
			return
		}
		writeJSON(w, 200, c.Recordings)
	})

	mux.HandleFunc("/api/recording", func(w http.ResponseWriter, r *http.Request) {
		c := s.current()
		if c == nil {
			errJSON(w, 409, "no card open")
			return
		}
		id, _ := strconv.Atoi(r.URL.Query().Get("id"))
		s.act.touch()
		info, err := c.Info(id)
		if err != nil {
			errJSON(w, 404, err.Error())
			return
		}
		writeJSON(w, 200, info)
	})

	// The next (dir=1) or previous (dir=-1) recording after id that still has video,
	// skipping ones the DVR has recorded over; -1 if there's none. Each empty recording
	// costs one small read, so this is quick even across hundreds of them.
	mux.HandleFunc("/api/nextvideo", func(w http.ResponseWriter, r *http.Request) {
		c := s.current()
		if c == nil {
			errJSON(w, 409, "no card open")
			return
		}
		q := r.URL.Query()
		id, _ := strconv.Atoi(q.Get("id"))
		dir := 1
		if q.Get("dir") == "-1" {
			dir = -1
		}
		pos := -1
		for i, x := range c.Recordings {
			if x.ID == id {
				pos = i
				break
			}
		}
		found := -1
		if pos >= 0 {
			for i := pos + dir; i >= 0 && i < len(c.Recordings) && r.Context().Err() == nil; i += dir {
				if info, err := c.Info(c.Recordings[i].ID); err == nil && info.Available {
					found = c.Recordings[i].ID
					break
				}
			}
		}
		writeJSON(w, 200, map[string]int{"id": found})
	})

	mux.HandleFunc("/api/track", func(w http.ResponseWriter, r *http.Request) {
		c := s.current()
		if c == nil {
			errJSON(w, 409, "no card open")
			return
		}
		id, _ := strconv.Atoi(r.URL.Query().Get("id"))
		s.act.touch()
		pts := s.indexedTrack(c, id) // the saved index has it: no card reads
		if pts == nil {
			var err error
			if pts, err = c.TrackCtx(r.Context(), id, s.act.touch); err != nil {
				errJSON(w, 404, err.Error())
				return
			}
			if x := s.index(); x != nil {
				x.addTrack(c.byID[id], pts) // the indexer needn't read it again
			}
		}
		// Pending: whether it had a GPS fix isn't known until the location log has been read;
		// the viewer asks again then.
		pending := s.fixLog() == nil && onePlace(trackFixes(c.byID[id], pts))
		if pending {
			pts = nil
		}
		pts = s.dropNoFix(c, c.byID[id], pts) // positions the DVR wrote without a GPS fix (nofix.go)
		q := r.URL.Query()
		writeJSON(w, 200, map[string]any{"points": pts, "pending": pending, "events": TrackEvents(pts, q.Get("brake"), q.Get("turn"))})
	})

	mux.HandleFunc("/api/stream", func(w http.ResponseWriter, r *http.Request) {
		c := s.current()
		if c == nil {
			errJSON(w, 409, "no card open")
			return
		}
		q := r.URL.Query()
		id, _ := strconv.Atoi(q.Get("id"))
		var cams []int
		for _, f := range strings.Split(q.Get("cameras")+","+q.Get("camera"), ",") {
			if n, err := strconv.Atoi(strings.TrimSpace(f)); err == nil {
				cams = append(cams, n)
			}
		}
		offset, _ := strconv.ParseFloat(q.Get("t"), 64)
		speed, _ := strconv.ParseFloat(q.Get("speed"), 64)
		speed = math.Min(math.Max(speed, 1), 8)
		s.act.begin()
		defer s.act.end()
		flusher, _ := w.(http.Flusher)
		ctx := r.Context()
		err := c.Stream(id, cams, offset, speed,
			func(t time.Time, fps int) error {
				w.Header().Set("X-Fps", strconv.Itoa(fps))
				// Framed stream: 1 byte kind ('S' camera start, 'V' video, 'A' A-law
				// audio), 1 byte camera, 4 byte LE length, data.
				w.Header().Set("Content-Type", "application/octet-stream")
				w.Header().Set("Cache-Control", "no-store")
				w.Header().Set("X-Start-Time", t.Format("2006-01-02 15:04:05"))
				w.WriteHeader(200)
				return nil
			},
			func(kind byte, cam int, b []byte) error {
				if ctx.Err() != nil {
					return ctx.Err()
				}
				var hdr [6]byte
				hdr[0] = kind
				hdr[1] = byte(cam)
				binary.LittleEndian.PutUint32(hdr[2:], uint32(len(b)))
				if _, err := w.Write(hdr[:]); err != nil {
					return err
				}
				if _, err := w.Write(b); err != nil {
					return err
				}
				if flusher != nil && kind == 'V' {
					flusher.Flush()
				}
				return nil
			})
		if err != nil && ctx.Err() == nil && w.Header().Get("X-Start-Time") == "" {
			errJSON(w, 404, err.Error())
		}
	})

	s.jobs.register(mux, s)
	s.nativeRoutes()
	s.updateRoutes()
}
