package dvr

import (
	"context"
	"io"
	"os"
	"testing"
	"time"
)

// Run with DVR_TEST_IMAGE=/path/to/image-or-folder go test -run TestExport -v
// Writes the exported clips to DVR_TEST_OUT (default: a temp dir).
func TestExport(t *testing.T) {
	img := os.Getenv("DVR_TEST_IMAGE")
	if img == "" {
		t.Skip("DVR_TEST_IMAGE not set")
	}
	c, err := OpenCard(img)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	out := os.Getenv("DVR_TEST_OUT")
	if out == "" {
		out = t.TempDir()
	}
	cases := []struct {
		name     string
		from, to string
		camera   int
	}{
		{"single", "2026-12-10 09:48:00", "2026-12-10 09:49:00", 0},
		{"across", "2026-12-10 09:42:00", "2026-12-10 09:48:30", 1},
		{"whole", "2026-12-10 09:38:06", "2026-12-10 09:42:55", 2},
	}
	for _, tc := range cases {
		from, _ := time.Parse("2006-01-02 15:04:05", tc.from)
		to, _ := time.Parse("2006-01-02 15:04:05", tc.to)
		f, err := os.Create(out + "/" + tc.name + ".mov")
		if err != nil {
			t.Fatal(err)
		}
		n, err := c.Export(context.Background(), ExportRequest{From: from, To: to, Camera: tc.camera, Audio: true}, f, func(float64) {})
		f.Close()
		if err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		t.Logf("%s: %d frames", tc.name, n)
	}
}

// Joins three separate time ranges from different days into one file per camera.
func TestExportJoined(t *testing.T) {
	img := os.Getenv("DVR_TEST_IMAGE")
	if img == "" {
		t.Skip("DVR_TEST_IMAGE not set")
	}
	c, err := OpenCard(img)
	if err != nil {
		t.Fatal(err)
	}
	out := os.Getenv("DVR_TEST_OUT")
	if out == "" {
		out = t.TempDir()
	}
	p := func(s string) time.Time { v, _ := time.Parse(timeLayout, s); return v }
	segs := []timeRange{
		{p("2026-10-26 22:50:30"), p("2026-10-26 22:50:50")},
		{p("2026-12-10 09:40:00"), p("2026-12-10 09:40:30")},
		{p("2026-12-10 09:52:20"), p("2026-12-10 09:53:10")}, // spans two recordings
	}
	f, err := os.Create(out + "/joined.mov")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	res, err := c.exportCameras(context.Background(), segs, []int{0}, true, map[int]io.WriteSeeker{0: f}, func(float64) {})
	if err != nil {
		t.Fatal(err)
	}
	r := res[0]
	t.Logf("frames %d, segment durations %v", r.Frames, r.Segments)
	if len(r.Segments) != 3 {
		t.Fatalf("want 3 segments, got %v", r.Segments)
	}
	want := []float64{21, 31, 18} // the last range only has ~18 s of video on the test card
	for i, d := range r.Segments {
		if d < want[i]-3 || d > want[i]+3 {
			t.Errorf("segment %d: %.1f s, want about %.0f", i, d, want[i])
		}
	}
}
