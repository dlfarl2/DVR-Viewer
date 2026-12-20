package dvr

// Driving events: hard braking and sharp turns, given in g.
//
// Braking comes from the recorder's G-sensor (bytes 52-54 of each packet header): its first
// axis points along the van, positive when it slows, at about gStep steps to 1 g (the same
// scale gravity shows on the third axis when parked). Checked against the GPS over 12
// hours of driving on a real card: when the G-sensor showed 0.3 g for 2 s, the GPS speed
// fell within the next few seconds 88% of the time, and the G-sensor was about 2 s ahead
// of the GPS speed, which lags. Braking found from the GPS speed alone was mostly wrong:
// the DVR keeps repeating the last speed for a few seconds after the van stops or loses
// its fix, then drops it to 0, which looks like a violent stop that never happened.
// Recordings without G-sensor readings fall back to the GPS speed (its drop over 2-3 s).
//
// A turn is the sideways pull from the GPS speed and the change of heading (v × turn
// rate) over evTurnWin seconds of steady turning. The G-sensor's second axis (sideways)
// reads much lower than that and its scale couldn't be pinned down, but it is very steady
// on straight roads, so where it has readings a turn only counts if it agrees.

import (
	"math"
	"sort"
)

// evSens is a sensitivity setting in g: a threshold of 0 turns that kind off.
type evSens struct {
	brakeG   float64 // braking, from the G-sensor
	brakeGPS float64 // braking, from the GPS speed (recordings without G-sensor readings)
	turn     float64 // turns (GPS speed and heading)
}

// sensFor gives the thresholds for the sensitivity levels: "high" finds only the hardest,
// "low" anything noticeable, "off" none; anything else is normal. The G-sensor is read
// once a second in whole steps (about 0.09 g), so its thresholds are at steps: on the real
// card they gave about 1.7, 6 and 12 braking events an hour of driving.
func sensFor(brake, turn string) evSens {
	var s evSens
	switch brake {
	case "off":
	case "high":
		s.brakeG, s.brakeGPS = 0.42, 0.40
	case "low":
		s.brakeG, s.brakeGPS = 0.30, 0.22
	default:
		s.brakeG, s.brakeGPS = 0.35, 0.30
	}
	switch turn {
	case "off":
	case "high":
		s.turn = 0.50
	case "low":
		s.turn = 0.30
	default:
		s.turn = 0.40
	}
	return s
}

type evPoint struct {
	T        int64 // seconds
	Kmh, Hdg int
	Lat, Lon float64
	G        [3]int // G-sensor, raw steps (all 0: none)
}

type DriveEvent struct {
	Kind    string  `json:"kind"` // "brake" or "turn"
	T       int64   `json:"-"`    // seconds (same clock as the points)
	Offset  float64 `json:"o"`    // seconds into the recording (set by the caller)
	G       float64 `json:"g"`    // peak force, g
	FromKmh int     `json:"fromKmh"`
	ToKmh   int     `json:"toKmh"`
	Lat     float64 `json:"lat"`
	Lon     float64 `json:"lon"`
}

const (
	evMinKmh  = 15   // ignore manoeuvres slower than this
	evMerge   = 6    // seconds: events of a kind closer than this are one
	evMaxG    = 0.9  // more than a van can do: a glitch
	evTurnWin = 3    // seconds a turn is measured over
	gStep     = 11.4 // G-sensor steps to 1 g
	gHold     = 0.7  // braking: each of the 2 seconds at least this share of the threshold
	gTurnMin  = 0.08 // turns: the sideways axis must lean this far (g) the turn's way
)

// gBase is the G-sensor's reading while driving (the median over pts with some speed),
// which takes out how the recorder is mounted and the road's slope; ok is false when pts
// have no G-sensor readings (no third axis: gravity is always on it).
func gBase(pts []evPoint) (x, y float64, ok bool) {
	var xs, ys, zs []float64
	for _, p := range pts {
		if p.Kmh >= 10 {
			xs, ys = append(xs, float64(p.G[0])), append(ys, float64(p.G[1]))
		}
		zs = append(zs, math.Abs(float64(p.G[2])))
	}
	if len(zs) == 0 || median(zs) < gStep/2 {
		return 0, 0, false
	}
	if len(xs) < 10 { // hardly moving: all of them
		xs, ys = xs[:0], ys[:0]
		for _, p := range pts {
			xs, ys = append(xs, float64(p.G[0])), append(ys, float64(p.G[1]))
		}
	}
	return median(xs), median(ys), true
}

func median(v []float64) float64 {
	s := append([]float64(nil), v...)
	sort.Float64s(s)
	n := len(s)
	if n%2 == 1 {
		return s[n/2]
	}
	return (s[n/2-1] + s[n/2]) / 2
}

// detectEvents finds hard braking and sharp turns in pts, which must be in time order.
func detectEvents(pts []evPoint, s evSens) []DriveEvent {
	var out []DriveEvent
	add := func(e DriveEvent) {
		for i := len(out) - 1; i >= 0; i-- {
			p := &out[i]
			if p.Kind != e.Kind {
				continue
			}
			if e.T-p.T < evMerge {
				if e.G > p.G {
					p.G, p.Lat, p.Lon = e.G, e.Lat, e.Lon
				}
				p.ToKmh = min(p.ToKmh, e.ToKmh)
				return
			}
			break
		}
		out = append(out, e)
	}
	bx, by, hasG := gBase(pts)
	gx := func(i int) float64 { return (float64(pts[i].G[0]) - bx) / gStep }
	gy := func(i int) float64 { return (float64(pts[i].G[1]) - by) / gStep }
	for i := range pts {
		a := pts[i]
		switch {
		case hasG && s.brakeG > 0:
			if e, ok := gBrakeAt(pts, i, gx, s.brakeG); ok {
				add(e)
			}
		case s.brakeGPS > 0 && a.Kmh >= evMinKmh:
			if e, ok := gpsBrakeAt(pts, i, s.brakeGPS); ok {
				add(e)
			}
		}
		if s.turn > 0 {
			if g, b, sign, ok := turnAt(pts, i); ok && g >= s.turn && (!hasG || gTurnAgrees(pts, i, gy, sign)) {
				add(DriveEvent{Kind: "turn", T: a.T, G: round2(g), FromKmh: a.Kmh, ToKmh: b, Lat: a.Lat, Lon: a.Lon})
			}
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].T < out[j].T })
	return out
}

// gBrakeAt: the G-sensor shows braking of at least th for the 2 seconds from pts[i] (one
// second apart), at a speed worth counting. The event's g is the peak over the next few
// seconds; its speeds come from the GPS around it (which lags the G-sensor by about 2 s).
func gBrakeAt(pts []evPoint, i int, gx func(int) float64, th float64) (DriveEvent, bool) {
	if i+1 >= len(pts) || pts[i+1].T-pts[i].T != 1 {
		return DriveEvent{}, false
	}
	a, b := gx(i), gx(i+1)
	if a < th*gHold || b < th*gHold || (a+b)/2 < th {
		return DriveEvent{}, false
	}
	from, to, peak := 0, 1<<30, 0.0
	for k := i; k < len(pts) && pts[k].T-pts[i].T <= 8; k++ {
		if pts[k].T-pts[i].T <= 3 {
			from = max(from, pts[k].Kmh)
			if g := gx(k); g > peak {
				peak = g
			}
		}
		to = min(to, pts[k].Kmh)
	}
	if from < evMinKmh || peak >= evMaxG {
		return DriveEvent{}, false
	}
	p := pts[i]
	return DriveEvent{Kind: "brake", T: p.T, G: round2(peak), FromKmh: from, ToKmh: to, Lat: p.Lat, Lon: p.Lon}, true
}

// gpsBrakeAt: the GPS speed drops by at least th (in g) over 2-3 s from pts[i], and stays
// down (for recordings without G-sensor readings).
func gpsBrakeAt(pts []evPoint, i int, th float64) (DriveEvent, bool) {
	a := pts[i]
	best, bj := 0.0, -1
	for j := i + 1; j < len(pts) && pts[j].T-a.T <= 3; j++ {
		dt := float64(pts[j].T - a.T)
		if dt < 2 { // over at least 2 s: single fixes jump
			continue
		}
		if g := float64(a.Kmh-pts[j].Kmh) / 3.6 / dt / 9.81; g > best && g < evMaxG {
			best, bj = g, j
		}
	}
	if bj < 0 || best < th || recovers(pts, i, bj) {
		return DriveEvent{}, false
	}
	to := pts[bj].Kmh
	for k := bj; k < len(pts) && pts[k].T-a.T <= 8; k++ {
		to = min(to, pts[k].Kmh)
	}
	return DriveEvent{Kind: "brake", T: a.T, G: round2(best), FromKmh: a.Kmh, ToKmh: to, Lat: a.Lat, Lon: a.Lon}, true
}

// recovers: the speed at pts[j], after a drop from pts[i], climbs back more than halfway
// within 3 s. A van can't; a GPS fix that dropped out and came back can.
func recovers(pts []evPoint, i, j int) bool {
	half := pts[j].Kmh + (pts[i].Kmh-pts[j].Kmh)/2
	for k := j + 1; k < len(pts) && pts[k].T-pts[j].T <= 3; k++ {
		if pts[k].Kmh > half {
			return true
		}
	}
	return false
}

// gTurnAgrees: around a turn starting at pts[i] (sign +1 turning right), the G-sensor's
// sideways axis leans at least gTurnMin the turn's way (on the real card it read negative
// when turning right).
func gTurnAgrees(pts []evPoint, i int, gy func(int) float64, sign float64) bool {
	sum, n := 0.0, 0
	for k := max(0, i-1); k < len(pts) && pts[k].T <= pts[i].T+evTurnWin; k++ {
		if pts[k].T >= pts[i].T-1 {
			sum += gy(k)
			n++
		}
	}
	return n > 0 && -sign*sum/float64(n) >= gTurnMin
}

// turnAt measures the sideways pull of a turn starting at pts[i]: speed times the rate the
// heading turns, over evTurnWin seconds of fixes one second apart, all turning the same way
// (sign +1: right). Shorter spans or a heading that wobbles back and forth are GPS jitter.
func turnAt(pts []evPoint, i int) (g float64, toKmh int, sign float64, ok bool) {
	if i+evTurnWin >= len(pts) || pts[i+evTurnWin].T-pts[i].T != evTurnWin {
		return 0, 0, 0, false
	}
	tot, kmh := 0.0, 0
	for k := i; k < i+evTurnWin; k++ {
		if pts[k].Kmh < evMinKmh {
			return 0, 0, 0, false
		}
		d := float64(((pts[k+1].Hdg-pts[k].Hdg)%360+540)%360 - 180)
		if sign == 0 && d != 0 {
			sign = math.Copysign(1, d)
		}
		if d*sign < 0 || math.Abs(d) > 60 {
			return 0, 0, 0, false
		}
		tot += d
		kmh += pts[k].Kmh
	}
	end := pts[i+evTurnWin]
	if end.Kmh < evMinKmh {
		return 0, 0, 0, false
	}
	v := float64(kmh+end.Kmh) / float64(evTurnWin+1) / 3.6
	g = v * math.Abs(tot) * math.Pi / 180 / evTurnWin / 9.81
	if g >= evMaxG {
		return 0, 0, 0, false
	}
	return g, end.Kmh, sign, true
}

func round2(v float64) float64 { return math.Round(v*100) / 100 }

// TrackEvents finds the events in a recording's track.
func TrackEvents(pts []TrackPoint, brakeLevel, turnLevel string) []DriveEvent {
	ev := make([]evPoint, 0, len(pts))
	for _, p := range pts {
		ev = append(ev, evPoint{T: int64(math.Round(p.Offset)), Kmh: p.Speed, Hdg: p.Heading, Lat: p.Lat, Lon: p.Lon, G: p.G})
	}
	out := detectEvents(ev, sensFor(brakeLevel, turnLevel))
	for i := range out {
		out[i].Offset = float64(out[i].T)
	}
	return out
}
