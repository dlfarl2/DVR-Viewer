package dvr

import (
	"bytes"
	"context"
	"encoding/binary"
	"io"
	"os"
	"path/filepath"
	"testing"
	"time"
)

type memDisk struct{ b []byte }

func (m memDisk) ReadAt(p []byte, off int64) (int, error) {
	if off >= int64(len(m.b)) {
		return 0, io.EOF
	}
	n := copy(p, m.b[off:])
	if n < len(p) {
		return n, io.EOF
	}
	return n, nil
}
func (memDisk) Close() error { return nil }

// soundCard is a made-up 10-second recording with two cameras that both record sound:
// camera 1's samples are all 0x11, camera 2's all 0x22.
func soundCard(t *testing.T) (*Card, *Recording, time.Time) {
	t.Helper()
	t0 := time.Date(2026, 6, 15, 14, 30, 0, 0, time.UTC)
	const n = 20
	var disk []byte
	for i := 0; i < n; i++ {
		p := make([]byte, packetSize)
		tm := t0.Add(time.Duration(i/2) * time.Second)
		copy(p[2:8], []byte{byte(tm.Year() - 1900), byte(tm.Month()), byte(tm.Day()), byte(tm.Hour()), byte(tm.Minute()), byte(tm.Second())})
		cam := i % 2
		p[8], p[35] = byte(cam), 25
		const audio = 2 * 324
		binary.LittleEndian.PutUint16(p[10:], audio)
		// An SPS, a PPS and a keyframe slice, so each camera starts in every packet.
		copy(p[packetHdrLen:], []byte{0, 0, 0, 1, 0x67, 0x42, 0, 0x1e, 0, 0, 0, 1, 0x68, 0xce, 0x38, 0x80, 0, 0, 0, 1, 0x65, 0x88, 0x84, 1})
		for q := 0; q < 2; q++ {
			blk := p[packetSize-audio+q*324:]
			copy(blk, []byte{0, 1, 0xa0, 0})
			for j := 4; j < 324; j++ {
				blk[j] = byte(0x11 * (cam + 1))
			}
		}
		disk = append(disk, p...)
	}
	r := &Recording{ID: 1, Start: t0, StartText: t0.Format(timeLayout), Cameras: []int{0, 1},
		EndSector: uint32(n*packetSectors - 1)}
	c := &Card{f: memDisk{disk}, Recordings: []*Recording{r}, byID: map[int]*Recording{1: r}}
	return c, r, t0
}

func TestSoundCams(t *testing.T) {
	c, r, _ := soundCard(t)
	if got := c.soundCams(r); len(got) != 2 || got[0] != 0 || got[1] != 1 {
		t.Fatalf("soundCams = %v, want [0 1]", got)
	}
}

func TestSoundSource(t *testing.T) {
	for _, tc := range []struct {
		s    sound
		cam  int
		has  []int
		want int
	}{
		{sound{On: false, Cam: -1, Own: true}, 0, []int{0}, -1},
		{sound{On: true, Cam: -1, Own: true}, 1, nil, -1},
		{sound{On: true, Cam: -1, Own: true}, 1, []int{1, 2}, 1},  // its own
		{sound{On: true, Cam: -1, Own: true}, 3, []int{1, 2}, 1},  // no own sound: the first
		{sound{On: true, Cam: 2, Own: true}, 3, []int{1, 2}, 2},   // no own sound: the chosen
		{sound{On: true, Cam: 2, Own: false}, 1, []int{1, 2}, 2},  // combined: the chosen
		{sound{On: true, Cam: 3, Own: false}, 1, []int{1, 2}, 1},  // chosen has none: the first
		{sound{On: true, Cam: -1, Own: false}, 2, []int{0, 2}, 0}, // combined, none chosen
	} {
		if got := tc.s.source(tc.cam, tc.has); got != tc.want {
			t.Errorf("%+v.source(%d, %v) = %d, want %d", tc.s, tc.cam, tc.has, got, tc.want)
		}
	}
}

// Sound goes out tagged with the camera it was recorded with, whichever camera is watched.
func TestStreamSoundTagged(t *testing.T) {
	c, _, _ := soundCard(t)
	got := map[int]int{}
	err := c.Stream(1, []int{1}, 0, 8, func(time.Time, int) error { return nil }, func(kind byte, cam int, b []byte) error {
		if kind == 'A' {
			got[cam]++
			if want := byte(0x11 * (cam + 1)); b[0] != want {
				t.Fatalf("camera %d's sound has samples %#x, want %#x", cam, b[0], want)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if got[0] == 0 || got[1] == 0 || len(got) != 2 {
		t.Fatalf("sound blocks per camera = %v, want both cameras", got)
	}
}

// Each camera's file gets its own sound; a combined export's files all get the chosen one.
func TestExportSound(t *testing.T) {
	c, _, t0 := soundCard(t)
	pcm := func(a byte) []byte { // a run of camera samples as written to the file
		b := make([]byte, 16)
		for i := 0; i < 8; i++ {
			binary.LittleEndian.PutUint16(b[i*2:], uint16(alawToPCM[a]))
		}
		return b
	}
	run := func(snd sound) map[int][]byte {
		dir := t.TempDir()
		out := map[int]io.WriteSeeker{}
		files := map[int]*os.File{}
		for _, cam := range []int{0, 1} {
			f, err := os.Create(filepath.Join(dir, string(rune('a'+cam))))
			if err != nil {
				t.Fatal(err)
			}
			defer f.Close()
			out[cam], files[cam] = f, f
		}
		if _, err := c.exportCameras(context.Background(), []timeRange{{t0, t0.Add(9 * time.Second)}}, []int{0, 1}, snd, out, func(float64) {}); err != nil {
			t.Fatal(err)
		}
		got := map[int][]byte{}
		for cam, f := range files {
			b, err := os.ReadFile(f.Name())
			if err != nil {
				t.Fatal(err)
			}
			got[cam] = b
		}
		return got
	}
	check := func(name string, files map[int][]byte, want map[int]byte) {
		for cam, a := range want {
			other := byte(0x11)
			if a == 0x11 {
				other = 0x22
			}
			if !bytes.Contains(files[cam], pcm(a)) || bytes.Contains(files[cam], pcm(other)) {
				t.Errorf("%s: camera %d's file should have only the sound with samples %#x", name, cam+1, a)
			}
		}
	}
	check("separate files", run(sound{On: true, Cam: -1, Own: true}), map[int]byte{0: 0x11, 1: 0x22})
	check("combined, camera 2 chosen", run(sound{On: true, Cam: 1, Own: false}), map[int]byte{0: 0x22, 1: 0x22})
}

// A partial card copy (a folder of pieces) neither reads nor writes the saved index and
// location log, which belong to the card.
func TestPartialCopyDoesNotSave(t *testing.T) {
	c, _, _ := soundCard(t)
	if c.partial() {
		t.Fatal("a whole card image counted as partial")
	}
	dir := t.TempDir()
	if x := newPlaceIndex(c, dir, &cardActivity{}); x.path == "" {
		t.Error("a whole card image gets no saved index")
	}
	c.f = &pieceReader{}
	if !c.partial() {
		t.Fatal("a folder of pieces not counted as partial")
	}
	if x := newPlaceIndex(c, dir, &cardActivity{}); x.path != "" {
		t.Error("a partial copy would save the index")
	}
	if x := newCardReports(c, &cardActivity{}, dir); x.path != "" {
		t.Error("a partial copy would save the location log")
	}
}
