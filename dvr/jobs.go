package dvr

// Background export jobs: each job exports one or more cameras for a time range to
// temporary files, which the browser then downloads.

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

type exportFile struct {
	Name string `json:"name"`
	Size int64  `json:"size"`
	URL  string `json:"url"`
	path string
}

type exportJob struct {
	mu       sync.Mutex
	ID       int          `json:"id"`
	State    string       `json:"state"` // running, done, error, cancelled
	Progress float64      `json:"progress"`
	Current  string       `json:"current"`
	Files    []exportFile `json:"files"`
	Error    string       `json:"error,omitempty"`
	dir      string
	cancel   context.CancelFunc
	created  time.Time
}

func (j *exportJob) snapshot() map[string]any {
	j.mu.Lock()
	defer j.mu.Unlock()
	files := append([]exportFile{}, j.Files...) // never null in JSON
	return map[string]any{"id": j.ID, "state": j.State, "progress": j.Progress,
		"current": j.Current, "files": files, "error": j.Error}
}

type jobManager struct {
	tempDir string // "" = system default
	mu      sync.Mutex
	next    int
	jobs    map[int]*exportJob
	ffmpeg  string // path to ffmpeg, "" if not found
	act     *cardActivity
	fixLog  func() fixVerdict // the location log's verdict on GPS fixes (nofix.go); may be nil
}

func newJobManager(tempDir string, useFFmpeg bool) *jobManager {
	m := &jobManager{tempDir: tempDir, jobs: map[int]*exportJob{}}
	if useFFmpeg {
		m.ffmpeg = findFFmpeg()
	}
	return m
}

// findFFmpeg looks on PATH, next to this program, and in the usual install folders
// (PATH is often reduced when started with sudo, so Homebrew's folder may be missing).
func findFFmpeg() string {
	name := "ffmpeg"
	if runtime.GOOS == "windows" {
		name = "ffmpeg.exe"
	}
	var candidates []string
	if exe, err := os.Executable(); err == nil {
		candidates = append(candidates, filepath.Join(filepath.Dir(exe), name))
	}
	if p, err := exec.LookPath(name); err == nil {
		candidates = append(candidates, p)
	}
	switch runtime.GOOS {
	case "darwin":
		candidates = append(candidates, "/opt/homebrew/bin/ffmpeg", "/usr/local/bin/ffmpeg", "/opt/local/bin/ffmpeg")
	case "windows":
		if pf := os.Getenv("ProgramFiles"); pf != "" {
			candidates = append(candidates, filepath.Join(pf, "ffmpeg", "bin", name))
		}
		if la := os.Getenv("LOCALAPPDATA"); la != "" {
			candidates = append(candidates, filepath.Join(la, "Microsoft", "WinGet", "Links", name))
		}
		candidates = append(candidates, `C:\ffmpeg\bin\ffmpeg.exe`)
	default:
		candidates = append(candidates, "/usr/bin/ffmpeg", "/usr/local/bin/ffmpeg", "/snap/bin/ffmpeg")
	}
	for _, c := range candidates {
		if st, err := os.Stat(c); err == nil && !st.IsDir() {
			return c
		}
	}
	return ""
}

func (m *jobManager) get(id int) *exportJob {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.jobs[id]
}

// cleanup removes finished jobs' files, keeping the newest few so downloads can finish.
func (m *jobManager) cleanup(keep int) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var ids []int
	for id := range m.jobs {
		ids = append(ids, id)
	}
	sort.Ints(ids)
	for i := 0; i < len(ids)-keep; i++ {
		j := m.jobs[ids[i]]
		j.mu.Lock()
		running := j.State == "running"
		j.mu.Unlock()
		if running {
			continue
		}
		os.RemoveAll(j.dir)
		delete(m.jobs, ids[i])
	}
}

func (m *jobManager) removeAll() {
	m.mu.Lock()
	defer m.mu.Unlock()
	for id, j := range m.jobs {
		if j.cancel != nil {
			j.cancel()
		}
		os.RemoveAll(j.dir)
		delete(m.jobs, id)
	}
}

type exportParams struct {
	From    string `json:"from"`
	To      string `json:"to"`
	Cameras []int  `json:"cameras"`
	Audio   bool   `json:"audio"`
	// SoundCam is the camera (number, from 1) whose sound to use where a file doesn't get
	// its own camera's (a combined video, or a camera without sound); 0: the first with sound.
	SoundCam int    `json:"soundCam"`
	Format   string `json:"format"` // "mov" or "mp4"
	// Times as shown to the user (corrected clock), used only for file names.
	NameFrom string `json:"nameFrom"`
	NameTo   string `json:"nameTo"`

	// Combined export (needs ffmpeg): all chosen cameras in one grid video (.mp4).
	Combine     bool    `json:"combine"`
	Overlay     bool    `json:"overlay"`     // draw date/time and speed into the picture
	MapInVideo  bool    `json:"map"`         // add the GPS map to the combined video
	MapPos      string  `json:"mapPos"`      // "corner" (inset, default for 1 camera), "beside" (a tile) or "right" (a column beside a grid)
	Layout      string  `json:"layout"`      // combined: "grid", "stacked", "side", "bottom", "pip" (see layout.go)
	Main        int     `json:"main"`        // combined: the large camera (camera number - 1)
	TileURL     string  `json:"tileUrl"`     // map tile address (default OpenStreetMap)
	LabelOffset float64 `json:"labelOffset"` // seconds added to recorder times for display
	Mph         bool    `json:"mph"`

	// Re-encoding (needs ffmpeg): combined videos always; single cameras when Reencode.
	Reencode bool   `json:"reencode"` // single cameras: re-encode to save space
	Quality  string `json:"quality"`  // "high", "standard" (default), "small"
	Size     string `json:"size"`     // combined: "full", "1080" (default), "720"; single: "original" (default), "720"

	// Joined export: several clips one after another (From/To are then ignored).
	Segments []segmentParam `json:"segments"`
	Chapters bool           `json:"chapters"` // chapter marker per clip (needs ffmpeg)
}

type segmentParam struct {
	From        string  `json:"from"` // recorder time
	To          string  `json:"to"`
	Label       string  `json:"label"`       // start time as shown (for names and chapters)
	LabelOffset float64 `json:"labelOffset"` // seconds added to recorder times for display
}

// jobSeg is one validated clip of an export.
type jobSeg struct {
	timeRange
	label       string  // shown start time, "2006-01-02 15:04:05"
	labelOffset float64 // seconds
}

const timeLayout = "2006-01-02 15:04:05"

func (m *jobManager) start(c *Card, p exportParams) (*exportJob, error) {
	segs, err := parseSegments(p)
	if err != nil {
		return nil, err
	}
	if len(p.Cameras) == 0 {
		return nil, fmt.Errorf("choose at least one camera")
	}
	if p.Format != "mp4" {
		p.Format = "mov"
	}
	if p.Combine && m.ffmpeg == "" {
		return nil, fmt.Errorf("combining cameras into one video needs ffmpeg, which wasn't found on this computer")
	}
	if (p.Overlay || p.MapInVideo) && m.ffmpeg == "" {
		return nil, fmt.Errorf("drawing the time, speed or map into the video needs ffmpeg, which wasn't found on this computer")
	}
	if p.Reencode && !p.Combine && m.ffmpeg == "" {
		return nil, fmt.Errorf("re-encoding needs ffmpeg, which wasn't found on this computer")
	}
	if p.Format == "mp4" && m.ffmpeg == "" {
		return nil, fmt.Errorf("MP4 export needs ffmpeg, which wasn't found on this computer")
	}
	dir, err := os.MkdirTemp(m.tempDir, "dvrviewer-export-")
	if err != nil {
		return nil, err
	}
	m.cleanup(3)
	ctx, cancel := context.WithCancel(context.Background())
	m.mu.Lock()
	m.next++
	j := &exportJob{ID: m.next, State: "running", dir: dir, cancel: cancel, created: time.Now()}
	m.jobs[j.ID] = j
	m.mu.Unlock()

	go m.run(ctx, c, j, segs, p)
	return j, nil
}

// parseSegments turns a request into clips in time order, merging any that overlap.
func parseSegments(p exportParams) ([]jobSeg, error) {
	in := p.Segments
	if len(in) == 0 {
		in = []segmentParam{{From: p.From, To: p.To, Label: p.NameFrom, LabelOffset: p.LabelOffset}}
	}
	var segs []jobSeg
	for _, sp := range in {
		from, err := time.Parse(timeLayout, strings.TrimSpace(sp.From))
		if err != nil {
			return nil, fmt.Errorf("start time must look like 2026-06-15 14:30:00")
		}
		to, err := time.Parse(timeLayout, strings.TrimSpace(sp.To))
		if err != nil {
			return nil, fmt.Errorf("end time must look like 2026-06-15 14:35:00")
		}
		if !to.After(from) {
			return nil, fmt.Errorf("the end time must be after the start time")
		}
		label := strings.TrimSpace(sp.Label)
		if _, err := time.Parse(timeLayout, label); err != nil {
			label = from.Add(time.Duration(sp.LabelOffset * float64(time.Second))).Format(timeLayout)
		}
		segs = append(segs, jobSeg{timeRange{from, to}, label, sp.LabelOffset})
	}
	sort.Slice(segs, func(i, j int) bool { return segs[i].From.Before(segs[j].From) })
	merged := segs[:1]
	for _, sg := range segs[1:] {
		last := &merged[len(merged)-1]
		if !sg.From.After(last.To) {
			if sg.To.After(last.To) {
				last.To = sg.To
			}
			continue
		}
		merged = append(merged, sg)
	}
	var total time.Duration
	for _, sg := range merged {
		total += sg.To.Sub(sg.From)
	}
	if total > maxExportSpan {
		return nil, fmt.Errorf("clips can be at most %v long in total", maxExportSpan)
	}
	return merged, nil
}

func ranges(segs []jobSeg) []timeRange {
	out := make([]timeRange, len(segs))
	for i, sg := range segs {
		out[i] = sg.timeRange
	}
	return out
}

// exportName is the file name (without extension) for an export.
func exportName(what string, segs []jobSeg) string {
	first, _ := time.Parse(timeLayout, segs[0].label)
	if len(segs) > 1 {
		more := "clip"
		if len(segs) > 2 {
			more = "clips"
		}
		return fmt.Sprintf("%s %s + %d more %s", what, first.Format("2006-01-02 15-04-05"), len(segs)-1, more)
	}
	end := segs[0].To.Add(time.Duration(segs[0].labelOffset * float64(time.Second)))
	return fmt.Sprintf("%s %s to %s", what, first.Format("2006-01-02 15-04-05"), end.Format("15-04-05"))
}

// chapterFile writes an ffmpeg metadata file with one chapter per clip.
func chapterFile(path string, segs []jobSeg, durations []float64) error {
	var b strings.Builder
	b.WriteString(";FFMETADATA1\n")
	start := 0.0
	for i, sg := range segs {
		if i >= len(durations) {
			break
		}
		end := start + durations[i]
		t, _ := time.Parse(timeLayout, sg.label)
		fmt.Fprintf(&b, "[CHAPTER]\nTIMEBASE=1/1000\nSTART=%d\nEND=%d\ntitle=%s\n",
			int64(start*1000), int64(end*1000), t.Format("Mon Jan 2 2006 15:04:05"))
		start = end
	}
	return os.WriteFile(path, []byte(b.String()), 0o644)
}

func (m *jobManager) run(ctx context.Context, c *Card, j *exportJob, segs []jobSeg, p exportParams) {
	defer j.cancel()
	if m.act != nil {
		m.act.begin() // the location index gives way while exporting
		defer m.act.end()
	}
	fail := func(err error) {
		j.mu.Lock()
		defer j.mu.Unlock()
		if ctx.Err() != nil {
			j.State = "cancelled"
		} else {
			j.State, j.Error = "error", err.Error()
		}
	}
	// Re-encoded videos: all cameras in one ("combine"), or each camera on its own with the
	// date/time, speed or map drawn in.
	if p.Combine || p.Overlay || p.MapInVideo {
		groups := [][]int{p.Cameras}
		if !p.Combine {
			groups = nil
			for _, cam := range p.Cameras {
				groups = append(groups, []int{cam})
			}
		}
		for i, g := range groups {
			q := p
			q.Cameras = g
			if err := m.runCombined(ctx, c, j, segs, q, i, len(groups)); err != nil {
				if len(groups) > 1 {
					err = fmt.Errorf("Camera %d: %w", g[0]+1, err)
				}
				fail(err)
				return
			}
		}
		j.mu.Lock()
		j.State, j.Current, j.Progress = "done", "", 1
		j.mu.Unlock()
		return
	}
	chapters := p.Chapters && len(segs) > 1 && m.ffmpeg != ""
	n := len(p.Cameras)
	for i, cam := range p.Cameras {
		base := exportName(fmt.Sprintf("Camera %d", cam+1), segs)
		j.mu.Lock()
		j.Current = fmt.Sprintf("Camera %d", cam+1)
		j.mu.Unlock()
		movPath := filepath.Join(j.dir, base+".mov")
		f, err := os.Create(movPath)
		if err != nil {
			fail(err)
			return
		}
		share := 1.0
		if p.Reencode {
			share = 0.25 // re-encoding takes most of the time
		} else if p.Format == "mp4" || chapters {
			share = 0.85 // leave room in the progress bar for ffmpeg
		}
		res, err := c.exportCameras(ctx, ranges(segs), []int{cam}, sound{On: p.Audio, Cam: p.SoundCam - 1, Own: true}, map[int]io.WriteSeeker{cam: f}, func(x float64) {
			j.mu.Lock()
			j.Progress = (float64(i) + x*share) / float64(n)
			j.mu.Unlock()
		})
		f.Close()
		if err != nil {
			os.Remove(movPath)
			fail(fmt.Errorf("Camera %d: %w", cam+1, err))
			return
		}
		outPath := movPath
		if p.Format == "mp4" || chapters || p.Reencode {
			// ffmpeg: convert to .mp4, add chapter markers and/or re-encode.
			ext := "." + p.Format
			outPath = filepath.Join(j.dir, base+".out"+ext)
			args := []string{"-v", "error", "-y", "-i", movPath}
			if chapters {
				meta := filepath.Join(j.dir, "chapters.txt")
				if err := chapterFile(meta, segs, res[cam].Segments); err != nil {
					fail(err)
					return
				}
				args = append(args, "-i", meta, "-map", "0", "-map_metadata", "1", "-map_chapters", "1")
			}
			span := 0.0
			for _, sg := range segs {
				span += sg.To.Sub(sg.From).Seconds()
			}
			if p.Reencode {
				// The recording's own video bit rate: file size less the sound (8 kHz 16-bit).
				source := 2e6
				if st, err := os.Stat(movPath); err == nil && span > 0 {
					source = float64(st.Size()) * 8 / span
					if p.Audio {
						source -= 128e3
					}
				}
				to720 := p.Size == "720"
				if to720 {
					args = append(args, "-vf", "scale=-2:'min(720,ih)'")
				}
				args = append(args, encoderArgsFor(m.ffmpeg, reencodeBitrate(p.Quality, source, to720))...)
				// Keep the recording's frames and their timing (no added or dropped frames).
				args = append(args, "-pix_fmt", "yuv420p")
				args = append(args, passthroughTiming(m.ffmpeg)...)
			} else {
				args = append(args, "-c:v", "copy")
				if res[cam].Codec == codecH265 {
					args = append(args, "-tag:v", "hvc1") // the name Apple's players need
				}
			}
			if p.Audio && p.Format == "mp4" {
				args = append(args, "-c:a", "aac", "-b:a", "64k")
			} else {
				args = append(args, "-c:a", "copy")
			}
			args = append(args, "-movflags", "+faststart", "-progress", "pipe:1", "-nostats", outPath)
			err := runFFmpegProgress(ctx, m.ffmpeg, args, span, func(x float64) {
				j.mu.Lock()
				j.Progress = (float64(i) + share + (1-share)*x) / float64(n)
				j.mu.Unlock()
			})
			os.Remove(movPath)
			if err != nil {
				fail(fmt.Errorf("Camera %d: ffmpeg failed: %v", cam+1, err))
				return
			}
			final := filepath.Join(j.dir, base+ext)
			if err := os.Rename(outPath, final); err != nil {
				fail(err)
				return
			}
			outPath = final
		}
		st, err := os.Stat(outPath)
		if err != nil {
			fail(err)
			return
		}
		j.mu.Lock()
		idx := len(j.Files)
		j.Files = append(j.Files, exportFile{Name: filepath.Base(outPath), Size: st.Size(), path: outPath,
			URL: fmt.Sprintf("/api/export/file?id=%d&n=%d", j.ID, idx)})
		j.Progress = float64(i+1) / float64(n)
		j.mu.Unlock()
	}
	j.mu.Lock()
	j.State, j.Current, j.Progress = "done", "", 1
	j.mu.Unlock()
}

func (m *jobManager) register(mux *http.ServeMux, a *Server) {
	mux.HandleFunc("/api/export", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			errJSON(w, 405, "POST only")
			return
		}
		c := a.current()
		if c == nil {
			errJSON(w, 409, "no card open")
			return
		}
		var p exportParams
		if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&p); err != nil {
			errJSON(w, 400, "bad request")
			return
		}
		j, err := m.start(c, p)
		if err != nil {
			errJSON(w, 400, err.Error())
			return
		}
		writeJSON(w, 200, j.snapshot())
	})
	mux.HandleFunc("/api/export/status", func(w http.ResponseWriter, r *http.Request) {
		id, _ := strconv.Atoi(r.URL.Query().Get("id"))
		j := m.get(id)
		if j == nil {
			errJSON(w, 404, "no such export")
			return
		}
		writeJSON(w, 200, j.snapshot())
	})
	mux.HandleFunc("/api/export/cancel", func(w http.ResponseWriter, r *http.Request) {
		id, _ := strconv.Atoi(r.URL.Query().Get("id"))
		if j := m.get(id); j != nil {
			j.cancel()
		}
		writeJSON(w, 200, map[string]bool{"ok": true})
	})
	mux.HandleFunc("/api/export/file", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		id, _ := strconv.Atoi(q.Get("id"))
		n, _ := strconv.Atoi(q.Get("n"))
		j := m.get(id)
		if j == nil {
			errJSON(w, 404, "no such export (it may have been cleared)")
			return
		}
		j.mu.Lock()
		if n < 0 || n >= len(j.Files) {
			j.mu.Unlock()
			errJSON(w, 404, "no such file")
			return
		}
		f := j.Files[n]
		j.mu.Unlock()
		ct := "video/quicktime"
		if strings.HasSuffix(f.Name, ".mp4") {
			ct = "video/mp4"
		}
		w.Header().Set("Content-Type", ct)
		w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", f.Name))
		http.ServeFile(w, r, f.path)
	})
}
