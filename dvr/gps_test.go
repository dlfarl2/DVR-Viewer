package dvr

import (
	"math"
	"os"
	"testing"
)

func TestParseGPS(t *testing.T) {
	h := make([]byte, 64)
	copy(h[12:], "4010.6061N10547.9403W")
	h[34] = 63
	h[51] = 46
	lat, lon, kmh, hdg, ok := parseGPS(h)
	if !ok || math.Abs(lat-40.176768) > 1e-5 || math.Abs(lon+105.799005) > 1e-5 || kmh != 63 || hdg != 92 {
		t.Fatalf("got %v %v %v %v %v", lat, lon, kmh, hdg, ok)
	}
	copy(h[12:], "0000.0000N00000.0000E")
	if _, _, _, _, ok := parseGPS(h); ok {
		t.Fatal("zero fix accepted")
	}
}

func TestTrack(t *testing.T) {
	img := os.Getenv("DVR_TEST_IMAGE")
	if img == "" {
		t.Skip("DVR_TEST_IMAGE not set")
	}
	c, err := OpenCard(img)
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range c.Recordings {
		if info, _ := c.Info(r.ID); !info.Available {
			continue
		}
		pts, err := c.Track(r.ID)
		if err != nil {
			t.Fatal(err)
		}
		if len(pts) == 0 {
			t.Errorf("%s: no GPS points", r.StartText)
			continue
		}
		t.Logf("%s: %d points, first %+v", r.StartText, len(pts), pts[0])
	}
}
