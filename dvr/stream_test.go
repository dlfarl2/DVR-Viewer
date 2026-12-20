package dvr

import (
	"os"
	"testing"
	"time"
)

// Streams three cameras in one pass and checks each starts with a time marker and gets
// video, and that audio arrives once.
func TestStreamMulti(t *testing.T) {
	img := os.Getenv("DVR_TEST_IMAGE")
	if img == "" {
		t.Skip("DVR_TEST_IMAGE not set")
	}
	c, err := OpenCard(img)
	if err != nil {
		t.Fatal(err)
	}
	var id = -1
	for _, r := range c.Recordings {
		if r.StartText == "2026-12-10 09:47:44" {
			id = r.ID
		}
	}
	if id < 0 {
		t.Skip("test recording not on this image")
	}
	start := map[int]string{}
	vbytes := map[int]int{}
	abytes := 0
	stop := errStop{}
	err = c.Stream(id, []int{0, 1, 2}, 60, 1, func(time.Time, int) error { return nil },
		func(kind byte, cam int, b []byte) error {
			switch kind {
			case 'S':
				if vbytes[cam] != 0 {
					t.Errorf("camera %d: start marker after video", cam)
				}
				start[cam] = string(b)
			case 'V':
				if start[cam] == "" {
					t.Errorf("camera %d: video before start marker", cam)
				}
				vbytes[cam] += len(b)
			case 'A':
				abytes += len(b)
			}
			if vbytes[0] > 2<<20 && vbytes[1] > 1<<20 && vbytes[2] > 1<<20 {
				return stop
			}
			return nil
		})
	if err != stop {
		t.Fatalf("stream ended early: %v (video %v)", err, vbytes)
	}
	t.Logf("starts %v, video bytes %v, audio bytes %d", start, vbytes, abytes)
	if abytes == 0 {
		t.Error("no audio")
	}
}

type errStop struct{}

func (errStop) Error() string { return "stop" }
