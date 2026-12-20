package dvr

import (
	"context"
	"os"
	"os/exec"
	"testing"
	"time"
)

// Runs a combined export (3 cameras + map + label) through the job manager.
// Map tiles may be unreachable in test environments; the map is then drawn without them.
func TestCombined(t *testing.T) {
	img := os.Getenv("DVR_TEST_IMAGE")
	if img == "" {
		t.Skip("DVR_TEST_IMAGE not set")
	}
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg not installed")
	}
	c, err := OpenCard(img)
	if err != nil {
		t.Fatal(err)
	}
	out := os.Getenv("DVR_TEST_OUT")
	if out == "" {
		out = t.TempDir()
	}
	m := newJobManager(out, true)
	cases := []exportParams{
		{From: recAt(t, c, 1434, 16, 0), To: recAt(t, c, 1434, 36, 0), Cameras: []int{0, 1, 2}, Audio: true,
			Combine: true, Overlay: true, MapInVideo: true, LabelOffset: -7 * 3600, Mph: true,
			NameFrom: recAt(t, c, 1434, 16, -7*3600), NameTo: recAt(t, c, 1434, 36, -7*3600)},
		{From: recAt(t, c, 1432, 274, 0), To: recAt(t, c, 1433, 14, 0), Cameras: []int{1}, Audio: true,
			Combine: true, Overlay: true},
		// Joined: three clips (different days and clock offsets), grid + map + label + chapters.
		{Cameras: []int{0, 1, 2}, Audio: true, Combine: true, Overlay: true, MapInVideo: true, Mph: true, Chapters: true,
			Segments: []segmentParam{
				{From: recAt(t, c, 1432, 114, 0), To: recAt(t, c, 1432, 134, 0), Label: recAt(t, c, 1432, 114, -7*3600), LabelOffset: -7 * 3600},
				{From: recAt(t, c, 751, 9, 0), To: recAt(t, c, 751, 29, 0), Label: recAt(t, c, 751, 9, -6*3600), LabelOffset: -6 * 3600},
				{From: recAt(t, c, 1434, 6, 0), To: recAt(t, c, 1434, 21, 0), Label: recAt(t, c, 1434, 6, -7*3600), LabelOffset: -7 * 3600},
			}},
	}
	for _, p := range cases {
		j, err := m.start(c, p)
		if err != nil {
			t.Fatal(err)
		}
		for deadline := time.Now().Add(3 * time.Minute); time.Now().Before(deadline); time.Sleep(200 * time.Millisecond) {
			if s := j.snapshot(); s["state"] != "running" {
				break
			}
		}
		s := j.snapshot()
		if s["state"] != "done" {
			t.Fatalf("export %v: %v", s["state"], s["error"])
		}
		for _, f := range j.Files {
			t.Logf("%s (%d bytes) at %s", f.Name, f.Size, f.path)
		}
	}
	_ = context.Background
}
