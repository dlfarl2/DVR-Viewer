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
		{From: "2026-12-10 09:48:00", To: "2026-12-10 09:48:20", Cameras: []int{0, 1, 2}, Audio: true,
			Combine: true, Overlay: true, MapInVideo: true, LabelOffset: -5 * 3600, Mph: true,
			NameFrom: "2026-12-10 04:48:00", NameTo: "2026-12-10 04:48:20"},
		{From: "2026-12-10 09:42:40", To: "2026-12-10 09:43:10", Cameras: []int{1}, Audio: true,
			Combine: true, Overlay: true},
		// Joined: three clips (different days and clock offsets), grid + map + label + chapters.
		{Cameras: []int{0, 1, 2}, Audio: true, Combine: true, Overlay: true, MapInVideo: true, Mph: true, Chapters: true,
			Segments: []segmentParam{
				{From: "2026-12-10 09:40:00", To: "2026-12-10 09:40:20", Label: "2026-12-10 04:40:00", LabelOffset: -5 * 3600},
				{From: "2026-10-26 22:50:30", To: "2026-10-26 22:50:50", Label: "2026-10-26 18:50:30", LabelOffset: -4 * 3600},
				{From: "2026-12-10 09:47:50", To: "2026-12-10 09:48:05", Label: "2026-12-10 04:47:50", LabelOffset: -5 * 3600},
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
