package dvr

import (
	"math"
	"testing"

	"github.com/dlfarl2/dvr-viewer/internal/testcard"
)

// The tests that need a whole card run on the made-up one (internal/testcard): ten
// recordings over three days, four cameras, sound, GPS, a DVR log and reports. They name a
// recording by role (testIDs) and a moment as seconds from its start.
type testIDs = testcard.IDs

// testDisk is the card the tests run on, with a name for it and the recordings' numbers.
func testDisk(t *testing.T) (DiskReader, string, testIDs) {
	t.Helper()
	return testcard.New(), "made-up test card", testcard.Recs()
}

// openTestCard opens the card the tests run on (see testDisk).
func openTestCard(t *testing.T) (*Card, testIDs) {
	t.Helper()
	d, name, ids := testDisk(t)
	c, err := NewCard(d, name)
	if err != nil {
		t.Fatal(err)
	}
	return c, ids
}

// Checks of the made-up card itself: what the other tests rely on.
func TestSynthCard(t *testing.T) {
	c, ids := openTestCard(t)
	if len(c.Recordings) != 10 {
		t.Fatalf("%d recordings", len(c.Recordings))
	}
	for _, r := range c.Recordings {
		info, _ := c.Info(r.ID)
		want := r.ID >= 2
		if info.Available != want {
			t.Errorf("recording %d: available %v", r.ID, info.Available)
		}
		if want && (len(r.Cameras) != 4 || info.Duration < 1) {
			t.Errorf("recording %d: %+v", r.ID, info)
		}
	}
	if info, _ := c.Info(ids.C); math.Abs(info.Duration-287) > 1 {
		t.Errorf("C lasts %.0f s", info.Duration)
	}
	if info, _ := c.Info(ids.D); math.Abs(info.Duration-5) > 1 {
		t.Errorf("D lasts %.0f s", info.Duration)
	}
	// B ends standing still where C starts.
	b, _ := c.Track(ids.B)
	cc, _ := c.Track(ids.C)
	if len(b) < 100 || b[len(b)-1].Lat != cc[0].Lat || b[len(b)-1].Lon != cc[0].Lon || cc[0].Speed != 0 {
		t.Errorf("B's end %+v, C's start %+v", b[len(b)-1], cc[0])
	}
	// Sound: camera 1 only.
	if s := c.soundCams(c.byID[ids.B]); len(s) != 1 || s[0] != 0 {
		t.Errorf("sound on cameras %v", s)
	}
	if len(c.DVRLog()) == 0 {
		t.Error("no DVR log")
	}
	x := newCardReports(c, &cardActivity{}, "")
	x.run(t.Context(), make(chan struct{}))
	if len(x.points()) < 200 || len(x.routeDrives()) != 1 {
		t.Errorf("%d reports, %d drives without video", len(x.points()), len(x.routeDrives()))
	}
}
