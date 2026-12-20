package dvr

// Hooks for the installable desktop app, which shows the viewer in its own window and
// offers native dialogs (Save As, Open, the password prompt for the SD card) instead of
// the browser's downloads and a typed path.

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

// NativeHooks are supplied by the desktop app. Any of them may be nil.
type NativeHooks struct {
	// OpenDevice opens a disk this program has no rights to read, typically after asking
	// for the user's password. It is used when opening a disk path is denied.
	OpenDevice func(path string) (DiskReader, error)
	// ChooseOpen shows an Open dialog for a card image file (folder=false) or a partial
	// card image folder (folder=true). "" means cancelled.
	ChooseOpen func(folder bool) (string, error)
	// ChooseSave shows a Save As dialog for one exported file. "" means cancelled.
	ChooseSave func(defaultName string) (string, error)
	// ChooseFolder shows a folder picker for saving several exported files.
	ChooseFolder func(title string) (string, error)
	// OpenURL opens a web page in the user's browser.
	OpenURL func(url string) error
	// WindowFullscreen makes the app window full screen when the player goes full screen.
	WindowFullscreen func(on bool)
	// InstallUpdate installs a downloaded, verified update (file; "" when Options.UpdateFile
	// is "") and normally quits the app so the new version starts.
	InstallUpdate func(file string) error
	// Reveal shows a saved file in Finder / Explorer / the file manager.
	Reveal func(path string) error
	// SetLanguage tells the app which language the page shows (a code such as "en" or
	// "zh-Hant"), for its menus and dialogs.
	SetLanguage func(code string)
}

type nativeState struct {
	mu    sync.Mutex
	saved map[string]bool // files saved through the app, which may be revealed
}

// guard rejects requests that don't come from the viewer's own page: every request must be
// addressed to 127.0.0.1 or localhost (no DNS rebinding: a web site whose name points here
// would send its own name), carry the secret cookie the page receives once through its
// start address, and not come from another web site (Sec-Fetch-Site), so other programs on
// the computer or phone and web pages in a browser can't use the viewer's API.
func (s *Server) guard(next http.Handler) http.Handler {
	if s.opts.Token == "" {
		return next // tests only: every real server has a token
	}
	const cookie = "dvrviewer"
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		host, _, err := net.SplitHostPort(r.Host)
		if err != nil || (host != "127.0.0.1" && host != "localhost") {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		if k := r.URL.Query().Get("k"); k != "" && r.URL.Path == "/" {
			if subtle.ConstantTimeCompare([]byte(k), []byte(s.opts.Token)) == 1 {
				http.SetCookie(w, &http.Cookie{Name: cookie, Value: s.opts.Token, Path: "/", HttpOnly: true, SameSite: http.SameSiteLaxMode})
				http.Redirect(w, r, "/", http.StatusFound)
				return
			}
		}
		// The map in its own window (mapsync.go): its one-time link gives the browser the
		// map windows' key, which opens only the map page and its event stream.
		if r.URL.Path == "/map" {
			if t := r.URL.Query().Get("t"); t != "" && s.msync.useTicket(t) {
				http.SetCookie(w, &http.Cookie{Name: mapCookie, Value: s.msync.key, Path: "/", HttpOnly: true, SameSite: http.SameSiteStrictMode})
				http.Redirect(w, r, "/map.html", http.StatusFound)
				return
			}
		}
		// Another web site may at most open the start page (as the desktop app's window
		// does, coming from its own address); it can't call the API with the cookie.
		if r.Header.Get("Sec-Fetch-Site") == "cross-site" && !(r.URL.Path == "/" && r.Header.Get("Sec-Fetch-Mode") == "navigate") {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		c, err := r.Cookie(cookie)
		full := err == nil && subtle.ConstantTimeCompare([]byte(c.Value), []byte(s.opts.Token)) == 1
		if !full && mapWindowPaths[r.URL.Path] {
			if mc, err := r.Cookie(mapCookie); err == nil && s.msync.keyOK(mc.Value) {
				full = true
			}
		}
		if !full {
			w.Header().Set("Content-Type", "text/plain; charset=utf-8")
			w.WriteHeader(http.StatusForbidden)
			fmt.Fprintln(w, "DVR Viewer: open the viewer from the link DVR Viewer showed when it started (it includes a key).")
			return
		}
		// The page runs only its own scripts; maps and videos load as before.
		w.Header().Set("Content-Security-Policy", "default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline'; "+
			"img-src 'self' data: blob: https: http:; media-src 'self' blob:; connect-src 'self'; font-src 'self'; "+
			"object-src 'none'; base-uri 'none'; form-action 'self'; frame-ancestors 'none'")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		next.ServeHTTP(w, r)
	})
}

// ListenLocal listens on 127.0.0.1 at port if it's free, otherwise on any free port. The
// apps use a fixed port because the page keeps its settings (language, layouts, clock
// correction…) per address, port included: a new port each start would forget them.
func ListenLocal(port int) (net.Listener, error) {
	if ln, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", port)); err == nil {
		return ln, nil
	}
	return net.Listen("tcp", "127.0.0.1:0") // e.g. a second copy is running
}

// NewToken makes the secret a server's page must present (see guard).
func NewToken() string {
	b := make([]byte, 24)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return hex.EncodeToString(b)
}

func readJSON(r *http.Request, v any) error {
	if r.Method != http.MethodPost {
		return errors.New("POST only")
	}
	return json.NewDecoder(io.LimitReader(r.Body, 1<<16)).Decode(v)
}

func (s *Server) nativeRoutes() {
	n := s.opts.Native
	if n == nil {
		return
	}
	mux := s.mux

	mux.HandleFunc("/api/native/choose", func(w http.ResponseWriter, r *http.Request) {
		var req struct{ Folder bool }
		if err := readJSON(r, &req); err != nil || n.ChooseOpen == nil {
			errJSON(w, 400, "not available")
			return
		}
		p, err := n.ChooseOpen(req.Folder)
		if err != nil {
			errJSON(w, 500, err.Error())
			return
		}
		if p == "" {
			writeJSON(w, 200, map[string]any{"cancelled": true})
			return
		}
		if err := s.OpenPath(p); err != nil {
			errJSON(w, 400, err.Error())
			return
		}
		writeJSON(w, 200, map[string]any{"source": p})
	})

	// Save an export job's files: a Save As dialog for one file, a folder picker for several.
	mux.HandleFunc("/api/native/save", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			ID    int
			Index *int // one file of the job; nil = all of them
		}
		if err := readJSON(r, &req); err != nil {
			errJSON(w, 400, err.Error())
			return
		}
		j := s.jobs.get(req.ID)
		if j == nil {
			errJSON(w, 404, "this export is no longer available; export it again")
			return
		}
		j.mu.Lock()
		files := append([]exportFile{}, j.Files...)
		done := j.State == "done"
		j.mu.Unlock()
		if !done || len(files) == 0 {
			errJSON(w, 409, "the export isn't finished")
			return
		}
		if req.Index != nil {
			if *req.Index < 0 || *req.Index >= len(files) {
				errJSON(w, 404, "no such file")
				return
			}
			files = files[*req.Index : *req.Index+1]
		}
		var targets []string
		if len(files) == 1 {
			if n.ChooseSave == nil {
				errJSON(w, 400, "not available")
				return
			}
			p, err := n.ChooseSave(files[0].Name)
			if err != nil {
				errJSON(w, 500, err.Error())
				return
			}
			if p == "" {
				writeJSON(w, 200, map[string]any{"cancelled": true})
				return
			}
			if filepath.Ext(p) == "" {
				p += filepath.Ext(files[0].Name)
			}
			targets = []string{p}
		} else {
			if n.ChooseFolder == nil {
				errJSON(w, 400, "not available")
				return
			}
			dir, err := n.ChooseFolder(fmt.Sprintf("Choose where to save the %d exported videos", len(files)))
			if err != nil {
				errJSON(w, 500, err.Error())
				return
			}
			if dir == "" {
				writeJSON(w, 200, map[string]any{"cancelled": true})
				return
			}
			for _, f := range files {
				targets = append(targets, uniquePath(filepath.Join(dir, f.Name)))
			}
		}
		for i, f := range files {
			if err := copyFile(f.path, targets[i]); err != nil {
				errJSON(w, 500, fmt.Sprintf("couldn't save %s: %v", filepath.Base(targets[i]), err))
				return
			}
		}
		s.native.mu.Lock()
		if s.native.saved == nil {
			s.native.saved = map[string]bool{}
		}
		for _, t := range targets {
			s.native.saved[t] = true
		}
		s.native.mu.Unlock()
		writeJSON(w, 200, map[string]any{"saved": targets, "canReveal": n.Reveal != nil})
	})

	// Save a small text file the page made (the DVR log as CSV): a Save As dialog.
	mux.HandleFunc("/api/native/savetext", func(w http.ResponseWriter, r *http.Request) {
		var req struct{ Name, Text string }
		if r.Method != http.MethodPost || json.NewDecoder(io.LimitReader(r.Body, 8<<20)).Decode(&req) != nil {
			errJSON(w, 400, "bad request")
			return
		}
		if n.ChooseSave == nil {
			errJSON(w, 400, "not available")
			return
		}
		name := filepath.Base(req.Name)
		if filepath.Ext(name) != ".csv" {
			name += ".csv"
		}
		p, err := n.ChooseSave(name)
		if err != nil {
			errJSON(w, 500, err.Error())
			return
		}
		if p == "" {
			writeJSON(w, 200, map[string]any{"cancelled": true})
			return
		}
		if filepath.Ext(p) == "" {
			p += ".csv"
		}
		if err := os.WriteFile(p, []byte(req.Text), 0o644); err != nil {
			errJSON(w, 500, fmt.Sprintf("couldn't save %s: %v", filepath.Base(p), err))
			return
		}
		writeJSON(w, 200, map[string]any{"saved": []string{p}, "canReveal": n.Reveal != nil})
	})

	mux.HandleFunc("/api/native/reveal", func(w http.ResponseWriter, r *http.Request) {
		var req struct{ Path string }
		if err := readJSON(r, &req); err != nil || n.Reveal == nil {
			errJSON(w, 400, "not available")
			return
		}
		s.native.mu.Lock()
		ok := s.native.saved[req.Path]
		s.native.mu.Unlock()
		if !ok {
			errJSON(w, 403, "unknown file")
			return
		}
		if err := n.Reveal(req.Path); err != nil {
			errJSON(w, 500, err.Error())
			return
		}
		writeJSON(w, 200, map[string]any{})
	})

	mux.HandleFunc("/api/native/fullscreen", func(w http.ResponseWriter, r *http.Request) {
		var req struct{ On bool }
		if err := readJSON(r, &req); err != nil || n.WindowFullscreen == nil {
			errJSON(w, 400, "not available")
			return
		}
		n.WindowFullscreen(req.On)
		writeJSON(w, 200, map[string]any{})
	})

	mux.HandleFunc("/api/native/lang", func(w http.ResponseWriter, r *http.Request) {
		var req struct{ Lang string }
		if err := readJSON(r, &req); err != nil || n.SetLanguage == nil || len(req.Lang) > 16 {
			errJSON(w, 400, "not available")
			return
		}
		n.SetLanguage(req.Lang) // ignores codes it doesn't know
		writeJSON(w, 200, map[string]any{})
	})

	mux.HandleFunc("/api/native/openurl", func(w http.ResponseWriter, r *http.Request) {
		var req struct{ URL string }
		if err := readJSON(r, &req); err != nil || n.OpenURL == nil {
			errJSON(w, 400, "not available")
			return
		}
		u, err := url.Parse(req.URL)
		if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" {
			errJSON(w, 400, "only web links can be opened")
			return
		}
		if err := n.OpenURL(u.String()); err != nil {
			errJSON(w, 500, err.Error())
			return
		}
		writeJSON(w, 200, map[string]any{})
	})
}

// uniquePath adds " 2", " 3"… before the extension if the file already exists.
func uniquePath(p string) string {
	if _, err := os.Stat(p); err != nil {
		return p
	}
	ext := filepath.Ext(p)
	base := strings.TrimSuffix(p, ext)
	for i := 2; ; i++ {
		c := fmt.Sprintf("%s %d%s", base, i, ext)
		if _, err := os.Stat(c); err != nil {
			return c
		}
	}
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	tmp := dst + ".partial"
	out, err := os.Create(tmp)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		os.Remove(tmp)
		return err
	}
	if err := out.Close(); err != nil {
		os.Remove(tmp)
		return err
	}
	os.Remove(dst) // Save As already asked about replacing it
	return os.Rename(tmp, dst)
}
