package dvr

import (
	"context"
	"fmt"
	"math"
	"testing"
	"time"
)

// boxCard is a made-up round trip in two recordings: out along the diagonal, and back.
func boxCard(n int) *Card {
	t0 := time.Date(2026, 6, 15, 14, 30, 0, 0, time.UTC)
	disk := make([]byte, 2*n*packetSize)
	c := &Card{byID: map[int]*Recording{}}
	dm := func(v float64) float64 { d := math.Floor(v); return d*100 + (v-d)*60 } // as NMEA writes it
	for k := 0; k < 2; k++ {
		start := t0.Add(time.Duration(k*n) * time.Second)
		for i := 0; i < n; i++ {
			p := disk[(k*n+i)*packetSize:]
			tm := start.Add(time.Duration(i) * time.Second)
			copy(p[2:8], []byte{byte(tm.Year() - 1900), byte(tm.Month()), byte(tm.Day()), byte(tm.Hour()), byte(tm.Minute()), byte(tm.Second())})
			p[8], p[35] = 0, 25
			f := float64(i) / float64(n-1)
			if k == 1 {
				f = 1 - f
			}
			copy(p[12:], fmt.Sprintf("%09.4fN%010.4fW", dm(40+f*0.1), dm(105-f*0.2)))
		}
		r := &Recording{ID: k + 1, Start: start, StartText: start.Format(timeLayout), Cameras: []int{0},
			StartSector: uint32(k * n * packetSectors), EndSector: uint32((k+1)*n*packetSectors - 1)}
		c.Recordings = append(c.Recordings, r)
		c.byID[r.ID] = r
	}
	c.f = memDisk{disk}
	return c
}

func TestDriveBox(t *testing.T) {
	s := NewServer(Options{Version: "test", Platform: "desktop"})
	if b := s.driveBox(context.Background(), []int{1}); b != nil {
		t.Fatalf("no card: %v", b)
	}
	s.card = boxCard(200)
	want := geoBox{40, -105, 40.1, -104.8}
	b := s.driveBox(context.Background(), []int{1, 2, 99})
	if len(b) != 4 {
		t.Fatalf("got %v", b)
	}
	for i := range want {
		if math.Abs(b[i]-want[i]) > 1e-3 {
			t.Errorf("got %v, want %v", b, want)
			break
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if b := s.driveBox(ctx, []int{1, 2}); b != nil {
		t.Errorf("cancelled: %v", b)
	}
}
