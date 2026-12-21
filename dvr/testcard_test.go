package dvr

import (
	"os/exec"
	"testing"
	"time"
)

// The tests that need a whole card (synthcard_test.go: the made-up card, or the real one in
// DVR_TEST_IMAGE) name a recording by role (testIDs) and a moment as seconds from its
// start, so no real dates or times are written in the tests.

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

// needTool skips the test, saying how to get it to run, when a program it uses isn't
// installed. Skipped tests are listed by `go test -v` (or `go test -v -run TestName`).
func needTool(t *testing.T, tool string) string {
	t.Helper()
	path, err := exec.LookPath(tool)
	if err != nil {
		how := map[string]string{
			"ffmpeg":  "ffmpeg (with ffprobe)",
			"ffprobe": "ffmpeg (with ffprobe)",
			"node":    "Node.js",
		}[tool]
		t.Skipf("%s isn't installed, so this test can't run. To run it, install %s "+
			"(macOS: brew install %s; Debian or Ubuntu: sudo apt install %s; Windows: winget install %s) "+
			"and run the tests again", tool, how, map[string]string{"node": "node", "ffmpeg": "ffmpeg", "ffprobe": "ffmpeg"}[tool],
			map[string]string{"node": "nodejs", "ffmpeg": "ffmpeg", "ffprobe": "ffmpeg"}[tool],
			map[string]string{"node": "OpenJS.NodeJS", "ffmpeg": "ffmpeg", "ffprobe": "ffmpeg"}[tool])
	}
	return path
}
