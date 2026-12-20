package dvr

import "testing"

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
	// Starting out (like Dec 16, 04:36): the last position, frozen, until the first fix
	// a few hundred metres away.
	pts := append(frozen(0, 200, 40.18614, -105.76506), driving(200, 30, 40.18772, -105.76564, 60)...)
	if d := noFix(pts, nil, nil); count(d) != 200 || d[200] {
		t.Errorf("start-up: dropped %d", count(d))
	}
	// A real stop with the receiver holding the position: arrives and leaves from there.
	stop := driving(0, 20, 40.0, -105.0, 30)
	last := stop[len(stop)-1]
	stop = append(stop, frozen(20, 40, last.Lat+0.00002, last.Lon)...)
	stop = append(stop, driving(60, 20, last.Lat+0.00003, last.Lon, 10)...)
	if d := noFix(stop, nil, nil); count(d) != 0 {
		t.Errorf("a real stop: dropped %d", count(d))
	}
	// Frozen, a jump, frozen again, then pulling away from there (like Dec 10, 06:53-07:01):
	// the first stretch had no fix; the second is the van stopped where the fix found it.
	two := append(frozen(0, 90, 40.18350, -105.77039), frozen(90, 370, 40.18915, -105.76777)...)
	two = append(two, driving(460, 20, 40.18917, -105.76762, 5)...)
	if d := noFix(two, nil, nil); count(d) != 90 || d[90] {
		t.Errorf("two stretches: dropped %d", count(d))
	}
	// ...and the same seen from the next recording: what came before is no reason to drop.
	if d := noFix(frozen(460, 60, 40.18915, -105.76777), two[:200], nil); count(d) != 0 {
		t.Errorf("after a stretch without a fix: dropped %d", count(d))
	}
	// A whole recording frozen: told only by the drive around it.
	all := frozen(1000, 100, 40.1, -105.1)
	if d := noFix(all, nil, nil); count(d) != 0 {
		t.Errorf("no neighbours: dropped %d", count(d))
	}
	after := append(frozen(1100, 30, 40.1, -105.1), driving(1130, 5, 40.11, -105.1, 50)...)
	if d := noFix(all, nil, after); count(d) != 100 {
		t.Errorf("van elsewhere afterwards: dropped %d", count(d))
	}
	near := driving(1100, 5, 40.10002, -105.1, 5)
	if d := noFix(all, nil, near); count(d) != 0 {
		t.Errorf("parked, then drove off from there: dropped %d", count(d))
	}
	// Two seconds the same is no stretch.
	if d := noFix(append(driving(0, 5, 40, -105, 40), frozen(5, 2, 41, -105)...), nil, nil); count(d) != 0 {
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
