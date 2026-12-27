package dvr

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"testing"
	"time"
)

// frozen makes n seconds at one spot with speed 0, from second t.
func frozen(t int64, n int, lat, lon float64) []fixPos {
	out := make([]fixPos, n)
	for i := range out {
		out[i] = fixPos{T: t + int64(i), Lat: lat, Lon: lon}
	}
	return out
}

// driving makes n seconds heading north at kmh, from (lat, lon).
func driving(t int64, n int, lat, lon float64, kmh int) []fixPos {
	out := make([]fixPos, n)
	for i := range out {
		out[i] = fixPos{T: t + int64(i), Lat: lat + float64(i)*float64(kmh)/3.6/111320, Lon: lon, Kmh: kmh}
	}
	return out
}

func count(d []bool) (n int) {
	for _, b := range d {
		if b {
			n++
		}
	}
	return
}

func TestNoFix(t *testing.T) {
	// Starting out: the last position, frozen, until the first fix
	// a few hundred metres away.
	pts := append(frozen(0, 200, 40.18614, -105.76506), driving(200, 30, 40.18772, -105.76564, 60)...)
	if d := noFix(pts, nil, nil, nil); count(d) != 200 || d[200] {
		t.Errorf("start-up: dropped %d", count(d))
	}
	// A real stop with the receiver holding the position: arrives and leaves from there.
	stop := driving(0, 20, 40.0, -105.0, 30)
	last := stop[len(stop)-1]
	stop = append(stop, frozen(20, 40, last.Lat+0.00002, last.Lon)...)
	stop = append(stop, driving(60, 20, last.Lat+0.00003, last.Lon, 10)...)
	if d := noFix(stop, nil, nil, nil); count(d) != 0 {
		t.Errorf("a real stop: dropped %d", count(d))
	}
	// Frozen, a jump, frozen again, then pulling away from there:
	// the first stretch had no fix; the second is the vehicle stopped where the fix found it.
	two := append(frozen(0, 90, 40.18350, -105.77039), frozen(90, 370, 40.18915, -105.76777)...)
	two = append(two, driving(460, 20, 40.18917, -105.76762, 5)...)
	if d := noFix(two, nil, nil, nil); count(d) != 90 || d[90] {
		t.Errorf("two stretches: dropped %d", count(d))
	}
	// ...and the same seen from the next recording: what came before is no reason to drop.
	if d := noFix(frozen(460, 60, 40.18915, -105.76777), two[:200], nil, nil); count(d) != 0 {
		t.Errorf("after a stretch without a fix: dropped %d", count(d))
	}
	// A whole recording frozen: told only by the drive around it.
	all := frozen(1000, 100, 40.1, -105.1)
	if d := noFix(all, nil, nil, nil); count(d) != 0 {
		t.Errorf("no neighbours: dropped %d", count(d))
	}
	after := append(frozen(1100, 30, 40.1, -105.1), driving(1130, 5, 40.11, -105.1, 50)...)
	if d := noFix(all, nil, after, nil); count(d) != 100 {
		t.Errorf("vehicle elsewhere afterwards: dropped %d", count(d))
	}
	near := driving(1100, 5, 40.10002, -105.1, 5)
	if d := noFix(all, nil, near, nil); count(d) != 0 {
		t.Errorf("parked, then drove off from there: dropped %d", count(d))
	}
	// Two seconds the same is no stretch.
	if d := noFix(append(driving(0, 5, 40, -105, 40), frozen(5, 2, 41, -105)...), nil, nil, nil); count(d) != 0 {
		t.Errorf("short: dropped %d", count(d))
	}
}

func TestIdxRecDropNoFix(t *testing.T) {
	r := &idxRec{Start: 0}
	for _, p := range append(frozen(0, 10, 40.0, -105.0), driving(10, 5, 40.01, -105.0, 40)...) {
		r.P = append(r.P, int32(p.T), int32(p.Lat*1e6), int32(p.Lon*1e6), int32(p.Kmh), 0, 0, 0, 0)
	}
	r.dropNoFix()
	if r.n() != 5 {
		t.Fatalf("left %d", r.n())
	}
	if tt, _, _, kmh := r.at(0); tt != 10 || kmh != 40 {
		t.Errorf("first left: %d %d", tt, kmh)
	}
}

// The location log decides a frozen stretch at either end of a recording when a report
// falls inside it: 0 satellites (or not located) is no fix, a fix is a real stop.
func TestNoFixFromLog(t *testing.T) {
	log := []jtPoint{
		{T: 10, Status: 0, Sats: 0},  // no fix
		{T: 140, Status: 2, Sats: 9}, // a fix
	}
	if v := satVerdict(log, 0, 20); v != 0 {
		t.Errorf("a report without a fix: %d, want 0", v)
	}
	if v := satVerdict(log, 130, 150); v != 1 {
		t.Errorf("a report with a fix: %d, want 1", v)
	}
	if v := satVerdict(log, 30, 120); v != -1 {
		t.Errorf("no report: %d, want -1", v)
	}
	if v := satVerdict([]jtPoint{{T: 5, Status: 2, Sats: 8}, {T: 6, Status: 2, Sats: 0}}, 0, 10); v != 0 {
		t.Errorf("any report without a fix: %d, want 0", v)
	}
	verdict := func(from, to int64) int { return satVerdict(log, from, to) }

	// Frozen from the start, nothing to compare with: kept without the log, dropped with it.
	start := append(frozen(0, 30, 40.1, -105.1), driving(30, 60, 40.1, -105.1, 40)...)
	if d := noFix(start, nil, nil, nil); count(d) != 0 {
		t.Errorf("without the log: %d dropped, want 0", count(d))
	}
	if d := noFix(start, nil, nil, verdict); count(d) != 30 || d[30] {
		t.Errorf("log says no fix: %d dropped, want the 30 frozen", count(d))
	}
	// Frozen at the end, and the next recording shows the vehicle elsewhere (which alone
	// would drop it), but the log says it had a fix: a real stop, kept.
	end := append(driving(70, 60, 40.1, -105.1, 40), frozen(130, 30, 40.2, -105.1)...)
	after := driving(160, 5, 40.3, -105.1, 40)
	if d := noFix(end, nil, after, nil); count(d) != 30 {
		t.Errorf("without the log: %d dropped, want 30", count(d))
	}
	if d := noFix(end, nil, after, verdict); count(d) != 0 {
		t.Errorf("log says a fix: %d dropped, want 0", count(d))
	}
	// A stretch in the middle is still judged by the positions round it.
	mid := append(append(driving(0, 5, 40.1, -105.1, 40), frozen(5, 10, 40.5, -105.1)...), driving(15, 5, 40.5, -105.1, 40)...)
	if d := noFix(mid, nil, nil, func(int64, int64) int { return 1 }); count(d) != 10 {
		t.Errorf("middle stretch: %d dropped, want 10", count(d))
	}
}

// No report during a recording, but the ones either side say the GPS had no fix, as with
// no antenna connected and a recording a few seconds long.
func TestNoFixBetweenReports(t *testing.T) {
	bad, good := func(t int64) jtPoint { return jtPoint{T: t} }, func(t int64) jtPoint { return jtPoint{T: t, Status: 2, Sats: 8} }
	for _, tc := range []struct {
		name string
		log  []jtPoint
		want int
	}{
		{"none on both sides", []jtPoint{bad(990), bad(1070)}, 0},
		{"none before, nothing after", []jtPoint{bad(990)}, 0},
		{"a fix after", []jtPoint{bad(990), good(1070)}, -1},
		{"a fix before", []jtPoint{good(990), bad(1070)}, -1},
		{"too far away", []jtPoint{bad(500), bad(2000)}, -1},
		{"far before, none after", []jtPoint{good(500), bad(1070)}, 0},
		{"no reports", nil, -1},
	} {
		if v := satVerdict(tc.log, 1000, 1009); v != tc.want {
			t.Errorf("%s: %d, want %d", tc.name, v, tc.want)
		}
	}
	log := func(from, to int64) int { return satVerdict([]jtPoint{bad(990), bad(1070)}, from, to) }
	if !wholeNoFix(frozen(1000, 2, 40.1, -105.1), log) {
		t.Error("two seconds with no fix weren't recognized")
	}
	if wholeNoFix(driving(1000, 9, 40.1, -105.1, 30), log) {
		t.Error("driving taken for no fix")
	}
	if wholeNoFix(frozen(1000, 9, 40.1, -105.1), nil) {
		t.Error("no log, but taken for no fix")
	}
}

// A recording that stays in one place at speed 0 is shown nowhere until the location log has
// been read: only that tells a DVR without a GPS fix from a vehicle standing still.
func TestNoFixWaitsForLog(t *testing.T) {
	const n = 60
	s := NewServer(Options{Version: "test", Platform: "desktop", DataDir: t.TempDir()})
	c := boxCard(n)
	one := append([]byte(nil), c.f.(memDisk).b[12:33]...) // the first position, everywhere
	for i := 0; i < 2*n; i++ {
		copy(c.f.(memDisk).b[i*packetSize+12:], one)
	}
	s.card = c
	rec := c.byID[1]
	start := rec.Start.Unix()
	from, to := rec.Start, rec.Start.Add(n*time.Second)

	shown := func() (track, pending, drive, box, export, search bool) {
		w := httptest.NewRecorder()
		s.mux.ServeHTTP(w, httptest.NewRequest("GET", "/api/track?id=1", nil))
		var j struct {
			Points  []TrackPoint
			Pending bool
		}
		if err := json.Unmarshal(w.Body.Bytes(), &j); err != nil {
			t.Fatalf("%v: %s", err, w.Body)
		}
		ctx := context.Background()
		return len(j.Points) > 0, j.Pending, len(s.driveTracks(ctx, []int{1}, false)[0]) > 0,
			s.driveBox(ctx, []int{1}) != nil, len(c.trackBetween(from, to, s.fixLog)) > 0, len(s.index().snapshot()) > 0
	}
	check := func(name string, want, wantPending bool) {
		t.Helper()
		track, pending, drive, box, export, search := shown()
		if track != want || drive != want || box != want || export != want || search != want || pending != wantPending {
			t.Errorf("%s: track %v, drive %v, box %v, export %v, search %v (want %v); pending %v (want %v)",
				name, track, drive, box, export, search, want, pending, wantPending)
		}
	}
	s.rep = &cardReports{card: c, running: true}
	if s.driveBox(context.Background(), []int{1}) != nil { // sampled from the card: not indexed yet
		t.Error("the drive's area has it before the log is read")
	}
	check("log being read", false, true)
	s.rep = &cardReports{card: c, done: true, pts: []jtPoint{{T: start + 10}, {T: start + 40}}}
	check("no fix", false, false)
	s.rep = &cardReports{card: c, done: true, pts: []jtPoint{{T: start + 10, Status: 2, Sats: 9}, {T: start + 40, Status: 2, Sats: 9}}}
	check("standing still", true, false)
}
