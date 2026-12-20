package dvr

import (
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"
)

// Every layout keeps its tiles inside the picture, without overlaps between full tiles.
func TestPlanVideo(t *testing.T) {
	for n := 1; n <= 4; n++ {
		for _, layout := range append(layoutsFor(n), "nonsense") {
			for _, mapMode := range []string{"", "corner", "beside"} {
				for _, size := range []string{"720", "1080", "full"} {
					p := planVideo(n, n-1, layout, size, mapMode, n%2 == 0)
					all := append([]rect(nil), p.cams...)
					if p.hasMap {
						all = append(all, p.mapRect)
					}
					for i, r := range all {
						if r.w <= 0 || r.h <= 0 || r.x < 0 || r.y < 0 || r.x+r.w > p.W || r.y+r.h > p.H || r.w%2 != 0 || r.h%2 != 0 || r.x%2 != 0 || r.y%2 != 0 {
							t.Errorf("n=%d %s %s %s: tile %d %+v outside %dx%d", n, layout, mapMode, size, i, r, p.W, p.H)
						}
					}
					if p.W%2 != 0 || p.H%2 != 0 {
						t.Errorf("odd picture size %dx%d", p.W, p.H)
					}
				}
			}
		}
	}
	if p := planVideo(3, 0, "side", "1080", "", true); p.W != 1920 || p.H != 1080 || !p.hasBand || p.cams[0].w != 1440 {
		t.Errorf("side: %+v", p)
	}
	if p := planVideo(4, 1, "side", "full", "beside", true); p.W != 2560 || p.H != 1440 || p.cams[1].w != 1920 {
		t.Errorf("side full: %dx%d main %+v", p.W, p.H, p.cams[1])
	}
	if p := planVideo(3, 0, "bottom", "1080", "beside", true); p.W != 1920 || p.H != 1440 || p.mapRect.y != 1080 {
		t.Errorf("bottom: %+v", p)
	}
	if p := planVideo(3, 0, "grid", "1080", "corner", true); p.mapInset || p.mapRect != (rect{960, 540, 960, 540}) {
		t.Errorf("grid with a corner map: the map should take the empty tile: %+v", p.mapRect)
	}
	if p := planVideo(2, 0, "grid", "1080", "beside", true); p.mapRect != (rect{0, 540, 1920, 540}) {
		t.Errorf("2 cameras + map: the map should fill the bottom row: %+v", p.mapRect)
	}
	// A 2×2 grid with the map in a column on the right: 1920×720, cells 640×360.
	if p := planVideo(4, 0, "grid", "1080", "right", true); p.W != 1920 || p.H != 720 || p.mapRect != (rect{1280, 0, 640, 720}) || p.cams[3] != (rect{640, 360, 640, 360}) || p.textRight != 1280 {
		t.Errorf("4 cameras + map on the right: %+v", p)
	}
	if p := planVideo(6, 0, "grid", "1080", "right", false); p.W != 1920 || p.H != 540 || p.mapRect.w != 480 {
		t.Errorf("6 cameras + map on the right: %dx%d map %+v", p.W, p.H, p.mapRect)
	}
	if p := planVideo(4, 0, "grid", "full", "right", false); p.W != 3840 || p.H != 1440 {
		t.Errorf("full size, map on the right: %dx%d", p.W, p.H)
	}
	if p := planVideo(1, 0, "single", "1080", "right", true); p.W != 1920 || p.H != 720 || p.cams[0] != (rect{0, 0, 1280, 720}) || p.mapRect != (rect{1280, 0, 640, 720}) {
		t.Errorf("1 camera + map on the right: %+v", p)
	}
	if p := planVideo(4, 0, "side", "1080", "right", true); p.W != 1920 || p.H != 720 || p.mapRect.h != 720 || p.cams[0].w != 960 || !p.hasBand {
		t.Errorf("large + side + band, map on the right: %+v", p)
	}
	if p := planVideo(2, 0, "stacked", "1080", "right", false); p.W != 1920 || p.H != 1080 || p.mapRect != (rect{960, 0, 960, 1080}) {
		t.Errorf("stacked, map on the right: %+v", p)
	}
	for _, l := range []string{"grid", "side", "bottom", "pip"} {
		p := planVideo(3, 1, l, "720", "right", false)
		if p.W != 1280 || p.mapRect.x+p.mapRect.w != p.W || p.mapRect.h != p.H || p.mapInset {
			t.Errorf("%s at 720p, map on the right: %dx%d map %+v", l, p.W, p.H, p.mapRect)
		}
	}
	if p := planVideo(3, 0, "side", "1080", "", false); p.W != 1920 || p.H != 810 || p.hasBand {
		t.Errorf("side without date/time: %dx%d band %v", p.W, p.H, p.hasBand)
	}
	if p := planVideo(1, 0, "", "1080", "beside", true); p.W != 1920 || p.H != 1080 || p.mapRect.x != 1440 {
		t.Errorf("one camera, map beside: %+v", p)
	}
}

// Renders each layout and keeps a frame of each for a look (DVR_TEST_OUT).
func TestLayoutsRender(t *testing.T) {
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
	out := os.Getenv("DVR_TEST_OUT")
	m := newJobManager(t.TempDir(), true)
	cases := []struct {
		name string
		p    exportParams
		want string
	}{
		{"side", exportParams{Cameras: []int{0, 1, 2}, Combine: true, Layout: "side", Main: 1, Overlay: true, MapInVideo: true, MapPos: "beside"}, "1920,1080"},
		{"side-noband", exportParams{Cameras: []int{0, 1, 2}, Combine: true, Layout: "side", MapInVideo: true, MapPos: "corner"}, "1920,810"},
		{"sideright", exportParams{Cameras: []int{0, 1, 2}, Combine: true, Layout: "side", MapInVideo: true, MapPos: "right", Overlay: true}, "1920,720"},
		{"oneright", exportParams{Cameras: []int{1}, MapInVideo: true, MapPos: "right", Overlay: true}, "1920,720"},
		{"grid4right", exportParams{Cameras: []int{0, 1, 2, 3}, Combine: true, Layout: "grid", MapInVideo: true, MapPos: "right", Overlay: true}, "1920,720"},
		{"grid2map", exportParams{Cameras: []int{0, 1}, Combine: true, Layout: "grid", MapInVideo: true, MapPos: "beside"}, "1920,1080"},
		{"bottom", exportParams{Cameras: []int{0, 1, 2}, Combine: true, Layout: "bottom", Overlay: true, MapInVideo: true, MapPos: "beside"}, "1920,1440"},
		{"pip", exportParams{Cameras: []int{0, 1, 2}, Combine: true, Layout: "pip", Overlay: true, MapInVideo: true, MapPos: "beside"}, "1920,1080"},
		{"stacked", exportParams{Cameras: []int{0, 1}, Combine: true, Layout: "stacked", Overlay: true}, "960,1080"},
		{"percamera", exportParams{Cameras: []int{0, 1}, Overlay: true, MapInVideo: true}, "1920,1080"},
	}
	for _, tc := range cases {
		p := tc.p
		p.From, p.To, p.Audio, p.Quality = recAt(t, c, 1434, 16, 0), recAt(t, c, 1434, 22, 0), true, "small"
		j, err := m.start(c, p)
		if err != nil {
			t.Fatal(err)
		}
		for deadline := time.Now().Add(3 * time.Minute); time.Now().Before(deadline); time.Sleep(200 * time.Millisecond) {
			if s := j.snapshot(); s["state"] != "running" {
				break
			}
		}
		if s := j.snapshot(); s["state"] != "done" {
			t.Fatalf("%s: %v %v", tc.name, s["state"], s["error"])
		}
		if tc.name == "percamera" && len(j.Files) != 2 {
			t.Fatalf("per camera: %d files", len(j.Files))
		}
		for _, f := range j.Files {
			o, _ := exec.Command("ffprobe", "-v", "error", "-select_streams", "v:0", "-show_entries", "stream=width,height", "-of", "csv=p=0", f.path).Output()
			if got := strings.TrimSpace(string(o)); got != tc.want {
				t.Errorf("%s: %s is %s, want %s", tc.name, f.Name, got, tc.want)
			}
			t.Logf("%s: %s", tc.name, f.Name)
			if out != "" {
				exec.Command("ffmpeg", "-v", "error", "-y", "-ss", "3", "-i", f.path, "-frames:v", "1", out+"/"+tc.name+"-"+strings.ReplaceAll(f.Name, " ", "_")+".jpg").Run()
			}
		}
	}
}
