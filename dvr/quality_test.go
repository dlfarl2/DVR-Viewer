package dvr

import (
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"
)

// Re-encoded exports: the combined video's size options, and single cameras re-encoded to
// save space, checked with ffprobe.
func TestQualityAndSize(t *testing.T) {
	img := os.Getenv("DVR_TEST_IMAGE")
	if img == "" {
		t.Skip("DVR_TEST_IMAGE not set")
	}
	if _, err := exec.LookPath("ffprobe"); err != nil {
		t.Skip("ffmpeg not installed")
	}
	c, err := OpenCard(img)
	if err != nil {
		t.Fatal(err)
	}
	m := newJobManager(t.TempDir(), true)
	run := func(p exportParams) *exportJob {
		j, err := m.start(c, p)
		if err != nil {
			t.Fatal(err)
		}
		for deadline := time.Now().Add(4 * time.Minute); time.Now().Before(deadline); time.Sleep(200 * time.Millisecond) {
			if s := j.snapshot(); s["state"] != "running" {
				break
			}
		}
		if s := j.snapshot(); s["state"] != "done" {
			t.Fatalf("%+v: %v %v", p, s["state"], s["error"])
		}
		return j
	}
	probe := func(path string) (string, string) {
		out, err := exec.Command("ffprobe", "-v", "error", "-select_streams", "v:0", "-show_entries",
			"stream=width,height,codec_name", "-of", "csv=p=0", path).Output()
		if err != nil {
			t.Fatal(err)
		}
		dims := strings.TrimSpace(string(out))
		fr, _ := exec.Command("ffprobe", "-v", "error", "-count_packets", "-select_streams", "v:0",
			"-show_entries", "stream=nb_read_packets", "-of", "csv=p=0", path).Output()
		return dims, strings.TrimSpace(string(fr))
	}
	from, to := recAt(t, c, 1434, 16, 0), recAt(t, c, 1434, 26, 0)

	// Combined, 3 cameras: full detail = 3840×2160; 720p = 1280×720.
	for size, want := range map[string]string{"full": "3840,2160", "720": "1280,720", "": "1920,1080"} {
		j := run(exportParams{From: from, To: to, Cameras: []int{0, 1, 2}, Audio: true, Combine: true,
			Overlay: true, Quality: "small", Size: size})
		dims, frames := probe(j.Files[0].path)
		if !strings.HasSuffix(dims, want) {
			t.Errorf("combined %q: %s, want %s", size, dims, want)
		}
		t.Logf("combined %q: %s, %s frames, %d bytes", size, dims, frames, j.Files[0].Size)
	}

	// Single camera: copy vs re-encode (small, 720p) vs re-encode (original size).
	copied := run(exportParams{From: from, To: to, Cameras: []int{0}, Audio: true, Format: "mp4"})
	small := run(exportParams{From: from, To: to, Cameras: []int{0}, Audio: true, Format: "mp4",
		Reencode: true, Quality: "small", Size: "720"})
	high := run(exportParams{From: from, To: to, Cameras: []int{0, 1}, Audio: true, Format: "mov",
		Reencode: true, Quality: "high", Size: "original"})
	cd, cf := probe(copied.Files[0].path)
	sd, sf := probe(small.Files[0].path)
	hd, _ := probe(high.Files[0].path)
	h2, _ := probe(high.Files[1].path)
	t.Logf("copy %s %s frames %d bytes; small %s %s frames %d bytes; high %s / %s",
		cd, cf, copied.Files[0].Size, sd, sf, small.Files[0].Size, hd, h2)
	if !strings.HasSuffix(sd, "1280,720") || small.Files[0].Size >= copied.Files[0].Size {
		t.Errorf("small re-encode: %s %d bytes (copy %d)", sd, small.Files[0].Size, copied.Files[0].Size)
	}
	if sf != cf {
		t.Errorf("re-encode changed the frame count: %s vs %s", sf, cf)
	}
	if !strings.HasSuffix(hd, "1920,1080") || !strings.HasSuffix(h2, "1280,720") {
		t.Errorf("original size changed: %s, %s", hd, h2)
	}
}

// One camera with the map in the corner or beside keeps a normal 1920×1080 picture.
func TestMapCorner(t *testing.T) {
	img := os.Getenv("DVR_TEST_IMAGE")
	if img == "" {
		t.Skip("DVR_TEST_IMAGE not set")
	}
	if _, err := exec.LookPath("ffprobe"); err != nil {
		t.Skip("ffmpeg not installed")
	}
	c, err := OpenCard(img)
	if err != nil {
		t.Fatal(err)
	}
	m := newJobManager(t.TempDir(), true)
	for pos, want := range map[string]string{"": "1920,1080", "corner": "1920,1080", "beside": "1920,1080"} {
		j, err := m.start(c, exportParams{From: recAt(t, c, 1434, 16, 0), To: recAt(t, c, 1434, 24, 0), Cameras: []int{0},
			Audio: true, Combine: true, Overlay: true, MapInVideo: true, MapPos: pos, Quality: "small"})
		if err != nil {
			t.Fatal(err)
		}
		for deadline := time.Now().Add(3 * time.Minute); time.Now().Before(deadline); time.Sleep(200 * time.Millisecond) {
			if s := j.snapshot(); s["state"] != "running" {
				break
			}
		}
		if s := j.snapshot(); s["state"] != "done" {
			t.Fatalf("%q: %v %v", pos, s["state"], s["error"])
		}
		out, _ := exec.Command("ffprobe", "-v", "error", "-select_streams", "v:0", "-show_entries", "stream=width,height", "-of", "csv=p=0", j.Files[0].path).Output()
		if got := strings.TrimSpace(string(out)); got != want {
			t.Errorf("map %q: %s, want %s", pos, got, want)
		}
		if pos == "corner" {
			exec.Command("ffmpeg", "-v", "error", "-y", "-ss", "4", "-i", j.Files[0].path, "-frames:v", "1", "/tmp/corner.jpg").Run()
		}
	}
}
