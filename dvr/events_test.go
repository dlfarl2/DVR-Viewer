package dvr

import "testing"

// gTrack makes one point a second from (km/h, heading, G-x, G-y), moving north at that
// speed, with gravity on the G-sensor's third axis.
func gTrack(sp ...[4]int) []evPoint {
	out := make([]evPoint, len(sp))
	lat := 40.0
	for i, v := range sp {
		out[i] = evPoint{T: int64(i), Kmh: v[0], Hdg: v[1], Lat: lat, Lon: -82, G: [3]int{1 + v[2], v[3], 11}}
		lat += float64(v[0]) / 3.6 / 111320
	}
	return out
}

func cruise(n, kmh, hdg int) [][4]int {
	out := make([][4]int, n)
	for i := range out {
		out[i] = [4]int{kmh, hdg, 0, 0}
	}
	return out
}

func TestGBrake(t *testing.T) {
	// 4 steps (0.35 g) for 2 s at 50 km/h, the GPS speed following 2 s later.
	sp := cruise(20, 50, 0)
	sp = append(sp, [4]int{50, 0, 4, 0}, [4]int{48, 0, 4, 0}, [4]int{40, 0, 1, 0}, [4]int{30, 0, 0, 0}, [4]int{25, 0, 0, 0})
	sp = append(sp, cruise(20, 25, 0)...)
	ev := detectEvents(gTrack(sp...), sensFor("normal", "off"))
	if len(ev) != 1 || ev[0].T != 20 || ev[0].FromKmh != 50 || ev[0].ToKmh != 25 || ev[0].G < 0.33 || ev[0].G > 0.37 {
		t.Fatalf("normal: %+v", ev)
	}
	if ev := detectEvents(gTrack(sp...), sensFor("high", "off")); len(ev) != 0 {
		t.Errorf("high: %+v", ev)
	}
	// One second of it is a bump, not braking.
	bump := append(cruise(20, 50, 0), [4]int{50, 0, 6, 0})
	bump = append(bump, cruise(10, 50, 0)...)
	if ev := detectEvents(gTrack(bump...), sensFor("low", "off")); len(ev) != 0 {
		t.Errorf("bump: %+v", ev)
	}
	// The DVR's stale speed dropping to 0 with the G-sensor flat: no braking (the GPS
	// method would call it 0.5 g).
	st := append(cruise(20, 50, 0), cruise(3, 0, 0)...)
	if ev := detectEvents(gTrack(st...), sensFor("low", "off")); len(ev) != 0 {
		t.Errorf("stale speed: %+v", ev)
	}
	// Too slow to count.
	slow := append(cruise(20, 10, 0), [4]int{10, 0, 5, 0}, [4]int{8, 0, 5, 0}, [4]int{4, 0, 0, 0})
	if ev := detectEvents(gTrack(slow...), sensFor("low", "off")); len(ev) != 0 {
		t.Errorf("slow: %+v", ev)
	}
}

func TestGTurn(t *testing.T) {
	// 40 km/h turning right 30° a second: about 0.59 g from the GPS.
	turn := func(gy int) []evPoint {
		sp := cruise(15, 40, 0)
		for h := 30; h <= 120; h += 30 {
			sp = append(sp, [4]int{40, h, 0, gy})
		}
		return gTrack(append(sp, cruise(15, 40, 120)...)...)
	}
	if ev := detectEvents(turn(-2), sensFor("off", "normal")); len(ev) != 1 || ev[0].Kind != "turn" {
		t.Errorf("sideways axis agrees: %+v", ev)
	}
	if ev := detectEvents(turn(0), sensFor("off", "normal")); len(ev) != 0 {
		t.Errorf("sideways axis flat: %+v", ev)
	}
	if ev := detectEvents(turn(2), sensFor("off", "normal")); len(ev) != 0 {
		t.Errorf("sideways axis the other way: %+v", ev)
	}
}

func TestStaleSpeed(t *testing.T) {
	// Driving, then the speed stays at 40 km/h for 5 s while the position hardly moves
	// (about 1 m a second), then 0, as at a brief stop: the positions stay, with their speed
	// worked out from them (about 4 km/h).
	pts := driving(0, 10, 40, -105, 40)
	last := pts[len(pts)-1]
	for i := 0; i < 5; i++ {
		pts = append(pts, fixPos{T: 10 + int64(i), Lat: last.Lat + float64(i+1)*0.00001, Lon: last.Lon, Kmh: 40})
	}
	pts = append(pts, fixPos{T: 15, Lat: last.Lat + 0.00005, Lon: last.Lon, Kmh: 0})
	if d := noFix(pts, nil, nil, nil); count(d) != 0 {
		t.Errorf("moving a little: dropped %d: %v", count(d), d)
	}
	sp := staleSpeeds(pts)
	for k := range pts {
		if k >= 10 && k < 15 {
			if sp[k] < 2 || sp[k] > 8 {
				t.Errorf("speed at %d: %d", k, sp[k])
			}
		} else if sp[k] != -1 {
			t.Errorf("speed at %d changed to %d", k, sp[k])
		}
	}
	// The same with the position not moving at all: a lost fix, left out, unless the
	// location log says the GPS had a fix (standing still).
	fr := driving(0, 10, 40, -105, 40)
	at := fr[len(fr)-1]
	for i := 0; i < 5; i++ {
		fr = append(fr, fixPos{T: 10 + int64(i), Lat: at.Lat, Lon: at.Lon, Kmh: 40})
	}
	if d := noFix(fr, nil, nil, nil); count(d) != 5 || !d[10] || d[9] {
		t.Errorf("frozen: dropped %d: %v", count(d), d)
	}
	if d := noFix(fr, nil, nil, func(int64, int64) int { return 1 }); count(d) != 0 {
		t.Errorf("frozen with a fix: dropped %d", count(d))
	}
	// One repeated position while driving (the DVR does that now and then) stays.
	rep := driving(0, 10, 36, -82, 30)
	rep[5].Lat, rep[5].Lon = rep[4].Lat, rep[4].Lon
	if d := noFix(rep, nil, nil, nil); count(d) != 0 {
		t.Errorf("one repeat: dropped %d", count(d))
	}
}
