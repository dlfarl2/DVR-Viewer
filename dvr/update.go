package dvr

// Update checks. Each release publishes signed update information on the releases site:
//   <UpdateURL>/stable.json   newest release
//   <UpdateURL>/testing.json  newest release or test version (beta, rc)
// Each file is {"payload": base64(JSON), "signature": base64(Ed25519 signature of the
// payload)}. The payload names the version, its release page and, per kind of install, the
// file to download with its SHA-256. The app trusts only information signed with the
// release key whose public half is built in here, and only files matching their SHA-256.

import (
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

// UpdatePublicKey verifies update information (dev/make-release-keys.sh, update-signing.pub.txt).
var UpdatePublicKey = "rBQDIs4a5CcWKrhogJJVomyJCjd/+F31p9zt0S05CIA="

// UpdateURL is where the update information is published (a variable for tests).
var UpdateURL = "https://dlfarl2.github.io/DVR-Viewer/updates"

// For testing the update process against a local server with a test key: development
// builds only ("dev" or "x.y.z-dev.N"), so a published version always uses the real key.
func init() {
	if Version != "dev" && !strings.Contains(Version, "-dev") {
		return
	}
	if u := os.Getenv("DVRVIEWER_TEST_UPDATE_URL"); u != "" {
		UpdateURL = u
		UpdatePublicKey = os.Getenv("DVRVIEWER_TEST_UPDATE_KEY")
	}
}

// ReleasesPage lists all releases.
const ReleasesPage = "https://github.com/dlfarl2/DVR-Viewer/releases"

type updateFile struct {
	URL    string `json:"url"`
	SHA256 string `json:"sha256"`
	Size   int64  `json:"size"`
}

type updateInfo struct {
	Version string                `json:"version"`
	Date    string                `json:"date"`
	Notes   string                `json:"notes"`
	Page    string                `json:"page"`
	Files   map[string]updateFile `json:"files"`
}

// errNoRelease: the channel has nothing published yet (e.g. no release, only test versions).
var errNoRelease = errors.New("no version published yet")

var (
	updateClient   = &http.Client{Timeout: 60 * time.Second}
	downloadClient = &http.Client{Timeout: 30 * time.Minute}
)

// fetchUpdateInfo downloads and verifies the update information of a channel.
func fetchUpdateInfo(channel string) (*updateInfo, error) {
	if channel != "stable" && channel != "testing" {
		return nil, errors.New("unknown update channel")
	}
	req, _ := http.NewRequest("GET", UpdateURL+"/"+channel+".json", nil)
	req.Header.Set("User-Agent", "DVRViewer/"+Version)
	req.Header.Set("Cache-Control", "no-cache")
	resp, err := updateClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("couldn't check for updates: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode == 404 {
		return nil, errNoRelease
	}
	if resp.StatusCode != 200 {
		return nil, fmt.Errorf("couldn't check for updates: %s", resp.Status)
	}
	var env struct{ Payload, Signature string }
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&env); err != nil {
		return nil, fmt.Errorf("update information unreadable: %w", err)
	}
	return verifyUpdateInfo(env.Payload, env.Signature, UpdatePublicKey)
}

func verifyUpdateInfo(payload64, sig64, key64 string) (*updateInfo, error) {
	payload, err1 := base64.StdEncoding.DecodeString(payload64)
	sig, err2 := base64.StdEncoding.DecodeString(sig64)
	key, err3 := base64.StdEncoding.DecodeString(key64)
	if err1 != nil || err2 != nil || err3 != nil || len(key) != ed25519.PublicKeySize {
		return nil, errors.New("update information unreadable")
	}
	if !ed25519.Verify(ed25519.PublicKey(key), payload, sig) {
		return nil, errors.New("update information isn't signed by DVR Viewer's release key; ignoring it")
	}
	var info updateInfo
	if err := json.Unmarshal(payload, &info); err != nil {
		return nil, errors.New("update information unreadable")
	}
	if _, ok := parseVersion(info.Version); !ok {
		return nil, errors.New("update information has no valid version")
	}
	return &info, nil
}

// semver: major.minor.patch[-prerelease]; build metadata (+…) is ignored.
type semver struct {
	num [3]int
	pre []string
}

func parseVersion(v string) (semver, bool) {
	var s semver
	v = strings.TrimPrefix(strings.TrimSpace(v), "v")
	if i := strings.IndexByte(v, '+'); i >= 0 {
		v = v[:i]
	}
	core, pre, hasPre := strings.Cut(v, "-")
	parts := strings.Split(core, ".")
	if len(parts) != 3 {
		return s, false
	}
	for i, p := range parts {
		n, err := strconv.Atoi(p)
		if err != nil || n < 0 {
			return s, false
		}
		s.num[i] = n
	}
	if hasPre {
		if pre == "" {
			return s, false
		}
		s.pre = strings.Split(pre, ".")
	}
	return s, true
}

// compareVersions returns -1, 0 or 1 by semantic versioning precedence (a release is newer
// than its pre-releases). Unparsable versions (development builds) count as oldest.
func compareVersions(a, b string) int {
	va, oka := parseVersion(a)
	vb, okb := parseVersion(b)
	switch {
	case !oka && !okb:
		return 0
	case !oka:
		return -1
	case !okb:
		return 1
	}
	for i := 0; i < 3; i++ {
		if va.num[i] != vb.num[i] {
			return sign(va.num[i] - vb.num[i])
		}
	}
	switch {
	case len(va.pre) == 0 && len(vb.pre) == 0:
		return 0
	case len(va.pre) == 0:
		return 1
	case len(vb.pre) == 0:
		return -1
	}
	for i := 0; i < len(va.pre) && i < len(vb.pre); i++ {
		x, y := va.pre[i], vb.pre[i]
		nx, ex := strconv.Atoi(x)
		ny, ey := strconv.Atoi(y)
		switch {
		case ex == nil && ey == nil:
			if nx != ny {
				return sign(nx - ny)
			}
		case ex == nil:
			return -1
		case ey == nil:
			return 1
		case x != y:
			if x < y {
				return -1
			}
			return 1
		}
	}
	return sign(len(va.pre) - len(vb.pre))
}

func sign(n int) int {
	switch {
	case n < 0:
		return -1
	case n > 0:
		return 1
	}
	return 0
}

// IsTestVersion: beta, rc or development builds (older alpha versions count too).
func IsTestVersion(v string) bool {
	s, ok := parseVersion(v)
	return !ok || len(s.pre) > 0
}

// updateState is the progress of installing an update, shown by the app.
type updateState struct {
	mu      sync.Mutex
	info    *updateInfo
	State   string `json:"state"` // "", "downloading", "installing", "error", "done"
	Done    int64  `json:"done"`
	Total   int64  `json:"total"`
	Message string `json:"message"`
}

func (u *updateState) set(f func()) {
	u.mu.Lock()
	f()
	u.mu.Unlock()
}

func (s *Server) updateRoutes() {
	mux := s.mux
	// Check a channel: is there a newer version, and can this app install it itself?
	mux.HandleFunc("/api/update/check", func(w http.ResponseWriter, r *http.Request) {
		info, err := fetchUpdateInfo(r.URL.Query().Get("channel"))
		if errors.Is(err, errNoRelease) {
			writeJSON(w, 200, map[string]any{"current": Version, "available": false, "none": true, "page": ReleasesPage})
			return
		}
		if err != nil {
			errJSON(w, 502, err.Error())
			return
		}
		n := s.opts.Native
		_, hasFile := info.Files[s.opts.UpdateFile]
		canInstall := n != nil && n.InstallUpdate != nil && (s.opts.UpdateFile == "" || hasFile)
		s.update.set(func() { s.update.info = info })
		page := info.Page
		if page == "" {
			page = ReleasesPage
		}
		writeJSON(w, 200, map[string]any{
			"current": Version, "version": info.Version, "date": info.Date, "notes": info.Notes, "page": page,
			"available":  compareVersions(info.Version, Version) > 0,
			"canInstall": canInstall,
		})
	})

	mux.HandleFunc("/api/update/install", func(w http.ResponseWriter, r *http.Request) {
		var req struct{ Version string }
		if err := readJSON(r, &req); err != nil {
			errJSON(w, 400, err.Error())
			return
		}
		n := s.opts.Native
		s.update.mu.Lock()
		info, busy := s.update.info, s.update.State == "downloading" || s.update.State == "installing"
		s.update.mu.Unlock()
		if n == nil || n.InstallUpdate == nil || info == nil || info.Version != req.Version {
			errJSON(w, 400, "check for updates first")
			return
		}
		if compareVersions(info.Version, Version) <= 0 {
			errJSON(w, 400, "that isn't a newer version") // never go back to an older one
			return
		}
		if busy {
			writeJSON(w, 200, map[string]any{})
			return
		}
		f, ok := info.Files[s.opts.UpdateFile]
		if s.opts.UpdateFile != "" && !ok {
			errJSON(w, 400, "this update has no file for this computer")
			return
		}
		s.update.set(func() { s.update.State, s.update.Done, s.update.Total, s.update.Message = "downloading", 0, f.Size, "" })
		go func() {
			path := ""
			if s.opts.UpdateFile != "" {
				var err error
				path, err = s.downloadUpdate(f, info.Version)
				if err != nil {
					log.Printf("update download: %v", err)
					s.update.set(func() { s.update.State, s.update.Message = "error", err.Error() })
					return
				}
			}
			s.update.set(func() { s.update.State = "installing" })
			if err := n.InstallUpdate(path); err != nil {
				log.Printf("update install: %v", err)
				s.update.set(func() { s.update.State, s.update.Message = "error", err.Error() })
				return
			}
			s.update.set(func() { s.update.State = "done" })
		}()
		writeJSON(w, 200, map[string]any{})
	})

	mux.HandleFunc("/api/update/status", func(w http.ResponseWriter, r *http.Request) {
		s.update.mu.Lock()
		defer s.update.mu.Unlock()
		writeJSON(w, 200, &s.update)
	})
}

// downloadUpdate saves the file in the temporary folder and checks its SHA-256.
func (s *Server) downloadUpdate(f updateFile, version string) (string, error) {
	if !strings.HasPrefix(f.URL, "https://") {
		return "", errors.New("update file address isn't https")
	}
	want, err := hex.DecodeString(f.SHA256)
	if err != nil || len(want) != sha256.Size {
		return "", errors.New("update information has no valid checksum")
	}
	req, _ := http.NewRequest("GET", f.URL, nil)
	req.Header.Set("User-Agent", "DVRViewer/"+Version)
	resp, err := downloadClient.Do(req)
	if err != nil {
		return "", fmt.Errorf("couldn't download the update: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return "", fmt.Errorf("couldn't download the update: %s", resp.Status)
	}
	dir, err := os.MkdirTemp("", "dvrviewer-update-")
	if err != nil {
		return "", err
	}
	name := filepath.Base(strings.SplitN(f.URL, "?", 2)[0])
	if name == "" || name == "." || name == "/" {
		name = "DVR-Viewer-" + version
	}
	path := filepath.Join(dir, name)
	out, err := os.Create(path)
	if err != nil {
		return "", err
	}
	h := sha256.New()
	buf := make([]byte, 256<<10)
	var done int64
	limit := f.Size // the signed size; a little room in case it was left out
	if limit <= 0 {
		limit = 1 << 30
	}
	body := io.LimitReader(resp.Body, limit+1)
	for {
		n, rerr := body.Read(buf)
		if n > 0 {
			out.Write(buf[:n])
			h.Write(buf[:n])
			done += int64(n)
			d := done
			s.update.set(func() { s.update.Done = d })
		}
		if rerr == io.EOF {
			break
		}
		if rerr != nil {
			out.Close()
			os.RemoveAll(dir)
			return "", fmt.Errorf("download interrupted: %w", rerr)
		}
	}
	if err := out.Close(); err != nil {
		os.RemoveAll(dir)
		return "", err
	}
	if f.Size > 0 && done != f.Size {
		os.RemoveAll(dir)
		return "", errors.New("the downloaded update doesn't match its checksum; nothing was changed")
	}
	if got := h.Sum(nil); !equalBytes(got, want) {
		os.RemoveAll(dir)
		return "", errors.New("the downloaded update doesn't match its checksum; nothing was changed")
	}
	return path, nil
}

func equalBytes(a, b []byte) bool {
	if len(a) != len(b) {
		return false
	}
	var d byte
	for i := range a {
		d |= a[i] ^ b[i]
	}
	return d == 0
}

// CompareVersions is compareVersions for the release tools.
func CompareVersions(a, b string) int { return compareVersions(a, b) }
