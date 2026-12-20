package dvr

// Quality and size of re-encoded exports (combined videos, and single cameras exported
// with "re-encode to save space"). Normal exports copy the recorded video and ignore these.

import (
	"bufio"
	"context"
	"fmt"
	"math"
	"os/exec"
	"strconv"
	"strings"
	"sync"
)

// Combined videos: bit rates at 1920×1080, 25 fps; other picture sizes are scaled from
// these. (A DVR camera records about 2 Mbit/s, so "standard" keeps 3–4 cameras' detail.)
var qualityBitrate = map[string]float64{"high": 16e6, "standard": 8e6, "small": 3e6}

// Single cameras re-encoded to save space: share of the recording's own bit rate.
var qualityShare = map[string]float64{"high": 0.8, "standard": 0.5, "small": 0.3}

func normQuality(q string) string {
	if _, ok := qualityBitrate[q]; ok {
		return q
	}
	return "standard"
}

// sizeFactor: more pixels need more bits, though not proportionally.
func sizeFactor(w, h int) float64 { return math.Pow(float64(w*h)/(1920*1080), 0.75) }

// combinedBitrate is a combined video's bit rate for a quality and picture size.
func combinedBitrate(quality string, w, h int) int {
	return int(qualityBitrate[normQuality(quality)] * sizeFactor(w, h))
}

// reencodeBitrate is a single camera's bit rate when re-encoded to save space: a share of
// the recording's own rate (source bits per second), less when made smaller (720p).
func reencodeBitrate(quality string, source float64, to720 bool) int {
	br := source * qualityShare[normQuality(quality)]
	if to720 {
		br *= sizeFactor(1280, 720)
	}
	return int(math.Max(br, 150e3))
}

// encoderArgsFor gives ffmpeg's video encoder options for a bit rate (bits per second).
// Every encoder uses the bit rate, so file sizes are predictable.
func encoderArgsFor(ffmpeg string, bitrate int) []string {
	br := strconv.Itoa(bitrate/1000) + "k"
	switch name := videoEncoder(ffmpeg); name {
	case "libx264":
		return []string{"-c:v", name, "-preset", "veryfast", "-b:v", br,
			"-maxrate", strconv.Itoa(bitrate*3/2/1000) + "k", "-bufsize", strconv.Itoa(bitrate*2/1000) + "k"}
	case "h264_videotoolbox", "h264_mf":
		return []string{"-c:v", name, "-b:v", br}
	default:
		return []string{"-c:v", "mpeg4", "-b:v", br}
	}
}

var (
	fpsModeOnce sync.Once
	fpsModeArgs []string
)

// passthroughTiming keeps every frame and its timing: "-fps_mode passthrough" since
// ffmpeg 5.1, "-vsync 0" before (e.g. Ubuntu 22.04's ffmpeg 4.4).
func passthroughTiming(ffmpeg string) []string {
	fpsModeOnce.Do(func() {
		fpsModeArgs = []string{"-fps_mode", "passthrough"}
		out, _ := exec.Command(ffmpeg, "-hide_banner", "-version").Output()
		var major, minor int
		if n, _ := fmt.Sscanf(strings.TrimPrefix(string(out), "ffmpeg version "), "%d.%d", &major, &minor); n >= 1 {
			if major < 5 || (major == 5 && minor < 1) {
				fpsModeArgs = []string{"-vsync", "0"}
			}
		}
	})
	return fpsModeArgs
}

// runFFmpegProgress runs ffmpeg (args must include "-progress pipe:1") and reports the
// share of span seconds encoded so far.
func runFFmpegProgress(ctx context.Context, ffmpeg string, args []string, span float64, progress func(float64)) error {
	cmd := exec.CommandContext(ctx, ffmpeg, args...)
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	var stderr strings.Builder
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		return err
	}
	sc := bufio.NewScanner(stdout)
	for sc.Scan() {
		if v, ok := strings.CutPrefix(sc.Text(), "out_time_us="); ok {
			if us, err := strconv.ParseFloat(v, 64); err == nil && us > 0 && span > 0 {
				progress(math.Min(1, us/1e6/span))
			}
		}
	}
	if err := cmd.Wait(); err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return fmt.Errorf("%v %s", err, strings.TrimSpace(stderr.String()))
	}
	return nil
}
