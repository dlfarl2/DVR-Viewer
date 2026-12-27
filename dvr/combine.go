package dvr

// Combined export: several cameras (and optionally the map) arranged in a grid in one .mp4,
// optionally with the date/time and speed drawn in. The cameras are exported as usual, the
// map and time/speed box are drawn here, and ffmpeg lays them out and re-encodes.

import (
	"context"
	"fmt"
	"io"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

type gridLayout struct {
	cols, rows int
	cw, ch     int // cell size
}

func even(x float64) int { return int(math.Round(x/2)) * 2 }

func baseLayout(n int) gridLayout {
	switch {
	case n <= 1:
		return gridLayout{1, 1, 1920, 1080}
	case n == 2:
		return gridLayout{2, 1, 960, 540}
	case n <= 4:
		return gridLayout{2, 2, 960, 540}
	case n <= 6:
		return gridLayout{3, 2, 640, 360}
	default:
		return gridLayout{3, 3, 640, 360}
	}
}

var (
	encoderOnce sync.Once
	encoderName string
)

// videoEncoder picks the best available H.264 encoder: the Mac's hardware encoder, then
// libx264, then Windows' Media Foundation, falling back to MPEG-4.
func videoEncoder(ffmpeg string) string {
	encoderOnce.Do(func() {
		out, _ := exec.Command(ffmpeg, "-hide_banner", "-encoders").Output()
		has := func(name string) bool { return strings.Contains(string(out), " "+name+" ") }
		switch {
		case has("h264_videotoolbox"):
			encoderName = "h264_videotoolbox"
		case has("libx264"):
			encoderName = "libx264"
		case has("h264_mf"):
			encoderName = "h264_mf"
		default:
			encoderName = "mpeg4"
		}
	})
	return encoderName
}

// runCombined makes one grid video of the chosen cameras for each clip, then joins the
// clips (with chapter markers if asked). Every clip uses the same layout so they join
// without re-encoding.
// share/shares: this video's share of the job (one per camera when each camera gets its own).
func (m *jobManager) runCombined(ctx context.Context, c *Card, j *exportJob, segs []jobSeg, p exportParams, share, shares int) error {
	setStatus := func(cur string, prog float64) {
		j.mu.Lock()
		j.Current, j.Progress = cur, (float64(share)+prog)/float64(shares)
		j.mu.Unlock()
	}
	cams := append([]int(nil), p.Cameras...)
	sort.Ints(cams)
	withMap := false
	if p.MapInVideo {
		for _, sg := range segs {
			if len(c.trackBetween(sg.From, sg.To, m.fixLog)) > 0 {
				withMap = true
				break
			}
		}
	}
	what := "Cameras "
	var nums []string
	for _, cm := range cams {
		nums = append(nums, strconv.Itoa(cm+1))
	}
	if len(cams) == 1 {
		what = "Camera "
	}
	what += strings.Join(nums, "+")
	if withMap {
		what += " with map"
	}
	name := exportName(what, segs) + ".mp4"
	outPath := filepath.Join(j.dir, name)
	var parts []string
	var durs []float64
	for k, sg := range segs {
		part := filepath.Join(j.dir, fmt.Sprintf("part%03d.mp4", k))
		if len(segs) == 1 {
			part = outPath
		}
		k := k
		status := func(cur string, x float64) {
			setStatus(cur, (float64(k)+x)/float64(len(segs))*0.97)
		}
		d, err := m.combineSegment(ctx, c, j.dir, sg, cams, withMap, p, part, status)
		if err != nil {
			if len(segs) > 1 {
				t, _ := time.Parse(timeLayout, sg.label)
				return fmt.Errorf("clip at %s: %w", t.Format("Jan 2 15:04:05"), err)
			}
			return err
		}
		parts = append(parts, part)
		durs = append(durs, d)
	}
	if len(segs) > 1 {
		setStatus("joining", 0.97)
		list := filepath.Join(j.dir, "parts.txt")
		var b strings.Builder
		for _, pt := range parts {
			fmt.Fprintf(&b, "file '%s'\n", strings.ReplaceAll(pt, "'", `'\''`))
		}
		if err := os.WriteFile(list, []byte(b.String()), 0o644); err != nil {
			return err
		}
		args := []string{"-v", "error", "-y", "-f", "concat", "-safe", "0", "-i", list}
		if p.Chapters {
			meta := filepath.Join(j.dir, "chapters.txt")
			if err := chapterFile(meta, segs, durs); err != nil {
				return err
			}
			args = append(args, "-i", meta, "-map", "0", "-map_metadata", "1", "-map_chapters", "1")
		}
		args = append(args, "-c", "copy", "-movflags", "+faststart", outPath)
		if out, err := exec.CommandContext(ctx, m.ffmpeg, args...).CombinedOutput(); err != nil {
			return fmt.Errorf("ffmpeg couldn't join the clips: %v %s", err, strings.TrimSpace(string(out)))
		}
		for _, pt := range parts {
			os.Remove(pt)
		}
		os.Remove(list)
	}
	st, err := os.Stat(outPath)
	if err != nil {
		return err
	}
	j.mu.Lock()
	j.Files = append(j.Files, exportFile{Name: name, Size: st.Size(), path: outPath,
		URL: fmt.Sprintf("/api/export/file?id=%d&n=%d", j.ID, len(j.Files))})
	j.mu.Unlock()
	return nil
}

// combineSegment makes the grid video for one clip at outPath and returns its length.
func (m *jobManager) combineSegment(ctx context.Context, c *Card, dir string, sg jobSeg, cams []int,
	withMap bool, p exportParams, outPath string, setStatus func(string, float64)) (float64, error) {
	from, to := sg.From, sg.To
	span := to.Sub(from).Seconds() + 1

	// 1. Each camera as a .mov, in one pass over the card (0-35%).
	setStatus("cameras", 0)
	jdir := dir
	files := map[int]*os.File{}
	writers := map[int]io.WriteSeeker{}
	for _, cam := range cams {
		f, err := os.Create(filepath.Join(jdir, fmt.Sprintf("cam%d.mov", cam)))
		if err != nil {
			return 0, err
		}
		defer f.Close()
		files[cam], writers[cam] = f, f
	}
	res, err := c.exportCameras(ctx, []timeRange{{from, to}}, cams, sound{On: p.Audio, Cam: p.SoundCam - 1}, writers, func(x float64) { setStatus("cameras", x*0.35) })
	if err != nil {
		return 0, err
	}
	for _, f := range files {
		f.Close()
	}

	// 2. Map frames, 5 per second (35-45%).
	var pts []geoPoint
	if p.Overlay || withMap {
		pts = c.trackBetween(from, to, m.fixLog)
	}
	// Layout: where each camera, the map and the date/time and speed box go.
	mapMode := ""
	if withMap {
		mapMode = p.MapPos
		if mapMode != "corner" && mapMode != "beside" && mapMode != "right" {
			mapMode = "beside"
			if len(cams) == 1 {
				mapMode = "corner"
			}
		}
	}
	main := 0
	for i, cam := range cams {
		if cam == p.Main {
			main = i
		}
	}
	plan := planVideo(len(cams), main, p.Layout, p.Size, mapMode, p.Overlay)
	outW, outH := plan.W, plan.H
	const mapFPS = 5
	mapPath := filepath.Join(jdir, "map.mjpg")
	if withMap {
		setStatus("map", 0.35)
		mr, err := newMapRenderer(pts, plan.mapRect.w, plan.mapRect.h, p.TileURL) // blank "no GPS" map if pts is empty
		if err != nil {
			return 0, err
		}
		f, err := os.Create(mapPath)
		if err != nil {
			return 0, err
		}
		mw := newMJPEG(f)
		frames := int(math.Ceil(span*mapFPS)) + 1
		for i := 0; i < frames; i++ {
			if ctx.Err() != nil {
				f.Close()
				return 0, ctx.Err()
			}
			t := from.Add(time.Duration(float64(i) / mapFPS * float64(time.Second)))
			if err := mw.frame(mr.frame(t)); err != nil {
				f.Close()
				return 0, err
			}
			if i%25 == 0 {
				setStatus("map", 0.35+0.1*float64(i)/float64(frames))
			}
		}
		if err := mw.flush(); err != nil {
			return 0, err
		}
		f.Close()
	}

	// 3. Date/time and speed box, one frame per second.
	textPath := filepath.Join(jdir, "label.mjpg")
	labelScale := plan.labelSize
	var labelW, labelH int
	if p.Overlay {
		f, err := os.Create(textPath)
		if err != nil {
			return 0, err
		}
		mw := newMJPEG(f)
		// All frames must be the same size: pad every label to the widest.
		texts := make([]string, int(math.Ceil(span))+1)
		width := 0
		for i := range texts {
			t := from.Add(time.Duration(i) * time.Second)
			s := t.Add(time.Duration(sg.labelOffset * float64(time.Second))).Format(timeLayout)
			if g, ok := pointAt(pts, t); ok {
				if p.Mph {
					s += fmt.Sprintf("  %d mph", int(math.Round(float64(g.kmh)*0.621371)))
				} else {
					s += fmt.Sprintf("  %d km/h", g.kmh)
				}
			}
			texts[i] = s
			width = max(width, len(s))
		}
		for _, s := range texts {
			img := labelBox(fmt.Sprintf("%-*s", width, s), labelScale)
			labelW, labelH = img.Bounds().Dx(), img.Bounds().Dy()
			if err := mw.frame(img); err != nil {
				f.Close()
				return 0, err
			}
		}
		if err := mw.flush(); err != nil {
			return 0, err
		}
		f.Close()
	}

	// 4. ffmpeg: line the cameras up, place them on a black picture, add the map and the
	// label, encode (45-100%).
	var args []string
	var filters []string
	earliest, earliestStart := cams[0], math.Inf(1)
	frame := max(2, outW/640) // frame around pictures drawn over others
	// tile scales a picture into r (keeping its shape, black bars if needed), framed if inset.
	tile := func(in string, r rect, inset bool, out string, extra string) {
		w, h := r.w, r.h
		if inset {
			w, h = r.w-2*frame, r.h-2*frame
		}
		f := fmt.Sprintf("%s%sscale=%d:%d:force_original_aspect_ratio=decrease,pad=%d:%d:(ow-iw)/2:(oh-ih)/2:color=black",
			in, extra, w, h, w, h)
		if inset {
			f += fmt.Sprintf(",pad=%d:%d:%d:%d:color=0x1b1b1b", r.w, r.h, frame, frame)
		}
		filters = append(filters, f+",setsar=1"+out)
	}
	for i, cam := range cams {
		r := res[cam]
		if r.Start < earliestStart {
			earliest, earliestStart = i, r.Start
		}
		args = append(args, "-i", filepath.Join(jdir, fmt.Sprintf("cam%d.mov", cam)))
		tile(fmt.Sprintf("[%d:v]", i), plan.cams[i], plan.insets[i], fmt.Sprintf("[c%d]", i),
			fmt.Sprintf("setpts=PTS-STARTPTS,fps=25,tpad=start_duration=%.3f:color=black,", math.Max(0, r.Start)))
	}
	idx := len(cams)
	if withMap {
		args = append(args, "-f", "mjpeg", "-framerate", strconv.Itoa(mapFPS), "-i", mapPath)
		tile(fmt.Sprintf("[%d:v]", idx), plan.mapRect, plan.mapInset, "[cm]", "setpts=PTS-STARTPTS,fps=25,")
		idx++
	}
	labelIdx := -1
	if p.Overlay {
		args = append(args, "-f", "mjpeg", "-framerate", "1", "-i", textPath)
		labelIdx = idx
		idx++
	}
	args = append(args, "-f", "lavfi", "-i", fmt.Sprintf("color=c=black:s=%dx%d:r=25", outW, outH))
	filters = append(filters, fmt.Sprintf("[%d:v]setsar=1[bg]", idx))
	final := "[bg]"
	k := 0
	over := func(src string, x, y int) {
		k++
		out := fmt.Sprintf("[o%d]", k)
		filters = append(filters, fmt.Sprintf("%s%soverlay=x=%d:y=%d:eof_action=repeat%s", final, src, x, y, out))
		final = out
	}
	// Full-size tiles first, then pictures drawn over them.
	for pass := 0; pass < 2; pass++ {
		for i := range cams {
			if plan.insets[i] == (pass == 1) {
				over(fmt.Sprintf("[c%d]", i), plan.cams[i].x, plan.cams[i].y)
			}
		}
		if withMap && plan.mapInset == (pass == 1) {
			over("[cm]", plan.mapRect.x, plan.mapRect.y)
		}
	}
	if labelIdx >= 0 {
		filters = append(filters, fmt.Sprintf("[%d:v]setpts=PTS-STARTPTS,fps=25[lbl]", labelIdx))
		margin := 3 * labelScale
		x, y := max(0, plan.textRight-labelW-margin), margin
		if plan.hasBand {
			x, y = plan.band.x+plan.band.h/4, plan.band.y+(plan.band.h-labelH)/2
		}
		over("[lbl]", x, y)
	}
	args = append(args, "-filter_complex", strings.Join(filters, ";"), "-map", final)
	if p.Audio {
		args = append(args, "-map", fmt.Sprintf("%d:a?", earliest))
		if earliestStart > 0.01 {
			args = append(args, "-af", fmt.Sprintf("adelay=%d:all=1", int(earliestStart*1000)))
		}
		args = append(args, "-c:a", "aac", "-b:a", "96k")
	}
	args = append(args, encoderArgsFor(m.ffmpeg, combinedBitrate(p.Quality, outW, outH))...)
	args = append(args, "-pix_fmt", "yuv420p", "-r", "25", "-t", fmt.Sprintf("%.3f", span),
		"-movflags", "+faststart", "-progress", "pipe:1", "-nostats", "-v", "error", "-y", outPath)
	setStatus("combining", 0.45)
	if err := runFFmpegProgress(ctx, m.ffmpeg, args, span, func(x float64) { setStatus("combining", 0.45+0.55*x) }); err != nil {
		if ctx.Err() != nil {
			return 0, ctx.Err()
		}
		return 0, fmt.Errorf("ffmpeg couldn't combine the video: %v", err)
	}
	for _, cam := range cams {
		os.Remove(filepath.Join(jdir, fmt.Sprintf("cam%d.mov", cam)))
	}
	os.Remove(mapPath)
	os.Remove(textPath)
	return span, nil
}
