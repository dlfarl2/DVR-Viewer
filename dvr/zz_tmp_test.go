package dvr

import (
	"context"
	"fmt"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

type probeReader struct {
	*slowReader
	worst, total, n atomic.Int64
}

func (r *probeReader) ReadAt(b []byte, off int64) (int, error) {
	t := time.Now()
	time.Sleep(2 * time.Millisecond)
	d := int64(time.Since(t))
	if d > r.worst.Load() {
		r.worst.Store(d)
	}
	r.total.Add(d)
	r.n.Add(1)
	return r.f.ReadAt(b, off)
}

func TestZZ(t *testing.T) {
	for _, idx := range []bool{false, true} {
		bad := 0
		for k := 0; k < 130; k++ {
			sr, ids := openSlow(t, 0)
			r := &probeReader{slowReader: sr}
			s := NewServer(Options{Version: "dev", DataDir: t.TempDir()})
			if err := s.OpenReader(r, "slow"); err != nil {
				t.Fatal(err)
			}
			if idx {
				s.mux.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("POST", "/api/index", nil))
				time.Sleep(300 * time.Millisecond)
			}
			for i := 0; i < 3; i++ {
				ctx, cancel := context.WithCancel(context.Background())
				req := httptest.NewRequest("GET", fmt.Sprintf("/api/stream?id=%d&cameras=0,1,2,3&t=", ids.B)+[]string{"30", "120", "200"}[i], nil).WithContext(ctx)
				r.worst.Store(0)
				r.total.Store(0)
				r.n.Store(0)
				w := &firstWrite{ResponseRecorder: httptest.NewRecorder(), started: time.Now(), got: make(chan time.Duration, 1)}
				go s.mux.ServeHTTP(w, req)
				d := <-w.got
				ws, tot, n := r.worst.Load(), r.total.Load(), r.n.Load()
				if d > 60*time.Millisecond {
					bad++
					t.Logf("index %v round %d video %d: %v; %d reads, waiting %v in all, worst 2ms wait took %v", idx, k, i, d, n, time.Duration(tot), time.Duration(ws))
				}
				cancel()
				time.Sleep(100 * time.Millisecond)
			}
			s.CloseCard("")
		}
		t.Logf("index %v: %d of 390 over 60 ms", idx, bad)
	}
	// Nothing of the app's: 2 ms waits next to a 200 ms one.
	over := 0
	stop := make(chan bool)
	go func() {
		for {
			select {
			case <-stop:
				return
			case <-time.After(200 * time.Millisecond):
			}
		}
	}()
	for i := 0; i < 15000; i++ {
		a := time.Now()
		time.Sleep(2 * time.Millisecond)
		if d := time.Since(a); d > 30*time.Millisecond {
			over++
			t.Logf("plain 2ms wait %d took %v", i, d)
		}
	}
	close(stop)
	t.Logf("plain waits: %d of 15000 over 30 ms", over)
}
