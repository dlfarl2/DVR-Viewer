package dvr

import (
	"testing"
	"time"
)

// The image tests (DVR_TEST_IMAGE, the full test card) name a moment as a recording's
// number on that card plus seconds from its start, so no real dates or times are written
// in the tests.

// recAt is the time sec seconds into recording id, shifted by off seconds (labels), in the
// form the export API takes.
func recAt(t *testing.T, c *Card, id, sec, off int) string {
	t.Helper()
	for _, r := range c.Recordings {
		if r.ID == id {
			return r.Start.Add(time.Duration(sec+off) * time.Second).Format(timeLayout)
		}
	}
	t.Skipf("recording %d isn't on this image", id)
	return ""
}
