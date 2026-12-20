package dvr

import (
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"os"
	"testing"
)

// Prev/next skip recordings the DVR has recorded over.
func TestNextVideo(t *testing.T) {
	img := os.Getenv("DVR_TEST_IMAGE")
	if img == "" {
		t.Skip("DVR_TEST_IMAGE not set")
	}
	s := NewServer(Options{Version: "dev"})
	if err := s.OpenPath(img); err != nil {
		t.Fatal(err)
	}
	defer s.Shutdown()
	c := s.current()
	next := func(id, dir int) int {
		w := httptest.NewRecorder()
		s.mux.ServeHTTP(w, httptest.NewRequest("GET", fmt.Sprintf("/api/nextvideo?id=%d&dir=%d", id, dir), nil))
		var r struct{ ID int }
		json.Unmarshal(w.Body.Bytes(), &r)
		return r.ID
	}
	// Check against a plain walk through the recordings, both ways, from a few places.
	pos := map[int]int{}
	for i, r := range c.Recordings {
		pos[r.ID] = i
	}
	want := func(id, dir int) int {
		for i := pos[id] + dir; i >= 0 && i < len(c.Recordings); i += dir {
			if info, _ := c.Info(c.Recordings[i].ID); info.Available {
				return c.Recordings[i].ID
			}
		}
		return -1
	}
	for _, id := range []int{1430, 1434, 700, c.Recordings[0].ID, c.Recordings[len(c.Recordings)-1].ID} {
		for _, dir := range []int{1, -1} {
			got := next(id, dir)
			if got != want(id, dir) {
				t.Errorf("nextvideo(%d, %d) = %d, want %d", id, dir, got, want(id, dir))
			}
			if got >= 0 {
				if info, _ := c.Info(got); !info.Available {
					t.Errorf("nextvideo(%d, %d) = %d has no video", id, dir, got)
				}
			}
		}
	}
	if next(1430, -1) == 1429 {
		t.Error("didn't skip the empty recordings before 1430")
	}
}
